package biz

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// CodingTaskOutcome is the normalized engineering result produced by a coding
// agent run (Fleet / AgentBridge / Worktree / ACP) for production coding memory
// ingestion.
type CodingTaskOutcome struct {
	CodingTaskID    string
	Repo            string
	Branch          string
	CommitSHA       string
	VersionRange    string
	TaskType        string // bug_fix | new_feature | pitfall | architecture (auto-inferred if empty)
	Prompt          string
	Summary         string
	RootCause       string
	Pitfall         string
	ErrorOutput     string
	TestOutput      string
	VerificationCmd string
	// HumanApproved marks an outcome a human reviewer accepted. It is recorded
	// as its own verification status (human_approved), never as a test pass:
	// "a person said yes" and "the tests ran green" are different evidence.
	HumanApproved bool
	ChangedFiles  []string
	Symbols       []string
	DiffExcerpt   string

	ScopeType       string // defaults to "workspace" if WorkspaceID/ScopeID present else "user"
	ScopeID         string
	UserID          string
	AgentID         string
	SourceSessionID string
}

// CodingRecallRequest describes the coding task about to be dispatched so
// CodeMemoryBridge can build a high-signal, repository-isolated recall query.
type CodingRecallRequest struct {
	Repo           string
	Branch         string
	Prompt         string
	FilePaths      []string
	Symbols        []string
	ErrorSignature string
}

// CodingMemoryHit is one recalled coding memory item prepared for prompt
// injection into a coding agent.
type CodingMemoryHit struct {
	ID              string
	FactKind        string
	Statement       string
	DetailsMarkdown string
	MetadataJSON    string
	Score           float64
}

// CodeMemoryBridge converts verified coding-agent outcomes into unified
// FactWriteCandidates (for FactWritePipeline) and formats recalled coding
// experiences into anti-noise <coding_memory> prompt blocks.
type CodeMemoryBridge struct {
	MaxDetailsRunes int
	// PromptOnlyMinScore is the base relevance a hit needs when the request has
	// no concrete anchor (file path or error signature) to check it against.
	PromptOnlyMinScore float64
	// PromptOnlyMaxHits caps how many unanchored hits may be injected.
	PromptOnlyMaxHits int
	// RelativeCut drops hits scoring below this fraction of the best hit.
	RelativeCut float64
}

// Verification statuses recorded in CodeExperienceMeta.VerificationStatus.
const (
	CodeVerificationPassed        = "passed"
	CodeVerificationFailed        = "failed"
	CodeVerificationUnverified    = "unverified"
	CodeVerificationStale         = "stale"
	CodeVerificationHumanApproved = "human_approved"
)

// codingMemoryApplicabilityNote heads every injected coding memory block.
// Reusing a past fix without re-checking it against the current code is a
// documented failure mode (MemDev-Bench, arXiv 2610.27524).
const codingMemoryApplicabilityNote = "以下是本仓库过去任务的经验摘录。做法不一定适用于当前任务：先对照当前代码确认文件、函数和报错是否一致，不一致就忽略。\n"

// NewCodeMemoryBridge creates a CodeMemoryBridge with sane defaults.
func NewCodeMemoryBridge() *CodeMemoryBridge {
	return &CodeMemoryBridge{
		MaxDetailsRunes:    6000,
		PromptOnlyMinScore: 0.5,
		PromptOnlyMaxHits:  2,
		RelativeCut:        0.5,
	}
}

