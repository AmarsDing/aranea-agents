<template>
  <section
    class="decision-dock"
    :class="{
      'decision-dock--batch': batchMode,
      'decision-dock--busy': busy,
      'decision-dock--advisory': !batchMode && applicable === false,
    }"
    role="region"
    :aria-label="t('shell.approvalDock.ariaLabel')"
    :aria-busy="busy"
  >
    <!-- 第一行：目标身份 + 动作后果提示 + 理由快捷模板 -->
    <div class="decision-dock__top">
      <div class="decision-dock__context">
        <template v-if="batchMode">
          <span class="decision-dock__mode decision-dock__mode--batch">{{ t('shell.approvalDock.batchMode') }}</span>
          <strong class="decision-dock__count">{{
            t('shell.approvalDock.selectedCount', { n: selectedCount })
          }}</strong>
          <button class="decision-dock__link" type="button" @click="emit('clear-selection')">
            {{ t('shell.approvalDock.clearSelection') }}
          </button>
        </template>
        <template v-else-if="item">
          <span class="decision-dock__mode">{{ t('shell.approvalDock.singleMode') }}</span>
          <strong class="decision-dock__title" :title="item.title || item.id">{{ item.title || item.id }}</strong>
          <span class="decision-dock__consequence" :class="{ 'is-warn': applicable === false }">
            {{
              applicable === false
                ? t('shell.approvalDock.consequenceNotApplicable')
                : t('shell.approvalDock.consequenceApprove')
            }}
          </span>
        </template>
        <span v-else class="decision-dock__hint">{{ t('shell.approvalDock.noSelection') }}</span>
      </div>

      <div class="decision-dock__templates">
        <button
          v-for="template in reasonTemplates"
          :key="template.label"
          class="decision-dock__chip"
          type="button"
          :disabled="busy || (!item && !batchMode)"
          @click="applyTemplate(template.text)"
        >
          {{ template.label }}
        </button>
      </div>
    </div>

    <!-- 第二行：裁决理由输入 + 语义化通过/驳回/次要动作组（严格同行齐平） -->
    <div class="decision-dock__main">
      <div class="decision-dock__reason">
        <label class="decision-dock__sr" for="decision-dock-note">{{ t('shell.approvalDock.noteLabel') }}</label>
        <textarea
          id="decision-dock-note"
          ref="noteEl"
          class="decision-dock__textarea"
          :class="{ 'is-missing': noteMissing }"
          rows="1"
          :value="note"
          :placeholder="t('shell.approvalDock.notePlaceholder')"
          :disabled="busy || (!item && !batchMode)"
          @input="onNoteInput"
        />
        <span v-if="noteMissing" class="decision-dock__error" role="alert">
          {{ t('shell.approvalDock.noteRequiredInline') }}
        </span>
      </div>

      <div class="decision-dock__actions">
        <template v-if="batchMode">
          <button
            class="decision-dock__btn decision-dock__btn--primary"
            type="button"
            :disabled="busy"
            @click="emit('batch', 'approve')"
          >
            {{ t('shell.approvalDock.approve') }}
          </button>
          <button
            class="decision-dock__btn decision-dock__btn--danger"
            type="button"
            :disabled="busy"
            @click="onRejectClick(true)"
          >
            {{ t('shell.approvalDock.reject') }}
          </button>
        </template>
        <template v-else>
          <button
            class="decision-dock__btn decision-dock__btn--primary"
            type="button"
            :disabled="busy || !item || applicable === false"
            aria-keyshortcuts="A"
            :title="
              applicable === false
                ? t('shell.approvalDock.approveDisabledTip')
                : `${t('shell.approvalDock.approve')} (A)`
            "
            @click="emit('decide', 'approve')"
          >
            {{ t('shell.approvalDock.approve') }}
          </button>
          <button
            class="decision-dock__btn decision-dock__btn--danger"
            type="button"
            :disabled="busy || !item"
            aria-keyshortcuts="R"
            :title="`${t('shell.approvalDock.reject')} (R)`"
            @click="onRejectClick(false)"
          >
            {{ t('shell.approvalDock.reject') }}
          </button>
          <span class="decision-dock__divider" aria-hidden="true" />
          <button
            v-if="item?.kind === 'task_review'"
            class="decision-dock__btn decision-dock__btn--ghost"
            type="button"
            :disabled="busy || !item"
            @click="emit('decide', 'archive')"
          >
            {{ t('shell.approvalDock.archive') }}
          </button>
          <button
            class="decision-dock__btn decision-dock__btn--ghost"
            type="button"
            :disabled="busy || !item"
            aria-keyshortcuts="J"
            :title="`${t('shell.approvalDock.next')} (J)`"
            @click="emit('next')"
          >
            {{ t('shell.approvalDock.next') }}
          </button>
        </template>
        <span v-if="busy" class="decision-dock__busy" role="status">{{ t('shell.approvalDock.submitting') }}</span>
      </div>
    </div>

    <div v-if="batchRunning" class="decision-dock__progress" role="status">
      <div class="decision-dock__bar">
        <i :style="{ width: `${progressPercent}%` }" />
      </div>
      <span class="mono">{{ t('shell.approvalDock.batchProgress', { done: batchDone, total: batchTotal }) }}</span>
    </div>

    <div v-if="outcomes.length && !batchRunning" class="decision-dock__results" role="status" aria-live="polite">
      <div class="decision-dock__results-head">
        <strong>{{ t('shell.approvalDock.resultsTitle') }}</strong>
        <span class="decision-dock__counts mono">
          {{ t('shell.approvalDock.batchDone', { ok: doneCount, conflict: conflictCount, failed: failedCount }) }}
        </span>
        <button class="decision-dock__link" type="button" @click="emit('dismiss-results')">
          {{ t('shell.approvalDock.dismissResults') }}
        </button>
      </div>

      <div v-if="failedOutcomes.length" class="decision-dock__failed">
        <span class="decision-dock__failed-title">{{ t('shell.approvalDock.failedTitle') }}</span>
        <ul class="decision-dock__failed-list">
          <li v-for="outcome in failedOutcomes" :key="outcome.key">
            <span class="decision-dock__failed-item">{{ outcome.title }}</span>
            <span class="decision-dock__failed-msg mono">{{ outcome.message || '—' }}</span>
          </li>
        </ul>
        <button class="decision-dock__btn decision-dock__btn--ghost" type="button" @click="emit('retry-failed')">
          {{ t('shell.approvalDock.retryFailed', { n: failedOutcomes.length }) }}
        </button>
      </div>

      <div v-if="conflictOutcomes.length" class="decision-dock__conflicts">
        {{ t('shell.approvalDock.conflictsTitle') }}：{{ conflictTitles }}
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
/**
 * DecisionDock：审批页常驻裁决坞（紧凑双行蓝图操作舱）。
 *
 * 交互合同：
 * - 单条模式：通过 / 驳回（理由必填）/ 归档（仅 task_review）/ 下一条；
 * - 仅巡检诊断条目（applicable=false）：明确提示无自动补丁，禁用「通过」防 400，引导驳回关闭；
 * - 批量模式（已勾选 > 0）：批量通过 / 批量驳回（共用一条理由）/ 清除选择；
 * - 处理中：aria-busy + 进度条 + 按钮禁用；
 * - 已处理 / 冲突（409）/ 失败逐条列出，失败项可只重试失败项。
 */
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import type { DecisionOutcome } from '../../features/approval/useApprovalsPage';
import type { ApprovalItemRow, DecideAction } from '../../features/approval/types';

