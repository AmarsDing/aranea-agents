// 会话中心（工作台 › 对话）的数据口径：把各来源的会话拼成「任务 → 执行」。
// 设计：docs/aranea-agents/design/2026-11-17-三大模块重设计/07-会话中心.md §10
//   任务 = 一件要办成的事；执行 = 一个执行者（本平台智能体 / 编码工具）的一段会话。
//   P1 只用现成接口：本平台会话、工作台交办登记、编码工具桥任务、运行台编排与终端；在前端拼装。
import type { CodingTask } from '../../services/kratos/agentbridge/v1';
import type { AgentPreset, RunDetail, Terminal, Workspace } from '../fleet/api';
import type { GraphExecution } from '../graph/types';
import type { OfficeTaskExecutionRow } from '../office/api';
import type { OfficeTaskRow } from '../office/types';
import type { Session } from '../session/types';
import { parseMeta, type CcLink, type Deliverable } from './handoff';

export type ExecKind = 'session' | 'bridge' | 'terminal' | 'flow';
export type ExecStatus = 'waiting' | 'running' | 'failed' | 'done' | 'idle';
export type Bucket = 'active' | 'archived' | 'deleted';
export type TaskOrigin = 'office' | 'run' | 'auto';
/** waiting/failure 的原因代码，由页面翻成文案（不在这里写中文） */
export type ExecReason =
  | ''
  | 'tool_confirmation'
  | 'clarification'
  | 'agent_awaiting_reply'
  | 'approval'
  | 'input'
  | 'cancelled';

export interface Execution {
  /** `${kind}:${refId}`，页面里唯一 */
  id: string;
  kind: ExecKind;
  refId: string;
  /** 执行者：编码工具用工具键（cc / cx / wb / ds / gk / 其他工具 id），本平台用 `agent:<id>` / `team:<id>`，流程用 `flow:<graphId>` */
  executor: string;
  executorName: string;
  what: string;
  model: string;
  status: ExecStatus;
  reason: ExecReason;
  /** 失败原因、最近一句等原文（来自数据，不翻译） */
  detail: string;
  start: string;
  last: string;
  turns: number;
  tokens: number;
  inputTokens?: number;
  outputTokens?: number;
  toolCalls?: number;
  contextRatio?: number;
  costUsd: number;
  bucket: Bucket;
  pinned: boolean;
  agentId: string;
  workspaceId: string;
  /** 关联的「资料」目录库 ID（与工作台 › 资料统一） */
  workspaceLibId?: string;
  /** 关联的「资料」子目录路径 */
  workspaceDir?: string;
  /** 关联的工作空间显示名 */
  workspaceName?: string;
  /** 编码任务：发起它的会话 */
  parentSessionId: string;
  project: string;
  /** 这次执行收到的交接单原文（会话中心派出的才有） */
  hand: string;
  /** 已确认完成：编码工具桥任务验收过（通过 / 归档），或会话被标为已确认 */
  reviewed?: boolean;
}

export interface ConvTask {
  id: string;
  title: string;
  origin: TaskOrigin;
  project: string;
  /** 执行的先后；内层数组是并行的一组（编排里的多个 worker） */
  chain: (Execution | Execution[])[];
  /** 交给下一位时挂到哪段会话：资料袋会话，或任务里的承载会话；没有会话的任务为空 */
  anchorId?: string;
  /** 资料袋会话（会话中心新建的任务才有）：任务的「你给的」资料都在这里 */
  recordId?: string;
  /** 工作台交办登记 */
  officeId?: string;
  /** 交办登记已完成，或已验收 */
  officeDone?: boolean;
  /** 做完交回什么；选了才需要验收 */
  deliver?: Deliverable[];
}

export interface Sources {
  sessions: Session[];
  agentNames: Record<string, string>;
  teamNames: Record<string, string>;
  officeTasks: OfficeTaskRow[];
  codingTasks: CodingTask[];
  runs: RunDetail[];
  terminals: Terminal[];
  presets: AgentPreset[];
  workspaces: Workspace[];
  /** 交办面板派出的流程运行（逐个读的详情）；没读到的不显示 */
  flows?: GraphExecution[];
  /** 任务 ↔ 执行关联表：哪条记录属于哪个工作台任务（P1 起的正式口径；没有行的老数据走 metadata） */
  executions?: OfficeTaskExecutionRow[];
}

// ——— 执行者 ———
// 编码工具在不同来源里叫法不一样，统一成一个键
const TOOL_KEYS: Record<string, string> = {
  claude: 'cc',
  claude_code: 'cc',
  codex: 'cx',
  codebuddy: 'wb',
  workbuddy: 'wb',
  deepseek: 'ds',
  dsh: 'ds',
  grok: 'gk',
  agy: 'antigravity',
};
const TOOL_NAMES: Record<string, string> = {
  cc: 'Claude Code',
  cx: 'Codex',
  wb: 'WorkBuddy',
  ds: 'DeepSeek Harness',
  gk: 'Grok',
  antigravity: 'Antigravity',
  doubao: '豆包 CLI',
  gemini: 'Gemini CLI',
  qoder: 'Qoder CLI',
  cursor: 'Cursor CLI',
  trae: 'TRAE CLI',
};
export const KNOWN_TOOLS = ['cc', 'cx', 'wb', 'ds', 'gk'] as const;
export const toolKey = (raw: string) => {
  const clean = raw.trim().replace(/^(fleet:|cli_)/, '');
  return TOOL_KEYS[raw] ?? TOOL_KEYS[clean] ?? clean;
};
export const toolName = (key: string, presets: AgentPreset[] = []) =>
  presets.find((p) => p.id === key)?.label ?? TOOL_NAMES[key] ?? key;
