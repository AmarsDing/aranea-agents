package fleet

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"aranea-agents/internal/biz/agentbridge"
	"aranea-agents/pkg/apierror"
)

// BridgeCommandPrefix 标记「在运行台终端里执行」的编码 agent：agentbridge 里 command 登记为 fleet:<工具 id>。
// 这样编码工具页、coding_* 工具（aranea 的 Agent、Graph 的 Agent 节点）、工作台「派给 AI」
// 都能把活派给运行台里的九家 CLI，执行过程同时在运行台终端里实时可见。
const BridgeCommandPrefix = "fleet:"

// IsBridgeCommand 报告 agentbridge 登记的命令是不是运行台终端。
func IsBridgeCommand(cmd string) bool {
	return strings.HasPrefix(strings.TrimSpace(cmd), BridgeCommandPrefix)
}

var bridgeOptions = []agentbridge.PermissionOption{
	{OptionID: "approve", Name: "批准", Kind: "allow_once"},
	{OptionID: "reject", Name: "拒绝", Kind: "reject_once"},
}

// BridgeSession 实现 agentbridge.ACPSession：一次派发 = 运行台里一个终端。
type BridgeSession struct {
	u      *Usecase
	preset AgentPreset
	mode   string
	args   []string
	// model / effort 是这次任务指定的模型与思考强度（空 = 工具设置里的）
	model, effort string
	// bridgeTaskID 是 agentbridge 编码任务 ID（非 Git 目录没有 worktree 时也靠它把终端与编码任务关联起来）
	bridgeTaskID string

	// effective 是这次派活实际生效的档位（派活指定的，否则是工具设置里的）
	effective string
	// lastAutoSig / autoAskCount 防止同一确认框对自动按键无响应时陷入每秒刷屏死循环
	lastAutoSig  string
	autoAskCount int
	// seen 是提示发出时、每次确认时屏幕上已有的行（启动画面、确认菜单）：最后的回复不要它们
	seen map[string]bool
	// promptHead 是提示的开头：屏幕上回显提示的行不算回复
	promptHead string
	// promptText 是整句提示（空白归一）：输入框把提示折成几行回显时，每一行都是它的一段
	promptText string
	// cwd 是工作目录：带着它的行是各家的状态栏
	cwd string

	mu        sync.Mutex
	term      string
	cancelled bool
}

var _ agentbridge.ACPSession = (*BridgeSession)(nil)

