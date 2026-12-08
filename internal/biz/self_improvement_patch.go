package biz

import (
	"path"
	"regexp"
	"sort"
	"strings"

	"aranea-agents/pkg/apierror"

	"github.com/bmatcuk/doublestar/v4"
)

// ── Patch file parsing (73-self-iteration-v3, design D4/D9) ─────────────────
//
// Pure helpers that inspect a Patcher-produced unified diff before it enters
// the sandbox: which files it touches (D9 protection check), which go
// packages / frontend scope it affects (G2/G3 scoping), how large it is
// (D10 cap), and whether it carries sensitive material (SEL-08).

// PatchChangeKind classifies one file change inside a unified diff.
type PatchChangeKind string

const (
	PatchChangeAdded    PatchChangeKind = "added"
	PatchChangeModified PatchChangeKind = "modified"
	PatchChangeDeleted  PatchChangeKind = "deleted"
	PatchChangeRenamed  PatchChangeKind = "renamed"
)

// PatchFileChange is one file entry parsed from a unified diff.
type PatchFileChange struct {
	Path         string // repo-relative new path (for deleted: the removed path)
	OldPath      string // repo-relative old path (renamed only)
	Kind         PatchChangeKind
	UnsafeReason string // non-empty when the diff section contains forbidden binary or symlink (120000) changes
}

