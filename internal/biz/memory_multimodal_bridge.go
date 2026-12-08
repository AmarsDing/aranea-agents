package biz

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// MediaCaptionResult holds the normalized textual representation extracted
// from an image, document, or audio/video attachment.
type MediaCaptionResult struct {
	Caption string
	OCRText string
	Model   string
	Version int
}

// MediaCaptioner abstracts VLM / OCR / ASR extraction so production memory can
// reuse VisionExtractor, document_extract, or an external VLM without coupling
// biz to any specific provider SDK.
type MediaCaptioner interface {
	CaptionAttachment(ctx context.Context, att ConsolidateAttachment) (MediaCaptionResult, error)
}

// MediaCaptionCache is an optional durable cache keyed by content SHA-256 so
// identical attachments are never captioned twice across restarts.
type MediaCaptionCache interface {
	GetMediaCaption(ctx context.Context, sha256Hex string) (MediaCaptionResult, bool, error)
	PutMediaCaption(ctx context.Context, sha256Hex string, res MediaCaptionResult) error
}

// MultimodalIngestInput is the normalized multimodal turn batch fed into
// MultimodalMemoryBridge.
type MultimodalIngestInput struct {
	Messages        []ConsolidateMessage
	ScopeType       string
	ScopeID         string
	UserID          string
	AgentID         string
	SourceSessionID string
	SourceEpisodeID string
}

// MultimodalMemoryHit represents one recalled multimodal memory fact.
type MultimodalMemoryHit struct {
	ID              string
	FactKind        string
	Statement       string
	DetailsMarkdown string
	MetadataJSON    string
	Score           float64
}

// MultimodalExactMatcher finds stored multimodal memories whose attachment has
// exactly the given content hash (lower-case SHA-256 hex). When a user sends
// an image they sent before, the identical bytes are a stronger signal than
// any embedding similarity.
// Stability:evolving
type MultimodalExactMatcher interface {
	FindFactsByMediaSHA(ctx context.Context, userID, sha256Hex string, limit int) ([]MultimodalMemoryHit, error)
}

// MultimodalMemoryCue is the dual-track prompt injection output: text cue is
// always populated for every model, while ArtifactIDs is populated only when
// the target model supports vision input (original-image-first, caption-fallback).
type MultimodalMemoryCue struct {
	TextCue     string
	ArtifactIDs []string
}

const (
	defaultMultimodalMemCacheCap = 1024
	defaultCaptionConcurrency    = 3
)

// MultimodalMemoryBridge bridges chat attachments into unified FactWriteCandidates
// with SHA-256 deduplication, bounded concurrency/timeout, bounded LRU cache,
// conversational context anchoring, and dual-track recall formatting.
type MultimodalMemoryBridge struct {
	captioner   MediaCaptioner
	cache       MediaCaptionCache
	timeout     time.Duration
	maxMemCache int
	concurrency int

	mu       sync.Mutex
	memCache map[string]MediaCaptionResult
	memOrder []string
	inflight map[string]*captionCall
}

type captionCall struct {
	done chan struct{}
	res  MediaCaptionResult
	err  error
}

// NewMultimodalMemoryBridge builds a bridge; captioner and cache may be nil
// (falls back to pre-populated ConsolidateAttachment.Caption when absent).
func NewMultimodalMemoryBridge(captioner MediaCaptioner, cache MediaCaptionCache) *MultimodalMemoryBridge {
	return &MultimodalMemoryBridge{
		captioner:   captioner,
		cache:       cache,
		timeout:     20 * time.Second,
		maxMemCache: defaultMultimodalMemCacheCap,
		concurrency: defaultCaptionConcurrency,
		memCache:    make(map[string]MediaCaptionResult),
		inflight:    make(map[string]*captionCall),
	}
}

