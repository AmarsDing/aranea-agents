package agent

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/decide"

	trpcmodel "trpc.group/trpc-go/trpc-agent-go/model"
)

// prodRouteModeFromQuery maps a production chat user message onto the 7-option
// JEV route_mode vocabulary (matching internal/decide/decide.go) using the
// existing live chitchat gate plus lexical query analysis from biz.AnalyzeEvalQuery.
func prodRouteModeFromQuery(userMsg string, chitchat bool) (key string, scores map[string]float64, lexicalModes []string) {
	if chitchat {
		return "no_recall", map[string]float64{"no_recall": 1.0}, []string{"chitchat_skip"}
	}
	qa := biz.AnalyzeEvalQuery(userMsg, time.Now().UTC())
	scores = map[string]float64{}
	if qa.Chronological {
		lexicalModes = append(lexicalModes, "chronological")
		scores["chronological"] = 0.8
	}
	if qa.Aggregate {
		lexicalModes = append(lexicalModes, "aggregate")
		scores["aggregate"] = 0.8
	}
	if qa.Enumerative {
		lexicalModes = append(lexicalModes, "enumerative")
		scores["enumerative"] = 0.8
	}
	if qa.Relational {
		lexicalModes = append(lexicalModes, "relational")
		scores["relational"] = 0.8
	}
	if qa.Trend {
		lexicalModes = append(lexicalModes, "trend")
		scores["trend"] = 0.8
	}
	if qa.Code {
		lexicalModes = append(lexicalModes, "code")
	}
	if qa.Visual {
		lexicalModes = append(lexicalModes, "visual")
	}
	switch {
	case qa.Chronological:
		return "chronological", scores, lexicalModes
	case qa.Aggregate:
		return "aggregate", scores, lexicalModes
	case qa.Enumerative:
		return "enumerative", scores, lexicalModes
	case qa.Relational:
		return "relational", scores, lexicalModes
	case qa.Trend:
		return "trend", scores, lexicalModes
	default:
		scores["direct_lookup"] = 0.7
		return "direct_lookup", scores, lexicalModes
	}
}

// emitProdMemoryRouteShadow records one production chat route_mode shadow event
// into M80 memory_shadow when ARANEA_MEM_SHADOW=on. This closes the production
// vs cmd/memoryeval shadow collection gap (2026-11-09 audit) without affecting
// live recall or blocking the turn (Recorder is bounded-async when ARANEA_JEV_URL
// is configured). It returns the correlation id, or "" when nothing was emitted.
//
// State carries only the model input (user_message). The incumbent's own
// intermediate results (lexical modes, chit-chat gate) ride in the audit-only
// Live field: in State they would show the model the rule's answer and teach
// any model trained on these rows to copy the rule.
func emitProdMemoryRouteShadow(
	ctx context.Context,
	rec *decide.Recorder,
	rt biz.MemoryRuntimeContext,
	sessionID, userMsg string,
	chitchat bool,
) string {
	if rec == nil || !rec.Enabled() || os.Getenv("ARANEA_MEM_SHADOW") != "on" {
		return ""
	}
	msg := strings.TrimSpace(userMsg)
	if msg == "" {
		return ""
	}
	key, scores, modes := prodRouteModeFromQuery(msg, chitchat)
	sb := decide.NewStateBuilder(decide.DefaultStateMaxTokens)
	state := sb.BuildSlotState(map[string]any{"user_message": msg}, []string{"user_message"})

	corrID := routeModeCorrID(sessionID, msg)
	rec.Emit(ctx, decide.ShadowEvent{
		CorrelationID: corrID,
		QuestionID:    "route_mode",
		State:         state,
		Incumbent: decide.Incumbent{
			Key:     key,
			Scores:  scores,
			Method:  "prod_lexical",
			Matched: key != "direct_lookup",
		},
		Live: map[string]any{
			"lexical_modes": modes,
			"chitchat_gate": chitchat,
		},
		SessionID:   sessionID,
		UserID:      rt.UserID,
		WorkspaceID: rt.Workspace,
	})
	return corrID
}

func routeModeCorrID(sessionID, msg string) string {
	sum := sha1.Sum([]byte("prod_route_mode|" + sessionID + "|" + msg))
	return "rm-" + hex.EncodeToString(sum[:12])
}