// ParseUnifiedDiffFiles extracts the touched-file list from a unified diff.
// It handles git extended headers (`diff --git`, `rename from`/`rename to`,
// new/deleted file modes, symlink mode 120000, `GIT binary patch`, `Binary
// files`) as well as plain unified `---`/`+++` headers (stripping trailing
// `\t...` timestamps). Malformed or header-less input yields an empty slice.
func ParseUnifiedDiffFiles(diff string) []PatchFileChange {
	var changes []PatchFileChange

	type gitSection struct {
		active       bool
		inHunk       bool
		gitOld       string
		gitNew       string
		hdrOld       string
		hdrNew       string
		haveHdrOld   bool
		renameFrom   string
		renameTo     string
		isNew        bool
		isDeleted    bool
		unsafeReason string
	}
	var sec gitSection
	flushGit := func() {
		if !sec.active {
			return
		}
		var ch PatchFileChange
		switch {
		case sec.hdrOld != "" && sec.hdrNew != "":
			ch = classifyDiffFile(sec.hdrOld, sec.hdrNew)
		case sec.renameFrom != "" && sec.renameTo != "":
			ch = PatchFileChange{Path: sec.renameTo, OldPath: sec.renameFrom, Kind: PatchChangeRenamed}
		case sec.isNew && sec.gitNew != "":
			ch = PatchFileChange{Path: sec.gitNew, Kind: PatchChangeAdded}
		case sec.isDeleted && sec.gitOld != "":
			ch = PatchFileChange{Path: sec.gitOld, Kind: PatchChangeDeleted}
		case sec.gitOld != "" || sec.gitNew != "":
			ch = classifyDiffFile(sec.gitOld, sec.gitNew)
		}
		if ch.Path != "" || ch.OldPath != "" || sec.unsafeReason != "" {
			if ch.Path == "" && ch.OldPath == "" {
				ch = PatchFileChange{Path: "<unsafe>", Kind: PatchChangeModified}
			}
			ch.UnsafeReason = sec.unsafeReason
			changes = append(changes, ch)
		}
		sec = gitSection{}
	}

	var plainOld string
	var havePlainOld bool

	for _, rawLine := range strings.Split(diff, "\n") {
		line := strings.TrimRight(rawLine, "\r")
		if strings.HasPrefix(line, "diff --git ") {
			flushGit()
			havePlainOld = false
			oldP, newP := parseDiffGitHeader(line)
			sec = gitSection{
				active: true,
				gitOld: oldP,
				gitNew: newP,
			}
			continue
		}

		if sec.active {
			if strings.HasPrefix(line, "@@ ") {
				sec.inHunk = true
				continue
			}
			if strings.HasPrefix(line, "GIT binary patch") || strings.HasPrefix(line, "Binary files ") {
				if sec.unsafeReason == "" {
					sec.unsafeReason = "binary patch is forbidden"
				}
				continue
			}
			if !sec.inHunk {
				switch {
				case strings.HasPrefix(line, "new file mode "):
					sec.isNew = true
					if strings.TrimSpace(strings.TrimPrefix(line, "new file mode ")) == "120000" {
						sec.unsafeReason = "symlink mode 120000 is forbidden"
					}
				case strings.HasPrefix(line, "deleted file mode "):
					sec.isDeleted = true
					if strings.TrimSpace(strings.TrimPrefix(line, "deleted file mode ")) == "120000" {
						sec.unsafeReason = "symlink mode 120000 is forbidden"
					}
				case strings.HasPrefix(line, "old mode "), strings.HasPrefix(line, "new mode "):
					fields := strings.Fields(line)
					if len(fields) >= 3 && fields[2] == "120000" {
						sec.unsafeReason = "symlink mode 120000 is forbidden"
					}
				case strings.HasPrefix(line, "index "):
					fields := strings.Fields(line)
					if len(fields) >= 3 && fields[2] == "120000" {
						sec.unsafeReason = "symlink mode 120000 is forbidden"
					}
				case strings.HasPrefix(line, "rename from "):
					sec.renameFrom = stripDiffPathPrefix(strings.TrimSpace(strings.TrimPrefix(line, "rename from ")))
				case strings.HasPrefix(line, "rename to "):
					sec.renameTo = stripDiffPathPrefix(strings.TrimSpace(strings.TrimPrefix(line, "rename to ")))
				case strings.HasPrefix(line, "--- "):
					sec.hdrOld = parseUnifiedHeaderPath(strings.TrimPrefix(line, "--- "))
					sec.haveHdrOld = true
				case strings.HasPrefix(line, "+++ ") && sec.haveHdrOld:
					sec.hdrNew = parseUnifiedHeaderPath(strings.TrimPrefix(line, "+++ "))
					sec.haveHdrOld = false
				}
			}
			continue
		}

		// Plain unified diff (no preceding `diff --git` header).
		switch {
		case strings.HasPrefix(line, "GIT binary patch"):
			changes = append(changes, PatchFileChange{
				Path:         "<binary>",
				Kind:         PatchChangeModified,
				UnsafeReason: "binary patch is forbidden",
			})
		case strings.HasPrefix(line, "Binary files "):
			oldP, newP := parseBinaryFilesLine(line)
			ch := classifyDiffFile(oldP, newP)
			if ch.Path == "" {
				ch = PatchFileChange{Path: "<binary>", Kind: PatchChangeModified}
			}
			ch.UnsafeReason = "binary patch is forbidden"
			changes = append(changes, ch)
		case strings.HasPrefix(line, "--- "):
			plainOld = parseUnifiedHeaderPath(strings.TrimPrefix(line, "--- "))
			havePlainOld = true
		case strings.HasPrefix(line, "+++ ") && havePlainOld:
			newPath := parseUnifiedHeaderPath(strings.TrimPrefix(line, "+++ "))
			changes = append(changes, classifyDiffFile(plainOld, newPath))
			havePlainOld = false
		}
	}
	flushGit()
	return changes
}

// ValidateDiffSafety rejects diffs containing binary patches (`GIT binary patch`
// / `Binary files`) or symlink file modes (`120000`).
func ValidateDiffSafety(diff string) error {
	for _, c := range ParseUnifiedDiffFiles(diff) {
		if c.UnsafeReason != "" {
			return apierror.BadRequest("SELF_IMPROVEMENT", "unsafe diff (%s): %s", c.Path, c.UnsafeReason)
		}
	}
	for _, rawLine := range strings.Split(diff, "\n") {
		line := strings.TrimRight(rawLine, "\r")
		if strings.HasPrefix(line, "GIT binary patch") || strings.HasPrefix(line, "Binary files ") {
			return apierror.BadRequest("SELF_IMPROVEMENT", "unsafe diff: binary patch is forbidden")
		}
		if strings.HasPrefix(line, "new file mode 120000") ||
			strings.HasPrefix(line, "deleted file mode 120000") ||
			strings.HasPrefix(line, "old mode 120000") ||
			strings.HasPrefix(line, "new mode 120000") {
			return apierror.BadRequest("SELF_IMPROVEMENT", "unsafe diff: symlink mode 120000 is forbidden")
		}
	}
	return nil
}

