<!-- web/src/components/chat/v2/MemberSessionPanel.vue
  2026-07-05 重构：
  - 头部三段式：左（avatar+名称+status）| 中（最新动作 icon+text）| 右（时间）
  - 折叠规则：running 默认展开，终态默认折叠，用户意图优先（userToggled）
  - 自动滚动（状态制）：running + 展开时跟随滚底；用户滚离后永不自动滚动，滚回底部即恢复（useFollowScroll）
  - 底部输入栏：空+running → stop（暂停 agent）；有文字 → send（注入消息）
  - 系统 agent 排除：__spirit__ 及 __ 前缀 agent 不显示输入栏
-->
<template>
  <div
    class="member-session-panel"
    :class="[`member-session-panel--${memberSession.Status}`, { 'member-session-panel--flat': embedded }]"
    :data-agent-key="memberSession.AgentKey"
  >
    <!-- 头部：左（avatar+名称+status+时间）| 中（最新动作） -->
    <div
      class="member-header"
      :class="{ 'member-header--embedded': embedded }"
      :role="embedded ? undefined : 'button'"
      :tabindex="embedded ? undefined : 0"
      :aria-expanded="embedded ? undefined : !collapsed"
      @click="toggleCollapse"
      @keydown.enter.prevent="!embedded && toggleCollapse()"
      @keydown.space.prevent="!embedded && toggleCollapse()"
    >
      <div class="member-header__left">
        <q-icon v-if="!embedded" :name="collapsed ? 'expand_more' : 'expand_less'" size="16px" class="member-header__icon" />
        <q-avatar v-if="memberSession.AvatarURL" :src="memberSession.AvatarURL" size="24px" />
        <q-icon v-else name="person" size="20px" class="member-header__avatar-fallback" />
        <span class="member-header__name">{{ memberSession.AgentName }}</span>
        <AppStatusChip :status="memberSession.Status" class="member-header__status" />
        <span class="member-header__time">{{ formattedTime }}</span>
      </div>
      <div v-if="latestAction" class="member-header__center">
        <q-icon
          :name="latestAction.icon"
          size="14px"
          :class="{ 'member-header__action-icon--active': latestAction.active }"
        />
        <span class="member-header__action-text ellipsis">{{ latestAction.text }}</span>
      </div>
    </div>

    <div v-show="!collapsed" class="member-body">
      <!-- 错误提示 -->
      <div v-if="memberSession.Error" class="member-error">{{ memberSession.Error }}</div>

      <!-- 任务指令（成员收到的输入内容）：>500 字符默认折叠（2026-07-27） -->
      <div v-if="instruction" class="member-instruction">
        <div class="member-instruction__header">
          <q-icon name="input" size="13px" />
          <span>{{ t('chat.v2.memberInstruction') }}</span>
          <button
            v-if="instructionCollapsible"
            type="button"
            class="member-instruction__toggle"
            @click.stop="instructionExpanded = !instructionExpanded"
          >
            {{ instructionExpanded ? t('chat.v2.collapse') : t('chat.v2.expand') }}
          </button>
        </div>
        <div class="member-instruction__text">{{ displayedInstruction }}</div>
      </div>

      <!-- agent 内部活动（thinking/action/reply 等 steps），max-height 300px + 滚动条 -->
      <div v-if="memberSteps.length > 0" ref="activitiesRef" class="member-activities" @scroll.passive="onScroll">
        <template v-for="step in memberSteps" :key="step.ID">
          <ThinkingBlock v-if="step.Kind === 'thinking'" :step="step" />
          <ActionBlock v-else-if="step.Kind === 'action'" :step="step" />
          <ReplyBlock v-else-if="step.Kind === 'reply'" :step="step" />
          <NoticeBlock v-else-if="step.Kind === 'notice'" :step="step" />
          <ConfirmBlock v-else-if="step.Kind === 'confirm'" :step="step" @confirm="(p) => $emit('confirm-step', p)" />
          <ErrorBlock v-else-if="step.Kind === 'error'" :step="step" />
        </template>
      </div>
      <div v-else class="member-activities-empty">
        {{ t('chat.v2.noActivities') }}
      </div>

      <!-- 底部输入栏：发送/停止双功能按钮（系统 agent 排除；仅 running 状态显示） -->
      <div v-if="canInject" class="member-input-bar">
        <q-input
          v-model="inputText"
          dense
          outlined
          :placeholder="t('chat.v2.injectPlaceholder')"
          class="member-input-bar__input"
          @keyup.enter="submitInput"
        >
          <template #append>
            <q-btn
              v-if="!inputText.trim() && memberSession.Status === 'running'"
              flat
              dense
              round
              icon="stop"
              color="negative"
              :aria-label="t('chat.v2.pause')"
              @click.stop="$emit('pause-agent', memberSession.SessionID)"
            />
            <q-btn
              v-else-if="inputText.trim()"
              flat
              dense
              round
              icon="send"
              color="primary"
              :aria-label="t('chat.v2.inject')"
              @click.stop="submitInput"
            />
          </template>
        </q-input>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, inject, watch, onMounted, type Ref } from 'vue';
