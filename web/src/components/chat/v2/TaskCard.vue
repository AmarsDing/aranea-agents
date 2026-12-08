<!-- web/src/components/chat/v2/TaskCard.vue -->
<template>
  <div
    class="task-card"
    :class="{
      'task-card--clickable': !hydrated || collapsed || hydrationState === 'error',
    }"
    :data-task-id="task.ID"
    :data-task-seq="task.Seq"
    tabindex="-1"
    @click="onCardClick"
  >
    <!-- 用户消息：右侧气泡；气泡下一行是操作（悬停才显）+ 时间 · 状态 · 耗时 -->
    <div class="task-user-panel">
      <div v-if="task.UserMessage" class="task-user-panel__body" :data-chat-user-prompt="task.UserMessage">
        <div class="task-user-panel__text">{{ task.UserMessage }}</div>
      </div>
      <ChatInlineFiles v-if="taskFiles.inputs.length" :files="taskFiles.inputs" variant="input" />
      <div class="task-user-panel__foot">
        <div class="task-user-panel__actions">
          <q-btn
            flat
            dense
            round
            class="task-user-panel__toggle-btn"
            :aria-label="collapseToggleLabel"
            :aria-expanded="hydrated && !collapsed && hydrationState !== 'error'"
            @click.stop="
              !hydrated || hydrationState === 'error' ? emit('hydrate', task) : emit('toggle-collapse', task)
            "
          >
            <q-icon
              :name="!hydrated || collapsed || hydrationState === 'error' ? 'unfold_more' : 'unfold_less'"
              size="15px"
              aria-hidden="true"
            />
            <q-tooltip>{{ collapseToggleLabel }}</q-tooltip>
          </q-btn>
          <q-btn
            flat
            dense
            round
            :aria-label="t('chat.copy')"
            class="task-user-panel__action-btn"
            @click.stop="copyMessage"
          >
            <q-icon name="content_copy" size="15px" aria-hidden="true" />
            <q-tooltip>{{ t('chat.copy') }}</q-tooltip>
          </q-btn>
          <q-btn
            flat
            dense
            round
            :aria-label="t('chat.regenerate')"
            class="task-user-panel__action-btn"
            @click.stop="emit('regenerate', task)"
          >
            <q-icon name="refresh" size="15px" aria-hidden="true" />
            <q-tooltip>{{ t('chat.regenerate') }}</q-tooltip>
          </q-btn>
          <q-btn
            flat
            dense
            round
            :aria-label="t('chat.addToEvalDataset')"
            class="task-user-panel__action-btn"
            @click.stop="emit('add-to-eval', task)"
          >
            <q-icon name="playlist_add_check" size="15px" aria-hidden="true" />
            <q-tooltip>{{ t('chat.addToEvalDataset') }}</q-tooltip>
          </q-btn>
          <q-btn
            flat
            dense
            round
            :aria-label="t('chat.feedbackPositive')"
            class="task-user-panel__action-btn"
            @click.stop="emit('feedback', { task, rating: 'positive' })"
          >
            <q-icon name="thumb_up" size="15px" aria-hidden="true" />
            <q-tooltip>{{ t('chat.feedbackPositive') }}</q-tooltip>
          </q-btn>
          <q-btn
            flat
            dense
            round
            :aria-label="t('chat.feedbackNegative')"
            class="task-user-panel__action-btn"
            @click.stop="emit('feedback', { task, rating: 'negative' })"
          >
            <q-icon name="thumb_down" size="15px" aria-hidden="true" />
            <q-tooltip>{{ t('chat.feedbackNegative') }}</q-tooltip>
          </q-btn>
        </div>
        <div class="task-user-panel__timeline" :aria-label="timelineTooltip">
          <span v-if="formattedTime" class="task-user-panel__time">{{ formattedTime }}</span>
          <span class="task-user-panel__badge" :class="`task-user-panel__badge--${statusTone}`" aria-hidden="true">
            <q-icon :name="statusIcon" size="13px" :class="{ 'task-user-panel__spin': task.Status === 'running' }" />
          </span>
          <span v-if="formattedCompletedTime" class="task-user-panel__time task-user-panel__time--end">{{
            formattedCompletedTime
          }}</span>
          <span v-if="durationText" class="task-user-panel__duration sr-only">{{ durationText }}</span>
          <q-tooltip>{{ timelineTooltip }}</q-tooltip>
        </div>
      </div>
    </div>

    <!-- 水合中：用户面板 + 3 条 shimmer 骨架 -->
    <div v-if="!hydrated && hydrationState === 'loading'" class="task-card__skeleton" aria-hidden="true">
      <div class="task-card__skeleton-bar task-card__skeleton-bar--w62" />
      <div class="task-card__skeleton-bar task-card__skeleton-bar--w38" />
      <div class="task-card__skeleton-bar task-card__skeleton-bar--w81" />
    </div>

    <!-- 折叠态（未水合 / 水合后手动收起）：仅 error 时显示 meta-bar -->
    <div v-else-if="hydrationState === 'error'" class="task-meta-bar task-meta-bar--error">
      <span class="task-meta-bar__error-text">
        {{ t('chat.v2.loadFailedRetry') }}
      </span>
    </div>

    <!-- 折叠态（非 error）：空内容（状态徽章+耗时已在 header 显示） -->
    <template v-else-if="!hydrated || collapsed" />

    <!-- 水合态：现状完整渲染 + 底部收起按钮 -->
    <template v-else>
      <!-- 澄清门卡片（前置）：仅在 AI 执行前触发的澄清卡保留在顶部 -->
      <ClarifyBlock
        v-for="s in preTurnClarifySteps"
        :key="s.ID"
        :step="s"
        :expired="isClarifyExpired"
        @submit-clarification="(p) => emit('submit-clarification', p)"
      />
      <!-- L3: 中断任务入口 — 服务重启导致的中断，点击「继续执行」触发 WS resume_task -->
      <div v-if="task.Status === 'interrupted'" class="task-interrupted">
        <q-icon name="pause_circle_outline" size="16px" class="task-interrupted__icon" />
        <span class="task-interrupted__label">{{ t('chat.v2.taskInterrupted') }}</span>
        <q-btn
          unelevated
          dense
          no-caps
          size="sm"
          color="accent"
          class="task-interrupted__btn"
          :label="t('chat.v2.resumeTask')"
          @click.stop="emit('resume-task', task)"
        />
      </div>
      <TurnList
        v-if="prePlanTurns.length"
        :turns="prePlanTurns"
        @confirm-step="(p) => emit('confirm-step', p)"
        @fork-turn="(t) => emit('fork-turn', t)"
        @error-retry="(s) => emit('error-retry', s)"
        @error-switch-model="(s) => emit('error-switch-model', s)"
        @error-rephrase="(s) => emit('error-rephrase', s)"
        @error-check-config="(s) => emit('error-check-config', s)"
        @error-remove-attachment="(s) => emit('error-remove-attachment', s)"
        @error-relogin="(s) => emit('error-relogin', s)"
      />
      <template v-for="pb in planBoards" :key="pb.ID">
        <PlanBoardCard :plan-board="pb" />
        <!-- 窄屏（<600px）降级为分阶段折叠列表；桌面保持 DAG 画布（设计 72 §3.2） -->
        <GraphStageList
          v-if="isMobileGraphView && graphStageByPlanBoard(pb.ID)"
          :graph-stage="graphStageByPlanBoard(pb.ID)!"
          @pause-agent="(sid) => emit('pause-agent', sid)"
          @inject-agent="(p) => emit('inject-agent', p)"
          @expand="(ids) => emit('expand', ids)"
          @confirm-step="(p) => emit('confirm-step', p)"
        />
        <GraphStageBlock
          v-else-if="graphStageByPlanBoard(pb.ID)"
          :graph-stage="graphStageByPlanBoard(pb.ID)!"
          @pause-agent="(sid) => emit('pause-agent', sid)"
          @inject-agent="(p) => emit('inject-agent', p)"
          @expand="(ids) => emit('expand', ids)"
          @confirm-step="(p) => emit('confirm-step', p)"
        />
      </template>
      <!-- 图未覆盖的 team stage 成员（GraphStage/GraphNode 缺失兜底，平铺为卡片）
           + Mode B: orphan member sessions not under any TeamRun (sub-agent without team shell) -->
      <MemberSessionPanel
        v-for="ms in orphanMemberCards"
        :key="ms.ID"
        :member-session="ms"
        @pause-agent="(sid) => emit('pause-agent', sid)"
        @inject-agent="(p) => emit('inject-agent', p)"
        @expand="(ids) => emit('expand', ids)"
        @confirm-step="(p) => emit('confirm-step', p)"
      />
      <TurnList
        v-if="postPlanTurns.length"
        :turns="postPlanTurns"
        @confirm-step="(p) => emit('confirm-step', p)"
        @fork-turn="(t) => emit('fork-turn', t)"
        @error-retry="(s) => emit('error-retry', s)"
        @error-switch-model="(s) => emit('error-switch-model', s)"
        @error-rephrase="(s) => emit('error-rephrase', s)"
        @error-check-config="(s) => emit('error-check-config', s)"
        @error-remove-attachment="(s) => emit('error-remove-attachment', s)"
        @error-relogin="(s) => emit('error-relogin', s)"
      />
      <!-- orphan notice steps（TurnID 空，附着到 Task）作为任务 footer 渲染在
           任务卡末尾 — 兜底完成通知（总结 turn 触发失败时的"所有团队已完成"）。
           系统内部通知（context_usage 等）沿用 TurnContainer 同款过滤。
           任务总结报告 = Spirit 总结 turn 的 LLM reply（普通 reply step），无专门 UI。 -->
      <NoticeBlock v-for="s in orphanNoticeSteps" :key="s.ID" :step="s" />
      <ChatInlineFiles
        v-if="taskFiles.outputs.length"
        :files="taskFiles.outputs"
        variant="output"
        :title="t('chat.aiDeliverables', 'AI 产出资料')"
      />
      <!-- 后置提问卡片：紧贴 AI 回复末尾（AI 发出提问的位置）渲染，并传入回复文本以呈现建议选项 -->
      <ClarifyBlock
        v-for="s in postTurnClarifySteps"
        :key="s.ID"
        :step="s"
        :expired="isClarifyExpired"
        :reply-context="latestReplyText"
        @submit-clarification="(p) => emit('submit-clarification', p)"
      />
      <div
        v-if="showGeneratingCard"
        class="task-generating-card"
        :class="{ 'task-generating-card--subtle': !activeMediaOrArtifactAction }"
        role="status"
        aria-live="polite"
      >
        <div class="task-generating-card__icon">
          <q-icon
            :name="generatingInfo.icon"
            :size="activeMediaOrArtifactAction ? '16px' : '14px'"
            aria-hidden="true"
          />
        </div>
        <div class="task-generating-card__body">
          <div class="task-generating-card__title">
            <span>{{ generatingInfo.title }}</span>
            <span v-if="liveElapsedText" class="task-generating-card__elapsed text-mono">{{ liveElapsedText }}</span>
          </div>
          <div v-if="activeMediaOrArtifactAction" class="task-generating-card__bar" aria-hidden="true" />
        </div>
      </div>
      <button
        class="task-card__collapse-btn"
        type="button"
        :aria-label="t('chat.v2.collapseExecution')"
        @click.stop="emit('toggle-collapse', task)"
      >
        <q-icon name="unfold_less" size="15px" aria-hidden="true" />
        <q-tooltip>{{ t('chat.v2.collapseExecution') }}</q-tooltip>
      </button>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, inject, onBeforeUnmount, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { useQuasar } from 'quasar';
