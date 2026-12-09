package llmgateway

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"aranea-agents/pkg/loggateway"
)

const (
	stateKeyHMACSecretHex = "hmac_secret_hex"
	storeOpTimeout        = 5 * time.Second
)

// PersistedVirtualKey is the durable record of a VirtualKey.
// Plaintext tokens are NEVER persisted — only TokenHash (SHA-256) and KeyPrefix.
type PersistedVirtualKey struct {
	ID             string
	TokenHash      string
	KeyPrefix      string
	WorkspaceID    string
	TaskID         string
	AgentKey       string
	AllowedModels  []string
	BudgetMicroUSD int64
	SpentMicroUSD  int64
	ExpiresAt      time.Time
	Revoked        bool
	RevokedAt      time.Time
	Purpose        KeyPurpose
}

// PersistenceStore persists llmgateway routing state, virtual keys, and HMAC key material.
type PersistenceStore interface {
	GetState(ctx context.Context, key string) (string, bool, error)
	SetState(ctx context.Context, key, value string) error
	SetStateIfAbsent(ctx context.Context, key, value string) (stored string, err error)
	ListMembers(ctx context.Context) ([]UpstreamMember, error)
	UpsertMember(ctx context.Context, m UpstreamMember) error
	DeleteMember(ctx context.Context, workspaceID, id string) error
	ListGroups(ctx context.Context) ([]RoutingGroup, error)
	UpsertGroup(ctx context.Context, g RoutingGroup) error
	DeleteGroup(ctx context.Context, workspaceID, id string) error
	ListVirtualKeys(ctx context.Context) ([]PersistedVirtualKey, error)
	UpsertVirtualKey(ctx context.Context, k PersistedVirtualKey) error
	AddVirtualKeySpend(ctx context.Context, keyID string, deltaMicroUSD int64) error
	RevokeVirtualKey(ctx context.Context, keyID string, revokedAt time.Time) error
}

// SetStore attaches an optional durable persistence store to Router.
func (r *Router) SetStore(store PersistenceStore) {
	r.mu.Lock()
	r.store = store
	r.mu.Unlock()
}

// UpsertGroup adds or updates a routing group and persists it if a store is configured.
func (r *Router) UpsertGroup(g RoutingGroup) error {
	return r.RegisterGroup(g)
}

// HydrateFromStore loads all persisted upstream members and routing groups into memory.
func (r *Router) HydrateFromStore(ctx context.Context) error {
	r.mu.Lock()
	store := r.store
	r.mu.Unlock()
	if store == nil {
		return nil
	}
	members, err := store.ListMembers(ctx)
	if err != nil {
		return fmt.Errorf("llmgateway hydrate members: %w", err)
	}
	groups, err := store.ListGroups(ctx)
	if err != nil {
		return fmt.Errorf("llmgateway hydrate groups: %w", err)
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	for _, m := range members {
		m.ID = strings.TrimSpace(m.ID)
		m.WorkspaceID = strings.TrimSpace(m.WorkspaceID)
		m.Model = strings.TrimSpace(m.Model)
		m.BaseURL = strings.TrimSpace(m.BaseURL)
		if m.ID == "" || m.Model == "" || m.BaseURL == "" {
			continue
		}
		allowLocal := m.AuthKind == AuthLocalModel || r.allowLoopback
		if validateUpstreamBaseURL(m.BaseURL, allowLocal) != nil {
			continue
		}
		// 用途与个人专属不落库，按凭据类型重新推出；地址配错的旧成员不再加载。
		policed, perr := applyMemberPolicy(m)
		if perr != nil {
			continue
		}
		m = policed
		key := memberStorageKey(m)
		r.members[key] = m
		if r.health[key] == nil {
			r.health[key] = &memberHealth{}
		}
	}
	for _, g := range groups {
		g.ID = strings.TrimSpace(g.ID)
		g.WorkspaceID = strings.TrimSpace(g.WorkspaceID)
		if g.ID == "" || len(g.Members) == 0 {
			continue
		}
		if g.Strategy == "" {
			g.Strategy = StrategyOrder
		}
		if g.StickyTTL <= 0 {
			g.StickyTTL = 5 * time.Minute
		}
		r.groups[scopedKey(g.WorkspaceID, g.ID)] = g
	}
	return nil
}

// PrimaryMemberForGroup returns the primary/strong baseline member for a routing group
// so small-model routing savings can be quantified accurately.
func (r *Router) PrimaryMemberForGroup(workspaceID, groupID string) (UpstreamMember, bool) {
	ws := strings.TrimSpace(workspaceID)
	gid := strings.TrimSpace(groupID)
	if gid == "" {
		return UpstreamMember{}, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	g, ok := r.lookupGroupLocked(ws, gid)
	if !ok {
		return UpstreamMember{}, false
	}
	if strings.TrimSpace(g.StrongMember) != "" {
		if m, mok := r.lookupMemberLocked(g.WorkspaceID, g.StrongMember); mok {
			return m, true
		}
	}
	for _, mid := range g.Members {
		if m, mok := r.lookupMemberLocked(g.WorkspaceID, mid); mok {
			return m, true
		}
	}
	return UpstreamMember{}, false
}

func (r *Router) persistMember(m UpstreamMember) error {
	r.mu.Lock()
	store := r.store
	r.mu.Unlock()
	if store == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), storeOpTimeout)
	defer cancel()
	if err := store.UpsertMember(ctx, m); err != nil {
		return fmt.Errorf("%w: %v", ErrPersistenceFailed, err)
	}
	return nil
}

