/**
 * 指令栏的交办：可交办对象的读取，以及「新开会话 → 发出指令 → 登记到交办中」。
 * 三步里前两步任一失败都算没交办成；第三步失败时事情已经派出去了，只是
 * 工作台上看不到，如实告诉用户并给出会话入口。
 */
import { ref } from 'vue';
import { listAgents } from '../agents/api';
import { uploadArtifact } from '../artifact/api';
import { readFileAsBase64 } from '../artifact/fileBase64';
import { ARTIFACT_MAX_BYTES } from '../artifact/limits';
import { sendMessage } from '../chat/api';
import { lastProject, loadDispatchData } from '../chat/composerTarget';
import { dispatchCodingTask } from '../coding/api';
import { isAbsPath } from '../conversations/handoff';
import { toolKey } from '../conversations/model';
import { executeGraph } from '../graph/api';
import { addOfficeTaskExecution, assignOfficeTask, createOfficeTask, fetchTaskFile, listTaskFiles } from '../office/api';
import type { OfficeTaskRow } from '../office/types';
import { createSession, patchSessionMetadata } from '../session/api';
import { SPIRIT_AGENT_KEY } from '../spirit/types';
import { composeDispatchMessage } from '../tasks/board';
import { listTeams } from '../teams/api';
import { parseKratosApiError } from '../../utils/kratosError';
import { randomUUID } from '../../utils/uuid';
import { commandTitle, sessionLink, type Recipient } from './command';

export type RecipientsStatus = 'loading' | 'ok' | 'error';

const AGENT_FETCH_LIMIT = 500;

async function fetchAllRecipientAgents() {
  const first = await listAgents({ limit: AGENT_FETCH_LIMIT, offset: 0 });
  if (first.length < AGENT_FETCH_LIMIT) return first;
  const out = [...first];
  for (let offset = AGENT_FETCH_LIMIT; offset < 2500; offset += AGENT_FETCH_LIMIT) {
    const batch = await listAgents({ limit: AGENT_FETCH_LIMIT, offset });
    out.push(...batch);
    if (batch.length < AGENT_FETCH_LIMIT) break;
  }
  return out;
}

export type DelegateOutcome =
  | {
      ok: true;
      /** 承载这次交办的会话入口 */
      link: string;
      /** 登记到「交办中」的任务；登记失败时为 null */
      task: OfficeTaskRow | null;
    }
  | {
      ok: false;
      message: string;
      /** 会话已建好但指令没发出去时给出，便于用户进去重发 */
      link: string;
    };

function errorText(err: unknown): string {
  return parseKratosApiError(err).message || (err instanceof Error ? err.message : '') || 'error';
}

export function useRecipients() {
  const recipients = ref<Recipient[]>([]);
  const status = ref<RecipientsStatus>('loading');

  /** Agent 与团队各自读取：一边失败或无权限不影响另一边，都失败才算读取失败。 */
  async function load(): Promise<void> {
    const [agents, teams] = await Promise.allSettled([fetchAllRecipientAgents(), listTeams()]);
    const next: Recipient[] = [];
    if (agents.status === 'fulfilled') {
      for (const agent of agents.value) {
        if (!agent.id || agent.status === 'inactive') continue;
        next.push({ kind: 'agent', id: agent.id, key: agent.agent_key, name: agent.display_name || agent.agent_key });
      }
    } else {
      console.warn('[today] agents load failed', agents.reason);
    }
    if (teams.status === 'fulfilled') {
      for (const team of teams.value) {
        if (!team.id || team.status === 'inactive') continue;
        next.push({ kind: 'team', id: team.id, key: team.team_key, name: team.display_name || team.team_key });
      }
    } else {
      console.warn('[today] teams load failed', teams.reason);
    }
    if (agents.status === 'rejected' && teams.status === 'rejected') {
      status.value = 'error';
      return;
    }
    recipients.value = next;
    status.value = 'ok';
  }

  return { recipients, status, load };
}

/** 派给 AI 时消息里的固定字样（由调用方按当前语言给）。 */
export type DispatchLabels = Parameters<typeof composeDispatchMessage>[1]['labels'];

