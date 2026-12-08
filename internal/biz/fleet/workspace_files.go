package fleet

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"aranea-agents/pkg/apierror"
	"github.com/google/uuid"
)

const (
	maxWorkspaceFileSize = 256 << 10
	maxWorkspaceFiles    = 600
)

type WorkspaceTextFile struct {
	Content  string
	Revision string
}

func (u *Usecase) fileWorkspace(ctx context.Context, id string) (Workspace, error) {
	w, err := u.workspace(ctx, id)
	if err != nil {
		return Workspace{}, err
	}
	if w.Kind != KindWorktree || w.Archived || w.Status != WorkspaceReady {
		return Workspace{}, apierror.FailedPrecondition(domain, "文件面板仅适用于可用的托管工作树")
	}
	project, err := u.project(ctx, w.ProjectID)
	if err != nil {
		return Workspace{}, err
	}
	if err := validateCodingCheckout(ctx, u.opts.WorktreeRoot, project.Path, w); err != nil {
		return Workspace{}, err
	}
	return w, nil
}

func (u *Usecase) ListWorkspaceFiles(ctx context.Context, id, query string) ([]string, bool, error) {
	w, err := u.fileWorkspace(ctx, id)
	if err != nil {
		return nil, false, err
	}
	if len(query) > 256 {
		return nil, false, apierror.BadRequest(domain, "文件筛选条件过长")
	}
	output, err := runGit(ctx, w.Path, "ls-files", "--cached", "--deduplicate", "-z")
	if err != nil {
		return nil, false, err
	}
	query = strings.ToLower(strings.TrimSpace(query))
	paths := make([]string, 0, maxWorkspaceFiles)
	for _, path := range strings.Split(output, "\x00") {
		if !validWorkspaceFilePath(path) || !strings.Contains(strings.ToLower(path), query) {
			continue
		}
		if len(paths) == maxWorkspaceFiles {
			return paths, true, nil
		}
		paths = append(paths, path)
	}
	return paths, false, nil
}

func (u *Usecase) ReadWorkspaceFile(ctx context.Context, id, path string) (WorkspaceTextFile, error) {
	w, err := u.fileWorkspace(ctx, id)
	if err != nil {
		return WorkspaceTextFile{}, err
	}
	root, err := openTrackedWorkspace(ctx, w.Path, path)
	if err != nil {
		return WorkspaceTextFile{}, err
	}
	defer root.Close()
	file, _, err := readWorkspaceText(root, path)
	return file, err
}

func (u *Usecase) WriteWorkspaceFile(ctx context.Context, id, path, content, expected string) (WorkspaceTextFile, error) {
	if !validDeliverySHA(expected) || len(expected) != 64 || len(content) > maxWorkspaceFileSize ||
		!utf8.ValidString(content) || strings.ContainsRune(content, 0) {
		return WorkspaceTextFile{}, apierror.BadRequest(domain, "文件内容或版本不受支持")
	}
	u.workspaceMu.Lock()
	defer u.workspaceMu.Unlock()
	w, err := u.fileWorkspace(ctx, id)
	if err != nil {
		return WorkspaceTextFile{}, err
	}
	if w.CodingActive || hasWorkingAgent(u.ListTerminals(id)) {
		return WorkspaceTextFile{}, apierror.FailedPrecondition(domain, "等当前 Agent 执行结束后再保存文件")
	}
	root, err := openTrackedWorkspace(ctx, w.Path, path)
	if err != nil {
		return WorkspaceTextFile{}, err
	}
	defer root.Close()
	current, info, err := readWorkspaceText(root, path)
	if err != nil {
		return WorkspaceTextFile{}, err
	}
	if current.Revision != expected {
		return WorkspaceTextFile{}, apierror.Conflict(domain, "文件已变化，请先重新读取")
	}
	if current.Content == content {
		return current, nil
	}
	name := filepath.FromSlash(path)
	temp := filepath.Join(filepath.Dir(name), ".aranea-edit-"+uuid.NewString())
	file, err := root.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, info.Mode().Perm())
	if err != nil {
		return WorkspaceTextFile{}, err
	}
	defer root.Remove(temp)
	_, writeErr := io.WriteString(file, content)
	closeErr := file.Close()
	if writeErr != nil {
		return WorkspaceTextFile{}, writeErr
	}
	if closeErr != nil {
		return WorkspaceTextFile{}, closeErr
	}
	latest, latestInfo, err := readWorkspaceText(root, path)
	if err != nil || latest.Revision != expected || !os.SameFile(info, latestInfo) {
		return WorkspaceTextFile{}, apierror.Conflict(domain, "文件已变化，请先重新读取")
	}
	if err := root.Rename(temp, name); err != nil {
		return WorkspaceTextFile{}, err
	}
	return workspaceText(content), nil
}

