package data

import (
	"context"
	"fmt"
	"strconv"

	bridge "aranea-agents/internal/biz/agentbridge"
	dataent "aranea-agents/internal/data/ent"
	"aranea-agents/internal/data/ent/codingagent"
	"aranea-agents/internal/data/ent/codingtask"
	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/auth"

	entsql "entgo.io/ent/dialect/sql"

	"github.com/google/uuid"
)

// codingTaskRepo implements bridge.TaskRepo via Ent.
type codingTaskRepo struct {
	data *Data
}

var _ bridge.TaskRepo = (*codingTaskRepo)(nil)

// NewCodingTaskRepo returns the Ent-backed TaskRepo.
func NewCodingTaskRepo(d *Data) bridge.TaskRepo {
	return &codingTaskRepo{data: d}
}

func entCodingTaskToBiz(e *dataent.CodingTask) *bridge.CodingTask {
	return &bridge.CodingTask{
		ID:            e.ID,
		Workspace:     e.Workspace,
		SessionID:     e.SessionID,
		AgentID:       e.AgentID,
		ProjectID:     e.ProjectID,
		Prompt:        e.Prompt,
		Status:        bridge.TaskStatus(e.Status),
		ACPSessionID:  e.AcpSessionID,
		Summary:       e.Summary,
		Error:         e.Error,
		ProgressCount: e.ProgressCount,
		// M4 P0-2b：子进程 PID + 活跃性监管字段
		ChildPID:      e.ChildPid,
		LastActiveAt:  e.LastActiveAt,
		LastExcerpt:   e.LastExcerpt,
		HeartbeatMiss: e.HeartbeatMiss,
		LivenessState: e.LivenessState,
		CreatedAt:     e.CreatedAt,
		UpdatedAt:     e.UpdatedAt,
		CompletedAt:   e.CompletedAt,
	}
}

func (r *codingTaskRepo) Create(ctx context.Context, t *bridge.CodingTask) error {
	now := nowRFC3339()
	if t.Workspace == "" {
		t.Workspace = "default"
	}
	if t.Status == "" {
		t.Status = bridge.StatusDispatched
	}
	id := t.ID
	if id == "" {
		id = "codingtask_" + uuid.NewString()
	}
	row, err := r.data.RW().Write(ctx).CodingTask.Create().
		SetID(id).
		SetWorkspace(t.Workspace).
		SetSessionID(t.SessionID).
		SetAgentID(t.AgentID).
		SetProjectID(t.ProjectID).
		SetPrompt(t.Prompt).
		SetStatus(string(t.Status)).
		SetCreatedAt(now).
		SetUpdatedAt(now).
		Save(ctx)
	if err != nil {
		return entErrToBizErr(err, apierror.DomainAgentBridge)
	}
	origin := t.Origin
	*t = *entCodingTaskToBiz(row)
	t.Origin = origin
	// 03 P0：origin 是 raw SQL 列（ent 模型不含，迁移 20261308），建任务时落库。
	if t.Origin != "" {
		db := r.data.RWDB().WriteDB(ctx)
		if db == nil {
			return apierror.Internal(apierror.DomainAgentBridge, "repository unavailable")
		}
		if _, err := db.ExecContext(ctx, r.data.Dialect().RenumberPlaceholders(
			`UPDATE coding_tasks SET origin=? WHERE id=?`), t.Origin, t.ID); err != nil {
			return err
		}
	}
	return nil
}

func (r *codingTaskRepo) FindDispatch(ctx context.Context, id, fingerprint string) (*bridge.CodingTask, error) {
	db := r.data.RWDB().WriteDB(ctx)
	if db == nil {
		return nil, apierror.Internal(apierror.DomainAgentBridge, "coding dispatch store unavailable")
	}
	var stored string
	rows, err := db.QueryContext(ctx, r.data.Dialect().RenumberPlaceholders(
		`SELECT fingerprint FROM coding_dispatch_receipts WHERE task_id=?`), id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, rows.Err()
	}
	if err := rows.Scan(&stored); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if stored != fingerprint {
		return nil, apierror.Conflict(apierror.DomainAgentBridge, "coding request already used with different input")
	}
	return r.get(ctx, id, r.data.RW().Write(ctx), db)
}

