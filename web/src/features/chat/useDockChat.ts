/**
 * 全局底部指令栏的原地轻量对话状态机：
 * 1. 直连平台会话（createSession / listSessions / listSessionChatMessages / deleteSession）与 V2 流式通道；
 * 2. 将每个 Agent 当前激活的 sessionId 与对话舱开合状态持久化到 localStorage，切页或重开面板自动从服务端恢复对话历史；
 * 3. 支持紧凑切换历史会话、一键新建空白对话、一键删除当前或指定历史对话，以及一键「转为任务」闭环。
 */
import { computed, onBeforeUnmount, reactive, ref, watch, type Ref } from 'vue';
import { uploadArtifact } from '../artifact/api';
import { readFileAsBase64 } from '../artifact/fileBase64';
import { ARTIFACT_MAX_BYTES } from '../artifact/limits';
import {
  cancelCodingTask,
  dispatchCodingTask,
  getCodingTask,
  listCodingTaskEvents,
  resumeCodingSession,
} from '../coding/api';
import { isAbsPath } from '../conversations/handoff';
import { cancelGraphExecution, executeGraph, getGraphExecution } from '../graph/api';
import {
  createSession,
  deleteSession,
  listSessionChatMessages,
  listSessions,
  listTeamSessions,
  patchSessionMetadata,
  type Session,
} from '../session/api';
import { SPIRIT_AGENT_KEY } from '../spirit/types';
import { commandTitle, recipientRef, sessionLink, type Recipient } from '../today/command';
import { parseKratosApiError } from '../../utils/kratosError';
import { randomUUID } from '../../utils/uuid';
import type { WsSessionStream } from '../../realtime/createWsSessionStream';
import { retrySession, sendMessage, stopGeneration } from './api';
import { renderChatMarkdown, stripStreamingFactMarks } from './chatMessageMarkdown';
import { CC_REFRESH_EVENT } from './composables/useComposerDispatch';
import { lastProject, loadDispatchData } from './composerTarget';
import { createChatStream, createTeamStream } from './useEnvelopeStream';
import type { StepCreatedPayload, StepKind, StepStreamingPayload, StepUpdatedPayload, V2WsEnvelope } from './v2Types';

const TARGET_STORE_KEY = 'aranea.dock.chatTarget';
const TARGET_OBJ_STORE_KEY = 'aranea.dock.chatTargetObj';
const POD_OPEN_KEY = 'aranea.dock.podOpen';
const SESSIONS_MAP_KEY = 'aranea.dock.sessions';
/** 标记用户主动点了「新建对话」，下次发消息前不再自动回填旧历史会话 */
const NEW_SESSION_SENTINEL = '__new__';

export interface DockChatMessage {
  id: string;
  role: 'user' | 'assistant';
  content: string;
  html: string;
  files: string[];
  thinking: string;
  activeTool: string;
  status: 'streaming' | 'done' | 'error';
  errorMessage: string;
  createdAt: string;
}

export interface DockRecentSession {
  id: string;
  title: string;
  updatedAt: string;
}

interface StepBuffer {
  seq: number;
  kind: StepKind;
  content: string;
  reasoning: string;
  toolName: string;
  generationId: string;
}

interface TargetConversation {
  sessionId: string;
  sessionTitle: string;
  messages: DockChatMessage[];
  recentSessions: DockRecentSession[];
  streaming: boolean;
  hydrating: boolean;
  hydratedOnce: boolean;
  lastUserText: string;
  activeCodingTaskId?: string;
  codingEventSeq?: number;
  activeFlowExecutionId?: string;
}

function readStoredTargetObj(): Recipient | null {
  try {
    const raw = window.localStorage.getItem(TARGET_OBJ_STORE_KEY);
    if (!raw) return null;
    const p = JSON.parse(raw) as Partial<Recipient> | null;
    if (
      p &&
      (p.kind === 'agent' || p.kind === 'team' || p.kind === 'tool' || p.kind === 'flow') &&
      typeof p.id === 'string' &&
      p.id &&
      typeof p.name === 'string' &&
      p.name
    ) {
      return {
        kind: p.kind,
        id: p.id,
        key: typeof p.key === 'string' ? p.key : p.id,
        name: p.name,
        project: typeof p.project === 'string' ? p.project : undefined,
        icon: typeof p.icon === 'string' ? p.icon : undefined,
        flowInputKeys: Array.isArray(p.flowInputKeys) ? p.flowInputKeys.map(String) : undefined,
        flowRequiredFields: Array.isArray(p.flowRequiredFields) ? p.flowRequiredFields.map(String) : undefined,
      };
    }
    return null;
  } catch {
    return null;
  }
}

function writeStoredTargetObj(target: Recipient | null) {
  try {
    if (target) window.localStorage.setItem(TARGET_OBJ_STORE_KEY, JSON.stringify(target));
    else window.localStorage.removeItem(TARGET_OBJ_STORE_KEY);
  } catch {
    /* ignore */
  }
}

function readStoredTarget(): string {
  try {
    return window.localStorage.getItem(TARGET_STORE_KEY) ?? '';
  } catch {
    return '';
  }
}

function writeStoredTarget(value: string) {
  try {
    if (value) window.localStorage.setItem(TARGET_STORE_KEY, value);
    else window.localStorage.removeItem(TARGET_STORE_KEY);
  } catch {
    /* ignore storage quota or privacy restrictions */
  }
}

function readPodOpen(): boolean {
  try {
    return window.localStorage.getItem(POD_OPEN_KEY) === '1';
  } catch {
    return false;
  }
}