async function resolveCodingProjectQuery(explicitProject?: string): Promise<string> {
  const direct = (explicitProject ?? '').trim() || lastProject().trim();
  if (direct) return direct;
  try {
    const data = await loadDispatchData();
    return (data.projects?.[0]?.name ?? '').trim();
  } catch {
    return '';
  }
}

async function resolveRecordAnchorSession(title: string): Promise<string> {
  try {
    const agents = await listAgents({ limit: 80 });
    const spirit = agents.find((a) => a.agent_key === SPIRIT_AGENT_KEY) ?? agents.find((a) => a.id && a.status !== 'inactive');
    if (!spirit?.id) return '';
    const rec = await createSession({
      owner_type: 'agent',
      agent_id: spirit.id,
      title,
      metadata_json: JSON.stringify({ cc_role: 'task_record' }),
    });
    return rec.id;
  } catch {
    return '';
  }
}

async function dispatchTaskToCodingTool(
  task: OfficeTaskRow,
  recipient: Recipient,
  opts: { note?: string; labels: DispatchLabels; formatDue: (iso: string) => string },
): Promise<DelegateOutcome> {
  const projectQuery = await resolveCodingProjectQuery(recipient.project);
  if (!projectQuery) {
    return { ok: false, message: '尚未登记编码项目，请先在「项目」面板登记本地仓库路径', link: '' };
  }
  if (typeof localStorage !== 'undefined') {
    localStorage.setItem('aranea.composer.lastProject', projectQuery);
  }

  const sessionId = task.session_id || (await resolveRecordAnchorSession(commandTitle(task.title)));
  const attached: string[] = [];
  const skipped: string[] = [];
  const localPaths: string[] = [];

  if (task.file_count > 0 && sessionId) {
    try {
      const files = await listTaskFiles(task.id);
      for (const file of files) {
        if (file.size > ARTIFACT_MAX_BYTES) {
          skipped.push(file.filename);
          continue;
        }
        const blob = await fetchTaskFile(file.id);
        const meta = await uploadArtifact({
          session_id: sessionId,
          name: file.filename,
          mime_type: file.content_type || 'application/octet-stream',
          data_base64: await readFileAsBase64(new File([blob], file.filename)),
        });
        attached.push(file.filename);
        if (isAbsPath(meta.storage_uri)) {
          localPaths.push(`- ${file.filename}: ${meta.storage_uri}`);
        }
      }
    } catch (err) {
      return { ok: false, message: errorText(err), link: sessionId ? `/chat?session=${encodeURIComponent(sessionId)}` : '' };
    }
  }

  const basePrompt = composeDispatchMessage(task, { note: opts.note, attached, skipped, ...opts });
  const prompt = localPaths.length > 0 ? `${basePrompt}\n\n${localPaths.join('\n')}` : basePrompt;

  try {
    const res = await dispatchCodingTask({
      sessionId: sessionId || undefined,
      agentKey: recipient.key,
      projectQuery,
      prompt,
      origin: 'workbench',
      requestId: randomUUID(),
      officeTaskId: task.id,
    });
    if (!res.task?.id) {
      return { ok: false, message: `未匹配到编码项目：${projectQuery}`, link: '' };
    }
    if (res.task.status === 'failed' || res.task.status === 'cancelled') {
      return { ok: false, message: res.task.error || res.task.status, link: '' };
    }
    const link = sessionId
      ? `/chat?session=${encodeURIComponent(sessionId)}`
      : `/tasks?focus=${encodeURIComponent(res.task.id)}`;
    await addOfficeTaskExecution(task.id, {
      kind: 'coding_task',
      ref_id: res.task.id,
      executor: toolKey(recipient.key),
      executor_name: recipient.name,
      hand: prompt,
    }).catch(() => undefined);
    try {
      const assigned = await assignOfficeTask(task.id, {
        sessionId,
        assigneeKind: 'tool',
        assigneeId: recipient.key,
        assigneeName: recipient.name,
      });
      return { ok: true, link, task: assigned };
    } catch (err) {
      console.warn('[tasks] coding task dispatched but not recorded on office_task', err);
      return { ok: true, link, task: null };
    }
  } catch (err) {
    return { ok: false, message: errorText(err), link: '' };
  }
}

