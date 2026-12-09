package fleet

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/loggateway"
)

// 编码工具接 aranea 网关（多套餐汇聚 P0）：编码工具页给每个工具选「用什么」——官方订阅（默认）
// 或网关里的某个成员 / 路由组。选了网关时，运行台启动该工具时只在进程环境里注入网关地址与
// 「每终端一把」的短期虚拟密钥（用途 = 编码命令行，只许调选定的模型），终端关掉即吊销。
// 不改 ~/.claude/settings.json、~/.codex/config.toml 等用户文件。

// AgentGateway 是一个工具接网关的设置。Target 为空 = 用工具自己的官方订阅 / 登录。
type AgentGateway struct {
	ID        string `json:"id"`
	Target    string `json:"target"`          // 网关成员 ID 或路由组 ID
	Small     string `json:"small,omitempty"` // Claude Code 的轻量模型；空 = 同 Target
	Workspace string `json:"workspace"`       // 发密钥用的工作区（设置时的工作区，与成员登记处一致）
	UpdatedAt string `json:"updated_at,omitempty"`
}

const (
	kindAgentGateway = "agent_gateway"
	gatewayKeyTTL    = 24 * time.Hour
	// codexGatewayKeyEnv 是 Codex 自定义提供方读密钥的环境变量名（model_providers.aranea.env_key）。
	codexGatewayKeyEnv = "ARANEA_GW_KEY"
)

// gatewayTools 是支持自定义模型地址、能接网关的工具。
var gatewayTools = map[string]bool{"claude": true, "codex": true, "gemini": true}

// SupportsGateway：这个工具能不能接网关。
func SupportsGateway(id string) bool { return gatewayTools[id] }

// GatewayPort 是运行台向内嵌 AI 网关要虚拟密钥的口子（装配时登记，fleet 不反向依赖 llmgateway）。
type GatewayPort interface {
	// IssueCodingKey 发一把「编码命令行」用途的短期密钥，只许调 models。
	IssueCodingKey(workspaceID, taskID, agent string, models []string, ttl time.Duration) (keyID, token string, err error)
	RevokeKey(keyID string)
	// HasModel：这个工作区看不看得到这个成员或路由组。
	HasModel(workspaceID, model string) bool
	// Choices 列出这个工作区能给编码工具用的成员与路由组。
	Choices(workspaceID string) []GatewayChoice
}

// GatewayChoice 是编码工具能接的一个网关模型（成员或路由组）。
type GatewayChoice struct {
	ID           string
	Kind         string // member | group
	Label        string
	AuthKind     string
	Plan         bool
	RemainingPct int    // -1 = 不知道
	ResetAt      string // RFC3339；空 = 不知道
	Tokens5h     int64
	Members      []string
	Strategy     string
}

// GatewayChoices 列出能接的网关模型；ready=false 表示网关没启动。
func GatewayChoices(workspaceID string) (items []GatewayChoice, ready bool) {
	p := getGatewayPort()
	if p == nil {
		return nil, false
	}
	return p.Choices(workspaceID), true
}

var gatewayPort atomic.Pointer[GatewayPort]

// SetGatewayPort 登记网关口子（nil 清除）。
func SetGatewayPort(p GatewayPort) {
	if p == nil {
		gatewayPort.Store(nil)
		return
	}
	gatewayPort.Store(&p)
}

func getGatewayPort() GatewayPort {
	if p := gatewayPort.Load(); p != nil {
		return *p
	}
	return nil
}

// issuedGatewayKeys 记「终端 / 任务 → 发出的网关密钥」，关终端或任务结束时吊销。
type issuedGatewayKeys struct {
	mu sync.Mutex
	m  map[string][]string
}

var gwKeys = issuedGatewayKeys{m: map[string][]string{}}

func (k *issuedGatewayKeys) add(owner, keyID string) {
	k.mu.Lock()
	k.m[owner] = append(k.m[owner], keyID)
	k.mu.Unlock()
}

func (k *issuedGatewayKeys) take(owner string) []string {
	k.mu.Lock()
	defer k.mu.Unlock()
	ids := k.m[owner]
	delete(k.m, owner)
	return ids
}

