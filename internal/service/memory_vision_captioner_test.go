package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"aranea-agents/internal/biz"
	artifactbiz "aranea-agents/internal/biz/artifact"
)

type stubArtifactLoader struct {
	art artifactbiz.Artifact
	raw []byte
	err error
}

func (s *stubArtifactLoader) Load(_ context.Context, _ string, _ int) (artifactbiz.Artifact, []byte, error) {
	return s.art, s.raw, s.err
}

type stubVisionExtractor struct {
	md  string
	err error
}

func (s *stubVisionExtractor) Supports(_ string, mime string) bool {
	return strings.HasPrefix(strings.ToLower(mime), "image/")
}

func (s *stubVisionExtractor) Extract(_ context.Context, _ []byte, _, _ string) (string, error) {
	return s.md, s.err
}

func TestArtifactMediaCaptioner_CaptionsImageFromArtifact(t *testing.T) {
	loader := &stubArtifactLoader{
		art: artifactbiz.Artifact{ID: "art-1", Name: "err.png", MimeType: "image/png"},
		raw: []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A},
	}
	vision := &stubVisionExtractor{md: "## Error Screen\nHTTP 502 Bad Gateway"}
	capper := NewArtifactMediaCaptioner(loader, vision)

	res, err := capper.CaptionAttachment(context.Background(), biz.ConsolidateAttachment{
		ArtifactID: "art-1",
		Name:       "err.png",
		MimeType:   "image/png",
		SHA256:     ComputeAttachmentSHA256(loader.raw),
	})
	if err != nil {
		t.Fatalf("CaptionAttachment: %v", err)
	}
	if !strings.Contains(res.Caption, "HTTP 502") || res.Model != "vision_extractor" {
		t.Fatalf("unexpected caption result: %+v", res)
	}
}

func TestArtifactMediaCaptioner_RejectsUnsupportedAndPropagatesErrors(t *testing.T) {
	loader := &stubArtifactLoader{err: errors.New("not found")}
	vision := &stubVisionExtractor{}
	capper := NewArtifactMediaCaptioner(loader, vision)

	if _, err := capper.CaptionAttachment(context.Background(), biz.ConsolidateAttachment{
		ArtifactID: "art-pdf",
		MimeType:   "application/pdf",
	}); err == nil {
		t.Fatal("expected unsupported mime error for PDF")
	}
	if _, err := capper.CaptionAttachment(context.Background(), biz.ConsolidateAttachment{
		ArtifactID: "art-missing",
		MimeType:   "image/png",
	}); err == nil {
		t.Fatal("expected artifact load error")
	}
}
