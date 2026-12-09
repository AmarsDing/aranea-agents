package agentbridge

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"aranea-agents/pkg/apierror"
)

// 派单选工具（精灵派活 / 工作台不指定工具时）：只看能核实的事实——
// 有没有启用、能不能直接干活（登录 / 目录信任）、额度还剩多少、手上压着几个任务、
// 走不走结构化协议。按任务内容「谁更擅长」不在这里猜：那由精灵按用户原话和
// 可派对象清单自己挑，服务端只在没指定时兜底，并把理由说清楚。

// 就绪状态（与运行台 fleet.Ready* 同值；空 = 还没看到过）。
const (
	ReadinessReady     = "ready"
	ReadinessNeedLogin = "need_login"
	ReadinessNeedTrust = "need_trust"
	// ReadinessNeedAPIKey：Claude 的 ACP 方式没配 API Key（个人订阅只能在 Claude Code 自己的命令行里用，D2）。
	ReadinessNeedAPIKey = "need_api_key"
)

// 额度节奏（与运行台 fleet.Verdict* 同值）。
const (
	QuotaUnderused = "underused"
	QuotaOnTrack   = "on_track"
	QuotaUnknown   = "unknown"
	QuotaFast      = "fast"
	QuotaExhausted = "exhausted"
)

// RouteCandidate 是一个可派的编码工具在派单那一刻的状况。
type RouteCandidate struct {
	AgentKey    string
	DisplayName string
	Enabled     bool
	// Readiness 是运行台最近一次看到的上手状态：ready / need_login / need_trust / 空（没看到过）。
	Readiness string
	// Quota 是最紧的额度窗口的节奏判断；QuotaUsed 是该窗口已用百分比（<0 未知），QuotaWindow 是窗口名。
	Quota       string
	QuotaUsed   float64
	QuotaWindow string
	// Structured：走 ACP 结构化协议（状态、审批、结束信号由工具自己报，比看终端画面准）。
	Structured bool
	// Active 是这个工具手上没结束的任务数。
	Active int
}

// RouteDecision 是选中的工具和给人看的理由。
type RouteDecision struct {
	AgentKey string
	Reason   string
}

func readinessRank(r string) int {
	switch r {
	case ReadinessReady:
		return 0
	case "":
		return 1
	default: // 要登录 / 要信任目录：派过去也会停在那一步等人
		return 2
	}
}

func quotaRank(q string) int {
	switch q {
	case QuotaUnderused:
		return 0
	case QuotaOnTrack:
		return 1
	case QuotaFast:
		return 3
	case QuotaExhausted:
		return 4
	default:
		return 2
	}
}

// RouteAgent 在已启用的工具里挑一个：能直接干活的优先，其次额度宽裕的、走结构化协议的，
// 最后按 preference 的先后。全都忙满时报冲突，没有启用的工具时报「去添加工具」。
func RouteAgent(cands []RouteCandidate, preference []string) (RouteDecision, error) {
	pref := map[string]int{}
	for i, k := range preference {
		pref[k] = i + 1
	}
	prefIdx := func(k string) int {
		if i, ok := pref[k]; ok {
			return i
		}
		return len(preference) + 1
	}
	var enabled, open []RouteCandidate
	for _, c := range cands {
		if !c.Enabled {
			continue
		}
		enabled = append(enabled, c)
		if c.Active < MaxConcurrentPerAgent {
			open = append(open, c)
		}
	}
	if len(enabled) == 0 {
		return RouteDecision{}, apierror.NotFound(apierror.DomainAgentBridge,
			"no enabled coding agent; add one in coding tools settings")
	}
	if len(open) == 0 {
		return RouteDecision{}, apierror.Conflict(apierror.DomainAgentBridge,
			"all enabled coding agents are busy (limit %d active tasks each), retry later", MaxConcurrentPerAgent)
	}
	sort.SliceStable(open, func(i, j int) bool {
		a, b := open[i], open[j]
		if ra, rb := readinessRank(a.Readiness), readinessRank(b.Readiness); ra != rb {
			return ra < rb
		}
		if qa, qb := quotaRank(a.Quota), quotaRank(b.Quota); qa != qb {
			return qa < qb
		}
		if a.Structured != b.Structured {
			return a.Structured
		}
		if pa, pb := prefIdx(a.AgentKey), prefIdx(b.AgentKey); pa != pb {
			return pa < pb
		}
		return a.AgentKey < b.AgentKey
	})
	best := open[0]
	return RouteDecision{AgentKey: best.AgentKey, Reason: routeReason(best, enabled)}, nil
}

