package llmgateway

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"aranea-agents/pkg/loggateway"
)

var (
	// ErrInvalidGatewayKey indicates a missing, malformed, revoked, or expired virtual key.
	ErrInvalidGatewayKey = errors.New("invalid or expired gateway key")
	// ErrModelForbidden indicates the virtual key is not permitted to invoke the requested model.
	ErrModelForbidden = errors.New("model not allowed for this gateway key")
	// ErrBudgetExceeded indicates the virtual key exhausted its micro-USD budget cap.
	ErrBudgetExceeded = errors.New("gateway key budget exceeded")
)

const (
	keyStorePruneThreshold = 1024
	keyStoreRetainAfter    = time.Hour
)

// VirtualKey binds a short-lived scoped API token to an Aranea workspace, task,
// or coding CLI session with model ACL and micro-USD hard budget ceiling (<=15 fields).
type VirtualKey struct {
	ID               string     `json:"id"`
	KeyPrefix        string     `json:"key_prefix,omitempty"`
	Token            string     `json:"-"` // issued once; never echoed back after creation
	WorkspaceID      string     `json:"workspace_id"`
	TaskID           string     `json:"task_id,omitempty"`
	AgentKey         string     `json:"agent_key,omitempty"`
	AllowedModels    []string   `json:"allowed_models,omitempty"` // empty = all registered models
	BudgetMicroUSD   int64      `json:"budget_micro_usd,omitempty"`
	SpentMicroUSD    int64      `json:"spent_micro_usd"`
	ReservedMicroUSD int64      `json:"reserved_micro_usd,omitempty"`
	ExpiresAt        time.Time  `json:"expires_at,omitempty"`
	Revoked          bool       `json:"revoked"`
	RevokedAt        time.Time  `json:"revoked_at,omitempty"`
	Purpose          KeyPurpose `json:"purpose,omitempty"` // 替谁调用：平台 / 编码工具 / 局域网（决定能用哪些成员）
	tokenHash        string
}

// KeyStore issues, verifies, atomically reserves/meters, and revokes virtual gateway keys.
type KeyStore struct {
	mu     sync.Mutex
	secret []byte
	byHash map[string]*VirtualKey
	byID   map[string]*VirtualKey
	store  PersistenceStore
	lg     loggateway.Logger
	now    func() time.Time
}

// NewKeyStore constructs a KeyStore with an HMAC signing key (random if empty).
func NewKeyStore(secret []byte) *KeyStore {
	if len(secret) == 0 {
		secret = make([]byte, 32)
		_, _ = rand.Read(secret)
	}
	return &KeyStore{
		secret: append([]byte(nil), secret...),
		byHash: make(map[string]*VirtualKey),
		byID:   make(map[string]*VirtualKey),
		lg:     loggateway.NewNoop(),
		now:    time.Now,
	}
}

// SetLogger attaches a structured logger to KeyStore for persistence diagnostics.
func (ks *KeyStore) SetLogger(lg loggateway.Logger) {
	if ks == nil {
		return
	}
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	ks.mu.Lock()
	ks.lg = lg.With(loggateway.Domain("llmgateway"))
	ks.mu.Unlock()
}

// Issue creates a scoped virtual gateway key (`arn-gw-<id>-<mac>`) for aranea's own agents.
func (ks *KeyStore) Issue(workspaceID, taskID, agentKey string, allowedModels []string, budgetMicroUSD int64, ttl time.Duration) (*VirtualKey, error) {
	return ks.IssueFor(PurposePlatform, workspaceID, taskID, agentKey, allowedModels, budgetMicroUSD, ttl)
}

