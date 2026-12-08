package fleet

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"math"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// 本文件通过官方 CLI 自带的控制协议实时探测订阅额度与积分（不窃取网页 Cookie，不直调未公开接口）：
//   - Claude Code：claude -p --input-format stream-json --output-format stream-json --verbose，
//     发送 control_request(subtype=get_usage, skip_behaviors=true)，与 T3 Code 协议一致；
//   - Codex：codex app-server（JSON-RPC），发送 initialize → initialized → account/rateLimits/read。

const (
	claudeProbeTimeout = 12 * time.Second
	codexProbeTimeout  = 10 * time.Second
)

type cliUsageProbe struct {
	ok          bool
	windows     map[string]limitInfo
	credit      PlatformCredit
	codexLimits *codexRateLimits
	probedAt    time.Time
}

// 测试可替换，避免单测真正拉起本机 CLI。
var (
	probeClaudeFunc = probeClaudeCLI
	probeCodexFunc  = probeCodexCLI
)

func buildToolCmd(ctx context.Context, p AgentPreset, args []string, dir string, env []string) *exec.Cmd {
	var cmd *exec.Cmd
	lower := strings.ToLower(p.ResolvedPath)
	if runtime.GOOS == "windows" && (strings.HasSuffix(lower, ".cmd") || strings.HasSuffix(lower, ".bat")) {
		quoted := make([]string, 0, len(args)+1)
		quoted = append(quoted, `"`+p.ResolvedPath+`"`)
		for _, a := range args {
			if strings.ContainsAny(a, " \t") {
				a = `"` + a + `"`
			}
			quoted = append(quoted, a)
		}
		cmd = exec.CommandContext(ctx, comspec())
		setRawCmdLine(cmd, `/d /s /c "`+strings.Join(quoted, " ")+`"`)
	} else {
		cmd = exec.CommandContext(ctx, p.ResolvedPath, args...)
	}
	cmd.Dir, cmd.Env = dir, env
	cmd.WaitDelay = 3 * time.Second
	return cmd
}

// runJSONRPCProbe 启动 CLI，写入若干行 JSON 请求，逐行读 stdout 直到 match 返回 true 或超时。
func runJSONRPCProbe(ctx context.Context, timeout time.Duration, p AgentPreset, args []string, env []string, requests []string, match func(line []byte) bool) ([]byte, error) {
	if !p.Available || p.ResolvedPath == "" {
		return nil, os.ErrNotExist
	}
	pctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := buildToolCmd(pctx, p, args, os.TempDir(), env)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	cmd.Stderr = io.Discard

	if err := cmd.Start(); err != nil {
		return nil, err
	}
	defer func() {
		_ = stdin.Close()
		cancel()
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	}()

	for _, req := range requests {
		if _, err := io.WriteString(stdin, req+"\n"); err != nil {
			return nil, err
		}
	}

	type readRes struct {
		line []byte
		err  error
	}
	ch := make(chan readRes, 1)
	go func() {
		r := bufio.NewReaderSize(stdout, 256<<10)
		for {
			line, err := r.ReadBytes('\n')
			trimmed := strings.TrimSpace(string(line))
			if trimmed != "" && match([]byte(trimmed)) {
				ch <- readRes{line: []byte(trimmed)}
				return
			}
			if err != nil {
				ch <- readRes{err: err}
				return
			}
		}
	}()

	select {
	case <-pctx.Done():
		return nil, pctx.Err()
	case res := <-ch:
		return res.line, res.err
	}
}

// ---------- Claude Code get_usage ----------

func probeClaudeCLI(ctx context.Context, p AgentPreset, env []string) cliUsageProbe {
	reqs := []string{
		`{"type":"control_request","request_id":"aranea_init","request":{"subtype":"initialize"}}`,
		`{"type":"control_request","request_id":"aranea_usage","request":{"subtype":"get_usage","skip_behaviors":true}}`,
	}
	args := []string{"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose"}
	line, err := runJSONRPCProbe(ctx, claudeProbeTimeout, p, args, env, reqs, func(b []byte) bool {
		return strings.Contains(string(b), `"aranea_usage"`) && strings.Contains(string(b), `"control_response"`)
	})
	if err != nil {
		return cliUsageProbe{}
	}
	return parseClaudeUsageResponse(line, time.Now())
}

