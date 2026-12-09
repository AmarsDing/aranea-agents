package llmgateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// validateUpstreamBaseURL restricts upstream endpoints to http/https and enforces
// SSRF policy: link-local/metadata/multicast/unspecified are always blocked;
// loopback/private/CGNAT are blocked unless allowLocal is true (AuthLocalModel).
func validateUpstreamBaseURL(raw string, allowLocal bool) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return errors.New("invalid upstream base_url")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("unsupported base_url scheme: %q", u.Scheme)
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "" {
		return errors.New("invalid upstream base_url host")
	}
	if !allowLocal && (host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local")) {
		return fmt.Errorf("%w: %q requires local_model auth_kind", ErrSSRFBlocked, host)
	}
	if ip := net.ParseIP(host); ip != nil {
		if !isPermittedIP(ip, allowLocal) {
			return fmt.Errorf("%w: %q", ErrSSRFBlocked, host)
		}
	}
	return nil
}

func isPermittedIP(ip net.IP, allowLocal bool) bool {
	if ip == nil {
		return false
	}
	// Always block cloud metadata IPv6 (AWS IMDSv2 fd00:ec2::254) and link-local/multicast/unspecified.
	if ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() || ip.Equal(awsIMDSv6IP) {
		return false
	}
	if allowLocal {
		// By default local_model only permits loopback (127.0.0.1 / ::1); private LAN/cluster CIDRs
		// require explicit operator allowlist via SafeDialContextWithCIDRs (P0-2).
		if ip.IsLoopback() {
			return true
		}
		return false
	}
	if ip.IsLoopback() || ip.IsPrivate() {
		return false
	}
	if ip4 := ip.To4(); ip4 != nil {
		if ip4[0] == cgnatPrefixFirstByte && ip4[1] >= 64 && ip4[1] <= 127 {
			return false
		}
	}
	return true
}

var awsIMDSv6IP = net.ParseIP("fd00:ec2::254")

func isPermittedIPWithCIDRs(ip net.IP, allowLocal bool, allowedLocalCIDRs []*net.IPNet) bool {
	if isPermittedIP(ip, allowLocal) {
		return true
	}
	if !allowLocal || ip == nil || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() || ip.Equal(awsIMDSv6IP) {
		return false
	}
	for _, cidr := range allowedLocalCIDRs {
		if cidr != nil && cidr.Contains(ip) {
			return true
		}
	}
	return false
}

// SafeDialContext returns a DialContext function that resolves DNS and verifies
// every target IP against SSRF policy before connecting (prevents DNS rebinding).
func SafeDialContext(allowLocal bool) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return SafeDialContextWithCIDRs(allowLocal, nil)
}

// SafeDialContextWithCIDRs enforces SSRF policy while optionally permitting
// operator-allowlisted private CIDRs for self-hosted local models.
func SafeDialContextWithCIDRs(allowLocal bool, allowedLocalCIDRs []*net.IPNet) func(ctx context.Context, network, addr string) (net.Conn, error) {
	dialer := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		if ip := net.ParseIP(host); ip != nil {
			if !isPermittedIPWithCIDRs(ip, allowLocal, allowedLocalCIDRs) {
				return nil, fmt.Errorf("%w: %s", ErrSSRFBlocked, host)
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		}
		ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, err
		}
		if len(ips) == 0 {
			return nil, fmt.Errorf("%w: no IP for %s", ErrSSRFBlocked, host)
		}
		for _, ipAddr := range ips {
			if !isPermittedIPWithCIDRs(ipAddr.IP, allowLocal, allowedLocalCIDRs) {
				return nil, fmt.Errorf("%w: %s resolved to %s", ErrSSRFBlocked, host, ipAddr.IP.String())
			}
		}
		return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].IP.String(), port))
	}
}

func paceScore(m UpstreamMember, now time.Time) float64 {
	rem := m.RemainingRatio
	if rem <= 0 {
		return 0
	}
	if m.WindowResetAt.IsZero() || !m.WindowResetAt.After(now) {
		return rem
	}
	hoursLeft := m.WindowResetAt.Sub(now).Hours()
	if hoursLeft < 0.25 {
		hoursLeft = 0.25
	}
	return rem / hoursLeft
}

