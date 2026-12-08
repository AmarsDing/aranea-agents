package data

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	bridge "aranea-agents/internal/biz/agentbridge"
	"aranea-agents/internal/biz/fleet"
	"aranea-agents/internal/biz/office"
	"aranea-agents/internal/data/testhelper"
	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/auth"
	"aranea-agents/pkg/loggateway"
)

// newCodingReposTestDataPG 在 ent 自动迁移之上镜像补齐 20261308_coding_workbench.sql
// 的 raw-SQL 列（icon_url/capabilities/default_autonomy、origin/review_*）——
// 这些列不在 ent schema，生产由 DDL 迁移落地；测试镜像 DDL 为先例
// （board_run_lease / event_delivery_outbox 同款做法）。
func newCodingReposTestDataPG(t *testing.T) *Data {
	t.Helper()
	client, db := testhelper.SetupTestPG(t)
	for _, s := range []string{
		`ALTER TABLE coding_agents ADD COLUMN IF NOT EXISTS icon_url TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE coding_agents ADD COLUMN IF NOT EXISTS capabilities TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE coding_agents ADD COLUMN IF NOT EXISTS default_autonomy VARCHAR(32) NOT NULL DEFAULT ''`,
		`ALTER TABLE coding_tasks ADD COLUMN IF NOT EXISTS origin VARCHAR(16) NOT NULL DEFAULT ''`,
		`ALTER TABLE coding_tasks ADD COLUMN IF NOT EXISTS review_status VARCHAR(16) NOT NULL DEFAULT ''`,
		`ALTER TABLE coding_tasks ADD COLUMN IF NOT EXISTS review_comment TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE coding_tasks ADD COLUMN IF NOT EXISTS reviewed_at TEXT NOT NULL DEFAULT ''`,
	} {
		if _, err := db.ExecContext(context.Background(), s); err != nil {
			t.Fatalf("mirror 20261308 coding columns: %v", err)
		}
	}
	for _, name := range []string{"20261322_office_mail.sql", "20261331_office_task_assignee.sql", "20261332_fleet_records.sql", "20261336_office_task_lifecycle.sql", "20261341_office_task_executions.sql", "20261348_coding_dispatch_receipts.sql"} {
		ddl, err := migrationSQLFS.ReadFile("sql/migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(context.Background(), string(ddl)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	d := &Data{}
	d.SetEntClientForTest(client, db, loggateway.NewNoop())
	return d
}

// ---------- AgentRepo ----------

func TestCodingAgentRepo_UpsertPreservesIdentity(t *testing.T) {
	d := newCodingReposTestDataPG(t)
	r := NewCodingAgentRepo(d)
	ctx := context.Background()

	first := &bridge.CodingAgent{
		Workspace:   "default",
		AgentKey:    "codebuddy",
		DisplayName: "CodeBuddy",
		Command:     "codebuddy",
		Args:        []string{"--acp"},
		Env:         map[string]string{"FOO": "bar"},
		Enabled:     true,
	}
	if err := r.Upsert(ctx, first); err != nil {
		t.Fatalf("first upsert: %v", err)
	}
	if first.ID == "" {
		t.Fatal("expected generated id after upsert")
	}
	if first.CreatedAt == "" || first.UpdatedAt == "" {
		t.Fatalf("expected timestamps populated: %+v", first)
	}

	// Re-upsert same (workspace, agent_key): identity preserved, mutable fields updated.
	second := &bridge.CodingAgent{
		Workspace:   "default",
		AgentKey:    "codebuddy",
		DisplayName: "CodeBuddy v2",
		Command:     "codebuddy2",
		Enabled:     false,
	}
	if err := r.Upsert(ctx, second); err != nil {
		t.Fatalf("second upsert: %v", err)
	}
	if second.ID != first.ID {
		t.Fatalf("re-upsert changed id: %q -> %q", first.ID, second.ID)
	}
	if second.CreatedAt != first.CreatedAt {
		t.Fatalf("re-upsert changed created_at: %q -> %q", first.CreatedAt, second.CreatedAt)
	}

	got, err := r.GetByKey(ctx, "default", "codebuddy")
	if err != nil {
		t.Fatalf("GetByKey: %v", err)
	}
	if got.DisplayName != "CodeBuddy v2" || got.Command != "codebuddy2" || got.Enabled {
		t.Fatalf("mutable fields not updated: %+v", got)
	}
	if len(got.Args) != 1 || got.Args[0] != "--acp" {
		t.Fatalf("args lost on upsert (not in update set is fine, but must persist): %+v", got)
	}
}

func TestCodingAgentRepo_GetByKeyNotFoundAndList(t *testing.T) {
	d := newCodingReposTestDataPG(t)
	r := NewCodingAgentRepo(d)
	ctx := context.Background()

	_, err := r.GetByKey(ctx, "default", "ghost")
	if err == nil {
		t.Fatal("expected NotFound for missing key")
	}
	if apiErrCode(t, err) != apierror.CodeNotFound {
		t.Fatalf("expected CodeNotFound, got %v", err)
	}

	for _, key := range []string{"a", "b"} {
		if err := r.Upsert(ctx, &bridge.CodingAgent{
			Workspace: "default", AgentKey: key, DisplayName: key, Command: key,
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.Upsert(ctx, &bridge.CodingAgent{
		Workspace: "other", AgentKey: "c", DisplayName: "c", Command: "c",
	}); err != nil {
		t.Fatal(err)
	}

	list, err := r.List(ctx, "default")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("list len = %d, want 2 (workspace scoped)", len(list))
	}
}

func TestCodingAgentRepo_UpdateProbe(t *testing.T) {
	d := newCodingReposTestDataPG(t)
	r := NewCodingAgentRepo(d)
	ctx := context.Background()

	a := &bridge.CodingAgent{Workspace: "default", AgentKey: "codex", DisplayName: "Codex", Command: "npx"}
	if err := r.Upsert(ctx, a); err != nil {
		t.Fatal(err)
	}
	if a.LastProbeOK {
		t.Fatal("default last_probe_ok must be false")
	}

	if err := r.UpdateProbe(ctx, a.ID, true, ""); err != nil {
		t.Fatalf("UpdateProbe ok: %v", err)
	}
	got, err := r.GetByKey(ctx, "default", "codex")
	if err != nil {
		t.Fatal(err)
	}
	if !got.LastProbeOK || got.LastProbeError != "" {
		t.Fatalf("probe not updated: %+v", got)
	}

	if err := r.UpdateProbe(ctx, a.ID, false, "spawn: executable not found"); err != nil {
		t.Fatalf("UpdateProbe fail: %v", err)
	}
	got, _ = r.GetByKey(ctx, "default", "codex")
	if got.LastProbeOK || got.LastProbeError == "" {
		t.Fatalf("probe failure not recorded: %+v", got)
	}

	if err := r.UpdateProbe(ctx, "missing-id", true, ""); err == nil {
		t.Fatal("expected NotFound updating probe of missing id")
	}
}

// ---------- ProjectRepo ----------

func TestCodingProjectRepo_UpsertGetListDelete(t *testing.T) {
	d := newCodingReposTestDataPG(t)
	r := NewCodingProjectRepo(d)
	ctx := context.Background()

	p := &bridge.CodingProject{
		Workspace: "default", Name: "aranea-agents", Path: `F:\aranea-agents`, Description: "主仓",
	}
	if err := r.Upsert(ctx, p); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	if p.ID == "" {
		t.Fatal("expected generated id")
	}

	got, err := r.GetByName(ctx, "default", "aranea-agents")
	if err != nil {
		t.Fatalf("GetByName: %v", err)
	}
	if got.Path != `F:\aranea-agents` {
		t.Fatalf("path = %q", got.Path)
	}

	// Re-upsert same name: identity preserved, path updated.
	again := &bridge.CodingProject{Workspace: "default", Name: "aranea-agents", Path: `F:\moved`}
	if err := r.Upsert(ctx, again); err != nil {
		t.Fatal(err)
	}
	if again.ID != p.ID {
		t.Fatalf("re-upsert changed id: %q -> %q", p.ID, again.ID)
	}

	if _, err := r.GetByName(ctx, "default", "ghost"); err == nil {
		t.Fatal("expected NotFound for missing name")
	}

	list, err := r.List(ctx, "default")
	if err != nil || len(list) != 1 {
		t.Fatalf("list = %v/%v, want 1 item", list, err)
	}

	if err := r.Delete(ctx, p.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := r.GetByName(ctx, "default", "aranea-agents"); err == nil {
		t.Fatal("expected NotFound after delete")
	}
	if err := r.Delete(ctx, p.ID); err == nil {
		t.Fatal("expected NotFound deleting twice")
	}
}

func TestCodingProjectRepo_MatchRanking(t *testing.T) {
	d := newCodingReposTestDataPG(t)
	r := NewCodingProjectRepo(d)
	ctx := context.Background()

	seed := []struct{ name, path string }{
		{"aranea-agents", `F:\aranea-agents`},
		{"aranea-web", `F:\aranea-web`},
		{"my-aranea-notes", `F:\notes`},
		{"unrelated", `F:\other`},
	}
	for _, s := range seed {
		if err := r.Upsert(ctx, &bridge.CodingProject{
			Workspace: "default", Name: s.name, Path: s.path,
		}); err != nil {
			t.Fatal(err)
		}
	}
	// Other workspace must never leak into match results.
	if err := r.Upsert(ctx, &bridge.CodingProject{
		Workspace: "other", Name: "aranea-agents", Path: `F:\other-ws`,
	}); err != nil {
		t.Fatal(err)
	}

	// Exact match wins alone.
	got, err := r.Match(ctx, "default", "aranea-agents")
	if err != nil {
		t.Fatalf("Match exact: %v", err)
	}
	if len(got) != 1 || got[0].Name != "aranea-agents" {
		t.Fatalf("exact match = %+v", got)
	}

	// No exact: prefix matches rank before substring matches.
	got, err = r.Match(ctx, "default", "aranea")
	if err != nil {
		t.Fatalf("Match prefix: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("prefix+substring candidates = %d, want 3 (%+v)", len(got), got)
	}
	if got[0].Name != "aranea-agents" || got[1].Name != "aranea-web" {
		t.Fatalf("prefix matches must rank first: %+v", got)
	}
	if got[2].Name != "my-aranea-notes" {
		t.Fatalf("substring match must rank last: %+v", got)
	}

	// Zero candidates.
	got, err = r.Match(ctx, "default", "nothing-here")
	if err != nil {
		t.Fatalf("Match zero: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("zero candidates = %+v", got)
	}
}

// ---------- TaskRepo ----------

func TestCodingTaskRepo_CreateGetList(t *testing.T) {
	d := newCodingReposTestDataPG(t)
	r := NewCodingTaskRepo(d)
	ctx := context.Background()

	task := &bridge.CodingTask{
		Workspace: "default", SessionID: "sess-1", AgentID: "a-1", ProjectID: "p-1",
		Prompt: "修复登录页样式", Status: bridge.StatusDispatched,
	}
	if err := r.Create(ctx, task); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if task.ID == "" || task.CreatedAt == "" {
		t.Fatalf("expected id+created_at populated: %+v", task)
	}

	got, err := r.Get(ctx, task.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Status != bridge.StatusDispatched || got.Prompt != "修复登录页样式" {
		t.Fatalf("got = %+v", got)
	}

	if _, err := r.Get(ctx, "missing"); err == nil {
		t.Fatal("expected NotFound for missing task")
	}

	// Second task in another session; ListBySession is session-scoped, newest first.
	task2 := &bridge.CodingTask{
		Workspace: "default", SessionID: "sess-1", AgentID: "a-1", ProjectID: "p-1",
		Prompt: "第二个任务", Status: bridge.StatusRunning,
	}
	if err := r.Create(ctx, task2); err != nil {
		t.Fatal(err)
	}
	task3 := &bridge.CodingTask{
		Workspace: "default", SessionID: "sess-2", AgentID: "a-1", ProjectID: "p-1",
		Prompt: "别的会话", Status: bridge.StatusRunning,
	}
	if err := r.Create(ctx, task3); err != nil {
		t.Fatal(err)
	}

	list, err := r.ListBySession(ctx, "sess-1", 10)
	if err != nil {
		t.Fatalf("ListBySession: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("list len = %d, want 2", len(list))
	}

	limited, err := r.ListBySession(ctx, "sess-1", 1)
	if err != nil || len(limited) != 1 {
		t.Fatalf("limit = %v/%v, want 1", limited, err)
	}
}

func TestCodingTaskRepo_UpdateStatusCAS(t *testing.T) {
	d := newCodingReposTestDataPG(t)
	r := NewCodingTaskRepo(d)
	ctx := context.Background()

	task := &bridge.CodingTask{
		Workspace: "default", SessionID: "s", AgentID: "a", ProjectID: "p",
		Prompt: "x", Status: bridge.StatusDispatched,
	}
	if err := r.Create(ctx, task); err != nil {
		t.Fatal(err)
	}

	summary := "完成：改了 3 个文件"
	completedAt := "2026-08-12T10:00:00Z"
	acpSess := "acp-123"
	patch := bridge.TaskPatch{
		ACPSessionID: &acpSess,
		Summary:      &summary,
		CompletedAt:  &completedAt,
	}
	if err := r.UpdateStatus(ctx, task.ID, bridge.StatusDispatched, bridge.StatusRunning, patch); err != nil {
		t.Fatalf("UpdateStatus CAS ok: %v", err)
	}
	got, err := r.Get(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != bridge.StatusRunning || got.Summary != summary ||
		got.CompletedAt != completedAt || got.ACPSessionID != acpSess {
		t.Fatalf("patch not applied: %+v", got)
	}
	if got.UpdatedAt == "" {
		t.Fatal("updated_at must be refreshed")
	}

	// Stale from-state must conflict (lost-update guard).
	err = r.UpdateStatus(ctx, task.ID, bridge.StatusDispatched, bridge.StatusFailed, bridge.TaskPatch{})
	if err == nil {
		t.Fatal("expected conflict on stale from-state")
	}
	if apiErrCode(t, err) != apierror.CodeConflict {
		t.Fatalf("expected CodeConflict, got %v", err)
	}

	// Progress counter patch applies independently.
	n := 7
	if err := r.UpdateStatus(ctx, task.ID, bridge.StatusRunning, bridge.StatusRunning,
		bridge.TaskPatch{ProgressCount: &n}); err != nil {
		t.Fatalf("same-state noop patch: %v", err)
	}
	got, _ = r.Get(ctx, task.ID)
	if got.ProgressCount != 7 || got.Status != bridge.StatusRunning {
		t.Fatalf("progress patch = %+v", got)
	}
}

func TestCodingTaskRepo_ListActive(t *testing.T) {
	d := newCodingReposTestDataPG(t)
	r := NewCodingTaskRepo(d)
	ctx := context.Background()

	statuses := []bridge.TaskStatus{
		bridge.StatusDispatched, bridge.StatusRunning, bridge.StatusAwaitingApproval,
		bridge.StatusCancelling, bridge.StatusDone, bridge.StatusFailed, bridge.StatusCancelled,
	}
	for i, st := range statuses {
		tk := &bridge.CodingTask{
			Workspace: "default", SessionID: "s", AgentID: "a", ProjectID: "p",
			Prompt: string(rune('a' + i)), Status: st,
		}
		if err := r.Create(ctx, tk); err != nil {
			t.Fatal(err)
		}
	}

	active, err := r.ListActive(ctx)
	if err != nil {
		t.Fatalf("ListActive: %v", err)
	}
	if len(active) != 4 {
		t.Fatalf("active len = %d, want 4 (non-terminal only)", len(active))
	}
	for _, tk := range active {
		if tk.Status.IsTerminal() {
			t.Fatalf("terminal task leaked into active list: %+v", tk)
		}
	}
}

func TestCodingTaskRepo_WorkspaceScopesReadsBeforeLimit(t *testing.T) {
	d := newCodingReposTestDataPG(t)
	agents := NewCodingAgentRepo(d)
	tasks := NewCodingTaskRepo(d)
	ctx := context.Background()
	for _, agent := range []*bridge.CodingAgent{
		{Workspace: "default", AgentKey: "shared", DisplayName: "default shared", Command: "default"},
		{Workspace: "other", AgentKey: "shared", DisplayName: "other shared", Command: "other"},
		{Workspace: "other", AgentKey: "other-only", DisplayName: "other only", Command: "other"},
	} {
		if err := agents.Upsert(ctx, agent); err != nil {
			t.Fatalf("upsert agent: %v", err)
		}
	}
	defaultAgent, err := agents.GetByKey(ctx, "default", "shared")
	if err != nil {
		t.Fatalf("get default agent: %v", err)
	}
	otherAgent, err := agents.GetByKey(ctx, "other", "shared")
	if err != nil {
		t.Fatalf("get other agent: %v", err)
	}
	otherOnlyAgent, err := agents.GetByKey(ctx, "other", "other-only")
	if err != nil {
		t.Fatalf("get other-only agent: %v", err)
	}
	seed := []*bridge.CodingTask{
		{Workspace: "default", SessionID: "shared-session", AgentID: defaultAgent.ID, ProjectID: "p", Prompt: "default old", Status: bridge.StatusDone},
		{Workspace: "default", SessionID: "shared-session", AgentID: defaultAgent.ID, ProjectID: "p", Prompt: "default new", Status: bridge.StatusDone},
		{Workspace: "other", SessionID: "shared-session", AgentID: otherAgent.ID, ProjectID: "p", Prompt: "other newest", Status: bridge.StatusDone},
		{Workspace: "other", SessionID: "shared-session", AgentID: otherOnlyAgent.ID, ProjectID: "p", Prompt: "other-only newest", Status: bridge.StatusDone},
	}
	createdAt := []string{
		"2026-11-28T01:00:00Z", "2026-11-28T01:00:02Z", "2026-11-28T01:00:03Z", "2026-11-28T01:00:04Z",
	}
	for i := range seed {
		if err := tasks.Create(ctx, seed[i]); err != nil {
			t.Fatalf("create task: %v", err)
		}
		if err := d.entClient.CodingTask.UpdateOneID(seed[i].ID).SetCreatedAt(createdAt[i]).Exec(ctx); err != nil {
			t.Fatalf("set task ordering: %v", err)
		}
	}
	scoped := workspace.WithContext(ctx, "default")
	if _, err := tasks.Get(scoped, seed[2].ID); apiErrCode(t, err) != apierror.CodeNotFound {
		t.Fatalf("cross-workspace Get error = %v, want NotFound", err)
	}
	if got, err := tasks.Get(scoped, seed[0].ID); err != nil || got.Workspace != "default" {
		t.Fatalf("scoped Get = %+v, err=%v", got, err)
	}
	bySession, err := tasks.ListBySession(scoped, "shared-session", 1)
	if err != nil || len(bySession) != 1 || bySession[0].ID != seed[1].ID {
		t.Fatalf("session limit must filter workspace first: rows=%+v err=%v", bySession, err)
	}
	recent, err := tasks.ListRecent(scoped, 1, "")
	if err != nil || len(recent) != 1 || recent[0].ID != seed[1].ID {
		t.Fatalf("recent limit must filter workspace first: rows=%+v err=%v", recent, err)
	}
	filtered, err := tasks.ListRecent(scoped, 1, "shared")
	if err != nil || len(filtered) != 1 || filtered[0].ID != seed[1].ID {
		t.Fatalf("agent_key must resolve only in caller workspace: rows=%+v err=%v", filtered, err)
	}
	foreignKey, err := tasks.ListRecent(scoped, 1, "other-only")
	if err != nil || len(foreignKey) != 0 {
		t.Fatalf("foreign-only agent_key leaked tasks=%+v err=%v", foreignKey, err)
	}
}

func TestCodingDispatchAtomicOfficeLink(t *testing.T) {
	d := newCodingReposTestDataPG(t)
	repo := NewCodingTaskRepo(d).(*codingTaskRepo)
	ctx := workspace.WithContext(context.Background(), "test-dispatch")
	agent := &bridge.CodingAgent{Workspace: "test-dispatch", AgentKey: "test-agent", DisplayName: "Test agent", Command: "test"}
	if err := NewCodingAgentRepo(d).Upsert(ctx, agent); err != nil {
		t.Fatal(err)
	}
	officeRepo := &OfficeMailRepo{data: d}
	now := time.Now()
	row := &office.OfficeTask{ID: "office-test", UserID: "82", WorkspaceID: "test-dispatch", Title: "Test dispatch", Source: "delegate", Status: "open", CreatedAt: now, UpdatedAt: now}
	if _, err := d.RWDB().WriteDB(ctx).ExecContext(ctx, d.Dialect().RenumberPlaceholders(`INSERT INTO office_tasks(id,user_id,workspace_id,title,source,status,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?)`),
		row.ID, row.UserID, row.WorkspaceID, row.Title, row.Source, row.Status, row.CreatedAt, row.UpdatedAt); err != nil {
		t.Fatal(err)
	}
	makeTask := func() *bridge.CodingTask {
		return &bridge.CodingTask{ID: "codingtask_dispatch", Workspace: row.WorkspaceID, AgentID: agent.ID, ProjectID: "project", Prompt: "Test handoff", Origin: "workbench"}
	}
	key := bridge.DispatchIdentity{Fingerprint: "first", Actor: "wrong", OfficeTaskID: row.ID}
	if _, err := repo.CreateDispatch(ctx, makeTask(), key); err == nil {
		t.Fatal("other owner's task accepted an execution")
	}
	if _, err := repo.Get(ctx, makeTask().ID); err == nil {
		t.Fatal("rolled-back task was visible")
	}
	key.Actor = row.UserID
	if replay, err := repo.CreateDispatch(ctx, makeTask(), key); err != nil || replay {
		t.Fatalf("first dispatch replay=%v, err=%v", replay, err)
	}
	if replay, err := repo.CreateDispatch(ctx, makeTask(), key); err != nil || !replay {
		t.Fatalf("duplicate dispatch replay=%v, err=%v", replay, err)
	}
	links, err := officeRepo.ListOfficeTaskExecutions(ctx, row.UserID, row.ID, 10)
	if err != nil || len(links) != 1 || links[0].RefID != makeTask().ID || links[0].Hand != "Test handoff" {
		t.Fatalf("office link=%+v err=%v", links, err)
	}
	key.Fingerprint = "changed"
	if _, err := repo.CreateDispatch(ctx, makeTask(), key); err == nil {
		t.Fatal("different payload accepted under the same request")
	}
	outsider := auth.NewContext(ctx, &auth.Auth{UserID: 83, WorkspaceID: row.WorkspaceID})
	if _, err := repo.Get(outsider, makeTask().ID); err == nil {
		t.Fatal("other caller saw task")
	}
	if err := repo.UpdateReviewWithEvidence(ctx, makeTask().ID, "approved", "", nowRFC3339(), "snapshot"); err != nil {
		t.Fatal(err)
	}
	reviewed, err := repo.Get(ctx, makeTask().ID)
	if err != nil || reviewed.ReviewedEvidenceID != "snapshot" {
		t.Fatalf("review evidence was not persisted: %+v %v", reviewed, err)
	}
	store := NewFleetStore(d).(*fleetStore)
	run := fleet.Run{ID: "run-link", ProjectID: "project", Agent: "test-agent", Objective: "Test run", Status: fleet.RunRunning}
	if created, err := store.CreateLinkedRun(ctx, run, "wrong", row.WorkspaceID, row.ID); created || err == nil {
		t.Fatalf("invalid coordinator link: %v %v", created, err)
	}
	if created, err := store.CreateLinkedRun(ctx, run, row.UserID, row.WorkspaceID, row.ID); !created || err != nil {
		t.Fatalf("valid coordinator link: %v %v", created, err)
	}
	if created, err := store.CreateLinkedRun(ctx, run, row.UserID, row.WorkspaceID, row.ID); created || err != nil {
		t.Fatalf("coordinator replay: %v %v", created, err)
	}
	links, err = officeRepo.ListOfficeTaskExecutions(ctx, row.UserID, row.ID, 10)
	if err != nil || len(links) != 2 || links[1].RefID != run.ID {
		t.Fatalf("coordinator link: %+v %v", links, err)
	}
}

func TestFleetDispatchClaimsWorkerOnce(t *testing.T) {
	d := newCodingReposTestDataPG(t)
	store := NewFleetStore(d).(*fleetStore)
	ctx := context.Background()
	initial := fleet.Task{ID: "the-task", RunID: "the-run", Status: fleet.TaskReady}
	raw, _ := json.Marshal(initial)
	if err := store.Put(ctx, "task", initial.ID, raw); err != nil {
		t.Fatal(err)
	}
	type result struct {
		attempt fleet.Task
		won     bool
		err     error
	}
	results := make(chan result, 2)
	var wg sync.WaitGroup
	for _, id := range []string{"attempt-a", "attempt-b"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			attempt := initial
			attempt.Status, attempt.DispatchID = fleet.TaskDispatched, id
			doc, _ := json.Marshal(attempt)
			won, err := store.ClaimWorker(ctx, initial.ID, fleet.TaskReady, "", doc)
			results <- result{attempt, won, err}
		}()
	}
	wg.Wait()
	close(results)
	var winner fleet.Task
	for result := range results {
		if result.err != nil {
			t.Fatal(result.err)
		}
		if result.won {
			if winner.ID != "" {
				t.Fatal("both dispatches claimed the worker")
			}
			winner = result.attempt
		}
	}
	if winner.ID == "" {
		t.Fatal("no worker dispatch won")
	}
	if all, err := store.List(ctx, "dispatch"); err != nil || len(all) != 1 {
		t.Fatalf("attempt records: %d %v", len(all), err)
	}
	stale := winner
	stale.DispatchID = "stale"
	if err := store.SaveWorkerAttempt(ctx, stale); err == nil {
		t.Fatal("stale dispatch modified worker")
	}
	winner.Status = fleet.TaskCompleted
	if err := store.SaveWorkerAttempt(ctx, winner); err != nil {
		t.Fatal(err)
	}
	doc, found, err := store.Get(ctx, "dispatch", winner.DispatchID)
	var settled fleet.Task
	if err != nil || !found || json.Unmarshal(doc, &settled) != nil || settled.Status != fleet.TaskCompleted {
		t.Fatalf("attempt was not settled: %+v %v", settled, err)
	}
}

func TestFleetWorkerMailAndTransitionCommitTogether(t *testing.T) {
	store := NewFleetStore(newCodingReposTestDataPG(t)).(*fleetStore)
	ctx := context.Background()
	task := fleet.Task{ID: "worker-task", RunID: "the-run", Status: fleet.TaskDispatched, DispatchID: "the-dispatch"}
	initial, err := json.Marshal(task)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Put(ctx, "task", task.ID, initial); err != nil {
		t.Fatal(err)
	}
	assertState := func(want string) {
		t.Helper()
		for _, id := range []struct{ kind, value string }{{"task", task.ID}, {"dispatch", task.DispatchID}} {
			raw, found, err := store.Get(ctx, id.kind, id.value)
			var record fleet.Task
			if err != nil || !found || json.Unmarshal(raw, &record) != nil || record.Status != want {
				t.Fatalf("%s status = %q, want %q (found=%t, err=%v)", id.kind, record.Status, want, found, err)
			}
		}
	}

	question := fleet.Message{ID: "question", Type: "question", TaskID: task.ID, RunID: task.RunID, DispatchID: task.DispatchID, HumanOnly: true}
	task.Status = fleet.TaskBlocked
	if err := store.SaveWorkerTransition(ctx, fleet.TaskDispatched, task, question); err != nil {
		t.Fatal(err)
	}
	assertState(fleet.TaskBlocked)

	task.Status = fleet.TaskDispatched
	missing := question
	missing.ID, missing.Answer = "missing", "Go"
	if err := store.SaveWorkerTransition(ctx, fleet.TaskBlocked, task, missing); err == nil {
		t.Fatal("missing question unexpectedly accepted a reply")
	}
	assertState(fleet.TaskBlocked)
	question.Answer = "Go"
	if err := store.SaveWorkerTransition(ctx, fleet.TaskBlocked, task, question); err != nil {
		t.Fatal(err)
	}
	assertState(fleet.TaskDispatched)
	raw, found, err := store.Get(ctx, "message", question.ID)
	var stored fleet.Message
	if err != nil || !found || json.Unmarshal(raw, &stored) != nil || stored.Answer != "Go" {
		t.Fatalf("answer not persisted: %+v, %v", stored, err)
	}
	task.Status = fleet.TaskCompleted
	duplicate := fleet.Message{ID: question.ID, Type: "worker_done", TaskID: task.ID, DispatchID: task.DispatchID}
	if err := store.SaveWorkerTransition(ctx, fleet.TaskDispatched, task, duplicate); err == nil {
		t.Fatal("duplicate message unexpectedly settled task")
	}
	assertState(fleet.TaskDispatched)
	duplicate.ID = "result"
	if err := store.SaveWorkerTransition(ctx, fleet.TaskDispatched, task, duplicate); err != nil {
		t.Fatal(err)
	}
	assertState(fleet.TaskCompleted)
}
