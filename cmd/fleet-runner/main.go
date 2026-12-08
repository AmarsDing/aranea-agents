// fleet-runner connects a deployment-owned host to Fleet's remote worker queue.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"aranea-agents/internal/agentbridge/acp"
	"aranea-agents/internal/biz/fleet"
)

var dispatchPattern = regexp.MustCompile(`^disp_[a-f0-9]{8,32}$`)
var objectPattern = regexp.MustCompile(`^(?:[a-f0-9]{40}|[a-f0-9]{64})$`)

type preset struct {
	Command     string   `json:"command"`
	Args        []string `json:"args"`
	Environment []string `json:"environment,omitempty"`
}

type config struct {
	Server       string            `json:"server"`
	HostID       string            `json:"host_id"`
	WorktreeRoot string            `json:"worktree_root"`
	Projects     map[string]string `json:"projects"`
	Agents       map[string]preset `json:"agents"`
}

type runner struct {
	config
	credential string
	generation string
	http       *http.Client
}

type attempt struct {
	job     fleet.RemoteRunnerJob
	stop    context.CancelFunc
	result  <-chan fleet.RemoteRunnerCall
	pending *fleet.RemoteRunnerCall
	lease   *time.Timer
}

func main() {
	configPath := flag.String("config", "", "runner configuration JSON file")
	flag.Parse()
	if *configPath == "" {
		log.Fatal("a runner configuration is required")
	}
	r, err := loadRunner(*configPath)
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	r.loop(ctx)
}