func (r *codingTaskRepo) CreateDispatch(ctx context.Context, t *bridge.CodingTask, in bridge.DispatchIdentity) (bool, error) {
	err := r.data.ExecInTx(ctx, func(txCtx context.Context) error {
		if err := r.Create(txCtx, t); err != nil {
			return err
		}
		exec := r.data.RWDB().WriteDB(txCtx)
		dialect := r.data.Dialect()
		if _, err := exec.ExecContext(txCtx, dialect.RenumberPlaceholders(
			`INSERT INTO coding_dispatch_receipts (task_id,fingerprint,actor) VALUES (?,?,?)`), t.ID, in.Fingerprint, in.Actor); err != nil {
			return err
		}
		if in.OfficeTaskID == "" {
			return nil
		}
		result, err := exec.ExecContext(txCtx, dialect.RenumberPlaceholders(`
			INSERT INTO office_task_executions (id, task_id, user_id, kind, ref_id, executor, executor_name, hand)
			SELECT ?, office_tasks.id, user_id, 'coding_task', ?, ca.agent_key, ca.display_name, ?
			FROM office_tasks JOIN coding_agents ca ON ca.id=?
			WHERE office_tasks.id=? AND office_tasks.user_id=? AND office_tasks.workspace_id=?
		`), uuid.NewString(), t.ID, t.Prompt, t.AgentID, in.OfficeTaskID, in.Actor, t.Workspace)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil {
			return err
		} else if n != 1 {
			return apierror.NotFound(apierror.DomainAgentBridge, "office task not found")
		}
		return nil
	})
	if err == nil {
		return false, nil
	}
	prior, lookupErr := r.FindDispatch(ctx, t.ID, in.Fingerprint)
	if lookupErr != nil {
		return false, lookupErr
	}
	if prior != nil {
		*t = *prior
		return true, nil
	}
	return false, err
}

var _ bridge.OfficeLinkRepo = (*codingTaskRepo)(nil)
var _ bridge.TaskDeleter = (*codingTaskRepo)(nil)

// DeleteTask 删除指定租户下的编码任务记录及其步骤事件和交办执行关联。
func (r *codingTaskRepo) DeleteTask(ctx context.Context, workspaceID, id string) error {
	if workspaceID == "" {
		workspaceID = "default"
	}
	return r.data.ExecInTx(ctx, func(txCtx context.Context) error {
		exec := r.data.RWDB().WriteDB(txCtx)
		if exec == nil {
			return apierror.Internal(apierror.DomainAgentBridge, "repository unavailable")
		}
		dialect := r.data.Dialect()
		res, err := exec.ExecContext(txCtx, dialect.RenumberPlaceholders(
			`DELETE FROM coding_tasks WHERE id=? AND workspace=?`), id, workspaceID)
		if err != nil {
			return err
		}
		if affected, rerr := res.RowsAffected(); rerr != nil {
			return rerr
		} else if affected == 0 {
			return apierror.NotFound(apierror.DomainAgentBridge, "coding task %s not found", id)
		}
		if _, err := exec.ExecContext(txCtx, dialect.RenumberPlaceholders(
			`DELETE FROM coding_task_events WHERE task_id=?`), id); err != nil {
			return err
		}
		if _, err := exec.ExecContext(txCtx, dialect.RenumberPlaceholders(
			`DELETE FROM office_task_executions WHERE kind='coding_task' AND ref_id=?`), id); err != nil {
			return err
		}
		return nil
	})
}

