package fleet

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"aranea-agents/pkg/apierror"
)

// 编码任务的工作树检查点：每次运行前后把整个工作树（含未提交、未跟踪但没被忽略的文件）
// 存成一个 Git 提交，挂在隐藏引用 refs/aranea/checkpoints/<工作树 id>/<序号> 下，不推送、
// 不动分支和暂存区。用户可以从任一检查点起一个新任务重新做（原任务和它的工作树都不动），
// 或在当前进度上换个工具接着做。

const (
	checkpointRefRoot = "refs/aranea/checkpoints/"
	// 未跟踪文件过多 / 过大时不记检查点：快照会把它们全写进对象库。
	checkpointMaxUntrackedFiles = 20000
	checkpointMaxUntrackedBytes = 200 << 20
	checkpointLabelMax          = 2000
	kindCodingLineage           = "coding_lineage"
)

// 检查点写入串行化：同一仓库的多个工作树共用对象库与引用。
var checkpointMu sync.Mutex

// CodingCheckpoint 是一个检查点。
type CodingCheckpoint struct {
	Ref       string `json:"ref"`
	SHA       string `json:"sha"`
	Seq       int    `json:"seq"`
	Kind      string `json:"kind"`
	Label     string `json:"label"`
	CreatedAt string `json:"created_at"`
	// 只对运行结束的检查点算：这次运行改了多少（相对它前一个检查点）。
	FilesChanged int `json:"files_changed"`
	Insertions   int `json:"insertions"`
	Deletions    int `json:"deletions"`
}

// CodingLineage 记一个任务是从哪个任务的哪个快照接着做的。
type CodingLineage struct {
	TaskID     string `json:"task_id"`
	FromTaskID string `json:"from_task_id"`
	Kind       string `json:"kind"`
	CommitSHA  string `json:"commit_sha"`
	Checkpoint string `json:"checkpoint,omitempty"`
	CreatedAt  string `json:"created_at"`
}

var checkpointIdentity = []string{
	"GIT_AUTHOR_NAME=Aranea", "GIT_AUTHOR_EMAIL=aranea@localhost",
	"GIT_COMMITTER_NAME=Aranea", "GIT_COMMITTER_EMAIL=aranea@localhost",
}

// runGitEnv 与 runGit 相同，额外带环境变量（临时索引、提交身份）。
func runGitEnv(ctx context.Context, dir string, env []string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, gitTimeout)
	defer cancel()
	full := append([]string{"-c", "core.quotepath=false", "-c", "color.ui=false"}, args...)
	cmd := exec.CommandContext(ctx, "git", full...)
	cmd.Dir = dir
	cmd.Env = append(append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C.UTF-8"), env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return stdout.String(), errors.New(msg)
	}
	return stdout.String(), nil
}

// IsGitRepo 报告目录是否在 Git 工作树里（派单预览判断会不会建隔离工作树）。
func IsGitRepo(ctx context.Context, path string) bool { return isGitRepo(ctx, path) }

func checkpointPrefix(workspaceID string) string { return checkpointRefRoot + workspaceID + "/" }

// untrackedTooLarge 检查没被忽略的未跟踪文件是否多到 / 大到不该写进对象库。
func untrackedTooLarge(ctx context.Context, dir string) error {
	out, err := runGit(ctx, dir, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return err
	}
	var files, total int64
	for _, name := range strings.Split(out, "\x00") {
		if name == "" {
			continue
		}
		files++
		if files > checkpointMaxUntrackedFiles {
			return fmt.Errorf("未跟踪的文件超过 %d 个，没有记检查点（请把依赖、构建产物加进 .gitignore）", checkpointMaxUntrackedFiles)
		}
		if info, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(name))); err == nil && info.Mode().IsRegular() {
			total += info.Size()
		}
	}
	if total > checkpointMaxUntrackedBytes {
		return fmt.Errorf("未跟踪的文件合计超过 %d MB，没有记检查点", checkpointMaxUntrackedBytes>>20)
	}
	return nil
}

