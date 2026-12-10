// Harness 多任务运行台的接口封装：生成客户端要求请求字段齐全、返回字段可能缺省，
// 这里统一补齐并把返回值规整为不含 undefined 的类型，组件里不再逐处判空。
import { createAgentBridgeService, createFleetService } from '../../services';
import { kratosApi } from '../../services/axiosHandler';

const api = createFleetService();
const fleetActions = createFleetService({ skipErrorNotify: true });

const s = (v: unknown): string => (typeof v === 'string' ? v : v == null ? '' : String(v));
const n = (v: unknown): number => (v == null || v === '' ? 0 : Number(v));
const b = (v: unknown): boolean => v === true;
const arr = <T>(v: T[] | undefined | null): T[] => (Array.isArray(v) ? v : []);

export interface AgentPreset {
  id: string;
  label: string;
  command: string;
  available: boolean;
  supportsFullAccess: boolean;
  resolvedPath: string;
  /** 一键安装方式：npm:<包名> | cursor | trae；空 = 不支持 */
  install: string;
  /** 最近一次安装：running | ok | failed；空 = 没装过 */
  installState: string;
  installLog: string;
  /** 「自动改文件」档的原生参数；空 = 没有这一档 */
  autoEditFlag: string;
  /** 确认框里批准 / 拒绝的按键；空 = 回车 / Esc */
  approveKey: string;
  rejectKey: string;
  loginHint: string;
  /** 运行台最近看到的状态：need_login | need_trust | ready | 空 */
  readiness: string;
  /** 默认权限档位：manual | auto_edit | full */
  mode: PermissionMode;
  args: string[];
  /** 每天自动更新到最新版 */
  autoUpdate: boolean;
  /** 最近一次安装成功的版本与时间 */
  version: string;
  toolUpdatedAt: string;
  /** 有非交互模式，可做连通测试 */
  supportsTest: boolean;
  /** 最近一次连通测试：running | ok | failed；空 = 没测过 */
  testState: string;
  testLog: string;
  testVerdict: string;
  testReply: string;
  testMs: number;
  /** 有账号登录子命令（一键登录）；false = 在工具首次启动界面里登录 */
  hasLogin: boolean;
  /** 能把邮箱预填到登录页 */
  emailLogin: boolean;
  /** API Key 注入的环境变量名；空 = 不支持 API Key */
  keyEnv: string;
  keyUrl: string;
  /** 已保存 Key 的末 4 位；空 = 没存 */
  keyHint: string;
  /** 最近一次登录查到的账号 */
  account: string;
  /** 厂商已停用账号登录，只能用 API Key */
  keyOnly: boolean;
  /** 选定的模型；空 = 工具默认 */
  model: string;
  supportsModel: boolean;
  /** 选定的思考强度；空 = 工具默认 */
  effort: string;
  supportsEffort: boolean;
  /** 模型没写时可选的强度档位 */
  efforts: string[];
  /** 检查更新：远端最新版本、是否比本机新、检查时间 */
  latestVersion: string;
  updateAvailable: boolean;
  latestCheckedAt: string;
  /** 非空 = 编码工具走 ACP 接入（command + acpArgs），如 DeepSeek Harness */
  acpArgs: string[];
  /** 非空 = 这家的 Key 是访问令牌（TRAE / Qoder）；hostEnv 非空 = 支持企业自定义 API 域名，host 是已保存的域名 */
  keyName: string;
  hostEnv: string;
  host: string;
  /** 能改走 aranea 网关；gatewayTarget 空 = 官方订阅，gatewaySmall 空 = 同 gatewayTarget */
  supportsGateway: boolean;
  gatewayTarget: string;
  gatewaySmall: string;
}

/** 编码工具能接的一个网关模型（成员或路由组）。remainingPct -1 = 额度未知。 */
export interface GatewayChoice {
  id: string;
  kind: 'member' | 'group';
  label: string;
  authKind: string;
  plan: boolean;
  remainingPct: number;
  resetAt: string;
  tokens5h: number;
  members: string[];
  strategy: string;
}

/** 一个可选模型：名称与版本、说明、支持的思考强度（空 = 用工具级档位）。 */
export interface ToolModel {
  id: string;
  name: string;
  description: string;
  efforts: string[];
  defaultEffort: string;
  isDefault: boolean;
}

/** 登录状态：账号 / 已存 Key / 已登录 / 未登录 / 未确认（还没测过，也没有状态命令） */
export type LoginKind = 'account' | 'key' | 'in' | 'out' | 'unknown';
export function loginKind(p: AgentPreset): LoginKind {
  if (p.keyHint) return 'key';
  if (p.readiness === 'need_login' || p.keyOnly) return 'out';
  if (p.account) return 'account';
  return p.readiness === 'ready' ? 'in' : 'unknown';
}

