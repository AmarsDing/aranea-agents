import { i18n as workflowI18n } from '../../i18n';
import { computed } from 'vue';
import { createAgentBridgeService } from '../../services';
import { kratosApi } from '../../services/axiosHandler';
import type {
  CodingAgent,
  CodingProject,
  CodingTask,
  CodingTaskEvent,
  DispatchTaskResponse,
  ProjectCandidate,
  UpsertAgentRequest,
  UpsertProjectRequest,
} from '../../services/kratos/agentbridge/v1/index';

export type {
  CodingAgent,
  CodingProject,
  CodingTask,
  CodingTaskEvent,
  DispatchTaskResponse,
  ProjectCandidate,
  UpsertAgentRequest,
  UpsertProjectRequest,
};

const bridge = createAgentBridgeService();

export async function listCodingAgents(): Promise<CodingAgent[]> {
  const res = await bridge.ListAgents({});
  return res.items ?? [];
}

export async function upsertCodingAgent(req: UpsertAgentRequest): Promise<CodingAgent> {
  return bridge.UpsertAgent(req);
}

/** 删除一条编码工具登记；跑过任务的工具后端会拒绝（只能停用） */
export async function deleteCodingAgent(agentKey: string): Promise<void> {
  await bridge.DeleteAgent({ agentKey });
}

export async function probeCodingAgent(agentKey: string) {
  return bridge.ProbeAgent({ agentKey });
}

export async function listCodingProjects(): Promise<CodingProject[]> {
  const res = await bridge.ListProjects({});
  return res.items ?? [];
}

export async function upsertCodingProject(req: UpsertProjectRequest): Promise<CodingProject> {
  return bridge.UpsertProject(req);
}

export async function deleteCodingProject(id: string): Promise<void> {
  await bridge.DeleteProject({ id });
}

export async function listCodingTasks(limit = 100, agentKey = ''): Promise<CodingTask[]> {
  const res = await bridge.ListTasks({
    sessionId: undefined,
    limit,
    agentKey: agentKey || undefined,
  });
  return res.items ?? [];
}

export async function getCodingTask(id: string, options?: { skipErrorNotify?: boolean }): Promise<CodingTask> {
  return (options?.skipErrorNotify ? createAgentBridgeService(options) : bridge).GetTask({ id });
}

export async function cancelCodingTask(id: string): Promise<CodingTask> {
  return bridge.CancelTask({ id });
}

/** 删除一条编码任务记录（若仍在运行，后端会先自动停止底层进程与工作树占用再物理清理记录） */
export async function deleteCodingTask(id: string): Promise<void> {
  await kratosApi.delete(`/v1/agentbridge/tasks/${encodeURIComponent(id)}`);
}

export async function dispatchCodingTask(req: {
  /** 留痕会话：进度 / 终态通知发到这里，会话中心据此把任务挂到对应的任务下 */
  sessionId?: string;
  agentKey?: string;
  projectQuery: string;
  prompt: string;
  origin?: string;
  requestId?: string;
  officeTaskId?: string;
  /** 以下只来自用户的选择，只对这一个任务生效；空 = 工具默认 */
  workspaceMode?: string;
  permission?: string;
  model?: string;
  effort?: string;
}): Promise<DispatchTaskResponse> {
  return bridge.DispatchTask({
    sessionId: req.sessionId || undefined,
    agentKey: req.agentKey || undefined,
    projectQuery: req.projectQuery,
    prompt: req.prompt,
    origin: req.origin || 'workbench',
    requestId: req.requestId,
    officeTaskId: req.officeTaskId,
    workspaceMode: req.workspaceMode || undefined,
    permission: req.permission || undefined,
    model: req.model || undefined,
    effort: req.effort || undefined,
  });
}

export async function listCodingTaskEvents(taskId: string, afterSeq = 0, limit = 200): Promise<CodingTaskEvent[]> {
  const res = await bridge.ListTaskEvents({ taskId, afterSeq, limit });
  return res.items ?? [];
}

export async function reviewCodingTask(
  id: string,
  action: string,
  comment = '',
  evidenceId?: string,
): Promise<CodingTask> {
  return bridge.ReviewTask({ id, action, comment, evidenceId });
}

export async function createCodingDraftPullRequest(id: string, evidenceId: string, title: string, body: string) {
  return createAgentBridgeService({ skipErrorNotify: true }).CreateDraftPullRequest({ id, evidenceId, title, body });
}

export async function getCodingDraftPullRequestStatus(id: string) {
  return createAgentBridgeService({ skipErrorNotify: true }).GetDraftPullRequestStatus({ id });
}

