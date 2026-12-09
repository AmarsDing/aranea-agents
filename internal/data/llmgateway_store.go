package data

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"aranea-agents/internal/llmgateway"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/auth"
)

const (
	llmgwEncPrefix = "enc:"
	llmgwRawPrefix = "raw:"
)

// LLMGatewaySecretCodec encrypts/decrypts gateway secrets at rest (satisfied by *biz.CredentialCrypto).
type LLMGatewaySecretCodec interface {
	EncryptSecret(ctx context.Context, plain string) (string, error)
	DecryptSecret(ctx context.Context, enc string) (string, error)
}

type llmGatewayStore struct {
	data  *Data
	codec LLMGatewaySecretCodec
}

var _ llmgateway.PersistenceStore = (*llmGatewayStore)(nil)

// NewLLMGatewayStore creates a PostgreSQL-backed llmgateway.PersistenceStore.
// codec is optional; when non-nil, upstream API keys and HMAC secret state are encrypted at rest.
func NewLLMGatewayStore(d *Data, codec LLMGatewaySecretCodec) llmgateway.PersistenceStore {
	if d == nil {
		return nil
	}
	return &llmGatewayStore{data: d, codec: codec}
}

func (s *llmGatewayStore) seal(ctx context.Context, plain string) (string, error) {
	plain = strings.TrimSpace(plain)
	if plain == "" {
		return "", nil
	}
	if s.codec != nil {
		enc, err := s.codec.EncryptSecret(ctx, plain)
		if err != nil {
			return "", err
		}
		return llmgwEncPrefix + enc, nil
	}
	if !auth.DevOrTestEnv() {
		return "", apierror.FailedPrecondition("LLMGATEWAY", "credential codec required to persist gateway secrets outside dev/test environments")
	}
	return llmgwRawPrefix + plain, nil
}

func (s *llmGatewayStore) open(ctx context.Context, stored string) (string, error) {
	stored = strings.TrimSpace(stored)
	if stored == "" {
		return "", nil
	}
	if strings.HasPrefix(stored, llmgwEncPrefix) {
		if s.codec == nil {
			return "", apierror.Internal("LLMGATEWAY", "credential codec required to decrypt stored gateway secret")
		}
		return s.codec.DecryptSecret(ctx, strings.TrimPrefix(stored, llmgwEncPrefix))
	}
	return strings.TrimPrefix(stored, llmgwRawPrefix), nil
}

func (s *llmGatewayStore) GetState(ctx context.Context, key string) (string, bool, error) {
	db := s.data.RWDB().ReadDB(ctx)
	if db == nil {
		return "", false, apierror.Internal("LLMGATEWAY", "repository unavailable")
	}
	rows, err := db.QueryContext(ctx, s.data.Dialect().RenumberPlaceholders(
		`SELECT "value" FROM llmgateway_state WHERE "key" = ?`), key)
	if err != nil {
		return "", false, entErrToBizErr(err, "LLMGATEWAY")
	}
	defer rows.Close()
	if !rows.Next() {
		return "", false, entErrToBizErr(rows.Err(), "LLMGATEWAY")
	}
	var raw string
	if err := rows.Scan(&raw); err != nil {
		return "", false, entErrToBizErr(err, "LLMGATEWAY")
	}
	val, err := s.open(ctx, raw)
	if err != nil {
		return "", false, err
	}
	return val, true, nil
}

func (s *llmGatewayStore) SetState(ctx context.Context, key, value string) error {
	db := s.data.RWDB().WriteDB(ctx)
	if db == nil {
		return apierror.Internal("LLMGATEWAY", "repository unavailable")
	}
	sealed, err := s.seal(ctx, value)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, s.data.Dialect().RenumberPlaceholders(`
		INSERT INTO llmgateway_state ("key", "value", "updated_at")
		VALUES (?, ?, NOW())
		ON CONFLICT ("key") DO UPDATE SET "value" = EXCLUDED."value", "updated_at" = NOW()`),
		key, sealed)
	return entErrToBizErr(err, "LLMGATEWAY")
}

func (s *llmGatewayStore) SetStateIfAbsent(ctx context.Context, key, value string) (string, error) {
	db := s.data.RWDB().WriteDB(ctx)
	if db == nil {
		return "", apierror.Internal("LLMGATEWAY", "repository unavailable")
	}
	sealed, err := s.seal(ctx, value)
	if err != nil {
		return "", err
	}
	_, err = db.ExecContext(ctx, s.data.Dialect().RenumberPlaceholders(`
		INSERT INTO llmgateway_state ("key", "value", "updated_at")
		VALUES (?, ?, NOW())
		ON CONFLICT ("key") DO NOTHING`),
		key, sealed)
	if err != nil {
		return "", entErrToBizErr(err, "LLMGATEWAY")
	}
	rows, err := db.QueryContext(ctx, s.data.Dialect().RenumberPlaceholders(
		`SELECT "value" FROM llmgateway_state WHERE "key" = ?`), key)
	if err != nil {
		return "", entErrToBizErr(err, "LLMGATEWAY")
	}
	defer rows.Close()
	if !rows.Next() {
		if rerr := rows.Err(); rerr != nil {
			return "", entErrToBizErr(rerr, "LLMGATEWAY")
		}
		return "", apierror.Internal("LLMGATEWAY", "state key missing after SetStateIfAbsent")
	}
	var raw string
	if err := rows.Scan(&raw); err != nil {
		return "", entErrToBizErr(err, "LLMGATEWAY")
	}
	return s.open(ctx, raw)
}

