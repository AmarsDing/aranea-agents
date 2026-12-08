package server

import (
	"encoding/json"
	"net"
	nethttp "net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"aranea-agents/pkg/loggateway"
)

const (
	loginLimiterMaxBuckets    = 10_000
	loginLimiterSweepInterval = time.Minute
)

// loginLimiter is a per-client-IP rate limiter + failure lockout for the
// admin login endpoint. It protects the publicly exposed
// POST /v1/admins/login from online password brute force.
//
// Two independent guards:
//   - token bucket (burst, then 1 token per interval) throttles attempt rate
//   - consecutive auth failures (401/403) lock the IP for lockout duration
type loginLimiter struct {
	mu        sync.Mutex
	buckets   map[string]*loginBucket
	now       func() time.Time
	lastSweep time.Time

	interval    time.Duration
	burst       int
	maxFailures int
	lockout     time.Duration
	idleTTL     time.Duration
}

type loginBucket struct {
	tokens      float64
	lastRefill  time.Time
	failures    int
	lockedUntil time.Time
	lastSeen    time.Time
}

func newLoginLimiter(now func() time.Time) *loginLimiter {
	return &loginLimiter{
		buckets:     make(map[string]*loginBucket),
		now:         now,
		interval:    5 * time.Second,
		burst:       5,
		maxFailures: 5,
		lockout:     15 * time.Minute,
		idleTTL:     10 * time.Minute,
	}
}

// check reports whether the IP may proceed. When locked it returns the
// remaining lock time; when the bucket is empty it returns the wait until
// the next token. A permitted call consumes one token.
func (l *loginLimiter) check(ip string) (time.Duration, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.sweepLocked(now)

	b := l.bucketLocked(ip, now)
	if now.Before(b.lockedUntil) {
		return b.lockedUntil.Sub(now), true
	}

	elapsed := now.Sub(b.lastRefill)
	b.tokens = minF(float64(l.burst), b.tokens+elapsed.Seconds()/l.interval.Seconds())
	b.lastRefill = now
	if b.tokens >= 1 {
		b.tokens--
		return 0, false
	}
	return time.Duration((1 - b.tokens) * float64(l.interval)), false
}

// record notes the outcome of a login attempt. Only auth failures (401/403)
// count toward lockout; server errors are ignored.
func (l *loginLimiter) record(ip string, success bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	b := l.bucketLocked(ip, now)
	if success {
		b.failures = 0
		return
	}
	b.failures++
	if b.failures >= l.maxFailures {
		b.lockedUntil = now.Add(l.lockout)
		b.failures = 0
	}
}

func (l *loginLimiter) bucketLocked(ip string, now time.Time) *loginBucket {
	b, ok := l.buckets[ip]
	if !ok {
		if len(l.buckets) >= loginLimiterMaxBuckets {
			l.evictExpiredLocked(now)
		}
		if len(l.buckets) >= loginLimiterMaxBuckets {
			l.evictOneOldestLocked(now)
		}
		b = &loginBucket{tokens: float64(l.burst), lastRefill: now}
		l.buckets[ip] = b
	}
	b.lastSeen = now
	return b
}

// sweepLocked evicts idle buckets (not currently locked) at most once per minute.
func (l *loginLimiter) sweepLocked(now time.Time) {
	if !l.lastSweep.IsZero() && now.Sub(l.lastSweep) < loginLimiterSweepInterval {
		return
	}
	l.evictExpiredLocked(now)
}

func (l *loginLimiter) evictExpiredLocked(now time.Time) {
	l.lastSweep = now
	for ip, b := range l.buckets {
		if now.Before(b.lockedUntil) {
			continue
		}
		if now.Sub(b.lastSeen) > l.idleTTL {
			delete(l.buckets, ip)
		}
	}
}

