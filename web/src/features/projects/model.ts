import type {
  OfficeProjectCategory,
  OfficeProjectHealth,
  OfficeProjectPriority,
  OfficeProjectRow,
  OfficeProjectStage,
  OfficeTaskRow,
} from '../office/types';

/** 生命周期五阶段（维度一） */
export const PROJECT_STAGES: readonly OfficeProjectStage[] = [
  'planning',
  'active',
  'review',
  'paused',
  'completed',
] as const;

/** 独立健康度三态（维度二） */
export const PROJECT_HEALTHS: readonly OfficeProjectHealth[] = ['on_track', 'at_risk', 'delayed'] as const;

export const PROJECT_CATEGORIES: readonly OfficeProjectCategory[] = [
  'product_rd',
  'business_ops',
  'infra_internal',
] as const;

export const PROJECT_PRIORITIES: readonly OfficeProjectPriority[] = ['urgent', 'high', 'normal'] as const;

export const DAY_MS = 24 * 60 * 60 * 1000;

export function dayFloorLocal(d: Date): number {
  return new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
}

export function toDateInputValue(iso: string): string {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

export function dateInputToIso(dateStr: string): string {
  if (!dateStr) return '';
  const [y, m, d] = dateStr.split('-').map(Number);
  if (!y || !m || !d) return '';
  return new Date(y, m - 1, d, 18, 0, 0, 0).toISOString();
}

export function formatShortDate(iso: string): string {
  if (!iso) return '—';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '—';
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

/**
 * 前端实时重算有效健康度、逾期天数与客观进度（与后端 EvaluateProjectMetrics 规则严格一致，
 * 确保跨零点或本地乐观勾选任务/里程碑时即时响应）。
 */
export function evaluateProjectView(raw: OfficeProjectRow, now = new Date()): OfficeProjectRow {
  const msTotal = raw.milestones?.length ?? raw.milestone_total ?? 0;
  const msDone = raw.milestones?.length ? raw.milestones.filter((m) => m.done).length : (raw.milestone_done ?? 0);

  const totalUnits = raw.task_total + msTotal;
  const doneUnits = raw.task_done + msDone;
  let effectiveProgress = Math.max(0, Math.min(100, raw.progress_pct));
  if (raw.stage === 'completed') {
    effectiveProgress = 100;
  } else if (totalUnits > 0) {
    const pct = Math.round((doneUnits * 100) / totalUnits);
    effectiveProgress = doneUnits === 0 && raw.progress_pct > 0 ? Math.max(0, Math.min(100, raw.progress_pct)) : pct;
  }

  if (raw.stage === 'completed') {
    return {
      ...raw,
      milestone_total: msTotal,
      milestone_done: msDone,
      effective_progress_pct: 100,
      effective_health: 'on_track',
      overdue_days: 0,
    };
  }

  if (raw.stage === 'paused') {
    return {
      ...raw,
      milestone_total: msTotal,
      milestone_done: msDone,
      effective_progress_pct: effectiveProgress,
      effective_health: raw.health === 'at_risk' || raw.health === 'delayed' ? raw.health : 'on_track',
      overdue_days: 0,
    };
  }

  const today = dayFloorLocal(now);
  let overdueDays = 0;
  let daysLeft: number | null = null;
  if (raw.target_date) {
    const td = new Date(raw.target_date);
    if (!Number.isNaN(td.getTime())) {
      const targetDay = dayFloorLocal(td);
      const diff = Math.round((targetDay - today) / DAY_MS);
      daysLeft = diff;
      if (diff < 0) overdueDays = Math.abs(diff);
    }
  }

  let hasOverdueMilestone = false;
  for (const m of raw.milestones ?? []) {
    if (!m.done && m.target_date) {
      const md = new Date(m.target_date);
      if (!Number.isNaN(md.getTime())) {
        const diff = Math.round((dayFloorLocal(md) - today) / DAY_MS);
        if (diff < 0) {
          hasOverdueMilestone = true;
          if (overdueDays === 0) overdueDays = Math.abs(diff);
        }
      }
    }
  }

  let effectiveHealth: OfficeProjectHealth = 'on_track';
  if (overdueDays > 0 || hasOverdueMilestone || raw.health === 'delayed') {
    effectiveHealth = 'delayed';
  } else if (raw.health === 'at_risk') {
    effectiveHealth = 'at_risk';
  } else if (daysLeft !== null && daysLeft <= 3 && effectiveProgress < 70) {
    effectiveHealth = 'at_risk';
  }

  return {
    ...raw,
    milestone_total: msTotal,
    milestone_done: msDone,
    effective_progress_pct: effectiveProgress,
    effective_health: effectiveHealth,
    overdue_days: overdueDays,
  };
}

export type ProjectSummaryCounts = {
  total: number;
  planning: number;
  active: number;
  review: number;
  paused: number;
  completed: number;
  delayed: number;
  atRisk: number;
  onTrack: number;
};

export function summarizeProjects(projects: readonly OfficeProjectRow[]): ProjectSummaryCounts {
  const counts: ProjectSummaryCounts = {
    total: projects.length,
    planning: 0,
    active: 0,
    review: 0,
    paused: 0,
    completed: 0,
    delayed: 0,
    atRisk: 0,
    onTrack: 0,
  };
  for (const p of projects) {
    counts[p.stage] += 1;
    if (p.stage !== 'completed') {
      if (p.effective_health === 'delayed') counts.delayed += 1;
      else if (p.effective_health === 'at_risk') counts.atRisk += 1;
      else counts.onTrack += 1;
    } else {
      counts.onTrack += 1;
    }
  }
  return counts;
}

/** 匹配归属该项目的任务：优先正式 project_id 外键，兼容历史 `[项目名]` 前缀任务 */
export function filterTasksForProject(project: OfficeProjectRow, tasks: readonly OfficeTaskRow[]): OfficeTaskRow[] {
  const tag = `[${project.name}]`.toLowerCase();
  return tasks.filter((tk) => {
    if (tk.project_id && tk.project_id === project.id) return true;
    if (!tk.project_id && project.name && tk.title.toLowerCase().includes(tag)) return true;
    return false;
  });
}

/** 计算排期剩余天数（正数=剩余，0=今日截止，负数=逾期，null=未设交付日） */
export function daysUntilTarget(targetIso: string, now = new Date()): number | null {
  if (!targetIso) return null;
  const td = new Date(targetIso);
  if (Number.isNaN(td.getTime())) return null;
  return Math.round((dayFloorLocal(td) - dayFloorLocal(now)) / DAY_MS);
}