// snapshotWorktree 把工作树当前内容存成一个以 HEAD 为父的提交（用临时索引，不碰真实暂存区）。
func snapshotWorktree(ctx context.Context, dir, message string) (string, error) {
	head, err := runGit(ctx, dir, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return "", err
	}
	head = strings.TrimSpace(head)
	if err := untrackedTooLarge(ctx, dir); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp("", "aranea-checkpoint-index-*")
	if err != nil {
		return "", err
	}
	index := tmp.Name()
	_ = tmp.Close()
	_ = os.Remove(index) // git 自己建索引文件；留一个空文件会被当成损坏的索引
	defer os.Remove(index)
	env := []string{"GIT_INDEX_FILE=" + index}
	if _, err := runGitEnv(ctx, dir, env, "read-tree", head); err != nil {
		return "", err
	}
	if _, err := runGitEnv(ctx, dir, env, "add", "-A", "--", "."); err != nil {
		return "", err
	}
	tree, err := runGitEnv(ctx, dir, env, "write-tree")
	if err != nil {
		return "", err
	}
	commit, err := runGitEnv(ctx, dir, checkpointIdentity, "commit-tree", strings.TrimSpace(tree), "-p", head, "-m", message)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(commit), nil
}

func checkpointMessage(taskID, kind, label string, seq int) string {
	label = strings.TrimSpace(label)
	if r := []rune(label); len(r) > checkpointLabelMax {
		label = string(r[:checkpointLabelMax]) + "…"
	}
	msg := fmt.Sprintf("Aranea 检查点：%s\n\nAranea-Task: %s\nAranea-Kind: %s\nAranea-Seq: %d\n", kind, taskID, kind, seq)
	if label != "" {
		msg += "\n" + label + "\n"
	}
	return msg
}

// codingCheckpointWorkspace 找任务的隔离工作树；没有（非 Git 项目 / 旧任务）返回 ok=false。
func (u *Usecase) codingCheckpointWorkspace(ctx context.Context, taskID string) (Workspace, Project, bool, error) {
	w, found, err := getDoc[Workspace](ctx, u.store, kindWorkspace, codingWorktreeID(taskID))
	if err != nil || !found || w.CodingTaskID != taskID || w.Kind != KindWorktree {
		return Workspace{}, Project{}, false, err
	}
	if w.Status != WorkspaceReady || w.Archived {
		return Workspace{}, Project{}, false, nil
	}
	p, err := u.project(ctx, w.ProjectID)
	if err != nil {
		return Workspace{}, Project{}, false, err
	}
	if err := checkManagedWorktree(u.opts.WorktreeRoot, p.Path, w.Path); err != nil {
		return Workspace{}, Project{}, false, err
	}
	return w, p, true, nil
}

// CheckpointCodingTask 给任务的隔离工作树记一个检查点；任务没有隔离工作树时什么也不做。
func (u *Usecase) CheckpointCodingTask(ctx context.Context, taskID, kind, label string) (CodingCheckpoint, error) {
	w, _, ok, err := u.codingCheckpointWorkspace(ctx, taskID)
	if err != nil || !ok {
		return CodingCheckpoint{}, err
	}
	checkpointMu.Lock()
	defer checkpointMu.Unlock()
	existing, err := listCheckpointRefs(ctx, w.Path, w.ID)
	if err != nil {
		return CodingCheckpoint{}, err
	}
	seq := 1
	if n := len(existing); n > 0 {
		seq = existing[n-1].Seq + 1
	}
	commit, err := snapshotWorktree(ctx, w.Path, checkpointMessage(taskID, kind, label, seq))
	if err != nil {
		return CodingCheckpoint{}, err
	}
	ref := fmt.Sprintf("%s%04d", checkpointPrefix(w.ID), seq)
	if _, err := runGit(ctx, w.Path, "update-ref", ref, commit, ""); err != nil {
		return CodingCheckpoint{}, err
	}
	return CodingCheckpoint{Ref: ref, SHA: commit, Seq: seq, Kind: kind, Label: label, CreatedAt: nowString()}, nil
}

// listCheckpointRefs 读工作树的检查点（按序号升序），不算改动统计。
func listCheckpointRefs(ctx context.Context, dir, workspaceID string) ([]CodingCheckpoint, error) {
	const fs, rs = "\x1f", "\x1e"
	out, err := runGit(ctx, dir, "for-each-ref",
		"--format=%(refname)%1f%(objectname)%1f%(creatordate:iso-strict)%1f%(contents:body)%1e",
		checkpointPrefix(workspaceID))
	if err != nil {
		return nil, err
	}
	var items []CodingCheckpoint
	for _, rec := range strings.Split(out, rs) {
		rec = strings.TrimLeft(rec, "\r\n")
		if rec == "" {
			continue
		}
		f := strings.SplitN(rec, fs, 4)
		if len(f) < 4 {
			continue
		}
		cp := CodingCheckpoint{Ref: f[0], SHA: f[1], CreatedAt: f[2]}
		seqText := strings.TrimPrefix(f[0], checkpointPrefix(workspaceID))
		if n, err := strconv.Atoi(seqText); err == nil {
			cp.Seq = n
		} else {
			continue
		}
		var label []string
		for _, line := range strings.Split(f[3], "\n") {
			switch {
			case strings.HasPrefix(line, "Aranea-Kind: "):
				cp.Kind = strings.TrimSpace(strings.TrimPrefix(line, "Aranea-Kind: "))
			case strings.HasPrefix(line, "Aranea-Task: "), strings.HasPrefix(line, "Aranea-Seq: "):
			default:
				label = append(label, line)
			}
		}
		cp.Label = strings.TrimSpace(strings.Join(label, "\n"))
		items = append(items, cp)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Seq < items[j].Seq })
	return items, nil
}

