import { describe, expect, it } from 'vitest';
import type { OfficeProjectRow, OfficeTaskRow } from '../../office/types';
import type { ModelUsageOverview } from '../../usage/types';
import {
  buildEnterpriseSignals,
  buildPersonalActions,
  computeProjectVariance,
  groupCompanyProjects,
  summarizeCompanies,
  summarizeDepartmentWorkloads,
} from '../commandFacts';
import { buildBoard, type OrgTreeInput } from '../tree';

const now = new Date('2026-12-10T10:00:00Z');

function makeProject(overrides: Partial<OfficeProjectRow> = {}): OfficeProjectRow {
  return {
    id: 'p1',
    code: 'PRJ-01',
    name: '核心引擎重构',
    category: 'product_rd',
    stage: 'active',
    health: 'on_track',
    effective_health: 'on_track',
    overdue_days: 0,
    priority: 'normal',
    goal: '',
    risk_note: '',
    company_id: 'co-game',
    company_name: '游戏开发公司',
    owner_kind: 'me',
    owner_id: '',
    owner_name: '',
    coding_project_name: '',
    repo_path: '',
    progress_pct: 50,
    effective_progress_pct: 50,
    start_date: '2026-12-01',
    target_date: '2026-12-20',
    completed_at: '',
    task_total: 10,
    task_done: 5,
    task_doing: 2,
    milestone_total: 4,
    milestone_done: 2,
    milestones: [],
    created_at: '2026-12-01T00:00:00Z',
    updated_at: '2026-12-10T00:00:00Z',
    ...overrides,
  };
}

function makeTask(overrides: Partial<OfficeTaskRow> = {}): OfficeTaskRow {
  return {
    id: 't1',
    title: '审核年度预算',
    body: '',
    source: 'manual',
    source_ref: '',
    status: 'open',
    assignee_kind: '',
    assignee_id: '',
    assignee_name: '',
    session_id: '',
    due_at: '',
    file_count: 0,
    created_at: '2026-12-08T00:00:00Z',
    updated_at: '2026-12-09T00:00:00Z',
    ...overrides,
  };
}

const node = (id: string, level: string, children: OrgTreeInput[] = []): OrgTreeInput => ({
  node: { id, name: id, level, enabled: true },
  children,
});