export interface ToolLoginState {
  terminalId: string;
  running: boolean;
  done: boolean;
  ok: boolean;
  url: string;
  code: string;
  qr: string;
  account: string;
  message: string;
}

export type PermissionMode = 'manual' | 'auto_edit' | 'full';

export interface Project {
  id: string;
  name: string;
  path: string;
  defaultBranch: string;
  isGit: boolean;
}

export interface Workspace {
  id: string;
  projectId: string;
  name: string;
  branch: string;
  baseRef: string;
  path: string;
  kind: 'primary' | 'worktree' | string;
  status: 'creating' | 'ready' | 'failed' | 'deleting' | string;
  error: string;
  pinned: boolean;
  archived: boolean;
  parentId: string;
  origin: string;
  linkedIssue: string;
  createdAt: string;
  lastActiveAt: string;
}

export type TerminalStatus = 'starting' | 'working' | 'needs_input' | 'done' | 'idle' | 'exited' | 'failed' | 'shell';

export interface Terminal {
  id: string;
  workspaceId: string;
  agent: string;
  title: string;
  status: TerminalStatus;
  fullAccess: boolean;
  pid: number;
  startedAt: string;
  exitCode: number;
  lastActivityAt: string;
  statusChangedAt: string;
  preview: string;
  runId: string;
  taskId: string;
  role: string;
  mode: string;
}

export interface DiffLine {
  kind: 'ctx' | 'add' | 'del';
  oldNo: number;
  newNo: number;
  text: string;
}
export interface DiffHunk {
  header: string;
  lines: DiffLine[];
}
export interface DiffFile {
  path: string;
  oldPath: string;
  status: string;
  additions: number;
  deletions: number;
  binary: boolean;
  truncated: boolean;
  hunks: DiffHunk[];
}
export interface DiffResult {
  baseRef: string;
  mergeBase: string;
  files: DiffFile[];
  additions: number;
  deletions: number;
  evidenceId: string;
}

export interface Note {
  id: string;
  workspaceId: string;
  path: string;
  line: number;
  side: 'new' | 'old' | string;
  body: string;
  resolved: boolean;
  sentAt: string;
  createdAt: string;
  lineText: string;
  evidenceId: string;
  retainedForReview: boolean;
}

export interface ReviewProgress {
  handoffId: string;
  stage: string;
  openNotes: number;
  agent: string;
  terminalId: string;
  requestedAt: string;
}

export interface GitFile {
  path: string;
  index: string;
  worktree: string;
  staged: boolean;
  untracked: boolean;
}
export interface GitStatus {
  branch: string;
  upstream: string;
  ahead: number;
  behind: number;
  head: string;
  baseRef: string;
  additions: number;
  deletions: number;
  files: GitFile[];
}

export interface FleetEvent {
  id: string;
  kind: string;
  title: string;
  body: string;
  workspaceId: string;
  terminalId: string;
  runId: string;
  read: boolean;
  createdAt: string;
}

export interface UsageWindow {
  label: string;
  tokens: number;
  percent: number;
  resetsAt: string;
}
export interface AgentUsage {
  agent: string;
  windows: UsageWindow[];
  source: string;
  sessions: number;
}

export interface Run {
  id: string;
  objective: string;
  projectId: string;
  workspaceId: string;
  coordinatorTerminalId: string;
  agent: string;
  status: string;
  createdAt: string;
  taskCount: number;
  doneCount: number;
  unread: number;
}
export interface Task {
  id: string;
  title: string;
  spec: string;
  status: string;
  deps: string[];
  workerTerminalId: string;
  workerWorkspaceId: string;
  workerAgent: string;
  outcome: string;
  summary: string;
  filesModified: string[];
  dispatchId: string;
  baseSha: string;
  resultSha: string;
  runnerId?: string;
  runnerLog?: string;
  updatedAt: string;
}
export interface Message {
  id: string;
  from: string;
  to: string;
  type: string;
  subject: string;
  body: string;
  taskId: string;
  dispatchId: string;
  read: boolean;
  answer: string;
  options: string[];
  humanOnly: boolean;
  createdAt: string;
}
export interface RunDetail {
  run: Run;
  tasks: Task[];
  attempts: Task[];
  runnerConnections: { id: string; state: string; agents: string[] }[];
  messages: Message[];
}

export interface Automation {
  id: string;
  name: string;
  projectId: string;
  agent: string;
  prompt: string;
  schedule: string;
  worktreeMode: 'new' | 'primary' | string;
  fullAccess: boolean;
  enabled: boolean;
  lastRunAt: string;
  nextRunAt: string;
  lastStatus: string;
  lastWorkspaceId: string;
}

// ---------- 规整 ----------

type Raw = Record<string, unknown>;

