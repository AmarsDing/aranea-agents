package pack

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"testing"
	"time"
)

func TestWritePackRejectsUnsafeArchivePaths(t *testing.T) {
	tests := []struct {
		name string
		pack *Pack
	}{
		{name: "agent key", pack: &Pack{Agents: []AgentPackSpec{{Key: "../../escape", DisplayName: "Escape"}}}},
		{name: "team key", pack: &Pack{Teams: []TeamPackSpec{{Key: "../escape", DisplayName: "Escape", Mode: "sequential"}}}},
		{name: "graph id", pack: &Pack{Graphs: []GraphPackSpec{{ID: "/escape", Name: "Escape", EntryPoint: "start"}}}},
		{name: "file owner", pack: &Pack{AgentFiles: map[string]map[string]string{"../escape": {"a.md": "x"}}}},
		{name: "file name", pack: &Pack{AgentFiles: map[string]map[string]string{"agent": {"../../escape.md": "x"}}}},
		{name: "windows path", pack: &Pack{AgentFiles: map[string]map[string]string{"agent": {"C:\\escape.md": "x"}}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := WritePackDeterministic(tt.pack, &bytes.Buffer{}); err == nil {
				t.Fatal("unsafe archive path was accepted")
			}
		})
	}
}

func TestWritePackDeterministic_ReproducibleAndReadable(t *testing.T) {
	pack := &Pack{
		Manifest: ManifestSpec{
			APIVersion: "v1", Kind: "industry", Name: "ccgs-test", Version: "1.3.0",
			Source: "Donchitos/Claude-Code-Game-Studios", SourceCommit: "abc0de7", License: "MIT",
			Profile: "minimal", GeneratorVersion: "1.0.0",
		},
		Agents: []AgentPackSpec{{Key: "ccgs-demo__general", DisplayName: "Demo"}},
		AgentFiles: map[string]map[string]string{
			"ccgs-demo__general": {"EXTRA.md": "unknown section\n"},
		},
	}
	var first, second bytes.Buffer
	if err := WritePackDeterministic(pack, &first); err != nil {
		t.Fatalf("first write: %v", err)
	}
	if err := WritePackDeterministic(pack, &second); err != nil {
		t.Fatalf("second write: %v", err)
	}
	if !bytes.Equal(first.Bytes(), second.Bytes()) {
		t.Fatal("deterministic packs differ")
	}
	parsed, err := ReadPack(bytes.NewReader(first.Bytes()))
	if err != nil {
		t.Fatalf("ReadPack: %v", err)
	}
	if parsed.Manifest.SourceCommit != "abc0de7" || parsed.Manifest.Profile != "minimal" {
		t.Fatalf("metadata not preserved: %#v", parsed.Manifest)
	}
	if got := parsed.AgentFiles["ccgs-demo__general"]["EXTRA.md"]; got != "unknown section\n" {
		t.Fatalf("agent file = %q", got)
	}

	gz, err := gzip.NewReader(bytes.NewReader(first.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if !hdr.ModTime.Equal(time.Unix(0, 0).UTC()) {
			t.Fatalf("%s modtime = %s", hdr.Name, hdr.ModTime)
		}
		if hdr.Uid != 0 || hdr.Gid != 0 || hdr.Mode != 0o644 {
			t.Fatalf("%s has nondeterministic ownership/mode: %#v", hdr.Name, hdr)
		}
	}
}