function writePodOpen(open: boolean) {
  try {
    window.localStorage.setItem(POD_OPEN_KEY, open ? '1' : '0');
  } catch {
    /* ignore */
  }
}

function readStoredSessionMap(): Record<string, string> {
  try {
    const raw = window.localStorage.getItem(SESSIONS_MAP_KEY);
    if (!raw) return {};
    const parsed: unknown = JSON.parse(raw);
    return parsed && typeof parsed === 'object' && !Array.isArray(parsed) ? (parsed as Record<string, string>) : {};
  } catch {
    return {};
  }
}

function writeStoredSession(targetKey: string, sid: string) {
  try {
    const next = readStoredSessionMap();
    if (sid) next[targetKey] = sid;
    else delete next[targetKey];
    window.localStorage.setItem(SESSIONS_MAP_KEY, JSON.stringify(next));
  } catch {
    /* ignore */
  }
}

function isTaskRecordBag(s: Session): boolean {
  if (!s.metadata_json) return false;
  return s.metadata_json.includes('"task_record"');
}

function extractErrorMessage(err: unknown, fallback: string): string {
  const parsed = parseKratosApiError(err).message;
  if (parsed) return parsed;
  if (err instanceof Error && err.message) return err.message;
  return fallback;
}

function matchMentionPrefix(raw: string, recipients: readonly Recipient[]): { target: Recipient; rest: string } | null {
  const trimmed = raw.trim();
  if (!trimmed.startsWith('@')) return null;
  const body = trimmed.slice(1);
  const lower = body.toLowerCase();
  let best: { target: Recipient; len: number } | null = null;
  for (const r of recipients) {
    for (const label of [r.name, r.key]) {
      const candidate = label.trim().toLowerCase();
      if (!candidate || !lower.startsWith(candidate)) continue;
      const nextChar = body.charAt(candidate.length);
      if (nextChar && !/[\s,:;\uff1a\uff0c\u3001]/.test(nextChar)) continue;
      if (!best || candidate.length > best.len) best = { target: r, len: candidate.length };
    }
  }
  if (!best) return null;
  const rest = body
    .slice(best.len)
    .replace(/^[\s,:;\uff1a\uff0c\u3001]+/, '')
    .trim();
  return rest ? { target: best.target, rest } : null;
}