function toWorkspace(r: Raw): Workspace {
  return {
    id: s(r.id),
    projectId: s(r.projectId),
    name: s(r.name),
    branch: s(r.branch),
    baseRef: s(r.baseRef),
    path: s(r.path),
    kind: s(r.kind),
    status: s(r.status),
    error: s(r.error),
    pinned: b(r.pinned),
    archived: b(r.archived),
    parentId: s(r.parentId),
    origin: s(r.origin),
    linkedIssue: s(r.linkedIssue),
    createdAt: s(r.createdAt),
    lastActiveAt: s(r.lastActiveAt),
  };
}

function toTerminal(r: Raw): Terminal {
  return {
    id: s(r.id),
    workspaceId: s(r.workspaceId),
    agent: s(r.agent),
    title: s(r.title),
    status: (s(r.status) || 'starting') as TerminalStatus,
    fullAccess: b(r.fullAccess),
    pid: n(r.pid),
    startedAt: s(r.startedAt),
    exitCode: n(r.exitCode),
    lastActivityAt: s(r.lastActivityAt),
    statusChangedAt: s(r.statusChangedAt),
    preview: s(r.preview),
    runId: s(r.runId),
    taskId: s(r.taskId),
    role: s(r.role),
    mode: s(r.mode),
  };
}

function toNote(r: Raw): Note {
  return {
    id: s(r.id),
    workspaceId: s(r.workspaceId),
    path: s(r.path),
    line: n(r.line),
    side: s(r.side) || 'new',
    body: s(r.body),
    resolved: b(r.resolved),
    sentAt: s(r.sentAt),
    createdAt: s(r.createdAt),
    lineText: s(r.lineText),
    evidenceId: s(r.evidenceId),
    retainedForReview: b(r.retainedForReview),
  };
}

function toRun(r: Raw): Run {
  return {
    id: s(r.id),
    objective: s(r.objective),
    projectId: s(r.projectId),
    workspaceId: s(r.workspaceId),
    coordinatorTerminalId: s(r.coordinatorTerminalId),
    agent: s(r.agent),
    status: s(r.status),
    createdAt: s(r.createdAt),
    taskCount: n(r.taskCount),
    doneCount: n(r.doneCount),
    unread: n(r.unread),
  };
}

function toAutomation(r: Raw): Automation {
  return {
    id: s(r.id),
    name: s(r.name),
    projectId: s(r.projectId),
    agent: s(r.agent),
    prompt: s(r.prompt),
    schedule: s(r.schedule),
    worktreeMode: s(r.worktreeMode) || 'new',
    fullAccess: b(r.fullAccess),
    enabled: b(r.enabled),
    lastRunAt: s(r.lastRunAt),
    nextRunAt: s(r.nextRunAt),
    lastStatus: s(r.lastStatus),
    lastWorkspaceId: s(r.lastWorkspaceId),
  };
}

const raw = <T>(v: T) => v as unknown as Raw;
const raws = <T>(v: T[] | undefined) => arr(v) as unknown as Raw[];

// ---------- 调用 ----------

const presetOf = (r: Raw): AgentPreset => ({
  id: s(r.id),
  label: s(r.label),
  command: s(r.command),
  available: b(r.available),
  supportsFullAccess: b(r.supportsFullAccess),
  resolvedPath: s(r.resolvedPath),
  install: s(r.install),
  installState: s(r.installState),
  installLog: s(r.installLog),
  autoEditFlag: s(r.autoEditFlag),
  approveKey: s(r.approveKey),
  rejectKey: s(r.rejectKey),
  loginHint: s(r.loginHint),
  readiness: s(r.readiness),
  mode: (s(r.mode) || 'manual') as PermissionMode,
  args: arr(r.args as string[] | undefined).map(s),
  autoUpdate: b(r.autoUpdate),
  version: s(r.version),
  toolUpdatedAt: s(r.toolUpdatedAt),
  supportsTest: b(r.supportsTest),
  testState: s(r.testState),
  testLog: s(r.testLog),
  testVerdict: s(r.testVerdict),
  testReply: s(r.testReply),
  testMs: n(r.testMs),
  hasLogin: b(r.hasLogin),
  emailLogin: b(r.emailLogin),
  keyEnv: s(r.keyEnv),
  keyUrl: s(r.keyUrl),
  keyHint: s(r.keyHint),
  account: s(r.account),
  keyOnly: b(r.keyOnly),
  model: s(r.model),
  supportsModel: b(r.supportsModel),
  effort: s(r.effort),
  supportsEffort: b(r.supportsEffort),
  efforts: arr(r.efforts as string[] | undefined).map(s),
  latestVersion: s(r.latestVersion),
  updateAvailable: b(r.updateAvailable),
  latestCheckedAt: s(r.latestCheckedAt),
  acpArgs: arr(r.acpArgs as string[] | undefined).map(s),
  keyName: s(r.keyName),
  hostEnv: s(r.hostEnv),
  host: s(r.host),
  supportsGateway: b(r.supportsGateway),
  gatewayTarget: s(r.gatewayTarget),
  gatewaySmall: s(r.gatewaySmall),
});

