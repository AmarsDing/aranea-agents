package service

import (
	"context"
	"testing"

	v1 "aranea-agents/api/kratos/artifact/v1"
	"aranea-agents/internal/biz"
	"aranea-agents/internal/workspace"
)

// 对话页检查报告 C6：交接资料在服务端复制，不经浏览器下载再上传。

func TestArtifactService_CopyArtifact_CopiesIntoTargetSession(t *testing.T) {
	lookup := &fakeSessionLookup{sessions: map[string]biz.Session{
		"sess-bag":  {ID: "sess-bag", WorkspaceID: "ws-a"},
		"sess-exec": {ID: "sess-exec", WorkspaceID: "ws-a"},
	}}
	svc := newArtifactServiceWithLookup(lookup)
	ctx := workspace.WithContext(context.Background(), "ws-a")
	srcID := uploadArtifactHelper(t, svc, ctx, "sess-bag", "brief.txt")

	got, err := svc.CopyArtifact(ctx, &v1.CopyArtifactRequest{Id: srcID, SessionId: "sess-exec"})
	if err != nil {
		t.Fatalf("CopyArtifact: %v", err)
	}
	if got.GetId() == srcID || got.GetSessionId() != "sess-exec" || got.GetName() != "brief.txt" {
		t.Fatalf("copy meta = %+v, want new artifact named brief.txt in sess-exec", got)
	}
	src, err := svc.GetArtifact(ctx, &v1.GetArtifactRequest{Id: srcID})
	if err != nil {
		t.Fatalf("GetArtifact src: %v", err)
	}
	dst, err := svc.GetArtifact(ctx, &v1.GetArtifactRequest{Id: got.GetId()})
	if err != nil {
		t.Fatalf("GetArtifact copy: %v", err)
	}
	if dst.GetDataBase64() != src.GetDataBase64() {
		t.Fatal("copied payload differs from source")
	}
}

func TestArtifactService_CopyArtifact_SameSessionReturnsSource(t *testing.T) {
	lookup := &fakeSessionLookup{sessions: map[string]biz.Session{
		"sess-1": {ID: "sess-1", WorkspaceID: "ws-a"},
	}}
	svc := newArtifactServiceWithLookup(lookup)
	ctx := workspace.WithContext(context.Background(), "ws-a")
	srcID := uploadArtifactHelper(t, svc, ctx, "sess-1", "a.txt")

	got, err := svc.CopyArtifact(ctx, &v1.CopyArtifactRequest{Id: srcID, SessionId: "sess-1"})
	if err != nil {
		t.Fatalf("CopyArtifact: %v", err)
	}
	if got.GetId() != srcID {
		t.Fatalf("same-session copy id=%s, want source %s", got.GetId(), srcID)
	}
}

func TestArtifactService_CopyArtifact_RejectsCrossWorkspace(t *testing.T) {
	lookup := &fakeSessionLookup{sessions: map[string]biz.Session{
		"sess-victim":   {ID: "sess-victim", WorkspaceID: "ws-victim"},
		"sess-attacker": {ID: "sess-attacker", WorkspaceID: "ws-attacker"},
	}}
	svc := newArtifactServiceWithLookup(lookup)
	victimID := uploadArtifactHelper(t, svc, workspace.WithContext(context.Background(), "ws-victim"), "sess-victim", "secret.txt")
	attacker := workspace.WithContext(context.Background(), "ws-attacker")

	// 把别人的产物复制到自己会话：来源校验拒绝
	if _, err := svc.CopyArtifact(attacker, &v1.CopyArtifactRequest{Id: victimID, SessionId: "sess-attacker"}); err == nil {
		t.Fatal("copying another workspace's artifact must be rejected")
	}
	// 把自己的产物塞进别人会话：目标校验拒绝
	ownID := uploadArtifactHelper(t, svc, attacker, "sess-attacker", "mine.txt")
	if _, err := svc.CopyArtifact(attacker, &v1.CopyArtifactRequest{Id: ownID, SessionId: "sess-victim"}); err == nil {
		t.Fatal("copying into another workspace's session must be rejected")
	}
}