// parseUnifiedHeaderPath strips trailing `\t<timestamp>` metadata from `---`/`+++`
// lines before normalizing quotes and `a/`/`b/` prefixes.
func parseUnifiedHeaderPath(raw string) string {
	if idx := strings.IndexByte(raw, '\t'); idx >= 0 {
		raw = raw[:idx]
	}
	return stripDiffPathPrefix(strings.TrimSpace(raw))
}

// parseDiffGitHeader extracts (oldPath, newPath) from `diff --git a/... b/...`.
func parseDiffGitHeader(line string) (string, string) {
	rest := strings.TrimSpace(strings.TrimPrefix(line, "diff --git "))
	if rest == "" {
		return "", ""
	}
	// Quoted paths: `diff --git "a/foo bar" "b/foo bar"`.
	if strings.HasPrefix(rest, `"`) {
		p1, tail := splitQuotedToken(rest)
		p2, _ := splitQuotedToken(strings.TrimSpace(tail))
		return stripDiffPathPrefix(p1), stripDiffPathPrefix(p2)
	}
	// Standard git format: `a/<old> b/<new>`.
	if idx := strings.Index(rest, " b/"); idx >= 0 {
		return stripDiffPathPrefix(rest[:idx]), stripDiffPathPrefix(rest[idx+1:])
	}
	fields := strings.Fields(rest)
	if len(fields) >= 2 {
		return stripDiffPathPrefix(fields[0]), stripDiffPathPrefix(fields[1])
	}
	return "", ""
}

func splitQuotedToken(s string) (token, rest string) {
	if !strings.HasPrefix(s, `"`) {
		idx := strings.IndexByte(s, ' ')
		if idx < 0 {
			return s, ""
		}
		return s[:idx], s[idx+1:]
	}
	escaped := false
	for i := 1; i < len(s); i++ {
		if escaped {
			escaped = false
			continue
		}
		if s[i] == '\\' {
			escaped = true
			continue
		}
		if s[i] == '"' {
			return s[:i+1], s[i+1:]
		}
	}
	return s, ""
}

// parseBinaryFilesLine extracts paths from `Binary files a/x and b/y differ`.
func parseBinaryFilesLine(line string) (string, string) {
	rest := strings.TrimSpace(strings.TrimPrefix(line, "Binary files "))
	rest = strings.TrimSuffix(rest, " differ")
	parts := strings.SplitN(rest, " and ", 2)
	if len(parts) != 2 {
		return "", ""
	}
	return stripDiffPathPrefix(strings.TrimSpace(parts[0])), stripDiffPathPrefix(strings.TrimSpace(parts[1]))
}

// stripDiffPathPrefix removes the a/ or b/ prefix git adds to diff paths and
// drops surrounding quotes (git quotes paths with spaces/non-ASCII).
func stripDiffPathPrefix(p string) string {
	p = strings.Trim(p, `"`)
	if strings.HasPrefix(p, "a/") || strings.HasPrefix(p, "b/") {
		return p[2:]
	}
	return p
}

func classifyDiffFile(oldPath, newPath string) PatchFileChange {
	const devNull = "/dev/null"
	switch {
	case oldPath == devNull:
		return PatchFileChange{Path: newPath, Kind: PatchChangeAdded}
	case newPath == devNull:
		return PatchFileChange{Path: oldPath, Kind: PatchChangeDeleted}
	case oldPath != newPath:
		return PatchFileChange{Path: newPath, OldPath: oldPath, Kind: PatchChangeRenamed}
	default:
		return PatchFileChange{Path: newPath, Kind: PatchChangeModified}
	}
}

// ── Affected scope derivation (design D4: G2/G3 scoping) ────────────────────

