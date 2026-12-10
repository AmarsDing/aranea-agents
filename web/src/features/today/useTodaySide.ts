/**
 * 工作台右栏的数据：今日日程、Agent 定时任务、我的任务、随手记录、交办中、最新邮件。
 * 各块独立读取与降级——一块失败或无权限不影响其余几块。
 * 交办中有两个来源：编程任务看板，和指令栏交办时登记的任务（进度取承载
 * 会话的任务态势）。
 */
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import { listCodingTasks } from '../coding/api';
import { listRuns, listTerminals } from '../fleet/api';
import { getGraphExecution } from '../graph/api';
import { deleteOfficeTask, listOfficeTaskExecutions, updateOfficeTask } from '../office/api';
import { getModelUsageOverview } from '../usage/api';
import { executionOverrides, pendingRefs, type ExecOverride } from '../tasks/execState';
import type { CodingTask } from '../../services/kratos/agentbridge/v1';
import { listCronTasks, parseCronMetadata } from '../cron/api';
import {
  createOfficeTask,
  listEventsRange,
  listMailMessages,
  listOfficeTasks,
  setOfficeTaskStatus,
} from '../office/api';
import type { MailMessageRow, OfficeEventRow, OfficeTaskRow, OfficeTaskStatus } from '../office/types';
import { listTaskSituations } from '../session/api';
import { useNavStore } from '../../stores/nav';
import { parseKratosApiError } from '../../utils/kratosError';
import {
  classifyDelegated,
  classifyOfficeDelegated,
  codingThreadRoots,
  dayBounds,
  sortDelegated,
  type CronNextRun,
  type DelegatedRow,
  type SituationInput,
} from './logic';

/** ok = 读取成功；denied = 无权限（不发请求）；error = 读取失败（保留旧数据） */
export type BlockStatus = 'loading' | 'ok' | 'denied' | 'error';

export type TodayDoneSummary = {
  total: number;
  ai: number;
  me: number;
  costMicroUsd: number;
  costReady: boolean;
  status: BlockStatus;
};

const POLL_INTERVAL_MS = 60_000;
/** 有 AI 任务在跑时，进行中这一块每 10 秒对一次账（页面隐藏时不读）。 */
const LIVE_POLL_MS = 10_000;
const TASKS_FETCH_LIMIT = 100;
const DELEGATED_FETCH_LIMIT = 100;
const NOTES_SHOWN = 5;
const MAILS_SHOWN = 5;

