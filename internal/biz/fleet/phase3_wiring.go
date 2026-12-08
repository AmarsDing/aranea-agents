package fleet

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"aranea-agents/pkg/loggateway"
)

const (
	kindRecipeTrust = "recipe_trust"
	kindHibernated  = "hibernated"
)

// RecipeTrustRecord persists the human-approved SHA-256 digest of a repo's aranea.yaml/orca.yaml.
type RecipeTrustRecord struct {
	ProjectID      string `json:"project_id"`
	ApprovedSHA256 string `json:"approved_sha256"`
	ApprovedAt     string `json:"approved_at"`
}

// RecipeSetupReport summarizes repo recipe loading and trust evaluation during worktree setup.
type RecipeSetupReport struct {
	Recipe         *RepoRecipe `json:"recipe,omitempty"`
	Trusted        bool        `json:"trusted"`
	SetupExecuted  bool        `json:"setup_executed"`
	BlockedReason  string      `json:"blocked_reason,omitempty"`
	SharedDirsUsed []string    `json:"shared_dirs_used,omitempty"`
}

// ApproveRepoRecipe persists human trust approval for a repository's recipe SHA-256.
func (u *Usecase) ApproveRepoRecipe(ctx context.Context, projectID, sha256 string) error {
	pid := strings.TrimSpace(projectID)
	hash := strings.TrimSpace(sha256)
	if pid == "" || hash == "" {
		return fmt.Errorf("project_id and sha256 are required")
	}
	return putDoc(ctx, u.store, kindRecipeTrust, pid, RecipeTrustRecord{
		ProjectID:      pid,
		ApprovedSHA256: hash,
		ApprovedAt:     nowString(),
	})
}

// GetApprovedRecipeSHA256 returns the stored trusted recipe digest for projectID ("" if none).
func (u *Usecase) GetApprovedRecipeSHA256(ctx context.Context, projectID string) string {
	if u == nil || u.store == nil || strings.TrimSpace(projectID) == "" {
		return ""
	}
	rec, ok, err := getDoc[RecipeTrustRecord](ctx, u.store, kindRecipeTrust, strings.TrimSpace(projectID))
	if err != nil || !ok {
		return ""
	}
	return strings.TrimSpace(rec.ApprovedSHA256)
}

// PrepareWorkspaceRecipe loads aranea.yaml/orca.yaml from primaryRepo, verifies its SHA-256
// trust digest, and optionally executes its trusted setup script inside worktreeDir.
// When no recipe file exists, it safely succeeds with Trusted=true and SetupExecuted=false.
func (u *Usecase) PrepareWorkspaceRecipe(
	ctx context.Context,
	projectID, primaryRepo, worktreeDir string,
	runSetup func(ctx context.Context, dir, script string) error,
) (RecipeSetupReport, error) {
	recipe, err := LoadRepoRecipe(primaryRepo)
	if err != nil {
		return RecipeSetupReport{Trusted: false, BlockedReason: "invalid_recipe"}, err
	}
	if recipe == nil {
		return RecipeSetupReport{Trusted: true}, nil
	}
	approvedSHA := u.GetApprovedRecipeSHA256(ctx, projectID)
	if !VerifyRecipeTrust(recipe, approvedSHA) {
		return RecipeSetupReport{
			Recipe:        recipe,
			Trusted:       false,
			BlockedReason: "unapproved_recipe_sha256",
		}, nil
	}
	rep := RecipeSetupReport{
		Recipe:  recipe,
		Trusted: true,
	}
	if len(recipe.Worktree.SharedDirectories) > 0 {
		budget := EvaluateWorktreeCopyBudget(primaryRepo, recipe.Worktree.SharedDirectories)
		rep.SharedDirsUsed = budget.AllowedPaths
	}
	if strings.TrimSpace(recipe.Scripts.Setup) != "" && strings.TrimSpace(worktreeDir) != "" {
		if runSetup == nil {
			runSetup = runRecipeShellScript
		}
		if err := runSetup(ctx, worktreeDir, recipe.Scripts.Setup); err != nil {
			return rep, fmt.Errorf("recipe setup script failed: %w", err)
		}
		rep.SetupExecuted = true
	}
	return rep, nil
}