import { useI18n } from 'vue-i18n';
import { useActivityQueries } from '../../../features/chat/composables/useActivityQueries';
import { isSystemInternalNotice } from '../../../features/chat/noticeFilter';
import { useFollowScroll } from '../../../features/chat/composables/useFollowScroll';
import type { MemberSession } from '../../../features/chat/v2Types';
import { SPIRIT_AGENT_KEY } from '../../../features/spirit/types';
import type { ConfirmStepPayload } from '../../../features/chat/types';
import ThinkingBlock from '../ThinkingBlock.vue';
import ActionBlock from '../ActionBlock.vue';
import ReplyBlock from '../ReplyBlock.vue';
import NoticeBlock from '../NoticeBlock.vue';
import ConfirmBlock from '../ConfirmBlock.vue';
import ErrorBlock from '../ErrorBlock.vue';

// Safe i18n wrapper — falls back to the key when the i18n plugin isn't
// installed (e.g., during unit tests without app.use(i18n)).
function useSafeI18n() {
  try {
    return useI18n();
  } catch {
    return { t: (key: string) => key };
  }
}

const props = defineProps<{ memberSession: MemberSession; embedded?: boolean }>();
const emit = defineEmits<{
  'pause-agent': [sessionId: string];
  'inject-agent': [payload: { sessionId: string; message: string }];
  /** Lazy-load member session steps (A.4.7). Emits chat SessionID, not entity ID. */
  expand: [sessionIds: string[]];
  'confirm-step': [payload: ConfirmStepPayload];
}>();

const { t } = useSafeI18n();
const store = useActivityQueries();

function emitExpandIfNeeded() {
  const sid = props.memberSession.SessionID?.trim();
  if (sid) emit('expand', [sid]);
}

// 查询 member session 对应的 agent 内部活动 steps
const memberSteps = computed(() => {
  return store.getMemberSessionSteps(props.memberSession).filter((s) => {
    if (isSystemInternalNotice(s.Kind, s.NoticeType)) return false;
    if (s.Kind === 'reply' && s.Status !== 'running' && !s.Content?.trim()) {
      return false;
    }
    return true;
  });
});

// 标题栏中间区域：最新动作摘要（图标 + 简短文本）
// 设计：取 memberSteps 最后一步，按 Kind 映射图标，running 状态显示动态指示
const latestAction = computed(() => {
  const steps = memberSteps.value;
  if (steps.length === 0) return null;
  const last = steps[steps.length - 1];
  const isActive = last.Status === 'running' || last.Status === 'tool_running' || last.Status === 'tool_blocked';
  switch (last.Kind) {
    case 'thinking':
      return { icon: 'psychology', text: t('chat.v2.latestThinking'), active: isActive };
    case 'action':
      // 工具名本身就是简短标识（shell / file_read / web_search 等）
      return { icon: 'build', text: last.ToolName || t('chat.v2.latestThinking'), active: isActive };
    case 'reply':
      return { icon: 'chat', text: t('chat.v2.latestReplying'), active: isActive };
    case 'notice':
      return { icon: 'info', text: t('chat.v2.latestNotice'), active: isActive };
    case 'confirm':
      return { icon: 'help', text: t('chat.v2.latestWaitingConfirm'), active: isActive };
    case 'error':
      return { icon: 'error', text: t('chat.v2.latestError'), active: isActive };
    default:
      return null;
  }
});

