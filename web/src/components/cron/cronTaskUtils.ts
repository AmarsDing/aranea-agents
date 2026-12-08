/**
 * Cron 表单纯逻辑（无网络）。与 `components/cron/*.vue` 共址，见 aranea-frontend-guide SKILL §3.3。
 */
import type { Agent } from '../../features/agents/types';
import type { PlatformResourceInput } from '../../features/platform/types';
import type { CronTaskConfig, CronTaskFormValue, CronTaskRow } from '../../features/cron/types';
import type { Team } from '../../features/teams/types';
import { i18n } from '../../i18n';

const t = i18n.global.t;

export function cronScheduleToggleOptions() {
  return [
    { label: t('scheduling.format.interval'), value: 'interval' as const },
    { label: 'Cron', value: 'cron' as const },
    { label: t('scheduling.format.once'), value: 'once' as const },
  ];
}

export const cronTargetToggleOptions = [
  { label: 'Agent', value: 'agent' as const },
  { label: 'Team', value: 'team' as const },
];

export const cronSlugPattern = /^[a-z0-9]+(?:-[a-z0-9]+)*$/;

export function emptyCronTaskForm(): CronTaskFormValue {
  return {
    name: '',
    display_name: '',
    description: '',
    target_type: 'agent',
    agent_id: '',
    team_id: '',
    schedule_type: 'interval',
    interval_minutes: 15,
    cron_expression: '0 * * * *',
    run_at_date: '',
    run_at_time: '',
    timezone: Intl.DateTimeFormat().resolvedOptions().timeZone || 'Asia/Shanghai',
    message: '',
    retry_max_attempts: 3,
    enabled: true,
  };
}

export function splitCronRunAt(value?: string): { date: string; time: string } {
  if (!value) return { date: '', time: '' };
  const normalized = value.replace(' ', 'T');
  const [date = '', rawTime = ''] = normalized.split('T');
  return { date, time: rawTime.slice(0, 5) };
}

export function parseCronJSON<T>(value: string | undefined, fallback: T): T {
  if (!value) return fallback;
  try {
    return JSON.parse(value) as T;
  } catch {
    return fallback;
  }
}

/** 将 `row` 同步进 `form`（就地修改）。 */
export function applyCronRowToForm(row: CronTaskRow | null, form: CronTaskFormValue): void {
  const config = parseCronJSON<CronTaskConfig>(row?.config_json, {});
  const runAt = splitCronRunAt(config.run_at);
  Object.assign(form, {
    name: row?.key || '',
    display_name: row?.name || '',
    description: row?.description || '',
    target_type: cronTargetKind(config),
    agent_id: row?.agent_id || '',
    team_id: config.team_id || '',
    schedule_type: config.schedule_type || 'interval',
    interval_minutes: Math.max(1, Math.round((config.interval_seconds || 900) / 60)),
    cron_expression: config.cron_expression || '0 * * * *',
    run_at_date: runAt.date,
    run_at_time: runAt.time,
    // 已有任务没存时区时调度器按 UTC 算；回填浏览器时区会让「只改了个名字」也悄悄改掉执行时间。
    timezone: config.timezone || (row ? 'UTC' : Intl.DateTimeFormat().resolvedOptions().timeZone || 'Asia/Shanghai'),
    message: config.message || '',
    retry_max_attempts: config.retry_max_attempts ?? 3,
    enabled: row?.enabled ?? true,
  });
}

export function buildCronTaskConfig(form: CronTaskFormValue, prior?: CronTaskConfig): CronTaskConfig {
  return {
    // 先铺已有配置再覆写表单字段：无表单映射的键（如 missed_run_grace_seconds——
    // 经 API/种子配置后）不得在 UI 保存时被静默丢弃（C6 修正）。
    ...prior,
    target_type: form.target_type,
    team_id: form.target_type === 'team' ? form.team_id : '',
    schedule_type: form.schedule_type,
    cron_expression: form.schedule_type === 'cron' ? form.cron_expression.trim() : '',
    interval_seconds: form.schedule_type === 'interval' ? Number(form.interval_minutes) * 60 : 0,
    run_at: form.schedule_type === 'once' ? `${form.run_at_date}T${form.run_at_time}:00` : '',
    timezone: form.timezone.trim() || 'Asia/Shanghai',
    message: form.message.trim(),
    retry_max_attempts: Math.max(0, form.retry_max_attempts ?? 3),
  };
}

