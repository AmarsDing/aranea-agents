package data

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"sort"
	"strings"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/data/ent"
	"aranea-agents/internal/data/ent/flowlogevent"
	"aranea-agents/internal/tools/preview"
	"aranea-agents/pkg/apierror"
)

const (
	siFlowScanLimit          = 500
	siFlowMaxSampleTraces    = 3
	siFlowMaxPrecedingSteps  = 5
	siFlowMaxMessageBytes    = 512
	siFlowMaxPayloadBytes    = 768
	siFlowMaxStackBytes      = 1024
)

var siFlowRepoFramePattern = regexp.MustCompile(`(?i)((?:internal|cmd|pkg|web|api|configs)/[A-Za-z0-9_./\\-]+\.(?:go|ts|tsx|vue|js|yaml|yml)(?::\d+)?)`)

var _ biz.FlowErrorClusterReader = (*SelfImprovementSignalRepo)(nil)

// ListFlowErrorClusters implements biz.FlowErrorClusterReader: scans recent
// error/fatal flow_log_events, groups them by deterministic fault fingerprint,
// and packs up to 3 redacted trace samples (with preceding steps) per cluster.
func (r *SelfImprovementSignalRepo) ListFlowErrorClusters(ctx context.Context, since time.Time, minCount int) ([]biz.SIEvidenceBundle, error) {
	if r == nil || r.data == nil {
		return nil, apierror.Internal("SELF_IMPROVE", "database not configured")
	}
	if minCount <= 0 {
		minCount = 1
	}
	rows, err := r.data.RW().Read(ctx).FlowLogEvent.Query().
		Where(
			flowlogevent.CreatedAtGTE(since.UTC()),
			flowlogevent.Or(
				flowlogevent.FlowPhaseEQ("error"),
				flowlogevent.SeverityIn("error", "fatal"),
			),
		).
		Order(ent.Desc(flowlogevent.FieldCreatedAt)).
		Limit(siFlowScanLimit).
		All(ctx)
	if err != nil {
		return nil, entErrToBizErr(err, "SELF_IMPROVE")
	}
	if len(rows) == 0 {
		return nil, nil
	}

	type group struct {
		fp       string
		domain   string
		stepID   string
		topFrame string
		agents   map[string]struct{}
		rows     []*ent.FlowLogEvent
	}
	groups := map[string]*group{}
	for _, row := range rows {
		topFrame := siExtractTopFrame(row.Message, row.PayloadJSON)
		fp := siFlowFingerprint(row.Domain, row.StepID, topFrame)
		g := groups[fp]
		if g == nil {
			g = &group{
				fp:       fp,
				domain:   strings.TrimSpace(row.Domain),
				stepID:   strings.TrimSpace(row.StepID),
				topFrame: topFrame,
				agents:   map[string]struct{}{},
			}
			groups[fp] = g
		}
		g.rows = append(g.rows, row)
		if ak := strings.TrimSpace(row.AgentKey); ak != "" {
			g.agents[ak] = struct{}{}
		}
	}

	windowLabel := time.Since(since).Round(time.Hour).String()
	var bundles []biz.SIEvidenceBundle
	for _, g := range groups {
		if len(g.rows) < minCount {
			continue
		}
		agents := make([]string, 0, len(g.agents))
		for ak := range g.agents {
			agents = append(agents, ak)
		}
		sort.Strings(agents)

		samples := r.buildTraceSamples(ctx, g.rows, siFlowMaxSampleTraces)
		bundles = append(bundles, biz.SIEvidenceBundle{
			Fingerprint:    g.fp,
			Source:         biz.TriggerSourceFlowError,
			Window:         windowLabel,
			Occurrences:    len(g.rows),
			Domain:         g.domain,
			StepID:         g.stepID,
			ErrorCode:      firstNonBlank(g.stepID, g.domain, "FLOW_ERROR"),
			TopFrame:       g.topFrame,
			AffectedAgents: agents,
			SampleTraces:   samples,
		})
	}
	return bundles, nil
}