func parseShortstat(s string) (files, ins, del int) {
	for _, part := range strings.Split(s, ",") {
		fields := strings.Fields(strings.TrimSpace(part))
		if len(fields) < 2 {
			continue
		}
		n, err := strconv.Atoi(fields[0])
		if err != nil {
			continue
		}
		switch {
		case strings.HasPrefix(fields[1], "file"):
			files = n
		case strings.HasPrefix(fields[1], "insertion"):
			ins = n
		case strings.HasPrefix(fields[1], "deletion"):
			del = n
		}
	}
	return files, ins, del
}

// ListCodingCheckpoints 列出任务的检查点；运行结束的检查点带这次运行改了多少。
// 任务没有隔离工作树（非 Git 项目、旧任务、已移除）时返回空列表。
func (u *Usecase) ListCodingCheckpoints(ctx context.Context, taskID string) ([]CodingCheckpoint, error) {
	w, found, err := getDoc[Workspace](ctx, u.store, kindWorkspace, codingWorktreeID(taskID))
	if err != nil || !found || w.CodingTaskID != taskID || w.Kind != KindWorktree {
		return nil, err
	}
	p, err := u.project(ctx, w.ProjectID)
	if err != nil {
		return nil, nil
	}
	items, err := listCheckpointRefs(ctx, p.Path, w.ID)
	if err != nil {
		return nil, err
	}
	for i := 1; i < len(items); i++ {
		if items[i].Kind != "run_end" {
			continue
		}
		if out, err := runGit(ctx, p.Path, "diff", "--shortstat", items[i-1].SHA, items[i].SHA); err == nil {
			items[i].FilesChanged, items[i].Insertions, items[i].Deletions = parseShortstat(out)
		}
	}
	return items, nil
}

// ResolveCodingCheckpoint 校验检查点属于该任务，返回它的提交。
func (u *Usecase) ResolveCodingCheckpoint(ctx context.Context, taskID, ref string) (string, error) {
	w, found, err := getDoc[Workspace](ctx, u.store, kindWorkspace, codingWorktreeID(taskID))
	if err != nil {
		return "", err
	}
	if !found || w.CodingTaskID != taskID {
		return "", apierror.NotFound(domain, "这个任务没有隔离工作树，没有检查点")
	}
	if !strings.HasPrefix(ref, checkpointPrefix(w.ID)) || strings.Contains(strings.TrimPrefix(ref, checkpointPrefix(w.ID)), "/") {
		return "", apierror.BadRequest(domain, "检查点不属于这个任务")
	}
	p, err := u.project(ctx, w.ProjectID)
	if err != nil {
		return "", err
	}
	sha, err := runGit(ctx, p.Path, "rev-parse", "--verify", "--end-of-options", ref+"^{commit}")
	if err != nil {
		return "", apierror.NotFound(domain, "检查点不存在或已清理")
	}
	return strings.TrimSpace(sha), nil
}

// SnapshotCodingTask 把任务工作树的当前进度存成提交（接着做 / 换工具的起点）；任务必须已经停下。
// 没有隔离工作树时返回 ok=false：调用方在原项目目录里接着做。
func (u *Usecase) SnapshotCodingTask(ctx context.Context, taskID, kind, label string) (sha string, ok bool, err error) {
	w, _, found, err := u.codingCheckpointWorkspace(ctx, taskID)
	if err != nil || !found {
		return "", false, err
	}
	if w.CodingActive {
		return "", true, apierror.FailedPrecondition(domain, "原任务还在运行，等它停下再接着做")
	}
	cp, err := u.CheckpointCodingTask(ctx, taskID, kind, label)
	if err != nil {
		return "", true, err
	}
	return cp.SHA, true, nil
}

