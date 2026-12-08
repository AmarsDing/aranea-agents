package knowledge

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aranea-agents/pkg/apierror"
)

func TestAnswerFileSlug_StripsPathAndReservedChars(t *testing.T) {
	cases := map[string]string{
		"../../etc/passwd":      "etc-passwd",
		`a\b:c*d?e"f<g>h|i`:     "a-b-c-d-e-f-g-h-i",
		"知识库 检索\t方案":            "知识库-检索-方案",
		"...":                   "answer",
		"":                      "answer",
		"line1\nline2":          "line1line2",
		strings.Repeat("长", 80): strings.Repeat("长", 60),
	}
	for in, want := range cases {
		if got := answerFileSlug(in); got != want {
			t.Errorf("answerFileSlug(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSanitizeFrontmatterValue_SingleLine(t *testing.T) {
	if got := sanitizeFrontmatterValue("s1\n---\nowner: x"); strings.Contains(got, "\n") || strings.Contains(got, "---") {
		t.Fatalf("frontmatter value must be single line without separators: %q", got)
	}
}

func TestVaultRootWritable_WritableTempDir(t *testing.T) {
	dir := t.TempDir()
	if !VaultRootWritable(dir) {
		t.Fatal("temp dir should be writable")
	}
	if err := assertVaultWritable(dir); err != nil {
		t.Fatalf("writable root must pass the guard: %v", err)
	}
	// 探测文件不能残留（同步扫描虽忽略点文件，也不应在用户目录里留垃圾）。
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".aranea-wprobe-") {
			t.Fatalf("probe file left behind: %s", e.Name())
		}
	}
}

func TestAssertVaultWritable_MissingRootDefersToRealError(t *testing.T) {
	// 目录不存在时守卫不抢答「只读」，让后续操作报告真实原因（不可达）。
	if err := assertVaultWritable(filepath.Join(t.TempDir(), "missing")); err != nil {
		t.Fatalf("missing root must not be reported as read-only: %v", err)
	}
}

func TestIsVaultReadOnlyErr(t *testing.T) {
	ro := apierror.FailedPrecondition("KNOWLEDGE", "%s（当前部署方式下只读挂载）", vaultReadOnlyMarker)
	if !IsVaultReadOnlyErr(ro) {
		t.Fatal("read-only precondition must be recognised")
	}
	if IsVaultReadOnlyErr(apierror.FailedPrecondition("KNOWLEDGE", "other")) || IsVaultReadOnlyErr(errors.New(vaultReadOnlyMarker)) {
		t.Fatal("only the knowledge read-only precondition counts")
	}
}

func TestResolveVaultRoot_MapsWindowsHostPath(t *testing.T) {
	SetVaultPathMappings([]VaultPathMapping{{HostPrefix: `E:\teamwork\docs`, ContainerPrefix: "/vaults/teamwork-docs"}})
	t.Cleanup(func() { SetVaultPathMappings(nil) })
	got, mapped := ResolveVaultRoot(`e:\TeamWork\docs\aranea-agents`)
	if !mapped || filepath.ToSlash(got) != "/vaults/teamwork-docs/aranea-agents" {
		t.Fatalf("case-insensitive drive prefix should map: got=%q mapped=%v", got, mapped)
	}
	if _, mapped := ResolveVaultRoot(`E:\teamwork\docsextra`); mapped {
		t.Fatal("prefix match must stop at a path boundary")
	}
}

func TestNormalizeRootPath_MappedHostPathValidatedViaMount(t *testing.T) {
	mount := t.TempDir()
	if err := os.MkdirAll(filepath.Join(mount, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	SetVaultPathMappings([]VaultPathMapping{{HostPrefix: `E:\teamwork\docs`, ContainerPrefix: mount}})
	t.Cleanup(func() { SetVaultPathMappings(nil) })

	got, err := NormalizeRootPath(`E:/teamwork/docs/sub/`)
	if err != nil {
		t.Fatalf("mapped host path should validate via the mount: %v", err)
	}
	if got != `E:\teamwork\docs\sub` {
		t.Fatalf("stored root should stay a host path: %q", got)
	}
	if _, err := NormalizeRootPath(`E:\teamwork\docs\missing`); err == nil {
		t.Fatal("mapped path that does not exist inside the mount must be rejected")
	}
}
