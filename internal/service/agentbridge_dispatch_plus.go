package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"aranea-agents/internal/agent"
	"aranea-agents/internal/biz/agentbridge"
	"aranea-agents/internal/biz/fleet"
	"aranea-agents/internal/biz/office"
	"aranea-agents/internal/biz/sessionimport"
	"aranea-agents/internal/tools/codingbridge"
	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/loggateway"

	"github.com/google/uuid"
)

// 精灵把编码活派给编码工具（设计：2026-12-08 精灵派活与接着做）：
//   - 可派对象：已登记的编码工具 + 此刻能否直接干活、额度节奏、手上任务数、权限档位；
//   - 不指定工具时服务端按这些事实挑一个，并把理由写进任务过程；
//   - 精灵的派单带请求号（会话 + 工具调用 ID），重试不重复派；并登记到工作台交办；
//   - 确认卡上可以改选工具 / 项目（批准时按改选执行）；
//   - 任务结束后可以接着做：同工具继续、换工具接手、从某个检查点重来——都是新任务，
//     工作树从原任务的快照起步，原任务不动。

// autoRoutePreference 是条件相同时的先后（原 03 P0 ② 分工表）。
var autoRoutePreference = []string{"codex", "claude_code", "claude-code", "claude", "codebuddy", "deepseek", "grok"}

// codingOfficeTool 是精灵派活解析会话属主、登记交办用的窄口（ProvideOfficeMailTool 装配时登记）。
// 不进 wire 图：与 SetFleetBridge 同例，cmd/admin 的 wire 生成存在既有漂移。
var codingOfficeTool atomic.Pointer[officeMailTool]

// DispatchTarget 是一个可派的编码工具在此刻的状况。
type DispatchTarget struct {
	agentbridge.RouteCandidate
	PresetID       string
	Model          string
	Effort         string
	PermissionMode string // manual / auto_edit / full
	// PermissionModes 是这个工具这次能选的档位
	PermissionModes []string
}

// dispatchTargets 汇总可派对象。只读缓存与登记，不现跑 CLI。
func (s *AgentBridgeService) dispatchTargets(ctx context.Context, ws string) ([]DispatchTarget, error) {
	agents, err := s.agents.List(ctx, ws)
	if err != nil {
		return nil, err
	}
	counts := map[string]int{}
	if uc, err := s.usecase(); err == nil {
		if c, err := uc.ActiveTaskCounts(ctx); err == nil {
			counts = c
		}
	}
	fl := fleetBridge.Load()
	var usage []fleet.AgentUsage
	if fl != nil {
		usage = fl.CachedUsage()
	}
	now := time.Now()
	out := make([]DispatchTarget, 0, len(agents))
	for _, a := range agents {
		if a == nil {
			continue
		}
		preset := fleet.PresetIDForCodingCommand(a.Command)
		t := DispatchTarget{RouteCandidate: agentbridge.RouteCandidate{
			AgentKey: a.AgentKey, DisplayName: a.DisplayName, Enabled: a.Enabled,
			Structured: !fleet.IsBridgeCommand(a.Command), Active: counts[a.ID], QuotaUsed: -1,
			Quota: agentbridge.QuotaUnknown,
		}, PresetID: preset, PermissionMode: fleet.PermManual, PermissionModes: permissionModesFor(a)}
		if preset != "" {
			t.Readiness = fleet.AgentReadiness(preset)
			verdict, used, window := fleet.AgentQuotaPace(usage, preset, now)
			t.Quota, t.QuotaUsed, t.QuotaWindow = string(verdict), used, window
			if fl != nil {
				setting := fl.GetAgentSetting(ctx, preset)
				t.Model, t.Effort = setting.Model, setting.Effort
				if !t.Structured { // 运行台终端里跑：按该工具的权限档位；ACP 走确认卡，逐项确认
					t.PermissionMode = setting.Mode
				}
			}
		}
		if t.Readiness == "" && a.LastProbeOK {
			t.Readiness = agentbridge.ReadinessReady
		}
		if isClaudeACPCommand(a.Command) && !claudeACPHasAPIAuth(a.Env) {
			t.Readiness = agentbridge.ReadinessNeedAPIKey // D2：没有 API 凭据就不能用 ACP 方式
		}
		out = append(out, t)
	}
	return out, nil
}

func routeCandidates(targets []DispatchTarget) []agentbridge.RouteCandidate {
	out := make([]agentbridge.RouteCandidate, len(targets))
	for i, t := range targets {
		out[i] = t.RouteCandidate
	}
	return out
}

// RouteAgent 为没指定工具的派单挑一个工具并给出理由。
func (s *AgentBridgeService) RouteAgent(ctx context.Context, ws string) (agentbridge.RouteDecision, error) {
	targets, err := s.dispatchTargets(ctx, ws)
	if err != nil {
		return agentbridge.RouteDecision{}, err
	}
	return agentbridge.RouteAgent(routeCandidates(targets), autoRoutePreference)
}

// DispatchTargetsView 是可派对象清单 + 推荐。
type DispatchTargetsView struct {
	Agents      []DispatchTarget
	Projects    []*agentbridge.CodingProject
	Recommended agentbridge.RouteDecision
	RouteError  string
}

// ListDispatchTargets 返回可派对象与推荐（推荐失败时给出原因，不报错）。
func (s *AgentBridgeService) ListDispatchTargets(ctx context.Context) (*DispatchTargetsView, error) {
	ctx = withAgentBridgeWorkspace(ctx)
	ws := workspace.IDFromContext(ctx)
	targets, err := s.dispatchTargets(ctx, ws)
	if err != nil {
		return nil, err
	}
	projects, err := s.projects.List(ctx, ws)
	if err != nil {
		return nil, err
	}
	view := &DispatchTargetsView{Agents: targets, Projects: projects}
	if d, err := agentbridge.RouteAgent(routeCandidates(targets), autoRoutePreference); err == nil {
		view.Recommended = d
	} else {
		view.RouteError = err.Error()
	}
	return view, nil
}

// DispatchPreview 是派单前的预览：交给谁、为什么、在哪个项目、怎么隔离、什么权限。
type DispatchPreview struct {
	Agent         *DispatchTarget
	Reason        string
	AutoRouted    bool
	Project       *agentbridge.CodingProject
	Candidates    []agentbridge.ProjectCandidate
	WorkspaceMode string // isolated_worktree / project_dir
	Problem       string // 派不出去的原因（工具停用、项目找不到…）
	Targets       []DispatchTarget
	Projects      []*agentbridge.CodingProject
}

const (
	workspaceIsolated   = "isolated_worktree"
	workspaceProjectDir = "project_dir"
)

func explicitReason(t DispatchTarget) string {
	parts := []string{agentbridge.ReadinessPhrase(t.Readiness)}
	if q := agentbridge.QuotaPhrase(t.RouteCandidate); q != "" {
		parts = append(parts, q)
	}
	name := t.DisplayName
	if name == "" {
		name = t.AgentKey
	}
	return "指定了 " + name + "：" + strings.Join(parts, "；")
}

