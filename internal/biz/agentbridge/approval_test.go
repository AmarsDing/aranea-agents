package agentbridge

import (
	"strings"
	"testing"
	"time"
)

func TestResolvePermissionOption(t *testing.T) {
	opts := []PermissionOption{
		{OptionID: "allow", Name: "允许", Kind: "allow_once"},
		{OptionID: "always", Name: "始终允许", Kind: "allow_always"},
		{OptionID: "deny", Name: "拒绝", Kind: "reject_once"},
	}
	id, remember, err := ResolvePermissionOption(opts, DecisionApprove, false)
	if err != nil || id != "allow" || remember {
		t.Fatalf("approve: id=%s remember=%v err=%v", id, remember, err)
	}
	id, remember, err = ResolvePermissionOption(opts, DecisionAlways, false)
	if err != nil || id != "always" || !remember {
		t.Fatalf("always: id=%s remember=%v err=%v", id, remember, err)
	}
	id, remember, err = ResolvePermissionOption(opts, DecisionDeny, false)
	if err != nil || id != "deny" || remember {
		t.Fatalf("deny: id=%s remember=%v err=%v", id, remember, err)
	}
	id, remember, err = ResolvePermissionOption(opts, DecisionApprove, true)
	if err != nil || id != "always" || !remember {
		t.Fatalf("approve with cache should pick allow_always: id=%s remember=%v err=%v", id, remember, err)
	}
}

func TestResolvePermissionOption_EmptyAndUnknown(t *testing.T) {
	if _, _, err := ResolvePermissionOption(nil, DecisionApprove, false); err == nil {
		t.Fatal("empty opts must fail")
	}
	opts := []PermissionOption{{OptionID: "x", Kind: "allow_once"}}
	if _, _, err := ResolvePermissionOption(opts, "maybe", false); err == nil {
		t.Fatal("unknown decision must fail")
	}
}

func TestApprovalStateMachine(t *testing.T) {
	for _, terminal := range []ApprovalStatus{ApprovalStatusApproved, ApprovalStatusDenied, ApprovalStatusCancelled, ApprovalStatusExpired} {
		if !terminal.IsTerminal() {
			t.Fatalf("%s must be terminal", terminal)
		}
		if !ApprovalStatusPending.CanTransitionTo(terminal) {
			t.Fatalf("pending -> %s must be legal", terminal)
		}
		if terminal.CanTransitionTo(ApprovalStatusPending) {
			t.Fatalf("%s -> pending must be illegal", terminal)
		}
	}
	if ApprovalStatusPending.IsTerminal() {
		t.Fatal("pending must not be terminal")
	}
}

func TestApprovalDecisionRecordUsesPersistentKeyAndSafeMetadata(t *testing.T) {
	now := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)
	a := Approval{
		ID:          "approval-1",
		WorkspaceID: "default",
		TaskID:      "task-1",
		SessionID:   "session-1",
		StepID:      "bridge-confirm-1",
		AgentKey:    "codex",
		Title:       "curl -H 'Authorization: Bearer title-secret-token'",
		OptionsJSON: []byte(`[{"option_id":"secret-option","name":"do not persist me"}]`),
		Status:      ApprovalStatusPending,
		DecisionKey: "decision-1",
		RequestedBy: "agent:codex",
		RequestedAt: now,
		ExpiresAt:   now.Add(time.Minute),
	}
	rec, err := a.DecisionRecord(ApprovalDecision{
		Status:     ApprovalStatusApproved,
		ActorKey:   "42",
		DecidedBy:  "user:42",
		DecidedAt:  now,
		GrantScope: "once",
	})
	if err != nil {
		t.Fatalf("DecisionRecord: %v", err)
	}
	if rec.DecisionKey != a.DecisionKey {
		t.Fatalf("decision key = %q, want persistent %q", rec.DecisionKey, a.DecisionKey)
	}
	if rec.SourceRef.TaskID != a.TaskID || rec.SourceRef.SessionID != a.SessionID || rec.SourceRef.StepID != a.StepID {
		t.Fatalf("source ref lost bindings: %+v", rec.SourceRef)
	}
	if rec.Metadata["approval_id"] != a.ID || rec.Metadata["grant_scope"] != "once" {
		t.Fatalf("metadata = %#v", rec.Metadata)
	}
	payload := rec.Scenario + rec.Reasoning
	for _, forbidden := range []string{"secret-option", "do not persist me", "title-secret-token", "Authorization"} {
		if strings.Contains(payload, forbidden) {
			t.Fatalf("decision record leaked permission option %q", forbidden)
		}
	}
}
