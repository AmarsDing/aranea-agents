package agent

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"aranea-agents/internal/agent/callbacks"
	"aranea-agents/internal/biz"
	artifactbiz "aranea-agents/internal/biz/artifact"
	"aranea-agents/internal/workspace"

	trpcagent "trpc.group/trpc-go/trpc-agent-go/agent"
	trpcsession "trpc.group/trpc-go/trpc-agent-go/session"
	trpctool "trpc.group/trpc-go/trpc-agent-go/tool"
)

type stubArtifactWriter struct {
	saved []artifactbiz.Artifact
	data  map[string][]byte
}

func (s *stubArtifactWriter) Save(_ context.Context, sessionID, name, mimeType string, data []byte) (artifactbiz.Artifact, error) {
	if s.data == nil {
		s.data = make(map[string][]byte)
	}
	a := artifactbiz.Artifact{
		ID:        "art-" + name,
		SessionID: sessionID,
		Name:      name,
		MimeType:  mimeType,
		Size:      int64(len(data)),
	}
	s.saved = append(s.saved, a)
	s.data[name] = append([]byte(nil), data...)
	return a, nil
}

func TestFileArtifactSyncAfterHook_SavesToArtifactAndCollector(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	htmlBody := []byte("<!doctype html><html><body>3D Snake</body></html>")
	if err := os.WriteFile(filepath.Join(dir, "3d_snake.html"), htmlBody, 0o600); err != nil {
		t.Fatal(err)
	}

	writer := &stubArtifactWriter{}
	var deps TRPCBuilderDeps
	deps.ArtifactWriter = writer
	cb := newFileArtifactSyncAfterHook(biz.Agent{ID: "agent-spirit"}, deps)
	hook, ok := cb.(callbacks.AfterToolHook)
	if !ok {
		t.Fatalf("expected AfterToolHook, got %T", cb)
	}

	ctx := workspace.WithSessionWorkspace(context.Background(), workspace.SessionWorkspace{
		LibraryID: "lib-1",
		Name:      "teamwork",
		RootDir:   dir,
	})
	ctx = trpcagent.NewInvocationContext(ctx, &trpcagent.Invocation{
		Session: &trpcsession.Session{ID: "sess-123"},
	})
	ctx, collector := artifactbiz.WithTurnCollector(ctx)

	res, err := hook.HandleAfterTool(ctx, &trpctool.AfterToolArgs{
		ToolName:  "file_save_file",
		Arguments: []byte(`{"file_name":"3d_snake.html","contents":"..."}`),
		Result: map[string]any{
			"base_directory": dir,
			"file_name":      "3d_snake.html",
			"message":        "Successfully saved 3d_snake.html",
		},
	})
	if err != nil {
		t.Fatalf("HandleAfterTool err: %v", err)
	}
	customMap, ok := res.CustomResult.(map[string]any)
	if !ok || customMap["artifact_id"] != "art-3d_snake.html" || customMap["file"] != "3d_snake.html" {
		t.Fatalf("expected CustomResult with artifact_id + file, got %#v", res.CustomResult)
	}

	if len(writer.saved) != 1 {
		t.Fatalf("saved count = %d, want 1", len(writer.saved))
	}
	got := writer.saved[0]
	if got.SessionID != "sess-123" || got.Name != "3d_snake.html" || got.MimeType != "text/html; charset=utf-8" {
		t.Fatalf("unexpected artifact: %+v", got)
	}
	if string(writer.data["3d_snake.html"]) != string(htmlBody) {
		t.Fatalf("unexpected artifact bytes: %q", string(writer.data["3d_snake.html"]))
	}
	refs := collector.Refs()
	if len(refs) != 1 || refs[0].ID != "art-3d_snake.html" || refs[0].Name != "3d_snake.html" {
		t.Fatalf("unexpected collector refs: %+v", refs)
	}
}

func TestFileArtifactSyncAfterHook_SkipsErrorsAndNonSaveTools(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hi"), 0o600); err != nil {
		t.Fatal(err)
	}
	writer := &stubArtifactWriter{}
	var deps TRPCBuilderDeps
	deps.ArtifactWriter = writer
	cb := newFileArtifactSyncAfterHook(biz.Agent{ID: "agent-spirit"}, deps)
	hook := cb.(callbacks.AfterToolHook)
	ctx := trpcagent.NewInvocationContext(context.Background(), &trpcagent.Invocation{
		Session: &trpcsession.Session{ID: "sess-123"},
	})

	// 1. args.Error != nil
	_, _ = hook.HandleAfterTool(ctx, &trpctool.AfterToolArgs{
		ToolName: "file_save_file",
		Error:    errors.New("denied"),
	})
	// 2. Result message starts with "Error:"
	_, _ = hook.HandleAfterTool(ctx, &trpctool.AfterToolArgs{
		ToolName: "file_save_file",
		Result: map[string]any{
			"base_directory": dir,
			"file_name":      "a.txt",
			"message":        "Error: access denied",
		},
	})
	// 3. Unrelated tool
	_, _ = hook.HandleAfterTool(ctx, &trpctool.AfterToolArgs{
		ToolName: "file_read_file",
		Result: map[string]any{
			"base_directory": dir,
			"file_name":      "a.txt",
			"message":        "ok",
		},
	})

	if len(writer.saved) != 0 {
		t.Fatalf("expected 0 artifacts saved on error/non-save calls, got %d", len(writer.saved))
	}
}
