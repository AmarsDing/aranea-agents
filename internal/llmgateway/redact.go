package llmgateway

import (
	"container/list"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"sync"
)

// ErrRedactorUnavailable is returned in fail-closed mode when redaction is
// required but cannot execute safely (gateway responds 503 and never leaks raw data).
var ErrRedactorUnavailable = errors.New("privacy redactor unavailable")

const (
	defaultRedactMaxEntries = 200_000
	maxRedactScopes         = 10_000
	maxScopesPerTenant      = 256
	maxPrefixCachePerScope  = 256
	maxKnownScanPerScope    = 128
	minKnownSecretLen       = 8
)

// RedactMode controls what happens when a secret or PII span is matched.
type RedactMode string

const (
	RedactModeOff   RedactMode = "off"
	RedactModeMask  RedactMode = "mask"
	RedactModeWarn  RedactMode = "warn"
	RedactModeBlock RedactMode = "block"
)

// RedactOptions configures the tenant-isolated, lossless streaming privacy redactor.
type RedactOptions struct {
	Mode            RedactMode
	MaskSecrets     bool
	MaskPII         bool
	FailClosed      bool
	NeverMask       []string
	CustomWords     []string
	MaxEntries      int
	LocalModelRoute string
}

// RedactHit records a redacted value's non-sensitive audit summary (raw secret is never persisted).
type RedactHit struct {
	Kind        string `json:"kind"`
	Placeholder string `json:"placeholder"`
	Prefix      string `json:"prefix"`
	Length      int    `json:"length"`
}

type prefixCacheEntry struct {
	masked    string
	hitsCount int
	tokens    []string
	version   uint64
}

// scopeVault isolates redaction mappings strictly per (workspaceID, sessionID)
// to prevent cross-tenant placeholder restoration oracles (P0-3).
type scopeVault struct {
	scopeKey    string
	tenant      string
	version     uint64
	valToToken  map[string]*list.Element
	tokenToVal  map[string]string
	lru         *list.List
	globalElem  *list.Element
	tenantElem  *list.Element
	prefixCache map[string]prefixCacheEntry
	prefixOrder []string
}

type lruEntry struct {
	raw   string
	token string
	kind  string
}

// Redactor performs tenant-scoped, bidirectional, prompt-cache-preserving privacy redaction.
type Redactor struct {
	opts        RedactOptions
	mu          sync.Mutex
	degradedErr error
	scopes      map[string]*scopeVault // scopeKey -> *scopeVault
	scopeLRU    *list.List
	tenantLRU   map[string]*list.List
	neverSet    map[string]bool
	maxPerScope int
}

var (
	reOpenAIKey   = regexp.MustCompile(`\bsk-(?:proj-|live-|test-)?[A-Za-z0-9_-]{20,}\b`)
	reAnthroKey   = regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_-]{20,}\b`)
	reGitHubToken = regexp.MustCompile(`\b(?:ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{20,}\b|\bgithub_pat_[A-Za-z0-9_]{24,}\b`)
	reAWSKey      = regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`)
	reSlackToken  = regexp.MustCompile(`\bxox[abprs]-[A-Za-z0-9-]{16,}\b`)
	reJWT         = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\b`)
	rePEMBlock    = regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----[\s\S]{16,}?-----END [A-Z0-9 ]*PRIVATE KEY-----`)
	reEmail       = regexp.MustCompile(`\b[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,24}\b`)
	reCNPhoneCtx  = regexp.MustCompile(`(?:\+86[\s-]?|(?:phone|mobile|tel|手机|电话|联系方式)\s*[:=：]\s*)(1[3-9]\d{9})\b`)
	reCardDigits  = regexp.MustCompile(`\b(?:\d[ -]?){13,19}\b`)
	reUUID        = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	reHexDigest   = regexp.MustCompile(`^[0-9a-f]{16,64}$`)
	// 128-bit (32 hex chars) random placeholder prevents birthday collisions & guessing.
	rePlaceholder = regexp.MustCompile(`\{\{\s*([A-Z0-9_]+_[a-f0-9]{32})\s*\}\}|%7[Bb]%7[Bb]([A-Z0-9_]+_[a-f0-9]{32})%7[Dd]%7[Dd]|\\\{\\\{([A-Z0-9_]+_[a-f0-9]{32})\\\}\\\}|&#123;&#123;([A-Z0-9_]+_[a-f0-9]{32})&#125;&#125;`)
)

