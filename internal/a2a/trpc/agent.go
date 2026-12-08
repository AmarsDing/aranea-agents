// Package trpc bridges biz A2A proxy agents to trpc-agent-go a2aagent.
package trpc

import (
	"context"
	"strings"
	"time"

	"aranea-agents/internal/a2a"
	"aranea-agents/internal/biz"
	"aranea-agents/pkg/apierror"

	a2aclient "trpc.group/trpc-go/trpc-a2a-go/client"
	trpcagent "trpc.group/trpc-go/trpc-agent-go/agent"
	a2aagent "trpc.group/trpc-go/trpc-agent-go/agent/a2aagent"
)

// BuildTRPCA2AAgent wraps a remote A2A service as a local agent.Agent.
func BuildTRPCA2AAgent(_ context.Context, ag biz.Agent, cfg biz.A2AProxyConfig) (trpcagent.Agent, error) {
	if strings.TrimSpace(ag.AgentKey) == "" {
		return nil, apierror.BadRequest(apierror.DomainAgent, "agent_key required")
	}
	remoteURL := strings.TrimSpace(cfg.RemoteURL)
	if remoteURL == "" {
		remoteURL = strings.TrimSpace(cfg.AgentCardURL)
	}
	if remoteURL == "" {
		return nil, apierror.BadRequest(apierror.DomainAgent, "a2a_proxy remote_url is required")
	}
	// C-07: enforce the same SSRF validation on proxy agents as remote card discovery/invoke.
	if err := a2a.ValidateRemoteURL(remoteURL); err != nil {
		return nil, apierror.BadRequest(apierror.DomainA2A, "remote_url blocked by SSRF policy").WithCause(err)
	}

	opts := []a2aagent.Option{
		a2aagent.WithName(ag.AgentKey),
		a2aagent.WithDescription(strings.TrimSpace(ag.AgentDescription)),
		a2aagent.WithAgentCardURL(remoteURL),
	}
	if cfg.EnableStreaming {
		opts = append(opts, a2aagent.WithEnableStreaming(true))
	} else {
		opts = append(opts, a2aagent.WithEnableStreaming(false))
	}
	timeoutSec := cfg.TimeoutSeconds
	if timeoutSec <= 0 {
		timeoutSec = 30
	}
	timeout := time.Duration(timeoutSec) * time.Second
	clientOpts := []a2aclient.Option{
		// Place SSRF-safe HTTP client first so mTLS auth options (which also embed
		// ssrfSafeDialer + ssrfCheckRedirect) can replace it cleanly.
		a2aclient.WithHTTPClient(a2a.NewSSRFSafeHTTPClient(timeout)),
		// V-2：对端为舰队内 aranea 时以共享密钥给 X-User-ID 加签，
		// 恢复 P0 未签名头拒信后的身份传递（密钥未配置则不加签）。
		// 出库后为应用层中间件实现（internal/a2a/identity_hmac_middleware.go）。
		a2aclient.WithMiddleware(a2a.NewSignedIdentityClientMiddleware(
			a2a.IdentityHMACSecretFromEnv(), "X-User-ID")),
	}
	if authOpts, err := a2aProxyClientAuthOptions(cfg); err != nil {
		return nil, err
	} else {
		clientOpts = append(clientOpts, authOpts...)
	}
	clientOpts = append(clientOpts, a2aclient.WithTimeout(timeout))
	opts = append(opts, a2aagent.WithA2AClientExtraOptions(clientOpts...))

	proxy, err := a2aagent.New(opts...)
	if err != nil {
		return nil, apierror.Internal(apierror.DomainAgent, "build a2a proxy agent").WithCause(err)
	}
	return proxy, nil
}
