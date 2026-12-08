<!-- web/src/components/chat/v2/PlanBoardCard.vue
  2026-07-04 重写：按设计文档 §A.4.1 / §B.4.3 规范
  - 执行计划 = 编号列表（1/2/3/4）+ 状态圆点/打勾，文字为主
  - 不再渲染 DAG 图（DAG 由 GraphStageBlock 负责）
  - PlanBoard.Status 派生自子 steps 状态（后端只发 created，不发 updated）
  - 折叠/展开：进行中默认展开，全部完成自动折叠为摘要
  - CSS 使用 glass tokens 符合主题
-->
<template>
  <div class="plan-board-card" :data-plan-board-id="planBoard.ID">
    <div
      class="plan-header"
      role="button"
      tabindex="0"
      :aria-expanded="!collapsed"
      @click="toggleCollapse"
      @keydown.enter.prevent="toggleCollapse"
      @keydown.space.prevent="toggleCollapse"
    >
      <div class="plan-header__left">
        <q-icon :name="collapsed ? 'expand_more' : 'expand_less'" size="20px" class="plan-header__icon" />
        <span class="plan-header__title">{{ t('chat.v2.planBoardTitle') }}</span>
        <AppStatusChip :status="derivedStatus" class="plan-header__status" />
      </div>
      <div class="plan-header__summary">
        <span class="plan-summary-text">{{ summaryText }}</span>
      </div>
    </div>
    <div v-show="!collapsed" class="plan-body">
      <!-- P1-1 (2026-10-20): contract_mismatch advisory 横幅——后端在 dag_run
        启动时对交付物契约做 advisory 校验（ValidatePlanStepContracts），
        结果经 system.notice 推送到此。非阻断：仅提示，仍可继续执行。 -->
      <div v-if="mismatch" class="plan-contract-warning" role="alert">
        <q-icon name="warning_amber" size="16px" class="plan-contract-warning__icon" />
        <div class="plan-contract-warning__main">
          <div class="plan-contract-warning__title">
            {{ mismatch.message || t('chat.v2.contractMismatchTitle') }}
          </div>
          <ul v-if="mismatch.warnings.length > 0" class="plan-contract-warning__list">
            <li v-for="(w, i) in mismatch.warnings.slice(0, 5)" :key="i">{{ w }}</li>
            <li v-if="mismatch.warnings.length > 5" class="plan-contract-warning__more">
              {{ t('chat.v2.contractMismatchMore', { count: mismatch.warnings.length - 5 }) }}
            </li>
          </ul>
        </div>
      </div>
      <ol v-if="steps.length > 0" class="plan-step-list">
        <li v-for="(step, idx) in steps" :key="step.ID" :class="['plan-step-item', `plan-step-item--${step.Status}`]">
          <div class="plan-step-item__index">{{ idx + 1 }}</div>
          <div class="plan-step-item__main">
            <div class="plan-step-item__label">{{ step.Label }}</div>
            <div v-if="step.Description" class="plan-step-item__desc">{{ step.Description }}</div>
            <div v-if="assigneeText(step)" class="plan-step-item__assignee" :title="assigneeTooltip(step)">
              👤 {{ assigneeText(step) }}
            </div>
          </div>
          <div class="plan-step-item__status">
            <span :class="['plan-step-item__icon', `plan-step-item__icon--${step.Status}`]">
              {{ statusIcon(step.Status) }}
            </span>
            <span class="plan-step-item__status-text">{{ statusText(step.Status) }}</span>
          </div>
        </li>
      </ol>
      <div v-else class="plan-empty">{{ t('chat.v2.graphStageEmpty') }}</div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { useActivityQueries } from '../../../features/chat/composables/useActivityQueries';
import type { PlanBoard, PlanStep, PlanStepStatus, PlanStatus } from '../../../features/chat/v2Types';

function useSafeI18n() {
  try {
    return useI18n();
  } catch {
    return { t: (key: string) => key };
  }
}

const props = defineProps<{ planBoard: PlanBoard }>();
const { t } = useSafeI18n();
const store = useActivityQueries();