type claudeMoney struct {
	AmountMinor float64 `json:"amount_minor"`
	Currency    string  `json:"currency"`
	Exponent    int     `json:"exponent"`
}

func (m *claudeMoney) value() float64 {
	if m == nil {
		return 0
	}
	return m.AmountMinor / math.Pow10(m.Exponent)
}

func parseClaudeUsageResponse(raw []byte, now time.Time) cliUsageProbe {
	type win struct {
		Utilization        *float64 `json:"utilization"`
		UtilizationPrecise *float64 `json:"utilization_precise"`
		ResetsAt           string   `json:"resets_at"`
	}
	var env struct {
		Type     string `json:"type"`
		Response struct {
			Subtype   string `json:"subtype"`
			RequestID string `json:"request_id"`
			Error     string `json:"error"`
			Response  struct {
				SubscriptionType    string `json:"subscription_type"`
				RateLimitsAvailable bool   `json:"rate_limits_available"`
				RateLimits          *struct {
					FiveHour   *win `json:"five_hour"`
					SevenDay   *win `json:"seven_day"`
					ExtraUsage *struct {
						IsEnabled     bool     `json:"is_enabled"`
						MonthlyLimit  *float64 `json:"monthly_limit"`
						UsedCredits   *float64 `json:"used_credits"`
						Currency      string   `json:"currency"`
						DecimalPlaces *int     `json:"decimal_places"`
					} `json:"extra_usage"`
					Spend *struct {
						Enabled bool         `json:"enabled"`
						Used    *claudeMoney `json:"used"`
						Limit   *claudeMoney `json:"limit"`
						Balance *claudeMoney `json:"balance"`
					} `json:"spend"`
				} `json:"rate_limits"`
			} `json:"response"`
		} `json:"response"`
	}
	if json.Unmarshal(raw, &env) != nil || env.Type != "control_response" {
		return cliUsageProbe{}
	}
	if env.Response.Subtype != "success" {
		c := PlatformCredit{Platform: "claude", Source: "auto", Total: -1, Remaining: -1, Unit: "USD"}
		if env.Response.Error != "" {
			c.Note = env.Response.Error
		} else {
			c.Note = "Claude CLI 未返回额度信息"
		}
		return cliUsageProbe{ok: true, credit: c, probedAt: now}
	}

	resp := env.Response.Response
	c := PlatformCredit{
		Platform:  "claude",
		Source:    "auto",
		Plan:      strings.TrimSpace(resp.SubscriptionType),
		Total:     -1,
		Remaining: -1,
		Unit:      "USD",
		UpdatedAt: now.UTC().Format(time.RFC3339),
	}
	if !resp.RateLimitsAvailable || resp.RateLimits == nil {
		c.Note = "当前 Claude 账号无订阅额度信息（如使用 API Key）"
		return cliUsageProbe{ok: true, credit: c, probedAt: now}
	}

	rl := resp.RateLimits
	wins := map[string]limitInfo{}
	addWin := func(key string, w *win, mins int64) {
		if w == nil {
			return
		}
		pct := -1.0
		if w.Utilization != nil {
			pct = *w.Utilization
		} else if w.UtilizationPrecise != nil {
			pct = *w.UtilizationPrecise
		}
		if pct < 0 {
			return
		}
		wins[key] = limitInfo{
			percent:   pct,
			resetsAt:  parseTime(w.ResetsAt),
			windowMin: mins,
		}
	}
	addWin("primary", rl.FiveHour, 5*60)
	addWin("secondary", rl.SevenDay, 7*24*60)

	// 优先读取 spend 预算，其次读取 extra_usage 超额积分。
	if rl.Spend != nil && rl.Spend.Enabled {
		if rl.Spend.Limit != nil && rl.Spend.Limit.AmountMinor > 0 {
			total := rl.Spend.Limit.value()
			used := rl.Spend.Used.value()
			c.Total = total
			c.Remaining = math.Max(total-used, 0)
			if cur := strings.ToUpper(strings.TrimSpace(rl.Spend.Limit.Currency)); cur == "USD" || cur == "CNY" {
				c.Unit = cur
			}
		} else if rl.Spend.Balance != nil {
			c.Remaining = math.Max(rl.Spend.Balance.value(), 0)
			if cur := strings.ToUpper(strings.TrimSpace(rl.Spend.Balance.Currency)); cur == "USD" || cur == "CNY" {
				c.Unit = cur
			}
		}
	} else if rl.ExtraUsage != nil && rl.ExtraUsage.IsEnabled && rl.ExtraUsage.MonthlyLimit != nil && *rl.ExtraUsage.MonthlyLimit > 0 {
		scale := 1.0
		if rl.ExtraUsage.DecimalPlaces != nil && *rl.ExtraUsage.DecimalPlaces > 0 {
			scale = math.Pow10(*rl.ExtraUsage.DecimalPlaces)
		}
		total := *rl.ExtraUsage.MonthlyLimit / scale
		used := 0.0
		if rl.ExtraUsage.UsedCredits != nil {
			used = *rl.ExtraUsage.UsedCredits / scale
		}
		c.Total = total
		c.Remaining = math.Max(total-used, 0)
		if cur := strings.ToUpper(strings.TrimSpace(rl.ExtraUsage.Currency)); cur == "USD" || cur == "CNY" {
			c.Unit = cur
		} else {
			c.Unit = "credits"
		}
	}

	return cliUsageProbe{ok: true, windows: wins, credit: c, probedAt: now}
}

