/**
 * 企业级智能业务指挥中心数据编排：
 *   - 组织树 + Agent 名册（优先 GET /v1/ceoboard/org-graph 一次返回含总经理巡视汇报，回退前端拼装）
 *   - 全量工作台项目（含已关联子公司与集团直管项目，自动推算健康度与进度偏差）
 *   - 本人待办任务 + AI 交办队列 + 收件箱待拍板
 *   - AI 遥测总览（range=7d：一次拿齐今日 / 昨日 / 本月累计 / 7日趋势 / 预算池 / 低效模型洞察）
 */
import { computed, onMounted, onUnmounted, ref, shallowRef } from 'vue';
import { listAgentsPaged } from '../agents/api';
import { listInbox } from '../approval/api';
import { fetchOrgGraph } from '../ceoboard/company';
import { listCronTasks, parseCronMetadata } from '../cron/api';
import { listOfficeProjects, listOfficeTasks } from '../office/api';
import type { OfficeProjectRow, OfficeTaskRow } from '../office/types';
import { listTaskSituations } from '../session/api';
import { classifyOfficeDelegated } from '../today/logic';
import { getModelUsageOverview, listTopAgentUsage } from '../usage/api';
import type { ModelUsageOverview } from '../usage/types';
import { createOrganizationService } from '../../services';
import {
  buildBoard,
  GM_REPORT_SOURCE,
  type AgentInput,
  type Board,
  type CronInput,
  type InboxInput,
  type OrgTreeInput,
  type PartialSource,
  type UsageInput,
  type WorkInput,
} from './tree';

export type TreeStatus = 'loading' | 'ok' | 'error';
export const BOARD_PROJECT_LIMIT = 200;

function boardSource<T>() {
  const data = shallowRef<T>();
  const status = ref<TreeStatus>('loading');
  async function load(read: () => Promise<T>) {
    try {
      data.value = await read();
      status.value = 'ok';
      return true;
    } catch {
      status.value = 'error';
      return false;
    }
  }
  return { data, status, load };
}

const POLL_INTERVAL_MS = 60_000;
const MIN_REFRESH_GAP_MS = 15_000;
const FETCH_LIMIT = 100;
const AGENT_PAGE = 500;
const USAGE_LIMIT = 200;

async function loadAllAgents(): Promise<AgentInput[]> {
  const out: AgentInput[] = [];
  for (let offset = 0; ; offset += AGENT_PAGE) {
    const page = await listAgentsPaged({ limit: AGENT_PAGE, offset });
    out.push(...page.items);
    if (page.items.length < AGENT_PAGE || out.length >= page.total) return out;
  }
}

async function loadWork(): Promise<WorkInput[]> {
  const tasks = await listOfficeTasks('open', FETCH_LIMIT, 'delegate', '', { skipErrorNotify: true });
  if (tasks.length === 0) return [];
  const { items: situations } = await listTaskSituations({ limit: FETCH_LIMIT });
  const byId = new Map(tasks.map((task) => [task.id, task]));
  return classifyOfficeDelegated(tasks, situations).map((row) => {
    const task = byId.get(row.officeTaskId ?? '');
    return {
      id: row.id,
      title: row.title,
      assignee_kind: task?.assignee_kind ?? '',
      assignee_id: task?.assignee_id ?? '',
      state: row.state,
      at: row.at,
      to: row.to,
    };
  });
}

async function loadUsage(): Promise<UsageInput[]> {
  const rows = await listTopAgentUsage({ range: 'today', limit: USAGE_LIMIT });
  return rows
    .filter((row) => row.agent_id)
    .map((row) => ({
      agentId: row.agent_id,
      calls: row.call_count,
      tokens: row.total_tokens,
      costMicro: row.total_cost_micro_usd,
    }));
}

function backfillBoardTokens(board: Board, usageRows: readonly UsageInput[]): Board {
  if (!usageRows.length) return board;
  const hasNativeTokens = (board.me.tokens ?? 0) > 0 || board.companies.some((c) => (c.tokens ?? 0) > 0);
  if (hasNativeTokens) return board;
  const tokById = new Map(usageRows.map((u) => [u.agentId, u.tokens ?? 0]));
  let meTokens = 0;
  const seenMe = new Set<string>();
  const companies = board.companies.map((co) => {
    const seenCo = new Set<string>();
    let coTokens = 0;
    const patchAgent = (a: typeof co.ceo) => {
      if (!a) return null;
      const tok = a.tokens || tokById.get(a.id) || 0;
      if (!seenCo.has(a.id)) {
        seenCo.add(a.id);
        coTokens += tok;
      }
      if (!seenMe.has(a.id)) {
        seenMe.add(a.id);
        meTokens += tok;
      }
      return { ...a, tokens: tok };
    };
    const ceo = patchAgent(co.ceo);
    const depts = co.depts.map((d) => {
      const seenDept = new Set<string>();
      let deptTokens = 0;
      const agents = d.agents.map((ag) => {
        const patched = patchAgent(ag)!;
        if (!seenDept.has(patched.id)) {
          seenDept.add(patched.id);
          deptTokens += patched.tokens;
        }
        return patched;
      });
      const lead = d.lead ? (agents.find((x) => x.id === d.lead?.id) ?? patchAgent(d.lead)) : null;
      return { ...d, lead, agents, tokens: d.tokens || deptTokens };
    });
    return { ...co, ceo, depts, tokens: co.tokens || coTokens };
  });
  return {
    companies,
    me: { ...board.me, tokens: board.me.tokens || meTokens },
  };
}