// DeriveAffectedScopes maps touched files to the go package patterns that
// must be built/tested and whether the web frontend is affected.
//
// Rules: `<dir>/foo.go` → `./<dir>/...`; root-level go files → `./`;
// anything under web/ flips the web flag. Patterns are deduped and sorted.
func DeriveAffectedScopes(changes []PatchFileChange) (goPkgs []string, webScope bool) {
	seen := map[string]bool{}
	for _, c := range changes {
		p := c.Path
		if p == "" {
			p = c.OldPath
		}
		if strings.HasPrefix(p, "web/") {
			webScope = true
			continue
		}
		if !strings.HasSuffix(p, ".go") {
			continue
		}
		dir := path.Dir(p)
		pkg := "./"
		if dir != "." {
			pkg = "./" + dir + "/..."
		}
		if !seen[pkg] {
			seen[pkg] = true
			goPkgs = append(goPkgs, pkg)
		}
	}
	sort.Strings(goPkgs)
	return goPkgs, webScope
}

// SIVerifyPlan is the kind-aware gate schedule for one patch (P0: never fall
// back to repo-wide go test ./... when the diff has no Go files).
type SIVerifyPlan struct {
	GoPkgs   []string
	WebScope bool
	Kind     SelfImprovementPatchKind
}

// PlanSIVerification derives which sandbox gates must run for a patch.
func PlanSIVerification(kind SelfImprovementPatchKind, changes []PatchFileChange) SIVerifyPlan {
	pkgs, web := DeriveAffectedScopes(changes)
	return SIVerifyPlan{GoPkgs: pkgs, WebScope: web, Kind: kind}
}

// SoftKind is true for patches that must not pay G2 (config/prompt/docs).
func (p SIVerifyPlan) SoftKind() bool {
	switch p.Kind {
	case PatchKindConfig, PatchKindPrompt, PatchKindDocs:
		return true
	default:
		return false
	}
}

// ShouldRun reports whether the pipeline should execute the gate.
// Whenever the diff touches Go packages (`len(p.GoPkgs) > 0`), g2_test MUST
// run regardless of declared PatchKind (preventing soft-kind bypass of tests).
func (p SIVerifyPlan) ShouldRun(gate SandboxGateKind) bool {
	switch gate {
	case SandboxGateBuild, SandboxGateLint, SandboxGateTest:
		return len(p.GoPkgs) > 0
	case SandboxGateWebLint:
		return p.WebScope
	default:
		return false
	}
}

// SkipReason is the console-visible explanation when ShouldRun is false.
func (p SIVerifyPlan) SkipReason(gate SandboxGateKind) string {
	switch gate {
	case SandboxGateTest:
		if p.SoftKind() {
			return "skipped: g2_test not required for " + string(p.Kind) + " patches"
		}
		return "skipped: no Go files in diff (refusing repo-wide ./...)"
	case SandboxGateBuild, SandboxGateLint:
		return "skipped: no Go files in diff"
	case SandboxGateWebLint:
		return "skipped: diff does not touch web/"
	case SandboxGateEvalBase:
		return "skipped: eval baseline gate not wired (73-self-iteration-v3 design D4)"
	default:
		return "skipped"
	}
}

// goTestFailName captures `--- FAIL: TestFoo` / `--- FAIL: TestFoo/sub`.
var goTestFailName = regexp.MustCompile(`(?m)^--- FAIL: (\S+)`)

// ParseGoTestFailures extracts failed test names from `go test` output.
// setupFailed is true for package compile/setup failures that must never be
// treated as a known-fail exemption.
func ParseGoTestFailures(output string) (tests []string, setupFailed bool) {
	if strings.Contains(output, "[setup failed]") || strings.Contains(output, "[build failed]") {
		setupFailed = true
	}
	seen := map[string]struct{}{}
	for _, m := range goTestFailName.FindAllStringSubmatch(output, -1) {
		name := strings.TrimSpace(m[1])
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		tests = append(tests, name)
	}
	return tests, setupFailed
}

// ApplyKnownFailExemption marks a failed G2 result as passed when every
// named failing test was already red on HEAD. Unknown failure shapes and
// compile/setup failures are left as failures.
func ApplyKnownFailExemption(res SandboxGateResult, exempt []string) SandboxGateResult {
	if res.Gate != SandboxGateTest || res.Passed || res.Skipped || len(exempt) == 0 {
		return res
	}
	names, setup := ParseGoTestFailures(res.Output)
	if setup || len(names) == 0 {
		return res
	}
	allow := map[string]struct{}{}
	for _, n := range exempt {
		n = strings.TrimSpace(n)
		if n != "" {
			allow[n] = struct{}{}
		}
	}
	var leftover []string
	for _, n := range names {
		if _, ok := allow[n]; !ok {
			leftover = append(leftover, n)
		}
	}
	if len(leftover) > 0 {
		return res
	}
	res.Passed = true
	note := "exempted HEAD-known failures: " + strings.Join(names, ", ")
	if strings.TrimSpace(res.Output) == "" {
		res.Output = note
	} else {
		res.Output = strings.TrimRight(res.Output, "\n") + "\n" + note
	}
	return res
}