// PreviewDispatch 解析一次派单会交给谁、在哪做（不落任何数据）。
func (s *AgentBridgeService) PreviewDispatch(ctx context.Context, agentKey, projectQuery string) (*DispatchPreview, error) {
	ctx = withAgentBridgeWorkspace(ctx)
	ws := workspace.IDFromContext(ctx)
	targets, err := s.dispatchTargets(ctx, ws)
	if err != nil {
		return nil, err
	}
	projects, err := s.projects.List(ctx, ws)
	if err != nil {
		return nil, err
	}
	p := &DispatchPreview{Targets: targets, Projects: projects}
	agentKey = strings.TrimSpace(agentKey)
	if agentKey == "" {
		d, err := agentbridge.RouteAgent(routeCandidates(targets), autoRoutePreference)
		if err != nil {
			p.Problem = err.Error()
		} else {
			agentKey, p.Reason, p.AutoRouted = d.AgentKey, d.Reason, true
		}
	}
	for i := range targets {
		if targets[i].AgentKey == agentKey {
			p.Agent = &targets[i]
			break
		}
	}
	switch {
	case agentKey == "":
	case p.Agent == nil:
		p.Problem = "没有登记这个编码工具：" + agentKey
	case !p.Agent.Enabled:
		p.Problem = p.Agent.DisplayName + " 已停用"
	case !p.AutoRouted:
		p.Reason = explicitReason(*p.Agent)
	}
	if q := strings.TrimSpace(projectQuery); q != "" {
		if proj, err := s.projects.GetByName(ctx, ws, q); err == nil {
			p.Project = proj
		} else if matches, err := s.projects.Match(ctx, ws, q); err == nil {
			switch len(matches) {
			case 0:
				if p.Problem == "" {
					p.Problem = "没有登记的项目匹配「" + q + "」"
				}
			case 1:
				p.Project = matches[0]
			default:
				for _, m := range matches {
					p.Candidates = append(p.Candidates, agentbridge.ProjectCandidate{ID: m.ID, Name: m.Name, Path: m.Path, Description: m.Description})
				}
			}
		}
	}
	if p.Project != nil {
		p.WorkspaceMode = workspaceProjectDir
		if fleet.IsGitRepo(ctx, resolveCodingProjectPath(p.Project.Path)) {
			p.WorkspaceMode = workspaceIsolated
		}
	}
	return p, nil
}

// ---------- 确认卡上的改选 ----------

type dispatchChoice struct {
	agentKey, project, workspaceMode, permission string
	expires                                      time.Time
}

// DispatchChoice 是用户在派单确认卡上的改选（空字段 = 不改）。
type DispatchChoice struct {
	AgentKey, Project, WorkspaceMode, Permission string
}

const (
	dispatchChoiceTTL = 15 * time.Minute
	dispatchChoiceCap = 512
)

var (
	dispatchChoicesMu sync.Mutex
	dispatchChoices   = map[string]dispatchChoice{}
	// approvedExtras 是批准时从改选里拿出来的工作位置与权限档位：不写进工具参数（模型不能自己给自己放权），
	// 由派单入口按同一个会话 + 工具调用取走。
	approvedExtras = map[string]dispatchChoice{}
)

func dispatchChoiceKey(sessionID, toolCallID string) string { return sessionID + "\x00" + toolCallID }

// permissionModesFor 返回这个工具这次能选的权限档位：ACP 方式只有逐项确认 / 完全放权（确认卡在对话里答）；
// 运行台终端里跑的按命令行有没有对应参数。
func permissionModesFor(a *agentbridge.CodingAgent) []string {
	modes := []string{agentbridge.PermissionManual}
	if a == nil {
		return modes
	}
	if !fleet.IsBridgeCommand(a.Command) {
		return append(modes, agentbridge.PermissionFull)
	}
	if p, ok := fleet.FindPreset(fleet.PresetIDForCodingCommand(a.Command)); ok {
		if p.AutoEditFlag != "" {
			modes = append(modes, agentbridge.PermissionAutoEdit)
		}
		if p.FullAccessFlag != "" {
			modes = append(modes, agentbridge.PermissionFull)
		}
	}
	return modes
}

// checkTaskChoice 校验用户直接派单（输入框 / 表单）时选的权限档位：必须是该工具支持的。
func (s *AgentBridgeService) checkTaskChoice(ctx context.Context, agentKey string, c agentbridge.TaskChoice) error {
	if c.Permission == "" || agentKey == "" {
		return nil
	}
	a, err := s.agents.GetByKey(ctx, workspace.IDFromContext(ctx), agentKey)
	if err != nil {
		return err
	}
	if !slices.Contains(permissionModesFor(a), c.Permission) {
		return apierror.BadRequest(apierror.DomainAgentBridge, "%s 不支持这个权限档位：%s", a.DisplayName, c.Permission)
	}
	return nil
}

// SetDispatchChoice 记下用户在派单确认卡上的改选；批准时按它执行。工具与项目必须是已登记、已启用的，
// 权限档位必须是该工具支持的。
func (s *AgentBridgeService) SetDispatchChoice(ctx context.Context, sessionID, toolCallID string, c DispatchChoice) error {
	sessionID, toolCallID = strings.TrimSpace(sessionID), strings.TrimSpace(toolCallID)
	c.AgentKey, c.Project = strings.TrimSpace(c.AgentKey), strings.TrimSpace(c.Project)
	c.WorkspaceMode, c.Permission = strings.TrimSpace(c.WorkspaceMode), strings.TrimSpace(c.Permission)
	if sessionID == "" || toolCallID == "" || (c.AgentKey == "" && c.Project == "" && c.WorkspaceMode == "" && c.Permission == "") {
		return apierror.BadRequest(apierror.DomainAgentBridge, "session_id, tool_call_id and a choice are required")
	}
	switch c.WorkspaceMode {
	case "", agentbridge.WorkspaceIsolated, agentbridge.WorkspaceProjectDir:
	default:
		return apierror.BadRequest(apierror.DomainAgentBridge, "unknown workspace mode: %s", c.WorkspaceMode)
	}
	ctx = withAgentBridgeWorkspace(ctx)
	ws := workspace.IDFromContext(ctx)
	if c.AgentKey != "" {
		a, err := s.agents.GetByKey(ctx, ws, c.AgentKey)
		if err != nil {
			return err
		}
		if !a.Enabled {
			return apierror.BadRequest(apierror.DomainAgentBridge, "agent %s is disabled", c.AgentKey)
		}
		if c.Permission != "" && !slices.Contains(permissionModesFor(a), c.Permission) {
			return apierror.BadRequest(apierror.DomainAgentBridge, "%s 不支持这个权限档位：%s", a.DisplayName, c.Permission)
		}
	} else if c.Permission != "" && !slices.Contains([]string{agentbridge.PermissionManual, agentbridge.PermissionAutoEdit, agentbridge.PermissionFull}, c.Permission) {
		return apierror.BadRequest(apierror.DomainAgentBridge, "unknown permission: %s", c.Permission)
	}
	if c.Project != "" {
		if _, err := s.projects.GetByName(ctx, ws, c.Project); err != nil {
			return err
		}
	}
	now := time.Now()
	dispatchChoicesMu.Lock()
	defer dispatchChoicesMu.Unlock()
	for _, m := range []map[string]dispatchChoice{dispatchChoices, approvedExtras} {
		for k, v := range m {
			if now.After(v.expires) {
				delete(m, k)
			}
		}
	}
	if len(dispatchChoices) >= dispatchChoiceCap {
		return apierror.Unavailable(apierror.DomainAgentBridge, "too many pending dispatch choices")
	}
	dispatchChoices[dispatchChoiceKey(sessionID, toolCallID)] = dispatchChoice{
		agentKey: c.AgentKey, project: c.Project, workspaceMode: c.WorkspaceMode, permission: c.Permission,
		expires: now.Add(dispatchChoiceTTL),
	}
	return nil
}