// BuildWriteCandidates emits one independent FactWriteCandidate per supported
// multimodal attachment, anchoring each visual observation with the surrounding
// user turn context so images retain conversational meaning ("my new floorplan").
// Multiple attachments are captioned concurrently under a bounded worker pool.
func (b *MultimodalMemoryBridge) BuildWriteCandidates(ctx context.Context, in MultimodalIngestInput) []FactWriteCandidate {
	if b == nil || len(in.Messages) == 0 {
		return nil
	}
	scopeType := strings.TrimSpace(in.ScopeType)
	scopeID := strings.TrimSpace(in.ScopeID)
	if scopeType == "" {
		scopeType = "user"
		scopeID = strings.TrimSpace(in.UserID)
	}
	type attTask struct {
		msg       ConsolidateMessage
		att       ConsolidateAttachment
		idx       int
		mediaType string
		modality  MemoryModality
		factKind  string
	}
	var tasks []attTask
	for _, msg := range in.Messages {
		if len(msg.Attachments) == 0 {
			continue
		}
		for idx, att := range msg.Attachments {
			mediaType, modality, factKind, ok := classifyAttachmentModality(att.MimeType)
			if !ok {
				continue
			}
			tasks = append(tasks, attTask{
				msg:       msg,
				att:       att,
				idx:       idx,
				mediaType: mediaType,
				modality:  modality,
				factKind:  factKind,
			})
		}
	}
	if len(tasks) == 0 {
		return nil
	}

	results := make([]MediaCaptionResult, len(tasks))
	hashes := make([]string, len(tasks))
	conc := b.concurrency
	if conc <= 0 {
		conc = defaultCaptionConcurrency
	}
	if len(tasks) == 1 || conc == 1 {
		for i, t := range tasks {
			results[i], hashes[i] = b.resolveCaption(ctx, t.att)
		}
	} else {
		sem := make(chan struct{}, conc)
		var wg sync.WaitGroup
		for i, t := range tasks {
			wg.Add(1)
			go func(pos int, att ConsolidateAttachment) {
				defer wg.Done()
				select {
				case sem <- struct{}{}:
					defer func() { <-sem }()
				case <-ctx.Done():
					return
				}
				results[pos], hashes[pos] = b.resolveCaption(ctx, att)
			}(i, t.att)
		}
		wg.Wait()
	}

	out := make([]FactWriteCandidate, 0, len(tasks))
	for i, t := range tasks {
		capRes := results[i]
		textBody := composeMultimodalTextWithContext(t.msg.Content, t.att, capRes)
		if textBody == "" {
			continue
		}
		sha := strings.ToLower(strings.TrimSpace(t.att.SHA256))
		if sha == "" {
			sha = hashes[i]
		}
		meta := MediaAttachmentMeta{
			ArtifactID:     strings.TrimSpace(t.att.ArtifactID),
			Type:           t.mediaType,
			Mime:           strings.ToLower(strings.TrimSpace(t.att.MimeType)),
			SHA256:         sha,
			Bytes:          t.att.ByteSize,
			Index:          t.idx,
			CaptionModel:   strings.TrimSpace(capRes.Model),
			CaptionVersion: capRes.Version,
		}
		obs := ExtractAnalyticObservations(textBody, meta.ArtifactID, time.Now().UTC())
		metaJSON := MergeFactMetadataJSON("", FactMetadataEnvelope{
			SchemaVersion: 1,
			Modality:      t.modality,
			Domain:        MemoryDomainMultimodal,
			Media:         []MediaAttachmentMeta{meta},
			Observations:  obs,
		})
		tags, _ := json.Marshal([]string{"multimodal", t.mediaType})
		out = append(out, FactWriteCandidate{
			Statement:       truncateCodeRunes(textBody, 600),
			DetailsMarkdown: textBody,
			FactKind:        t.factKind,
			Modality:        t.modality,
			MetadataJSON:    metaJSON,
			Confidence:      0.85,
			Importance:      0.65,
			TagsJSON:        string(tags),
			ScopeType:       scopeType,
			ScopeID:         scopeID,
			UserID:          strings.TrimSpace(in.UserID),
			AgentID:         strings.TrimSpace(in.AgentID),
			SourceKind:      "multimodal_bridge",
			SourceEpisodeID: strings.TrimSpace(in.SourceEpisodeID),
			SourceSessionID: strings.TrimSpace(in.SourceSessionID),
			SourceMessageID: strings.TrimSpace(t.msg.MessageID),
		})
	}
	return out
}