export function buildCronTaskPayload(form: CronTaskFormValue, row: CronTaskRow | null): PlatformResourceInput {
  const existingConfig = parseCronJSON<CronTaskConfig>(row?.config_json, {});
  const payload: PlatformResourceInput = {
    key: form.name.trim(),
    name: form.display_name.trim() || form.name.trim(),
    description: form.description.trim(),
    agent_id: form.target_type === 'agent' ? form.agent_id || '' : '',
    enabled: form.enabled,
    status: form.enabled ? 'active' : 'paused',
    sort_order: row?.sort_order || 0,
    config_json: JSON.stringify(buildCronTaskConfig(form, existingConfig)),
  };
  // 编辑时不回传 metadata：那是调度器在写的计数 / 下次时间，回传打开表单时的旧快照会把
  // 期间新增的执行统计覆盖掉；后端对未传的 metadata 保持原样。
  if (!row) payload.metadata_json = '{}';
  return payload;
}

export function isCronTargetValid(form: CronTaskFormValue): boolean {
  return form.target_type === 'agent' || isCronSystemTarget(form.target_type) || Boolean(form.team_id);
}

export function isCronScheduleValid(form: CronTaskFormValue): boolean {
  if (form.schedule_type === 'interval') return Number(form.interval_minutes) > 0;
  if (form.schedule_type === 'cron') return form.cron_expression.trim().split(/\s+/).length === 5;
  return Boolean(form.run_at_date && form.run_at_time);
}

export function canSaveCronForm(form: CronTaskFormValue, isEdit = false): boolean {
  return (
    // 编辑时标识只读不参与 slug 校验：内置系统任务（如 dream_cycle）key 含下划线，
    // 创建期 slug 规则不应回填拦截已有任务的保存。
    (isEdit || cronSlugPattern.test(form.name)) &&
    Boolean(form.message.trim()) &&
    isCronTargetValid(form) &&
    isCronScheduleValid(form)
  );
}

export function cronSlugRule(value: string): true | string {
  return cronSlugPattern.test(value) || t('scheduling.validation.slug');
}

export function cronPositiveMinutesRule(value: number): true | string {
  return Number(value) > 0 || t('scheduling.validation.interval');
}

export function cronExpressionRule(value: string): true | string {
  return value.trim().split(/\s+/).length === 5 || t('scheduling.validation.expression');
}

export function cronMessageRule(value: string): true | string {
  return Boolean(value.trim()) || t('scheduling.validation.message');
}

export function cronTeamRule(value: string): true | string {
  return Boolean(value) || t('scheduling.validation.team');
}

export function cronAgentSelectOptions(agents: Agent[]): Array<{ label: string; value: string }> {
  return [
    { label: t('scheduling.form.defaultTarget'), value: '' },
    ...agents.map((agent) => ({
      label: agent.display_name || agent.agent_key || agent.id,
      value: agent.id,
    })),
  ];
}

export function cronTeamSelectOptions(teams: Team[]): Array<{ label: string; value: string }> {
  return teams.map((team) => ({
    label: team.display_name || team.team_key || team.id,
    value: team.id,
  }));
}

/** Format an ISO date string for display; returns '—' for empty/invalid values. */
export function formatCronDate(value?: string): string {
  if (!value) return '—';
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString();
}

const pad2 = (n: number) => String(n).padStart(2, '0');

/** 列表里的短时间：同年「11-20 03:00」，跨年带年份；空值 / 非法值返回 '—'。 */
export function formatCronShort(value?: string, now = new Date()): string {
  if (!value) return '—';
  const d = new Date(value);
  if (Number.isNaN(d.getTime()) || d.getFullYear() < 2000) return '—';
  const md = `${pad2(d.getMonth() + 1)}-${pad2(d.getDate())} ${pad2(d.getHours())}:${pad2(d.getMinutes())}`;
  return d.getFullYear() === now.getFullYear() ? md : `${d.getFullYear()}-${md}`;
}

/** 后端 cronTargetType 的同口径：空 target_type 有 team_id 视为 team，否则 agent。 */
export function cronTargetKind(cfg: CronTaskConfig): string {
  const raw = String(cfg.target_type || '')
    .trim()
    .toLowerCase();
  if (raw) return raw;
  return cfg.team_id ? 'team' : 'agent';
}

/** 系统内置目标（没有 Agent / Team 可选，表单里只读）。 */
const CRON_SYSTEM_TARGETS: Record<string, string> = {
  model_registry_sync: 'scheduling.system.modelCatalog',
  mvp_rss_ingest: 'scheduling.system.rss',
  gm_patrol: 'scheduling.system.patrol',
  gm_report: 'scheduling.system.report',
};

export function isCronSystemTarget(kind: string): boolean {
  return Object.prototype.hasOwnProperty.call(CRON_SYSTEM_TARGETS, kind);
}