// applyDispatchChoice 是 coding_dispatch_task 的确认卡改写函数：有改选就重写 agent_key / project_name；
// 工作位置与权限档位另存，交给派单入口取（不进参数）。
func applyDispatchChoice(_ context.Context, sessionID, toolCallID string, args []byte) []byte {
	key := dispatchChoiceKey(sessionID, toolCallID)
	dispatchChoicesMu.Lock()
	choice, ok := dispatchChoices[key]
	delete(dispatchChoices, key)
	if ok && !time.Now().After(choice.expires) && (choice.workspaceMode != "" || choice.permission != "") {
		approvedExtras[key] = dispatchChoice{workspaceMode: choice.workspaceMode, permission: choice.permission, expires: time.Now().Add(dispatchChoiceTTL)}
	}
	dispatchChoicesMu.Unlock()
	if !ok || time.Now().After(choice.expires) || (choice.agentKey == "" && choice.project == "") {
		return nil
	}
	m := map[string]any{}
	if len(args) > 0 {
		if err := json.Unmarshal(args, &m); err != nil {
			return nil
		}
	}
	if choice.agentKey != "" {
		m["agent_key"] = choice.agentKey
	}
	if choice.project != "" {
		m["project_name"] = choice.project
	}
	out, err := json.Marshal(m)
	if err != nil {
		return nil
	}
	return out
}

// takeApprovedExtras 取走批准时记下的工作位置与权限档位（取一次即删）。
func takeApprovedExtras(sessionID, toolCallID string) (workspaceMode, permission string) {
	key := dispatchChoiceKey(sessionID, toolCallID)
	dispatchChoicesMu.Lock()
	defer dispatchChoicesMu.Unlock()
	e, ok := approvedExtras[key]
	delete(approvedExtras, key)
	if !ok || time.Now().After(e.expires) {
		return "", ""
	}
	return e.workspaceMode, e.permission
}

func init() {
	agent.RegisterConfirmArgsOverride("coding_dispatch_task", applyDispatchChoice)
}

// ---------- 精灵派单：请求号 + 工作台登记 ----------

// chatRequestID 由会话与工具调用 ID 生成派单请求号（≤128 字符）。
func chatRequestID(sessionID, toolCallID string) string {
	raw := "chat:" + sessionID + ":" + toolCallID
	if len(raw) <= 128 {
		return raw
	}
	sum := sha256.Sum256([]byte(raw))
	return fmt.Sprintf("chat:%x", sum[:24])
}

func firstLine(s string, max int) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = s[:i]
	}
	if r := []rune(s); len(r) > max {
		s = string(r[:max]) + "…"
	}
	return s
}

// ensureSessionOffice 找到或建立以精灵会话为承载的交办登记，返回其 ID（失败返回空，不挡派单）。
func (s *AgentBridgeService) ensureSessionOffice(ctx context.Context, tool *officeMailTool, uc *agentbridge.AgentBridgeUsecase, ws, userID, sessionID, agentKey, agentName, prompt string) string {
	if id, err := uc.OfficeTaskOfSession(ctx, ws, userID, sessionID); err == nil && id != "" {
		return id
	}
	title := ""
	if sess, err := tool.sessions.Get(ctx, sessionID); err == nil {
		title = strings.TrimSpace(sess.Title)
	}
	if title == "" {
		title = firstLine(prompt, 60)
	}
	created, err := tool.messages.CreateTask(ctx, userID, ws, office.NewOfficeTaskInput{
		Title: title, Body: prompt, Source: office.OfficeTaskSourceDelegate,
		AssigneeKind: office.OfficeAssigneeTool, AssigneeID: agentKey, AssigneeName: agentName, SourceRef: sessionID,
	})
	if err != nil {
		s.lg.Warn("coding dispatch not registered on workbench", loggateway.SessionID(sessionID), loggateway.Err(err))
		return ""
	}
	return created.ID
}

// projectResolves 报告项目名是否能唯一对上一个已登记项目（与派单的消歧规则一致）。
func (s *AgentBridgeService) projectResolves(ctx context.Context, ws, query string) bool {
	q := strings.TrimSpace(query)
	if q == "" {
		return false
	}
	if _, err := s.projects.GetByName(ctx, ws, q); err == nil {
		return true
	}
	matches, err := s.projects.Match(ctx, ws, q)
	return err == nil && len(matches) == 1
}

// DispatchFromChat 是精灵（会话内 LLM）的派单入口：带请求号、登记交办、不指定工具时自动挑。
// 会话属主解析不可用（装配缺失）或没有工具调用 ID 时退回旧路径。
func (s *AgentBridgeService) DispatchFromChat(ctx context.Context, sessionID, toolCallID, agentKey, projectQuery, prompt string) (*agentbridge.DispatchResult, error) {
	tool := codingOfficeTool.Load()
	if tool == nil || strings.TrimSpace(toolCallID) == "" {
		return s.dispatchCodingInput(ctx, agentbridge.DispatchInput{SessionID: sessionID, AgentKey: agentKey,
			AutoRouteAgent: s.RouteAgent, ProjectQuery: projectQuery, Prompt: prompt, Origin: "chat"})
	}
	userID, ws, err := tool.resolveOwner(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	ctx = workspace.WithContext(ctx, ws)
	uc, err := s.usecase()
	if err != nil {
		return nil, err
	}
	requestID := chatRequestID(sessionID, toolCallID)
	wsMode, perm := takeApprovedExtras(sessionID, toolCallID) // 用户在确认卡上选的工作位置与权限档位
	if prior, err := uc.LookupDispatch(ctx, ws, userID, requestID); err != nil {
		return nil, err
	} else if prior != nil {
		return &agentbridge.DispatchResult{Task: redactCodingTask(prior), Replayed: true}, nil
	}
	reason := ""
	if strings.TrimSpace(agentKey) == "" {
		d, err := s.RouteAgent(ctx, ws)
		if err != nil {
			return nil, err
		}
		agentKey, reason = d.AgentKey, d.Reason
	}
	agentName := agentKey
	if a, err := s.agents.GetByKey(ctx, ws, agentKey); err == nil && a.DisplayName != "" {
		agentName = a.DisplayName
	}
	// 项目名能唯一对上才登记交办：有歧义 / 找不到时派单不会落任务，别留下一条空的「派给 AI」
	officeID := ""
	if s.projectResolves(ctx, ws, projectQuery) {
		officeID = s.ensureSessionOffice(ctx, tool, uc, ws, userID, sessionID, agentKey, agentName, prompt)
	}
	res, err := s.dispatchCodingInput(ctx, agentbridge.DispatchInput{
		SessionID: sessionID, AgentKey: agentKey, ProjectQuery: projectQuery, Prompt: prompt, Origin: "chat",
		RequestID: requestID, RequestActor: userID, OfficeTaskID: officeID,
		TaskChoice: agentbridge.TaskChoice{WorkspaceMode: wsMode, Permission: perm},
	}, reason)
	if res != nil && res.RouteReason == "" {
		res.RouteReason = reason
	}
	return res, err
}

// ---------- 接着做 ----------

// ContinueInput 是「接着做」的入参。
type ContinueInput struct {
	TaskID     string
	Mode       string // follow_up / handoff / redo；空 = 按是否换工具、是否给了检查点推断
	AgentKey   string // 空 = 原工具
	Prompt     string
	Checkpoint string // redo 的起点检查点
	RequestID  string
	Actor      string
}

const continueBriefMax = 4000

func clip(s string, max int) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > max {
		return string(r[:max]) + "…"
	}
	return s
}