import { useActivityQueries } from '../../../features/chat/composables/useActivityQueries';
import type { Task, MemberSession, Step, Turn } from '../../../features/chat/v2Types';
import type { ConfirmStepPayload, SubmitClarificationPayload } from '../../../features/chat/types';
import { CHAT_TASK_FILES_KEY, resolveTaskFiles } from '../../../features/chat/taskFileRefs';
import ChatInlineFiles from '../../../features/artifact/ChatInlineFiles.vue';
import TurnList from './TurnList.vue';
import PlanBoardCard from './PlanBoardCard.vue';
import GraphStageBlock from './GraphStageBlock.vue';
import GraphStageList from './GraphStageList.vue';
import MemberSessionPanel from './MemberSessionPanel.vue';
import ClarifyBlock from './ClarifyBlock.vue';
import NoticeBlock from '../NoticeBlock.vue';
import { isSystemInternalNotice } from '../../../features/chat/noticeFilter';

// Safe i18n wrapper — falls back to the key when the i18n plugin isn't
// installed (e.g., during unit tests without app.use(i18n)).
function useSafeI18n() {
  try {
    return useI18n();
  } catch {
    return { t: (key: string, fallback?: string) => fallback ?? key };
  }
}

// Safe Quasar wrapper — returns a no-op notify when Quasar isn't installed.
// NOTE: useQuasar() is a bare inject() — returns undefined (no throw) without
// the plugin, so an explicit null check is required. screen falls back to
// desktop (lt.sm = false) so the DAG canvas renders in unit tests.
function useSafeQuasar() {
  try {
    const $q = useQuasar();
    if ($q) return $q;
  } catch {
    // fall through to no-op
  }
  return {
    notify: (_: unknown) => {},
    screen: { lt: { sm: false } },
  } as unknown as ReturnType<typeof useQuasar>;
}

