package knowledge

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveVaultRoot_PathMapping(t *testing.T) {
	SetVaultPathMappings([]VaultPathMapping{
		{HostPrefix: `E:\teamwork`, ContainerPrefix: "/vaults/teamwork"},
		{HostPrefix: `E:\teamwork\docs`, ContainerPrefix: "/vaults/teamwork-docs"},
	})
	defer SetVaultPathMappings(nil)

	got, mapped := ResolveVaultRoot(`e:\teamwork\docs\aranea-agents`)
	if !mapped {
		t.Fatalf("expected mapped=true")
	}
	want := filepath.FromSlash("/vaults/teamwork-docs/aranea-agents")
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}

	got2, mapped2 := ResolveVaultRoot(`E:\teamwork\docs`)
	if !mapped2 || got2 != filepath.FromSlash("/vaults/teamwork-docs") {
		t.Fatalf("exact match failed: got=%q mapped=%v", got2, mapped2)
	}

	got3, mapped3 := ResolveVaultRoot(`D:\other\path`)
	if mapped3 || got3 != `D:\other\path` {
		t.Fatalf("unmapped path altered: got=%q mapped=%v", got3, mapped3)
	}
}

func TestIngestPolicy_DefaultAndRules(t *testing.T) {
	p := DefaultIngestPolicy()
	// 文档类默认允许
	if !p.AllowRelPath("docs/aranea-agents/plan/demo.md") {
		t.Fatal("expected markdown under docs/ to be allowed")
	}
	// 图片按 D6 拍板默认允许
	if !p.AllowRelPath("docs/diagrams/arch.png") {
		t.Fatal("expected png to be allowed by default per D6")
	}
	// 内置排除目录与 .log / .json 默认拒绝
	for _, bad := range []string{
		"temp/build/foo.md",
		"node_modules/pkg/README.md",
		"aranea-agents/docker/volumes/logs/aranea-pipeline.log",
		"docs/data.json",
		"docs/app.log",
		"package-lock.json",
	} {
		if p.AllowRelPath(bad) {
			t.Fatalf("expected %q to be rejected by default policy", bad)
		}
	}

	// 开启数据类 & 关闭图片 & 设定 IncludeDirs 和三档规则
	imgOff := false
	custom := BuildIngestPolicy(IngestConfig{
		IncludeDirs:    []string{"docs", "aranea-agents"},
		EnableDataExts: true,
		EnableImages:   &imgOff,
		DefaultTier:    IndexTierGamma,
		TierRules: []TierRule{
			{Prefix: "docs", Tier: IndexTierAlpha},
			{Prefix: "aranea-agents", Tier: IndexTierBeta},
		},
	})
	if !custom.AllowRelPath("docs/schema.json") {
		t.Fatal("expected json allowed when EnableDataExts=true")
	}
	if custom.AllowRelPath("docs/pic.png") {
		t.Fatal("expected png rejected when EnableImages=false")
	}
	if custom.AllowRelPath("other/note.md") {
		t.Fatal("expected outside IncludeDirs to be rejected")
	}
	if got := custom.TierForRelPath("docs/a/b.md"); got != IndexTierAlpha {
		t.Fatalf("expected alpha, got %s", got)
	}
	if got := custom.TierForRelPath("aranea-agents/README.md"); got != IndexTierBeta {
		t.Fatalf("expected beta, got %s", got)
	}
}

func TestSyncEngine_RespectsGitignore(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("ignored_dir/\n*.secret.md\n"), 0o644)
	_ = os.MkdirAll(filepath.Join(dir, "ignored_dir"), 0o755)
	_ = os.MkdirAll(filepath.Join(dir, "temp"), 0o755)
	_ = os.MkdirAll(filepath.Join(dir, "docs"), 0o755)

	_ = os.WriteFile(filepath.Join(dir, "ignored_dir", "a.md"), []byte("skip"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "temp", "b.md"), []byte("skip"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "docs", "x.secret.md"), []byte("skip"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "docs", "keep.md"), []byte("# Keep"), 0o644)

	eng := NewSyncEngine(nil)
	snaps, err := eng.Scan(dir, nil)
	if err != nil {
		t.Fatalf("scan failed: %v", err)
	}
	if len(snaps) != 1 || snaps[0].RelPath != "docs/keep.md" {
		t.Fatalf("unexpected snaps: %+v", snaps)
	}
}

func TestSearchTokens_CJKAndEnglish(t *testing.T) {
	toks := BuildSearchTokenString("知识库检索 Engine v2")
	for _, want := range []string{"知识", "识库", "库检", "检索", "engine", "v2"} {
		if !strings.Contains(" "+toks+" ", " "+want+" ") {
			t.Fatalf("missing token %q in %q", want, toks)
		}
	}
	tsq := BuildSearchTSQuery("知识库 检索")
	if !strings.Contains(tsq, "知识") || !strings.Contains(tsq, "检索") || !strings.Contains(tsq, " | ") {
		t.Fatalf("unexpected tsquery: %q", tsq)
	}
}
