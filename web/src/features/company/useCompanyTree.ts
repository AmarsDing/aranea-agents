/**
 * 看板总览的数据编排：组织树 + Agent 名册是骨架（任一读不到就没有图）；
 * 收件箱、交办登记（及其执行态）、定时任务、今日用量、经营信号是挂在骨架上的补充，
 * 各自失败只降级、不拦图。先试后端 GET /v1/ceoboard/org-graph 一次拼好的图（含总经理巡视 / 汇报），
 * 读不到（含旧后端 404）才在前端拼。
 */
import { computed, onMounted, onUnmounted, ref, shallowRef } from 'vue';
import { listAgentsPaged } from '../agents/api';
import { listInbox } from '../approval/api';
import { fetchCompanySnapshot, fetchOrgGraph } from '../ceoboard/company';
import type { CompanySnapshot } from '../ceoboard/types';
import { listCronTasks, parseCronMetadata } from '../cron/api';
import { listOfficeProjects, listOfficeTasks } from '../office/api';
import type { OfficeProjectRow } from '../office/types';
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
// 切回页面时的刷新闸：内置浏览器会频繁切换 visibility，避免每两三秒打一轮请求
const MIN_REFRESH_GAP_MS = 15_000;
const FETCH_LIMIT = 100;
const AGENT_PAGE = 500;
// shortcut: 今日用量只取花费前 200 个 Agent（接口上限）；今天跑过的 Agent 超过 200 个时再改成分页
const USAGE_LIMIT = 200;

/** 整个名册（接口一页最多 500 个）；只取第一页时多数 Agent 不会出现在图上。 */
async function loadAllAgents(): Promise<AgentInput[]> {
  const out: AgentInput[] = [];
  for (let offset = 0; ; offset += AGENT_PAGE) {
    const page = await listAgentsPaged({ limit: AGENT_PAGE, offset });
    out.push(...page.items);
    if (page.items.length < AGENT_PAGE || out.length >= page.total) return out;
  }
}

async function loadWork(): Promise<WorkInput[]> {
  const tasks = await listOfficeTasks('open', FETCH_LIMIT, 'delegate');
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

/** 若后端 org-graph 尚未重编返回 tokens 字段，由前端今日用量表按 agent_id 补齐并向上汇总。 */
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
  /** 后端 org-graph 给的整张图；为 null 时用下面的七个来源在前端拼 */
  const graph = ref<Board | null>(null);

  const orgTree = ref<OrgTreeInput[]>([]);
  const agents = ref<AgentInput[]>([]);
  const inbox = ref<InboxInput[]>([]);
  const inboxTotal = ref(0);
  const work = ref<WorkInput[]>([]);
  const cron = ref<CronInput[]>([]);
  const usage = ref<UsageInput[]>([]);
  const business = boardSource<CompanySnapshot>();
  const projects = boardSource<OfficeProjectRow[]>();
  const telemetry = boardSource<ModelUsageOverview>();
  const signals = computed(() => business.data.value?.anomalies ?? []);
  const refreshing = ref(false);
  const treeStale = ref(false);

  let timer: ReturnType<typeof setInterval> | null = null;
  let lastRefresh = 0;

  async function refresh() {
    if (refreshing.value) return;
    refreshing.value = true;
    lastRefresh = Date.now();
    const businessRead = business.load(fetchCompanySnapshot);
    try {
      await Promise.all([
        refreshTree(businessRead),
        projects.load(() =>
          listOfficeProjects({ limit: BOARD_PROJECT_LIMIT, companyAssignedOnly: true }, { skipErrorNotify: true }),
        ),
        telemetry.load(() => getModelUsageOverview({ range: 'today' }, { skipErrorNotify: true })),
      ]);
    } finally {
      refreshing.value = false;
    }
  }

  async function refreshTree(businessRead: Promise<boolean>): Promise<void> {
    if (status.value === 'error') status.value = 'loading';
    // 后端一次拼好的图（含总经理巡视 / 汇报）优先；读不到（含旧后端 404）回落到下面的七接口拼装。
    const [graphRes, usageRes] = await Promise.allSettled([fetchOrgGraph(), loadUsage()]);
    if (graphRes.status === 'fulfilled') {
      const { companies, me, generatedAt, partial: graphPartial } = graphRes.value;
      const rawBoard: Board = { companies, me };
      graph.value = usageRes.status === 'fulfilled' ? backfillBoardTokens(rawBoard, usageRes.value) : rawBoard;
      nowIso.value = Number.isFinite(Date.parse(generatedAt)) ? generatedAt : new Date().toISOString();
      partial.value = graphPartial ?? [];
      status.value = 'ok';
      treeStale.value = false;
      if (!(await businessRead)) partial.value = [...partial.value, 'signals'];
      return;
    }
    console.warn('[company] org graph unavailable, assembling in the browser', graphRes.reason);
    await assemble();
    if (!(await businessRead) && !partial.value.includes('signals')) partial.value = [...partial.value, 'signals'];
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
      // 已有旧图时保留旧图，只有首次就失败才显示读取失败。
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

  return { status, partial, nowIso, board, signals, refresh, refreshing, treeStale, business, projects, telemetry };
}
