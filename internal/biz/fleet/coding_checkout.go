package fleet

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"aranea-agents/pkg/apierror"
)

func codingWorktreeID(taskID string) string {
	sum := sha256.Sum256([]byte(taskID))
	return fmt.Sprintf("coding-%x", sum[:16])
}

// codingStart 是「接着做」时新工作树的起点：起点提交、沿用的基线和来源工作树。
type codingStart struct {
	commit, baseSHA, baseRef, parentID string
}

// PrepareCodingCheckout uses a stable ID and a fixed starting commit for an
// admitted encoding task. Non-Git directories retain their existing behavior.
func (u *Usecase) PrepareCodingCheckout(ctx context.Context, taskID, projectID, projectPath string) (Workspace, error) {
	return u.prepareCodingCheckout(ctx, taskID, projectID, projectPath, nil)
}

func (u *Usecase) prepareCodingCheckout(ctx context.Context, taskID, projectID, projectPath string, start *codingStart) (Workspace, error) {
	u.workspaceMu.Lock()
	defer u.workspaceMu.Unlock()
	if info, err := os.Stat(projectPath); err != nil || !info.IsDir() {
		return Workspace{}, apierror.FailedPrecondition(domain, "编码项目目录不可用")
	}
	if !isGitRepo(ctx, projectPath) {
		if _, err := os.Lstat(filepath.Join(projectPath, ".git")); !os.IsNotExist(err) {
			return Workspace{}, apierror.FailedPrecondition(domain, "无法读取编码项目的 Git 登记")
		}
		if start != nil {
			return Workspace{}, apierror.FailedPrecondition(domain, "项目不是 Git 仓库，不能从快照接着做")
		}
		return Workspace{}, nil
	}
	p, err := u.project(ctx, projectID)
	if err != nil || !sameCheckoutPath(p.Path, projectPath) {
		return Workspace{}, apierror.FailedPrecondition(domain, "编码项目尚未登记到当前运行台范围")
	}
	id := codingWorktreeID(taskID)
	branch := "aranea/" + id
	path, err := filepath.Abs(filepath.Join(u.opts.WorktreeRoot, id))
	if err != nil || u.opts.WorktreeRoot == "" {
		return Workspace{}, apierror.FailedPrecondition(domain, "工作树托管目录不可用")
	}
	if err := checkoutTargetOutsidePrimary(ctx, p.Path, filepath.Dir(path)); err != nil {
		return Workspace{}, err
	}
	w, exists, err := getDoc[Workspace](ctx, u.store, kindWorkspace, id)
	if err != nil {
		return Workspace{}, err
	}
	startAt := ""
	if !exists {
		base, err := runGit(ctx, p.Path, "rev-parse", "--verify", "--end-of-options", p.DefaultBranch+"^{commit}")
		if err != nil {
			return Workspace{}, fmt.Errorf("resolve coding base: %w", err)
		}
		w = Workspace{ID: id, ProjectID: projectID, Name: p.Name + " · " + id[7:15], Path: path, Branch: branch,
			BaseRef: strings.TrimSpace(base), BaseSHA: strings.TrimSpace(base), Kind: KindWorktree, Status: WorkspaceCreating,
			Origin: "coding_task", CodingTaskID: taskID, CodingActive: true, CreatedAt: nowString(), UpdatedAt: nowString()}
		if start != nil {
			// 接着做：分支从来源快照起步，基线沿用来源工作树的，审阅时看到整条接力的改动
			w.BaseRef, w.BaseSHA, w.ParentID = start.baseRef, start.baseSHA, start.parentID
			startAt = start.commit
		}
		if err := putDoc(ctx, u.store, kindWorkspace, id, w); err != nil {
			return Workspace{}, err
		}
	}
	if startAt == "" {
		startAt = w.BaseSHA
		if w.ParentID != "" { // 重试准备一个接着做的工作树：起点仍是来源快照
			if lin, ok, _ := getDoc[CodingLineage](ctx, u.store, kindCodingLineage, taskID); ok && lin.CommitSHA != "" {
				startAt = lin.CommitSHA
			} else if start != nil {
				startAt = start.commit
			}
		}
	}
	if w.ProjectID != projectID || w.CodingTaskID != taskID || !sameCheckoutPath(w.Path, path) || w.Branch != branch || w.Archived {
		return Workspace{}, apierror.Conflict(domain, "工作树归属校验失败")
	}
	if _, statErr := os.Stat(path); os.IsNotExist(statErr) && w.Status != WorkspaceReady {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return Workspace{}, err
		}
		if _, err := runGit(ctx, p.Path, "-c", "core.hooksPath="+os.DevNull, "worktree", "add", "-b", branch, path, startAt); err != nil {
			return Workspace{}, fmt.Errorf("create isolated checkout: %w", err)
		}
	}
	if err := validateCodingCheckout(ctx, u.opts.WorktreeRoot, p.Path, w); err != nil {
		return Workspace{}, err
	}
	w.Status, w.CodingActive, w.UpdatedAt = WorkspaceReady, true, nowString()
	return w, putDoc(ctx, u.store, kindWorkspace, id, w)
}