// FormatMultimodalMemoryCue renders recalled multimodal memories into a bounded
// <multimodal_memory> block and, when supportsVision is true, selects up to
// maxImages high-confidence ArtifactIDs for native image re-injection.
func (b *MultimodalMemoryBridge) FormatMultimodalMemoryCue(hits []MultimodalMemoryHit, supportsVision bool, maxImages, maxRunes int) MultimodalMemoryCue {
	if len(hits) == 0 {
		return MultimodalMemoryCue{}
	}
	if maxRunes <= 0 {
		maxRunes = 2400
	}
	if maxImages <= 0 {
		maxImages = 2
	}
	const header = "<multimodal_memory>\n"
	const footer = "</multimodal_memory>"
	budget := maxRunes - utf8.RuneCountInString(header) - utf8.RuneCountInString(footer)
	if budget <= 0 {
		return MultimodalMemoryCue{}
	}

	var lines []string
	var artifacts []string
	seenArtifact := make(map[string]struct{})
	used := 0
	for _, h := range hits {
		text := strings.TrimSpace(h.Statement)
		if text == "" {
			text = strings.TrimSpace(h.DetailsMarkdown)
		}
		if text == "" {
			continue
		}
		env := ParseFactMetadataEnvelope(h.MetadataJSON)
		artTag := ""
		for _, m := range env.Media {
			aid := strings.TrimSpace(m.ArtifactID)
			if aid == "" {
				continue
			}
			if artTag == "" {
				artTag = " artifact=" + aid
			}
			if supportsVision && m.Type == "image" && len(artifacts) < maxImages {
				if _, dup := seenArtifact[aid]; !dup {
					seenArtifact[aid] = struct{}{}
					artifacts = append(artifacts, aid)
				}
			}
		}
		line := fmt.Sprintf("- [%s%s] %s\n", h.FactKind, artTag, text)
		n := utf8.RuneCountInString(line)
		if used+n > budget {
			break
		}
		lines = append(lines, line)
		used += n
	}
	if len(lines) == 0 {
		return MultimodalMemoryCue{}
	}
	return MultimodalMemoryCue{
		TextCue:     header + strings.Join(lines, "") + footer,
		ArtifactIDs: artifacts,
	}
}

func (b *MultimodalMemoryBridge) resolveCaption(ctx context.Context, att ConsolidateAttachment) (MediaCaptionResult, string) {
	key := strings.ToLower(strings.TrimSpace(att.SHA256))
	if pre := strings.TrimSpace(att.Caption); pre != "" {
		return MediaCaptionResult{Caption: pre, Model: "precomputed", Version: 1}, key
	}
	if b.captioner == nil {
		return MediaCaptionResult{}, key
	}
	if key == "" {
		// Compute content hash on demand when upstream options_json omitted sha256
		// so the 3-tier cache (memCache / singleflight / PG) is never bypassed.
		if hasher, ok := b.captioner.(interface {
			HashAttachment(ctx context.Context, att ConsolidateAttachment) string
		}); ok {
			key = strings.ToLower(strings.TrimSpace(hasher.HashAttachment(ctx, att)))
		}
	}
	if key != "" {
		b.mu.Lock()
		if cached, ok := b.memCache[key]; ok {
			b.mu.Unlock()
			return cached, key
		}
		if call, ok := b.inflight[key]; ok {
			b.mu.Unlock()
			select {
			case <-call.done:
				return call.res, key
			case <-ctx.Done():
				return MediaCaptionResult{}, key
			}
		}
		call := &captionCall{done: make(chan struct{})}
		b.inflight[key] = call
		b.mu.Unlock()

		defer func() {
			b.mu.Lock()
			delete(b.inflight, key)
			if call.err == nil && strings.TrimSpace(call.res.Caption+call.res.OCRText) != "" {
				b.putMemCacheLocked(key, call.res)
			}
			close(call.done)
			b.mu.Unlock()
		}()

		if b.cache != nil {
			if cached, ok, err := b.cache.GetMediaCaption(ctx, key); err == nil && ok {
				call.res = cached
				return cached, key
			}
		}
		cctx, cancel := context.WithTimeout(ctx, b.timeout)
		res, err := b.captioner.CaptionAttachment(cctx, att)
		cancel()
		call.res, call.err = res, err
		if err != nil {
			return MediaCaptionResult{}, key
		}
		if b.cache != nil && strings.TrimSpace(res.Caption+res.OCRText) != "" {
			_ = b.cache.PutMediaCaption(ctx, key, res)
		}
		return res, key
	}

	cctx, cancel := context.WithTimeout(ctx, b.timeout)
	defer cancel()
	res, err := b.captioner.CaptionAttachment(cctx, att)
	if err != nil {
		return MediaCaptionResult{}, ""
	}
	return res, ""
}