func (r *Router) persistGroup(g RoutingGroup) error {
	r.mu.Lock()
	store := r.store
	r.mu.Unlock()
	if store == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), storeOpTimeout)
	defer cancel()
	if err := store.UpsertGroup(ctx, g); err != nil {
		return fmt.Errorf("%w: %v", ErrPersistenceFailed, err)
	}
	return nil
}

// SetStore attaches an optional durable persistence store to KeyStore.
func (ks *KeyStore) SetStore(store PersistenceStore) {
	ks.mu.Lock()
	ks.store = store
	ks.mu.Unlock()
}

// RecordSpend atomically adds micro-USD spend to a virtual key and persists the delta.
func (ks *KeyStore) RecordSpend(keyID string, costMicroUSD int64) {
	ks.SettleBudget(keyID, 0, costMicroUSD)
}

// HydrateFromStore restores the HMAC signing secret (or persists the active one)
// and reloads all persisted virtual keys into memory without exposing plaintext tokens.
func (ks *KeyStore) HydrateFromStore(ctx context.Context) error {
	ks.mu.Lock()
	store := ks.store
	currentSecret := append([]byte(nil), ks.secret...)
	ks.mu.Unlock()
	if store == nil {
		return nil
	}

	rawHex, found, err := store.GetState(ctx, stateKeyHMACSecretHex)
	if err != nil {
		return fmt.Errorf("llmgateway hydrate hmac secret: %w", err)
	}
	if found && strings.TrimSpace(rawHex) != "" {
		decoded, decErr := hex.DecodeString(strings.TrimSpace(rawHex))
		if decErr != nil || len(decoded) < 16 {
			return errors.New("llmgateway persisted hmac secret is corrupted")
		}
		ks.mu.Lock()
		ks.secret = decoded
		ks.mu.Unlock()
	} else if len(currentSecret) > 0 {
		storedHex, setErr := store.SetStateIfAbsent(ctx, stateKeyHMACSecretHex, hex.EncodeToString(currentSecret))
		if setErr != nil {
			return fmt.Errorf("llmgateway persist hmac secret: %w", setErr)
		}
		decoded, decErr := hex.DecodeString(strings.TrimSpace(storedHex))
		if decErr != nil || len(decoded) < 16 {
			return errors.New("llmgateway persisted hmac secret is corrupted")
		}
		ks.mu.Lock()
		ks.secret = decoded
		ks.mu.Unlock()
	}

	records, err := store.ListVirtualKeys(ctx)
	if err != nil {
		return fmt.Errorf("llmgateway hydrate virtual keys: %w", err)
	}
	ks.mu.Lock()
	defer ks.mu.Unlock()
	for _, rec := range records {
		if rec.ID == "" || rec.TokenHash == "" {
			continue
		}
		var preservedReserved int64
		if existing := ks.byID[rec.ID]; existing != nil {
			preservedReserved = existing.ReservedMicroUSD
		}
		vk := &VirtualKey{
			ID:               rec.ID,
			KeyPrefix:        rec.KeyPrefix,
			WorkspaceID:      rec.WorkspaceID,
			TaskID:           rec.TaskID,
			AgentKey:         rec.AgentKey,
			AllowedModels:    append([]string(nil), rec.AllowedModels...),
			BudgetMicroUSD:   rec.BudgetMicroUSD,
			SpentMicroUSD:    rec.SpentMicroUSD,
			ReservedMicroUSD: preservedReserved,
			ExpiresAt:        rec.ExpiresAt,
			Revoked:          rec.Revoked,
			RevokedAt:        rec.RevokedAt,
			Purpose:          rec.Purpose,
			tokenHash:        rec.TokenHash,
		}
		ks.byID[rec.ID] = vk
		ks.byHash[rec.TokenHash] = vk
	}
	return nil
}