const loginOf = (r: Raw): ToolLoginState => ({
  terminalId: s(r.terminalId),
  running: b(r.running),
  done: b(r.done),
  ok: b(r.ok),
  url: s(r.url),
  code: s(r.code),
  qr: s(r.qr),
  account: s(r.account),
  message: s(r.message),
});

/** agent 清单与一键安装根目录。 */
export async function listAgents(): Promise<{ items: AgentPreset[]; cliRoot: string }> {
  const res = await api.ListAgentPresets({});
  return { items: raws(res.items).map(presetOf), cliRoot: s(res.cliRoot) };
}

export async function listPresets(): Promise<AgentPreset[]> {
  return (await listAgents()).items;
}

/** 编码工具（agentbridge）里登记为「在运行台终端执行」的 agent：运行台工具 id → agent key。 */
export async function listCodingToolLinks(): Promise<Record<string, string>> {
  const res = await createAgentBridgeService().ListAgents({});
  const out: Record<string, string> = {};
  for (const a of res.items ?? []) {
    const cmd = s(a.command);
    const key = s(a.agentKey);
    if (cmd.startsWith('fleet:')) out[cmd.slice(6)] = key;
    else if (key.startsWith('cli_')) out[key.slice(4)] = key; // 走 ACP 接入的（DeepSeek Harness）
  }
  return out;
}

/** 把运行台工具登记成编码工具：aranea 的 Agent（coding_* 工具）、Graph 的 Agent 节点、工作台「派给 AI」都能把活派给它。 */
export async function addToCodingTools(p: AgentPreset): Promise<void> {
  const acp = p.acpArgs.length > 0;
  await createAgentBridgeService().UpsertAgent({
    agentKey: `cli_${p.id}`,
    displayName: p.label,
    // 没有终端界面的（DeepSeek Harness）走 ACP：直接起它的 ACP 进程；其余在运行台终端里执行
    command: acp ? p.command : `fleet:${p.id}`,
    args: acp ? p.acpArgs : [],
    env: {},
    enabled: true,
    livenessOverrideJson: '',
    iconUrl: '',
    capabilities: ['read_workspace', 'write_workspace', 'exec_command'],
    defaultAutonomy: '',
  });
}

/** 编码工具登记对应的运行台工具：command 为 fleet:<id> 的，或走 ACP 接入、command 对得上的。 */
export function presetOfAgent(
  agent: { command?: string | undefined },
  presets: AgentPreset[],
): AgentPreset | undefined {
  const cmd = agent.command ?? '';
  if (cmd.startsWith('fleet:')) return presets.find((p) => p.id === cmd.slice(6));
  return presets.find((p) => p.acpArgs.length > 0 && p.command === cmd);
}

/** 保存某个工具的默认权限档位与附加启动参数。 */
export async function updateAgentSetting(
  id: string,
  mode: PermissionMode,
  args: string[],
  autoUpdate: boolean,
  model: string,
  effort: string,
): Promise<AgentPreset> {
  return presetOf(raw(await api.UpdateAgentSetting({ id, mode, args, autoUpdate, model, effort })));
}

/** 设某工具「用什么」：网关成员或路由组；target 空 = 改回官方订阅。 */
export async function setAgentGateway(id: string, target: string, small = ''): Promise<AgentPreset> {
  return presetOf(raw(await api.SetAgentGateway({ id, target, small })));
}

/** 编码工具能接的网关模型（含编码套餐额度读数与网关自记用量）。 */
export async function listGatewayChoices(): Promise<{ items: GatewayChoice[]; ready: boolean }> {
  const r = raw(await api.ListGatewayChoices({}));
  return {
    ready: b(r.gatewayReady),
    items: raws(r.items as unknown[] | undefined).map((c) => ({
      id: s(c.id),
      kind: (s(c.kind) || 'member') as 'member' | 'group',
      label: s(c.label),
      authKind: s(c.authKind),
      plan: b(c.plan),
      remainingPct: typeof c.remainingPct === 'number' ? c.remainingPct : -1,
      resetAt: s(c.resetAt),
      tokens5h: Number(c.tokens5h ?? 0) || 0,
      members: arr(c.members as string[] | undefined).map(s),
      strategy: s(c.strategy),
    })),
  };
}

