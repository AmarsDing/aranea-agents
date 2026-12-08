package provider

import (
	"bytes"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"aranea-agents/pkg/loggateway"
)

// RetryCallback is invoked before each retry attempt (i.e. after a failure
// and before sleeping the backoff delay). attempt is 1-indexed (first retry
// = 1). maxRetries is the configured cap (-1 = infinite). delay is the
// backoff duration that will be slept. err is the error that triggered the
// retry. req is the original HTTP request; the callback can extract context
// info (e.g. session ID) from it.
type RetryCallback func(req *http.Request, attempt, maxRetries int, err error, delay time.Duration)

// retryTransport wraps a base http.RoundTripper with exponential backoff retry.
// It retries on server errors (5xx) and 429 (rate limited), up to maxRetries
// additional attempts beyond the initial one. A maxRetries of -1 means
// infinite retry (bounded only by request context cancellation).
type retryTransport struct {
	base       http.RoundTripper
	maxRetries int // -1 = infinite, 0 = disabled (should not reach here), >0 = finite
	baseDelay  time.Duration
	maxDelay   time.Duration
	lg         loggateway.Logger
	onRetry    RetryCallback // optional; called before each retry
}

func newRetryTransport(base http.RoundTripper, maxRetries int, baseDelay, maxDelay time.Duration, lg loggateway.Logger, onRetry RetryCallback) http.RoundTripper {
	if base == nil {
		base = http.DefaultTransport
	}
	// maxRetries == 0 means disabled; caller should not invoke us, but guard anyway.
	if maxRetries == 0 {
		return base
	}
	return &retryTransport{base: base, maxRetries: maxRetries, baseDelay: baseDelay, maxDelay: maxDelay, lg: lg, onRetry: onRetry}
}

func (t *retryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	var lastErr error
	var retryAfterDelay time.Duration // 从 Retry-After header 解析的延迟，优先于指数退避
	attempt := 0
	for {
		// On retry, reset the request body so the full payload is sent again.
		// Without this, the body ReadCloser is already at EOF after the first
		// attempt and the retried request would be sent with an empty body.
		if attempt > 0 {
			if err := resetRequestBody(req); err != nil {
				return nil, fmt.Errorf("retry: reset body: %w", err)
			}
			delay := backoffDelay(t.baseDelay, t.maxDelay, attempt) // exponential backoff without int64 overflow
			// 如果服务端返回了 Retry-After，优先使用该值（封顶 maxDelay）。
			// 这避免在 provider 明确告知等待时间后仍过早重试，加重负载。
			if retryAfterDelay > 0 {
				delay = retryAfterDelay
				if delay > t.maxDelay {
					delay = t.maxDelay
				}
				retryAfterDelay = 0
			}
			// Notify callback before sleeping so the frontend can show
			// "正在重试" feedback.
			if t.onRetry != nil {
				t.onRetry(req, attempt, t.maxRetries, lastErr, delay)
			}
			timer := time.NewTimer(delay)
			select {
			case <-req.Context().Done():
				timer.Stop()
				return nil, req.Context().Err()
			case <-timer.C:
			}
		}
		resp, err := t.base.RoundTrip(req)
		if err != nil {
			lastErr = err
			decision := ClassifyRetry(nil, err)
			if t.lg != nil {
				t.lg.Warn("provider 请求失败，准备重试",
					loggateway.StepID("provider.retry"),
					loggateway.Int("attempt", attempt+1),
					loggateway.Int("max_retries", t.maxRetries),
					loggateway.Str("retry_decision", decision.Type.String()),
					loggateway.Err(err))
			}
			if decision.Type == RetryWithBackoff && t.shouldRetry(attempt, decision.MaxAttempts) {
				attempt++
				continue
			}
			return nil, lastErr
		}
		// Retry on server errors (5xx) and 429 (rate limited); other statuses
		// are returned to the caller for body parsing (classification decides
		// retryability at higher layers).
		decision := ClassifyRetry(resp, nil)
		if decision.Type == RetryWithBackoff {
			// 解析 Retry-After header（429 和部分 5xx 可能携带）。
			if d := parseRetryAfter(resp.Header.Get("Retry-After")); d > 0 {
				retryAfterDelay = d
			}
			// W-4（2026-10-26 评审二轮）：耗尽错误必须保留供应商错误体摘要。
			// 此前 body 直接 Close 丢弃、lastErr 只剩 "server returned 429"，
			// 限流细节/配额文案/服务端 request_id 全部丢失，耗尽后无从排查。
			// 每个可重试响应都读（反正要丢弃），只把最后一份带上终态错误。
			bodySnippet := readErrorBodySnippet(resp)
			resp.Body.Close()
			if bodySnippet == "" {
				lastErr = fmt.Errorf("server returned %d", resp.StatusCode)
			} else {
				lastErr = fmt.Errorf("server returned %d: %s", resp.StatusCode, bodySnippet)
			}
			// Never infinitely retry deterministic context-overflow or billing errors
			// returned with HTTP 500 (e.g. local OpenAI-compatible gateways returning
			// 500 "Context size has been exceeded"): return the response immediately so
			// shrinkRetryModel / upstream billing classifier can handle it.
			if bodySnippet != "" && (IsContextOverflowError(lastErr) || matchAny(strings.ToLower(bodySnippet), billingMarkers)) {
				resp.Body = io.NopCloser(bytes.NewBufferString(bodySnippet))
				resp.ContentLength = int64(len(bodySnippet))
				return resp, nil
			}
			if t.lg != nil {
				t.lg.Warn("provider 响应错误，准备重试",
					loggateway.StepID("provider.retry"),
					loggateway.Int("attempt", attempt+1),
					loggateway.Int("max_retries", t.maxRetries),
					loggateway.Bool("rate_limited", decision.IsRateLimited),
					loggateway.Int("status_code", resp.StatusCode))
			}
			if t.shouldRetry(attempt, decision.MaxAttempts) {
				attempt++
				continue
			}
			return nil, lastErr
		}
		return resp, nil
	}
}

