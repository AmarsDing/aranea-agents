package sessionimport

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeFile(t *testing.T, path, body string, mod time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, mod, mod); err != nil {
		t.Fatal(err)
	}
}

func TestListAndFindLocalSessions(t *testing.T) {
	root := t.TempDir()
	roots := LocalRoots{ClaudeProjects: filepath.Join(root, "claude", "projects"), CodexSessions: filepath.Join(root, "codex", "sessions")}
	now := time.Now()
	writeFile(t, filepath.Join(roots.ClaudeProjects, "E--repo", "c1.jsonl"),
		`{"type":"user","uuid":"u1","cwd":"E:\\repo","message":{"role":"user","content":"把登录页改成两栏"}}`+"\n"+
			`{"type":"assistant","uuid":"a1","cwd":"E:\\repo","message":{"role":"assistant","content":[{"type":"text","text":"好的，先看表单组件"}]}}`+"\n",
		now.Add(-time.Hour))
	writeFile(t, filepath.Join(roots.CodexSessions, "2026", "12", "08", "rollout-2026-12-08-x1.jsonl"),
		`{"type":"session_meta","payload":{"id":"cx-1","cwd":"E:\\repo"}}`+"\n"+
			`{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"<environment_context>cwd</environment_context>"}]}}`+"\n"+
			`{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"修一下单测"}]}}`+"\n"+
			`{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"已定位到断言"}]}}`+"\n"+
			`{"type":"response_item","payload":{"type":"function_call","name":"shell"}}`+"\n",
		now)
	writeFile(t, filepath.Join(roots.ClaudeProjects, "E--repo", "empty.jsonl"), "", now)

	got := ListLocalSessions(roots, 10)
	if len(got) != 2 {
		t.Fatalf("sessions = %+v", got)
	}
	if got[0].Tool != "codex" || got[0].NativeID != "cx-1" || got[0].Title != "修一下单测" || got[0].Turns != 2 || got[0].CWD != `E:\repo` {
		t.Fatalf("codex summary = %+v", got[0])
	}
	if got[1].Tool != "claude" || got[1].NativeID != "c1" || got[1].Title != "把登录页改成两栏" || got[1].Turns != 2 {
		t.Fatalf("claude summary = %+v", got[1])
	}

	ls, s, err := FindLocalSession(roots, "claude", "c1")
	if err != nil || ls.NativeID != "c1" || len(s.Turns) != 2 || s.Turns[1].Content != "好的，先看表单组件" {
		t.Fatalf("find claude: %+v %+v %v", ls, s, err)
	}
	if _, _, err := FindLocalSession(roots, "codex", "cx-1"); err != nil {
		t.Fatalf("find codex: %v", err)
	}
	for _, bad := range []struct{ tool, id string }{{"claude", "../c1"}, {"claude", "missing"}, {"other", "c1"}, {"claude", ""}} {
		if _, _, err := FindLocalSession(roots, bad.tool, bad.id); err == nil {
			t.Errorf("%v should not be found", bad)
		}
	}
}

func TestBudgetTurnsKeepsOriginAndRecent(t *testing.T) {
	turns := []VisibleTurn{
		{SourceKey: "1", Role: "user", Content: "最初的要求"},
		{SourceKey: "2", Role: "assistant", Content: strings.Repeat("长", 500)},
		{SourceKey: "3", Role: "user", Content: "再补测试"},
		{SourceKey: "4", Role: "assistant", Content: "补好了"},
	}
	got := BudgetTurns(turns, 100)
	if len(got) != 3 || got[0].SourceKey != "1" || got[1].SourceKey != "3" || got[2].SourceKey != "4" {
		t.Fatalf("budgeted = %+v", got)
	}
	if all := BudgetTurns(turns, 10000); len(all) != 4 {
		t.Fatalf("all fit: %d", len(all))
	}
	if BudgetTurns(nil, 100) != nil {
		t.Fatal("empty")
	}
}
