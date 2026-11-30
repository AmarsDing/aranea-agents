package workspace

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProjectRootContextRoundTrip(t *testing.T) {
	if _, ok := ProjectRootFromContext(context.Background()); ok {
		t.Fatal("unexpected project root")
	}
	ctx := WithProjectRoot(context.Background(), "  /workspace/project  ")
	got, ok := ProjectRootFromContext(ctx)
	if !ok || got != "/workspace/project" {
		t.Fatalf("root=%q ok=%v", got, ok)
	}
}

func TestSafePathSegment(t *testing.T) {
	for _, input := range []string{"team-1", "Agent_2", "a.b", "sha256-abcd"} {
		if got := SafePathSegment(input); got != input {
			t.Errorf("SafePathSegment(%q)=%q", input, got)
		}
	}
	for _, input := range []string{"", ".", "..", "../escape", `a\b`, "C:\\temp", "NUL", "trailing.", strings.Repeat("a", 65)} {
		got := SafePathSegment(input)
		if !strings.HasPrefix(got, "sha256-") || len(got) != 71 {
			t.Errorf("SafePathSegment(%q)=%q, want bounded digest", input, got)
		}
		if again := SafePathSegment(input); again != got {
			t.Errorf("SafePathSegment(%q) is not deterministic", input)
		}
		if again := SafePathSegment(got); again != got {
			t.Errorf("SafePathSegment digest %q is not idempotent", got)
		}
	}
}

func TestDeriveProjectRootCreatesIsolatedLayout(t *testing.T) {
	base := t.TempDir()
	root, err := DeriveProjectRoot(base, "ws-a", "team/unsafe", "session-1")
	if err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(base, root)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(rel, string(filepath.Separator))
	if len(parts) != 5 || parts[0] != "workspace" || parts[1] != "ws-a" || parts[2] != "projects" || parts[3] != SafePathSegment("team/unsafe") || parts[4] != "session-1" {
		t.Fatalf("unexpected layout: %q", rel)
	}
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		t.Fatalf("root not created: %v", err)
	}
	other, err := DeriveProjectRoot(base, "ws-a", "team/unsafe", "session-2")
	if err != nil || other == root {
		t.Fatalf("sessions must be isolated: %q %v", other, err)
	}
}

func TestValidateProjectRootIdentityRejectsWrongTeamAndSession(t *testing.T) {
	base := t.TempDir()
	root, err := DeriveProjectRoot(base, "ws-a", "team-a", "session-a")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ team, session string }{
		{team: "team-b", session: "session-a"},
		{team: "team-a", session: "session-b"},
		{team: "team-a", session: "session-a"},
	} {
		got, err := ValidateProjectRootIdentity(base, "ws-a", tc.team, tc.session, root)
		if tc.team == "team-a" && tc.session == "session-a" {
			if err != nil || got != root {
				t.Fatalf("matching identity = %q, %v", got, err)
			}
			continue
		}
		if err == nil {
			t.Fatalf("identity %s/%s unexpectedly accepted", tc.team, tc.session)
		}
	}
}

func TestResolveBaseHonorsEnvironmentBeforeResolver(t *testing.T) {
	t.Setenv("ARANEA_WORKSPACE_ROOT", t.TempDir())
	base, err := ResolveBase(context.Background(), failingRootResolver{})
	if err != nil || base != os.Getenv("ARANEA_WORKSPACE_ROOT") {
		t.Fatalf("base=%q err=%v", base, err)
	}
}

type failingRootResolver struct{}

func (failingRootResolver) GetRootDirectory(context.Context) (string, error) {
	return "", os.ErrPermission
}

func TestValidateProjectRootRejectsEscapeAndTenantMismatch(t *testing.T) {
	base := t.TempDir()
	if _, err := ValidateProjectRoot(filepath.Join(base, "workspace", "ws-b", "projects", "team", "session"), base, "ws-a"); err == nil {
		t.Fatal("expected tenant mismatch rejection")
	}
	if _, err := ValidateProjectRoot(filepath.Join(base, "outside"), base, "ws-a"); err == nil {
		t.Fatal("expected outside-root rejection")
	}
	root, err := DeriveProjectRoot(base, "ws-a", "team", "session")
	if err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(filepath.Dir(root), "escape")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := ValidateProjectRoot(filepath.Join(filepath.Dir(root), "escape", "session"), base, "ws-a"); err == nil {
		t.Fatal("expected symlink escape rejection")
	}
}