export async function resumeCodingSession(id: string, continuation: string): Promise<CodingTask> {
  return createAgentBridgeService({ skipErrorNotify: true }).ResumeCodingSession({ id, continuation });
}

/** 编码工具请求确认时，在对话里回答：approve 允许这一次 / always 这个任务里都允许 / deny 拒绝 */
export type PermissionDecision = 'approve' | 'always' | 'deny';

export async function confirmCodingPermission(
  id: string,
  approvalId: string,
  decision: PermissionDecision,
): Promise<CodingTask> {
  return bridge.ConfirmTaskPermission({ id, approvalId, decision });
}

// —— 交给谁、接着做、检查点 ——

export type {
  CodingCheckpoint,
  DispatchTarget,
  LocalSession,
  PreviewDispatchResponse,
} from '../../services/kratos/agentbridge/v1/index';

/** 可派的编码工具与项目，附系统推荐（谁能直接干活、额度节奏、手上任务数） */
export async function listDispatchTargets() {
  return createAgentBridgeService({ skipErrorNotify: true }).ListDispatchTargets({});
}

/** 派单预览：交给谁、为什么、在哪个项目、怎么隔离（不落数据） */
export async function previewDispatch(agentKey: string, projectQuery: string) {
  return createAgentBridgeService({ skipErrorNotify: true }).PreviewDispatch({
    agentKey: agentKey || undefined,
    projectQuery: projectQuery || undefined,
  });
}

/** 精灵派单确认卡上的改选（工具 / 项目 / 在哪做 / 权限）：批准前先记下，批准时按改选执行；空字段 = 不改 */
export async function setDispatchChoice(
  sessionId: string,
  toolCallId: string,
  choice: { agentKey?: string; project?: string; workspaceMode?: string; permission?: string },
) {
  await createAgentBridgeService({ skipErrorNotify: true }).SetDispatchChoice({
    sessionId,
    toolCallId,
    agentKey: choice.agentKey || undefined,
    project: choice.project || undefined,
    workspaceMode: choice.workspaceMode || undefined,
    permission: choice.permission || undefined,
  });
}

export async function listTaskCheckpoints(id: string) {
  const res = await createAgentBridgeService({ skipErrorNotify: true }).ListTaskCheckpoints({ id });
  return res.items ?? [];
}

export type ContinueMode = 'follow_up' | 'handoff' | 'redo';

/** 接着做：同工具继续 / 换工具接手 / 从检查点重来。新任务、新工作树，原任务不动 */
export async function continueCodingTask(req: {
  id: string;
  prompt: string;
  agentKey?: string;
  checkpoint?: string;
  requestId: string;
}): Promise<DispatchTaskResponse> {
  return createAgentBridgeService({ skipErrorNotify: true }).ContinueTask({
    id: req.id,
    mode: undefined, // 由后端按是否换工具、是否给了检查点推断
    prompt: req.prompt,
    agentKey: req.agentKey || undefined,
    checkpoint: req.checkpoint || undefined,
    requestId: req.requestId,
  });
}

/** 本机最近的 Claude Code / Codex 会话（只读对话记录；需管理权限） */
export async function listLocalSessions() {
  const res = await createAgentBridgeService({ skipErrorNotify: true }).ListLocalSessions({});
  return res.items ?? [];
}

/** 把本机一段会话交给登记的编码工具接着做 */
export async function continueLocalSession(req: {
  tool: string;
  nativeId: string;
  agentKey: string;
  prompt: string;
  workspaceMode: string;
  requestId: string;
}): Promise<DispatchTaskResponse> {
  return createAgentBridgeService({ skipErrorNotify: true }).ContinueLocalSession({
    tool: req.tool,
    nativeId: req.nativeId,
    agentKey: req.agentKey || undefined,
    prompt: req.prompt || undefined,
    workspaceMode: req.workspaceMode || undefined,
    permission: undefined,
    requestId: req.requestId,
  });
}

// —— 展示辅助（纯函数，页面/卡片共用） ——

export const TERMINAL_STATUSES = ['done', 'failed', 'cancelled'];

export function isTerminalStatus(status: string | undefined): boolean {
  return TERMINAL_STATUSES.includes(status ?? '');
}

export function isActiveStatus(status: string | undefined): boolean {
  return ['dispatched', 'running', 'awaiting_approval', 'cancelling'].includes(status ?? '');
}