func candidateName(c RouteCandidate) string {
	if strings.TrimSpace(c.DisplayName) != "" {
		return c.DisplayName
	}
	return c.AgentKey
}

// QuotaPhrase 把额度状况说成一句人话（空 = 没有可核实的额度数据）。
func QuotaPhrase(c RouteCandidate) string {
	used := ""
	if c.QuotaUsed >= 0 && c.QuotaWindow != "" {
		used = fmt.Sprintf("（%s 窗口已用 %.0f%%）", c.QuotaWindow, c.QuotaUsed)
	}
	switch c.Quota {
	case QuotaUnderused:
		return "额度宽裕" + used
	case QuotaOnTrack:
		return "额度正常" + used
	case QuotaFast:
		return "额度用得偏快" + used
	case QuotaExhausted:
		return "额度已用完" + used
	}
	return ""
}

// ReadinessPhrase 把上手状态说成一句人话。
func ReadinessPhrase(r string) string {
	switch r {
	case ReadinessReady:
		return "已登录，能直接干活"
	case ReadinessNeedLogin:
		return "需要先登录"
	case ReadinessNeedTrust:
		return "需要先信任项目目录"
	case ReadinessNeedAPIKey:
		return "ACP 方式要配 API Key（个人订阅请用运行台里的 Claude Code）"
	}
	return "登录状态未知"
}

func routeReason(best RouteCandidate, all []RouteCandidate) string {
	parts := []string{ReadinessPhrase(best.Readiness)}
	if q := QuotaPhrase(best); q != "" {
		parts = append(parts, q)
	}
	if best.Structured {
		parts = append(parts, "走结构化协议，进度和审批更准")
	}
	reason := "选了 " + candidateName(best) + "：" + strings.Join(parts, "；")
	var skipped []string
	for _, c := range all {
		if c.AgentKey == best.AgentKey {
			continue
		}
		switch {
		case c.Active >= MaxConcurrentPerAgent:
			skipped = append(skipped, candidateName(c)+"手上任务已满")
		case readinessRank(c.Readiness) == 2:
			skipped = append(skipped, candidateName(c)+ReadinessPhrase(c.Readiness))
		case c.Quota == QuotaExhausted:
			skipped = append(skipped, candidateName(c)+"额度已用完")
		case c.Quota == QuotaFast && quotaRank(best.Quota) < quotaRank(QuotaFast):
			skipped = append(skipped, candidateName(c)+"额度用得偏快")
		}
	}
	if len(skipped) > 0 {
		seen := map[string]bool{} // 同一个工具登记了两个键时只说一次
		uniq := skipped[:0]
		for _, s := range skipped {
			if !seen[s] {
				seen[s] = true
				uniq = append(uniq, s)
			}
		}
		skipped = uniq
		if len(skipped) > 3 {
			skipped = skipped[:3]
		}
		reason += "。没选：" + strings.Join(skipped, "，")
	}
	return reason
}

type taskIDKey struct{}

// WithTaskID 把正在启动的任务 ID 带给会话工厂（工厂据此给子进程发任务级的回连令牌）。
func WithTaskID(ctx context.Context, taskID string) context.Context {
	return context.WithValue(ctx, taskIDKey{}, taskID)
}

// 模型名 / 思考强度只能是这些字符：会进启动参数或 ACP 会话配置，不能带 shell 元字符。
var (
	modelNameRe  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/\-\[\]=,]{0,99}$`)
	effortNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,19}$`)
)

type taskModelKey struct{}

// TaskModel 是这次任务指定的模型与思考强度（空 = 工具默认）。
type TaskModel struct{ Model, Effort string }

// WithTaskModel 把这次任务的模型选择带给会话工厂。
func WithTaskModel(ctx context.Context, model, effort string) context.Context {
	if model == "" && effort == "" {
		return ctx
	}
	return context.WithValue(ctx, taskModelKey{}, TaskModel{Model: model, Effort: effort})
}

// TaskModelFromContext 取 WithTaskModel 带的选择（没有 = 零值）。
func TaskModelFromContext(ctx context.Context) TaskModel {
	if ctx == nil {
		return TaskModel{}
	}
	m, _ := ctx.Value(taskModelKey{}).(TaskModel)
	return m
}

// TaskIDFromContext 取 WithTaskID 带的任务 ID（没有 = 空）。
func TaskIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	id, _ := ctx.Value(taskIDKey{}).(string)
	return id
}