/** 工具可选的模型，每次实时取：source 是 api（厂商接口）/ tool（工具自己的列表命令）/ static（常用别名）。 */
export async function listToolModels(
  id: string,
): Promise<{ models: ToolModel[]; error: string; source: 'api' | 'tool' | 'static' }> {
  const r = raw(await api.ListToolModels({ id }));
  return {
    models: raws(r.models as unknown[] | undefined).map((m) => ({
      id: s(m.id),
      name: s(m.name),
      description: s(m.description),
      efforts: arr(m.efforts as string[] | undefined).map(s),
      defaultEffort: s(m.defaultEffort),
      isDefault: b(m.isDefault),
    })),
    error: s(r.error),
    source: (s(r.source) || 'static') as 'api' | 'tool' | 'static',
  };
}

/** 连通测试：后台真实发一句话，结果看 listAgents 里的 test*。 */
export async function testAgent(id: string): Promise<AgentPreset> {
  return presetOf(raw(await api.TestAgent({ id })));
}

/** 保存 API Key：后台先真实验证，通过才加密存进「连接 › 凭据」；进度看 listAgents 的 test*。 */
export async function saveToolKey(id: string, key: string, host = ''): Promise<AgentPreset> {
  return presetOf(raw(await api.SaveToolKey({ id, key, host })));
}

export async function deleteToolKey(id: string): Promise<AgentPreset> {
  return presetOf(raw(await api.DeleteToolKey({ id })));
}

/** 一键账号登录：跑工具自己的登录命令，进展（登录页链接 / 设备码 / 二维码）用 getToolLogin 轮询。 */
export async function startToolLogin(id: string, email = ''): Promise<ToolLoginState> {
  return loginOf(raw(await api.StartToolLogin({ id, email })));
}

export async function getToolLogin(id: string): Promise<ToolLoginState> {
  return loginOf(raw(await api.GetToolLogin({ id })));
}

export { toolIcon } from './toolIcons';

/** 检查更新：查安装来源上的最新版本，与本机对比。 */
export async function checkToolUpdate(id: string): Promise<AgentPreset> {
  return presetOf(raw(await api.CheckToolUpdate({ id })));
}

/** 安装日志里最近的下载进度（「20 / 148 MB」）；没有总量时返回 -1。 */
export function installPercent(log: string): number {
  const all = [...log.matchAll(/(\d+) \/ (\d+) MB/g)];
  const m = all[all.length - 1];
  return m && Number(m[2]) > 0 ? Math.min(100, Math.round((Number(m[1]) / Number(m[2])) * 100)) : -1;
}

/** 后台安装，立即返回；进度看 listAgents 的 installState / installLog。 */
export async function installAgent(id: string): Promise<AgentPreset> {
  return presetOf(raw(await api.InstallAgent({ id })));
}

export async function listProjects(): Promise<Project[]> {
  const res = await api.ListProjects({});
  return raws(res.items).map((r) => ({
    id: s(r.id),
    name: s(r.name),
    path: s(r.path),
    defaultBranch: s(r.defaultBranch),
    isGit: b(r.isGit),
  }));
}

export async function addProject(path: string, name = ''): Promise<void> {
  await api.AddProject({ path, name });
}

export async function listRefs(projectId: string): Promise<{ local: string[]; remote: string[]; defaultRef: string }> {
  const res = await api.ListRefs({ projectId });
  return { local: arr(res.local), remote: arr(res.remote), defaultRef: s(res.defaultRef) };
}

export async function listWorkspaces(): Promise<Workspace[]> {
  const res = await api.ListWorkspaces({ projectId: '', includeArchived: true });
  return raws(res.items).map(toWorkspace);
}

export interface CreateWorkspaceInput {
  projectId: string;
  name: string;
  branch?: string;
  startFrom?: string;
  agent?: string;
  prompt?: string;
  fullAccess?: boolean;
  parentId?: string;
  fetch?: boolean;
  linkedIssue?: string;
}

export async function createWorkspace(i: CreateWorkspaceInput): Promise<Workspace> {
  const res = await api.CreateWorkspace({
    projectId: i.projectId,
    name: i.name,
    branch: i.branch ?? '',
    startFrom: i.startFrom ?? '',
    agent: i.agent ?? '',
    prompt: i.prompt ?? '',
    fullAccess: i.fullAccess ?? false,
    parentId: i.parentId ?? '',
    fetch: i.fetch ?? false,
    linkedIssue: i.linkedIssue ?? '',
  });
  return toWorkspace(raw(res));
}

export async function updateWorkspace(
  id: string,
  patch: { name?: string; pinned?: boolean; archived?: boolean; linkedIssue?: string },
): Promise<Workspace> {
  return toWorkspace(raw(await api.UpdateWorkspace({ id, ...patch })));
}

export async function deleteWorkspace(
  id: string,
  forceBranch = false,
): Promise<{ branchKept: boolean; message: string }> {
  const res = await api.DeleteWorkspace({ id, forceBranch });
  return { branchKept: b(res.branchKept), message: s(res.message) };
}