// ResolveBridgeACP 检查 fleet:<id> 登记的编码工具是否具备原生 ACP v1 协议支持（如豆包 CLI 2.40+ 的 --acp）。
// 若具备且已安装，返回其可执行文件路径、ACP 启动参数及工具级默认模型/推理强度，由 agentbridge 直接走原生 ACP 流式协议，
// 避免伪终端 TUI 屏幕抓取、逐字打字及自更新弹窗干扰，同时保留原生多轮会话恢复与无损 Markdown 列表输出。
func (u *Usecase) ResolveBridgeACP(agent *agentbridge.CodingAgent, overrideModel, overrideEffort string) (command string, args []string, acpModel, acpEffort string, ok bool) {
	if u == nil || agent == nil || !IsBridgeCommand(agent.Command) {
		return "", nil, "", "", false
	}
	id := strings.TrimPrefix(strings.TrimSpace(agent.Command), BridgeCommandPrefix)
	p, found := findPreset(id)
	if !found || !p.Available || len(p.ACPArgs) == 0 {
		return "", nil, "", "", false
	}
	setting := u.GetAgentSetting(u.ctx, p.ID)
	effectiveMode := setting.Mode
	switch agent.DefaultAutonomy {
	case "full":
		effectiveMode = PermFull
	case "workspace":
		effectiveMode = PermAutoEdit
	case "manual":
		effectiveMode = PermManual
	}
	chosenModel := strings.TrimSpace(overrideModel)
	if chosenModel == "" {
		chosenModel = strings.TrimSpace(setting.Model)
	}
	chosenEffort := strings.TrimSpace(overrideEffort)
	if chosenEffort == "" {
		chosenEffort = strings.TrimSpace(setting.Effort)
	}
	outArgs := append([]string(nil), p.ACPArgs...)
	switch p.ID {
	case "doubao":
		switch effectiveMode {
		case PermFull:
			outArgs = append(outArgs, "-y")
		case PermAutoEdit:
			outArgs = append(outArgs, "--permission-mode", "auto")
		case PermManual:
			outArgs = append(outArgs, "--permission-mode", "default")
		}
		acpModel, acpEffort = chosenModel, chosenEffort
	case "codebuddy":
		switch effectiveMode {
		case PermFull:
			outArgs = append(outArgs, "--permission-mode", "bypassPermissions")
		case PermAutoEdit:
			outArgs = append(outArgs, "--permission-mode", "acceptEdits")
		case PermManual:
			outArgs = append(outArgs, "--permission-mode", "default")
		}
		outArgs = append(outArgs, withModel(p, chosenModel, chosenEffort, setting.Args)...)
	case "gemini":
		outArgs = append(outArgs, "--skip-trust")
		switch effectiveMode {
		case PermFull:
			outArgs = append(outArgs, "--yolo")
		case PermAutoEdit:
			outArgs = append(outArgs, "--approval-mode", "auto_edit")
		case PermManual:
			outArgs = append(outArgs, "--approval-mode", "default")
		}
		outArgs = append(outArgs, withModel(p, chosenModel, chosenEffort, setting.Args)...)
	case "trae":
		switch effectiveMode {
		case PermFull:
			outArgs = append(outArgs, "-y")
		case PermAutoEdit:
			outArgs = append(outArgs, "--permission-mode", "auto")
		case PermManual:
			outArgs = append(outArgs, "--permission-mode", "default")
		}
		outArgs = append(outArgs, withModel(p, chosenModel, chosenEffort, setting.Args)...)
	case "opencode":
		if effectiveMode == PermFull && p.FullAccessFlag != "" {
			outArgs = append(outArgs, strings.Fields(p.FullAccessFlag)...)
		}
		outArgs = append(outArgs, setting.Args...)
		acpModel, acpEffort = chosenModel, chosenEffort
	case "antigravity":
		switch effectiveMode {
		case PermFull:
			outArgs = append(outArgs, "--dangerously-skip-permissions")
		case PermAutoEdit:
			outArgs = append(outArgs, "--mode", "accept-edits")
		}
		outArgs = append(outArgs, withModel(p, chosenModel, chosenEffort, setting.Args)...)
		acpModel, acpEffort = chosenModel, chosenEffort
	case "deepseek":
		if u.toolKey(p) == "" && dshHasLocalAccountCred() {
			if patchFile := writeDeepSeekPatch("acp-account.patch.yml", "- id: acp\n  config:\n    provider: deepseek-account\n    model: deepseek-v4-flash\n"); patchFile != "" {
				outArgs = append(outArgs, "--patch", patchFile)
			}
		}
		outArgs = append(outArgs, setting.Args...)
		acpModel, acpEffort = chosenModel, chosenEffort
	default:
		outArgs = append(outArgs, setting.Args...)
		acpModel, acpEffort = chosenModel, chosenEffort
	}
	outArgs = append(outArgs, agent.Args...)
	cmdPath := p.ResolvedPath
	if cmdPath == "" {
		cmdPath = p.Command
	}
	return cmdPath, outArgs, acpModel, acpEffort, true
}