// OfficeTaskOfCodingTask 找编码任务登记在哪条工作台任务下（任务 ↔ 执行关联表）。
func (r *codingTaskRepo) OfficeTaskOfCodingTask(ctx context.Context, codingTaskID string) (string, error) {
	return r.scanOne(ctx, `SELECT task_id FROM office_task_executions
		WHERE kind='coding_task' AND ref_id=? ORDER BY created_at ASC LIMIT 1`, codingTaskID)
}

// OfficeTaskOfSession 找本人以这段会话为承载的交办登记（最近一条）。
func (r *codingTaskRepo) OfficeTaskOfSession(ctx context.Context, workspaceID, userID, sessionID string) (string, error) {
	return r.scanOne(ctx, `SELECT id FROM office_tasks
		WHERE workspace_id=? AND user_id=? AND source='delegate' AND source_ref=?
		ORDER BY created_at DESC LIMIT 1`, workspaceID, userID, sessionID)
}

// DispatchActorOf 返回派单回执里的发起人（转派的子任务沿用它，可见范围与父任务一致）。
func (r *codingTaskRepo) DispatchActorOf(ctx context.Context, codingTaskID string) (string, error) {
	return r.scanOne(ctx, `SELECT actor FROM coding_dispatch_receipts WHERE task_id=?`, codingTaskID)
}

func (r *codingTaskRepo) scanOne(ctx context.Context, query string, args ...any) (string, error) {
	db := r.data.RWDB().WriteDB(ctx)
	if db == nil {
		return "", apierror.Internal(apierror.DomainAgentBridge, "coding task store unavailable")
	}
	rows, err := db.QueryContext(ctx, r.data.Dialect().RenumberPlaceholders(query), args...)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	if !rows.Next() {
		return "", rows.Err()
	}
	var id string
	if err := rows.Scan(&id); err != nil {
		return "", err
	}
	return id, rows.Err()
}

func codingViewer(ctx context.Context) string {
	if caller, ok := auth.FromContext(ctx); ok && caller != nil && !caller.HasPermission("coding.manage") {
		return strconv.FormatInt(caller.UserID, 10)
	}
	return ""
}

func visibleCodingTasks(ctx context.Context, q *dataent.CodingTaskQuery) *dataent.CodingTaskQuery {
	if actor := codingViewer(ctx); actor != "" {
		q.Where(func(s *entsql.Selector) {
			receipts := entsql.Table("coding_dispatch_receipts")
			other := entsql.Select(receipts.C("task_id")).From(receipts).Where(entsql.NEQ(receipts.C("actor"), actor))
			s.Where(entsql.NotIn(s.C(codingtask.FieldID), other))
		})
	}
	return q
}

func (r *codingTaskRepo) Get(ctx context.Context, id string) (*bridge.CodingTask, error) {
	// Targeted state reads must observe the latest cancel, dispatch and review writes.
	return r.get(ctx, id, r.data.RW().Write(ctx), r.data.RWDB().WriteDB(ctx))
}

func (r *codingTaskRepo) get(ctx context.Context, id string, client *dataent.Client, db execer) (*bridge.CodingTask, error) {
	q := client.CodingTask.Query().Where(codingtask.ID(id))
	if workspaceID, ok := workspace.FromContext(ctx); ok && workspaceID != workspace.SystemWorkspaceID {
		q = q.Where(codingtask.WorkspaceEQ(workspaceID))
	}
	row, err := visibleCodingTasks(ctx, q).Only(ctx)
	if err != nil {
		return nil, entErrToBizErr(err, apierror.DomainAgentBridge)
	}
	t := entCodingTaskToBiz(row)
	if _, err := r.mergeTaskExtrasFrom(ctx, db, []*bridge.CodingTask{t}); err != nil {
		return nil, err
	}
	return t, nil
}

