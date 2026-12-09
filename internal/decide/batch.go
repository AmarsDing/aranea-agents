package decide

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/biz/decision"
	"aranea-agents/pkg/loggateway"

	"github.com/google/uuid"
)

// Batch question bases (plan B, 2026-12-08). Every question is a binary
// choice with neutral keys: multi-option forms are the least stable for this
// class of model under option reordering (arXiv 2610.35826), and the noul
// type carries laya's known label bias.
//
// Per-candidate and per-pair bases are instantiated as "<base>#<i>" and refer
// to state keys candidate_<i> / old_fact_<i>; global bases are used as is.
const (
	// Post-recall batch (B1): asked once per turn over the recalled candidates.
	QEvidenceRelevant = "evidence_relevant" // per candidate
	QEvidenceNovel    = "evidence_novel"    // per candidate
	QEvidenceEnough   = "evidence_enough"
	QMultiHopNeed     = "multi_hop_need"
	// Retrieval mode (B2): route_mode's seven-way choice split into binaries.
	QRouteTime     = "route_time"
	QRouteCount    = "route_count"
	QRouteList     = "route_list"
	QRouteRelation = "route_relation"
	// Coding memory applicability (C1 / J3 point 2).
	QCodeApplicable = "code_applicable" // per candidate
	// Pairwise consolidation (B3 / E4).
	QFactSupersedes  = "fact_supersedes"  // per pair
	QFactDuplicate   = "fact_duplicate"   // per pair
	QFactContradicts = "fact_contradicts" // per pair
)

// Batch kinds recorded in the shadow payload.
const (
	BatchKindRecall = "recall_batch"
	BatchKindCoding = "coding_batch"
	BatchKindPair   = "pair_batch"
)

// MaxBatchCandidates bounds per-candidate questions in one batch so the state
// stays inside the decision model's context.
const MaxBatchCandidates = 8

// batchStateMaxTokens is the state budget for a batch: laya-multilingual ships
// with a 1,024-token input limit shared by the instructions and options.
const batchStateMaxTokens = 760

const indexPlaceholder = "{i}"

// CandidateSlotsWildcard in a question's Slots stands for every candidate_<n>
// key present in the state (questions that compare all candidates).
const CandidateSlotsWildcard = "candidate_*"

// expandSlots resolves wildcard slots against a state, in a stable order.
func expandSlots(slots []string, state map[string]any) []string {
	out := make([]string, 0, len(slots))
	seen := make(map[string]struct{}, len(slots))
	add := func(k string) {
		if _, dup := seen[k]; !dup {
			seen[k] = struct{}{}
			out = append(out, k)
		}
	}
	for _, s := range slots {
		if s != CandidateSlotsWildcard {
			add(s)
			continue
		}
		var cands []string
		for k := range state {
			if strings.HasPrefix(k, "candidate_") {
				cands = append(cands, k)
			}
		}
		sort.Slice(cands, func(i, j int) bool {
			a, _ := strconv.Atoi(strings.TrimPrefix(cands[i], "candidate_"))
			b, _ := strconv.Atoi(strings.TrimPrefix(cands[j], "candidate_"))
			return a < b
		})
		for _, k := range cands {
			add(k)
		}
	}
	return out
}

// instanceSlotsPresent reports whether every indexed slot of an instance
// question (candidate_3, old_fact_1) is in the state. A candidate the state
// budget dropped must not be asked about or harvested.
func instanceSlotsPresent(q Question, state map[string]any) bool {
	if _, _, ok := splitInstanceID(q.ID); !ok {
		return true
	}
	for _, sl := range q.Slots {
		if sl == CandidateSlotsWildcard || sl == "user_message" || sl == "coding_task" || sl == "new_fact" {
			continue
		}
		if _, ok := state[sl]; !ok {
			return false
		}
	}
	return true
}