func hasWorkingAgent(terminals []TerminalInfo) bool {
	for _, term := range terminals {
		if term.Agent != "shell" && (term.Status == StatusWorking || term.Status == StatusStarting || term.Status == StatusNeedsInput) {
			return true
		}
	}
	return false
}

func validWorkspaceFilePath(path string) bool {
	if path == "" || path == "." || len(path) > 4096 || !utf8.ValidString(path) || strings.ContainsAny(path, "\\:\x00") || !fs.ValidPath(path) ||
		!filepath.IsLocal(filepath.FromSlash(path)) {
		return false
	}
	for _, part := range strings.Split(path, "/") {
		if strings.EqualFold(strings.TrimRight(part, " ."), ".git") {
			return false
		}
	}
	return true
}

func openTrackedWorkspace(ctx context.Context, base, path string) (*os.Root, error) {
	if !validWorkspaceFilePath(path) {
		return nil, apierror.BadRequest(domain, "无效的工作树文件路径")
	}
	tracked, err := runGit(ctx, base, "--literal-pathspecs", "ls-files", "--cached", "--deduplicate", "-z", "--", path)
	if err != nil || tracked != path+"\x00" {
		return nil, apierror.NotFound(domain, "文件未在当前工作树的 Git 索引中登记")
	}
	return os.OpenRoot(base)
}

func readWorkspaceText(root *os.Root, path string) (WorkspaceTextFile, fs.FileInfo, error) {
	parts := strings.Split(path, "/")
	for end := 1; end < len(parts); end++ {
		info, err := root.Lstat(filepath.Join(parts[:end]...))
		if err != nil || !info.IsDir() {
			return WorkspaceTextFile{}, nil, apierror.NotFound(domain, "工作树目录已移动或不可读取")
		}
	}
	name := filepath.FromSlash(path)
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() {
		return WorkspaceTextFile{}, nil, apierror.NotFound(domain, "工作树文件不可读取")
	}
	if info.Size() > maxWorkspaceFileSize {
		return WorkspaceTextFile{}, nil, apierror.FailedPrecondition(domain, "文件超过编辑器大小限制")
	}
	f, err := root.Open(name)
	if err != nil {
		return WorkspaceTextFile{}, nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return WorkspaceTextFile{}, nil, apierror.Conflict(domain, "文件已变化，请先重新读取")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxWorkspaceFileSize+1))
	if err != nil {
		return WorkspaceTextFile{}, nil, err
	}
	if len(data) > maxWorkspaceFileSize || !utf8.Valid(data) || strings.ContainsRune(string(data), 0) {
		return WorkspaceTextFile{}, nil, apierror.FailedPrecondition(domain, "编辑器仅支持小型 UTF-8 文本文件")
	}
	return workspaceText(string(data)), opened, nil
}

func workspaceText(content string) WorkspaceTextFile {
	digest := sha256.Sum256([]byte(content))
	return WorkspaceTextFile{Content: content, Revision: hex.EncodeToString(digest[:])}
}
