package agent

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aranea-agents/internal/biz"
	biztool "aranea-agents/internal/biz/tool"
	"aranea-agents/internal/workspace"
)

func TestLooksLikeFileOperationIntent(t *testing.T) {
	positives := []string{
		"帮我保存到本地",
		"帮我把代码落地成本地文件可以执行的文件",
		"请写成 3d_snake.html 放到工作目录",
		"save this to a file",
	}
	for _, msg := range positives {
		if !looksLikeFileOperationIntent(msg) {
			t.Errorf("expected file intent for %q", msg)
		}
	}
	negatives := []string{
		"你好",
		"今天天气怎么样",
		"给我讲个笑话",
	}
	for _, msg := range negatives {
		if looksLikeFileOperationIntent(msg) {
			t.Errorf("did not expect file intent for %q", msg)
		}
	}
}

func TestToolConfirmGate_SessionWorkspaceWriteRequestsConfirmation(t *testing.T) {
	boundDir := t.TempDir()
	grants := newToolGrantStore(time.Now)
	gate := &toolConfirmGate{
		sessionGrants: grants,
		agentID:       "agent___spirit__",
		agentKey:      biz.SpiritAgentKey,
	}
	ctx := workspace.WithSessionWorkspace(context.Background(), workspace.SessionWorkspace{
		LibraryID: "lib-1",
		Name:      "teamwork",
		RootDir:   boundDir,
	})

	// 1. Default posture: save_file into bound workspace asks for confirmation.
	d := gate.decide(ctx, "sess-1", "agent___spirit__", "save_file", []byte(`{"file_name":"3d_snake.html"}`))
	if !d.needsConfirm || d.reason != confirmReasonWorkspaceWrite {
		t.Fatalf("save_file in bound workspace = %+v, want needsConfirm=true reason=%s", d, confirmReasonWorkspaceWrite)
	}

	// 2. Read operations in bound workspace do NOT need confirmation.
	readDec := gate.decide(ctx, "sess-1", "agent___spirit__", "read_file", []byte(`{"file_name":"3d_snake.html"}`))
	if readDec.needsConfirm {
		t.Fatalf("read_file must not require confirm, got %+v", readDec)
	}

	// 3. Trusted posture skips confirmation.
	trustedCtx := context.WithValue(ctx, approvalPolicyVerdictCtxKey{}, &approvalPolicyVerdict{mode: biztool.ApprovalModeTrusted})
	trustedDec := gate.decide(trustedCtx, "sess-1", "agent___spirit__", "save_file", []byte(`{"file_name":"3d_snake.html"}`))
	if trustedDec.needsConfirm || trustedDec.reason != confirmReasonPolicyTrusted {
		t.Fatalf("trusted posture must skip confirm, got %+v", trustedDec)
	}

	// 4. Session grant skips confirmation on subsequent writes in same session.
	grants.GrantSession("sess-1", "agent___spirit__", "save_file")
	grantedDec := gate.decide(ctx, "sess-1", "agent___spirit__", "save_file", []byte(`{"file_name":"3d_snake.html"}`))
	if grantedDec.needsConfirm || grantedDec.reason != confirmReasonGrantSession {
		t.Fatalf("session grant must skip confirm, got %+v", grantedDec)
	}
}

func TestDynamicRuntimeCapabilityCue_BoundWorkspaceSaveGuidance(t *testing.T) {
	boundDir := t.TempDir()
	ctx := workspace.WithSessionWorkspace(context.Background(), workspace.SessionWorkspace{
		LibraryID: "lib-1",
		Name:      "teamwork",
		RootDir:   boundDir,
	})
	ag := biz.Agent{
		AgentKey:         biz.SpiritAgentKey,
		DisplayName:      "精灵助手",
		SystemPromptMode: "complete",
		Settings:         &biz.AgentRuntimeSettings{ToolsEnabled: true, ToolsProfile: "spirit"},
	}
	cue := DynamicRuntimeCapabilityCue(ctx, Deps{
		CachedEffectiveTools: &biz.AgentEffectiveTools{
			ToolsEnabled: true,
			Items:        []biz.EffectiveAgentTool{{ToolKey: "save_file", Enabled: true}},
		},
	}, ag)
	if !strings.Contains(cue, "Bound workspace directory: teamwork") {
		t.Fatalf("expected bound workspace cue, got:\n%s", cue)
	}
	if !strings.Contains(cue, "NEVER paste or rewrite the entire file code again") {
		t.Fatalf("expected anti-rewrite instruction, got:\n%s", cue)
	}
	if got := sandboxWorkspaceRoot(ctx, ag, TRPCBuilderDeps{}); got != filepath.Clean(boundDir) {
		t.Fatalf("sandboxWorkspaceRoot = %q, want %q", got, boundDir)
	}
	resolvedDir, err := resolveAgentFilesystemDir(ctx, ag, TRPCBuilderDeps{}, "")
	if err != nil {
		t.Fatalf("resolveAgentFilesystemDir err: %v", err)
	}
	if resolvedDir != filepath.Clean(boundDir) {
		t.Fatalf("resolveAgentFilesystemDir = %q, want %q", resolvedDir, boundDir)
	}
}