// UpdateStatus 以 CAS 方式转换状态：WHERE id=? AND status=?，0 行命中时区分
// NotFound（任务不存在）与 Conflict（状态已被并发推进）。
func (r *codingTaskRepo) UpdateStatus(ctx context.Context, id string, from, to bridge.TaskStatus, patch bridge.TaskPatch) error {
	upd := r.data.RW().Write(ctx).CodingTask.Update().
		Where(codingtask.ID(id), codingtask.StatusEQ(string(from))).
		SetStatus(string(to)).
		SetUpdatedAt(nowRFC3339())
	if patch.ACPSessionID != nil {
		upd = upd.SetAcpSessionID(*patch.ACPSessionID)
	}
	if patch.Summary != nil {
		upd = upd.SetSummary(*patch.Summary)
	}
	if patch.Error != nil {
		upd = upd.SetError(*patch.Error)
	}
	if patch.CompletedAt != nil {
		upd = upd.SetCompletedAt(*patch.CompletedAt)
	}
	if patch.ProgressCount != nil {
		upd = upd.SetProgressCount(*patch.ProgressCount)
	}
	// M4 P0-2b：child_pid + 活跃性监管补丁
	if patch.ChildPID != nil {
		upd = upd.SetChildPid(*patch.ChildPID)
	}
	if patch.LastActiveAt != nil {
		upd = upd.SetLastActiveAt(*patch.LastActiveAt)
	}
	if patch.LastExcerpt != nil {
		upd = upd.SetLastExcerpt(*patch.LastExcerpt)
	}
	if patch.HeartbeatMiss != nil {
		upd = upd.SetHeartbeatMiss(*patch.HeartbeatMiss)
	}
	if patch.LivenessState != nil {
		upd = upd.SetLivenessState(*patch.LivenessState)
	}
	n, err := upd.Save(ctx)
	if err != nil {
		return entErrToBizErr(err, apierror.DomainAgentBridge)
	}
	if n > 0 {
		return nil
	}
	// 0 rows: distinguish missing task from stale from-state.
	if _, getErr := r.data.RW().Read(ctx).CodingTask.Get(ctx, id); getErr != nil {
		return entErrToBizErr(getErr, apierror.DomainAgentBridge)
	}
	return apierror.Conflict(apierror.DomainAgentBridge,
		"coding task %s status no longer %q (lost-update guard)", id, from)
}

func (r *codingTaskRepo) ListBySession(ctx context.Context, sessionID string, limit int) ([]*bridge.CodingTask, error) {
	q := r.data.RW().Read(ctx).CodingTask.Query().
		Where(codingtask.SessionIDEQ(sessionID)).
		Order(dataent.Desc(codingtask.FieldCreatedAt), dataent.Desc(codingtask.FieldID))
	if workspaceID, ok := workspace.FromContext(ctx); ok && workspaceID != workspace.SystemWorkspaceID {
		q = q.Where(codingtask.WorkspaceEQ(workspaceID))
	}
	if limit > 0 {
		q = q.Limit(limit)
	}
	rows, err := visibleCodingTasks(ctx, q).All(ctx)
	if err != nil {
		return nil, entErrToBizErr(err, apierror.DomainAgentBridge)
	}
	out := make([]*bridge.CodingTask, 0, len(rows))
	for _, row := range rows {
		out = append(out, entCodingTaskToBiz(row))
	}
	return out, nil
}

// --- 03 P0：看板跨会话视图 / 验收（origin/review_* 为 raw SQL 列，迁移 20261308） ---