// 从 store.getPlanBoardSteps 查询辅助获取最新 steps（独立 Map，反映最新状态）
const steps = computed(() => store.getPlanBoardSteps(props.planBoard.ID));

// P1-1: 交付物契约校验 advisory（contract_mismatch system.notice → store）。
const mismatch = computed(() => store.getContractMismatch(props.planBoard.ID));

// 折叠状态：默认展开。用户手动操作后 userToggled=true，不再自动变更。
const collapsed = ref(false);
const userToggled = ref(false);

const isAllCompleted = computed(() => steps.value.length > 0 && steps.value.every((s) => s.Status === 'completed'));

// 初始渲染时若全部完成自动折叠为摘要（需求 §A.4.1）
watch(
  () => props.planBoard.ID,
  () => {
    if (userToggled.value) return;
    collapsed.value = isAllCompleted.value;
  },
  { immediate: true },
);

function toggleCollapse() {
  userToggled.value = true;
  collapsed.value = !collapsed.value;
}

const summaryText = computed(() => {
  const total = steps.value.length;
  const done = steps.value.filter((s) => s.Status === 'completed').length;
  const failed = steps.value.filter((s) => s.Status === 'failed' || s.Status === 'partial_failure').length;
  if (failed > 0) return `${done}/${total} · ${failed} ${t('chat.v2.failedLabel')}`;
  if (done === total) return `✅ ${done}/${total}`;
  return `${done}/${total}`;
});

// PlanBoard.Status 派生自子 steps 状态（后端只发 plan_board.created，Status=planning）
const derivedStatus = computed<PlanStatus>(() => {
  if (steps.value.length === 0) return props.planBoard.Status || 'planning';
  const hasFailed = steps.value.some((s) => s.Status === 'failed');
  const hasPartial = steps.value.some((s) => s.Status === 'partial_failure');
  const allCompleted = steps.value.every((s) => s.Status === 'completed');
  const hasRunning = steps.value.some((s) => s.Status === 'running');
  if (allCompleted) return 'completed';
  if (hasFailed) return hasPartial || hasRunning ? 'partial_failure' : 'failed';
  if (hasPartial) return 'partial_failure';
  if (hasRunning) return 'executing';
  return 'planning';
});

// 状态图标（§B.4.3 视觉表）
function statusIcon(status: PlanStepStatus): string {
  const map: Record<string, string> = {
    pending: '○',
    running: '◐',
    completed: '✓',
    failed: '✗',
    skipped: '—',
    partial_failure: '⚠',
  };
  return map[status] || '○';
}

// 状态文本（i18n）
function statusText(status: PlanStepStatus): string {
  const map: Record<string, string> = {
    pending: t('chat.v2.statusPending'),
    running: t('chat.v2.statusRunning'),
    completed: t('chat.v2.statusCompleted'),
    failed: t('chat.v2.statusFailed'),
    skipped: t('chat.v2.statusSkipped'),
    partial_failure: t('chat.v2.statusPartialFailure'),
  };
  return map[status] || status;
}

// F3：分配摘要——优先显示 AssignedName（lead 显示名），多人团队追加 +n；
// 无 AssignedName 时退化到 agentKeys。
function assigneeText(step: PlanStep): string {
  const keys = step.AgentKeys ?? [];
  if (step.AssignedName) {
    return keys.length > 1 ? `${step.AssignedName} +${keys.length - 1}` : step.AssignedName;
  }
  return keys.join('、');
}

function assigneeTooltip(step: PlanStep): string {
  const parts: string[] = [];
  if (step.AgentKeys?.length) parts.push(step.AgentKeys.join(', '));
  if (step.MatchReason) parts.push(step.MatchReason);
  return parts.join('\n');
}
</script>

<style lang="sass" scoped>
.plan-board-card
  border: 1px solid var(--glass-border)
  border-radius: 8px
  margin: var(--nt-space-2) 0
  background: var(--glass-surface)

