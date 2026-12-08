package fleet

import (
	"net/url"
	"regexp"
	"strings"

	"aranea-agents/pkg/apierror"
)

var githubWorkItemPath = regexp.MustCompile(`^/[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+/(issues|pull)/([1-9][0-9]*)/?$`)

func workspaceTaskSource(raw string) (string, string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", "", nil
	}
	parsed, err := url.Parse(raw)
	if err != nil || len(raw) > 512 || parsed.Scheme != "https" || !strings.EqualFold(parsed.Host, "github.com") || parsed.User != nil {
		return "", "", apierror.BadRequest(domain, "请输入 GitHub Issue 或 Pull Request 地址")
	}
	parts := githubWorkItemPath.FindStringSubmatch(parsed.EscapedPath())
	if len(parts) != 3 {
		return "", "", apierror.BadRequest(domain, "请输入 GitHub Issue 或 Pull Request 地址")
	}
	name := "issue-" + parts[2]
	if parts[1] == "pull" {
		name = "pr-" + parts[2]
	}
	return "https://github.com" + strings.TrimSuffix(parts[0], "/"), name, nil
}