export async function listTerminals(): Promise<Terminal[]> {
  const res = await api.ListTerminals({ workspaceId: '' });
  return raws(res.items).map(toTerminal);
}

export async function createTerminal(i: {
  workspaceId: string;
  agent: string;
  prompt?: string;
  fullAccess?: boolean;
  title?: string;
}): Promise<Terminal> {
  const res = await api.CreateTerminal({
    workspaceId: i.workspaceId,
    agent: i.agent,
    prompt: i.prompt ?? '',
    fullAccess: i.fullAccess ?? false,
    title: i.title ?? '',
  });
  return toTerminal(raw(res));
}

export async function killTerminal(id: string): Promise<void> {
  await api.KillTerminal({ id });
}
export async function restartTerminal(id: string): Promise<void> {
  await api.RestartTerminal({ id });
}
export async function closeTerminal(id: string): Promise<void> {
  await api.CloseTerminal({ id });
}
/** raw = 原样写入当按键（选确认框选项、Esc）；否则按粘贴送达。 */
export async function sendInput(id: string, text: string, submit = true, raw = false): Promise<void> {
  await api.SendInput({ id, text, submit, raw });
}

export async function getDiff(workspaceId: string, baseRef = '', opts: { silent?: boolean } = {}): Promise<DiffResult> {
  const client = opts.silent ? fleetActions : api;
  const res = await client.GetDiff({ workspaceId, baseRef });
  return {
    baseRef: s(res.baseRef),
    mergeBase: s(res.mergeBase),
    additions: n(res.additions),
    deletions: n(res.deletions),
    evidenceId: s(res.evidenceId),
    files: raws(res.files).map((f) => ({
      path: s(f.path),
      oldPath: s(f.oldPath),
      status: s(f.status),
      additions: n(f.additions),
      deletions: n(f.deletions),
      binary: b(f.binary),
      truncated: b(f.truncated),
      hunks: arr(f.hunks as Raw[] | undefined).map((h) => ({
        header: s(h.header),
        lines: arr(h.lines as Raw[] | undefined).map((l) => ({
          kind: (s(l.kind) || 'ctx') as DiffLine['kind'],
          oldNo: n(l.oldNo),
          newNo: n(l.newNo),
          text: s(l.text),
        })),
      })),
    })),
  };
}

export async function listWorkspaceFiles(workspaceId: string, query: string) {
  return fleetActions.ListWorkspaceFiles({ workspaceId, query });
}

export async function readWorkspaceFile(workspaceId: string, path: string) {
  return fleetActions.ReadWorkspaceFile({ workspaceId, path });
}

export async function writeWorkspaceFile(workspaceId: string, path: string, content: string, revision: string) {
  return fleetActions.WriteWorkspaceFile({ workspaceId, path, content, revision });
}

export async function listNotes(workspaceId: string): Promise<{ items: Note[]; progress?: ReviewProgress }> {
  const res = await fleetActions.ListNotes({ workspaceId });
  const row = res.progress;
  return {
    items: raws(res.items).map(toNote),
    progress: row
      ? {
          handoffId: s(row.handoffId),
          stage: s(row.stage),
          openNotes: n(row.openNotes),
          agent: s(row.agent),
          terminalId: s(row.terminalId),
          requestedAt: s(row.requestedAt),
        }
      : undefined,
  };
}

export async function upsertNote(
  note: Partial<Note> & { workspaceId: string; path: string; line: number; body: string },
  reanchor = false,
): Promise<Note> {
  const res = await fleetActions.UpsertNote({
    reanchor,
    note: {
      id: note.id ?? '',
      workspaceId: note.workspaceId,
      path: note.path,
      line: note.line,
      side: note.side ?? 'new',
      body: note.body,
      resolved: note.resolved ?? false,
      sentAt: '',
      createdAt: '',
      lineText: note.lineText ?? '',
      evidenceId: note.evidenceId ?? '',
      retainedForReview: undefined,
    },
  });
  return toNote(raw(res));
}

export async function deleteNote(id: string): Promise<void> {
  await fleetActions.DeleteNote({ id });
}

export async function sendNotes(
  workspaceId: string,
  terminalId: string,
  agent = '',
  fullAccess = false,
  retryHandoffId = '',
): Promise<{ terminalId: string; sent: number }> {
  const res = await fleetActions.SendNotes({ workspaceId, terminalId, agent, fullAccess, retryHandoffId });
  return { terminalId: s(res.terminalId), sent: n(res.sent) };
}