// continueBrief 给接手的工具写交接说明：它是新的会话，不记得上一轮。
func continueBrief(mode, fromAgent, fromPrompt, fromResult, baseSHA, prompt string, isolated bool) string {
	var b strings.Builder
	switch mode {
	case agentbridge.ContinueRedo:
		b.WriteString("这是从检查点重新做一次。")
		if isolated {
			b.WriteString("工作目录已回到那个检查点时的状态。")
		}
		b.WriteString("\n\n## 这次要做的\n")
		b.WriteString(clip(prompt, continueBriefMax))
		return b.String()
	case agentbridge.ContinueHandoff:
		fmt.Fprintf(&b, "这是接手 %s 没做完的编码任务。", fromAgent)
	default:
		b.WriteString("这是接着上一轮的编码任务继续做。")
	}
	if isolated {
		b.WriteString("工作目录已经是上一轮结束时的状态（包括还没提交的改动）。")
		if baseSHA != "" {
			fmt.Fprintf(&b, "可以用 git log %s..HEAD 和 git diff %s 看已有的改动。", shortSHA(baseSHA), shortSHA(baseSHA))
		}
	}
	b.WriteString("\n\n## 上一轮的要求\n")
	b.WriteString(clip(fromPrompt, continueBriefMax))
	if r := clip(fromResult, continueBriefMax); r != "" {
		fmt.Fprintf(&b, "\n\n## 上一轮的结果（%s）\n%s", fromAgent, r)
	}
	b.WriteString("\n\n## 这次要做的\n")
	b.WriteString(clip(prompt, continueBriefMax))
	return b.String()
}