func (s *llmGatewayStore) ListMembers(ctx context.Context) ([]llmgateway.UpstreamMember, error) {
	db := s.data.RWDB().ReadDB(ctx)
	if db == nil {
		return nil, apierror.Internal("LLMGATEWAY", "repository unavailable")
	}
	rows, err := db.QueryContext(ctx, `
		SELECT "workspace_id", "id", "provider_name", "protocol", "base_url", "api_key_enc",
		       "model", "auth_kind", "unredacted", "rpm", "remaining_ratio", "window_reset_at", "pricing_json"
		FROM llmgateway_members ORDER BY "workspace_id", "id"`)
	if err != nil {
		return nil, entErrToBizErr(err, "LLMGATEWAY")
	}
	defer rows.Close()

	var out []llmgateway.UpstreamMember
	for rows.Next() {
		var m llmgateway.UpstreamMember
		var proto, authKind, keyEnc, pricingJSON string
		var resetAt sql.NullTime
		if err := rows.Scan(
			&m.WorkspaceID, &m.ID, &m.ProviderName, &proto, &m.BaseURL, &keyEnc,
			&m.Model, &authKind, &m.Unredacted, &m.RPM, &m.RemainingRatio, &resetAt, &pricingJSON,
		); err != nil {
			return nil, entErrToBizErr(err, "LLMGATEWAY")
		}
		m.Protocol = llmgateway.Protocol(proto)
		m.AuthKind = llmgateway.AuthSourceKind(authKind)
		if resetAt.Valid {
			m.WindowResetAt = resetAt.Time
		}
		if keyEnc != "" {
			plain, decErr := s.open(ctx, keyEnc)
			if decErr != nil {
				return nil, decErr
			}
			m.APIKey = plain
		}
		if strings.TrimSpace(pricingJSON) != "" {
			_ = json.Unmarshal([]byte(pricingJSON), &m.Pricing)
		}
		out = append(out, m)
	}
	return out, entErrToBizErr(rows.Err(), "LLMGATEWAY")
}

func (s *llmGatewayStore) UpsertMember(ctx context.Context, m llmgateway.UpstreamMember) error {
	db := s.data.RWDB().WriteDB(ctx)
	if db == nil {
		return apierror.Internal("LLMGATEWAY", "repository unavailable")
	}
	keyEnc, err := s.seal(ctx, m.APIKey)
	if err != nil {
		return err
	}
	pricingBytes, err := json.Marshal(m.Pricing)
	if err != nil {
		return err
	}
	var resetAt any
	if !m.WindowResetAt.IsZero() {
		resetAt = m.WindowResetAt.UTC()
	}
	_, err = db.ExecContext(ctx, s.data.Dialect().RenumberPlaceholders(`
		INSERT INTO llmgateway_members (
			"workspace_id", "id", "provider_name", "protocol", "base_url", "api_key_enc",
			"model", "auth_kind", "unredacted", "rpm", "remaining_ratio", "window_reset_at",
			"pricing_json", "created_at", "updated_at"
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NOW(), NOW())
		ON CONFLICT ("workspace_id", "id") DO UPDATE SET
			"provider_name" = EXCLUDED."provider_name",
			"protocol" = EXCLUDED."protocol",
			"base_url" = EXCLUDED."base_url",
			"api_key_enc" = EXCLUDED."api_key_enc",
			"model" = EXCLUDED."model",
			"auth_kind" = EXCLUDED."auth_kind",
			"unredacted" = EXCLUDED."unredacted",
			"rpm" = EXCLUDED."rpm",
			"remaining_ratio" = EXCLUDED."remaining_ratio",
			"window_reset_at" = EXCLUDED."window_reset_at",
			"pricing_json" = EXCLUDED."pricing_json",
			"updated_at" = NOW()`),
		m.WorkspaceID, m.ID, m.ProviderName, string(m.Protocol), m.BaseURL, keyEnc,
		m.Model, string(m.AuthKind), m.Unredacted, m.RPM, m.RemainingRatio, resetAt, string(pricingBytes))
	return entErrToBizErr(err, "LLMGATEWAY")
}