const props = withDefaults(
  defineProps<{
    task: Task;
    /** 执行子树是否已水合（false = 折叠卡）。默认 true 兼容既有用法。 */
    hydrated?: boolean;
    /** 水合进行/失败态（仅 !hydrated 时有意义）。 */
    hydrationState?: 'loading' | 'error';
    /** 水合后手动收起（UI 态，数据保留 store，再展开零请求）。 */
    collapsed?: boolean;
  }>(),
  { hydrated: true, hydrationState: undefined, collapsed: false },
);
const emit = defineEmits<{
  regenerate: [task: Task];
  'add-to-eval': [task: Task];
  feedback: [payload: { task: Task; rating: 'positive' | 'negative' }];
  'resume-task': [task: Task];
  'pause-agent': [sessionId: string];
  'inject-agent': [payload: { sessionId: string; message: string }];
  expand: [sessionIds: string[]];
  'confirm-step': [payload: ConfirmStepPayload];
  'fork-turn': [turn: Turn];
  'error-retry': [step: Step];
  'error-switch-model': [step: Step];
  'error-rephrase': [step: Step];
  'error-check-config': [step: Step];
  'error-remove-attachment': [step: Step];
  'error-relogin': [step: Step];
  'submit-clarification': [payload: SubmitClarificationPayload];
  hydrate: [task: Task];
  'toggle-collapse': [task: Task];
}>();

