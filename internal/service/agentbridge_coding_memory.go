package service

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/biz/agentbridge"
	"aranea-agents/pkg/loggateway"
	"aranea-agents/pkg/safego"
)

const (
	codingMemoryRecallTimeout  = 2 * time.Second
	codingMemoryRecordTimeout  = 10 * time.Second
	codingMemoryGitTimeout     = 2 * time.Second
	codingMemoryCueMaxRunes    = 3200
	codingMemoryMaxDiffRunes   = 4000
	codingMemoryWarmCooldown   = 30 * time.Minute
	codingMemoryWarmMaxEntries = 512
)

var (
	codingPromptFilePathRe = regexp.MustCompile(`(?i)(?:^|[\s"'(\[])([a-z0-9_.\-/\\]+\.(?:go|py|ts|tsx|js|jsx|rs|java|kt|cpp|cc|h|hpp|sql|vue|sass|scss|css|yaml|yml|proto|md))`)
	codingPromptSymbolRe   = regexp.MustCompile(`\b([A-Z][a-zA-Z0-9]{2,}(?:[A-Z][a-zA-Z0-9]+)*|[a-z_][a-z0-9_]*_[a-z0-9_]+)\b`)
	repoWarmStartMu        sync.Mutex
	repoWarmStartedAt      = map[string]time.Time{}
)

// shouldTriggerRepoWarmStart enforces per-(workspace, repo) singleflight and
// cooldown so empty-hit dispatches never hammer `git log` repeatedly.
func shouldTriggerRepoWarmStart(workspaceID, repoName string, now time.Time) bool {
	key := strings.ToLower(strings.TrimSpace(workspaceID)) + "|" + strings.ToLower(strings.TrimSpace(repoName))
	if key == "|" {
		return false
	}
	repoWarmStartMu.Lock()
	defer repoWarmStartMu.Unlock()
	if prev, ok := repoWarmStartedAt[key]; ok && now.Sub(prev) < codingMemoryWarmCooldown {
		return false
	}
	if len(repoWarmStartedAt) >= codingMemoryWarmMaxEntries {
		for k, ts := range repoWarmStartedAt {
			if now.Sub(ts) >= codingMemoryWarmCooldown {
				delete(repoWarmStartedAt, k)
			}
		}
		if len(repoWarmStartedAt) >= codingMemoryWarmMaxEntries {
			repoWarmStartedAt = map[string]time.Time{}
		}
	}
	repoWarmStartedAt[key] = now
	return true
}

// resolveUniqueProjectForCodingMemory resolves projectQuery to one unambiguous
// CodingProject (exact ID/Name match first; substring match only if unique).
// Returns ambiguous=true when multiple projects match a substring so pre-dispatch
// recall never injects memories from the wrong repository.
func resolveUniqueProjectForCodingMemory(projs []*agentbridge.CodingProject, projectQuery string) (repoName, repoPath string, ambiguous bool) {
	q := strings.TrimSpace(projectQuery)
	if q == "" {
		return "", "", false
	}
	qLow := strings.ToLower(q)
	// Pass 1: exact match on ID or Name always wins unconditionally.
	for _, p := range projs {
		if p == nil {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(p.ID), q) || strings.EqualFold(strings.TrimSpace(p.Name), q) {
			return firstNonEmptyCodingStr(p.Name, p.ID), strings.TrimSpace(p.Path), false
		}
	}
	// Pass 2: substring match is accepted ONLY when unambiguous (exactly 1 hit).
	var matches []*agentbridge.CodingProject
	for _, p := range projs {
		if p == nil {
			continue
		}
		if strings.Contains(strings.ToLower(strings.TrimSpace(p.Name)), qLow) {
			matches = append(matches, p)
		}
	}
	if len(matches) == 1 {
		return firstNonEmptyCodingStr(matches[0].Name, matches[0].ID), strings.TrimSpace(matches[0].Path), false
	}
	if len(matches) > 1 {
		return "", "", true
	}
	return q, "", false
}

// SetCodingMemory binds the unified CodingMemoryUsecase onto AgentBridgeService
// so coding tasks automatically recall verified repository-isolated experiences
// prior to dispatch and sediment verified outcomes upon completion.
func (s *AgentBridgeService) SetCodingMemory(uc *biz.CodingMemoryUsecase) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.codingMemory = uc
	s.mu.Unlock()
}

