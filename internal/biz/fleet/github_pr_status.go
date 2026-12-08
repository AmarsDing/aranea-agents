package fleet

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"aranea-agents/pkg/apierror"
)

type GitHubPRStatus struct {
	State         string
	Checks        string
	FailingChecks []string
	TotalChecks   int
}

// CodingDraftPRStatus reads an existing receipt for the authorized project and evidence.
func (u *Usecase) CodingDraftPRStatus(ctx context.Context, workspaceID, taskID, projectID, evidence string) (GitHubPRStatus, error) {
	target := u.githubPRTarget(workspaceID, projectID)
	if target.CredentialID == 0 || evidence == "" {
		return GitHubPRStatus{}, apierror.NotFound(domain, "no GitHub delivery for this task")
	}
	receipt, found, err := u.codingDraftPRReceipt(ctx, taskID, target.Repository, evidence)
	if err != nil {
		return GitHubPRStatus{}, err
	}
	if !found {
		return GitHubPRStatus{}, apierror.NotFound(domain, "no GitHub delivery for this task")
	}
	vault, ok := getKeyVault().(githubTokenVault)
	if !ok {
		return GitHubPRStatus{}, apierror.FailedPrecondition(domain, "GitHub delivery credential vault is unavailable")
	}
	token, err := vault.RevealGitHubToken(ctx, workspaceID, target.CredentialID)
	if err != nil || strings.TrimSpace(token) == "" {
		return GitHubPRStatus{}, apierror.FailedPrecondition(domain, "GitHub delivery credential is unavailable")
	}
	client := gitHubDraftClient{endpoint: "https://api.github.com", http: &http.Client{
		Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
	input := draftPRInput{target: target, branch: "aranea/" + codingWorktreeID(taskID), headSHA: receipt.HeadSHA}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	return client.readStatus(ctx, token, input, receipt.Number)
}

func (c gitHubDraftClient) readStatus(ctx context.Context, token string, input draftPRInput, number int64) (GitHubPRStatus, error) {
	root := "/repos/" + input.target.Repository
	var pr gitHubPR
	if _, err := c.call(ctx, token, http.MethodGet, fmt.Sprintf("%s/pulls/%d", root, number), nil, &pr); err != nil {
		return GitHubPRStatus{}, err
	}
	if pr.Number != number || !gitHubPRMatchesRoute(pr, input) || (pr.State != "open" && pr.State != "closed") {
		return GitHubPRStatus{}, apierror.Conflict(domain, "GitHub pull request no longer matches the delivery")
	}
	state := pr.State
	switch {
	case pr.Merged:
		state = "merged"
	case pr.Draft && pr.State == "open":
		state = "draft"
	}
	status := GitHubPRStatus{State: state, Checks: "unavailable"}
	if pr.Head.SHA != input.headSHA {
		status.Checks = "outdated"
		return status, nil
	}
	if !validDeliverySHA(input.headSHA) {
		return status, nil
	}
	var runs gitHubCheckRuns
	if _, err := c.call(ctx, token, http.MethodGet, root+"/commits/"+input.headSHA+"/check-runs?filter=latest&per_page=100", nil, &runs); err != nil {
		return status, nil
	}
	return runs.summarize(status, input.headSHA), nil
}

type gitHubCheckRuns struct {
	Total int `json:"total_count"`
	Runs  []struct {
		Name       string `json:"name"`
		HeadSHA    string `json:"head_sha"`
		Status     string `json:"status"`
		Conclusion string `json:"conclusion"`
	} `json:"check_runs"`
}

func (checks gitHubCheckRuns) summarize(result GitHubPRStatus, head string) GitHubPRStatus {
	if checks.Runs == nil || checks.Total < 0 || checks.Total > 100000 {
		return result
	}
	result.TotalChecks = max(checks.Total, len(checks.Runs))
	if result.TotalChecks == 0 {
		result.Checks = "none"
		return result
	}
	pending, incomplete, failed := false, checks.Total != len(checks.Runs), false
	for _, run := range checks.Runs {
		if run.HeadSHA != head {
			incomplete = true
			continue
		}
		if run.Status != "completed" {
			pending = true
			continue
		}
		switch run.Conclusion {
		case "success", "neutral", "skipped":
		case "failure", "cancelled", "timed_out", "action_required", "stale", "startup_failure":
			failed = true
			if len(result.FailingChecks) < 12 && strings.TrimSpace(run.Name) != "" {
				result.FailingChecks = append(result.FailingChecks, run.Name)
			}
		default:
			incomplete = true
		}
	}
	switch {
	case failed:
		result.Checks = "failed"
	case incomplete:
		result.Checks = "unavailable"
	case pending:
		result.Checks = "pending"
	default:
		result.Checks = "passed"
	}
	return result
}

func validDeliverySHA(value string) bool {
	return (len(value) == 40 || len(value) == 64) && strings.IndexFunc(value, func(r rune) bool {
		return !(r >= '0' && r <= '9') && !(r >= 'a' && r <= 'f')
	}) == -1
}