var (
	codePassSignalRe = regexp.MustCompile(`(?im)(^---\s+PASS:|^ok\s+\S+|\b[1-9]\d*\s+passed\b|test result:\s*ok\b|Tests:\s*[1-9]\d*\s+passed|PASS\s+\S+\.(?:spec|test)\.[jt]sx?)`)
	codeFailSignalRe = regexp.MustCompile(`(?im)(^---\s+FAIL:|^FAIL\s+\S+|\b[1-9]\d*\s+failed\b|test result:\s*FAILED\b|AssertionError:|panic:|Traceback \(most recent call last\))`)
	codeErrSigLineRe = regexp.MustCompile(`(?i)(panic:|fatal:|error:|exception:|assert|undefined:|cannot |failed to |status [45]\d\d|nil pointer|race detected|segmentation fault|syntaxerror|typeerror|valueerror|keyerror|importerror|attributeerror)`)
	codeFixPromptRe  = regexp.MustCompile(`(?i)(^fix(?:\([^)]+\))?:|\bbug\b|\bfix\b|\bcrash\b|\bpanic\b|\berror\b|\bregression\b|修复|报错|异常|崩溃|故障)`)
	codeArchPromptRe = regexp.MustCompile(`(?i)(\barchitect|\brefactor|\bmigrat|\bcontract\b|\bschema\b|架构|重构|规范|契约)`)
)

// DetectVerificationStatus inspects multi-language test output (Go, Python
// pytest, JS/TS vitest/jest, Rust cargo test) to determine verification status.
func DetectVerificationStatus(testOutput string) string {
	out := strings.TrimSpace(testOutput)
	if out == "" {
		return "unverified"
	}
	hasFail := codeFailSignalRe.MatchString(out)
	hasPass := codePassSignalRe.MatchString(out)
	switch {
	case hasPass && !hasFail:
		return "passed"
	case hasFail:
		return "failed"
	default:
		return "unverified"
	}
}

// ExtractErrorSignature picks the most discriminative single error line from
// stack traces or compiler/test output. Returns empty string when no genuine
// error pattern is present (preventing normal feature prompts from being
// misclassified as error signatures and penalizing historical code_fix hits).
func ExtractErrorSignature(errorOutput string) string {
	for _, line := range strings.Split(errorOutput, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || len(line) < 6 {
			continue
		}
		if codeErrSigLineRe.MatchString(line) {
			return truncateCodeRunes(line, 200)
		}
	}
	return ""
}