// NewBridgeSession 按编码 agent 的登记建会话。autonomy：full = 完全放权，workspace = 自动改文件，其余用工具默认设置。
func (u *Usecase) NewBridgeSession(agent *agentbridge.CodingAgent) (*BridgeSession, error) {
	id := strings.TrimPrefix(strings.TrimSpace(agent.Command), BridgeCommandPrefix)
	p, ok := findPreset(id)
	if !ok || p.ID == "shell" {
		return nil, apierror.BadRequest(domain, "运行台没有这个工具："+id)
	}
	if !p.Available {
		if runtime.GOOS != "windows" && strings.TrimSpace(os.Getenv("ARANEA_VAULT_PATH_MAPS")) != "" {
			return nil, apierror.FailedPrecondition(domain, p.Label+" 安装在宿主机环境，当前后端处于容器模式无法拉起本机 CLI（请执行 docker\\host.ps1 -Action up 切换宿主机后端）")
		}
		return nil, apierror.FailedPrecondition(domain, p.Label+" 未安装，可在运行台「CLI 工具」里一键安装")
	}
	if err := validateArgs(agent.Args); err != nil {
		return nil, err
	}
	b := &BridgeSession{u: u, preset: p}
	switch agent.DefaultAutonomy {
	case "full":
		if p.FullAccessFlag != "" {
			b.mode = PermFull
		}
	case "workspace":
		if p.AutoEditFlag != "" {
			b.mode = PermAutoEdit
		}
	case "manual": // 这次任务明确要逐项确认：不沿用工具设置里的放权档位
		b.mode = PermManual
	}
	if len(agent.Args) > 0 {
		b.args = agent.Args
	}
	return b, nil
}

// SetTaskModel 记下这次任务指定的模型与思考强度；启动终端时放进启动参数（工具不支持选模型时忽略）。
func (b *BridgeSession) SetTaskModel(model, effort string) {
	b.model, b.effort = strings.TrimSpace(model), strings.TrimSpace(effort)
}

// SetBridgeTaskID 记下所属的编码任务 ID，供前端会话中心将运行台底层终端归并到同一编码任务视图。
func (b *BridgeSession) SetBridgeTaskID(taskID string) {
	b.bridgeTaskID = strings.TrimSpace(taskID)
}

// launchArgs 是这次启动的附加参数：任务指定了模型时放在最前（工具设置里的附加参数照带）；
// Codex 与 Grok 在编码桥接终端禁用备用屏（--no-alt-screen），保留完整滚出历史，避免长列表回复被 32 行备用屏截断。
func (b *BridgeSession) launchArgs(ctx context.Context) []string {
	needInline := b.preset.ID == "codex" || b.preset.ID == "grok"
	if b.model == "" && b.effort == "" && !needInline {
		return b.args
	}
	base := b.args
	if base == nil {
		base = b.u.GetAgentSetting(ctx, b.preset.ID).Args
	}
	out := append([]string(nil), base...)
	if needInline && !slices.Contains(out, "--no-alt-screen") {
		out = append(out, "--no-alt-screen")
	}
	if b.model != "" || b.effort != "" {
		out = withModel(b.preset, b.model, b.effort, out)
	}
	return out
}

// 平台自己的信号（不算 agent 的一轮进展）：启动说明、画面快照。
const (
	bridgeNoteKind   = "_aranea/note"
	bridgeScreenKind = "_aranea/screen"
)

