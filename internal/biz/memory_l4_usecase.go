package biz

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"aranea-agents/pkg/loggateway"
)

var (
	l4NamePattern              = regexp.MustCompile(`(?i)(?:my name is|I(?:'m| am) called)\s+([A-Za-z][A-Za-z0-9_-]*(?:\s+[A-Za-z][A-Za-z0-9_-]*)?)`)
	l4PreferencePattern        = regexp.MustCompile(`(?i)I\s+(?:prefer|like|love)\s+([^.!?\n]{2,120})`)
	l4ChineseNamePattern       = regexp.MustCompile(`(?:我叫|我的名字是)\s*([^\s,.，。!！?？]{1,20})(?:[，。,.!！?？\s]|$)`)
	l4ChinesePreferencePattern = regexp.MustCompile(`(?:我喜欢|我偏好|我偏爱|我爱吃|我爱喝|我爱看|我爱听)\s*([^.!?\n，。！？]{2,80})`)
)

const (
	l4ConflictMeta = `{"source":"auto_memory","conflict":true}`
	l4CascadeMeta  = `{"source":"auto_memory","cascade":true}`

	l4AnchorImportance       = 0.8
	l4AnchorConfidence       = 0.9
	l4PersonImportance       = 0.85
	l4PrefImportance         = 0.7
	l4PrefConfidence         = 0.7
	l4PrefRelWeight          = 0.9
	l4PrefRelConfidence      = 0.7
	l4ArchiveThreshold       = 0.1
	l4ConflictBaseConf       = 0.75
	l4ConflictConfStep       = 0.05
	l4ConflictConfCap        = 0.95
	l4CascadeEntImportance   = 0.85
	l4CascadeEntConfidence   = 0.8
	l4CascadeTouchImportance = 0.5
	l4CascadeTouchConfidence = 0.7

	// Match caps prevent entity/relation write storms from pathological input.
	maxNameMatches = 5
	maxPrefMatches = 20
)

type L4GraphUsecase struct {
	repo    L4GraphRepo
	cascade *L4CascadeUsecase
	lg      loggateway.Logger
}

func NewL4GraphUsecase(repo L4GraphRepo, lg loggateway.Logger) *L4GraphUsecase {
	if repo == nil {
		return nil
	}
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	return &L4GraphUsecase{repo: repo, lg: lg}
}

func (uc *L4GraphUsecase) SetCascade(c *L4CascadeUsecase) {
	if uc != nil {
		uc.cascade = c
	}
}

type l4UserScopedEntityReader interface {
	GetEntityByScopeKeyForUser(ctx context.Context, scopeType, scopeID, userID, entityType, nameNormalized string) (L4EntitySnapshot, bool, error)
	GetFirstEntityByTypeForUser(ctx context.Context, scopeType, scopeID, userID, entityType string) (L4EntitySnapshot, bool, error)
}

func (uc *L4GraphUsecase) lookupEntityByScopeKey(ctx context.Context, scopeType, scopeID, userID, entityType, nameNorm string) (L4EntitySnapshot, bool, error) {
	if userID != "" {
		scopedNorm := userScopedNameNormalized(userID, nameNorm)
		if ur, ok := uc.repo.(l4UserScopedEntityReader); ok {
			if snap, found, err := ur.GetEntityByScopeKeyForUser(ctx, scopeType, scopeID, userID, entityType, scopedNorm); err != nil || found {
				return snap, found, err
			}
			// Fallback to legacy unprefixed name_normalized rows belonging to the same user.
			return ur.GetEntityByScopeKeyForUser(ctx, scopeType, scopeID, userID, entityType, nameNorm)
		}
		if snap, found, err := uc.repo.GetEntityByScopeKey(ctx, scopeType, scopeID, entityType, scopedNorm); err != nil {
			return L4EntitySnapshot{}, false, err
		} else if found && (snap.UserID == "" || snap.UserID == userID) {
			return snap, true, nil
		}
	}
	snap, ok, err := uc.repo.GetEntityByScopeKey(ctx, scopeType, scopeID, entityType, nameNorm)
	if err != nil || !ok {
		return L4EntitySnapshot{}, false, err
	}
	if userID != "" && snap.UserID != "" && snap.UserID != userID {
		return L4EntitySnapshot{}, false, nil
	}
	return snap, true, nil
}

