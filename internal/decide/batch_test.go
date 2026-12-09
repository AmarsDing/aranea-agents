package decide

import (
	"context"
	"strings"
	"testing"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/biz/decision"
	"aranea-agents/pkg/loggateway"
)

func TestQuestionDef_ResolvesBatchBasesAndInstances(t *testing.T) {
	q, ok := QuestionDef(InstanceID(QEvidenceRelevant, 3))
	if !ok || q.ID != "evidence_relevant#3" || !strings.Contains(q.Instructions, "candidate_3") {
		t.Fatalf("instance not resolved: %+v ok=%v", q, ok)
	}
	if q.Slots[1] != "candidate_3" || strings.Contains(q.Instructions, "{i}") {
		t.Fatalf("placeholders must be filled: %+v", q)
	}
	if _, ok := QuestionDef(QEvidenceRelevant); ok {
		t.Fatal("a templated base is not usable without an index")
	}
	if _, ok := QuestionDef(InstanceID(QRouteTime, 1)); ok {
		t.Fatal("a global question has no instances")
	}
	if g, ok := QuestionDef(QRouteTime); !ok || len(g.Criteria) != 2 {
		t.Fatalf("global batch question missing: %+v", g)
	}
	if _, ok := QuestionDef("route_mode#2"); ok {
		t.Fatal("non-batch questions have no instances")
	}
	for id, q := range batchQuestions() {
		if len(q.Criteria) != 2 {
			t.Fatalf("%s must be a binary choice, has %d options", id, len(q.Criteria))
		}
		for k := range q.Criteria {
			if k == "true" || k == "false" || k == "yes" || k == "no" {
				t.Fatalf("%s must use neutral keys, got %q", id, k)
			}
		}
	}
	if BaseQuestionID("evidence_relevant#12") != "evidence_relevant" || BaseQuestionID("route_time") != "route_time" {
		t.Fatal("BaseQuestionID")
	}
}

// batchStub answers every question with the first presented option at 0.8 and
// counts calls.
type batchStub struct{ calls int }

func (s *batchStub) Decide(_ context.Context, _ map[string]any, qs []Question) (map[string]Answer, error) {
	s.calls++
	out := make(map[string]Answer, len(qs))
	for _, q := range qs {
		p := map[string]float64{}
		for i, k := range q.OptionOrder {
			if i == 0 {
				p[k] = 0.8
			} else {
				p[k] = 0.2
			}
		}
		out[q.ID] = Answer{Probabilities: p, Source: AnswerSourceSystemOne, OptionOrder: q.OptionOrder}
	}
	return out, nil
}

func TestEmitBatch_AsksAllQuestionsInTwoCallsAndHarvests(t *testing.T) {
	c := &captureCollector{}
	stub := &batchStub{}
	r := NewRecorder(c, loggateway.NewNoop()).WithDecider(stub)
	ids := []string{InstanceID(QEvidenceRelevant, 0), InstanceID(QEvidenceRelevant, 1), QEvidenceEnough, QRouteTime, "no_such_question"}
	r.EmitBatch(context.Background(), BatchShadowEvent{
		CorrelationID: "rb-1",
		Kind:          BatchKindRecall,
		State:         map[string]any{"user_message": "我女儿钢琴课是哪天", "candidate_0": "女儿周二周四钢琴课", "candidate_1": "用户喜欢冰美式"},
		QuestionIDs:   ids,
		Incumbent: map[string]Incumbent{
			InstanceID(QEvidenceRelevant, 0): {Key: "relevant", Method: "prod_injected", Scores: map[string]float64{"relevant": 0.8}},
			QRouteTime:                       {Key: "no_time_order", Method: "prod_lexical"},
			"no_such_question":               {Key: "x", Method: "y"},
		},
		Live: map[string]any{"candidate_fact_ids": []string{"f-0", "f-1"}},
	})
	if stub.calls != 2 {
		t.Fatalf("a batch is one request per option order, got %d calls", stub.calls)
	}
	if len(c.recs) != 1 {
		t.Fatalf("want 1 record, got %d", len(c.recs))
	}
	rec := c.recs[0]
	if err := rec.Validate(); err != nil || rec.Category != decision.CategoryMemoryShadow || len(rec.Outcome) > 64 {
		t.Fatalf("bad batch record: %+v err=%v", rec, err)
	}
	items := decodeShadowItems(rec)
	if len(items) != 4 {
		t.Fatalf("unknown ids must be dropped, got %d items", len(items))
	}
	for _, it := range items {
		if it.JEV == nil || it.JEVReversed == nil {
			t.Fatalf("%s: both orders must be recorded", it.QuestionID)
		}
		if it.JEV.OptionOrder[0] == it.JEVReversed.OptionOrder[0] {
			t.Fatalf("%s: reversed order must differ", it.QuestionID)
		}
	}

	rows, stats := HarvestFromShadowRecords([]decision.Record{rec})
	if len(rows) != 1 || len(rows[0].Questions) != 2 {
		t.Fatalf("only questions with an incumbent become gold: rows=%+v", rows)
	}
	if _, ok := rows[0].State["candidate_1"]; ok {
		t.Fatalf("state must keep only slots of gold questions: %v", rows[0].State)
	}
	if stats.CountsByQuestion[QEvidenceRelevant] != 1 || stats.CountsByQuestion[QRouteTime] != 1 {
		t.Fatalf("counts per base question: %+v", stats.CountsByQuestion)
	}

	rep := BuildShadowReport([]decision.Record{rec})
	if q := rep.Questions[QEvidenceRelevant]; q == nil || q.Records != 2 || q.WithBothOrders != 2 {
		t.Fatalf("report must aggregate instances under the base: %+v", rep.Questions[QEvidenceRelevant])
	}
	if rep.ShadowRecords != 1 {
		t.Fatalf("one batch record, got %d", rep.ShadowRecords)
	}
}