// 折叠状态：running 默认展开，终态默认折叠，用户手动切换后不再自动变更（userToggled 优先）
// embedded（弹框内嵌）：始终展开，折叠交互禁用
const collapsed = ref(
  !props.embedded && props.memberSession.Status !== 'running' && props.memberSession.Status !== 'paused',
);
const userToggled = ref(false);

// 状态变化时自动展开/折叠（仅在用户未手动操作时生效）
watch(
  () => props.memberSession.Status,
  (newStatus) => {
    if (props.embedded || userToggled.value) return;
    if (newStatus === 'running' || newStatus === 'paused') {
      collapsed.value = false;
    } else if (newStatus === 'completed' || newStatus === 'failed' || newStatus === 'skipped') {
      collapsed.value = true;
    }
  },
);

// 响应 ChatMessageList 的 autoExpandFor（跨组件展开信号）
const autoExpandFor = inject<Ref<{ agentKey: string; teamId: string } | null>>('chat:autoExpandFor', ref(null));
watch(
  autoExpandFor,
  (cmd) => {
    if (!cmd || props.embedded || userToggled.value) return;
    if (props.memberSession.AgentKey === cmd.agentKey) collapsed.value = false;
  },
  { immediate: true },
);

function toggleCollapse() {
  if (props.embedded) return;
  userToggled.value = true;
  const next = !collapsed.value;
  collapsed.value = next;
  if (!next) emitExpandIfNeeded();
}

onMounted(() => {
  // Default-expanded (running/paused): lazy-load steps on mount (A.4.7)
  if (!collapsed.value) emitExpandIfNeeded();
});

// 自动滚动（状态制）：running + 展开时跟随滚底；用户滚离后永不自动滚动，滚回底部即恢复
const activitiesRef = ref<HTMLElement | null>(null);
const autoScrollEnabled = computed(() => !collapsed.value && props.memberSession.Status === 'running');
// 内容签名：steps 数量 + 最后一步 ID + 内容长度（检测流式增长）
const contentSignature = computed(() => {
  const steps = memberSteps.value;
  if (steps.length === 0) return '0:';
  const last = steps[steps.length - 1];
  return `${steps.length}:${last.ID}:${last.Content?.length ?? 0}`;
});
const { onScroll } = useFollowScroll({
  scrollEl: activitiesRef,
  contentSignature,
  enabled: autoScrollEnabled,
});

// 底部输入栏：发送/停止双功能按钮
// - 输入为空 + running → stop 按钮 → emit('pause-agent', sessionId)
// - 输入有文字 → send 按钮 → emit('inject-agent', { sessionId, message })
const inputText = ref('');
function submitInput() {
  const text = inputText.value.trim();
  if (!text || !canInject.value) return;
  emit('inject-agent', { sessionId: props.memberSession.SessionID, message: text });
  inputText.value = '';
}

// 系统 agent 排除：__spirit__ 及 __ 前缀不显示输入栏
const isSystemAgent = computed(() => {
  const key = props.memberSession.AgentKey || '';
  return key === SPIRIT_AGENT_KEY || key.startsWith('__');
});

// 输入栏显示状态（2026-07-27 扩展）：
// - running / paused：临时停止 + 补充内容再执行（原逻辑）
// - completed / failed：终态也可补充内容，注入后该成员 session 开新 turn 续跑
//   （后端 pending queue → processPendingQueue 对非活跃 session 会启动新 run）
// - pending / skipped：session 未真正启动或不存在，注入无意义，不显示
const INJECTABLE_STATUSES = new Set(['running', 'paused', 'completed', 'failed']);
const canInject = computed(() => !isSystemAgent.value && INJECTABLE_STATUSES.has(props.memberSession.Status));