const { t } = useSafeI18n();
const $q = useSafeQuasar();
const store = useActivityQueries();
const chatFilesCtx = inject(CHAT_TASK_FILES_KEY, null);
// 窄屏断点（<600px，对齐设计 72 §3.1）：GraphStageBlock DAG 画布降级为折叠列表。
const isMobileGraphView = computed(() => $q.screen.lt.sm);
const turns = computed(() => store.getTaskTurns(props.task.ID));
const taskAllSteps = computed(() => {
  const out: Step[] = [...store.getTaskOrphanSteps(props.task.ID)];
  for (const turn of turns.value) {
    out.push(...store.getTurnSteps(turn.ID));
  }
  return out;
});
const taskFiles = computed(() => {
  const ctx = chatFilesCtx?.value;
  return resolveTaskFiles(
    props.task,
    store.getSessionTasks(props.task.SessionID),
    taskAllSteps.value,
    ctx?.messages ?? [],
    ctx?.artifacts ?? [],
    ctx?.draftAttachmentIds ?? [],
  );
});
const planBoards = computed(() => store.getTaskPlanBoards(props.task.ID));
// 图未覆盖的 team stage 成员兜底：正常路径下所有 TeamStage 经 GraphNode
// （TeamStageID 或 DagNodeID 匹配）在 GraphStageBlock 中展示；GraphStage/GraphNode
// 缺失（事件丢失等异常）时将其成员会话平铺为卡片，避免执行过程不可见。
const uncoveredTeamMemberSessions = computed(() => {
  const stages = store.getTaskTeamStages(props.task.ID);
  if (stages.length === 0) return [];
  const coveredStageIds = new Set<string>();
  const coveredDagIds = new Set<string>();
  for (const gs of store.getTaskGraphStages(props.task.ID)) {
    for (const n of store.getGraphStageNodes(gs.ID)) {
      if (n.TeamStageID) coveredStageIds.add(n.TeamStageID);
      if (n.DagNodeID) coveredDagIds.add(n.DagNodeID);
    }
  }
  const out: MemberSession[] = [];
  for (const ts of stages) {
    if (coveredStageIds.has(ts.ID)) continue;
    if (ts.DagNodeID && coveredDagIds.has(ts.DagNodeID)) continue;
    for (const tr of store.getTeamStageTeamRuns(ts.ID)) {
      out.push(...store.getTeamRunMemberSessions(tr.ID));
    }
  }
  return out;
});
const orphanMemberSessions = computed(() => store.getTaskOrphanMemberSessions(props.task.ID));
// orphan 成员卡片 = 图未覆盖 team stage 成员 + Mode B orphan member sessions。
// 两者天然不相交（orphanMemberSessions 排除所有 TeamRun 下的成员）。
const orphanMemberCards = computed(() => [...uncoveredTeamMemberSessions.value, ...orphanMemberSessions.value]);
// 澄清门 orphan steps：区分「前置澄清（执行前）」与「后置提问（AI 回复末尾）」
const orphanClarifySteps = computed(() => store.getTaskOrphanSteps(props.task.ID).filter((s) => s.Kind === 'clarify'));
const firstTurnStartedAt = computed(() => {
  const ts = turns.value.map((t) => t.StartedAt).filter(Boolean);
  return ts.length ? ts[0] : '';
});
const isPostTurnClarify = (step: Step): boolean => {
  if (step.ID.endsWith('-clarify-post')) return true;
  if (turns.value.length === 0) return false;
  const firstMs = firstTurnStartedAt.value ? Date.parse(firstTurnStartedAt.value) : NaN;
  const stepMs = step.StartedAt ? Date.parse(step.StartedAt) : NaN;
  return Number.isFinite(firstMs) && Number.isFinite(stepMs) && stepMs >= firstMs;
};
const preTurnClarifySteps = computed(() => orphanClarifySteps.value.filter((s) => !isPostTurnClarify(s)));
const postTurnClarifySteps = computed(() => orphanClarifySteps.value.filter((s) => isPostTurnClarify(s)));
const latestReplyText = computed(() => {
  for (let i = taskAllSteps.value.length - 1; i >= 0; i--) {
    const st = taskAllSteps.value[i];
    if (st.Kind === 'reply' && st.Content?.trim()) return st.Content;
  }
  return '';
});
// 上下文有效性：当任务已失败/取消，或会话下方已经产生更新的对话任务时，历史未作答提问自动视为已跳过/失效
const isClarifyExpired = computed(() => {
  if (props.task.Status === 'failed' || props.task.Status === 'cancelled') return true;
  const allTasks = store.getSessionTasks(props.task.SessionID);
  if (allTasks.length <= 1) return false;
  const idx = allTasks.findIndex((item) => item.ID === props.task.ID);
  if (idx >= 0 && idx < allTasks.length - 1) return true;
  const myTs = props.task.CreatedAt ? Date.parse(props.task.CreatedAt) : NaN;
  if (Number.isFinite(myTs)) {
    return allTasks.some((item) => item.ID !== props.task.ID && item.CreatedAt && Date.parse(item.CreatedAt) > myTs);
  }
  return false;
});
// orphan notice steps（kind=notice；TurnID 空，附着到 Task）— 兜底完成通知。
// 过滤系统内部通知（context_usage 等），与 TurnContainer 保持一致。
const orphanNoticeSteps = computed(() =>
  store
    .getTaskOrphanSteps(props.task.ID)
    .filter((s) => s.Kind === 'notice' && !isSystemInternalNotice(s.Kind, s.NoticeType)),
);
const spiritTurns = computed(() => turns.value.filter((t) => !t.TeamStageID));
const prePlanTurns = computed(() => {
  const pbs = planBoards.value;
  if (pbs.length === 0) return spiritTurns.value;
  const firstPlanTime = pbs[0].StartedAt;
  return spiritTurns.value.filter((t) => !firstPlanTime || t.StartedAt < firstPlanTime);
});
const postPlanTurns = computed(() => {
  const pbs = planBoards.value;
  if (pbs.length === 0) return [];
  const firstPlanTime = pbs[0].StartedAt;
  return spiritTurns.value.filter((t) => firstPlanTime && t.StartedAt >= firstPlanTime);
});
function graphStageByPlanBoard(planBoardId: string) {
  return store.getGraphStageByPlanBoard(planBoardId);
}