func (uc *L4GraphUsecase) lookupFirstEntityByType(ctx context.Context, scopeType, scopeID, userID, entityType string) (L4EntitySnapshot, bool, error) {
	if userID != "" {
		if ur, ok := uc.repo.(l4UserScopedEntityReader); ok {
			return ur.GetFirstEntityByTypeForUser(ctx, scopeType, scopeID, userID, entityType)
		}
	}
	snap, ok, err := uc.repo.GetFirstEntityByType(ctx, scopeType, scopeID, entityType)
	if err != nil || !ok {
		return L4EntitySnapshot{}, false, err
	}
	if userID != "" && snap.UserID != "" && snap.UserID != userID {
		return L4EntitySnapshot{}, false, nil
	}
	return snap, true, nil
}

func (uc *L4GraphUsecase) WriteFromUserText(ctx context.Context, agentID, userID, text string) (int, error) {
	if uc == nil || uc.repo == nil {
		return 0, nil
	}
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return 0, nil
	}
	userID = strings.TrimSpace(userID)
	text = strings.TrimSpace(text)
	if text == "" {
		return 0, nil
	}
	anchorID := userProfileEntityID(agentID, userID)
	written := 0

	if err := uc.repo.UpsertEntity(ctx, L4EntityWrite{
		ID:             anchorID,
		ScopeType:      "agent",
		ScopeID:        agentID,
		UserID:         userID,
		EntityType:     "user_profile",
		Name:           "用户画像",
		NameNormalized: userScopedNameNormalized(userID, "user profile"),
		Description:    "本 Agent 的用户知识汇总",
		Importance:     l4AnchorImportance,
		Confidence:     l4AnchorConfidence,
	}); err != nil {
		uc.lg.Warn("L4Graph: failed to upsert anchor entity", loggateway.StepID("memory.l4_fail"), loggateway.Str("anchor_id", anchorID), loggateway.Err(err))
	}

	// Extract name from English patterns first, then Chinese fallback.
	// Collect all name matches so that multi-name expressions (e.g. "我叫张三，英文名 Tom")
	// are captured. The first match becomes the primary person entity; additional
	// matches are stored as alias entities linked to the anchor.
	var nameMatches []string
	for _, m := range l4NamePattern.FindAllStringSubmatch(text, maxNameMatches) {
		if v := strings.TrimSpace(m[1]); v != "" {
			nameMatches = append(nameMatches, v)
		}
	}
	for _, m := range l4ChineseNamePattern.FindAllStringSubmatch(text, maxNameMatches) {
		if v := strings.TrimSpace(m[1]); v != "" {
			nameMatches = append(nameMatches, v)
		}
	}
	name := ""
	if len(nameMatches) > 0 {
		name = nameMatches[0]
	}
	if name != "" {
		nameNorm := strings.ToLower(name)
		existing, _, err := uc.lookupEntityByScopeKey(ctx, "agent", agentID, userID, "person", nameNorm)
		if err != nil {
			uc.lg.Warn("L4Graph: failed to get entity by scope key", loggateway.StepID("memory.l4_fail"), loggateway.Str("agent_id", agentID), loggateway.Str("name", name), loggateway.Err(err))
		}
		if existing.ID == "" {
			prior, ok, err := uc.lookupFirstEntityByType(ctx, "agent", agentID, userID, "person")
			if err != nil {
				uc.lg.Warn("L4Graph: failed to get first entity by type", loggateway.StepID("memory.l4_fail"), loggateway.Str("agent_id", agentID), loggateway.Err(err))
			}
			if ok && prior.ID != "" {
				existing = prior
			}
		}
		prepared, conflict := uc.preparePersonUpsert(existing, name, text)
		entID := userScopedEntityID("l4-person", agentID, userID, name)
		if existing.ID != "" {
			entID = existing.ID
		}
		profileName := name
		if conflict {
			if uc.cascade != nil {
				if err := uc.cascade.ProposeNameConflict(ctx, agentID, entID, existing.Name, name); err != nil {
					uc.lg.Warn("L4Graph: failed to propose name conflict", loggateway.StepID("memory.l4_fail"), loggateway.Str("entity_id", entID), loggateway.Err(err))
				}
			}
			// Gate: keep authoritative name until cascade proposal is approved.
			prepared.Name = existing.Name
			if strings.TrimSpace(existing.NameNormalized) != "" {
				prepared.NameNormalized = existing.NameNormalized
			} else {
				prepared.NameNormalized = userScopedNameNormalized(userID, strings.ToLower(strings.TrimSpace(existing.Name)))
			}
			profileName = existing.Name
		} else if existing.ID != "" && strings.TrimSpace(existing.NameNormalized) != "" {
			prepared.NameNormalized = existing.NameNormalized
		} else {
			prepared.NameNormalized = userScopedNameNormalized(userID, prepared.NameNormalized)
		}
		meta := mergeConflictMetadata(prepared.MetadataJSON, conflict, existing.Name, name, uc.lg)
		if err := uc.repo.UpsertEntity(ctx, L4EntityWrite{
			ID:             entID,
			ScopeType:      "agent",
			ScopeID:        agentID,
			UserID:         userID,
			EntityType:     "person",
			Name:           prepared.Name,
			NameNormalized: prepared.NameNormalized,
			Description:    prepared.Description,
			Importance:     l4PersonImportance,
			Confidence:     prepared.Confidence,
			MetadataJSON:   meta,
		}); err == nil {
			if err := uc.repo.UpsertRelation(ctx, L4RelationWrite{
				ScopeType:    "agent",
				ScopeID:      agentID,
				SourceID:     anchorID,
				TargetID:     entID,
				RelationType: "knows_as",
				Weight:       1.0,
				Confidence:   prepared.Confidence,
			}); err != nil {
				uc.lg.Warn("L4Graph: failed to upsert knows_as relation", loggateway.StepID("memory.l4_fail"), loggateway.Str("entity_id", entID), loggateway.Err(err))
			}
			cascade := uc.cascadeProfileTouch(anchorID, userID, agentID, profileName, name, conflict)
			if err := uc.repo.UpsertEntity(ctx, cascade); err != nil {
				uc.lg.Warn("L4Graph: failed to upsert cascade profile", loggateway.StepID("memory.l4_fail"), loggateway.Str("anchor_id", anchorID), loggateway.Err(err))
			}
			written++
		}
		// Create alias entities for additional name matches (e.g. English name
		// when the primary is Chinese, or vice versa).
		for _, alias := range nameMatches[1:] {
			aliasNorm := strings.ToLower(alias)
			aliasID := userScopedEntityID("l4-person", agentID, userID, alias)
			aliasMeta := safeMarshalJSON(map[string]string{"source": "auto_memory", "alias_of": name}, uc.lg)
			if err := uc.repo.UpsertEntity(ctx, L4EntityWrite{
				ID:             aliasID,
				ScopeType:      "agent",
				ScopeID:        agentID,
				UserID:         userID,
				EntityType:     "person",
				Name:           alias,
				NameNormalized: userScopedNameNormalized(userID, aliasNorm),
				Description:    "Alias of " + name,
				Importance:     l4PersonImportance,
				Confidence:     l4PrefConfidence,
				MetadataJSON:   string(aliasMeta),
			}); err == nil {
				if err := uc.repo.UpsertRelation(ctx, L4RelationWrite{
					ScopeType:    "agent",
					ScopeID:      agentID,
					SourceID:     anchorID,
					TargetID:     aliasID,
					RelationType: "knows_as",
					Weight:       0.8,
					Confidence:   l4PrefConfidence,
				}); err != nil {
					uc.lg.Warn("L4Graph: failed to upsert alias relation", loggateway.StepID("memory.l4_fail"), loggateway.Str("alias_id", aliasID), loggateway.Err(err))
				}
				written++
			}
		}
	}

	// Extract preferences from English patterns first, then Chinese fallback.
	// Collect all preference matches (consistent with name extraction which
	// captures all matches). Each match becomes a separate preference entity.
	var prefMatches []string
	for _, m := range l4PreferencePattern.FindAllStringSubmatch(text, maxPrefMatches) {
		if v := strings.TrimSpace(m[1]); v != "" {
			prefMatches = append(prefMatches, v)
		}
	}
	for _, m := range l4ChinesePreferencePattern.FindAllStringSubmatch(text, maxPrefMatches) {
		if v := strings.TrimSpace(m[1]); v != "" {
			prefMatches = append(prefMatches, v)
		}
	}
	for _, pref := range prefMatches {
		entID := userScopedEntityID("l4-pref", agentID, userID, pref)
		if err := uc.repo.UpsertEntity(ctx, L4EntityWrite{
			ID:             entID,
			ScopeType:      "agent",
			ScopeID:        agentID,
			UserID:         userID,
			EntityType:     "preference",
			Name:           truncateRunes(pref, 80),
			NameNormalized: userScopedNameNormalized(userID, strings.ToLower(truncateRunes(pref, 80))),
			Description:    text,
			Importance:     l4PrefImportance,
			Confidence:     l4PrefConfidence,
			MetadataJSON:   `{"source":"auto_memory"}`,
		}); err == nil {
			if err := uc.repo.UpsertRelation(ctx, L4RelationWrite{
				ScopeType:    "agent",
				ScopeID:      agentID,
				SourceID:     anchorID,
				TargetID:     entID,
				RelationType: "prefers",
				Weight:       l4PrefRelWeight,
				Confidence:   l4PrefRelConfidence,
			}); err != nil {
				uc.lg.Warn("L4Graph: failed to upsert prefers relation", loggateway.StepID("memory.l4_fail"), loggateway.Str("entity_id", entID), loggateway.Err(err))
			}
			written++
		}
	}

	return written, nil
}

