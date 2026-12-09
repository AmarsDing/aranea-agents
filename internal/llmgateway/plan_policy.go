package llmgateway

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
)

// 编码套餐的合规闸与额度事实（2026-12-08 多套餐汇聚 P0，决策 D1/D4）：
//   - 编码套餐成员只给编码命令行用：aranea 自己的 Agent、流程、定时任务的密钥一律拒绝；
//   - 个人套餐不对局域网共享；
//   - 智谱 / Z.ai 的编码套餐必须配编码专用地址，配到按量地址在登记时就报错；
//   - 额度用完的成员冷却到窗口重置，smart 策略先花最快重置的额度。

var (
	// ErrPlanScope 说明为什么这把密钥不能用编码套餐（条款限制，不是故障）。
	ErrPlanScope = errors.New("这个模型来自编码套餐，条款只允许编码工具使用；aranea 自己的 Agent 与局域网共享都不能用")
	// ErrPlanEndpoint 说明编码套餐的地址配错了。
	ErrPlanEndpoint = errors.New("编码套餐地址配置不对")
)

// quotaStaleAfter：额度读数过了这么久还没刷新就当未知（不再据此冷却）。
const quotaStaleAfter = 30 * time.Minute

var zhipuHosts = map[string]bool{"open.bigmodel.cn": true, "api.z.ai": true}

func zhipuEndpoint(baseURL string) (host, path string, ok bool) {
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil {
		return "", "", false
	}
	host = strings.ToLower(u.Hostname())
	return host, strings.TrimRight(u.Path, "/"), zhipuHosts[host]
}

func isZhipuCodingPath(path string) bool {
	return strings.HasPrefix(path, "/api/coding/paas/") || path == "/api/anthropic" || strings.HasPrefix(path, "/api/anthropic/")
}

// applyMemberPolicy 由 AuthKind 推出用途与个人专属（调用方传的值一律覆盖），并校验智谱编码地址。
func applyMemberPolicy(m UpstreamMember) (UpstreamMember, error) {
	_, path, isZhipu := zhipuEndpoint(m.BaseURL)
	if isZhipu {
		switch {
		case m.AuthKind == AuthCodingPlan && !isZhipuCodingPath(path):
			return m, fmt.Errorf("%w：智谱编码套餐的 Key 要配编码专用地址 …/api/coding/paas/v4（OpenAI 格式）或 …/api/anthropic（Anthropic 格式），配到通用地址会按量扣费或报 1113", ErrPlanEndpoint)
		case m.AuthKind != AuthCodingPlan && isZhipuCodingPath(path):
			return m, fmt.Errorf("%w：…/api/coding 与 …/api/anthropic 是编码套餐专用地址，凭据类型请选「编码套餐」", ErrPlanEndpoint)
		}
	}
	keep := m.Policy
	m.Policy = MemberPolicy{QuotaUpdatedAt: keep.QuotaUpdatedAt}
	if m.AuthKind == AuthCodingPlan {
		m.Policy.Scope = ScopeCodingCLI
		m.Policy.Personal = true
		m.Policy.QuotaSource = "self"
		if isZhipu {
			m.Policy.QuotaSource = "zhipu"
		}
	}
	return m, nil
}

// memberAllowedFor：这把密钥的用途能不能用这个成员。
func memberAllowedFor(m UpstreamMember, purpose KeyPurpose) bool {
	switch purpose {
	case PurposeCodingCLI:
		return true
	case PurposeLAN:
		return m.Policy.Scope == ScopeAny && !m.Policy.Personal
	default: // 平台自己的 Agent
		return m.Policy.Scope == ScopeAny
	}
}

// filterForPurpose 去掉这把密钥不能用的成员；refused 是被闸掉的个数。
func filterForPurpose(list []UpstreamMember, purpose KeyPurpose) (kept []UpstreamMember, refused int) {
	kept = list[:0:0]
	for _, m := range list {
		if memberAllowedFor(m, purpose) {
			kept = append(kept, m)
		} else {
			refused++
		}
	}
	return kept, refused
}

// quotaKnown：额度读数新鲜（读到过且没过期）。
func quotaKnown(m UpstreamMember, now time.Time) bool {
	at := m.Policy.QuotaUpdatedAt
	return !at.IsZero() && now.Sub(at) < quotaStaleAfter
}

// quotaExhausted：读数新鲜、余量见底、还没到重置时间。重置时间未知时只在读数新鲜期内算用完。
func quotaExhausted(m UpstreamMember, now time.Time) bool {
	if !quotaKnown(m, now) || m.RemainingRatio > 0.005 {
		return false
	}
	return m.WindowResetAt.IsZero() || now.Before(m.WindowResetAt)
}

// smartRank：0 = 有余量且读数新鲜的套餐；1 = 额度未知的套餐与本地模型；2 = 按量计费。
func smartRank(m UpstreamMember, now time.Time) int {
	switch {
	case m.AuthKind == AuthAPIKey:
		return 2
	case quotaKnown(m, now) && m.RemainingRatio > 0:
		return 0
	default:
		return 1
	}
}

// sortSmart：先花最快重置的额度（过期作废），同一重置时间余量多的先用；未知的其次；按量的最后。
func sortSmart(list []UpstreamMember, now time.Time) {
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		ra, rb := smartRank(a, now), smartRank(b, now)
		if ra != rb {
			return ra < rb
		}
		if ra != 0 {
			return false
		}
		ta, tb := a.WindowResetAt, b.WindowResetAt
		switch {
		case ta.IsZero() != tb.IsZero():
			return !ta.IsZero()
		case !ta.Equal(tb):
			return ta.Before(tb)
		}
		return a.RemainingRatio > b.RemainingRatio
	})
}