func shortSHA(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

func continueNote(mode, fromAgent, toAgent, checkpointLabel string) string {
	switch mode {
	case agentbridge.ContinueRedo:
		if checkpointLabel != "" {
			return "从检查点重来（" + checkpointLabel + "）"
		}
		return "从检查点重来"
	case agentbridge.ContinueHandoff:
		return "换 " + toAgent + " 接手 " + fromAgent + " 的进度"
	}
	return "接着上一轮的进度做"
}

// ContinueTask 在一个已结束的编码任务上接着做（新任务、新工作树，原任务不动）。
func (s *AgentBridgeService) ContinueTask(ctx context.Context, in ContinueInput) (*agentbridge.DispatchResult, error) {
	ctx = withAgentBridgeWorkspace(ctx)
	uc, err := s.usecase()
	if err != nil {
		return nil, err
	}
	from, err := uc.GetTask(ctx, strings.TrimSpace(in.TaskID))
	if err != nil {
		return nil, err
	}
	if in.RequestID != "" && in.Actor != "" { // 重试同一请求：直接给回上次的任务，不再存新快照
		if prior, err := uc.LookupDispatch(ctx, from.Workspace, in.Actor, in.RequestID); err != nil {
			return nil, err
		} else if prior != nil {
			return &agentbridge.DispatchResult{Task: redactCodingTask(prior), Replayed: true}, nil
		}
	}
	if !from.Status.IsTerminal() {
		return nil, apierror.Conflict(apierror.DomainAgentBridge, "原任务还在运行，等它停下再接着做")
	}
	if strings.TrimSpace(in.Prompt) == "" && strings.TrimSpace(in.Checkpoint) == "" {
		return nil, apierror.BadRequest(apierror.DomainAgentBridge, "接着做要说这次做什么")
	}
	fromKey, projectName := s.resolveNames(from.Workspace, from.AgentID, from.ProjectID)
	if projectName == "" {
		return nil, apierror.FailedPrecondition(apierror.DomainAgentBridge, "原任务的项目已不在登记里")
	}
	agentKey := strings.TrimSpace(in.AgentKey)
	if agentKey == "" {
		agentKey = fromKey
	}
	mode := strings.TrimSpace(in.Mode)
	switch {
	case strings.TrimSpace(in.Checkpoint) != "":
		mode = agentbridge.ContinueRedo
	case mode == "" && agentKey != fromKey:
		mode = agentbridge.ContinueHandoff
	case mode == "":
		mode = agentbridge.ContinueFollowUp
	}
	if mode != agentbridge.ContinueFollowUp && mode != agentbridge.ContinueHandoff && mode != agentbridge.ContinueRedo {
		return nil, apierror.BadRequest(apierror.DomainAgentBridge, "unknown continue mode: %s", mode)
	}
	name := func(key string) string {
		if a, err := s.agents.GetByKey(ctx, from.Workspace, key); err == nil && a.DisplayName != "" {
			return a.DisplayName
		}
		return key
	}
	fromName, toName := name(fromKey), name(agentKey)
	fl := fleetBridge.Load()
	if fl == nil {
		return nil, apierror.Unavailable(apierror.DomainAgentBridge, "编码工作区服务未就绪")
	}
	var start *agentbridge.CheckoutStart
	baseSHA, cpLabel := "", ""
	prompt := strings.TrimSpace(in.Prompt)
	if mode == agentbridge.ContinueRedo {
		sha, err := fl.ResolveCodingCheckpoint(ctx, from.ID, strings.TrimSpace(in.Checkpoint))
		if err != nil {
			return nil, err
		}
		if items, err := fl.ListCodingCheckpoints(ctx, from.ID); err == nil {
			for _, cp := range items {
				if cp.Ref == strings.TrimSpace(in.Checkpoint) {
					cpLabel = fmt.Sprintf("#%d %s", cp.Seq, firstLine(cp.Label, 40))
					if prompt == "" && cp.Kind == agentbridge.CheckpointRunStart {
						prompt = cp.Label // 默认按那一轮的原要求重做
					}
				}
			}
		}
		if prompt == "" {
			prompt = from.Prompt
		}
		start = &agentbridge.CheckoutStart{FromTaskID: from.ID, CommitSHA: sha, Kind: mode, Checkpoint: strings.TrimSpace(in.Checkpoint)}
	} else {
		sha, isolated, err := fl.SnapshotCodingTask(ctx, from.ID, "continue_from", "接着做的起点")
		if err != nil {
			return nil, err
		}
		if isolated {
			start = &agentbridge.CheckoutStart{FromTaskID: from.ID, CommitSHA: sha, Kind: mode}
		}
	}
	if w, err := fl.CodingWorkspace(ctx, from.ID, from.ProjectID); err == nil {
		baseSHA = w.BaseSHA
	}
	result := from.Summary
	if result == "" {
		result = from.Error
	}
	brief := continueBrief(mode, fromName, from.Prompt, result, baseSHA, prompt, start != nil)
	officeID, _ := uc.OfficeTaskOfCodingTask(ctx, from.ID)
	if in.RequestID == "" || in.Actor == "" {
		officeID = "" // 关联表只在带请求号的派单事务里写
	}
	res, err := s.dispatchCodingInput(ctx, agentbridge.DispatchInput{
		SessionID: from.SessionID, AgentKey: agentKey, ProjectQuery: projectName, Prompt: brief,
		Origin: orDefaultString(from.Origin, "workbench"), RequestID: in.RequestID, RequestActor: in.Actor,
		OfficeTaskID: officeID, ContinueFrom: start, CheckpointLabel: prompt,
	}, continueNote(mode, fromName, toName, cpLabel))
	if err == nil && start == nil && res != nil && res.Task != nil && !res.Replayed {
		// 项目目录模式没有隔离快照，也要记下来历：动态任务舱与会话中心据此把多轮追问串成同一段对话
		if lerr := fl.RecordCodingLineage(ctx, res.Task.ID, from.ID, mode); lerr != nil {
			s.lg.Warn("record coding lineage failed", loggateway.Str("task_id", res.Task.ID), loggateway.Err(lerr))
		}
	}
	return res, err
}

func orDefaultString(v, d string) string {
	if strings.TrimSpace(v) == "" {
		return d
	}
	return v
}

// ContinueFromChat 是精灵的「接着做」入口：身份取会话属主，请求号取工具调用。
func (s *AgentBridgeService) ContinueFromChat(ctx context.Context, sessionID, toolCallID string, in ContinueInput) (*agentbridge.DispatchResult, error) {
	if tool := codingOfficeTool.Load(); tool != nil && strings.TrimSpace(toolCallID) != "" {
		userID, ws, err := tool.resolveOwner(ctx, sessionID)
		if err != nil {
			return nil, err
		}
		ctx = workspace.WithContext(ctx, ws)
		in.Actor, in.RequestID = userID, chatRequestID(sessionID, toolCallID)
		if uc, err := s.usecase(); err == nil {
			if prior, err := uc.LookupDispatch(ctx, ws, userID, in.RequestID); err == nil && prior != nil {
				return &agentbridge.DispatchResult{Task: redactCodingTask(prior), Replayed: true}, nil
			}
		}
	}
	if strings.TrimSpace(in.TaskID) == "" {
		tasks, err := s.ListSessionTasks(ctx, sessionID, 1)
		if err != nil {
			return nil, err
		}
		if len(tasks) == 0 {
			return nil, apierror.NotFound(apierror.DomainAgentBridge, "no coding task in this session")
		}
		in.TaskID = tasks[0].ID
	}
	return s.ContinueTask(ctx, in)
}

// chatWorkspaceCtx 让精灵工具在会话属主的工作区里查数据（取不到属主时沿用调用方上下文）。
func chatWorkspaceCtx(ctx context.Context, sessionID string) context.Context {
	if tool := codingOfficeTool.Load(); tool != nil {
		if _, ws, err := tool.resolveOwner(ctx, sessionID); err == nil && ws != "" {
			return workspace.WithContext(ctx, ws)
		}
	}
	return ctx
}

// CodingTargetsForChat 实现 codingbridge.TargetLister。
func (s *AgentBridgeService) CodingTargetsForChat(ctx context.Context, sessionID string) (*codingbridge.Targets, error) {
	v, err := s.ListDispatchTargets(chatWorkspaceCtx(ctx, sessionID))
	if err != nil {
		return nil, err
	}
	out := &codingbridge.Targets{RecommendedAgent: v.Recommended.AgentKey, RecommendReason: v.Recommended.Reason, RouteError: v.RouteError}
	for _, a := range v.Agents {
		name := a.DisplayName
		if name == "" {
			name = a.AgentKey
		}
		out.Agents = append(out.Agents, codingbridge.Target{
			AgentKey: a.AgentKey, Name: name, Enabled: a.Enabled, Readiness: a.Readiness, Quota: a.Quota,
			QuotaUsedPct: a.QuotaUsed, QuotaWindow: a.QuotaWindow, Structured: a.Structured, ActiveTasks: a.Active,
			PermissionMode: a.PermissionMode, Model: a.Model,
		})
	}
	for _, p := range v.Projects {
		if p != nil {
			out.Projects = append(out.Projects, codingbridge.Project{Name: p.Name, Path: p.Path, Description: p.Description})
		}
	}
	return out, nil
}

// ContinueTaskFromChat 实现 codingbridge.TaskContinuer。
func (s *AgentBridgeService) ContinueTaskFromChat(ctx context.Context, sessionID, toolCallID string, args codingbridge.ContinueArgs) (*agentbridge.DispatchResult, error) {
	return s.ContinueFromChat(ctx, sessionID, toolCallID, ContinueInput{
		TaskID: args.TaskID, AgentKey: args.AgentKey, Prompt: args.Prompt, Checkpoint: args.Checkpoint,
	})
}

var (
	_ codingbridge.ChatDispatcher = (*AgentBridgeService)(nil)
	_ codingbridge.TargetLister   = (*AgentBridgeService)(nil)
	_ codingbridge.TaskContinuer  = (*AgentBridgeService)(nil)
)

// ListTaskCheckpoints 列出任务的检查点（任务须对调用方可见）。
func (s *AgentBridgeService) ListTaskCheckpoints(ctx context.Context, taskID string) ([]fleet.CodingCheckpoint, error) {
	if _, err := s.GetTask(ctx, taskID); err != nil {
		return nil, err
	}
	fl := fleetBridge.Load()
	if fl == nil {
		return nil, nil
	}
	return fl.ListCodingCheckpoints(withAgentBridgeWorkspace(ctx), taskID)
}

// ---------- 工具之间转派（fleetctl delegate） ----------

var (
	delegatedMu sync.Mutex
	delegated   = map[string][]string{} // 父任务 → 转派出去的子任务（进程内，只用于并发上限）
)

// Delegate 实现 fleet.CodingDelegator：父任务（在运行台终端里跑的编码任务）把一块活交给另一个工具。
// 子任务的工作树从父任务当前进度的快照起步，结果由父任务用 delegate-status 读回。
func (s *AgentBridgeService) Delegate(ctx context.Context, parentTaskID, agentKey, prompt string) (string, error) {
	uc, err := s.usecase()
	if err != nil {
		return "", err
	}
	parent, err := uc.GetTask(ctx, parentTaskID)
	if err != nil {
		return "", err
	}
	if parent.Status.IsTerminal() {
		return "", apierror.FailedPrecondition(apierror.DomainAgentBridge, "任务已结束，不能再转派")
	}
	ctx = workspace.WithContext(ctx, parent.Workspace)
	delegatedMu.Lock()
	active := 0
	for _, id := range delegated[parent.ID] {
		if t, err := uc.GetTask(ctx, id); err == nil && !t.Status.IsTerminal() {
			active++
		}
	}
	delegatedMu.Unlock()
	if active >= fleet.MaxDelegatesPerTask {
		return "", apierror.Conflict(apierror.DomainAgentBridge, "已有 %d 个转派在跑，等它们结束再派", active)
	}
	fl := fleetBridge.Load()
	if fl == nil {
		return "", apierror.Unavailable(apierror.DomainAgentBridge, "编码工作区服务未就绪")
	}
	cp, err := fl.CheckpointCodingTask(ctx, parent.ID, agentbridge.ContinueDelegate, prompt)
	if err != nil {
		return "", err
	}
	if cp.SHA == "" {
		return "", apierror.FailedPrecondition(apierror.DomainAgentBridge, "项目不是 Git 仓库，没有隔离工作树，不能转派")
	}
	parentKey, projectName := s.resolveNames(parent.Workspace, parent.AgentID, parent.ProjectID)
	brief := "这是 " + parentKey + " 转派给你的一块活。工作目录是它当前进度的副本，你的改动不会进它的工作树。" +
		"做完请在回复里写清结论、改了哪些文件、怎么验证的。\n\n## 要做的事\n" + clip(prompt, continueBriefMax)
	in := agentbridge.DispatchInput{
		SessionID: parent.SessionID, AgentKey: strings.TrimSpace(agentKey), ProjectQuery: projectName, Prompt: brief,
		Origin: "delegate", ContinueFrom: &agentbridge.CheckoutStart{FromTaskID: parent.ID, CommitSHA: cp.SHA, Kind: agentbridge.ContinueDelegate},
		CheckpointLabel: prompt,
	}
	// 子任务沿用父任务的发起人与工作台登记：可见范围和父任务一致，任务页里也挂在同一件事下
	if actor, err := uc.DispatchActorOf(ctx, parent.ID); err == nil && actor != "" {
		in.RequestID, in.RequestActor = "delegate:"+uuid.NewString(), actor
		in.OfficeTaskID, _ = uc.OfficeTaskOfCodingTask(ctx, parent.ID)
	}
	res, err := s.dispatchCodingInput(ctx, in, "由 "+parentKey+" 转派")
	if err != nil {
		return "", err
	}
	if res == nil || res.Task == nil {
		return "", apierror.Internal(apierror.DomainAgentBridge, "delegate returned no task")
	}
	delegatedMu.Lock()
	delegated[parent.ID] = append(delegated[parent.ID], res.Task.ID)
	delegatedMu.Unlock()
	return res.Task.ID, nil
}

// DelegateStatus 实现 fleet.CodingDelegator：只能查自己转派出去的子任务。
func (s *AgentBridgeService) DelegateStatus(ctx context.Context, parentTaskID, childTaskID string) (string, error) {
	fl := fleetBridge.Load()
	if fl == nil {
		return "", apierror.Unavailable(apierror.DomainAgentBridge, "编码工作区服务未就绪")
	}
	lin, ok, err := fl.CodingLineageOf(ctx, childTaskID)
	if err != nil {
		return "", err
	}
	if !ok || lin.FromTaskID != parentTaskID || lin.Kind != agentbridge.ContinueDelegate {
		return "", apierror.NotFound(apierror.DomainAgentBridge, "不是这个任务转派出去的子任务")
	}
	uc, err := s.usecase()
	if err != nil {
		return "", err
	}
	child, err := uc.GetTask(ctx, childTaskID)
	if err != nil {
		return "", err
	}
	child = redactCodingTask(child)
	var b strings.Builder
	fmt.Fprintf(&b, "状态：%s", child.Status)
	if w, err := fl.CodingWorkspace(ctx, child.ID, child.ProjectID); err == nil && w.Branch != "" {
		fmt.Fprintf(&b, "\n它的改动在分支 %s 上（和你共用同一个仓库，可以 git diff / git cherry-pick）", w.Branch)
	}
	if child.Summary != "" {
		b.WriteString("\n结果：\n" + child.Summary)
	}
	if child.Error != "" {
		b.WriteString("\n错误：" + child.Error)
	}
	return b.String(), nil
}

var _ fleet.CodingDelegator = (*AgentBridgeService)(nil)
var _ fleet.WorkbenchMailReader = (*AgentBridgeService)(nil)

var (
	codingTaskOwnerMu  sync.RWMutex
	codingTaskOwnerMap = map[string]string{}
)

func rememberCodingTaskOwner(taskID, userID string) {
	id, uid := strings.TrimSpace(taskID), strings.TrimSpace(userID)
	if id == "" || uid == "" {
		return
	}
	codingTaskOwnerMu.Lock()
	if len(codingTaskOwnerMap) > 2048 {
		codingTaskOwnerMap = map[string]string{}
	}
	codingTaskOwnerMap[id] = uid
	codingTaskOwnerMu.Unlock()
}

func lookupCodingTaskOwner(taskID string) string {
	codingTaskOwnerMu.RLock()
	defer codingTaskOwnerMu.RUnlock()
	return codingTaskOwnerMap[strings.TrimSpace(taskID)]
}

func (s *AgentBridgeService) resolveTaskMailOwner(ctx context.Context, taskID, fallbackWorkspace string) (string, string, error) {
	tool := codingOfficeTool.Load()
	if tool == nil || tool.messages == nil {
		return "", "", apierror.Unavailable(apierror.DomainAgentBridge, "工作台邮件服务未启用")
	}
	ws := strings.TrimSpace(fallbackWorkspace)
	if ws == "" {
		ws = workspace.DefaultWorkspaceID
	}
	uc, err := s.usecase()
	if err == nil && strings.TrimSpace(taskID) != "" {
		curID := strings.TrimSpace(taskID)
		fl := fleetBridge.Load()
		for depth := 0; depth < 6 && curID != ""; depth++ {
			if actor, aerr := uc.DispatchActorOf(ctx, curID); aerr == nil && actor != "" {
				if t, terr := uc.GetTask(ctx, curID); terr == nil && t != nil && t.Workspace != "" {
					ws = t.Workspace
				}
				return actor, ws, nil
			}
			if actor := lookupCodingTaskOwner(curID); actor != "" {
				if t, terr := uc.GetTask(ctx, curID); terr == nil && t != nil && t.Workspace != "" {
					ws = t.Workspace
				}
				return actor, ws, nil
			}
			t, terr := uc.GetTask(ctx, curID)
			if terr != nil || t == nil {
				break
			}
			if t.Workspace != "" {
				ws = t.Workspace
			}
			if t.SessionID != "" {
				if uid, sessWS, oerr := tool.resolveOwner(ctx, t.SessionID); oerr == nil && uid != "" {
					if sessWS != "" {
						ws = sessWS
					}
					return uid, ws, nil
				}
			}
			if fl == nil {
				break
			}
			lin, ok, lerr := fl.CodingLineageOf(ctx, curID)
			if lerr != nil || !ok || lin.FromTaskID == "" || lin.FromTaskID == curID {
				break
			}
			curID = lin.FromTaskID
		}
	}
	officeMailExtra.mu.RLock()
	accUC := officeMailExtra.accounts
	officeMailExtra.mu.RUnlock()
	if accUC != nil {
		if singleOwner := accUC.SingleWorkspaceOwner(ctx, ws); singleOwner != "" {
			return singleOwner, ws, nil
		}
	}
	return "", "", apierror.FailedPrecondition(apierror.DomainAgentBridge, "当前任务未关联用户身份（多用户工作区需在会话或任务交办中发起），无法读取个人邮箱")
}

// MailList 实现 fleet.WorkbenchMailReader：供编码 CLI 通过 fleetctl mail-list 查询当前工作台已同步邮件。
func (s *AgentBridgeService) MailList(ctx context.Context, taskID, workspaceID string, args map[string]string) (string, error) {
	userID, ws, err := s.resolveTaskMailOwner(ctx, taskID, workspaceID)
	if err != nil {
		return "", err
	}
	ctx = workspace.WithContext(ctx, ws)
	tool := codingOfficeTool.Load()
	limit := 20
	if raw := strings.TrimSpace(args["limit"]); raw != "" {
		if n, perr := strconv.Atoi(raw); perr == nil && n > 0 {
			if n > 100 {
				n = 100
			}
			limit = n
		}
	}
	view := office.MailViewInbox
	if args["unread"] == "true" {
		view = office.MailViewUnread
	}
	query := strings.TrimSpace(args["query"])
	onlyToday := args["today"] == "true"
	fetchSize := limit
	if onlyToday && fetchSize < 80 {
		fetchSize = 80
	}
	items, total, err := tool.messages.Query(ctx, userID, office.MailQuery{
		View:     view,
		Keyword:  query,
		Page:     1,
		PageSize: fetchSize,
	})
	if err != nil {
		return "", err
	}
	nowLocal := time.Now().Local()
	y, m, d := nowLocal.Date()
	var filtered []*office.MailMessage
	for _, msg := range items {
		if msg == nil {
			continue
		}
		if onlyToday {
			ts := msg.CreatedAt.Local()
			if msg.ReceivedAt != nil {
				ts = msg.ReceivedAt.Local()
			}
			my, mm, md := ts.Date()
			if my != y || mm != m || md != d {
				continue
			}
		}
		filtered = append(filtered, msg)
		if len(filtered) >= limit {
			break
		}
	}
	var b strings.Builder
	if onlyToday {
		fmt.Fprintf(&b, "工作台邮箱今日邮件（%s，共命中 %d 封；收件箱总计 %d 封）：\n", nowLocal.Format("2006-01-02"), len(filtered), total)
		if len(filtered) == 0 {
			if total > 0 && len(items) > 0 {
				latest := items[0].CreatedAt.Local()
				if items[0].ReceivedAt != nil {
					latest = items[0].ReceivedAt.Local()
				}
				fmt.Fprintf(&b, "今日暂无新邮件（最近一封收件时间为 %s，可运行 `fleetctl mail-list --limit 10` 查看最近邮件）。", latest.Format("2006-01-02 15:04"))
			} else {
				b.WriteString("今日暂无邮件。")
			}
			return b.String(), nil
		}
	} else {
		fmt.Fprintf(&b, "工作台邮箱列表（返回 %d / 总计 %d 封）：\n", len(filtered), total)
		if len(filtered) == 0 {
			b.WriteString("未查到匹配的邮件。")
			return b.String(), nil
		}
	}
	for i, msg := range filtered {
		ts := msg.CreatedAt.Local()
		if msg.ReceivedAt != nil {
			ts = msg.ReceivedAt.Local()
		}
		stateTag := "已读"
		if !msg.Seen {
			stateTag = "未读"
		}
		subj := strings.TrimSpace(msg.Subject)
		if subj == "" {
			subj = "（无主题）"
		}
		fmt.Fprintf(&b, "%d. [%s] %s | ID: %s\n   发件人: %s\n   主题: %s\n",
			i+1, stateTag, ts.Format("2006-01-02 15:04"), msg.ID, strings.TrimSpace(msg.Sender), subj)
		if snip := strings.TrimSpace(msg.Snippet); snip != "" {
			fmt.Fprintf(&b, "   摘要: %s\n", clip(strings.ReplaceAll(snip, "\n", " "), 160))
		}
	}
	b.WriteString("\n提示：如需阅读某封邮件完整正文，请运行 `fleetctl mail-read --id <邮件ID>`。")
	return b.String(), nil
}

// MailRead 实现 fleet.WorkbenchMailReader：供编码 CLI 通过 fleetctl mail-read --id <ID> 读取单封邮件全文。
func (s *AgentBridgeService) MailRead(ctx context.Context, taskID, workspaceID, messageID string) (string, error) {
	userID, ws, err := s.resolveTaskMailOwner(ctx, taskID, workspaceID)
	if err != nil {
		return "", err
	}
	ctx = workspace.WithContext(ctx, ws)
	tool := codingOfficeTool.Load()
	msg, err := tool.messages.Get(ctx, strings.TrimSpace(messageID), userID)
	if err != nil {
		return "", err
	}
	ts := msg.CreatedAt.Local()
	if msg.ReceivedAt != nil {
		ts = msg.ReceivedAt.Local()
	}
	var b strings.Builder
	fmt.Fprintf(&b, "邮件 ID: %s\n主题: %s\n发件人: %s\n", msg.ID, strings.TrimSpace(msg.Subject), strings.TrimSpace(msg.Sender))
	if strings.TrimSpace(msg.To) != "" {
		fmt.Fprintf(&b, "收件人: %s\n", strings.TrimSpace(msg.To))
	}
	if strings.TrimSpace(msg.Cc) != "" {
		fmt.Fprintf(&b, "抄送: %s\n", strings.TrimSpace(msg.Cc))
	}
	fmt.Fprintf(&b, "时间: %s\n", ts.Format("2006-01-02 15:04:05"))
	body := strings.TrimSpace(msg.Body)
	if body == "" {
		body = strings.TrimSpace(msg.Snippet)
	}
	b.WriteString("\n--- 正文 ---\n")
	b.WriteString(clip(body, 8000))
	return b.String(), nil
}

// ---------- 会话工厂：接着做的工作树与检查点 ----------

func (acpSessionFactory) PrepareCheckoutFrom(ctx context.Context, task *agentbridge.CodingTask, project *agentbridge.CodingProject, start agentbridge.CheckoutStart) (string, error) {
	fl := fleetBridge.Load()
	if fl == nil {
		return "", apierror.Unavailable(apierror.DomainAgentBridge, "编码工作区服务未就绪")
	}
	projPath := resolveCodingProjectPath(project.Path)
	w, err := fl.PrepareCodingCheckoutFrom(ctx, task.ID, project.ID, projPath, fleet.CodingLineage{
		FromTaskID: start.FromTaskID, Kind: start.Kind, CommitSHA: start.CommitSHA, Checkpoint: start.Checkpoint,
	})
	if err != nil {
		return "", err
	}
	if w.ID == "" {
		return projPath, nil
	}
	return w.Path, nil
}

func (acpSessionFactory) CheckpointTask(ctx context.Context, taskID, kind, label string) error {
	fl := fleetBridge.Load()
	if fl == nil {
		return nil
	}
	_, err := fl.CheckpointCodingTask(ctx, taskID, kind, label)
	return err
}

var (
	_ agentbridge.CheckoutFromRuntime = acpSessionFactory{}
	_ agentbridge.CheckpointRuntime   = acpSessionFactory{}
)

// ---------- D2：Claude 的 ACP 方式只配 API Key ----------

// isClaudeACPCommand 报告编码工具登记是不是 Claude 的 ACP 适配器（基于 Claude Agent SDK）。
func isClaudeACPCommand(command string) bool {
	base := strings.ToLower(filepath.Base(strings.TrimSpace(command)))
	for _, ext := range []string{".exe", ".cmd", ".bat", ".ps1"} {
		base = strings.TrimSuffix(base, ext)
	}
	return base == "claude-agent-acp" || base == "claude-code-acp"
}

// claudeSettingsPath 是 Claude Code 的用户设置文件（CLAUDE_CONFIG_DIR 可改目录）。
var claudeSettingsPath = func() string {
	if dir := strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR")); dir != "" {
		return filepath.Join(dir, "settings.json")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".claude", "settings.json")
}