// CountFingerprintSince counts how many error flow_log_events matching the given
// fault fingerprint occurred at or after `since` (used by Watchdog to verify
// whether a deployed fix actually eliminated the original fault).
func (r *SelfImprovementSignalRepo) CountFingerprintSince(ctx context.Context, fingerprint string, since time.Time) (int, error) {
	if r == nil || r.data == nil {
		return 0, apierror.Internal("SELF_IMPROVE", "database not configured")
	}
	fp := strings.TrimSpace(fingerprint)
	if fp == "" {
		return 0, nil
	}
	rows, err := r.data.RW().Read(ctx).FlowLogEvent.Query().
		Where(
			flowlogevent.CreatedAtGTE(since.UTC()),
			flowlogevent.Or(
				flowlogevent.FlowPhaseEQ("error"),
				flowlogevent.SeverityIn("error", "fatal"),
			),
		).
		Order(ent.Desc(flowlogevent.FieldCreatedAt)).
		Limit(siFlowScanLimit).
		All(ctx)
	if err != nil {
		return 0, entErrToBizErr(err, "SELF_IMPROVE")
	}
	count := 0
	for _, row := range rows {
		topFrame := siExtractTopFrame(row.Message, row.PayloadJSON)
		if siFlowFingerprint(row.Domain, row.StepID, topFrame) == fp {
			count++
		}
	}
	return count, nil
}

// BuildEvidenceBundleForTrace builds a redacted SIEvidenceBundle for a single
// operator-submitted trace_id (and optional step_id) for manual AI diagnosis.
func (r *SelfImprovementSignalRepo) BuildEvidenceBundleForTrace(ctx context.Context, traceID, stepID string) (*biz.SIEvidenceBundle, error) {
	if r == nil || r.data == nil {
		return nil, apierror.Internal("SELF_IMPROVE", "database not configured")
	}
	tid := strings.TrimSpace(traceID)
	if tid == "" {
		return nil, apierror.BadRequest("SELF_IMPROVE", "trace_id is required")
	}
	rows, err := r.data.RW().Read(ctx).FlowLogEvent.Query().
		Where(flowlogevent.TraceIDEQ(tid)).
		Order(ent.Asc(flowlogevent.FieldCreatedAt)).
		Limit(100).
		All(ctx)
	if err != nil {
		return nil, entErrToBizErr(err, "SELF_IMPROVE")
	}
	if len(rows) == 0 {
		return &biz.SIEvidenceBundle{
			Fingerprint: siFlowFingerprint("manual", stepID, tid),
			Source:      biz.TriggerSourceManualTrace,
			Occurrences: 1,
			StepID:      strings.TrimSpace(stepID),
			ErrorCode:   "MANUAL_TRACE",
			SampleTraces: []biz.SIEvidenceTraceSample{{
				TraceID:      tid,
				OccurredAt:   time.Now().UTC().Format(time.RFC3339),
				ErrorMessage: "手动提交的 Trace（未在 flow_log_events 中找到明细，请结合 step_id 或仓库源码排查）",
			}},
		}, nil
	}

	// Pick the target error row (prefer matching stepID, then error phase/severity, else last row).
	var target *ent.FlowLogEvent
	var targetIdx int
	for i, row := range rows {
		if stepID != "" && row.StepID == stepID {
			target = row
			targetIdx = i
			if row.FlowPhase == "error" || row.Severity == "error" || row.Severity == "fatal" {
				break
			}
		}
	}
	if target == nil {
		for i := len(rows) - 1; i >= 0; i-- {
			if rows[i].FlowPhase == "error" || rows[i].Severity == "error" || rows[i].Severity == "fatal" {
				target = rows[i]
				targetIdx = i
				break
			}
		}
	}
	if target == nil {
		targetIdx = len(rows) - 1
		target = rows[targetIdx]
	}

	start := targetIdx - siFlowMaxPrecedingSteps
	if start < 0 {
		start = 0
	}
	var preceding []biz.SIEvidenceStepExcerpt
	for i := start; i < targetIdx; i++ {
		p := rows[i]
		preceding = append(preceding, biz.SIEvidenceStepExcerpt{
			StepID:     p.StepID,
			Phase:      p.FlowPhase,
			Severity:   p.Severity,
			Message:    preview.RedactAndTruncate(p.Message, 200),
			OccurredAt: p.CreatedAt.UTC().Format(time.RFC3339),
		})
	}

	topFrame := siExtractTopFrame(target.Message, target.PayloadJSON)
	fp := siFlowFingerprint(target.Domain, target.StepID, topFrame)
	var agents []string
	if ak := strings.TrimSpace(target.AgentKey); ak != "" {
		agents = []string{ak}
	}
	return &biz.SIEvidenceBundle{
		Fingerprint:    fp,
		Source:         biz.TriggerSourceManualTrace,
		Occurrences:    1,
		Domain:         strings.TrimSpace(target.Domain),
		StepID:         strings.TrimSpace(target.StepID),
		ErrorCode:      firstNonBlank(target.StepID, target.Domain, "MANUAL_TRACE"),
		TopFrame:       topFrame,
		AffectedAgents: agents,
		SampleTraces: []biz.SIEvidenceTraceSample{{
			TraceID:          target.TraceID,
			SessionID:        target.SessionID,
			AgentKey:         target.AgentKey,
			OccurredAt:       target.CreatedAt.UTC().Format(time.RFC3339),
			PrecedingSteps:   preceding,
			ErrorMessage:     preview.RedactAndTruncate(firstNonBlank(target.Message, target.Title), siFlowMaxMessageBytes),
			SanitizedPayload: preview.RedactAndTruncate(target.PayloadJSON, siFlowMaxPayloadBytes),
			StackExcerpt:     siExtractStackExcerpt(target.Message, target.PayloadJSON),
		}},
	}, nil
}