// effectiveStart 若快照提交和它的父提交内容一样（没有未提交的改动），就从父提交起步，免得新分支多一个空提交。
func effectiveStart(ctx context.Context, repo, sha string) string {
	tree, err1 := runGit(ctx, repo, "rev-parse", "--verify", sha+"^{tree}")
	parentTree, err2 := runGit(ctx, repo, "rev-parse", "--verify", sha+"^^{tree}")
	if err1 == nil && err2 == nil && strings.TrimSpace(tree) == strings.TrimSpace(parentTree) {
		if parent, err := runGit(ctx, repo, "rev-parse", "--verify", sha+"^"); err == nil {
			return strings.TrimSpace(parent)
		}
	}
	return sha
}

// PrepareCodingCheckoutFrom 给新任务建隔离工作树，起点是来源任务的快照提交；
// 基线沿用来源工作树的基线，这样新任务的审阅 Diff 包含整条接力的改动。
func (u *Usecase) PrepareCodingCheckoutFrom(ctx context.Context, taskID, projectID, projectPath string, lineage CodingLineage) (Workspace, error) {
	src, found, err := getDoc[Workspace](ctx, u.store, kindWorkspace, codingWorktreeID(lineage.FromTaskID))
	if err != nil {
		return Workspace{}, err
	}
	if !found || src.CodingTaskID != lineage.FromTaskID || src.ProjectID != projectID {
		return Workspace{}, apierror.FailedPrecondition(domain, "来源任务没有同一项目下的隔离工作树，不能从它的快照接着做")
	}
	p, err := u.project(ctx, projectID)
	if err != nil {
		return Workspace{}, err
	}
	start, err := runGit(ctx, p.Path, "rev-parse", "--verify", "--end-of-options", strings.TrimSpace(lineage.CommitSHA)+"^{commit}")
	if err != nil {
		return Workspace{}, apierror.FailedPrecondition(domain, "起点快照不存在")
	}
	startSHA := effectiveStart(ctx, p.Path, strings.TrimSpace(start))
	// 来历先落库：准备到一半重试时仍从同一个起点建工作树
	prior, exists, err := getDoc[CodingLineage](ctx, u.store, kindCodingLineage, taskID)
	if err != nil {
		return Workspace{}, err
	}
	if exists {
		startSHA = prior.CommitSHA
	} else {
		lineage.TaskID, lineage.CommitSHA, lineage.CreatedAt = taskID, startSHA, nowString()
		if err := putDoc(ctx, u.store, kindCodingLineage, taskID, lineage); err != nil {
			return Workspace{}, err
		}
	}
	return u.prepareCodingCheckout(ctx, taskID, projectID, projectPath, &codingStart{
		commit: startSHA, baseSHA: src.BaseSHA, baseRef: src.BaseRef, parentID: src.ID,
	})
}

// CodingLineageOf 返回任务的来历（不是接着别的任务做的返回 ok=false）。
func (u *Usecase) CodingLineageOf(ctx context.Context, taskID string) (CodingLineage, bool, error) {
	return getDoc[CodingLineage](ctx, u.store, kindCodingLineage, taskID)
}

// RecordCodingLineage 只记来历、不建工作树：在项目目录里直接接着做（没有隔离快照）时也要能串成同一段对话。
// 已有来历（隔离工作树路径先落的）不覆盖；CommitSHA 留空，工作树准备逻辑据此不会把它当起点。
func (u *Usecase) RecordCodingLineage(ctx context.Context, taskID, fromTaskID, kind string) error {
	taskID, fromTaskID = strings.TrimSpace(taskID), strings.TrimSpace(fromTaskID)
	if taskID == "" || fromTaskID == "" || taskID == fromTaskID {
		return nil
	}
	if _, exists, err := getDoc[CodingLineage](ctx, u.store, kindCodingLineage, taskID); err != nil || exists {
		return err
	}
	return putDoc(ctx, u.store, kindCodingLineage, taskID, CodingLineage{
		TaskID: taskID, FromTaskID: fromTaskID, Kind: kind, CreatedAt: nowString(),
	})
}

// deleteCheckpointRefs 工作树和分支都删掉后清掉它的检查点引用（否则对象永远回收不了）。
func deleteCheckpointRefs(ctx context.Context, repo, workspaceID string) {
	items, err := listCheckpointRefs(ctx, repo, workspaceID)
	if err != nil {
		return
	}
	for _, cp := range items {
		_, _ = runGit(ctx, repo, "update-ref", "-d", cp.Ref)
	}
}
