/**
 * 工作台「今日」页的纯函数：时间线合并、交办状态归类、标题计数。
 * 待办的口径与排序在服务端（/v1/inbox），这里只做展示层的派生。
 */
import type { InboxItemRow } from '../approval/api';
import type { OfficeEventRow, OfficeTaskRow } from '../office/types';

// 展示组件不直接依赖 api 模块，从这里取收件箱类型。
export type { InboxAction, InboxItemRow } from '../approval/api';

// ——— 时间 ———

export function dayBounds(now: Date): { start: Date; end: Date } {
  const start = new Date(now.getFullYear(), now.getMonth(), now.getDate());
  const end = new Date(start.getTime() + 24 * 60 * 60 * 1000);
  return { start, end };
}

function parseMs(iso: string | undefined): number {
  if (!iso) return NaN;
  return new Date(iso).getTime();
}

function inDay(ms: number, now: Date): boolean {
  const { start, end } = dayBounds(now);
  return Number.isFinite(ms) && ms >= start.getTime() && ms < end.getTime();
}

/** HH:mm（本地时区）；无效时间返回空串。 */
export function clock(iso: string): string {
  const ms = parseMs(iso);
  if (!Number.isFinite(ms)) return '';
  const d = new Date(ms);
  return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;
}

/** 当天显示 HH:mm，其余显示 MM-DD；无效时间返回空串。 */
export function dayOrClock(iso: string, now: Date): string {
  const ms = parseMs(iso);
  if (!Number.isFinite(ms)) return '';
  const d = new Date(ms);
  if (d.toDateString() === now.toDateString()) return clock(iso);
  return `${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
}

// ——— 收件箱标题计数 ———

export type InboxHeadline = {
  /** 服务端总数（含未取回的条目） */
  total: number;
  /** 已取回条目中今天到期或已逾期的 */
  dueToday: number;
  /** 已取回条目中高风险的 */
  highRisk: number;
};

export function inboxHeadline(rows: readonly InboxItemRow[], total: number, now: Date): InboxHeadline {
  const { end } = dayBounds(now);
  let dueToday = 0;
  let highRisk = 0;
  for (const row of rows) {
    const due = parseMs(row.due_at);
    if (Number.isFinite(due) && due < end.getTime()) dueToday += 1;
    if (row.risk_level === 'high') highRisk += 1;
  }
  return { total: Math.max(total, rows.length), dueToday, highRisk };
}

/** 条目的主动作：首个非驳回动作；只能跳转处理的条目返回空串。 */
export function primaryAction(row: InboxItemRow): InboxItemRow['actions'][number] | '' {
  return row.actions.find((a) => a !== 'reject') ?? '';
}

/** 同一来源里可一键批量批准的低风险条目（设计 §5.2：同类低风险一键批量）。 */
export function batchableLowRisk(rows: readonly InboxItemRow[], source: string): InboxItemRow[] {
  return rows.filter((r) => r.source === source && r.risk_level === 'low' && r.actions.includes('approve'));
}

// ——— 今日时间线 ———

export type TimelineKind = 'event' | 'deadline' | 'cron';

export type TimelineEntry = {
  id: string;
  kind: TimelineKind;
  at: string;
  endAt: string;
  title: string;
  /** 已过去（日程以结束时间计） */
  past: boolean;
  to: string;
  /** deadline 条目对应的收件箱条目 id（点击后在列表中选中） */
  inboxId: string;
};

export type CronNextRun = { id: string; name: string; nextRunAt: string };

/** 日程、待办截止时间、Agent 定时任务合并到同一条当天时间轴，按时间升序。 */
export function buildTimeline(input: {
  events: readonly OfficeEventRow[];
  inbox: readonly InboxItemRow[];
  cron: readonly CronNextRun[];
  /** 我的任务：今天到期的进时间轴（点了打开任务详情） */
  tasks?: readonly Pick<OfficeTaskRow, 'id' | 'title' | 'due_at'>[];
  now: Date;
}): TimelineEntry[] {
  const { now } = input;
  const nowMs = now.getTime();
  const out: TimelineEntry[] = [];
  for (const ev of input.events) {
    // 时间轴只放「要做的」：工作记录、已取消的计划不进
    if (ev.kind === 'log' || ev.status === 'cancelled') continue;
    const start = parseMs(ev.start_at);
    if (!inDay(start, now)) continue;
    const end = parseMs(ev.end_at);
    out.push({
      id: `event:${ev.id}`,
      kind: 'event',
      at: ev.start_at,
      endAt: ev.end_at,
      title: ev.title || ev.task_title,
      past: (Number.isFinite(end) ? end : start) < nowMs,
      to: '/schedule',
      inboxId: '',
    });
  }
  for (const row of input.inbox) {
    const due = parseMs(row.due_at);
    if (!inDay(due, now)) continue;
    out.push({
      id: `deadline:${row.id}`,
      kind: 'deadline',
      at: row.due_at,
      endAt: '',
      title: row.title || row.summary,
      past: due < nowMs,
      to: '',
      inboxId: row.id,
    });
  }
  for (const task of input.tasks ?? []) {
    const due = parseMs(task.due_at);
    if (!inDay(due, now)) continue;
    out.push({
      id: `task:${task.id}`,
      kind: 'deadline',
      at: task.due_at,
      endAt: '',
      title: task.title,
      past: due < nowMs,
      to: `/tasks?task=${encodeURIComponent(task.id)}`,
      inboxId: '',
    });
  }
  for (const job of input.cron) {
    const at = parseMs(job.nextRunAt);
    if (!inDay(at, now) || at < nowMs) continue;
    out.push({
      id: `cron:${job.id}`,
      kind: 'cron',
      at: job.nextRunAt,
      endAt: '',
      title: job.name,
      past: false,
      to: '/cron',
      inboxId: '',
    });
  }
  return out.sort((a, b) => parseMs(a.at) - parseMs(b.at) || a.id.localeCompare(b.id));
}

// ——— 交办中 ———

export type DelegatedState = 'stuck' | 'review' | 'running';

export type DelegatedRow = {
  id: string;
  title: string;
  agentKey: string;
  state: DelegatedState;
  /** 状态对应的时间：卡住/待验收取完成时间，进行中取最近活跃时间 */
  at: string;
  /** 点开后去哪里看进度：编程任务去任务看板，指令栏交办去承载会话 */
  to: string;
  /** 指令栏交办登记的任务 id（可在工作台直接验收）；编程任务为空串 */
  officeTaskId: string;
  /** 当前进展的一句话（有则显示） */
  detail: string;
  /** 承载会话 id（停止、追加指令用）；编程任务为空串 */
  sessionId?: string;
  /** 关联的 ACP 编程任务 id（工作台任务派给编码工具时通过执行记录表关联，避免双行重复并透传实时流） */
  codingTaskId?: string;
  /** 执行对象（追加指令时要带上 agent / team / tool） */
  assigneeKind?: string;
  assigneeId?: string;
  /** 卡住的原因是「等我回复」（不是失败） */
  waiting?: boolean;
  /** 承载会话的原始态势：queued / running / waiting / failed / completed / cancelled（读不到为空） */
  situation?: string;
  /** 会话说可以重试上一轮（失败 / 中断时） */
  retryAvailable?: boolean;
  /** 同一对话线程里的全部编码任务（由旧到新；首个为线程根，末个为当前轮次）。卡片 id 固定取线程根 */
  threadTaskIds?: string[];
};

/** 交办任务的最小字段（与 agentbridge CodingTask 同名，便于直接传入）。 */
export type DelegatedTaskInput = {
  id?: string;
  agentKey?: string;
  projectName?: string;
  prompt?: string;
  status?: string;
  summary?: string;
  createdAt?: string;
  completedAt?: string;
  lastActiveAt?: string;
  reviewStatus?: string;
  /** 接着哪个任务做的（服务端来历记录） */
  continuedFromTaskId?: string;
};

// ——— 编码任务对话线程 ———
// 在动态任务舱里「追问 / 继续 / 重试」会在后端生成新的编码任务（每轮一次执行），但对用户来说仍是同一段对话：
// 按来历链（continuedFromTaskId，及前端兜底重派时记下的本地关联）把它们归并成一个线程，一个线程只占一张卡。
const THREAD_LINK_STORAGE_KEY = 'aranea.codingThreadLinks.v1';
const THREAD_LINK_MAX = 400;

function loadThreadLinks(): Record<string, string> {
  try {
    const raw = globalThis.localStorage?.getItem(THREAD_LINK_STORAGE_KEY);
    const parsed = raw ? (JSON.parse(raw) as unknown) : null;
    return parsed && typeof parsed === 'object' ? (parsed as Record<string, string>) : {};
  } catch {
    return {};
  }
}

/** 记下「新一轮任务 → 上一轮任务」的关联（前端兜底重派、或服务端未落来历时使用）。 */
export function rememberCodingThreadLink(childTaskId: string, parentTaskId: string): void {
  const child = childTaskId.trim();
  const parent = parentTaskId.trim();
  if (!child || !parent || child === parent) return;
  try {
    const links = loadThreadLinks();
    links[child] = parent;
    const keys = Object.keys(links);
    if (keys.length > THREAD_LINK_MAX) {
      for (const k of keys.slice(0, keys.length - THREAD_LINK_MAX)) delete links[k];
    }
    globalThis.localStorage?.setItem(THREAD_LINK_STORAGE_KEY, JSON.stringify(links));
  } catch {
    /* 存储不可用时只依赖服务端来历 */
  }
}

/** 每个任务所属线程的根任务 id（沿来历链向上追溯到已加载范围内最早的一轮）。 */
export function codingThreadRoots(tasks: readonly DelegatedTaskInput[]): Map<string, string> {
  const links = loadThreadLinks();
  const byId = new Map<string, DelegatedTaskInput>();
  for (const t of tasks) if (t.id) byId.set(t.id, t);
  const parentOf = (id: string): string => (byId.get(id)?.continuedFromTaskId ?? '').trim() || links[id] || '';
  const out = new Map<string, string>();
  for (const id of byId.keys()) {
    let cur = id;
    const seen = new Set<string>([cur]);
    for (let depth = 0; depth < 32; depth += 1) {
      const p = parentOf(cur);
      if (!p || seen.has(p)) break;
      seen.add(p);
      cur = p;
    }
    out.set(id, cur);
  }
  return out;
}

/** 把编码任务按对话线程分组，组内由旧到新排列。 */
export function groupCodingThreads<T extends DelegatedTaskInput>(tasks: readonly T[]): Array<{ rootId: string; tasks: T[] }> {
  const roots = codingThreadRoots(tasks);
  const groups = new Map<string, T[]>();
  for (const t of tasks) {
    const id = t.id ?? '';
    if (!id) continue;
    const root = roots.get(id) ?? id;
    const list = groups.get(root) ?? [];
    list.push(t);
    groups.set(root, list);
  }
  const out: Array<{ rootId: string; tasks: T[] }> = [];
  for (const [rootId, list] of groups) {
    list.sort((a, b) => (parseMs(a.createdAt) || 0) - (parseMs(b.createdAt) || 0));
    out.push({ rootId, tasks: list });
  }
  return out;
}

const ACTIVE = new Set(['dispatched', 'running', 'awaiting_approval', 'cancelling']);
/** 失败或待验收的任务只在这个窗口内算「还在我手上」，更早的不再占版面。 */
export const DELEGATED_WINDOW_MS = 7 * 24 * 60 * 60 * 1000;
const STATE_ORDER: Record<DelegatedState, number> = { stuck: 0, review: 1, running: 2 };

function firstLine(text: string | undefined, max = 60): string {
  const line = (text ?? '').trim().split(/\r?\n/)[0] ?? '';
  return line.length > max ? `${line.slice(0, max)}…` : line;
}

import { extractUserPrompt } from '../conversations/model';

/** 清洗 PTY 编码工具产出的裸框线/单字符噪声摘要与接力包装，优先提取人类可读原始任务标题 */
function cleanCodingTitle(task: DelegatedTaskInput): string {
  const parsed = extractUserPrompt(task.prompt ?? '');
  const promptHead = parsed.headline.trim();
  const summaryHead = (task.summary ?? '')
    .trim()
    .split(/\r?\n/)
    .map((l) => l.trim())
    .find((l) => l.length >= 3 && !/^[\\/|┌┐└┘─│>0-9\s[\]]+$/.test(l) && !/^help improve /i.test(l));
  const best = promptHead || summaryHead || task.projectName || task.id || '';
  return best.length > 60 ? `${best.slice(0, 60)}…` : best;
}

/**
 * 派出去的任务归成三态：卡住了（失败未验收）、待验收（完成未验收）、进行中。
 * 排序：卡住的最前，其次待验收，再进行中；同态按时间新到旧。
 */
export function classifyDelegated(tasks: readonly DelegatedTaskInput[], now: Date): DelegatedRow[] {
  const nowMs = now.getTime();
  const out: DelegatedRow[] = [];
  // 一个对话线程只出一行：状态看最新一轮，标题取线程里第一句有意义的原始要求，卡片 id 固定为线程根
  for (const thread of groupCodingThreads(tasks)) {
    const task = thread.tasks[thread.tasks.length - 1]!;
    const id = task.id ?? '';
    if (!id) continue;
    const threadTitle =
      thread.tasks.map((t) => cleanCodingTitle(t)).find((title) => title && !isShortFollowUp(title)) ||
      cleanCodingTitle(task);
    const status = task.status ?? '';
    const reviewed = Boolean(task.reviewStatus);
    let state: DelegatedState | null = null;
    let at = '';
    if (ACTIVE.has(status)) {
      state = 'running';
      at = task.lastActiveAt || task.createdAt || '';
    } else if (!reviewed && (status === 'failed' || status === 'done' || status === 'cancelled')) {
      // 被用户停止（cancelled）的线程不能直接消失：否则点「停止」后整段对话连同卡片一起不见
      at = task.completedAt || task.lastActiveAt || task.createdAt || '';
      const ms = parseMs(at);
      if (Number.isFinite(ms) && nowMs - ms > DELEGATED_WINDOW_MS) continue;
      state = status === 'done' ? 'review' : 'stuck';
    }
    if (!state) continue;
    out.push({
      id: thread.rootId,
      title: threadTitle,
      agentKey: task.agentKey ?? '',
      state,
      at,
      to: `/tasks?focus=${encodeURIComponent(id)}`,
      officeTaskId: '',
      detail: '',
      codingTaskId: id,
      threadTaskIds: thread.tasks.map((t) => t.id ?? '').filter(Boolean),
    });
  }
  return sortDelegated(out);
}

function isShortFollowUp(title: string): boolean {
  const clean = title.replace(/^\[Follow-up\]\s*/i, '').trim();
  return (
    clean.length <= 4 ||
    /^(继续|重试|再试一次|接着做|继续执行|重新执行|汇报当前执行进度.*|continue|retry)$/i.test(clean)
  );
}

/** 卡住的最前，其次待验收，再进行中；同态按时间新到旧。 */
export function sortDelegated(rows: DelegatedRow[]): DelegatedRow[] {
  return [...rows].sort(
    (a, b) => STATE_ORDER[a.state] - STATE_ORDER[b.state] || (parseMs(b.at) || 0) - (parseMs(a.at) || 0),
  );
}

/** 指令栏交办登记的任务（office_tasks，source = delegate）的最小字段。 */
export type OfficeDelegatedInput = {
  id: string;
  title: string;
  /** 指令栏交办时是承载会话 id；派出去的待办是来源（邮件 id 等） */
  source_ref: string;
  /** 承载执行的会话 id（新数据都有；缺省回落到 source_ref） */
  session_id?: string;
  assignee_kind: string;
  assignee_id: string;
  assignee_name: string;
  created_at: string;
};

/** 会话任务态势的最小字段（与 /v2/task-situations 同名）。 */
export type SituationInput = {
  session_id: string;
  status: string;
  updated_at?: string;
  current_step_summary?: string;
  retry_available?: boolean;
};

// 等人介入、失败、被取消都需要我回去看一眼，归到「卡住了」。
const SITUATION_STUCK = new Set(['waiting', 'failed', 'cancelled']);

/**
 * 指令栏交办的任务按承载会话的最新任务态势归成三态；查不到态势（刚发出、
 * 或态势读取失败）时按进行中处理。验收由用户在工作台勾掉，不看时间窗口。
 */
export function classifyOfficeDelegated(
  tasks: readonly OfficeDelegatedInput[],
  situations: readonly SituationInput[],
  /** 派给流程 / 编码工具 / 运行台的任务：承载会话没有态势时，用它最近一次执行的状态（features/tasks/execState.ts） */
  overrides?: ReadonlyMap<string, { state: DelegatedState; waiting: boolean; detail: string; at: string; codingTaskId?: string }>,
): DelegatedRow[] {
  const latest = new Map<string, SituationInput>();
  for (const row of situations) {
    const seen = latest.get(row.session_id);
    if (!seen || (parseMs(row.updated_at) || 0) > (parseMs(seen.updated_at) || 0)) latest.set(row.session_id, row);
  }
  const out: DelegatedRow[] = [];
  for (const task of tasks) {
    if (!task.id) continue;
    const sessionId = task.session_id || task.source_ref;
    const situation = latest.get(sessionId);
    const over = situation ? undefined : overrides?.get(task.id);
    let state: DelegatedState = over?.state ?? 'running';
    if (situation && SITUATION_STUCK.has(situation.status)) state = 'stuck';
    else if (situation?.status === 'completed') state = 'review';
    const isConversationalAssignee = task.assignee_kind === 'agent' || task.assignee_kind === 'team';
    const owner = task.assignee_kind === 'team' ? 'team' : 'agent';
    out.push({
      id: `office:${task.id}`,
      title: firstLine(task.title) || task.id,
      agentKey: task.assignee_name || task.assignee_id,
      state,
      at: situation?.updated_at || over?.at || task.created_at,
      to: sessionId
        ? isConversationalAssignee
          ? `/chat?session=${encodeURIComponent(sessionId)}&${owner}=${encodeURIComponent(task.assignee_id)}`
          : `/chat?session=${encodeURIComponent(sessionId)}`
        : `/chat?task=${encodeURIComponent(`office:${task.id}`)}`,
      officeTaskId: task.id,
      detail: state === 'review' ? '' : firstLine(situation?.current_step_summary || over?.detail),
      sessionId,
      // 执行记录里的编码任务与「状态取自哪里」无关：会话有态势时也要保留，否则实时流/停止/权限门全部失联
      codingTaskId: overrides?.get(task.id)?.codingTaskId,
      assigneeKind: task.assignee_kind,
      assigneeId: task.assignee_id,
      waiting: situation?.status === 'waiting' || Boolean(over?.waiting),
      situation: situation?.status ?? '',
      retryAvailable: Boolean(situation?.retry_available),
    });
  }
  return sortDelegated(out);
}
