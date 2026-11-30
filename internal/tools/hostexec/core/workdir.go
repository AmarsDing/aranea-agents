//
// Tencent is pleased to support the open source community by making
// trpc-agent-go available.
//
// Copyright (C) 2025 Tencent.  All rights reserved.
//
// trpc-agent-go is licensed under the Apache License Version 2.0.
//

package hostexec

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func resolveBaseDir(raw string) (string, error) {
	baseDir, err := resolveWorkdir(raw, "")
	if err != nil {
		return "", err
	}
	if baseDir == "" {
		return "", nil
	}
	return filepath.Abs(baseDir)
}

func resolveWorkdir(
	raw string,
	baseDir string,
) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return baseDir, nil
	}
	if s == "~" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return home, nil
	}
	if strings.HasPrefix(s, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		s = filepath.Join(home, strings.TrimPrefix(s, "~/"))
	}
	if baseDir != "" && !filepath.IsAbs(s) {
		return filepath.Join(baseDir, s), nil
	}
	if filepath.IsAbs(s) {
		return s, nil
	}
	return filepath.Abs(s)
}

func containWorkdir(workdir, baseDir string) (string, error) {
	if strings.TrimSpace(baseDir) == "" {
		return workdir, nil
	}
	base, err := filepath.EvalSymlinks(baseDir)
	if err != nil {
		return "", fmt.Errorf("resolve hostexec base directory: %w", err)
	}
	candidate, err := filepath.EvalSymlinks(workdir)
	if err != nil {
		return "", fmt.Errorf("resolve hostexec workdir: %w", err)
	}
	rel, err := filepath.Rel(base, candidate)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("hostexec workdir %q is outside base directory %q", workdir, baseDir)
	}
	info, err := os.Stat(candidate)
	if err != nil {
		return "", fmt.Errorf("stat hostexec workdir: %w", err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("hostexec workdir %q is not a directory", workdir)
	}
	return candidate, nil
}

func resolveExecWorkdir(raw, baseDir string) (string, error) {
	workdir, err := resolveWorkdir(raw, baseDir)
	if err != nil {
		return "", err
	}
	return containWorkdir(workdir, baseDir)
}