var secretFieldNames = map[string]bool{
	"api_key": true, "apikey": true, "access_token": true, "refresh_token": true,
	"secret": true, "client_secret": true, "password": true, "passwd": true,
	"db_pass": true, "db_password": true, "private_key": true, "authorization": true,
	"bearer": true, "token": true, "signing_key": true, "webhook_secret": true,
}

var nonSecretFieldExclusions = map[string]bool{
	"sort_key": true, "public_key": true, "cache_key": true, "idempotency_key": true,
	"next_page_token": true, "continuation_token": true, "page_token": true,
	"secret_id": true, "secret_hash": true, "key_id": true, "element_token": true,
}

// NewRedactor creates a bounded, tenant-isolated in-memory Redactor.
func NewRedactor(opts RedactOptions) *Redactor {
	maxE := opts.MaxEntries
	if maxE <= 0 {
		maxE = defaultRedactMaxEntries
	}
	perScope := min(maxE, 4096)
	if opts.Mode == "" {
		opts.Mode = RedactModeMask
	}
	never := make(map[string]bool, len(opts.NeverMask))
	for _, s := range opts.NeverMask {
		if trimmed := strings.TrimSpace(s); trimmed != "" {
			never[trimmed] = true
		}
	}
	return &Redactor{
		opts:        opts,
		scopes:      make(map[string]*scopeVault),
		scopeLRU:    list.New(),
		tenantLRU:   make(map[string]*list.List),
		neverSet:    never,
		maxPerScope: perScope,
	}
}

// Options returns a copy of the active redactor options.
func (r *Redactor) Options() RedactOptions {
	if r == nil {
		return RedactOptions{Mode: RedactModeOff}
	}
	return r.opts
}

// SetDegradedError marks the redactor unhealthy so fail-closed mode returns 503.
func (r *Redactor) SetDegradedError(err error) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.degradedErr = err
	r.mu.Unlock()
}

// HealthError returns any active degradation error.
func (r *Redactor) HealthError() error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.degradedErr
}