// Prompt 在 cwd 对应的运行台 worktree 里起终端、送提示，阻塞到这一轮做完；确认框经 h.OnPermission 交给人。
func (b *BridgeSession) Prompt(ctx context.Context, cwd, prompt string, h agentbridge.EventHandler) (string, error) {
	w, err := b.u.workspaceByPath(ctx, cwd)
	if err != nil {
		return "", err
	}
	b.cwd = w.Path
	b.promptText = strings.Join(strings.Fields(prompt), " ")
	if r := []rune(b.promptText); len(r) > 24 {
		b.promptHead = string(r[:24])
	} else {
		b.promptHead = string(r)
	}
	// 实际生效的档位：派活时指定的，否则是工具设置里的（与 startTerminal 的 launchMode 同口径）
	b.effective = b.mode
	if b.effective == "" {
		b.effective = b.u.GetAgentSetting(ctx, b.preset.ID).Mode
	}
	// 目录是用户自己登记的工作目录：目录信任框自动过，不再当成一次确认来问人
	title := "编码任务 · " + truncate(prompt, 24)
	if w.CodingTaskID != "" {
		prompt += "\n\n完成后使用 fleetctl report --outcome succeeded --body \"结果与验证\" 汇报；失败或无法执行请使用 --outcome failed。" +
			"\n测试失败或遇到看不懂的报错时，可运行 fleetctl memory --query \"<报错首行>\" 查本仓库是否有同类问题的已验证修法；查到的做法要先对照当前代码确认再用。"
		if b.u.codingDelegator() != nil {
			prompt += fmt.Sprintf("\n需要另一个编码工具帮忙（换个模型复核、并行调研一块）时，可运行 fleetctl delegate --agent <工具 key> --task \"<要它做的事>\"："+
				"它在你当前进度的副本上单独做，不会改你的工作树；之后用 fleetctl delegate-status --task <返回的任务 id> 看结果。最多同时转派 %d 个。", MaxDelegatesPerTask)
		}
	}
	dispatchID := w.CodingTaskID
	if dispatchID == "" {
		dispatchID = b.bridgeTaskID
	}
	info, err := b.u.startTerminal(w, sessionSpec{WorkspaceID: w.ID, Agent: b.preset.ID, Prompt: prompt, Mode: b.mode, Args: b.launchArgs(ctx),
		TrustKey: b.preset.TrustKey, Title: title, TaskID: w.CodingTaskID, DispatchID: dispatchID, Role: "coding"})
	if err != nil {
		return "", err
	}
	b.mu.Lock()
	b.term = info.ID
	b.mu.Unlock()
	h.OnUpdate(bridgeNoteKind, fmt.Sprintf("在运行台「%s」里启动 %s（%s）", w.Name, b.preset.Label, w.Path))
	out, err := b.watch(ctx, info.ID, h)
	if err == nil && strings.TrimSpace(out) != "" {
		// 做完时把终端里的最终输出当作它的回复
		h.OnUpdate("agent_message_chunk", out)
	}
	return out, err
}

// bridgePoll 是 watch 的轮询间隔（测试里调小）。
var bridgePoll = time.Second

