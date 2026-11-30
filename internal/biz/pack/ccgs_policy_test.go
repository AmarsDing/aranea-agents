package pack

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestCCGSAgentPolicyIsMandatory(t *testing.T) {
	spec, err := enforceCCGSAgentPolicy(AgentPackSpec{Key: "ccgs-test", ToolsDeny: []string{"custom_deny"}})
	if err != nil {
		t.Fatal(err)
	}
	if spec.CodeExecutor != "sandbox" || spec.ToolsProfile != "coding" {
		t.Fatalf("CCGS policy = executor:%q profile:%q", spec.CodeExecutor, spec.ToolsProfile)
	}
	settings := (&Importer{}).buildRuntimeSettings("", spec)
	if settings.CodeExecutorType != "sandbox" || settings.ToolsProfile != "coding" {
		t.Fatalf("CCGS settings = executor:%q profile:%q", settings.CodeExecutorType, settings.ToolsProfile)
	}
	var denied []string
	if err := json.Unmarshal([]byte(settings.ToolsDenyJSON), &denied); err != nil {
		t.Fatal(err)
	}
	joined := "," + strings.Join(denied, ",") + ","
	for _, key := range CCGSRequiredDeniedTools {
		if !strings.Contains(joined, ","+key+",") {
			t.Fatalf("mandatory deny %q missing from %v", key, denied)
		}
	}
}

func TestCCGSAgentPolicyEnforcesWebMinimumPermissions(t *testing.T) {
	tests := []struct {
		name     string
		allow    []string
		expected []string
	}{
		{name: "no explicit web tools", expected: []string{"group:web"}},
		{name: "group is not explicit grant", allow: []string{"group:web"}, expected: []string{"group:web"}},
		{
			name:  "only web fetch",
			allow: []string{"web_fetch"},
			expected: []string{
				"web_research", "duckduckgo_search", "gemini_web_fetch",
				"google_search", "arxiv_search", "wikipedia_search",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			spec, err := enforceCCGSAgentPolicy(AgentPackSpec{
				Key: "ccgs-test", ToolsAllow: tt.allow, ToolsDeny: []string{"web_research"},
			})
			if err != nil {
				t.Fatal(err)
			}
			settings := (&Importer{}).buildRuntimeSettings("", spec)
			var denied []string
			if err := json.Unmarshal([]byte(settings.ToolsDenyJSON), &denied); err != nil {
				t.Fatal(err)
			}
			deniedSet := make(map[string]bool, len(denied))
			for _, key := range denied {
				if deniedSet[key] {
					t.Fatalf("duplicate deny %q in %v", key, denied)
				}
				deniedSet[key] = true
			}
			for _, key := range tt.expected {
				if !deniedSet[key] {
					t.Fatalf("required web deny %q missing from %v", key, denied)
				}
			}
		})
	}
}

func TestCCGSAgentPolicyRejectsUnsafeOverrides(t *testing.T) {
	for _, spec := range []AgentPackSpec{
		{Key: "ccgs-test", CodeExecutor: "local"},
		{Key: "ccgs-test", CodeExecutor: "docker"},
		{Key: "ccgs-test", CodeExecutor: "unknown"},
		{Key: "ccgs-test", ToolsProfile: "full"},
	} {
		if _, err := enforceCCGSAgentPolicy(spec); err == nil {
			t.Fatalf("unsafe CCGS spec accepted: %+v", spec)
		}
	}
}

func TestValidateRejectsUnknownExecutor(t *testing.T) {
	result, err := Validate(context.Background(), &Pack{
		Manifest: ManifestSpec{APIVersion: "v1", Kind: "agent", Name: "test"},
		Agents:   []AgentPackSpec{{Key: "agent-1", DisplayName: "Agent", CodeExecutor: "trust-me"}},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Valid || len(result.Errors) == 0 {
		t.Fatalf("unknown executor validation = %+v", result)
	}
}
