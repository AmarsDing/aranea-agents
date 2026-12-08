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
  createSession,
  deleteSession,
  listSessionChatMessages,
  listSessions,
  listTeamSessions,
  type Session,
} from '../session/api';
import { commandTitle, recipientRef, sessionLink, type Recipient } from '../today/command';
import { parseKratosApiError } from '../../utils/kratosError';
import { randomUUID } from '../../utils/uuid';
import type { WsSessionStream } from '../../realtime/createWsSessionStream';
import { retrySession, sendMessage, stopGeneration } from './api';
import { renderChatMarkdown, stripStreamingFactMarks } from './chatMessageMarkdown';
import { createChatStream, createTeamStream } from './useEnvelopeStream';
import type { StepCreatedPayload, StepKind, StepStreamingPayload, StepUpdatedPayload, V2WsEnvelope } from './v2Types';

const TARGET_STORE_KEY = 'aranea.dock.chatTarget';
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
  const podOpen = ref(readPodOpen());
  const conversations = reactive(new Map<string, TargetConversation>());

  watch(podOpen, (v) => writePodOpen(v));

  let activeStream: WsSessionStream | null = null;
  let activeStreamSessionId = '';
  let streamEpoch = 0;
  let sendInFlight = false;
  const stepBuffers = new Map<string, StepBuffer>();

  const defaultTarget = computed<Recipient | null>(() => {
    const list = opts.recipients.value;
    if (!list.length) return null;
    return list.find((r) => r.kind === 'agent' && r.key === '__spirit__') ?? list[0] ?? null;
  });

  const currentTarget = computed<Recipient | null>(() => {
    const list = opts.recipients.value;
    if (selectedRef.value) {
      const matched = list.find((r) => recipientRef(r) === selectedRef.value);
      if (matched) return matched;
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
      const owner = target.kind === 'team' ? 'team' : 'agent';
      return `/chat?${owner}=${encodeURIComponent(target.id)}`;
    }
    return '/chat';
  });

  function disconnectStream() {
    streamEpoch += 1;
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
    if (selectedRef.value !== nextRef) {
      selectedRef.value = nextRef;
      writeStoredTarget(nextRef);
      disconnectStream();
    }
    await ensureHydrated();
    const conv = getOrCreateConv(nextRef);
    if (conv.sessionId && conv.streaming) {
      attachStream(conv, target, conv.sessionId);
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
        if (!conv.sessionId) {
          const title = commandTitle(effectiveText || files[0]?.name || target.name);
          const created = await createSession({
            owner_type: target.kind,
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
    conv.streaming = false;
    const msg = currentAssistantMessage(conv);
    if (msg && msg.status === 'streaming') {
      msg.thinking = '';
      msg.activeTool = '';
      msg.status = 'done';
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
    if (!conv.sessionId) {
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
    switchSession,
    startNewChat,
    removeSession,
    sendChat,
    stopChat,
    retryLast,
    buildTaskSeed,
  };
}