const props = withDefaults(
  defineProps<{
    item: ApprovalItemRow | null;
    note: string;
    deciding: boolean;
    selectedCount: number;
    batchRunning: boolean;
    batchDone: number;
    batchTotal: number;
    outcomes: DecisionOutcome[];
    /** 当前选中条是否携带可自动应用的修改补丁；null/undefined 默认允许。 */
    applicable?: boolean | null;
  }>(),
  {
    applicable: null,
  },
);

const emit = defineEmits<{
  (event: 'update:note', value: string): void;
  (event: 'decide', action: DecideAction): void;
  (event: 'batch', action: DecideAction): void;
  (event: 'clear-selection'): void;
  (event: 'next'): void;
  (event: 'retry-failed'): void;
  (event: 'dismiss-results'): void;
}>();

const { t } = useI18n();
const noteEl = ref<HTMLTextAreaElement | null>(null);
const noteMissing = ref(false);

const batchMode = computed(() => props.selectedCount > 0);
const busy = computed(() => props.deciding || props.batchRunning);
const progressPercent = computed(() =>
  props.batchTotal > 0 ? Math.round((props.batchDone / props.batchTotal) * 100) : 0,
);

const doneCount = computed(() => props.outcomes.filter((entry) => entry.status === 'done').length);
const conflictOutcomes = computed(() => props.outcomes.filter((entry) => entry.status === 'conflict'));
const failedOutcomes = computed(() => props.outcomes.filter((entry) => entry.status === 'failed'));
const conflictCount = computed(() => conflictOutcomes.value.length);
const failedCount = computed(() => failedOutcomes.value.length);
const conflictTitles = computed(() => conflictOutcomes.value.map((entry) => entry.title).join('、'));