func (b *BridgeSession) watch(ctx context.Context, id string, h agentbridge.EventHandler) (string, error) {
	var lastExcerpt string
	var lastUpdate, lastBeat time.Time
	var unconfirmedSince time.Time
	snapped := false
	tick := time.NewTicker(bridgePoll)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-tick.C:
		}
		if b.isCancelled() {
			return "", errors.New("已取消")
		}
		s, ok := b.u.Session(id)
		if !ok {
			return "", errors.New("运行台终端已被关闭")
		}
		ti := s.Info()
		now := time.Now()
		if ti.Role == "coding" && ti.TaskID != "" {
			s.mu.Lock()
			outcome, summary := s.codingOutcome, s.codingSummary
			s.mu.Unlock()
			if outcome == "succeeded" {
				return summary, nil
			}
			if outcome == "failed" {
				return "", fmt.Errorf("编码工具汇报失败: %s", summary)
			}
			if ti.Status == StatusWorking {
				unconfirmedSince = time.Time{}
			}
			if ti.Status == StatusDone && s.promptSent() {
				if unconfirmedSince.IsZero() {
					unconfirmedSince = now
				}
				if now.Sub(unconfirmedSince) > 2*time.Minute {
					return "", errors.New("执行中断：编码工具未汇报可确认的结果，工作树可供检查")
				}
			}
		}
		// 画面快照只用来刷新「最近一句」：TUI 的框线、转圈每次重绘都不一样，当成回复会把对话刷成乱码
		if ex := transcriptTail(s.ReadText(6), 3); ex != "" && ex != lastExcerpt && now.Sub(lastUpdate) >= 3*bridgePoll {
			h.OnUpdate(bridgeScreenKind, ex)
			lastExcerpt, lastUpdate, lastBeat = ex, now, now
		} else if now.Sub(lastBeat) >= 10*bridgePoll {
			h.OnUpdate("_aranea/heartbeat", "")
			lastBeat = now
		}
		// 工具自己的弹窗（订阅 / 额度提示，带「Don't show again」）：它不会自己走开，派活也不会有结果，直接说清楚
		if blocked := strings.ToLower(strings.Join(strings.Fields(s.ReadText(20)), " ")); strings.Contains(blocked, "show again") {
			return "", fmt.Errorf("%s 停在它自己的提示框上（订阅 / 额度提示，带「Don't show again」），不会继续做。在运行台里打开这个终端处理一次后再派活", b.preset.Label)
		}
		// 提示发出之前屏幕上的东西（启动画面、额度提醒、上次的建议）都记下来：最后的回复不要它。
		// 只记到发出前一刻——发出后一秒内就出现的字可能已经是回复
		if !snapped {
			if s.promptSent() {
				snapped = true
			} else {
				b.remember(s.ReadText(400))
			}
		}
		switch ti.Status {
		case StatusExited, StatusFailed:
			return "", fmt.Errorf("%s 已退出（%d）：%s", b.preset.Label, ti.ExitCode, s.ReadText(8))
		case StatusDone:
			if ti.Role == "coding" && ti.TaskID != "" {
				continue
			}
			// 提示还没送进去就「做完」了：那是自动过目录信任框时按的回车被算成了一轮（Qoder，2026-11-22 实测，
			// 把启动画面当回复交了回来）。等提示发出、真做完一轮再收
			if !s.promptSent() {
				continue
			}
			return b.answer(s.ReadText(400)), nil
		case StatusNeedsInput:
			if err := b.ask(ctx, s, h); err != nil {
				return "", err
			}
		}
	}
}

// wantsYesNoLine 识别需要整行输入 y/n + 回车的行缓冲确认提示（如豆包 CLI 的「是否现在更新？ [Y/N]」）。
func wantsYesNoLine(screen string) bool {
	s := strings.ToLower(strings.Join(strings.Fields(screen), " "))
	return strings.Contains(s, "[y/n]") || strings.Contains(s, "(y/n)") || strings.Contains(s, "请输入 y") || strings.Contains(s, "输入 n 跳过")
}

// ask 把确认框交给人，按人的决定按键，再等确认框消失（免得同一个框问两次）。
func (b *BridgeSession) ask(ctx context.Context, s *Session, h agentbridge.EventHandler) error {
	screen := s.ReadText(14)
	kind := classifyWaiting(screen)
	if kind == ReadyNeedLogin {
		return fmt.Errorf("%s 需要先登录（%s）。在运行台「CLI 工具」里打开它完成登录后再派活", b.preset.Label, b.preset.LoginHint)
	}
	sig := strings.TrimSpace(transcriptTail(screen, 3))
	if sig == b.lastAutoSig {
		b.autoAskCount++
	} else {
		b.lastAutoSig = sig
		b.autoAskCount = 0
	}

	opt := ""
	switch {
	case kind == ReadySelfUpdate && b.autoAskCount < 2:
		// CLI 启动时的自更新询问（如豆包 CLI「是否现在更新？ [Y/N]」）：派活期间自动选 N 跳过并继续执行任务
		opt = "reject"
		if b.autoAskCount == 0 {
			h.OnUpdate(bridgeNoteKind, "检测到 "+b.preset.Label+" 版本更新提示，已自动跳过以继续当前任务")
		}
	case kind == ReadyNeedTrust && b.autoAskCount < 2:
		// 用户登记的工作目录：信任框不问人
		opt = "approve"
	case b.effective == PermFull && b.autoAskCount < 2:
		// 工具设置成「完全放权」：它仍弹出的确认框按用户的设置直接允许；若连续两次仍卡在同一画面则转交人工
		opt = "approve"
		if b.autoAskCount == 0 {
			h.OnUpdate(bridgeNoteKind, "已按「完全放权」自动确认："+transcriptTail(screen, 2))
		}
	default:
		var err error
		opt, err = h.OnPermission(ctx, b.preset.Label+" 请求确认：\n"+transcriptTail(screen, 10), bridgeOptions)
		if err != nil {
			return err
		}
	}
	ynLine := wantsYesNoLine(screen)
	key := orDefault(b.preset.RejectKey, "\x1b")
	if ynLine {
		key = "n\r"
	}
	if opt == "approve" {
		key = orDefault(b.preset.ApproveKey, "\r")
		if ynLine {
			key = "y\r"
		}
		if kind == ReadyNeedTrust && b.preset.TrustKey != "" {
			key = b.preset.TrustKey
		}
	}
	// 确认菜单也记下来：答过之后它还留在屏幕上方，不算回复
	b.remember(s.ReadText(400))
	if err := s.Write([]byte(key)); err != nil {
		return err
	}
	for i := 0; i < 15; i++ {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(bridgePoll):
		}
		if s.Info().Status != StatusNeedsInput {
			return nil
		}
	}
	return nil
}

