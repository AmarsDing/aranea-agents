<template>
  <q-card flat bordered class="col column no-wrap chat-mid-card">
    <!-- Breadcrumb navigation for team/member modes -->
    <div
      v-if="panelMode === 'team' || panelMode === 'member'"
      class="row items-center q-px-md q-py-xs spirit-breadcrumb"
    >
      <q-btn
        flat
        dense
        no-caps
        icon="auto_awesome"
        :label="t('chat.spiritLabel')"
        color="accent"
        class="spirit-breadcrumb__item"
        @click="emit('return-to-spirit')"
      />
      <template v-if="spiritTeam">
        <q-icon name="chevron_right" size="16px" class="spirit-breadcrumb__sep" />
        <q-btn
          v-if="panelMode === 'member'"
          flat
          dense
          no-caps
          :label="spiritTeam.teamName"
          color="accent"
          class="spirit-breadcrumb__item"
          @click="emit('return-to-team')"
        />
        <span v-else class="text-body2 ellipsis spirit-breadcrumb__current">{{ spiritTeam.teamName }}</span>
      </template>
      <template v-if="panelMode === 'member' && activeMember">
        <q-icon name="chevron_right" size="16px" class="spirit-breadcrumb__sep" />
        <span class="text-body2 ellipsis spirit-breadcrumb__current">{{ activeMember.displayName }}</span>
      </template>
    </div>

    <!-- 顶栏：仅在运行中、同步异常/加载或打开推理侧栏时展示；不再显示「等待用户」文字及产物/会话事件图标 -->
    <div v-if="showMessageHeader" class="chat-message-header">
      <ChatRunnerStatus
        v-if="showActiveRunnerStatus"
        :status="runStatus!"
        :agent-name="runAgentName"
        :started-at="runStartedAt"
        :event-count="runEventCount"
        @cancel="emit('stop')"
      />
      <div
        v-if="reconnectError || wsConnected === false"
        class="chat-sync-pill"
        :class="reconnectError ? 'chat-sync-pill--warn' : 'chat-sync-pill--offline'"
        role="status"
        aria-live="polite"
      >
        <span class="chat-sync-pill__dot" aria-hidden="true" />
        <q-icon :name="reconnectError ? 'sync_problem' : 'cloud_off'" size="14px" aria-hidden="true" />
        <span class="chat-sync-pill__text">
          {{ t(reconnectError ? 'taskWorkspace.reconnectFailedShort' : 'taskWorkspace.disconnectedShort') }}
        </span>
        <q-tooltip :delay="200">
          {{ t(reconnectError ? 'taskWorkspace.reconnectFailed' : 'taskWorkspace.disconnected') }}
        </q-tooltip>
        <button type="button" class="chat-sync-pill__act" @click="emit('retry-sync')">
          <q-icon name="refresh" size="13px" aria-hidden="true" />
          <span>{{ t('taskWorkspace.retrySyncShort') }}</span>
        </button>
      </div>
      <div v-else-if="wsReplaying || sessionLoading" class="chat-sync-pill chat-sync-pill--syncing" role="status">
        <q-spinner-dots size="12px" />
        <span class="chat-sync-pill__text">
          {{ wsReplaying ? t('chat.wsReplaying', '正在同步…') : t('chat.sessionLoading', '正在加载…') }}
        </span>
      </div>
      <span class="chat-message-header__gap" />
      <q-btn
        v-if="reasoningSidebarActive"
        flat
        round
        dense
        size="sm"
        :icon="reasoningSidebarOpen ? 'psychology' : 'psychology_alt'"
        :color="reasoningSidebarOpen ? 'primary' : undefined"
        :aria-label="t('chat.thinkingPanel')"
        @click="emit('toggle-reasoning-sidebar')"
      >
        <q-tooltip>{{ t('chat.thinkingPanel') }}</q-tooltip>
      </q-btn>
    </div>
    <ChatTeamMemberStrip v-if="isTeamSession" :members="teamMemberLanes" />
    <div
      v-if="spiritLoadingMessage && (isTeamSession || Boolean(spiritTeam)) && (!panelMode || panelMode === 'spirit')"
      class="contextual-loading-bar q-mx-md q-mt-sm"
      :style="{ borderLeftColor: spiritLoadingMessage.color }"
    >
      <div class="row items-center no-wrap q-gutter-xs">
        <q-icon :name="spiritLoadingMessage.icon" :color="spiritLoadingMessage.color" size="16px" />
        <span class="text-caption">{{ spiritLoadingMessage.text }}</span>
      </div>
    </div>
    <div class="col row no-wrap chat-messages-area">
      <div class="col column no-wrap chat-messages-main">
        <template v-if="isChatView">
          <TodoKanbanBoard
            v-if="(showToolCalls ?? true) && (!panelMode || panelMode === 'spirit')"
            :board-state="todoBoardState"
          />
          <ChatMessageList
            ref="messageListRef"
            :session-key="sessionKey"
            :messages="props.messages"
            :pending-messages="props.pendingMessages ?? []"
            :is-dark="props.isDark"
            :is-team-session="props.isTeamSession"
            :planner-kind="props.plannerKind"
            :reasoning-sidebar-open="props.reasoningSidebarOpen"
            :session-id="props.sessionId"
            :agent-map="props.agentMap"
            :run-status="props.runStatus"
            @messages-click="handleMessagesClick"
            @scroll="onMessagesScrollWrapped"
            @a2ui-user-action="(p) => emit('a2ui-user-action', p)"
            @feedback="(p) => emit('feedback', p)"
            @regenerate="(msg) => emit('regenerate', msg)"
            @regenerate-v2="(task) => emit('regenerate-v2', task)"
            @add-to-eval="(task) => emit('add-to-eval', task)"
            @resume-task="(task) => emit('resume-task', task)"
            @retry="(id) => emit('retry', id)"
            @dismiss-failed="(id) => emit('dismiss-failed', id)"
            @attachment-deleted="(id) => emit('attachment-deleted', id)"
            @pin-reasoning-message="(id) => emit('pin-reasoning-message', id)"
            @cancel-pending="(id) => emit('cancel-pending', id)"
            @interrupt-pending="(id) => emit('interrupt-pending', id)"
            @update-pending="(id, content) => emit('update-pending', id, content)"
            @confirm="(id, approved) => emit('confirm-activity', id, approved)"
            @confirm-step="(p) => emit('confirm-activity-grant', p)"
            @fork-turn="(t) => emit('fork-turn', t)"
            @submit-clarification="(p) => emit('submit-clarification', p)"
            @error-retry="(e) => emit('error-retry', e)"
            @error-switch-model="(e) => emit('error-switch-model', e)"
            @error-rephrase="(e) => emit('error-rephrase', e)"
            @error-check-config="(e) => emit('error-check-config', e)"
            @error-remove-attachment="(e) => emit('error-remove-attachment', e)"
            @error-relogin="(e) => emit('error-relogin', e)"
            @expand-member="(p) => emit('expand-member', p)"
            @enter-session="(sid) => emit('enter-session', sid)"
            @cancel-team="(teamId) => emit('cancel-team', teamId)"
            @pause-team="(teamId) => emit('pause-team', teamId)"
            @unpause-team="(teamId) => emit('unpause-team', teamId)"
            @inject-team="(p: { teamId: string; message: string }) => emit('inject-team', p)"
            @cancel-agent="(sessionId) => emit('cancel-agent', sessionId)"
            @retry-agent="(sessionId) => emit('retry-agent', sessionId)"
            @pause-agent="(sessionId) => emit('pause-agent', sessionId)"
            @resume-agent="(sessionId) => emit('resume-agent', sessionId)"
            @inject-agent="(p: { sessionId: string; message: string }) => emit('inject-agent', p)"
            @expand="(ids: string[]) => emit('expand', ids)"
          />

          <!-- 回到最新：浮在输入框上方，出现 / 消失不挤动消息 -->
          <div v-if="!following" class="chat-jump">
            <q-btn
              unelevated
              dense
              no-caps
              rounded
              icon="arrow_downward"
              :label="t(hasNewContent ? 'taskWorkspace.newContent' : 'taskWorkspace.backToLatest')"
              @click="jumpToLatest"
            />
          </div>
        </template>

        <!-- Observe mode: ComfyUI-style observation canvas replaces message list -->
        <ObservationPanel
          v-else
          class="col"
          :session-id="sessionId ?? ''"
          :spirit-session-id="sessionId ?? ''"
          :is-dark="isDark"
          :ws-connected="wsConnected"
        />

        <ChatComposer
          v-if="(!panelMode || panelMode === 'spirit') && (composerVisible ?? true)"
          :model-value="modelValue"
          :attachments="attachments"
          :dialog-mode="dialogMode"
          :model-provider="modelProvider"
          :thinking-effort="thinkingEffort"
          :permission-mode="permissionMode"
          :mode-options="modeOptions"
          :provider-options="providerOptions"
          :context-ratio="contextRatio"
          :context-status="contextStatus"
          :is-dark="isDark"
          :sending="sending"
          :submit-pending="submitPending"
          :input-disabled="inputDisabled"
          :is-runner-active="isRunnerActive"
          :show-enqueue="showEnqueue"
          :session-id="sessionId"
          :file-supported="fileSupported"
          :file-accept="fileAccept"
          :dictating="dictating"
          :dictation-partial="dictationPartial"
          :skill-catalog="skillCatalog"
          :selected-skill-slugs="selectedSkillSlugs"
          :workspace-mode="workspaceMode"
          :draft-save-failed="draftSaveFailed"
          :dispatch-target="dispatchTarget"
          :current-owner="currentOwner"
          :dispatch-busy="dispatchBusy"
          @update:dispatch-target="(v: ComposerTarget) => emit('update:dispatchTarget', v)"
          @dispatch="emit('dispatch')"
          @update:model-value="emit('update:modelValue', $event)"
          @update:dialog-mode="emit('update:dialogMode', $event)"
          @update:model-provider="emit('update:modelProvider', $event)"
          @update:thinking-effort="emit('update:thinkingEffort', $event)"
          @update:permission-mode="setPermissionMode"
          @remove-attachment="emit('remove-attachment', $event)"
          @replace-attachment="emit('replace-attachment', $event)"
          @pick-file="emit('pick-file')"
          @voice="emit('voice')"
          @send="handleComposerSend"
          @stop="emit('stop')"
          @enqueue-message="handleComposerEnqueue"
          @paste-file="emit('paste-file', $event)"
          @paste-unsupported="emit('paste-unsupported')"
          @new-session="emit('new-session')"
          @toggle-skill="(slug: string) => emit('toggle-skill', slug)"
          @clear-skills="emit('clear-skills')"
        >
          <template v-if="showInlineTelemetry" #toolbar-telemetry>
            <ChatComposerTelemetry
              :session-id="sessionId"
              :snapshot="effectiveUsageSnapshot"
              :breakdown="contextBreakdown"
              :rows="telemetryRows"
              :activity="telemetryActivity"
              :budget="budget"
              :subscription="subscription"
              :budget-loading="budgetLoading"
              :budget-error="budgetError"
              :compress-status="compressStatus"
              @budget="loadBudget"
            />
            <button
              v-if="spiritStatusBar"
              type="button"
              class="chat-observe-icon-btn"
              :class="{ 'chat-observe-icon-btn--active': viewMode === 'observe' }"
              :aria-label="viewMode === 'observe' ? t('spirit.backToChat') : t('spirit.observeView')"
              @click="emit('toggle-view')"
            >
              <q-icon :name="viewMode === 'observe' ? 'chat' : 'visibility'" size="15px" aria-hidden="true" />
              <q-tooltip :delay="250">
                {{ viewMode === 'observe' ? t('spirit.backToChat') : t('spirit.observeView') }}
              </q-tooltip>
            </button>
          </template>
        </ChatComposer>
      </div>
      <ChatReasoningDrawer
        :open="Boolean(reasoningSidebarOpen)"
        :active-reasoning="reasoningSidebarActive ?? null"
        :is-dark="isDark"
        @close="emit('close-reasoning-sidebar')"
      />
    </div>
    <SpiritStatusBar
      v-if="showBottomOrchBar && (!panelMode || panelMode === 'spirit')"
      :running-team-count="spiritStatusBar?.runningTeamCount ?? 0"
      :interrupted-team-count="spiritStatusBar?.interruptedTeamCount ?? 0"
      :completed-team-count="spiritStatusBar?.completedTeamCount ?? 0"
      :total-team-count="spiritStatusBar?.totalTeamCount ?? 0"
      :complexity-level="spiritStatusBar?.complexityLevel ?? null"
      :complexity-reason="spiritStatusBar?.complexityReason ?? null"
      :checkpoint-step="spiritStatusBar?.checkpointStep ?? null"
      :dq-score="spiritStatusBar?.dqScore ?? null"
      :view-mode="viewMode ?? 'chat'"
      :composer-visible="composerVisible ?? true"
      @toggle-view="emit('toggle-view')"
      @toggle-composer="emit('toggle-composer')"
      @click-running="emit('status-bar-click-running')"
      @click-interrupted="emit('status-bar-click-interrupted')"
    />
  </q-card>