const reasonTemplates = computed(() => [
  { label: t('shell.approvalDock.reasonInsufficient'), text: t('shell.approvalDock.reasonInsufficient') },
  { label: t('shell.approvalDock.reasonRisk'), text: t('shell.approvalDock.reasonRisk') },
  { label: t('shell.approvalDock.reasonMismatch'), text: t('shell.approvalDock.reasonMismatch') },
]);

watch(
  () => [props.note, props.item?.id],
  () => {
    if (props.note.trim() || !props.item) noteMissing.value = false;
  },
);

function onNoteInput(event: Event) {
  noteMissing.value = false;
  emit('update:note', (event.target as HTMLTextAreaElement).value);
}

function applyTemplate(text: string) {
  noteMissing.value = false;
  const current = props.note.trim();
  emit('update:note', current ? `${current}；${text}` : text);
}

function onRejectClick(isBatch: boolean) {
  if (!props.note.trim()) {
    noteMissing.value = true;
    noteEl.value?.focus();
  }
  if (isBatch) emit('batch', 'reject');
  else emit('decide', 'reject');
}

function focusNote(markMissing = false) {
  if (markMissing) noteMissing.value = true;
  noteEl.value?.focus();
}

defineExpose({ focusNote });
</script>

<style scoped lang="sass">
.decision-dock
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)
  padding: var(--nt-space-3) var(--nt-space-4)
  border: 1px solid var(--nt-glass-border)
  border-radius: var(--nt-radius-l)
  background: var(--nt-glass-bg, var(--nt-data-bg))
  box-shadow: inset 0 1px 0 var(--nt-glass-highlight), var(--nt-shadow-depth)
  backdrop-filter: var(--nt-glass-filter)
  -webkit-backdrop-filter: var(--nt-glass-filter)
  color: var(--nt-text-1)

.decision-dock--batch
  border-color: var(--nt-accent-border)
  box-shadow: inset 0 1px 0 var(--nt-glass-highlight), var(--nt-glow-soft), var(--nt-shadow-depth)

.decision-dock--advisory
  border-color: color-mix(in srgb, var(--nt-warn) 34%, var(--nt-glass-border))

.decision-dock__top
  display: flex
  flex-wrap: wrap
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-2) var(--nt-space-3)

.decision-dock__context
  display: flex
  flex-wrap: wrap
  align-items: center
  gap: var(--nt-space-2)
  min-width: 0
  flex: 1 1 280px

.decision-dock__mode
  flex: none
  display: inline-flex
  align-items: center
  height: 20px
  padding: 0 var(--nt-space-2)
  border-radius: var(--nt-radius-s)
  background: var(--nt-tile-bg)
  border: 1px solid var(--nt-border-0)
  font-size: var(--nt-fs-micro)
  font-weight: 600
  color: var(--nt-text-2)
  line-height: 1

