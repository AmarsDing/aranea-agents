package service

import (
	"context"
	"errors"
	"testing"

	chatagent "aranea-agents/internal/agent"
	"aranea-agents/internal/biz"
	artifactbiz "aranea-agents/internal/biz/artifact"
	rt "aranea-agents/internal/runtime"
	"aranea-agents/pkg/ctxuser"
	"aranea-agents/pkg/loggateway"
)

type failingSessionLookupStub struct {
	biz.SessionTurnManager
	err error
}

func (f *failingSessionLookupStub) Get(_ context.Context, _ string) (biz.Session, error) {
	return biz.Session{}, f.err
}

func TestCancelRun_FailClosedOnSessionLookupError(t *testing.T) {
	runs := rt.NewRunRegistry()
	var cancelled bool
	runs.StoreCancelable("sess-1", "run-1", func() { cancelled = true })

	orch := &ChatOrchestrator{
		core: chatTurnCoreDeps{
			TD: rt.TurnDeps{
				Sessions: &failingSessionLookupStub{err: errors.New("db unavailable")},
			},
		},
		infraDeps: ChatInfraDeps{
			LG: loggateway.NewNoop(),
		},
		runs: runs,
	}

	ctx := ctxuser.WithUserID(context.Background(), "user-99")
	if stopped := orch.CancelRun(ctx, "sess-1"); stopped {
		t.Fatal("CancelRun must fail closed when session lookup fails for non-default user")
	}
	if cancelled {
		t.Fatal("active run must not be cancelled when session lookup fails")
	}
}

func TestPrepareRunContext_AttachesTurnCollector(t *testing.T) {
	orch := &ChatOrchestrator{}
	runCtx := orch.prepareRunContext(context.Background(), biz.TurnInput{SessionID: "s1"}, biz.Agent{ID: "ag1"}, chatagent.TRPCBuilderDeps{})
	collector := artifactbiz.CollectorFromContext(runCtx)
	if collector == nil {
		t.Fatal("prepareRunContext must attach artifactbiz.TurnCollector before LLM call")
	}
	collector.Add(artifactbiz.Artifact{ID: "art-1", Name: "report.md", MimeType: "text/markdown", Size: 42})
	refs := collector.Refs()
	if len(refs) != 1 || refs[0].ID != "art-1" {
		t.Fatalf("unexpected collector refs: %+v", refs)
	}
}

func TestAwaitHookContext_PreservesOuterTurnContext(t *testing.T) {
	outerCtx, outerCancel := context.WithCancel(context.Background())
	defer outerCancel()
	egCtx, egCancel := context.WithCancel(outerCtx)

	buildCtx := withAwaitHookContext(egCtx, outerCtx)
	egCancel() // simulate eg.Wait() cancelling egCtx

	got := awaitHookContextFrom(buildCtx)
	if got.Err() != nil {
		t.Fatalf("awaitHookContextFrom must return non-cancelled outer turn ctx, got err=%v", got.Err())
	}
}
