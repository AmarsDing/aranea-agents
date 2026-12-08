import { computed, reactive, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import { useQuasar } from 'quasar';
import { dismissServerRestartingNotice, showServerRestartingNotice } from '../../heartbeat/serverRestartNotice';
import { useChatRuntimeStore } from '../../../stores/chat/runtimeStore';
import { createChatStream, createTeamStream } from '../useEnvelopeStream';
import type { WsSessionStream } from '../../../realtime/createWsSessionStream';
import type { WsUpstream } from '../../../realtime/ws-transport';
import type { V2WsEnvelope } from '../v2Types';
import { getChannelWsCursor, noteChannelWsEnvelope } from '../channelWsCursor';
import { ChatReconnectController } from '../chatReconnect';
import type { ReplayCompletePayload } from '../../../realtime/ws-transport';

export type StreamManagerDeps = {
  runtimeStore: ReturnType<typeof useChatRuntimeStore>;
  /** v2 chat events: dispatched when a v2_event WS envelope arrives. */
  onV2Event?: (envelope: V2WsEnvelope) => void;
  refreshRunStatus: (sessionId?: string) => Promise<void>;
  /**
   * B-06: authoritative v2 snapshot hydration after WS reconnect.
   * Server no longer replays events; clients must re-fetch REST history.
   */
  onReconnectHydrate?: (sessionId: string) => Promise<void>;
  visibleSessionId?: () => string | undefined;
  /** businessQueue drop of user_message — clear matching optimistic pending card. */
  onUpstreamUserMessageDropped?: (sessionId: string, requestId: string) => void;
};

export function useChatStreamManager(deps: StreamManagerDeps) {
  const { t } = useI18n();
  const $q = useQuasar();

  let chatStream: WsSessionStream | null = null;
  let chatStreamSessionId: string | null = null;
  let teamStream: WsSessionStream | null = null;
  let teamStreamSessionId: string | null = null;
  let chatEpoch = 0;
  let teamEpoch = 0;
  let chatReconnect: ChatReconnectController | null = null;
  let teamReconnect: ChatReconnectController | null = null;
  let chatGeneration = 0;
  let teamGeneration = 0;
  const activeSessionId = ref('');

  /** True while reconnect snapshot hydrate is in flight (B-06). */
  const recovery = reactive(new Map<string, 'syncing' | 'error'>());
  const recoveryEpochs = new Map<string, number>();
  const recoveryRequests = new Map<string, { epoch: number; promise: Promise<void> }>();
  const visibleSessionId = () => (deps.visibleSessionId ? (deps.visibleSessionId() ?? '') : activeSessionId.value);
  const wsReplaying = computed(() => recovery.get(visibleSessionId()) === 'syncing');
  const reconnectError = computed(() => recovery.get(visibleSessionId()) === 'error');
  /** Per-session: true after a disconnect so next onConnected triggers hydrate. */
  const needsHydrateAfterReconnect = new Map<string, boolean>();

  function invalidateRecovery(sessionId: string) {
    recoveryEpochs.set(sessionId, (recoveryEpochs.get(sessionId) ?? 0) + 1);
    recovery.delete(sessionId);
  }
  async function hydrateAfterReconnect(sessionId: string): Promise<void> {
    const epoch = recoveryEpochs.get(sessionId) ?? 0;
    const pending = recoveryRequests.get(sessionId);
    if (pending?.epoch === epoch) return pending.promise;
    recovery.set(sessionId, 'syncing');
    const promise = (async () => {
      try {
        await Promise.all([deps.refreshRunStatus(sessionId), deps.onReconnectHydrate?.(sessionId)]);
        if (epoch !== (recoveryEpochs.get(sessionId) ?? 0)) return;
        needsHydrateAfterReconnect.set(sessionId, false);
        recovery.delete(sessionId);
      } catch (e) {
        if (epoch !== (recoveryEpochs.get(sessionId) ?? 0)) return;
        needsHydrateAfterReconnect.set(sessionId, true);
        recovery.set(sessionId, 'error');
        console.warn('[chat] reconnect v2 hydrate failed', e);
      }
    })();
    recoveryRequests.set(sessionId, { epoch, promise });
    try {
      await promise;
    } finally {
      if (recoveryRequests.get(sessionId)?.promise === promise) recoveryRequests.delete(sessionId);
    }
  }

  function reconcileChat(sessionId: string, generation: number, controller = chatReconnect) {
    if (!controller) return;
    void hydrateAfterReconnect(sessionId).then(() => {
      if (recovery.get(sessionId) !== 'error' && chatReconnect === controller) controller.reconciled(generation);
    });
  }

  function completeChatReplay(sessionId: string, payload: ReplayCompletePayload, generation: number) {
    const controller = chatReconnect;
    if (!controller) return;
    // After a real disconnect or upstream drop, outbox replay only guarantees
    // critical terminal/status frames; force snapshot reconciliation so missed
    // non-critical events (task.created, turn.started, confirm/clarify cards)
    // are always hydrated via REST while live frames buffer.
    // needsHydrateAfterReconnect is cleared only in hydrateAfterReconnect on success.
    const effectivePayload = needsHydrateAfterReconnect.get(sessionId)
      ? { ...payload, snapshot_required: true }
      : payload;
    controller.complete(effectivePayload, generation);
  }

  function completeTeamReplay(
    sessionId: string,
    payload: ReplayCompletePayload,
    generation: number,
    controller: ChatReconnectController,
  ) {
    const effectivePayload = needsHydrateAfterReconnect.get(sessionId)
      ? { ...payload, snapshot_required: true }
      : payload;
    controller.complete(effectivePayload, generation);
  }

  /**
   * F1（2026-08-21 全链路审查）：业务消息因发送队列满被 transport 丢弃时
   * 的通知接线。此前全链路无人传 onDrop，user_message 会静默丢失——用户
   * 看到消息已发出但后端从未收到。现在至少明示用户重发，并在下次连接后
   * 触发 REST 水合以对齐时间线。
   */
  function handleUpstreamDrop(sessionId: string) {
    return (upstream: WsUpstream) => {
      if (upstream.type === 'user_message') {
        $q.notify({
          type: 'warning',
          message: t('chat.wsQueueFullDropped', '连接拥塞，消息未能送达，请重新发送'),
        });
        // Clear the optimistic pending card for this exact request so the user
        // can resend without a stuck "pending" ghost task.
        const requestId = String(upstream.request_id ?? '').trim();
        if (requestId && deps.onUpstreamUserMessageDropped) {
          deps.onUpstreamUserMessageDropped(sessionId, requestId);
        }
      }
      needsHydrateAfterReconnect.set(sessionId, true);
    };
  }

  /**
   * C10（2026-12-08）：后端优雅重启（WS server_shutdown）不等于登录失效。
   * 只给非阻断提示，草稿与登录态都保留；transport 会按退避自动重连，
   * 重连后由 onConnected 走既有的 REST 对齐。真正的鉴权失败由 axios 401
   * 拦截器 / 心跳会话校验负责跳登录页。
   */
  function handleServerShutdown(sessionId: string) {
    needsHydrateAfterReconnect.set(sessionId, true);
    showServerRestartingNotice();
  }

  function ensureChatStream(sessionId: string) {
    activeSessionId.value = sessionId;
    if (chatStream && chatStreamSessionId === sessionId) {
      // Only sync wsConnected→true when the stream reports connected;
      // never downgrade to false here — onDisconnected is the authoritative
      // source for disconnection and avoids stale ref reads after onError.
      if (chatStream.connected.value) {
        deps.runtimeStore.setWsConnected(sessionId, true);
      }
      if (!chatStream.connected.value) {
        chatStream.connect();
      }
      return chatStream;
    }
    // B-02: Disconnect previous stream before creating a new one.
    chatEpoch++;
    if (chatStreamSessionId) {
      invalidateRecovery(chatStreamSessionId);
      chatReconnect?.invalidate();
    }
    chatStream?.disconnect();
    deps.runtimeStore.setWsConnected(sessionId, false);
    needsHydrateAfterReconnect.delete(sessionId);

    chatStreamSessionId = sessionId;
    const epoch = chatEpoch;
    const current = () => epoch === chatEpoch && chatStreamSessionId === sessionId;
    const controller = (chatReconnect = new ChatReconnectController(
      sessionId,
      (envelope) => deps.onV2Event?.(envelope),
      (envelope) => {
        if (envelope.event_id) noteChannelWsEnvelope(sessionId, envelope.event_id);
      },
      (state) => {
        if (!current() || chatReconnect !== controller) return;
        if (state === 'ready') recovery.delete(sessionId);
        else {
          recovery.set(sessionId, 'syncing');
          if (state === 'reconciling') reconcileChat(sessionId, controller.generation, controller);
        }
      },
    ));
    chatGeneration = controller.start(getChannelWsCursor(sessionId));
    chatStream = createChatStream(sessionId, {
      lastEventId: getChannelWsCursor(sessionId),
      // E2E-C2: transport 自动重连时实时回传最新游标（live 推进只进 cursor 表）。
      getLastEventId: () => getChannelWsCursor(sessionId),
      onConnected: () => {
        if (!current()) return;
        dismissServerRestartingNotice();
        deps.runtimeStore.setWsConnected(sessionId, true);
        // B-06: after a disconnect, re-hydrate authoritative v2 snapshot.
        // Server also replays missed critical outbox frames via last_event_id;
        // REST hydrate remains the safety net for non-critical state.
        if (chatReconnect?.state === 'replaying') {
          completeChatReplay(
            sessionId,
            {
              session_id: sessionId,
              newest_seq: 0,
              truncated: false,
              cursor_found: true,
              snapshot_required: true,
            },
            chatGeneration,
          );
        } else if (needsHydrateAfterReconnect.get(sessionId) && chatReconnect?.state === 'ready') {
          const fallbackGeneration = chatReconnect.start(getChannelWsCursor(sessionId));
          chatGeneration = fallbackGeneration;
          completeChatReplay(
            sessionId,
            { session_id: sessionId, newest_seq: 0, truncated: false, cursor_found: true, snapshot_required: true },
            fallbackGeneration,
          );
        } else if (!needsHydrateAfterReconnect.get(sessionId) && chatReconnect?.state === 'ready') {
          void deps.refreshRunStatus(sessionId).catch(() => {
            if (current()) recovery.set(sessionId, 'error');
          });
        }
      },
      onDisconnected: () => {
        if (!current()) return;
        invalidateRecovery(sessionId);
        deps.runtimeStore.setWsConnected(sessionId, false);
        needsHydrateAfterReconnect.set(sessionId, true);
        const controller = chatReconnect;
        if (controller && current()) {
          controller.invalidate();
          chatGeneration = controller.start(getChannelWsCursor(sessionId));
          recovery.set(sessionId, 'syncing');
        }
      },
      onServerShutdown: () => {
        if (current()) handleServerShutdown(sessionId);
      },
      onV2Event: (envelope) => {
        if (current()) chatReconnect?.receive(envelope);
      },
      onReplayComplete: (payload) => {
        if (current()) completeChatReplay(sessionId, payload, chatGeneration);
      },
      onDrop: handleUpstreamDrop(sessionId),
    });

    chatStream.connect();
    chatStreamSessionId = sessionId;
    return chatStream;
  }

  function ensureTeamStream(sessionId: string) {
    activeSessionId.value = sessionId;
    if (teamStream && teamStreamSessionId === sessionId) {
      // Only sync wsConnected→true; never downgrade — onDisconnected is authoritative.
      if (teamStream.connected.value) {
        deps.runtimeStore.setWsConnected(sessionId, true);
      }
      // B-01: Reconnect if the transport exists but is disconnected.
      if (!teamStream.connected.value) {
        teamStream.connect();
      }
      return teamStream;
    }
    // B-02: Disconnect previous stream before creating a new one.
    teamEpoch++;
    if (teamStreamSessionId) {
      invalidateRecovery(teamStreamSessionId);
      teamReconnect?.invalidate();
    }
    teamStream?.disconnect();
    deps.runtimeStore.setWsConnected(sessionId, false);
    needsHydrateAfterReconnect.delete(sessionId);

    teamStreamSessionId = sessionId;
    const epoch = teamEpoch;
    const current = () => epoch === teamEpoch && teamStreamSessionId === sessionId;
    const controller = (teamReconnect = new ChatReconnectController(
      sessionId,
      (envelope) => deps.onV2Event?.(envelope),
      (envelope) => {
        if (envelope.event_id) noteChannelWsEnvelope(sessionId, envelope.event_id);
      },
      (state) => {
        if (!current() || teamReconnect !== controller) return;
        if (state === 'ready') recovery.delete(sessionId);
        else {
          recovery.set(sessionId, 'syncing');
          if (state === 'reconciling') {
            const requestGeneration = controller.generation;
            void hydrateAfterReconnect(sessionId).then(() => {
              if (recovery.get(sessionId) !== 'error' && teamReconnect === controller)
                controller.reconciled(requestGeneration);
            });
          }
        }
      },
    ));
    teamGeneration = controller.start(getChannelWsCursor(sessionId));
    teamStream = createTeamStream(sessionId, {
      lastEventId: getChannelWsCursor(sessionId),
      // E2E-C2: transport 自动重连时实时回传最新游标（live 推进只进 cursor 表）。
      getLastEventId: () => getChannelWsCursor(sessionId),
      onServerShutdown: () => {
        if (current()) handleServerShutdown(sessionId);
      },
      onConnected: () => {
        if (!current()) return;
        dismissServerRestartingNotice();
        deps.runtimeStore.setWsConnected(sessionId, true);
        const controller = teamReconnect;
        if (controller?.state === 'replaying') {
          completeTeamReplay(
            sessionId,
            {
              session_id: sessionId,
              newest_seq: 0,
              truncated: false,
              cursor_found: true,
              snapshot_required: true,
            },
            teamGeneration,
            controller,
          );
        } else if (needsHydrateAfterReconnect.get(sessionId) && controller?.state === 'ready') {
          const fallbackGeneration = controller.start(getChannelWsCursor(sessionId));
          teamGeneration = fallbackGeneration;
          completeTeamReplay(
            sessionId,
            { session_id: sessionId, newest_seq: 0, truncated: false, cursor_found: true, snapshot_required: true },
            fallbackGeneration,
            controller,
          );
        } else if (!needsHydrateAfterReconnect.get(sessionId) && controller?.state === 'ready') {
          void deps.refreshRunStatus(sessionId).catch(() => {
            if (current()) recovery.set(sessionId, 'error');
          });
        }
      },
      onDisconnected: () => {
        if (!current()) return;
        invalidateRecovery(sessionId);
        deps.runtimeStore.setWsConnected(sessionId, false);
        needsHydrateAfterReconnect.set(sessionId, true);
        const controller = teamReconnect;
        if (controller) {
          controller.invalidate();
          teamGeneration = controller.start(getChannelWsCursor(sessionId));
          recovery.set(sessionId, 'syncing');
        }
      },
      onV2Event: (envelope) => {
        if (current()) teamReconnect?.receive(envelope);
      },
      onReplayComplete: (payload) => {
        const controller = teamReconnect;
        if (current() && controller) completeTeamReplay(sessionId, payload, teamGeneration, controller);
      },
      onDrop: handleUpstreamDrop(sessionId),
    });

    teamStream.connect();
    teamStreamSessionId = sessionId;
    return teamStream;
  }

  function sendChatViaWs(stream: WsSessionStream, upstream: WsUpstream): void {
    stream.connect();
    const transport = stream.transport.value;
    if (!transport) {
      throw new Error('WebSocket transport unavailable');
    }
    // Delegate to transport.send — it already handles non-OPEN state correctly
    // by enqueuing to businessQueue (never dropped) and flushing on ws.onopen.
    // This guarantees the backend WS subscription (setupEventSubscription runs
    // after handshake) is ready before the user_message is delivered, so the
    // subsequent v2_event frames flow back through the same WS.
    // Do NOT throw on !transport.connected — that would force HTTP fallback
    // and create a subscription race (HTTP delivers immediately but the WS
    // subscription isn't set up yet, so emitted events are missed → UI blank
    // until page refresh).
    transport.send(upstream);
  }

  function disconnectChatStream() {
    chatEpoch++;
    chatReconnect?.invalidate();
    if (chatStreamSessionId) {
      invalidateRecovery(chatStreamSessionId);
      deps.runtimeStore.setWsConnected(chatStreamSessionId, false);
    }
    chatStream?.disconnect();
    chatStream = null;
    chatStreamSessionId = null;
  }

  function disconnectTeamStream() {
    teamEpoch++;
    teamReconnect?.invalidate();
    if (teamStreamSessionId) {
      invalidateRecovery(teamStreamSessionId);
      deps.runtimeStore.setWsConnected(teamStreamSessionId, false);
    }
    teamStream?.disconnect();
    teamStream = null;
    teamStreamSessionId = null;
  }

  function disconnectAll() {
    disconnectChatStream();
    disconnectTeamStream();
  }

  function cancelActiveStream() {
    chatStream?.cancel();
    teamStream?.cancel();
  }

  return {
    wsReplaying,
    reconnectError,
    retryReconnect: async () => {
      const sid = visibleSessionId();
      const stream = sid === chatStreamSessionId ? chatStream : sid === teamStreamSessionId ? teamStream : null;
      if (!stream) return;
      needsHydrateAfterReconnect.set(sid, true);
      if (stream.connected.value) {
        const currentEpoch = recoveryEpochs.get(sid) ?? 0;
        const inFlight = recoveryRequests.get(sid);
        if (inFlight?.epoch === currentEpoch) {
          await inFlight.promise;
          return;
        }
        const snapshot: ReplayCompletePayload = {
          session_id: sid,
          newest_seq: 0,
          truncated: false,
          cursor_found: true,
          snapshot_required: true,
        };
        if (sid === chatStreamSessionId && chatReconnect) {
          if (chatReconnect.state === 'reconciling') {
            // Preserve buffered live frames, pendingSnapshotNotices, and
            // pendingSnapshotCursor instead of resetting the controller via start().
            reconcileChat(sid, chatGeneration, chatReconnect);
          } else {
            chatGeneration = chatReconnect.start(getChannelWsCursor(sid));
            completeChatReplay(sid, snapshot, chatGeneration);
          }
        } else if (sid === teamStreamSessionId && teamReconnect) {
          if (teamReconnect.state === 'reconciling') {
            const controller = teamReconnect;
            const requestGeneration = teamGeneration;
            void hydrateAfterReconnect(sid).then(() => {
              if (recovery.get(sid) !== 'error' && teamReconnect === controller) {
                controller.reconciled(requestGeneration);
              }
            });
          } else {
            teamGeneration = teamReconnect.start(getChannelWsCursor(sid));
            completeTeamReplay(sid, snapshot, teamGeneration, teamReconnect);
          }
        } else {
          await hydrateAfterReconnect(sid);
        }
      } else stream.connect();
    },
    ensureChatStream,
    ensureTeamStream,
    sendChatViaWs,
    disconnectChatStream,
    disconnectTeamStream,
    disconnectAll,
    cancelActiveStream,
  };
}