func (u *Usecase) applyWorkspaceRecipeSetup(ctx context.Context, p Project, w Workspace) {
	rep, err := u.PrepareWorkspaceRecipe(ctx, p.ID, p.Path, w.Path, nil)
	if err != nil {
		u.lg.Warn("fleet workspace recipe setup failed",
			loggateway.Str("workspace_id", w.ID),
			loggateway.Err(err))
		return
	}
	if rep.Recipe != nil && !rep.Trusted {
		u.lg.Warn("fleet workspace recipe skipped: unapproved sha256",
			loggateway.Str("workspace_id", w.ID),
			loggateway.Str("source_file", rep.Recipe.SourceFile),
			loggateway.Str("sha256", rep.Recipe.ContentSHA256))
	}
}

func runRecipeShellScript(ctx context.Context, dir, script string) error {
	runCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(runCtx, "powershell", "-NoProfile", "-Command", script)
	} else {
		cmd = exec.CommandContext(runCtx, "sh", "-c", script)
	}
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// SetProviderSessionID records the external CLI's native resume session ID on a live Session.
func (s *Session) SetProviderSessionID(providerSessionID string) {
	s.mu.Lock()
	s.providerSessionID = strings.TrimSpace(providerSessionID)
	s.mu.Unlock()
}

// SetMobileAttached marks whether a mobile client is currently attached to the session.
func (s *Session) SetMobileAttached(attached bool) {
	s.mu.Lock()
	s.mobileAttached = attached
	s.mu.Unlock()
}

type sessionHibernationSnapshot struct {
	status            string
	doneSince         time.Time
	hasVisibleClients bool
	hasInputSinceDone bool
	mobileAttached    bool
	providerSessionID string
}

func (s *Session) hibernationSnapshot() sessionHibernationSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hibernationSnapshotLocked()
}

func (s *Session) hibernationSnapshotLocked() sessionHibernationSnapshot {
	return sessionHibernationSnapshot{
		status:            s.status,
		doneSince:         s.statusChangedAt,
		hasVisibleClients: len(s.subs) > 0,
		hasInputSinceDone: !s.lastInput.IsZero() && s.lastInput.After(s.statusChangedAt),
		mobileAttached:    s.mobileAttached,
		providerSessionID: s.providerSessionID,
	}
}

// tryBeginHibernate re-verifies idle + zero-subscriber eligibility atomically under s.mu
// and marks the session hibernating so concurrent Subscribe/Write calls are rejected
// before persistence and PTY teardown.
func (s *Session) tryBeginHibernate(now time.Time, hasUnsettled, hasLiveSub bool) (sessionHibernationSnapshot, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.exited || s.hibernating {
		return sessionHibernationSnapshot{}, false
	}
	snap := s.hibernationSnapshotLocked()
	dec := EvaluateHibernation(HibernationInput{
		Agent:             s.spec.Agent,
		Status:            snap.status,
		HasVisibleClients: snap.hasVisibleClients,
		HasInputSinceDone: snap.hasInputSinceDone,
		DoneSince:         snap.doneSince,
		IdleWindow:        DefaultHibernationIdleWindow,
		MobileAttached:    snap.mobileAttached,
		HasUnsettledOrch:  hasUnsettled,
		HasLiveSubagents:  hasLiveSub,
		ProviderSessionID: snap.providerSessionID,
		Now:               now,
	})
	if !dec.Eligible {
		return sessionHibernationSnapshot{}, false
	}
	if _, err := BuildResumeArgs(s.spec.Agent, snap.providerSessionID); err != nil {
		return sessionHibernationSnapshot{}, false
	}
	s.hibernating = true
	return snap, true
}

func (s *Session) abortHibernate() {
	s.mu.Lock()
	s.hibernating = false
	s.mu.Unlock()
}

// SweepIdleTerminals evaluates all active terminals against EvaluateHibernation's 8 safety
// invariants, persists resume metadata (HibernatedRecord) for eligible idle sessions, and
// stops their idle PTY processes cleanly.
func (u *Usecase) SweepIdleTerminals(ctx context.Context) ([]HibernatedRecord, error) {
	return u.SweepIdleTerminalsAt(ctx, time.Now())
}

