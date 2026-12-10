package fleet

import (
	"bytes"
	"context"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestBuiltinAntigravityAndDeepSeekPresets(t *testing.T) {
	t.Setenv("ARANEA_FLEET_CLI_ROOT", t.TempDir())
	presets := ListPresets()

	var agy, dsh *AgentPreset
	for i := range presets {
		switch presets[i].ID {
		case "antigravity":
			agy = &presets[i]
		case "deepseek":
			dsh = &presets[i]
		}
	}
	if agy == nil {
		t.Fatal("missing built-in antigravity preset")
	}
	if agy.Command != "agy" || len(agy.ACPArgs) != 1 || agy.ACPArgs[0] != "acp" || agy.Install != "antigravity" {
		t.Fatalf("unexpected antigravity preset: %+v", *agy)
	}
	if agy.ModelFlag != "--model" || len(agy.TestArgs) == 0 {
		t.Fatalf("antigravity default auth/test args not applied: %+v", *agy)
	}
	if dsh == nil {
		t.Fatal("missing built-in deepseek preset")
	}
	if dsh.Command != "dsh" || len(dsh.ACPArgs) != 2 || dsh.ACPArgs[1] != "acp" {
		t.Fatalf("unexpected deepseek preset: %+v", *dsh)
	}
	if dsh.FullAccessFlag != "" || dsh.AutoEditFlag != "" || len(dsh.LaunchArgs) < 4 || dsh.LaunchArgs[1] != "web" {
		t.Fatalf("deepseek preset must keep headless flags off web launch: %+v", *dsh)
	}
}

func TestInstallAntigravityAndRemoteVersion(t *testing.T) {
	payload := []byte("fake-agy-binary-v1.5.28")
	sum := sha512.Sum512(payload)
	hexSum := hex.EncodeToString(sum[:])

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, ".json"):
			_ = json.NewEncoder(w).Encode(antigravityManifest{
				Version: "1.5.28",
				URL:     srv.URL + "/bin/agy",
				SHA512:  hexSum,
			})
		case r.URL.Path == "/bin/agy":
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	prevURL := antigravityManifestBaseURL
	antigravityManifestBaseURL = srv.URL
	t.Cleanup(func() { antigravityManifestBaseURL = prevURL })

	ver, err := remoteVersion(context.Background(), AgentPreset{ID: "antigravity", Install: "antigravity"})
	if err != nil || ver != "1.5.28" {
		t.Fatalf("remoteVersion antigravity: ver=%q err=%v", ver, err)
	}

	dir := t.TempDir()
	var logBuf bytes.Buffer
	if err := installAntigravity(context.Background(), dir, &logBuf); err != nil {
		t.Fatalf("installAntigravity: %v", err)
	}
	binName := "agy"
	if runtime.GOOS == "windows" {
		binName = "agy.exe"
	}
	got, err := os.ReadFile(filepath.Join(dir, binName))
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("installed binary mismatch: err=%v got=%q", err, got)
	}
}

type fakeMailAndDelegator struct{}

func (fakeMailAndDelegator) Delegate(context.Context, string, string, string) (string, error) {
	return "ct-child", nil
}
func (fakeMailAndDelegator) DelegateStatus(context.Context, string, string) (string, error) {
	return "done", nil
}
func (fakeMailAndDelegator) MailList(_ context.Context, taskID, _ string, args map[string]string) (string, error) {
	return "mail-list:" + taskID + ":today=" + args["today"], nil
}
func (fakeMailAndDelegator) MailRead(_ context.Context, taskID, _, msgID string) (string, error) {
	return "mail-read:" + taskID + ":" + msgID, nil
}