/** scope = 'tasks'：任务页只读任务相关的三块，不去读日程、定时任务和邮件。 */
export function useTodaySide(scope: 'all' | 'tasks' = 'all') {
  const nav = useNavStore();
  const can = (code: string) => nav.permissions.includes('*') || nav.permissions.includes(code);

  const events = ref<OfficeEventRow[]>([]);
  const eventsStatus = ref<BlockStatus>('loading');
  const cron = ref<CronNextRun[]>([]);
  const tasks = ref<OfficeTaskRow[]>([]);
  const tasksStatus = ref<BlockStatus>('loading');
  const taskBusy = ref<Set<string>>(new Set());
  const delegated = ref<DelegatedRow[]>([]);
  /** 派给 AI 的工作台任务原始行（详情抽屉、看板配对用） */
  const aiTasks = ref<OfficeTaskRow[]>([]);
  const delegatedStatus = ref<BlockStatus>('loading');
  const notes = ref<OfficeTaskRow[]>([]);
  const mails = ref<MailMessageRow[]>([]);
  const mailTotal = ref(0);
  const mailsStatus = ref<BlockStatus>('loading');
  const doneToday = ref<TodayDoneSummary>({
    total: 0,
    ai: 0,
    me: 0,
    costMicroUsd: 0,
    costReady: false,
    status: 'loading',
  });

  let timer: ReturnType<typeof setInterval> | null = null;
  let liveTimer: ReturnType<typeof setInterval> | null = null;

  async function loadEvents() {
    if (!can('office.schedule')) {
      events.value = [];
      eventsStatus.value = 'denied';
      return;
    }
    try {
      const { start, end } = dayBounds(new Date());
      events.value = await listEventsRange(start.toISOString(), end.toISOString());
      eventsStatus.value = 'ok';
    } catch (err) {
      console.warn('[today] events load failed', err);
      eventsStatus.value = 'error';
    }
  }

  // 定时任务只是时间线上的补充信息：无权限或失败时静默留空，不单独报错。
  async function loadCron() {
    if (!can('system.cron')) {
      cron.value = [];
      return;
    }
    try {
      const rows = await listCronTasks();
      cron.value = rows
        .filter((row) => row.enabled)
        .map((row) => ({ id: row.id, name: row.name || row.key, nextRunAt: parseCronMetadata(row).next_run_at ?? '' }))
        .filter((job) => job.nextRunAt);
    } catch (err) {
      console.warn('[today] cron load failed', err);
    }
  }

  // 我的任务 = 待办 + 我在做（派给 AI 的不在这里，在 delegated）
  async function loadTasks() {
    try {
      tasks.value = await listOfficeTasks('active', TASKS_FETCH_LIMIT);
      tasksStatus.value = 'ok';
    } catch (err) {
      console.warn('[today] tasks load failed', err);
      tasksStatus.value = 'error';
    }
  }

  // 态势只是进度补充：读不到时交办条目按「进行中」显示，不让整块报错。
  async function loadSituations(): Promise<SituationInput[]> {
    try {
      return (await listTaskSituations({ limit: DELEGATED_FETCH_LIMIT })).items;
    } catch (err) {
      console.warn('[today] task situations load failed', err);
      return [];
    }
  }

  /**
   * 派给流程 / 编码工具 / 运行台的任务，进度不在承载会话里：按任务 ↔ 执行关联表去各自的记录读。
   * 任何一步读不到都只是少一个结论，任务按「进行中」显示，不让整块报错。
   */
  async function loadExecOverrides(open: readonly OfficeTaskRow[], coding: readonly CodingTask[]) {
    const none = new Map<string, ExecOverride>();
    try {
      const pending = pendingRefs(await listOfficeTaskExecutions(), new Set(open.map((t) => t.id)));
      if (!pending.rows.length) return none;
      const fleetOk = pending.needsFleet && can('coding.manage');
      const [flows, terminals, runs] = await Promise.all([
        Promise.allSettled(pending.flowIds.slice(0, 20).map((id) => getGraphExecution(id))),
        fleetOk ? listTerminals().catch(() => []) : [],
        fleetOk ? listRuns().catch(() => []) : [],
      ]);
      return executionOverrides(pending.rows, {
        codingTasks: coding,
        flows: flows.flatMap((r) => (r.status === 'fulfilled' && r.value.executionId ? [r.value] : [])),
        terminals,
        runs,
      });
    } catch (err) {
      console.warn('[today] task executions load failed', err);
      return none;
    }
  }

  async function loadDelegated() {
    const [coding, office] = await Promise.allSettled([
      listCodingTasks(DELEGATED_FETCH_LIMIT),
      listOfficeTasks('open', DELEGATED_FETCH_LIMIT, 'delegate'),
    ]);
    if (coding.status === 'rejected') console.warn('[today] coding tasks load failed', coding.reason);
    if (office.status === 'rejected') console.warn('[today] delegated tasks load failed', office.reason);
    if (coding.status === 'rejected' && office.status === 'rejected') {
      delegatedStatus.value = 'error';
      return;
    }
    const rows: DelegatedRow[] = [];
    const linkedCodingIds = new Set<string>();
    if (office.status === 'fulfilled') {
      aiTasks.value = office.value;
      if (office.value.length > 0) {
        const [situations, overrides] = await Promise.all([
          loadSituations(),
          loadExecOverrides(office.value, coding.status === 'fulfilled' ? coding.value : []),
        ]);
        for (const ov of overrides.values()) {
          if (ov.codingTaskId) linkedCodingIds.add(ov.codingTaskId);
        }
        rows.push(...classifyOfficeDelegated(office.value, situations, overrides));
      }
    }
    if (coding.status === 'fulfilled') {
      // 已挂在工作台交办下的编码任务：它所在的整个对话线程（含后续追问轮次）都归交办卡，不再单独成卡
      const roots = codingThreadRoots(coding.value);
      const linkedRoots = new Set([...linkedCodingIds].map((id) => roots.get(id) ?? id));
      // 交办卡也带上整条线程：右侧对话显示全部轮次，验收时一并处理，旧轮次的「任务验收」不再单独成卡
      for (const row of rows) {
        if (!row.officeTaskId || !row.codingTaskId) continue;
        const root = roots.get(row.codingTaskId) ?? row.codingTaskId;
        const thread = coding.value
          .filter((c) => c.id && (roots.get(c.id) ?? c.id) === root)
          .sort((a, b) => (a.createdAt ?? '').localeCompare(b.createdAt ?? ''));
        if (thread.length > 0) {
          row.threadTaskIds = thread.map((c) => c.id!);
          row.codingTaskId = row.threadTaskIds[row.threadTaskIds.length - 1];
        }
      }
      const standaloneCoding =
        linkedRoots.size > 0
          ? coding.value.filter((ct) => !ct.id || !linkedRoots.has(roots.get(ct.id) ?? ct.id))
          : coding.value;
      rows.push(...classifyDelegated(standaloneCoding, new Date()));
    }
    delegated.value = sortDelegated(rows);
    delegatedStatus.value = 'ok';
  }

  // 随手记录只显示最近几条，读取失败时静默保留上一次的内容。
  async function loadNotes() {
    try {
      notes.value = await listOfficeTasks('open', NOTES_SHOWN, 'note');
    } catch (err) {
      console.warn('[today] notes load failed', err);
    }
  }

  async function loadMails() {
    if (!can('office.mail')) {
      mails.value = [];
      mailsStatus.value = 'denied';
      return;
    }
    try {
      const res = await listMailMessages({ pageSize: MAILS_SHOWN });
      mails.value = res.items;
      mailTotal.value = res.total;
      mailsStatus.value = 'ok';
    } catch (err) {
      console.warn('[today] mails load failed', err);
      mailsStatus.value = 'error';
    }
  }

  async function loadDoneToday() {
    const { start, end } = dayBounds(new Date());
    const startMs = start.getTime();
    const endMs = end.getTime();
    const [doneRes, usageRes] = await Promise.allSettled([
      listOfficeTasks('done', TASKS_FETCH_LIMIT),
      getModelUsageOverview({ range: '1d' }),
    ]);
    if (doneRes.status === 'rejected') {
      console.warn('[today] doneToday load failed', doneRes.reason);
      doneToday.value = { ...doneToday.value, status: 'error' };
      return;
    }
    let ai = 0;
    let me = 0;
    for (const task of doneRes.value) {
      if (task.source === 'note') continue;
      const updatedMs = new Date(task.updated_at).getTime();
      if (Number.isNaN(updatedMs) || updatedMs < startMs || updatedMs >= endMs) continue;
      if (task.assignee_kind || task.session_id) ai += 1;
      else me += 1;
    }
    const costReady = usageRes.status === 'fulfilled';
    const costMicroUsd = costReady ? usageRes.value.today.total_cost_micro_usd : 0;
    doneToday.value = {
      total: ai + me,
      ai,
      me,
      costMicroUsd,
      costReady,
      status: 'ok',
    };
  }

  async function refresh(): Promise<void> {
    const taskBlocks = [loadTasks(), loadDelegated(), loadNotes()];
    await Promise.all(scope === 'tasks' ? taskBlocks : [...taskBlocks, loadEvents(), loadCron(), loadDoneToday()]);
  }

  /** 记一笔；失败时返回错误文案，成功返回空串。 */
  async function addNote(text: string): Promise<string> {
    const trimmed = text.trim();
    if (!trimmed) return '';
    try {
      const created = await createOfficeTask(trimmed, '', 'note');
      notes.value = [created, ...notes.value].slice(0, NOTES_SHOWN);
      return '';
    } catch (err) {
      return parseKratosApiError(err).message || 'error';
    }
  }

  /** 收起一条记录（标记完成后不再显示）。 */
  async function dismissNote(id: string): Promise<void> {
    try {
      await setOfficeTaskStatus(id, 'done');
      notes.value = notes.value.filter((note) => note.id !== id);
      void loadNotes();
    } catch (err) {
      console.warn('[today] note dismiss failed', err);
    }
  }

  /** 指令栏刚交办成功：先把这条放进「交办中」，再向服务端对一次账。 */
  /** 别处（指令栏、Ctrl+K 指令面板）刚建好的任务 / 记录 / 交办，就地放进对应列表。 */
  function ingest(intent: 'task' | 'note' | 'delegate', task: OfficeTaskRow | null): void {
    if (!task) {
      if (intent === 'delegate') void loadDelegated();
      return;
    }
    if (intent === 'delegate') trackDelegation(task);
    else if (intent === 'note')
      notes.value = [task, ...notes.value.filter((n) => n.id !== task.id)].slice(0, NOTES_SHOWN);
    else tasks.value = [task, ...tasks.value.filter((x) => x.id !== task.id)];
  }

  function trackDelegation(task: OfficeTaskRow): void {
    const [row] = classifyOfficeDelegated([task], []);
    if (row) delegated.value = sortDelegated([row, ...delegated.value.filter((d) => d.id !== row.id)]);
    delegatedStatus.value = 'ok';
    void loadDelegated();
  }

  /** 验收通过一条指令栏交办的任务；失败时返回错误文案，成功返回空串。 */
  async function acceptDelegated(officeTaskId: string): Promise<string> {
    if (taskBusy.value.has(officeTaskId)) return '';
    taskBusy.value = new Set(taskBusy.value).add(officeTaskId);
    try {
      await setOfficeTaskStatus(officeTaskId, 'done');
      delegated.value = delegated.value.filter((row) => row.officeTaskId !== officeTaskId);
      return '';
    } catch (err) {
      return parseKratosApiError(err).message || 'error';
    } finally {
      const next = new Set(taskBusy.value);
      next.delete(officeTaskId);
      taskBusy.value = next;
    }
  }

  /** 新建一条我的任务；失败时 error 是错误文案。 */
  async function addTask(title: string, dueAt = '', body = ''): Promise<{ error: string; task: OfficeTaskRow | null }> {
    const trimmed = title.trim();
    if (!trimmed) return { error: '', task: null };
    try {
      const created = await createOfficeTask(trimmed, body.trim(), 'manual', dueAt);
      tasks.value = [created, ...tasks.value];
      return { error: '', task: created };
    } catch (err) {
      return { error: parseKratosApiError(err).message || 'error', task: null };
    }
  }

  /** 更新任务（如截止时间 / 标题 / 说明）。 */
  async function patchTask(
    id: string,
    patch: { title?: string; body?: string; dueAt?: string },
  ): Promise<string> {
    if (taskBusy.value.has(id)) return '';
    taskBusy.value = new Set(taskBusy.value).add(id);
    try {
      const updated = await updateOfficeTask(id, patch);
      tasks.value = tasks.value.map((t) => (t.id === id ? updated : t));
      return '';
    } catch (err) {
      return parseKratosApiError(err).message || 'error';
    } finally {
      const next = new Set(taskBusy.value);
      next.delete(id);
      taskBusy.value = next;
    }
  }

  /** 删除一条任务。 */
  async function removeTask(id: string): Promise<string> {
    if (taskBusy.value.has(id)) return '';
    taskBusy.value = new Set(taskBusy.value).add(id);
    try {
      await deleteOfficeTask(id);
      tasks.value = tasks.value.filter((t) => t.id !== id);
      return '';
    } catch (err) {
      return parseKratosApiError(err).message || 'error';
    } finally {
      const next = new Set(taskBusy.value);
      next.delete(id);
      taskBusy.value = next;
    }
  }

  /** 开始 / 完成 / 退回待办：成功后就地改列表；失败时保留并返回错误文案。 */
  async function setTaskStatus(id: string, status: OfficeTaskStatus): Promise<string> {
    if (taskBusy.value.has(id)) return '';
    taskBusy.value = new Set(taskBusy.value).add(id);
    try {
      const updated = await setOfficeTaskStatus(id, status);
      tasks.value =
        status === 'done'
          ? tasks.value.filter((task) => task.id !== id)
          : tasks.value.map((t) => (t.id === id ? updated : t));
      return '';
    } catch (err) {
      return parseKratosApiError(err).message || 'error';
    } finally {
      const next = new Set(taskBusy.value);
      next.delete(id);
      taskBusy.value = next;
    }
  }

  /** 勾选完成：成功后从列表移除；失败时保留并返回错误文案。 */
  async function completeTask(id: string): Promise<string> {
    const err = await setTaskStatus(id, 'done');
    if (!err && scope === 'all') void loadDoneToday();
    return err;
  }

  /** 撤销刚才的完成（重开任务）。 */
  async function reopenTask(id: string): Promise<void> {
    try {
      const reopened = await setOfficeTaskStatus(id, 'open');
      if (!tasks.value.some((task) => task.id === id)) tasks.value = [reopened, ...tasks.value];
    } catch (err) {
      console.warn('[today] task reopen failed', err);
    }
  }

  const delegatedCounts = computed(() => {
    const out = { stuck: 0, review: 0, running: 0 };
    for (const row of delegated.value) out[row.state] += 1;
    return out;
  });

  function onVisibility() {
    if (!document.hidden) void refresh();
  }

  onMounted(() => {
    void refresh();
    timer = setInterval(() => {
      if (!document.hidden) void refresh();
    }, POLL_INTERVAL_MS);
    liveTimer = setInterval(() => {
      if (!document.hidden && delegated.value.some((row) => row.state === 'running')) void loadDelegated();
    }, LIVE_POLL_MS);
    document.addEventListener('visibilitychange', onVisibility);
  });

  watch(
    () => nav.permissions.join(','),
    () => void refresh(),
  );

  onUnmounted(() => {
    if (timer) clearInterval(timer);
    if (liveTimer) clearInterval(liveTimer);
    document.removeEventListener('visibilitychange', onVisibility);
  });

  return {
    ingest,
    events,
    eventsStatus,
    cron,
    tasks,
    tasksStatus,
    taskBusy,
    delegated,
    aiTasks,
    delegatedStatus,
    delegatedCounts,
    loadDelegated,
    setTaskStatus,
    notes,
    mails,
    mailTotal,
    mailsStatus,
    doneToday,
    loadDoneToday,
    refresh,
    addTask,
    patchTask,
    removeTask,
    addNote,
    dismissNote,
    trackDelegation,
    acceptDelegated,
    completeTask,
    reopenTask,
  };
}
