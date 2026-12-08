/**
 * 定时任务页的统一列表：平台定时任务（cron_task）+ 运行台自动化（fleet automation）。
 * 纯函数，无网络；页面按 state / kind / 关键字筛。
 */
import type { Agent } from '../agents/types';
import type { Team } from '../teams/types';
import type { CronTaskConfig, CronTaskMetadata, CronTaskRow } from './types';
import type { FleetAutomation, FleetProject } from './types';
import { i18n } from '../../i18n';
import {
  cronSystemTargetLabel,
  cronTargetKind,
  describeCronSchedule,
  describeFleetSchedule,
  parseCronJSON,
} from '../../components/cron/cronTaskUtils';

export type ScheduleState = 'active' | 'paused' | 'dead';
/** 上次结果的统一口径：success / failure / skipped / running / ''（没跑过）。 */
export type ScheduleOutcome = 'success' | 'failure' | 'skipped' | 'running' | '';

export interface ScheduleItem {
  key: string; // cron:<id> | fleet:<id>
  kind: 'cron' | 'fleet';
  id: string;
  name: string;
  sub: string; // Agent 模型 / 运行台项目名
  schedule: string; // 人话计划
  target: string; // Agent: xx / Team: xx / 系统 · xx / claude · 项目
  agent: Agent | null;
  state: ScheduleState;
  enabled: boolean;
  nextRunAt: string;
  lastRunAt: string;
  lastOutcome: ScheduleOutcome;
  lastError: string;
  /** 连续失败次数（定时任务进死信前的计数）；自动化没有这个概念，恒为 0。 */
  failureCount: number;
  searchText: string;
}

const t = i18n.global.t;

export function scheduleStateLabel(state: ScheduleState): string {
  return t(`scheduling.state.${state}`);
}

function outcomeOf(status: string | undefined): ScheduleOutcome {
  if (!status) return '';
  if (status === 'success') return 'success';
  if (status === 'failure' || status.startsWith('failed')) return 'failure';
  if (status === 'pending' || status === 'started') return 'running';
  if (status.startsWith('skipped')) return 'skipped';
  return '';
}

export function cronTargetLabel(cfg: CronTaskConfig, agentId: string, agents: Agent[], teams: Team[]): string {
  const kind = cronTargetKind(cfg);
  const systemLabel = cronSystemTargetLabel(kind);
  if (systemLabel) return t('scheduling.system.targetLabel', { label: systemLabel });
  if (kind === 'team') {
    const team = teams.find((x) => x.id === cfg.team_id);
    return `Team · ${team?.display_name || team?.team_key || cfg.team_id || t('scheduling.form.noTarget')}`;
  }
  if (!agentId) return `Agent · ${t('scheduling.form.defaultTarget')}`;
  const agent = agents.find((x) => x.id === agentId);
  return `Agent · ${agent?.display_name || agent?.agent_key || agentId}`;
}

export function resolveCronAgent(cfg: CronTaskConfig, agentId: string, agents: Agent[]): Agent | null {
  const kind = cronTargetKind(cfg);
  const agent = agentId
    ? agents.find((x) => x.id === agentId)
    : kind === 'agent'
      ? agents.find((x) => x.is_default)
      : undefined;
  return agent ?? null;
}

export function cronAgentModelLabel(cfg: CronTaskConfig, agentId: string, agents: Agent[]): string {
  const agent = resolveCronAgent(cfg, agentId, agents);
  if (!agent) return '';
  const provider = agent.provider?.trim() || '';
  const model = agent.model?.trim() || '';
  if (provider && model) return `${provider} / ${model}`;
  return model;
}

export function cronItem(row: CronTaskRow, agents: Agent[], teams: Team[]): ScheduleItem {
  const cfg = parseCronJSON<CronTaskConfig>(row.config_json, {});
  const meta = parseCronJSON<CronTaskMetadata>(row.metadata_json, {});
  const state: ScheduleState = row.status === 'dead' ? 'dead' : row.enabled ? 'active' : 'paused';
  const target = cronTargetLabel(cfg, row.agent_id, agents, teams);
  const agent = resolveCronAgent(cfg, row.agent_id, agents);
  const model = cronAgentModelLabel(cfg, row.agent_id, agents);
  const schedule = describeCronSchedule(cfg);
  return {
    key: `cron:${row.id}`,
    kind: 'cron',
    id: row.id,
    name: row.name || row.key,
    sub: model,
    schedule,
    target,
    agent,
    state,
    enabled: row.enabled,
    nextRunAt: state === 'active' ? meta.next_run_at || '' : '',
    lastRunAt: meta.last_run_at || '',
    lastOutcome: outcomeOf(meta.last_run_status),
    lastError: meta.last_error || '',
    failureCount: Number(meta.failure_count || 0),
    searchText: [row.key, row.name, row.description, cfg.message, cfg.cron_expression, schedule, target, model]
      .join(' ')
      .toLowerCase(),
  };
}

export function fleetItem(a: FleetAutomation, projects: FleetProject[]): ScheduleItem {
  const project = projects.find((p) => p.id === a.projectId)?.name || a.projectId;
  const schedule = describeFleetSchedule(a.schedule);
  const failed = a.lastStatus.startsWith('failed');
  return {
    key: `fleet:${a.id}`,
    kind: 'fleet',
    id: a.id,
    name: a.name,
    sub: project,
    schedule,
    target: `${a.agent} · ${t(a.worktreeMode === 'primary' ? 'fleet.sidebar.primaryCheckout' : 'scheduling.form.newWorktree')}`,
    agent: null,
    state: a.enabled ? 'active' : 'paused',
    enabled: a.enabled,
    nextRunAt: a.enabled ? a.nextRunAt : '',
    lastRunAt: a.lastRunAt,
    // 自动化只记录「已启动 / 启动失败」，启动后 agent 干得怎样在运行台里看
    lastOutcome: failed ? 'failure' : a.lastStatus ? 'success' : '',
    lastError: failed ? a.lastStatus.replace(/^failed:\s*/, '') : '',
    failureCount: 0,
    searchText: [a.name, a.prompt, a.schedule, schedule, project, a.agent].join(' ').toLowerCase(),
  };
}

/** 列表排序：失败停用最前（要人处理），其次运行中按下次时间，最后已暂停。 */
export function sortScheduleItems(items: ScheduleItem[]): ScheduleItem[] {
  const rank: Record<ScheduleState, number> = { dead: 0, active: 1, paused: 2 };
  return items.slice().sort((a, b) => {
    if (rank[a.state] !== rank[b.state]) return rank[a.state] - rank[b.state];
    const an = a.nextRunAt || '9999';
    const bn = b.nextRunAt || '9999';
    return an === bn ? a.name.localeCompare(b.name) : an < bn ? -1 : 1;
  });
}