func (s *AgentBridgeService) codingMemoryUsecase() *biz.CodingMemoryUsecase {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	uc := s.codingMemory
	s.mu.RUnlock()
	return uc
}

// LocalGitRepoInspector implements biz.RepoGitInspector using local `git rev-list`
// and `os.Stat` with a 60s TTL cache so EvaluateCodeStaleness detects real file
// deletion and commit churn on pre-dispatch recall without slowing down hot paths.
type LocalGitRepoInspector struct {
	mu    sync.RWMutex
	cache map[string]gitInspectCacheEntry
}

type gitInspectCacheEntry struct {
	commits  int
	existing map[string]bool
	expires  time.Time
}

func NewLocalGitRepoInspector() *LocalGitRepoInspector {
	return &LocalGitRepoInspector{cache: make(map[string]gitInspectCacheEntry)}
}

var gitHexSHARe = regexp.MustCompile(`^[0-9a-fA-F]{4,40}$`)

func (g *LocalGitRepoInspector) InspectRepoFiles(ctx context.Context, repo, repoPath, commitSHA string, files []string) (int, map[string]bool) {
	if g == nil || strings.TrimSpace(repoPath) == "" || len(files) == 0 {
		return 0, nil
	}
	cleanRoot := filepath.Clean(repoPath)
	safeFiles := make([]string, 0, len(files))
	for _, fp := range files {
		nf := biz.NormalizeRepoRelativePath(fp)
		if nf == "" || strings.HasPrefix(nf, "..") || strings.HasPrefix(nf, "-") {
			continue
		}
		full := filepath.Join(cleanRoot, filepath.FromSlash(nf))
		if rel, rerr := filepath.Rel(cleanRoot, full); rerr != nil || strings.HasPrefix(rel, "..") {
			continue
		}
		safeFiles = append(safeFiles, nf)
	}
	if len(safeFiles) == 0 {
		return 0, nil
	}
	key := cleanRoot + "|" + commitSHA + "|" + strings.Join(safeFiles, ",")
	now := time.Now()
	g.mu.RLock()
	if ent, ok := g.cache[key]; ok && now.Before(ent.expires) {
		g.mu.RUnlock()
		return ent.commits, ent.existing
	}
	g.mu.RUnlock()

	existing := make(map[string]bool, len(safeFiles))
	for _, nf := range safeFiles {
		_, err := os.Stat(filepath.Join(cleanRoot, filepath.FromSlash(nf)))
		existing[nf] = (err == nil)
	}
	commits := 0
	if sha := strings.TrimSpace(commitSHA); gitHexSHARe.MatchString(sha) {
		gctx, cancel := context.WithTimeout(ctx, 1200*time.Millisecond)
		args := append([]string{"-C", cleanRoot, "rev-list", "--count", sha + "..HEAD", "--"}, safeFiles...)
		if out, err := exec.CommandContext(gctx, "git", args...).Output(); err == nil {
			if n, perr := strconv.Atoi(strings.TrimSpace(string(out))); perr == nil && n >= 0 {
				commits = n
			}
		}
		cancel()
	}
	g.mu.Lock()
	if len(g.cache) >= 512 {
		g.cache = make(map[string]gitInspectCacheEntry)
	}
	g.cache[key] = gitInspectCacheEntry{commits: commits, existing: existing, expires: now.Add(60 * time.Second)}
	g.mu.Unlock()
	return commits, existing
}