func TestHandleCLI_WorkbenchMailFromACPTaskToken(t *testing.T) {
	u := newTestUsecase(t, t.TempDir())
	u.opts.ServerURL = "http://127.0.0.1:9320"
	SetCodingDelegator(fakeMailAndDelegator{})
	t.Cleanup(func() {
		SetCodingDelegator(nil)
		SetWorkbenchMailReader(nil)
		RevokeTaskTokens("ct-mail-1")
	})

	env := u.TaskCLIEnv("ct-mail-1", "")
	tok := env["ARANEA_FLEET_TOKEN"]
	if tok == "" {
		t.Fatal("expected non-empty ARANEA_FLEET_TOKEN")
	}

	listOut, err := u.HandleCLI(context.Background(), tok, "mail-list", map[string]string{"today": "true"})
	if err != nil || listOut != "mail-list:ct-mail-1:today=true" {
		t.Fatalf("HandleCLI mail-list: out=%q err=%v", listOut, err)
	}
	readOut, err := u.HandleCLI(context.Background(), tok, "mail-read", map[string]string{"id": "msg-42"})
	if err != nil || readOut != "mail-read:ct-mail-1:msg-42" {
		t.Fatalf("HandleCLI mail-read: out=%q err=%v", readOut, err)
	}
}

func TestUpsertAndDeleteCustomPreset(t *testing.T) {
	root := t.TempDir()
	t.Setenv("ARANEA_FLEET_CLI_ROOT", root)

	saved, err := UpsertCustomPreset(AgentPreset{
		ID:             "custom_cli",
		Label:          "Custom ACP CLI",
		Command:        "my-custom-cli",
		ACPArgs:        []string{"acp"},
		TestArgs:       []string{"-p", "{prompt}"},
		FullAccessFlag: "--yolo",
		Install:        "npm:@example/custom-cli",
		IconURL:        "coding-tools/tool-antigravity.svg",
	})
	if err != nil {
		t.Fatalf("UpsertCustomPreset: %v", err)
	}
	if saved.Builtin || !saved.Overridden || saved.Label != "Custom ACP CLI" {
		t.Fatalf("unexpected saved preset view: %+v", saved)
	}
	if _, statErr := os.Stat(filepath.Join(root, "agents.json")); statErr != nil {
		t.Fatalf("agents.json not written: %v", statErr)
	}

	found, ok := FindPreset("custom_cli")
	if !ok || found.Command != "my-custom-cli" || found.IconURL != "coding-tools/tool-antigravity.svg" {
		t.Fatalf("FindPreset after upsert failed: ok=%v preset=%+v", ok, found)
	}

	// Reject shell metacharacters in command or cmd: install
	if _, badErr := UpsertCustomPreset(AgentPreset{
		ID:      "bad_cli",
		Command: "agy; rm -rf /",
	}); badErr == nil {
		t.Fatal("expected unsafe command metacharacter rejection")
	}

	if err := DeleteCustomPreset("custom_cli"); err != nil {
		t.Fatalf("DeleteCustomPreset: %v", err)
	}
	if _, ok := FindPreset("custom_cli"); ok {
		t.Fatal("custom_cli should be removed after DeleteCustomPreset")
	}
}

func TestRunInstall_CustomCmd(t *testing.T) {
	root := t.TempDir()
	t.Setenv("ARANEA_FLEET_CLI_ROOT", root)
	npmDir := filepath.Join(root, "npm")
	if err := os.MkdirAll(npmDir, 0o755); err != nil {
		t.Fatal(err)
	}

	var scriptPath string
	if runtime.GOOS == "windows" {
		scriptPath = filepath.Join(npmDir, "fake-agy.cmd")
		if err := os.WriteFile(scriptPath, []byte("@echo off\r\necho fake-agy-updated %1\r\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	} else {
		scriptPath = filepath.Join(npmDir, "fake-agy")
		if err := os.WriteFile(scriptPath, []byte("#!/bin/sh\necho fake-agy-updated $1\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	p := AgentPreset{
		ID:      "fake_agy",
		Label:   "Fake Agy",
		Command: "fake-agy",
		Install: "cmd:fake-agy update",
	}
	if err := preflightInstall(p, root); err != nil {
		t.Fatalf("preflightInstall: %v", err)
	}
	var out bytes.Buffer
	if err := runInstall(context.Background(), p, root, &out); err != nil {
		t.Fatalf("runInstall: %v", err)
	}
	if !strings.Contains(out.String(), "fake-agy-updated update") {
		t.Fatalf("unexpected output: %q", out.String())
	}
}