func batchQuestions() map[string]Question {
	return map[string]Question{
		QEvidenceRelevant: {
			ID: QEvidenceRelevant, Plane: "read", Type: "choice",
			Instructions: "Is the remembered note `candidate_{i}` useful for answering `user_message`?",
			Criteria: map[string]string{
				"relevant":  "It states something the reply to user_message needs or would use.",
				"off_topic": "It is about something else, or only shares words with user_message.",
			},
			Slots: []string{"user_message", "candidate_{i}"},
		},
		QEvidenceNovel: {
			ID: QEvidenceNovel, Plane: "read", Type: "choice",
			Instructions: "Does `candidate_{i}` add information that no other candidate note already states?",
			Criteria: map[string]string{
				"adds_new": "It contains a fact, date, name or detail missing from the other candidates.",
				"repeats":  "Everything it says is already stated by another candidate.",
			},
			Slots: []string{"user_message", "candidate_{i}", CandidateSlotsWildcard},
		},
		QEvidenceEnough: {
			ID: QEvidenceEnough, Plane: "read", Type: "choice",
			Instructions: "Taken together, do the candidate notes contain what is needed to answer `user_message` about the user?",
			Criteria: map[string]string{
				"enough":  "The facts, dates and people the answer needs are all present in the candidates.",
				"missing": "Something the answer needs about the user is absent from the candidates.",
			},
			Slots: []string{"user_message", CandidateSlotsWildcard},
		},
		QMultiHopNeed: {
			ID: QMultiHopNeed, Plane: "read", Type: "choice",
			Instructions: "Does answering `user_message` require combining two or more separate remembered facts?",
			Criteria: map[string]string{
				"multi_hop":  "The answer links several facts, events or people, or reasons across time.",
				"single_hop": "One remembered fact is enough to answer.",
			},
			Slots: []string{"user_message"},
		},
		QRouteTime: {
			ID: QRouteTime, Plane: "read", Type: "choice",
			Instructions: "Does answering `user_message` depend on when things happened or on their order?",
			Criteria: map[string]string{
				"time_order":    "It asks about dates, sequence, first/last, before/after or a change over time.",
				"no_time_order": "Timing and order do not matter for the answer.",
			},
			Slots: []string{"user_message"},
		},
		QRouteCount: {
			ID: QRouteCount, Plane: "read", Type: "choice",
			Instructions: "Does answering `user_message` need a count, total or summary across many remembered items?",
			Criteria: map[string]string{
				"count_or_summary": "It asks how many, how often, in total, or for an overall summary.",
				"single_item":      "It is about one item or a few named items.",
			},
			Slots: []string{"user_message"},
		},
		QRouteList: {
			ID: QRouteList, Plane: "read", Type: "choice",
			Instructions: "Does answering `user_message` need a complete list of remembered items?",
			Criteria: map[string]string{
				"full_list": "It asks for all items of a kind, such as every place, person or thing.",
				"not_list":  "It does not ask for an exhaustive list.",
			},
			Slots: []string{"user_message"},
		},
		QRouteRelation: {
			ID: QRouteRelation, Plane: "read", Type: "choice",
			Instructions: "Does answering `user_message` depend on relationships between people or a chain of related events?",
			Criteria: map[string]string{
				"relation_chain": "It asks who is related to whom, or how events led to one another.",
				"no_relation":    "No relationship or causal chain is involved.",
			},
			Slots: []string{"user_message"},
		},
		QCodeApplicable: {
			ID: QCodeApplicable, Plane: "code", Type: "choice",
			Instructions: "Does the past coding experience `candidate_{i}` apply to `coding_task` (same module, same root cause, same error or API)?",
			Criteria: map[string]string{
				"applies":        "Same repository area and the same cause, error signature or contract; following it would help.",
				"not_applicable": "Only the symptoms, file names or wording look alike, or it concerns another component or version.",
			},
			Slots: []string{"coding_task", "candidate_{i}"},
		},
		QFactSupersedes: {
			ID: QFactSupersedes, Plane: "write", Type: "choice",
			Instructions: "Does `new_fact` replace `old_fact_{i}` (the same attribute of the same subject now has a new value)?",
			Criteria: map[string]string{
				"replaces": "Both describe the same attribute of the same subject and new_fact gives the current value.",
				"coexists": "They describe different things, or both can be true at the same time.",
			},
			Slots: []string{"new_fact", "old_fact_{i}"},
		},
		QFactDuplicate: {
			ID: QFactDuplicate, Plane: "write", Type: "choice",
			Instructions: "Does `new_fact` say the same thing as `old_fact_{i}`?",
			Criteria: map[string]string{
				"same_info":      "Same meaning; new_fact adds nothing beyond wording.",
				"different_info": "new_fact adds or changes at least one detail.",
			},
			Slots: []string{"new_fact", "old_fact_{i}"},
		},
		QFactContradicts: {
			ID: QFactContradicts, Plane: "write", Type: "choice",
			Instructions: "Do `new_fact` and `old_fact_{i}` contradict each other so that both cannot be true now?",
			Criteria: map[string]string{
				"conflicts":  "They cannot both be true at the same time.",
				"compatible": "Both can be true together.",
			},
			Slots: []string{"new_fact", "old_fact_{i}"},
		},
	}
}