func classifyAttachmentModality(mime string) (mediaType string, modality MemoryModality, factKind string, ok bool) {
	m := strings.ToLower(strings.TrimSpace(mime))
	switch {
	case strings.HasPrefix(m, "image/"):
		return "image", MemoryModalityImage, FactKindVisualObs, true
	case strings.HasPrefix(m, "audio/"):
		return "audio", MemoryModalityAudio, FactKindMediaTranscript, true
	case strings.HasPrefix(m, "video/"):
		return "video", MemoryModalityVideo, FactKindMediaTranscript, true
	case m == "application/pdf" || strings.HasPrefix(m, "application/vnd.openxmlformats"):
		return "document", MemoryModalityDocument, FactKindMediaTranscript, true
	default:
		return "", "", "", false
	}
}

func (b *MultimodalMemoryBridge) putMemCacheLocked(key string, res MediaCaptionResult) {
	if _, exists := b.memCache[key]; !exists {
		capLimit := b.maxMemCache
		if capLimit <= 0 {
			capLimit = defaultMultimodalMemCacheCap
		}
		if len(b.memOrder) >= capLimit {
			evict := b.memOrder[0]
			b.memOrder = b.memOrder[1:]
			delete(b.memCache, evict)
		}
		b.memOrder = append(b.memOrder, key)
	}
	b.memCache[key] = res
}

func composeMultimodalTextWithContext(turnText string, att ConsolidateAttachment, res MediaCaptionResult) string {
	base := composeMultimodalText(att, res)
	if base == "" {
		return ""
	}
	ctxHint := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(turnText, "\n", " "), "\r", " "))
	if ctxHint == "" {
		return base
	}
	ctxHint = truncateCodeRunes(ctxHint, 120)
	if strings.Contains(strings.ToLower(base), strings.ToLower(ctxHint)) {
		return base
	}
	return fmt.Sprintf("[Context: %s] %s", ctxHint, base)
}

func composeMultimodalText(att ConsolidateAttachment, res MediaCaptionResult) string {
	capText := strings.TrimSpace(res.Caption)
	ocrText := strings.TrimSpace(res.OCRText)
	if capText == "" && ocrText == "" {
		return ""
	}
	var b strings.Builder
	name := strings.TrimSpace(att.Name)
	if name != "" {
		fmt.Fprintf(&b, "[%s] ", truncateCodeRunes(name, 80))
	}
	if capText != "" {
		b.WriteString(capText)
	}
	if ocrText != "" {
		if capText != "" {
			b.WriteString(" | OCR: ")
		}
		b.WriteString(ocrText)
	}
	return strings.TrimSpace(b.String())
}

