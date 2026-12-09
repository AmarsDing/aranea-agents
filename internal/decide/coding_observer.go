package decide

import (
	"context"
	"sort"
	"strconv"
	"strings"

	"aranea-agents/internal/biz"
)

const (
	codingTaskRunes      = 400
	codingCandidateRunes = 220
)

// CodingShadowObserver records the coding memory applicability batch (plan
// C1 / J3 point 2) and the result of tasks that received coding memories. It
// implements biz.CodingRecallObserver; nil-safe and non-blocking when backed by
// an async Recorder.
type CodingShadowObserver struct {
	rec *Recorder
}

// NewCodingShadowObserver returns nil when rec is disabled.
func NewCodingShadowObserver(rec *Recorder) *CodingShadowObserver {
	if !rec.Enabled() {
		return nil
	}
	return &CodingShadowObserver{rec: rec}
}

var _ biz.CodingRecallObserver = (*CodingShadowObserver)(nil)

// ObserveCodingRecall asks code_applicable for every candidate the recall
// returned (up to MaxBatchCandidates, best scored first). The incumbent is the
// applicability gate itself: kept candidates "applies", dropped ones
// "not_applicable" - unlike chat recall, this point has real negatives.
func (o *CodingShadowObserver) ObserveCodingRecall(ctx context.Context, req biz.CodingRecallRequest, candidates, kept []biz.CodingMemoryHit, cue string) {
	if o == nil || len(candidates) == 0 {
		return
	}
	keptIDs := make([]string, 0, len(kept))
	keptSet := make(map[string]struct{}, len(kept))
	for _, h := range kept {
		if id := strings.TrimSpace(h.ID); id != "" {
			keptIDs = append(keptIDs, id)
			keptSet[id] = struct{}{}
		}
	}
	cands := append([]biz.CodingMemoryHit(nil), candidates...)
	sort.SliceStable(cands, func(i, j int) bool { return cands[i].Score > cands[j].Score })
	if len(cands) > MaxBatchCandidates {
		cands = cands[:MaxBatchCandidates]
	}
	slots := map[string]any{"coding_task": codingTaskText(req)}
	priority := []string{"coding_task"}
	ids := make([]string, 0, len(cands))
	inc := make(map[string]Incumbent, len(cands))
	factIDs := make([]string, 0, len(cands))
	scores := make([]float64, 0, len(cands))
	for i, h := range cands {
		key := "candidate_" + strconv.Itoa(i)
		slots[key] = SanitizeUntrustedText(codingCandidateText(h), codingCandidateRunes)
		priority = append(priority, key)
		qid := InstanceID(QCodeApplicable, i)
		ids = append(ids, qid)
		_, isKept := keptSet[strings.TrimSpace(h.ID)]
		verdict := "not_applicable"
		if isKept {
			verdict = "applies"
		}
		inc[qid] = Incumbent{Key: verdict, Scores: map[string]float64{verdict: h.Score}, Method: "applicability_gate", Matched: isKept}
		factIDs = append(factIDs, strings.TrimSpace(h.ID))
		scores = append(scores, h.Score)
	}
	// Each batch is keyed on its own task, so two tasks given the same
	// memories never merge. The task's later outcome only knows the fact ids
	// written into its prompt, so the batch also records that set's key
	// (injected_set); harvest and report join coding_result outcomes through it.
	written := biz.InjectedCodingFactIDs(cue)
	corrID := BatchCorrID("cr", req.Repo, req.Prompt, req.ErrorSignature, strings.Join(keptIDs, ","))
	live := map[string]any{
		"candidate_fact_ids": factIDs,
		"candidate_scores":   scores,
		"repo":               strings.TrimSpace(req.Repo),
	}
	if len(written) > 0 {
		live[LiveInjectedSetKey] = CodingBatchCorrID(written)
	}
	o.rec.EmitBatch(ctx, BatchShadowEvent{
		CorrelationID: corrID,
		Kind:          BatchKindCoding,
		State:         BuildBatchState(slots, priority),
		QuestionIDs:   ids,
		Incumbent:     inc,
		Live:          live,
	})
}

// ObserveCodingOutcome labels, with the task's result, the coding batches whose
// injected_set matches the ids written into the task prompt.
func (o *CodingShadowObserver) ObserveCodingOutcome(ctx context.Context, injectedFactIDs []string, succeeded bool) {
	if o == nil || len(injectedFactIDs) == 0 {
		return
	}
	status := "failed"
	if succeeded {
		status = "succeeded"
	}
	o.rec.EmitOutcome(ctx, OutcomeEvent{
		CorrelationIDs: []string{CodingBatchCorrID(injectedFactIDs)},
		Kind:           OutcomeCodingResult,
		Detail:         map[string]any{"status": status, "fact_ids": injectedFactIDs},
	})
}

func codingTaskText(req biz.CodingRecallRequest) string {
	var b strings.Builder
	b.WriteString(strings.TrimSpace(req.Prompt))
	if e := strings.TrimSpace(req.ErrorSignature); e != "" {
		b.WriteString("\nerror: " + e)
	}
	if len(req.FilePaths) > 0 {
		files := req.FilePaths
		if len(files) > 4 {
			files = files[:4]
		}
		b.WriteString("\nfiles: " + strings.Join(files, ", "))
	}
	if r := strings.TrimSpace(req.Repo); r != "" {
		b.WriteString("\nrepo: " + r)
	}
	return SanitizeUntrustedText(b.String(), codingTaskRunes)
}

func codingCandidateText(h biz.CodingMemoryHit) string {
	text := strings.TrimSpace(h.Statement)
	env := biz.ParseFactMetadataEnvelope(h.MetadataJSON)
	if env.Code != nil {
		if rc := strings.TrimSpace(env.Code.RootCause); rc != "" {
			text += " (root cause: " + rc + ")"
		}
		if len(env.Code.FilePaths) > 0 {
			files := env.Code.FilePaths
			if len(files) > 3 {
				files = files[:3]
			}
			text += " [files: " + strings.Join(files, ", ") + "]"
		}
		if r := strings.TrimSpace(env.Code.Repo); r != "" {
			text += " [repo: " + r + "]"
		}
	}
	return text
}