async function dispatchTaskToFlow(
  task: OfficeTaskRow,
  recipient: Recipient,
  opts: { note?: string; labels: DispatchLabels; formatDue: (iso: string) => string },
): Promise<DelegateOutcome> {
  const sessionId = task.session_id || (await resolveRecordAnchorSession(commandTitle(task.title)));
  if (!sessionId) {
    return { ok: false, message: '未能创建流程承载会话，请确认已启用精灵或默认 Agent', link: '' };
  }

  const attached: string[] = [];
  const skipped: string[] = [];
  if (task.file_count > 0) {
    try {
      const files = await listTaskFiles(task.id);
      for (const file of files) {
        if (file.size > ARTIFACT_MAX_BYTES) {
          skipped.push(file.filename);
          continue;
        }
        const blob = await fetchTaskFile(file.id);
        await uploadArtifact({
          session_id: sessionId,
          name: file.filename,
          mime_type: file.content_type || 'application/octet-stream',
          data_base64: await readFileAsBase64(new File([blob], file.filename)),
        });
        attached.push(file.filename);
      }
    } catch (err) {
      return { ok: false, message: errorText(err), link: `/chat?session=${encodeURIComponent(sessionId)}` };
    }
  }

  const prompt = composeDispatchMessage(task, { note: opts.note, attached, skipped, ...opts });
  const inputKeys = recipient.flowInputKeys?.length ? recipient.flowInputKeys : ['user_input', 'input'];
  const initialState: Record<string, unknown> = {
    ...Object.fromEntries(inputKeys.map((k) => [k, prompt])),
  };
  for (const field of recipient.flowRequiredFields ?? []) {
    initialState[field] = recipient.flowState?.[field]?.trim() || task.title;
  }
  if (recipient.flowState) {
    for (const [k, v] of Object.entries(recipient.flowState)) {
      if (v.trim()) initialState[k] = v.trim();
    }
  }

  try {
    const run = await executeGraph(recipient.id, sessionId, initialState);
    if (!run.executionId) {
      return { ok: false, message: run.status || '流程启动失败', link: '' };
    }
    await patchSessionMetadata(sessionId, {
      append: {
        cc_links: [{ kind: 'flow', id: run.executionId, hand: prompt, graphId: recipient.id, name: recipient.name }],
      },
    }).catch(() => undefined);
    await addOfficeTaskExecution(task.id, {
      kind: 'graph_execution',
      ref_id: run.executionId,
      executor: `flow:${recipient.id}`,
      executor_name: recipient.name,
      hand: prompt,
    }).catch(() => undefined);

    const link = `/chat?session=${encodeURIComponent(sessionId)}`;
    try {
      const assigned = await assignOfficeTask(task.id, {
        sessionId,
        assigneeKind: 'flow',
        assigneeId: recipient.id,
        assigneeName: recipient.name,
      });
      return { ok: true, link, task: assigned };
    } catch (err) {
      console.warn('[tasks] flow execution started but not recorded on office_task', err);
      return { ok: true, link, task: null };
    }
  } catch (err) {
    return { ok: false, message: errorText(err), link: '' };
  }
}

/**
 * 把一条已有的任务派给 AI：开会话 → 附件（≤10MB 的）传成会话产物 → 发出任务说明 →
 * 任务记下执行对象与会话。前三步任一失败都算没派成，任务原样留在待办；最后一步失败时
 * 事情已经派出去了，如实告知并给会话入口（与指令栏交办同一口径）。
 */