// ── 任务指令（成员收到的输入内容，2026-07-27）──
// 数据源：member session 首个 Task 的 UserMessage（dagRun 派发指令）。
// tasks 由 ensureMemberStepsLoaded 随 steps 一并懒加载（listTasksV2 + listStepsV2）。
const INSTRUCTION_COLLAPSE_THRESHOLD = 500;
const instructionExpanded = ref(false);
const instruction = computed(() => {
  const sid = props.memberSession.SessionID?.trim();
  if (!sid) return '';
  // getSessionTasks 已按创建时间排好；序号跨重启不可靠，不再按序号取「第一条」
  const first = store.getSessionTasks(sid)[0];
  return first?.UserMessage?.trim() ?? '';
});
const instructionCollapsible = computed(() => instruction.value.length > INSTRUCTION_COLLAPSE_THRESHOLD);
const displayedInstruction = computed(() => {
  const text = instruction.value;
  if (!instructionCollapsible.value || instructionExpanded.value) return text;
  return `${text.slice(0, INSTRUCTION_COLLAPSE_THRESHOLD)}…`;
});

const formattedTime = computed(() => {
  const raw = props.memberSession.StartedAt;
  if (!raw) return '';
  const d = new Date(raw);
  // Guard against Go zero time / epoch zero.
  if (isNaN(d.getTime()) || d.getFullYear() < 2000) return '';
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${pad(d.getHours())}:${pad(d.getMinutes())}`;
});
</script>

<style lang="sass" scoped>
// 2026-07-22 左边线体系：去边框+背景，3px 左状态线 + margin-left 14px（挂在团队线之下形成视觉树）
.member-session-panel
  margin: var(--nt-space-1) 0 var(--nt-space-1) var(--nt-space-4)
  padding-left: var(--nt-space-3)
  border-left: 3px solid var(--glass-border)

  &--running
    border-left-color: var(--color-accent)
    animation: member-border-pulse 1.6s ease-in-out infinite

  &--paused
    border-left-color: var(--color-warning)

  &--completed
    border-left-color: var(--color-success)

  &--failed
    border-left-color: var(--color-danger)

  &--cancelled, &--skipped
    border-left-color: var(--color-text-tertiary)

  // 弹框内嵌：去视觉树缩进与左边线，作为独立面板呈现（置于状态规则之后以覆盖动画与边线）
  &--flat
    margin: 0
    padding-left: 0
    border-left: none
    animation: none

@keyframes member-border-pulse
  0%, 100%
    border-left-color: var(--color-accent)
  50%
    border-left-color: color-mix(in srgb, var(--color-accent) 35%, transparent)

.member-header
  display: flex
  align-items: center
  padding: var(--nt-space-1) var(--nt-space-2)
  cursor: pointer
  user-select: none
  gap: var(--nt-space-2)

  &:hover
    background: var(--glass-surface-hover)

  &--embedded
    cursor: default

    &:hover
      background: transparent

  // 三段式布局：左（固定）| 中（弹性增长）| 右（固定）
  &__left
    display: flex
    align-items: center
    gap: var(--nt-space-2)
    flex: 0 0 auto
    min-width: 0

  &__center
    display: flex
    align-items: center
    gap: var(--nt-space-1)
    flex: 1 1 auto
    min-width: 0
    overflow: hidden
    color: var(--color-text-tertiary)
    font-size: var(--nt-fs-micro)

  &__action-text
    color: var(--color-text-tertiary)

  &__action-icon--active
    animation: member-action-pulse 1.5s ease-in-out infinite
    color: var(--color-accent)

  &__icon
    color: var(--color-text-secondary)

  &__avatar-fallback
    color: var(--color-text-secondary)

  &__name
    font-size: var(--nt-fs-caption)
    font-weight: 500
    color: var(--color-text-primary)
    max-width: 140px
    overflow: hidden
    text-overflow: ellipsis
    white-space: nowrap

  &__status
    margin-left: calc(var(--nt-space-1) / 2)

  &__right
    display: flex
    align-items: center
    flex: 0 0 auto

  &__time
    font-size: var(--nt-fs-micro)
    color: var(--color-icon-muted)
    font-variant-numeric: tabular-nums

@keyframes member-action-pulse
  0%, 100%
    opacity: 1
  50%
    opacity: 0.4

.member-body
  padding: var(--nt-space-1) var(--nt-space-2)

.member-activities
  margin-bottom: var(--nt-space-2)
  // 2026-07-05: 限制活动列表最大高度 300px，超出显示滚动条
  max-height: 300px
  overflow-y: auto

  // 2026-07-27：弹框内嵌（--flat）放宽到 400px，配合弹框 lg 尺寸
  .member-session-panel--flat &
    max-height: 400px
  // 滚动条样式（细条，符合玻璃主题）
  &::-webkit-scrollbar
    width: 6px
  &::-webkit-scrollbar-thumb
    background: var(--glass-border)
    border-radius: var(--nt-radius-s)
  &::-webkit-scrollbar-track
    background: transparent

.member-activities-empty
  font-size: var(--nt-fs-caption)
  color: var(--color-icon-muted)
  text-align: center
  padding: var(--nt-space-2)

.member-error
  font-size: var(--nt-fs-micro)
  color: var(--color-danger)
  margin-bottom: var(--nt-space-2)
  padding: var(--nt-space-1) var(--nt-space-2)
  background: var(--color-danger-soft)
  border-radius: var(--nt-radius-s)

// 任务指令区块（成员收到的输入内容，2026-07-27）
.member-instruction
  margin-bottom: var(--nt-space-2)
  padding: var(--nt-space-1) var(--nt-space-2)
  background: var(--glass-surface-hover)
  border-radius: 6px
  border-left: 2px solid var(--color-accent)

  &__header
    display: flex
    align-items: center
    gap: var(--nt-space-1)
    font-size: var(--nt-fs-micro)
    font-weight: 500
    color: var(--color-text-tertiary)
    margin-bottom: calc(var(--nt-space-1) / 2)

  &__toggle
    margin-left: auto
    border: none
    background: none
    padding: 0
    font-size: var(--nt-fs-micro)
    color: var(--color-accent)
    cursor: pointer

    &:hover
      text-decoration: underline

  &__text
    font-size: var(--nt-fs-caption)
    line-height: 1.6
    color: var(--color-text-primary)
    white-space: pre-wrap
    word-break: break-word

// 底部输入栏：发送/停止双功能按钮
.member-input-bar
  margin-top: var(--nt-space-2)
  padding-top: var(--nt-space-2)
  border-top: 1px dashed var(--glass-border)

  &__input
    :deep(.q-field__append)
      padding: 0 var(--nt-space-1)

// 移动端（<600px，与 $q.screen.lt.sm 一致，72 §3.2 触控化）
@media (max-width: 599px)
  // 触控目标 ≥44px：输入框与暂停/注入按钮
  .member-input-bar__input
    :deep(.q-field__control)
      min-height: 44px

    :deep(.q-field__append .q-btn)
      min-width: 44px
      min-height: 44px

  // 弹框内嵌（flat）：面板撑满最大化弹框，活动流内部滚动，输入栏固定底部操作区
  .member-session-panel--flat
    display: flex
    flex-direction: column
    flex: 1 1 auto
    min-height: 0

    .member-header
      flex: 0 0 auto

    .member-body
      flex: 1 1 auto
      min-height: 0
      display: flex
      flex-direction: column

    .member-error,
    .member-instruction
      flex: 0 0 auto

    .member-activities
      flex: 1 1 auto
      min-height: 0
      max-height: none

    .member-input-bar
      flex: 0 0 auto
      // Android 手势导航条安全区
      padding-bottom: env(safe-area-inset-bottom, 0)
</style>