// claudeACPHasAPIAuth 报告 Claude 的 ACP 方式有没有按 API 计费的凭据：登记里的环境变量，
// 或 Claude Code 设置文件里的 env / apiKeyHelper（第三方网关、按量 Key 都写在这里）。
// 只读设置文件，不读登录凭据文件。Anthropic 2026-02 的说法：个人订阅只能用于 Claude Code
// 与 claude.ai，经 Agent SDK 不行——所以没有 API 凭据时不启动 ACP 适配器（D2）。
func claudeACPHasAPIAuth(env map[string]string) bool {
	for _, k := range []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN"} {
		if strings.TrimSpace(env[k]) != "" {
			return true
		}
	}
	path := claudeSettingsPath()
	if path == "" {
		return false
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var settings struct {
		Env          map[string]string `json:"env"`
		APIKeyHelper string            `json:"apiKeyHelper"`
	}
	if json.Unmarshal(raw, &settings) != nil {
		return false
	}
	if strings.TrimSpace(settings.APIKeyHelper) != "" {
		return true
	}
	for _, k := range []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN"} {
		if strings.TrimSpace(settings.Env[k]) != "" {
			return true
		}
	}
	return false
}

// errClaudeACPNeedsKey 是 D2 拦下时给人的话。
func errClaudeACPNeedsKey() error {
	return apierror.FailedPrecondition(apierror.DomainAgentBridge,
		"Claude Code 的 ACP 方式需要 API Key（Anthropic 规定个人订阅只能在 Claude Code 自己的命令行里用）。"+
			"请在编码工具页给它配 API Key，或改用运行台里的 Claude Code")
}

