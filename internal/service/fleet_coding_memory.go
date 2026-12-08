package service

import (
	"context"
	"fmt"
	"os/exec"
	"strings"

	"aranea-agents/internal/biz"
	fleetbiz "aranea-agents/internal/biz/fleet"
	"aranea-agents/pkg/auth"
	"aranea-agents/pkg/loggateway"
)

// FleetCodingMemoryHook bridges Fleet worktree completions and human line-level
// review annotations (fleet.Note) into the unified CodingMemoryUsecase so
// worktree-isolated engineering work and reviewer corrections become durable,
// repository-scoped memories.
type FleetCodingMemoryHook struct {
	uc *biz.CodingMemoryUsecase
	lg loggateway.Logger
}

// NewFleetCodingMemoryHook creates a hook (nil when uc is nil).
func NewFleetCodingMemoryHook(uc *biz.CodingMemoryUsecase, lg loggateway.Logger) *FleetCodingMemoryHook {
	if uc == nil {
		return nil
	}
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	return &FleetCodingMemoryHook{
		uc: uc,
		lg: lg.With(loggateway.Domain("fleet_coding_memory")),
	}
}

// RecordWorktreeOutcome sediments a finished Fleet worktree run using the
// isolated worktree path (diffing BaseRef..HEAD instead of the main checkout).
func (h *FleetCodingMemoryHook) RecordWorktreeOutcome(
	ctx context.Context,
	workspaceID, repoName string,
	ws fleetbiz.Workspace,
	prompt, summary, testOutput, errorOutput, verificationCmd string,
) (biz.FactWriteBatchResult, error) {
	if h == nil || h.uc == nil {
		return biz.FactWriteBatchResult{}, nil
	}
	snap := captureWorktreeGitSnapshot(ctx, ws.Path, ws.BaseRef)
	outcome := biz.CodingTaskOutcome{
		CodingTaskID:    ws.ID,
		Repo:            firstNonEmptyCodingStr(repoName, ws.Name, ws.Path),
		Branch:          firstNonEmptyCodingStr(ws.Branch, snap.branch),
		CommitSHA:       snap.commitSHA,
		Prompt:          strings.TrimSpace(prompt),
		Summary:         strings.TrimSpace(summary),
		ErrorOutput:     strings.TrimSpace(errorOutput),
		TestOutput:      strings.TrimSpace(testOutput),
		VerificationCmd: strings.TrimSpace(verificationCmd),
		ChangedFiles:    snap.changedFiles,
		DiffExcerpt:     snap.diffExcerpt,
		ScopeType:       "workspace",
		ScopeID:         strings.TrimSpace(workspaceID),
	}
	if len(outcome.Symbols) == 0 {
		outcome.Symbols = extractCodingPromptSymbols(outcome.Summary + "\n" + outcome.DiffExcerpt)
	}
	return h.uc.RecordTaskOutcome(ctx, outcome)
}

// OnCheckpointCompleted is the fleet.CheckpointCompletedHook: a worktree marked
// completed sediments its BaseRef..HEAD outcome. The checkpoint comment is the
// only summary available; no test output means the memory stays unverified
// (branch_local) until a verified signal arrives.
func (h *FleetCodingMemoryHook) OnCheckpointCompleted(ctx context.Context, wc fleetbiz.WorkspaceMemoryContext, cp fleetbiz.WorktreeCheckpoint) {
	if h == nil || h.uc == nil || wc.ProjectName == "" {
		return
	}
	tenant := strings.TrimSpace(cp.TenantWorkspaceID)
	if tenant == "" {
		tenant = auth.DefaultWorkspaceID
	}
	rctx, cancel := context.WithTimeout(ctx, codingMemoryRecordTimeout)
	defer cancel()
	if _, err := h.RecordWorktreeOutcome(rctx, tenant, wc.ProjectName, wc.Workspace, "", cp.Comment, "", "", ""); err != nil {
		h.lg.Warn("worktree outcome not recorded", loggateway.Err(err))
	}
}