func (uc *L4GraphUsecase) RunDecay(ctx context.Context, agentID string) {
	uc.RunDecayWithConfig(ctx, agentID, DefaultL4DecayConfig())
}

func (uc *L4GraphUsecase) RunDecayWithConfig(ctx context.Context, agentID string, cfg L4DecayConfig) L4DecayResult {
	if uc == nil || uc.repo == nil {
		return L4DecayResult{}
	}
	nowMs := time.Now().UTC().UnixMilli()
	decayed, err := uc.repo.ApplyBusinessConfidenceDecay(ctx, "agent", agentID, cfg, nowMs)
	if err != nil {
		return L4DecayResult{}
	}
	archived, err := uc.repo.ArchiveLowConfidenceEntities(ctx, "agent", agentID, l4ArchiveThreshold)
	if err != nil {
		uc.lg.Warn("L4Graph: failed to archive low confidence entities", loggateway.StepID("memory.l4_fail"), loggateway.Str("agent_id", agentID), loggateway.Err(err))
	}
	return L4DecayResult{
		Decayed:  int(decayed),
		Archived: int(archived),
	}
}

func (uc *L4GraphUsecase) RecordEntityReinforcement(ctx context.Context, entityID string, signal ReinforcementSignal, source string) error {
	if uc == nil || uc.repo == nil {
		return nil
	}
	return uc.repo.RecordEntityReinforcement(ctx, entityID, signal, source)
}