func checkoutTargetOutsidePrimary(ctx context.Context, repo, targetRoot string) error {
	top, err := runGit(ctx, repo, "rev-parse", "--show-toplevel")
	if err != nil {
		return err
	}
	primary, err := filepath.EvalSymlinks(strings.TrimSpace(top))
	if err != nil {
		return err
	}
	abs, err := filepath.Abs(targetRoot)
	if err != nil {
		return err
	}
	if rel, err := filepath.Rel(primary, abs); err == nil && filepath.IsLocal(rel) {
		return apierror.FailedPrecondition(domain, "工作树托管目录必须位于项目主检出之外")
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return err
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return err
	}
	if rel, err := filepath.Rel(primary, resolved); err == nil && filepath.IsLocal(rel) {
		return apierror.FailedPrecondition(domain, "工作树托管目录指向项目主检出")
	}
	if !sameCheckoutPath(abs, resolved) {
		return apierror.FailedPrecondition(domain, "工作树托管目录经过了重定向")
	}
	return nil
}

func validateCodingCheckout(ctx context.Context, root, repo string, w Workspace) error {
	if err := checkManagedWorktree(root, repo, w.Path); err != nil {
		return err
	}
	common, err := runGit(ctx, repo, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return err
	}
	other, err := runGit(ctx, w.Path, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil || !sameCheckoutPath(strings.TrimSpace(common), strings.TrimSpace(other)) || currentBranch(ctx, w.Path) != w.Branch {
		return apierror.Conflict(domain, "工作树的 Git 仓库或分支与派单不一致")
	}
	return nil
}

// CodingCheckout resolves an existing binding. Absence is allowed for older tasks.
func (u *Usecase) CodingCheckout(ctx context.Context, taskID, projectID, projectPath string) (Workspace, error) {
	w, ok, err := getDoc[Workspace](ctx, u.store, kindWorkspace, codingWorktreeID(taskID))
	if err != nil || !ok {
		return Workspace{}, err
	}
	if w.CodingTaskID != taskID || w.ProjectID != projectID || w.Status != WorkspaceReady {
		return Workspace{}, apierror.FailedPrecondition(domain, "编码工作树尚未就绪或归属不匹配")
	}
	if err := validateCodingCheckout(ctx, u.opts.WorktreeRoot, projectPath, w); err != nil {
		return Workspace{}, err
	}
	return w, nil
}

func (u *Usecase) FinishCodingCheckout(ctx context.Context, taskID string) error {
	u.workspaceMu.Lock()
	defer u.workspaceMu.Unlock()
	id := codingWorktreeID(taskID)
	w, ok, err := getDoc[Workspace](ctx, u.store, kindWorkspace, id)
	if err != nil || !ok || w.CodingTaskID != taskID || !w.CodingActive {
		return err
	}
	if w.Status == WorkspaceCreating {
		w.Status = WorkspaceFailed
	}
	w.CodingActive, w.UpdatedAt = false, nowString()
	return putDoc(ctx, u.store, kindWorkspace, id, w)
}

func (u *Usecase) CodingWorkspace(ctx context.Context, taskID, projectID string) (Workspace, error) {
	w, found, err := getDoc[Workspace](ctx, u.store, kindWorkspace, codingWorktreeID(taskID))
	if err != nil || !found {
		return Workspace{}, err
	}
	if w.CodingTaskID != taskID || w.ProjectID != projectID {
		return Workspace{}, apierror.Conflict(domain, "编码工作树归属不匹配")
	}
	return w, nil
}

func (u *Usecase) CommittedCodingEvidence(ctx context.Context, taskID, projectID string) (string, error) {
	u.workspaceMu.Lock()
	defer u.workspaceMu.Unlock()
	return u.committedCodingEvidence(ctx, taskID, projectID)
}

func (u *Usecase) committedCodingEvidence(ctx context.Context, taskID, projectID string) (string, error) {
	w, err := u.CodingWorkspace(ctx, taskID, projectID)
	if err != nil || w.ID == "" {
		return "", err
	}
	status, err := runGit(ctx, w.Path, "status", "--porcelain=v1", "--untracked-files=all", "--ignore-submodules=none")
	if err != nil || status != "" {
		return "", apierror.FailedPrecondition(domain, "请提交工作树改动后重新查看并验收证据")
	}
	return u.CodingEvidence(ctx, taskID, projectID)
}

// CodingEvidence fingerprints committed, staged, unstaged, and new tracked-eligible files.
func (u *Usecase) CodingEvidence(ctx context.Context, taskID, projectID string) (string, error) {
	return u.codingEvidence(ctx, taskID, projectID, true)
}

func (u *Usecase) codingEvidence(ctx context.Context, taskID, projectID string, requireIdle bool) (string, error) {
	w, err := u.CodingWorkspace(ctx, taskID, projectID)
	if err != nil || w.ID == "" {
		return "", err
	}
	p, err := u.project(ctx, projectID)
	if err != nil {
		return "", err
	}
	if w.CodingActive || w.Status != WorkspaceReady {
		return "", apierror.FailedPrecondition(domain, "等编码执行结束再获取审阅证据")
	}
	if requireIdle {
		for _, term := range u.ListTerminals(w.ID) {
			if term.Status != StatusExited && term.Status != StatusFailed {
				return "", apierror.FailedPrecondition(domain, "工作树还有活动终端，结束编辑后再审阅")
			}
		}
	}
	if err := validateCodingCheckout(ctx, u.opts.WorktreeRoot, p.Path, w); err != nil {
		return "", err
	}
	remote, _ := runGit(ctx, w.Path, "remote", "get-url", "--push", "--all", "origin")
	return codingWorkspaceEvidence(ctx, w, strings.TrimSpace(remote))
}

func codingWorkspaceEvidence(ctx context.Context, w Workspace, remote string) (string, error) {
	hash := sha256.New()
	fmt.Fprintf(hash, "%s\n%s\n%s\n%s\n", w.ID, w.BaseSHA, w.Branch, remote)
	commands := [][]string{
		{"rev-parse", "HEAD"},
		{"diff", "--no-ext-diff", "--no-textconv", "--binary", "--full-index", "--no-renames", "--cached", "HEAD", "--"},
		{"diff", "--no-ext-diff", "--no-textconv", "--binary", "--full-index", "--no-renames", "--"},
		{"ls-files", "--others", "--exclude-standard", "-z"},
	}
	var untracked string
	for n, args := range commands {
		output, err := runGit(ctx, w.Path, args...)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(hash, "%d:%d:%s\n", n, len(output), output)
		untracked = output
	}
	const maxEvidenceBytes = 32 << 20
	var bytes int64
	for _, name := range strings.Split(strings.TrimSuffix(untracked, "\x00"), "\x00") {
		if name == "" {
			continue
		}
		rel := filepath.FromSlash(name)
		if !filepath.IsLocal(rel) {
			return "", apierror.BadRequest(domain, "invalid evidence path")
		}
		path := filepath.Join(w.Path, rel)
		stat, err := os.Lstat(path)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(hash, "%s:%d:%d\n", name, stat.Mode(), stat.Size())
		if stat.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			if err != nil {
				return "", err
			}
			fmt.Fprintln(hash, target)
			continue
		}
		bytes += stat.Size()
		if !stat.Mode().IsRegular() || bytes > maxEvidenceBytes {
			return "", apierror.FailedPrecondition(domain, "新文件超出可审阅范围，请先提交需要交付的文件")
		}
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil || !sameCheckoutPath(path, resolved) {
			return "", apierror.FailedPrecondition(domain, "新文件位置发生变化，无法生成证据")
		}
		f, err := os.Open(resolved)
		if err != nil {
			return "", err
		}
		n, readErr := io.Copy(hash, io.LimitReader(f, stat.Size()+1))
		_ = f.Close()
		if readErr != nil || n != stat.Size() {
			return "", apierror.FailedPrecondition(domain, "新文件在生成证据期间发生变化")
		}
	}
	return fmt.Sprintf("%x", hash.Sum(nil)), nil
}
