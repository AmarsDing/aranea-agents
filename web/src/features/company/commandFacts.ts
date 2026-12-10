import type { RouteLocationRaw } from 'vue-router';
import type { OfficeProjectRow, OfficeTaskRow } from '../office/types';
import type { ModelUsageOverview } from '../usage/types';
import type { Board, CompanyNode, DeptNode } from './tree';

/**
 * Aranea 企业级智能业务指挥中心 · 五维角色视角与数据聚合模型
 *
 * 同时回答五个核心角色问题：
 *   - executive (老板)：整体经营状况、项目产出、成本与预算、各子公司运行
 *   - manager   (管理者)：部门工作负载、项目进度、人员效率、交付质量
 *   - personal  (普通用户)：我的待办、待审批、任务优先级、截止日期
 *   - project   (项目负责人)：项目健康度、进度偏差、资源占用、风险与阻塞
 *   - ai        (AI 系统)：Token 消耗、AI 任务执行、智能体状态、异常与执行效率
 */
export type CommandPerspective = 'all' | 'executive' | 'manager' | 'personal' | 'project' | 'ai';

export const COMMAND_PERSPECTIVES: readonly {
  id: CommandPerspective;
  icon: string;
  tone: 'accent' | 'run' | 'warn' | 'success' | 'ai';
}[] = [
  { id: 'all', icon: 'space_dashboard', tone: 'accent' },
  { id: 'executive', icon: 'account_balance', tone: 'accent' },
  { id: 'manager', icon: 'groups', tone: 'run' },
  { id: 'personal', icon: 'assignment_ind', tone: 'warn' },
  { id: 'project', icon: 'view_timeline', tone: 'success' },
  { id: 'ai', icon: 'auto_awesome', tone: 'ai' },
];

export interface ProjectVarianceRow extends OfficeProjectRow {
  /** 按起止排期推算的今日理论时间进度（0–100）；未设起止日期时为 null */
  expected_pct: number | null;
  /** 实际有效进度 - 理论时间进度（负数代表进度滞后，正数代表超前）；已完成或无排期为 null */
  deviation_pct: number | null;
  /** 是否存在健康异常、逾期、显著滞后（<=-15%）或风险备注 */
  is_blocked: boolean;
}

export interface CompanyOperatingSummary {
  companyId: string;
  projectTotal: number;
  projectActive: number;
  projectRisk: number;
  projectDoneMonth: number;
  avgProgressPct: number | null;
  utilizationPct: number;
  costSharePct: number;
  inFlightCount: number;
  unreadGmReport: boolean;
}

export interface DeptWorkloadSummary {
  companyId: string;
  companyName: string;
  deptId: string;
  deptName: string;
  activeToday: number;
  agentCount: number;
  positions: number;
  emptyPositions: number;
  inFlight: number;
  waiting: number;
  stuck: number;
  failed: number;
  utilizationPct: number;
  qualityPct: number | null;
  loadLevel: 'blocked' | 'busy' | 'normal' | 'idle';
}

export type PersonalActionKind = 'approval' | 'review' | 'todo';
export type PersonalPriority = 'urgent' | 'high' | 'normal';

export interface PersonalActionRow {
  id: string;
  rawId: string;
  kind: PersonalActionKind;
  priority: PersonalPriority;
  title: string;
  subtitle: string;
  dueAt: string;
  overdue: boolean;
  lane?: 'waiting' | 'review';
  to?: RouteLocationRaw;
}

export type CommandSignalKind = 'project' | 'stuck' | 'agent' | 'budget' | 'ai' | 'gm';

export interface CommandSignal {
  id: string;
  kind: CommandSignalKind;
  level: 'red' | 'yellow';
  title: string;
  detail: string;
  companyId?: string;
  deptId?: string;
  nodeSelector?: string;
  projectId?: string;
  lane?: 'waiting' | 'stuck' | 'review';
  to?: RouteLocationRaw;
}

export interface AiDiagnosticInsight {
  id: string;
  tone: 'ai' | 'warn' | 'danger' | 'success' | 'accent';
  icon: string;
  title: string;
  metric?: string;
  to?: RouteLocationRaw;
  nodeSelector?: string;
  lane?: 'waiting' | 'stuck' | 'review';
}

const DAY_MS = 86_400_000;