.plan-header
  display: flex
  align-items: center
  justify-content: space-between
  padding: var(--nt-space-2) var(--nt-space-3)
  cursor: pointer
  user-select: none
  border-bottom: 1px solid var(--glass-border)

  &:hover
    background: var(--glass-surface-hover)

  &__left
    display: flex
    align-items: center
    gap: var(--nt-space-2)

  &__icon
    color: var(--color-icon-muted)

  &__title
    font-size: var(--nt-fs-panel)
    font-weight: 600
    color: var(--color-text-primary)

  &__status
    margin-left: var(--nt-space-1)

  &__summary
    font-size: var(--nt-fs-caption)
    color: var(--color-text-secondary)

.plan-summary-text
  font-variant-numeric: tabular-nums

.plan-body
  padding: var(--nt-space-2) var(--nt-space-3)

.plan-contract-warning
  display: flex
  align-items: flex-start
  gap: var(--nt-space-2)
  padding: var(--nt-space-2) var(--nt-space-3)
  margin-bottom: var(--nt-space-2)
  border: 1px solid color-mix(in srgb, var(--color-warning) 40%, var(--glass-border))
  border-left-width: 3px
  border-radius: 6px
  background: var(--color-warning-soft)

  &__icon
    color: var(--color-warning)
    margin-top: calc(var(--nt-space-1) / 2)

  &__main
    flex: 1
    min-width: 0

  &__title
    font-size: var(--nt-fs-caption)
    font-weight: 600
    color: var(--color-warning)
    line-height: 1.4

  &__list
    margin: var(--nt-space-1) 0 0
    padding-left: var(--nt-space-4)
    font-size: var(--nt-fs-caption)
    color: var(--color-text-secondary)
    line-height: 1.5

    li
      word-break: break-word

  &__more
    list-style: none
    margin-left: -16px
    opacity: 0.8

.plan-step-list
  list-style: none
  margin: 0
  padding: 0
  display: flex
  flex-direction: column
  gap: var(--nt-space-1)

.plan-step-item
  display: flex
  align-items: flex-start
  gap: var(--nt-space-3)
  padding: var(--nt-space-1) var(--nt-space-2)
  border-radius: var(--nt-radius-s)
  transition: background 0.15s

  &:hover
    background: var(--glass-surface-hover)

  &__index
    flex-shrink: 0
    width: 22px
    height: 22px
    border-radius: 50%
    background: var(--glass-elevated)
    border: 1px solid var(--glass-border)
    display: flex
    align-items: center
    justify-content: center
    font-size: var(--nt-fs-micro)
    font-weight: 600
    color: var(--color-text-secondary)
    font-variant-numeric: tabular-nums

  &__main
    flex: 1
    min-width: 0

  &__label
    font-size: var(--nt-fs-panel)
    color: var(--color-text-primary)
    line-height: 1.4
    word-break: break-word

  &__desc
    font-size: var(--nt-fs-caption)
    color: var(--color-text-secondary)
    line-height: 1.4
    margin-top: calc(var(--nt-space-1) / 2)

  &__assignee
    font-size: var(--nt-fs-micro)
    color: var(--color-text-secondary)
    line-height: 1.4
    margin-top: calc(var(--nt-space-1) / 2)
    opacity: 0.85

  &__status
    flex-shrink: 0
    display: flex
    align-items: center
    gap: var(--nt-space-1)

  &__icon
    font-size: var(--nt-fs-body)
    line-height: 1

    &--pending
      color: var(--color-icon-muted)
    &--running
      color: var(--color-accent)
      animation: plan-step-pulse 2s ease-in-out infinite
    &--completed
      color: var(--color-success)
    &--failed
      color: var(--color-danger)
    &--skipped
      color: var(--color-icon-muted)
    &--partial_failure
      color: var(--color-warning)

  &__status-text
    font-size: var(--nt-fs-micro)
    color: var(--color-text-secondary)

  // 已完成的步骤加删除线
  &--completed &__label
    text-decoration: line-through
    color: var(--color-text-secondary)

  // 失败的步骤加红色左边框
  &--failed
    border-left: 2px solid var(--color-danger)
    padding-left: var(--nt-space-2)

@keyframes plan-step-pulse
  0%, 100%
    opacity: 1
  50%
    opacity: 0.6

.plan-empty
  font-size: var(--nt-fs-caption)
  color: var(--color-text-secondary)
  text-align: center
  padding: var(--nt-space-3)
</style>