// revokeGatewayKeys 吊销某终端或某任务名下的全部网关密钥。
func revokeGatewayKeys(owner string) {
	ids := gwKeys.take(owner)
	if p := getGatewayPort(); p != nil {
		for _, id := range ids {
			p.RevokeKey(id)
		}
	}
}

// GetAgentGateway 读某工具接网关的设置；没设过 = 官方订阅。
func (u *Usecase) GetAgentGateway(ctx context.Context, id string) AgentGateway {
	g, err := u.loadAgentGateway(ctx, id)
	if err != nil {
		u.lg.Warn("fleet agent gateway read failed", loggateway.Str("agent", id), loggateway.Err(err))
	}
	return g
}

func (u *Usecase) loadAgentGateway(ctx context.Context, id string) (AgentGateway, error) {
	g, _, err := getDoc[AgentGateway](ctx, u.store, kindAgentGateway, id)
	g.ID = id
	return g, err
}

// SetAgentGateway 保存某工具「用什么」。Target 为空 = 改回官方订阅。
func (u *Usecase) SetAgentGateway(ctx context.Context, in AgentGateway) (AgentGateway, error) {
	in.ID = strings.TrimSpace(in.ID)
	in.Target, in.Small, in.Workspace = strings.TrimSpace(in.Target), strings.TrimSpace(in.Small), strings.TrimSpace(in.Workspace)
	if !SupportsGateway(in.ID) {
		return AgentGateway{}, apierror.BadRequest(domain, "这个工具不支持自定义模型地址，只能用它自己的订阅或 Key")
	}
	if in.Target == "" {
		in.Small = ""
	} else {
		p := getGatewayPort()
		if p == nil {
			return AgentGateway{}, apierror.Unavailable(domain, "AI 网关没有启动")
		}
		for _, m := range []string{in.Target, in.Small} {
			if m != "" && (!modelRe.MatchString(m) || !p.HasModel(in.Workspace, m)) {
				return AgentGateway{}, apierror.BadRequest(domain, "网关里没有这个模型或路由组："+m)
			}
		}
	}
	in.UpdatedAt = nowString()
	return in, putDoc(ctx, u.store, kindAgentGateway, in.ID, in)
}

// gatewayLaunch 是一次接网关启动要加的东西。
type gatewayLaunch struct {
	keyID string
	env   map[string]string // 覆盖或新增
	drop  []string          // 从继承环境里去掉（免得用户自己的 Key 抢先）
	args  []string
}

// planGatewayLaunch 为一次启动发密钥并给出注入项；工具没接网关返回 ok=false。
// owner 是吊销用的归属（终端 ID 或任务 ID）。
func (u *Usecase) planGatewayLaunch(tool, owner, taskID string) (gatewayLaunch, bool, error) {
	if !SupportsGateway(tool) {
		return gatewayLaunch{}, false, nil
	}
	// 读失败不能当成「没接网关」：那会悄悄改用官方订阅，所以直接拦下这次启动
	b, err := u.loadAgentGateway(context.Background(), tool)
	if err != nil {
		return gatewayLaunch{}, false, apierror.Unavailable(domain, "读不到这个工具的网关设置，稍后再试")
	}
	if b.Target == "" {
		return gatewayLaunch{}, false, nil
	}
	p := getGatewayPort()
	if p == nil || strings.TrimSpace(u.opts.ServerURL) == "" {
		return gatewayLaunch{}, false, apierror.Unavailable(domain, "这个工具设成了走 aranea 网关，但网关没有启动；可在编码工具页改回官方订阅")
	}
	small := b.Small
	if small == "" {
		small = b.Target
	}
	models := []string{b.Target}
	if small != b.Target {
		models = append(models, small)
	}
	keyID, token, err := p.IssueCodingKey(b.Workspace, taskID, tool, models, gatewayKeyTTL)
	if err != nil {
		u.lg.Warn("fleet gateway key issue failed", loggateway.Str("agent", tool), loggateway.Err(err))
		return gatewayLaunch{}, false, apierror.Unavailable(domain, "向 aranea 网关要密钥失败："+err.Error())
	}
	gwKeys.add(owner, keyID)
	return gatewayLaunchFor(tool, strings.TrimRight(u.opts.ServerURL, "/")+"/gw", token, b.Target, small, keyID), true, nil
}

