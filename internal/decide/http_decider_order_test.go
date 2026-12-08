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

	bucketOnly := (&HTTPDecider{}).WithTemperatures(map[string]float64{"choice:2": 1.0})
	a := bucketOnly.finalizeAnswer(Answer{Probabilities: raw, Confidence: 0.86}, q, 2, 1)
	if a.Probabilities["no_recall"] < 0.97 {
		t.Fatalf("T=1 must leave probabilities unchanged: %#v", a.Probabilities)
	}

	perQuestion := (&HTTPDecider{}).WithTemperatures(map[string]float64{
		"choice:2":                            1.0,
		TempQuestionKey(RecallNeedQuestionID): 3.0,
	})
	b := perQuestion.finalizeAnswer(Answer{Probabilities: raw, Confidence: 0.86}, q, 2, 1)
	if b.Probabilities["no_recall"] >= a.Probabilities["no_recall"] {
		t.Fatalf("per-question temperature must soften the distribution: bucket=%v perQ=%v", a.Probabilities, b.Probabilities)
	}

	// Other 2-option questions keep using the bucket temperature.
	other, _ := QuestionDef("forget_gate")
	c := perQuestion.finalizeAnswer(Answer{Probabilities: map[string]float64{"erase": 0.02, "retain": 0.98}, Confidence: 0.86}, other, 2, 1)
	if c.Probabilities["retain"] < 0.97 {
		t.Fatalf("unrelated question must not inherit recall_need temperature: %#v", c.Probabilities)
	}
}
