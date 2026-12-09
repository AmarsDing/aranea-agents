package llmgateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"aranea-agents/pkg/loggateway"
)

// 编码套餐额度：智谱 / Z.ai 的官方额度接口 + 网关自记用量（没有接口时的估算）。
//
// 接口与智谱官方插件 zai-org/zai-coding-plugins（query-usage）用的是同一个：
//   GET {https://open.bigmodel.cn | https://api.z.ai}/api/monitor/usage/quota/limit
//   Authorization: <原始 Key，不带 Bearer>
// 返回 data.limits[]：TOKENS_LIMIT 是 5 小时窗口的 Token 用量百分比，TIME_LIMIT 是每月 MCP 次数。
// 业务错误可能是 HTTP 200 + code/success=false，按失败处理。重置时间字段（nextResetTime）
// 来自第三方转述，没有官方文档；读不到时只写余量，不写重置时间。

// QuotaReading 是一次额度读数。
type QuotaReading struct {
	RemainingRatio float64   // 0–1
	ResetAt        time.Time // 零值 = 不知道什么时候重置
}

// ZhipuQuotaReader 读智谱 / Z.ai 编码套餐的 5 小时额度。
type ZhipuQuotaReader struct {
	client   *http.Client
	endpoint func(baseURL string) (string, error) // 测试可替换
}

// NewZhipuQuotaReader 用给定的 HTTP 客户端（应为防 SSRF 的远程客户端）构造读取器。
func NewZhipuQuotaReader(client *http.Client) *ZhipuQuotaReader {
	if client == nil {
		client = newUpstreamHTTPClient(false)
	}
	return &ZhipuQuotaReader{client: client, endpoint: zhipuQuotaURL}
}

func zhipuQuotaURL(baseURL string) (string, error) {
	host, _, ok := zhipuEndpoint(baseURL)
	if !ok {
		return "", errors.New("not a zhipu / z.ai endpoint")
	}
	return (&url.URL{Scheme: "https", Host: host, Path: "/api/monitor/usage/quota/limit"}).String(), nil
}

// Read 读一个成员的额度。
func (z *ZhipuQuotaReader) Read(ctx context.Context, m UpstreamMember) (QuotaReading, error) {
	target, err := z.endpoint(m.BaseURL)
	if err != nil {
		return QuotaReading{}, err
	}
	if strings.TrimSpace(m.APIKey) == "" {
		return QuotaReading{}, errors.New("member has no api key")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return QuotaReading{}, err
	}
	req.Header.Set("Authorization", strings.TrimSpace(m.APIKey))
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Accept-Language", "en-US,en")
	resp, err := z.client.Do(req)
	if err != nil {
		return QuotaReading{}, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode != http.StatusOK {
		return QuotaReading{}, fmt.Errorf("quota api http %d", resp.StatusCode)
	}
	return parseZhipuQuota(raw)
}

func parseZhipuQuota(raw []byte) (QuotaReading, error) {
	var env struct {
		Code    json.RawMessage `json:"code"`
		Msg     string          `json:"msg"`
		Success *bool           `json:"success"`
		Data    struct {
			Limits []map[string]any `json:"limits"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return QuotaReading{}, fmt.Errorf("quota api: bad json: %w", err)
	}
	if code := strings.Trim(string(env.Code), `" `); code != "" && code != "200" && code != "0" {
		return QuotaReading{}, fmt.Errorf("quota api code %s: %s", code, env.Msg)
	}
	if env.Success != nil && !*env.Success {
		return QuotaReading{}, fmt.Errorf("quota api refused: %s", env.Msg)
	}
	for _, l := range env.Data.Limits {
		if t, _ := l["type"].(string); t != "TOKENS_LIMIT" {
			continue
		}
		used, ok := numberOf(l["percentage"])
		if !ok {
			return QuotaReading{}, errors.New("quota api: TOKENS_LIMIT without percentage")
		}
		out := QuotaReading{RemainingRatio: math.Min(math.Max(1-used/100, 0), 1)}
		if v, ok := numberOf(l["nextResetTime"]); ok && v > 0 {
			out.ResetAt = epochToTime(v)
		}
		return out, nil
	}
	return QuotaReading{}, errors.New("quota api: no TOKENS_LIMIT entry")
}

func numberOf(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil
	}
	return 0, false
}

// epochToTime 认毫秒与秒两种时间戳。
func epochToTime(v float64) time.Time {
	if v > 1e12 {
		return time.UnixMilli(int64(v))
	}
	return time.Unix(int64(v), 0)
}

// QuotaReader 是额度读取器的通用形状（P1 接火山方舟、Kimi 等）。
type QuotaReader interface {
	Read(ctx context.Context, m UpstreamMember) (QuotaReading, error)
}

// RefreshQuotas 读一遍某个来源的全部成员并写回路由表；返回成功读到的个数。
func (g *Gateway) RefreshQuotas(ctx context.Context, source string, reader QuotaReader) int {
	if g == nil || reader == nil {
		return 0
	}
	ok := 0
	for _, m := range g.router.MembersWithQuotaSource(source) {
		rctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		reading, err := reader.Read(rctx, m)
		cancel()
		if err != nil {
			g.lg.Warn("gateway quota read failed",
				loggateway.Str("member_id", m.ID),
				loggateway.Str("source", source),
				loggateway.Err(err))
			continue
		}
		if g.router.UpdateQuota(m.WorkspaceID, m.ID, reading.RemainingRatio, reading.ResetAt) {
			ok++
		}
	}
	return ok
}

// StartQuotaRefresher 后台每隔 interval 读一次智谱编码套餐额度，ctx 结束即停。
func (g *Gateway) StartQuotaRefresher(ctx context.Context, interval time.Duration) {
	if g == nil {
		return
	}
	if interval <= 0 {
		interval = 5 * time.Minute
	}
	reader := NewZhipuQuotaReader(g.remoteClient)
	go func() {
		t := time.NewTimer(20 * time.Second) // 等启动时的成员加载完成再读第一次
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				g.RefreshQuotas(ctx, "zhipu", reader)
				t.Reset(interval)
			}
		}
	}()
}