// SweepIdleTerminalsAt runs SweepIdleTerminals with an explicit clock (for deterministic testing).
func (u *Usecase) SweepIdleTerminalsAt(ctx context.Context, now time.Time) ([]HibernatedRecord, error) {
	if u == nil {
		return nil, nil
	}
	if now.IsZero() {
		now = time.Now()
	}

	u.mu.Lock()
	sessions := make([]*Session, 0, len(u.sessions))
	for _, s := range u.sessions {
		sessions = append(sessions, s)
	}
	u.mu.Unlock()

	activeWorkersByRun := map[string]int{}
	for _, s := range sessions {
		if s.spec.RunID != "" && s.spec.Role == "worker" {
			st := s.Info().Status
			if st != StatusExited && st != StatusFailed {
				activeWorkersByRun[s.spec.RunID]++
			}
		}
	}

	var hibernated []HibernatedRecord
	for _, s := range sessions {
		snap := s.hibernationSnapshot()
		hasUnsettled := u.hasUnsettledOrchestrationTask(ctx, s.spec.RunID, s.spec.TaskID)
		hasLiveSub := s.spec.RunID != "" && s.spec.Role == "coordinator" && activeWorkersByRun[s.spec.RunID] > 0

		dec := EvaluateHibernation(HibernationInput{
			Agent:             s.spec.Agent,
			Status:            snap.status,
			HasVisibleClients: snap.hasVisibleClients,
			HasInputSinceDone: snap.hasInputSinceDone,
			DoneSince:         snap.doneSince,
			IdleWindow:        DefaultHibernationIdleWindow,
			MobileAttached:    snap.mobileAttached,
			HasUnsettledOrch:  hasUnsettled,
			HasLiveSubagents:  hasLiveSub,
			ProviderSessionID: snap.providerSessionID,
			Now:               now,
		})
		if !dec.Eligible {
			continue
		}
		if _, err := BuildResumeArgs(s.spec.Agent, snap.providerSessionID); err != nil {
			continue
		}

		// Atomically re-verify eligibility under s.mu and mark hibernating to reject
		// concurrent Subscribe/Write calls before persisting and killing the PTY.
		finalSnap, ok := s.tryBeginHibernate(now, hasUnsettled, hasLiveSub)
		if !ok {
			continue
		}

		rec := HibernatedRecord{
			SessionID:         s.id,
			WorkspaceID:       s.spec.WorkspaceID,
			Agent:             s.spec.Agent,
			ProviderSessionID: finalSnap.providerSessionID,
			Mode:              s.spec.Mode,
			TeardownState:     TeardownEnded,
			HibernatedAt:      now.UTC().Format(time.RFC3339),
		}
		if u.store != nil {
			if err := putDoc(ctx, u.store, kindHibernated, rec.SessionID, rec); err != nil {
				s.abortHibernate()
				u.lg.Warn("fleet persist hibernated record failed",
					loggateway.Str("session_id", s.id),
					loggateway.Err(err))
				continue
			}
		}

		u.mu.Lock()
		delete(u.sessions, s.id)
		delete(u.byToken, s.token)
		delete(u.wake, s.id)
		for i, oid := range u.order {
			if oid == s.id {
				u.order = append(u.order[:i], u.order[i+1:]...)
				break
			}
		}
		u.mu.Unlock()
		s.Kill()
		hibernated = append(hibernated, rec)
	}
	return hibernated, nil
}

func (u *Usecase) hasUnsettledOrchestrationTask(ctx context.Context, runID, taskID string) bool {
	if u.store == nil || strings.TrimSpace(runID) == "" || strings.TrimSpace(taskID) == "" {
		return false
	}
	task, ok, err := getDoc[Task](ctx, u.store, kindTask, strings.TrimSpace(taskID))
	if err != nil || !ok {
		return false
	}
	return task.RunID == runID && (task.Status == TaskPending || task.Status == TaskDispatched)
}

// GetHibernatedRecord fetches persisted resume metadata for a hibernated terminal.
func (u *Usecase) GetHibernatedRecord(ctx context.Context, sessionID string) (HibernatedRecord, bool, error) {
	if u == nil || u.store == nil {
		return HibernatedRecord{}, false, nil
	}
	return getDoc[HibernatedRecord](ctx, u.store, kindHibernated, strings.TrimSpace(sessionID))
}

// ResumeArgsForHibernated resolves CLI resume arguments for a hibernated session via BuildResumeArgs.
func (u *Usecase) ResumeArgsForHibernated(ctx context.Context, sessionID string) ([]string, HibernatedRecord, error) {
	rec, ok, err := u.GetHibernatedRecord(ctx, sessionID)
	if err != nil {
		return nil, HibernatedRecord{}, err
	}
	if !ok {
		return nil, HibernatedRecord{}, fmt.Errorf("hibernated session %q not found", sessionID)
	}
	args, err := BuildResumeArgs(rec.Agent, rec.ProviderSessionID)
	if err != nil {
		return nil, rec, err
	}
	return args, rec, nil
}

