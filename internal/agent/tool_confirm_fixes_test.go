package agent

import (
	"context"
	"testing"
	"time"

	"aranea-agents/internal/biz"
	biztool "aranea-agents/internal/biz/tool"
	"aranea-agents/pkg/loggateway"
)

type approvalPolicyOnlyToolUC struct {
	biz.TeamToolLookup
}

func (approvalPolicyOnlyToolUC) ListEnabledApprovalPolicies(context.Context, string, string, int64) ([]biztool.ApprovalPolicy, error) {
	return nil, nil
}

// P0-2: buildToolConfirmGate must stay alive when approval policy store is
// armed even if catalog/plugin/ComputerUse/paramRules are all empty.
func TestBuildToolConfirmGate_KeptAliveWhenApprovalPolicyArmed(t *testing.T) {
	t.Parallel()
	var deps TRPCBuilderDeps
	deps.ToolUC = approvalPolicyOnlyToolUC{}
	gate := buildToolConfirmGate(context.Background(), biz.Agent{ID: "ag-1"}, deps, nil)
	if gate == nil {
		t.Fatal("buildToolConfirmGate returned nil when approvalPolicyArmed=true")
	}
}

// P1-3: toolExecutionTimeoutHooks BeforeTool priority must be 90 (after HITL
// confirmation gate priority 10) matching AfterTool priority 90.
func TestToolExecutionTimeoutHooks_BeforePriorityAfterConfirmation(t *testing.T) {
	t.Parallel()
	hooks := toolExecutionTimeoutHooks(func() time.Duration { return time.Second }, loggateway.NewNoop())
	if len(hooks) != 2 {
		t.Fatalf("len(hooks) = %d, want 2", len(hooks))
	}
	if got := hooks[0].Priority(); got != 90 {
		t.Fatalf("before hook priority = %d, want 90", got)
	}
	if got := hooks[1].Priority(); got != 90 {
		t.Fatalf("after hook priority = %d, want 90", got)
	}
}

// P2-11: waitConfirmCoalesced must close done and delete the coalesce key in a
// defer so a panic inside wait() never deadlocks followers or leaks the key.
func TestWaitConfirmCoalesced_PanicUnblocksFollowerAndCleansKey(t *testing.T) {
	t.Parallel()
	started := make(chan struct{})
	release := make(chan struct{})
	followerDone := make(chan struct{})

	go func() {
		defer func() { _ = recover() }()
		waitConfirmCoalesced("sess-panic", "ag-panic", "subagents_spawn", context.Background(), func() (string, error, bool) {
			close(started)
			<-release
			panic("boom")
		})
	}()

	<-started
	go func() {
		defer close(followerDone)
		waitConfirmCoalesced("sess-panic", "ag-panic", "subagents_spawn", context.Background(), func() (string, error, bool) {
			t.Error("follower must not run wait()")
			return "", nil, false
		})
	}()
	// Give follower a moment to register on s.done.
	time.Sleep(20 * time.Millisecond)
	close(release)

	select {
	case <-followerDone:
	case <-time.After(2 * time.Second):
		t.Fatal("follower deadlocked after leader panic")
	}
	key := "sess-panic\x00ag-panic\x00subagents_spawn"
	if _, exists := confirmCoalesce.Load(key); exists {
		t.Fatal("coalesce key leaked after leader panic")
	}
}
