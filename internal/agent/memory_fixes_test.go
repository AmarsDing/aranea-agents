package agent

import (
	"context"
	"strings"
	"testing"

	"aranea-agents/internal/biz"
	"aranea-agents/pkg/loggateway"
)

type l4CaptureStore struct {
	gotWorkspace string
	gotUserID    string
}

func (s *l4CaptureStore) ListEntityRows(_ context.Context, _, _, workspaceID, userID, _, _, _ string, _, _ int32) ([][]byte, int32, error) {
	s.gotWorkspace = workspaceID
	s.gotUserID = userID
	return nil, 0, nil
}
func (s *l4CaptureStore) NeighborhoodJSON(_ context.Context, _ string, _, _ int32, _ string) ([]byte, error) {
	return nil, nil
}
func (s *l4CaptureStore) AgentIdentityJSON(_ context.Context, _ string) ([]byte, error) {
	return nil, nil
}
func (s *l4CaptureStore) AgentStrategyJSON(_ context.Context, _ string) ([]byte, error) {
	return nil, nil
}
func (s *l4CaptureStore) DeleteSessionEventEntities(_ context.Context, _ string) error {
	return nil
}

func TestL4MemoryCueWithPPR_PassesWorkspaceAndUserID(t *testing.T) {
	store := &l4CaptureStore{}
	policy := biz.MemoryRuntimePolicy{InjectL4: true, L0L4MaxPaths: 5}
	ag := biz.Agent{ID: "ag-l4"}

	_, _ = L4MemoryCueWithPPR(context.Background(), store, nil, nil, ag, policy, "ws-9", "user-7", "hello", loggateway.NewNoop())
	if store.gotWorkspace != "ws-9" {
		t.Fatalf("workspaceID=%q, want ws-9", store.gotWorkspace)
	}
	if store.gotUserID != "user-7" {
		t.Fatalf("userID=%q, want user-7", store.gotUserID)
	}
}

func TestJoinCuesWithTokenBudgetDetailed_ReportsDroppedRecall(t *testing.T) {
	res := &MemoryCueResult{
		ProfileCue: strings.Repeat("Profile constraint. ", 20),
		RecallCue:  strings.Repeat("Recall hit detail. ", 200),
	}
	cue, keptProfile, keptL1, keptRecall := res.JoinCuesWithTokenBudgetDetailed(150)
	if cue == "" {
		t.Fatal("expected non-empty cue")
	}
	if !keptProfile {
		t.Fatal("expected ProfileCue to survive budget")
	}
	if keptL1 {
		t.Fatal("expected keptL1=false when L1Cue is empty")
	}
	if keptRecall {
		t.Fatal("expected RecallCue to be dropped under tight budget")
	}
}
