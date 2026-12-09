package llmgateway

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	// ErrNonCompliantAuthSource enforces ADR-88 D3: no consumer subscription OAuth hijacking.
	ErrNonCompliantAuthSource = errors.New("upstream auth source not permitted: only api_key, coding_plan, or local_model allowed")
	// ErrModelNotFound indicates no registered member or routing group matches the requested model.
	ErrModelNotFound = errors.New("requested model or routing group not found")
	// ErrNoHealthyCandidate indicates all candidates are cooling down or rate-limited.
	ErrNoHealthyCandidate = errors.New("no healthy upstream candidate available")
	// ErrSSRFBlocked indicates an upstream URL or resolved IP violated SSRF policy.
	ErrSSRFBlocked = errors.New("upstream target blocked by SSRF policy")
	// ErrPersistenceFailed indicates an underlying durable store write failed.
	ErrPersistenceFailed = errors.New("gateway persistence error")
)

const (
	maxStickyEntries     = 10000
	maxLimiterBuckets    = 4096
	cgnatPrefixFirstByte = 100
)

// IntentClassifier classifies a user prompt into a routing tier ("fast" | "strong" | "").
type IntentClassifier interface {
	ClassifyIntent(ctx context.Context, prompt string) (label string, tier string, err error)
}

// RateLimiter checks whether a member or virtual key may consume a request slot.
type RateLimiter interface {
	Allow(ctx context.Context, bucketKey string, rpm int) bool
}

// RouteResult captures the ordered candidate list and routing trace for observability.
type RouteResult struct {
	Candidates   []UpstreamMember
	StickyHit    bool
	IntentLabel  string
	GroupID      string
	RedirectedTo string
}

type stickyBinding struct {
	memberKey string
	memberID  string
	expires   time.Time
}

type memberHealth struct {
	cooldownUntil time.Time
	consecutive   int
	usedCount     int64
	hours         []hourBucket // 网关自记用量（按小时，留 7 天）
}

// Router resolves models and routing groups into ordered compliant upstream candidates.
type Router struct {
	mu            sync.Mutex
	members       map[string]UpstreamMember
	groups        map[string]RoutingGroup
	health        map[string]*memberHealth
	sticky        map[string]stickyBinding
	rotateIdx     map[string]int
	classifier    IntentClassifier
	limiter       RateLimiter
	store         PersistenceStore
	now           func() time.Time
	allowLoopback bool
}

// NewRouter constructs a Router with default clock and bounded in-memory limiter.
func NewRouter() *Router {
	return &Router{
		members:   make(map[string]UpstreamMember),
		groups:    make(map[string]RoutingGroup),
		health:    make(map[string]*memberHealth),
		sticky:    make(map[string]stickyBinding),
		rotateIdx: make(map[string]int),
		limiter:   newMemoryRPMLimiter(),
		now:       time.Now,
	}
}

func scopedKey(workspaceID, id string) string {
	return strings.TrimSpace(workspaceID) + "\x00" + strings.TrimSpace(id)
}

func memberStorageKey(m UpstreamMember) string {
	return scopedKey(m.WorkspaceID, m.ID)
}

// SetIntentClassifier attaches an optional lightweight classifier (e.g. Aranea JEV).
func (r *Router) SetIntentClassifier(c IntentClassifier) {
	r.mu.Lock()
	r.classifier = c
	r.mu.Unlock()
}

// SetRateLimiter replaces the default in-memory limiter (e.g. with Redis limiter).
func (r *Router) SetRateLimiter(l RateLimiter) {
	if l == nil {
		return
	}
	r.mu.Lock()
	r.limiter = l
	r.mu.Unlock()
}

