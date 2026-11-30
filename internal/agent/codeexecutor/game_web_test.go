package codeexecutor

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aranea-agents/internal/sandbox"
	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/loggateway"

	trpcagentcodeexec "trpc.group/trpc-go/trpc-agent-go/codeexecutor"
)

func TestFactoryGameWebRequiresPooledProfile(t *testing.T) {
	t.Setenv("ARANEA_ENV", "")
	t.Setenv("CODE_EXECUTOR_FALLBACK_POLICY", "degrade")
	f := NewFactoryWithLogger(loggateway.NewNoop())
	ctx := sandbox.WithGameWebProfile(context.Background())
	if got := f.Resolve(ctx, TypeDocker, t.TempDir()); got != nil {
		t.Fatalf("game-web without pool returned %T, want nil", got)
	}
	if got := f.ResolveForSurface(ctx, SurfaceSkillGate, t.TempDir()); got != nil {
		t.Fatalf("surface game-web without pool returned %T, want nil", got)
	}
}

func TestFactoryGameWebResolvesProfileAdapter(t *testing.T) {
	t.Setenv("ARANEA_ENV", "")
	eng := &fakeSandboxEngine{}
	mgr := newPooledManager(t, eng)
	f := NewFactoryWithLogger(loggateway.NewNoop())
	f.SetSandboxManager(mgr, sandbox.NewSessionLeases(mgr))
	got := f.Resolve(sandbox.WithGameWebProfile(context.Background()), TypeLocal, t.TempDir())
	metrics, ok := got.(*metricsExecutor)
	if !ok {
		t.Fatalf("Resolve returned %T, want profile metrics executor", got)
	}
	if metrics.kind != TypeSandbox || metrics.profile != sandbox.GameWebProfileName {
		t.Fatalf("resolved kind/profile=%q/%q, want %q/%q", metrics.kind, metrics.profile, TypeSandbox, sandbox.GameWebProfileName)
	}
	adapter, ok := metrics.inner.(*pooledAdapter)
	if !ok || adapter.profile != sandbox.GameWebProfileName {
		t.Fatalf("resolved adapter=%T profile=%q", metrics.inner, adapter.profile)
	}
}

func TestFactoryGameWebHonorsSurfaceRefuse(t *testing.T) {
	t.Setenv("CODE_EXECUTOR_POLICY_SKILL_GATE", "refuse")
	eng := &fakeSandboxEngine{}
	mgr := newPooledManager(t, eng)
	f := NewFactoryWithLogger(loggateway.NewNoop())
	f.SetSandboxManager(mgr, sandbox.NewSessionLeases(mgr))
	ctx := sandbox.WithGameWebProfile(context.Background())
	if got := f.ResolveForSurface(ctx, SurfaceSkillGate, t.TempDir()); got != nil {
		t.Fatalf("refused surface returned %T, want nil", got)
	}
}

func TestGameWebWorkspaceArchive(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"index.html":                "<html></html>",
		"src/game.js":               "console.log('ok')",
		"empty.txt":                 "",
		".env":                      "SECRET=not-staged",
		".aws/credentials":          "not-staged",
		".docker/config.json":       "not-staged",
		".netrc":                    "not-staged",
		"client.p12":                "not-staged",
		"client.pfx":                "not-staged",
		"node_modules/pkg/index.js": "not-staged",
	}
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	data, err := buildGameWebWorkspaceArchive(root)
	if err != nil {
		t.Fatalf("buildGameWebWorkspaceArchive: %v", err)
	}
	got, err := readTarFiles(t, data)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"index.html", "src/game.js", "empty.txt"} {
		if _, ok := got[name]; !ok {
			t.Errorf("archive missing %s", name)
		}
	}
	for _, name := range []string{".env", ".aws/credentials", ".docker/config.json", ".netrc", "client.p12", "client.pfx", "node_modules/pkg/index.js"} {
		if _, ok := got[name]; ok {
			t.Errorf("archive unexpectedly contains %s", name)
		}
	}
}