// errorSignatureFromErrorOutput is the write-side variant for text that is
// known to be error output (CodingTaskOutcome.ErrorOutput). Server and
// protocol replies such as an IMAP "NO Unsafe Login ..." carry none of the
// keywords ExtractErrorSignature looks for; when the output is that short
// (one or two lines), the first line is the signature. Prompts must keep
// using ExtractErrorSignature: a short prompt is not an error.
func errorSignatureFromErrorOutput(errorOutput string) string {
	if sig := ExtractErrorSignature(errorOutput); sig != "" {
		return sig
	}
	var lines []string
	for _, line := range strings.Split(errorOutput, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	if len(lines) == 0 || len(lines) > 2 || len(lines[0]) < 6 {
		return ""
	}
	return truncateCodeRunes(lines[0], 200)
}

// BuildWriteCandidates converts a CodingTaskOutcome into unified
// FactWriteCandidates. Unverified runs with neither a verified test pass nor an
// explicit pitfall/root-cause note are dropped to prevent noisy draft pollution.
func (b *CodeMemoryBridge) BuildWriteCandidates(in CodingTaskOutcome) []FactWriteCandidate {
	repo := NormalizeLogicalRepoID(in.Repo)
	verStatus := DetectVerificationStatus(in.TestOutput)
	if verStatus != CodeVerificationPassed && in.HumanApproved {
		verStatus = CodeVerificationHumanApproved
	}
	errSig := errorSignatureFromErrorOutput(in.ErrorOutput)
	summary := strings.TrimSpace(in.Summary)
	rootCause := strings.TrimSpace(in.RootCause)
	pitfall := strings.TrimSpace(in.Pitfall)

	// Anti-noise gate: require either a verified test pass or human approval
	// with a summary, or an explicit pitfall / root-cause postmortem.
	if verStatus != CodeVerificationPassed && verStatus != CodeVerificationHumanApproved && pitfall == "" && rootCause == "" {
		return nil
	}
	if summary == "" && pitfall == "" && rootCause == "" {
		return nil
	}

	taskType := strings.TrimSpace(in.TaskType)
	factKind := FactKindCodeFeature
	switch taskType {
	case "bug_fix":
		factKind = FactKindCodeFix
	case "pitfall":
		factKind = FactKindCodePitfall
	case "architecture":
		factKind = FactKindCodeArchitecture
	case "new_feature":
		factKind = FactKindCodeFeature
	default:
		switch {
		case verStatus == "failed" || pitfall != "":
			taskType = "pitfall"
			factKind = FactKindCodePitfall
		case errSig != "" || rootCause != "" || codeFixPromptRe.MatchString(in.Prompt+" "+summary):
			taskType = "bug_fix"
			factKind = FactKindCodeFix
		case codeArchPromptRe.MatchString(in.Prompt + " " + summary):
			taskType = "architecture"
			factKind = FactKindCodeArchitecture
		default:
			taskType = "new_feature"
			factKind = FactKindCodeFeature
		}
	}

	files := make([]string, 0, len(in.ChangedFiles))
	for _, f := range in.ChangedFiles {
		if nf := NormalizeRepoRelativePath(f); nf != "" {
			files = append(files, nf)
		}
	}
	meta := CodeExperienceMeta{
		Repo:               repo,
		Branch:             strings.TrimSpace(in.Branch),
		CommitSHA:          strings.TrimSpace(in.CommitSHA),
		VersionRange:       strings.TrimSpace(in.VersionRange),
		TaskType:           taskType,
		CodingTaskID:       strings.TrimSpace(in.CodingTaskID),
		FilePaths:          files,
		Symbols:            in.Symbols,
		ErrorSignature:     errSig,
		RootCause:          rootCause,
		VerificationStatus: verStatus,
		VerificationCmd:    strings.TrimSpace(in.VerificationCmd),
	}
	lifecycle := CodeMemoryLifecycleRepoVerified
	branchLower := strings.ToLower(strings.TrimSpace(in.Branch))
	verCmd := strings.TrimSpace(in.VerificationCmd)
	humanReviewed := in.HumanApproved || verCmd == "human_review:approve" || verCmd == "fleet_review_note"
	if branchLower != "" && branchLower != "main" && branchLower != "master" && branchLower != "dev" && branchLower != "trunk" &&
		!humanReviewed {
		lifecycle = CodeMemoryLifecycleBranchLocal
	}
	// Human review already lands on the repo_verified lifecycle above. It is
	// not passed through PromoteBranchLocalMetadata, which is for merges and
	// would overwrite the verification status with "passed".
	metaJSON := MergeFactMetadataJSON("", FactMetadataEnvelope{
		SchemaVersion: 1,
		Modality:      MemoryModalityCode,
		Domain:        MemoryDomainCode,
		Lifecycle:     lifecycle,
		Code:          &meta,
	})

	stmt := buildCodeStatement(repo, factKind, files, errSig, rootCause, pitfall, summary, verStatus)
	if stmt == "" {
		return nil
	}
	maxDetails := 6000
	if b != nil && b.MaxDetailsRunes > 0 {
		maxDetails = b.MaxDetailsRunes
	}
	details := buildCodeDetailsMarkdown(stmt, in, meta, maxDetails)

	scopeType := strings.TrimSpace(in.ScopeType)
	scopeID := strings.TrimSpace(in.ScopeID)
	if scopeType == "" {
		if scopeID != "" {
			scopeType = "workspace"
		} else {
			scopeType = "user"
			scopeID = strings.TrimSpace(in.UserID)
		}
	}
	conf := 0.85
	imp := 0.70
	switch verStatus {
	case CodeVerificationPassed:
		conf = 0.92
		imp = 0.80
	case CodeVerificationHumanApproved:
		conf = 0.88
		imp = 0.76
	}
	tags := buildCodeTags(repo, taskType, verStatus, files)
	tagsBytes, _ := json.Marshal(tags)

	return []FactWriteCandidate{{
		Statement:       stmt,
		DetailsMarkdown: details,
		FactKind:        factKind,
		Modality:        MemoryModalityCode,
		MetadataJSON:    metaJSON,
		Confidence:      conf,
		Importance:      imp,
		TagsJSON:        string(tagsBytes),
		ScopeType:       scopeType,
		ScopeID:         scopeID,
		UserID:          strings.TrimSpace(in.UserID),
		AgentID:         strings.TrimSpace(in.AgentID),
		SourceKind:      "coding_bridge",
		SourceSessionID: strings.TrimSpace(in.SourceSessionID),
	}}
}

// BuildRecallQuery constructs a concise, high-signal query string combining
// repository identity, target file paths, symbols, error signature, and prompt.
func (b *CodeMemoryBridge) BuildRecallQuery(req CodingRecallRequest) string {
	var parts []string
	if repo := NormalizeLogicalRepoID(req.Repo); repo != "" {
		parts = append(parts, repo)
	}
	if sig := strings.TrimSpace(req.ErrorSignature); sig != "" {
		parts = append(parts, truncateCodeRunes(sig, 160))
	}
	for i, f := range req.FilePaths {
		if i >= 6 {
			break
		}
		if nf := NormalizeRepoRelativePath(f); nf != "" {
			parts = append(parts, nf)
		}
	}
	var syms []string
	for i, sym := range req.Symbols {
		if i >= 8 {
			break
		}
		if s := strings.TrimSpace(sym); s != "" {
			syms = append(syms, s)
		}
	}
	if len(syms) > 0 {
		parts = append(parts, ExpandCodeIdentifiers(strings.Join(syms, " ")))
	}
	if p := strings.TrimSpace(req.Prompt); p != "" {
		parts = append(parts, truncateCodeRunes(p, 240))
	}
	return strings.TrimSpace(strings.Join(parts, " "))
}

// FilterAndRankHits enforces strict repository isolation (anti-noise rule #1),
// promotes verified fixes matching the target files/symbols/error signature,
// and applies the applicability gate (anti-noise rule #2):
//   - when the request names a file or an error signature, a hit must match at
//     least one concrete anchor (same file, same symbol, same error signature)
//     to be injected; one architecture/contract memory may pass on relevance;
//   - when the request has no such anchor, only hits whose base relevance
//     clears PromptOnlyMinScore pass, at most PromptOnlyMaxHits of them;
//   - finally hits scoring below RelativeCut x the best hit are dropped.
//
// Injecting similar-looking but non-applicable experience is what costs a
// coding agent under noisy memory (AML Cycle 2 coding track: 64.00 relevant vs
// 60.00 noisy; VibeMemBench arXiv 2609.23570).
func (b *CodeMemoryBridge) FilterAndRankHits(req CodingRecallRequest, hits []CodingMemoryHit, limit int) []CodingMemoryHit {
	if len(hits) == 0 {
		return nil
	}
	if limit <= 0 {
		limit = 5
	}
	promptOnlyMin, promptOnlyMax, relCut := 0.5, 2, 0.5
	if b != nil {
		if b.PromptOnlyMinScore > 0 {
			promptOnlyMin = b.PromptOnlyMinScore
		}
		if b.PromptOnlyMaxHits > 0 {
			promptOnlyMax = b.PromptOnlyMaxHits
		}
		if b.RelativeCut > 0 {
			relCut = b.RelativeCut
		}
	}
	targetRepo := NormalizeLogicalRepoID(req.Repo)
	targetFiles := make(map[string]struct{}, len(req.FilePaths))
	for _, f := range req.FilePaths {
		if nf := strings.ToLower(NormalizeRepoRelativePath(f)); nf != "" {
			targetFiles[nf] = struct{}{}
		}
	}
	targetSyms := make(map[string]struct{}, len(req.Symbols))
	for _, s := range req.Symbols {
		if ls := strings.ToLower(strings.TrimSpace(s)); ls != "" {
			targetSyms[ls] = struct{}{}
		}
	}
	targetErrSig := strings.ToLower(strings.TrimSpace(req.ErrorSignature))
	targetErrTokens := tokenizeCodeErrorSig(targetErrSig)
	// Symbols alone do not anchor a request: prompt symbol extraction and graph
	// expansion are both noisy. A file path or an error signature does.
	anchored := len(targetFiles) > 0 || targetErrSig != ""

	type ranked struct {
		hit    CodingMemoryHit
		score  float64
		strong bool
		arch   bool
	}
	scored := make([]ranked, 0, len(hits))
	for _, h := range hits {
		env := ParseFactMetadataEnvelope(h.MetadataJSON)
		if targetRepo != "" && env.Code != nil && env.Code.Repo != "" && env.Code.Repo != targetRepo {
			// Strict repository isolation: never contaminate repo A with repo B patches.
			continue
		}
		base := h.Score
		s := base
		strong := false
		// Task-outcome feedback: once a memory has accompanied at least two
		// tasks, its smoothed success rate moves it by up to +/-0.10.
		if o := env.Outcome; o != nil && o.Succeeded+o.Failed >= 2 {
			s += 0.2 * (o.SuccessRate() - 0.5)
		}
		if env.Code != nil {
			switch env.Code.VerificationStatus {
			case CodeVerificationPassed:
				s += 0.25
			case CodeVerificationHumanApproved:
				s += 0.15
			case CodeVerificationStale:
				s -= 0.25
			case CodeVerificationFailed:
				if h.FactKind != FactKindCodePitfall {
					s -= 0.15
				} else {
					// Verified negative pitfall / anti-pattern (ReasoningBank).
					s += 0.10
				}
			}
			for _, f := range env.Code.FilePaths {
				if _, ok := targetFiles[strings.ToLower(f)]; ok {
					s += 0.30
					strong = true
					break
				}
			}
			for _, sym := range env.Code.Symbols {
				if _, ok := targetSyms[strings.ToLower(sym)]; ok {
					s += 0.20
					strong = true
					break
				}
			}
			if targetErrSig != "" {
				hitErr := strings.ToLower(strings.TrimSpace(env.Code.ErrorSignature))
				if hitErr != "" {
					switch {
					case hitErr == targetErrSig || strings.Contains(hitErr, targetErrSig) || strings.Contains(targetErrSig, hitErr):
						s += 0.35
						strong = true
					case len(targetErrTokens) > 0:
						overlap := codeTokenOverlapRatio(targetErrTokens, tokenizeCodeErrorSig(hitErr))
						if overlap >= 0.5 {
							s += 0.22 * overlap
							strong = true
						} else if overlap == 0 {
							// CAMBench noise source #1 mitigation: different error
							// signature on similar symptom gets penalized.
							s -= 0.10
						}
					}
				}
			}
		}
		arch := h.FactKind == FactKindCodeArchitecture
		if !strong {
			// Unanchored hits only pass on their own relevance, never on bonuses.
			if base < promptOnlyMin {
				continue
			}
			if anchored && !arch {
				continue
			}
		}
		scored = append(scored, ranked{hit: h, score: s, strong: strong, arch: arch})
	}
	sort.SliceStable(scored, func(i, j int) bool {
		return scored[i].score > scored[j].score
	})
	if len(scored) > 0 {
		top := scored[0].score
		kept := scored[:0]
		weak, weakArch := 0, 0
		for _, r := range scored {
			if top > 0 && r.score < relCut*top {
				continue
			}
			if !r.strong {
				if anchored {
					if weakArch >= 1 {
						continue
					}
					weakArch++
				} else {
					if weak >= promptOnlyMax {
						continue
					}
					weak++
				}
			}
			kept = append(kept, r)
		}
		scored = kept
	}
	if len(scored) > limit {
		scored = scored[:limit]
	}
	out := make([]CodingMemoryHit, len(scored))
	for i, r := range scored {
		h := r.hit
		h.Score = r.score
		out[i] = h
	}
	return out
}

// FormatCodingMemoryCue renders recalled coding memories as whole, never-mid-unit-
// truncated blocks inside <coding_memory>...</coding_memory> within maxRunes.
func (b *CodeMemoryBridge) FormatCodingMemoryCue(hits []CodingMemoryHit, maxRunes int) string {
	if len(hits) == 0 {
		return ""
	}
	if maxRunes <= 0 {
		maxRunes = 4000
	}
	const header = "<coding_memory>\n" + codingMemoryApplicabilityNote
	const footer = "</coding_memory>"
	budget := maxRunes - utf8.RuneCountInString(header) - utf8.RuneCountInString(footer)
	if budget <= 0 {
		return ""
	}
	var blocks []string
	used := 0
	for _, h := range hits {
		body := strings.TrimSpace(h.DetailsMarkdown)
		if body == "" {
			body = strings.TrimSpace(h.Statement)
		}
		if body == "" {
			continue
		}
		entry := fmt.Sprintf("- [%s] %s\n", h.FactKind, body)
		n := utf8.RuneCountInString(entry)
		// Never mid-unit truncate code blocks: fall back to concise statement
		// or skip the unit if it exceeds the remaining budget.
		if used+n > budget {
			shortEntry := fmt.Sprintf("- [%s] %s\n", h.FactKind, strings.TrimSpace(h.Statement))
			sn := utf8.RuneCountInString(shortEntry)
			if used+sn > budget {
				continue
			}
			entry = shortEntry
			n = sn
		}
		blocks = append(blocks, entry)
		used += n
	}
	if len(blocks) == 0 {
		return ""
	}
	return header + strings.Join(blocks, "") + footer
}

func buildCodeStatement(repo, factKind string, files []string, errSig, rootCause, pitfall, summary, verStatus string) string {
	var b strings.Builder
	if repo != "" {
		fmt.Fprintf(&b, "[%s] ", repo)
	}
	b.WriteString(factKind)
	if len(files) > 0 {
		capFiles := files
		if len(capFiles) > 3 {
			capFiles = capFiles[:3]
		}
		fmt.Fprintf(&b, "(%s)", strings.Join(capFiles, ", "))
	}
	b.WriteString(": ")
	switch {
	case pitfall != "":
		b.WriteString(truncateCodeRunes(pitfall, 220))
	case rootCause != "" && summary != "":
		b.WriteString(truncateCodeRunes(rootCause, 140))
		b.WriteString(" -> ")
		b.WriteString(truncateCodeRunes(summary, 180))
	case summary != "":
		b.WriteString(truncateCodeRunes(summary, 240))
	default:
		b.WriteString(truncateCodeRunes(rootCause, 240))
	}
	if errSig != "" && !strings.Contains(strings.ToLower(b.String()), strings.ToLower(truncateCodeRunes(errSig, 40))) {
		fmt.Fprintf(&b, " | err=%s", truncateCodeRunes(errSig, 100))
	}
	if verStatus != "" {
		fmt.Fprintf(&b, " [%s]", verStatus)
	}
	return strings.TrimSpace(b.String())
}

// codeVerdictLines returns up to max lines of test output that carry a pass or
// fail verdict, so a card shows the outcome without the whole log.
func codeVerdictLines(out string, max int) []string {
	var lines []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if codePassSignalRe.MatchString(line) || codeFailSignalRe.MatchString(line) {
			lines = append(lines, truncateCodeRunes(line, 200))
			if len(lines) >= max {
				break
			}
		}
	}
	return lines
}