</template>

<script setup lang="ts">
import { computed, provide, readonly, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import ChatRunnerStatus from './ChatRunnerStatus.vue';
import ChatTeamMemberStrip from './ChatTeamMemberStrip.vue';
import type { TeamMemberLane } from './ChatTeamMemberStrip.vue';
import ChatMessageList from './ChatMessageList.vue';
import type { CurrentConversationOwner } from './ChatComposerTarget.vue';
import ChatComposer from './ChatComposer.vue';
import ChatComposerTelemetry from './ChatComposerTelemetry.vue';
import { useScrollToActivity } from '../../features/chat/composables/useScrollToActivity';
import ChatReasoningDrawer from './ChatReasoningDrawer.vue';
import TodoKanbanBoard from './TodoKanbanBoard.vue';
import SpiritStatusBar from '../spirit/SpiritStatusBar.vue';
import ObservationPanel from './observe/ObservationPanel.vue';
import type { RunStatusValue } from '../../features/chat/types';
import { TOOL_DISPLAY_KEY } from '../../features/chat/types';
import { CHAT_TASK_FILES_KEY } from '../../features/chat/taskFileRefs';
import type { CompressStatus } from '../../features/session/types';
import type { SpiritStatusBarData } from '../../features/spirit/types';

import { useTodoBoard } from '../../features/chat/composables/useTodoBoard';
import { useActivityQueries } from '../../features/chat/composables/useActivityQueries';
import { useChatMessageScroll, useChatCodeCopy } from '../../features/chat/composables/useChatMessageScroll';
import type { A2UIUserActionPayload } from '../../features/chat/a2uiUserAction';
import type { Message, ConfirmStepPayload, SubmitClarificationPayload } from '../../features/chat/types';
import type { PromptBreakdown } from '../../features/chat/contextBreakdown';
import type { ComposerUsageSnapshot } from '../../features/chat/composerUsageMetrics';
import { CHAT_CONTEXT_WINDOW_TOKENS } from '../../features/session/contextMetrics';
import type { ChatProviderOption } from '../../features/chat/composables/useChatProviderOptions';
import { useSessionUsageTelemetry } from '../../features/chat/composables/useSessionUsageTelemetry';
import { useSessionApprovalPosture } from '../../features/chat/composables/useSessionApprovalPosture';
import type { ArtifactMeta } from '../../features/artifact/types';
import type { ChatAttachment } from './types';
import type { ComposerTarget } from '../../features/chat/composerTarget';
import type { SpiritTeam, SpiritMember } from '../../features/spirit/types';
import type { ContextualMessage } from '../../features/chat/composables/useContextualLoadingMessage';
import { EXECUTION_COLLAPSE_CONTROL_KEY } from '../../features/chat/executionCardHelpers';
import type { Step } from '../../features/chat/v2Types';
import type { SkillCatalogEntry } from '../../features/skills/types';

type Option = { label: string; value: string; caption?: string };

const props = withDefaults(
  defineProps<{
    panelMode?: 'spirit' | 'team' | 'member';
    spiritTeam?: SpiritTeam | null;
    activeMember?: SpiritMember | null;
    modelValue: string;
    messages: Message[];
    attachments: ChatAttachment[];
    dialogMode: string;
    modelProvider: string;
    thinkingEffort?: string;
    modeOptions: Option[];
    providerOptions: ChatProviderOption[];
    sessionTitle: string;
    sessionId?: string;
    contextRatio: number;
    contextStatus?: string;
    contextBreakdown?: PromptBreakdown | null;
    usageSnapshot?: ComposerUsageSnapshot | null;
    isDark: boolean;
    sending?: boolean;
    submitPending?: boolean;
    inputDisabled?: boolean;
    isRunnerActive?: boolean;
    wsReplaying?: boolean;
    reconnectError?: boolean;
    sessionLoading?: boolean;
    isTeamSession?: boolean;
    plannerKind?: string;
    pendingMessages?: { id: string; content: string; status: string; created_at: string }[];
    /** P1#1/2: agent key → display name lookup for TeamCard/AgentCard. */
    agentMap?: Map<string, { displayName: string; agentKey: string }>;
    runStatus?: RunStatusValue;
    runAgentName?: string;
    runStartedAt?: string;
    runEventCount?: number;
    showEnqueue?: boolean;
    sessionRevision?: number | null;
    wsConnected?: boolean;
    focusTurnId?: string;
    sessionArtifacts?: ArtifactMeta[];
    sessionArtifactsLoading?: boolean;
    fileSupported?: boolean;
    fileAccept?: string;
    showBackgroundJobs?: boolean;
    agentId?: string;
    jobsRefreshNonce?: number;
    reasoningSidebarOpen?: boolean;
    reasoningSidebarActive?: { messageId: string; reasoning: string; streaming: boolean } | null;
    spiritLoadingMessage?: ContextualMessage | null;
    /** Spirit status bar data. */
    spiritStatusBar?: SpiritStatusBarData | null;
    compressStatus?: CompressStatus;
    showToolCalls?: boolean;
    /** View mode: 'chat' (default) shows message list; 'observe' shows observation canvas. */
    viewMode?: 'chat' | 'observe';
    /** Whether the composer is visible (used in observe mode to toggle input bar). */
    composerVisible?: boolean;
    /** M74 听写中（麦克风录音态 UI）。 */
    dictating?: boolean;
    /** 听写识别中的部分文本（输入框上方实时字幕）。 */
    dictationPartial?: string;
    /** Design 69 Phase 3: agent-visible skill catalog, picked inside the composer. */
    skillCatalog?: SkillCatalogEntry[];
    /** Skill 选择器已选中的 slug 列表（透传给 composer chips 区）。 */
    selectedSkillSlugs?: string[];
    workspaceMode?: boolean;
    draftSaveFailed?: boolean;
    initialScrollTop?: number | null;
    /** 输入框「交给谁」（只在精灵对话里传） */
    dispatchTarget?: ComposerTarget;
    currentOwner?: CurrentConversationOwner | null;
    dispatchBusy?: boolean;
  }>(),
  {
    composerVisible: true,
    dispatchTarget: undefined,
    panelMode: undefined,
    spiritTeam: undefined,
    activeMember: undefined,
    sessionId: undefined,
    thinkingEffort: undefined,
    contextStatus: undefined,
    contextBreakdown: undefined,
    usageSnapshot: undefined,
    plannerKind: undefined,
    pendingMessages: undefined,
    agentMap: undefined,
    runStatus: undefined,
    runAgentName: undefined,
    runStartedAt: undefined,
    runEventCount: undefined,
    sessionRevision: undefined,
    focusTurnId: undefined,
    sessionArtifacts: undefined,
    fileAccept: undefined,
    agentId: undefined,
    jobsRefreshNonce: undefined,
    reasoningSidebarActive: undefined,
    spiritLoadingMessage: undefined,
    spiritStatusBar: undefined,
    compressStatus: undefined,
    viewMode: undefined,
    dictationPartial: undefined,
    skillCatalog: undefined,
    selectedSkillSlugs: undefined,
    initialScrollTop: undefined,
  },
);

const emit = defineEmits<{
  'scroll-position': [top: number | null];
  'retry-sync': [];
  'update:modelValue': [value: string];
  'update:dialogMode': [value: string];
  'update:modelProvider': [value: string];
  'update:thinkingEffort': [value: string];
  'remove-attachment': [id: string];
  'replace-attachment': [payload: { id: string; file: File }];
  'pick-file': [];
  voice: [];
  send: [];
  stop: [];
  'enqueue-message': [content: string];
  'cancel-pending': [pendingId: string];
  'interrupt-pending': [pendingId: string];
  'update-pending': [pendingId: string, content: string];
  'open-events': [];
  'open-artifacts-page': [];
  'paste-file': [file: File];
  'focus-turn': [turnId: string];
  navigate: [route: { name: string; params: Record<string, string> }];
  'focus-turn-cleared': [];
  'a2ui-user-action': [payload: A2UIUserActionPayload];
  feedback: [payload: { task: import('../../features/chat/v2Types').Task; rating: 'positive' | 'negative' }];
  retry: [messageId: string];
  'dismiss-failed': [messageId: string];
  'attachment-deleted': [id: string];
  regenerate: [message: Message];
  'regenerate-v2': [task: import('../../features/chat/v2Types').Task];
  'add-to-eval': [task: import('../../features/chat/v2Types').Task];
  'resume-task': [task: import('../../features/chat/v2Types').Task];
  'fork-turn': [turn: import('../../features/chat/v2Types').Turn];
  'cancel-job': [job: { id: string; source: string }];
  'paste-unsupported': [];
  'new-session': [];
  'toggle-reasoning-sidebar': [];
  'pin-reasoning-message': [messageId: string];
  'close-reasoning-sidebar': [];
  'return-to-spirit': [];
  'return-to-team': [];
  'cancel-team': [teamId: string];
  'toggle-view': [];
  'toggle-composer': [];
  'pause-team': [teamId: string];
  'unpause-team': [teamId: string];
  'inject-team': [payload: { teamId: string; message: string }];
  'cancel-agent': [sessionId: string];
  'retry-agent': [sessionId: string];
  'pause-agent': [sessionId: string];
  'resume-agent': [sessionId: string];
  'inject-agent': [payload: { sessionId: string; message: string }];
  'select-member': [memberId: string];
  'archive-team': [teamId: string];
  'select-spirit-team': [teamId: string];
  compact: [sessionId: string];
  'status-bar-click-running': [];
  'status-bar-click-interrupted': [];
  'toggle-tool-calls': [];
  'confirm-activity': [activityId: string, approved: boolean];
  'confirm-activity-grant': [payload: ConfirmStepPayload];
  'submit-clarification': [payload: SubmitClarificationPayload];
  'error-retry': [step: Step];
  'error-switch-model': [step: Step];
  'error-rephrase': [step: Step];
  'error-check-config': [step: Step];
  'error-remove-attachment': [step: Step];
  'error-relogin': [step: Step];
  'expand-member': [payload: { agentKey: string; agentName?: string; teamId?: string }];
  'enter-session': [sessionId: string];
  // Skill picker: toggle / clear selected skills (composer chips + panel).
  'toggle-skill': [slug: string];
  'clear-skills': [];
  'update:dispatchTarget': [value: ComposerTarget];
  dispatch: [];
  // T5.2/T5.3 / §B.7.2: Forward team-card / agent-card expand events upstream
  // so ChatPage can lazy-load member/child session activities.
  expand: [sessionIds: string[]];
}>();

const { t } = useI18n();
// T5.5: Mobile (<1024px) responsive logic removed — app targets desktop only.
// useQuasar/$q were only used for $q.screen.lt.md (isMobile).
// UnifiedExecutionPanel removed: team progress / DAG / task breakdown now render
// inline within ActivityStream via TeamCard / GraphStageBlock / PlanBlock,
// ordered by activity Timestamp (historical order). This eliminates the dual-data-source
// (spiritStore vs activityTree) refresh-desync issue and aligns with the m59
// design prototype where unified-panel content is generated in conversation order.

const messagesRef = computed(() => props.messages);

/** True when the view is in chat mode (default); false in observe mode. */
const isChatView = computed(() => (props.viewMode ?? 'chat') === 'chat');

const showActiveRunnerStatus = computed(() =>
  Boolean(props.runStatus && ['running', 'pending', 'durable'].includes(props.runStatus)),
);

const showMessageHeader = computed(
  () =>
    showActiveRunnerStatus.value ||
    Boolean(props.reconnectError) ||
    props.wsConnected === false ||
    Boolean(props.wsReplaying) ||
    Boolean(props.sessionLoading) ||
    Boolean(props.reasoningSidebarActive),
);

// ── Team member lanes ──
const teamMemberLanes = computed((): TeamMemberLane[] => {
  if (!props.isTeamSession) return [];

  // 修复：只显示当前团队的成员，不是所有团队的成员混合。
  // 原逻辑遍历所有消息提取所有 team_member，导致 spirit 编排会话中所有子团队成员混在顶部。
  // 过滤策略：
  // 1. 已选中团队（team/member 视图）→ 严格按该 team_id 过滤；
  // 2. 未选中团队（spirit 根视图 / standalone 团队会话）→ 从消息推导：
  //    消息只涉及一个 team_id 时显示该团队成员（standalone 场景）；
  //    涉及多个团队时无法确定"当前团队"，不显示成员条（避免回退到混合 bug）。
  let filterTeamId = props.spiritTeam?.id ?? null;
  if (!filterTeamId) {
    const ids = new Set<string>();
    for (const message of props.messages) {
      const tid = message.team_member?.team_id;
      if (tid) ids.add(tid);
      if (ids.size > 1) break;
    }
    if (ids.size !== 1) return [];
    filterTeamId = [...ids][0];
  }

  const lanes = new Map<string, TeamMemberLane>();
  for (const message of props.messages) {
    if (!message.team_member) continue;
    // 只显示属于当前团队的成员；无 team_id 的历史消息在有过滤上下文时跳过
    if (message.team_member.team_id !== filterTeamId) continue;

    const key = message.team_member.agent_id || message.id;
    const label = message.agent_ref?.name || message.team_member.name || key;
    const streaming = message.status === 'streaming' || message.status === 'tool_running';
    const prev = lanes.get(key);
    lanes.set(key, {
      key,
      label,
      streaming: (prev?.streaming ?? false) || streaming,
    });
  }
  return [...lanes.values()];
});

// ── SP-FE-30: Provide/Inject global collapse control ──
// T8.5: The "Expand All" / "Collapse All" toolbar buttons above the chat were
// removed per user request (2026-07-04). The provide signals remain at 0 so
// child components injecting EXECUTION_COLLAPSE_CONTROL_KEY still get a valid
// object; if a future UI control wants to trigger expand/collapse, it just
// needs to increment the respective signal.
const expandAllSignal = ref(0);
const collapseAllSignal = ref(0);
const orchestrationProgressText = computed(() => props.spiritLoadingMessage?.text?.trim() ?? '');
provide(EXECUTION_COLLAPSE_CONTROL_KEY, {
  expandAllSignal: readonly(expandAllSignal),
  collapseAllSignal: readonly(collapseAllSignal),
  orchestrationProgressText,
});

// ── TK: Provide tool display config for child components ──
provide(
  TOOL_DISPLAY_KEY,
  computed(() => ({
    showToolCalls: props.showToolCalls ?? true,
  })),
);

provide(
  CHAT_TASK_FILES_KEY,
  computed(() => ({
    messages: props.messages ?? [],
    artifacts: props.sessionArtifacts ?? [],
    draftAttachmentIds: (props.attachments ?? []).map((a) => a.id),
  })),
);

// ── TK: Todo board composable ──
const { todoBoardState } = useTodoBoard(messagesRef);

const messageListRef = ref<InstanceType<typeof ChatMessageList> | null>(null);

const messagesScrollEl = computed(() => messageListRef.value?.getScrollTarget() ?? null);

const sessionKey = computed(() => props.sessionId?.trim() || props.sessionTitle);

// ── 状态制跟随：组装活动树末端签名（O(1)，不遍历全树）──
// 外层视口跟随语义 = "跟随主流尾部"：最后一个 task 的最后一个 turn 的最后一步。
// 历史 task/turn 的局部更新（如重新生成）不改变签名，不触发外层跟随。
const activityQueries = useActivityQueries();
const sessionTasks = computed(() => (props.sessionId ? activityQueries.getSessionTasks(props.sessionId) : []));
const telemetrySessionId = computed(() => props.sessionId?.trim() ?? '');
const telemetryActive = computed(() => Boolean(props.sending || props.isRunnerActive));
const {
  rows: telemetryRows,
  budget,
  subscription,
  budgetLoading,
  budgetError,
  loadBudget,
} = useSessionUsageTelemetry(telemetrySessionId, telemetryActive);
const { mode: permissionMode, setMode: setPermissionMode } = useSessionApprovalPosture(telemetrySessionId);
const telemetryActivity = computed(() => {
  const tasks = sessionTasks.value;
  let turnsCount = 0;
  let stepsCount = 0;
  let toolTimeMs = 0;
  for (const task of tasks) {
    const turns = activityQueries.getTaskTurns(task.ID);
    turnsCount += turns.length;
    for (const turn of turns) {
      const steps = activityQueries.getTurnSteps(turn.ID);
      stepsCount += steps.length;
      for (const step of steps) {
        if (step.Kind === 'action' && step.ToolDurationMs && step.ToolDurationMs > 0) {
          toolTimeMs += step.ToolDurationMs;
        }
      }
    }
  }
  return { turns: turnsCount, steps: stepsCount, toolTime: toolTimeMs > 0 ? toolTimeMs : undefined };
});
const effectiveUsageSnapshot = computed<ComposerUsageSnapshot | null>(() => {
  if (props.usageSnapshot) {
    return {
      ...props.usageSnapshot,
      contextWindow: CHAT_CONTEXT_WINDOW_TOKENS,
    };
  }
  const sb = props.spiritStatusBar;
  if (!sb && props.contextRatio == null) return null;
  const tin = sb?.tokenUsage?.in ?? 0;
  const tout = sb?.tokenUsage?.out ?? 0;
  return {
    contextRatio: sb?.contextRatio ?? props.contextRatio ?? 0,
    contextUsedTokens: sb?.contextUsedTokens ?? undefined,
    contextWindow: CHAT_CONTEXT_WINDOW_TOKENS,
    inputTokens: tin,
    outputTokens: tout,
    totalTokens: tin + tout,
    totalCostMicroUsd: 0,
  };
});
const showInlineTelemetry = computed(() =>
  Boolean(effectiveUsageSnapshot.value || props.sessionId || props.spiritStatusBar),
);
const showBottomOrchBar = computed(() => {
  const sb = props.spiritStatusBar;
  if (!sb) return false;
  return (
    sb.runningTeamCount > 0 ||
    sb.interruptedTeamCount > 0 ||
    sb.totalTeamCount > 0 ||
    Boolean(sb.complexityLevel) ||
    Boolean(sb.checkpointStep) ||
    sb.dqScore != null
  );
});
const lastTaskId = computed(() => sessionTasks.value[sessionTasks.value.length - 1]?.ID ?? '');
const chatContentSignature = computed(() => {
  const tasks = sessionTasks.value;
  const lastTask = tasks[tasks.length - 1];
  const turns = lastTask ? activityQueries.getTaskTurns(lastTask.ID) : [];
  const lastTurn = turns[turns.length - 1];
  const steps = lastTurn ? activityQueries.getTurnSteps(lastTurn.ID) : [];
  const lastStep = steps[steps.length - 1];
  const orphanSteps = lastTask ? activityQueries.getTaskOrphanSteps(lastTask.ID) : [];
  const msgs = props.messages;
  const lastMsg = msgs[msgs.length - 1];
  return [
    msgs.length,
    lastMsg?.content_markdown?.length ?? 0,
    tasks.length,
    turns.length,
    steps.length,
    orphanSteps.length,
    lastStep?.ID ?? '',
    lastStep?.Status ?? '',
    lastStep?.Content?.length ?? 0,
    lastStep?.Reasoning?.length ?? 0,
    activityQueries.teamStages().size,
    activityQueries.teamRuns().size,
  ].join(':');
});

const { onMessagesScroll, scrollToTurnId, following, hasNewContent, jumpToLatest, prepareSendScroll, pauseFollowing } =
  useChatMessageScroll({
    sessionKey,
    messages: messagesRef,
    messagesScrollEl,
    contentSignature: chatContentSignature,
    lastTaskId,
    initialScrollTop: computed(() => props.initialScrollTop ?? null),
  });
const { taskLocateCommand } = useScrollToActivity();
watch(taskLocateCommand, (command) => {
  if (command?.sessionId === props.sessionId) pauseFollowing();
});

function onMessagesScrollWrapped(event?: Event) {
  onMessagesScroll(event);
  const el = (event?.target as HTMLElement | undefined) ?? messagesScrollEl.value;
  if (el) emit('scroll-position', following.value ? null : el.scrollTop);
}

function handleComposerSend() {
  prepareSendScroll();
  emit('send');
}

function handleComposerEnqueue(content: string) {
  prepareSendScroll();
  emit('enqueue-message', content);
}

const { handleMessagesClick } = useChatCodeCopy();

watch(
  () => props.focusTurnId,
  async (turnId) => {
    if (!turnId?.trim()) return;
    // T8.3: In virtual-scroll mode, DynamicScroller only renders visible items,
    // so useChatMessageScroll.scrollToTurnId (which uses querySelector) would fail
    // for off-screen turns. Use ChatMessageList.scrollToTurnId first to bring the
    // item into view via DynamicScroller.scrollToItem, then let useChatMessageScroll
    // handle the highlight (its scrollIntoView becomes a no-op or minor adjustment).
    if (messageListRef.value?.useVirtualScroll) {
      await messageListRef.value.scrollToTurnId(turnId);
    }
    await scrollToTurnId(turnId);
    emit('focus-turn-cleared');
  },
);
</script>

<style scoped lang="sass">
.chat-sync-pill
  display: inline-flex
  align-items: center
  gap: 6px
  max-width: min(100%, 420px)
  height: 26px
  padding: 0 6px 0 var(--nt-space-2)
  border-radius: var(--nt-radius-pill)
  border: 1px solid var(--nt-border-1)
  background: var(--nt-tile-bg)
  color: var(--nt-text-2)
  font-size: var(--nt-fs-micro)
  line-height: 1
  white-space: nowrap

  &--warn
    border-color: color-mix(in srgb, var(--nt-warn) 38%, transparent)
    background: color-mix(in srgb, var(--nt-warn) 10%, var(--nt-bg-2))
    color: var(--nt-warn)

  &--offline
    border-color: color-mix(in srgb, var(--nt-danger) 40%, transparent)
    background: color-mix(in srgb, var(--nt-danger) 10%, var(--nt-bg-2))
    color: var(--nt-danger)

  &--syncing
    padding-right: var(--nt-space-2)
    color: var(--nt-text-3)

.chat-sync-pill__dot
  width: 6px
  height: 6px
  border-radius: var(--nt-radius-pill)
  background: currentColor
  flex: none

.chat-sync-pill__text
  overflow: hidden
  text-overflow: ellipsis

.chat-sync-pill__act
  display: inline-flex
  align-items: center
  gap: 3px
  height: 20px
  padding: 0 var(--nt-space-2)
  border: 1px solid color-mix(in srgb, currentColor 32%, transparent)
  border-radius: var(--nt-radius-pill)
  background: color-mix(in srgb, currentColor 12%, transparent)
  color: inherit
  font-size: var(--nt-fs-micro)
  font-weight: 500
  cursor: pointer
  transition: background-color var(--nt-transition), border-color var(--nt-transition)

  &:hover
    background: color-mix(in srgb, currentColor 22%, transparent)
    border-color: color-mix(in srgb, currentColor 55%, transparent)

  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 2px

.chat-observe-icon-btn
  display: inline-flex
  align-items: center
  justify-content: center
  width: 26px
  height: 26px
  padding: 0
  border: 1px solid transparent
  border-radius: var(--nt-radius-pill)
  background: transparent
  color: var(--nt-text-2)
  cursor: pointer
  flex: none
  transition: background-color var(--nt-transition), border-color var(--nt-transition), color var(--nt-transition)

  &:hover,
  &:focus-visible
    background: var(--nt-tile-hover)
    border-color: var(--nt-border-1)
    color: var(--nt-text-0)
    outline: none

  &:focus-visible
    box-shadow: 0 0 0 2px var(--nt-focus-ring)

  &--active
    background: var(--nt-accent-soft)
    border-color: var(--nt-accent-border)
    color: var(--nt-accent)

.chat-jump
  position: relative
  height: 0
  z-index: 3

  .q-btn
    position: absolute
    right: var(--nt-space-4)
    bottom: 10px
    padding: 0 var(--nt-space-3)
    border: 1px solid var(--nt-border-1)
    background: var(--nt-bg-3)
    color: var(--nt-text-1)
    font-size: var(--nt-fs-caption)
    box-shadow: var(--nt-shadow-depth)

.contextual-loading-bar
  padding: var(--nt-space-2) var(--nt-space-3)
  border-radius: 8px
  background: color-mix(in srgb, var(--glass-surface) 50%, transparent)
  border-left: 3px solid var(--color-accent)

.spirit-breadcrumb
  border-bottom: 1px solid var(--glass-border)
  background: var(--glass-surface)
  min-height: 32px

  &__item
    font-size: var(--nt-fs-caption)
    padding: calc(var(--nt-space-1) / 2) var(--nt-space-2)

  &__current
    color: var(--color-text-secondary)
    max-width: 200px

  &__sep
    color: var(--color-text-tertiary)
    margin: 0 var(--nt-space-1)
</style>