func (uc *L4GraphUsecase) GetEntityRelations(ctx context.Context, entityID string) ([]L4Relation, error) {
	if uc == nil || uc.repo == nil {
		return nil, nil
	}
	return uc.repo.GetEntityRelations(ctx, entityID)
}

func (uc *L4GraphUsecase) GetEntitiesByType(ctx context.Context, scope, entityType string) ([]L4Entity, error) {
	if uc == nil || uc.repo == nil {
		return nil, nil
	}
	return uc.repo.GetEntitiesByType(ctx, scope, entityType)
}

func (uc *L4GraphUsecase) SearchEntitiesByName(ctx context.Context, scope, nameQuery string, limit int) ([]L4Entity, error) {
	if uc == nil || uc.repo == nil {
		return nil, nil
	}
	return uc.repo.SearchEntitiesByName(ctx, scope, nameQuery, limit)
}

func (uc *L4GraphUsecase) preparePersonUpsert(existing L4EntitySnapshot, newName, description string) (L4EntityWrite, bool) {
	newName = strings.TrimSpace(newName)
	nameNorm := strings.ToLower(newName)
	conflict := false
	meta := `{"source":"auto_memory"}`
	if existing.ID != "" && !strings.EqualFold(strings.TrimSpace(existing.Name), newName) {
		conflict = true
		meta = l4ConflictMeta
	}
	conf := l4ConflictBaseConf
	if existing.ID != "" && !conflict {
		conf = existing.Confidence
		if conf < l4ConflictConfCap {
			conf += l4ConflictConfStep
		}
	}
	return L4EntityWrite{
		Name:           newName,
		NameNormalized: nameNorm,
		Description:    description,
		Confidence:     conf,
		MetadataJSON:   meta,
	}, conflict
}

