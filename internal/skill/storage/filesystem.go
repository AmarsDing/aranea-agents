package storage

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"aranea-agents/internal/biz/skill"
	"aranea-agents/pkg/apierror"
)

// AtomicWriteFile 原子写文件（P1-3 事务式 reload 的文件层形态）：先写同目录
// 临时文件，再 rename 覆盖目标——进程在写入中途崩溃时，读者只会看到旧内容或
// 新内容，绝不会看到截断的半写文件（watcher 会把截断的 SKILL.md 当损坏包
// 拒绝，造成误伤）。tmp 文件存在窗口为毫秒级，且校验/同步只消费 SKILL.md，
// 即使被 watcher 恰好读入也不影响结果。
func AtomicWriteFile(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Chmod(tmpName, perm); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	// rename 在同目录内是原子替换；残留 tmp（崩溃遗留）无害，下次写入
	// 会新建独立 tmp 名，旧 tmp 由目录治理清理。
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

type skillFilesystem struct {
	resolveRootFn func(ctx context.Context) string
}

func NewSkillFilesystem(resolveRootFn func(ctx context.Context) string) skill.SkillFilesystem {
	if resolveRootFn == nil {
		resolveRootFn = func(_ context.Context) string { return ResolveRoot() }
	}
	return &skillFilesystem{resolveRootFn: resolveRootFn}
}

func (f *skillFilesystem) ResolveRoot(ctx context.Context) string {
	return f.resolveRootFn(ctx)
}

func (f *skillFilesystem) CreateSkillDir(slug string, body string) (string, error) {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return "", apierror.BadRequest(apierror.DomainSkill, "slug is required for skill directory creation")
	}
	// Reject path traversal attempts (Unix and Windows) and "." (root itself).
	if slug == "." || strings.Contains(slug, "..") || strings.Contains(slug, "/") || strings.Contains(slug, "\\") {
		return "", apierror.BadRequest(apierror.DomainSkill, "slug contains unsafe path characters")
	}
	// Reject Windows drive prefixes (e.g. "C:").
	if filepath.VolumeName(slug) != "" || (len(slug) >= 2 && slug[1] == ':') {
		return "", apierror.BadRequest(apierror.DomainSkill, "slug contains unsafe path characters")
	}
	root := f.resolveRootFn(context.Background())
	dir := filepath.Join(root, slug)
	// Verify the resolved path is strictly within root (Windows-safe via filepath.Rel).
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return "", apierror.BadRequest(apierror.DomainSkill, "invalid skill slug")
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", apierror.BadRequest(apierror.DomainSkill, "invalid skill root")
	}
	rel, err := filepath.Rel(absRoot, absDir)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", apierror.BadRequest(apierror.DomainSkill, "slug escapes root directory")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if err := AtomicWriteFile(filepath.Join(dir, "SKILL.md"), []byte(body), 0o644); err != nil {
		return "", err
	}
	return dir, nil
}

func (f *skillFilesystem) ListFiles(dir string) ([]skill.SkillFileEntry, error) {
	var items []skill.SkillFileEntry
	walkErr := filepath.WalkDir(dir, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		items = append(items, skill.SkillFileEntry{
			Path:      rel,
			Name:      pathBase(rel),
			Language:  languageForPath(rel),
			Size:      info.Size(),
			UpdatedAt: info.ModTime().UTC().Format("2006-01-02T15:04:05Z07:00"),
		})
		return nil
	})
	if walkErr != nil {
		return nil, walkErr
	}
	return items, nil
}

func (f *skillFilesystem) ReadFile(dir string, relPath string) (skill.SkillFileContent, error) {
	root, path, err := f.SafeFilePath(dir, relPath)
	if err != nil {
		return skill.SkillFileContent{}, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return skill.SkillFileContent{}, err
	}
	if info.IsDir() {
		return skill.SkillFileContent{}, errors.New("skill file path points to a directory")
	}
	if info.Size() > 2*1024*1024 {
		return skill.SkillFileContent{}, errors.New("skill file is too large to edit")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return skill.SkillFileContent{}, err
	}
	rel, _ := filepath.Rel(root, path)
	rel = filepath.ToSlash(rel)
	return skill.SkillFileContent{Path: rel, Content: string(raw), Language: languageForPath(rel)}, nil
}

