package fleet

import (
	"context"
	"strings"

	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/auth"
	"aranea-agents/pkg/safego"
)

// WorkspaceMemoryContext identifies the repository a Fleet worktree belongs to,
// in the same terms the coding dispatch path uses for coding memory: the
// registered coding project name is the logical repo, the worktree branch is
// the branch. Coding memory recall filters by that repo, so writes keyed by a
// worktree ID instead would never be recalled.
type WorkspaceMemoryContext struct {
	Workspace   Workspace
	ProjectName string
	ProjectPath string
}

// WorkspaceMemoryContext resolves a worktree ID to its project and branch.
func (u *Usecase) WorkspaceMemoryContext(ctx context.Context, workspaceID string) (WorkspaceMemoryContext, error) {
	w, err := u.workspace(ctx, strings.TrimSpace(workspaceID))
	if err != nil {
		return WorkspaceMemoryContext{}, err
	}
	out := WorkspaceMemoryContext{Workspace: w}
	if p, perr := u.project(ctx, w.ProjectID); perr == nil {
		out.ProjectName = strings.TrimSpace(p.Name)
		out.ProjectPath = strings.TrimSpace(p.Path)
	}
	return out, nil
}

// CheckpointCompletedHook observes a worktree checkpoint moving to completed.
// It runs on its own goroutine after the checkpoint is stored and must not
// assume the caller's request context is still alive.
type CheckpointCompletedHook func(ctx context.Context, wc WorkspaceMemoryContext, cp WorktreeCheckpoint)

// SetCheckpointCompletedHook registers the completion observer (nil clears it).
func (u *Usecase) SetCheckpointCompletedHook(h CheckpointCompletedHook) {
	if u == nil {
		return
	}
	if h == nil {
		u.checkpointHook.Store(nil)
		return
	}
	u.checkpointHook.Store(&h)
}

// CodingMemoryLookup answers a mid-task coding memory query (an error line, a
// file or a function) for the repository behind a worktree.
type CodingMemoryLookup func(ctx context.Context, tenantWorkspaceID string, wc WorkspaceMemoryContext, query string) (string, error)

// SetCodingMemoryLookup registers the `fleetctl memory` backend (nil clears it).
func (u *Usecase) SetCodingMemoryLookup(fn CodingMemoryLookup) {
	if u == nil {
		return
	}
	if fn == nil {
		u.memoryLookup.Store(nil)
		return
	}
	u.memoryLookup.Store(&fn)
}

// cliMemoryLookup serves `fleetctl memory --query "..."`. Coding memory is
// recalled once at dispatch; a test failure in the middle of the task is a
// new, sharper query (the error line) and deserves its own lookup.
func (u *Usecase) cliMemoryLookup(ctx context.Context, info TerminalInfo, query string) (string, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return "", apierror.BadRequest(domain, "memory requires --query \"<报错首行、文件或函数名>\"")
	}
	lp := u.memoryLookup.Load()
	if lp == nil || *lp == nil {
		return "编码记忆未启用。", nil
	}
	wc, err := u.WorkspaceMemoryContext(ctx, info.WorkspaceID)
	if err != nil {
		return "", err
	}
	if wc.ProjectName == "" {
		return "这个终端的工作树没有登记的项目，无法按仓库查编码记忆。", nil
	}
	return (*lp)(ctx, u.terminalTenant(ctx, info), wc, query)
}

// terminalTenant resolves the tenant workspace a terminal works for: the
// worktree checkpoint's owner, else its orchestration run's owner, else the
// default workspace.
func (u *Usecase) terminalTenant(ctx context.Context, info TerminalInfo) string {
	if cp, ok, err := u.GetCheckpoint(ctx, info.WorkspaceID); err == nil && ok && strings.TrimSpace(cp.TenantWorkspaceID) != "" {
		return strings.TrimSpace(cp.TenantWorkspaceID)
	}
	if info.RunID != "" {
		if run, ok, err := getDoc[Run](ctx, u.store, kindRun, info.RunID); err == nil && ok && strings.TrimSpace(run.TenantWorkspaceID) != "" {
			return strings.TrimSpace(run.TenantWorkspaceID)
		}
	}
	return auth.DefaultWorkspaceID
}

// fireCheckpointCompleted notifies the hook once per transition into
// completed. A worktree that cannot be resolved is skipped: without a project
// the memory could not be attributed to a repository anyway.
func (u *Usecase) fireCheckpointCompleted(cp WorktreeCheckpoint) {
	if u == nil {
		return
	}
	hp := u.checkpointHook.Load()
	if hp == nil || *hp == nil {
		return
	}
	hook := *hp
	base := u.ctx
	if base == nil {
		base = context.Background()
	}
	safego.Go(base, "fleet.checkpoint.completed", func() {
		wc, err := u.WorkspaceMemoryContext(base, cp.WorkspaceID)
		if err != nil {
			u.lg.Warn("checkpoint completed hook skipped: worktree not resolvable")
			return
		}
		hook(base, wc, cp)
	})
}