// RecommendAgentForDispatch ranks candidate coding agents by deterministic quota pacing
// (RankAgentsByQuota: underused -> on_track -> unknown -> fast -> exhausted) so Fleet
// dispatch automatically chooses the best-paced agent without spending LLM tokens.
func (u *Usecase) RecommendAgentForDispatch(ctx context.Context, candidates []string) (AgentQuotaSnapshot, []AgentQuotaSnapshot) {
	return u.RecommendAgentForDispatchAt(ctx, candidates, time.Now())
}

// RecommendAgentForDispatchAt ranks candidates with an explicit clock for deterministic testing.
func (u *Usecase) RecommendAgentForDispatchAt(_ context.Context, candidates []string, now time.Time) (AgentQuotaSnapshot, []AgentQuotaSnapshot) {
	if now.IsZero() {
		now = time.Now()
	}
	var usages []AgentUsage
	if u != nil {
		u.usageMu.Lock()
		if u.usageCache != nil {
			usages = append([]AgentUsage(nil), u.usageCache...)
		}
		u.usageMu.Unlock()
		if len(usages) == 0 {
			usages = u.Usage()
		}
	}

	byAgent := make(map[string]AgentUsage, len(usages))
	for _, au := range usages {
		byAgent[strings.ToLower(strings.TrimSpace(au.Agent))] = au
	}

	targets := make([]string, 0, len(candidates))
	seen := make(map[string]bool)
	for _, raw := range candidates {
		id := strings.ToLower(strings.TrimSpace(raw))
		if id != "" && !seen[id] {
			seen[id] = true
			targets = append(targets, id)
		}
	}
	if len(targets) == 0 {
		for id := range byAgent {
			targets = append(targets, id)
		}
	}
	if len(targets) == 0 {
		return AgentQuotaSnapshot{}, nil
	}

	snapshots := make([]AgentQuotaSnapshot, 0, len(targets))
	for _, id := range targets {
		snap := AgentQuotaSnapshot{AgentID: id}
		if au, ok := byAgent[id]; ok {
			snap.Window = tightestQuotaWindow(au, now)
		}
		snapshots = append(snapshots, snap)
	}

	ranked := RankAgentsByQuota(snapshots, now)
	return ranked[0], ranked
}

func tightestQuotaWindow(au AgentUsage, now time.Time) QuotaWindow {
	var best QuotaWindow
	bestPct := -1.0
	for _, w := range au.Windows {
		if w.Percent < 0 {
			continue
		}
		qw := QuotaWindow{
			Label:        w.Label,
			UsedPercent:  w.Percent,
			WindowLength: parseWindowDuration(w.Label),
		}
		if t, err := time.Parse(time.RFC3339, strings.TrimSpace(w.ResetsAt)); err == nil {
			qw.ResetsAt = t
		}
		if t, err := time.Parse(time.RFC3339, strings.TrimSpace(au.UpdatedAt)); err == nil {
			qw.DataUpdatedAt = t
		}
		if qw.WindowLength <= 0 && !qw.ResetsAt.IsZero() && qw.ResetsAt.After(now) {
			qw.WindowLength = 5 * time.Hour
		}
		if w.Percent > bestPct {
			bestPct = w.Percent
			best = qw
		}
	}
	return best
}

func parseWindowDuration(label string) time.Duration {
	s := strings.ToLower(strings.TrimSpace(label))
	switch {
	case strings.HasSuffix(s, "d"):
		var days int
		if _, err := fmt.Sscanf(s, "%dd", &days); err == nil && days > 0 {
			return time.Duration(days) * 24 * time.Hour
		}
	case strings.HasSuffix(s, "h"):
		var hrs int
		if _, err := fmt.Sscanf(s, "%dh", &hrs); err == nil && hrs > 0 {
			return time.Duration(hrs) * time.Hour
		}
	case strings.HasSuffix(s, "m"):
		var mins int
		if _, err := fmt.Sscanf(s, "%dm", &mins); err == nil && mins > 0 {
			return time.Duration(mins) * time.Minute
		}
	}
	return 0
}
