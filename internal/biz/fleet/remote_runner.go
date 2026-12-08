package fleet

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"aranea-agents/internal/tools/preview"
	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/apierror"
)

const (
	kindRemoteRunner   = "remote_runner"
	remoteRunnerLease  = 45 * time.Second
	RemoteBundleLimit  = 12 << 20
	RemoteRequestLimit = 18 << 20
)

var runnerIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,80}$`)
var remoteDispatchPattern = regexp.MustCompile(`^disp_[a-f0-9]{8,32}$`)
var gitObjectPattern = regexp.MustCompile(`^(?:[a-f0-9]{40}|[a-f0-9]{64})$`)

// RemoteRunnerConfig authorizes one deployment-owned identity to named projects
// in a single tenant. Only the SHA-256 of the bearer credential is configured.
type RemoteRunnerConfig struct {
	ID          string   `json:"id"`
	WorkspaceID string   `json:"workspace_id"`
	TokenSHA256 string   `json:"token_sha256"`
	Projects    []string `json:"projects"`
	Agents      []string `json:"agents"`
}

func ParseRemoteRunners(raw string) ([]RemoteRunnerConfig, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	var runners []RemoteRunnerConfig
	if decoder.Decode(&runners) != nil || decoder.Decode(new(any)) != io.EOF || len(runners) > 64 {
		return nil, errors.New("invalid Fleet remote runner configuration")
	}
	seen := make(map[string]bool, len(runners))
	var credentials = make(map[string]bool, len(runners))
	for _, runner := range runners {
		decoded, err := hex.DecodeString(runner.TokenSHA256)
		if !runnerIDPattern.MatchString(runner.ID) || !runnerIDPattern.MatchString(runner.WorkspaceID) ||
			len(runner.Projects) == 0 || len(runner.Projects) > 64 || len(runner.Agents) == 0 || len(runner.Agents) > 16 ||
			seen[runner.ID] || err != nil || len(decoded) != sha256.Size || credentials[string(decoded)] {
			return nil, errors.New("invalid or duplicate Fleet remote runner identity")
		}
		for _, key := range append(slices.Clone(runner.Projects), runner.Agents...) {
			if !runnerIDPattern.MatchString(key) || key == "shell" {
				return nil, errors.New("invalid Fleet remote runner capability")
			}
		}
		seen[runner.ID], credentials[string(decoded)] = true, true
	}
	return runners, nil
}

type remoteRunnerHeartbeat struct {
	Generation string    `json:"generation"`
	Current    string    `json:"current,omitempty"`
	Projects   []string  `json:"projects"`
	Agents     []string  `json:"agents"`
	Expires    time.Time `json:"expires"`
}

// RemoteRunnerCall is the machine protocol for the dedicated runner endpoint.
type RemoteRunnerCall struct {
	HostID       string            `json:"host_id"`
	Generation   string            `json:"generation"`
	Action       string            `json:"action"`
	Projects     []string          `json:"projects,omitempty"`
	Agents       []string          `json:"agents,omitempty"`
	TaskID       string            `json:"task_id,omitempty"`
	DispatchID   string            `json:"dispatch_id,omitempty"`
	AttemptToken string            `json:"attempt_token,omitempty"`
	Outcome      string            `json:"outcome,omitempty"`
	Summary      string            `json:"summary,omitempty"`
	Log          string            `json:"log,omitempty"`
	ResultSHA    string            `json:"result_sha,omitempty"`
	Bundle       []byte            `json:"bundle,omitempty"`
	Args         map[string]string `json:"args,omitempty"`
}

type RemoteRunnerReply struct {
	Job            *RemoteRunnerJob `json:"job,omitempty"`
	ActiveDispatch string           `json:"active_dispatch,omitempty"`
	Output         string           `json:"output,omitempty"`
}

type RemoteRunnerJob struct {
	TaskID       string `json:"task_id"`
	DispatchID   string `json:"dispatch_id"`
	ProjectID    string `json:"project_id"`
	Agent        string `json:"agent"`
	Prompt       string `json:"prompt"`
	BaseSHA      string `json:"base_sha"`
	BaseBundle   []byte `json:"base_bundle,omitempty"`
	AttemptToken string `json:"attempt_token"`
}

func (u *Usecase) HasRemoteRunners() bool { return len(u.opts.RemoteRunners) > 0 }

func (u *Usecase) RemoteRunnerBodyLimit(token string) int64 {
	digest := sha256.Sum256([]byte(token))
	authorized := 0
	for _, runner := range u.opts.RemoteRunners {
		expected, _ := hex.DecodeString(runner.TokenSHA256)
		authorized |= subtle.ConstantTimeCompare(digest[:], expected)
	}
	if authorized == 1 {
		return RemoteRequestLimit
	}
	return 32 << 10
}

func (u *Usecase) remoteRunnerDescriptions(ctx context.Context, run Run) (string, error) {
	var lines []string
	for _, runner := range u.runnerConnections(ctx, run) {
		lines = append(lines, strings.TrimSpace(runner.ID+" "+runner.State+" "+strings.Join(runner.Agents, ", ")))
	}
	if len(lines) == 0 {
		return "当前项目没有登记远端 Runner。", nil
	}
	return strings.Join(lines, "\n"), nil
}

type RunnerConnection struct {
	ID     string
	State  string
	Agents []string
}

func (u *Usecase) runnerConnections(ctx context.Context, run Run) []RunnerConnection {
	now := time.Now()
	var connections []RunnerConnection
	for _, runner := range u.opts.RemoteRunners {
		if runner.WorkspaceID != run.TenantWorkspaceID || !slices.Contains(runner.Projects, run.ProjectID) {
			continue
		}
		status := RunnerConnection{ID: runner.ID, State: "offline"}
		heartbeat, found, err := getDoc[remoteRunnerHeartbeat](ctx, u.store, kindRemoteRunner, runner.ID)
		if err != nil {
			status.State = "unavailable"
		} else if found && now.Before(heartbeat.Expires) && slices.Contains(heartbeat.Projects, run.ProjectID) {
			status.State = "online"
			status.Agents = heartbeat.Agents
		}
		connections = append(connections, status)
	}
	return connections
}

func (u *Usecase) remoteRunnerConfig(id string) (RemoteRunnerConfig, bool) {
	for _, runner := range u.opts.RemoteRunners {
		if runner.ID == id {
			return runner, true
		}
	}
	return RemoteRunnerConfig{}, false
}

func (config RemoteRunnerConfig) attemptToken(task Task) string {
	key, _ := hex.DecodeString(config.TokenSHA256)
	mac := hmac.New(sha256.New, key)
	for _, id := range []string{config.ID, config.WorkspaceID, task.RunID, task.ID, task.DispatchID, task.RunnerGeneration} {
		_, _ = io.WriteString(mac, id+"\x00")
	}
	return hex.EncodeToString(mac.Sum(nil))
}

func (u *Usecase) HandleRemoteRunner(ctx context.Context, token string, call RemoteRunnerCall) (RemoteRunnerReply, error) {
	runner, ok := u.remoteRunnerConfig(call.HostID)
	if !ok || !runnerIDPattern.MatchString(call.Generation) || len(call.Generation) < 24 || len(token) > 512 {
		return RemoteRunnerReply{}, apierror.Unauthorized(domain, "runner authentication failed")
	}
	authDigest := sha256.Sum256([]byte(token))
	expected, _ := hex.DecodeString(runner.TokenSHA256)
	hostAuth := subtle.ConstantTimeCompare(expected, authDigest[:]) == 1
	u.orchestrationMu.Lock()
	defer u.orchestrationMu.Unlock()
	now := time.Now().UTC()
	ctx = workspace.WithContext(ctx, runner.WorkspaceID)
	if call.Action == "poll" {
		if !hostAuth {
			return RemoteRunnerReply{}, apierror.Unauthorized(domain, "runner authentication failed")
		}
		return u.pollRemoteRunner(ctx, runner, call, now)
	}
	if !remoteDispatchPattern.MatchString(call.DispatchID) || !runnerIDPattern.MatchString(call.TaskID) {
		return RemoteRunnerReply{}, apierror.Unauthorized(domain, "runner attempt authentication failed")
	}
	historical, found, err := getDoc[Task](ctx, u.store, kindDispatch, call.DispatchID)
	if err != nil {
		return RemoteRunnerReply{}, err
	}
	if !found || historical.ID != call.TaskID || historical.RunnerID != runner.ID || historical.RunnerGeneration != call.Generation {
		return RemoteRunnerReply{}, apierror.Unauthorized(domain, "runner attempt authentication failed")
	}
	expectedAttempt := runner.attemptToken(historical)
	providedAttempt := token
	if call.Action == "report" && hostAuth {
		providedAttempt = call.AttemptToken
	}
	if subtle.ConstantTimeCompare([]byte(expectedAttempt), []byte(providedAttempt)) != 1 ||
		(call.Action == "report" && !hostAuth) {
		return RemoteRunnerReply{}, apierror.Unauthorized(domain, "runner attempt authentication failed")
	}
	task, err := u.runTask(ctx, historical.RunID, historical.ID)
	if err != nil {
		return RemoteRunnerReply{}, err
	}
	run, found, err := getDoc[Run](ctx, u.store, kindRun, task.RunID)
	if err != nil {
		return RemoteRunnerReply{}, err
	}
	if !found || run.TenantWorkspaceID != runner.WorkspaceID || task.DispatchID != call.DispatchID ||
		task.RunnerID != runner.ID || task.RunnerGeneration != call.Generation ||
		!slices.Contains(runner.Projects, run.ProjectID) || !slices.Contains(runner.Agents, task.WorkerAgent) {
		return RemoteRunnerReply{}, apierror.Conflict(domain, "runner attempt was replaced")
	}
	if call.Action == "report" && task.Outcome == call.Outcome && task.ResultSHA == call.ResultSHA &&
		(task.Status == TaskCompleted || (task.Status == TaskFailed && call.Outcome == "failed")) {
		return RemoteRunnerReply{Output: "result already received"}, nil
	}
	heartbeat, found, err := getDoc[remoteRunnerHeartbeat](ctx, u.store, kindRemoteRunner, runner.ID)
	if err != nil {
		return RemoteRunnerReply{}, err
	}
	if !found || heartbeat.Generation != call.Generation || heartbeat.Current != call.DispatchID || !now.Before(heartbeat.Expires) ||
		run.Status != RunRunning || (task.Status != TaskDispatched && task.Status != TaskBlocked) {
		return RemoteRunnerReply{}, apierror.Conflict(domain, "runner attempt has ended or lost its lease")
	}
	switch call.Action {
	case "ask", "check", "status":
		arg := func(name string) string { return call.Args[name] }
		if len(arg("question")) > 3000 || len(arg("options")) > 1500 {
			return RemoteRunnerReply{}, apierror.BadRequest(domain, "runner question exceeds limits")
		}
		output, err := u.workerCmd(ctx, run, TerminalInfo{TaskID: task.ID, DispatchID: task.DispatchID}, call.Action, arg)
		return RemoteRunnerReply{Output: output}, err
	case "report":
		return u.reportRemoteRunner(ctx, run, task, call)
	default:
		return RemoteRunnerReply{}, apierror.BadRequest(domain, "unknown runner action")
	}
}

func (u *Usecase) pollRemoteRunner(ctx context.Context, runner RemoteRunnerConfig, call RemoteRunnerCall, now time.Time) (RemoteRunnerReply, error) {
	prior, exists, err := getDoc[remoteRunnerHeartbeat](ctx, u.store, kindRemoteRunner, runner.ID)
	if err != nil {
		return RemoteRunnerReply{}, err
	}
	if exists && now.Before(prior.Expires) && prior.Generation != call.Generation {
		return RemoteRunnerReply{}, apierror.Conflict(domain, "runner identity is already attached")
	}
	if len(call.Projects) > 64 || len(call.Agents) > 16 {
		return RemoteRunnerReply{}, apierror.BadRequest(domain, "runner advertises too many capabilities")
	}
	state := remoteRunnerHeartbeat{Generation: call.Generation, Expires: now.Add(remoteRunnerLease)}
	for _, project := range runner.Projects {
		if slices.Contains(call.Projects, project) {
			state.Projects = append(state.Projects, project)
		}
	}
	for _, agent := range runner.Agents {
		if slices.Contains(call.Agents, agent) {
			state.Agents = append(state.Agents, agent)
		}
	}
	if err := u.expireRunnerTasks(ctx, runner.ID, prior, now); err != nil {
		return RemoteRunnerReply{}, err
	}
	tasks, err := listDocs[Task](ctx, u.store, kindTask)
	if err != nil {
		return RemoteRunnerReply{}, err
	}
	sortByCreated(tasks, func(t Task) string { return t.UpdatedAt })
	var selected *Task
	var selectedRun Run
	for _, task := range tasks {
		if task.RunnerID != runner.ID || task.RunnerGeneration != call.Generation ||
			(task.Status != TaskDispatched && task.Status != TaskBlocked) {
			continue
		}
		run, ok, err := getDoc[Run](ctx, u.store, kindRun, task.RunID)
		if err != nil {
			return RemoteRunnerReply{}, err
		}
		if !ok || run.Status != RunRunning || run.TenantWorkspaceID != runner.WorkspaceID {
			continue
		}
		if !slices.Contains(state.Projects, run.ProjectID) || !slices.Contains(state.Agents, task.WorkerAgent) {
			if err := u.interruptRemoteRunner(ctx, run, task, "runner withdrew the required capability"); err != nil {
				return RemoteRunnerReply{}, err
			}
			continue
		}
		// Keep returning the existing leased assignment until completion or expiry.
		if selected == nil || task.DispatchID == prior.Current {
			selected, selectedRun = &task, run
		}
	}
	if selected == nil {
		return RemoteRunnerReply{}, putDoc(ctx, u.store, kindRemoteRunner, runner.ID, state)
	}
	state.Current = selected.DispatchID
	var job *RemoteRunnerJob
	if call.DispatchID != selected.DispatchID {
		job = &RemoteRunnerJob{TaskID: selected.ID, DispatchID: selected.DispatchID, ProjectID: selectedRun.ProjectID, Agent: selected.WorkerAgent,
			Prompt: remoteWorkerPrompt(*selected), BaseSHA: selected.BaseSHA, AttemptToken: runner.attemptToken(*selected)}
		if selected.BaseSHA != selected.RunnerAnchorSHA {
			project, err := u.project(ctx, selectedRun.ProjectID)
			if err == nil {
				job.BaseBundle, err = u.remoteBaseBundle(ctx, project.Path, *selected)
			}
			if err != nil {
				if saveErr := u.interruptRemoteRunner(ctx, selectedRun, *selected, "could not package the approved base for the runner"); saveErr != nil {
					return RemoteRunnerReply{}, saveErr
				}
				state.Current = ""
				job = nil
			}
		}
	}
	state.Expires = time.Now().UTC().Add(remoteRunnerLease)
	if err := putDoc(ctx, u.store, kindRemoteRunner, runner.ID, state); err != nil {
		return RemoteRunnerReply{}, err
	}
	return RemoteRunnerReply{Job: job, ActiveDispatch: state.Current}, nil
}

func (u *Usecase) remoteRunnerAvailable(ctx context.Context, id, tenant, project, agent string) (remoteRunnerHeartbeat, error) {
	config, ok := u.remoteRunnerConfig(id)
	if !ok || config.WorkspaceID != tenant || !slices.Contains(config.Projects, project) || !slices.Contains(config.Agents, agent) {
		return remoteRunnerHeartbeat{}, apierror.FailedPrecondition(domain, "runner does not allow this tenant, project or agent")
	}
	state, found, err := getDoc[remoteRunnerHeartbeat](ctx, u.store, kindRemoteRunner, id)
	if err != nil {
		return state, err
	}
	if !found || !time.Now().Before(state.Expires) || !slices.Contains(state.Projects, project) || !slices.Contains(state.Agents, agent) {
		return state, apierror.FailedPrecondition(domain, "runner is offline or does not advertise the required capability")
	}
	return state, nil
}

func (u *Usecase) expireRunnerTasks(ctx context.Context, hostID string, state remoteRunnerHeartbeat, now time.Time) error {
	if state.Generation == "" || now.Before(state.Expires) {
		return nil
	}
	tasks, err := listDocs[Task](ctx, u.store, kindTask)
	if err != nil {
		return err
	}
	for _, task := range tasks {
		if task.RunnerID != hostID || task.RunnerGeneration != state.Generation ||
			(task.Status != TaskDispatched && task.Status != TaskBlocked) {
			continue
		}
		run, ok, err := getDoc[Run](ctx, u.store, kindRun, task.RunID)
		if err != nil {
			return err
		}
		if ok {
			if err := u.interruptRemoteRunner(ctx, run, task, "runner heartbeat expired; the previous checkout was retained"); err != nil {
				return err
			}
		}
	}
	return nil
}

func (u *Usecase) remoteRunnerWatchdog() {
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-u.ctx.Done():
			return
		case now := <-tick.C:
			u.orchestrationMu.Lock()
			ctx, cancel := context.WithTimeout(u.ctx, 5*time.Second)
			for _, runner := range u.opts.RemoteRunners {
				state, _, err := getDoc[remoteRunnerHeartbeat](ctx, u.store, kindRemoteRunner, runner.ID)
				if err == nil {
					err = u.expireRunnerTasks(ctx, runner.ID, state, now)
				}
				if err != nil {
					u.lg.Warn("Fleet runner expiry reconciliation failed")
				}
			}
			cancel()
			u.orchestrationMu.Unlock()
		}
	}
}

func (u *Usecase) interruptRemoteRunner(ctx context.Context, run Run, task Task, reason string) error {
	previous := task.Status
	task.Status, task.Outcome, task.Summary, task.UpdatedAt = TaskFailed, "interrupted", reason, nowString()
	if err := u.saveWorkerTransition(ctx, previous, task, workerResultMessage(task)); err != nil {
		return err
	}
	u.wakeCoordinator(run)
	return nil
}

func (u *Usecase) reportRemoteRunner(ctx context.Context, run Run, task Task, call RemoteRunnerCall) (RemoteRunnerReply, error) {
	if call.Outcome != "failed" && call.Outcome != "succeeded" {
		return RemoteRunnerReply{}, apierror.BadRequest(domain, "runner outcome is invalid")
	}
	previous := task.Status
	if call.Outcome == "succeeded" {
		if previous == TaskBlocked {
			return RemoteRunnerReply{}, apierror.FailedPrecondition(domain, "human approval is still pending")
		}
		if call.ResultSHA != task.BaseSHA {
			if !gitObjectPattern.MatchString(call.ResultSHA) || len(call.Bundle) == 0 || len(call.Bundle) > RemoteBundleLimit {
				return RemoteRunnerReply{}, apierror.BadRequest(domain, "valid result commit and bounded Git bundle are required")
			}
			project, err := u.project(ctx, run.ProjectID)
			if err != nil {
				return RemoteRunnerReply{}, err
			}
			if err := u.acceptRemoteBundle(ctx, project.Path, task, call.ResultSHA, call.Bundle); err != nil {
				return RemoteRunnerReply{}, err
			}
		} else if len(call.Bundle) > 0 {
			return RemoteRunnerReply{}, apierror.BadRequest(domain, "unchanged runner result must not include a bundle")
		}
		task.Status, task.ResultSHA = TaskCompleted, call.ResultSHA
	} else {
		if call.ResultSHA != "" || len(call.Bundle) > 0 {
			return RemoteRunnerReply{}, apierror.BadRequest(domain, "failed runner result must not publish a commit")
		}
		task.Status = TaskFailed
	}
	task.Outcome, task.UpdatedAt = call.Outcome, nowString()
	task.Summary = preview.RedactAndTruncate(strings.ReplaceAll(call.Summary, call.AttemptToken, "[redacted]"), 2000)
	task.RunnerLog = preview.RedactAndTruncate(strings.ReplaceAll(call.Log, call.AttemptToken, "[redacted]"), 16000)
	if err := u.saveWorkerTransition(ctx, previous, task, workerResultMessage(task)); err != nil {
		return RemoteRunnerReply{}, err
	}
	u.promoteReady(ctx, run.ID)
	u.wakeCoordinator(run)
	return RemoteRunnerReply{Output: "result received"}, nil
}

func remoteWorkerBranch(dispatchID string) string { return "aranea/worker-" + dispatchID }

func remoteWorkerPrompt(task Task) string {
	return fmt.Sprintf("编码任务 %s「%s」\n\n%s\n\n当前目录是独立的 Git Worktree。仅修改该任务相关文件。"+
		"完成验证后提交需要交付的改动，保留当前分支。需要负责人决定时用 fleetctl ask --human，并通过 fleetctl check 查看答复。"+
		"由远端 Runner 收集提交和命令退出结果，请勿自行推送。", task.ID, task.Title, task.Spec)
}

func (u *Usecase) remoteBaseBundle(ctx context.Context, repo string, t Task) ([]byte, error) {
	if !remoteDispatchPattern.MatchString(t.DispatchID) || !gitObjectPattern.MatchString(t.BaseSHA) || !gitObjectPattern.MatchString(t.RunnerAnchorSHA) {
		return nil, errors.New("invalid runner base binding")
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	root, err := u.remoteTransferDir()
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(root)
	dest := root + string(os.PathSeparator) + "base.bundle"
	ref := "refs/aranea/runner/" + t.DispatchID + "/base"
	if _, err := runGit(ctx, repo, "update-ref", ref, t.BaseSHA); err != nil {
		return nil, err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		_, _ = runGit(cleanup, repo, "update-ref", "-d", ref, t.BaseSHA)
	}()
	if _, err := runGit(ctx, repo, "bundle", "create", dest, ref, "^"+t.RunnerAnchorSHA); err != nil {
		return nil, err
	}
	return readBoundedBundle(dest)
}

func (u *Usecase) remoteTransferDir() (string, error) {
	if err := os.MkdirAll(u.opts.WorktreeRoot, 0700); err != nil {
		return "", err
	}
	return os.MkdirTemp(u.opts.WorktreeRoot, "runner-transfer-")
}

func readBoundedBundle(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out, err := io.ReadAll(io.LimitReader(f, RemoteBundleLimit+1))
	if err != nil {
		return nil, err
	}
	if len(out) > RemoteBundleLimit {
		return nil, errors.New("Git bundle exceeds the runner transfer limit")
	}
	return out, nil
}

func (u *Usecase) acceptRemoteBundle(ctx context.Context, repo string, task Task, sha string, data []byte) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	root, err := u.remoteTransferDir()
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)
	path := root + string(os.PathSeparator) + "result.bundle"
	if err := os.WriteFile(path, data, 0600); err != nil {
		return err
	}
	ref := "refs/heads/" + remoteWorkerBranch(task.DispatchID)
	listed, err := runGit(ctx, repo, "bundle", "list-heads", path)
	if err != nil || strings.TrimSpace(listed) != sha+" "+ref {
		return apierror.FailedPrecondition(domain, "runner bundle does not match its advertised commit and branch")
	}
	if _, err := runGit(ctx, repo, "-c", "transfer.fsckObjects=true", "bundle", "unbundle", path); err != nil {
		return apierror.FailedPrecondition(domain, "runner bundle could not be verified")
	}
	if _, err := runGit(ctx, repo, "merge-base", "--is-ancestor", task.BaseSHA, sha); err != nil {
		return apierror.Conflict(domain, "runner commit does not descend from the dispatched base")
	}
	prior, err := runGit(ctx, repo, "rev-parse", "--verify", ref)
	if err == nil {
		if strings.TrimSpace(prior) == sha {
			return nil
		}
		return apierror.Conflict(domain, "runner branch already refers to another commit")
	}
	if _, err := runGit(ctx, repo, "update-ref", ref, sha, strings.Repeat("0", len(sha))); err != nil {
		return fmt.Errorf("publish verified runner branch: %w", err)
	}
	return nil
}