// IssueFor 发一把带用途的虚拟密钥：用途决定能不能用编码套餐与个人套餐（见 memberAllowedFor）。
func (ks *KeyStore) IssueFor(purpose KeyPurpose, workspaceID, taskID, agentKey string, allowedModels []string, budgetMicroUSD int64, ttl time.Duration) (*VirtualKey, error) {
	switch purpose {
	case PurposePlatform, PurposeCodingCLI, PurposeLAN:
	default:
		return nil, fmt.Errorf("unknown key purpose %q", purpose)
	}
	if strings.TrimSpace(workspaceID) == "" {
		return nil, errors.New("workspace_id is required")
	}
	var rnd [12]byte
	_, _ = rand.Read(rnd[:])
	id := hex.EncodeToString(rnd[:])
	ks.mu.Lock()
	secret := append([]byte(nil), ks.secret...)
	now := ks.now()
	ks.mu.Unlock()
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(id + "|" + workspaceID + "|" + taskID + "|" + agentKey))
	sig := hex.EncodeToString(mac.Sum(nil))[:24]
	token := fmt.Sprintf("arn-gw-%s-%s", id, sig)

	var exp time.Time
	if ttl > 0 {
		exp = now.Add(ttl)
	}
	hash := tokenHash(token)
	vk := &VirtualKey{
		ID:             id,
		KeyPrefix:      keyDisplayPrefix(token),
		Token:          token,
		WorkspaceID:    workspaceID,
		TaskID:         taskID,
		AgentKey:       agentKey,
		AllowedModels:  append([]string(nil), allowedModels...),
		BudgetMicroUSD: budgetMicroUSD,
		ExpiresAt:      exp,
		Purpose:        purpose,
		tokenHash:      hash,
	}
	if err := ks.persistKey(vk); err != nil {
		return nil, err
	}
	ks.mu.Lock()
	if len(ks.byID) >= keyStorePruneThreshold {
		ks.pruneLocked(now)
	}
	ks.byHash[hash] = vk
	ks.byID[id] = vk
	ks.mu.Unlock()
	cp := *vk
	cp.tokenHash = ""
	return &cp, nil
}

func (ks *KeyStore) pruneLocked(now time.Time) {
	cutoff := now.Add(-keyStoreRetainAfter)
	for id, vk := range ks.byID {
		expired := !vk.ExpiresAt.IsZero() && vk.ExpiresAt.Before(cutoff)
		revoked := vk.Revoked && !vk.RevokedAt.IsZero() && vk.RevokedAt.Before(cutoff)
		if expired || revoked {
			delete(ks.byID, id)
			delete(ks.byHash, vk.tokenHash)
		}
	}
}

// Authenticate validates a bearer/x-api-key token and checks expiration/revocation.
func (ks *KeyStore) Authenticate(token string) (*VirtualKey, error) {
	token = strings.TrimSpace(token)
	if !strings.HasPrefix(token, "arn-gw-") {
		return nil, ErrInvalidGatewayKey
	}
	ks.mu.Lock()
	defer ks.mu.Unlock()
	vk, ok := ks.byHash[tokenHash(token)]
	if !ok || vk.Revoked {
		return nil, ErrInvalidGatewayKey
	}
	if !vk.ExpiresAt.IsZero() && ks.now().After(vk.ExpiresAt) {
		return nil, ErrInvalidGatewayKey
	}
	cp := *vk
	cp.Token = ""
	cp.tokenHash = ""
	return &cp, nil
}

// CheckAccess validates model ACL and remaining budget before routing a request.
func (ks *KeyStore) CheckAccess(vk *VirtualKey, requestedModel string) error {
	if vk == nil {
		return ErrInvalidGatewayKey
	}
	if len(vk.AllowedModels) > 0 {
		allowed := false
		for _, pat := range vk.AllowedModels {
			if pat == "*" || pat == requestedModel || (strings.HasSuffix(pat, "*") && strings.HasPrefix(requestedModel, strings.TrimSuffix(pat, "*"))) {
				allowed = true
				break
			}
		}
		if !allowed {
			return fmt.Errorf("%w: %s", ErrModelForbidden, requestedModel)
		}
	}
	if vk.BudgetMicroUSD > 0 {
		ks.mu.Lock()
		live := ks.byID[vk.ID]
		used := int64(0)
		if live != nil {
			used = live.SpentMicroUSD + live.ReservedMicroUSD
		}
		ks.mu.Unlock()
		if used >= vk.BudgetMicroUSD {
			return ErrBudgetExceeded
		}
	}
	return nil
}

