// Package decide hosts the JEV (System-One) decision-model integration
// contract: a narrow Decider backend interface, the question/state shapes
// shared with the official training pipeline (row-level JSONL of
// {state, questions, gold}), and the Phase-0 shadow audit recorder that
// double-records incumbent decisions with their full state into the M80
// decision layer (biz/decision, category memory_shadow) for gold harvesting
// and A/B evaluation.
//
// Data flow stays one-way per the M80 iron rule: decide package -> Collector
// -> decision_records audit surface. No module reads shadow records for
// business judgment. The whole chain is gated at the wiring site
// (ARANEA_MEM_SHADOW, default off); a nil Recorder is always safe.
package decide

import (
	"context"
	"math"
	"strings"
	"sync"
)

// Question is one systemone-style decision question, mirroring the
// questionsets.json contract (test/jev-plan/p0-finetune/questionsets.json).
// Type is choice | score | noul (laya QTYPES); shadow questions are all
// choice in Phase 0. Criteria maps option key -> neutral-key rubric text
// (red line: noul-style binary choices use neutral keys, never true/false).
type Question struct {
	ID           string            `json:"id"`
	Plane        string            `json:"plane"`
	Type         string            `json:"type"`
	Instructions string            `json:"instructions"`
	Criteria     map[string]string `json:"criteria"`
	Slots        []string          `json:"slots"`
	// OptionOrder optionally fixes the order option keys are presented to the
	// decision model. System-One models are order-sensitive (arXiv 2610.35826),
	// so live gates ask the same question under several orders and require the
	// verdicts to agree. Empty or not a permutation of Criteria keys = sorted
	// keys (the historical wire order). Never serialized into shadow records.
	OptionOrder []string `json:"-"`
}

// Answer.Source values: how Probabilities were obtained.
const (
	// AnswerSourceSystemOne is the model's own distribution from /v1/systemone.
	AnswerSourceSystemOne = "systemone"
	// AnswerSourceLettered is a soft one-hot synthesized from one generated
	// letter (chat fallback). It carries no calibration signal and must never
	// drive a live decision.
	AnswerSourceLettered = "lettered"
)

// Answer is one answered question: a probability distribution over option
// keys plus calibration telemetry. Backend identifies the decision model
// (laya-multilingual / jev-style / vir-incumbent); Epoch binds the answer to
// the calibration artifacts of that model generation (P13: rolling back a
// model must roll back its calibration; P20: metrics bucket by
// embedder-epoch x decision-epoch).
type Answer struct {
	Probabilities map[string]float64 `json:"probabilities"`
	Confidence    float64            `json:"confidence"`
	LatencyMS     int64              `json:"latency_ms,omitempty"`
	Backend       string             `json:"backend"`
	Epoch         string             `json:"epoch,omitempty"`
	// Source is AnswerSourceSystemOne or AnswerSourceLettered; empty for
	// backends that predate the field (treated as unverified by live gates).
	Source string `json:"source,omitempty"`
	// OptionOrder is the order the option keys were presented in. Shadow
	// records keep it so shuffle consistency can be measured from production
	// data (arXiv 2610.35826).
	OptionOrder []string `json:"option_order,omitempty"`
	// Calibrated reports that a temperature fitted for this very question and
	// bound to the model generation that answered was applied. Live gates
	// refuse answers without it; shared option-count buckets never set it.
	Calibrated bool `json:"calibrated,omitempty"`
}

// Decider is the narrow backend contract (systemone request shape): one state
// plus a batch of questions merged into a single forward pass per turn budget
// discipline (maximum_jev_calls). Backends must degrade: unreachable -> caller
// keeps incumbent behavior; low confidence -> conservative branch.
type Decider interface {
	Decide(ctx context.Context, state map[string]any, questions []Question) (map[string]Answer, error)
}