// InstanceID returns the question id for base at index i ("evidence_relevant#3").
func InstanceID(base string, i int) string {
	return base + "#" + strconv.Itoa(i)
}

// splitInstanceID parses "<base>#<i>"; ok is false for plain ids.
func splitInstanceID(id string) (base string, idx int, ok bool) {
	j := strings.LastIndexByte(id, '#')
	if j <= 0 || j == len(id)-1 {
		return id, 0, false
	}
	n, err := strconv.Atoi(id[j+1:])
	if err != nil || n < 0 {
		return id, 0, false
	}
	return id[:j], n, true
}

// BaseQuestionID strips an instance suffix: "evidence_relevant#3" ->
// "evidence_relevant". Reports aggregate per base.
func BaseQuestionID(id string) string {
	base, _, _ := splitInstanceID(id)
	return base
}

// instantiate fills the index placeholder of a templated question.
func instantiate(q Question, idx int) Question {
	n := strconv.Itoa(idx)
	q.ID = InstanceID(q.ID, idx)
	q.Instructions = strings.ReplaceAll(q.Instructions, indexPlaceholder, n)
	slots := make([]string, len(q.Slots))
	for k, s := range q.Slots {
		slots[k] = strings.ReplaceAll(s, indexPlaceholder, n)
	}
	q.Slots = slots
	return q
}

func isTemplated(q Question) bool {
	return strings.Contains(q.Instructions, indexPlaceholder)
}

// BatchShadowEvent is one shadowed multi-question occurrence: one state, many
// binary questions, one model request per option order.
type BatchShadowEvent struct {
	CorrelationID string
	Kind          string
	// State is the model input; it must hold only what the questions read.
	State map[string]any
	// QuestionIDs are registered ids or instance ids ("evidence_relevant#2").
	QuestionIDs []string
	// Incumbent holds the live mechanism's verdict for the questions it has
	// one for; questions without an incumbent are still asked (teacher
	// labels and outcomes supply their gold).
	Incumbent map[string]Incumbent
	// Live is audit-only context (for example candidate fact ids by index).
	Live map[string]any
	// JEV / JEVReversed are filled by the recorder.
	JEV         map[string]Answer
	JEVReversed map[string]Answer

	SessionID   string
	UserID      string
	WorkspaceID string
}

// EmitBatch records one batch shadow event (async when a decision model is
// configured, like Emit). Unknown question ids are dropped from the batch; a
// batch left empty is dropped.
func (r *Recorder) EmitBatch(ctx context.Context, ev BatchShadowEvent) {
	if !r.Enabled() {
		return
	}
	r.asyncMu.Lock()
	ch := r.queue
	closed := r.closed
	r.asyncMu.Unlock()
	if ch != nil {
		if closed {
			r.dropped.Add(1)
			return
		}
		select {
		case ch <- shadowTask{batch: &ev}:
		default:
			r.dropped.Add(1)
			r.lg.Warn("shadow queue full, dropping batch fail-open", loggateway.Str("kind", ev.Kind))
		}
		return
	}
	r.emitBatchSync(ctx, ev)
}

func (r *Recorder) emitBatchSync(ctx context.Context, ev BatchShadowEvent) {
	qs := make([]Question, 0, len(ev.QuestionIDs))
	for _, id := range ev.QuestionIDs {
		if q, ok := QuestionDef(id); ok && instanceSlotsPresent(q, ev.State) {
			qs = append(qs, q)
		}
	}
	if len(qs) == 0 {
		r.lg.Warn("batch shadow dropped: no known questions", loggateway.Str("kind", ev.Kind))
		return
	}
	if ev.JEV == nil && r.decider != nil {
		ev.JEV, ev.JEVReversed = r.fillBatch(ctx, ev.State, qs)
	}
	rec, err := r.buildBatch(ev, qs)
	if err != nil {
		r.lg.Warn("batch shadow dropped", loggateway.Err(err))
		return
	}
	r.c.Emit(ctx, rec)
}