function formatClock(raw?: string | null, withSeconds = true): string {
  if (!raw) return '';
  const d = new Date(raw);
  // Guard against Go zero time / epoch zero rendering as "01-01 08:00".
  if (isNaN(d.getTime()) || d.getFullYear() < 2000) return '';
  const now = new Date();
  const sameDay =
    d.getFullYear() === now.getFullYear() && d.getMonth() === now.getMonth() && d.getDate() === now.getDate();
  const pad = (n: number) => String(n).padStart(2, '0');
  const hhmm = `${pad(d.getHours())}:${pad(d.getMinutes())}`;
  const clock = withSeconds ? `${hhmm}:${pad(d.getSeconds())}` : hhmm;
  return sameDay ? clock : `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${hhmm}`;
}

function formatFullStamp(raw?: string | null): string {
  if (!raw) return '';
  const d = new Date(raw);
  if (isNaN(d.getTime()) || d.getFullYear() < 2000) return '';
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}

/** 格式化任务开始时间（同天 HH:MM:SS，跨天 MM-DD HH:MM）。 */
const formattedTime = computed(() => formatClock(props.task.CreatedAt, true));
/** 格式化任务完成时间（终态显示）。 */
const formattedCompletedTime = computed(() =>
  props.task.CompletedAt ? formatClock(props.task.CompletedAt, true) : '',
);

/** 图形化状态图标：用于开始时间与完成时间之间的视觉连接。 */
const statusIcon = computed(() => {
  switch (props.task.Status) {
    case 'completed':
      return 'check_circle_outline';
    case 'failed':
      return 'error_outline';
    case 'cancelled':
      return 'cancel';
    case 'interrupted':
      return 'pause_circle_outline';
    case 'running':
    case 'pending':
      return 'sync';
    default:
      return 'arrow_forward';
  }
});

/** 鼠标悬停时间图形时展示完整起止时间、状态与耗时说明。 */
const timelineTooltip = computed(() => {
  const parts: string[] = [];
  const startFull = formatFullStamp(props.task.CreatedAt);
  const endFull = formatFullStamp(props.task.CompletedAt);
  if (startFull) parts.push(`${t('chat.v2.startTime', '开始')}: ${startFull}`);
  if (endFull) parts.push(`${t('chat.v2.endTime', '完成')}: ${endFull}`);
  if (durationText.value) parts.push(`${t('chat.v2.durationLabel', '耗时')}: ${durationText.value}`);
  if (statusLabel.value) parts.push(`${t('chat.v2.statusLabel', '状态')}: ${statusLabel.value}`);
  return parts.join(' · ');
});