// evictOneOldestLocked enforces the hard bucket cap by evicting the oldest
// unlocked entry (or oldest entry overall if every entry is actively locked).
func (l *loginLimiter) evictOneOldestLocked(now time.Time) {
	var (
		victimUnlocked     string
		victimUnlockedSeen time.Time
		victimAny          string
		victimAnySeen      time.Time
	)
	for ip, b := range l.buckets {
		if victimAny == "" || b.lastSeen.Before(victimAnySeen) {
			victimAny = ip
			victimAnySeen = b.lastSeen
		}
		if !now.Before(b.lockedUntil) {
			if victimUnlocked == "" || b.lastSeen.Before(victimUnlockedSeen) {
				victimUnlocked = ip
				victimUnlockedSeen = b.lastSeen
			}
		}
	}
	if victimUnlocked != "" {
		delete(l.buckets, victimUnlocked)
		return
	}
	if victimAny != "" {
		delete(l.buckets, victimAny)
	}
}

func minF(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

// loginRateLimitFilter throttles POST /v1/admins/login per client IP and
// returns 429 with Retry-After when throttled. All other traffic passes
// through untouched.
func loginRateLimitFilter(l *loginLimiter, lg loggateway.Logger) func(nethttp.Handler) nethttp.Handler {
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	lg = lg.With(loggateway.Domain("login-ratelimit"))
	return func(next nethttp.Handler) nethttp.Handler {
		return nethttp.HandlerFunc(func(w nethttp.ResponseWriter, r *nethttp.Request) {
			if r.Method != nethttp.MethodPost || path.Clean(r.URL.Path) != "/v1/admins/login" {
				next.ServeHTTP(w, r)
				return
			}
			ip := clientIP(r)
			if wait, locked := l.check(ip); wait > 0 || locked {
				reason := "rate limited"
				if locked {
					reason = "locked after repeated failures"
				}
				lg.Warn("login attempt throttled",
					loggateway.Str("client_ip", ip),
					loggateway.Str("reason", reason),
					loggateway.Str("retry_after", wait.String()))
				writeRateLimited(w, wait, locked)
				return
			}
			rec := &statusRecorder{ResponseWriter: w, status: nethttp.StatusOK}
			next.ServeHTTP(rec, r)
			switch rec.status {
			case nethttp.StatusOK:
				l.record(ip, true)
			case nethttp.StatusUnauthorized, nethttp.StatusForbidden:
				l.record(ip, false)
			}
		})
	}
}

func writeRateLimited(w nethttp.ResponseWriter, wait time.Duration, locked bool) {
	reason := "LOGIN_RATE_LIMITED"
	message := "too many login attempts, retry later"
	if locked {
		reason = "LOGIN_LOCKED"
		message = "too many failed login attempts, temporarily locked"
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
	w.WriteHeader(nethttp.StatusTooManyRequests)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"code":    nethttp.StatusTooManyRequests,
		"reason":  reason,
		"message": message,
	})
}

// trustedProxyCIDRs caches the parsed KRATOS_TRUSTED_PROXY_CIDRS allowlist
// keyed by raw env value so production lookups stay allocation-free while
// tests using t.Setenv observe updated CIDRs without stale sync.Once state.
var (
	trustedProxyMu    sync.RWMutex
	trustedProxySpec  string
	trustedProxyCIDRs []*net.IPNet
)

func currentTrustedProxyCIDRs() []*net.IPNet {
	spec := os.Getenv("KRATOS_TRUSTED_PROXY_CIDRS")
	trustedProxyMu.RLock()
	if spec == trustedProxySpec {
		cidrs := trustedProxyCIDRs
		trustedProxyMu.RUnlock()
		return cidrs
	}
	trustedProxyMu.RUnlock()

	parsed := parseTrustedProxyCIDRs(spec)
	trustedProxyMu.Lock()
	trustedProxySpec = spec
	trustedProxyCIDRs = parsed
	trustedProxyMu.Unlock()
	return parsed
}