// fillBatch asks every question in one request per option order (sorted keys,
// then reversed), the two requests concurrently.
func (r *Recorder) fillBatch(ctx context.Context, state map[string]any, qs []Question) (primary, reversed map[string]Answer) {
	ordered := func(rev bool) []Question {
		out := make([]Question, len(qs))
		for i, q := range qs {
			keys := sortedKeys(q.Criteria)
			if rev {
				for a, b := 0, len(keys)-1; a < b; a, b = a+1, b-1 {
					keys[a], keys[b] = keys[b], keys[a]
				}
			}
			q.OptionOrder = keys
			out[i] = q
		}
		return out
	}
	dctx, cancel := context.WithTimeout(ctx, jevFillTimeout)
	defer cancel()
	ask := func(batch []Question) map[string]Answer {
		ans, err := r.decider.Decide(dctx, state, batch)
		if err != nil {
			r.lg.Warn("jev batch fill skipped", loggateway.Err(err), loggateway.StepID("jev.shadow_fill"))
			return nil
		}
		return ans
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		reversed = ask(ordered(true))
	}()
	primary = ask(ordered(false))
	wg.Wait()
	return primary, reversed
}

func (r *Recorder) buildBatch(ev BatchShadowEvent, qs []Question) (decision.Record, error) {
	corr := strings.TrimSpace(ev.CorrelationID)
	if corr == "" {
		return decision.Record{}, errString("decide: correlation_id is required")
	}
	kind := strings.TrimSpace(ev.Kind)
	if kind == "" {
		return decision.Record{}, errString("decide: batch kind is required")
	}
	ids := make(map[string]struct{}, len(qs))
	for _, q := range qs {
		ids[q.ID] = struct{}{}
	}
	inc := map[string]Incumbent{}
	for id, v := range ev.Incumbent {
		if _, ok := ids[id]; ok && strings.TrimSpace(v.Key) != "" {
			inc[id] = v
		}
	}
	shadow := map[string]any{
		"correlation_id": corr,
		"batch":          true,
		"kind":           kind,
		"state":          ev.State,
		"questions":      qs,
		"incumbent":      inc,
	}
	if len(ev.JEV) > 0 {
		shadow["jev"] = ev.JEV
	}
	if len(ev.JEVReversed) > 0 {
		shadow["jev_reversed"] = ev.JEVReversed
	}
	if len(ev.Live) > 0 {
		shadow["live"] = ev.Live
	}
	if n := r.dropped.Load(); n > 0 {
		shadow["recorder_dropped"] = n
	}
	reasoning := "batch " + kind + "; jev=pending"
	if len(ev.JEV) > 0 {
		reasoning = "batch " + kind + "; jev=answered"
	}
	return decision.Record{
		DecisionKey: uuid.NewString(),
		Category:    decision.CategoryMemoryShadow,
		Scenario:    "jev shadow batch " + kind + ": " + scenarioHint(ev.State),
		Reasoning:   reasoning,
		Outcome:     "b=" + kind + ";n=" + strconv.Itoa(len(qs)),
		ActorType:   decision.ActorSystem,
		ActorKey:    "system:mem_shadow",
		SourceRef:   decision.SourceRef{SessionID: strings.TrimSpace(ev.SessionID)},
		Metadata:    map[string]any{"shadow": shadow},
		WorkspaceID: strings.TrimSpace(ev.WorkspaceID),
	}, nil
}

// BatchCorrID derives a stable batch correlation id from its parts.
func BatchCorrID(prefix string, parts ...string) string {
	h := sha1.New()
	for i, p := range parts {
		if i > 0 {
			h.Write([]byte{0})
		}
		h.Write([]byte(p))
	}
	return prefix + "-" + hex.EncodeToString(h.Sum(nil))[:24]
}

// LiveInjectedSetKey names the Live field holding a coding batch's injected
// set key: outcomes keyed on that set label every batch carrying it.
const LiveInjectedSetKey = "injected_set"

// CodingBatchCorrID is the key of a set of injected coding fact ids. A task's
// outcome only knows the ids written into its prompt; batches record the same
// key in Live[LiveInjectedSetKey] so the outcome can find them.
func CodingBatchCorrID(injectedFactIDs []string) string {
	ids := append([]string(nil), injectedFactIDs...)
	sort.Strings(ids)
	return BatchCorrID("cr", ids...)
}

// BuildBatchState sanitizes and budgets a batch state. Candidate texts are
// trimmed so every question still fits the model's input.
func BuildBatchState(slots map[string]any, priority []string) map[string]any {
	return NewStateBuilder(batchStateMaxTokens).BuildSlotState(slots, priority)
}

