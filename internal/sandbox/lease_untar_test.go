package sandbox

import (
	"archive/tar"
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestUntarFilesBoundsPayloadAndEntries(t *testing.T) {
	t.Run("regular files only", func(t *testing.T) {
		var archive bytes.Buffer
		tw := tar.NewWriter(&archive)
		writeTarEntry(t, tw, "nested/result.txt", []byte("ok"), tar.TypeReg)
		if err := tw.WriteHeader(&tar.Header{Name: "escape", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"}); err != nil {
			t.Fatal(err)
		}
		if err := tw.Close(); err != nil {
			t.Fatal(err)
		}
		var names []string
		err := UntarFiles(&archive, 1024, func(name string, content []byte) error {
			names = append(names, name)
			if string(content) != "ok" {
				t.Fatalf("content=%q", content)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("UntarFiles: %v", err)
		}
		if len(names) != 1 || names[0] != "nested/result.txt" {
			t.Fatalf("written names=%v", names)
		}
	})

	t.Run("payload overflow", func(t *testing.T) {
		var archive bytes.Buffer
		tw := tar.NewWriter(&archive)
		writeTarEntry(t, tw, "large.bin", []byte("12345"), tar.TypeReg)
		if err := tw.Close(); err != nil {
			t.Fatal(err)
		}
		if err := UntarFiles(&archive, 4, func(string, []byte) error { return nil }); !errors.Is(err, ErrTooLarge) {
			t.Fatalf("err=%v, want ErrTooLarge", err)
		}
	})

	t.Run("zero byte entry flood", func(t *testing.T) {
		var archive bytes.Buffer
		tw := tar.NewWriter(&archive)
		for i := 0; i < 10001; i++ {
			writeTarEntry(t, tw, "empty", nil, tar.TypeReg)
		}
		if err := tw.Close(); err != nil {
			t.Fatal(err)
		}
		written := 0
		err := UntarFiles(&archive, 0, func(string, []byte) error {
			written++
			return nil
		})
		if !errors.Is(err, ErrTooLarge) {
			t.Fatalf("err=%v, want ErrTooLarge", err)
		}
		if written != 10000 {
			t.Fatalf("written=%d, want 10000", written)
		}
	})

	t.Run("oversized path", func(t *testing.T) {
		var archive bytes.Buffer
		tw := tar.NewWriter(&archive)
		writeTarEntry(t, tw, strings.Repeat("a", 4097), nil, tar.TypeReg)
		if err := tw.Close(); err != nil {
			t.Fatal(err)
		}
		if err := UntarFiles(&archive, 0, func(string, []byte) error { return nil }); !errors.Is(err, ErrTooLarge) {
			t.Fatalf("err=%v, want ErrTooLarge", err)
		}
	})

	t.Run("metadata flood", func(t *testing.T) {
		var archive bytes.Buffer
		tw := tar.NewWriter(&archive)
		name := strings.Repeat("a", 4096)
		for i := 0; i < 2100; i++ {
			writeTarEntry(t, tw, name, nil, tar.TypeReg)
		}
		if err := tw.Close(); err != nil {
			t.Fatal(err)
		}
		if err := UntarFiles(&archive, 0, func(string, []byte) error { return nil }); !errors.Is(err, ErrTooLarge) {
			t.Fatalf("err=%v, want ErrTooLarge", err)
		}
	})
}

func writeTarEntry(t *testing.T, tw *tar.Writer, name string, content []byte, typeflag byte) {
	t.Helper()
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(content)), Typeflag: typeflag}); err != nil {
		t.Fatal(err)
	}
	if len(content) > 0 {
		if _, err := tw.Write(content); err != nil {
			t.Fatal(err)
		}
	}
}