func TestEmitBatch_DropsEmptyOrUnkeyed(t *testing.T) {
	r, c := newTestRecorder()
	r.EmitBatch(context.Background(), BatchShadowEvent{CorrelationID: "x", Kind: BatchKindRecall, QuestionIDs: []string{"nope"}})
	r.EmitBatch(context.Background(), BatchShadowEvent{Kind: BatchKindRecall, QuestionIDs: []string{QRouteTime}})
	r.EmitBatch(context.Background(), BatchShadowEvent{CorrelationID: "x", QuestionIDs: []string{QRouteTime}})
	if len(c.recs) != 0 {
		t.Fatalf("invalid batches must drop, got %d", len(c.recs))
	}
}

func TestCodingBatchCorrID_OrderIndependent(t *testing.T) {
	if CodingBatchCorrID([]string{"b", "a"}) != CodingBatchCorrID([]string{"a", "b"}) {
		t.Fatal("corr id must not depend on order")
	}
	if CodingBatchCorrID([]string{"a"}) == CodingBatchCorrID([]string{"a", "b"}) {
		t.Fatal("different sets must differ")
	}
}

func TestCodingShadowObserver_GateVerdictsAndOutcomeJoin(t *testing.T) {
	c := &captureCollector{}
	r := NewRecorder(c, loggateway.NewNoop()).WithDecider(&batchStub{})
	o := NewCodingShadowObserver(r)
	cands := []biz.CodingMemoryHit{
		{ID: "f-weak", Statement: "同名文件但另一个模块的空指针", Score: 0.4},
		{ID: "f-kept", Statement: "网易 IMAP 需先发 ID 命令", Score: 0.9},
	}
	cue := "- 网易 IMAP 需先发 ID 命令 [fact_id=f-kept]\n"
	o.ObserveCodingRecall(context.Background(), biz.CodingRecallRequest{Repo: "aranea", Prompt: "修复 163 邮箱收信失败", ErrorSignature: "Unsafe Login"}, cands, cands[1:], cue)
	if len(c.recs) != 1 {
		t.Fatalf("want one coding batch, got %d", len(c.recs))
	}
	items := decodeShadowItems(c.recs[0])
	verdicts := map[string]string{}
	for _, it := range items {
		verdicts[it.QuestionID] = it.Incumbent.Key
	}
	// Candidates are ordered by score: the kept one first.
	if verdicts["code_applicable#0"] != "applies" || verdicts["code_applicable#1"] != "not_applicable" {
		t.Fatalf("gate verdicts: %v", verdicts)
	}
	// A second task given the same memory stays a separate batch.
	o.ObserveCodingRecall(context.Background(), biz.CodingRecallRequest{Repo: "aranea", Prompt: "另一个任务：邮件同步卡住"}, cands, cands[1:], cue)
	o.ObserveCodingOutcome(context.Background(), biz.InjectedCodingFactIDs(cue), true)
	rows, stats := HarvestFromShadowRecords(c.recs)
	if len(rows) != 2 {
		t.Fatalf("two tasks must not merge into one row, got %d", len(rows))
	}
	if stats.RowsWithOutcome != 2 {
		t.Fatalf("the outcome joins every batch carrying its injected set: %+v", stats)
	}
	if rep := BuildShadowReport(c.recs); rep.Questions[QCodeApplicable].WithOutcome != 2 {
		t.Fatalf("report must count alias-joined outcomes: %+v", rep.Questions[QCodeApplicable])
	}
	if NewCodingShadowObserver(NewRecorder(nil, nil)) != nil {
		t.Fatal("disabled recorder, no observer")
	}
}

func TestAdjudicationObserver_PairBatchIncumbents(t *testing.T) {
	c := &captureCollector{}
	r := NewRecorder(c, loggateway.NewNoop()).WithDecider(&batchStub{})
	o := NewFactAdjudicationShadowObserver(r)
	item := biz.FactAdjudicationItem{
		Candidate: biz.FactWriteCandidate{Statement: "用户早上改喝冰美式", FactKind: "preference"},
		Neighbors: []biz.FactAdjudicationNeighbor{
			{FactID: "n-0", Statement: "用户早上喝燕麦拿铁"},
			{FactID: "n-1", Statement: "用户对花生过敏"},
		},
	}
	o.ObserveFactAdjudication(context.Background(), item, biz.FactWriteDecision{Operation: biz.FactWriteOpUpdate, TargetFactID: "n-0", Adjudicated: true})
	var batch *decision.Record
	for i := range c.recs {
		if strings.HasPrefix(c.recs[i].Outcome, "b=pair_batch") {
			batch = &c.recs[i]
		}
	}
	if batch == nil {
		t.Fatalf("pair batch missing among %d records", len(c.recs))
	}
	verdicts := map[string]string{}
	for _, it := range decodeShadowItems(*batch) {
		if it.Incumbent != nil {
			verdicts[it.QuestionID] = it.Incumbent.Key
		}
	}
	if verdicts["fact_supersedes#0"] != "replaces" || verdicts["fact_duplicate#0"] != "different_info" {
		t.Fatalf("target pair verdicts: %v", verdicts)
	}
	if _, ok := verdicts["fact_supersedes#1"]; ok {
		t.Fatalf("an update says nothing about non-target neighbors: %v", verdicts)
	}
}