// transcriptTail 把终端回放压成摘要：TUI 每次重绘都会重复输入框、提示、转圈行，
// 每行只留最后一次出现、去掉转圈行，再取末 n 行——agent 的回复因此不被界面框挤掉。
func transcriptTail(text string, n int) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		lines[i] = contentOf(l)
	}
	last := map[string]int{}
	for i, t := range lines {
		last[t] = i
	}
	var out []string
	for i, t := range lines {
		if t == "" || last[t] != i || strings.IndexFunc(t, isSpinner) >= 0 || isUIChrome(t) {
			continue
		}
		out = append(out, t)
	}
	if len(out) > n {
		out = out[len(out)-n:]
	}
	return strings.Join(out, "\n")
}

// remember 记下屏幕上已有的行（按去掉框线后的文字）。
func (b *BridgeSession) remember(text string) {
	if b.seen == nil {
		b.seen = map[string]bool{}
	}
	for _, l := range strings.Split(text, "\n") {
		if t := contentOf(l); t != "" {
			b.seen[t] = true
		}
	}
}

// answer 是做完时的回复：屏幕最后一段里，提示发出、确认之后才出现的行；一行都没有就退回整段尾部。
func (b *BridgeSession) answer(text string) string {
	all := transcriptTail(text, answerMaxLines)
	var fresh []string
	for _, l := range strings.Split(all, "\n") {
		if b.seen[l] {
			continue
		}
		// Grok 在回复右边贴一列时间（「…近4000亿元    10:33 PM」）
		l = strings.TrimSpace(clockTail.ReplaceAllString(l, ""))
		if l == "" || b.seen[l] || b.isEcho(l) || isStepLine(l) {
			continue
		}
		// 输入框折行留下的提示词残尾（如末 2~5 个字「复。」）只出现在正式回复第一行之前
		if len(fresh) == 0 && b.isPromptTailFragment(l) {
			continue
		}
		// Qoder 在正式回复前会输出「Thinking ...」推理块，正式回复首行以「▪ 」开头：遇到「▪ 」时丢弃前面的思考草稿
		if strings.HasPrefix(l, "▪ ") && len(fresh) > 0 && strings.EqualFold(fresh[0], "Thinking") {
			fresh = fresh[:0]
		}
		fresh = append(fresh, normalizeTUIBullet(l))
	}
	if len(fresh) == 0 {
		return all
	}
	return strings.Join(fresh, "\n")
}