describe('commandFacts（五视角经营与智能诊断数据引擎）', () => {
  it('computeProjectVariance 计算排期理论进度与滞后阻塞状态', () => {
    const onTrack = computeProjectVariance(
      makeProject({ start_date: '2026-12-01', target_date: '2026-12-20', effective_progress_pct: 55 }),
      now,
    );
    expect(onTrack.expected_pct).not.toBeNull();
    expect(onTrack.deviation_pct).toBeGreaterThanOrEqual(5);
    expect(onTrack.is_blocked).toBe(false);

    const lagging = computeProjectVariance(
      makeProject({
        id: 'p2',
        start_date: '2026-12-01',
        target_date: '2026-12-12',
        effective_progress_pct: 20,
      }),
      now,
    );
    expect(lagging.deviation_pct).toBeLessThanOrEqual(-15);
    expect(lagging.is_blocked).toBe(true);
  });

  it('groupCompanyProjects 与 summarizeCompanies 汇总子公司项目进度与成本占比', () => {
    const board = buildBoard({
      orgTree: [
        node('co-game', 'company', [node('dept-art', 'department', [node('pos-ta', 'position')])]),
        node('co-med', 'company', [node('dept-lab', 'department', [node('pos-res', 'position')])]),
      ],
      agents: [
        { id: 'a1', agent_key: 'k1', display_name: 'TA', taxonomy_position_id: 'pos-ta' },
        { id: 'a2', agent_key: 'k2', display_name: '研究员', taxonomy_position_id: 'pos-res' },
      ],
      inbox: [],
      inboxTotal: 0,
      work: [],
      cron: [],
      usage: [
        { agentId: 'a1', calls: 10, tokens: 5000, costMicro: 800_000 },
        { agentId: 'a2', calls: 5, tokens: 2000, costMicro: 200_000 },
      ],
      now,
    });

    const rows = [
      computeProjectVariance(
        makeProject({ id: 'p-delay', company_id: 'co-game', effective_health: 'delayed', overdue_days: 3, effective_progress_pct: 40 }),
        now,
      ),
      computeProjectVariance(
        makeProject({ id: 'p-ok', company_id: 'co-game', effective_health: 'on_track', effective_progress_pct: 80 }),
        now,
      ),
      computeProjectVariance(
        makeProject({
          id: 'p-done',
          company_id: 'co-game',
          stage: 'completed',
          completed_at: '2026-12-05T08:00:00Z',
          effective_progress_pct: 100,
        }),
        now,
      ),
    ];

    const grouped = groupCompanyProjects(rows);
    expect(grouped?.get('co-game')?.map((p) => p.id)).toEqual(['p-delay', 'p-ok', 'p-done']);

    const summaries = summarizeCompanies(board, grouped, now);
    const game = summaries.get('co-game')!;
    expect(game.projectTotal).toBe(3);
    expect(game.projectRisk).toBe(1);
    expect(game.projectDoneMonth).toBe(1);
    expect(game.avgProgressPct).toBe(60);
    expect(game.costSharePct).toBe(80);
  });

  it('summarizeDepartmentWorkloads 按阻塞 > 繁忙 > 正常 > 空闲排序部门负载', () => {
    const board = buildBoard({
      orgTree: [
        node('co-1', 'company', [
          node('dept-idle', 'department', [node('p1', 'position')]),
          node('dept-blocked', 'department', [node('p2', 'position')]),
          node('dept-busy', 'department', [node('p3', 'position')]),
        ]),
      ],
      agents: [
        { id: 'a1', agent_key: 'k1', display_name: 'A1', taxonomy_position_id: 'p1' },
        { id: 'a2', agent_key: 'k2', display_name: 'A2', taxonomy_position_id: 'p2' },
        { id: 'a3', agent_key: 'k3', display_name: 'A3', taxonomy_position_id: 'p3' },
      ],
      inbox: [{ id: 'in1', title: '审批预算', agent_key: 'k3', due_at: '', risk_level: 'normal' }],
      inboxTotal: 1,
      work: [{ id: 'w1', title: '构建卡住', assignee_kind: 'agent', assignee_id: 'a2', state: 'stuck', at: '', to: '/tasks' }],
      cron: [],
      usage: [],
      now,
    });

    const depts = summarizeDepartmentWorkloads(board);
    expect(depts.map((d) => `${d.deptId}:${d.loadLevel}`)).toEqual([
      'dept-blocked:blocked',
      'dept-busy:busy',
      'dept-idle:idle',
    ]);
  });

  it('buildPersonalActions 合并待拍板、待验收与本人待办，按逾期与优先级排序', () => {
    const actions = buildPersonalActions({
      waiting: [
        {
          id: 'w-normal',
          title: '常规采购审批',
          at: '2026-12-18T00:00:00Z',
          company: '医疗公司',
          department: '财务部',
        },
      ],
      review: [
        {
          id: 'r-1',
          title: '接口重构待验收',
          at: '2026-12-10T08:00:00Z',
          company: '游戏公司',
          department: '引擎部',
        },
      ],
      personalTasks: [
        makeTask({ id: 't-overdue', title: '逾期合同签署', due_at: '2026-12-08T00:00:00Z' }),
        makeTask({ id: 't-delegated', title: '已派给 AI 的任务', assignee_kind: 'agent' }),
      ],
      now,
    });

    expect(actions.map((a) => a.id)).toEqual(['todo:t-overdue', 'rev:r-1', 'wait:w-normal']);
    expect(actions[0]?.overdue).toBe(true);
    expect(actions[0]?.priority).toBe('urgent');
  });

  it('buildEnterpriseSignals 汇总延期项目、预算高位与模型失败风险（不含虚构信号）', () => {
    const board = buildBoard({
      orgTree: [node('co-1', 'company', [node('dept-1', 'department', [node('p1', 'position')])])],
      agents: [
        {
          id: 'a1',
          agent_key: 'k1',
          display_name: 'A1',
          taxonomy_position_id: 'p1',
          last_run_status: 'failed',
          last_run_at: '2026-12-10T09:00:00Z',
        },
      ],
      inbox: [],
      inboxTotal: 0,
      work: [],
      cron: [],
      usage: [],
      now,
    });
    const delayedProject = computeProjectVariance(
      makeProject({ id: 'p-red', effective_health: 'delayed', overdue_days: 4 }),
      now,
    );
    const telemetry = {
      today: {
        call_count: 40,
        success_count: 34,
        failed_count: 6,
        success_rate: 0.85,
        total_tokens: 120_000,
        input_tokens: 80_000,
        output_tokens: 40_000,
        cached_tokens: 0,
        total_cost_micro_usd: 900_000,
        avg_latency_ms: 820,
      },
      month: {
        call_count: 400,
        success_count: 390,
        failed_count: 10,
        success_rate: 0.975,
        total_tokens: 1_200_000,
        input_tokens: 800_000,
        output_tokens: 400_000,
        cached_tokens: 0,
        total_cost_micro_usd: 9_600_000,
        avg_latency_ms: 750,
      },
      trends: [],
      inefficient_models: [],
      quota_dashboard: {
        month: '2026-12',
        total_spent_micro_usd: 9_600_000,
        total_cap_micro_usd: 10_000_000,
        providers: [],
      },
    } as unknown as ModelUsageOverview;

    const signals = buildEnterpriseSignals({
      board,
      projects: [delayedProject],
      telemetry,
      labels: {
        projectDelayed: (name, days) => `${name} 逾期 ${days} 天`,
        projectAtRisk: (name) => `${name} 有风险`,
        agentFailed: (co, dept, n) => `${co}·${dept} 失败 ${n}`,
        budgetHigh: (pct) => `预算 ${pct}%`,
        modelFailures: (n) => `调用失败 ${n}`,
        gmAttention: (co, text) => `${co}: ${text}`,
      },
    });

    expect(signals.map((s) => s.kind)).toEqual(['project', 'agent', 'budget', 'ai']);
    expect(signals.every((s) => s.level === 'red')).toBe(true);
  });
});
