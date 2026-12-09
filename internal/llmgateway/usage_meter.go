package llmgateway

import "strings"

// 网关自记用量：每个成员按小时记 Token、次数与花费，保留 7 天。
// 没有官方额度接口的套餐用它估算「最近 5 小时 / 7 天用了多少」；只在内存，重启归零。

const meterKeepHours = 7 * 24

type hourBucket struct {
	hour      int64 // Unix 小时
	tokens    int64
	requests  int64
	costMicro int64
}

// MemberUsage 是一个成员最近的用量（估算）。
type MemberUsage struct {
	Tokens5h    int64 `json:"tokens_5h"`
	Requests5h  int64 `json:"requests_5h"`
	Tokens7d    int64 `json:"tokens_7d"`
	CostMicro7d int64 `json:"cost_micro_7d"`
}

// recordMemberUsage 记一次成功调用。
func (r *Router) recordMemberUsage(m UpstreamMember, u Usage, costMicro int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	h := r.health[memberStorageKey(m)]
	if h == nil {
		return
	}
	hour := r.now().Unix() / 3600
	tokens := u.InputTokens + u.OutputTokens
	if n := len(h.hours); n > 0 && h.hours[n-1].hour == hour {
		b := &h.hours[n-1]
		b.tokens += tokens
		b.requests++
		b.costMicro += costMicro
	} else {
		h.hours = append(h.hours, hourBucket{hour: hour, tokens: tokens, requests: 1, costMicro: costMicro})
	}
	drop := 0
	for drop < len(h.hours) && h.hours[drop].hour <= hour-meterKeepHours {
		drop++
	}
	if drop > 0 {
		h.hours = append(h.hours[:0], h.hours[drop:]...)
	}
}

// MemberUsage 返回一个成员最近 5 小时与 7 天的用量（5 小时按整点小时桶近似）。
func (r *Router) MemberUsage(workspaceID, memberID string) MemberUsage {
	r.mu.Lock()
	defer r.mu.Unlock()
	h := r.health[scopedKey(strings.TrimSpace(workspaceID), strings.TrimSpace(memberID))]
	if h == nil {
		return MemberUsage{}
	}
	now := r.now().Unix() / 3600
	var out MemberUsage
	for _, b := range h.hours {
		if b.hour <= now-meterKeepHours {
			continue
		}
		out.Tokens7d += b.tokens
		out.CostMicro7d += b.costMicro
		if b.hour > now-5 {
			out.Tokens5h += b.tokens
			out.Requests5h += b.requests
		}
	}
	return out
}