// ── Protected file list (design D9) ─────────────────────────────────────────

// ProtectedFileRule blocks patch changes against a doublestar glob. Added
// files may be exempted (AllowAdded) for append-only areas such as DDL
// migrations and new proto files. ExcludeGlob exempts a hand-written subtree
// inside an otherwise generated directory (e.g. internal/data/ent/schema/**).
type ProtectedFileRule struct {
	Glob        string
	ExcludeGlob string
	AllowAdded  bool
	Reason      string
}

// ProtectedFileHit records one protected-file violation.
type ProtectedFileHit struct {
	Path   string
	Rule   string
	Reason string
}

// DefaultProtectedFileRules returns the D9 protection list.
func DefaultProtectedFileRules() []ProtectedFileRule {
	return []ProtectedFileRule{
		{Glob: ".github/workflows/**", Reason: "CI 工作流禁止自动修改"},
		{Glob: "Makefile", Reason: "构建入口禁止自动修改"},
		{Glob: "go.mod", Reason: "依赖清单禁止自动修改"},
		{Glob: "go.sum", Reason: "依赖锁定禁止自动修改"},
		{Glob: "api/kratos/**/*.proto", AllowAdded: true, Reason: "已有 proto 禁止自动修改（允许新增 message/service 文件）"},
		{Glob: "internal/data/sql/migrations/**", AllowAdded: true, Reason: "历史迁移文件禁止修改/删除（允许新增迁移）"},
		{Glob: "**/wire_gen.go", Reason: "wire 生成物禁止手改（须走 wire regenerate）"},
		{Glob: "**/*.pb.go", Reason: "Protobuf 生成物禁止手改（须走 make proto）"},
		{Glob: "internal/server/middleware/permission_registry_gen.go", Reason: "权限登记生成物禁止手改（须走 make api）"},
		{Glob: "internal/data/ent/**", ExcludeGlob: "internal/data/ent/schema/**", Reason: "Ent 生成物禁止手改（须走 go generate）"},
		{Glob: "internal/biz/self_improvement_*.go", Reason: "自改进核心策略与管线禁止自动修改"},
		{Glob: "internal/service/self_improvement*.go", Reason: "自改进服务与应用器禁止自动修改"},
	}
}

// CheckProtectedFiles returns every change that violates the protection
// rules (including unsafe binary/symlink diff entries). An empty result means
// the patch may proceed to verification. Renames are checked on both endpoints:
// renaming into or out of a protected path is equally forbidden.
func CheckProtectedFiles(changes []PatchFileChange, rules []ProtectedFileRule) []ProtectedFileHit {
	var hits []ProtectedFileHit
	for _, c := range changes {
		if c.UnsafeReason != "" {
			hits = append(hits, ProtectedFileHit{
				Path:   c.Path,
				Rule:   "unsafe_diff",
				Reason: c.UnsafeReason,
			})
			continue
		}
		for _, r := range rules {
			if c.Kind == PatchChangeAdded && r.AllowAdded {
				continue
			}
			if hit, ok := matchProtected(c.Path, r); ok {
				hits = append(hits, hit)
				continue
			}
			if c.Kind == PatchChangeRenamed {
				if hit, ok := matchProtected(c.OldPath, r); ok {
					hits = append(hits, hit)
				}
			}
		}
	}
	return hits
}

func matchProtected(p string, r ProtectedFileRule) (ProtectedFileHit, bool) {
	if p == "" {
		return ProtectedFileHit{}, false
	}
	if r.ExcludeGlob != "" {
		if ex, err := doublestar.Match(r.ExcludeGlob, p); err == nil && ex {
			return ProtectedFileHit{}, false
		}
	}
	ok, err := doublestar.Match(r.Glob, p)
	if err != nil || !ok {
		return ProtectedFileHit{}, false
	}
	return ProtectedFileHit{Path: p, Rule: r.Glob, Reason: r.Reason}, true
}