.decision-dock__mode--batch
  background: var(--nt-accent-soft)
  border-color: var(--nt-accent-border)
  color: var(--nt-accent)

.decision-dock__title,
.decision-dock__count
  color: var(--nt-text-0)
  font-size: var(--nt-fs-panel)
  font-weight: 600
  line-height: 1.35
  max-width: 320px
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap

.decision-dock__consequence
  font-size: var(--nt-fs-micro)
  color: var(--nt-text-3)
  line-height: 1.3

  &.is-warn
    color: var(--nt-warn)
    font-weight: 500

.decision-dock__hint
  color: var(--nt-text-2)
  font-size: var(--nt-fs-body)

.decision-dock__templates
  display: flex
  flex-wrap: wrap
  align-items: center
  gap: var(--nt-space-1)

.decision-dock__chip
  height: 24px
  padding: 0 var(--nt-space-2)
  border: 1px solid var(--nt-border-1)
  border-radius: var(--nt-radius-pill)
  background: var(--nt-tile-bg)
  color: var(--nt-text-2)
  font-size: var(--nt-fs-micro)
  line-height: 1
  white-space: nowrap
  cursor: pointer
  transition: border-color var(--nt-transition), color var(--nt-transition), background-color var(--nt-transition)

  &:not(:disabled):hover
    border-color: var(--nt-accent-border)
    background: var(--nt-accent-soft)
    color: var(--nt-accent)

  &:disabled
    opacity: 0.45
    cursor: not-allowed

  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 2px

.decision-dock__main
  display: flex
  align-items: flex-start
  gap: var(--nt-space-3)

.decision-dock__reason
  display: flex
  flex: 1 1 auto
  flex-direction: column
  gap: var(--nt-space-1)
  min-width: 0

.decision-dock__sr
  position: absolute
  width: 1px
  height: 1px
  padding: 0
  margin: 0
  overflow: hidden
  clip-path: inset(50%)
  white-space: nowrap
  border: 0

.decision-dock__textarea
  width: 100%
  resize: vertical
  min-height: 40px
  padding: var(--nt-space-2) var(--nt-space-3)
  border: 1px solid var(--nt-field-border, var(--nt-border-1))
  border-radius: var(--nt-radius-m)
  background: var(--nt-field-bg, var(--nt-bg-2))
  color: var(--nt-text-0)
  font-family: var(--nt-font-sans)
  font-size: var(--nt-fs-body)
  line-height: 1.45
  transition: border-color var(--nt-transition), box-shadow var(--nt-transition)

  &::placeholder
    color: var(--nt-text-3)

  &:hover:not(:disabled)
    border-color: var(--nt-border-2)

  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 2px
    border-color: var(--nt-accent-border)

  &.is-missing
    border-color: var(--nt-danger)
    background: color-mix(in srgb, var(--nt-danger) 6%, var(--nt-field-bg, var(--nt-bg-2)))

  &:disabled
    opacity: 0.55
    cursor: not-allowed

.decision-dock__error
  color: var(--nt-danger)
  font-size: var(--nt-fs-micro)
  line-height: 1.35

.decision-dock__actions
  display: flex
  flex: none
  flex-wrap: nowrap
  align-items: center
  gap: var(--nt-space-2)

.decision-dock__divider
  width: 1px
  height: 22px
  background: var(--nt-border-1)
  flex: none

.decision-dock__btn
  display: inline-flex
  align-items: center
  justify-content: center
  gap: var(--nt-space-1)
  min-height: 40px
  padding: 0 var(--nt-space-4)
  border-radius: var(--nt-radius-m)
  border: 1px solid transparent
  font-size: var(--nt-fs-panel)
  font-weight: 600
  white-space: nowrap
  flex-shrink: 0
  cursor: pointer
  touch-action: manipulation
  transition: background var(--nt-transition), border-color var(--nt-transition), color var(--nt-transition), box-shadow var(--nt-transition)

  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 2px

  &:disabled
    cursor: not-allowed
    opacity: 0.42