export function cronSystemTargetLabel(kind: string): string {
  return isCronSystemTarget(kind) ? t(CRON_SYSTEM_TARGETS[kind] ?? '') : '';
}

const WEEKDAYS = ['sun', 'mon', 'tue', 'wed', 'thu', 'fri', 'sat'] as const;

function describeWeekdays(field: string): string {
  if (field === '1-5') return t('scheduling.format.weekdays');
  if (field === '0,6' || field === '6,0' || field === '6,7') return t('scheduling.format.weekend');
  if (/^[0-7](,[0-7])*$/.test(field)) {
    const days = field
      .split(',')
      .map((d) => t(`scheduling.days.${WEEKDAYS[Number(d) % WEEKDAYS.length]}`))
      .join(t('scheduling.format.daySeparator'));
    return t('scheduling.format.weeklyDays', { days });
  }
  return '';
}

/** 把 5 字段 cron 表达式翻成一句话；认不出的返回空串（调用方回退显示原表达式）。 */
export function describeCronExpression(expr: string): string {
  const parts = expr.trim().split(/\s+/);
  if (parts.length !== 5) return '';
  const [min = '', hour = '', dom = '', mon = '', dow = ''] = parts;
  const num = (s: string) => /^\d+$/.test(s);
  if (mon !== '*') return '';
  if (num(min) && num(hour)) {
    const at = `${pad2(Number(hour))}:${pad2(Number(min))}`;
    if (dom === '*' && dow === '*') return t('scheduling.format.dailyAt', { at });
    if (dom === '*') {
      const days = describeWeekdays(dow);
      return days ? `${days} ${at}` : '';
    }
    if (num(dom) && dow === '*') return t('scheduling.format.monthlyAt', { day: Number(dom), at });
    return '';
  }
  if (dom !== '*' || dow !== '*') return '';
  if (num(min) && hour === '*') {
    return Number(min) === 0
      ? t('scheduling.format.hourlyOnHour')
      : t('scheduling.format.hourlyMinute', { n: Number(min) });
  }
  const step = /^\*\/(\d+)$/.exec(min);
  if (step && hour === '*') return t('scheduling.format.everyMinutes', { n: Number(step[1]) });
  if (min === '0' && /^\*\/(\d+)$/.test(hour))
    return t('scheduling.format.everyHoursOnHour', { n: Number(hour.slice(2)) });
  return '';
}

/** 间隔秒数的人话：每 15 分钟 / 每 2 小时 / 每天 / 每 3 天。 */
export function describeInterval(seconds?: number): string {
  const s = Number(seconds) > 0 ? Number(seconds) : 900; // 与后端缺省一致
  if (s % 86400 === 0)
    return s === 86400 ? t('scheduling.format.daily') : t('scheduling.format.everyDays', { n: s / 86400 });
  if (s % 3600 === 0)
    return s === 3600 ? t('scheduling.format.hourly') : t('scheduling.format.everyHours', { n: s / 3600 });
  return t('scheduling.format.everyMinutes', { n: Math.max(1, Math.round(s / 60)) });
}

/** 定时任务计划的一句话描述。 */
export function describeCronSchedule(cfg: CronTaskConfig): string {
  const type = cfg.schedule_type || 'interval';
  if (type === 'cron') {
    const expr = cfg.cron_expression || '';
    return describeCronExpression(expr) || `cron ${expr || '—'}`;
  }
  if (type === 'once') return t('scheduling.format.onceAt', { at: formatCronShort(cfg.run_at?.replace(' ', 'T')) });
  return describeInterval(cfg.interval_seconds);
}

/** 运行台自动化的计划（every 6h / daily 02:00 / weekdays 09:30 / weekly mon 09:00）翻成一句话。 */
export function describeFleetSchedule(raw: string): string {
  const f = raw.trim().toLowerCase().split(/\s+/);
  if (f[0] === 'hourly') return t('scheduling.format.hourly');
  if (f[0] === 'every' && f[1]) {
    const m = /^(\d+)(m|h)$/.exec(f[1]);
    if (m) return t(m[2] === 'h' ? 'scheduling.format.everyHours' : 'scheduling.format.everyMinutes', { n: m[1] });
  }
  if (f[0] === 'daily' && f[1]) return t('scheduling.format.dailyAt', { at: f[1] });
  if (f[0] === 'weekdays' && f[1]) return t('scheduling.format.weekdaysAt', { at: f[1] });
  if (f[0] === 'weekly' && f[1] && f[2]) {
    const weekday = WEEKDAYS.find((day) => day === f[1]);
    const days = weekday ? t(`scheduling.days.${weekday}`) : f[1];
    return t('scheduling.format.weeklyAt', { days, at: f[2] });
  }
  return raw;
}
