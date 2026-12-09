package decide

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// The decision model is sensitive to the order options are presented in, so the
// wire request must preserve an explicit OptionOrder instead of Go's sorted map
// order. Answers from the native route must be marked as real probabilities.
func TestHTTPDecider_SystemOneHonorsOptionOrderAndMarksSource(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var bodies []string
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/systemone", func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, string(raw))
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"answers": map[string]any{
			"recall_need": map[string]any{
				"probabilities": map[string]float64{"recall": 0.2, "no_recall": 0.8},
				"confidence":    0.28,
			},
		}})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	d := &HTTPDecider{base: srv.URL, model: "m", backend: "b", client: srv.Client()}

	q, _ := QuestionDef(RecallNeedQuestionID)
	state := map[string]any{"user_message": "你好"}

	// Default: historical sorted order (no_recall before recall).
	ans, err := d.Decide(context.Background(), state, []Question{q})
	if err != nil {
		t.Fatal(err)
	}
	if got := ans[RecallNeedQuestionID].Source; got != AnswerSourceSystemOne {
		t.Fatalf("source = %q, want %q", got, AnswerSourceSystemOne)
	}

	q.OptionOrder = []string{"recall", "no_recall"}
	if _, err := d.Decide(context.Background(), state, []Question{q}); err != nil {
		t.Fatal(err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 2 {
		t.Fatalf("want 2 requests, got %d", len(bodies))
	}
	if i, j := strings.Index(bodies[0], `"no_recall"`), strings.Index(bodies[0], `"recall"`); i < 0 || j < 0 || i > j {
		t.Fatalf("default order must stay sorted (no_recall first): %s", bodies[0])
	}
	if i, j := strings.Index(bodies[1], `"recall"`), strings.Index(bodies[1], `"no_recall"`); i < 0 || j < 0 || i > j {
		t.Fatalf("explicit OptionOrder must put recall first: %s", bodies[1])
	}
	// The wire body must stay valid JSON with the full contract fields.
	var parsed struct {
		Questions []struct {
			ID       string            `json:"id"`
			Type     string            `json:"type"`
			Criteria map[string]string `json:"criteria"`
			Slots    []string          `json:"slots"`
		} `json:"questions"`
	}
	if err := json.Unmarshal([]byte(bodies[1]), &parsed); err != nil {
		t.Fatalf("ordered body is not valid JSON: %v", err)
	}
	if len(parsed.Questions) != 1 || parsed.Questions[0].ID != RecallNeedQuestionID || len(parsed.Questions[0].Criteria) != 2 || len(parsed.Questions[0].Slots) != 1 {
		t.Fatalf("contract fields lost: %+v", parsed.Questions)
	}
}

func TestHTTPDecider_InvalidOptionOrderFallsBackToSorted(t *testing.T) {
	t.Parallel()
	crit := map[string]string{"b": "B", "a": "A"}
	for _, bad := range [][]string{{"a"}, {"a", "a"}, {"a", "zzz"}, {"a", "b", "c"}} {
		got := optionKeys(Question{Criteria: crit, OptionOrder: bad}, crit)
		if len(got) != 2 || got[0] != "a" || got[1] != "b" {
			t.Fatalf("order %v must fall back to sorted, got %v", bad, got)
		}
	}
	if got := optionKeys(Question{OptionOrder: []string{"b", "a"}}, crit); got[0] != "b" || got[1] != "a" {
		t.Fatalf("valid permutation must be honored, got %v", got)
	}
}

func TestHTTPDecider_LetteredFallbackMarkedSynthetic(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/systemone", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "not implemented", http.StatusNotImplemented)
	})
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"A"}}]}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	d := &HTTPDecider{base: srv.URL, model: "m", backend: "b", client: srv.Client()}
	q, _ := QuestionDef(RecallNeedQuestionID)
	q.OptionOrder = []string{"recall", "no_recall"}
	ans, err := d.Decide(context.Background(), map[string]any{"user_message": "你好"}, []Question{q})
	if err != nil {
		t.Fatal(err)
	}
	got := ans[RecallNeedQuestionID]
	if got.Source != AnswerSourceLettered {
		t.Fatalf("lettered fallback must be marked synthetic, got %q", got.Source)
	}
	// Letter A maps to the first presented option, i.e. the explicit order.
	if got.Probabilities["recall"] < 0.9 {
		t.Fatalf("letter must map through OptionOrder: %#v", got.Probabilities)
	}
}