func (s *llmGatewayStore) DeleteMember(ctx context.Context, workspaceID, id string) error {
	db := s.data.RWDB().WriteDB(ctx)
	if db == nil {
		return apierror.Internal("LLMGATEWAY", "repository unavailable")
	}
	_, err := db.ExecContext(ctx, s.data.Dialect().RenumberPlaceholders(
		`DELETE FROM llmgateway_members WHERE "workspace_id" = ? AND "id" = ?`), workspaceID, id)
	return entErrToBizErr(err, "LLMGATEWAY")
}

func (s *llmGatewayStore) ListGroups(ctx context.Context) ([]llmgateway.RoutingGroup, error) {
	db := s.data.RWDB().ReadDB(ctx)
	if db == nil {
		return nil, apierror.Internal("LLMGATEWAY", "repository unavailable")
	}
	rows, err := db.QueryContext(ctx, `
		SELECT "workspace_id", "id", "strategy", "members_json", "cache_sticky",
		       "sticky_ttl_ms", "intent_routing", "fast_member_id", "strong_member_id"
		FROM llmgateway_groups ORDER BY "workspace_id", "id"`)
	if err != nil {
		return nil, entErrToBizErr(err, "LLMGATEWAY")
	}
	defer rows.Close()

	var out []llmgateway.RoutingGroup
	for rows.Next() {
		var g llmgateway.RoutingGroup
		var strategy, membersJSON string
		var stickyMs int64
		if err := rows.Scan(
			&g.WorkspaceID, &g.ID, &strategy, &membersJSON, &g.CacheSticky,
			&stickyMs, &g.IntentRouting, &g.FastMemberID, &g.StrongMember,
		); err != nil {
			return nil, entErrToBizErr(err, "LLMGATEWAY")
		}
		g.Strategy = llmgateway.RoutingStrategy(strategy)
		g.StickyTTL = time.Duration(stickyMs) * time.Millisecond
		if strings.TrimSpace(membersJSON) != "" {
			_ = json.Unmarshal([]byte(membersJSON), &g.Members)
		}
		out = append(out, g)
	}
	return out, entErrToBizErr(rows.Err(), "LLMGATEWAY")
}

func (s *llmGatewayStore) UpsertGroup(ctx context.Context, g llmgateway.RoutingGroup) error {
	db := s.data.RWDB().WriteDB(ctx)
	if db == nil {
		return apierror.Internal("LLMGATEWAY", "repository unavailable")
	}
	membersBytes, err := json.Marshal(g.Members)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, s.data.Dialect().RenumberPlaceholders(`
		INSERT INTO llmgateway_groups (
			"workspace_id", "id", "strategy", "members_json", "cache_sticky",
			"sticky_ttl_ms", "intent_routing", "fast_member_id", "strong_member_id",
			"created_at", "updated_at"
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, NOW(), NOW())
		ON CONFLICT ("workspace_id", "id") DO UPDATE SET
			"strategy" = EXCLUDED."strategy",
			"members_json" = EXCLUDED."members_json",
			"cache_sticky" = EXCLUDED."cache_sticky",
			"sticky_ttl_ms" = EXCLUDED."sticky_ttl_ms",
			"intent_routing" = EXCLUDED."intent_routing",
			"fast_member_id" = EXCLUDED."fast_member_id",
			"strong_member_id" = EXCLUDED."strong_member_id",
			"updated_at" = NOW()`),
		g.WorkspaceID, g.ID, string(g.Strategy), string(membersBytes), g.CacheSticky,
		g.StickyTTL.Milliseconds(), g.IntentRouting, g.FastMemberID, g.StrongMember)
	return entErrToBizErr(err, "LLMGATEWAY")
}

func (s *llmGatewayStore) DeleteGroup(ctx context.Context, workspaceID, id string) error {
	db := s.data.RWDB().WriteDB(ctx)
	if db == nil {
		return apierror.Internal("LLMGATEWAY", "repository unavailable")
	}
	_, err := db.ExecContext(ctx, s.data.Dialect().RenumberPlaceholders(
		`DELETE FROM llmgateway_groups WHERE "workspace_id" = ? AND "id" = ?`), workspaceID, id)
	return entErrToBizErr(err, "LLMGATEWAY")
}

