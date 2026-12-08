package sessionimport

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHandoffPermissionFallbackAndBundle(t *testing.T) {
	// Downgrades safely when target lacks auto_edit (never escalates to full).
	if p := MapPermissionFallback("auto_edit", []string{"full", "manual"}); p != "manual" {
		t.Fatalf("expected safe downgrade to manual, got %s", p)
	}
	b := BuildHandoffBundle("claude", "codex", "auto_edit", []string{"manual", "auto_edit"}, "/repo", "feat/x", "finish tests", []VisibleTurn{
		{Role: "user", Content: "Fix auth bug"},
		{Role: "assistant", Content: "Identified token expiry bug"},
	})
	if b.TargetPermission != "auto_edit" || !strings.Contains(b.MarkdownPrompt, "claude → codex") || !strings.Contains(b.MarkdownPrompt, "finish tests") {
		t.Fatalf("unexpected handoff bundle: %+v", b)
	}
}

func TestScanClaudeJSONLAndIdempotentMerge(t *testing.T) {
	tmp := t.TempDir()
	p := filepath.Join(tmp, "session.jsonl")
	lines := strings.Join([]string{
		`{"uuid":"u1","cwd":"/proj","message":{"role":"user","content":"Hello"}}`,
		`{"uuid":"u-side","isSidechain":true,"message":{"role":"assistant","content":"ignored sidechain"}}`,
		`{"uuid":"a1","message":{"role":"assistant","content":[{"type":"text","text":"Hi there"}]}}`,
	}, "\n")
	_ = os.WriteFile(p, []byte(lines), 0o600)

	imp, err := ScanClaudeJSONL(p, "sess-1")
	if err != nil {
		t.Fatalf("ScanClaudeJSONL failed: %v", err)
	}
	if imp.CWD != "/proj" || len(imp.Turns) != 2 {
		t.Fatalf("unexpected imported session: %+v", imp)
	}

	// Re-importing same turns + 1 updated + 1 new must never duplicate.
	merged := MergeImportedTurns(imp.Turns, []VisibleTurn{
		imp.Turns[0],
		{SourceKey: "a1", Fingerprint: "newfp", Role: "assistant", Content: "Hi there (completed)"},
		{SourceKey: "u2", Fingerprint: "fp3", Role: "user", Content: "Next step"},
	})
	if len(merged) != 3 || merged[1].Content != "Hi there (completed)" {
		t.Fatalf("unexpected idempotent merge: %+v", merged)
	}
}
