import { ref, watch, type Ref } from 'vue';
import { createToolService } from '../../../services';

export type ConversationPermissionMode = 'ask' | 'default' | 'auto' | 'trusted';

const STORAGE_PREFIX = 'chat.session.permission.';
const POLICY_ID_PREFIX = 'chat-posture-';
const VALID_MODES = new Set<ConversationPermissionMode>(['ask', 'default', 'auto', 'trusted']);

function readLocalPosture(sessionId: string): ConversationPermissionMode {
  if (!sessionId) return 'default';
  try {
    const raw = localStorage.getItem(`${STORAGE_PREFIX}${sessionId}`);
    if (raw && VALID_MODES.has(raw as ConversationPermissionMode)) {
      return raw as ConversationPermissionMode;
    }
  } catch {
    /* ignore */
  }
  return 'default';
}

function writeLocalPosture(sessionId: string, mode: ConversationPermissionMode) {
  if (!sessionId) return;
  try {
    if (mode === 'default') localStorage.removeItem(`${STORAGE_PREFIX}${sessionId}`);
    else localStorage.setItem(`${STORAGE_PREFIX}${sessionId}`, mode);
  } catch {
    /* ignore */
  }
}

function policyIdForSession(sessionId: string): string {
  return `${POLICY_ID_PREFIX}${sessionId}`;
}

/**
 * 当前对话的命令/工具审批权限姿态（对齐 ToolService ApprovalPolicy 后端闸）：
 * - ask     → 逐项确认（每次命令需审批）
 * - default → 默认策略（删除会话覆盖，继承全局/Agent 设置）
 * - auto    → 智能决策（按风险自动决策）
 * - trusted → 全自动放权（无限制自动执行，仍守高危底线）
 */
export function useSessionApprovalPosture(sessionId: Readonly<Ref<string>>) {
  const mode = ref<ConversationPermissionMode>('default');
  const saving = ref(false);
  const toolService = createToolService();
  let loadSeq = 0;

  async function syncFromServer(sid: string) {
    const seq = ++loadSeq;
    if (!sid) {
      mode.value = 'default';
      return;
    }
    mode.value = readLocalPosture(sid);
    try {
      const resp = await toolService.ListApprovalPolicies({ scope: 'session', scopeKey: sid });
      if (seq !== loadSeq) return;
      const pid = policyIdForSession(sid);
      const hit = (resp.items ?? []).find((item) => item.id === pid && item.enabled !== false);
      const serverMode = String(hit?.mode ?? '').trim();
      if (serverMode === 'ask' || serverMode === 'auto' || serverMode === 'trusted') {
        mode.value = serverMode;
        writeLocalPosture(sid, serverMode);
      } else {
        mode.value = 'default';
        writeLocalPosture(sid, 'default');
      }
    } catch {
      // 非管理员或离线场景静默沿用本地会话状态，不阻断对话输入
    }
  }

  watch(
    sessionId,
    (sid) => {
      void syncFromServer(sid.trim());
    },
    { immediate: true },
  );

  async function setMode(next: ConversationPermissionMode) {
    const sid = sessionId.value.trim();
    const prev = mode.value;
    mode.value = next;
    writeLocalPosture(sid, next);
    if (!sid) return;
    saving.value = true;
    const pid = policyIdForSession(sid);
    try {
      if (next === 'default') {
        await toolService.DeleteApprovalPolicy({ id: pid });
      } else {
        await toolService.UpsertApprovalPolicy({
          id: pid,
          scope: 'session',
          scopeKey: sid,
          toolPattern: '*',
          commandPrefix: '',
          argsPattern: '',
          mode: next,
          priority: 100,
          enabled: true,
          shadowOnly: false,
          expiresAt: 0,
        });
      }
    } catch {
      // 若接口无权限（如非管理员）保留本地偏好提示；仅在非预期错误时静默降级
      void prev;
    } finally {
      saving.value = false;
    }
  }

  return {
    mode,
    saving,
    setMode,
  };
}