// enrichPromptWithCodingMemory performs a bounded, fail-open pre-dispatch recall
// and prepends verified <coding_memory> context for the target repository.
func (s *AgentBridgeService) enrichPromptWithCodingMemory(ctx context.Context, workspaceID, projectQuery, prompt string) string {
	uc := s.codingMemoryUsecase()
	if uc == nil || strings.TrimSpace(prompt) == "" {
		return prompt
	}
	repoName := strings.TrimSpace(projectQuery)
	repoPath := ""
	branch := ""
	if s.projects != nil && repoName != "" {
		if projs, err := s.projects.List(ctx, workspaceID); err == nil {
			resolvedName, resolvedPath, ambiguous := resolveUniqueProjectForCodingMemory(projs, repoName)
			if ambiguous {
				// Never risk cross-repository memory contamination before Dispatch disambiguates.
				return prompt
			}
			repoName = resolvedName
			repoPath = resolvedPath
		}
	}
	if repoPath != "" {
		gctx, gcancel := context.WithTimeout(ctx, 800*time.Millisecond)
		if out, err := exec.CommandContext(gctx, "git", "-C", repoPath, "rev-parse", "--abbrev-ref", "HEAD").Output(); err == nil {
			branch = strings.TrimSpace(string(out))
		}
		gcancel()
	}
	rctx, cancel := context.WithTimeout(ctx, codingMemoryRecallTimeout)
	defer cancel()
	res, err := uc.RecallTaskCue(rctx, biz.CodingTaskRecallInput{
		Request: biz.CodingRecallRequest{
			Repo:           repoName,
			Branch:         branch,
			Prompt:         prompt,
			FilePaths:      extractCodingPromptFilePaths(prompt),
			Symbols:        extractCodingPromptSymbols(prompt),
			ErrorSignature: biz.ExtractErrorSignature(prompt),
		},
		RepoPath:  repoPath,
		ScopeType: "workspace",
		ScopeID:   strings.TrimSpace(workspaceID),
		Limit:     4,
		MaxRunes:  codingMemoryCueMaxRunes,
	})
	if err != nil {
		if s.lg != nil {
			s.lg.Warn("agentbridge: coding memory recall skipped", loggateway.Err(err))
		}
		return prompt
	}
	// RepoMem cold-start warm-start: when a repo has zero coding memories yet,
	// asynchronously index recent git history commits & hotspot files (bounded
	// by per-repo cooldown so repeated dispatches never hammer git log).
	if len(res.Hits) == 0 && repoPath != "" && repoName != "" && shouldTriggerRepoWarmStart(workspaceID, repoName, time.Now()) {
		rp, rn, ws := repoPath, repoName, strings.TrimSpace(workspaceID)
		safego.Go(context.Background(), "agentbridge.repomem.warmstart", func() {
			wctx, wcancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer wcancel()
			if out, gerr := exec.CommandContext(wctx, "git", "-C", rp, "log", "-n", "30", "--pretty=format:COMMIT|%h|%aI|%s", "--name-only").Output(); gerr == nil && len(out) > 0 {
				_, _ = uc.WarmStartFromGitLog(wctx, rn, "workspace", ws, string(out))
			}
		})
	}
	if strings.TrimSpace(res.Cue) == "" {
		return prompt
	}
	return res.Cue + "\n\n" + prompt
}

// recordTerminalCodingMemory asynchronously sediments a terminal coding task
// into the unified FactWritePipeline:
//   - StatusDone with verified test output → code_fix / code_feature / code_architecture
//   - StatusFailed with concrete error/root cause → code_pitfall (ReasoningBank negative experience)
//
// Unverified StatusDone runs without real test evidence are NOT fabricated as
// passed (anti-noise gate); they can still be promoted upon human ReviewTask(approve).
// isHarnessInfrastructureFailure 过滤调度框架自身的基础设施或启动中断错误（工作区挂载、后端重启、
// CLI 自更新询问、超时取消等），防止将其误写入仓库的 code_pitfall 经验记忆而污染后续提示词。
func isHarnessInfrastructureFailure(errText string) bool {
	s := strings.ToLower(strings.TrimSpace(errText))
	if s == "" {
		return false
	}
	for _, pat := range []string{
		"workspace preparation failed",
		"service_restart",
		"provider session unavailable",
		"是否现在更新",
		"approval_timeout",
		"start agent ",
		"已取消",
		"运行台终端已被关闭",
		"需要先登录",
	} {
		if strings.Contains(s, pat) {
			return true
		}
	}
	return false
}