func sessionAffinityKey(ws, groupID string, req *CanonicalRequest) string {
	if req == nil {
		return ""
	}
	prefix := ws + "|" + groupID
	if req.SessionID != "" {
		return prefix + "|sid:" + req.SessionID
	}
	for _, m := range req.Messages {
		if m.Role == "user" && strings.TrimSpace(m.Content) != "" {
			sum := sha256.Sum256([]byte(m.Content))
			return prefix + "|msg:" + hex.EncodeToString(sum[:8])
		}
	}
	return ""
}

func lastUserMessageText(req *CanonicalRequest) string {
	if req == nil {
		return ""
	}
	for i := len(req.Messages) - 1; i >= 0; i-- {
		if req.Messages[i].Role == "user" && strings.TrimSpace(req.Messages[i].Content) != "" {
			return req.Messages[i].Content
		}
	}
	return ""
}

func hasMember(list []UpstreamMember, id string) bool {
	for _, m := range list {
		if m.ID == id {
			return true
		}
	}
	return false
}

func promoteMember(list []UpstreamMember, id string) []UpstreamMember {
	for i, m := range list {
		if m.ID == id {
			if i == 0 {
				return list
			}
			out := make([]UpstreamMember, 0, len(list))
			out = append(out, m)
			out = append(out, list[:i]...)
			out = append(out, list[i+1:]...)
			return out
		}
	}
	return list
}

type memoryRPMLimiter struct {
	mu      sync.Mutex
	buckets map[string][]time.Time
}

func newMemoryRPMLimiter() *memoryRPMLimiter {
	return &memoryRPMLimiter{buckets: make(map[string][]time.Time)}
}

func (l *memoryRPMLimiter) Allow(_ context.Context, key string, rpm int) bool {
	if rpm <= 0 {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	cutoff := now.Add(-time.Minute)
	if len(l.buckets) > maxLimiterBuckets {
		for k, ts := range l.buckets {
			if len(ts) == 0 || !ts[len(ts)-1].After(cutoff) {
				delete(l.buckets, k)
			}
		}
	}
	ts := l.buckets[key]
	kept := ts[:0]
	for _, t := range ts {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= rpm {
		l.buckets[key] = kept
		return false
	}
	kept = append(kept, now)
	l.buckets[key] = kept
	return true
}

func upstreamEndpointURL(m UpstreamMember, stream bool) string {
	base := strings.TrimRight(m.BaseURL, "/")
	switch m.Protocol {
	case ProtoOpenAIChat:
		if strings.HasSuffix(base, "/chat/completions") {
			return base
		}
		if hasAPIVersionSuffix(base) {
			return base + "/chat/completions"
		}
		return base + "/v1/chat/completions"
	case ProtoOpenAIResponses:
		if strings.HasSuffix(base, "/responses") {
			return base
		}
		if hasAPIVersionSuffix(base) {
			return base + "/responses"
		}
		return base + "/v1/responses"
	case ProtoAnthropic:
		if strings.HasSuffix(base, "/messages") {
			return base
		}
		if strings.HasSuffix(base, "/v1") {
			return base + "/messages"
		}
		return base + "/v1/messages"
	case ProtoGemini:
		action := "generateContent"
		if stream {
			action = "streamGenerateContent?alt=sse"
		}
		return fmt.Sprintf("%s/v1beta/models/%s:%s", base, url.PathEscape(m.Model), action)
	default:
		return base
	}
}

// hasAPIVersionSuffix：地址已带版本段（/v1、智谱编码的 /v4、方舟的 /v3），只补资源路径。
func hasAPIVersionSuffix(base string) bool {
	i := strings.LastIndex(base, "/v")
	if i < 0 || i+2 >= len(base) {
		return false
	}
	for _, c := range base[i+2:] {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func applyUpstreamAuthHeaders(req *http.Request, m UpstreamMember) {
	if m.APIKey == "" {
		return
	}
	switch m.Protocol {
	case ProtoAnthropic:
		req.Header.Set("x-api-key", m.APIKey)
		req.Header.Set("anthropic-version", "2023-06-01")
	case ProtoGemini:
		req.Header.Set("x-goog-api-key", m.APIKey)
	default:
		req.Header.Set("Authorization", "Bearer "+m.APIKey)
	}
}