/** 执行者筛选用的分组：本平台智能体 / 团队都归「ag」，各个流程都归「flow」 */
export const executorGroup = (executor: string) =>
  executor.startsWith('agent:') || executor.startsWith('team:')
    ? 'ag'
    : executor.startsWith('flow:')
      ? 'flow'
      : executor;

// ——— 各来源 → 执行 ———
const n = (v: unknown) => (typeof v === 'number' && Number.isFinite(v) ? v : 0);

export function sessionStatus(s: Pick<Session, 'status' | 'status_reason'>): {
  status: ExecStatus;
  reason: ExecReason;
} {
  const reason = String(s.status_reason ?? '');
  switch (s.status) {
    case 'running':
      return { status: 'running', reason: '' };
    case 'awaiting_confirmation':
      return {
        status: 'waiting',
        reason: reason === 'clarification' || reason === 'agent_awaiting_reply' ? reason : 'tool_confirmation',
      };
    case 'interrupted':
      return reason === 'user_cancelled' ? { status: 'done', reason: 'cancelled' } : { status: 'failed', reason: '' };
    case 'completed':
      return { status: 'done', reason: '' };
    default:
      return { status: 'idle', reason: '' };
  }
}

const bucketOf = (s: Pick<Session, 'archived_at' | 'deleted_at'>): Bucket =>
  s.deleted_at ? 'deleted' : s.archived_at ? 'archived' : 'active';

export function fromSession(s: Session, src: Pick<Sources, 'agentNames' | 'teamNames'>): Execution {
  const { status, reason } = sessionStatus(s);
  const team = s.owner_type === 'team' && s.team_id;
  const meta = parseMeta(s.metadata_json);
  return {
    id: `session:${s.id}`,
    kind: 'session',
    refId: s.id,
    executor: team ? `team:${s.team_id}` : `agent:${s.agent_id}`,
    executorName: (team ? src.teamNames[s.team_id] : src.agentNames[s.agent_id]) || s.agent_id || s.team_id,
    what: s.title,
    model: s.model || s.provider || '',
    status,
    reason,
    detail: status === 'failed' ? String(s.status_reason ?? '') : s.summary,
    start: s.created_at,
    last: s.last_message_at || s.updated_at || s.created_at,
    turns: n(s.run_count),
    tokens: n(s.total_tokens),
    inputTokens: n(s.input_tokens),
    outputTokens: n(s.output_tokens),
    toolCalls: n(s.tool_call_count),
    contextRatio: typeof s.context_used_ratio === 'number' ? s.context_used_ratio : 0,
    costUsd: n(s.total_cost_micro_usd) / 1e6,
    bucket: bucketOf(s),
    pinned: Boolean(s.pinned || s.pinned_at),
    agentId: s.agent_id,
    workspaceId: '',
    workspaceLibId: meta.cc_workspace_lib_id ?? '',
    workspaceDir: meta.cc_workspace_dir ?? '',
    workspaceName: meta.cc_workspace_name ?? '',
    parentSessionId: '',
    project: '',
    hand: meta.cc_hand ?? '',
  };
}

// ——— 编码任务用户输入提纯（剥离后台自动注入的 <coding_memory>、接力长模板与【任务】结构化外壳） ———
export interface ParsedCodingPrompt {
  /** 用户真实输入的核心文本（对话气泡直接展示） */
  userText: string;
  /** 左侧列表与执行卡片上的单行清爽标题 */
  headline: string;
  /** 接力任务时提取的上一轮简短要求（仅作折叠轻标签，不混入用户气泡正文） */
  previousAsk: string;
  /** 结构化派单里的期望交付物（【做完交回】） */
  deliverable: string;
  /** 是否剥离过后台自动注入的 <coding_memory> */
  hasMemoryCue: boolean;
}

const CODING_MEMORY_BLOCK_RE = /<coding_memory>[\s\S]*?(?:<\/coding_memory>\s*|$)/gi;
const CONTINUE_HEADER_RE = /^这是(?:接着上一轮的编码任务继续做|接手\s+.+?\s+没做完的编码任务|从检查点重新做一次)。/;

function stripMemoryBlocks(raw: string): { text: string; stripped: boolean } {
  let stripped = false;
  const cleaned = raw.replace(CODING_MEMORY_BLOCK_RE, () => {
    stripped = true;
    return '';
  });
  return { text: cleaned.trim(), stripped };
}