// normalizeTUIBullet 将各家 TUI 渲染列表时的圆点符号（「• • 」「● - 」「▪ - 」「• 」）还原为标准 Markdown 列表「- 」，
// 让前端 Markdown 渲染器直接生成清晰的 <ul><li> 列表结构（保留单行「● DONE」之类普通前缀不动）。
func normalizeTUIBullet(l string) string {
	for _, dup := range []string{"• • ", "● • ", "• - ", "● - ", "▪ - ", "▪ • "} {
		if strings.HasPrefix(l, dup) {
			return "- " + strings.TrimSpace(strings.TrimPrefix(l, dup))
		}
	}
	if strings.HasPrefix(l, "• ") {
		return "- " + strings.TrimSpace(strings.TrimPrefix(l, "• "))
	}
	if strings.HasPrefix(l, "▪ ") {
		return strings.TrimSpace(strings.TrimPrefix(l, "▪ "))
	}
	return l
}

// isPromptTailFragment 识别窄输入框折行后残留在首行的提示词末尾短碎片（2~5 字）。
func (b *BridgeSession) isPromptTailFragment(l string) bool {
	if b.promptText == "" {
		return false
	}
	n := strings.Join(strings.Fields(l), " ")
	rl := len([]rune(n))
	return rl >= 2 && rl < 6 && strings.HasSuffix(b.promptText, n)
}

// answerMaxLines 是回复最多取的行数（屏幕一行算一行）。
const answerMaxLines = 200

var (
	// clockTail 行尾的时间戳
	clockTail = regexp.MustCompile(`\s{2,}\d{1,2}:\d{2}(?:\s?[AP]M)?$`)
	// toolCallLine 工具调用的过程行：「● Web Search("…")」「• Searched the web for …」
	toolCallLine = regexp.MustCompile(`^[●•]\s+(?:(?:[A-Z][A-Za-z]*\s?)+\(|(?:Searched|Browsing|Explored|Ran|Read|Edited|Called)\b)|^Found \d+ results? for `)
)

// isEcho 这一行是提示的回显、输入框（含工具给的下一句建议），或带工作目录的状态栏。
func (b *BridgeSession) isEcho(l string) bool {
	if strings.HasPrefix(l, "❯") || strings.HasPrefix(l, "›") || strings.HasPrefix(l, "> ") {
		return true
	}
	if b.promptHead != "" && strings.Contains(l, b.promptHead) {
		return true
	}
	if b.cwd != "" && strings.Contains(strings.ToLower(l), strings.ToLower(b.cwd)) {
		return true
	}
	n := strings.Join(strings.Fields(l), " ")
	return len([]rune(n)) >= 6 && strings.Contains(b.promptText, n)
}

// isStepLine 过程行（搜了什么、想了多久、用了多久）：过程在运行台终端里看，对话里只留回复。
func isStepLine(l string) bool {
	for _, p := range []string{"⎿", "♦", "◈", "◇", "∴", "▣", "✻", "✔", "+ Thought"} {
		if strings.HasPrefix(l, p) {
			return true
		}
	}
	if strings.Contains(l, "ERROR rmcp::") || strings.Contains(l, "WARN rmcp::") {
		return true
	}
	return toolCallLine.MatchString(l)
}

// contentOf 去掉一行两头的框线（TUI 把回复、输入框画在 │ … │ 里），只留里面的字；整行都是框线的返回空。
func contentOf(line string) string {
	t := strings.TrimFunc(strings.TrimSpace(line), func(r rune) bool { return isBoxRune(r) || r == ' ' })
	if strings.IndexFunc(t, func(r rune) bool { return !isBoxRune(r) && r != ' ' }) < 0 {
		return ""
	}
	// 空的输入框只剩一个提示符
	if t == ">" || t == "❯" || t == "›" {
		return ""
	}
	return t
}

func isBoxRune(r rune) bool { return (r >= 0x2500 && r <= 0x257F) || r == '|' }