// MaskText redacts secrets and PII strictly within scopeKey (e.g. "ws|session|route").
// Cached prefixes preserve hit counts and validate all referenced tokens are still live.
func (r *Redactor) MaskText(scopeKey, text string) (string, []RedactHit, bool) {
	if r == nil || r.opts.Mode == RedactModeOff || text == "" {
		return text, nil, false
	}
	scopeKey = normalizeScopeKey(scopeKey)
	if cached, hitCount, ok := r.lookupLivePrefix(scopeKey, text); ok {
		var synth []RedactHit
		for i := 0; i < hitCount; i++ {
			synth = append(synth, RedactHit{Kind: "CACHED"})
		}
		return cached, synth, false
	}

	out := text
	var hits []RedactHit
	var usedTokens []string
	blocked := false

	applyMatch := func(kind, raw string) string {
		if raw == "" || r.isExcluded(raw) {
			return raw
		}
		if r.opts.Mode == RedactModeBlock {
			blocked = true
			hits = append(hits, summarizeHit(kind, "", raw))
			return raw
		}
		if r.opts.Mode == RedactModeWarn {
			hits = append(hits, summarizeHit(kind, "", raw))
			return raw
		}
		tok := r.intern(scopeKey, kind, raw)
		usedTokens = append(usedTokens, tok)
		hits = append(hits, summarizeHit(kind, tok, raw))
		return tok
	}

	if r.opts.MaskSecrets {
		for _, spec := range []struct {
			kind string
			re   *regexp.Regexp
		}{
			{"PRIVATE_KEY", rePEMBlock},
			{"ANTHROPIC_KEY", reAnthroKey},
			{"API_KEY", reOpenAIKey},
			{"GITHUB_TOKEN", reGitHubToken},
			{"AWS_KEY", reAWSKey},
			{"SLACK_TOKEN", reSlackToken},
			{"JWT", reJWT},
		} {
			out = spec.re.ReplaceAllStringFunc(out, func(m string) string {
				return applyMatch(spec.kind, m)
			})
		}
	}

	if r.opts.MaskPII {
		out = reEmail.ReplaceAllStringFunc(out, func(m string) string {
			if isExampleEmail(m) {
				return m
			}
			return applyMatch("EMAIL", m)
		})
		out = reCNPhoneCtx.ReplaceAllStringFunc(out, func(m string) string {
			sub := reCNPhoneCtx.FindStringSubmatch(m)
			if len(sub) < 2 {
				return m
			}
			phone := sub[1]
			return strings.Replace(m, phone, applyMatch("PHONE", phone), 1)
		})
		out = reCardDigits.ReplaceAllStringFunc(out, func(m string) string {
			digits := stripNonDigits(m)
			if len(digits) < 13 || len(digits) > 19 || !luhnValid(digits) {
				return m
			}
			return applyMatch("CARD", m)
		})
	}

	for _, w := range r.opts.CustomWords {
		w = strings.TrimSpace(w)
		if len(w) >= 4 && containsOutsidePlaceholders(out, w) {
			tok := applyMatch("SECRET", w)
			if r.opts.Mode == RedactModeMask {
				out, _ = replaceOutsidePlaceholders(out, w, tok)
			}
		}
	}

	// Re-mask bounded recent secrets from THIS scope only and capture observed version (P2-1).
	var observedVersion uint64
	if r.opts.Mode == RedactModeMask {
		out, observedVersion = r.applyScopedKnownSecrets(scopeKey, out, &hits, &usedTokens)
	}

	if r.opts.Mode == RedactModeMask && len(text) <= 32*1024 {
		r.storePrefix(scopeKey, text, prefixCacheEntry{
			masked: out, hitsCount: len(hits), tokens: usedTokens, version: observedVersion,
		})
	}
	return out, hits, blocked
}

// MaskToolArguments redacts pattern-matched and secret-named JSON fields in tool arguments.
func (r *Redactor) MaskToolArguments(scopeKey string, raw json.RawMessage) (json.RawMessage, []RedactHit, bool) {
	if r == nil || r.opts.Mode == RedactModeOff || len(raw) == 0 {
		return raw, nil, false
	}
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		s, hits, blocked := r.MaskText(scopeKey, string(raw))
		return json.RawMessage(s), hits, blocked
	}
	var allHits []RedactHit
	blocked := false
	cleaned := r.walkToolJSON(normalizeScopeKey(scopeKey), "", decoded, &allHits, &blocked)
	out, err := json.Marshal(cleaned)
	if err != nil {
		return raw, allHits, blocked
	}
	return out, allHits, blocked
}

// MaskRequest redacts a CanonicalRequest while leaving tool schema enums/keys intact.
func (r *Redactor) MaskRequest(scopeKey string, req *CanonicalRequest) (*CanonicalRequest, []RedactHit, bool) {
	if r == nil || req == nil || r.opts.Mode == RedactModeOff {
		return req, nil, false
	}
	scopeKey = normalizeScopeKey(scopeKey)
	cp := *req
	cp.Messages = make([]CanonicalMessage, len(req.Messages))
	var allHits []RedactHit
	blocked := false

	if cp.System != "" {
		s, h, b := r.MaskText(scopeKey, cp.System)
		cp.System = s
		allHits = append(allHits, h...)
		blocked = blocked || b
	}
	for i, m := range req.Messages {
		mc := m
		if mc.Content != "" {
			s, h, b := r.MaskText(scopeKey, mc.Content)
			mc.Content = s
			allHits = append(allHits, h...)
			blocked = blocked || b
		}
		if len(mc.ToolCalls) > 0 {
			mc.ToolCalls = make([]CanonicalToolCall, len(m.ToolCalls))
			for j, tc := range m.ToolCalls {
				tcc := tc
				arg, h, b := r.MaskToolArguments(scopeKey, tc.Arguments)
				tcc.Arguments = arg
				allHits = append(allHits, h...)
				blocked = blocked || b
				mc.ToolCalls[j] = tcc
			}
		}
		cp.Messages[i] = mc
	}
	return &cp, allHits, blocked
}