function cleanHeadline(text: string): string {
  const first =
    text
      .split('\n')
      .map((l) => l.replace(/^[#>*\-\d.\s]+/, '').trim())
      .find(Boolean) ?? '';
  return first.slice(0, 80);
}

function isShortContinuationReply(s: string): boolean {
  const clean = s.replace(/^\[Follow-up\]\s*/i, '').trim();
  if (!clean) return true;
  if (/^(继续|重试|再试一次|接着做|继续执行|重新执行|好|好的|可以|行|继续吧|continue|retry|ok|yes)$/i.test(clean)) {
    return true;
  }
  return clean.length <= 4;
}

export function extractUserPrompt(rawPrompt: string): ParsedCodingPrompt {
  const { text: withoutMem, stripped } = stripMemoryBlocks(rawPrompt ?? '');
  let body = withoutMem;
  let previousAsk = '';
  let deliverable = '';

  // 1. 剥离「接着做 / 接手 / 检查点重来」自动生成的长交接包装，只取 `## 这次要做的` 下的真实用户输入
  if (CONTINUE_HEADER_RE.test(body) || body.includes('\n## 这次要做的\n')) {
    const prevMatches = [...body.matchAll(/##\s*上一轮的要求\s*\n([\s\S]*?)(?=\n##\s*(?:上一轮的结果|这次要做的)|$)/g)];
    for (const m of prevMatches) {
      if (m[1]) {
        const candidate = cleanHeadline(stripMemoryBlocks(m[1]).text);
        if (candidate && !isShortContinuationReply(candidate)) {
          previousAsk = candidate;
          break;
        }
        if (candidate && !previousAsk) previousAsk = candidate;
      }
    }
    const curIdx = body.lastIndexOf('## 这次要做的');
    if (curIdx >= 0) {
      body = body.slice(curIdx + '## 这次要做的'.length).trim();
    }
  }

  // 1b. 前端兜底重派时拼成的「原要求\n\n[Follow-up]\n新要求」：只把最后一段当本轮提问，前文作为上一轮要求
  const followIdx = body.lastIndexOf('\n[Follow-up]\n');
  if (followIdx >= 0) {
    if (!previousAsk) previousAsk = cleanHeadline(body.slice(0, followIdx));
    body = body.slice(followIdx + '\n[Follow-up]\n'.length).trim();
  }

  // 2. 拆解会话中心结构化派单外壳（【任务】… / 【补充】… / 【做完交回】…）
  if (body.startsWith('【任务】')) {
    const delivIdx = body.indexOf('\n【做完交回】');
    let mainPart = body;
    if (delivIdx >= 0) {
      deliverable = body.slice(delivIdx + '\n【做完交回】'.length).trim();
      mainPart = body.slice(0, delivIdx).trim();
    }
    mainPart = mainPart.replace(/^【任务】\s*/, '');
    mainPart = mainPart.replace(/\n+【补充】\s*/g, '\n\n');
    body = mainPart.trim();
  }

  const userText = (body || withoutMem || (rawPrompt ?? '').trim()).replace(/^\[Follow-up\]\s*/i, '').trim();
  const rawHead = cleanHeadline(userText) || cleanHeadline(withoutMem);
  const headline = previousAsk && isShortContinuationReply(rawHead) ? previousAsk : rawHead;
  return {
    userText: userText || rawHead,
    headline,
    previousAsk,
    deliverable,
    hasMemoryCue: stripped,
  };
}

export function fromCodingTask(t: CodingTask, presets: AgentPreset[] = []): Execution {
  const raw = t.status ?? '';
  const status: ExecStatus =
    raw === 'awaiting_approval'
      ? 'waiting'
      : raw === 'failed'
        ? 'failed'
        : raw === 'done' || raw === 'cancelled'
          ? 'done'
          : 'running';
  const key = toolKey(t.agentKey ?? '');
  const prompt = (t.prompt ?? '').trim();
  const parsed = extractUserPrompt(prompt);
  return {
    id: `bridge:${t.id}`,
    kind: 'bridge',
    refId: t.id ?? '',
    executor: key,
    executorName: toolName(key, presets),
    what: parsed.headline,
    model: t.agentKey ?? '',
    status,
    reason: status === 'waiting' ? 'approval' : raw === 'cancelled' ? 'cancelled' : '',
    detail: status === 'failed' ? (t.error ?? '') : t.lastExcerpt || t.summary || '',
    start: t.createdAt ?? '',
    last: t.lastActiveAt || t.completedAt || t.createdAt || '',
    turns: 1,
    tokens: 0,
    toolCalls: n(t.progressCount),
    costUsd: 0,
    bucket: t.reviewStatus === 'archived' ? 'archived' : 'active',
    pinned: false,
    agentId: '',
    workspaceId: '',
    parentSessionId: t.sessionId ?? '',
    project: t.projectName ?? '',
    // 会话里 LLM 派的（chat）提示是模型写的，不算交接单；工作台 / 会话中心派的展示提纯后的用户要求
    hand: t.origin === 'chat' ? '' : parsed.userText,
    reviewed: t.reviewStatus === 'approved' || t.reviewStatus === 'archived',
  };
}

export function fromTerminal(t: Terminal, src: Pick<Sources, 'presets' | 'workspaces'>): Execution {
  const status: ExecStatus =
    t.status === 'needs_input'
      ? 'waiting'
      : t.status === 'starting' || t.status === 'working'
        ? 'running'
        : t.status === 'failed'
          ? 'failed'
          : t.status === 'idle'
            ? 'idle'
            : 'done';
  const key = toolKey(t.agent);
  const name = toolName(key, src.presets);
  const ws = src.workspaces.find((w) => w.id === t.workspaceId);
  return {
    id: `terminal:${t.id}`,
    kind: 'terminal',
    refId: t.id,
    executor: key,
    executorName: name,
    what: (t.title && t.title !== name ? t.title : '') || ws?.name || name,
    model: '',
    status,
    reason: status === 'waiting' ? 'input' : '',
    // 终端的 preview 是屏幕原样（框线、状态栏），当「最近一句」看是噪音，不用
    detail: '',
    start: t.startedAt,
    last: t.lastActivityAt || t.statusChangedAt || t.startedAt,
    turns: 0,
    tokens: 0,
    costUsd: 0,
    bucket: 'active',
    pinned: false,
    agentId: '',
    workspaceId: t.workspaceId,
    parentSessionId: '',
    project: ws?.name ?? '',
    hand: '',
  };
}

/** 流程的一次运行。名字记在派出时的链接上（运行记录里没有） */
export function fromFlow(x: GraphExecution, link: Pick<CcLink, 'hand' | 'name'>): Execution {
  const status: ExecStatus =
    x.status === 'running' || x.status === 'pending'
      ? 'running'
      : x.status === 'interrupted'
        ? 'waiting'
        : x.status === 'failed'
          ? 'failed'
          : x.status === 'completed'
            ? 'done'
            : 'idle';
  return {
    id: `flow:${x.executionId}`,
    kind: 'flow',
    refId: x.executionId,
    executor: `flow:${x.graphId}`,
    executorName: link.name || x.graphId,
    what: x.currentNode || x.interruptNode || '',
    model: '',
    status,
    reason: status === 'waiting' ? 'input' : '',
    detail: x.errorMessage,
    start: x.startedAt,
    last: x.finishedAt || x.steps[x.steps.length - 1]?.timestamp || x.startedAt,
    turns: 0,
    tokens: 0,
    costUsd: 0,
    bucket: 'active',
    pinned: false,
    agentId: '',
    workspaceId: '',
    parentSessionId: x.sessionId,
    project: '',
    hand: link.hand,
  };
}

// ——— 拼成任务 ———
const byStart = (a: Execution, b: Execution) => a.start.localeCompare(b.start);
const stepStart = (x: Execution | Execution[]) => (Array.isArray(x) ? (x[0]?.start ?? '') : x.start);

export function buildTasks(src: Sources): ConvTask[] {
  const meta = new Map(src.sessions.map((s) => [s.id, parseMeta(s.metadata_json)]));
  // 资料袋会话不算一次执行：只放资料、挂从它派出的编码任务
  const records = src.sessions.filter((s) => meta.get(s.id)?.cc_role === 'task_record');
  const sessions = new Map(
    src.sessions.filter((s) => meta.get(s.id)?.cc_role !== 'task_record').map((s) => [s.id, fromSession(s, src)]),
  );
  const bridge = src.codingTasks.map((t) => fromCodingTask(t, src.presets));
  // role === 'coding' 是编码工具桥任务（CodingTask）在运行台拉起的底层伴生终端，已由 bridge 承载，不再拆成第二条独立任务
  const terminals = new Map(
    src.terminals
      .filter((t) => t.agent && t.agent !== 'shell' && t.role !== 'coding')
      .map((t) => [t.id, fromTerminal(t, src)]),
  );
  const used = new Set<string>();
  const take = (e: Execution | undefined) => {
    if (!e || used.has(e.id)) return null;
    used.add(e.id);
    return e;
  };
  const kidsOf = (sessionId: string) =>
    bridge
      .filter((b) => b.parentSessionId === sessionId)
      .map(take)
      .filter((e): e is Execution => Boolean(e));
  // 一个会话 + 从它派出去的编码任务
  const withChildren = (session: Execution | null) =>
    session ? [session, ...kidsOf(session.refId)].sort(byStart) : [];
  // 运行台编排：协调者终端 → 各 worker 终端（多个时是并行的一组）
  const runChain = (rd: RunDetail, hand = '') => {
    const coordinator = take(terminals.get(rd.run.coordinatorTerminalId));
    const workers = rd.tasks
      .map((t) => take(terminals.get(t.workerTerminalId)))
      .filter((e): e is Execution => Boolean(e))
      .sort(byStart);
    const chain: ConvTask['chain'] = [];
    if (coordinator) chain.push(hand ? { ...coordinator, hand } : coordinator);
    if (workers.length === 1) chain.push(workers[0]!);
    else if (workers.length > 1) chain.push(workers);
    return chain;
  };

  // 0a. 关联表里登记过的执行，直接挂到所属的工作台任务下（任务在已加载范围里才认领，否则留给后面的口径）
  const officeIds = new Set(src.officeTasks.map((o) => o.id));
  const byOffice = new Map<string, ConvTask['chain']>();
  for (const row of src.executions ?? []) {
    if (!officeIds.has(row.task_id)) continue;
    let steps: ConvTask['chain'] = [];
    if (row.kind === 'session') {
      const e = take(sessions.get(row.ref_id));
      if (e) steps = [{ ...e, hand: row.hand || e.hand }, ...kidsOf(e.refId)];
    } else if (row.kind === 'coding_task') {
      const e = take(bridge.find((b) => b.refId === row.ref_id));
      if (e) steps = [e];
    } else if (row.kind === 'fleet_terminal') {
      const e = take(terminals.get(row.ref_id));
      if (e) steps = [{ ...e, hand: row.hand }];
    } else if (row.kind === 'fleet_run') {
      const rd = src.runs.find((r) => r.run.id === row.ref_id);
      if (rd) steps = runChain(rd, row.hand);
    } else if (row.kind === 'graph_execution') {
      const x = src.flows?.find((r) => r.executionId === row.ref_id);
      const e = x ? take(fromFlow(x, { hand: row.hand, name: row.executor_name })) : null;
      if (e) steps = [e];
    }
    if (steps.length) byOffice.set(row.task_id, [...(byOffice.get(row.task_id) ?? []), ...steps]);
  }

  // 0b. 再认领「跟进」的旧口径：交给下一位时新开的会话（cc_task），以及记在锚点会话上的终端 / 编排（cc_links）
  const followers = [...sessions.values()]
    .filter((e) => meta.get(e.refId)?.cc_task)
    .map(take)
    .filter((e): e is Execution => Boolean(e));
  const linked: { anchor: string; steps: ConvTask['chain'] }[] = [];
  for (const s of src.sessions) {
    for (const link of (meta.get(s.id)?.cc_links ?? []) as CcLink[]) {
      if (link.kind === 'terminal') {
        const e = take(terminals.get(link.id));
        if (e) linked.push({ anchor: s.id, steps: [{ ...e, hand: link.hand }] });
      } else if (link.kind === 'flow') {
        const x = src.flows?.find((r) => r.executionId === link.id);
        const e = x ? take(fromFlow(x, link)) : null;
        if (e) linked.push({ anchor: s.id, steps: [e] });
      } else {
        const rd = src.runs.find((r) => r.run.id === link.id);
        const steps = rd ? runChain(rd, link.hand) : [];
        if (steps.length) linked.push({ anchor: s.id, steps });
      }
    }
  }
  const tasks: ConvTask[] = [];
  const officeOf = (sessionId: string) =>
    src.officeTasks.find((o) => o.source === 'delegate' && o.source_ref === sessionId);

  // 1. 会话中心新建的任务：任务 = 资料袋（+ 它的交办登记）；执行 = 从它派出的编码任务 + 后面挂上的跟进
  for (const r of records) {
    const m = meta.get(r.id)!;
    const ot = officeOf(r.id);
    tasks.push({
      id: ot ? `office:${ot.id}` : `record:${r.id}`,
      title: ot?.title || r.title,
      origin: 'office',
      project: '',
      chain: kidsOf(r.id),
      anchorId: r.id,
      recordId: r.id,
      officeId: ot?.id,
      officeDone: ot?.status === 'done' || Boolean(m.cc_reviewed),
      deliver: m.cc_deliver ?? [],
    });
  }

  // 2. 工作台交办登记：任务 = 这条登记；执行 = 承载会话 + 从它派出的编码任务
  for (const ot of src.officeTasks) {
    if (ot.source !== 'delegate' || !ot.source_ref || meta.get(ot.source_ref)?.cc_role === 'task_record') continue;
    const chain = withChildren(take(sessions.get(ot.source_ref)));
    if (chain.length)
      tasks.push({
        id: `office:${ot.id}`,
        title: ot.title,
        origin: 'office',
        project: '',
        chain,
        anchorId: ot.source_ref,
        officeId: ot.id,
        officeDone: ot.status === 'done',
      });
  }

  // 2b. 关联表认领的执行挂回各自的任务；任务还没有条目（没有承载会话的登记）就建一个
  for (const [officeId, steps] of byOffice) {
    const t = tasks.find((x) => x.officeId === officeId);
    if (t) t.chain.push(...steps);
    else {
      const ot = src.officeTasks.find((o) => o.id === officeId)!;
      tasks.push({
        id: `office:${ot.id}`,
        title: ot.title,
        origin: 'office',
        project: '',
        chain: steps,
        anchorId: ot.session_id || ot.source_ref || undefined,
        officeId: ot.id,
        officeDone: ot.status === 'done',
      });
    }
  }

  // 3. 运行台编排：任务 = Run
  for (const rd of src.runs) {
    const chain = runChain(rd);
    if (chain.length) {
      const ws = src.workspaces.find((w) => w.id === rd.run.workspaceId);
      tasks.push({ id: `run:${rd.run.id}`, title: rd.run.objective, origin: 'run', project: ws?.name ?? '', chain });
    }
  }

  // 4. 其余的会话各自成一个任务（带上从它派出的编码任务）；确认过记在这段会话的 metadata 上
  for (const s of sessions.values()) {
    const chain = withChildren(take(s));
    if (chain.length)
      tasks.push({
        id: `auto:${s.id}`,
        title: s.what || s.executorName,
        origin: 'auto',
        project: '',
        chain,
        anchorId: s.refId,
        officeDone: Boolean(meta.get(s.refId)?.cc_reviewed),
      });
  }

  // 5. 跟进挂回所在的任务；找不到（锚点不在已加载范围里）就自成一个任务
  const holder = (anchor: string) =>
    anchor
      ? tasks.find((t) => t.anchorId === anchor || flat(t).some((e) => e.kind === 'session' && e.refId === anchor))
      : undefined;
  for (const f of followers) {
    const steps = [f, ...kidsOf(f.refId)];
    const t = holder(meta.get(f.refId)?.cc_task ?? '');
    if (t) t.chain.push(...steps);
    else
      tasks.push({
        id: `auto:${f.id}`,
        title: f.what || f.executorName,
        origin: 'auto',
        project: '',
        chain: steps,
        anchorId: f.refId,
      });
  }
  for (const l of linked) {
    const t = holder(l.anchor);
    if (t) t.chain.push(...l.steps);
    else {
      const first = l.steps.flat()[0]!;
      tasks.push({
        id: `auto:${first.id}`,
        title: first.what || first.executorName,
        origin: 'auto',
        project: first.project,
        chain: l.steps,
      });
    }
  }

  // 6. 其余的编码任务、终端各自成一个任务
  for (const e of [...bridge, ...terminals.values()]) {
    if (!take(e)) continue;
    tasks.push({
      id: `auto:${e.id}`,
      title: e.what || e.executorName,
      origin: 'auto',
      project: e.project,
      chain: [e],
      officeDone: Boolean(e.reviewed),
    });
  }

  // 资料袋建好、还没派出去（或派失败了）的任务没有执行，不显示
  const out = tasks.filter((t) => t.chain.length);
  for (const t of out) {
    t.chain.sort((a, b) => stepStart(a).localeCompare(stepStart(b)));
    if (!t.project) t.project = flat(t).find((e) => e.project)?.project ?? '';
  }
  return out;
}

// ——— 派生 ———
export const flat = (t: ConvTask) => t.chain.flat();

const RANK: Record<ExecStatus, number> = { waiting: 0, running: 1, failed: 2, idle: 3, done: 4 };

/** 选了「交回什么」、交办没完成、最后一次执行做完了 → 等你验收 */
export function needsReview(t: ConvTask): boolean {
  if (!t.deliver?.length || t.officeDone) return false;
  const xs = flat(t);
  if (xs.some((e) => e.status === 'waiting' || e.status === 'running')) return false;
  return [...xs].sort((a, b) => a.last.localeCompare(b.last)).pop()?.status === 'done';
}

/** 有执行在等你 → 等你；有执行在跑 → 进行中；做完等验收 → 等你；否则取最后一次执行的结果 */
export function taskStatus(t: ConvTask): ExecStatus {
  const xs = flat(t);
  if (xs.some((e) => e.status === 'waiting')) return 'waiting';
  if (xs.some((e) => e.status === 'running')) return 'running';
  if (needsReview(t)) return 'waiting';
  return [...xs].sort((a, b) => a.last.localeCompare(b.last)).pop()?.status ?? 'idle';
}
/**
 * 任务的状态灯（列表、标题栏、执行卡共用）：
 *   running 在做（绿色闪烁）· waiting 卡住 / 等你处理（黄）· failed 中断（红）·
 *   done 做完了、等你确认（蓝，点一下确认）· confirmed 你确认过（灰）
 */
export type Light = 'running' | 'waiting' | 'failed' | 'done' | 'confirmed';

export function taskLight(t: ConvTask): Light {
  const st = taskStatus(t);
  if (st === 'running' || st === 'waiting' || st === 'failed') return st;
  return t.officeDone || taskBucket(t) === 'archived' ? 'confirmed' : 'done';
}

/** 单纯对话：非交办/非编排，仅单段本平台会话（无交回物、无派生子执行） */
export function isPureChat(t: ConvTask): boolean {
  if (t.origin !== 'auto' || t.officeId || t.deliver?.length) return false;
  const xs = flat(t);
  return xs.length === 1 && xs[0]?.kind === 'session';
}

/** 单次执行的灯：执行没有「确认」这一步，做完了就是蓝色，验收过的是灰色 */
export function execLight(e: Execution): Light {
  if (e.status === 'running' || e.status === 'waiting' || e.status === 'failed') return e.status;
  return e.reviewed ? 'confirmed' : 'done';
}

/** 单次执行用了多久（毫秒）；算不出来时为 0 */
export function execDuration(e: Pick<Execution, 'start' | 'last'>): number {
  const ms = Date.parse(e.last) - Date.parse(e.start);
  return Number.isFinite(ms) && ms > 0 ? ms : 0;
}

export const taskLast = (t: ConvTask) => flat(t).reduce((max, e) => (e.last > max ? e.last : max), '');
export const taskStart = (t: ConvTask) =>
  flat(t).reduce((min, e) => (!min || (e.start && e.start < min) ? e.start : min), '');
export const isLive = (t: ConvTask) => RANK[taskStatus(t)] < 2;
/** 有一次执行还在用 → 任务算在用；否则全归档了算已归档；否则在回收站 */
export function taskBucket(t: ConvTask): Bucket {
  const xs = flat(t);
  if (xs.some((e) => e.bucket === 'active')) return 'active';
  if (xs.some((e) => e.bucket === 'archived')) return 'archived';
  return 'deleted';
}
export const taskPinned = (t: ConvTask) => flat(t).some((e) => e.pinned);
export const sumOf = (t: ConvTask, k: 'turns' | 'tokens' | 'costUsd') => flat(t).reduce((s, e) => s + e[k], 0);

/** 默认看哪一次执行：在等你或在跑的那次，否则最后一次 */
export function defaultExecution(t: ConvTask): Execution | undefined {
  const xs = flat(t);
  return xs.find((e) => e.status === 'waiting') ?? xs.find((e) => e.status === 'running') ?? xs[xs.length - 1];
}

/** 列表排序：等你 → 进行中 → 其余按最近动静 */
export function sortTasks(tasks: ConvTask[], by: 'last' | 'cost' | 'turns' = 'last'): ConvTask[] {
  const key = (t: ConvTask) => (by === 'last' ? 0 : sumOf(t, by === 'cost' ? 'costUsd' : 'turns'));
  return [...tasks].sort((a, b) => {
    const ra = Math.min(RANK[taskStatus(a)], 2);
    const rb = Math.min(RANK[taskStatus(b)], 2);
    if (ra !== rb && (ra < 2 || rb < 2)) return ra - rb;
    return by === 'last' ? taskLast(b).localeCompare(taskLast(a)) : key(b) - key(a);
  });
}

export type View = 'now' | 'waiting' | 'today' | 'all' | 'pinned' | 'archived' | 'trash';

export function inView(t: ConvTask, view: View, now: Date): boolean {
  const bucket = taskBucket(t);
  if (view === 'archived') return bucket === 'archived';
  if (view === 'trash') return bucket === 'deleted';
  if (bucket !== 'active') return false;
  const status = taskStatus(t);
  const today = sameDay(taskLast(t), now);
  if (view === 'now') return isLive(t) || (status === 'failed' && today);
  if (view === 'waiting') return status === 'waiting';
  if (view === 'today') return today;
  if (view === 'pinned') return taskPinned(t);
  return true;
}

export function sameDay(iso: string, now: Date): boolean {
  if (!iso) return false;
  const d = new Date(iso);
  return d.getFullYear() === now.getFullYear() && d.getMonth() === now.getMonth() && d.getDate() === now.getDate();
}

/** 搜索：标题、执行者、做了什么、模型、项目、原文摘录（P1 只搜已加载的；全文搜索在 P3） */
export function matches(t: ConvTask, q: string): boolean {
  const needle = q.trim().toLowerCase();
  if (!needle) return true;
  return [t.title, t.project, ...flat(t).flatMap((e) => [e.executorName, e.what, e.model, e.detail])]
    .join('\n')
    .toLowerCase()
    .includes(needle);
}

// ——— 编码工具桥的过程事件 → 对话块 ———
export type BridgeBlock =
  | { kind: 'note'; text: string }
  | { kind: 'ai'; text: string }
  | { kind: 'tools'; items: { title: string; text: string }[] }
  | { kind: 'plan' | 'ask' | 'err'; title: string; text: string };

/** 连续的消息块合成一段话，连续的工具调用合成一组；心跳不显示 */
export function groupBridgeEvents(events: { kind?: string; title?: string; text?: string }[]): BridgeBlock[] {
  const out: BridgeBlock[] = [];
  for (const ev of events) {
    const last = out[out.length - 1];
    const title = ev.title ?? '';
    const text = ev.text ?? '';
    switch (ev.kind) {
      case 'agent_message_chunk':
        if (last?.kind === 'ai') last.text += text;
        else out.push({ kind: 'ai', text });
        break;
      case 'tool_call':
        if (last?.kind === 'tools') last.items.push({ title, text });
        else out.push({ kind: 'tools', items: [{ title, text }] });
        break;
      case 'plan':
        out.push({ kind: 'plan', title, text });
        break;
      case 'permission':
        out.push({ kind: 'ask', title, text });
        break;
      case 'error':
        out.push({ kind: 'err', title, text });
        break;
      // 平台自己的说明（在哪个目录启动的、按「完全放权」自动确认了什么）
      case '_aranea/note':
        out.push({ kind: 'note', text });
        break;
      default:
        break;
    }
  }
  return out;
}

// ——— Antigravity / DeepSeek Harness 风格的单轮执行轨迹聚合 ———
// 将多步 ReAct 循环里的「中间播报思考 + 工具调用 + 计划 + 权限记录」收敛为单一可折叠轨迹时间线，
// 仅把最终综合结论作为主回复卡片呈现，彻底杜绝 30+ 碎片卡片撑爆对话框。
export type TrajectoryStepKind = 'thought' | 'tool' | 'plan' | 'perm' | 'note';

export interface TrajectoryStep {
  kind: TrajectoryStepKind;
  label: string;
  text: string;
  repeatCount: number;
}

export interface BridgeTurnView {
  trajectory: TrajectoryStep[];
  toolCallCount: number;
  thoughtCount: number;
  latestHeadline: string;
  finalAnswer: string;
  errors: Array<{ title: string; text: string }>;
}

const PLACEHOLDER_TOOL_NAMES = new Set([
  '',
  'tool_call',
  'tool_call_update',
  '继续处理任务中',
  '正在处理',
  '处理中',
  'thinking',
  'working',
]);

export function isPlaceholderStepLabel(s: string): boolean {
  return PLACEHOLDER_TOOL_NAMES.has(s.trim().toLowerCase()) || PLACEHOLDER_TOOL_NAMES.has(s.trim());
}

function firstNonEmptyLine(text: string): string {
  return (
    text
      .split(/\r?\n/)
      .map((l) => l.trim())
      .find(Boolean) ?? ''
  );
}

export function buildBridgeTurnView(
  blocks: readonly BridgeBlock[],
  opts: { live: boolean; pendingAskIndex?: number },
): BridgeTurnView {
  const pendingAsk = opts.pendingAskIndex ?? -1;
  // 识别最终交付回复：
  // - 已结束时：最后一个非空 ai 块即为最终回复，此前所有被工具调用打断的 ai 块均归入思考进展轨迹；
  // - 运行中时：仅当末尾正在流式输出 ai 块时作为实时回复卡展示；一旦后续触发新工具调用，前序文本自动收纳进轨迹。
  let finalAiIdx = -1;
  if (opts.live) {
    const tailIdx = blocks.length - 1;
    if (tailIdx >= 0 && blocks[tailIdx]!.kind === 'ai' && (blocks[tailIdx] as { text: string }).text.trim()) {
      finalAiIdx = tailIdx;
    }
  } else {
    for (let i = blocks.length - 1; i >= 0; i--) {
      const b = blocks[i]!;
      if (b.kind === 'ai' && b.text.trim()) {
        finalAiIdx = i;
        break;
      }
    }
  }

  const trajectory: TrajectoryStep[] = [];
  const errors: Array<{ title: string; text: string }> = [];
  let toolCallCount = 0;
  let thoughtCount = 0;
  let finalAnswer = '';

  const pushStep = (kind: TrajectoryStepKind, label: string, text: string) => {
    const cleanLabel = label.trim();
    const cleanText = text.trim();
    if (!cleanLabel && !cleanText) return;
    const prev = trajectory[trajectory.length - 1];
    if (prev && prev.kind === kind && prev.label === cleanLabel && prev.text === cleanText) {
      prev.repeatCount += 1;
      return;
    }
    trajectory.push({
      kind,
      label: cleanLabel,
      text: cleanText,
      repeatCount: 1,
    });
  };

  blocks.forEach((b, idx) => {
    switch (b.kind) {
      case 'note':
        pushStep('note', '环境', b.text);
        break;
      case 'ask':
        if (idx !== pendingAsk) {
          pushStep('perm', '权限', firstNonEmptyLine(b.text.split('\n').slice(1).join('\n')) || b.title || b.text);
        }
        break;
      case 'plan':
        pushStep('plan', b.title || '执行计划', b.text);
        break;
      case 'tools':
        for (const item of b.items) {
          toolCallCount += 1;
          const rawTitle = (item.title ?? '').trim();
          const rawText = (item.text ?? '').trim();
          const cleanDetail = rawText === rawTitle ? '' : rawText;
          if (isPlaceholderStepLabel(rawTitle)) {
            const detailLine = firstNonEmptyLine(cleanDetail);
            pushStep('tool', detailLine && !isPlaceholderStepLabel(detailLine) ? detailLine : '执行工具步骤', '');
          } else {
            pushStep('tool', rawTitle, cleanDetail);
          }
        }
        break;
      case 'ai':
        if (idx === finalAiIdx) {
          finalAnswer = b.text.trim();
        } else if (b.text.trim()) {
          thoughtCount += 1;
          pushStep('thought', '思考进展', b.text.trim());
        }
        break;
      case 'err':
        errors.push({ title: b.title, text: b.text });
        break;
    }
  });

  const lastStep = trajectory[trajectory.length - 1];
  const latestHeadline = lastStep
    ? firstNonEmptyLine(lastStep.text || lastStep.label).slice(0, 72)
    : '';

  return {
    trajectory,
    toolCallCount,
    thoughtCount,
    latestHeadline,
    finalAnswer,
    errors,
  };
}