func (f *skillFilesystem) WriteFile(dir string, relPath string, content string) error {
	root, path, err := f.SafeFilePath(dir, relPath)
	if err != nil {
		return err
	}
	if path == root {
		return apierror.BadRequest(apierror.DomainSkill, "unsafe skill file path")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return AtomicWriteFile(path, []byte(content), 0o644)
}

func (f *skillFilesystem) DeleteFile(dir string, relPath string) error {
	root, path, err := f.SafeFilePath(dir, relPath)
	if err != nil {
		return err
	}
	if path == root {
		return apierror.BadRequest(apierror.DomainSkill, "unsafe skill file path")
	}
	return os.Remove(path)
}

// RemoveSkillDir deletes a whole skill directory tree. The target must be a
// direct child of (or at least contained under) the resolved storage root;
// removing the root itself or anything outside it is rejected. A nonexistent
// directory is treated as success so delete flows stay idempotent.
func (f *skillFilesystem) RemoveSkillDir(dir string) error {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return apierror.BadRequest(apierror.DomainSkill, "skill dir is required")
	}
	root := f.resolveRootFn(context.Background())
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	rel, relErr := filepath.Rel(absRoot, absDir)
	if relErr != nil {
		return apierror.BadRequest(apierror.DomainSkill, "skill dir escapes root directory")
	}
	if rel == "." {
		return apierror.BadRequest(apierror.DomainSkill, "refusing to remove the skill storage root")
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return apierror.BadRequest(apierror.DomainSkill, "skill dir escapes root directory")
	}
	info, statErr := os.Lstat(absDir)
	if os.IsNotExist(statErr) {
		return nil
	}
	if statErr != nil {
		return statErr
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return apierror.BadRequest(apierror.DomainSkill, "refusing to remove symlink skill dir")
	}
	if resolvedRoot, rErr := filepath.EvalSymlinks(absRoot); rErr == nil {
		if resolvedDir, dErr := filepath.EvalSymlinks(absDir); dErr == nil {
			if rRel, err := filepath.Rel(resolvedRoot, resolvedDir); err != nil || rRel == "." || rRel == ".." || strings.HasPrefix(rRel, ".."+string(os.PathSeparator)) {
				return apierror.BadRequest(apierror.DomainSkill, "skill dir escapes root directory")
			}
		}
	}
	return os.RemoveAll(absDir)
}

func (f *skillFilesystem) RootAccessible(ctx context.Context) bool {
	root := f.resolveRootFn(ctx)
	st, err := os.Stat(root)
	return err == nil && st.IsDir()
}

func (f *skillFilesystem) DirExists(dir string) bool {
	st, err := os.Stat(dir)
	return err == nil && st.IsDir()
}

func (f *skillFilesystem) SafeFilePath(dir string, relPath string) (string, string, error) {
	rawRel := strings.TrimSpace(relPath)
	relPath = strings.TrimSpace(filepath.ToSlash(rawRel))
	if relPath == "" || strings.Contains(relPath, "..") || strings.HasPrefix(relPath, "/") ||
		filepath.IsAbs(rawRel) || filepath.VolumeName(rawRel) != "" || (len(relPath) >= 2 && relPath[1] == ':') {
		return "", "", apierror.BadRequest(apierror.DomainSkill, "unsafe skill file path")
	}
	path := filepath.Join(dir, filepath.FromSlash(relPath))
	absRoot, err := filepath.Abs(dir)
	if err != nil {
		return "", "", err
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return "", "", err
	}
	// Use filepath.Rel for robust containment check (Windows-compatible).
	rel, err := filepath.Rel(absRoot, absPath)
	if err != nil {
		return "", "", apierror.BadRequest(apierror.DomainSkill, "skill file path escapes skill directory")
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", "", apierror.BadRequest(apierror.DomainSkill, "skill file path escapes skill directory")
	}
	// Symlink defense: ensure resolved existing target (or nearest existing parent) stays inside canonical root.
	if canonicalRoot, rErr := filepath.EvalSymlinks(absRoot); rErr == nil {
		if info, lErr := os.Lstat(absPath); lErr == nil {
			if absPath != absRoot && info.Mode()&os.ModeSymlink != 0 {
				return "", "", apierror.BadRequest(apierror.DomainSkill, "symlink skill file path is not allowed")
			}
			if canonicalPath, pErr := filepath.EvalSymlinks(absPath); pErr == nil {
				if cRel, err := filepath.Rel(canonicalRoot, canonicalPath); err != nil || cRel == ".." || strings.HasPrefix(cRel, ".."+string(os.PathSeparator)) {
					return "", "", apierror.BadRequest(apierror.DomainSkill, "skill file path escapes skill directory")
				}
			}
		} else if os.IsNotExist(lErr) {
			// Walk up to the nearest existing ancestor directory and verify it doesn't escape via symlink.
			ancestor := filepath.Dir(absPath)
			for {
				if _, aErr := os.Lstat(ancestor); aErr == nil {
					if canonicalAnc, cErr := filepath.EvalSymlinks(ancestor); cErr == nil {
						if cRel, err := filepath.Rel(canonicalRoot, canonicalAnc); err != nil || cRel == ".." || strings.HasPrefix(cRel, ".."+string(os.PathSeparator)) {
							return "", "", apierror.BadRequest(apierror.DomainSkill, "skill file path escapes skill directory")
						}
					}
					break
				}
				next := filepath.Dir(ancestor)
				if next == ancestor {
					break
				}
				ancestor = next
			}
		}
	}
	return absRoot, absPath, nil
}

func languageForPath(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".md", ".markdown":
		return "markdown"
	case ".js", ".mjs", ".cjs":
		return "javascript"
	case ".ts":
		return "typescript"
	case ".py":
		return "python"
	case ".json":
		return "json"
	case ".yaml", ".yml":
		return "yaml"
	case ".sh":
		return "shell"
	default:
		return "text"
	}
}

func pathBase(name string) string {
	name = strings.Trim(filepath.ToSlash(name), "/")
	if name == "" || name == "." {
		return ""
	}
	parts := strings.Split(name, "/")
	return parts[len(parts)-1]
}