// Lookup is the fleet.CodingMemoryLookup behind `fleetctl memory`: the query
// (typically the first line of a failing test) is turned into the same
// structured recall request the dispatch path builds, so the applicability
// gate and anchor lanes apply mid-task too.
func (h *FleetCodingMemoryHook) Lookup(ctx context.Context, tenant string, wc fleetbiz.WorkspaceMemoryContext, query string) (string, error) {
	if h == nil || h.uc == nil {
		return "编码记忆未启用。", nil
	}
	q := strings.TrimSpace(query)
	repoPath := wc.ProjectPath
	if strings.TrimSpace(wc.Workspace.Path) != "" {
		repoPath = wc.Workspace.Path
	}
	rctx, cancel := context.WithTimeout(ctx, codingMemoryRecallTimeout)
	defer cancel()
	res, err := h.uc.RecallTaskCue(rctx, biz.CodingTaskRecallInput{
		Request: biz.CodingRecallRequest{
			Repo:           wc.ProjectName,
			Branch:         wc.Workspace.Branch,
			Prompt:         q,
			FilePaths:      extractCodingPromptFilePaths(q),
			Symbols:        extractCodingPromptSymbols(q),
			ErrorSignature: biz.ExtractErrorSignature(q),
		},
		RepoPath:  repoPath,
		ScopeType: "workspace",
		ScopeID:   strings.TrimSpace(tenant),
		Limit:     3,
		MaxRunes:  3000,
	})
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(res.Cue) == "" {
		return "本仓库没有与这条线索匹配的已验证经验。", nil
	}
	return res.Cue, nil
}

// RecordReviewNote turns a human line-level code review annotation (fleet.Note)
// into a high-signal code_pitfall (default) or code_architecture fact.
func (h *FleetCodingMemoryHook) RecordReviewNote(
	ctx context.Context,
	workspaceID, repoName, branch string,
	note fleetbiz.Note,
) (biz.FactWriteBatchResult, error) {
	if h == nil || h.uc == nil {
		return biz.FactWriteBatchResult{}, nil
	}
	body := strings.TrimSpace(note.Body)
	if body == "" {
		return biz.FactWriteBatchResult{}, nil
	}
	loc := strings.TrimSpace(note.Path)
	if loc != "" && note.Line > 0 {
		loc = fmt.Sprintf("%s:%d", loc, note.Line)
	}
	pitfall := body
	if loc != "" {
		pitfall = fmt.Sprintf("[%s] %s", loc, body)
	}
	diffExcerpt := ""
	if lt := strings.TrimSpace(note.LineText); lt != "" {
		diffExcerpt = fmt.Sprintf("// %s\n%s", loc, lt)
	}
	var files []string
	if p := strings.TrimSpace(note.Path); p != "" {
		files = []string{p}
	}
	return h.uc.RecordTaskOutcome(ctx, biz.CodingTaskOutcome{
		CodingTaskID:    note.ID,
		Repo:            repoName,
		Branch:          branch,
		TaskType:        "pitfall",
		Summary:         pitfall,
		Pitfall:         pitfall,
		ChangedFiles:    files,
		Symbols:         extractCodingPromptSymbols(body + "\n" + note.LineText),
		DiffExcerpt:     diffExcerpt,
		VerificationCmd: "fleet_review_note",
		ScopeType:       "workspace",
		ScopeID:         strings.TrimSpace(workspaceID),
	})
}

func captureWorktreeGitSnapshot(parent context.Context, worktreePath, baseRef string) gitSnapshot {
	worktreePath = strings.TrimSpace(worktreePath)
	if worktreePath == "" {
		return gitSnapshot{}
	}
	ctx, cancel := context.WithTimeout(parent, codingMemoryGitTimeout)
	defer cancel()
	runGit := func(args ...string) string {
		cmd := exec.CommandContext(ctx, "git", append([]string{"-C", worktreePath}, args...)...)
		out, err := cmd.Output()
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(out))
	}
	var snap gitSnapshot
	snap.branch = runGit("rev-parse", "--abbrev-ref", "HEAD")
	snap.commitSHA = runGit("rev-parse", "--short", "HEAD")

	ref := strings.TrimSpace(baseRef)
	var names, diff string
	if ref != "" && !strings.HasPrefix(ref, "-") {
		names = runGit("diff", "--name-only", ref+"...HEAD")
		diff = runGit("diff", "--unified=2", ref+"...HEAD")
	}
	if names == "" {
		return captureGitSnapshot(parent, worktreePath)
	}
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
	if diff != "" {
		runes := []rune(diff)
		if len(runes) > codingMemoryMaxDiffRunes {
			diff = string(runes[:codingMemoryMaxDiffRunes]) + "\n... [diff truncated]"
		}
		snap.diffExcerpt = diff
	}
	return snap
}