// buildCodeDetailsMarkdown renders one task card. Besides what changed it
// keeps the process a later task can reuse: what the task asked for, what
// failed before the fix, and the final test verdict. Compressed memories that
// drop process information lose to raw trajectories (MemDev-Bench, arXiv
// 2610.27524).
func buildCodeDetailsMarkdown(stmt string, in CodingTaskOutcome, meta CodeExperienceMeta, maxRunes int) string {
	var b strings.Builder
	b.WriteString(stmt)
	if task := strings.TrimSpace(in.Prompt); task != "" {
		fmt.Fprintf(&b, "\nTask: %s", truncateCodeRunes(strings.Join(strings.Fields(task), " "), 300))
	}
	if meta.RootCause != "" {
		fmt.Fprintf(&b, "\nRoot cause: %s", meta.RootCause)
	}
	if meta.VerificationStatus == CodeVerificationPassed && meta.ErrorSignature != "" {
		fmt.Fprintf(&b, "\nFailed before the fix: %s", meta.ErrorSignature)
	}
	if verdicts := codeVerdictLines(in.TestOutput, 4); len(verdicts) > 0 {
		fmt.Fprintf(&b, "\nFinal test output: %s", strings.Join(verdicts, " | "))
	}
	if strings.TrimSpace(in.Pitfall) != "" {
		fmt.Fprintf(&b, "\nPitfall: %s", strings.TrimSpace(in.Pitfall))
	}
	if len(meta.FilePaths) > 0 {
		fmt.Fprintf(&b, "\nFiles: %s", strings.Join(meta.FilePaths, ", "))
	}
	if len(meta.Symbols) > 0 {
		fmt.Fprintf(&b, "\nSymbols: %s", strings.Join(meta.Symbols, ", "))
	}
	if meta.VerificationCmd != "" {
		fmt.Fprintf(&b, "\nVerification (%s): `%s`", meta.VerificationStatus, meta.VerificationCmd)
	}
	if diff := strings.TrimSpace(in.DiffExcerpt); diff != "" {
		rem := maxRunes - utf8.RuneCountInString(b.String()) - 24
		if rem > 120 {
			fmt.Fprintf(&b, "\n```diff\n%s\n```", truncateCodeRunes(diff, rem))
		}
	}
	return truncateCodeRunes(b.String(), maxRunes)
}