func (uc *L4GraphUsecase) cascadeProfileTouch(anchorID, userID, agentID, personName, pendingName string, conflict bool) L4EntityWrite {
	desc := "Consolidated user knowledge for this agent"
	if strings.TrimSpace(personName) != "" {
		desc = "Profile includes: " + personName
	}
	meta := l4CascadeMeta
	if conflict && strings.TrimSpace(pendingName) != "" {
		desc = fmt.Sprintf("Profile includes: %s (pending name change to %s)", personName, pendingName)
		meta = `{"source":"auto_memory","cascade":true,"pending_name_review":true}`
	}
	return L4EntityWrite{
		ID:             anchorID,
		ScopeType:      "agent",
		ScopeID:        agentID,
		UserID:         userID,
		EntityType:     "user_profile",
		Name:           "User profile",
		NameNormalized: userScopedNameNormalized(userID, "user profile"),
		Description:    desc,
		Importance:     l4AnchorImportance,
		Confidence:     l4AnchorConfidence,
		MetadataJSON:   meta,
	}
}

// userScopedNameNormalized disambiguates per-user entities under the
// memory_entities UNIQUE(scope_type, scope_id, entity_type, name_normalized)
// constraint without changing the displayed Name or breaking LIKE '%query%'
// searches. When userID is empty, base is returned unchanged.
func userScopedNameNormalized(userID, base string) string {
	base = strings.ToLower(strings.TrimSpace(base))
	userID = strings.ToLower(strings.TrimSpace(userID))
	if userID == "" {
		return base
	}
	return base + "::u:" + userID
}

func userProfileEntityID(agentID, userID string) string {
	agentID = strings.TrimSpace(agentID)
	userID = strings.TrimSpace(userID)
	if userID != "" {
		return fmt.Sprintf("l4-user-%s-%s", agentID, slugEntityName(userID))
	}
	return fmt.Sprintf("l4-user-%s", agentID)
}

func userScopedEntityID(prefix, agentID, userID, name string) string {
	if userID != "" {
		return fmt.Sprintf("%s-%s-%s-%s", prefix, agentID, slugEntityName(userID), slugEntityName(name))
	}
	return fmt.Sprintf("%s-%s-%s", prefix, agentID, slugEntityName(name))
}

func slugEntityName(s string) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, " ", "-")
	// Truncate by rune count to avoid splitting multi-byte characters.
	const maxRunes = 48
	runes := []rune(s)
	if len(runes) > maxRunes {
		runes = runes[:maxRunes]
	}
	s = string(runes)
	s = strings.ToLower(s)
	// Encode non-ASCII and special chars so the slug is safe for entity IDs.
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		default:
			fmt.Fprintf(&b, "_%04x", r)
		}
	}
	return b.String()
}

func mergeConflictMetadata(base string, conflict bool, priorName, pendingName string, lg loggateway.Logger) string {
	if !conflict {
		return base
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(base), &m); err != nil || m == nil {
		if err != nil {
			lg.Warn("解析 conflict metadata 失败", loggateway.StepID("memory.l4.merge_conflict"), loggateway.Err(err))
		}
		m = map[string]any{}
	}
	m["conflict"] = true
	m["prior_name"] = priorName
	m["pending_name"] = pendingName
	m["gate"] = "cascade_proposal"
	b := safeMarshalJSON(m, lg)
	return string(b)
}
