/**
 * Chat message store — revision / incremental hydrate / pending-message merge.
 * Chat timeline rendering is v2-only (`activityV2Store` + SessionPanelV2);
 * this store is NOT the timeline source of truth.
 */
import { ref } from 'vue';
import { defineStore } from 'pinia';
import {
  listSessionChatMessages as listMessages,
  listSessionChatMessagesAfterRevision,
} from '../../features/session/api';
import type { Message } from '../../features/chat/types';
import { mergeIncrementalSessionMessages, mergeSessionMessages } from '../../features/chat/mergeSessionMessages';
import { clearToolEventCache } from '../../features/chat/activityToolCall';
import { onSessionMutation } from '../sessionMutationBus';

export const useChatMessageStore = defineStore('chatMessage', () => {
  const messagesBySession = ref<Record<string, Message[]>>({});
  const sessionRevisionBySession = ref<Record<string, number>>({});
  // C3（2026-12-08）：同一会话的全量消息请求在途时复用同一个 promise。
  // 打开对话时 selectAgent 的 hydrate 与选中会话 watcher 的 bindSessionView 会并发
  // 各取一次；各调用方仍按自己的 replace / merge 选项合并（幂等）。
  const inFlightFull = new Map<string, ReturnType<typeof listMessages>>();

  function fetchFullMessages(sid: string): ReturnType<typeof listMessages> {
    const pending = inFlightFull.get(sid);
    if (pending) return pending;
    const request = listMessages(sid).finally(() => {
      if (inFlightFull.get(sid) === request) inFlightFull.delete(sid);
    });
    inFlightFull.set(sid, request);
    return request;
  }

  onSessionMutation((mutation) => {
    if (mutation.type === 'agent_removed') {
      clearAllMessages();
    }
  });

  function getMessages(sessionId: string): Message[] {
    return messagesBySession.value[sessionId] ?? [];
  }

  function setMessages(sessionId: string, rows: Message[]) {
    messagesBySession.value[sessionId] = rows;
  }

  function clearSessionMessages(sessionId: string) {
    if (sessionId) messagesBySession.value[sessionId] = [];
    // P2-F1: toolEventCache is keyed by message.id (not per-session), so a
    // clear on one session requires a full cache reset to avoid stale entries.
    clearToolEventCache();
  }

  function clearAllMessages() {
    for (const key of Object.keys(messagesBySession.value)) {
      delete messagesBySession.value[key];
    }
    clearToolEventCache();
  }

  async function loadMessages(opts: {
    sessionId: string;
    replace?: boolean;
    afterRevision?: number;
    dropStaleInFlight?: boolean;
  }) {
    const sid = opts.sessionId;
    if (!sid) return;

    // P2-F1: Clear toolEventCache before reloading from server. Server may
    // update options_json for an existing message id (e.g., tool status
    // running → success), which would make cached parse results stale.
    clearToolEventCache();

    const local = getMessages(sid);
    const mergeOpts = {
      dropStaleInFlight: opts.dropStaleInFlight ?? false,
    };

    if (opts.afterRevision != null && opts.afterRevision > 0) {
      const { items, currentRevision } = await listSessionChatMessagesAfterRevision(sid, opts.afterRevision);
      sessionRevisionBySession.value[sid] = currentRevision;
      if (items.length > 0) {
        setMessages(sid, mergeIncrementalSessionMessages(items, local, mergeOpts));
      } else if (currentRevision > opts.afterRevision || opts?.dropStaleInFlight) {
        const { items: server, currentRevision: fullRev } = await fetchFullMessages(sid);
        sessionRevisionBySession.value[sid] = fullRev;
        setMessages(sid, mergeSessionMessages(server, local, mergeOpts));
      }
      return;
    }

    const { items: server, currentRevision } = await fetchFullMessages(sid);
    sessionRevisionBySession.value[sid] = currentRevision;
    if (opts.replace || local.length === 0) {
      const merged = mergeSessionMessages(server, [], mergeOpts);
      setMessages(sid, merged);
      return;
    }
    setMessages(sid, mergeSessionMessages(server, local, mergeOpts));
  }

  function deleteSessionMessages(sessionId: string) {
    delete messagesBySession.value[sessionId];
    delete sessionRevisionBySession.value[sessionId];
    clearToolEventCache();
  }

  return {
    messagesBySession,
    sessionRevisionBySession,
    getMessages,
    setMessages,
    clearSessionMessages,
    clearAllMessages,
    loadMessages,
    deleteSessionMessages,
  };
});
