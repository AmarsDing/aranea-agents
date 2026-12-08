package channellockdown

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func initTestGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v %s", args, err, string(out))
		}
	}
	run("init")
	run("config", "user.email", "test@aranea.local")
	run("config", "user.name", "tester")
	_ = os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("ignored.log\n"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\nfunc hello() string { return \"ok\" }\n"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, ".env"), []byte("DB_PASS=topsecret\n"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "server.key"), []byte("PRIVATE KEY\n"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "ignored.log"), []byte("secret log\n"), 0o600)
	run("add", ".gitignore", "main.go")
	run("commit", "-m", "init")
	return dir
}

func TestLockdownLaunchStripsHostEnvAndBuiltinTools(t *testing.T) {
	hostEnv := []string{
		"PATH=/usr/bin",
		"KRATOS_AUTH_SECRET=supersecret",
		"ARANEA_PG_DSN=postgres://bad",
		"OPENAI_API_KEY=sk-should-not-leak",
	}
	spec, err := BuildLockdownLaunch("claude", `{"mcpServers":{}}`, "read only", nil, hostEnv, "/tmp/priv")
	if err != nil {
		t.Fatalf("BuildLockdownLaunch claude failed: %v", err)
	}
	joinedArgs := strings.Join(spec.Args, " ")
	if !strings.Contains(joinedArgs, "--restricted") || !strings.Contains(joinedArgs, "--strict-mcp-config") {
		t.Fatalf("expected lockdown flags in claude args: %s", joinedArgs)
	}
	joinedEnv := strings.Join(spec.Env, "\n")
	if strings.Contains(joinedEnv, "KRATOS_AUTH_SECRET") || strings.Contains(joinedEnv, "OPENAI_API_KEY") {
		t.Fatalf("host secret leaked into lockdown env: %s", joinedEnv)
	}

	if _, err := BuildLockdownLaunch("cursor", "{}", "hi", nil, hostEnv, "/tmp/priv"); err == nil {
		t.Fatal("unsupported agent must be refused lockdown launch")
	}
}

func TestRestrictedProjectReaderSecurityBoundaries(t *testing.T) {
	repo := initTestGitRepo(t)
	outside := t.TempDir()
	outsideFile := filepath.Join(outside, "secret.txt")
	_ = os.WriteFile(outsideFile, []byte("outside secret"), 0o600)

	reader, err := NewRestrictedProjectReader(map[string]string{"demo": repo})
	if err != nil {
		t.Fatalf("NewRestrictedProjectReader failed: %v", err)
	}
	ctx := context.Background()

	// Tracked safe file succeeds.
	content, err := reader.ProjectRead(ctx, "demo/main.go", 1, 50)
	if err != nil || !strings.Contains(content, "func hello()") {
		t.Fatalf("expected main.go readable, got %q err=%v", content, err)
	}

	// Secret files, .git, gitignored files, and path traversal MUST fail.
	for _, forbidden := range []string{"demo/.env", "demo/server.key", "demo/.git/config", "demo/ignored.log", "demo/../escape"} {
		if _, err := reader.ProjectRead(ctx, forbidden, 1, 10); err == nil {
			t.Fatalf("security failure: %s should have been blocked", forbidden)
		}
	}

	// Search must return main.go hit and never leak .env.
	hits, err := reader.ProjectSearch(ctx, "demo", "hello")
	if err != nil || len(hits) != 1 || !strings.Contains(hits[0], "demo/main.go") {
		t.Fatalf("unexpected search hits: %+v err=%v", hits, err)
	}
	if len(reader.Audits()) == 0 {
		t.Fatal("expected audit trail entries")
	}
}

func TestIngestGuardAndOutboundSanitizer(t *testing.T) {
	guard := NewIngestGuard(ChannelACLConfig{
		ChannelID:     "ch1",
		Platform:      "feishu",
		TenantID:      "t1",
		AllowedUsers:  map[string]bool{"u1": true},
		AllowedPlaces: map[string]bool{"g1": true},
		DailyPerUser:  1,
		DailyTotal:    10,
	})

	// Unauthorized user rejected
	if d := guard.Evaluate(InboundMessage{EventID: "e1", TenantID: "t1", PlaceID: "g1", AskerID: "u_bad", Text: "hi"}); d.Accepted || d.Outcome != "refused:acl" {
		t.Fatalf("expected refused:acl, got %+v", d)
	}
	// Valid user accepted
	if d := guard.Evaluate(InboundMessage{EventID: "e2", TenantID: "t1", PlaceID: "g1", ThreadKey: "th1", AskerID: "u1", Text: "how does auth work?"}); !d.Accepted || d.SessionKey != "ch1|th1|u1" {
		t.Fatalf("expected accepted with isolated session key, got %+v", d)
	}
	// Duplicate event rejected
	if d := guard.Evaluate(InboundMessage{EventID: "e2", TenantID: "t1", PlaceID: "g1", AskerID: "u1", Text: "dup"}); d.Accepted || d.Outcome != "dedup" {
		t.Fatalf("expected dedup, got %+v", d)
	}
	// Second message same day hits per-user quota (1/day)
	if d := guard.Evaluate(InboundMessage{EventID: "e3", TenantID: "t1", PlaceID: "g1", AskerID: "u1", Text: "again"}); d.Accepted || d.Outcome != "refused:quota" {
		t.Fatalf("expected refused:quota, got %+v", d)
	}

	out, redacted := SanitizeOutboundReply("feishu", `Check <at user_id="all"> key sk-proj-SecretKeyValue1234567890 at C:\Users\Win11\repo\a.go`, `C:\Users\Win11`, map[string]string{"demo": `C:\Users\Win11\repo`})
	if !redacted || strings.Contains(out, "sk-proj-") || strings.Contains(out, `<at `) || !strings.Contains(out, "demo") {
		t.Fatalf("outbound sanitizer failed: redacted=%v out=%q", redacted, out)
	}
}