func (s *AgentBridgeService) recordTerminalCodingMemory(ctx context.Context, t *agentbridge.CodingTask, projectName string) {
	uc := s.codingMemoryUsecase()
	if uc == nil || t == nil {
		return
	}
	if t.Status != agentbridge.StatusDone && t.Status != agentbridge.StatusFailed {
		return
	}
	if t.Status == agentbridge.StatusDone && strings.TrimSpace(t.Summary) == "" {
		return
	}
	if t.Status == agentbridge.StatusFailed {
		if strings.TrimSpace(t.Error) == "" && strings.TrimSpace(t.Summary) == "" {
			return
		}
		if isHarnessInfrastructureFailure(t.Error) {
			return
		}
	}
	taskCopy := *t
	safego.Go(context.Background(), "agentbridge.coding_memory.record", func() {
		rctx, cancel := context.WithTimeout(context.Background(), codingMemoryRecordTimeout)
		defer cancel()

		outcome := s.buildCodingTaskOutcome(rctx, &taskCopy, projectName)
		if _, err := uc.RecordTaskOutcome(rctx, outcome); err != nil && s.lg != nil {
			s.lg.Warn("agentbridge: coding memory record failed",
				loggateway.Str("task_id", taskCopy.ID), loggateway.Err(err))
		}
		// Credit or debit the memories this task was given. A done task counts
		// as a success only with a real test pass; without one the result is
		// unknown until review.
		switch {
		case taskCopy.Status == agentbridge.StatusFailed:
			_ = uc.RecordInjectedOutcome(rctx, taskCopy.Prompt, false)
		case biz.DetectVerificationStatus(outcome.TestOutput) == biz.CodeVerificationPassed:
			_ = uc.RecordInjectedOutcome(rctx, taskCopy.Prompt, true)
		}
	})
}

// recordReviewedCodingMemory sediments human review verdicts from ReviewTask:
//   - approve → authoritative verification pass (promotes tasks whose runners
//     did not emit parsable test stdout)
//   - reject  → high-signal code_pitfall capturing reviewer correction guidance
func (s *AgentBridgeService) recordReviewedCodingMemory(ctx context.Context, t *agentbridge.CodingTask, action, comment, projectName string) {
	uc := s.codingMemoryUsecase()
	if uc == nil || t == nil {
		return
	}
	act := strings.ToLower(strings.TrimSpace(action))
	if act != "approve" && act != "approved" && act != "reject" && act != "rejected" {
		return
	}
	taskCopy := *t
	commentCopy := strings.TrimSpace(comment)
	safego.Go(context.Background(), "agentbridge.coding_memory.review", func() {
		rctx, cancel := context.WithTimeout(context.Background(), codingMemoryRecordTimeout)
		defer cancel()

		outcome := s.buildCodingTaskOutcome(rctx, &taskCopy, projectName)
		switch act {
		case "approve", "approved":
			// Human approval is its own evidence (human_approved), never a
			// synthesized test pass. It still promotes feature-branch
			// experiences to the repo_verified lifecycle.
			outcome.HumanApproved = true
			if biz.DetectVerificationStatus(outcome.TestOutput) != biz.CodeVerificationPassed {
				outcome.VerificationCmd = "human_review:approve"
			}
			if commentCopy != "" && outcome.Summary != "" {
				outcome.Summary = outcome.Summary + " | review: " + commentCopy
			}
		case "reject", "rejected":
			outcome.TaskType = "pitfall"
			pitfall := commentCopy
			if pitfall == "" {
				pitfall = "Rejected coding task approach: " + strings.TrimSpace(taskCopy.Summary)
			}
			outcome.Pitfall = pitfall
			if outcome.ErrorOutput == "" {
				outcome.ErrorOutput = commentCopy
			}
		}
		if _, err := uc.RecordTaskOutcome(rctx, outcome); err != nil && s.lg != nil {
			s.lg.Warn("agentbridge: reviewed coding memory record failed",
				loggateway.Str("task_id", taskCopy.ID), loggateway.Str("action", act), loggateway.Err(err))
		}
		// A verified pass was already credited when the task finished; approval
		// only credits tasks whose result was unknown. Rejection always debits.
		switch act {
		case "approve", "approved":
			if biz.DetectVerificationStatus(outcome.TestOutput) != biz.CodeVerificationPassed {
				_ = uc.RecordInjectedOutcome(rctx, taskCopy.Prompt, true)
			}
		case "reject", "rejected":
			_ = uc.RecordInjectedOutcome(rctx, taskCopy.Prompt, false)
		}
	})
}

