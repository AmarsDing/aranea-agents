import { getCurrentScope, onScopeDispose, ref, type Ref } from 'vue';
import { useChatRuntimeStore } from '../../../stores/chat/runtimeStore';
import type { RunStatus, RunStatusValue } from '../types';
import type { ActivityEvent } from '../../../realtime/activityEvent';
import type { RunStatusEventPayload } from '../v2Types';
import {
  runStatusFromActivityEvent,
  messageQueuedFromActivityEvent,
  runStatusFromV2Payload,
  messageQueuedFromV2Payload,
  type RunStatusFromWs,
} from '../activityRunStatus';

const HYDRATE_DELAY_MS = 400;

// D9-19：终态集合与 run_status 接受谓词。freshness 追踪器（lastRunId /
// lastStatus / lastServerMs）由 useChatRunStatus 闭包持有，统一裁决 WS 帧与
// REST 对账响应：
//   R1 终态粘性 —— runId 相同且已接受 terminal 时拒绝非终态回落（idle 除外）；
//     接受 idle 后进入复位语义：同一 run 的任何迟到回放帧（含 terminal）不再复活旧状态。
//     E2E-B3 例外：paused 生命周期挂起帧可穿透粘性——PauseSession 的取消链按
//     cancelled→paused 顺序同 runId 连发两帧，拒绝 paused 会让前端恒停 cancelled。
//   R2 runId 绑定 —— 跨 runId 仅在上个 run 已 terminal/idle/未知时接受；
//     E2E-B3：paused（生命周期挂起）亦视为「上个 run 已结算」，否则暂停后新
//     消息的首帧被保守丢弃、前端滞留 paused。
//     non-terminal + 异 runId 保守丢弃，由 orphan 对账 / 下次切会话 hydrate 兜回。
//   R3 REST 单调 —— 同 runId 且双方带服务端时间时拒绝更旧快照。
//   runId 为空的 legacy 帧按当前 runId 处理且不回写 lastRunId。
const TERMINAL_RUN_STATUSES = new Set<string>(['completed', 'failed', 'cancelled']);
// E2E-B3：paused 生命周期挂起帧可穿透 R1 终态粘性（PauseSession 按 cancelled→paused
// 同 runId 连发）；awaiting_user 不应穿透同 run 终态粘性（防止迟到 awaiting_user
// 复活已终结 run），但在 R2 跨 runId 裁决中与 paused 同样等价于「上个 run 已结算」，
// 避免用户提交澄清/确认开启新 runId 时新 run 状态帧被 R2 拒绝而锁死在 awaiting_user。
const TERMINAL_PENETRATING_HOLD_STATUSES = new Set<string>(['paused']);
const CROSS_RUN_SUPERSEDABLE_STATUSES = new Set<string>(['paused', 'awaiting_user']);

function shouldAcceptRunStatus(
  last: { runId: string; status: string; serverMs: number },
  cand: { status: string; runId: string; serverMs: number },
  opts?: { authoritative?: boolean },
): boolean {
  const lastTerminal = TERMINAL_RUN_STATUSES.has(last.status);
  const candTerminal = TERMINAL_RUN_STATUSES.has(cand.status);
  const lastHold = CROSS_RUN_SUPERSEDABLE_STATUSES.has(last.status);
  const candHold = TERMINAL_PENETRATING_HOLD_STATUSES.has(cand.status);
  const effectiveRunId = cand.runId || last.runId; // legacy 空 runId 帧按当前 runId 处理
  const sameRun = effectiveRunId !== '' && last.runId !== '' && effectiveRunId === last.runId;

  if (sameRun) {
    // R1 终态粘性（E2E-B3：+ candHold 挂起帧穿透——cancelled→paused 同 run 连发）
    if (lastTerminal) return candTerminal || cand.status === 'idle' || candHold;
    if (last.status === 'idle') return cand.status === 'idle'; // 复位语义：同 run 不再复活
    // 同 run 非终态上：REST 服务端 updatedAt 单调
    if (
      !candTerminal &&
      Number.isFinite(last.serverMs) &&
      Number.isFinite(cand.serverMs) &&
      cand.serverMs < last.serverMs
    ) {
      return false; // R3 旧快照
    }
    return true;
  }

  if (cand.runId !== '' && last.runId !== '' && cand.runId !== last.runId) {
    // Enforce server timestamp monotonicity across runs when both sides carry
    // finite timestamps, preventing an older run's late REST response from
    // overwriting a newer run.
    if (Number.isFinite(last.serverMs) && Number.isFinite(cand.serverMs) && cand.serverMs < last.serverMs) {
      return false;
    }
    // Authoritative forced REST reconcile (watchdog / reconnect) that passed
    // sessionGeneration, restRequestSeq, and timestamp monotonicity may escape
    // a stuck non-terminal last runId when the server has moved on to a new run.
    if (opts?.authoritative) {
      return true;
    }
    // R2 跨 runId：上个 run 已 terminal/idle/paused/awaiting_user 时接受（lastRunId 为空 = 上个 run 未知 → 接受）
    return lastTerminal || lastHold || last.status === 'idle';
  }
  return true;
}