/** 计算单个项目的时间进度与进度偏差（Schedule Variance）。 */
export function computeProjectVariance(project: OfficeProjectRow, now: Date): ProjectVarianceRow {
  const startMs = Date.parse(project.start_date);
  const targetMs = Date.parse(project.target_date);
  const nowMs = now.getTime();
  let expectedPct: number | null = null;
  let deviationPct: number | null = null;

  if (Number.isFinite(startMs) && Number.isFinite(targetMs) && targetMs >= startMs) {
    const span = Math.max(DAY_MS, targetMs - startMs + DAY_MS);
    const elapsed = Math.min(span, Math.max(0, nowMs - startMs));
    expectedPct = Math.round((elapsed / span) * 100);
    if (project.stage !== 'completed' && project.stage !== 'paused') {
      deviationPct = Math.round(project.effective_progress_pct - expectedPct);
    }
  }

  const isBlocked =
    project.stage !== 'completed' &&
    (project.effective_health !== 'on_track' ||
      project.overdue_days > 0 ||
      (deviationPct !== null && deviationPct <= -15) ||
      Boolean(project.risk_note?.trim()));

  return {
    ...project,
    expected_pct: expectedPct,
    deviation_pct: deviationPct,
    is_blocked: isBlocked,
  };
}

/** 按公司归组项目，保留风险与截止期优先级排序。 */
export function groupCompanyProjects(rows: readonly ProjectVarianceRow[] | undefined) {
  if (!rows) return undefined;
  const result = new Map<string, ProjectVarianceRow[]>();
  const rank = (p: ProjectVarianceRow) =>
    p.stage === 'completed'
      ? 4
      : p.effective_health === 'delayed'
        ? 0
        : p.effective_health === 'at_risk'
          ? 1
          : p.is_blocked
            ? 2
            : 3;
  const deadline = (p: ProjectVarianceRow) => Date.parse(p.target_date) || Infinity;
  for (const row of rows) {
    if (!row.company_id) continue;
    const group = result.get(row.company_id) ?? [];
    group.push(row);
    result.set(row.company_id, group);
  }
  for (const group of result.values()) {
    group.sort((a, b) => rank(a) - rank(b) || deadline(a) - deadline(b) || a.name.localeCompare(b.name));
  }
  return result;
}

/** 汇总每家子公司的经营、项目产出、成本占比与活跃率。 */
export function summarizeCompanies(
  board: Board,
  projectsByCompany: ReadonlyMap<string, ProjectVarianceRow[]> | undefined,
  now: Date,
): Map<string, CompanyOperatingSummary> {
  const out = new Map<string, CompanyOperatingSummary>();
  const totalCost = Math.max(0, board.me.costMicro);
  for (const co of board.companies) {
    const list = projectsByCompany?.get(co.id) ?? [];
    const activeList = list.filter((p) => p.stage !== 'completed');
    const doneMonth = list.filter((p) => {
      if (p.stage !== 'completed') return false;
      const t = Date.parse(p.completed_at);
      if (!Number.isFinite(t)) return false;
      const d = new Date(t);
      return d.getFullYear() === now.getFullYear() && d.getMonth() === now.getMonth();
    }).length;
    const riskCount = activeList.filter((p) => p.effective_health !== 'on_track' || p.is_blocked).length;
    const avgProgressPct = activeList.length
      ? Math.round(activeList.reduce((sum, p) => sum + p.effective_progress_pct, 0) / activeList.length)
      : list.length
        ? 100
        : null;
    out.set(co.id, {
      companyId: co.id,
      projectTotal: list.length,
      projectActive: list.filter((p) => p.stage === 'active' || p.stage === 'review').length,
      projectRisk: riskCount,
      projectDoneMonth: doneMonth,
      avgProgressPct,
      utilizationPct: co.agentCount > 0 ? Math.round((co.activeToday / co.agentCount) * 100) : 0,
      costSharePct: totalCost > 0 ? Math.round((co.costMicro / totalCost) * 100) : 0,
      inFlightCount: co.loop.running + co.loop.review + co.loop.stuck,
      unreadGmReport: Boolean(co.gm?.lastReport && !co.gm.lastReport.acked),
    });
  }
  return out;
}