export async function dispatchTask(
  task: OfficeTaskRow,
  recipient: Recipient,
  opts: { note?: string; labels: DispatchLabels; formatDue: (iso: string) => string },
): Promise<DelegateOutcome> {
  if (recipient.kind === 'tool') {
    return dispatchTaskToCodingTool(task, recipient, opts);
  }
  if (recipient.kind === 'flow') {
    return dispatchTaskToFlow(task, recipient, opts);
  }
  let sessionId: string;
  try {
    const session = await createSession({
      owner_type: recipient.kind,
      agent_id: recipient.kind === 'agent' ? recipient.id : undefined,
      team_id: recipient.kind === 'team' ? recipient.id : undefined,
      title: commandTitle(task.title),
    });
    sessionId = session.id;
  } catch (err) {
    return { ok: false, message: errorText(err), link: '' };
  }
  const link = sessionLink(recipient, sessionId);
  const attached: string[] = [];
  const skipped: string[] = [];
  const artifactIds: string[] = [];
  try {
    const files = task.file_count > 0 ? await listTaskFiles(task.id) : [];
    for (const file of files) {
      if (file.size > ARTIFACT_MAX_BYTES) {
        skipped.push(file.filename);
        continue;
      }
      const blob = await fetchTaskFile(file.id);
      const meta = await uploadArtifact({
        session_id: sessionId,
        name: file.filename,
        mime_type: file.content_type || 'application/octet-stream',
        data_base64: await readFileAsBase64(new File([blob], file.filename)),
      });
      artifactIds.push(meta.id);
      attached.push(file.filename);
    }
  } catch (err) {
    return { ok: false, message: errorText(err), link };
  }
  const handText = composeDispatchMessage(task, { note: opts.note, attached, skipped, ...opts });
  try {
    const ack = await sendMessage({
      session_id: sessionId,
      agent_key: recipient.kind === 'agent' ? recipient.key : undefined,
      team_id: recipient.kind === 'team' ? recipient.id : undefined,
      content: handText,
      request_id: `pending-user-${randomUUID()}`,
      options: artifactIds.length ? { attachments: artifactIds.map((id) => ({ id })) } : undefined,
    });
    if (ack.status !== 'accepted' && ack.status !== 'queued') return { ok: false, message: ack.status, link };
  } catch (err) {
    return { ok: false, message: errorText(err), link };
  }
  await addOfficeTaskExecution(task.id, {
    kind: 'session',
    ref_id: sessionId,
    executor: `${recipient.kind}:${recipient.id}`,
    executor_name: recipient.name,
    hand: handText,
  }).catch(() => undefined);
  try {
    const assigned = await assignOfficeTask(task.id, {
      sessionId,
      assigneeKind: recipient.kind,
      assigneeId: recipient.id,
      assigneeName: recipient.name,
    });
    return { ok: true, link, task: assigned };
  } catch (err) {
    console.warn('[tasks] dispatched but not recorded', err);
    return { ok: true, link, task: null };
  }
}

/** 往承载会话里补一句话：追加指令、或退回返工的意见。 */
export async function followUp(
  run: { sessionId?: string; assigneeKind?: string; assigneeId?: string },
  text: string,
  recipients: readonly Recipient[],
): Promise<string> {
  const content = text.trim();
  if (!run.sessionId || !content) return '';
  const agent =
    run.assigneeKind === 'agent' ? recipients.find((r) => r.kind === 'agent' && r.id === run.assigneeId) : null;
  try {
    const ack = await sendMessage({
      session_id: run.sessionId,
      agent_key: agent?.key,
      team_id: run.assigneeKind === 'team' ? run.assigneeId : undefined,
      content,
      request_id: `pending-user-${randomUUID()}`,
    });
    return ack.status === 'accepted' || ack.status === 'queued' ? '' : ack.status;
  } catch (err) {
    return errorText(err);
  }
}

/**
 * 派出去以后又给任务加了附件：≤10MB 的传成承载会话的产物，再发一句「补充了附件：…」带上它们，
 * 执行者才拿得到。返回错误文案，成功返回空串；没有能转的文件时什么也不做。
 */
