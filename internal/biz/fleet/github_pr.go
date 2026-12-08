package fleet

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"aranea-agents/pkg/apierror"
)

const kindCodingDraftPR = "coding_draft_pr"

var githubName = regexp.MustCompile(`^[a-zA-Z0-9_.-]+$`)

type GitHubPRTarget struct {
	WorkspaceID  string `json:"workspace_id"`
	ProjectID    string `json:"project_id"`
	Repository   string `json:"repository"`
	BaseBranch   string `json:"base_branch"`
	CredentialID int64  `json:"credential_id"`
}

func ParseGitHubPRTargets(raw string) ([]GitHubPRTarget, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var targets []GitHubPRTarget
	input := json.NewDecoder(strings.NewReader(raw))
	input.DisallowUnknownFields()
	if err := input.Decode(&targets); err != nil {
		return nil, errors.New("invalid GitHub draft PR target configuration")
	}
	if input.Decode(new(any)) != io.EOF {
		return nil, errors.New("invalid trailing GitHub draft PR configuration")
	}
	seen := make(map[[2]string]bool, len(targets))
	for index := range targets {
		target := &targets[index]
		target.Repository = strings.ToLower(target.Repository)
		key := [2]string{target.WorkspaceID, target.ProjectID}
		if key[0] == "" || key[1] == "" || seen[key] || target.CredentialID < 1 || !validGitHubRepository(target.Repository) ||
			!validGitHubBranch(target.BaseBranch) {
			return nil, errors.New("invalid or duplicated GitHub draft PR target")
		}
		seen[key] = true
	}
	return targets, nil
}

func validGitHubRepository(name string) bool {
	owner, repo, ok := strings.Cut(name, "/")
	return ok && len(owner) <= 39 && len(repo) <= 100 && githubName.MatchString(owner) && githubName.MatchString(repo) &&
		owner != "." && owner != ".." && repo != "." && repo != ".."
}

func validGitHubBranch(name string) bool {
	if name == "" || len(name) > 255 || strings.HasPrefix(name, "-") || strings.HasPrefix(name, "refs/") ||
		strings.Contains(name, "..") || strings.Contains(name, "@{") || strings.ContainsAny(name, " ~^:?*[\\") || name == "@" {
		return false
	}
	for _, segment := range strings.Split(name, "/") {
		if segment == "" || strings.HasPrefix(segment, ".") || strings.HasSuffix(segment, ".") || strings.HasSuffix(segment, ".lock") ||
			strings.IndexFunc(segment, unicode.IsControl) >= 0 {
			return false
		}
	}
	return true
}

func gitHubRemoteRepository(raw string) string {
	var name string
	switch {
	case strings.HasPrefix(raw, "git@github.com:"):
		name = strings.TrimPrefix(raw, "git@github.com:")
	default:
		target, err := url.Parse(raw)
		if err != nil || !strings.EqualFold(target.Host, "github.com") || target.RawQuery != "" || target.Fragment != "" ||
			(target.Scheme != "https" && target.Scheme != "ssh") || target.EscapedPath() != target.Path {
			return ""
		}
		if target.User != nil && (target.Scheme != "ssh" || target.User.String() != "git") {
			return ""
		}
		name = strings.TrimPrefix(target.Path, "/")
	}
	name = strings.ToLower(strings.TrimSuffix(name, ".git"))
	if !validGitHubRepository(name) {
		return ""
	}
	return name
}

type GitHubDraftPR struct {
	Repository string `json:"repository"`
	Number     int64  `json:"number"`
	URL        string `json:"url"`
	HeadSHA    string `json:"head_sha"`
	BaseSHA    string `json:"base_sha"`
	State      string `json:"state"`
	EvidenceID string `json:"evidence_id,omitempty"`
}

type draftPRInput struct {
	target                                GitHubPRTarget
	branch, headSHA, baseSHA, title, body string
}

type githubTokenVault interface {
	RevealGitHubToken(ctx context.Context, workspaceID string, id int64) (string, error)
}