func loadRunner(path string) (*runner, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	input := json.NewDecoder(io.LimitReader(file, 256<<10))
	input.DisallowUnknownFields()
	var cfg config
	if input.Decode(&cfg) != nil || input.Decode(new(any)) != io.EOF {
		return nil, errors.New("invalid runner configuration")
	}
	endpoint, err := url.Parse(cfg.Server)
	if err != nil || endpoint.Host == "" || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" {
		return nil, errors.New("invalid Fleet server URL")
	}
	ip := net.ParseIP(endpoint.Hostname())
	if endpoint.Scheme != "https" && (endpoint.Scheme != "http" || ip == nil || !ip.IsLoopback()) {
		return nil, errors.New("Fleet connection requires HTTPS or a local loopback tunnel")
	}
	cfg.Server = strings.TrimRight(cfg.Server, "/") + "/v1/fleet/runner"
	if cfg.HostID == "" || !filepath.IsAbs(cfg.WorktreeRoot) || len(cfg.Projects) == 0 || len(cfg.Agents) == 0 {
		return nil, errors.New("host id, absolute worktree root, projects and agents are required")
	}
	for _, repo := range cfg.Projects {
		if !filepath.IsAbs(repo) {
			return nil, errors.New("runner project paths must be absolute")
		}
	}
	for _, adapter := range cfg.Agents {
		if strings.TrimSpace(adapter.Command) == "" {
			return nil, errors.New("each runner agent requires a command")
		}
	}
	token := strings.TrimSpace(os.Getenv("ARANEA_FLEET_RUNNER_HOST_TOKEN"))
	if len(token) < 32 || len(token) > 512 {
		return nil, errors.New("a scoped Fleet runner host credential is required")
	}
	var id [24]byte
	if _, err := rand.Read(id[:]); err != nil {
		return nil, err
	}
	return &runner{config: cfg, credential: token, generation: hex.EncodeToString(id[:]), http: &http.Client{
		Timeout: 32 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func (r *runner) loop(ctx context.Context) {
	var active *attempt
	discard := func() {
		if active != nil {
			active.lease.Stop()
			active.stop()
			active = nil
		}
	}
	defer discard()
	var projectIDs, agentIDs []string
	for key := range r.Projects {
		projectIDs = append(projectIDs, key)
	}
	for key := range r.Agents {
		agentIDs = append(agentIDs, key)
	}
	slices.Sort(projectIDs)
	slices.Sort(agentIDs)
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	var lastPoll time.Time
	connected := false
	for ctx.Err() == nil {
		poll := fleet.RemoteRunnerCall{Action: "poll", Projects: projectIDs, Agents: agentIDs}
		if active != nil {
			poll.DispatchID = active.job.DispatchID
		}
		reply, status, err := r.call(ctx, poll)
		if err == nil {
			if !connected {
				log.Print("connected to Fleet")
				connected = true
			}
			lastPoll = time.Now()
			if active != nil && (reply.ActiveDispatch == "" || active.job.DispatchID != reply.ActiveDispatch) {
				log.Printf("assignment %s was closed by Fleet", active.job.DispatchID)
				discard()
			}
			if active == nil && reply.Job != nil && reply.Job.DispatchID == reply.ActiveDispatch {
				active = r.start(ctx, *reply.Job)
			}
			if active != nil {
				active.lease.Reset(40 * time.Second)
				if active.pending == nil {
					select {
					case result := <-active.result:
						active.pending = &result
					default:
					}
				}
				if active.pending != nil {
					if _, _, err := r.call(ctx, *active.pending); err == nil {
						log.Printf("reported assignment %s", active.job.DispatchID)
						discard()
					}
				}
			}
		} else {
			if connected {
				log.Print("Fleet heartbeat failed")
				connected = false
			}
			if status == http.StatusUnauthorized || (active != nil && time.Since(lastPoll) >= 35*time.Second) {
				discard()
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (r *runner) call(ctx context.Context, call fleet.RemoteRunnerCall) (fleet.RemoteRunnerReply, int, error) {
	call.HostID, call.Generation = r.HostID, r.generation
	raw, err := json.Marshal(call)
	if err != nil {
		return fleet.RemoteRunnerReply{}, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.Server, bytes.NewReader(raw))
	if err != nil {
		return fleet.RemoteRunnerReply{}, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+r.credential)
	req.Header.Set("Content-Type", "application/json")
	res, err := r.http.Do(req)
	if err != nil {
		return fleet.RemoteRunnerReply{}, 0, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fleet.RemoteRunnerReply{}, res.StatusCode, fmt.Errorf("Fleet returned HTTP %d", res.StatusCode)
	}
	var reply fleet.RemoteRunnerReply
	err = json.NewDecoder(io.LimitReader(res.Body, fleet.RemoteRequestLimit)).Decode(&reply)
	return reply, res.StatusCode, err
}

func (r *runner) start(ctx context.Context, job fleet.RemoteRunnerJob) *attempt {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	result := make(chan fleet.RemoteRunnerCall, 1)
	go func() {
		defer cancel()
		response := fleet.RemoteRunnerCall{Action: "report", TaskID: job.TaskID, DispatchID: job.DispatchID, AttemptToken: job.AttemptToken}
		sha, bundle, output, err := r.execute(ctx, job)
		response.Log = output
		if err != nil {
			response.Outcome, response.Summary = "failed", err.Error()
		} else {
			response.Outcome, response.Summary = "succeeded", "runner verified its worktree and collected the result"
			response.ResultSHA, response.Bundle = sha, bundle
		}
		result <- response
	}()
	log.Printf("started assignment %s", job.DispatchID)
	return &attempt{job: job, stop: cancel, result: result, lease: time.AfterFunc(40*time.Second, cancel)}
}

func (r *runner) execute(ctx context.Context, job fleet.RemoteRunnerJob) (string, []byte, string, error) {
	repo, projectOK := r.Projects[job.ProjectID]
	adapter, agentOK := r.Agents[job.Agent]
	if !projectOK || !agentOK || !dispatchPattern.MatchString(job.DispatchID) || !objectPattern.MatchString(job.BaseSHA) ||
		len(job.BaseBundle) > fleet.RemoteBundleLimit {
		return "", nil, "", errors.New("assignment does not match the configured project, agent or base")
	}
	root, repo, err := checkoutRoots(r.WorktreeRoot, repo)
	if err != nil {
		return "", nil, "", err
	}
	if _, err := git(ctx, repo, "cat-file", "-e", job.BaseSHA+"^{commit}"); err != nil && len(job.BaseBundle) > 0 {
		if err := importBase(ctx, root, repo, job); err != nil {
			return "", nil, "", err
		}
	}
	if _, err := git(ctx, repo, "cat-file", "-e", job.BaseSHA+"^{commit}"); err != nil {
		return "", nil, "", errors.New("runner mirror is missing the assigned base commit")
	}
	checkout := filepath.Join(root, job.DispatchID)
	branch := "aranea/worker-" + job.DispatchID
	if _, err := git(ctx, repo, "worktree", "add", "-b", branch, "--", checkout, job.BaseSHA); err != nil {
		return "", nil, "", errors.New("runner could not create the isolated worktree")
	}
	cmd := exec.CommandContext(ctx, adapter.Command, adapter.Args...)
	acp.ConfigureProcessTree(cmd)
	cmd.Dir = checkout
	cmd.Env = append(childEnvironment(adapter.Environment), "ARANEA_FLEET_URL="+r.Server, "ARANEA_FLEET_TOKEN="+job.AttemptToken,
		"ARANEA_FLEET_REMOTE_HOST="+r.HostID, "ARANEA_FLEET_REMOTE_GENERATION="+r.generation,
		"ARANEA_FLEET_REMOTE_TASK="+job.TaskID, "ARANEA_FLEET_REMOTE_DISPATCH="+job.DispatchID)
	cmd.Stdin = strings.NewReader(job.Prompt + "\n")
	var output boundedLog
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := cmd.Run(); err != nil {
		return "", nil, output.String(), errors.New("runner agent command failed")
	}
	current, err := git(ctx, checkout, "symbolic-ref", "--short", "HEAD")
	if err != nil || current != branch {
		return "", nil, output.String(), errors.New("runner agent changed the assigned Git branch")
	}
	status, err := git(ctx, checkout, "status", "--porcelain=v1", "--untracked-files=all", "--ignore-submodules=none")
	if err != nil || status != "" {
		return "", nil, output.String(), errors.New("runner worktree contains uncommitted changes")
	}
	sha, err := git(ctx, checkout, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil || !objectPattern.MatchString(sha) {
		return "", nil, output.String(), errors.New("runner could not read its result commit")
	}
	if sha == job.BaseSHA {
		return sha, nil, output.String(), nil
	}
	if _, err := git(ctx, checkout, "merge-base", "--is-ancestor", job.BaseSHA, sha); err != nil {
		return "", nil, output.String(), errors.New("runner result diverged from the assigned base")
	}
	bundle, err := exportResult(ctx, root, checkout, branch, job.BaseSHA)
	return sha, bundle, output.String(), err
}

func checkoutRoots(root, repo string) (string, string, error) {
	repo, err := filepath.EvalSymlinks(repo)
	if err != nil {
		return "", "", errors.New("runner project directory is unavailable")
	}
	if rel, err := filepath.Rel(repo, root); err == nil && filepath.IsLocal(rel) {
		return "", "", errors.New("runner worktree root must be outside the project")
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return "", "", err
	}
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", "", err
	}
	if rel, err := filepath.Rel(resolved, root); err != nil || rel != "." {
		return "", "", errors.New("runner worktree root is redirected")
	}
	return resolved, repo, nil
}

func importBase(ctx context.Context, root, repo string, job fleet.RemoteRunnerJob) error {
	area, err := os.MkdirTemp(root, "base-transfer-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(area)
	bundle := filepath.Join(area, "base.bundle")
	if err := os.WriteFile(bundle, job.BaseBundle, 0600); err != nil {
		return err
	}
	heads, err := git(ctx, repo, "bundle", "list-heads", bundle)
	if err != nil || heads != job.BaseSHA+" refs/aranea/runner/"+job.DispatchID+"/base" {
		return errors.New("runner base bundle does not match the assigned commit")
	}
	if _, err := git(ctx, repo, "bundle", "unbundle", bundle); err != nil {
		return errors.New("runner base bundle could not be imported")
	}
	return nil
}

func exportResult(ctx context.Context, root, checkout, branch, base string) ([]byte, error) {
	area, err := os.MkdirTemp(root, "result-transfer-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(area)
	bundle := filepath.Join(area, "result.bundle")
	if _, err := git(ctx, checkout, "bundle", "create", bundle, "refs/heads/"+branch, "^"+base); err != nil {
		return nil, errors.New("runner result could not be bundled")
	}
	f, err := os.Open(bundle)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	result, err := io.ReadAll(io.LimitReader(f, fleet.RemoteBundleLimit+1))
	if err != nil {
		return nil, err
	}
	if len(result) > fleet.RemoteBundleLimit {
		return nil, errors.New("runner result bundle exceeds the transfer limit")
	}
	return result, nil
}

func git(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-c", "core.hooksPath=" + os.DevNull, "-c", "core.fsmonitor=false", "-c", "transfer.fsckObjects=true"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(childEnvironment(nil), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

func childEnvironment(extra []string) []string {
	allowed := map[string]bool{
		"PATH": true, "HOME": true, "USERPROFILE": true, "HOMEDRIVE": true, "HOMEPATH": true, "SYSTEMROOT": true,
		"WINDIR": true, "COMSPEC": true, "PATHEXT": true, "APPDATA": true, "LOCALAPPDATA": true, "PROGRAMDATA": true,
		"TEMP": true, "TMP": true, "TMPDIR": true, "LANG": true, "LC_ALL": true, "TZ": true,
		"SSL_CERT_FILE": true, "SSL_CERT_DIR": true, "HTTPS_PROXY": true, "HTTP_PROXY": true, "NO_PROXY": true,
		"XDG_CONFIG_HOME": true, "XDG_DATA_HOME": true, "XDG_CACHE_HOME": true,
	}
	for _, key := range extra {
		upper := strings.ToUpper(key)
		if strings.HasPrefix(upper, "ARANEA_") || strings.HasPrefix(upper, "KRATOS_") ||
			strings.HasPrefix(upper, "TEAMWORK_") || strings.HasPrefix(upper, "CODEX_APP_") ||
			strings.HasPrefix(upper, "CODEX_WINDOWS_") || strings.HasPrefix(upper, "GIT_") || upper == "PGPASSWORD" {
			continue
		}
		allowed[upper] = true
	}
	var env []string
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if allowed[strings.ToUpper(key)] {
			env = append(env, entry)
		}
	}
	return env
}

type boundedLog struct {
	sync.Mutex
	tail []byte
}

func (b *boundedLog) Write(data []byte) (int, error) {
	b.Lock()
	defer b.Unlock()
	const limit = 16000
	if len(data) >= limit {
		b.tail = append(b.tail[:0], data[len(data)-limit:]...)
	} else {
		if excess := len(b.tail) + len(data) - limit; excess > 0 {
			copy(b.tail, b.tail[excess:])
			b.tail = b.tail[:len(b.tail)-excess]
		}
		b.tail = append(b.tail, data...)
	}
	return len(data), nil
}

func (b *boundedLog) String() string {
	b.Lock()
	defer b.Unlock()
	return strings.ToValidUTF8(string(b.tail), "")
}