// RegisterMember adds or updates a compliant upstream model endpoint (tenant-scoped by WorkspaceID).
func (r *Router) RegisterMember(m UpstreamMember) error {
	m.ID = strings.TrimSpace(m.ID)
	m.WorkspaceID = strings.TrimSpace(m.WorkspaceID)
	m.Model = strings.TrimSpace(m.Model)
	m.BaseURL = strings.TrimSpace(m.BaseURL)
	if m.ID == "" || m.Model == "" || m.BaseURL == "" {
		return errors.New("member id, model, and base_url are required")
	}
	switch m.AuthKind {
	case AuthAPIKey, AuthCodingPlan, AuthLocalModel:
	default:
		return fmt.Errorf("%w: %q", ErrNonCompliantAuthSource, m.AuthKind)
	}
	m, err := applyMemberPolicy(m)
	if err != nil {
		return err
	}
	r.mu.Lock()
	allowLocal := m.AuthKind == AuthLocalModel || r.allowLoopback
	r.mu.Unlock()
	if err := validateUpstreamBaseURL(m.BaseURL, allowLocal); err != nil {
		return err
	}
	// Persist BEFORE mutating in-memory routing table so DB failures never leave phantom state (P2-15).
	if err := r.persistMember(m); err != nil {
		return err
	}
	key := memberStorageKey(m)
	r.mu.Lock()
	r.members[key] = m
	if r.health[key] == nil {
		r.health[key] = &memberHealth{}
	}
	r.mu.Unlock()
	return nil
}

// RegisterGroup adds or updates a named routing group (tenant-scoped by WorkspaceID).
func (r *Router) RegisterGroup(g RoutingGroup) error {
	g.ID = strings.TrimSpace(g.ID)
	g.WorkspaceID = strings.TrimSpace(g.WorkspaceID)
	if g.ID == "" || len(g.Members) == 0 {
		return errors.New("routing group id and at least one member are required")
	}
	if g.Strategy == "" {
		g.Strategy = StrategyOrder
	}
	if g.StickyTTL <= 0 {
		g.StickyTTL = 5 * time.Minute
	}
	if err := r.persistGroup(g); err != nil {
		return err
	}
	r.mu.Lock()
	r.groups[scopedKey(g.WorkspaceID, g.ID)] = g
	r.mu.Unlock()
	return nil
}

// ListModels returns platform-shared logical group IDs and direct member IDs.
func (r *Router) ListModels() []string { return r.ListModelsForWorkspace("") }