// ExtractMultimodalMemoryCue extracts any recalled multimodal memories
// (visual_observation / media_transcript) from raw L3 fact hits and formats
// them into a dual-track MultimodalMemoryCue (text cue + vision ArtifactIDs).
func ExtractMultimodalMemoryCue(hits []biz.MultimodalMemoryHit, supportsVision bool, maxImages, maxRunes int) biz.MultimodalMemoryCue {
	if len(hits) == 0 {
		return biz.MultimodalMemoryCue{}
	}
	bridge := biz.NewMultimodalMemoryBridge(nil, nil)
	return bridge.FormatMultimodalMemoryCue(hits, supportsVision, maxImages, maxRunes)
}

const (
	maxRecalledMemoryImageBytes      = 2 << 20 // 2 MiB per recalled image
	maxRecalledMemoryImageTotalBytes = 4 << 20 // 4 MiB total per turn
	maxRecalledMemoryImages          = 2
)

// modelSupportsVision conservatively identifies multimodal-capable model
// families so text-only endpoints (e.g. deepseek-chat/reasoner, qwen-coder)
// receive caption-only cues instead of rejected image ContentParts.
func modelSupportsVision(provider, model string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	p := strings.ToLower(strings.TrimSpace(provider))
	if m == "" {
		return false
	}
	// Known text-only families.
	for _, textOnly := range []string{"deepseek-chat", "deepseek-reasoner", "deepseek-r1", "deepseek-v3", "qwen-coder", "codestral", "o1-mini", "text-embedding"} {
		if strings.Contains(m, textOnly) {
			return false
		}
	}
	// Known multimodal families.
	for _, visionFamily := range []string{"gpt-4o", "gpt-4.1", "gpt-5", "o3", "o4", "claude-3", "claude-4", "claude-sonnet", "claude-opus", "claude-haiku", "gemini", "qwen-vl", "qwen2-vl", "qwen2.5-vl", "qwen3-vl", "qvq", "glm-4v", "glm-4.5v", "pixtral", "llava", "internvl", "minicpm-v", "vision"} {
		if strings.Contains(m, visionFamily) {
			return true
		}
	}
	_ = p
	return false
}

// lastUserImageAttachment extracts the first inline image from the latest
// user turn so CrossModalRecallUsecase can execute image-to-image search.
func lastUserImageAttachment(messages []trpcmodel.Message) ([]byte, string) {
	for i := len(messages) - 1; i >= 0; i-- {
		m := messages[i]
		if m.Role != trpcmodel.RoleUser || isDynamicCueMessage(m) {
			continue
		}
		for _, part := range m.ContentParts {
			if part.Type == trpcmodel.ContentTypeImage && part.Image != nil && len(part.Image.Data) > 0 {
				mime := strings.TrimSpace(part.Image.Format)
				if mime != "" && !strings.HasPrefix(mime, "image/") {
					mime = "image/" + mime
				}
				return part.Image.Data, mime
			}
		}
		// Only inspect the latest user turn.
		return nil, ""
	}
	return nil, ""
}

// multimodalArtifactLabels builds the per-image label shown right before each
// re-injected original image: a short identity, when it was recorded, and the
// start of what it showed. Hits come from the turn's composite recall; images
// found only through cross-modal search get the identity alone.
func multimodalArtifactLabels(artifactIDs []string, hits []biz.CompositeRecallHit, now time.Time) map[string]string {
	if len(artifactIDs) == 0 {
		return nil
	}
	type info struct{ recorded, gist string }
	known := map[string]info{}
	for _, h := range hits {
		env := biz.ParseFactMetadataEnvelope(h.MetadataJSON)
		for _, m := range env.Media {
			aid := strings.TrimSpace(m.ArtifactID)
			if aid == "" {
				continue
			}
			if _, ok := known[aid]; ok {
				continue
			}
			gist := []rune(strings.Join(strings.Fields(h.Line), " "))
			if len(gist) > 60 {
				gist = append(gist[:60], '…')
			}
			known[aid] = info{recorded: biz.FormatRecordedAt(h.ValidFrom, now, biz.MemoryLocation()), gist: string(gist)}
		}
	}
	out := make(map[string]string, len(artifactIDs))
	for i, aid := range artifactIDs {
		short := aid
		if len(short) > 8 {
			short = short[:8]
		}
		label := fmt.Sprintf("[记忆图片 %d · #%s", i+1, short)
		if in, ok := known[aid]; ok {
			if in.recorded != "" {
				label += " · " + in.recorded
			}
			label += "]"
			if in.gist != "" {
				label += " " + in.gist
			}
		} else {
			label += "]"
		}
		out[aid] = label
	}
	return out
}