// xffTrustedProxyConfigured reports whether the off-host XFF trust allowlist
// is explicitly configured via KRATOS_TRUSTED_PROXY_CIDRS.
func xffTrustedProxyConfigured() bool {
	return strings.TrimSpace(os.Getenv("KRATOS_TRUSTED_PROXY_CIDRS")) != ""
}

// warnXFFTrustedProxyStartup 在启动期亮出 XFF 信任姿态（V 桶 minor：P0 XFF
// 可信代理门的默认配置兑现）。KRATOS_TRUSTED_PROXY_CIDRS 未配置时仅回环对端
// 可供给 X-Forwarded-For——离机 frps/反代拓扑下直连对端非回环，XFF 被忽略，
// 登录限流按代理出口 IP 坍缩为全站共享单桶（暴破即全员锁死）。文档化拓扑
// （Caddy/frps 同机回环）不受影响；离机前置须在白名单登记其出口地址。
func warnXFFTrustedProxyStartup(lg loggateway.Logger) {
	if lg == nil || xffTrustedProxyConfigured() {
		return
	}
	lg.Warn("KRATOS_TRUSTED_PROXY_CIDRS unset: only loopback peers may supply X-Forwarded-For; off-host frps/reverse-proxy topologies collapse login rate limiting into the proxy single bucket",
		loggateway.StepID("http.login_ratelimit"))
}

// parseTrustedProxyCIDRs parses a comma-separated list of CIDRs or IPs.
func parseTrustedProxyCIDRs(spec string) []*net.IPNet {
	var out []*net.IPNet
	for _, raw := range strings.Split(spec, ",") {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if _, n, err := net.ParseCIDR(raw); err == nil {
			out = append(out, n)
			continue
		}
		if pip := net.ParseIP(raw); pip != nil {
			bits := 32
			if pip.To4() == nil {
				bits = 128
			}
			out = append(out, &net.IPNet{IP: pip, Mask: net.CIDRMask(bits, bits)})
		}
	}
	return out
}

func remoteHost(addr string) string {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	return strings.Trim(strings.TrimSpace(host), "[]")
}

func isTrustedProxyIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip.IsLoopback() {
		return true
	}
	for _, n := range currentTrustedProxyCIDRs() {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// trustedProxyPeer reports whether the direct peer may supply X-Forwarded-For
// (F2): loopback by default (the documented same-host frps/Caddy topology);
// off-host proxies must be listed in KRATOS_TRUSTED_PROXY_CIDRS (comma
// separated CIDRs or IPs).
func trustedProxyPeer(remoteAddr string) bool {
	return isTrustedProxyIP(net.ParseIP(remoteHost(remoteAddr)))
}

// clientIP extracts the end-user IP. When the direct peer is a trusted proxy
// (loopback or in KRATOS_TRUSTED_PROXY_CIDRS), it walks X-Forwarded-For
// right-to-left skipping trusted proxy IPs so attacker-forged leftmost entries
// can never bypass rate limits or lock out victim IPs. XFF from untrusted
// peers is ignored completely.
func clientIP(r *nethttp.Request) string {
	peer := remoteHost(r.RemoteAddr)
	if !isTrustedProxyIP(net.ParseIP(peer)) {
		return peer
	}
	xffVals := r.Header.Values("X-Forwarded-For")
	if len(xffVals) == 0 {
		return peer
	}
	var hops []string
	for _, v := range xffVals {
		for _, part := range strings.Split(v, ",") {
			if s := strings.TrimSpace(part); s != "" {
				hops = append(hops, s)
			}
		}
	}
	if len(hops) == 0 {
		return peer
	}
	var fallbackTrusted string
	for i := len(hops) - 1; i >= 0; i-- {
		ip := net.ParseIP(remoteHost(hops[i]))
		if ip == nil {
			break
		}
		if !isTrustedProxyIP(ip) {
			return ip.String()
		}
		fallbackTrusted = ip.String()
	}
	if fallbackTrusted != "" {
		return fallbackTrusted
	}
	return peer
}

type statusRecorder struct {
	nethttp.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}