func (s *AgentBridgeService) buildCodingTaskOutcome(ctx context.Context, t *agentbridge.CodingTask, projectName string) biz.CodingTaskOutcome {
	outcome := biz.CodingTaskOutcome{
		CodingTaskID:    t.ID,
		Repo:            firstNonEmptyCodingStr(projectName, t.ProjectID),
		Prompt:          t.Prompt,
		Summary:         strings.TrimSpace(t.Summary),
		ScopeType:       "workspace",
		ScopeID:         strings.TrimSpace(t.Workspace),
		AgentID:         strings.TrimSpace(t.AgentID),
		SourceSessionID: strings.TrimSpace(t.SessionID),
	}

	// 1. Collect real test/error signals from persisted task events. When a long
	// run has >200 events, walk forward to the tail so final test outputs are
	// never truncated off the end. Keep ONLY the latest verification event for
	// TestOutput so a normal TDD sequence (FAIL before fix -> PASS after fix)
	// is classified as passed instead of poisoned by the earlier pre-fix failure,
	// while still retaining earlier error lines for ErrorOutput/ErrorSignature.
	var lastTestOutput string
	var eventErrLines []string
	if s.events != nil && strings.TrimSpace(t.ID) != "" {
		var afterSeq int64
		for page := 0; page < 5; page++ {
			evs, err := s.events.List(ctx, t.ID, afterSeq, 200)
			if err != nil || len(evs) == 0 {
				break
			}
			for _, ev := range evs {
				if ev == nil {
					continue
				}
				if ev.Seq > afterSeq {
					afterSeq = ev.Seq
				}
				txt := strings.TrimSpace(ev.Text)
				if txt == "" {
					continue
				}
				if biz.DetectVerificationStatus(txt) != "unverified" {
					lastTestOutput = txt
				}
				if strings.EqualFold(ev.Kind, "error") || biz.ExtractErrorSignature(txt) != "" {
					if len(eventErrLines) < 5 {
						eventErrLines = append(eventErrLines, txt)
					}
				}
				if outcome.VerificationCmd == "" && strings.EqualFold(ev.Kind, "tool_call") {
					if cmd := extractVerificationCmdFromTitle(ev.Title, txt); cmd != "" {
						outcome.VerificationCmd = cmd
					}
				}
			}
			if len(evs) < 200 {
				break
			}
		}
	}
	// Never trust LLM prose Summary to spoof test verification; require real
	// runner event evidence (or explicit human ReviewTask approve).
	if lastTestOutput != "" {
		outcome.TestOutput = lastTestOutput
	}
	if len(eventErrLines) > 0 {
		outcome.ErrorOutput = strings.Join(eventErrLines, "\n")
	}
	if t.Status == agentbridge.StatusFailed {
		errMsg := strings.TrimSpace(t.Error)
		if errMsg != "" {
			if outcome.ErrorOutput == "" {
				outcome.ErrorOutput = errMsg
			}
			outcome.TaskType = "pitfall"
			outcome.Pitfall = "Failed task (" + firstNonEmptyCodingStr(outcome.Repo, "repo") + "): " + errMsg
			if outcome.Summary == "" {
				outcome.Summary = errMsg
			}
		}
	}

	// 2. Collect real repository git metadata & changed files when the project
	// directory is resolvable locally (bounded 2s timeout, fail-open).
	if repoPath := s.resolveProjectPath(ctx, t.Workspace, projectName, t.ProjectID); repoPath != "" {
		gitSnap := captureGitSnapshot(ctx, repoPath)
		outcome.Branch = gitSnap.branch
		outcome.CommitSHA = gitSnap.commitSHA
		outcome.ChangedFiles = gitSnap.changedFiles
		outcome.DiffExcerpt = gitSnap.diffExcerpt
	}
	if len(outcome.ChangedFiles) == 0 {
		outcome.ChangedFiles = extractCodingPromptFilePaths(outcome.Summary + "\n" + outcome.Prompt)
	}
	if len(outcome.Symbols) == 0 {
		outcome.Symbols = extractCodingPromptSymbols(outcome.Summary + "\n" + outcome.Prompt)
	}
	return outcome
}

