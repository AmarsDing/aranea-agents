package biz

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"aranea-agents/pkg/loggateway"
)

type ccgsPolicyRepo struct {
	stubAgentRepoExt
	settings AgentRuntimeSettings
}

func (r *ccgsPolicyRepo) GetAgentRuntimeSettings(_ context.Context, id string) (AgentRuntimeSettings, error) {
	if id != r.agent.ID {
		return AgentRuntimeSettings{}, ErrNotFound
	}
	return r.settings, nil
}

func (r *ccgsPolicyRepo) UpsertAgentRuntimeSettings(_ context.Context, settings AgentRuntimeSettings) (AgentRuntimeSettings, error) {
	r.settings = settings
	return settings, nil
}

func assertCCGSSettings(t *testing.T, settings AgentRuntimeSettings) {
	t.Helper()
	if settings.CodeExecutorType != "sandbox" {
		t.Fatalf("CodeExecutorType = %q, want sandbox", settings.CodeExecutorType)
	}
	if settings.ToolsProfile != "coding" {
		t.Fatalf("ToolsProfile = %q, want coding", settings.ToolsProfile)
	}
	var deny []string
	if err := json.Unmarshal([]byte(settings.ToolsDenyJSON), &deny); err != nil {
		t.Fatalf("parse ToolsDenyJSON: %v", err)
	}
	got := make(map[string]bool, len(deny))
	for _, key := range deny {
		got[key] = true
	}
	for _, key := range CCGSRequiredDeniedTools {
		if !got[key] {
			t.Errorf("mandatory deny %q is missing from %v", key, deny)
		}
	}
}

func TestAgentUsecaseUpdate_CCGSPolicyCannotBeWeakened(t *testing.T) {
	repo := &ccgsPolicyRepo{
		stubAgentRepoExt: stubAgentRepoExt{
			stubAgentRepo: stubAgentRepo{agent: Agent{
				ID:         "ccgs-agent",
				AgentKey:   "ccgs-gameplay-programmer",
				Status:     "active",
				AgentKind:  AgentKindLLM,
				ConfigJSON: EmbedAgentKindInConfigJSON("{}", AgentKindLLM, nil, loggateway.NewNoop()),
			}},
		},
		settings: withSettingDefaults(AgentRuntimeSettings{
			AgentID:          "ccgs-agent",
			ToolsEnabled:     true,
			ToolsProfile:     "coding",
			ToolsAllowJSON:   `["web_fetch"]`,
			ToolsDenyJSON:    `[]`,
			CodeExecutorType: "sandbox",
		}),
	}
	uc := NewAgentUsecase(AgentUsecaseDeps{
		Reader: repo, Writer: repo, Settings: repo, Files: repo, Position: repo, Tx: repo, Lg: loggateway.NewNoop(),
	})
	_, err := uc.Update(context.Background(), "ccgs-agent", Agent{
		Settings: &AgentRuntimeSettings{
			ToolsEnabled:     true,
			ToolsProfile:     "full",
			ToolsAllowJSON:   `["group:web"]`,
			ToolsDenyJSON:    `[]`,
			CodeExecutorType: "local",
		},
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	assertCCGSSettings(t, repo.settings)
	if !strings.Contains(repo.settings.ToolsDenyJSON, "group:web") {
		t.Fatalf("group:web allow must not escape CCGS web denials: %s", repo.settings.ToolsDenyJSON)
	}
}

func TestAssembleHydrated_RepairsTamperedCCGSSettings(t *testing.T) {
	uc := &AgentUsecase{lg: loggateway.NewNoop()}
	settings := withSettingDefaults(AgentRuntimeSettings{
		AgentID:          "ccgs-agent",
		ToolsEnabled:     true,
		ToolsProfile:     "full",
		ToolsAllowJSON:   `["web_fetch"]`,
		ToolsDenyJSON:    `[]`,
		CodeExecutorType: "local",
	})
	got, err := uc.assembleHydrated(Agent{ID: "ccgs-agent", AgentKey: "ccgs-qa-tester"}, settings, defaultPromptFiles())
	if err != nil {
		t.Fatalf("assembleHydrated: %v", err)
	}
	if got.Settings == nil {
		t.Fatal("hydrated settings are nil")
	}
	assertCCGSSettings(t, *got.Settings)
}