func (ks *KeyStore) persistKey(vk *VirtualKey) error {
	ks.mu.Lock()
	store := ks.store
	ks.mu.Unlock()
	if store == nil || vk == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), storeOpTimeout)
	defer cancel()
	if err := store.UpsertVirtualKey(ctx, PersistedVirtualKey{
		ID:             vk.ID,
		TokenHash:      vk.tokenHash,
		KeyPrefix:      vk.KeyPrefix,
		WorkspaceID:    vk.WorkspaceID,
		TaskID:         vk.TaskID,
		AgentKey:       vk.AgentKey,
		AllowedModels:  append([]string(nil), vk.AllowedModels...),
		BudgetMicroUSD: vk.BudgetMicroUSD,
		SpentMicroUSD:  vk.SpentMicroUSD,
		ExpiresAt:      vk.ExpiresAt,
		Revoked:        vk.Revoked,
		RevokedAt:      vk.RevokedAt,
		Purpose:        vk.Purpose,
	}); err != nil {
		return fmt.Errorf("%w: %v", ErrPersistenceFailed, err)
	}
	return nil
}

func (ks *KeyStore) persistSpend(keyID string, deltaMicroUSD int64) {
	if deltaMicroUSD <= 0 || strings.TrimSpace(keyID) == "" {
		return
	}
	ks.mu.Lock()
	store := ks.store
	lg := ks.lg
	ks.mu.Unlock()
	if store == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), storeOpTimeout)
	defer cancel()
	if err := store.AddVirtualKeySpend(ctx, keyID, deltaMicroUSD); err != nil && lg != nil {
		lg.Warn("llmgateway persist virtual key spend failed",
			loggateway.Str("key_id", keyID),
			loggateway.Int64("delta_micro_usd", deltaMicroUSD),
			loggateway.Err(err))
	}
}

func (ks *KeyStore) persistRevoke(keyID string, revokedAt time.Time) error {
	if strings.TrimSpace(keyID) == "" {
		return nil
	}
	ks.mu.Lock()
	store := ks.store
	lg := ks.lg
	ks.mu.Unlock()
	if store == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), storeOpTimeout)
	defer cancel()
	if err := store.RevokeVirtualKey(ctx, keyID, revokedAt); err != nil {
		if lg != nil {
			lg.Warn("llmgateway persist virtual key revoke failed",
				loggateway.Str("key_id", keyID),
				loggateway.Err(err))
		}
		return err
	}
	return nil
}

// HydrateFromStore binds store to both Router and KeyStore and loads all persisted state.
func (g *Gateway) HydrateFromStore(ctx context.Context, store PersistenceStore) error {
	if g == nil || store == nil {
		return nil
	}
	g.router.SetStore(store)
	g.keys.SetStore(store)
	if err := g.router.HydrateFromStore(ctx); err != nil {
		return err
	}
	return g.keys.HydrateFromStore(ctx)
}

func keyDisplayPrefix(token string) string {
	const prefixLen = 15 // "arn-gw-" + first 8 hex chars of key ID
	if len(token) <= prefixLen {
		return token
	}
	return token[:prefixLen]
}