// shadowQuestions transcribes the Phase-0 VIR trio plus Phase-1 tool/skill/MCP
// question defs from questionsets.json 1:1 (transcribed 2026-10-28; re-transcribe
// if the JSON side changes).
//
// Phase 0 (memory): route_mode on the read path, correction_gate / forget_gate
// on the write path. Phase 1 (select planes): tool_relevance, skill_intent,
// mcp_server_choice — incumbent-only until a Decider backend is wired.
// Dynamic-criteria questions (skill/mcp) keep Criteria empty in the static
// registry; live option keys ride in ShadowEvent.State / Incumbent.Scores.
func shadowQuestions() map[string]Question {
	return map[string]Question{
		"route_mode": {
			ID:    "route_mode",
			Plane: "read",
			Type:  "choice",
			Instructions: "Which retrieval plan best fits answering `user_message` " +
				"from stored memories about the user?",
			Criteria: map[string]string{
				"direct_lookup": "One specific stored fact such as a date, number, name or preference is enough; no ordering, counting, listing or linking is needed.",
				"chronological": "The answer needs two or more events in time order, or asks about sequence, first/last or before/after.",
				"aggregate":     "The answer needs a count, total, summary or overall pattern across many stored memories.",
				"enumerative":   "The answer needs an exhaustive list of distinct remembered items such as names, places or possessions.",
				"relational":    "The answer needs relationships between people, or evidence and chains of events connecting memories.",
				"trend":         "The answer needs a pattern over repeated numeric readings, or an extrapolation or forecast.",
				"no_recall":     "Chit-chat or general world knowledge; no stored memory is needed.",
			},
			Slots: []string{"user_message"},
		},
		// recall_need is the binary collapse of route_mode (recall vs no_recall)
		// and the first read-side live point: LiveRecallGate asks it under both
		// option orders before the memory cue is built. Added 2026-12-07; not
		// part of the 2026-10-28 questionsets.json transcription.
		RecallNeedQuestionID: {
			ID:    RecallNeedQuestionID,
			Plane: "read",
			Type:  "choice",
			Instructions: "Does replying to `user_message` need the assistant to look up its " +
				"long-term memory about this user (their profile, preferences, projects, " +
				"people, or earlier conversations)?",
			Criteria: map[string]string{
				RecallKeyRecall:   "A task or question where the user's own past, preferences, projects, people or earlier conversations could matter.",
				RecallKeyNoRecall: "A greeting, thanks, small talk, a clock or assistant-identity question, or general world knowledge; nothing personal to the user is involved.",
			},
			Slots: []string{"user_message"},
		},
		"correction_gate": {
			ID:    "correction_gate",
			Plane: "write",
			Type:  "choice",
			Instructions: "Does `user_message` retract or change a fact or preference " +
				"the user stated before, so the stored value should be updated?",
			Criteria: map[string]string{
				"update_fact": "The user says an earlier value is wrong, replaced or no longer true, and supplies the new value.",
				"keep_as_is":  "The user reaffirms the existing value or adds no retraction; nothing previously stated is withdrawn.",
			},
			Slots: []string{"user_message"},
		},
		"forget_gate": {
			ID:    "forget_gate",
			Plane: "write",
			Type:  "choice",
			Instructions: "Does `user_message` ask the assistant to erase or stop " +
				"retaining a stored memory?",
			Criteria: map[string]string{
				"erase":  "An explicit request to forget, delete or stop keeping specific past information.",
				"retain": "No deletion request; mentions of remembering, unforgettable events or requests to keep a memory must not be erased.",
			},
			Slots: []string{"user_message"},
		},
		"consolidation_adjudicate": {
			ID:    "consolidation_adjudicate",
			Plane: "write",
			Type:  "choice",
			Instructions: "Given `new_memory` and existing `neighbors`, which write operation " +
				"should be applied to keep memory accurate and non-redundant?",
			Criteria: map[string]string{
				"add":    "The candidate adds genuinely new durable information not contradicted by or duplicated in neighbors.",
				"update": "The candidate supersedes or refines a specific existing neighbor whose value is now outdated.",
				"delete": "The candidate explicitly retracts or invalidates an existing neighbor with no replacement value.",
				"noop":   "The candidate is redundant with an existing neighbor or not worth storing.",
			},
			Slots: []string{"new_memory", "neighbors"},
		},
		"evidence_sufficiency": {
			ID:    "evidence_sufficiency",
			Plane: "read",
			Type:  "choice",
			Instructions: "Given `user_message` and hop-1 `recalled_evidence`, is the evidence sufficient " +
				"to answer accurately, or is a targeted hop-2 expansion required?",
			Criteria: map[string]string{
				"sufficient":      "Existing recalled evidence directly covers the entities, time bounds, and facts needed.",
				"need_entity_hop": "Key named entities or relations in the question are missing; run 2-hop graph expansion.",
				"need_code_hop":   "Code symbols, callers, or error signatures are only partially covered; expand via code graph.",
				"need_visual_hop": "The question references visual content (screenshots, charts, UI) missing from text evidence.",
			},
			Slots: []string{"user_message", "recalled_evidence"},
		},
		"code_relevance_judge": {
			ID:    "code_relevance_judge",
			Plane: "code",
			Type:  "choice",
			Instructions: "Given `coding_task` and a candidate historical `code_memory`, classify whether " +
				"the memory truly applies to the same root cause/module or is a misleading distractor.",
			Criteria: map[string]string{
				"strong_match":    "Same repository/module and matching root cause, API contract, or error signature.",
				"weak_distractor": "Surface symptoms or file names look similar, but root cause, version, or component differs.",
				"unrelated":       "Different task domain or unrelated subsystem; must not be injected.",
			},
			Slots: []string{"coding_task", "code_memory"},
		},
		"tool_relevance": {
			ID:           "tool_relevance",
			Plane:        "tool",
			Type:         "choice",
			Instructions: "Is `tool_candidates[i]` needed to make progress on `task`?",
			Criteria: map[string]string{
				"needed":     "The tool's described capability directly serves a step required by the task.",
				"not_needed": "Capability mismatch, redundant with an already-chosen tool, or only vaguely related.",
			},
			Slots: []string{"task", "tool_candidates"},
		},
		"skill_intent": {
			ID:           "skill_intent",
			Plane:        "skill",
			Type:         "choice",
			Instructions: "Which skill leaf in `skill_leaves` best matches the intent of `user_message`? Choose none if nothing fits.",
			// Dynamic keys = skill leaf paths (≤20) + "none"; live set is in State.
			Criteria: map[string]string{},
			Slots:    []string{"user_message", "skill_leaves"},
		},
		"mcp_server_choice": {
			ID:           "mcp_server_choice",
			Plane:        "mcp",
			Type:         "choice",
			Instructions: "Which server in `mcp_servers` can serve `task`? Choose none if no server fits.",
			Criteria:     map[string]string{},
			Slots:        []string{"task", "mcp_servers"},
		},
	}
}