export function statusLabel(status: string | undefined): string {
  switch (status) {
    case 'dispatched':
      return workflowI18n.global.t('codingWorkflow.status.queued');
    case 'running':
      return workflowI18n.global.t('codingWorkflow.status.running');
    case 'awaiting_approval':
      return workflowI18n.global.t('codingWorkflow.status.approval');
    case 'done':
      return workflowI18n.global.t('fleet.runs.completed');
    case 'failed':
      return workflowI18n.global.t('common.status.failed');
    case 'cancelling':
    case 'cancelled':
      return workflowI18n.global.t('codingWorkflow.status.aborted');
    default:
      return status || workflowI18n.global.t('codingWorkflow.status.unknown');
  }
}

export function statusColor(status: string | undefined): string {
  switch (status) {
    case 'dispatched':
      return 'grey-7';
    case 'running':
      return 'primary';
    case 'awaiting_approval':
      return 'warning';
    case 'done':
      return 'positive';
    case 'failed':
      return 'negative';
    case 'cancelling':
    case 'cancelled':
      return 'orange-8';
    default:
      return 'grey-6';
  }
}

export function eventKindColor(kind: string | undefined): string {
  switch (kind) {
    case 'tool_call':
      return 'primary';
    case 'plan':
      return 'purple';
    case 'permission':
      return 'warning';
    case 'error':
      return 'negative';
    case 'agent_message_chunk':
    default:
      return 'grey-8';
  }
}

export function eventKindLabel(kind: string | undefined): string {
  switch (kind) {
    case 'agent_message_chunk':
      return workflowI18n.global.t('codingWorkflow.events.message');
    case 'tool_call':
      return workflowI18n.global.t('sessionDetail.timelineItem.tool_call');
    case 'plan':
      return workflowI18n.global.t('codingWorkflow.events.plan');
    case 'permission':
      return workflowI18n.global.t('ceoboard.page.bannerPermission');
    case 'error':
      return workflowI18n.global.t('chat.toolError');
    default:
      return kind || workflowI18n.global.t('codingWorkflow.events.event');
  }
}

export function parseTime(value: string | undefined): number {
  if (!value) return 0;
  const t = new Date(value).getTime();
  return Number.isNaN(t) ? 0 : t;
}

export function formatDateTime(value: string | undefined): string {
  const t = parseTime(value);
  if (!t) return '-';
  return new Date(t).toLocaleString();
}

/** 已耗时：优先 createdAt→completedAt，运行中则 createdAt→now。 */
export function formatDuration(task: CodingTask, now = Date.now()): string {
  const start = parseTime(task.createdAt);
  if (!start) return '-';
  const end = parseTime(task.completedAt) || now;
  const sec = Math.max(0, Math.floor((end - start) / 1000));
  if (sec < 60) return workflowI18n.global.t('codingWorkflow.duration.seconds', { seconds: sec });
  const min = Math.floor(sec / 60);
  if (min < 60) return workflowI18n.global.t('codingWorkflow.duration.minutes', { minutes: min, seconds: sec % 60 });
  const hr = Math.floor(min / 60);
  return workflowI18n.global.t('codingWorkflow.duration.hours', { hours: hr, minutes: min % 60 });
}

/** 运行中任务最后输出距今的分钟数（0 表示 1 分钟内）。 */
export function silentMinutes(task: CodingTask, now = Date.now()): number {
  const last = parseTime(task.lastActiveAt);
  if (!last) return 0;
  return Math.max(0, Math.floor((now - last) / 60000));
}

export function agentInitial(agent: CodingAgent | undefined | null): string {
  const name = agent?.displayName || agent?.agentKey || '?';
  return name.trim().charAt(0).toUpperCase() || '?';
}

export const CAPABILITY_OPTIONS = computed(() => [
  { value: 'read_workspace', label: workflowI18n.global.t('codingWorkflow.autonomy.readWorkspace') },
  { value: 'write_workspace', label: workflowI18n.global.t('codingWorkflow.autonomy.writeWorkspace') },
  { value: 'exec_command', label: workflowI18n.global.t('codingWorkflow.autonomy.executeCommand') },
]);

export const AUTONOMY_OPTIONS = computed(() => [
  { value: 'readonly', label: workflowI18n.global.t('codingWorkflow.autonomy.readonlyDescription') },
  { value: 'workspace', label: workflowI18n.global.t('codingWorkflow.autonomy.workspaceDescription') },
  { value: 'full', label: workflowI18n.global.t('codingWorkflow.autonomy.fullDescription') },
]);

export function autonomyLabel(value: string | undefined): string {
  const hit = AUTONOMY_OPTIONS.value.find((o) => o.value === value);
  return hit ? hit.label : value || workflowI18n.global.t('codingWorkflow.autonomy.unset');
}
