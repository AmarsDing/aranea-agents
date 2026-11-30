package tools

import (
	"aranea-agents/pkg/apierror"

	trpcclaudecode "trpc.group/trpc-go/trpc-agent-go/tool/claudecode"
)

// assembleClaudeCodeToolset creates the claudecode toolset with sandbox.
func (ac *assembleContext) assembleClaudeCodeToolset() error {
	if !ac.enabled["claudecode"] {
		return nil
	}

	var opts []trpcclaudecode.Option
	if ac.cfg.ClaudeCode.Dir != "" {
		opts = append(opts, trpcclaudecode.WithBaseDir(ac.cfg.ClaudeCode.Dir))
	}
	if ac.cfg.ClaudeCode.ReadOnly {
		opts = append(opts, trpcclaudecode.WithReadOnly(true))
	}
	if ac.cfg.ClaudeCode.MaxFileSize > 0 {
		opts = append(opts, trpcclaudecode.WithMaxFileSize(ac.cfg.ClaudeCode.MaxFileSize))
	}
	if ac.cfg.ClaudeCode.WebFetch != nil {
		opts = append(opts, trpcclaudecode.WithWebFetchOptions(trpcclaudecode.WebFetchOptions{
			AllowAll:         ac.cfg.ClaudeCode.WebFetch.AllowAll,
			AllowedDomains:   ac.cfg.ClaudeCode.WebFetch.AllowedDomains,
			BlockedDomains:   ac.cfg.ClaudeCode.WebFetch.BlockedDomains,
			Timeout:          ac.cfg.ClaudeCode.WebFetch.Timeout,
			MaxContentLength: ac.cfg.ClaudeCode.WebFetch.MaxContentLength,
		}))
	}
	if ac.cfg.ClaudeCode.WebSearch != nil {
		opts = append(opts, trpcclaudecode.WithWebSearchOptions(trpcclaudecode.WebSearchOptions{
			Provider: ac.cfg.ClaudeCode.WebSearch.Provider,
			BaseURL:  ac.cfg.ClaudeCode.WebSearch.BaseURL,
			APIKey:   ac.cfg.ClaudeCode.WebSearch.APIKey,
			EngineID: ac.cfg.ClaudeCode.WebSearch.EngineID,
		}))
	}

	ts, err := trpcclaudecode.NewToolSet(opts...)
	if err != nil {
		return apierror.Internal(apierror.DomainTool, "claudecode: "+err.Error())
	}
	ts = SandboxedToolSet(ts, ClaudeCodeSandboxConfig{
		BaseDir:          ac.cfg.ClaudeCode.Dir,
		ReadOnly:         ac.cfg.ClaudeCode.ReadOnly,
		CommandAllowList: ac.cfg.ClaudeCode.CommandAllowList,
	})
	ac.out.ToolSets = append(ac.out.ToolSets, ts)
	return nil
}