export function useCompanyTree() {
  const status = ref<TreeStatus>('loading');
  const partial = ref<PartialSource[]>([]);
  const nowIso = ref(new Date().toISOString());
  const graph = ref<Board | null>(null);

  const orgTree = ref<OrgTreeInput[]>([]);
  const agents = ref<AgentInput[]>([]);
  const inbox = ref<InboxInput[]>([]);
  const inboxTotal = ref(0);
  const work = ref<WorkInput[]>([]);
  const cron = ref<CronInput[]>([]);
  const usage = ref<UsageInput[]>([]);

  const projects = boardSource<OfficeProjectRow[]>();
  const personalTasks = boardSource<OfficeTaskRow[]>();
  const telemetry = boardSource<ModelUsageOverview>();
  const refreshing = ref(false);
  const treeStale = ref(false);

  let timer: ReturnType<typeof setInterval> | null = null;
  let lastRefresh = 0;

  async function refresh() {
    if (refreshing.value) return;
    refreshing.value = true;
    lastRefresh = Date.now();
    try {
      await Promise.all([
        refreshTree(),
        // 拉取工作区全量项目（含已关联公司与集团直管项目），不再因 companyAssignedOnly 漏掉未归属公司的项目
        projects.load(() => listOfficeProjects({ limit: BOARD_PROJECT_LIMIT }, { skipErrorNotify: true })),
        personalTasks.load(() => listOfficeTasks('active', BOARD_PROJECT_LIMIT, '', '', { skipErrorNotify: true })),
        // range=7d 同时返回 today / yesterday / month / trends(7d) / quota_dashboard / inefficient_models
        telemetry.load(() => getModelUsageOverview({ range: '7d' }, { skipErrorNotify: true })),
      ]);
    } finally {
      refreshing.value = false;
    }
  }

  async function refreshTree(): Promise<void> {
    if (status.value === 'error') status.value = 'loading';
    const [graphRes, usageRes] = await Promise.allSettled([fetchOrgGraph(), loadUsage()]);
    if (graphRes.status === 'fulfilled') {
      const { companies, me, generatedAt, partial: graphPartial } = graphRes.value;
      const rawBoard: Board = { companies, me };
      graph.value = usageRes.status === 'fulfilled' ? backfillBoardTokens(rawBoard, usageRes.value) : rawBoard;
      nowIso.value = Number.isFinite(Date.parse(generatedAt)) ? generatedAt : new Date().toISOString();
      partial.value = graphPartial ?? [];
      status.value = 'ok';
      treeStale.value = false;
      return;
    }
    console.warn('[company] org graph unavailable, assembling in the browser', graphRes.reason);
    await assemble();
  }

  async function assemble(): Promise<void> {
    const [orgRes, agentRes, inboxRes, workRes, cronRes, usageRes] = await Promise.allSettled([
      createOrganizationService().ListOrganizationTree({}),
      loadAllAgents(),
      listInbox({ pageSize: 200 }),
      loadWork(),
      listCronTasks(),
      loadUsage(),
    ]);
    if (orgRes.status === 'rejected' || agentRes.status === 'rejected') {
      console.warn('[company] org tree or agents load failed', orgRes, agentRes);
      if (status.value !== 'ok') status.value = 'error';
      else treeStale.value = true;
      return;
    }
    nowIso.value = new Date().toISOString();
    graph.value = null;
    orgTree.value = (orgRes.value.items ?? []) as OrgTreeInput[];
    agents.value = agentRes.value;
    const failed: PartialSource[] = [];
    if (inboxRes.status === 'fulfilled') {
      inbox.value = inboxRes.value.items.filter((item) => item.source !== GM_REPORT_SOURCE);
      inboxTotal.value = inboxRes.value.total - (inboxRes.value.counts[GM_REPORT_SOURCE] ?? 0);
    } else failed.push('inbox');
    if (workRes.status === 'fulfilled') work.value = workRes.value;
    else failed.push('delegated');
    if (cronRes.status === 'fulfilled') {
      cron.value = cronRes.value
        .filter((row) => row.enabled && row.agent_id)
        .map((row) => ({ agentId: row.agent_id, nextRunAt: parseCronMetadata(row).next_run_at ?? '' }));
    } else failed.push('cron');
    if (usageRes.status === 'fulfilled') usage.value = usageRes.value;
    else failed.push('usage');
    partial.value = failed;
    status.value = 'ok';
    treeStale.value = false;
  }

  const board = computed(
    () =>
      graph.value ??
      buildBoard({
        orgTree: orgTree.value,
        agents: agents.value,
        inbox: inbox.value,
        inboxTotal: inboxTotal.value,
        work: work.value,
        cron: cron.value,
        usage: usage.value,
        now: new Date(nowIso.value),
      }),
  );

  function onVisibility() {
    if (!document.hidden && Date.now() - lastRefresh > MIN_REFRESH_GAP_MS) void refresh();
  }

  onMounted(() => {
    void refresh();
    timer = setInterval(() => {
      if (!document.hidden) void refresh();
    }, POLL_INTERVAL_MS);
    document.addEventListener('visibilitychange', onVisibility);
  });

  onUnmounted(() => {
    if (timer) clearInterval(timer);
    document.removeEventListener('visibilitychange', onVisibility);
  });

  return {
    status,
    partial,
    nowIso,
    board,
    refresh,
    refreshing,
    treeStale,
    projects,
    personalTasks,
    telemetry,
  };
}