// ListModelsForWorkspace returns models visible to workspaceID (tenant + platform shared).
func (r *Router) ListModelsForWorkspace(workspaceID string) []string {
	ws := strings.TrimSpace(workspaceID)
	r.mu.Lock()
	defer r.mu.Unlock()
	seen := make(map[string]struct{}, len(r.groups)+len(r.members))
	for _, g := range r.groups {
		if g.WorkspaceID == "" || (ws != "" && g.WorkspaceID == ws) {
			seen[g.ID] = struct{}{}
		}
	}
	for _, m := range r.members {
		if m.WorkspaceID == "" || (ws != "" && m.WorkspaceID == ws) {
			seen[m.ID] = struct{}{}
		}
	}
	out := make([]string, 0, len(seen))
	for id := range seen {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// Member returns a platform-shared registered member by ID.
func (r *Router) Member(id string) (UpstreamMember, bool) { return r.MemberForWorkspace("", id) }

// MemberForWorkspace looks up a member visible to workspaceID (tenant overrides platform).
func (r *Router) MemberForWorkspace(workspaceID, id string) (UpstreamMember, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.lookupMemberLocked(strings.TrimSpace(workspaceID), strings.TrimSpace(id))
}

func (r *Router) lookupMemberLocked(ws, id string) (UpstreamMember, bool) {
	if ws != "" {
		if m, ok := r.members[scopedKey(ws, id)]; ok {
			return m, true
		}
	}
	m, ok := r.members[scopedKey("", id)]
	return m, ok
}

func (r *Router) lookupGroupLocked(ws, id string) (RoutingGroup, bool) {
	if ws != "" {
		if g, ok := r.groups[scopedKey(ws, id)]; ok {
			return g, true
		}
	}
	g, ok := r.groups[scopedKey("", id)]
	return g, ok
}

// AllowCandidate evaluates RPM limits OUTSIDE r.mu so external limiters never
// stall routing locks and only the candidate actually being dialed consumes quota (P1-3).
func (r *Router) AllowCandidate(ctx context.Context, m UpstreamMember) bool {
	if m.RPM <= 0 {
		return true
	}
	r.mu.Lock()
	limiter := r.limiter
	r.mu.Unlock()
	if limiter == nil {
		return true
	}
	return limiter.Allow(ctx, "member:"+memberStorageKey(m), m.RPM)
}

// Resolve picks ordered healthy upstream candidates in the platform-shared namespace.
func (r *Router) Resolve(ctx context.Context, req *CanonicalRequest) (RouteResult, error) {
	return r.ResolveForWorkspace(ctx, "", req)
}

// ResolveForWorkspace picks ordered healthy upstream candidates visible to workspaceID.
func (r *Router) ResolveForWorkspace(ctx context.Context, workspaceID string, req *CanonicalRequest) (RouteResult, error) {
	ws := strings.TrimSpace(workspaceID)
	target := strings.TrimSpace(req.Model)

	r.mu.Lock()
	now := r.now()
	group, isGroup := r.lookupGroupLocked(ws, target)
	classifier := r.classifier
	r.mu.Unlock()

	if !isGroup {
		r.mu.Lock()
		defer r.mu.Unlock()
		if m, ok := r.lookupMemberLocked(ws, target); ok {
			if r.isCoolingDownLocked(m, now) {
				return RouteResult{}, ErrNoHealthyCandidate
			}
			return RouteResult{Candidates: []UpstreamMember{m}}, nil
		}
		var matched []UpstreamMember
		for _, m := range r.members {
			if (m.WorkspaceID == "" || (ws != "" && m.WorkspaceID == ws)) && m.Model == target && !r.isCoolingDownLocked(m, now) {
				matched = append(matched, m)
			}
		}
		if len(matched) == 0 {
			return RouteResult{}, fmt.Errorf("%w: %s", ErrModelNotFound, target)
		}
		sort.Slice(matched, func(i, j int) bool { return matched[i].ID < matched[j].ID })
		return RouteResult{Candidates: matched}, nil
	}

	var intentLabel, preferredID string
	if group.IntentRouting && classifier != nil {
		if lastUser := lastUserMessageText(req); lastUser != "" {
			if lbl, tier, err := classifier.ClassifyIntent(ctx, lastUser); err == nil {
				intentLabel = lbl
				switch tier {
				case "fast":
					preferredID = group.FastMemberID
				case "strong":
					preferredID = group.StrongMember
				}
			}
		}
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	candidates := make([]UpstreamMember, 0, len(group.Members))
	for _, mid := range group.Members {
		if m, ok := r.lookupMemberLocked(group.WorkspaceID, mid); ok && !r.isCoolingDownLocked(m, now) {
			candidates = append(candidates, m)
		}
	}
	if len(candidates) == 0 {
		return RouteResult{}, ErrNoHealthyCandidate
	}

	groupKey := scopedKey(group.WorkspaceID, group.ID)
	switch group.Strategy {
	case StrategyRotate:
		idx := r.rotateIdx[groupKey] % len(candidates)
		r.rotateIdx[groupKey]++
		candidates = append(candidates[idx:], candidates[:idx]...)
	case StrategyUsage:
		sort.SliceStable(candidates, func(i, j int) bool {
			hi := r.health[memberStorageKey(candidates[i])]
			hj := r.health[memberStorageKey(candidates[j])]
			var ui, uj int64
			if hi != nil {
				ui = hi.usedCount
			}
			if hj != nil {
				uj = hj.usedCount
			}
			return ui < uj
		})
	case StrategyPace:
		sort.SliceStable(candidates, func(i, j int) bool {
			return paceScore(candidates[i], now) > paceScore(candidates[j], now)
		})
	case StrategySmart:
		sortSmart(candidates, now)
	}
	if preferredID != "" {
		candidates = promoteMember(candidates, preferredID)
	}

	stickyHit := false
	if group.CacheSticky && preferredID == "" {
		if skey := sessionAffinityKey(ws, group.ID, req); skey != "" {
			if bind, ok := r.sticky[skey]; ok && now.Before(bind.expires) {
				if hasMember(candidates, bind.memberID) {
					candidates = promoteMember(candidates, bind.memberID)
					stickyHit = true
				}
			}
		}
	}
	return RouteResult{Candidates: candidates, StickyHit: stickyHit, IntentLabel: intentLabel, GroupID: group.ID}, nil
}

// RecordSuccess resets cooldown, updates usage counter, and refreshes bounded cache affinity.
func (r *Router) RecordSuccess(workspaceID, groupID string, req *CanonicalRequest, m UpstreamMember) {
	ws := strings.TrimSpace(workspaceID)
	key := memberStorageKey(m)
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	if h := r.health[key]; h != nil {
		h.consecutive = 0
		h.cooldownUntil = time.Time{}
		h.usedCount++
	}
	if groupID != "" {
		if g, ok := r.lookupGroupLocked(ws, groupID); ok && g.CacheSticky {
			if skey := sessionAffinityKey(ws, groupID, req); skey != "" {
				if len(r.sticky) >= maxStickyEntries {
					r.pruneStickyLocked(now)
				}
				r.sticky[skey] = stickyBinding{memberKey: key, memberID: m.ID, expires: now.Add(g.StickyTTL)}
			}
		}
	}
}

func (r *Router) pruneStickyLocked(now time.Time) {
	for k, v := range r.sticky {
		if !now.Before(v.expires) {
			delete(r.sticky, k)
		}
	}
	if len(r.sticky) < maxStickyEntries {
		return
	}
	type pair struct {
		k   string
		exp time.Time
	}
	items := make([]pair, 0, len(r.sticky))
	for k, v := range r.sticky {
		items = append(items, pair{k: k, exp: v.expires})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].exp.Before(items[j].exp) })
	drop := len(items) - (maxStickyEntries * 3 / 4)
	for i := 0; i < drop && i < len(items); i++ {
		delete(r.sticky, items[i].k)
	}
}

// RecordFailure places a member on exponential cooldown on 429 or 5xx responses.
func (r *Router) RecordFailure(memberID string, statusCode int, retryAfter time.Duration) {
	r.RecordFailureForWorkspace("", memberID, statusCode, retryAfter)
}

// RecordFailureForWorkspace places a tenant- or platform-scoped member on cooldown.
func (r *Router) RecordFailureForWorkspace(workspaceID, memberID string, statusCode int, retryAfter time.Duration) {
	key := scopedKey(workspaceID, memberID)
	r.mu.Lock()
	defer r.mu.Unlock()
	h := r.health[key]
	if h == nil {
		h = r.health[scopedKey("", memberID)]
	}
	if h == nil || (statusCode != 429 && statusCode < 500 && statusCode != 0) {
		return
	}
	h.consecutive++
	backoff := retryAfter
	if backoff <= 0 {
		shift := min(h.consecutive-1, 5)
		backoff = (5 * time.Second) << shift
	}
	h.cooldownUntil = r.now().Add(backoff)
}

func (r *Router) isCoolingDownLocked(m UpstreamMember, now time.Time) bool {
	if h := r.health[memberStorageKey(m)]; h != nil && now.Before(h.cooldownUntil) {
		return true
	}
	// 额度读数说用完了：冷却到窗口重置（读数过期后自动放开，等读取器刷新）。
	return quotaExhausted(m, now)
}