/** 折叠卡整卡点击：未水合 → 请求水合；水合后收起态 → 本地展开（零请求）。 */
function onCardClick() {
  if (!props.hydrated || props.hydrationState === 'error') emit('hydrate', props.task);
  else if (props.collapsed) emit('toggle-collapse', props.task);
}

const collapseToggleLabel = computed(() =>
  t(
    props.hydrationState === 'error'
      ? 'chat.v2.loadFailedRetry'
      : !props.hydrated || props.collapsed
        ? 'taskWorkspace.expandTask'
        : 'taskWorkspace.collapseTask',
  ),
);

/** meta-bar 状态徽章文案：复用 chat.v2.status* 既有键。 */
const statusLabel = computed(() => {
  const key = `chat.v2.status${props.task.Status.charAt(0).toUpperCase()}${props.task.Status.slice(1)}`;
  return t(key);
});

/** meta-bar 状态色调：completed=success / failed=danger / 其余=neutral。 */
const statusTone = computed(() => {
  if (props.task.Status === 'completed') return 'success';
  if (props.task.Status === 'failed') return 'danger';
  return 'neutral';
});

/** 耗时文案：CompletedAt - CreatedAt → "Ns" / "NmSSs"；未完结不显示。 */
const durationText = computed(() => {
  if (!props.task.CompletedAt) return '';
  const ms = Date.parse(props.task.CompletedAt) - Date.parse(props.task.CreatedAt);
  if (!Number.isFinite(ms) || ms < 0) return '';
  const s = Math.round(ms / 1000);
  if (s < 60) return `${s}s`;
  return `${Math.floor(s / 60)}m${String(s % 60).padStart(2, '0')}s`;
});

function isSilentGenerationTool(rawName?: string): boolean {
  const tool = (rawName || '').trim().toLowerCase();
  if (!tool) return false;
  // 排除只读/检索/删除类文件工具，避免 read_file / list_file 误显示“正在生成产物文档”
  if (
    tool.startsWith('read_') ||
    tool.startsWith('list_') ||
    tool.startsWith('search_') ||
    tool.startsWith('delete_') ||
    tool.startsWith('remove_') ||
    tool.startsWith('get_')
  ) {
    return false;
  }
  return (
    tool.includes('image') ||
    tool.includes('video') ||
    tool.includes('audio') ||
    tool.includes('speech') ||
    tool.includes('tts') ||
    tool.includes('music') ||
    tool.includes('artifact') ||
    tool.includes('save_file') ||
    tool.includes('write_file') ||
    tool.includes('create_file') ||
    tool.includes('export')
  );
}

const activeMediaOrArtifactAction = computed(() =>
  [...taskAllSteps.value]
    .reverse()
    .find(
      (s) =>
        s.Kind === 'action' && (s.Status === 'running' || s.Status === 'pending') && isSilentGenerationTool(s.ToolName),
    ),
);

const latestTurnSteps = computed(() => {
  if (!turns.value.length) return taskAllSteps.value;
  const latestTurn = turns.value[turns.value.length - 1];
  return store.getTurnSteps(latestTurn.ID);
});

const hasVisibleReplyOutput = computed(() =>
  latestTurnSteps.value.some(
    (s) =>
      (s.Kind === 'reply' && Boolean(s.Content?.trim())) ||
      ((s.Kind === 'thinking' || s.Kind === 'reasoning') && Boolean((s.Reasoning || s.Content)?.trim())),
  ),
);

const hasActiveClarifyPrompt = computed(
  () => !isClarifyExpired.value && orphanClarifySteps.value.some((s) => s.Status === 'awaiting_input'),
);

const hasAwaitingConfirmAction = computed(() =>
  taskAllSteps.value.some((s) => s.Kind === 'action' && s.Status === 'awaiting_confirmation'),
);

/**
 * 执行中状态提示显示条件：
 * 1) 后台正在执行图片/视频/产物文档等静默工具时，在任务底部展示带进度动画的紧凑卡片；
 * 2) 普通文字对话仅在「尚无可见流式输出且未等待用户提问/授权」时，在任务底部展示轻量化单行脉冲状态；
 *    一旦文字/思考开始实时流出或弹出提问/授权卡，即刻隐藏，避免干扰阅读。
 */
const showGeneratingCard = computed(() => {
  if (props.task.Status !== 'running' && props.task.Status !== 'pending') return false;
  if (activeMediaOrArtifactAction.value) return true;
  if (hasActiveClarifyPrompt.value || hasAwaitingConfirmAction.value) return false;
  if (hasVisibleReplyOutput.value) return false;
  return true;
});