// GUIMemoryProcedure captures a verified desktop/browser UI action trajectory
// (OmniMem / GUI Memory, V2 Wave C) so future computer-use runs recall working
// UI navigation steps anchored to screenshot artifacts.
type GUIMemoryProcedure struct {
	AppName              string
	WindowTitle          string
	Goal                 string
	Steps                []string
	Verified             bool
	ScreenshotArtifactID string
	ScreenshotMime       string
	UserID               string
	AgentID              string
	SourceSessionID      string
}

// BuildGUIMemoryCandidate converts a verified desktop GUI trajectory into a
// unified FactWriteCandidate with visual_observation kind and verified_exec trust.
func BuildGUIMemoryCandidate(proc GUIMemoryProcedure) (FactWriteCandidate, bool) {
	goal := strings.TrimSpace(proc.Goal)
	appName := strings.TrimSpace(proc.AppName)
	if goal == "" || len(proc.Steps) == 0 {
		return FactWriteCandidate{}, false
	}
	cleanSteps := make([]string, 0, len(proc.Steps))
	for _, s := range proc.Steps {
		if trimmed := strings.TrimSpace(s); trimmed != "" {
			cleanSteps = append(cleanSteps, trimmed)
		}
	}
	if len(cleanSteps) == 0 {
		return FactWriteCandidate{}, false
	}
	header := goal
	if appName != "" {
		header = fmt.Sprintf("[%s] %s", appName, goal)
	}
	stmt := fmt.Sprintf("GUI procedure %s: %s", header, strings.Join(cleanSteps, " -> "))
	var details strings.Builder
	fmt.Fprintf(&details, "## GUI Procedure: %s\n", header)
	if wt := strings.TrimSpace(proc.WindowTitle); wt != "" {
		fmt.Fprintf(&details, "- Window: %s\n", wt)
	}
	fmt.Fprintf(&details, "- Verified: %t\n\n### Steps\n", proc.Verified)
	for i, s := range cleanSteps {
		fmt.Fprintf(&details, "%d. %s\n", i+1, s)
	}

	env := FactMetadataEnvelope{
		SchemaVersion: 1,
		Modality:      MemoryModalityImage,
		Domain:        MemoryDomainMultimodal,
		TrustTier:     TrustTierAgentInferred,
		OriginChannel: "computer_use",
	}
	if proc.Verified {
		env.TrustTier = TrustTierVerifiedExec
	}
	if aid := strings.TrimSpace(proc.ScreenshotArtifactID); aid != "" {
		mime := strings.ToLower(strings.TrimSpace(proc.ScreenshotMime))
		if mime == "" {
			mime = "image/png"
		}
		env.Media = []MediaAttachmentMeta{{
			ArtifactID: aid,
			Type:       "image",
			Mime:       mime,
			Index:      0,
		}}
	}
	tags, _ := json.Marshal([]string{"multimodal", "gui_procedure", strings.ToLower(appName)})
	conf := 0.78
	if proc.Verified {
		conf = 0.90
	}
	scopeType := "user"
	scopeID := strings.TrimSpace(proc.UserID)
	if scopeID == "" {
		scopeType = "agent"
		scopeID = strings.TrimSpace(proc.AgentID)
	}
	return FactWriteCandidate{
		Statement:       truncateCodeRunes(stmt, 600),
		DetailsMarkdown: details.String(),
		FactKind:        FactKindVisualObs,
		Modality:        MemoryModalityImage,
		MetadataJSON:    MergeFactMetadataJSON("", env),
		Confidence:      conf,
		Importance:      0.75,
		TagsJSON:        string(tags),
		ScopeType:       scopeType,
		ScopeID:         scopeID,
		UserID:          strings.TrimSpace(proc.UserID),
		AgentID:         strings.TrimSpace(proc.AgentID),
		SourceKind:      "computer_use",
		SourceSessionID: strings.TrimSpace(proc.SourceSessionID),
		TrustTier:       env.TrustTier,
		OriginChannel:   "computer_use",
	}, true
}