func (s *AgentBridgeService) resolveProjectPath(ctx context.Context, workspaceID, projectName, projectID string) string {
	if s == nil || s.projects == nil {
		return ""
	}
	if name := strings.TrimSpace(projectName); name != "" {
		if p, err := s.projects.GetByName(ctx, workspaceID, name); err == nil && p != nil && strings.TrimSpace(p.Path) != "" {
			return strings.TrimSpace(p.Path)
		}
	}
	if pid := strings.TrimSpace(projectID); pid != "" {
		if list, err := s.projects.List(ctx, workspaceID); err == nil {
			for _, p := range list {
				if p != nil && p.ID == pid && strings.TrimSpace(p.Path) != "" {
					return strings.TrimSpace(p.Path)
				}
			}
		}
	}
	return ""
}

type gitSnapshot struct {
	branch       string
	commitSHA    string
	changedFiles []string
	diffExcerpt  string
}

func captureGitSnapshot(parent context.Context, repoPath string) gitSnapshot {
	cleanPath := filepath.Clean(strings.TrimSpace(repoPath))
	if cleanPath == "" || strings.HasPrefix(cleanPath, "-") {
		return gitSnapshot{}
	}
	if info, err := os.Stat(cleanPath); err != nil || !info.IsDir() {
		return gitSnapshot{}
	}
	ctx, cancel := context.WithTimeout(parent, codingMemoryGitTimeout)
	defer cancel()
	runGit := func(args ...string) string {
		cmd := exec.CommandContext(ctx, "git", append([]string{"-C", cleanPath}, args...)...)
		out, err := cmd.Output()
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(out))
	}
	var snap gitSnapshot
	snap.branch = runGit("rev-parse", "--abbrev-ref", "HEAD")
	snap.commitSHA = runGit("rev-parse", "--short", "HEAD")

	// Prefer unstaged+staged working tree diff; fall back to latest commit diff.
	names := runGit("diff", "--name-only", "HEAD")
	diff := runGit("diff", "--unified=2", "HEAD")
	if names == "" {
		names = runGit("show", "--pretty=", "--name-only", "HEAD")
		diff = runGit("show", "--pretty=", "--unified=2", "HEAD")
	}
	if names != "" {
		seen := map[string]struct{}{}
		for _, line := range strings.Split(names, "\n") {
			f := strings.TrimSpace(line)
			if f == "" {
				continue
			}
			if _, dup := seen[f]; dup {
				continue
			}
			seen[f] = struct{}{}
			snap.changedFiles = append(snap.changedFiles, f)
			if len(snap.changedFiles) >= 24 {
				break
			}
		}
	}
	if diff != "" {
		runes := []rune(diff)
		if len(runes) > codingMemoryMaxDiffRunes {
			diff = string(runes[:codingMemoryMaxDiffRunes]) + "\n... [diff truncated]"
		}
		snap.diffExcerpt = diff
	}
	return snap
}

func extractCodingPromptFilePaths(text string) []string {
	matches := codingPromptFilePathRe.FindAllStringSubmatch(text, 16)
	seen := map[string]struct{}{}
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		p := strings.ReplaceAll(strings.TrimSpace(m[1]), "\\", "/")
		if p == "" {
			continue
		}
		if _, dup := seen[p]; dup {
			continue
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	return out
}

func extractCodingPromptSymbols(text string) []string {
	matches := codingPromptSymbolRe.FindAllStringSubmatch(text, 16)
	seen := map[string]struct{}{}
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		sym := strings.TrimSpace(m[1])
		if len(sym) < 4 {
			continue
		}
		if _, dup := seen[sym]; dup {
			continue
		}
		seen[sym] = struct{}{}
		out = append(out, sym)
		if len(out) >= 12 {
			break
		}
	}
	return out
}

func firstNonEmptyCodingStr(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func extractVerificationCmdFromTitle(title, text string) string {
	for _, raw := range []string{title, text} {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		low := strings.ToLower(s)
		if strings.Contains(low, "go test") ||
			strings.Contains(low, "pytest") ||
			strings.Contains(low, "vitest") ||
			strings.Contains(low, "jest") ||
			strings.Contains(low, "cargo test") ||
			strings.Contains(low, "npm test") ||
			strings.Contains(low, "pnpm test") {
			if idx := strings.IndexByte(s, '\n'); idx > 0 {
				s = strings.TrimSpace(s[:idx])
			}
			if len(s) > 160 {
				s = s[:160]
			}
			return s
		}
	}
	return ""
}