func buildCodeTags(repo, taskType, verStatus string, files []string) []string {
	tags := []string{"code", taskType, "verify:" + verStatus}
	if repo != "" {
		tags = append(tags, "repo:"+repo)
	}
	for i, f := range files {
		if i >= 4 {
			break
		}
		tags = append(tags, "file:"+f)
	}
	return tags
}

func truncateCodeRunes(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	if maxRunes <= 0 || utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	r := []rune(s)
	if maxRunes > 1 {
		return string(r[:maxRunes-1]) + "…"
	}
	return string(r[:maxRunes])
}

var codeErrSplitRe = regexp.MustCompile(`[^a-z0-9_]+`)

func tokenizeCodeErrorSig(sig string) map[string]struct{} {
	if sig == "" {
		return nil
	}
	parts := codeErrSplitRe.Split(strings.ToLower(sig), -1)
	out := make(map[string]struct{}, len(parts))
	for _, p := range parts {
		if len(p) < 3 {
			continue
		}
		switch p {
		case "error", "failed", "from", "with", "that", "this", "line", "file", "code":
			continue
		}
		out[p] = struct{}{}
	}
	return out
}

func codeTokenOverlapRatio(a, b map[string]struct{}) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	inter := 0
	for k := range a {
		if _, ok := b[k]; ok {
			inter++
		}
	}
	denom := len(a)
	if len(b) < denom {
		denom = len(b)
	}
	return float64(inter) / float64(denom)
}