// CreateCodingDraftPR publishes only the explicitly approved GitHub branch.
func (u *Usecase) CreateCodingDraftPR(ctx context.Context, workspaceID, taskID, projectID, evidence, title, body string) (GitHubDraftPR, error) {
	unlock := u.lockReview(codingWorktreeID(taskID))
	defer unlock()
	target := u.githubPRTarget(workspaceID, projectID)
	if target.CredentialID == 0 {
		return GitHubDraftPR{}, apierror.FailedPrecondition(domain, "GitHub draft PR delivery is not configured for this project")
	}
	title = strings.TrimSpace(title)
	if title == "" || !utf8.ValidString(title) || utf8.RuneCountInString(title) > 256 || strings.IndexFunc(title, unicode.IsControl) >= 0 ||
		!utf8.ValidString(body) || len(body) > 16000 || strings.ContainsRune(body, 0) {
		return GitHubDraftPR{}, apierror.BadRequest(domain, "invalid pull request title or body")
	}
	if err := u.checkReviewNotesResolved(ctx, codingWorktreeID(taskID)); err != nil {
		return GitHubDraftPR{}, err
	}
	approvalStore, ok := u.store.(interface {
		ApprovedCodingEvidence(context.Context, string, string) (string, error)
	})
	if !ok {
		return GitHubDraftPR{}, apierror.FailedPrecondition(domain, "交付验收存储不可用")
	}
	approved, err := approvalStore.ApprovedCodingEvidence(ctx, taskID, projectID)
	if err != nil {
		return GitHubDraftPR{}, err
	}
	if approved == "" || approved != evidence {
		return GitHubDraftPR{}, apierror.Conflict(domain, "编码任务需要重新验收后才能交付")
	}
	snapshot, err := u.codingDraftSnapshot(ctx, taskID, projectID, evidence, target)
	if err != nil {
		return GitHubDraftPR{}, err
	}
	receipt, found, err := u.codingDraftPRReceipt(ctx, taskID, target.Repository, evidence)
	if err != nil {
		return GitHubDraftPR{}, err
	}
	if found && receipt.HeadSHA == snapshot.headSHA && receipt.BaseSHA == snapshot.baseSHA {
		return receipt, nil
	}
	vault, ok := getKeyVault().(githubTokenVault)
	if !ok {
		return GitHubDraftPR{}, apierror.FailedPrecondition(domain, "GitHub delivery credential vault is unavailable")
	}
	token, err := vault.RevealGitHubToken(ctx, workspaceID, target.CredentialID)
	if err != nil || strings.TrimSpace(token) == "" {
		return GitHubDraftPR{}, apierror.FailedPrecondition(domain, "GitHub delivery credential is unavailable")
	}
	client := gitHubDraftClient{endpoint: "https://api.github.com", http: &http.Client{
		Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
	snapshot.title, snapshot.body = title, body
	ctx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	receipt, err = client.createDraft(ctx, token, snapshot)
	if err != nil {
		return GitHubDraftPR{}, err
	}
	receipt.EvidenceID = evidence
	saveCtx, saveCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer saveCancel()
	if err := putDoc(saveCtx, u.store, kindCodingDraftPR, codingWorktreeID(taskID), receipt); err != nil {
		return GitHubDraftPR{}, err
	}
	return receipt, nil
}

func (u *Usecase) githubPRTarget(workspaceID, projectID string) GitHubPRTarget {
	for _, target := range u.opts.GitHubPRTargets {
		if target.WorkspaceID == workspaceID && target.ProjectID == projectID {
			return target
		}
	}
	return GitHubPRTarget{}
}

func (u *Usecase) CodingDraftPRInfo(ctx context.Context, workspaceID, taskID, projectID, evidence string) (repository, link string) {
	target := u.githubPRTarget(workspaceID, projectID)
	if target.CredentialID == 0 || evidence == "" {
		return "", ""
	}
	receipt, found, err := u.codingDraftPRReceipt(ctx, taskID, target.Repository, evidence)
	if err != nil || !found {
		return target.Repository, ""
	}
	return target.Repository, receipt.URL
}

func (u *Usecase) codingDraftPRReceipt(ctx context.Context, taskID, repository, evidence string) (GitHubDraftPR, bool, error) {
	receipt, found, err := getDoc[GitHubDraftPR](ctx, u.store, kindCodingDraftPR, codingWorktreeID(taskID))
	if err != nil || !found || receipt.Repository != repository || receipt.Number < 1 || receipt.EvidenceID != evidence ||
		(receipt.State != "open" && receipt.State != "closed") {
		return GitHubDraftPR{}, false, err
	}
	receipt.URL = fmt.Sprintf("https://github.com/%s/pull/%d", repository, receipt.Number)
	return receipt, true, nil
}

func (u *Usecase) codingDraftSnapshot(ctx context.Context, taskID, projectID, evidence string, target GitHubPRTarget) (draftPRInput, error) {
	u.workspaceMu.Lock()
	defer u.workspaceMu.Unlock()
	checkout, err := u.CodingWorkspace(ctx, taskID, projectID)
	if err != nil {
		return draftPRInput{}, err
	}
	if checkout.ID == "" || checkout.Archived || checkout.Branch != "aranea/"+checkout.ID || checkout.Branch == target.BaseBranch {
		return draftPRInput{}, apierror.FailedPrecondition(domain, "active managed coding checkout required")
	}
	p, err := u.project(ctx, projectID)
	if err != nil {
		return draftPRInput{}, err
	}
	if err := validateCodingCheckout(ctx, u.opts.WorktreeRoot, p.Path, checkout); err != nil {
		return draftPRInput{}, err
	}
	pushRemote, err := runGit(ctx, checkout.Path, "remote", "get-url", "--push", "--all", "origin")
	if err != nil || gitHubRemoteRepository(strings.TrimSpace(pushRemote)) != target.Repository {
		return draftPRInput{}, apierror.FailedPrecondition(domain, "project push remote does not match the authorized GitHub repository")
	}
	sha, err := runGit(ctx, checkout.Path, "rev-parse", "--verify", "HEAD^{commit}")
	sha = strings.TrimSpace(sha)
	if err != nil || sha == "" || sha == checkout.BaseSHA {
		return draftPRInput{}, apierror.FailedPrecondition(domain, "managed branch must contain a delivery commit")
	}
	current, err := u.committedCodingEvidence(ctx, taskID, projectID)
	if err != nil {
		return draftPRInput{}, err
	}
	latest, err := runGit(ctx, checkout.Path, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil || evidence == "" || current != evidence || strings.TrimSpace(latest) != sha {
		return draftPRInput{}, apierror.Conflict(domain, "checkout changed since approval")
	}
	return draftPRInput{target: target, branch: checkout.Branch, headSHA: sha, baseSHA: checkout.BaseSHA}, nil
}

type gitHubDraftClient struct {
	endpoint string
	http     *http.Client
}

type gitHubPR struct {
	Number int64       `json:"number"`
	State  string      `json:"state"`
	Draft  bool        `json:"draft"`
	Merged bool        `json:"merged"`
	Head   gitHubPRRef `json:"head"`
	Base   gitHubPRRef `json:"base"`
}

type gitHubPRRef struct {
	Ref  string `json:"ref"`
	SHA  string `json:"sha"`
	Repo struct {
		FullName string `json:"full_name"`
	} `json:"repo"`
}

func (c gitHubDraftClient) createDraft(ctx context.Context, token string, input draftPRInput) (GitHubDraftPR, error) {
	repo := input.target.Repository
	root := "/repos/" + repo
	owner, _, _ := strings.Cut(repo, "/")
	lookup := url.Values{"state": {"all"}, "head": {owner + ":" + input.branch}, "base": {input.target.BaseBranch}, "per_page": {"100"}}
	existing := func() (GitHubDraftPR, error) {
		var matches []gitHubPR
		if _, err := c.call(ctx, token, http.MethodGet, root+"/pulls?"+lookup.Encode(), nil, &matches); err != nil {
			return GitHubDraftPR{}, err
		}
		for _, pr := range matches {
			if result, ok := validateGitHubPR(pr, input); ok {
				return result, nil
			}
		}
		if len(matches) > 0 {
			return GitHubDraftPR{}, apierror.Conflict(domain, "GitHub has a pull request for different branch evidence")
		}
		return GitHubDraftPR{}, nil
	}
	if receipt, err := existing(); err != nil || receipt.Number > 0 {
		return receipt, err
	}
	for _, ref := range [][2]string{{input.target.BaseBranch, input.baseSHA}, {input.branch, input.headSHA}} {
		var branch struct {
			Commit struct {
				SHA string `json:"sha"`
			} `json:"commit"`
		}
		status, err := c.call(ctx, token, http.MethodGet, root+"/branches/"+url.PathEscape(ref[0]), nil, &branch)
		if status == http.StatusNotFound {
			return GitHubDraftPR{}, apierror.FailedPrecondition(domain, "publish the approved branch and verify the target base on GitHub")
		}
		if err != nil {
			return GitHubDraftPR{}, err
		}
		if branch.Commit.SHA != ref[1] {
			return GitHubDraftPR{}, apierror.Conflict(domain, "remote base or branch no longer matches approved evidence")
		}
	}
	fields := map[string]any{"head": input.branch, "base": input.target.BaseBranch, "title": input.title, "body": input.body, "draft": true}
	var created gitHubPR
	_, err := c.call(ctx, token, http.MethodPost, root+"/pulls", fields, &created)
	if err != nil {
		// Two callers, or a lost POST response, can observe the same upstream receipt.
		if found, readErr := existing(); readErr == nil && found.Number > 0 {
			return found, nil
		}
		return GitHubDraftPR{}, err
	}
	if receipt, ok := validateGitHubPR(created, input); ok && created.Draft {
		return receipt, nil
	}
	if created.Draft && created.State == "open" && gitHubPRMatchesRoute(created, input) {
		// GitHub's create endpoint accepts a branch name. Close our draft if
		// that branch or its base moved between the preflight and the write.
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
		defer cancel()
		var closed gitHubPR
		if _, err := c.call(cleanup, token, http.MethodPatch, fmt.Sprintf("%s/pulls/%d", root, created.Number),
			map[string]string{"state": "closed"}, &closed); err != nil || closed.State != "closed" {
			return GitHubDraftPR{}, apierror.Conflict(domain,
				"remote branch evidence changed while creating GitHub draft #%d; automatic closure failed", created.Number)
		}
		return GitHubDraftPR{}, apierror.Conflict(domain, "remote branch evidence changed; the draft was closed")
	}
	return GitHubDraftPR{}, apierror.Conflict(domain, "GitHub created a pull request with unexpected branch evidence")
}

func validateGitHubPR(pr gitHubPR, input draftPRInput) (GitHubDraftPR, bool) {
	repo := input.target.Repository
	if !gitHubPRMatchesRoute(pr, input) || (pr.State != "open" && pr.State != "closed") ||
		pr.Head.SHA != input.headSHA || pr.Base.SHA != input.baseSHA {
		return GitHubDraftPR{}, false
	}
	return GitHubDraftPR{Repository: repo, Number: pr.Number, URL: fmt.Sprintf("https://github.com/%s/pull/%d", repo, pr.Number),
		HeadSHA: pr.Head.SHA, BaseSHA: pr.Base.SHA, State: pr.State}, true
}

func gitHubPRMatchesRoute(pr gitHubPR, input draftPRInput) bool {
	return pr.Number > 0 && pr.Head.Ref == input.branch && pr.Base.Ref == input.target.BaseBranch &&
		strings.EqualFold(pr.Head.Repo.FullName, input.target.Repository) &&
		strings.EqualFold(pr.Base.Repo.FullName, input.target.Repository)
}

func (c gitHubDraftClient) call(ctx context.Context, token, method, path string, value, out any) (int, error) {
	var body io.Reader
	if value != nil {
		raw, err := json.Marshal(value)
		if err != nil {
			return 0, err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.endpoint+path, body)
	if err != nil {
		return 0, apierror.Unavailable(domain, "GitHub request could not be prepared")
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-GitHub-Api-Version", "2026-03-10")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return 0, apierror.Unavailable(domain, "GitHub request failed")
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		if res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusUnauthorized {
			return res.StatusCode, apierror.FailedPrecondition(domain, "GitHub rejected the delivery credential or repository permissions")
		}
		if res.StatusCode == http.StatusUnprocessableEntity {
			return res.StatusCode, apierror.Conflict(domain, "GitHub rejected the draft pull request")
		}
		return res.StatusCode, apierror.Unavailable(domain, "GitHub pull request API is unavailable")
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(out); err != nil {
		return res.StatusCode, apierror.Unavailable(domain, "GitHub returned an invalid response")
	}
	return res.StatusCode, nil
}
