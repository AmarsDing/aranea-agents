package data

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"aranea-agents/internal/biz/office"
	"aranea-agents/pkg/apierror"
)

// 工作台 › 项目与里程碑仓储（迁移 20261381_office_projects.sql）。属主隔离在 SQL 内按 user_id 硬判。

const officeProjectColumns = `id, workspace_id, user_id, code, name, category, stage, health, priority,
	goal, risk_note, company_id, company_name, owner_kind, owner_id, owner_name,
	coding_project_name, repo_path, progress_pct, start_date, target_date, completed_at, created_at, updated_at`

const officeProjectSelect = officeProjectColumns + `,
	(SELECT COUNT(*) FROM office_tasks tk WHERE tk.user_id = office_projects.user_id AND tk.project_id = office_projects.id AND tk.source <> 'note'),
	(SELECT COUNT(*) FROM office_tasks tk WHERE tk.user_id = office_projects.user_id AND tk.project_id = office_projects.id AND tk.source <> 'note' AND tk.status = 'done'),
	(SELECT COUNT(*) FROM office_tasks tk WHERE tk.user_id = office_projects.user_id AND tk.project_id = office_projects.id AND tk.source <> 'note' AND (tk.status = 'doing' OR (tk.status = 'open' AND tk.assignee_kind <> '')))`

const officeMilestoneColumns = `id, project_id, user_id, title, target_date, done, done_at, sort_order, created_at`

func scanOfficeProject(row officeTaskScanner, p *office.OfficeProject) error {
	var startAt, targetAt, completedAt sql.NullTime
	if err := row.Scan(
		&p.ID, &p.WorkspaceID, &p.UserID, &p.Code, &p.Name, &p.Category, &p.Stage, &p.Health, &p.Priority,
		&p.Goal, &p.RiskNote, &p.CompanyID, &p.CompanyName, &p.OwnerKind, &p.OwnerID, &p.OwnerName,
		&p.CodingProjectName, &p.RepoPath, &p.ProgressPct, &startAt, &targetAt, &completedAt, &p.CreatedAt, &p.UpdatedAt,
		&p.TaskTotal, &p.TaskDone, &p.TaskDoing,
	); err != nil {
		return err
	}
	if startAt.Valid {
		t := startAt.Time
		p.StartDate = &t
	}
	if targetAt.Valid {
		t := targetAt.Time
		p.TargetDate = &t
	}
	if completedAt.Valid {
		t := completedAt.Time
		p.CompletedAt = &t
	}
	return nil
}

func scanOfficeMilestone(row officeTaskScanner, m *office.OfficeProjectMilestone) error {
	var targetAt, doneAt sql.NullTime
	if err := row.Scan(&m.ID, &m.ProjectID, &m.UserID, &m.Title, &targetAt, &m.Done, &doneAt, &m.SortOrder, &m.CreatedAt); err != nil {
		return err
	}
	if targetAt.Valid {
		t := targetAt.Time
		m.TargetDate = &t
	}
	if doneAt.Valid {
		t := doneAt.Time
		m.DoneAt = &t
	}
	return nil
}

func (r *OfficeMailRepo) insertOfficeProjectOn(ctx context.Context, db execer, p *office.OfficeProject) error {
	if _, err := db.ExecContext(ctx, r.data.Dialect().RenumberPlaceholders(
		`INSERT INTO office_projects (`+officeProjectColumns+`)
		 VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`),
		p.ID, p.WorkspaceID, p.UserID, p.Code, p.Name, p.Category, p.Stage, p.Health, p.Priority,
		p.Goal, p.RiskNote, p.CompanyID, p.CompanyName, p.OwnerKind, p.OwnerID, p.OwnerName,
		p.CodingProjectName, p.RepoPath, p.ProgressPct, p.StartDate, p.TargetDate, p.CompletedAt, p.CreatedAt, p.UpdatedAt,
	); err != nil {
		return err
	}
	for _, m := range p.Milestones {
		if _, err := db.ExecContext(ctx, r.data.Dialect().RenumberPlaceholders(
			`INSERT INTO office_project_milestones (`+officeMilestoneColumns+`) VALUES (?,?,?,?,?,?,?,?,?)`),
			m.ID, p.ID, p.UserID, m.Title, m.TargetDate, m.Done, m.DoneAt, m.SortOrder, m.CreatedAt,
		); err != nil {
			return err
		}
	}
	return nil
}