func TestGameWebWorkspaceArchiveRejectsSymlink(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(target, []byte("outside"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(root, "escape")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := buildGameWebWorkspaceArchive(root); err == nil {
		t.Fatal("symlink workspace archive was accepted")
	}
}

func TestPooledGameWebStagesOncePerExecution(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "index.html"), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	stageCalls, codeCalls := 0, 0
	eng := &fakeSandboxEngine{}
	eng.execFunc = func(h sandbox.Handle, spec sandbox.ExecSpec) (sandbox.ExecResult, error) {
		if strings.Contains(strings.Join(spec.Argv, " "), "tar -xf") {
			stageCalls++
			if _, err := readTarFiles(t, []byte(spec.Stdin)); err != nil {
				t.Fatalf("stage archive: %v", err)
			}
			return sandbox.ExecResult{ExitCode: 0}, nil
		}
		codeCalls++
		return sandbox.ExecResult{Stdout: "ok", ExitCode: 0}, nil
	}
	mgr := newPooledManager(t, eng)
	adapter := newPooledAdapterForProfile(mgr, 10*time.Second, sandbox.NewSessionLeases(mgr), sandbox.GameWebProfileName)
	ctx := workspace.WithProjectRoot(context.Background(), root)
	input := trpcagentcodeexec.CodeExecutionInput{
		ExecutionID: "game-web-session",
		CodeBlocks: []trpcagentcodeexec.CodeBlock{
			{Language: "python", Code: "print(1)"},
			{Language: "python", Code: "print(2)"},
		},
	}
	if _, err := adapter.ExecuteCode(ctx, input); err != nil {
		t.Fatalf("ExecuteCode: %v", err)
	}
	if stageCalls != 1 || codeCalls != 2 {
		t.Fatalf("stage/code calls=%d/%d, want 1/2", stageCalls, codeCalls)
	}
}

func TestPooledGameWebRequiresTrustedWorkspace(t *testing.T) {
	execCalls := 0
	eng := &fakeSandboxEngine{}
	eng.execFunc = func(h sandbox.Handle, spec sandbox.ExecSpec) (sandbox.ExecResult, error) {
		execCalls++
		return sandbox.ExecResult{ExitCode: 0}, nil
	}
	mgr := newPooledManager(t, eng)
	adapter := newPooledAdapterForProfile(mgr, 10*time.Second, sandbox.NewSessionLeases(mgr), sandbox.GameWebProfileName)
	_, err := adapter.ExecuteCode(context.Background(), pythonInput("game-web-session", "print(1)"))
	if err == nil || !strings.Contains(err.Error(), "workspace is missing") {
		t.Fatalf("ExecuteCode error=%v, want missing workspace", err)
	}
	if execCalls != 0 {
		t.Fatalf("exec calls=%d, want 0", execCalls)
	}
}

func TestGameWebArtifactCollectionOnlyReturnsFixedZip(t *testing.T) {
	eng := &fakeSandboxEngine{copyData: tarStream(t, []tarTestFile{
		{Name: gameWebArtifactName, Content: "zip"},
		{Name: "report.json", Content: "not-an-artifact"},
		{Name: "nested/" + gameWebArtifactName, Content: "collision"},
	})}
	mgr := newPooledManager(t, eng)
	lease, err := mgr.Acquire(context.Background(), sandbox.AcquireReq{Profile: sandbox.GameWebProfileName})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lease.Release(context.Background()) }()
	outDir := t.TempDir()
	if err := collectSandboxArtifacts(context.Background(), lease, outDir); err != nil {
		t.Fatal(err)
	}
	files := CollectOutputDirFiles(outDir, DefaultMaxOutputFileBytes)
	if len(files) != 1 || files[0].Name != gameWebArtifactName || files[0].Content != "zip" {
		t.Fatalf("artifacts=%+v, want only %s", files, gameWebArtifactName)
	}
}

