package pack

import (
	"fmt"
	"strings"

	"aranea-agents/internal/biz"
)

var CCGSRequiredDeniedTools = biz.CCGSRequiredDeniedTools

func IsCCGSAgentKey(key string) bool {
	return biz.IsCCGSAgentKey(key)
}

func enforceCCGSAgentPolicy(spec AgentPackSpec) (AgentPackSpec, error) {
	if !IsCCGSAgentKey(spec.Key) {
		return spec, nil
	}
	if err := validateAgentExecutor(spec.CodeExecutor); err != nil {
		return AgentPackSpec{}, fmt.Errorf("agent %s: %w", spec.Key, err)
	}
	if spec.CodeExecutor != "" && spec.CodeExecutor != "sandbox" {
		return AgentPackSpec{}, fmt.Errorf("agent %s: CCGS code_executor must be sandbox", spec.Key)
	}
	if spec.ToolsProfile != "" && spec.ToolsProfile != "coding" {
		return AgentPackSpec{}, fmt.Errorf("agent %s: CCGS tools_profile must be coding", spec.Key)
	}
	spec.CodeExecutor = "sandbox"
	spec.ToolsProfile = "coding"
	deny := append([]string(nil), spec.ToolsDeny...)
	required := append(append([]string{}, CCGSRequiredDeniedTools...), biz.CCGSWebDenials(spec.ToolsAllow)...)
	seen := make(map[string]struct{}, len(deny)+len(required))
	for _, key := range deny {
		seen[key] = struct{}{}
	}
	for _, key := range required {
		if _, ok := seen[key]; ok {
			continue
		}
		deny = append(deny, key)
		seen[key] = struct{}{}
	}
	spec.ToolsDeny = deny
	return spec, nil
}

func validateAgentExecutor(raw string) error {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "auto", "local", "docker", "e2b", "container", "sandbox":
		return nil
	default:
		return fmt.Errorf("unsupported code_executor %q", raw)
	}
}