.decision-dock__btn--primary
  background: color-mix(in srgb, var(--nt-success) 15%, transparent)
  border-color: color-mix(in srgb, var(--nt-success) 50%, transparent)
  color: var(--nt-success)
  box-shadow: inset 0 1px 0 var(--nt-glass-highlight)

  &::before
    content: '✓'
    font-size: var(--nt-fs-caption)
    line-height: 1

  &:not(:disabled):hover
    background: color-mix(in srgb, var(--nt-success) 24%, transparent)
    border-color: color-mix(in srgb, var(--nt-success) 78%, transparent)
    box-shadow: inset 0 1px 0 var(--nt-glass-highlight), var(--nt-glow-soft)

.decision-dock__btn--danger
  background: color-mix(in srgb, var(--nt-danger) 14%, transparent)
  border-color: color-mix(in srgb, var(--nt-danger) 48%, transparent)
  color: var(--nt-danger)
  box-shadow: inset 0 1px 0 var(--nt-glass-highlight)

  &::before
    content: '✕'
    font-size: var(--nt-fs-micro)
    line-height: 1

  &:not(:disabled):hover
    background: color-mix(in srgb, var(--nt-danger) 24%, transparent)
    border-color: color-mix(in srgb, var(--nt-danger) 76%, transparent)

.decision-dock__btn--ghost
  background: var(--button-secondary-bg)
  border-color: var(--button-secondary-border)
  color: var(--button-secondary-text)
  padding: 0 var(--nt-space-3)

  &:not(:disabled):hover
    background: var(--button-secondary-hover)
    border-color: var(--button-secondary-border-hover)
    color: var(--nt-text-0)

@media (pointer: coarse)
  .decision-dock__btn
    min-height: 44px

@media (max-width: 900px)
  .decision-dock
    padding: var(--nt-space-3)

  .decision-dock__main
    flex-direction: column
    align-items: stretch

  .decision-dock__actions
    flex-wrap: wrap
    justify-content: flex-end

.decision-dock__busy
  font-size: var(--nt-fs-caption)
  color: var(--nt-text-2)
  white-space: nowrap

.decision-dock__progress
  display: flex
  align-items: center
  gap: var(--nt-space-3)
  font-size: var(--nt-fs-caption)
  color: var(--nt-text-2)

.decision-dock__bar
  flex: 1
  height: 4px
  border-radius: var(--nt-radius-pill)
  background: var(--nt-bg-3)
  overflow: hidden

  i
    display: block
    height: 100%
    background: var(--nt-accent)
    transition: width 160ms ease

.decision-dock__results
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)
  padding-top: var(--nt-space-2)
  border-top: 1px solid var(--nt-border-1)
  font-size: var(--nt-fs-caption)

.decision-dock__results-head
  display: flex
  flex-wrap: wrap
  align-items: center
  gap: var(--nt-space-3)
  color: var(--nt-text-1)

.decision-dock__counts
  color: var(--nt-text-2)

.decision-dock__failed
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)

.decision-dock__failed-title
  color: var(--nt-danger)

.decision-dock__failed-list
  margin: 0
  padding-left: var(--nt-space-4)
  display: flex
  flex-direction: column
  gap: var(--nt-space-1)

  li
    display: flex
    gap: var(--nt-space-2)
    flex-wrap: wrap

.decision-dock__failed-item
  color: var(--nt-text-0)

.decision-dock__failed-msg
  color: var(--nt-text-2)

.decision-dock__conflicts
  color: var(--nt-text-2)

.decision-dock__link
  padding: 0
  border: none
  background: transparent
  color: var(--nt-accent)
  font-size: var(--nt-fs-caption)
  cursor: pointer
  text-decoration: underline

  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 2px

.mono
  font-family: var(--nt-font-mono)
  font-variant-numeric: tabular-nums
</style>
