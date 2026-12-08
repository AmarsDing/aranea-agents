import { computed, onMounted, onUnmounted, reactive, ref, toRef, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { useQuasar } from 'quasar';
import { confirm } from '../../../composables/useAppConfirm';
import { onBeforeRouteLeave, useRoute } from 'vue-router';
import type { SessionView, TeamRow } from '../../../components/chat/types';
import type { Agent } from '../../agents/types';
import type { SpiritPanelMode } from '../../spirit/types';
import { SPIRIT_AGENT_KEY } from '../../spirit/types';
import { useAppStore } from '../../../stores/app';
import { useAuthStore } from '../../../stores/auth';
import { useChatDraftStore } from '../../../stores/chat/draftStore';
import { getBackendOrigin } from '../../../config/runtime';
import { useChatSessionStore } from '../../../stores/chat/sessionStore';
import { useChatMessageStore } from '../../../stores/chat/messageStore';
import { useChatRuntimeStore } from '../../../stores/chat/runtimeStore';
import { useChatConversationStore } from '../../../stores/chat/conversationStore';
import { useLlmRetryStore } from '../../../stores/chat/llmRetryStore';
import { useSpiritTeamStore } from '../../../stores/spirit';
import { useChatConfirmFlows } from './useChatConfirmFlows';
import { useChatRunStatus } from './useChatRunStatus';
import { useChatStreamManager } from './useChatStreamManager';
import { useChatInboundSync } from './useChatInboundSync';
import { useChatSender } from './useChatSender';
import { useFollowUpQueue } from './useFollowUpQueue';
import { useAwaitReply } from './useAwaitReply';
import { formatUserActionMessage, type A2UIUserActionPayload } from '../a2uiUserAction';
import { clearChatMarkdownCache } from '../chatMessageMarkdown';
import { getProviderModelValue, sessionToView } from './chatWorkspaceUtils';
import { useChatSidebarOrder } from './useChatSidebarOrder';
import { useChatAttachments } from './useChatAttachments';
import { useChatDrafts } from './useChatDrafts';
import { fileAcceptForModel, modelSupportsFileInput, type ChatModelDescriptor } from '../modelCapabilities';
import { useChatProviderOptions } from './useChatProviderOptions';
import { useChatDeleteFlow } from './useChatDeleteFlow';
import { createChatFocusCoordinator } from '../chatFocusCoordinator';
import { useChatEntityNav } from './useChatEntityNav';
import { useChatTraceDialog, useChatSessionArtifacts } from './useChatTraceAndArtifacts';
import { useChatSettingsDialog } from './useChatSettingsDialog';
import { useChatDialogs } from './useChatDialogs';
import { useChatComposerActions } from './useChatComposerActions';
import { joinDictationText, useVoiceDictation } from './useVoiceDictation';
import { favoriteSessionIDs, toggleFavoriteSession } from '../../../stores/sessionFavorites';
import { agentNeedsSettingsHydration, hydrateAgentSettings } from '../agentPlannerSettings';
import { parseChannelSessionMeta } from '../channelSessionMeta';

import { useArtifactStore } from '../../../stores/artifact';
import { CHAT_CONTEXT_WINDOW_TOKENS } from '../../session/contextMetrics';
import type { ComposerUsageSnapshot } from '../composerUsageMetrics';
import { useContextBreakdown } from './useContextBreakdown';
import { mapPreviewToReport, type PromptPreviewReport } from '../contextBreakdown';
import { useAgentDetailStore } from '../../../stores/agents/detail';
import type { AgentPromptPreview } from '../../agents/types';
import { useReasoningSidebar } from './useReasoningSidebar';
import { useContextualLoadingMessage } from './useContextualLoadingMessage';
import { useStatusPulse } from './useStatusPulse';
import { useChatActivityStore } from '../../../stores/chat/activityV2Store';
import { useChatV2EventHandlers } from './useChatV2EventHandlers';
import { useChatStallWatchdog } from './useChatStallWatchdog';
import { useChatCompressPolling } from './useChatCompressPolling';
import { isChatQueueFullError, isChatRunEndedError } from '../api';
import type { V2WsEnvelope, Task, Step } from '../v2Types';
import { useAddToEvalDataset } from '../../evaluation/useAddToEvalDataset';
import { plannerFormFromSettings, serializePlannerForm } from '../../agents/plannerConfig';
import { useSessionTree } from './useSessionTree';

/**
 * Phase B-3: Resolve which session ID should be active given the current
 * spirit panel mode. Returns null if the session cannot be resolved yet
 * (e.g. member mode but tree not loaded). Pure function — testable in
 * isolation without mounting useChatWorkspace.
 */
export function resolvePanelSessionId(args: {
  mode: SpiritPanelMode;
  spiritSessionId: string | null;
  activeTeamSessionId: string | null;
  activeMemberAgentKey: string | null;
  findMemberSessionId: (spiritSessionId: string, agentKey: string, teamSessionId?: string | null) => string | null;
}): string | null {
  const { mode, spiritSessionId, activeTeamSessionId, activeMemberAgentKey, findMemberSessionId } = args;
  if (mode === 'spirit') return spiritSessionId;
  if (mode === 'team') return activeTeamSessionId;
  if (mode === 'member') {
    if (!spiritSessionId || !activeMemberAgentKey) return null;
    return findMemberSessionId(spiritSessionId, activeMemberAgentKey, activeTeamSessionId);
  }
  return null;
}

export type UseChatWorkspaceOptions = {
  /**
   * C3（2026-12-08）：嵌在会话中心详情里（ChatWorkspace embedded），不显示侧栏会话列表，
   * 会话由地址里的 session / agent 决定——不再为侧栏拉 agent 会话列表。
   */
  embedded?: boolean;
};

export function useChatWorkspace(options: UseChatWorkspaceOptions = {}) {
  const embedded = options.embedded === true;
  const { t } = useI18n();
  const $q = useQuasar();
  const route = useRoute();
  const appStore = useAppStore();
  const authStore = useAuthStore();
  const draftStore = useChatDraftStore();
  const sessionStore = useChatSessionStore();
  const messageStore = useChatMessageStore();
  const spiritStore = useSpiritTeamStore();
  const runtimeStore = useChatRuntimeStore();
  const conversationStore = useChatConversationStore();
  const agentDetailStore = useAgentDetailStore();

  const isDark = computed(() => $q.dark.isActive);
  const leftOpen = ref(true);
  const rightOpen = ref(true);
  const search = ref('');
  const defaultAgentId = ref<string | null>(null);
  const defaultTeamId = ref('team-default-1');

  const displayAgents = ref<Agent[]>([]);
  const displayTeams = ref<TeamRow[]>([]);
  const inputText = ref('');

  // Skill 选择器（chat 输入框）：当前已选中的 skill slug 列表。
  // 发送时由 composerActions 注入加载提示；发送成功/会话切换时清空。
  const selectedSkillSlugs = ref<string[]>([]);

  function toggleSkill(slug: string) {
    const idx = selectedSkillSlugs.value.indexOf(slug);
    if (idx >= 0) {
      selectedSkillSlugs.value = selectedSkillSlugs.value.filter((s) => s !== slug);
    } else {
      selectedSkillSlugs.value = [...selectedSkillSlugs.value, slug];
    }
  }

  function clearSkills() {
    selectedSkillSlugs.value = [];
  }

  const awaitReply = useAwaitReply();
  const {
    isAwaitingUser,
    awaitingRunId,
    awaitKind,
    awaitToolKey,
    applyRunStatus: applyAwaitRunStatus,
    clearAwaitMeta,
    createSubmitHandlers,
  } = awaitReply;

  // Phase 2 v2: Activity store for the new v2 event pipeline.
  const activityStore = useChatActivityStore();

  // v2 WS event handler — late-bound to useChatV2EventHandlers below: the
  // handlers need sender/followUp/streamManager which are created later, while
  // streamManager captures this closure at creation. WS events only arrive
  // after setup completes, so the assignment always happens before invocation.
  let handleV2Event: (envelope: V2WsEnvelope) => void = () => {};

  // Phase B-2: per-spirit-session recursive tree cache for SessionTreeSidebar.
  const sessionTree = useSessionTree();

  const runStatusCtrl = useChatRunStatus({ applyAwaitRunStatus });
  const {
    runStatus,
    runMeta,
    applyFromV2RunStatus,
    onSessionSwitch,
    refreshRunStatus,
    refreshRunStatusForced,
    forceSetRunStatus,
  } = runStatusCtrl;

  let modelSyncSeq = 0;
  async function syncAgentModelFromChat(agentId: string, provider: string, model: string) {
    const seq = ++modelSyncSeq;
    try {
      const full = await agentDetailStore.fetchById(agentId);
      if (seq !== modelSyncSeq) return;
      const patchPayload: Partial<Agent> = { ...full, provider, model };
      delete patchPayload.files;
      const updated = await agentDetailStore.patch(agentId, patchPayload);
      if (seq !== modelSyncSeq) return;
      appStore.upsertAgent(updated);
      displayAgents.value = displayAgents.value.map((a) => (a.id === updated.id ? { ...a, ...updated } : a));
    } catch (err) {
      if (seq !== modelSyncSeq) return;
      $q.notify({
        type: 'warning',
        message:
          err instanceof Error && err.message
            ? `${t('chat.modelSyncAgentFailed')}：${err.message}`
            : t('chat.modelSyncAgentFailed'),
      });
    }
  }

  let thinkingSyncSeq = 0;
  async function syncAgentThinkingEffortFromChat(agentId: string, effort: string) {
    const seq = ++thinkingSyncSeq;
    try {
      const full = await agentDetailStore.fetchById(agentId);
      if (seq !== thinkingSyncSeq) return;
      const form = plannerFormFromSettings(full.planner_kind, full.planner_config_json);
      if (!effort) {
        if (form.kind === 'builtin') {
          form.builtin.reasoning_effort = '';
          form.builtin.thinking_enabled = null;
          if (!form.builtin.thinking_tokens) {
            form.kind = '';
          }
        }
      } else if (effort === 'off') {
        form.kind = 'builtin';
        form.builtin.reasoning_effort = '';
        form.builtin.thinking_enabled = false;
      } else {
        form.kind = 'builtin';
        form.builtin.reasoning_effort = effort;
        form.builtin.thinking_enabled = true;
      }
      const serialized = serializePlannerForm(form);
      const patchPayload: Partial<Agent> = {
        ...full,
        planner_kind: serialized.planner_kind,
        planner_config_json: serialized.planner_config_json,
      };
      delete patchPayload.files;
      const updated = await agentDetailStore.patch(agentId, patchPayload);
      if (seq !== thinkingSyncSeq) return;
      appStore.upsertAgent(updated);
      displayAgents.value = displayAgents.value.map((a) => (a.id === updated.id ? { ...a, ...updated } : a));
    } catch (err) {
      if (seq !== thinkingSyncSeq) return;
      $q.notify({
        type: 'warning',
        message:
          err instanceof Error && err.message
            ? `${t('chat.thinkingSyncFailed')}：${err.message}`
            : t('chat.thinkingSyncFailed'),
      });
    }
  }

  const providerOpts = useChatProviderOptions(appStore, {
    entityKind: () => sessionStore.entityKind,
    onAgentModelPersist: syncAgentModelFromChat,
    onAgentThinkingEffortPersist: syncAgentThinkingEffortFromChat,
  });
  const {
    dialogMode,
    modelProvider,
    thinkingEffort,
    modeOpts,
    provOpts,
    providerModels,
    loadChatOptions,
    onModeChange,
    onProviderChange,
    onThinkingEffortChange,
  } = providerOpts;

  const selectedProviderModel = computed(() =>
    providerModels.value.find((row) => getProviderModelValue(row) === modelProvider.value),
  );

  const fileSupported = computed(() => {
    const m = selectedProviderModel.value;
    if (!m) return true;
    return modelSupportsFileInput({
      provider: m.provider,
      model: m.model,
      capabilities: m.capabilities as ChatModelDescriptor['capabilities'],
    });
  });

  const fileAccept = computed(() => {
    const m = selectedProviderModel.value;
    if (!m) return '';
    return fileAcceptForModel({
      provider: m.provider,
      model: m.model,
      capabilities: m.capabilities as ChatModelDescriptor['capabilities'],
    });
  });

  const activePlannerKind = computed(() => (appStore.selectedAgent?.settings?.planner_kind ?? '').trim().toLowerCase());

  const displaySessions = computed((): SessionView[] => {
    if (sessionStore.entityKind === 'team' && sessionStore.selectedTeamId) {
      return (sessionStore.teamSessions[sessionStore.selectedTeamId] ?? []).map((session) => sessionToView(session, t));
    }
    if (sessionStore.entityKind === 'agent' && appStore.selectedAgent) {
      return sessionStore.sessions.map((session) => sessionToView(session, t));
    }
    return [];
  });

  const selectedSessionForUi = computed((): SessionView | null => {
    if (sessionStore.entityKind === 'team' && sessionStore.teamSelectedSessionId) {
      return displaySessions.value.find((session) => session.id === sessionStore.teamSelectedSessionId) ?? null;
    }
    if (!sessionStore.selectedSession) return null;
    return (
      displaySessions.value.find((session) => session.id === sessionStore.selectedSession!.id) ??
      sessionToView(sessionStore.selectedSession, t)
    );
  });

  const composerUsageSnapshot = computed((): ComposerUsageSnapshot | null => {
    const s = selectedSessionForUi.value;
    if (!s) return null;
    return {
      contextRatio: s.context_used_ratio ?? 0,
      contextStatus: s.context_status,
      contextUsedTokens: s.context_used_tokens,
      contextWindow: s.last_context_window_tokens || CHAT_CONTEXT_WINDOW_TOKENS,
      inputTokens: s.input_tokens ?? 0,
      outputTokens: s.output_tokens ?? 0,
      totalTokens: s.total_tokens ?? 0,
      totalCostMicroUsd: s.total_cost_micro_usd ?? 0,
      contextBudget: s.context_budget ?? null,
    };
  });

  const promptPreviewData = ref<AgentPromptPreview | null>(null);

  const promptPreviewRef = computed<PromptPreviewReport | null>(() =>
    promptPreviewData.value ? mapPreviewToReport(promptPreviewData.value) : null,
  );

  async function loadPromptPreviewForAgent(agentId: string) {
    try {
      promptPreviewData.value = await agentDetailStore.fetchPromptPreview(agentId);
    } catch {
      promptPreviewData.value = null;
    }
  }

  const contextBreakdown = useContextBreakdown({
    usageSnapshot: composerUsageSnapshot,
    promptPreview: promptPreviewRef,
    toolCallCount: computed(() => selectedSessionForUi.value?.tool_call_count ?? 0),
    messageCount: computed(() => selectedSessionForUi.value?.message_count ?? 0),
  });

  const displayMessages = computed(() => {
    const sid = sessionStore.currentSessionId();
    return sid ? messageStore.getMessages(sid) : [];
  });

  const sessionIdForPending = computed(() => selectedSessionForUi.value?.id);
  const sessionIdForArtifacts = computed(() => selectedSessionForUi.value?.id);
  const selectedSessionId = computed(() => selectedSessionForUi.value?.id);
  const drafts = useChatDrafts(
    inputText,
    () =>
      JSON.stringify([
        getBackendOrigin(),
        authStore.user?.id ?? null,
        sessionStore.entityKind,
        sessionStore.entityKind === 'team' ? sessionStore.selectedTeamId : appStore.selectedAgent?.id,
      ]),
    () => selectedSessionId.value,
    { records: draftStore.records, persist: draftStore.persist },
  );

  const reasoningSidebar = useReasoningSidebar({
    messages: displayMessages,
    sessionId: selectedSessionId,
  });
  const jobsRefreshNonce = ref(0);
  const inboundHydrateError = ref('');
  const sessionLoading = ref(false);
  const coreReady = ref(false);
  const coreLoading = ref(false);
  const coreLoadError = ref('');
  const focusTurnId = ref<string | undefined>(undefined);

  function focusSessionTurn(turnId: string) {
    const id = turnId.trim();
    if (!id) return;
    focusTurnId.value = id;
  }

  function clearFocusTurn() {
    focusTurnId.value = undefined;
  }

  const {
    fileRef,
    attachments,
    hasAttachments,
    pickFile,
    onFileChange,
    uploadFile,
    replaceAttachment,
    removeAttachment,
  } = useChatAttachments(sessionIdForArtifacts);
  onBeforeRouteLeave(() => {
    if (!hasAttachments.value || !authStore.user) return true;
    return confirm({
      title: t('taskWorkspace.leaveAttachmentsTitle'),
      message: t('taskWorkspace.leaveAttachments'),
      tone: 'danger',
    });
  });

  const streamManager = useChatStreamManager({
    runtimeStore,
    // Wrapper closure (not `onV2Event: handleV2Event`): the manager captures
    // this callback once at creation, while the real handler is late-bound
    // below once sender/followUp exist. The closure re-reads the binding at
    // call time, so late assignment takes effect. WS events only arrive
    // after setup completes, so the assignment always happens before invocation.
    onV2Event: (envelope) => handleV2Event(envelope),
    visibleSessionId: () => selectedSessionForUi.value?.id,
    refreshRunStatus: async (sid) => {
      if (sid && sid === selectedSessionForUi.value?.id) await refreshRunStatusForced(sid);
    },
    // B-06: after WS reconnect, re-fetch authoritative v2 entity snapshot.
    // Server also replays missed critical outbox frames via last_event_id;
    // REST hydrate remains the safety net for non-critical / full state.
    onReconnectHydrate: async (sessionId) => {
      await activityStore.fetchSessionHistory(sessionId, { reconcile: true });
      if (sessionId === selectedSessionForUi.value?.id) {
        await refreshPendingMessages({ throwOnError: true });
        if (sessionId === selectedSessionForUi.value?.id) await reloadSessionArtifacts();
      }
    },
    onUpstreamUserMessageDropped: (sessionId, requestId) => {
      activityStore.removeTask(requestId);
      void activityStore.fetchSessionHistory(sessionId).catch(() => undefined);
    },
  });

  const contextualLoading = useContextualLoadingMessage(streamManager.wsReplaying);
  const statusPulse = useStatusPulse(streamManager.wsReplaying);

  // D1: Load spirit teams whenever a session is selected.
  // Teams are bound to the spirit session (session.id), not to the currently
  // selected agent in the UI. Previously this only loaded teams when
  // agentKey === '__spirit__', which caused the sidebar to clear when the
  // user switched to a team/member view — even though those teams still
  // belong to the same spirit session. The store's loadSpiritTeams handles
  // session switching (clears old teams) and empty results (no-op), so it's
  // safe to call unconditionally.
  watch(
    () => sessionStore.selectedSession?.id,
    (sessionId) => {
      if (!sessionId) return;
      spiritStore.loadSpiritTeams(sessionId);
    },
    { immediate: true },
  );

  // D1: Reload teams after WS reconnect
  watch(streamManager.wsReplaying, (replaying, wasReplaying) => {
    if (wasReplaying && !replaying && spiritStore.currentSpiritSessionId) {
      spiritStore.reloadTeams();
    }
  });

  const selectedAgentId = computed(() => appStore.selectedAgent?.id);

  watch(
    () => ({
      entityKind: sessionStore.entityKind,
      agent: appStore.selectedAgent,
      teamId: sessionStore.selectedTeamId,
      team: displayTeams.value.find((team) => team.id === sessionStore.selectedTeamId),
    }),
    ({ entityKind, agent, teamId, team }) => {
      if (entityKind === 'team' && teamId) {
        conversationStore.setCurrentTarget({
          type: 'team',
          id: teamId,
          name: team?.display_name,
          source: 'web',
        });
        return;
      }
      if (agent?.id) {
        conversationStore.setCurrentTarget({
          type: 'agent',
          id: agent.id,
          key: agent.agent_key,
          name: agent.display_name,
          source: 'web',
        });
        return;
      }
      conversationStore.setCurrentTarget(null);
    },
    { immediate: true },
  );

  watch(
    selectedAgentId,
    async (id) => {
      if (id) {
        void loadPromptPreviewForAgent(id);
        if (sessionStore.entityKind === 'agent') {
          const agent = appStore.selectedAgent;
          if (agent) {
            if (agentNeedsSettingsHydration(agent)) {
              const hydrated = await hydrateAgentSettings(agent);
              appStore.selectedAgent = hydrated;
              appStore.upsertAgent(hydrated);
            }
            if (embedded) return; // 嵌入式：侧栏不显示，会话由 focusSessionById 按地址定位
            await sessionStore.loadAgentSessions(id);
            if (!sessionStore.selectedSession) {
              sessionStore.selectedSession = sessionStore.sessions[0] ?? null;
            }
          }
        }
      } else {
        promptPreviewData.value = null;
      }
    },
    { immediate: true },
  );

  async function refreshRunStatusForUi() {
    const sid = selectedSessionForUi.value?.id;
    if (!sid) {
      isAwaitingUser.value = false;
      awaitingRunId.value = '';
      clearAwaitMeta();
    }
    await refreshRunStatus(sid);
  }

  // WS 静默期主动对账（供发送态 watchdog）：绕过 WS 权威守卫直接 REST 核对。
  // 契约对齐「仅后端确认终态才复位 sending」（useChatSender.reconcileRunState）：
  // 无选中会话时（发送中会话被删/选中态清空的边缘态）绝不能走
  // refreshRunStatusForced(undefined) 的 resetRunStatus 分支——那把 runStatus 本地
  // 置 idle 未经任何后端确认，watchdog 读到后会误判终态并复位 sending。
  // 这里直接 return 保留 sending 等待下轮，与网络失败不复位是同一契约的另一面；
  // reset 语义仅限普通 refresh / 会话真正清空路径（refreshRunStatusForUi）。
  async function reconcileRunStatusForUi(): Promise<string | null> {
    const sid = selectedSessionForUi.value?.id;
    // null = 未获后端确认（REG-2）：watchdog 读到 null 必须保持 sending 等待下轮，
    // 绝不能把本地遗留的 runStatus 默认值当作后端权威终态来复位。
    if (!sid) return null;
    return await refreshRunStatusForced(sid);
  }

  const awaitSubmit = createSubmitHandlers({
    resolveSessionId: () => sessionStore.currentSessionId() ?? undefined,
    inputText,
    awaitingRunId,
    awaitKind,
    refreshRunStatus: async () => {
      try {
        await reconcileRunStatusForUi();
      } catch {
        // Best-effort status reconciliation after await reply submission.
      }
    },
    notifyError: (message) => $q.notify({ type: 'negative', message }),
  });

  // P1-2 负反馈采集：点赞/点踩携带上下文快照（task_id/input/output），
  // 使评估页「反馈审查」列表自包含，任务删除后仍可一键转用例。
  async function onMessageFeedback(payload: { task: Task; rating: 'positive' | 'negative' }) {
    const sid = sessionStore.currentSessionId();
    if (!sid) return;
    const { task, rating } = payload;
    const contextJson = JSON.stringify({
      task_id: task.ID,
      input: task.UserMessage ?? '',
      output: activityStore.getTaskFinalReply(task.ID),
    });
    try {
      await runtimeStore.submitFeedback({
        session_id: sid,
        message_id: task.ID,
        rating,
        context_json: contextJson,
      });
      $q.notify({ type: 'positive', message: t('chat.feedbackThanks', '感谢反馈') });
    } catch (err) {
      $q.notify({
        type: 'negative',
        message: err instanceof Error ? err.message : t('chat.feedbackFailed', '反馈提交失败'),
      });
    }
  }

  // P1-1 对话→用例一键转化：气泡菜单 → 对话框选数据集 → UploadCases 通道。
  const addToEval = useAddToEvalDataset();
  function openAddToEvalCase(task: Task) {
    const isTeam = sessionStore.entityKind === 'team' || Boolean(sessionStore.selectedTeamId);
    void addToEval.openWith({
      input: task.UserMessage,
      expected_output: activityStore.getTaskFinalReply(task.ID),
      source_task_id: task.ID,
      source_session_id: task.SessionID,
      is_team: isTeam,
    });
  }

  function makeSessionTitle(content: string) {
    const plain = content
      .replace(/[#>*_`~[\]()]/g, '')
      .replace(/\s+/g, ' ')
      .trim();
    if (!plain) return t('chat.untitledSession');
    return plain.length > 22 ? `${plain.slice(0, 22)}…` : plain;
  }

  const focusCoordinator = createChatFocusCoordinator();

  const entityNav = useChatEntityNav({
    appStore,
    sessionStore,
    messageStore,
    streamManager,
    focusCoordinator,
    displayAgents,
    displayTeams,
    dialogMode,
    selectedProviderModel,
    makeSessionTitle,
    t,
    skipSessionList: () => embedded,
  });

  // Channel focus / session list refresh for inbound; chat timeline is v2-only.
  useChatInboundSync({
    appStore,
    sessionStore,
    messageStore,
    spiritStore,
    selectedAgentId,
    selectedSessionId,
    wsReplaying: streamManager.wsReplaying,
    onSpiritActivityEvent: contextualLoading.onSpiritActivityEvent,
    isChatRoute: () => route.name === 'chat' || route.name === 'task-workspace',
    shouldAutoFocusChannel: () => {
      // Default OFF: channel inbound messages no longer auto-focus the session
      // to avoid interrupting the user's current workflow. Users can opt in
      // via localStorage channel_auto_focus=true.
      if (typeof localStorage !== 'undefined' && localStorage.getItem('channel_auto_focus') === 'true') {
        return !inputText.value.trim();
      }
      return false;
    },
    focusChannelSession: (sessionId, agentId, options) => entityNav.focusAgentSessionView(sessionId, agentId, options),
    onTurnComplete: () => {
      jobsRefreshNonce.value += 1;
      inboundHydrateError.value = '';
    },
    onHydrateError: (sessionId, message) => {
      if (selectedSessionId.value === sessionId) {
        inboundHydrateError.value = message;
      }
    },
    ensureChatStream: streamManager.ensureChatStream,
    ensureTeamStream: streamManager.ensureTeamStream,
    loadTeamSessions: (teamId: string) => entityNav.loadTeamSessions(teamId),
  });

  const pendingMsgRef = { fn: undefined as (() => Promise<void>) | undefined };

  const sender = useChatSender({
    appStore,
    sessionStore,
    messageStore,
    inputText,
    dialogMode,
    attachments,
    isAwaitingUser,
    awaitingRunId,
    awaitKind,
    runStatus,
    selectedProviderModel,
    ensureChatStream: streamManager.ensureChatStream,
    ensureTeamStream: streamManager.ensureTeamStream,
    sendChatViaWs: streamManager.sendChatViaWs,
    onNewSession: (title?: string) => drafts.createSession(() => entityNav.onNewSession(title)),
    captureDraft: () => {
      const consumeText = drafts.capture();
      const skills = selectedSkillSlugs.value;
      return () => {
        consumeText();
        if (selectedSkillSlugs.value === skills) selectedSkillSlugs.value = [];
      };
    },
    makeSessionTitle,
    refreshRunStatus: refreshRunStatusForUi,
    reconcileRunStatus: reconcileRunStatusForUi,
    setRunStatus: forceSetRunStatus,
    submitAwaitingReply: awaitSubmit.submitAwaitingReply,
    submitToolConfirm: awaitSubmit.submitToolConfirm,
    refreshPendingMessages: () => pendingMsgRef.fn?.() ?? Promise.resolve(),
  });

  const followUp = useFollowUpQueue(sessionIdForPending, sender.sending, (message) =>
    $q.notify({ type: 'negative', message }),
  );
  const { pendingMessages, refreshPendingMessages, onCancelPending, onInterruptPending, onUpdatePending } = followUp;
  pendingMsgRef.fn = refreshPendingMessages;

  watch(sender.sending, (val) => followUp.watchSending(val));

  // v2 system/entity event side-effect handlers (extracted composable).
  // Late-binds the placeholder declared above; streamManager invokes through
  // a wrapper closure, so this assignment takes effect for all WS events.
  handleV2Event = useChatV2EventHandlers({
    selectedSessionId: () => selectedSessionForUi.value?.id,
    sender,
    followUp,
    applyFromV2RunStatus,
    contextualLoading,
    streamManager,
  }).handleV2Event;

  const { loadAgentOrder, loadTeamOrder, onEndAgent, onEndTeam, onGroupReorder } = useChatSidebarOrder(
    displayAgents,
    displayTeams,
    defaultAgentId,
    defaultTeamId,
  );

  const deleteFlow = useChatDeleteFlow({
    appStore,
    sessionStore,
    messageStore,
    displayAgents,
    displayTeams,
    displaySessions,
    defaultAgentId,
    selectTeam: entityNav.selectTeam,
  });

  const settingsDialog = useChatSettingsDialog(appStore, displayAgents, displayTeams);
  const { settingsOpen, settingsMode, settingsId, editName, onSaveSettings: saveSettingsDialog } = settingsDialog;

  const traceAndArtifacts = useChatTraceDialog(toRef(sessionStore, 'entityKind'), displaySessions);
  const {
    traceOpen,
    traceSessionId,
    traceSessionTitle,
    traceInitialTab,
    traceStreamDeps,
    openSessionTrace,
    timeline: traceTimeline,
    timelineLoading: traceTimelineLoading,
    timelineError: traceTimelineError,
    reloadTimeline: reloadTraceTimeline,
  } = traceAndArtifacts;

  const {
    sessionArtifacts,
    sessionArtifactsLoading,
    sessionArtifactsTotal,
    sessionArtifactsError,
    sessionArtifactsLoadingMore,
    sessionArtifactsHasMore,
    reloadSessionArtifacts,
    loadMoreSessionArtifacts,
    artifactsDrawerOpen,
    openArtifactsDrawer,
    goArtifactsPage,
    onArtifactDeleted: removeArtifactFromList,
  } = useChatSessionArtifacts(sessionIdForArtifacts);

  watch(
    () => runStatus.value,
    (next, prev) => {
      const wasActive = prev === 'running' || prev === 'pending';
      const isNowDone = next === 'idle' || next === 'completed' || next === 'failed';
      if (wasActive && isNowDone && sessionIdForArtifacts.value) {
        void reloadSessionArtifacts();
      }
    },
  );

  function onArtifactDeleted(id: string) {
    removeArtifactFromList(id);
    const sid = selectedSessionForUi.value?.id;
    if (!sid) return;
    const msgs = messageStore.getMessages(sid);
    const updated = msgs.map((m) => {
      if (m.attachments) {
        const filtered = m.attachments.filter((a) => a.id !== id);
        if (filtered.length === m.attachments.length) return m;
        return { ...m, attachments: filtered.length > 0 ? filtered : undefined };
      }
      if (!m.options_json) return m;
      try {
        const opts = JSON.parse(m.options_json);
        if (!Array.isArray(opts.attachments)) return m;
        const filtered = opts.attachments.filter((a: Record<string, unknown>) => a.id !== id);
        if (filtered.length === opts.attachments.length) return m;
        opts.attachments = filtered;
        return { ...m, options_json: JSON.stringify(opts) };
      } catch {
        return m;
      }
    });
    messageStore.setMessages(sid, updated);
  }

  const composerActions = useChatComposerActions({
    sessionStore,
    messageStore,
    runtimeStore,
    streamManager,
    sender,
    runStatus,
    forceSetRunStatus,
    selectedSessionId: computed(() => selectedSessionForUi.value?.id),
    notify: (opts) => $q.notify(opts),
    t,
    inputText,
    selectedSkillSlugs,
    attachments,
  });

  const isRunnerActive = computed(
    () => runStatus.value === 'running' || runStatus.value === 'pending' || sender.sending.value,
  );

  // Refresh artifacts & background jobs when run transitions from an active state
  // to any terminal state (idle / completed / failed / cancelled).
  watch(runStatus, (newVal, oldVal) => {
    const wasActive =
      oldVal === 'running' ||
      oldVal === 'pending' ||
      oldVal === 'awaiting_user' ||
      oldVal === 'sync' ||
      oldVal === 'durable';
    const isTerminal = newVal === 'idle' || newVal === 'completed' || newVal === 'failed' || newVal === 'cancelled';
    if ((wasActive && isTerminal) || (newVal === 'idle' && oldVal !== 'idle')) {
      void reloadSessionArtifacts();
      jobsRefreshNonce.value += 1;
    }
    // Bugfix P1#4: WS send success path doesn't call markSendingDone() —
    // sending.value stays true after the run ends. Reset sending whenever
    // runStatus reaches a terminal state (idle/completed/failed/cancelled),
    // and clear stranded loading/retry banners (e.g. when a run finished while
    // disconnected and reconciled via REST).
    // awaiting_user is NOT terminal — the user still needs to reply.
    if (isTerminal) {
      if (sender.sending.value) {
        sender.markSendingDone();
      }
      contextualLoading.clearMessage();
      const activeSid = selectedSessionForUi.value?.id;
      if (activeSid) {
        useLlmRetryStore().clearTransient(activeSid);
      }
    }
  });

  // ── Long-running stall detection (extracted composable) ──
  // When run is in 'running' status but no events arrive for 5 minutes,
  // prompts "seems stuck, stop?". The composable wraps sender.touchRunActivity
  // to reset the timer on every run activity event.
  const { clearStallNotifyTimer } = useChatStallWatchdog({ runStatus, sender, stopStreaming });

  const sessionRevision = computed(() => {
    const sid = selectedSessionForUi.value?.id;
    if (!sid) return null;
    return messageStore.sessionRevisionBySession[sid] ?? 0;
  });

  async function submitA2UIUserAction(payload: A2UIUserActionPayload) {
    if (sessionStore.entityKind !== 'agent') {
      $q.notify({ type: 'warning', message: 'A2UI 交互仅支持 Agent 会话' });
      return;
    }
    if (!appStore.selectedAgent?.id) return;
    await sender.sendAgentUserContent(formatUserActionMessage(payload));
  }

  function stopStreaming() {
    const sid = selectedSessionForUi.value?.id;
    if (sid) {
      // Single authoritative cancel over HTTP POST /v1/chat/stop so clicking
      // Stop does not race WS cancel + HTTP stop into RunRegistry's second-
      // Cancel stuck-runner force-delete safety valve.
      void sender.stopStreaming(sid);
      return;
    }
    streamManager.cancelActiveStream();
    void sender.stopStreaming(undefined);
  }

  async function onEnqueueWhileRunning(content: string) {
    const sid = selectedSessionForUi.value?.id;
    if (!sid || !content.trim()) return;
    try {
      const res = await runtimeStore.enqueue(sid, content.trim());
      if (res.accepted) {
        // The separate follow-up editor does not consume the main draft.
        $q.notify({
          type: 'positive',
          message: res.queued
            ? t('chat.enqueueQueued', 'Message queued for after the current run')
            : t('chat.enqueueAccepted', 'Message will be injected at the next tool boundary'),
        });
        await refreshPendingMessages();
        return;
      }
      $q.notify({ type: 'warning', message: t('chat.enqueueRejected', 'Could not enqueue message') });
    } catch (err) {
      if (isChatRunEndedError(err)) {
        // Active run finished while submitting from the follow-up box; dispatch
        // directly as a normal turn so the user's message is not dropped.
        if (selectedSessionForUi.value?.id !== sid) return;
        forceSetRunStatus('idle');
        const trimmed = content.trim();
        if (sessionStore.entityKind === 'team') {
          await sender.sendTeamMessage(trimmed, undefined, { forceNewTurn: true });
        } else {
          await sender.sendAgentUserContent(trimmed, undefined, { forceNewTurn: true });
        }
        return;
      }
      if (isChatQueueFullError(err)) {
        $q.notify({
          type: 'warning',
          message: t('chat.enqueueQueueFull', '排队消息已满，请稍后再试'),
        });
        return;
      }
      $q.notify({
        type: 'negative',
        message: err instanceof Error ? err.message : t('chat.enqueueRejected', 'Could not enqueue message'),
      });
    }
  }

  async function openSettings(kind: Parameters<typeof entityNav.openSettings>[0], id: string) {
    if (kind === 'agent' || kind === 'team') {
      await entityNav.openSettings(kind, id);
      return;
    }
    settingsMode.value = kind;
    settingsId.value = id;
    const team = displayTeams.value.find((item) => item.id === id);
    if (team) editName.value = team.display_name;
    settingsOpen.value = true;
  }

  async function onSaveSettings() {
    await saveSettingsDialog(entityNav.updateTeam);
  }

  function openSessionEvents() {
    traceAndArtifacts.openSessionEvents(selectedSessionForUi.value?.id);
  }

  // M74 听写模式：麦克风按钮 → /v1/voice(mode=dictation) → ASR 终稿填入输入框。
  // 不建 Chat Turn、不触发 TTS（服务端语义）；手动编辑后由用户自行发送。
  const voiceDictation = useVoiceDictation({
    sessionId: () => selectedSessionForUi.value?.id ?? null,
    onFinalText: (text) => {
      inputText.value = joinDictationText(inputText.value, text);
    },
    onError: (err) => {
      const key =
        err.code === 'NO_SESSION'
          ? 'companion.voiceNoSession'
          : err.code === 'MIC_UNAVAILABLE'
            ? 'companion.micUnavailable'
            : err.code === 'VOICE_CHANNEL_CLOSED'
              ? 'companion.voiceChannelClosed'
              : 'chat.voiceDictationError';
      $q.notify({ type: 'warning', message: t(key) });
    },
  });
  // 会话切换时停止听写，避免终稿写入新会话的草稿。
  watch(
    () => selectedSessionForUi.value?.id,
    () => voiceDictation.stop(),
  );

  function onVoiceClick() {
    void voiceDictation.toggle();
  }

  function onPasteUnsupported() {
    $q.notify({ type: 'warning', message: t('chat.clipboardFileUnsupported', '当前模型不支持此类型的文件粘贴') });
  }

  // 会话动作流（手动压缩 / HITL 确认+授权 / 澄清提交 / 中断任务恢复）收口于 composable；
  // 本编排器仅在 session 分组透传。
  const { onCompactSession, onConfirmActivity, onConfirmActivityGrant, onSubmitClarification, resumeTask } =
    useChatConfirmFlows({ selectedSessionForUi, streamManager });

  /**
   * P3-4: ErrorBlock inline action handlers.
   *
   * ErrorBlock emits typed actions based on the resolved `errorCode`. The
   * handlers below wire those actions to existing composer/session methods
   * or surface a guidance notification when no direct action is available.
   *
   * The `event` payload carries the original `ErrorEvent` (message + errorCode)
   * so handlers can log diagnostics or correlate with the failed turn.
   */

  /** Retry: retry the v2 task owning the failed step, or fall back to failed pending-user message. */
  async function onErrorRetry(step?: Step) {
    const sid = selectedSessionForUi.value?.id;
    if (!sid) return;
    if (step) {
      const taskId = step.TaskID || (step.TurnID ? activityStore.turns.get(step.TurnID)?.TaskID : undefined);
      const task = taskId ? activityStore.tasks.get(taskId) : undefined;
      if (task?.UserMessage?.trim()) {
        const wasActive = runStatus.value === 'running' || runStatus.value === 'pending';
        if (wasActive) {
          // Single authoritative cancel over HTTP POST /v1/chat/stop.
          await sender.stopStreaming(sid);
          if (selectedSessionForUi.value?.id !== sid) return;
          forceSetRunStatus('idle');
        }
        const entityKind = sessionStore.entityKind;
        const sendOpts = wasActive ? { forceNewTurn: true } : undefined;
        if (entityKind === 'team') {
          await sender.sendTeamMessage(task.UserMessage, undefined, sendOpts);
        } else {
          await sender.sendAgentUserContent(task.UserMessage, undefined, sendOpts);
        }
        return;
      }
    }
    const failed = pendingMessages.value.find((m) => m.id.startsWith('pending-user-') && m.status === 'failed');
    if (failed) {
      await sender.retryFailedMessage(failed.id);
    } else {
      $q.notify({ type: 'info', message: t('chat.errorBlock.retryNoTarget') });
    }
  }

  /** Switch model: prompt the user to switch model via the header provider selector. */
  function onErrorSwitchModel() {
    $q.notify({ type: 'info', message: t('chat.errorBlock.switchModelHint', '请在顶部切换到其他模型后重试') });
  }

  /** Rephrase: focus the composer so the user can edit and re-send. */
  function onErrorRephrase() {
    $q.notify({ type: 'info', message: t('chat.errorBlock.rephraseHint') });
  }

  /** Check config: open the agent settings dialog. */
  function onErrorCheckConfig() {
    const agent = appStore.selectedAgent;
    if (agent) {
      void openSettings('agent', agent.id);
    } else {
      $q.notify({ type: 'warning', message: t('chat.errorBlock.checkConfigHint') });
    }
  }

  /** Remove attachment: notify the user to remove the offending attachment. */
  function onErrorRemoveAttachment() {
    $q.notify({ type: 'info', message: t('chat.errorBlock.removeAttachmentHint') });
  }

  // --- Compress status polling (extracted composable) ---
  // Polls every 5s while compression is in progress; auto-stops after the
  // status stays 'normal' for a 10s cooldown to avoid idle network spin.
  const { compressStatus, startCompressPolling, stopCompressPolling } = useChatCompressPolling({
    selectedSessionId: () => selectedSessionForUi.value?.id,
  });

  let visibleRefreshTimer: ReturnType<typeof setTimeout> | null = null;
  let viewLoadGeneration = 0;

  async function bindSessionView(sessionId: string, replace = true, streamKind?: 'chat' | 'team') {
    const generation = ++viewLoadGeneration;
    if (streamKind === 'team' || (!streamKind && sessionStore.entityKind === 'team')) {
      streamManager.ensureTeamStream(sessionId);
    } else {
      streamManager.ensureChatStream(sessionId);
    }
    sessionLoading.value = true;
    try {
      if (replace) clearChatMarkdownCache();

      // B-06: hydrate Activity v2 via REST authoritative snapshot.
      // WS last_event_id drives critical outbox replay on connect; reconnect
      // also calls fetchSessionHistory via onReconnectHydrate.
      const v2Promise = activityStore.fetchSessionHistory(sessionId).catch((e) => {
        console.warn('[chat] v2 history fetch failed', e);
      });
      await messageStore.loadMessages(replace ? { sessionId, replace: true } : { sessionId });
      await v2Promise;
    } catch (err) {
      if (generation !== viewLoadGeneration) return;
      $q.notify({
        type: 'negative',
        message: err instanceof Error ? err.message : t('chat.loadMessagesFailed'),
      });
    } finally {
      if (generation === viewLoadGeneration) sessionLoading.value = false;
    }
  }

  watch(
    () => selectedSessionForUi.value?.id,
    (sid, prevSid) => {
      // 会话切换：已选 skill 不跨会话保留
      if (prevSid && sid !== prevSid && selectedSkillSlugs.value.length) {
        $q.notify({ type: 'info', message: t('taskWorkspace.skillsCleared') });
      }
      selectedSkillSlugs.value = [];
      if (!sid) {
        viewLoadGeneration++;
        sessionLoading.value = false;
        onSessionSwitch(undefined);
        isAwaitingUser.value = false;
        awaitingRunId.value = '';
        clearAwaitMeta();
        contextualLoading.clearMessage();
        sessionStore.resetCompressStatus();
        stopCompressPolling();
        sender.markSendingDone();
        sender.clearFailedPendingForSession(prevSid);
        return;
      }
      onSessionSwitch(sid);
      sessionStore.resetCompressStatus();
      stopCompressPolling();
      startCompressPolling();
      if (sid !== prevSid) {
        isAwaitingUser.value = false;
        awaitingRunId.value = '';
        clearAwaitMeta();
        contextualLoading.clearMessage();
        sender.clearFailedPendingForSession(prevSid);
        // Bugfix P1#5: previous run's sending state must not leak into the
        // newly-selected session. onSessionSwitch only resets runStatus via
        // HTTP hydrate (delayed); sending.value is left untouched, leaving
        // the composer stuck in "stop" mode for the new session.
        sender.markSendingDone();
        void bindSessionView(sid, true);
        // Phase B-2: preload session tree for sidebar.
        void sessionTree.loadTreeFor(sid).catch(() => {
          /* swallow; sidebar shows error state */
        });
      }
    },
    { immediate: true },
  );

  // Phase B-3: Resolve spirit panel-mode → target session id and bind it.
  // - spirit mode: target = selectedSessionForUi.id
  // - team mode:   target = activeTeam.teamSessionId
  // - member mode: resolve via sessionTree.findMemberSessionId
  watch(
    () => spiritStore.activePanelMode,
    async (mode) => {
      const spiritSessionId = selectedSessionForUi.value?.id ?? null;
      const teamSessionId = spiritStore.activeTeam?.teamSessionId ?? null;
      const activeMemberAgentKey = (() => {
        const memberId = spiritStore.activeMemberId;
        if (!memberId) return null;
        return spiritStore.activeTeam?.members.find((m) => m.agentId === memberId)?.agentKey ?? null;
      })();
      // For member mode, ensure the tree is loaded before resolving.
      if (mode === 'member' && spiritSessionId && activeMemberAgentKey) {
        await sessionTree.loadTreeFor(spiritSessionId);
      }
      const targetSessionId = resolvePanelSessionId({
        mode,
        spiritSessionId,
        activeTeamSessionId: teamSessionId,
        activeMemberAgentKey,
        findMemberSessionId: sessionTree.findMemberSessionId,
      });
      if (targetSessionId) {
        const streamKind: 'chat' | 'team' = mode === 'team' ? 'team' : 'chat';
        void bindSessionView(targetSessionId, true, streamKind);
      }
    },
  );

  // Phase B-3: When user switches to a different member while already in
  // member mode (activePanelMode stays 'member' but activeMemberId changes).
  watch(
    () => spiritStore.activeMemberId,
    async (memberId) => {
      if (spiritStore.activePanelMode !== 'member' || !memberId) return;
      const spiritSessionId = selectedSessionForUi.value?.id ?? null;
      const agentKey = spiritStore.activeTeam?.members.find((m) => m.agentId === memberId)?.agentKey ?? null;
      if (!spiritSessionId || !agentKey) return;
      await sessionTree.loadTreeFor(spiritSessionId);
      const teamSessionId = spiritStore.activeTeam?.teamSessionId ?? null;
      const memberSessionId = sessionTree.findMemberSessionId(spiritSessionId, agentKey, teamSessionId);
      if (memberSessionId) {
        void bindSessionView(memberSessionId, true, 'chat');
      }
    },
  );

  function onPageVisible() {
    if (document.visibilityState !== 'visible') return;
    const sid = selectedSessionForUi.value?.id;
    if (!sid) return;
    const meta = parseChannelSessionMeta(
      selectedSessionForUi.value?.metadata_json ?? sessionStore.selectedSession?.metadata_json,
    );
    if (!meta) return;
    if (visibleRefreshTimer) clearTimeout(visibleRefreshTimer);
    visibleRefreshTimer = setTimeout(() => {
      visibleRefreshTimer = null;
      void bindSessionView(sid, false);
    }, 600);
  }

  onUnmounted(() => {
    if (visibleRefreshTimer) clearTimeout(visibleRefreshTimer);
    clearStallNotifyTimer();
    stopCompressPolling();
    document.removeEventListener('visibilitychange', onPageVisible);
    streamManager.disconnectAll();
  });

  async function initializeWorkspace() {
    if (coreLoading.value || coreReady.value) return;
    coreLoading.value = true;
    coreLoadError.value = '';
    try {
      await Promise.all([loadChatOptions(), appStore.loadAgents()]);
    } catch {
      coreLoadError.value = t('uiSystem.chatLoadFailed');
      return;
    } finally {
      coreLoading.value = false;
    }

    const defaultAgent = appStore.agents.find((a) => a.agent_key === SPIRIT_AGENT_KEY) || appStore.agents[0];
    defaultAgentId.value = defaultAgent?.id ?? null;
    displayAgents.value = loadAgentOrder(appStore.agents, defaultAgentId.value);
    coreReady.value = true;

    // Explicitly select the default agent to ensure full initialization
    // (load sessions, set URL, hydrate session, etc.). The watch on
    // selectedAgentId only loads sessions but skips URL sync and hydration.
    const routeSession = typeof route.query.session === 'string' ? route.query.session.trim() : '';
    const routeAgent = typeof route.query.agent === 'string' ? route.query.agent.trim() : '';
    if (routeSession) {
      void entityNav.focusSessionById(routeSession, routeAgent);
    } else if (appStore.selectedAgent) {
      void entityNav.selectAgent(appStore.selectedAgent, { sessionId: routeSession || undefined });
    }

    void Promise.all([entityNav.loadTaxonomyTree(), entityNav.loadTeams()])
      .then(() => {
        displayTeams.value = loadTeamOrder([...displayTeams.value], defaultTeamId.value);
        const routeTeamID = typeof route.query.team === 'string' ? route.query.team : '';
        const routeTeam = routeTeamID ? displayTeams.value.find((team) => team.id === routeTeamID) : undefined;
        if (routeTeam && !routeSession) {
          void entityNav.selectTeam(routeTeam);
        } else if (!appStore.agents[0] && displayTeams.value[0]) {
          void entityNav.selectTeam(displayTeams.value[0]!);
        }
      })
      .catch((error: unknown) => {
        console.warn('Workspace navigation could not be loaded', error);
      });
  }

  onMounted(() => {
    document.addEventListener('visibilitychange', onPageVisible);
    void initializeWorkspace();
  });

  watch([() => route.query.session, () => route.query.agent, () => route.query.team], ([sid]) => {
    if (focusCoordinator.isRouteSessionWatchSuppressed()) return;
    if (typeof sid !== 'string' || !sid.trim()) return;
    const routeAgent = typeof route.query.agent === 'string' ? route.query.agent.trim() : '';
    void entityNav.focusSessionById(sid.trim(), routeAgent || undefined);
  });

  return {
    coreReady,
    coreLoading,
    coreLoadError,
    initializeWorkspace,
    fileRef,
    layout: reactive({
      t,
      isDark,
      leftOpen,
      rightOpen,
      search,
    }),
    entity: reactive({
      store: appStore,
      selectedEntityKind: computed(() => sessionStore.entityKind),
      selectedTeamId: computed(() => sessionStore.selectedTeamId),
      displayAgents,
      displayTeams,
      taxonomyTree: entityNav.taxonomyTree,
      activePlannerKind,
      onEndAgent,
      onEndTeam,
      onGroupReorder,
      selectAgent: entityNav.selectAgent,
      selectTeam: entityNav.selectTeam,
      openSettings,
      openDelete: deleteFlow.openDelete,
    }),
    session: reactive({
      displaySessions,
      inboxSessions: conversationStore.inboxSessions,
      sessionListTotal: computed(() => sessionStore.sessionsTotal),
      sessionListHasMore: computed(() => sessionStore.sessionsHasMore),
      sessionListLoading: computed(() => sessionStore.sessionsLoading),
      sessionListLoadingMore: computed(() => sessionStore.sessionsLoadingMore),
      sessionListKeyword: computed(() => sessionStore.sessionListKeyword),
      onSessionListLoadMore: () => {
        void sessionStore.loadMoreAgentSessions();
      },
      onSessionListSearch: (keyword: string) => {
        void sessionStore.searchAgentSessions(keyword);
      },
      selectedSessionForUi,
      navigationLoading: entityNav.navigationLoading,
      navigationError: entityNav.navigationError,
      composerUsageSnapshot,
      contextBreakdown,
      displayMessages,
      sessionRevision,
      // 还没选会话时没有连接可言：返回 undefined，界面不报「连接已断开」
      wsConnected: computed(() => {
        const sid = selectedSessionForUi.value?.id;
        return sid ? runtimeStore.isWsConnected(sid) : undefined;
      }),
      wsReplaying: streamManager.wsReplaying,
      reconnectError: streamManager.reconnectError,
      retryReconnect: streamManager.retryReconnect,
      spiritLoadingMessage: contextualLoading.loadingMessage,
      spiritPulseStates: statusPulse.pulseStates,
      spiritOnTeamStatusChanged: statusPulse.onTeamStatusChanged,
      jobsRefreshNonce,
      inboundHydrateError,
      sessionLoading,
      focusTurnId,
      focusSessionTurn,
      clearFocusTurn,
      reasoningSidebarOpen: reasoningSidebar.open,
      reasoningSidebarActive: reasoningSidebar.activeReasoning,
      toggleReasoningSidebar: reasoningSidebar.toggle,
      pinReasoningMessage: reasoningSidebar.pinMessage,
      unpinReasoning: reasoningSidebar.unpin,
      sessionArtifacts,
      sessionArtifactsLoading,
      sessionArtifactsTotal,
      sessionArtifactsError,
      sessionArtifactsLoadingMore,
      sessionArtifactsHasMore,
      reloadSessionArtifacts,
      loadMoreSessionArtifacts,
      artifactsDrawerOpen,
      openArtifactsDrawer,
      goArtifactsPage,
      fileSupported,
      fileAccept,
      onArtifactDeleted,
      downloadArtifact: async (meta: import('../../artifact/types').ArtifactMeta) => {
        try {
          const artifactStore = useArtifactStore();
          const signed = await artifactStore.signDownload(meta.id, meta.version);
          window.open(artifactStore.artifactDownloadHref(signed.url), '_blank', 'noopener,noreferrer');
        } catch {
          $q.notify({ type: 'negative', message: t('chat.attachmentDownloadFailed') });
        }
      },
      onSelectSession: entityNav.onSelectSession,
      onRenameSession: entityNav.onRenameSession,
      onTogglePinSession: entityNav.onTogglePinSession,
      favoriteIds: computed(() => favoriteSessionIDs.value),
      onToggleFavorite: (id: string) => {
        toggleFavoriteSession(id);
      },
      onRestoreSession: entityNav.onRestoreSession,
      onArchiveSession: entityNav.onArchiveSession,
      onSessionDetail: entityNav.onSessionDetail,
      onNewSession: entityNav.onNewSession,
      onForkSessionTurn: entityNav.onForkSessionTurn,
      openSessionTrace,
      openSessionEvents,
      compactSessionAction: sessionStore.compactSessionAction,
      onCompactSession,
      onConfirmActivity,
      onConfirmActivityGrant,
      onSubmitClarification,
      resumeTask,
      compressStatus,
      activityStore,
      v2Tasks: computed(() => activityStore.getSessionTasks(selectedSessionForUi.value?.id ?? '')),
      sessionTree,
    }),
    composer: reactive({
      inputText,
      dialogMode,
      modelProvider,
      thinkingEffort,
      modeOpts,
      provOpts,
      attachments,
      selectedSkillSlugs,
      draftSaveFailed: computed(() => draftStore.saveFailed),
      toggleSkill,
      clearSkills,
      sending: sender.sending,
      submitting: sender.submitting,
      inputDisabled: sender.inputDisabled,
      pendingMessages,
      isAwaitingUser,
      runStatus,
      runMeta,
      isRunnerActive,
      onEnqueueWhileRunning,
      awaitKind,
      awaitToolKey,
      submitAwaitingReply: sender.submitAwaitingReply,
      submitToolConfirm: sender.submitToolConfirm,
      onSend: composerActions.onSend,
      submitA2UIUserAction,
      onModeChange,
      onProviderChange,
      onThinkingEffortChange,
      stopStreaming,
      pickFile,
      onFileChange,
      uploadFile,
      replaceAttachment,
      removeAttachment,
      onCancelPending,
      onInterruptPending,
      onUpdatePending,
      onVoiceClick,
      dictating: voiceDictation.dictating,
      dictationPartial: voiceDictation.partial,
      onMessageFeedback,
      retryFailedMessage: sender.retryFailedMessage,
      dismissFailedMessage: composerActions.dismissFailedMessage,
      regenerateMessage: composerActions.regenerateMessage,
      regenerateV2Task: composerActions.regenerateV2Task,
      cancelBackgroundJob: composerActions.cancelBackgroundJob,
      onPasteUnsupported,
    }),
    // P1-1: 对话→评估用例对话框（页面模板渲染 AddEvalCaseDialog 并接线 @add-to-eval）。
    evalCase: reactive({
      open: addToEval.open,
      submitting: addToEval.submitting,
      datasetsLoading: addToEval.datasetsLoading,
      datasetOptions: addToEval.datasetOptions,
      mode: addToEval.mode,
      datasetId: addToEval.datasetId,
      newDatasetName: addToEval.newDatasetName,
      input: addToEval.input,
      expectedOutput: addToEval.expectedOutput,
      // P3-2: 必须暴露 rubric，否则对话框录入的评分标准到不了 submit。
      rubric: addToEval.rubric,
      openFromTask: openAddToEvalCase,
      submit: addToEval.submit,
    }),
    dialogs: useChatDialogs({
      deleteFlow,
      settingsDialog,
      traceOpen,
      traceSessionId,
      traceSessionTitle,
      traceInitialTab,
      traceStreamDeps,
      timeline: traceTimeline,
      timelineLoading: traceTimelineLoading,
      timelineError: traceTimelineError,
      reloadTimeline: reloadTraceTimeline,
      selectedProviderModel,
      fileSupported,
      onSaveSettings,
    }),
    errorBlock: reactive({
      onErrorRetry,
      onErrorSwitchModel,
      onErrorRephrase,
      onErrorCheckConfig,
      onErrorRemoveAttachment,
    }),
  };
}