// ListRecent 跨会话看板：按创建时间倒序；agentKey 非空时按工具过滤。
func (r *codingTaskRepo) ListRecent(ctx context.Context, limit int, agentKey string) ([]*bridge.CodingTask, error) {
	q := r.data.RW().Read(ctx).CodingTask.Query().
		Order(dataent.Desc(codingtask.FieldCreatedAt), dataent.Desc(codingtask.FieldID))
	workspaceID, scoped := workspace.FromContext(ctx)
	scoped = scoped && workspaceID != workspace.SystemWorkspaceID
	if scoped {
		q = q.Where(codingtask.WorkspaceEQ(workspaceID))
	}
	if agentKey != "" {
		agentQuery := r.data.RW().Read(ctx).CodingAgent.Query().
			Where(codingagent.AgentKeyEQ(agentKey))
		if scoped {
			agentQuery = agentQuery.Where(codingagent.WorkspaceEQ(workspaceID))
		}
		agentRow, err := agentQuery.First(ctx)
		if err != nil {
			if dataent.IsNotFound(err) {
				return []*bridge.CodingTask{}, nil
			}
			return nil, entErrToBizErr(err, apierror.DomainAgentBridge)
		}
		q = q.Where(codingtask.AgentIDEQ(agentRow.ID))
	}
	if limit > 0 {
		q = q.Limit(limit)
	}
	rows, err := visibleCodingTasks(ctx, q).All(ctx)
	if err != nil {
		return nil, entErrToBizErr(err, apierror.DomainAgentBridge)
	}
	out := make([]*bridge.CodingTask, 0, len(rows))
	for _, row := range rows {
		out = append(out, entCodingTaskToBiz(row))
	}
	return r.mergeTaskExtras(ctx, out)
}

// mergeTaskExtras 回填 raw SQL 列（origin/review_*），ent 模型不含这些列。
func (r *codingTaskRepo) mergeTaskExtras(ctx context.Context, tasks []*bridge.CodingTask) ([]*bridge.CodingTask, error) {
	return r.mergeTaskExtrasFrom(ctx, r.data.RWDB().ReadDB(ctx), tasks)
}

func (r *codingTaskRepo) mergeTaskExtrasFrom(ctx context.Context, db execer, tasks []*bridge.CodingTask) ([]*bridge.CodingTask, error) {
	if len(tasks) == 0 {
		return tasks, nil
	}
	idx := make(map[string]*bridge.CodingTask, len(tasks))
	ids := make([]string, 0, len(tasks))
	args := make([]any, 0, len(tasks))
	for _, t := range tasks {
		idx[t.ID] = t
		ids = append(ids, t.ID)
		args = append(args, t.ID)
	}
	if db == nil {
		return nil, apierror.Internal(apierror.DomainAgentBridge, "repository unavailable")
	}
	q := fmt.Sprintf(`SELECT id, origin, review_status, review_comment, reviewed_at, review_evidence_id FROM coding_tasks WHERE id IN (%s)`,
		r.data.Dialect().Placeholders(len(ids)))
	rows, err := db.QueryContext(ctx, r.data.Dialect().RenumberPlaceholders(q), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, origin, status, comment, at, evidence string
		if err := rows.Scan(&id, &origin, &status, &comment, &at, &evidence); err != nil {
			return nil, err
		}
		if t := idx[id]; t != nil {
			t.Origin, t.ReviewStatus, t.ReviewComment, t.ReviewedAt, t.ReviewedEvidenceID = origin, status, comment, at, evidence
		}
	}
	return tasks, rows.Err()
}

