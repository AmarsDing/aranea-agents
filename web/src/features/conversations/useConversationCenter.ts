// 会话中心的数据：读各来源 → 拼成任务（model.ts）→ 定时刷新；以及按来源落到各自接口的归档、删除、恢复。
// 只用现成接口（P1）。读不到的来源不拦整页，只在 errors 里记一笔。
import { computed, onMounted, onUnmounted, reactive, ref } from 'vue';
import { listAgents } from '../agents/api';
import { cancelCodingTask, deleteCodingTask, listCodingTasks, reviewCodingTask } from '../coding/api';
import { closeTerminal, getRun, listRuns, type RunDetail } from '../fleet/api';
import { useFleet } from '../fleet/useFleet';
import { cancelGraphExecution, getGraphExecution } from '../graph/api';
import type { GraphExecution } from '../graph/types';
import {
  deleteOfficeTask,
  listOfficeTaskExecutions,
  listOfficeTasks,
  setOfficeTaskStatus,
  updateOfficeTask,
  type OfficeTaskExecutionRow,
} from '../office/api';
import {
  archiveSession,
  deleteSession,
  patchSessionMetadata,
  pinSession,
  restoreSession,
  searchSessions,
  unpinSession,
  updateSessionTitle,
} from '../session/api';
import { listCollections } from '../knowledge/api';
import type { KnowledgeCollection } from '../knowledge/types';
import type { Session } from '../session/types';
import { listTeams } from '../teams/api';
import { useNavStore } from '../../stores/nav';
import type { CodingTask } from '../../services/kratos/agentbridge/v1';
import type { OfficeTaskRow } from '../office/types';
import { parseMeta } from './handoff';
import { buildTasks, flat, type Bucket, type ConvTask, type Execution } from './model';

const POLL_MS = 30_000;
/** C1：会话分页读，每次「加载更多」加一页，上限与后端 MaxSessionSearchLimit 一致 */
const SESSION_PAGE = 100;
const SESSION_MAX = 500;
/** 后端搜索（标题 / 摘要 / 编号）一次最多拿回的会话数 */
const SEARCH_LIMIT = 50;
const CODING_LIMIT = 100;
/** 只展开最近的几次编排（每次要单独读一次详情） */
const RUN_LIMIT = 10;
/** 流程运行同样逐个读详情，只读最近派出的几次 */
const FLOW_LIMIT = 20;
/** C2：已结束的编排 / 流程详情不会再变，缓存住不再重读 */
const DONE_STATES = new Set(['completed', 'succeeded', 'success', 'failed', 'cancelled', 'canceled', 'stopped', 'done', 'error']);
const isDone = (status: string | undefined) => DONE_STATES.has(String(status ?? '').toLowerCase());

export type SourceKey = 'sessions' | 'office' | 'coding' | 'fleet' | 'flow';

export interface ActionResult {
  done: number;
  /** 这个来源不支持该操作、或当前状态不允许（如还在跑的会话不能归档） */
  skipped: number;
  failed: number;
}

