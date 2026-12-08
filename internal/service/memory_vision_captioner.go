package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"strings"

	"aranea-agents/internal/biz"
	artifactbiz "aranea-agents/internal/biz/artifact"
)

// maxMemoryCaptionImageBytes caps artifact reads during async multimodal memory
// captioning so oversized uploads cannot exhaust memory worker RAM.
const maxMemoryCaptionImageBytes int64 = 8 << 20

// ArtifactByteLoader is the narrow consumer-side port satisfied by
// *artifactbiz.Usecase (version <= 0 loads the latest version).
type ArtifactByteLoader interface {
	Load(ctx context.Context, id string, version int) (artifactbiz.Artifact, []byte, error)
}

// VisionMarkdownExtractor is the narrow consumer-side port satisfied by
// *knowledge.VisionExtractor.
type VisionMarkdownExtractor interface {
	Supports(ext, mimeType string) bool
	Extract(ctx context.Context, raw []byte, source, mimeType string) (string, error)
}

// AudioByteTranscriber is the narrow port satisfied by *knowledge.HTTPAudioTranscriber
// (adapted via a tiny closure or wrapper) to transcribe audio/* attachments.
type AudioByteTranscriber interface {
	TranscribeAudio(ctx context.Context, raw []byte, mime, language string) (model string, text string, err error)
}

// ArtifactMediaCaptioner adapts the platform artifact store, VisionExtractor,
// and optional offline AudioByteTranscriber to biz.MediaCaptioner so production
// AutoMemoryWorker can caption images/docs/audio with persistent SHA-256 caching.
type ArtifactMediaCaptioner struct {
	artifacts ArtifactByteLoader
	vision    VisionMarkdownExtractor
	audio     AudioByteTranscriber
}

var _ biz.MediaCaptioner = (*ArtifactMediaCaptioner)(nil)

// NewArtifactMediaCaptioner constructs a captioner; returns nil if either
// dependency is missing (MultimodalMemoryBridge then falls back cleanly to
// precomputed captions).
func NewArtifactMediaCaptioner(artifacts ArtifactByteLoader, vision VisionMarkdownExtractor) *ArtifactMediaCaptioner {
	if artifacts == nil || vision == nil {
		return nil
	}
	return &ArtifactMediaCaptioner{artifacts: artifacts, vision: vision}
}

// SetAudioTranscriber attaches an optional offline ASR transcriber for audio/* attachments.
func (c *ArtifactMediaCaptioner) SetAudioTranscriber(tr AudioByteTranscriber) {
	if c == nil {
		return
	}
	c.audio = tr
}

// HashAttachment computes the SHA-256 digest of the backing artifact bytes so
// MultimodalMemoryBridge activates its 3-tier deduplication cache even when
// ChatMessage.OptionsJSON did not store sha256.
func (c *ArtifactMediaCaptioner) HashAttachment(ctx context.Context, att biz.ConsolidateAttachment) string {
	if c == nil || c.artifacts == nil {
		return ""
	}
	aid := strings.TrimSpace(att.ArtifactID)
	if aid == "" {
		return ""
	}
	_, raw, err := c.artifacts.Load(ctx, aid, 0)
	if err != nil || len(raw) == 0 || int64(len(raw)) > maxMemoryCaptionImageBytes {
		return ""
	}
	return ComputeAttachmentSHA256(raw)
}

// CaptionAttachment loads the artifact bytes under a hard size cap and invokes
// VisionExtractor (or AudioByteTranscriber for audio/*) to produce structured text.
func (c *ArtifactMediaCaptioner) CaptionAttachment(ctx context.Context, att biz.ConsolidateAttachment) (biz.MediaCaptionResult, error) {
	if c == nil || c.artifacts == nil || (c.vision == nil && c.audio == nil) {
		return biz.MediaCaptionResult{}, fmt.Errorf("artifact media captioner not configured")
	}
	aid := strings.TrimSpace(att.ArtifactID)
	if aid == "" {
		return biz.MediaCaptionResult{}, fmt.Errorf("artifact id required for captioning")
	}
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(att.Name)))
	mime := strings.ToLower(strings.TrimSpace(att.MimeType))
	// Pre-reject known unsupported MIME types before reading bytes from storage.
	if mime != "" {
		isAudio := strings.HasPrefix(mime, "audio/")
		if !isAudio && (c.vision == nil || !c.vision.Supports(ext, mime)) {
			return biz.MediaCaptionResult{}, fmt.Errorf("unsupported modality for vision captioning: %s", mime)
		}
		if isAudio && c.audio == nil {
			return biz.MediaCaptionResult{}, fmt.Errorf("audio transcriber not configured for %s", mime)
		}
	}
	meta, raw, err := c.artifacts.Load(ctx, aid, 0)
	if err != nil {
		return biz.MediaCaptionResult{}, fmt.Errorf("load artifact %s: %w", aid, err)
	}
	if len(raw) == 0 {
		return biz.MediaCaptionResult{}, fmt.Errorf("artifact %s is empty", aid)
	}
	if int64(len(raw)) > maxMemoryCaptionImageBytes {
		return biz.MediaCaptionResult{}, fmt.Errorf("artifact %s exceeds %d byte caption cap (%d bytes)", aid, maxMemoryCaptionImageBytes, len(raw))
	}
	sourceName := strings.TrimSpace(att.Name)
	if sourceName == "" {
		sourceName = strings.TrimSpace(meta.Name)
		if ext == "" {
			ext = strings.ToLower(filepath.Ext(sourceName))
		}
	}
	if mime == "" {
		mime = strings.ToLower(strings.TrimSpace(meta.MimeType))
	}
	isAudio := strings.HasPrefix(mime, "audio/")
	if isAudio {
		if c.audio == nil {
			return biz.MediaCaptionResult{}, fmt.Errorf("audio transcriber not configured for %s", mime)
		}
		mod, txt, aerr := c.audio.TranscribeAudio(ctx, raw, mime, "")
		if aerr != nil {
			return biz.MediaCaptionResult{}, aerr
		}
		if strings.TrimSpace(mod) == "" {
			mod = "whisper_asr"
		}
		return biz.MediaCaptionResult{
			Caption: strings.TrimSpace(txt),
			Model:   mod,
			Version: 1,
		}, nil
	}
	if c.vision == nil || !c.vision.Supports(ext, mime) {
		return biz.MediaCaptionResult{}, fmt.Errorf("unsupported modality for vision captioning: %s", mime)
	}
	md, err := c.vision.Extract(ctx, raw, sourceName, mime)
	if err != nil {
		return biz.MediaCaptionResult{}, err
	}
	return biz.MediaCaptionResult{
		Caption: strings.TrimSpace(md),
		Model:   "vision_extractor",
		Version: 1,
	}, nil
}

// ComputeAttachmentSHA256 returns the lowercase hex SHA-256 of raw media bytes
// for content-addressed deduplication in memory_media_caption_cache.
func ComputeAttachmentSHA256(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