const liveNowMs = ref(Date.now());
let liveTickTimer: ReturnType<typeof setInterval> | null = null;
watch(
  showGeneratingCard,
  (isActive) => {
    if (liveTickTimer) {
      clearInterval(liveTickTimer);
      liveTickTimer = null;
    }
    if (isActive) {
      liveNowMs.value = Date.now();
      liveTickTimer = setInterval(() => {
        liveNowMs.value = Date.now();
      }, 1000);
    }
  },
  { immediate: true },
);
onBeforeUnmount(() => {
  if (liveTickTimer) {
    clearInterval(liveTickTimer);
    liveTickTimer = null;
  }
});

const generatingInfo = computed(() => {
  const activeAction = activeMediaOrArtifactAction.value;
  const tool = (activeAction?.ToolName || '').toLowerCase();
  if (tool.includes('image')) {
    return { icon: 'image', title: t('chat.v2.generatingImage', '正在生成图片…') };
  }
  if (tool.includes('video')) {
    return { icon: 'movie', title: t('chat.v2.generatingVideo', '正在生成视频…') };
  }
  if (tool.includes('artifact') || tool.includes('file') || tool.includes('write') || tool.includes('doc')) {
    return { icon: 'description', title: t('chat.v2.generatingArtifact', '正在生成产物文档…') };
  }
  return { icon: 'auto_awesome', title: t('chat.v2.taskProcessing') };
});

const liveElapsedText = computed(() => {
  if (props.task.Status !== 'running' && props.task.Status !== 'pending') return '';
  const start = Date.parse(props.task.CreatedAt);
  if (!Number.isFinite(start)) return '';
  const s = Math.max(0, Math.floor((liveNowMs.value - start) / 1000));
  if (s < 60) return `${s}s`;
  return `${Math.floor(s / 60)}m${String(s % 60).padStart(2, '0')}s`;
});

function copyMessage() {
  navigator.clipboard?.writeText(props.task.UserMessage).then(() => {
    $q.notify({ type: 'positive', message: t('chat.copied', '已复制'), timeout: 1500 });
  });
}
</script>

<style lang="sass" scoped>
.task-card
  padding: 0

/* L3: 中断任务提示条 */
.task-interrupted
  display: flex
  align-items: center
  gap: var(--nt-space-2)
  margin: var(--nt-space-1) 0 var(--nt-space-2)
  padding: var(--nt-space-2) var(--nt-space-3)
  border-radius: 8px
  border: 1px solid var(--color-warning)
  background: color-mix(in srgb, var(--color-warning) 8%, transparent)

  &__icon
    color: var(--color-warning)
    flex-shrink: 0

  &__label
    flex: 1
    font-size: var(--nt-fs-panel)
    color: var(--color-text-secondary)

  &__btn
    flex-shrink: 0

/* 用户消息：右侧气泡 + 单行操作与起止时间（按钮悬停才显，时间靠最右） */
.task-user-panel
  display: flex
  flex-direction: column
  align-items: flex-end
  gap: calc(var(--nt-space-1) / 2)
  margin: var(--nt-space-3) 0 var(--nt-space-1)

  &__body
    max-width: 85%
    padding: var(--nt-space-2) var(--nt-space-3)
    border-radius: var(--nt-radius-l)
    background: var(--nt-bg-3)
    color: var(--nt-text-0)
    word-break: break-word

  &__text
    font-size: var(--nt-fs-body)
    line-height: 1.6
    white-space: pre-wrap

  &__foot
    display: flex
    align-items: center
    justify-content: flex-end
    flex-wrap: nowrap
    gap: var(--nt-space-3)
    width: 100%
    min-height: 26px
    color: var(--nt-text-3)
    font-size: var(--nt-fs-micro)

  &__timeline
    display: inline-flex
    align-items: center
    gap: 8px
    flex: none
    white-space: nowrap
    cursor: default

  &__time,
  &__duration
    font-family: var(--nt-font-mono)
    font-variant-numeric: tabular-nums
    white-space: nowrap

  &__time--end
    color: var(--nt-text-2)

  &__badge
    display: inline-flex
    align-items: center
    justify-content: center
    white-space: nowrap

    &--success
      color: var(--nt-success)

    &--danger
      color: var(--nt-danger)

    &--neutral
      color: var(--nt-accent)

  &__spin
    animation: task-user-spin 1.4s linear infinite

  &__actions
    display: inline-flex
    align-items: center
    flex-wrap: nowrap
    gap: 4px
    opacity: 0
    pointer-events: none
    transition: opacity var(--nt-transition)

  &:hover &__actions,
  &:focus-within &__actions
    opacity: 1
    pointer-events: auto

  &__toggle-btn,
  &__action-btn
    width: 26px
    height: 26px
    min-width: 26px
    min-height: 26px
    padding: 0
    color: var(--nt-text-3)

    &:hover
      color: var(--nt-text-0)
      background: var(--nt-tile-hover)

