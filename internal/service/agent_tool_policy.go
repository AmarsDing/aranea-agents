package service

import (
	"context"
	"encoding/json"
	"strings"

	v1 "aranea-agents/api/kratos/agent/v1"
	chatagent "aranea-agents/internal/agent"
	"aranea-agents/internal/biz"
	biztool "aranea-agents/internal/biz/tool"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/auth"
)

func callerHasToolExecPrivilege(ctx context.Context) bool {
	claims, ok := auth.FromContext(ctx)
	if !ok || claims == nil {
		return true // internal / system / unit-test callers without HTTP JWT claims
	}
	return claims.HasRole("superadmin") || claims.HasAdminAccess() || claims.HasPermission("tool.exec")
}

func isPrivilegedToolKey(key string) bool {
	check := func(raw string) bool {
		k := strings.ToLower(strings.TrimSpace(raw))
		switch k {
		case "shell", "shell_exec", "exec_command", "claude_code", "group:runtime", "group:cli_admin", "group:computeruse":
			return true
		}
		return strings.HasPrefix(k, "cli_admin_") || strings.HasPrefix(k, "computer_use_")
	}
	if check(key) {
		return true
	}
	norm := biztool.NormalizeToolPolicyKey(key)
	return norm != key && check(norm)
}

// assertAgentPrivilegedInput enforces tool.exec privilege checks on both
// structured Settings and legacy config_json payloads (when Settings is nil).
func assertAgentPrivilegedInput(ctx context.Context, a biz.Agent) error {
	if callerHasToolExecPrivilege(ctx) {
		return nil
	}
	if a.Settings != nil {
		return assertAgentPrivilegedSettings(ctx, a.Settings)
	}
	raw := strings.TrimSpace(a.ConfigJSON)
	if raw == "" || raw == "{}" {
		return nil
	}
	var legacy struct {
		CodeExecutorType string `json:"code_executor_type"`
		Tools            struct {
			Profile string   `json:"profile"`
			Allow   []string `json:"allow"`
		} `json:"tools"`
		RalphLoop struct {
			VerifyCommand string `json:"verify_command"`
			VerifyWorkDir string `json:"verify_work_dir"`
		} `json:"ralph_loop"`
	}
	if err := json.Unmarshal([]byte(raw), &legacy); err != nil {
		return nil
	}
	allowBytes, _ := json.Marshal(legacy.Tools.Allow)
	return assertAgentPrivilegedSettings(ctx, &biz.AgentRuntimeSettings{
		CodeExecutorType:       legacy.CodeExecutorType,
		ToolsProfile:           legacy.Tools.Profile,
		ToolsAllowJSON:         string(allowBytes),
		RalphLoopVerifyCommand: legacy.RalphLoop.VerifyCommand,
		RalphLoopVerifyWorkDir: legacy.RalphLoop.VerifyWorkDir,
	})
}

func assertAgentPrivilegedSettings(ctx context.Context, s *biz.AgentRuntimeSettings) error {
	if s == nil || callerHasToolExecPrivilege(ctx) {
		return nil
	}
	if strings.TrimSpace(s.RalphLoopVerifyCommand) != "" || strings.TrimSpace(s.RalphLoopVerifyWorkDir) != "" {
		return apierror.Forbidden(apierror.DomainAgent, "permission tool.exec is required to configure ralph_loop verify command or workdir")
	}
	if strings.EqualFold(strings.TrimSpace(s.CodeExecutorType), "local") {
		return apierror.Forbidden(apierror.DomainAgent, "permission tool.exec is required to configure local code executor")
	}
	if biz.CanonicalToolProfile(s.ToolsProfile) == "full" {
		return apierror.Forbidden(apierror.DomainAgent, "permission tool.exec is required to assign full tools profile")
	}
	if raw := strings.TrimSpace(s.ToolsAllowJSON); raw != "" && raw != "[]" && raw != "null" {
		var allow []string
		if err := json.Unmarshal([]byte(raw), &allow); err == nil {
			for _, k := range allow {
				if isPrivilegedToolKey(k) {
					return apierror.Forbidden(apierror.DomainAgent, "permission tool.exec is required to allow privileged tool: "+k)
				}
			}
		}
	}
	return nil
}

func assertAgentToolPolicyPrivileged(ctx context.Context, in biz.AgentToolPolicyInput) error {
	if callerHasToolExecPrivilege(ctx) {
		return nil
	}
	if biz.CanonicalToolProfile(in.Profile) == "full" {
		return apierror.Forbidden(apierror.DomainAgent, "permission tool.exec is required to assign full tools profile")
	}
	for _, k := range in.Allow {
		if isPrivilegedToolKey(k) {
			return apierror.Forbidden(apierror.DomainAgent, "permission tool.exec is required to allow privileged tool: "+k)
		}
	}
	return nil
}

// GetAgentEffectiveTools implements GET /v1/agents/{agent_id}/tools/effective.
func (s *AgentService) GetAgentEffectiveTools(ctx context.Context, req *v1.GetAgentEffectiveToolsRequest) (*v1.AgentEffectiveToolsView, error) {
	if err := s.assertAgentAccess(ctx, req.GetAgentId()); err != nil {
		return nil, err
	}
	out, err := s.uc.GetEffectiveTools(ctx, req.GetAgentId())
	if err != nil {
		if apierror.IsCode(err, apierror.CodeNotFound) {
			return nil, apierror.NotFound(apierror.DomainAgent, "agent not found")
		}
		return nil, err
	}
	return bizEffectiveToolsToProto(out), nil
}

// UpdateAgentToolPolicy implements PUT /v1/agents/{agent_id}/tools/policy.
func (s *AgentService) UpdateAgentToolPolicy(ctx context.Context, req *v1.UpdateAgentToolPolicyRequest) (*v1.AgentEffectiveToolsView, error) {
	if err := s.assertAgentMutateAccess(ctx, req.GetAgentId()); err != nil {
		return nil, err
	}
	in := biz.AgentToolPolicyInput{
		ToolsEnabled: req.GetToolsEnabled(),
		Profile:      req.GetProfile(),
		Allow:        req.GetAllow(),
		Deny:         req.GetDeny(),
	}
	if req.ExecutionTimeoutSec != nil {
		sec := req.GetExecutionTimeoutSec()
		in.ExecutionTimeoutSec = &sec
	}
	if err := assertAgentToolPolicyPrivileged(ctx, in); err != nil {
		return nil, err
	}
	out, change, err := s.uc.UpdateAgentToolPolicy(ctx, req.GetAgentId(), in)
	if err != nil {
		if apierror.IsCode(err, apierror.CodeNotFound) {
			return nil, apierror.NotFound(apierror.DomainAgent, "agent not found")
		}
		return nil, err
	}
	// P1-2：按变更分类决定失效策略——装配字段变化才重建；仅 resolver 化策略
	// 字段（timeout）变化时同步 resolver 即可，缓存 agent 零重建，新调用立即
	// 生效。两者同时变化时先 Set resolver（当前在途 agent 即生效），invalidate
	// 照旧（重建后 resolver 值与指纹语义一致）。
	if change.PolicyChanged {
		chatagent.SetToolExecutionTimeout(req.GetAgentId(), change.NewExecutionTimeoutSec)
	}
	if change.StructureChanged {
		invalidateAgentBuildCache(req.GetAgentId())
	}
	return bizEffectiveToolsToProto(out), nil
}