// shouldRetry returns true if the transport should attempt another retry
// after the given attempt index (0-indexed: attempt 0 = first try).
// decisionMax is the per-error-class cap from ClassifyRetry (0 = no
// per-class cap, e.g. ECONNREFUSED carries connRefusedMaxAttempts). The
// effective cap is the tighter of the transport cap and the decision cap;
// a negative transport cap means infinite unless the decision caps it.
func (t *retryTransport) shouldRetry(attempt int, decisionMax int) bool {
	limit := t.maxRetries
	if decisionMax > 0 && (limit < 0 || decisionMax < limit) {
		limit = decisionMax
	}
	if limit < 0 {
		return true // infinite
	}
	return attempt < limit
}

// resetRequestBody rewinds the request body using GetBody, which is set by
// http.NewRequest for common body types ([]byte, strings.Reader, bytes.Reader).
// If GetBody is nil (e.g. streaming body), retry is not possible and an error
// is returned.
func resetRequestBody(req *http.Request) error {
	if req.Body == nil {
		return nil
	}
	if req.GetBody == nil {
		return fmt.Errorf("request body cannot be retried: GetBody is nil")
	}
	body, err := req.GetBody()
	if err != nil {
		return fmt.Errorf("GetBody: %w", err)
	}
	req.Body = body
	return nil
}

// errorBodySnippetMax 限制重试耗尽错误携带的响应体摘要长度（W-4）。
// 供应商错误体通常是小型 JSON（限流/配额说明），2KB 足够覆盖；超限截断
// 防异常大体撑爆日志行。
const errorBodySnippetMax = 2048

// readErrorBodySnippet 有界读取错误响应体并折叠为单行摘要，供重试耗尽的
// 终态错误携带供应商诊断文案（W-4）。读取失败/空体返回空串——调用方据此
// 回退到无摘要的旧格式。注意：本函数会耗尽 resp.Body，调用后仍需 Close。
func readErrorBodySnippet(resp *http.Response) string {
	if resp == nil || resp.Body == nil {
		return ""
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, errorBodySnippetMax))
	if err != nil || len(raw) == 0 {
		return ""
	}
	// 折叠全部空白（含换行）为单空格：错误体常是带缩进的 JSON，原样进入
	// error 字符串会把单行日志撕成多行。
	return strings.Join(strings.Fields(string(raw)), " ")
}

// parseRetryAfter 解析 HTTP Retry-After header。// 支持两种格式：
//   - 秒数（如 "120"）
//   - HTTP 日期（如 "Wed, 21 Oct 2026 07:28:00 GMT"）
//
// 返回 0 表示无效或缺失。
func parseRetryAfter(value string) time.Duration {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	// 尝试解析为秒数
	if seconds, err := strconv.Atoi(value); err == nil && seconds > 0 {
		return time.Duration(seconds) * time.Second
	}
	// 尝试解析为 HTTP 日期
	if t, err := http.ParseTime(value); err == nil {
		d := time.Until(t)
		if d > 0 {
			return d
		}
	}
	return 0
}

// backoffDelay computes base * 2^(attempt-1) capped at max without int64 shift overflow.
func backoffDelay(base, max time.Duration, attempt int) time.Duration {
	if base <= 0 {
		return 0
	}
	if max > 0 && base >= max {
		return max
	}
	delay := base
	for i := 1; i < attempt; i++ {
		if max > 0 && delay >= max/2 {
			return max
		}
		if delay > math.MaxInt64/2 {
			if max > 0 {
				return max
			}
			return time.Duration(math.MaxInt64)
		}
		delay *= 2
	}
	if max > 0 && delay > max {
		return max
	}
	return delay
}
