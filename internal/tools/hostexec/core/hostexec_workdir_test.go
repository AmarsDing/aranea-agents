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
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestContainWorkdirRejectsEscapeAndSymlink(t *testing.T) {
	base := t.TempDir()
	inside := filepath.Join(base, "inside")
	outside := t.TempDir()
	require.NoError(t, os.Mkdir(inside, 0o700))

	got, err := containWorkdir(inside, base)
	require.NoError(t, err)
	require.Equal(t, inside, got)

	for _, candidate := range []string{outside, filepath.Join(base, "..", filepath.Base(outside))} {
		_, err := containWorkdir(candidate, base)
		require.ErrorContains(t, err, "outside base directory")
	}

	link := filepath.Join(base, "escape")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	_, err = containWorkdir(link, base)
	require.ErrorContains(t, err, "outside base directory")
}