// attachMultimodalMemoryImages loads recalled visual artifact bytes under strict
// byte/count budgets and attaches them as low-detail image ContentParts on the
// trailing memory dynamic cue message (original-image-first, caption-fallback).
// Each image is preceded by its label (multimodalArtifactLabels) so several
// remembered images stay distinguishable and placed in time.
func attachMultimodalMemoryImages(
	ctx context.Context,
	messages []trpcmodel.Message,
	artifactIDs []string,
	loader func(ctx context.Context, artifactID string, version int) (mimeType string, data []byte, err error),
	labels map[string]string,
) {
	if len(messages) == 0 || len(artifactIDs) == 0 || loader == nil {
		return
	}
	targetIdx := -1
	for i := len(messages) - 1; i >= 0; i-- {
		if isDynamicCueMessage(messages[i]) && strings.HasPrefix(messages[i].Content, memoryInjectMarker) {
			targetIdx = i
			break
		}
	}
	if targetIdx < 0 {
		return
	}
	var imgParts []trpcmodel.ContentPart
	totalBytes := 0
	images := 0
	for _, aid := range artifactIDs {
		if images >= maxRecalledMemoryImages {
			break
		}
		aid = strings.TrimSpace(aid)
		if aid == "" {
			continue
		}
		mime, data, err := loader(ctx, aid, 0)
		if err != nil || len(data) == 0 || len(data) > maxRecalledMemoryImageBytes {
			continue
		}
		if totalBytes+len(data) > maxRecalledMemoryImageTotalBytes {
			continue
		}
		mime = strings.ToLower(strings.TrimSpace(mime))
		if !strings.HasPrefix(mime, "image/") {
			continue
		}
		format := strings.TrimPrefix(mime, "image/")
		if label := strings.TrimSpace(labels[aid]); label != "" {
			labelText := label
			imgParts = append(imgParts, trpcmodel.ContentPart{Type: trpcmodel.ContentTypeText, Text: &labelText})
		}
		imgParts = append(imgParts, trpcmodel.ContentPart{
			Type: trpcmodel.ContentTypeImage,
			Image: &trpcmodel.Image{
				Data:   data,
				Format: format,
				Detail: "low",
			},
		})
		totalBytes += len(data)
		images++
	}
	if images == 0 {
		return
	}
	text := messages[targetIdx].Content
	parts := make([]trpcmodel.ContentPart, 0, len(imgParts)+1)
	parts = append(parts, trpcmodel.ContentPart{Type: trpcmodel.ContentTypeText, Text: &text})
	parts = append(parts, imgParts...)
	messages[targetIdx].Content = ""
	messages[targetIdx].ContentParts = parts
}

// formatMemoryScenePointerIndex renders a compact table of contents of active
// MemScenes (Claude Code MEMORY.md pointer-index pattern) so the agent knows
// which thematic memory clusters exist and can drill down via memory_scene_read.
func formatMemoryScenePointerIndex(ctx context.Context, store biz.MemorySceneStore, scopeType, scopeID string, limit int) string {
	if store == nil || strings.TrimSpace(scopeID) == "" {
		return ""
	}
	scenes, err := store.ListScenes(ctx, scopeType, scopeID, limit)
	if err != nil || len(scenes) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("<memory_index>\n")
	count := 0
	for _, sc := range scenes {
		active := 0
		for _, bl := range sc.SummaryBullets {
			if !bl.Superseded {
				active++
			}
		}
		if active == 0 {
			continue
		}
		b.WriteString("- topic=\"")
		b.WriteString(strings.ReplaceAll(sc.Topic, "\"", "'"))
		b.WriteString("\" domain=")
		b.WriteString(string(sc.Domain))
		b.WriteString(" items=")
		b.WriteString(strconvItoa(active))
		b.WriteString("\n")
		count++
	}
	if count == 0 {
		return ""
	}
	b.WriteString("</memory_index>")
	return b.String()
}

func strconvItoa(v int) string {
	if v == 0 {
		return "0"
	}
	var digits [20]byte
	i := len(digits)
	for v > 0 {
		i--
		digits[i] = byte('0' + v%10)
		v /= 10
	}
	return string(digits[i:])
}
