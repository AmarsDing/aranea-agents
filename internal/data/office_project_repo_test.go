package data

import (
	"context"
	"errors"
	"testing"
	"time"

	"aranea-agents/internal/biz/office"
)

func TestOfficeProjectRepo_LifecycleSeedAndTaskLink(t *testing.T) {
	t.Parallel()
	repo := openOfficeMailRepo(t)
	uc := office.NewMailMessageUsecase(repo, repo, repo, nil, nil)
	ctx := context.Background()

	boardFilter := office.OfficeProjectFilter{CompanyAssignedOnly: true}
	boardRows, err := uc.ListProjects(ctx, "u-proj-1", "ws-1", boardFilter, 50)
	if err != nil || len(boardRows) != 0 {
		t.Fatalf("first board read must omit sample projects: len=%d err=%v", len(boardRows), err)
	}
	unseeded, err := repo.ListOfficeProjects(ctx, "u-proj-1", office.OfficeProjectFilter{}, 50)
	if err != nil || len(unseeded) != 0 {
		t.Fatalf("board read must not initialize the project register: len=%d err=%v", len(unseeded), err)
	}

	// 1. 首次查询自动预置 8 条覆盖全部五阶段与三态健康度的模拟项目
	initial, err := uc.ListProjects(ctx, "u-proj-1", "ws-1", office.OfficeProjectFilter{}, 50)
	if err != nil {
		t.Fatalf("initial list projects: %v", err)
	}
	if len(initial) != 8 {
		t.Fatalf("expected 8 seeded sample projects, got %d", len(initial))
	}
	boardRows, err = uc.ListProjects(ctx, "u-proj-1", "ws-1", boardFilter, 50)
	if err != nil || len(boardRows) != 0 {
		t.Fatalf("existing samples must stay out of the board: len=%d err=%v", len(boardRows), err)
	}
	// 排序首项必须是已延期项目
	if initial[0].EffectiveHealth != office.ProjectHealthDelayed || initial[0].OverdueDays <= 0 {
		t.Fatalf("expected delayed project ranked first, got %+v", initial[0])
	}

	// 2. 删除全部示例项目后再次查询，不得重复回填（幂等记账）
	for _, p := range initial {
		if err := uc.DeleteProject(ctx, p.ID, "u-proj-1"); err != nil {
			t.Fatalf("delete sample %s: %v", p.ID, err)
		}
	}
	afterDelete, err := uc.ListProjects(ctx, "u-proj-1", "ws-1", office.OfficeProjectFilter{}, 50)
	if err != nil || len(afterDelete) != 0 {
		t.Fatalf("deleted samples must not resurrect: len=%d err=%v", len(afterDelete), err)
	}

	// 3. 新建正式项目 + 里程碑 + 关联任务 -> 进度自动汇总、阶段流转、删项目解绑任务不删任务
	target := time.Now().UTC().Add(10 * 24 * time.Hour)
	created, err := uc.CreateProject(ctx, "u-proj-1", "ws-1", office.NewOfficeProjectInput{
		Code:        "nt-01",
		Name:        "曜石风控引擎二期",
		Category:    office.ProjectCategoryProductRD,
		Stage:       office.ProjectStagePlanning,
		Health:      office.ProjectHealthOnTrack,
		Priority:    office.ProjectPriorityHigh,
		CompanyID:   "comp-1",
		CompanyName: "量化科技公司",
		TargetDate:  &target,
		Milestones: []office.NewProjectMilestoneInput{
			{Title: "回测基准冻结", Done: true},
			{Title: "实盘影子对账", Done: false},
		},
	})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	if created.Code != "NT-01" || len(created.Milestones) != 2 || created.MilestoneDone != 1 {
		t.Fatalf("created project mismatch: %+v", created)
	}

	boardRows, err = uc.ListProjects(ctx, "u-proj-1", "ws-1", boardFilter, 50)
	if err != nil || len(boardRows) != 1 || boardRows[0].ID != created.ID {
		t.Fatalf("board must include the assigned project: rows=%v err=%v", boardRows, err)
	}
	boardRows, err = uc.ListProjects(ctx, "u-proj-1", "ws-2", boardFilter, 50)
	if err != nil || len(boardRows) != 0 {
		t.Fatalf("board must isolate workspaces: len=%d err=%v", len(boardRows), err)
	}

	// 属主隔离：其他用户不可读写
	if _, err := uc.GetProject(ctx, created.ID, "u-other"); !errors.Is(err, office.ErrOfficeProjectNotFound) {
		t.Fatalf("cross-user access must return not found, got %v", err)
	}

	// 关联两条任务（1 完成 + 1 待办 -> 里程碑 1/2 + 任务 1/2 = 2/4 = 50%）
	tk1, err := uc.CreateTask(ctx, "u-proj-1", "ws-1", office.NewOfficeTaskInput{
		Title: "编写影子对账脚本", ProjectID: created.ID,
	})
	if err != nil {
		t.Fatalf("create linked task 1: %v", err)
	}
	if _, err := uc.SetTaskStatus(ctx, tk1.ID, "u-proj-1", office.OfficeTaskDone); err != nil {
		t.Fatalf("complete task 1: %v", err)
	}
	tk2, err := uc.CreateTask(ctx, "u-proj-1", "ws-1", office.NewOfficeTaskInput{
		Title: "接入告警网关", ProjectID: created.ID,
	})
	if err != nil {
		t.Fatalf("create linked task 2: %v", err)
	}

	reloaded, err := uc.GetProject(ctx, created.ID, "u-proj-1")
	if err != nil {
		t.Fatalf("reload project: %v", err)
	}
	if reloaded.TaskTotal != 2 || reloaded.TaskDone != 1 || reloaded.EffectiveProgress != 50 {
		t.Fatalf("expected task 1/2 & progress 50%%, got total=%d done=%d pct=%d", reloaded.TaskTotal, reloaded.TaskDone, reloaded.EffectiveProgress)
	}

	// 按 project_id 查任务
	projTasks, err := uc.ListTasks(ctx, "u-proj-1", "active", "", 20, created.ID)
	if err != nil || len(projTasks) != 1 || projTasks[0].ID != tk2.ID {
		t.Fatalf("filter active tasks by project_id: %+v err=%v", projTasks, err)
	}

	// 快捷流转到待验收 -> 已完成（自动写入 CompletedAt）
	doneProj, err := uc.SetProjectStage(ctx, created.ID, "u-proj-1", office.SetOfficeProjectStageInput{
		Stage: office.ProjectStageCompleted,
	})
	if err != nil || doneProj.CompletedAt == nil || doneProj.EffectiveProgress != 100 {
		t.Fatalf("complete project failed: %+v err=%v", doneProj, err)
	}

	// 删除项目后，任务保留且 project_id 被清空
	if err := uc.DeleteProject(ctx, created.ID, "u-proj-1"); err != nil {
		t.Fatalf("delete created project: %v", err)
	}
	remainTask, err := uc.GetTask(ctx, tk2.ID, "u-proj-1")
	if err != nil || remainTask.ProjectID != "" {
		t.Fatalf("expected linked task preserved with empty project_id, got %+v err=%v", remainTask, err)
	}
}
