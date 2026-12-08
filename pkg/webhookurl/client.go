package webhookurl

import (
	"net/http"
	"time"

	"aranea-agents/pkg/outboundguard"
)

// NewOutboundHTTPClient returns a client for webhook POSTs: per-request timeout,
// connect-time SSRF protection (mitigating DNS rebinding TOCTOU), and no redirects.
func NewOutboundHTTPClient(timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = 8 * time.Second
	}
	client := outboundguard.NewClient(timeout)
	client.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return client
}