// ReserveBudget atomically reserves estimated micro-USD spend to prevent concurrent
// requests from bypassing the hard budget cap (closes TOCTOU race, P1-5).
func (ks *KeyStore) ReserveBudget(keyID string, estMicroUSD int64) error {
	if keyID == "" {
		return ErrInvalidGatewayKey
	}
	if estMicroUSD < 0 {
		estMicroUSD = 0
	}
	ks.mu.Lock()
	defer ks.mu.Unlock()
	vk := ks.byID[keyID]
	if vk == nil || vk.Revoked {
		return ErrInvalidGatewayKey
	}
	if vk.BudgetMicroUSD <= 0 {
		return nil
	}
	if vk.SpentMicroUSD+vk.ReservedMicroUSD >= vk.BudgetMicroUSD {
		return ErrBudgetExceeded
	}
	vk.ReservedMicroUSD += estMicroUSD
	return nil
}

// SettleBudget releases the reservation and charges actual micro-USD cost atomically.
func (ks *KeyStore) SettleBudget(keyID string, reservedMicroUSD, actualMicroUSD int64) {
	if keyID == "" {
		return
	}
	var charged int64
	ks.mu.Lock()
	if vk := ks.byID[keyID]; vk != nil {
		if reservedMicroUSD > 0 {
			vk.ReservedMicroUSD -= reservedMicroUSD
			if vk.ReservedMicroUSD < 0 {
				vk.ReservedMicroUSD = 0
			}
		}
		if actualMicroUSD > 0 {
			vk.SpentMicroUSD += actualMicroUSD
			charged = actualMicroUSD
		}
	}
	ks.mu.Unlock()
	if charged > 0 {
		ks.persistSpend(keyID, charged)
	}
}

// Charge atomically adds micro-USD spend to a virtual key.
func (ks *KeyStore) Charge(keyID string, costMicroUSD int64) {
	ks.SettleBudget(keyID, 0, costMicroUSD)
}

// Revoke invalidates a virtual key by ID. When a durable PersistenceStore is attached,
// revocation is persisted BEFORE mutating in-memory state (fail-closed on store error).
func (ks *KeyStore) Revoke(keyID string) error {
	keyID = strings.TrimSpace(keyID)
	if keyID == "" {
		return nil
	}
	ks.mu.Lock()
	vk := ks.byID[keyID]
	revokedAt := ks.now()
	hasStore := ks.store != nil
	ks.mu.Unlock()
	if vk == nil && !hasStore {
		return nil
	}
	if err := ks.persistRevoke(keyID, revokedAt); err != nil {
		return err
	}
	ks.mu.Lock()
	if live := ks.byID[keyID]; live != nil {
		live.Revoked = true
		live.RevokedAt = revokedAt
	}
	ks.mu.Unlock()
	return nil
}

// FleetGatewayEnv produces standard environment variables so any external coding
// CLI launched by Fleet or AgentBridge routes cleanly through Aranea's gateway.
func FleetGatewayEnv(gatewayBaseURL, virtualToken string) []string {
	base := strings.TrimRight(strings.TrimSpace(gatewayBaseURL), "/")
	if base == "" || strings.TrimSpace(virtualToken) == "" {
		return nil
	}
	return []string{
		"OPENAI_BASE_URL=" + base + "/gw/v1",
		"OPENAI_API_KEY=" + virtualToken,
		"ANTHROPIC_BASE_URL=" + base + "/gw",
		"ANTHROPIC_API_KEY=" + virtualToken,
		"GOOGLE_GEMINI_BASE_URL=" + base + "/gw",
		"GEMINI_API_KEY=" + virtualToken,
	}
}

func tokenHash(tok string) string {
	sum := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(sum[:])
}