// gatewayLaunchFor 按工具给出环境变量与启动参数（纯函数，便于测试）。
func gatewayLaunchFor(tool, gwBase, token, model, small, keyID string) gatewayLaunch {
	l := gatewayLaunch{keyID: keyID}
	switch tool {
	case "claude":
		l.env = map[string]string{
			"ANTHROPIC_BASE_URL":             gwBase,
			"ANTHROPIC_AUTH_TOKEN":           token,
			"ANTHROPIC_MODEL":                model,
			"ANTHROPIC_SMALL_FAST_MODEL":     small,
			"ANTHROPIC_DEFAULT_OPUS_MODEL":   model,
			"ANTHROPIC_DEFAULT_SONNET_MODEL": model,
			"ANTHROPIC_DEFAULT_HAIKU_MODEL":  small,
		}
		// 用户自己的 Key / OAuth 令牌，以及「宿主替我管登录」的会话标记（后端跑在另一个 Claude Code 会话里时会继承到）
		// 都会让 Claude Code 改用订阅凭据而不是网关密钥（2026-12-08 走查实测：带标记时发的是 sk-ant 开头的 OAuth 令牌）。
		l.drop = []string{"ANTHROPIC_API_KEY", "CLAUDE_CODE_OAUTH_TOKEN", "CLAUDE_CODE_SDK_HAS_HOST_AUTH_REFRESH",
			"CLAUDE_CODE_ENTRYPOINT", "CLAUDE_CODE_CHILD_SESSION", "CLAUDECODE"}
	case "codex":
		l.env = map[string]string{codexGatewayKeyEnv: token}
		// 值不是合法 TOML 时 Codex 按字符串读，所以不加引号（也避开 .cmd 垫片对引号的限制）。
		l.args = []string{
			"-c", "model_providers.aranea.name=aranea",
			"-c", "model_providers.aranea.base_url=" + gwBase + "/v1",
			"-c", "model_providers.aranea.env_key=" + codexGatewayKeyEnv,
			"-c", "model_providers.aranea.wire_api=responses",
			"-c", "model_provider=aranea",
			"-c", "model=" + model,
		}
	case "gemini":
		l.env = map[string]string{
			"GOOGLE_GEMINI_BASE_URL":    gwBase,
			"GEMINI_API_KEY":            token,
			"GEMINI_DEFAULT_AUTH_TYPE":  "gemini-api-key",
			"GOOGLE_GENAI_USE_VERTEXAI": "false",
		}
		l.drop = []string{"GOOGLE_API_KEY"}
		l.args = []string{"-m", model}
	}
	return l
}

// applyEnv 把 KEY=VALUE 列表里要覆盖 / 去掉的项换掉（不留重名，免得子进程读到旧值）。
func applyEnv(env []string, set map[string]string, drop []string) []string {
	if len(set) == 0 && len(drop) == 0 {
		return env
	}
	skip := map[string]bool{}
	for _, k := range drop {
		skip[strings.ToUpper(k)] = true
	}
	for k := range set {
		skip[strings.ToUpper(k)] = true
	}
	out := make([]string, 0, len(env)+len(set))
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		if !skip[strings.ToUpper(k)] {
			out = append(out, kv)
		}
	}
	for k, v := range set {
		out = append(out, k+"="+v)
	}
	return out
}

// GatewayEnvForACP 给 ACP 方式运行的 Claude Code 任务注入网关（工具设成走网关时）；
// 返回 nil = 没接网关。密钥归属任务，任务结束（RevokeTaskTokens）时吊销。
func (u *Usecase) GatewayEnvForACP(tool, taskID string, env map[string]string) (map[string]string, error) {
	if tool != "claude" || strings.TrimSpace(taskID) == "" {
		return nil, nil
	}
	l, ok, err := u.planGatewayLaunch(tool, "task:"+taskID, taskID)
	if err != nil || !ok {
		return nil, err
	}
	out := make(map[string]string, len(env)+len(l.env))
	for k, v := range env {
		out[k] = v
	}
	for _, k := range l.drop {
		delete(out, k)
	}
	for k, v := range l.env {
		out[k] = v
	}
	return out, nil
}
