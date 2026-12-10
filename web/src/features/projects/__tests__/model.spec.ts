import { describe, expect, it } from 'vitest';
import type { OfficeProjectRow, OfficeTaskRow } from '../../office/types';
import { evaluateProjectView, filterTasksForProject, summarizeProjects } from '../model';

function makeProject(overrides: Partial<OfficeProjectRow> = {}): OfficeProjectRow {
  return {
    id: 'prj_1',
    code: 'CCGS-M2',
    name: '大荒志核心战斗原型 M2',
    category: 'product_rd',
    stage: 'active',
    health: 'on_track',
    effective_health: 'on_track',
    overdue_days: 0,
    priority: 'high',
    goal: '完成战斗 Demo',
    risk_note: '',
    company_id: 'comp_1',
    company_name: '游戏开发公司',
    owner_kind: 'me',
    owner_id: '',
    owner_name: '我',
    coding_project_name: '',
    repo_path: '',
    progress_pct: 20,
    effective_progress_pct: 20,
    start_date: '2026-11-20T10:00:00Z',
    target_date: '2026-12-25T18:00:00Z',
    completed_at: '',
    task_total: 0,
    task_done: 0,
    task_doing: 0,
    milestone_total: 0,
    milestone_done: 0,
    milestones: [],
    created_at: '2026-11-20T10:00:00Z',
    updated_at: '2026-12-09T10:00:00Z',
    ...overrides,
  };
}

describe('projects dual-dimension stage & health model', () => {
  const now = new Date('2026-12-09T12:00:00');

  it('auto-upgrades active project past target_date to delayed with exact overdue days', () => {
    const proj = evaluateProjectView(
      makeProject({
        stage: 'active',
        health: 'on_track',
        target_date: '2026-12-05T18:00:00',
        task_total: 4,
        task_done: 1,
      }),
      now,
    );
    expect(proj.effective_health).toBe('delayed');
    expect(proj.overdue_days).toBe(4);
    expect(proj.effective_progress_pct).toBe(25);
  });

  it('freezes auto-overdue alarm when project stage is paused', () => {
    const proj = evaluateProjectView(
      makeProject({
        stage: 'paused',
        health: 'on_track',
        target_date: '2026-12-01T18:00:00',
      }),
      now,
    );
    expect(proj.effective_health).toBe('on_track');
    expect(proj.overdue_days).toBe(0);
  });

  it('flags imminent project (<=3d left and <70% progress) as at_risk', () => {
    const proj = evaluateProjectView(
      makeProject({
        stage: 'active',
        health: 'on_track',
        target_date: '2026-12-11T18:00:00',
        progress_pct: 40,
      }),
      now,
    );
    expect(proj.effective_health).toBe('at_risk');
  });

  it('computes 100% progress and on_track health for completed projects', () => {
    const proj = evaluateProjectView(
      makeProject({
        stage: 'completed',
        health: 'delayed',
        target_date: '2026-12-01T18:00:00',
      }),
      now,
    );
    expect(proj.effective_progress_pct).toBe(100);
    expect(proj.effective_health).toBe('on_track');
    expect(proj.overdue_days).toBe(0);
  });

  it('summarizes 5 stages and 3 health counts accurately', () => {
    const list = [
      evaluateProjectView(makeProject({ id: 'p1', stage: 'active', target_date: '2026-12-05T18:00:00' }), now),
      evaluateProjectView(makeProject({ id: 'p2', stage: 'active', target_date: '2026-12-25T18:00:00' }), now),
      evaluateProjectView(makeProject({ id: 'p3', stage: 'planning', health: 'at_risk' }), now),
      evaluateProjectView(makeProject({ id: 'p4', stage: 'completed' }), now),
    ];
    const sum = summarizeProjects(list);
    expect(sum.total).toBe(4);
    expect(sum.active).toBe(2);
    expect(sum.planning).toBe(1);
    expect(sum.completed).toBe(1);
    expect(sum.delayed).toBe(1);
    expect(sum.atRisk).toBe(1);
    expect(sum.onTrack).toBe(2);
  });

  it('matches tasks by formal project_id and legacy [projectName] prefix', () => {
    const proj = makeProject({ id: 'prj_9', name: '大荒志核心战斗' });
    const tasks: OfficeTaskRow[] = [
      {
        id: 't1',
        title: '技能判定重构',
        body: '',
        source: 'manual',
        source_ref: '',
        status: 'open',
        assignee_kind: '',
        assignee_id: '',
        assignee_name: '',
        session_id: '',
        project_id: 'prj_9',
        due_at: '',
        file_count: 0,
        created_at: '',
        updated_at: '',
      },
      {
        id: 't2',
        title: '[大荒志核心战斗] 旧前缀任务',
        body: '',
        source: 'manual',
        source_ref: '',
        status: 'doing',
        assignee_kind: '',
        assignee_id: '',
        assignee_name: '',
        session_id: '',
        project_id: '',
        due_at: '',
        file_count: 0,
        created_at: '',
        updated_at: '',
      },
      {
        id: 't3',
        title: '无关任务',
        body: '',
        source: 'manual',
        source_ref: '',
        status: 'open',
        assignee_kind: '',
        assignee_id: '',
        assignee_name: '',
        session_id: '',
        project_id: 'prj_other',
        due_at: '',
        file_count: 0,
        created_at: '',
        updated_at: '',
      },
    ];
    expect(filterTasksForProject(proj, tasks).map((t) => t.id)).toEqual(['t1', 't2']);
  });
});