func TestHTTPDecider_PerQuestionTemperatureOverridesBucket(t *testing.T) {
	t.Parallel()
	raw := map[string]float64{"recall": 0.02, "no_recall": 0.98}
	q, _ := QuestionDef(RecallNeedQuestionID)

	keys2 := []string{"no_recall", "recall"}
	bucketOnly := (&HTTPDecider{}).WithTemperatures(map[string]float64{"choice:2": 1.0})
	a := bucketOnly.finalizeAnswer(Answer{Probabilities: raw, Confidence: 0.86}, q, keys2, 1)
	if a.Probabilities["no_recall"] < 0.97 {
		t.Fatalf("T=1 must leave probabilities unchanged: %#v", a.Probabilities)
	}

	perQuestion := (&HTTPDecider{}).WithTemperatures(map[string]float64{
		"choice:2":                            1.0,
		TempQuestionKey(RecallNeedQuestionID): 3.0,
	})
	b := perQuestion.finalizeAnswer(Answer{Probabilities: raw, Confidence: 0.86}, q, keys2, 1)
	if b.Probabilities["no_recall"] >= a.Probabilities["no_recall"] {
		t.Fatalf("per-question temperature must soften the distribution: bucket=%v perQ=%v", a.Probabilities, b.Probabilities)
	}

	// Other 2-option questions keep using the bucket temperature.
	other, _ := QuestionDef("forget_gate")
	c := perQuestion.finalizeAnswer(Answer{Probabilities: map[string]float64{"erase": 0.02, "retain": 0.98}, Confidence: 0.86}, other, []string{"erase", "retain"}, 1)
	if c.Probabilities["retain"] < 0.97 {
		t.Fatalf("unrelated question must not inherit recall_need temperature: %#v", c.Probabilities)
	}
}

func TestHTTPDecider_CalibrationBoundToServedGeneration(t *testing.T) {
	t.Parallel()
	raw := map[string]float64{"recall": 0.02, "no_recall": 0.98}
	q, _ := QuestionDef(RecallNeedQuestionID)
	keys := []string{"recall", "no_recall"}
	temps := map[string]float64{TempQuestionKey(RecallNeedQuestionID): 3.0}

	// Bound temperature, same generation served: applied and marked calibrated.
	d := (&HTTPDecider{epoch: "gen-a"}).WithCalibration("gen-a", temps)
	got := d.finalizeAnswer(Answer{Probabilities: raw, Source: AnswerSourceSystemOne, Epoch: "gen-a"}, q, keys, 1)
	if !got.Calibrated || got.Probabilities["no_recall"] > 0.9 {
		t.Fatalf("bound temperature on its own generation must calibrate: %+v", got)
	}
	if len(got.OptionOrder) != 2 || got.OptionOrder[0] != "recall" {
		t.Fatalf("answer must record the presented option order: %v", got.OptionOrder)
	}

	// Server reports another generation than configured: nothing applied.
	swapped := d.finalizeAnswer(Answer{Probabilities: raw, Source: AnswerSourceSystemOne, Epoch: "gen-b"}, q, keys, 1)
	if swapped.Calibrated || swapped.Probabilities["no_recall"] < 0.97 || swapped.Epoch != "gen-b" {
		t.Fatalf("temperatures fitted on gen-a must not touch gen-b answers: %+v", swapped)
	}

	// Unbound (legacy) temperature rescales but never claims calibration.
	legacy := (&HTTPDecider{epoch: "gen-a"}).WithTemperatures(temps)
	l := legacy.finalizeAnswer(Answer{Probabilities: raw, Source: AnswerSourceSystemOne, Epoch: "gen-a"}, q, keys, 1)
	if l.Calibrated || l.Probabilities["no_recall"] > 0.9 {
		t.Fatalf("legacy temperatures rescale but must not mark calibrated: %+v", l)
	}

	// Lettered fallback is never calibrated.
	let := d.finalizeAnswer(Answer{Probabilities: raw, Source: AnswerSourceLettered}, q, keys, 1)
	if let.Calibrated {
		t.Fatalf("lettered answers must never be calibrated: %+v", let)
	}
}

func TestParseCalibration_BoundAndLegacy(t *testing.T) {
	t.Parallel()
	bound, err := ParseCalibration([]byte(`{"epoch":"gen-a","temperatures":{"q:recall_need":2.5}}`))
	if err != nil || bound.Epoch != "gen-a" || bound.Temperatures["q:recall_need"] != 2.5 {
		t.Fatalf("bound format: %+v err=%v", bound, err)
	}
	legacy, err := ParseCalibration([]byte(`{"q:recall_need":5.9}`))
	if err != nil || legacy.Epoch != "" || legacy.Temperatures["q:recall_need"] != 5.9 {
		t.Fatalf("legacy format: %+v err=%v", legacy, err)
	}
	if _, err := ParseCalibration([]byte(`not json`)); err == nil {
		t.Fatal("garbage must fail")
	}
}

func TestCalibrationConfiguredFor_RequiresMatchingEpoch(t *testing.T) {
	t.Setenv(envJEVEpoch, "gen-a")
	t.Setenv(envJEVTempsJSON, `{"q:recall_need":1.8}`)
	if CalibrationConfiguredFor(RecallNeedQuestionID) {
		t.Fatal("unbound legacy temperatures must not count as calibration")
	}
	t.Setenv(envJEVTempsJSON, `{"epoch":"gen-b","temperatures":{"q:recall_need":1.8}}`)
	if CalibrationConfiguredFor(RecallNeedQuestionID) {
		t.Fatal("temperatures fitted on another generation must not count")
	}
	t.Setenv(envJEVTempsJSON, `{"epoch":"gen-a","temperatures":{"q:recall_need":1.8}}`)
	if !CalibrationConfiguredFor(RecallNeedQuestionID) {
		t.Fatal("bound per-question temperature on the configured generation must count")
	}
	if CalibrationConfiguredFor("consolidation_adjudicate") {
		t.Fatal("another question's temperature must not count")
	}
}
