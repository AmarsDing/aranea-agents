package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"aranea-agents/internal/decide"
)

func TestNormalizeBound(t *testing.T) {
	cases := map[string]string{
		"":                          "",
		"2026-12-08":                "2026-12-08T00:00:00Z",
		"2026-12-08T08:00:00+08:00": "2026-12-08T00:00:00Z",
	}
	for in, want := range cases {
		got, err := normalizeBound(in)
		if err != nil || got != want {
			t.Fatalf("normalizeBound(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := normalizeBound("yesterday"); err == nil {
		t.Fatal("garbage must fail")
	}
}

func TestMergeTemperature_BindsEpochAndRefusesMixing(t *testing.T) {
	p := filepath.Join(t.TempDir(), "temps.json")
	if err := os.WriteFile(p, []byte(`{"choice:2":1.3}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := mergeTemperature(p, "gen-a", "q:recall_need", 2.0); err != nil {
		t.Fatalf("upgrading a legacy file: %v", err)
	}
	b, _ := os.ReadFile(p)
	cf, err := decide.ParseCalibration(b)
	if err != nil || cf.Epoch != "gen-a" || cf.Temperatures["choice:2"] != 1.3 || cf.Temperatures["q:recall_need"] != 2.0 {
		t.Fatalf("merged file: %+v err=%v", cf, err)
	}
	if err := mergeTemperature(p, "gen-b", "q:recall_need", 3.0); err == nil {
		t.Fatal("a file fitted on gen-a must not take gen-b temperatures")
	}
}

func TestLabelRow_MajorityVoteAndIncumbents(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		// Votes: time_order twice, no_time_order once; route_list always not_list.
		answer := `{"route_time": "time_order", "route_list": "not_list"}`
		if calls%3 == 2 {
			answer = "好的：\n```json\n{\"route_time\": \"no_time_order\", \"route_list\": \"not_list\"}\n```"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": answer}}}})
	}))
	defer srv.Close()
	tch := &teacher{base: srv.URL, model: "m", temp: 0.7, client: srv.Client()}
	row := evalRow{ID: "r1", State: map[string]any{"user_message": "按时间顺序说说我去年换工作的经历"}, Questions: []string{"route_time", "route_list"}}
	got, err := labelRow(tch, row, 3, 0.66)
	if err != nil {
		t.Fatal(err)
	}
	if got.Gold["route_time"] != "time_order" || got.Gold["route_list"] != "not_list" {
		t.Fatalf("gold: %v", got.Gold)
	}
	if p := got.TeacherProbs["route_time"]["time_order"]; p < 0.66 || p > 0.67 {
		t.Fatalf("vote share: %v", got.TeacherProbs)
	}
	if got.Incumbent["route_time"] != "time_order" {
		t.Fatalf("lexical incumbent must be filled: %v", got.Incumbent)
	}
	// A split vote below the agreement bar yields no gold.
	got2, _ := labelRow(tch, row, 3, 0.9)
	if _, ok := got2.Gold["route_time"]; ok {
		t.Fatalf("2/3 agreement must not pass a 0.9 bar: %v", got2.Gold)
	}
}