// delegateHint 告诉 ACP 方式运行的工具可以转派及查询当前工作台已同步的邮箱（与运行台终端里给的说明同义）。
const delegateHint = "\n\n[Aranea 平台工具提示]\n" +
	"1) 协同转派：需要另一个编码工具帮忙时，可在终端运行 `fleetctl delegate --agent <工具 key> --task \"<要它做的事>\"`（在当前进度副本上独立执行），并用 `fleetctl delegate-status --task <任务 id>` 查看结果。\n" +
	"2) 工作台邮箱：当用户要求查看/检索邮件时，直接运行 `fleetctl mail-list --today`（或 `fleetctl mail-list --limit 20` / `--unread` / `--query \"关键词\"`）以及 `fleetctl mail-read --id <邮件ID>` 读取 Aranea 工作台已同步的邮箱，无需依赖本机邮件客户端或飞书邮箱。"

// ---------- 本机命令行会话：接着做 ----------

// localSessionRoots 测试里可换成临时目录。
var localSessionRoots = sessionimport.DefaultLocalRoots

// LocalSessionView 是带上对应项目的本机会话。
type LocalSessionView struct {
	sessionimport.LocalSession
	ProjectName string
}

func normPath(p string) string {
	p = filepath.Clean(strings.TrimSpace(p))
	if runtime.GOOS == "windows" {
		p = strings.ToLower(p)
	}
	return p
}