type UseChatRunStatusDeps = {
  applyAwaitRunStatus: (rs: RunStatus) => void;
};

/**
 * WS-primary run status: envelopes update state immediately; HTTP hydrates only
 * when WS has not yet reported for the current session (e.g. after session switch).
 */
export function useChatRunStatus(deps: UseChatRunStatusDeps) {
  const runStatus: Ref<RunStatusValue> = ref('idle');
  const runMeta: Ref<RunStatus | null> = ref(null);

  let wsAuthoritative = false;
  let hydrateTimer: ReturnType<typeof setTimeout> | null = null;
  let hydrateSessionId = '';
  let sessionGeneration = 0;
  let restRequestSeq = 0;

  // D9-19 新鲜度追踪器（见模块级 TERMINAL_RUN_STATUSES / shouldAcceptRunStatus）。
  // lastRunId='' / lastStatus='' 表示未接受过任何帧（上个 run 未知）。
  let lastRunId = '';
  let lastStatus = '';
  let lastServerMs = Number.NaN;

  function clearHydrateTimer() {
    if (hydrateTimer) {
      clearTimeout(hydrateTimer);
      hydrateTimer = null;
    }
  }

  function lastTracker() {
    return { runId: lastRunId, status: lastStatus, serverMs: lastServerMs };
  }

  /** 接受一帧后更新追踪器。legacy 空 runId 不回写 lastRunId；跨 run 时复位 lastServerMs 防止旧 run 时间戳串扰新 run。 */
  function noteAcceptedRunStatus(candRunId: string, status: RunStatusValue, serverMs: number) {
    const runChanged = Boolean(candRunId && lastRunId && candRunId !== lastRunId);
    if (candRunId) lastRunId = candRunId;
    lastStatus = status;
    if (runChanged) {
      lastServerMs = Number.isFinite(serverMs) ? serverMs : Number.NaN;
    } else if (Number.isFinite(serverMs)) {
      lastServerMs = serverMs;
    }
  }

  function resetRunStatus() {
    sessionGeneration++;
    restRequestSeq++;
    clearHydrateTimer();
    wsAuthoritative = false;
    hydrateSessionId = '';
    // 清空全部追踪器（复位至初始未知态）
    lastRunId = '';
    lastStatus = '';
    lastServerMs = Number.NaN;
    runStatus.value = 'idle';
    runMeta.value = null;
  }

  function applyRunStatusFields(rs: RunStatusFromWs): boolean {
    // WS 入口统一过新鲜度谓词：WS 帧不带服务端时间（updatedAt 恒为空串）。
    if (!shouldAcceptRunStatus(lastTracker(), { status: rs.status, runId: rs.runId, serverMs: Number.NaN })) {
      return false;
    }
    // Invalidate any pre-existing in-flight REST run_status requests so a stale
    // authoritative refreshRunStatusForced response for an older run cannot
    // rewind or overwrite this newly accepted live WS transition.
    restRequestSeq++;
    wsAuthoritative = true;
    clearHydrateTimer();
    runStatus.value = rs.status;
    const meta: RunStatus = {
      status: rs.status,
      runId: rs.runId,
      errorMessage: rs.errorMessage,
      awaitKind: rs.awaitKind,
      awaitToolKey: rs.awaitToolKey,
      awaitToolCallId: rs.awaitToolCallId,
      updatedAt: '',
    };
    runMeta.value = meta;
    noteAcceptedRunStatus(rs.runId, rs.status, Number.NaN);
    deps.applyAwaitRunStatus(meta);
    return true;
  }

  /** Apply run status from a v2 system.run_status payload. Returns true iff accepted. */
  function applyFromV2RunStatus(payload: RunStatusEventPayload): boolean {
    if (messageQueuedFromV2Payload(payload)) return false;
    const rs = runStatusFromV2Payload(payload);
    if (!rs) return false;
    return applyRunStatusFields(rs);
  }

  /** Legacy: apply run status from an ActivityEvent (stage=run_status). */
  function applyFromActivityEvent(ev: ActivityEvent): boolean {
    if (messageQueuedFromActivityEvent(ev)) return false;
    const rs = runStatusFromActivityEvent(ev);
    if (!rs) return false;
    return applyRunStatusFields(rs);
  }

  function scheduleHttpHydrate(sessionId: string) {
    hydrateSessionId = sessionId;
    wsAuthoritative = false;
    clearHydrateTimer();
    hydrateTimer = setTimeout(() => {
      void hydrateFromHttpIfNeeded(sessionId);
    }, HYDRATE_DELAY_MS);
  }

  async function hydrateFromHttpIfNeeded(sessionId: string) {
    if (!sessionId || sessionId !== hydrateSessionId || wsAuthoritative) return;
    const generation = sessionGeneration;
    const reqSeq = ++restRequestSeq;
    try {
      const runtime = useChatRuntimeStore();
      const rs = await runtime.fetchRunStatus(sessionId);
      if (
        generation !== sessionGeneration ||
        reqSeq !== restRequestSeq ||
        sessionId !== hydrateSessionId ||
        wsAuthoritative
      ) {
        return;
      }
      // REST 入口统一过新鲜度谓词（带服务端 updatedAt，供 R3 单调裁决）。
      const serverMs = Date.parse(rs.updatedAt || '');
      if (!shouldAcceptRunStatus(lastTracker(), { status: rs.status, runId: rs.runId, serverMs })) return;
      runStatus.value = rs.status;
      runMeta.value = rs;
      noteAcceptedRunStatus(rs.runId, rs.status, serverMs);
      deps.applyAwaitRunStatus(rs);
    } catch {
      /* ignore transient hydrate failures */
    }
  }

  /** Fallback HTTP refresh; skipped when WS already authoritative for this session. */
  async function refreshRunStatus(sessionId?: string) {
    if (!sessionId) {
      resetRunStatus();
      return;
    }
    await hydrateFromHttpIfNeeded(sessionId);
  }

  /**
   * Unconditional REST reconcile (bypasses the WS-authoritative guard).
   * Used by the sending watchdog when run activity has been silent for a long
   * stretch and the terminal WS frame may have been lost. Errors propagate so
   * the caller can distinguish "backend confirmed terminal" from "network
   * failure — try again later" (never auto-reset on network failure).
   *
   * Returns the freshly applied backend status; null means NO backend-confirmed
   * state was applied (no session, or the response was dropped by the staleness
   * guard). Callers must treat null as "unconfirmed" and never fall back to the
   * local runStatus value — it may be only the initial 'idle' default (REG-2).
   */
  async function refreshRunStatusForced(sessionId?: string): Promise<string | null> {
    if (!sessionId) {
      resetRunStatus();
      return null;
    }
    const runtime = useChatRuntimeStore();
    const generation = sessionGeneration;
    const reqSeq = ++restRequestSeq;
    const rs = await runtime.fetchRunStatus(sessionId);
    // 会话过期与乱序守卫：对账请求在途时用户可能已切换会话或发起了更新的对账，
    // 迟到响应必须整个丢弃，不得覆盖更新状态。
    if (generation !== sessionGeneration || reqSeq !== restRequestSeq || sessionId !== hydrateSessionId) return null;
    // 新鲜度守卫（D9-19）：同 run 内终端 WS 帧恒赢迟到 REST running；REST 同/跨 runId
    // 旧快照不得回退。authoritative 允许最新 REST 对账从卡死的旧 non-terminal runId 脱困。
    const serverMs = Date.parse(rs.updatedAt || '');
    if (!shouldAcceptRunStatus(lastTracker(), { status: rs.status, runId: rs.runId, serverMs }, { authoritative: true })) {
      return null;
    }
    runStatus.value = rs.status;
    runMeta.value = rs;
    noteAcceptedRunStatus(rs.runId, rs.status, serverMs);
    deps.applyAwaitRunStatus(rs);
    return rs.status;
  }

  function onSessionSwitch(sessionId: string | undefined) {
    if (!sessionId) {
      resetRunStatus();
      return;
    }
    if (sessionId !== hydrateSessionId) {
      sessionGeneration++;
      restRequestSeq++;
      // Run IDs and terminal stickiness are scoped to this selected session.
      lastRunId = '';
      lastStatus = '';
      lastServerMs = Number.NaN;
    }
    // Don't reset to "idle" immediately — keep previous value until HTTP hydrate
    // completes to avoid a brief incorrect "idle" flash during session switch.
    // The hydrate will set the correct status within HYDRATE_DELAY_MS.
    scheduleHttpHydrate(sessionId);
  }

  /** Force-set run status (used when backend rejects enqueue due to stale state). */
  function forceSetRunStatus(status: RunStatusValue) {
    restRequestSeq++;
    wsAuthoritative = true;
    clearHydrateTimer();
    runStatus.value = status;
    // 重置追踪器：lastStatus 置为强制值；lastRunId 保留至「被复位」的 run，
    // 使该 run 的迟到回放帧经同 run 复位语义丢弃，不得复活旧状态（D9-19 ⑧）。
    lastRunId = runMeta.value?.runId || lastRunId;
    lastStatus = status;
    lastServerMs = Number.NaN;
    if (status === 'idle') {
      runMeta.value = null;
    }
  }

  if (getCurrentScope()) {
    onScopeDispose(() => {
      clearHydrateTimer();
    });
  }

  return {
    runStatus,
    runMeta,
    applyFromV2RunStatus,
    applyFromActivityEvent,
    onSessionSwitch,
    refreshRunStatus,
    refreshRunStatusForced,
    forceSetRunStatus,
  };
}