.task-card:first-child .task-user-panel
  margin-top: var(--nt-space-1)

@keyframes task-user-spin
  from
    transform: rotate(0deg)
  to
    transform: rotate(360deg)

.task-generating-card
  display: flex
  align-items: center
  gap: var(--nt-space-2)
  margin: var(--nt-space-2) 0
  padding: var(--nt-space-2) var(--nt-space-3)
  border-radius: var(--nt-radius-m)
  border: 1px solid var(--nt-accent-border)
  background: var(--nt-accent-soft)

  &--subtle
    display: inline-flex
    margin: var(--nt-space-1) 0 var(--nt-space-2)
    padding: 2px 0
    border: none
    background: transparent
    gap: 6px

    .task-generating-card__icon
      width: 18px
      height: 18px
      border-radius: var(--nt-radius-pill)
      background: transparent
      color: var(--nt-accent)
      animation: task-subtle-pulse 1.6s ease-in-out infinite

    .task-generating-card__body
      flex: initial
      flex-direction: row
      align-items: center
      gap: 6px

    .task-generating-card__title
      justify-content: flex-start
      gap: 6px
      color: var(--nt-text-2)
      font-weight: 400

    .task-generating-card__elapsed
      color: var(--nt-text-3)

.task-generating-card__icon
  display: grid
  place-items: center
  width: 26px
  height: 26px
  border-radius: var(--nt-radius-m)
  background: var(--nt-bg-2)
  color: var(--nt-accent)
  flex: none

.task-generating-card__body
  display: flex
  flex-direction: column
  gap: 5px
  flex: 1
  min-width: 0

.task-generating-card__title
  display: flex
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-2)
  color: var(--nt-text-0)
  font-size: var(--nt-fs-caption)
  font-weight: 500

.task-generating-card__elapsed
  color: var(--nt-accent)
  font-family: var(--nt-font-mono)
  font-variant-numeric: tabular-nums
  font-size: var(--nt-fs-micro)

.task-generating-card__bar
  height: 3px
  border-radius: var(--nt-radius-pill)
  background: linear-gradient(90deg, color-mix(in srgb, var(--nt-accent) 20%, transparent) 20%, var(--nt-accent) 50%, color-mix(in srgb, var(--nt-accent) 20%, transparent) 80%)
  background-size: 200% 100%
  animation: task-card-shimmer 1.5s linear infinite

@keyframes task-subtle-pulse
  0%, 100%
    opacity: 0.45
  50%
    opacity: 1

/* 折叠卡整卡可点（复制/重新生成按钮 @click.stop 不触发） */
.task-card--clickable
  cursor: pointer

  .task-user-panel__body
    transition: box-shadow var(--nt-transition)

  &:hover .task-user-panel__body
    box-shadow: inset 0 0 0 1px var(--nt-accent-border)

/* meta-bar：仅 error 状态使用 */
.task-meta-bar
  display: flex
  align-items: center
  gap: var(--nt-space-2)
  margin: -2px 0 8px auto
  width: fit-content
  padding: var(--nt-space-1) var(--nt-space-3)
  border-radius: 999px
  font-size: var(--nt-fs-caption)
  border: 1px solid var(--glass-border)
  background: var(--glass-surface)

  &--error
    border-color: var(--color-danger)

  &__error-text
    color: var(--color-danger)

/* 水合中 shimmer 骨架（thinking/action/reply 三条） */
.task-card__skeleton
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)
  margin: var(--nt-space-1) 0 var(--nt-space-2)

  &-bar
    height: 14px
    border-radius: var(--nt-radius-m)
    background: linear-gradient(90deg, var(--glass-surface) 25%, var(--glass-border) 50%, var(--glass-surface) 75%)
    background-size: 200% 100%
    animation: task-card-shimmer 1.4s infinite

    &--w62
      width: 62%
    &--w38
      width: 38%
    &--w81
      width: 81%

@keyframes task-card-shimmer
  0%
    background-position: 200% 0
  100%
    background-position: -200% 0

/* 收起执行过程按钮（水合态底部，仅图标 + 悬停说明） */
.task-card__collapse-btn
  display: flex
  align-items: center
  justify-content: center
  width: 26px
  height: 26px
  margin: var(--nt-space-1) auto var(--nt-space-2)
  padding: 0
  border: none
  background: transparent
  color: var(--nt-text-3)
  cursor: pointer
  border-radius: var(--nt-radius-pill)
  opacity: 0 // 气泡下的操作行里已有「收起」；这里只在悬停 / 键盘聚焦时出现，平时不占眼
  transition: color var(--nt-transition), background-color var(--nt-transition), opacity var(--nt-transition)

  .task-card:hover &,
  &:focus-visible
    opacity: 1

  &:hover
    color: var(--nt-accent)
    background: var(--nt-accent-soft)
</style>