// projectForDir 找包含该目录的已登记项目（最深的那个）。
func projectForDir(projects []*agentbridge.CodingProject, dir string) *agentbridge.CodingProject {
	d := normPath(dir)
	var best *agentbridge.CodingProject
	for _, p := range projects {
		if p == nil || strings.TrimSpace(p.Path) == "" {
			continue
		}
		root := normPath(p.Path)
		if d == root || strings.HasPrefix(d, root+string(filepath.Separator)) {
			if best == nil || len(normPath(best.Path)) < len(root) {
				best = p
			}
		}
	}
	return best
}

// ListLocalSessions 列出本机最近的 Claude Code / Codex 会话，并对上已登记的项目。
func (s *AgentBridgeService) ListLocalSessions(ctx context.Context) ([]LocalSessionView, error) {
	ctx = withAgentBridgeWorkspace(ctx)
	projects, err := s.projects.List(ctx, workspace.IDFromContext(ctx))
	if err != nil {
		return nil, err
	}
	items := sessionimport.ListLocalSessions(localSessionRoots(), 30)
	out := make([]LocalSessionView, 0, len(items))
	for _, it := range items {
		v := LocalSessionView{LocalSession: it}
		if p := projectForDir(projects, it.CWD); p != nil {
			v.ProjectName = p.Name
		}
		out = append(out, v)
	}
	return out, nil
}

// LocalContinueInput 是「接着本机会话做」的入参。
type LocalContinueInput struct {
	Tool, NativeID, AgentKey, Prompt, WorkspaceMode, Permission, RequestID, Actor string
}

var localToolLabel = map[string]string{"claude": "Claude Code", "codex": "Codex"}

// ContinueLocalSession 把本机一段会话整理成交接说明，交给登记的编码工具在对应项目里接着做。
func (s *AgentBridgeService) ContinueLocalSession(ctx context.Context, in LocalContinueInput) (*agentbridge.DispatchResult, error) {
	ctx = withAgentBridgeWorkspace(ctx)
	ws := workspace.IDFromContext(ctx)
	ls, sess, err := sessionimport.FindLocalSession(localSessionRoots(), in.Tool, in.NativeID)
	if err != nil {
		return nil, apierror.NotFound(apierror.DomainAgentBridge, "找不到这段本机会话")
	}
	projects, err := s.projects.List(ctx, ws)
	if err != nil {
		return nil, err
	}
	project := projectForDir(projects, sess.CWD)
	if project == nil {
		return nil, apierror.FailedPrecondition(apierror.DomainAgentBridge, "这段会话所在的目录（%s）还没登记成项目，先在编码工具页登记", sess.CWD)
	}
	agentKey := strings.TrimSpace(in.AgentKey)
	reason := ""
	if agentKey == "" {
		d, err := s.RouteAgent(ctx, ws)
		if err != nil {
			return nil, err
		}
		agentKey, reason = d.AgentKey, d.Reason
	}
	agentRow, err := s.agents.GetByKey(ctx, ws, agentKey)
	if err != nil {
		return nil, err
	}
	from := localToolLabel[in.Tool]
	turns := sessionimport.BudgetTurns(sess.Turns, 12000)
	perm := in.Permission
	if perm == "" {
		perm = agentbridge.PermissionManual
	}
	bundle := sessionimport.BuildHandoffBundle(from, agentRow.DisplayName, perm, permissionModesFor(agentRow), sess.CWD, "", "", turns)
	var b strings.Builder
	b.WriteString("这是接着本机 " + from + " 里的一段会话做。")
	if in.WorkspaceMode == agentbridge.WorkspaceProjectDir {
		b.WriteString("工作目录就是那段会话所在的项目，之前的改动（包括没提交的）都在。")
	} else {
		b.WriteString("你在一份隔离工作树里，起点是项目的默认分支；那段会话里没提交的改动不在这里，需要时先核对。")
	}
	b.WriteString("\n\n" + bundle.MarkdownPrompt)
	prompt := strings.TrimSpace(in.Prompt)
	if prompt == "" {
		prompt = "先核对当前目录与 git status，再接着把这件事做完。"
	}
	b.WriteString("\n## 这次要做的\n" + clip(prompt, continueBriefMax))
	note := fmt.Sprintf("从本机 %s 会话接着做（%d 轮对话：%s）", from, ls.Turns, ls.Title)
	return s.dispatchCodingInput(ctx, agentbridge.DispatchInput{
		AgentKey: agentKey, ProjectQuery: project.Name, Prompt: b.String(), Origin: "import",
		RequestID: in.RequestID, RequestActor: in.Actor, CheckpointLabel: prompt,
		TaskChoice: agentbridge.TaskChoice{WorkspaceMode: in.WorkspaceMode, Permission: in.Permission},
	}, note, reason)
}