// ── Diff size cap (design D10: patch.max_diff_lines) ────────────────────────

// DefaultMaxDiffLines is the governance cap on patch size (design D10).
const DefaultMaxDiffLines = 500

// ComputeDiffStats counts files / added / removed lines in a unified diff.
// The +++/--- file headers are not counted as content lines.
func ComputeDiffStats(diff string) DiffStats {
	var stats DiffStats
	for _, line := range strings.Split(diff, "\n") {
		switch {
		case strings.HasPrefix(line, "diff --git "):
			stats.Files++
		case strings.HasPrefix(line, "+++"):
			// file header, not content
		case strings.HasPrefix(line, "---"):
			// file header, not content
		case strings.HasPrefix(line, "+"):
			stats.Additions++
		case strings.HasPrefix(line, "-"):
			stats.Deletions++
		}
	}
	return stats
}

// ValidateDiffSize rejects patches whose changed-line count (additions +
// deletions) exceeds maxLines. maxLines <= 0 falls back to DefaultMaxDiffLines.
func ValidateDiffSize(diff string, maxLines int) error {
	if maxLines <= 0 {
		maxLines = DefaultMaxDiffLines
	}
	stats := ComputeDiffStats(diff)
	if total := stats.Additions + stats.Deletions; total > maxLines {
		return apierror.BadRequest("SELF_IMPROVEMENT", "diff 规模超限：变更 %d 行（+%d/-%d），上限 %d 行",
			total, stats.Additions, stats.Deletions, maxLines)
	}
	return nil
}

// ── Sensitive content scan (SEL-08, reused from V2 preview patterns) ────────
//
// The patterns mirror internal/tools/preview's redaction set. They are
// duplicated here deliberately: biz must not depend on the tools layer, and
// the scan returns hit *kinds* (never the matched secret material) so reports
// stay leak-free.

var sensitivePatterns = []struct {
	kind string
	re   *regexp.Regexp
}{
	{"openai_key", regexp.MustCompile(`\bsk-[a-zA-Z0-9]{10,}\b`)},
	{"anthropic_key", regexp.MustCompile(`\bsk-ant-[a-zA-Z0-9\-]{10,}\b`)},
	{"xai_key", regexp.MustCompile(`\bxai-[a-zA-Z0-9]{8,}\b`)},
	{"aws_access_key", regexp.MustCompile(`\bAKIA[A-Z0-9]{16}\b`)},
	{"github_pat", regexp.MustCompile(`\bghp_[a-zA-Z0-9]{20,}\b`)},
	{"google_api_key", regexp.MustCompile(`\bAIza[0-9A-Za-z\-_]{30,}\b`)},
	{"slack_token", regexp.MustCompile(`\bxox[bpar]-[a-zA-Z0-9\-]{10,}\b`)},
	{"stripe_key", regexp.MustCompile(`\b[sr]k_(live|test)_[a-zA-Z0-9]{10,}\b`)},
	{"jwt", regexp.MustCompile(`\beyJ[a-zA-Z0-9\-_]+\.[a-zA-Z0-9\-_]+\.[a-zA-Z0-9\-_]+\b`)},
	{"private_key", regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`)},
	{"dsn_password", regexp.MustCompile(`(?i)(postgres|mysql|redis|mongodb|amqp|nats)://[^:]+:[^@]+@`)},
	{"generic_secret", regexp.MustCompile(`(?i)(api[_-]?key|secret|token|password|authorization|bearer)\s*[:=]\s*\S{8,}`)},
}

// DetectSensitiveContent scans patch content for credential-like material and
// returns the deduplicated list of hit kinds (e.g. "openai_key"). Any non-empty
// result must block the patch (SEL-08).
func DetectSensitiveContent(diff string) []string {
	var kinds []string
	seen := map[string]bool{}
	for _, p := range sensitivePatterns {
		if seen[p.kind] {
			continue
		}
		if p.re.MatchString(diff) {
			seen[p.kind] = true
			kinds = append(kinds, p.kind)
		}
	}
	return kinds
}