export async function getGitStatus(workspaceId: string): Promise<GitStatus> {
  const res = raw(await api.GetGitStatus({ workspaceId }));
  return {
    branch: s(res.branch),
    upstream: s(res.upstream),
    ahead: n(res.ahead),
    behind: n(res.behind),
    head: s(res.head),
    baseRef: s(res.baseRef),
    additions: n(res.additions),
    deletions: n(res.deletions),
    files: arr(res.files as Raw[] | undefined).map((f) => ({
      path: s(f.path),
      index: s(f.index),
      worktree: s(f.worktree),
      staged: b(f.staged),
      untracked: b(f.untracked),
    })),
  };
}

export interface GitOp {
  ok: boolean;
  output: string;
}
const op = (r: { ok?: boolean; output?: string }): GitOp => ({ ok: b(r.ok), output: s(r.output) });

export async function stageFiles(workspaceId: string, paths: string[]): Promise<GitOp> {
  return op(await api.StageFiles({ workspaceId, paths }));
}
export async function unstageFiles(workspaceId: string, paths: string[]): Promise<GitOp> {
  return op(await api.UnstageFiles({ workspaceId, paths }));
}
export async function commit(workspaceId: string, message: string, amend = false): Promise<GitOp> {
  return op(await api.Commit({ workspaceId, message, amend }));
}
export async function push(workspaceId: string): Promise<GitOp> {
  return op(await api.Push({ workspaceId }));
}

export async function listEvents(limit = 100): Promise<{ items: FleetEvent[]; unread: number }> {
  const res = await api.ListEvents({ limit, unreadOnly: false });
  return {
    unread: n(res.unread),
    items: raws(res.items).map((r) => ({
      id: s(r.id),
      kind: s(r.kind),
      title: s(r.title),
      body: s(r.body),
      workspaceId: s(r.workspaceId),
      terminalId: s(r.terminalId),
      runId: s(r.runId),
      read: b(r.read),
      createdAt: s(r.createdAt),
    })),
  };
}

export async function markEventsRead(ids: string[], all = false): Promise<void> {
  await api.MarkEventsRead({ ids, all });
}

export async function getUsage(): Promise<AgentUsage[]> {
  const res = await api.GetUsage({});
  return raws(res.items).map((r) => ({
    agent: s(r.agent),
    source: s(r.source),
    sessions: n(r.sessions),
    windows: arr(r.windows as Raw[] | undefined).map((w) => ({
      label: s(w.label),
      tokens: n(w.tokens),
      percent: w.percent == null ? -1 : Number(w.percent),
      resetsAt: s(w.resetsAt),
    })),
  }));
}

/** 平台积分。total / remaining 为 -1 表示未知；updatedAt 为空表示还没有数据（手填平台没登记过）。 */
export interface PlatformCredit {
  platform: string;
  source: 'auto' | 'manual';
  plan: string;
  total: number;
  remaining: number;
  unit: string;
  unlimited: boolean;
  updatedAt: string;
  note: string;
  /** 近 30 天每个 UTC 日最后一次的剩余，日期升序。 */
  history: Array<{ date: string; remaining: number }>;
}

function creditFrom(r: Raw): PlatformCredit {
  return {
    platform: s(r.platform),
    source: s(r.source) === 'manual' ? 'manual' : 'auto',
    plan: s(r.plan),
    // 0 在 JSON 里会被省略，未知固定是 -1，所以缺省按 0 读
    total: n(r.total),
    remaining: n(r.remaining),
    unit: s(r.unit),
    unlimited: b(r.unlimited),
    updatedAt: s(r.updatedAt),
    note: s(r.note),
    history: raws(r.history as Raw[] | undefined).map((p) => ({ date: s(p.date), remaining: n(p.remaining) })),
  };
}

export async function listCredits(): Promise<PlatformCredit[]> {
  const res = await api.ListCredits({});
  return raws(res.items).map(creditFrom);
}

export async function setCredit(i: {
  platform: string;
  plan: string;
  total: number;
  remaining: number;
  unit: string;
  note: string;
}): Promise<PlatformCredit> {
  return creditFrom((await api.SetCredit(i)) as unknown as Raw);
}

export async function createRun(i: {
  projectId: string;
  workspaceId?: string;
  objective: string;
  agent: string;
  fullAccess: boolean;
  requestId?: string;
  officeTaskId?: string;
}): Promise<Run> {
  return toRun(
    raw(
      await api.CreateRun({
        projectId: i.projectId,
        workspaceId: i.workspaceId ?? '',
        objective: i.objective,
        agent: i.agent,
        fullAccess: i.fullAccess,
        requestId: i.requestId,
        officeTaskId: i.officeTaskId,
      }),
    ),
  );
}
export async function listRuns(): Promise<Run[]> {
  return raws((await api.ListRuns({})).items).map(toRun);
}
function runTask(t: Raw): Task {
  return {
    id: s(t.id),
    title: s(t.title),
    spec: s(t.spec),
    status: s(t.status),
    deps: arr(t.deps as string[] | undefined),
    workerTerminalId: s(t.workerTerminalId),
    workerWorkspaceId: s(t.workerWorkspaceId),
    workerAgent: s(t.workerAgent),
    dispatchId: s(t.dispatchId),
    baseSha: s(t.baseSha),
    resultSha: s(t.resultSha),
    runnerId: s(t.runnerId),
    runnerLog: s(t.runnerLog),
    outcome: s(t.outcome),
    summary: s(t.summary),
    filesModified: arr(t.filesModified as string[] | undefined),
    updatedAt: s(t.updatedAt),
  };
}