/** 汇总全部部门的工作负载、人员活跃效率与交付质量，供管理者视角审阅。 */
export function summarizeDepartmentWorkloads(board: Board): DeptWorkloadSummary[] {
  const rows: DeptWorkloadSummary[] = [];
  for (const co of board.companies) {
    for (const dept of co.depts) {
      rows.push(buildDeptWorkload(co, dept));
    }
  }
  const levelRank = { blocked: 0, busy: 1, normal: 2, idle: 3 };
  return rows.sort(
    (a, b) =>
      levelRank[a.loadLevel] - levelRank[b.loadLevel] ||
      b.stuck + b.failed - (a.stuck + a.failed) ||
      b.inFlight + b.waiting - (a.inFlight + a.waiting) ||
      b.utilizationPct - a.utilizationPct,
  );
}

export function buildDeptWorkload(co: CompanyNode, dept: DeptNode): DeptWorkloadSummary {
  const inFlight = dept.loop.running + dept.loop.review + dept.loop.stuck;
  const utilizationPct = dept.agentCount > 0 ? Math.round((dept.activeToday / dept.agentCount) * 100) : 0;
  const qualityPct =
    dept.agentCount > 0 ? Math.max(0, Math.round(((dept.agentCount - dept.failed) / dept.agentCount) * 100)) : null;
  let loadLevel: DeptWorkloadSummary['loadLevel'] = 'idle';
  if (dept.loop.stuck > 0 || dept.failed > 0) loadLevel = 'blocked';
  else if (dept.loop.waiting > 0 || inFlight >= 2 || utilizationPct >= 65) loadLevel = 'busy';
  else if (dept.activeToday > 0 || inFlight > 0) loadLevel = 'normal';

  return {
    companyId: co.id,
    companyName: co.name,
    deptId: dept.id,
    deptName: dept.name,
    activeToday: dept.activeToday,
    agentCount: dept.agentCount,
    positions: dept.positions,
    emptyPositions: dept.emptyPositions,
    inFlight,
    waiting: dept.loop.waiting,
    stuck: dept.loop.stuck,
    failed: dept.failed,
    utilizationPct,
    qualityPct,
    loadLevel,
  };
}

/** 聚合普通用户的统一行动队列：待审批/拍板 + 待验收 + 本人待办任务（按紧急度与截止日排序）。 */
export function buildPersonalActions(input: {
  waiting: readonly {
    id: string;
    title: string;
    at: string;
    hot?: boolean;
    agent?: string;
    company: string;
    department: string;
  }[];
  review: readonly {
    id: string;
    title: string;
    at: string;
    agent?: string;
    company: string;
    department: string;
  }[];
  personalTasks: readonly OfficeTaskRow[];
  now: Date;
}): PersonalActionRow[] {
  const nowMs = input.now.getTime();
  const soonCutoff = nowMs + 2 * DAY_MS;
  const rows: PersonalActionRow[] = [];

  for (const item of input.waiting) {
    const dueMs = Date.parse(item.at);
    const overdue = Number.isFinite(dueMs) && dueMs < nowMs;
    const priority: PersonalPriority = item.hot || overdue ? 'urgent' : Number.isFinite(dueMs) && dueMs <= soonCutoff ? 'high' : 'normal';
    rows.push({
      id: `wait:${item.id}`,
      rawId: item.id,
      kind: 'approval',
      priority,
      title: item.title,
      subtitle: item.agent || `${item.company} · ${item.department}`,
      dueAt: item.at,
      overdue,
      lane: 'waiting',
    });
  }

  for (const item of input.review) {
    rows.push({
      id: `rev:${item.id}`,
      rawId: item.id,
      kind: 'review',
      priority: 'high',
      title: item.title,
      subtitle: item.agent || `${item.company} · ${item.department}`,
      dueAt: item.at,
      overdue: false,
      lane: 'review',
    });
  }

  for (const task of input.personalTasks) {
    if (task.status === 'done' || task.assignee_kind) continue;
    const dueMs = Date.parse(task.due_at);
    const overdue = Number.isFinite(dueMs) && dueMs < nowMs;
    const dueSoon = Number.isFinite(dueMs) && dueMs <= soonCutoff;
    const priority: PersonalPriority = overdue ? 'urgent' : dueSoon || task.status === 'doing' ? 'high' : 'normal';
    rows.push({
      id: `todo:${task.id}`,
      rawId: task.id,
      kind: 'todo',
      priority,
      title: task.title,
      subtitle: task.status === 'doing' ? 'doing' : 'open',
      dueAt: task.due_at || task.updated_at,
      overdue,
      to: { name: 'tasks', query: { focus: task.id } },
    });
  }

  const prioOrder: Record<PersonalPriority, number> = { urgent: 0, high: 1, normal: 2 };
  const kindOrder: Record<PersonalActionKind, number> = { approval: 0, review: 1, todo: 2 };
  return rows.sort((a, b) => {
    if (a.overdue !== b.overdue) return a.overdue ? -1 : 1;
    if (prioOrder[a.priority] !== prioOrder[b.priority]) return prioOrder[a.priority] - prioOrder[b.priority];
    if (kindOrder[a.kind] !== kindOrder[b.kind]) return kindOrder[a.kind] - kindOrder[b.kind];
    const da = Date.parse(a.dueAt) || Infinity;
    const db = Date.parse(b.dueAt) || Infinity;
    return da - db;
  });
}