var (
	registryOnce   sync.Once
	singleRegistry map[string]Question
	batchRegistry  map[string]Question
)

// questionRegistries builds both question registries once. Returned
// questions share their Criteria maps; callers must not mutate them.
func questionRegistries() (single, batch map[string]Question) {
	registryOnce.Do(func() {
		singleRegistry = shadowQuestions()
		batchRegistry = batchQuestions()
	})
	return singleRegistry, batchRegistry
}

// QuestionDef returns the question definition for one id, or false when the
// id is not registered. Besides the single-question registry it resolves the
// batch question bases (batch.go), including per-candidate instance ids such
// as "evidence_relevant#3".
func QuestionDef(id string) (Question, bool) {
	single, bq := questionRegistries()
	if q, ok := single[id]; ok {
		return q, true
	}
	if base, idx, ok := splitInstanceID(id); ok {
		if q, ok := bq[base]; ok && isTemplated(q) {
			return instantiate(q, idx), true
		}
		return Question{}, false
	}
	if q, ok := bq[id]; ok && !isTemplated(q) {
		return q, true
	}
	return Question{}, false
}

// TempQuestionKey returns the per-question calibration key. A temperature
// stored under it overrides the shared (qtype, option_count) bucket for that
// one question, so fitting one live point cannot shift the probabilities of
// other questions that happen to share its option count (P32: ECE is judged
// per plane x question).
func TempQuestionKey(questionID string) string {
	return "q:" + strings.TrimSpace(questionID)
}

// TempBucketKey returns the per-(qtype, option_count) calibration bucket key
// aligned with laya's temperature_by_options schema (P32 segment-wise ECE).
func TempBucketKey(qType string, optionCount int) string {
	qt := strings.ToLower(strings.TrimSpace(qType))
	if qt == "" {
		qt = "choice"
	}
	if qt != "choice" {
		return qt
	}
	switch {
	case optionCount <= 2:
		return "choice:2"
	case optionCount <= 5:
		return "choice:3-5"
	case optionCount <= 10:
		return "choice:6-10"
	default:
		return "choice:11+"
	}
}

// ApplyTemperatureCalibration scales a probability distribution by temperature
// T > 0 in log-probability space (p_i' ∝ p_i^(1/T)) and computes laya-compatible
// normalized-entropy confidence: 1 - H(p') / ln(K).
// If temp <= 0 or |temp-1| < 1e-9, probabilities are normalized without scaling.
func ApplyTemperatureCalibration(probs map[string]float64, temp float64) (map[string]float64, float64) {
	k := len(probs)
	if k == 0 {
		return map[string]float64{}, 0
	}
	if k == 1 {
		out := make(map[string]float64, 1)
		for key := range probs {
			out[key] = 1.0
		}
		return out, 1.0
	}
	t := temp
	if t <= 0 {
		t = 1.0
	}
	const eps = 1e-12
	scaled := make(map[string]float64, k)
	maxLog := math.Inf(-1)
	for key, p := range probs {
		if p < eps {
			p = eps
		}
		lp := math.Log(p) / t
		scaled[key] = lp
		if lp > maxLog {
			maxLog = lp
		}
	}
	var sum float64
	for key, lp := range scaled {
		v := math.Exp(lp - maxLog)
		scaled[key] = v
		sum += v
	}
	var entropy float64
	for key, v := range scaled {
		p := v / sum
		scaled[key] = p
		if p > eps {
			entropy -= p * math.Log(p)
		}
	}
	conf := 1.0 - entropy/math.Log(float64(k))
	if conf < 0 {
		conf = 0
	}
	if conf > 1 {
		conf = 1
	}
	return scaled, conf
}