export async function getRun(id: string): Promise<RunDetail> {
  const res = await api.GetRun({ id });
  return {
    run: toRun(raw(res.run ?? {})),
    runnerConnections: (res.runnerConnections ?? []).map((runner) => ({
      id: runner.id ?? '',
      state: runner.state ?? 'unavailable',
      agents: runner.agents ?? [],
    })),
    tasks: raws(res.tasks).map(runTask),
    attempts: raws(res.attempts).map(runTask),
    messages: raws(res.messages).map((m) => ({
      id: s(m.id),
      from: s(m.from),
      to: s(m.to),
      type: s(m.type),
      subject: s(m.subject),
      body: s(m.body),
      taskId: s(m.taskId),
      dispatchId: s(m.dispatchId),
      read: b(m.read),
      humanOnly: b(m.humanOnly),
      answer: s(m.answer),
      options: arr(m.options as string[] | undefined),
      createdAt: s(m.createdAt),
    })),
  };
}
export async function stopRun(id: string): Promise<void> {
  await api.StopRun({ id });
}
export async function resumeRun(id: string): Promise<Run> {
  return toRun(raw(await fleetActions.ResumeRun({ id })));
}
export async function answerQuestion(messageId: string, answer: string): Promise<void> {
  await api.AnswerQuestion({ messageId, answer });
}

export async function listAutomations(): Promise<Automation[]> {
  return raws((await api.ListAutomations({})).items).map(toAutomation);
}
export async function upsertAutomation(
  a: Partial<Automation> & { projectId: string; prompt: string; schedule: string },
): Promise<Automation> {
  const res = await api.UpsertAutomation({
    automation: {
      id: a.id ?? '',
      name: a.name ?? '',
      projectId: a.projectId,
      agent: a.agent ?? 'claude',
      prompt: a.prompt,
      schedule: a.schedule,
      worktreeMode: a.worktreeMode ?? 'new',
      fullAccess: a.fullAccess ?? false,
      enabled: a.enabled ?? true,
      lastRunAt: '',
      nextRunAt: '',
      lastStatus: '',
      lastWorkspaceId: '',
      createdAt: '',
    },
  });
  return toAutomation(raw(res));
}
export async function deleteAutomation(id: string): Promise<void> {
  await api.DeleteAutomation({ id });
}
export async function runAutomationNow(id: string): Promise<Automation> {
  return toAutomation(raw(await api.RunAutomationNow({ id })));
}

export interface PresetConfigRecord {
  id: string;
  label: string;
  command: string;
  full_access_flag: string;
  auto_edit_flag: string;
  install: string;
  login_hint: string;
  test_args: string[];
  login_args: string[];
  status_args: string[];
  key_env: string;
  key_url: string;
  model_flag: string;
  models_args: string[];
  launch_args: string[];
  acp_args: string[];
  effort_args: string[];
  efforts: string[];
  icon_url?: string;
  builtin: boolean;
  overridden: boolean;
  available: boolean;
}

export async function listPresetConfigs(): Promise<{ cliRoot: string; items: PresetConfigRecord[] }> {
  const res = await kratosApi.get<{ cli_root?: string; items?: PresetConfigRecord[] }>('/v1/extensions/fleet/presets');
  return {
    cliRoot: s(res.data?.cli_root),
    items: Array.isArray(res.data?.items) ? res.data.items : [],
  };
}

export async function upsertPresetConfig(
  preset: Partial<PresetConfigRecord> & { id: string; command: string },
): Promise<PresetConfigRecord> {
  const res = await kratosApi.post<{ preset: PresetConfigRecord }>('/v1/extensions/fleet/presets', preset);
  return res.data.preset;
}

export async function deletePresetConfig(id: string): Promise<void> {
  await kratosApi.delete(`/v1/extensions/fleet/presets?id=${encodeURIComponent(id)}`);
}

/** 从后端错误里取一句给人看的话。 */
export function errText(e: unknown): string {
  const anyE = e as { response?: { data?: { message?: string; reason?: string } }; message?: string };
  return anyE?.response?.data?.message || anyE?.message || String(e);
}