// ListPendingReview E 阶段 W1b：统一审批中心任务验收源。review_status 是
// raw SQL 列（迁移 20261308），故过滤走 raw SQL 取 id，再经 ent 水合并
// mergeTaskExtras 回填 extras。
func (r *codingTaskRepo) ListPendingReview(ctx context.Context, workspaceID string, limit int) ([]*bridge.CodingTask, int, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 1000 {
		limit = 1000
	}
	db := r.data.RWDB().ReadDB(ctx)
	if db == nil {
		return nil, 0, apierror.Internal(apierror.DomainAgentBridge, "repository unavailable")
	}
	where := `review_status IN ('','rework') AND status IN ('done','failed','cancelled')`
	args := make([]any, 0, 2)
	if workspaceID != "" {
		where += ` AND workspace=?`
		args = append(args, workspaceID)
	}
	if actor := codingViewer(ctx); actor != "" {
		where += ` AND id NOT IN (SELECT task_id FROM coding_dispatch_receipts WHERE actor<>?)`
		args = append(args, actor)
	}
	var total int
	// execer 面只有 QueryContext（无 QueryRowContext）——行存否由 rows.Next() 判。
	crows, err := db.QueryContext(ctx, r.data.Dialect().RenumberPlaceholders(
		`SELECT COUNT(1) FROM coding_tasks WHERE `+where), args...)
	if err != nil {
		return nil, 0, err
	}
	if crows.Next() {
		if err := crows.Scan(&total); err != nil {
			crows.Close()
			return nil, 0, err
		}
	}
	crows.Close()
	if err := crows.Err(); err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []*bridge.CodingTask{}, 0, nil
	}
	rows, err := db.QueryContext(ctx, r.data.Dialect().RenumberPlaceholders(
		`SELECT id FROM coding_tasks WHERE `+where+` ORDER BY created_at DESC, id DESC LIMIT ?`),
		append(args, limit)...)
	if err != nil {
		return nil, 0, err
	}
	ids := make([]string, 0, limit)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, 0, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	entRows, err := r.data.RW().Read(ctx).CodingTask.Query().
		Where(codingtask.IDIn(ids...)).All(ctx)
	if err != nil {
		return nil, 0, entErrToBizErr(err, apierror.DomainAgentBridge)
	}
	byID := make(map[string]*bridge.CodingTask, len(entRows))
	for _, row := range entRows {
		byID[row.ID] = entCodingTaskToBiz(row)
	}
	out := make([]*bridge.CodingTask, 0, len(ids))
	for _, id := range ids {
		if t := byID[id]; t != nil {
			out = append(out, t)
		}
	}
	merged, err := r.mergeTaskExtras(ctx, out)
	if err != nil {
		return nil, 0, err
	}
	return merged, total, nil
}

// UpdateReview 验收三动作落库（status: approved/rejected/archived）。
// Compare-and-set accepts one decision for a pending or explicitly reopened review.
func (r *codingTaskRepo) UpdateReview(ctx context.Context, id, status, comment, reviewedAt string) error {
	return r.UpdateReviewWithEvidence(ctx, id, status, comment, reviewedAt, "")
}

func (r *codingTaskRepo) UpdateReviewWithEvidence(ctx context.Context, id, status, comment, reviewedAt, evidence string) error {
	db := r.data.RWDB().WriteDB(ctx)
	if db == nil {
		return apierror.Internal(apierror.DomainAgentBridge, "repository unavailable")
	}
	res, err := db.ExecContext(ctx, r.data.Dialect().RenumberPlaceholders(
		`UPDATE coding_tasks SET review_status=?, review_comment=?, reviewed_at=?, updated_at=?, review_evidence_id=?
		WHERE id=? AND (review_status IN ('','rework') OR
			(review_status='approved' AND ?='approved' AND ?<>'' AND review_evidence_id<>'' AND review_evidence_id<>?))`),
		status, comment, reviewedAt, nowRFC3339(), evidence, id, status, evidence, evidence)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		if _, getErr := r.data.RW().Read(ctx).CodingTask.Get(ctx, id); getErr != nil {
			return entErrToBizErr(getErr, apierror.DomainAgentBridge)
		}
		return apierror.Conflict(apierror.DomainAgentBridge,
			"coding task %s already reviewed (lost-update guard)", id)
	}
	return nil
}

func (r *codingTaskRepo) ListActive(ctx context.Context) ([]*bridge.CodingTask, error) {
	rows, err := r.data.RW().Read(ctx).CodingTask.Query().
		Where(codingtask.StatusNotIn(
			string(bridge.StatusDone),
			string(bridge.StatusFailed),
			string(bridge.StatusCancelled),
		)).
		Order(dataent.Asc(codingtask.FieldCreatedAt)).
		All(ctx)
	if err != nil {
		return nil, entErrToBizErr(err, apierror.DomainAgentBridge)
	}
	out := make([]*bridge.CodingTask, 0, len(rows))
	for _, row := range rows {
		out = append(out, entCodingTaskToBiz(row))
	}
	return out, nil
}