func TestPooledGameWebDockerEndToEnd(t *testing.T) {
	if testing.Short() || os.Getenv("ARANEA_GAME_WEB_DOCKER_TEST") != "1" {
		t.Skip("set ARANEA_GAME_WEB_DOCKER_TEST=1 and build the game-web image to run")
	}
	if !sandbox.DockerDaemonAvailable() {
		t.Skip("docker daemon unavailable")
	}

	root := t.TempDir()
	index := `<!doctype html><html><head><meta charset="utf-8"><title>CCGS QA</title></head><body><main><h1>Sandbox QA</h1><p>ready</p></main></body></html>`
	if err := os.WriteFile(filepath.Join(root, "index.html"), []byte(index), 0o644); err != nil {
		t.Fatal(err)
	}

	mgr := sandbox.NewManager(sandbox.DefaultConfig(), sandbox.NewDockerEngine(), nil)
	t.Cleanup(mgr.Close)
	adapter := newPooledAdapterForProfile(mgr, 90*time.Second, sandbox.NewSessionLeases(mgr), sandbox.GameWebProfileName)
	ctx := workspace.WithProjectRoot(context.Background(), root)
	code := `const { spawnSync } = require('node:child_process');
const result = spawnSync(process.execPath, ['/opt/aranea/run-qa.mjs'], { stdio: 'inherit' });
process.exit(result.status ?? 1);
`
	result, err := adapter.ExecuteCode(ctx, trpcagentcodeexec.CodeExecutionInput{
		CodeBlocks: []trpcagentcodeexec.CodeBlock{{Language: "javascript", Code: code}},
	})
	if err != nil {
		t.Fatalf("ExecuteCode: %v", err)
	}
	if len(result.OutputFiles) != 1 || result.OutputFiles[0].Name != gameWebArtifactName {
		t.Fatalf("output files=%+v, want only %s", result.OutputFiles, gameWebArtifactName)
	}
	archive := result.OutputFiles[0]
	if archive.SizeBytes <= 0 || archive.SizeBytes >= DefaultMaxOutputFileBytes {
		t.Fatalf("QA archive size=%d, want 0 < size < %d", archive.SizeBytes, DefaultMaxOutputFileBytes)
	}
	if int64(len(archive.Content)) != archive.SizeBytes {
		t.Fatalf("QA archive content size=%d, metadata=%d", len(archive.Content), archive.SizeBytes)
	}

	zr, err := zip.NewReader(bytes.NewReader([]byte(archive.Content)), archive.SizeBytes)
	if err != nil {
		t.Fatalf("open QA archive: %v", err)
	}
	entries := make(map[string]*zip.File, len(zr.File))
	for _, file := range zr.File {
		entries[file.Name] = file
	}
	for _, name := range []string{"report.json", "screenshots/desktop.jpg", "screenshots/mobile.jpg"} {
		if _, ok := entries[name]; !ok {
			t.Errorf("QA archive missing %s", name)
		}
	}
	reportFile, ok := entries["report.json"]
	if !ok {
		t.Fatal("QA archive has no report.json")
	}
	rc, err := reportFile.Open()
	if err != nil {
		t.Fatal(err)
	}
	var report struct {
		Status string `json:"status"`
	}
	decodeErr := json.NewDecoder(rc).Decode(&report)
	closeErr := rc.Close()
	if decodeErr != nil {
		t.Fatalf("decode QA report: %v", decodeErr)
	}
	if closeErr != nil {
		t.Fatalf("close QA report: %v", closeErr)
	}
	if report.Status != "pass" {
		t.Fatalf("QA report status=%q, want pass; output=%s", report.Status, result.Output)
	}
}

type tarTestFile struct {
	Name    string
	Content string
}

func tarStream(t *testing.T, files []tarTestFile) []byte {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, file := range files {
		if err := tw.WriteHeader(&tar.Header{Name: file.Name, Mode: 0o644, Size: int64(len(file.Content)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(tw, file.Content); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func readTarFiles(t *testing.T, data []byte) (map[string]string, error) {
	t.Helper()
	files := map[string]string{}
	tr := tar.NewReader(bytes.NewReader(data))
	for {
		header, err := tr.Next()
		if err == io.EOF {
			return files, nil
		}
		if err != nil {
			return nil, err
		}
		if header.Typeflag != tar.TypeReg {
			continue
		}
		content, err := io.ReadAll(tr)
		if err != nil {
			return nil, err
		}
		files[header.Name] = string(content)
	}
}
