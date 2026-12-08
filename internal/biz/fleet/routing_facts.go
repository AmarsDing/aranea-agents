package fleet

import (
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"aranea-agents/pkg/safego"
)

// 派单选工具要用的事实：某个编码工具对应运行台的哪个预设、它的额度节奏。
// 都只读缓存，不在派单路径上现跑 CLI 探额度（那要好几秒）。

// PresetIDForCodingCommand 把编码工具登记里的命令对到运行台预设：fleet:<id> 直接取；
// 其余按命令名（claude-agent-acp → claude、codex-acp → codex、dsh → deepseek）。对不上返回空。
func PresetIDForCodingCommand(command string) string {
	c := strings.TrimSpace(command)
	if IsBridgeCommand(c) {
		return strings.TrimPrefix(c, BridgeCommandPrefix)
	}
	base := strings.ToLower(filepath.Base(c))
	for _, ext := range []string{".exe", ".cmd", ".bat", ".ps1"} {
		base = strings.TrimSuffix(base, ext)
	}
	if base == "" {
		return ""
	}
	best := ""
	for _, p := range ListPresets() {
		cmd := strings.ToLower(p.Command)
		if cmd == "" || p.ID == "shell" {
			continue
		}
		if base == cmd || strings.HasPrefix(base, cmd+"-") || strings.HasPrefix(base, cmd+"_") {
			if len(cmd) > len(best) || best == "" {
				best = p.ID
			}
		}
	}
	return best
}

// CachedUsage 返回最近一次取到的用量（不阻塞）；缓存过期时在后台刷新，本次仍给旧值。
func (u *Usecase) CachedUsage() []AgentUsage {
	u.usageMu.Lock()
	cache, at := u.usageCache, u.usageAt
	u.usageMu.Unlock()
	if cache == nil || time.Since(at) >= usageTTL {
		safego.GoBackground("fleet.usage.refresh", func() { _ = u.Usage() })
	}
	return cache
}

// windowDuration 把 "5h" / "7d" / "30d" / "300m" 这类窗口名翻成时长；不认识返回 0。
func windowDuration(label string) time.Duration {
	l := strings.TrimSpace(strings.ToLower(label))
	if len(l) < 2 {
		return 0
	}
	n, err := strconv.Atoi(l[:len(l)-1])
	if err != nil || n <= 0 {
		return 0
	}
	switch l[len(l)-1] {
	case 'm':
		return time.Duration(n) * time.Minute
	case 'h':
		return time.Duration(n) * time.Hour
	case 'd':
		return time.Duration(n) * 24 * time.Hour
	case 'w':
		return time.Duration(n) * 7 * 24 * time.Hour
	}
	return 0
}

// AgentQuotaPace 返回某个预设最紧的额度窗口：节奏判断、已用百分比、窗口名。
// 没有可核实的数据时 verdict = unknown、used = -1。
func AgentQuotaPace(usage []AgentUsage, presetID string, now time.Time) (verdict QuotaVerdict, used float64, window string) {
	verdict, used = VerdictUnknown, -1
	for _, a := range usage {
		if a.Agent != presetID {
			continue
		}
		for _, w := range a.Windows {
			if w.Percent < 0 {
				continue
			}
			qw := QuotaWindow{Label: w.Label, UsedPercent: w.Percent, WindowLength: windowDuration(w.Label)}
			if t, err := time.Parse(time.RFC3339, w.ResetsAt); err == nil {
				qw.ResetsAt = t
			}
			eval := EvaluateWindowPace(qw, now)
			if w.Percent >= 100 { // 没有重置时间也能确定：用完了
				eval.Verdict = VerdictExhausted
			}
			if w.Percent > used {
				verdict, used, window = eval.Verdict, w.Percent, w.Label
			}
		}
	}
	return verdict, used, window
}