export function useConversationCenter() {
  const nav = useNavStore();
  const fleet = useFleet();
  const canFleet = computed(() => nav.permissions.includes('*') || nav.permissions.includes('coding.manage'));

  const sessions = reactive(new Map<Bucket, Session[]>());
  /** C1：每个分区已读到第几页（limit）与后端返回的总数 */
  const sessionLimits = reactive(new Map<Bucket, number>());
  const sessionTotals = reactive(new Map<Bucket, number>());
  /** C1：后端搜索拿回的会话（不在已加载分页里的也能搜到） */
  const searchHits = ref<Session[]>([]);
  let searchSeq = 0;
  const agentNames = ref<Record<string, string>>({});
  const teamNames = ref<Record<string, string>>({});
  const officeTasks = ref<OfficeTaskRow[]>([]);
  const codingTasks = ref<CodingTask[]>([]);
  const runs = ref<RunDetail[]>([]);
  const flows = ref<GraphExecution[]>([]);
  const executions = ref<OfficeTaskExecutionRow[]>([]);
  const libraries = ref<KnowledgeCollection[]>([]);
  const loaded = ref(false);
  const errors = ref<SourceKey[]>([]);
  /** 已归档 / 回收站的会话按需读（切到那两个视图或搜索时） */
  const buckets = ref<Bucket[]>(['active']);

  const tasks = computed<ConvTask[]>(() => {
    const loadedSessions = buckets.value.flatMap((b) => sessions.get(b) ?? []);
    const seen = new Set(loadedSessions.map((s) => s.id));
    return buildTasks({
      sessions: [...loadedSessions, ...searchHits.value.filter((s) => !seen.has(s.id))],
      agentNames: agentNames.value,
      teamNames: teamNames.value,
      officeTasks: officeTasks.value,
      codingTasks: codingTasks.value,
      runs: runs.value,
      terminals: canFleet.value ? fleet.state.terminals : [],
      presets: fleet.state.presets,
      workspaces: fleet.state.workspaces,
      flows: flows.value,
      executions: executions.value,
    });
  });

  const limitOf = (b: Bucket) => sessionLimits.get(b) ?? SESSION_PAGE;
  /** 各分区还有多少条没读进来（界面提示「还有 N 条」） */
  const moreSessions = computed<Record<Bucket, number>>(() => {
    const out = {} as Record<Bucket, number>;
    for (const b of buckets.value) {
      out[b] = Math.max(0, (sessionTotals.get(b) ?? 0) - (sessions.get(b)?.length ?? 0));
    }
    return out;
  });

  async function loadBucket(b: Bucket) {
    const res = await searchSessions({ status: b, root_only: true, limit: limitOf(b) });
    sessions.set(b, res.items);
    sessionTotals.set(b, res.total);
  }

  /** 「加载更多」：这个分区多读一页 */
  async function loadMore(b: Bucket) {
    const next = Math.min(SESSION_MAX, limitOf(b) + SESSION_PAGE);
    if (next === limitOf(b)) return;
    sessionLimits.set(b, next);
    try {
      await loadBucket(b);
    } catch {
      errors.value = [...new Set([...errors.value, 'sessions' as SourceKey])];
    }
  }

  /** C1：搜索走后端 keyword（标题 / 摘要 / 编号），旧请求比新请求晚回来就丢掉 */
  async function searchRemote(keyword: string) {
    const seq = ++searchSeq;
    const kw = keyword.trim();
    if (!kw) {
      searchHits.value = [];
      return;
    }
    try {
      const res = await searchSessions({ keyword: kw, root_only: true, limit: SEARCH_LIMIT });
      if (seq === searchSeq) searchHits.value = res.items;
    } catch {
      if (seq === searchSeq) searchHits.value = [];
    }
  }

  async function loadNames() {
    const [agents, teams, libs] = await Promise.allSettled([
      listAgents({ limit: 500 }),
      listTeams(),
      listCollections({ limit: 100 }),
    ]);
    if (agents.status === 'fulfilled')
      agentNames.value = Object.fromEntries(agents.value.map((a) => [a.id, a.display_name || a.agent_key]));
    if (teams.status === 'fulfilled')
      teamNames.value = Object.fromEntries(teams.value.map((t) => [t.id, t.display_name || t.team_key]));
    if (libs.status === 'fulfilled') libraries.value = libs.value.items;
  }

  /** C2：编排详情按 id 缓存，已结束的不再重读 */
  const runCache = new Map<string, RunDetail>();
  async function loadRuns() {
    const recent = (await listRuns()).slice(0, RUN_LIMIT);
    const details = await Promise.allSettled(
      recent.map((r) => {
        const hit = runCache.get(r.id);
        return hit && isDone(hit.run.status) ? Promise.resolve(hit) : getRun(r.id);
      }),
    );
    runs.value = details.flatMap((d) => (d.status === 'fulfilled' ? [d.value] : []));
    for (const r of runs.value) runCache.set(r.run.id, r);
  }

  /** 流程运行没有「按任务查」的接口：从已读到的会话 metadata 里找出派出过的运行，逐个读（已结束的走缓存） */
  const flowCache = new Map<string, GraphExecution>();
  async function loadFlows() {
    const fromRows = [...executions.value]
      .reverse()
      .filter((e) => e.kind === 'graph_execution')
      .map((e) => e.ref_id);
    const fromMeta = [...sessions.values()]
      .flat()
      .sort((a, b) => b.updated_at.localeCompare(a.updated_at))
      .flatMap((s) => parseMeta(s.metadata_json).cc_links ?? [])
      .filter((l) => l.kind === 'flow')
      .map((l) => l.id);
    const ids = [...new Set([...fromRows, ...fromMeta])].slice(0, FLOW_LIMIT);
    if (!ids.length) {
      flows.value = [];
      return true;
    }
    const got = await Promise.allSettled(
      ids.map((id) => {
        const hit = flowCache.get(id);
        return hit && isDone(hit.status) ? Promise.resolve(hit) : getGraphExecution(id);
      }),
    );
    flows.value = got.flatMap((d) => (d.status === 'fulfilled' && d.value.executionId ? [d.value] : []));
    for (const f of flows.value) flowCache.set(f.executionId, f);
    return got.every((d) => d.status === 'fulfilled');
  }

  let lastRefresh = 0;
  let inflight: Promise<void> | null = null;
  let rerun = false;
  /**
   * C2：刷新串行化——在途时再来的请求不并发发起，只记一笔，当前这轮结束后再跑一轮；
   * 所有调用方拿到的是同一个 Promise，它在最后一轮结束后才 resolve，慢的旧响应不会盖掉新的。
   */
  function refresh(): Promise<void> {
    if (inflight) {
      rerun = true;
      return inflight;
    }
    inflight = (async () => {
      try {
        do {
          rerun = false;
          await refreshOnce();
        } while (rerun);
      } finally {
        inflight = null;
      }
    })();
    return inflight;
  }
  async function refreshOnce() {
    lastRefresh = Date.now();
    const failed = new Set<SourceKey>();
    const jobs: Promise<unknown>[] = [
      ...buckets.value.map((b) => loadBucket(b).catch(() => failed.add('sessions'))),
      Promise.all([listOfficeTasks('open', 100, 'delegate'), listOfficeTasks('done', 50, 'delegate')])
        .then(([open, done]) => (officeTasks.value = [...open, ...done]))
        .catch(() => failed.add('office')),
      listCodingTasks(CODING_LIMIT)
        .then((rows) => (codingTasks.value = rows))
        .catch(() => failed.add('coding')),
      // 关联表读不到（后端还是旧版）时退回 metadata 口径，不算读取失败
      listOfficeTaskExecutions()
        .then((rows) => (executions.value = rows))
        .catch(() => undefined),
    ];
    if (canFleet.value) jobs.push(loadRuns().catch(() => failed.add('fleet')));
    await Promise.all(jobs);
    if (!(await loadFlows().catch(() => false))) failed.add('flow');
    errors.value = [...failed];
    loaded.value = true;
  }

  /** 切到已归档 / 回收站视图或开始搜索时，补读那部分会话 */
  async function ensureBucket(bucket: Bucket) {
    if (buckets.value.includes(bucket)) return;
    buckets.value = [...buckets.value, bucket];
    try {
      await loadBucket(bucket);
    } catch {
      errors.value = [...new Set([...errors.value, 'sessions' as SourceKey])];
    }
  }

  // ——— 操作：按执行的来源分别落到各自的接口 ———
  async function each(list: ConvTask[], fn: (e: Execution) => Promise<boolean> | boolean): Promise<ActionResult> {
    const result: ActionResult = { done: 0, skipped: 0, failed: 0 };
    for (const e of list.flatMap(flat)) {
      try {
        if (await fn(e)) result.done++;
        else result.skipped++;
      } catch {
        result.failed++;
      }
    }
    await refresh();
    return result;
  }

  const live = (e: Execution) => e.status === 'running' || e.status === 'waiting';

  /** 归档：本平台会话归档（还在跑的不行）；编码任务验收为「归档」（还在跑的不行）；运行台终端不归档 */
  const archive = (list: ConvTask[]) =>
    each(list, async (e) => {
      if (e.bucket !== 'active' || live(e)) return false;
      if (e.kind === 'session') await archiveSession(e.refId);
      else if (e.kind === 'bridge') await reviewCodingTask(e.refId, 'archive');
      else return false;
      return true;
    });

  /** 取消归档 / 从回收站恢复：只有本平台会话能恢复（同一个接口两种都管） */
  const restore = (list: ConvTask[]) =>
    each(list, async (e) => {
      if (e.kind !== 'session' || e.bucket === 'active') return false;
      await restoreSession(e.refId);
      return true;
    });

  /** 按会话 ID 直接恢复（用于归档/删除后的「撤销」，不依赖操作前的旧 bucket 状态） */
  async function restoreSessionIds(sessionIds: string[]): Promise<ActionResult> {
    const unique = [...new Set(sessionIds.map((id) => id.trim()).filter(Boolean))];
    const result: ActionResult = { done: 0, skipped: 0, failed: 0 };
    for (const id of unique) {
      try {
        await restoreSession(id);
        result.done++;
      } catch {
        result.failed++;
      }
    }
    if (unique.length) await refresh();
    return result;
  }

  /** 删除：本平台会话进回收站；编码工具桥任务停止并物理清理；运行台终端关闭；流程停止并解绑；关联资料袋/交办壳一并清理 */
  async function remove(list: ConvTask[]): Promise<ActionResult> {
    const result: ActionResult = { done: 0, skipped: 0, failed: 0 };
    for (const task of list) {
      let taskCleared = true;
      for (const e of flat(task)) {
        try {
          if (e.kind === 'session') {
            if (e.bucket !== 'deleted') await deleteSession(e.refId);
            result.done++;
          } else if (e.kind === 'bridge') {
            await deleteCodingTask(e.refId);
            result.done++;
          } else if (e.kind === 'terminal') {
            await closeTerminal(e.refId);
            result.done++;
          } else if (e.kind === 'flow') {
            if (live(e)) {
              await cancelGraphExecution(e.refId).catch(() => undefined);
            }
            const carrierId = e.parentSessionId || task.recordId || task.anchorId || '';
            if (carrierId) {
              await deleteSession(carrierId).catch(() => undefined);
            }
            result.done++;
          } else {
            taskCleared = false;
            result.skipped++;
          }
        } catch {
          taskCleared = false;
          result.failed++;
        }
      }
      if (taskCleared) {
        if (task.recordId) {
          await deleteSession(task.recordId).catch(() => undefined);
        }
        if (task.officeId) {
          await deleteOfficeTask(task.officeId).catch(() => undefined);
        }
      }
    }
    await refresh();
    return result;
  }

  /** 收藏跟着任务里第一段本平台会话走（其他来源没有收藏字段） */
  async function togglePin(task: ConvTask): Promise<boolean> {
    const s = flat(task).find((e) => e.kind === 'session');
    if (!s) return false;
    await (s.pinned ? unpinSession(s.refId) : pinSession(s.refId));
    await refresh();
    return true;
  }

  /** 验收通过：交办登记置为完成（没登记成的记在资料袋上）；编码任务一并验收 */
  async function approve(task: ConvTask) {
    const jobs: Promise<unknown>[] = [];
    // 有工作台登记的置为完成；没有的记在资料袋或这段会话自己的 metadata 上
    const markId = task.officeId ? '' : (task.recordId ?? task.anchorId ?? '');
    if (task.officeId) jobs.push(setOfficeTaskStatus(task.officeId, 'done'));
    else if (markId) jobs.push(patchSessionMetadata(markId, { merge: { cc_reviewed: true } }));
    for (const e of flat(task))
      if (e.kind === 'bridge' && e.status === 'done')
        jobs.push(reviewCodingTask(e.refId, 'approve').catch(() => undefined)); // 已取消 / 已验收的会被拒，不算失败
    await Promise.all(jobs);
    await refresh();
  }

  /** 重命名任务：同步更新交办登记标题与主会话标题 */
  async function rename(task: ConvTask, nextTitle: string): Promise<boolean> {
    const title = nextTitle.trim();
    if (!title || title === task.title) return false;
    const jobs: Promise<unknown>[] = [];
    if (task.officeId) {
      jobs.push(updateOfficeTask(task.officeId, { title }));
    }
    const sessionIds = new Set<string>();
    if (task.recordId) sessionIds.add(task.recordId);
    if (task.anchorId) sessionIds.add(task.anchorId);
    const primarySession = flat(task).find((e) => e.kind === 'session');
    if (primarySession) sessionIds.add(primarySession.refId);
    for (const sid of sessionIds) {
      jobs.push(updateSessionTitle(sid, title));
    }
    if (!jobs.length) return false;
    await Promise.all(jobs);
    await refresh();
    return true;
  }

  /** 为任务/会话绑定工作空间（来自「工作台 › 资料」的资料库与目录），同步写入任务下所有会话 metadata 供 Agent 全工具读取 */
  async function bindWorkspace(
    task: ConvTask,
    binding: { libId: string; dir: string; name: string },
  ): Promise<boolean> {
    const sessionIds = new Set<string>();
    for (const e of flat(task)) {
      if (e.kind === 'session' && e.refId) sessionIds.add(e.refId);
    }
    if (!sessionIds.size) {
      const fallbackId = task.anchorId || task.recordId || '';
      if (fallbackId) sessionIds.add(fallbackId);
    }
    if (!sessionIds.size) throw new Error('no session to bind');
    const patch = {
      cc_workspace_lib_id: binding.libId,
      cc_workspace_dir: binding.dir,
      cc_workspace_name: binding.name,
    };
    // B6：只合并这三个键，不再整份覆盖（交接后马上绑目录时不会把 cc_links 盖掉）
    const results = await Promise.allSettled(
      [...sessionIds].map((sid) => patchSessionMetadata(sid, { merge: patch })),
    );
    await refresh();
    // C8：一段都没写成就把原因抛给调用方提示并回退，不再只留在本地
    if (!results.some((r) => r.status === 'fulfilled')) {
      const firstErr = results.find((r): r is PromiseRejectedResult => r.status === 'rejected');
      throw firstErr?.reason ?? new Error('bind workspace failed');
    }
    return true;
  }

  async function stop(e: Execution) {
    if (e.kind === 'bridge') await cancelCodingTask(e.refId);
    else if (e.kind === 'flow') await cancelGraphExecution(e.refId);
    await refresh();
  }

  // ——— 刷新节奏：30 秒 + 切回页面；指令面板做完事由页面自己刷新并定位（C2：不再重复监听） ———
  let timer: ReturnType<typeof setInterval> | null = null;
  let polling = false;
  // 切回页面时刷新，但 10 秒内刚刷过就不再刷（有的环境会频繁切换可见状态）
  const onVisible = () => {
    if (!document.hidden && Date.now() - lastRefresh > 10_000) void refresh();
  };
  onMounted(() => {
    void loadNames();
    void refresh();
    if (canFleet.value) {
      fleet.startPolling();
      polling = true;
    }
    timer = setInterval(() => {
      if (!document.hidden) void refresh();
    }, POLL_MS);
    document.addEventListener('visibilitychange', onVisible);
  });
  onUnmounted(() => {
    if (timer) clearInterval(timer);
    if (polling) fleet.stopPolling();
    document.removeEventListener('visibilitychange', onVisible);
  });

  return {
    tasks,
    agentNames,
    teamNames,
    loaded,
    errors,
    canFleet,
    presets: computed(() => fleet.state.presets),
    workspaces: computed(() => fleet.state.workspaces),
    libraries,
    moreSessions,
    refresh,
    ensureBucket,
    loadMore,
    searchRemote,
    archive,
    restore,
    restoreSessionIds,
    remove,
    rename,
    bindWorkspace,
    togglePin,
    approve,
    stop,
    focusTerminal: fleet.focusTerminal,
  };
}
