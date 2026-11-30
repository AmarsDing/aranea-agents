package pack

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"strings"
	"testing"
	"testing/fstest"
)

type testTarEntry struct {
	name     string
	typeflag byte
	data     []byte
}

func makeTestPack(t *testing.T, entries ...testTarEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, entry := range entries {
		hdr := &tar.Header{Name: entry.name, Mode: 0o644, Size: int64(len(entry.data)), Typeflag: entry.typeflag}
		if entry.typeflag == 0 {
			hdr.Typeflag = tar.TypeReg
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if len(entry.data) > 0 {
			if _, err := tw.Write(entry.data); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func validTestManifest() []byte {
	return []byte("api_version: v1\nkind: agent\nname: test\nversion: 1.0.0\n")
}

func TestReadPackLimited_RejectsCompressedSize(t *testing.T) {
	_, err := readCompressedPack(bytes.NewReader(bytes.Repeat([]byte("x"), 256)), 128)
	if err == nil || !strings.Contains(err.Error(), "compressed pack size") {
		t.Fatalf("expected compressed size error, got %v", err)
	}
}

func TestReadPackLimited_RejectsDecompressedSize(t *testing.T) {
	data := makeTestPack(t,
		testTarEntry{name: "manifest.yaml", data: validTestManifest()},
		testTarEntry{name: "large.bin", data: bytes.Repeat([]byte("x"), 4096)},
	)
	_, err := readPackLimited(bytes.NewReader(data), packReadLimits{maxTotal: 1024, maxEntry: 8192, maxEntries: 10})
	if err == nil || !strings.Contains(err.Error(), "decompressed pack size") {
		t.Fatalf("expected decompressed size error, got %v", err)
	}
}

func TestReadPackLimited_RejectsEntryCount(t *testing.T) {
	data := makeTestPack(t,
		testTarEntry{name: "manifest.yaml", data: validTestManifest()},
		testTarEntry{name: "extra.txt", data: []byte("x")},
	)
	_, err := readPackLimited(bytes.NewReader(data), packReadLimits{maxTotal: 4096, maxEntry: 1024, maxEntries: 1})
	if err == nil || !strings.Contains(err.Error(), "entry count") {
		t.Fatalf("expected entry count error, got %v", err)
	}
}

func TestReadPackLimited_RejectsTraversalAndLinks(t *testing.T) {
	tests := []struct {
		name  string
		entry testTarEntry
	}{
		{name: "traversal", entry: testTarEntry{name: "../escape", data: []byte("x")}},
		{name: "backslash traversal", entry: testTarEntry{name: `..\escape`, data: []byte("x")}},
		{name: "symlink", entry: testTarEntry{name: "link", typeflag: tar.TypeSymlink}},
		{name: "hardlink", entry: testTarEntry{name: "link", typeflag: tar.TypeLink}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := makeTestPack(t, testTarEntry{name: "manifest.yaml", data: validTestManifest()}, tt.entry)
			_, err := readPackLimited(bytes.NewReader(data), packReadLimits{maxTotal: 4096, maxEntry: 1024, maxEntries: 10})
			if err == nil {
				t.Fatal("expected unsafe entry to be rejected")
			}
		})
	}
}

func TestReadPackFromFSLimited_RejectsTotalSize(t *testing.T) {
	fsys := fstest.MapFS{
		"pack/manifest.yaml": &fstest.MapFile{Data: validTestManifest()},
		"pack/large.bin":     &fstest.MapFile{Data: bytes.Repeat([]byte("x"), 64)},
	}
	_, err := readPackFromFSLimited(fsys, "pack", 128, 32, 10)
	if err == nil || !strings.Contains(err.Error(), "fs pack size") {
		t.Fatalf("expected fs total size error, got %v", err)
	}
}