func (s *llmGatewayStore) ListVirtualKeys(ctx context.Context) ([]llmgateway.PersistedVirtualKey, error) {
	db := s.data.RWDB().ReadDB(ctx)
	if db == nil {
		return nil, apierror.Internal("LLMGATEWAY", "repository unavailable")
	}
	rows, err := db.QueryContext(ctx, `
		SELECT "id", "token_hash", "key_prefix", "workspace_id", "task_id", "agent_key",
		       "allowed_models_json", "budget_micro_usd", "spent_micro_usd",
		       "expires_at", "revoked", "revoked_at", "purpose"
		FROM llmgateway_virtual_keys ORDER BY "created_at" ASC`)
	if err != nil {
		return nil, entErrToBizErr(err, "LLMGATEWAY")
	}
	defer rows.Close()

	var out []llmgateway.PersistedVirtualKey
	for rows.Next() {
		var rec llmgateway.PersistedVirtualKey
		var allowedJSON, purpose string
		var expiresAt, revokedAt sql.NullTime
		if err := rows.Scan(
			&rec.ID, &rec.TokenHash, &rec.KeyPrefix, &rec.WorkspaceID, &rec.TaskID, &rec.AgentKey,
			&allowedJSON, &rec.BudgetMicroUSD, &rec.SpentMicroUSD, &expiresAt, &rec.Revoked, &revokedAt, &purpose,
		); err != nil {
			return nil, entErrToBizErr(err, "LLMGATEWAY")
		}
		rec.Purpose = llmgateway.KeyPurpose(purpose)
		if expiresAt.Valid {
			rec.ExpiresAt = expiresAt.Time
		}
		if revokedAt.Valid {
			rec.RevokedAt = revokedAt.Time
		}
		if strings.TrimSpace(allowedJSON) != "" {
			_ = json.Unmarshal([]byte(allowedJSON), &rec.AllowedModels)
		}
		out = append(out, rec)
	}
	return out, entErrToBizErr(rows.Err(), "LLMGATEWAY")
}

func (s *llmGatewayStore) UpsertVirtualKey(ctx context.Context, k llmgateway.PersistedVirtualKey) error {
	db := s.data.RWDB().WriteDB(ctx)
	if db == nil {
		return apierror.Internal("LLMGATEWAY", "repository unavailable")
	}
	allowedBytes, err := json.Marshal(k.AllowedModels)
	if err != nil {
		return err
	}
	var expiresAt, revokedAt any
	if !k.ExpiresAt.IsZero() {
		expiresAt = k.ExpiresAt.UTC()
	}
	if !k.RevokedAt.IsZero() {
		revokedAt = k.RevokedAt.UTC()
	}
	_, err = db.ExecContext(ctx, s.data.Dialect().RenumberPlaceholders(`
		INSERT INTO llmgateway_virtual_keys (
			"id", "token_hash", "key_prefix", "workspace_id", "task_id", "agent_key",
			"allowed_models_json", "budget_micro_usd", "spent_micro_usd",
			"expires_at", "revoked", "revoked_at", "purpose", "created_at", "updated_at"
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NOW(), NOW())
		ON CONFLICT ("id") DO UPDATE SET
			"allowed_models_json" = EXCLUDED."allowed_models_json",
			"budget_micro_usd" = EXCLUDED."budget_micro_usd",
			"spent_micro_usd" = EXCLUDED."spent_micro_usd",
			"expires_at" = EXCLUDED."expires_at",
			"revoked" = EXCLUDED."revoked",
			"revoked_at" = EXCLUDED."revoked_at",
			"updated_at" = NOW()`),
		k.ID, k.TokenHash, k.KeyPrefix, k.WorkspaceID, k.TaskID, k.AgentKey,
		string(allowedBytes), k.BudgetMicroUSD, k.SpentMicroUSD, expiresAt, k.Revoked, revokedAt, string(k.Purpose))
	return entErrToBizErr(err, "LLMGATEWAY")
}

func (s *llmGatewayStore) AddVirtualKeySpend(ctx context.Context, keyID string, deltaMicroUSD int64) error {
	db := s.data.RWDB().WriteDB(ctx)
	if db == nil {
		return apierror.Internal("LLMGATEWAY", "repository unavailable")
	}
	_, err := db.ExecContext(ctx, s.data.Dialect().RenumberPlaceholders(`
		UPDATE llmgateway_virtual_keys
		SET "spent_micro_usd" = "spent_micro_usd" + ?, "updated_at" = NOW()
		WHERE "id" = ?`), deltaMicroUSD, keyID)
	return entErrToBizErr(err, "LLMGATEWAY")
}

func (s *llmGatewayStore) RevokeVirtualKey(ctx context.Context, keyID string, revokedAt time.Time) error {
	db := s.data.RWDB().WriteDB(ctx)
	if db == nil {
		return apierror.Internal("LLMGATEWAY", "repository unavailable")
	}
	if revokedAt.IsZero() {
		revokedAt = time.Now().UTC()
	}
	_, err := db.ExecContext(ctx, s.data.Dialect().RenumberPlaceholders(`
		UPDATE llmgateway_virtual_keys
		SET "revoked" = TRUE, "revoked_at" = ?, "updated_at" = NOW()
		WHERE "id" = ?`), revokedAt.UTC(), keyID)
	return entErrToBizErr(err, "LLMGATEWAY")
}
