package service

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"aranea-agents/internal/agentbridge/acp"
	"aranea-agents/internal/biz/agentbridge"
	"aranea-agents/internal/biz/fleet"
	"aranea-agents/internal/biz/knowledge"
	"aranea-agents/internal/tools/preview"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/safego"
)

// acpSummaryLimit ACP 输出在入库、通知与 API 前的截断上限。
const acpSummaryLimit = 4000

// selfLaunchCommand 是注册表 command 字段的内置 shim 哨兵："@self" 解析为
// 宿主进程自身可执行文件。配合 args=["acp-shim","--base-url=…",…] 复用
// admin 二进制的通用 shim 子命令，实现 OpenAI 兼容工具零新增二进制接入。
const selfLaunchCommand = "@self"

// resolveLaunchCommand 把 "@self" 解析为宿主可执行文件绝对路径；裸命令名先在运行台
// 一键安装目录里找（如装在 D:\...\CLI\npm 的 claude-agent-acp），找不到再原样返回交 PATH
// 解析。解析失败回退原值（交 spawn/探针路径给出诊断）。
func resolveLaunchCommand(command string) string {
	if c := strings.TrimSpace(command); c != selfLaunchCommand {
		if c != "" && !strings.ContainsAny(c, `/\`) {
			if p, ok := fleet.LookInCLIRoot(c); ok {
				return p
			}
		}
		return command
	}
	exe, err := os.Executable()
	if err != nil {
		return command
	}
	return exe
}

// acpSessionFactory 是 agentbridge.SessionFactory 的生产实现：
// 按 agent 注册信息 spawn ACP 子进程并完成 initialize 握手；command 为 fleet:<工具 id> 的
// 编码 agent 改在运行台终端里执行（见 fleet.BridgeSession）。
type acpSessionFactory struct{}

// fleetBridge 是运行台用例，由 provideFleetUsecase 装配时登记。不进 wire 图：会话工厂先于运行台构造，
// 且 cmd/admin 的 wire 生成当前因既有漂移失败（2026-11-20 登记），改依赖关系就得手改 wire_gen。
var fleetBridge atomic.Pointer[fleet.Usecase]

// SetFleetBridge 登记运行台用例，fleet:<工具 id> 的编码 agent 由它执行。
func SetFleetBridge(u *fleet.Usecase) { fleetBridge.Store(u) }

// NewACPSessionFactory 构造 ACP 会话工厂（Wire 装配用）。
func NewACPSessionFactory() agentbridge.SessionFactory {
	return acpSessionFactory{}
}

// resolveCodingProjectPath 优先使用当前进程可直接访问的路径；在容器部署模式下，
// 若数据库登记的是宿主机路径（如 E:\teamwork\docs），则复用 ARANEA_VAULT_PATH_MAPS 解析为容器内挂载点。
func resolveCodingProjectPath(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if info, err := os.Stat(trimmed); err == nil && info.IsDir() {
		return trimmed
	}
	if mapped, ok := knowledge.ResolveVaultRoot(trimmed); ok {
		if info, err := os.Stat(mapped); err == nil && info.IsDir() {
			return mapped
		}
	}
	return trimmed
}

func (acpSessionFactory) PrepareCheckout(ctx context.Context, task *agentbridge.CodingTask, project *agentbridge.CodingProject) (string, error) {
	fl := fleetBridge.Load()
	if fl == nil {
		return "", apierror.Unavailable(apierror.DomainAgentBridge, "编码工作区服务未就绪")
	}
	projPath := resolveCodingProjectPath(project.Path)
	w, err := fl.PrepareCodingCheckout(ctx, task.ID, project.ID, projPath)
	if err != nil {
		return "", err
	}
	if w.ID == "" {
		return projPath, nil
	}
	return w.Path, nil
}

func (acpSessionFactory) ResumeCheckout(ctx context.Context, task *agentbridge.CodingTask, project *agentbridge.CodingProject) (string, error) {
	fl := fleetBridge.Load()
	if fl == nil {
		return "", apierror.Unavailable(apierror.DomainAgentBridge, "编码工作区服务未就绪")
	}
	projPath := resolveCodingProjectPath(project.Path)
	w, err := fl.CodingCheckout(ctx, task.ID, project.ID, projPath)
	if err != nil {
		return "", err
	}
	if w.ID == "" {
		return projPath, nil
	}
	return w.Path, nil
}

func (acpSessionFactory) FinishCheckout(ctx context.Context, taskID string) error {
	fleet.RevokeTaskTokens(taskID) // 任务结束：收回 ACP 子进程的回连令牌
	if fl := fleetBridge.Load(); fl != nil {
		return fl.FinishCodingCheckout(ctx, taskID)
	}
	return nil
}

// Spawn 启动子进程 + initialize 握手。会话（session/new）延迟到
// Prompt 时建立——cwd 在派发解析项目后才确定。
func (acpSessionFactory) Spawn(ctx context.Context, agent *agentbridge.CodingAgent) (agentbridge.ACPSession, error) {
	var session agentbridge.ACPSession
	wantModel := agentbridge.TaskModelFromContext(ctx)
	useBridgeTUI := fleet.IsBridgeCommand(agent.Command)
	launchCmd := agent.Command
	launchArgs := agent.Args
	if useBridgeTUI {
		if fl := fleetBridge.Load(); fl != nil {
			if acpCmd, acpArgs, acpModel, acpEffort, ok := fl.ResolveBridgeACP(agent, wantModel.Model, wantModel.Effort); ok {
				useBridgeTUI = false
				launchCmd = acpCmd
				launchArgs = acpArgs
				wantModel.Model = acpModel
				wantModel.Effort = acpEffort
			}
		}
	}

	if useBridgeTUI {
		fl := fleetBridge.Load()
		if fl == nil {
			return nil, apierror.Unavailable(apierror.DomainAgentBridge, "运行台不可用（数据层未就绪）")
		}
		bridge, err := fl.NewBridgeSession(agent)
		if err != nil {
			return nil, sanitizeBridgeError(err)
		}
		bridge.SetBridgeTaskID(agentbridge.TaskIDFromContext(ctx))
		if wantModel != (agentbridge.TaskModel{}) {
			bridge.SetTaskModel(wantModel.Model, wantModel.Effort) // 这次任务指定的模型：放进启动参数
		}
		session = bridge
	} else {
		env := agent.Env
		args := launchArgs
		if fl := fleetBridge.Load(); fl != nil {
			env = fl.ToolEnvForACP(launchCmd, env) // 编码工具页存的 API Key（如 DeepSeek Harness）
		}
		args, env = fleet.NativeMemoryIsolationForACPMap(launchCmd, args, env)
		if fl := fleetBridge.Load(); fl != nil && isClaudeACPCommand(launchCmd) {
			// 编码工具页把 Claude Code 设成走 aranea 网关：注入网关地址与任务级密钥（算作 API 方式，满足 D2）
			gwEnv, err := fl.GatewayEnvForACP("claude", agentbridge.TaskIDFromContext(ctx), env)
			if err != nil {
				return nil, sanitizeBridgeError(err)
			}
			if gwEnv != nil {
				env = gwEnv
			}
		}
		if isClaudeACPCommand(launchCmd) && !claudeACPHasAPIAuth(env) {
			return nil, errClaudeACPNeedsKey()
		}
		hint := ""
		if fl := fleetBridge.Load(); fl != nil {
			// 让 ACP 方式运行的任务也能 fleetctl delegate：任务级令牌 + fleetctl 所在目录进 PATH
			if extra := fl.TaskCLIEnv(agentbridge.TaskIDFromContext(ctx), os.Getenv("PATH")); extra != nil {
				merged := make(map[string]string, len(env)+len(extra))
				for k, v := range env {
					merged[k] = v
				}
				for k, v := range extra {
					merged[k] = v
				}
				env, hint = merged, delegateHint
			}
		}
		client, err := acp.Start(ctx, acp.SpawnOptions{
			Command: resolveLaunchCommand(launchCmd),
			Args:    args,
			Env:     env,
		}, nil)
		if err != nil {
			return nil, sanitizeBridgeError(err)
		}
		session = &acpSession{client: client, firstPromptSuffix: hint, want: wantModel}
	}
	return sanitizedBridgeSession{ACPSession: session}, nil
}

type sanitizedBridgeSession struct {
	agentbridge.ACPSession
}

func sanitizeBridgeHandler(h agentbridge.EventHandler) agentbridge.EventHandler {
	if h == nil {
		return nil
	}
	return sanitizedBridgeEventHandler{inner: h}
}

func (s sanitizedBridgeSession) Prepare(ctx context.Context, cwd string, h agentbridge.EventHandler) (string, error) {
	preparer, ok := s.ACPSession.(agentbridge.ACPSessionPreparer)
	if !ok {
		return "", agentbridge.ErrProviderSessionUnsupported
	}
	id, err := preparer.Prepare(ctx, cwd, sanitizeBridgeHandler(h))
	return id, sanitizeBridgeError(err)
}

func (s sanitizedBridgeSession) Load(ctx context.Context, cwd, sessionID string) error {
	loader, ok := s.ACPSession.(agentbridge.ACPSessionLoader)
	if !ok {
		return agentbridge.ErrProviderSessionUnsupported
	}
	return sanitizeBridgeError(loader.Load(ctx, cwd, sessionID))
}

func (s sanitizedBridgeSession) Capabilities() agentbridge.SessionCapabilities {
	caps, ok := s.ACPSession.(agentbridge.ACPSessionCapabilities)
	if !ok {
		return agentbridge.SessionCapabilities{}
	}
	return caps.Capabilities()
}

func (s sanitizedBridgeSession) SessionID() string {
	id, ok := s.ACPSession.(agentbridge.ACPSessionIdentifier)
	if !ok {
		return ""
	}
	return id.SessionID()
}

func (s sanitizedBridgeSession) Prompt(ctx context.Context, cwd, prompt string, h agentbridge.EventHandler) (string, error) {
	summary, err := s.ACPSession.Prompt(ctx, cwd, prompt, sanitizeBridgeHandler(h))
	return preview.RedactAndTruncate(summary, acpSummaryLimit), sanitizeBridgeError(err)
}

type sanitizedBridgeEventHandler struct {
	inner agentbridge.EventHandler
}

func (h sanitizedBridgeEventHandler) OnUpdate(kind, text string) {
	h.inner.OnUpdate(kind, preview.RedactAndTruncate(text, acpSummaryLimit))
}

func (h sanitizedBridgeEventHandler) OnPermission(ctx context.Context, title string, opts []agentbridge.PermissionOption) (string, error) {
	safeOpts := make([]agentbridge.PermissionOption, len(opts))
	copy(safeOpts, opts)
	for i := range safeOpts {
		safeOpts[i].Name = ""
	}
	return h.inner.OnPermission(ctx, preview.RedactAndTruncate(title, acpSummaryLimit), safeOpts)
}

type sanitizedBridgeError struct {
	cause   error
	message string
}

func (e sanitizedBridgeError) Error() string { return e.message }
func (e sanitizedBridgeError) Unwrap() error { return e.cause }

func sanitizeBridgeError(err error) error {
	if err == nil {
		return nil
	}
	return sanitizedBridgeError{cause: err, message: preview.RedactAndTruncate(err.Error(), acpSummaryLimit)}
}

// acpSession 包装 ACP client，实现 agentbridge.ACPSession。
type acpSession struct {
	client *acp.Client

	mu        sync.Mutex
	sessID    string // session/new 或 session/load 返回的真实 ACP 会话 ID
	collector *acpEventCollector
	// firstPromptSuffix 只在第一次提示后面附上（转派说明）
	firstPromptSuffix string
	// want 是这次任务指定的模型与思考强度：建会话后按适配器列出的配置项设上
	want agentbridge.TaskModel
}

// Prepare 创建真实 ACP 会话；Prompt 复用此会话，不重复调用 session/new。
func (s *acpSession) Prepare(ctx context.Context, cwd string, h agentbridge.EventHandler) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sessID != "" {
		if s.collector == nil {
			s.collector = &acpEventCollector{h: h}
			s.client.SetHandler(s.collector)
		} else {
			s.collector.setHandler(h)
		}
		return s.sessID, nil
	}
	collector := &acpEventCollector{h: h}
	s.client.SetHandler(collector)
	created, err := s.client.NewSessionDetailed(ctx, cwd)
	if err != nil {
		return "", err
	}
	s.sessID = created.SessionID
	s.collector = collector
	for _, note := range applyTaskModel(ctx, s.client, created.SessionID, created.ConfigOptions, s.want) {
		if h != nil {
			h.OnUpdate(araneaNoteKind, note)
		}
	}
	return created.SessionID, nil
}

// configSetter 是能设会话配置项的 ACP 客户端（测试可替换）。
type configSetter interface {
	SetConfigOption(ctx context.Context, sessionID, configID, value string) error
}

// applyTaskModel 按适配器在 session/new 里列出的配置项，设上这次任务指定的模型（category=model）与
// 思考强度（category=thought_level）。适配器没列出这个值就不设，返回一句说明，按工具默认做。
func applyTaskModel(ctx context.Context, c configSetter, sessionID string, opts []acp.SessionConfigOption, want agentbridge.TaskModel) []string {
	var notes []string
	for _, pick := range []struct{ category, value, what string }{
		{"model", want.Model, "模型"},
		{"thought_level", want.Effort, "思考强度"},
	} {
		if pick.value == "" {
			continue
		}
		var opt *acp.SessionConfigOption
		for i := range opts {
			if opts[i].Category == pick.category {
				opt = &opts[i]
				break
			}
		}
		if opt == nil || !slices.Contains(opt.Values(), pick.value) {
			notes = append(notes, fmt.Sprintf("这个工具这次不认%s「%s」，按它的默认%s做", pick.what, pick.value, pick.what))
			continue
		}
		if err := c.SetConfigOption(ctx, sessionID, opt.ID, pick.value); err != nil {
			notes = append(notes, fmt.Sprintf("没能把%s设成「%s」，按默认做", pick.what, pick.value))
			continue
		}
		notes = append(notes, fmt.Sprintf("这次用%s「%s」", pick.what, pick.value))
	}
	return notes
}

// Load 显式加载既有 ACP 会话，不发送 prompt。
func (s *acpSession) Load(ctx context.Context, cwd, sessionID string) error {
	if err := s.client.LoadSession(ctx, sessionID, cwd); err != nil {
		return err
	}
	s.mu.Lock()
	s.sessID = sessionID
	s.mu.Unlock()
	return nil
}

func (s *acpSession) Capabilities() agentbridge.SessionCapabilities {
	caps := s.client.Capabilities()
	return agentbridge.SessionCapabilities{
		LoadSession:      caps.LoadSession,
		ForkSession:      caps.ForkSession,
		ModelSwitch:      caps.ModelSwitch,
		NativeResume:     caps.NativeResume,
		ProviderRollback: caps.ProviderRollback,
		ActiveSteering:   caps.ActiveSteering,
	}
}

func (s *acpSession) SessionID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessID
}

// Prompt 建立 ACP 会话（cwd）并阻塞执行至 agent 完成，返回结果摘要
// （累积 agent_message_chunk 文本，截断 4000 字符）。流式更新与审批经 h 转发。
func (s *acpSession) Prompt(ctx context.Context, cwd, prompt string, h agentbridge.EventHandler) (string, error) {
	sessID, err := s.Prepare(ctx, cwd, h)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	collector := s.collector
	s.mu.Unlock()
	if collector != nil {
		collector.setHandler(h)
	}

	s.mu.Lock()
	if s.firstPromptSuffix != "" {
		prompt += s.firstPromptSuffix
		s.firstPromptSuffix = ""
	}
	s.mu.Unlock()
	stopReason, err := s.client.Prompt(ctx, sessID, prompt)
	if err != nil {
		return "", err
	}
	summary := ""
	if collector != nil {
		summary = collector.summary()
	}
	if stopReason == acp.StopReasonCancelled {
		return summary, context.Canceled
	}
	return summary, nil
}

// Cancel 通知 agent 取消当前 prompt（未建立会话时 no-op）。
func (s *acpSession) Cancel(context.Context) error {
	s.mu.Lock()
	sessID := s.sessID
	s.mu.Unlock()
	if sessID == "" {
		return nil
	}
	return s.client.Cancel(sessID)
}

// Close 关闭连接并终止子进程。幂等。
func (s *acpSession) Close() error {
	s.client.Close()
	return nil
}

// Kill M4（设计「活跃性监管」§D）：cancel 宽限期后强制终止整个进程组
// （Windows taskkill /T /F，Unix 负 pgid）。语义=「动作发出即成功」：
// 底层 Process.Kill 等待退出无超时保证，故异步发出并以 ctx 兜底，不允许永久阻塞调用方。
func (s *acpSession) Kill(ctx context.Context) error {
	done := make(chan struct{})
	safego.GoBackground("agentbridge.session.kill", func() {
		s.client.Proc().Kill()
		close(done)
	})
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Ping M4（设计「活跃性监管」§A L-protocol）：`_aranea/ping` 探测透传。
// 任何合法 JSON-RPC 响应（含 -32601 Method not found）即 pong。
func (s *acpSession) Ping(ctx context.Context) error {
	return s.client.Ping(ctx)
}

// ProcessPID M4 P0-2b：子进程 PID（Windows 为进程组根），任务行持久化/重启收割用。
func (s *acpSession) ProcessPID() int { return s.client.Proc().PID() }

// acpEventCollector 将 acp.SessionHandler 适配到 agentbridge.EventHandler，
// 同时累积 agent_message_chunk 文本作为结果摘要。
type acpEventCollector struct {
	h agentbridge.EventHandler

	mu            sync.Mutex
	text          strings.Builder
	seenToolCalls map[string]string // toolCallId -> 已发出的最佳标题，避免 tool_call_update 刷屏重复空壳事件
}

func isPlaceholderToolTitle(s string) bool {
	t := strings.TrimSpace(s)
	switch strings.ToLower(t) {
	case "", "tool_call", "tool_call_update", "thinking", "working", "running":
		return true
	}
	return t == "继续处理任务中" || t == "正在处理" || t == "处理中"
}

func summarizeToolInput(toolKind string, raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return ""
	}
	pickStr := func(keys ...string) string {
		for _, k := range keys {
			if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		}
		return ""
	}
	if cmd := pickStr("command", "cmd", "script"); cmd != "" {
		firstLine := strings.TrimSpace(strings.SplitN(cmd, "\n", 2)[0])
		if len([]rune(firstLine)) > 96 {
			firstLine = string([]rune(firstLine)[:96]) + "…"
		}
		return "$ " + firstLine
	}
	if p := pickStr("path", "file_path", "filePath", "target_file", "filename"); p != "" {
		switch strings.ToLower(toolKind) {
		case "edit", "write":
			return "编辑 " + p
		case "read":
			return "读取 " + p
		default:
			return p
		}
	}
	if q := pickStr("query", "pattern", "url", "description"); q != "" {
		if len([]rune(q)) > 80 {
			q = string([]rune(q)[:80]) + "…"
		}
		return q
	}
	return ""
}

func (c *acpEventCollector) setHandler(h agentbridge.EventHandler) {
	c.mu.Lock()
	c.h = h
	c.mu.Unlock()
}

func (c *acpEventCollector) handler() agentbridge.EventHandler {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.h
}

// OnUpdate 实现 acp.SessionHandler（在 conn 读循环同步调用，必须快速返回）。
func (c *acpEventCollector) OnUpdate(_ context.Context, n acp.SessionNotification) {
	kind := n.Update.Kind
	text := ""
	if n.Update.Content != nil {
		text = n.Update.Content.Text
	}
	if kind == "tool_call" || kind == "tool_call_update" {
		title := strings.TrimSpace(n.Update.Title)
		inputHint := summarizeToolInput(n.Update.ToolKind, n.Update.RawInput)
		if isPlaceholderToolTitle(title) {
			if inputHint != "" {
				title = inputHint
			} else if n.Update.ToolKind != "" {
				title = "工具 · " + n.Update.ToolKind
			}
		} else if inputHint != "" && text == "" {
			text = inputHint
		}
		// tool_call_update 是同一工具调用的进度帧：只在补充了新标题/失败诊断时才再记一次，杜绝「tool_call_update」空壳刷屏
		if kind == "tool_call_update" {
			c.mu.Lock()
			prev := ""
			if c.seenToolCalls != nil && n.Update.ToolCallID != "" {
				prev = c.seenToolCalls[n.Update.ToolCallID]
			}
			sameOrEmpty := (isPlaceholderToolTitle(title) || title == prev) && n.Update.Status != "failed"
			if !sameOrEmpty && n.Update.ToolCallID != "" {
				if c.seenToolCalls == nil {
					c.seenToolCalls = map[string]string{}
				}
				c.seenToolCalls[n.Update.ToolCallID] = title
			}
			c.mu.Unlock()
			if sameOrEmpty {
				return
			}
			kind = "tool_call"
		} else if n.Update.ToolCallID != "" {
			c.mu.Lock()
			if c.seenToolCalls == nil {
				c.seenToolCalls = map[string]string{}
			}
			c.seenToolCalls[n.Update.ToolCallID] = title
			c.mu.Unlock()
		}
		if title != "" {
			if text != "" && text != title {
				text = title + "\n" + text
			} else {
				text = title
			}
		}
	}
	if kind == "agent_message_chunk" && text != "" {
		c.mu.Lock()
		// 上限截断：防止超长输出撑爆内存（摘要语义，非全文转录）。
		if c.text.Len() < acpSummaryLimit {
			c.text.WriteString(text)
		}
		c.mu.Unlock()
	}
	if h := c.handler(); h != nil {
		h.OnUpdate(kind, text)
	}
}

// OnPermission 实现 acp.SessionHandler（独立 goroutine 调用，可阻塞）。
// M1 透传到 service 注入的 handler（默认取首选项放行，M2 起中继确认卡片）。
func (c *acpEventCollector) OnPermission(ctx context.Context, req acp.PermissionRequestParams) (acp.PermissionResult, error) {
	opts := make([]agentbridge.PermissionOption, 0, len(req.Options))
	for _, o := range req.Options {
		opts = append(opts, agentbridge.PermissionOption{
			OptionID: o.OptionID,
			Name:     o.Name,
			Kind:     o.Kind,
		})
	}
	h := c.handler()
	if h == nil {
		return acp.PermissionResult{Outcome: acp.PermissionOutcome{Outcome: acp.PermissionOutcomeCancelled}}, nil
	}
	optionID, err := h.OnPermission(ctx, req.ToolCall.Title, opts)
	if err != nil {
		return acp.PermissionResult{Outcome: acp.PermissionOutcome{Outcome: acp.PermissionOutcomeCancelled}}, nil
	}
	return acp.PermissionResult{Outcome: acp.PermissionOutcome{
		Outcome:  acp.PermissionOutcomeSelected,
		OptionID: optionID,
	}}, nil
}

// summary 返回累积的摘要文本（截断 4000 字符）。
func (c *acpEventCollector) summary() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return preview.RedactAndTruncate(c.text.String(), acpSummaryLimit)
}

// --- interface guards ---

var (
	_ agentbridge.ACPSession      = (*acpSession)(nil)
	_ agentbridge.ProviderSession = (*acpSession)(nil)
	_ agentbridge.ProviderSession = sanitizedBridgeSession{}
	_ agentbridge.SessionFactory  = acpSessionFactory{}
	_ acp.SessionHandler          = (*acpEventCollector)(nil)
)