// ---------- Codex app-server account/rateLimits/read ----------

func probeCodexCLI(ctx context.Context, p AgentPreset, env []string) cliUsageProbe {
	reqs := []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"clientInfo":{"name":"aranea","version":"1.0"},"capabilities":{}}}`,
		`{"jsonrpc":"2.0","method":"initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"account/rateLimits/read","params":null}`,
	}
	line, err := runJSONRPCProbe(ctx, codexProbeTimeout, p, []string{"app-server"}, env, reqs, func(b []byte) bool {
		var head struct {
			ID *int `json:"id"`
		}
		return json.Unmarshal(b, &head) == nil && head.ID != nil && *head.ID == 2
	})
	if err != nil {
		return cliUsageProbe{}
	}
	return parseCodexRateLimitsResponse(line, time.Now())
}

func parseCodexRateLimitsResponse(raw []byte, now time.Time) cliUsageProbe {
	type win struct {
		UsedPercent        float64 `json:"usedPercent"`
		WindowDurationMins int64   `json:"windowDurationMins"`
		ResetsAt           int64   `json:"resetsAt"`
	}
	var env struct {
		ID     *int `json:"id"`
		Error  any  `json:"error"`
		Result *struct {
			RateLimits *struct {
				PlanType  string `json:"planType"`
				Primary   *win   `json:"primary"`
				Secondary *win   `json:"secondary"`
				Credits   *struct {
					HasCredits bool            `json:"hasCredits"`
					Unlimited  bool            `json:"unlimited"`
					Balance    json.RawMessage `json:"balance"`
				} `json:"credits"`
			} `json:"rateLimits"`
		} `json:"result"`
	}
	if json.Unmarshal(raw, &env) != nil || env.Error != nil || env.Result == nil || env.Result.RateLimits == nil {
		return cliUsageProbe{}
	}
	rl := env.Result.RateLimits
	wins := map[string]limitInfo{}
	if rl.Primary != nil && rl.Primary.WindowDurationMins > 0 {
		wins["primary"] = limitInfo{
			percent:   rl.Primary.UsedPercent,
			resetsAt:  rl.Primary.ResetsAt,
			windowMin: rl.Primary.WindowDurationMins,
		}
	}
	if rl.Secondary != nil && rl.Secondary.WindowDurationMins > 0 {
		wins["secondary"] = limitInfo{
			percent:   rl.Secondary.UsedPercent,
			resetsAt:  rl.Secondary.ResetsAt,
			windowMin: rl.Secondary.WindowDurationMins,
		}
	}

	converted := codexRateLimits{PlanType: rl.PlanType}
	if rl.Credits != nil {
		converted.Credits = &struct {
			HasCredits bool            `json:"has_credits"`
			Unlimited  bool            `json:"unlimited"`
			Balance    json.RawMessage `json:"balance"`
		}{
			HasCredits: rl.Credits.HasCredits,
			Unlimited:  rl.Credits.Unlimited,
			Balance:    rl.Credits.Balance,
		}
	}
	c := codexCreditFrom(converted, now)
	return cliUsageProbe{
		ok:          true,
		windows:     wins,
		credit:      c,
		codexLimits: &converted,
		probedAt:    now,
	}
}
