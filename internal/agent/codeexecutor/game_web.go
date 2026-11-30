package codeexecutor

import (
	"archive/tar"
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"aranea-agents/internal/sandbox"
	"aranea-agents/internal/workspace"
)

const (
	gameWebProjectDir      = "/tmp/game-web-project"
	gameWebArtifactName    = "game-web-qa.zip"
	gameWebStageTimeout    = 60 * time.Second
	gameWebStageMaxEntries = 4096
	gameWebStageMaxFiles   = 2000
	gameWebStageMaxFile    = 8 << 20
	gameWebStageMaxTotal   = 32 << 20
)

var gameWebStageSkipNames = map[string]bool{
	".git": true, "node_modules": true, ".venv": true, "venv": true,
	"__pycache__": true, ".pytest_cache": true, ".next": true,
	"dist": true, "build": true, "coverage": true,
}

func stageGameWebWorkspace(ctx context.Context, lease *sandbox.Lease) error {
	root, ok := workspace.ProjectRootFromContext(ctx)
	if !ok {
		return fmt.Errorf("game-web shared project workspace is missing")
	}
	archive, err := buildGameWebWorkspaceArchive(root)
	if err != nil {
		return err
	}
	stageCtx, cancel := context.WithTimeout(ctx, gameWebStageTimeout)
	defer cancel()
	res, err := lease.Exec(stageCtx, sandbox.ExecSpec{
		Argv:  []string{"sh", "-c", "set -eu; rm -rf -- /tmp/game-web-project; mkdir -p -- /tmp/game-web-project; tar -xf - -C /tmp/game-web-project"},
		Stdin: string(archive),
	})
	if err != nil {
		return fmt.Errorf("stage game-web workspace: %w", err)
	}
	if res.TimedOut {
		return fmt.Errorf("stage game-web workspace: timeout")
	}
	if res.ExitCode != 0 {
		return fmt.Errorf("stage game-web workspace: exit %d: %s", res.ExitCode, strings.TrimSpace(res.Stderr))
	}
	return nil
}

func buildGameWebWorkspaceArchive(root string) ([]byte, error) {
	root = strings.TrimSpace(root)
	if root == "" {
		return nil, fmt.Errorf("game-web workspace root is empty")
	}
	absolute, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve game-web workspace: %w", err)
	}
	canonical, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return nil, fmt.Errorf("resolve game-web workspace symlinks: %w", err)
	}
	info, err := os.Stat(canonical)
	if err != nil || !info.IsDir() {
		return nil, fmt.Errorf("game-web workspace is not a directory")
	}

	rootHandle, err := os.OpenRoot(canonical)
	if err != nil {
		return nil, fmt.Errorf("open game-web workspace root: %w", err)
	}
	defer func() { _ = rootHandle.Close() }()

	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	entries, files := 0, 0
	var total int64
	err = filepath.WalkDir(canonical, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == canonical {
			return nil
		}
		name := entry.Name()
		rel, err := filepath.Rel(canonical, path)
		if err != nil {
			return err
		}
		if gameWebStageSkipNames[name] || isGameWebIgnoredFile(name) || isGameWebIgnoredPath(filepath.ToSlash(rel)) {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		entries++
		if entries > gameWebStageMaxEntries {
			return fmt.Errorf("game-web workspace exceeds %d entries", gameWebStageMaxEntries)
		}
		fileInfo, err := entry.Info()
		if err != nil {
			return err
		}
		if fileInfo.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("game-web workspace symlink is not allowed: %s", path)
		}
		header, err := tar.FileInfoHeader(fileInfo, "")
		if err != nil {
			return err
		}
		header.Name = filepath.ToSlash(rel)
		header.ModTime = time.Unix(0, 0)
		header.AccessTime = time.Time{}
		header.ChangeTime = time.Time{}
		header.Uname = ""
		header.Gname = ""
		if entry.IsDir() {
			header.Mode = 0o755
			header.Typeflag = tar.TypeDir
			header.Size = 0
			return tw.WriteHeader(header)
		}
		if !fileInfo.Mode().IsRegular() {
			return fmt.Errorf("game-web workspace special file is not allowed: %s", path)
		}
		files++
		if files > gameWebStageMaxFiles {
			return fmt.Errorf("game-web workspace exceeds %d files", gameWebStageMaxFiles)
		}
		file, err := rootHandle.Open(rel)
		if err != nil {
			return fmt.Errorf("open game-web workspace file without escaping root: %w", err)
		}
		openedInfo, err := file.Stat()
		if err != nil {
			_ = file.Close()
			return err
		}
		if !openedInfo.Mode().IsRegular() || !os.SameFile(fileInfo, openedInfo) {
			_ = file.Close()
			return fmt.Errorf("game-web workspace file changed while staging: %s", path)
		}
		if openedInfo.Size() > gameWebStageMaxFile {
			_ = file.Close()
			return fmt.Errorf("game-web workspace file exceeds %d bytes: %s", gameWebStageMaxFile, path)
		}
		if total > gameWebStageMaxTotal-openedInfo.Size() {
			_ = file.Close()
			return fmt.Errorf("game-web workspace exceeds %d bytes", gameWebStageMaxTotal)
		}
		total += openedInfo.Size()
		header.Size = openedInfo.Size()
		header.Mode = 0o644
		header.Typeflag = tar.TypeReg
		if err := tw.WriteHeader(header); err != nil {
			_ = file.Close()
			return err
		}
		written, copyErr := io.CopyN(tw, file, openedInfo.Size()+1)
		closeErr := file.Close()
		if copyErr != nil && copyErr != io.EOF {
			return copyErr
		}
		if written != openedInfo.Size() {
			return fmt.Errorf("game-web workspace file changed size while staging: %s", path)
		}
		return closeErr
	})
	if err != nil {
		return nil, fmt.Errorf("archive game-web workspace: %w", err)
	}
	if err := tw.Close(); err != nil {
		return nil, fmt.Errorf("close game-web workspace archive: %w", err)
	}
	return buf.Bytes(), nil
}

func isGameWebIgnoredFile(name string) bool {
	lower := strings.ToLower(name)
	if lower == ".env" || strings.HasPrefix(lower, ".env.") || lower == ".npmrc" || lower == ".pypirc" {
		return true
	}
	if lower == "id_rsa" || lower == "id_ed25519" || lower == "credentials.json" || lower == ".netrc" {
		return true
	}
	return strings.HasSuffix(lower, ".pem") || strings.HasSuffix(lower, ".key") || strings.HasSuffix(lower, ".p12") || strings.HasSuffix(lower, ".pfx")
}

func isGameWebIgnoredPath(rel string) bool {
	rel = strings.ToLower(filepath.ToSlash(rel))
	return rel == ".aws/credentials" || rel == ".docker/config.json" ||
		strings.HasSuffix(rel, "/.aws/credentials") || strings.HasSuffix(rel, "/.docker/config.json")
}