export function useDockChat(opts: {
  recipients: Ref<readonly Recipient[]>;
  ensureRecipients: () => Promise<void>;
  fallbackErrorText: () => string;
  noAgentText: () => string;
}) {
  const selectedRef = ref(readStoredTarget());
  const selectedObj = ref<Recipient | null>(readStoredTargetObj());
  const podOpen = ref(readPodOpen());
  const conversations = reactive(new Map<string, TargetConversation>());

  watch(podOpen, (v) => writePodOpen(v));

  let activeStream: WsSessionStream | null = null;
  let activeStreamSessionId = '';
  let codingPollTimer: ReturnType<typeof setTimeout> | null = null;
  let streamEpoch = 0;
  let sendInFlight = false;
  const stepBuffers = new Map<string, StepBuffer>();

  const defaultTarget = computed<Recipient | null>(() => {
    const list = opts.recipients.value;
    if (!list.length) return null;
    return list.find((r) => r.kind === 'agent' && r.key === SPIRIT_AGENT_KEY) ?? list[0] ?? null;
  });

  const currentTarget = computed<Recipient | null>(() => {
    const list = opts.recipients.value;
    if (selectedRef.value) {
      const matched = list.find((r) => recipientRef(r) === selectedRef.value);
      if (matched) {
        const snap = selectedObj.value && recipientRef(selectedObj.value) === selectedRef.value ? selectedObj.value : null;
        return snap ? { ...matched, icon: matched.icon || snap.icon, project: snap.project || matched.project } : matched;
      }
      if (selectedObj.value && recipientRef(selectedObj.value) === selectedRef.value) {
        return selectedObj.value;
      }
    }
    return defaultTarget.value;
  });

  const currentKey = computed(() => (currentTarget.value ? recipientRef(currentTarget.value) : '__default__'));

  function getOrCreateConv(key: string): TargetConversation {
    let conv = conversations.get(key);
    if (!conv) {
      conv = reactive<TargetConversation>({
        sessionId: '',
        sessionTitle: '',
        messages: [],
        recentSessions: [],
        streaming: false,
        hydrating: false,
        hydratedOnce: false,
        lastUserText: '',
      });
      conversations.set(key, conv);
    }
    return conv;
  }

  const activeConv = computed(() => getOrCreateConv(currentKey.value));
  const messages = computed(() => activeConv.value.messages);
  const recentSessions = computed(() => activeConv.value.recentSessions);
  const sessionTitle = computed(() => activeConv.value.sessionTitle);
  const streaming = computed(() => activeConv.value.streaming);
  const hydrating = computed(() => activeConv.value.hydrating);
  const sessionId = computed(() => activeConv.value.sessionId);

  const fullChatLink = computed(() => {
    const target = currentTarget.value;
    const sid = sessionId.value;
    if (target && sid) return sessionLink(target, sid);
    if (target) {
      if (target.kind === 'tool' || target.kind === 'flow') return '/chat';
      const owner = target.kind === 'team' ? 'team' : 'agent';
      return `/chat?${owner}=${encodeURIComponent(target.id)}`;
    }
    return '/chat';
  });

  function clearCodingPollTimer() {
    if (codingPollTimer !== null) {
      clearTimeout(codingPollTimer);
      codingPollTimer = null;
    }
  }

  function disconnectStream() {
    streamEpoch += 1;
    clearCodingPollTimer();
    stepBuffers.clear();
    if (activeStream) {
      activeStream.disconnect();
      activeStream = null;
    }
    activeStreamSessionId = '';
  }

  function currentAssistantMessage(conv: TargetConversation): DockChatMessage | null {
    for (let i = conv.messages.length - 1; i >= 0; i -= 1) {
      const item = conv.messages[i];
      if (item?.role === 'assistant') return item;
    }
    return null;
  }

  function syncReplyFromSteps(msg: DockChatMessage) {
    const replyParts = [...stepBuffers.values()]
      .filter((s) => s.kind === 'reply' && s.content)
      .sort((a, b) => a.seq - b.seq)
      .map((s) => stripStreamingFactMarks(s.content))
      .filter(Boolean);
    if (!replyParts.length) return;
    const joined = replyParts.join('\n\n');
    msg.content = joined;
    msg.html = renderChatMarkdown(joined);
  }

  async function refreshRecentSessions(target: Recipient, conv: TargetConversation): Promise<DockRecentSession[]> {
    if (target.kind === 'tool' || target.kind === 'flow') return conv.recentSessions;
    try {
      const rows = target.kind === 'team' ? await listTeamSessions(target.id, 15) : await listSessions(target.id, 15);
      const filtered = rows
        .filter((s) => s.id && !s.deleted_at && !isTaskRecordBag(s))
        .slice(0, 12)
        .map((s) => ({
          id: s.id,
          title: s.title.trim(),
          updatedAt: s.last_message_at || s.updated_at || s.created_at || '',
        }));
      conv.recentSessions.splice(0, conv.recentSessions.length, ...filtered);
      if (conv.sessionId) {
        const hit = filtered.find((s) => s.id === conv.sessionId);
        if (hit && hit.title) conv.sessionTitle = hit.title;
      }
      return filtered;
    } catch {
      return conv.recentSessions;
    }
  }

  async function loadSessionMessages(conv: TargetConversation, target: Recipient, sid: string): Promise<boolean> {
    conv.hydrating = true;
    try {
      const { items } = await listSessionChatMessages(sid, 60);
      const mapped: DockChatMessage[] = [];
      for (const row of items) {
        if (row.role !== 'user' && row.role !== 'assistant') continue;
        const cleaned = stripStreamingFactMarks(row.content_markdown || '');
        if (!cleaned && !row.error_message) continue;
        mapped.push({
          id: row.id || `m-${randomUUID()}`,
          role: row.role,
          content: cleaned,
          html: row.role === 'assistant' && cleaned ? renderChatMarkdown(cleaned) : '',
          files: [],
          thinking: '',
          activeTool: '',
          status: row.status === 'failed' || row.status === 'error' ? 'error' : 'done',
          errorMessage: row.error_message || '',
          createdAt: row.created_at || '',
        });
      }
      conv.sessionId = sid;
      const meta = conv.recentSessions.find((s) => s.id === sid);
      conv.sessionTitle = meta?.title || mapped.find((m) => m.role === 'user')?.content.slice(0, 36) || '';
      conv.messages.splice(0, conv.messages.length, ...mapped);
      writeStoredSession(recipientRef(target), sid);
      return true;
    } catch {
      return false;
    } finally {
      conv.hydrating = false;
    }
  }

  /** 确保当前 Agent 的最近会话列表与上次活跃对话已恢复（幂等，切页重挂载不丢记录） */
  async function ensureHydrated(force = false) {
    await opts.ensureRecipients();
    const target = currentTarget.value;
    if (!target) return;
    const key = recipientRef(target);
    const conv = getOrCreateConv(key);
    if (conv.hydratedOnce && !force) return;
    conv.hydratedOnce = true;

    const list = await refreshRecentSessions(target, conv);
    if (conv.messages.length > 0 || conv.streaming) return;

    const storedMap = readStoredSessionMap();
    const storedSid = storedMap[key];
    if (storedSid === NEW_SESSION_SENTINEL) {
      return;
    }
    if (storedSid) {
      const ok = await loadSessionMessages(conv, target, storedSid);
      if (ok) return;
    }
    if (list.length > 0 && list[0]) {
      await loadSessionMessages(conv, target, list[0].id);
    }
  }

  async function hydrateLatestReply(conv: TargetConversation, sid: string, epoch: number) {
    try {
      const { items } = await listSessionChatMessages(sid, 20);
      if (epoch !== streamEpoch) return;
      const latestAssistant = [...items].reverse().find((m) => m.role === 'assistant' && m.content_markdown.trim());
      const msg = currentAssistantMessage(conv);
      if (latestAssistant && msg && !msg.content.trim()) {
        const cleaned = stripStreamingFactMarks(latestAssistant.content_markdown);
        msg.content = cleaned;
        msg.html = renderChatMarkdown(cleaned);
        msg.status = 'done';
      }
    } catch {
      /* snapshot hydration is best-effort fallback */
    }
  }

  function attachStream(conv: TargetConversation, target: Recipient, sid: string) {
    if (activeStream && activeStreamSessionId === sid) {
      if (!activeStream.connected.value) activeStream.connect();
      return;
    }
    disconnectStream();
    const epoch = streamEpoch;
    activeStreamSessionId = sid;

    const handleEvent = (envelope: V2WsEnvelope) => {
      if (epoch !== streamEpoch) return;
      const msg = currentAssistantMessage(conv);
      if (!msg) return;

      switch (envelope.kind) {
        case 'turn.started':
          conv.streaming = true;
          msg.status = 'streaming';
          break;

        case 'step.created': {
          const step = (envelope.payload as StepCreatedPayload).Step;
          if (!step?.ID) break;
          stepBuffers.set(step.ID, {
            seq: step.Seq ?? stepBuffers.size + 1,
            kind: step.Kind,
            content: step.Content ?? '',
            reasoning: step.Reasoning ?? '',
            toolName: step.ToolName ?? '',
            generationId: '',
          });
          if (step.Kind === 'thinking') {
            msg.thinking = stripStreamingFactMarks(step.Content || step.Reasoning || '');
          } else if (step.Kind === 'action') {
            msg.activeTool = step.ToolName || '';
          } else if (step.Kind === 'reply') {
            msg.thinking = '';
            msg.activeTool = '';
            syncReplyFromSteps(msg);
          } else if (step.Kind === 'error') {
            msg.errorMessage = step.Content || opts.fallbackErrorText();
          }
          break;
        }

        case 'step.streaming': {
          const delta = envelope.payload as StepStreamingPayload;
          if (!delta?.StepID) break;
          let buf = stepBuffers.get(delta.StepID);
          if (!buf) {
            buf = {
              seq: stepBuffers.size + 1,
              kind: delta.DeltaField === 'reasoning' ? 'thinking' : 'reply',
              content: '',
              reasoning: '',
              toolName: '',
              generationId: delta.GenerationID ?? '',
            };
            stepBuffers.set(delta.StepID, buf);
          } else if (delta.GenerationID && buf.generationId && buf.generationId !== delta.GenerationID) {
            buf.content = '';
            buf.reasoning = '';
          }
          if (delta.GenerationID) buf.generationId = delta.GenerationID;

          if (delta.DeltaField === 'reasoning') {
            buf.reasoning += delta.DeltaChunk ?? '';
            msg.thinking = stripStreamingFactMarks(buf.reasoning);
          } else {
            buf.kind = 'reply';
            buf.content += delta.DeltaChunk ?? '';
            msg.activeTool = '';
            syncReplyFromSteps(msg);
          }
          break;
        }

        case 'step.updated':
        case 'step.completed':
        case 'step.failed': {
          const step = (envelope.payload as StepUpdatedPayload).Step;
          if (!step?.ID) break;
          const existing = stepBuffers.get(step.ID);
          stepBuffers.set(step.ID, {
            seq: step.Seq ?? existing?.seq ?? stepBuffers.size + 1,
            kind: step.Kind,
            content: step.Content || existing?.content || '',
            reasoning: step.Reasoning || existing?.reasoning || '',
            toolName: step.ToolName || existing?.toolName || '',
            generationId: existing?.generationId ?? '',
          });
          if (step.Kind === 'action' && (envelope.kind === 'step.completed' || envelope.kind === 'step.failed')) {
            if (msg.activeTool === step.ToolName) msg.activeTool = '';
          }
          if (step.Kind === 'reply') {
            syncReplyFromSteps(msg);
          }
          if (envelope.kind === 'step.failed' && !msg.content) {
            msg.errorMessage = step.Content || step.ToolErrorCode || opts.fallbackErrorText();
          }
          break;
        }

        case 'turn.completed':
        case 'task.completed': {
          conv.streaming = false;
          msg.thinking = '';
          msg.activeTool = '';
          syncReplyFromSteps(msg);
          msg.status = 'done';
          if (!msg.content.trim()) {
            void hydrateLatestReply(conv, sid, epoch);
          }
          void refreshRecentSessions(target, conv);
          break;
        }

        case 'turn.failed':
        case 'task.failed': {
          conv.streaming = false;
          msg.thinking = '';
          msg.activeTool = '';
          syncReplyFromSteps(msg);
          if (!msg.content.trim()) {
            msg.status = 'error';
            msg.errorMessage = msg.errorMessage || opts.fallbackErrorText();
          } else {
            msg.status = 'done';
          }
          break;
        }

        case 'task.cancelled': {
          conv.streaming = false;
          msg.thinking = '';
          msg.activeTool = '';
          msg.status = 'done';
          break;
        }

        default:
          break;
      }
    };

    const factory = target.kind === 'team' ? createTeamStream : createChatStream;
    activeStream = factory(sid, { onV2Event: handleEvent });
    activeStream.connect();
  }

  async function selectTarget(target: Recipient) {
    const nextRef = recipientRef(target);
    selectedObj.value = { ...target };
    writeStoredTargetObj(selectedObj.value);
    if (target.kind === 'tool' && target.project) {
      try {
        window.localStorage.setItem('aranea.composer.lastProject', target.project);
      } catch {
        /* ignore */
      }
    }
    if (selectedRef.value !== nextRef) {
      selectedRef.value = nextRef;
      writeStoredTarget(nextRef);
      disconnectStream();
    }
    await ensureHydrated();
    const conv = getOrCreateConv(nextRef);
    if (target.kind !== 'tool' && target.kind !== 'flow' && conv.sessionId && conv.streaming) {
      attachStream(conv, target, conv.sessionId);
    }
  }

  function setToolProject(project: string) {
    const cur = currentTarget.value;
    if (!cur || cur.kind !== 'tool') return;
    const updated: Recipient = { ...cur, project };
    selectedObj.value = updated;
    writeStoredTargetObj(updated);
    if (project) {
      try {
        window.localStorage.setItem('aranea.composer.lastProject', project);
      } catch {
        /* ignore */
      }
    }
  }

  async function switchSession(sid: string) {
    const target = currentTarget.value;
    if (!target || !sid) return;
    const conv = activeConv.value;
    if (conv.sessionId === sid && conv.messages.length > 0) return;
    if (conv.streaming) await stopChat();
    disconnectStream();
    await loadSessionMessages(conv, target, sid);
  }

  async function startNewChat() {
    const target = currentTarget.value;
    const conv = activeConv.value;
    if (conv.streaming) {
      await stopChat();
    }
    disconnectStream();
    conv.sessionId = '';
    conv.sessionTitle = '';
    conv.messages.splice(0, conv.messages.length);
    conv.streaming = false;
    conv.lastUserText = '';
    conv.activeCodingTaskId = '';
    conv.codingEventSeq = 0;
    conv.activeFlowExecutionId = '';
    if (target) {
      writeStoredSession(recipientRef(target), NEW_SESSION_SENTINEL);
    }
  }

  async function removeSession(targetSessionId?: string): Promise<boolean> {
    const target = currentTarget.value;
    const conv = activeConv.value;
    const sid = targetSessionId || conv.sessionId;
    const deletingCurrent = !targetSessionId || sid === conv.sessionId;

    if (deletingCurrent && conv.streaming) {
      await stopChat();
    }
    if (deletingCurrent) {
      disconnectStream();
    }

    if (sid) {
      try {
        await deleteSession(sid);
      } catch {
        return false;
      }
    }

    const idx = conv.recentSessions.findIndex((s) => s.id === sid);
    if (idx >= 0) conv.recentSessions.splice(idx, 1);

    if (deletingCurrent) {
      conv.sessionId = '';
      conv.sessionTitle = '';
      conv.messages.splice(0, conv.messages.length);
      conv.streaming = false;
      conv.lastUserText = '';
      if (target) {
        // 删除当前对话后若还有其他最近对话，平滑切到上一条；否则落回空白新对话
        const nextRecent = conv.recentSessions[0];
        if (nextRecent) {
          await loadSessionMessages(conv, target, nextRecent.id);
        } else {
          writeStoredSession(recipientRef(target), NEW_SESSION_SENTINEL);
        }
      }
    }
    return true;
  }

  function startCodingTaskMonitor(
    conv: TargetConversation,
    target: Recipient,
    taskId: string,
    projectQuery: string,
    aiMsg: DockChatMessage,
  ) {
    clearCodingPollTimer();
    const epoch = ++streamEpoch;
    let outputChunks: string[] = [];

    const tick = async () => {
      if (epoch !== streamEpoch) return;
      try {
        const afterSeq = conv.codingEventSeq ?? 0;
        const [events, task] = await Promise.all([
          listCodingTaskEvents(taskId, afterSeq, 100).catch(() => []),
          getCodingTask(taskId, { skipErrorNotify: true }),
        ]);
        if (epoch !== streamEpoch) return;

        for (const ev of events) {
          const seq = Number(ev.seq ?? 0);
          if (seq > (conv.codingEventSeq ?? 0)) conv.codingEventSeq = seq;
          const kind = (ev.kind ?? '').toLowerCase();
          const text = (ev.text ?? ev.title ?? '').trim();
          if ((kind.includes('tool') || kind.includes('command')) && text) {
            aiMsg.activeTool = text.slice(0, 48);
          } else if ((kind.includes('assistant') || kind.includes('message') || kind.includes('output')) && text) {
            outputChunks.push(text);
          }
        }

        if (outputChunks.length > 0) {
          const joined = outputChunks.join('\n\n');
          aiMsg.content = joined;
          aiMsg.html = renderChatMarkdown(joined);
        }

        const st = (task.status ?? '').toLowerCase();
        if (st === 'awaiting_approval') {
          aiMsg.activeTool = '等待权限确认（可点击右上在对话页完整打开审批）';
        }

        if (st === 'done' || st === 'completed') {
          conv.streaming = false;
          aiMsg.activeTool = '';
          aiMsg.thinking = '';
          const finalText =
            outputChunks.join('\n\n').trim() ||
            (task.summary ?? '').trim() ||
            `已完成编码任务（${target.name} · ${projectQuery}）`;
          aiMsg.content = finalText;
          aiMsg.html = renderChatMarkdown(finalText);
          aiMsg.status = 'done';
          window.dispatchEvent(new CustomEvent(CC_REFRESH_EVENT));
          return;
        }

        if (st === 'failed' || st === 'cancelled' || st === 'canceled') {
          conv.streaming = false;
          aiMsg.activeTool = '';
          aiMsg.thinking = '';
          if (!aiMsg.content.trim()) {
            aiMsg.status = 'error';
            aiMsg.errorMessage = task.error || opts.fallbackErrorText();
          } else {
            aiMsg.status = 'done';
          }
          window.dispatchEvent(new CustomEvent(CC_REFRESH_EVENT));
          return;
        }
      } catch {
        /* transient poll failure; retry next tick */
      }
      if (epoch === streamEpoch && conv.streaming) {
        codingPollTimer = setTimeout(() => void tick(), 1400);
      }
    };

    codingPollTimer = setTimeout(() => void tick(), 700);
  }

  async function sendToolChat(
    conv: TargetConversation,
    target: Recipient,
    key: string,
    effectiveText: string,
    files: readonly File[],
    aiMsg: DockChatMessage,
    nowIso: string,
  ): Promise<boolean> {
    let projectQuery = (target.project ?? '').trim() || lastProject().trim();
    if (!projectQuery) {
      const data = await loadDispatchData().catch(() => null);
      projectQuery = (data?.projects?.[0]?.name ?? '').trim();
    }
    if (!projectQuery) {
      conv.streaming = false;
      aiMsg.status = 'error';
      aiMsg.errorMessage = '尚未登记本地编码项目，请先在「项目」面板添加仓库目录';
      return false;
    }

    // 为编码工具会话建立/复用精灵留痕锚点会话，使上传文件拥有本机路径且支持一键跳转完整对话页
    if (!conv.sessionId) {
      const spirit =
        opts.recipients.value.find((r) => r.kind === 'agent' && r.key === SPIRIT_AGENT_KEY) ??
        opts.recipients.value.find((r) => r.kind === 'agent');
      if (spirit?.id) {
        const title = commandTitle(effectiveText || files[0]?.name || target.name);
        const created = await createSession({
          owner_type: 'agent',
          agent_id: spirit.id,
          title,
          metadata_json: JSON.stringify({ cc_role: 'task_record' }),
        }).catch(() => null);
        if (created?.id) {
          conv.sessionId = created.id;
          conv.sessionTitle = created.title || title;
          conv.hydratedOnce = true;
          writeStoredSession(key, created.id);
          conv.recentSessions.unshift({ id: created.id, title: conv.sessionTitle, updatedAt: nowIso });
        }
      }
    }

    const localFileLines: string[] = [];
    if (files.length && conv.sessionId) {
      for (const file of files) {
        if (file.size > ARTIFACT_MAX_BYTES) continue;
        const meta = await uploadArtifact({
          session_id: conv.sessionId,
          name: file.name,
          mime_type: file.type || 'application/octet-stream',
          data_base64: await readFileAsBase64(file),
        });
        if (isAbsPath(meta.storage_uri)) {
          localFileLines.push(`- ${file.name}: ${meta.storage_uri}`);
        }
      }
    }

    const prompt = localFileLines.length
      ? `${effectiveText}\n\n附加资料：\n${localFileLines.join('\n')}`
      : effectiveText || files.map((f) => f.name).join(', ');

    aiMsg.thinking = `${target.name} · ${projectQuery}`;

    let dispatchedTaskId = '';
    if (conv.activeCodingTaskId && !files.length) {
      const resumed = await resumeCodingSession(conv.activeCodingTaskId, prompt).catch(() => null);
      if (resumed?.id && resumed.status !== 'failed' && resumed.status !== 'cancelled') {
        dispatchedTaskId = resumed.id;
      }
    }

    if (!dispatchedTaskId) {
      const res = await dispatchCodingTask({
        sessionId: conv.sessionId || undefined,
        agentKey: target.key,
        projectQuery,
        prompt,
        origin: 'composer',
        requestId: randomUUID(),
      });
      if (!res.task?.id) {
        conv.streaming = false;
        aiMsg.status = 'error';
        aiMsg.errorMessage = `未匹配到编码项目：${projectQuery}`;
        return false;
      }
      if (res.task.status === 'failed' || res.task.status === 'cancelled') {
        conv.streaming = false;
        aiMsg.status = 'error';
        aiMsg.errorMessage = res.task.error || opts.fallbackErrorText();
        return false;
      }
      dispatchedTaskId = res.task.id;
      conv.codingEventSeq = 0;
    }

    conv.activeCodingTaskId = dispatchedTaskId;
    window.dispatchEvent(new CustomEvent(CC_REFRESH_EVENT));
    startCodingTaskMonitor(conv, target, dispatchedTaskId, projectQuery, aiMsg);
    return true;
  }

  function extractFlowFinalOutput(stateObj: Record<string, unknown>, stepCount: number, flowName: string): string {
    for (const candidateKey of ['output', 'summary', 'review_result', 'result', 'final_output', 'intermediate']) {
      const val = stateObj[candidateKey];
      if (typeof val === 'string' && val.trim()) return val.trim();
    }
    return `已完成流程「${flowName}」（共执行 ${stepCount} 个节点）`;
  }

  function startFlowExecutionMonitor(
    conv: TargetConversation,
    target: Recipient,
    executionId: string,
    aiMsg: DockChatMessage,
  ) {
    clearCodingPollTimer();
    const epoch = ++streamEpoch;

    const tick = async () => {
      if (epoch !== streamEpoch) return;
      try {
        const exec = await getGraphExecution(executionId);
        if (epoch !== streamEpoch) return;

        const st = (exec.status ?? '').toLowerCase();
        if (st === 'running' || st === 'pending') {
          aiMsg.activeTool = exec.currentNode
            ? `${target.name} · 节点 ${exec.currentNode}（已完成 ${exec.steps.length} 步）`
            : `${target.name} · 流程运行中`;
        } else if (st === 'interrupted') {
          conv.streaming = false;
          aiMsg.activeTool = '';
          aiMsg.thinking = '';
          const waitNode = exec.interruptNode || exec.currentNode || '审批门';
          const waitText = `流程「${target.name}」已到达人工审批节点 **${waitNode}**，请点击右上「在对话页完整打开」或前往流程运行页确认后继续。`;
          aiMsg.content = waitText;
          aiMsg.html = renderChatMarkdown(waitText);
          aiMsg.status = 'done';
          window.dispatchEvent(new CustomEvent(CC_REFRESH_EVENT));
          return;
        } else if (st === 'completed' || st === 'done' || st === 'succeeded') {
          conv.streaming = false;
          aiMsg.activeTool = '';
          aiMsg.thinking = '';
          const outText = extractFlowFinalOutput(exec.currentState ?? {}, exec.steps.length, target.name);
          aiMsg.content = outText;
          aiMsg.html = renderChatMarkdown(outText);
          aiMsg.status = 'done';
          window.dispatchEvent(new CustomEvent(CC_REFRESH_EVENT));
          return;
        } else if (st === 'failed' || st === 'cancelled' || st === 'canceled') {
          conv.streaming = false;
          aiMsg.activeTool = '';
          aiMsg.thinking = '';
          aiMsg.status = 'error';
          aiMsg.errorMessage = exec.errorMessage || opts.fallbackErrorText();
          window.dispatchEvent(new CustomEvent(CC_REFRESH_EVENT));
          return;
        }
      } catch {
        /* transient poll error; retry on next tick */
      }
      if (epoch === streamEpoch && conv.streaming) {
        codingPollTimer = setTimeout(() => void tick(), 1500);
      }
    };

    codingPollTimer = setTimeout(() => void tick(), 700);
  }

  async function sendFlowChat(
    conv: TargetConversation,
    target: Recipient,
    key: string,
    effectiveText: string,
    files: readonly File[],
    aiMsg: DockChatMessage,
    nowIso: string,
  ): Promise<boolean> {
    if (!conv.sessionId) {
      const spirit =
        opts.recipients.value.find((r) => r.kind === 'agent' && r.key === SPIRIT_AGENT_KEY) ??
        opts.recipients.value.find((r) => r.kind === 'agent');
      if (spirit?.id) {
        const title = commandTitle(effectiveText || files[0]?.name || target.name);
        const created = await createSession({
          owner_type: 'agent',
          agent_id: spirit.id,
          title,
          metadata_json: JSON.stringify({ cc_role: 'task_record' }),
        }).catch(() => null);
        if (created?.id) {
          conv.sessionId = created.id;
          conv.sessionTitle = created.title || title;
          conv.hydratedOnce = true;
          writeStoredSession(key, created.id);
          conv.recentSessions.unshift({ id: created.id, title: conv.sessionTitle, updatedAt: nowIso });
        }
      }
    }
    if (!conv.sessionId) {
      conv.streaming = false;
      aiMsg.status = 'error';
      aiMsg.errorMessage = opts.noAgentText();
      return false;
    }

    for (const file of files) {
      if (file.size > ARTIFACT_MAX_BYTES) continue;
      await uploadArtifact({
        session_id: conv.sessionId,
        name: file.name,
        mime_type: file.type || 'application/octet-stream',
        data_base64: await readFileAsBase64(file),
      });
    }

    const prompt = files.length
      ? `${effectiveText}\n\n附件：${files.map((f) => f.name).join('、')}`
      : effectiveText;
    const inputKeys = target.flowInputKeys?.length ? target.flowInputKeys : ['user_input', 'input'];
    const initialState: Record<string, unknown> = Object.fromEntries(inputKeys.map((k) => [k, prompt]));
    for (const reqField of target.flowRequiredFields ?? []) {
      initialState[reqField] = commandTitle(effectiveText);
    }

    aiMsg.thinking = `${target.name} · 启动工作流…`;
    const run = await executeGraph(target.id, conv.sessionId, initialState);
    if (!run.executionId) {
      conv.streaming = false;
      aiMsg.status = 'error';
      aiMsg.errorMessage = run.status || opts.fallbackErrorText();
      return false;
    }
    conv.activeFlowExecutionId = run.executionId;
    await patchSessionMetadata(conv.sessionId, {
      append: {
        cc_links: [{ kind: 'flow', id: run.executionId, hand: prompt, graphId: target.id, name: target.name }],
      },
    }).catch(() => undefined);
    window.dispatchEvent(new CustomEvent(CC_REFRESH_EVENT));
    startFlowExecutionMonitor(conv, target, run.executionId, aiMsg);
    return true;
  }

  async function sendChat(rawText: string, files: readonly File[]): Promise<boolean> {
    const trimmed = rawText.trim();
    if (!trimmed && !files.length) return false;
    if (sendInFlight) return false;
    sendInFlight = true;

    try {
      podOpen.value = true;
      await opts.ensureRecipients();

      const mention = matchMentionPrefix(trimmed, opts.recipients.value);
      if (mention) await selectTarget(mention.target);

      const target = mention?.target ?? currentTarget.value;
      const effectiveText = mention ? mention.rest : trimmed;
      const key = target ? recipientRef(target) : '__default__';
      const conv = getOrCreateConv(key);

      if (conv.streaming) return false;

      const nowIso = new Date().toISOString();
      const userMsg: DockChatMessage = {
        id: `u-${randomUUID()}`,
        role: 'user',
        content: effectiveText,
        html: '',
        files: files.map((f) => f.name),
        thinking: '',
        activeTool: '',
        status: 'done',
        errorMessage: '',
        createdAt: nowIso,
      };
      const aiMsg: DockChatMessage = {
        id: `a-${randomUUID()}`,
        role: 'assistant',
        content: '',
        html: '',
        files: [],
        thinking: '',
        activeTool: '',
        status: 'streaming',
        errorMessage: '',
        createdAt: nowIso,
      };

      conv.lastUserText = effectiveText;
      conv.messages.push(userMsg, aiMsg);

      if (!target) {
        aiMsg.status = 'error';
        aiMsg.errorMessage = opts.noAgentText();
        return false;
      }

      conv.streaming = true;
      stepBuffers.clear();

      try {
        if (target.kind === 'tool') {
          return await sendToolChat(conv, target, key, effectiveText, files, aiMsg, nowIso);
        }
        if (target.kind === 'flow') {
          return await sendFlowChat(conv, target, key, effectiveText, files, aiMsg, nowIso);
        }

        if (!conv.sessionId) {
          const title = commandTitle(effectiveText || files[0]?.name || target.name);
          const created = await createSession({
            owner_type: target.kind === 'team' ? 'team' : 'agent',
            agent_id: target.kind === 'agent' ? target.id : undefined,
            team_id: target.kind === 'team' ? target.id : undefined,
            title,
          });
          conv.sessionId = created.id;
          conv.sessionTitle = created.title || title;
          conv.hydratedOnce = true;
          writeStoredSession(key, created.id);
          conv.recentSessions.unshift({
            id: created.id,
            title: conv.sessionTitle,
            updatedAt: nowIso,
          });
        }

        attachStream(conv, target, conv.sessionId);

        const artifactIds: string[] = [];
        for (const file of files) {
          if (file.size > ARTIFACT_MAX_BYTES) continue;
          const meta = await uploadArtifact({
            session_id: conv.sessionId,
            name: file.name,
            mime_type: file.type || 'application/octet-stream',
            data_base64: await readFileAsBase64(file),
          });
          artifactIds.push(meta.id);
        }

        const ack = await sendMessage({
          session_id: conv.sessionId,
          agent_key: target.kind === 'agent' ? target.key : undefined,
          team_id: target.kind === 'team' ? target.id : undefined,
          content: effectiveText || files.map((f) => f.name).join(', '),
          request_id: `pending-user-${randomUUID()}`,
          options: artifactIds.length ? { attachments: artifactIds.map((id) => ({ id })) } : undefined,
        });

        if (ack.status !== 'accepted' && ack.status !== 'queued') {
          conv.streaming = false;
          aiMsg.status = 'error';
          aiMsg.errorMessage = opts.fallbackErrorText();
          return false;
        }
        return true;
      } catch (err) {
        conv.streaming = false;
        aiMsg.status = 'error';
        aiMsg.errorMessage = extractErrorMessage(err, opts.fallbackErrorText());
        return false;
      }
    } finally {
      sendInFlight = false;
    }
  }

  async function stopChat() {
    const conv = activeConv.value;
    const sid = conv.sessionId;
    const codingTaskId = conv.activeCodingTaskId;
    const flowExecId = conv.activeFlowExecutionId;
    const curKind = currentTarget.value?.kind;
    clearCodingPollTimer();
    streamEpoch += 1;
    conv.streaming = false;
    const msg = currentAssistantMessage(conv);
    if (msg && msg.status === 'streaming') {
      msg.thinking = '';
      msg.activeTool = '';
      msg.status = 'done';
    }
    if (curKind === 'tool' && codingTaskId) {
      try {
        await cancelCodingTask(codingTaskId);
      } catch {
        /* ignore cancel error when coding task already finished */
      }
      return;
    }
    if (curKind === 'flow' && flowExecId) {
      try {
        await cancelGraphExecution(flowExecId);
      } catch {
        /* ignore cancel error when flow already finished */
      }
      return;
    }
    if (sid) {
      try {
        await stopGeneration(sid);
      } catch {
        /* ignore stop errors when turn already finished */
      }
    }
  }

  async function retryLast() {
    const conv = activeConv.value;
    if (conv.streaming) return;
    const lastAi = currentAssistantMessage(conv);
    if (!conv.sessionId || currentTarget.value?.kind === 'tool' || currentTarget.value?.kind === 'flow') {
      const seed = conv.lastUserText;
      if (!seed) return;
      conv.messages.splice(Math.max(0, conv.messages.length - 2), 2);
      await sendChat(seed, []);
      return;
    }
    if (lastAi) {
      lastAi.status = 'streaming';
      lastAi.errorMessage = '';
      lastAi.content = '';
      lastAi.html = '';
    }
    conv.streaming = true;
    stepBuffers.clear();
    const target = currentTarget.value;
    if (target) attachStream(conv, target, conv.sessionId);
    try {
      const ok = await retrySession(conv.sessionId);
      if (!ok && lastAi) {
        conv.streaming = false;
        lastAi.status = 'error';
        lastAi.errorMessage = opts.fallbackErrorText();
      }
    } catch (err) {
      conv.streaming = false;
      if (lastAi) {
        lastAi.status = 'error';
        lastAi.errorMessage = extractErrorMessage(err, opts.fallbackErrorText());
      }
    }
  }

  function buildTaskSeed(labels: { userPrefix: string; aiPrefix: string }, specificReply?: string): string {
    const conv = activeConv.value;
    const firstUser = conv.messages.find((m) => m.role === 'user')?.content.trim() ?? '';
    const latestReply =
      specificReply?.trim() ??
      [...conv.messages]
        .reverse()
        .find((m) => m.role === 'assistant' && m.content.trim())
        ?.content.trim() ??
      '';
    if (firstUser && latestReply) {
      return `${labels.userPrefix}${firstUser}\n\n${labels.aiPrefix}\n${latestReply}`;
    }
    return latestReply || firstUser;
  }

  onBeforeUnmount(() => {
    disconnectStream();
  });

  return {
    podOpen,
    currentTarget,
    messages,
    recentSessions,
    sessionTitle,
    streaming,
    hydrating,
    sessionId,
    fullChatLink,
    ensureHydrated,
    selectTarget,
    setToolProject,
    switchSession,
    startNewChat,
    removeSession,
    sendChat,
    stopChat,
    retryLast,
    buildTaskSeed,
  };
}