/** 基于真实项目、组织执行态与 AI 遥测生成统一企业风险信号（不含任何虚构或电商演示信号）。 */
export function buildEnterpriseSignals(input: {
  board: Board;
  projects: readonly ProjectVarianceRow[];
  telemetry?: ModelUsageOverview;
  labels: {
    projectDelayed: (name: string, days: number) => string;
    projectAtRisk: (name: string, dev: number | null) => string;
    agentFailed: (company: string, dept: string, count: number) => string;
    budgetHigh: (pct: number) => string;
    modelFailures: (count: number) => string;
    gmAttention: (company: string, text: string) => string;
  };
}): CommandSignal[] {
  const out: CommandSignal[] = [];

  // 1. 项目延期与进度风险
  for (const p of input.projects) {
    if (p.stage === 'completed') continue;
    if (p.effective_health === 'delayed') {
      out.push({
        id: `prj-delay:${p.id}`,
        kind: 'project',
        level: 'red',
        title: input.labels.projectDelayed(p.name, p.overdue_days),
        detail: p.risk_note || p.company_name || p.code,
        companyId: p.company_id || undefined,
        projectId: p.id,
        to: { name: 'projects', query: { project: p.id } },
      });
    } else if (p.effective_health === 'at_risk' || (p.deviation_pct !== null && p.deviation_pct <= -20)) {
      out.push({
        id: `prj-risk:${p.id}`,
        kind: 'project',
        level: 'yellow',
        title: input.labels.projectAtRisk(p.name, p.deviation_pct),
        detail: p.risk_note || p.company_name || p.code,
        companyId: p.company_id || undefined,
        projectId: p.id,
        to: { name: 'projects', query: { project: p.id } },
      });
    }
  }

  // 2. 部门智能体运行失败
  for (const co of input.board.companies) {
    for (const dept of co.depts) {
      if (dept.failed > 0) {
        out.push({
          id: `dept-fail:${co.id}:${dept.id}`,
          kind: 'agent',
          level: 'red',
          title: input.labels.agentFailed(co.name, dept.name, dept.failed),
          detail: `${co.name} · ${dept.name}`,
          companyId: co.id,
          deptId: dept.id,
          nodeSelector: `dept:${co.id}:${dept.id}`,
        });
      }
    }
    if (co.gm?.lastReport && !co.gm.lastReport.acked && co.state === 'attention') {
      out.push({
        id: `gm:${co.id}`,
        kind: 'gm',
        level: 'yellow',
        title: input.labels.gmAttention(co.name, co.gm.lastReport.conclusion),
        detail: co.name,
        companyId: co.id,
        nodeSelector: `co:${co.id}`,
      });
    }
  }

  // 3. AI 月度预算水位与模型失败率
  const quota = input.telemetry?.quota_dashboard;
  if (quota && quota.total_cap_micro_usd > 0) {
    const ratio = (quota.total_spent_micro_usd / quota.total_cap_micro_usd) * 100;
    if (ratio >= 80) {
      out.push({
        id: 'ai-budget-high',
        kind: 'budget',
        level: ratio >= 95 ? 'red' : 'yellow',
        title: input.labels.budgetHigh(Math.round(ratio)),
        detail: 'quota',
        to: { name: 'usage-events' },
      });
    }
  }

  const failedCalls = input.telemetry?.today.failed_count ?? 0;
  if (failedCalls > 0) {
    out.push({
      id: 'ai-call-failures',
      kind: 'ai',
      level: failedCalls >= 5 ? 'red' : 'yellow',
      title: input.labels.modelFailures(failedCalls),
      detail: 'usage',
      to: { name: 'usage-events', query: { status: 'failed', range: 'today' } },
    });
  }

  return out.sort((a, b) => Number(b.level === 'red') - Number(a.level === 'red'));
}