export async function forwardFiles(
  run: { sessionId?: string; assigneeKind?: string; assigneeId?: string },
  files: readonly File[],
  recipients: readonly Recipient[],
  label: string,
): Promise<string> {
  const sendable = files.filter((file) => file.size <= ARTIFACT_MAX_BYTES);
  if (!run.sessionId || !sendable.length) return '';
  const agent =
    run.assigneeKind === 'agent' ? recipients.find((r) => r.kind === 'agent' && r.id === run.assigneeId) : null;
  try {
    const ids: string[] = [];
    for (const file of sendable) {
      const meta = await uploadArtifact({
        session_id: run.sessionId,
        name: file.name,
        mime_type: file.type || 'application/octet-stream',
        data_base64: await readFileAsBase64(file),
      });
      ids.push(meta.id);
    }
    const ack = await sendMessage({
      session_id: run.sessionId,
      agent_key: agent?.key,
      team_id: run.assigneeKind === 'team' ? run.assigneeId : undefined,
      content: `${label}${sendable.map((f) => f.name).join('、')}`,
      request_id: `pending-user-${randomUUID()}`,
      options: { attachments: ids.map((id) => ({ id })) },
    });
    return ack.status === 'accepted' || ack.status === 'queued' ? '' : ack.status;
  } catch (err) {
    return errorText(err);
  }
}

export async function delegate(recipient: Recipient, text: string): Promise<DelegateOutcome> {
  const content = text.trim();
  const title = commandTitle(content);
  if (recipient.kind === 'tool') {
    const projectQuery = await resolveCodingProjectQuery(recipient.project);
    if (!projectQuery) {
      return { ok: false, message: '尚未登记编码项目，请先在「项目」面板登记本地仓库路径', link: '' };
    }
    const sessionId = await resolveRecordAnchorSession(title);
    try {
      const task = await createOfficeTask(title, content, {
        sessionId,
        assigneeKind: 'tool',
        assigneeId: recipient.key,
        assigneeName: recipient.name,
      });
      const res = await dispatchCodingTask({
        sessionId: sessionId || undefined,
        agentKey: recipient.key,
        projectQuery,
        prompt: content,
        origin: 'workbench',
        requestId: randomUUID(),
        officeTaskId: task.id,
      });
      if (!res.task?.id || res.task.status === 'failed' || res.task.status === 'cancelled') {
        return { ok: false, message: res.task?.error || 'dispatch failed', link: '' };
      }
      await addOfficeTaskExecution(task.id, {
        kind: 'coding_task',
        ref_id: res.task.id,
        executor: toolKey(recipient.key),
        executor_name: recipient.name,
        hand: content,
      }).catch(() => undefined);
      const link = sessionId
        ? `/chat?session=${encodeURIComponent(sessionId)}`
        : `/tasks?focus=${encodeURIComponent(res.task.id)}`;
      return { ok: true, link, task };
    } catch (err) {
      return { ok: false, message: errorText(err), link: '' };
    }
  }
  let sessionId: string;
  try {
    const session = await createSession({
      owner_type: recipient.kind,
      agent_id: recipient.kind === 'agent' ? recipient.id : undefined,
      team_id: recipient.kind === 'team' ? recipient.id : undefined,
      title,
    });
    sessionId = session.id;
  } catch (err) {
    return { ok: false, message: errorText(err), link: '' };
  }
  const link = sessionLink(recipient, sessionId);
  try {
    const ack = await sendMessage({
      session_id: sessionId,
      agent_key: recipient.kind === 'agent' ? recipient.key : undefined,
      team_id: recipient.kind === 'team' ? recipient.id : undefined,
      content,
      request_id: `pending-user-${randomUUID()}`,
    });
    if (ack.status !== 'accepted' && ack.status !== 'queued') return { ok: false, message: ack.status, link };
  } catch (err) {
    return { ok: false, message: errorText(err), link };
  }
  try {
    const task = await createOfficeTask(title, content, {
      sessionId,
      assigneeKind: recipient.kind,
      assigneeId: recipient.id,
      assigneeName: recipient.name,
    });
    return { ok: true, link, task };
  } catch (err) {
    console.warn('[today] delegation sent but not registered', err);
    return { ok: true, link, task: null };
  }
}