// uiChrome 是各家 TUI 每屏都画的提示行（快捷键、模式、模型切换、小贴士），不是 agent 的回复。
var uiChrome = []string{
	"shift+tab", "ctrl+", "esc to", "? for shortcuts", "/model to change", "to interrupt",
	"to toggle", "↵ send", "tip:",
	// 想 / 答的过程行和空输入框的占位字（Grok、Codex、CodeBuddy、豆包，2026-11-21 实测）
	"thinking…", "thinking...", "responding…", "thought for", "worked for", "to do anything", "for the next task",
	// 状态栏（Grok、Codex、Cursor、Claude，实测）
	"[dashboard]", "click here to upgrade", "help improve grok", "/status",
	"add a follow-up", "run everything", "of your weekly limit",
}

// progressLine 是「Waking… (2s · streaming)」「Responding… (0s • esc…)」这类进度行（CodeBuddy、豆包，2026-11-21 实测）。
var progressLine = regexp.MustCompile(`…\s*\(\d+s\b`)

func isUIChrome(line string) bool {
	// 一个字母都没有的行是转圈、计数器的碎片（「/ 2 2」「◦ 3」「8.1」）
	if strings.IndexFunc(line, unicode.IsLetter) < 0 {
		return true
	}
	l := strings.ToLower(line)
	for _, p := range uiChrome {
		if strings.Contains(l, p) {
			return true
		}
	}
	return progressLine.MatchString(line)
}

func orDefault(v, d string) string {
	if v == "" {
		return d
	}
	return v
}

func (b *BridgeSession) isCancelled() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.cancelled
}

func (b *BridgeSession) session() (*Session, bool) {
	b.mu.Lock()
	id := b.term
	b.mu.Unlock()
	if id == "" {
		return nil, false
	}
	return b.u.Session(id)
}

// Cancel 先按 Ctrl+C 请 agent 停下，Prompt 随即以「已取消」返回。
func (b *BridgeSession) Cancel(context.Context) error {
	b.mu.Lock()
	b.cancelled = true
	b.mu.Unlock()
	if s, ok := b.session(); ok {
		return s.Write([]byte{0x03})
	}
	return nil
}

// Kill 结束终端进程（标签和输出留在运行台里可回看）。
func (b *BridgeSession) Kill(context.Context) error {
	if s, ok := b.session(); ok {
		s.Kill()
	}
	return nil
}

// Ping 终端还在跑就算活着。
func (b *BridgeSession) Ping(context.Context) error {
	s, ok := b.session()
	if !ok {
		return nil // 还没起终端（Prompt 之前）
	}
	if st := s.Info().Status; st == StatusExited || st == StatusFailed {
		return errors.New("终端已退出")
	}
	return nil
}

// ProcessPID 返回终端进程 PID。
func (b *BridgeSession) ProcessPID() int {
	if s, ok := b.session(); ok {
		return s.Info().PID
	}
	return 0
}

// Close 结束进程，免得每次派活都留下一个空闲的 CLI 进程；终端输出留在运行台。
func (b *BridgeSession) Close() error {
	s, ok := b.session()
	if !ok {
		return nil
	}
	s.Kill()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	tick := time.NewTicker(40 * time.Millisecond)
	defer tick.Stop()
	for {
		status := s.Info().Status
		if status == StatusExited || status == StatusFailed {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}

// workspaceByPath 找路径与 cwd 相同的 worktree（含主检出）。编码工具与运行台共用项目登记，主检出总能找到。
func (u *Usecase) workspaceByPath(ctx context.Context, cwd string) (Workspace, error) {
	ws, err := u.ListWorkspaces(ctx, "", false)
	if err != nil {
		return Workspace{}, err
	}
	want := filepath.Clean(cwd)
	for _, w := range ws {
		if strings.EqualFold(filepath.Clean(w.Path), want) && w.Status == WorkspaceReady {
			return w, nil
		}
	}
	return Workspace{}, apierror.NotFound(domain, "运行台里没有这个目录的项目："+cwd)
}