func (r *SelfImprovementSignalRepo) buildTraceSamples(ctx context.Context, rows []*ent.FlowLogEvent, maxSamples int) []biz.SIEvidenceTraceSample {
	seenTrace := map[string]bool{}
	samples := make([]biz.SIEvidenceTraceSample, 0, maxSamples)
	for _, row := range rows {
		if len(samples) >= maxSamples {
			break
		}
		if row.TraceID != "" && seenTrace[row.TraceID] {
			continue
		}
		if row.TraceID != "" {
			seenTrace[row.TraceID] = true
		}
		var preceding []biz.SIEvidenceStepExcerpt
		if row.TraceID != "" {
			prevRows, err := r.data.RW().Read(ctx).FlowLogEvent.Query().
				Where(
					flowlogevent.TraceIDEQ(row.TraceID),
					flowlogevent.CreatedAtLT(row.CreatedAt),
				).
				Order(ent.Desc(flowlogevent.FieldCreatedAt)).
				Limit(siFlowMaxPrecedingSteps).
				All(ctx)
			if err == nil && len(prevRows) > 0 {
				for i := len(prevRows) - 1; i >= 0; i-- {
					p := prevRows[i]
					preceding = append(preceding, biz.SIEvidenceStepExcerpt{
						StepID:     p.StepID,
						Phase:      p.FlowPhase,
						Severity:   p.Severity,
						Message:    preview.RedactAndTruncate(p.Message, 200),
						OccurredAt: p.CreatedAt.UTC().Format(time.RFC3339),
					})
				}
			}
		}
		samples = append(samples, biz.SIEvidenceTraceSample{
			TraceID:          row.TraceID,
			SessionID:        row.SessionID,
			AgentKey:         row.AgentKey,
			OccurredAt:       row.CreatedAt.UTC().Format(time.RFC3339),
			PrecedingSteps:   preceding,
			ErrorMessage:     preview.RedactAndTruncate(firstNonBlank(row.Message, row.Title), siFlowMaxMessageBytes),
			SanitizedPayload: preview.RedactAndTruncate(row.PayloadJSON, siFlowMaxPayloadBytes),
			StackExcerpt:     siExtractStackExcerpt(row.Message, row.PayloadJSON),
		})
	}
	return samples
}

func siFlowFingerprint(domain, stepID, topFrame string) string {
	h := sha256.New()
	for _, p := range []string{strings.TrimSpace(domain), strings.TrimSpace(stepID), strings.TrimSpace(topFrame)} {
		h.Write([]byte{0})
		h.Write([]byte(p))
	}
	return "si:fp:" + hex.EncodeToString(h.Sum(nil))[:24]
}

func siExtractTopFrame(msg, payload string) string {
	for _, text := range []string{msg, payload} {
		if m := siFlowRepoFramePattern.FindStringSubmatch(text); len(m) >= 2 {
			return strings.ReplaceAll(m[1], "\\", "/")
		}
	}
	return ""
}

func siExtractStackExcerpt(msg, payload string) string {
	for _, text := range []string{msg, payload} {
		if strings.Contains(text, "\n") && siFlowRepoFramePattern.MatchString(text) {
			return preview.RedactAndTruncate(text, siFlowMaxStackBytes)
		}
	}
	return ""
}

func firstNonBlank(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