const currentProjectSeedVersion = 2

// EnsureSampleProjectsTx 每名用户首次访问或升级到 v2 示例集时幂等预置模拟项目（编辑/删除后永不重复回填）。
func (r *OfficeMailRepo) EnsureSampleProjectsTx(ctx context.Context, userID, workspaceID string, samples []*office.OfficeProject, seededAt time.Time) error {
	if strings.TrimSpace(userID) == "" {
		return nil
	}
	rdb, err := r.readDB(ctx)
	if err != nil {
		return err
	}
	seedRows, err := rdb.QueryContext(ctx, r.data.Dialect().RenumberPlaceholders(
		`SELECT seed_version FROM office_project_seeds WHERE user_id=?`), userID)
	if err == nil {
		var curVer int
		hasRow := seedRows.Next()
		if hasRow {
			_ = seedRows.Scan(&curVer)
		}
		_ = seedRows.Close()
		if hasRow && curVer >= currentProjectSeedVersion {
			return nil
		}
	}

	return r.data.ExecInTx(ctx, func(txCtx context.Context) error {
		db := r.data.RWDB().WriteDB(txCtx)
		if db == nil {
			return apierror.Internal(office.DomainOffice, "repository unavailable")
		}
		// 1) 新用户：尝试插入 seed_version=2
		insRes, err := db.ExecContext(txCtx, r.data.Dialect().RenumberPlaceholders(
			`INSERT INTO office_project_seeds (user_id, seeded_at, seed_version) VALUES (?,?,?) ON CONFLICT (user_id) DO NOTHING`),
			userID, seededAt, currentProjectSeedVersion)
		if err != nil {
			return err
		}
		insertedNew := false
		if n, _ := insRes.RowsAffected(); n > 0 {
			insertedNew = true
		}

		// 2) 存量 v1 用户：尝试原子升级 seed_version -> 2
		upgradedFromV1 := false
		if !insertedNew {
			updRes, err := db.ExecContext(txCtx, r.data.Dialect().RenumberPlaceholders(
				`UPDATE office_project_seeds SET seed_version=?, seeded_at=? WHERE user_id=? AND seed_version < ?`),
				currentProjectSeedVersion, seededAt, userID, currentProjectSeedVersion)
			if err != nil {
				return err
			}
			if n, _ := updRes.RowsAffected(); n > 0 {
				upgradedFromV1 = true
			}
		}

		if (!insertedNew && !upgradedFromV1) || len(samples) == 0 {
			return nil
		}

		// 读取该用户当前已有的项目代号，仅无损补齐尚未存在的示例代号
		codeRows, err := db.QueryContext(txCtx, r.data.Dialect().RenumberPlaceholders(
			`SELECT code FROM office_projects WHERE user_id=?`), userID)
		if err != nil {
			return err
		}
		existingCodes := make(map[string]bool)
		existingCount := 0
		for codeRows.Next() {
			var c string
			if err := codeRows.Scan(&c); err != nil {
				_ = codeRows.Close()
				return err
			}
			existingCount++
			if c != "" {
				existingCodes[strings.ToUpper(c)] = true
			}
		}
		_ = codeRows.Close()

		// 新用户若已有自建项目则不注入示例；存量 v1 升级用户仅补充新增的示例代号
		if insertedNew && existingCount > 0 {
			return nil
		}
		for _, p := range samples {
			if p.Code != "" && existingCodes[strings.ToUpper(p.Code)] {
				continue
			}
			if err := r.insertOfficeProjectOn(txCtx, db, p); err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *OfficeMailRepo) CreateOfficeProjectTx(ctx context.Context, p *office.OfficeProject) error {
	return r.data.ExecInTx(ctx, func(txCtx context.Context) error {
		db := r.data.RWDB().WriteDB(txCtx)
		if db == nil {
			return apierror.Internal(office.DomainOffice, "repository unavailable")
		}
		return r.insertOfficeProjectOn(txCtx, db, p)
	})
}

func (r *OfficeMailRepo) loadMilestonesByProjects(ctx context.Context, userID string, projectIDs []string) (map[string][]*office.OfficeProjectMilestone, error) {
	out := make(map[string][]*office.OfficeProjectMilestone, len(projectIDs))
	if len(projectIDs) == 0 {
		return out, nil
	}
	db, err := r.readDB(ctx)
	if err != nil {
		return nil, err
	}
	args := make([]any, 0, len(projectIDs)+1)
	args = append(args, userID)
	for _, id := range projectIDs {
		args = append(args, id)
	}
	rows, err := db.QueryContext(ctx, r.data.Dialect().RenumberPlaceholders(
		`SELECT `+officeMilestoneColumns+`
		 FROM office_project_milestones
		 WHERE user_id=? AND project_id IN (`+sqlIn(len(projectIDs))+`)
		 ORDER BY sort_order ASC, created_at ASC, id ASC`), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var m office.OfficeProjectMilestone
		if err := scanOfficeMilestone(rows, &m); err != nil {
			return nil, err
		}
		out[m.ProjectID] = append(out[m.ProjectID], &m)
	}
	return out, rows.Err()
}

func (r *OfficeMailRepo) GetOfficeProject(ctx context.Context, id, userID string) (*office.OfficeProject, error) {
	db, err := r.readDB(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, r.data.Dialect().RenumberPlaceholders(
		`SELECT `+officeProjectSelect+` FROM office_projects WHERE id=? AND user_id=?`), id, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return nil, office.ErrOfficeProjectNotFound
	}
	var p office.OfficeProject
	if err := scanOfficeProject(rows, &p); err != nil {
		return nil, err
	}
	msMap, err := r.loadMilestonesByProjects(ctx, userID, []string{p.ID})
	if err != nil {
		return nil, err
	}
	p.Milestones = msMap[p.ID]
	return &p, nil
}

func (r *OfficeMailRepo) ListOfficeProjects(ctx context.Context, userID string, f office.OfficeProjectFilter, limit int) ([]*office.OfficeProject, error) {
	db, err := r.readDB(ctx)
	if err != nil {
		return nil, err
	}
	where := []string{"user_id=?"}
	args := []any{userID}
	if f.Stage != "" {
		where = append(where, "stage=?")
		args = append(args, f.Stage)
	}
	if f.CompanyID != "" {
		where = append(where, "company_id=?")
		args = append(args, f.CompanyID)
	}
	if f.CompanyWorkspaceID != "" {
		where = append(where, "workspace_id=?", "company_id<>''")
		args = append(args, f.CompanyWorkspaceID)
	}
	if f.Category != "" {
		where = append(where, "category=?")
		args = append(args, f.Category)
	}
	args = append(args, limit)
	rows, err := db.QueryContext(ctx, r.data.Dialect().RenumberPlaceholders(
		`SELECT `+officeProjectSelect+`
		 FROM office_projects
		 WHERE `+strings.Join(where, " AND ")+`
		 ORDER BY updated_at DESC, id DESC LIMIT ?`), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]*office.OfficeProject, 0)
	ids := make([]string, 0)
	for rows.Next() {
		var p office.OfficeProject
		if err := scanOfficeProject(rows, &p); err != nil {
			return nil, err
		}
		out = append(out, &p)
		ids = append(ids, p.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	msMap, err := r.loadMilestonesByProjects(ctx, userID, ids)
	if err != nil {
		return nil, err
	}
	for _, p := range out {
		p.Milestones = msMap[p.ID]
	}
	return out, nil
}

func (r *OfficeMailRepo) UpdateOfficeProject(ctx context.Context, p *office.OfficeProject) error {
	db, err := r.writeDB(ctx)
	if err != nil {
		return err
	}
	res, err := db.ExecContext(ctx, r.data.Dialect().RenumberPlaceholders(
		`UPDATE office_projects SET
			code=?, name=?, category=?, stage=?, health=?, priority=?,
			goal=?, risk_note=?, company_id=?, company_name=?,
			owner_kind=?, owner_id=?, owner_name=?,
			coding_project_name=?, repo_path=?, progress_pct=?,
			start_date=?, target_date=?, completed_at=?, updated_at=?
		 WHERE id=? AND user_id=?`),
		p.Code, p.Name, p.Category, p.Stage, p.Health, p.Priority,
		p.Goal, p.RiskNote, p.CompanyID, p.CompanyName,
		p.OwnerKind, p.OwnerID, p.OwnerName,
		p.CodingProjectName, p.RepoPath, p.ProgressPct,
		p.StartDate, p.TargetDate, p.CompletedAt, p.UpdatedAt,
		p.ID, p.UserID,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return office.ErrOfficeProjectNotFound
	}
	return nil
}

// DeleteOfficeProject 单事务：解绑关联任务的 project_id + 删除项目（里程碑由外键级联删除）。
func (r *OfficeMailRepo) DeleteOfficeProject(ctx context.Context, id, userID string) error {
	return r.data.ExecInTx(ctx, func(txCtx context.Context) error {
		db := r.data.RWDB().WriteDB(txCtx)
		if db == nil {
			return apierror.Internal(office.DomainOffice, "repository unavailable")
		}
		if _, err := db.ExecContext(txCtx, r.data.Dialect().RenumberPlaceholders(
			`UPDATE office_tasks SET project_id='' WHERE project_id=? AND user_id=?`), id, userID); err != nil {
			return err
		}
		res, err := db.ExecContext(txCtx, r.data.Dialect().RenumberPlaceholders(
			`DELETE FROM office_projects WHERE id=? AND user_id=?`), id, userID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return office.ErrOfficeProjectNotFound
		}
		return nil
	})
}

func (r *OfficeMailRepo) AddOfficeProjectMilestone(ctx context.Context, m *office.OfficeProjectMilestone) error {
	db, err := r.writeDB(ctx)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, r.data.Dialect().RenumberPlaceholders(
		`INSERT INTO office_project_milestones (`+officeMilestoneColumns+`) VALUES (?,?,?,?,?,?,?,?,?)`),
		m.ID, m.ProjectID, m.UserID, m.Title, m.TargetDate, m.Done, m.DoneAt, m.SortOrder, m.CreatedAt,
	)
	return err
}

func (r *OfficeMailRepo) GetOfficeProjectMilestone(ctx context.Context, id, userID string) (*office.OfficeProjectMilestone, error) {
	db, err := r.readDB(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, r.data.Dialect().RenumberPlaceholders(
		`SELECT `+officeMilestoneColumns+` FROM office_project_milestones WHERE id=? AND user_id=?`), id, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return nil, office.ErrOfficeMilestoneNotFound
	}
	var m office.OfficeProjectMilestone
	if err := scanOfficeMilestone(rows, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

func (r *OfficeMailRepo) UpdateOfficeProjectMilestone(ctx context.Context, m *office.OfficeProjectMilestone) error {
	db, err := r.writeDB(ctx)
	if err != nil {
		return err
	}
	res, err := db.ExecContext(ctx, r.data.Dialect().RenumberPlaceholders(
		`UPDATE office_project_milestones SET title=?, target_date=?, done=?, done_at=? WHERE id=? AND user_id=?`),
		m.Title, m.TargetDate, m.Done, m.DoneAt, m.ID, m.UserID,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return office.ErrOfficeMilestoneNotFound
	}
	return nil
}

func (r *OfficeMailRepo) DeleteOfficeProjectMilestone(ctx context.Context, id, userID string) error {
	db, err := r.writeDB(ctx)
	if err != nil {
		return err
	}
	res, err := db.ExecContext(ctx, r.data.Dialect().RenumberPlaceholders(
		`DELETE FROM office_project_milestones WHERE id=? AND user_id=?`), id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return office.ErrOfficeMilestoneNotFound
	}
	return nil
}
