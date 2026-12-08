package memory

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"aranea-agents/internal/biz"
)

type biTemporalMockL3Store struct {
	*mockL3Store
	invalidated []string
	lastUpsert  biz.FactUpsert
}

func (m *biTemporalMockL3Store) InvalidateAndUpsertFactTx(_ context.Context, oldFactID string, in biz.FactUpsert) ([]byte, error) {
	m.invalidated = append(m.invalidated, oldFactID)
	m.lastUpsert = in
	newID := "fact-new-v2"
	m.facts[newID] = map[string]any{
		"id":            newID,
		"statement":     in.Statement,
		"scope_type":    in.ScopeType,
		"scope_id":      in.ScopeID,
		"agent_id":      in.AgentID,
		"user_id":       in.UserID,
		"fact_kind":     in.FactKind,
		"confidence":    in.Confidence,
		"metadata_json": in.MetadataJSON,
	}
	b, _ := json.Marshal(m.facts[newID])
	return b, nil
}

func TestAuditFix_EditTools_RejectsCrossUserAndCrossAgentIDOR(t *testing.T) {
	store := newMockL3Store()
	store.seedFact("fact-victim", "Victim private preference")

	// Different user attempting edit must fail as not found.
	ctxOtherUser := WithL3FactReader(context.Background(), store)
	ctxOtherUser = WithL3FactWriter(ctxOtherUser, store)
	ctxOtherUser = WithEditUserID(ctxOtherUser, "user-attacker")
	ctxOtherUser = WithEditAgentID(ctxOtherUser, "agent-1")

	if _, err := replaceExecute(ctxOtherUser, ReplaceInput{
		MemoryID: "fact-victim",
		OldText:  "Victim",
		NewText:  "Hacked",
	}); err == nil {
		t.Fatal("expected cross-user edit to be rejected")
	}

	// Different agent attempting edit on agent-scoped fact must also fail.
	ctxOtherAgent := WithL3FactReader(context.Background(), store)
	ctxOtherAgent = WithL3FactWriter(ctxOtherAgent, store)
	ctxOtherAgent = WithEditUserID(ctxOtherAgent, "user-1")
	ctxOtherAgent = WithEditAgentID(ctxOtherAgent, "agent-attacker")

	if _, err := rethinkExecute(ctxOtherAgent, RethinkInput{
		MemoryID:   "fact-victim",
		NewContent: "Overwritten",
		Reason:     "test",
	}); err == nil {
		t.Fatal("expected cross-agent edit to be rejected")
	}
}

func TestAuditFix_EditTools_BiTemporalPreservesFieldsAndValidJSONActionLog(t *testing.T) {
	base := newMockL3Store()
	base.facts["fact-1"] = map[string]any{
		"id":            "fact-1",
		"statement":     `用户喜欢 "Go" 语言和深色主题`,
		"scope_type":    "user",
		"scope_id":      "user-1",
		"agent_id":      "agent-1",
		"user_id":       "user-1",
		"fact_kind":     "preference",
		"confidence":    0.92,
		"importance":    0.8,
		"tags_json":     `["lang"]`,
		"metadata_json": `{"trust_tier":"agent_inferred"}`,
	}
	store := &biTemporalMockL3Store{mockL3Store: base}
	syncer := &mockIndexSyncer{}
	log := &mockActionLog{}

	ctx := WithL3FactReader(context.Background(), store)
	ctx = WithL3FactWriter(ctx, store)
	ctx = WithFactIndexSyncer(ctx, syncer)
	ctx = WithActionLogWriter(ctx, log)
	ctx = WithEditAgentID(ctx, "agent-1")
	ctx = WithEditUserID(ctx, "user-1")

	if _, err := replaceExecute(ctx, ReplaceInput{
		MemoryID: "fact-1",
		OldText:  `"Go"`,
		NewText:  `"Rust"`,
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(store.invalidated) != 1 || store.invalidated[0] != "fact-1" {
		t.Fatalf("expected bi-temporal invalidate of fact-1, got %v", store.invalidated)
	}
	if store.lastUpsert.ID != "" {
		t.Fatalf("expected fresh ID on bi-temporal supersede, got %q", store.lastUpsert.ID)
	}
	if store.lastUpsert.FactKind != "preference" || store.lastUpsert.Confidence != 0.92 || store.lastUpsert.TagsJSON != `["lang"]` {
		t.Fatalf("expected existing fact metadata preserved, got %+v", store.lastUpsert)
	}
	if len(log.entries) != 1 {
		t.Fatalf("expected 1 action log entry")
	}
	var parsed map[string]string
	if err := json.Unmarshal([]byte(log.entries[0].MetadataJSON), &parsed); err != nil {
		t.Fatalf("action log metadata must be valid JSON even with quotes: %v (raw=%s)", err, log.entries[0].MetadataJSON)
	}
	if !strings.Contains(parsed["new"], `"Rust"`) {
		t.Fatalf("unexpected action log new field: %+v", parsed)
	}
}

func TestAuditFix_EditTools_RejectsTrustTierDowngrade(t *testing.T) {
	store := newMockL3Store()
	store.facts["fact-direct"] = map[string]any{
		"id":            "fact-direct",
		"statement":     "Always answer in Chinese",
		"scope_type":    "user",
		"scope_id":      "user-1",
		"agent_id":      "agent-1",
		"user_id":       "user-1",
		"fact_kind":     "constraint",
		"metadata_json": `{"trust_tier":"user_direct"}`,
	}
	ctx := injectEditDeps(context.Background(), store, &mockIndexSyncer{}, &mockActionLog{})
	if _, err := rethinkExecute(ctx, RethinkInput{
		MemoryID:   "fact-direct",
		NewContent: "Answer in English",
		Reason:     "inferred",
	}); err == nil {
		t.Fatal("agent_inferred edit must not overwrite user_direct fact")
	}
}
