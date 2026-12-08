package service

import (
	"testing"

	"aranea-agents/internal/biz"
)

func TestResolveAgentTurnProviderModel(t *testing.T) {
	cases := []struct {
		name     string
		optProv  string
		optMod   string
		ag       biz.Agent
		sess     biz.Session
		wantProv string
		wantMod  string
	}{
		{
			name:     "explicit request override wins over agent and session",
			optProv:  "openai",
			optMod:   "gpt-4.1",
			ag:       biz.Agent{Provider: "qwen", Model: "qwen-max"},
			sess:     biz.Session{DefaultProvider: "deepseek", DefaultModel: "deepseek-v4-flash"},
			wantProv: "openai",
			wantMod:  "gpt-4.1",
		},
		{
			name:     "agent configured model wins over stale session default",
			optProv:  "",
			optMod:   "",
			ag:       biz.Agent{Provider: "qwen", Model: "qwen-max"},
			sess:     biz.Session{DefaultProvider: "deepseek", DefaultModel: "deepseek-v4-flash"},
			wantProv: "qwen",
			wantMod:  "qwen-max",
		},
		{
			name:     "falls back to session default when agent has no model configured",
			optProv:  "",
			optMod:   "",
			ag:       biz.Agent{},
			sess:     biz.Session{DefaultProvider: "deepseek", DefaultModel: "deepseek-v4-flash"},
			wantProv: "deepseek",
			wantMod:  "deepseek-v4-flash",
		},
		{
			name:     "returns empty when neither request, agent nor session specifies model",
			optProv:  "",
			optMod:   "",
			ag:       biz.Agent{},
			sess:     biz.Session{},
			wantProv: "",
			wantMod:  "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotProv, gotMod := resolveAgentTurnProviderModel(tc.optProv, tc.optMod, tc.ag, tc.sess)
			if gotProv != tc.wantProv || gotMod != tc.wantMod {
				t.Fatalf("resolveAgentTurnProviderModel() = (%q, %q), want (%q, %q)",
					gotProv, gotMod, tc.wantProv, tc.wantMod)
			}
		})
	}
}