// shadowItem is one question of a shadow record, single or batch, decoded
// for reports and harvest.
type shadowItem struct {
	CorrelationID string
	QuestionID    string
	Question      Question
	State         map[string]any
	Incumbent     *Incumbent
	JEV           *Answer
	JEVReversed   *Answer
	Live          map[string]any
	Dropped       int64
}

// decodeShadowItems turns one memory_shadow / jev_shadow record into its
// per-question items.
func decodeShadowItems(rec decision.Record) []shadowItem {
	raw, ok := rec.Metadata["shadow"]
	if !ok || raw == nil {
		return nil
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var p struct {
		CorrelationID   string          `json:"correlation_id"`
		Batch           bool            `json:"batch"`
		Question        string          `json:"question"`
		Plane           string          `json:"plane"`
		QuestionDef     Question        `json:"question_def"`
		Questions       []Question      `json:"questions"`
		State           map[string]any  `json:"state"`
		Incumbent       json.RawMessage `json:"incumbent"`
		JEV             json.RawMessage `json:"jev"`
		JEVReversed     json.RawMessage `json:"jev_reversed"`
		Live            map[string]any  `json:"live"`
		RecorderDropped int64           `json:"recorder_dropped"`
	}
	if err := json.Unmarshal(b, &p); err != nil || strings.TrimSpace(p.CorrelationID) == "" {
		return nil
	}
	if !p.Batch {
		if strings.TrimSpace(p.Question) == "" {
			return nil
		}
		q := p.QuestionDef
		if q.ID == "" {
			if def, ok := QuestionDef(p.Question); ok {
				q = def
			} else {
				q = Question{ID: p.Question, Plane: p.Plane, Type: "choice"}
			}
		}
		it := shadowItem{CorrelationID: p.CorrelationID, QuestionID: p.Question, Question: q,
			State: p.State, Live: p.Live, Dropped: p.RecorderDropped}
		var inc Incumbent
		if len(p.Incumbent) > 0 && json.Unmarshal(p.Incumbent, &inc) == nil {
			it.Incumbent = &inc
		}
		var a Answer
		if len(p.JEV) > 0 && string(p.JEV) != "null" && json.Unmarshal(p.JEV, &a) == nil {
			it.JEV = &a
		}
		var ra Answer
		if len(p.JEVReversed) > 0 && string(p.JEVReversed) != "null" && json.Unmarshal(p.JEVReversed, &ra) == nil {
			it.JEVReversed = &ra
		}
		return []shadowItem{it}
	}
	incs := map[string]Incumbent{}
	_ = json.Unmarshal(p.Incumbent, &incs)
	ans := map[string]Answer{}
	if len(p.JEV) > 0 {
		_ = json.Unmarshal(p.JEV, &ans)
	}
	rev := map[string]Answer{}
	if len(p.JEVReversed) > 0 {
		_ = json.Unmarshal(p.JEVReversed, &rev)
	}
	out := make([]shadowItem, 0, len(p.Questions))
	for _, q := range p.Questions {
		it := shadowItem{CorrelationID: p.CorrelationID, QuestionID: q.ID, Question: q,
			State: p.State, Live: p.Live, Dropped: p.RecorderDropped}
		if v, ok := incs[q.ID]; ok {
			v := v
			it.Incumbent = &v
		}
		if v, ok := ans[q.ID]; ok {
			v := v
			it.JEV = &v
		}
		if v, ok := rev[q.ID]; ok {
			v := v
			it.JEVReversed = &v
		}
		out = append(out, it)
	}
	return out
}

// LexicalRouteIncumbents returns the production lexical analysis's verdicts
// on the retrieval-mode questions and multi_hop_need for one message: the
// incumbent the route binaries are compared against.
func LexicalRouteIncumbents(msg string, now time.Time) map[string]Incumbent {
	qa := biz.AnalyzeEvalQuery(msg, now)
	lexical := func(hit bool, yes, no string) Incumbent {
		key := no
		if hit {
			key = yes
		}
		return Incumbent{Key: key, Method: "prod_lexical", Matched: hit}
	}
	return map[string]Incumbent{
		QRouteTime:     lexical(qa.Chronological || qa.Trend, "time_order", "no_time_order"),
		QRouteCount:    lexical(qa.Aggregate, "count_or_summary", "single_item"),
		QRouteList:     lexical(qa.Enumerative, "full_list", "not_list"),
		QRouteRelation: lexical(qa.Relational, "relation_chain", "no_relation"),
		QMultiHopNeed:  lexical(qa.Relational || qa.Chronological || qa.Aggregate, "multi_hop", "single_hop"),
	}
}