func (r *Redactor) walkToolJSON(scopeKey, fieldName string, v any, hits *[]RedactHit, blocked *bool) any {
	switch val := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(val))
		for k, child := range val {
			out[k] = r.walkToolJSON(scopeKey, k, child, hits, blocked)
		}
		return out
	case []any:
		out := make([]any, len(val))
		for i, child := range val {
			out[i] = r.walkToolJSON(scopeKey, "", child, hits, blocked)
		}
		return out
	case string:
		if r.opts.MaskSecrets && isSecretFieldName(fieldName) && len(val) >= minKnownSecretLen && !r.isExcluded(val) {
			if r.opts.Mode == RedactModeBlock {
				*blocked = true
				*hits = append(*hits, summarizeHit("SECRET", "", val))
				return val
			}
			if r.opts.Mode == RedactModeWarn {
				*hits = append(*hits, summarizeHit("SECRET", "", val))
				return val
			}
			tok := r.intern(scopeKey, "SECRET", val)
			*hits = append(*hits, summarizeHit("SECRET", tok, val))
			return tok
		}
		masked, h, b := r.MaskText(scopeKey, val)
		if b {
			*blocked = true
		}
		*hits = append(*hits, h...)
		return masked
	default:
		return v
	}
}

func (r *Redactor) getOrCreateScopeLocked(scopeKey string) *scopeVault {
	if v, ok := r.scopes[scopeKey]; ok {
		r.scopeLRU.MoveToFront(v.globalElem)
		if tl := r.tenantLRU[v.tenant]; tl != nil && v.tenantElem != nil {
			tl.MoveToFront(v.tenantElem)
		}
		return v
	}
	tenant := scopeTenant(scopeKey)
	if tl := r.tenantLRU[tenant]; tl != nil && tl.Len() >= maxScopesPerTenant {
		if back := tl.Back(); back != nil {
			r.evictScopeLocked(back.Value.(*scopeVault))
		}
	}
	if r.scopeLRU.Len() >= maxRedactScopes {
		if back := r.scopeLRU.Back(); back != nil {
			r.evictScopeLocked(back.Value.(*scopeVault))
		}
	}
	v := &scopeVault{
		scopeKey:    scopeKey,
		tenant:      tenant,
		valToToken:  make(map[string]*list.Element),
		tokenToVal:  make(map[string]string),
		lru:         list.New(),
		prefixCache: make(map[string]prefixCacheEntry),
	}
	v.globalElem = r.scopeLRU.PushFront(v)
	tl := r.tenantLRU[tenant]
	if tl == nil {
		tl = list.New()
		r.tenantLRU[tenant] = tl
	}
	v.tenantElem = tl.PushFront(v)
	r.scopes[scopeKey] = v
	return v
}

func (r *Redactor) intern(scopeKey, kind, raw string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	v := r.getOrCreateScopeLocked(scopeKey)
	if elem, ok := v.valToToken[raw]; ok {
		v.lru.MoveToFront(elem)
		return elem.Value.(*lruEntry).token
	}
	if v.lru.Len() >= r.maxPerScope {
		evictCount := max(1, r.maxPerScope/2)
		for i := 0; i < evictCount; i++ {
			back := v.lru.Back()
			if back == nil {
				break
			}
			ent := back.Value.(*lruEntry)
			delete(v.valToToken, ent.raw)
			delete(v.tokenToVal, ent.token)
			v.lru.Remove(back)
		}
	}
	var token string
	for {
		var rnd [16]byte // 128-bit cryptographic random suffix
		_, _ = rand.Read(rnd[:])
		token = "{{" + kind + "_" + hex.EncodeToString(rnd[:]) + "}}"
		if _, collision := v.tokenToVal[token]; !collision {
			break
		}
	}
	ent := &lruEntry{raw: raw, token: token, kind: kind}
	elem := v.lru.PushFront(ent)
	v.valToToken[raw] = elem
	v.tokenToVal[token] = raw
	v.version++
	return token
}