// UpdateQuota 写入额度读数（只在内存，重启后由读取器重新读）。remaining 取 0–1。
func (r *Router) UpdateQuota(workspaceID, memberID string, remaining float64, resetAt time.Time) bool {
	key := scopedKey(workspaceID, memberID)
	r.mu.Lock()
	defer r.mu.Unlock()
	m, ok := r.members[key]
	if !ok {
		return false
	}
	m.RemainingRatio = min(max(remaining, 0), 1)
	m.WindowResetAt = resetAt
	m.Policy.QuotaUpdatedAt = r.now()
	r.members[key] = m
	return true
}

// MembersWithQuotaSource 列出某种额度来源的成员（读取器用；含 APIKey，只在服务端内部用）。
func (r *Router) MembersWithQuotaSource(source string) []UpstreamMember {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []UpstreamMember
	for _, m := range r.members {
		if m.Policy.QuotaSource == source {
			out = append(out, m)
		}
	}
	sort.Slice(out, func(i, j int) bool { return memberStorageKey(out[i]) < memberStorageKey(out[j]) })
	return out
}

// 上游错误分类：只认得出的几类，其余仍按状态码走原有冷却。
type upstreamFailure struct {
	publicMsg string
	cooldown  time.Duration // 0 = 用默认指数退避
	exhausted bool          // 套餐额度用完：写入额度读数
	resetAt   time.Time
}

var (
	zhipuCodeRe  = regexp.MustCompile(`"code"\s*:\s*"?(\d{4})"?`)
	zhipuResetRe = regexp.MustCompile(`(\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2})`)
	cstZone      = time.FixedZone("CST", 8*3600)
)

// classifyUpstreamFailure 认智谱的业务码：1113 是余额/资源包问题（不是额度用完），
// 1308 / 1310 与「使用上限」是套餐额度用完（消息里带重置时间时冷却到那一刻）。
func classifyUpstreamFailure(m UpstreamMember, err error) (upstreamFailure, bool) {
	if err == nil {
		return upstreamFailure{}, false
	}
	if _, _, isZhipu := zhipuEndpoint(m.BaseURL); !isZhipu {
		return upstreamFailure{}, false
	}
	text := err.Error()
	code := ""
	if mm := zhipuCodeRe.FindStringSubmatch(text); len(mm) == 2 {
		code = mm[1]
	}
	switch {
	case code == "1113":
		msg := "智谱账户余额不足或没有可用资源包（1113）"
		if m.AuthKind == AuthCodingPlan {
			msg = "智谱返回 1113：编码套餐的 Key 被当成按量调用了，请检查地址是否为编码专用地址"
		}
		return upstreamFailure{publicMsg: msg, cooldown: 30 * time.Minute}, true
	case code == "1308" || code == "1310" || strings.Contains(text, "使用上限") || strings.Contains(strings.ToLower(text), "usage limit"):
		f := upstreamFailure{publicMsg: "编码套餐这个时段的额度用完了", cooldown: 30 * time.Minute, exhausted: true}
		if mm := zhipuResetRe.FindStringSubmatch(text); len(mm) == 2 {
			if at, perr := time.ParseInLocation("2006-01-02 15:04:05", mm[1], cstZone); perr == nil && at.After(time.Now()) {
				f.resetAt = at
				f.cooldown = time.Until(at)
			}
		}
		return f, true
	}
	return upstreamFailure{}, false
}

// coolDownFor 把成员冷却到指定时长之后（分类过的上游错误用，不走指数退避）。
func (r *Router) coolDownFor(workspaceID, memberID string, d time.Duration) {
	if d <= 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	h := r.health[scopedKey(workspaceID, memberID)]
	if h == nil {
		return
	}
	h.consecutive++
	h.cooldownUntil = r.now().Add(d)
}

// MembersForWorkspace 列出 workspaceID 能看到的成员（本工作区覆盖同名平台成员），按 ID 排序。
func (r *Router) MembersForWorkspace(workspaceID string) []UpstreamMember {
	ws := strings.TrimSpace(workspaceID)
	r.mu.Lock()
	defer r.mu.Unlock()
	byID := map[string]UpstreamMember{}
	for _, m := range r.members {
		switch {
		case m.WorkspaceID == "":
			if _, taken := byID[m.ID]; !taken {
				byID[m.ID] = m
			}
		case ws != "" && m.WorkspaceID == ws:
			byID[m.ID] = m
		}
	}
	out := make([]UpstreamMember, 0, len(byID))
	for _, m := range byID {
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// GroupsForWorkspace 列出 workspaceID 能看到的路由组（本工作区覆盖同名平台组），按 ID 排序。
func (r *Router) GroupsForWorkspace(workspaceID string) []RoutingGroup {
	ws := strings.TrimSpace(workspaceID)
	r.mu.Lock()
	defer r.mu.Unlock()
	byID := map[string]RoutingGroup{}
	for _, g := range r.groups {
		switch {
		case g.WorkspaceID == "":
			if _, taken := byID[g.ID]; !taken {
				byID[g.ID] = g
			}
		case ws != "" && g.WorkspaceID == ws:
			byID[g.ID] = g
		}
	}
	out := make([]RoutingGroup, 0, len(byID))
	for _, g := range byID {
		g.Members = append([]string(nil), g.Members...)
		out = append(out, g)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
