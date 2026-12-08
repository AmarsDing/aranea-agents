<template>
  <div class="cu-stream">
    <div class="cu-stream__header">
      <span class="cu-stream__title">{{ t('computeruse.stream.title') }}</span>
      <span v-if="sessionId" class="cu-stream__session">{{ sessionId }}</span>
      <span class="app-stat-chip op-num">{{ t('ops.traces.desktop.stepsCount', { n: steps.length }) }}</span>

      <div class="cu-stream__header-actions">
        <q-btn
          flat
          round
          dense
          size="sm"
          icon="refresh"
          :loading="loading"
          :aria-label="t('ops.common.refresh')"
          @click="refresh"
        >
          <q-tooltip>{{ t('ops.common.refresh') }}</q-tooltip>
        </q-btn>
        <button
          v-if="!readonly && killState !== 'killed'"
          type="button"
          class="cu-stream__kill"
          :disabled="killState === 'killing'"
          @click="onKill"
        >
          {{ killState === 'killing' ? t('computeruse.stream.killing') : t('computeruse.stream.kill') }}
        </button>
        <span v-else-if="killState === 'killed'" class="cu-stream__killed">{{ t('computeruse.stream.killed') }}</span>
      </div>
    </div>

    <div v-if="effectiveSidecarDown" class="cu-stream__sidecar">
      {{ t('computeruse.stream.sidecarDown') }}
    </div>

    <div v-if="error" class="cu-stream__error-banner">
      {{ t('ops.traces.desktop.stepLoadFailed', { msg: error }) }}
    </div>

    <div v-if="loading && steps.length === 0" class="cu-stream__empty">
      {{ t('ops.traces.desktop.loadingSteps') }}
    </div>

    <div v-else-if="steps.length === 0" class="cu-stream__empty">
      {{ t('computeruse.stream.empty') }}
    </div>

    <div v-for="step in steps" :key="step.stepIndex" class="cu-step" :class="`cu-step--${step.result}`">
      <div class="cu-step__head">
        <span class="cu-step__index">#{{ step.stepIndex }}</span>
        <span v-if="step.action" class="cu-step__action">{{ step.action }}</span>
        <span class="cu-step__target">{{ step.target || step.action }}</span>
        <span class="cu-step__badge" :class="`cu-step__badge--${step.path}`">{{ pathLabel(step.path) }}</span>
        <span v-if="step.degraded" class="cu-step__degraded">{{ t('computeruse.stream.degraded') }}</span>
        <span v-if="step.danger" class="cu-step__danger">{{ t('computeruse.stream.danger') }}</span>
        <span class="cu-step__duration">{{ step.durationMs }}ms</span>
      </div>
      <div class="cu-step__meta">
        <span class="cu-step__result" :class="`cu-step__result--${step.result}`">{{ resultLabel(step.result) }}</span>
        <span v-if="step.confirmedBy" class="cu-step__confirmed">
          {{ t('computeruse.stream.confirmedBy') }}: {{ step.confirmedBy }}
        </span>
        <span v-if="step.timestamp" class="cu-step__time op-num">{{ formatDate(step.timestamp) }}</span>
      </div>
      <div v-if="step.screenshotRef" class="cu-step__shot">{{ step.screenshotRef }}</div>
      <div v-if="step.error" class="cu-step__error">{{ step.error }}</div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, toRef } from 'vue';
import { useI18n } from 'vue-i18n';
import { useCuStepStream } from './useCuStepStream';
import { createComputerUseService } from '../../services/index';
import { formatDate } from '../monitor/utils';

const props = withDefaults(
  defineProps<{
    /** computeruse 会话 ID（事件 session_id 过滤 + 急停目标）。 */
    sessionId: string;
    /** 历史回放 / 监控页：隐藏急停。 */
    readonly?: boolean;
    /** 若父级已探测 sidecar 状态，可直接透传避免重复请求。 */
    sidecarDown?: boolean;
  }>(),
  { readonly: false, sidecarDown: undefined },
);

const { t } = useI18n();
const { steps, killState, kill, loading, error, refresh } = useCuStepStream(toRef(props, 'sessionId'));
const probedSidecarDown = ref(false);

const effectiveSidecarDown = computed(() =>
  props.sidecarDown !== undefined ? props.sidecarDown : probedSidecarDown.value,
);

const RESULT_LABEL_KEYS: Record<string, string> = {
  ok: 'computeruse.stream.result.ok',
  retry: 'computeruse.stream.result.retry',
  failed: 'computeruse.stream.result.failed',
  cancelled: 'computeruse.stream.result.cancelled',
};

const PATH_LABEL_KEYS: Record<string, string> = {
  a11y: 'computeruse.stream.path.a11y',
  vision: 'computeruse.stream.path.vision',
  vlm_direct: 'computeruse.stream.path.vlm_direct',
  grounder: 'computeruse.stream.path.grounder',
};

function resultLabel(result: string): string {
  const key = RESULT_LABEL_KEYS[result];
  return key ? t(key) : result;
}

function pathLabel(path: string): string {
  const key = PATH_LABEL_KEYS[path];
  return key ? t(key) : path;
}

async function onKill() {
  try {
    await kill();
  } catch {
    // 失败时 killState 已回退为 active 允许重试；错误提示由调用方/全局拦截处理。
  }
}

onMounted(async () => {
  if (props.sidecarDown !== undefined) return;
  try {
    const st = await createComputerUseService().GetComputerUseStatus({});
    probedSidecarDown.value = st.sidecar === 'down';
  } catch {
    probedSidecarDown.value = true;
  }
});
</script>

<style lang="sass" scoped>
.cu-stream
  border-radius: var(--nt-radius-m)
  border: 1px solid var(--nt-glass-border)
  background: var(--nt-glass-panel, var(--nt-glass-bg))
  font-size: var(--nt-fs-panel)

  &__header
    display: flex
    align-items: center
    gap: var(--nt-space-2)
    min-height: 36px
    padding: var(--nt-space-2) var(--nt-space-3)
    border-bottom: 1px solid var(--nt-border-1)

  &__title
    font-weight: 600
    color: var(--nt-text-0)
    white-space: nowrap

  &__session
    font-family: var(--nt-font-mono)
    font-variant-numeric: tabular-nums
    font-size: var(--nt-fs-micro)
    color: var(--nt-text-3)
    overflow: hidden
    text-overflow: ellipsis
    white-space: nowrap

  &__header-actions
    margin-left: auto
    display: inline-flex
    align-items: center
    gap: var(--nt-space-2)
    flex-shrink: 0

  &__kill
    padding: var(--nt-space-1) var(--nt-space-3)
    border: none
    border-radius: var(--nt-radius-s)
    font-size: var(--nt-fs-caption)
    font-weight: 600
    white-space: nowrap
    flex-shrink: 0
    cursor: pointer
    background: var(--nt-danger)
    color: var(--nt-on-accent)
    transition: opacity var(--nt-transition)

    &:hover
      opacity: 0.85

    &:focus-visible
      outline: var(--focus-ring)
      outline-offset: 2px

    &:disabled
      opacity: 0.5
      cursor: not-allowed

  &__killed
    font-size: var(--nt-fs-caption)
    font-weight: 600
    color: var(--nt-danger)

  &__empty
    padding: var(--nt-space-4)
    color: var(--nt-text-3)
    text-align: center
    font-size: var(--nt-fs-caption)

  &__sidecar
    padding: var(--nt-space-2) var(--nt-space-3)
    font-size: var(--nt-fs-caption)
    color: var(--nt-warn)
    border-bottom: 1px solid var(--nt-border-1)

  &__error-banner
    padding: var(--nt-space-2) var(--nt-space-3)
    font-size: var(--nt-fs-caption)
    color: var(--nt-danger)
    border-bottom: 1px solid var(--nt-border-1)

.cu-step
  padding: var(--nt-space-2) var(--nt-space-3)
  border-bottom: 1px solid var(--nt-border-0)

  &:last-child
    border-bottom: none

  &--failed
    border-left: 3px solid var(--nt-danger)

  &--cancelled
    border-left: 3px solid var(--nt-warn)

  &--ok
    border-left: 3px solid var(--nt-success)

  &--retry
    border-left: 3px solid var(--nt-warn)

  &__head
    display: flex
    align-items: center
    gap: var(--nt-space-2)
    min-width: 0

  &__index
    font-family: var(--nt-font-mono)
    font-variant-numeric: tabular-nums
    font-size: var(--nt-fs-micro)
    color: var(--nt-text-3)
    flex-shrink: 0

  &__action
    font-family: var(--nt-font-mono)
    font-size: var(--nt-fs-micro)
    padding: 1px var(--nt-space-1)
    border-radius: var(--nt-radius-s)
    background: var(--nt-tile-bg, var(--nt-data-raised))
    border: 1px solid var(--nt-border-1)
    color: var(--nt-text-2)
    flex-shrink: 0

  &__target
    color: var(--nt-text-0)
    font-weight: 500
    overflow: hidden
    text-overflow: ellipsis
    white-space: nowrap

  &__badge
    font-size: var(--nt-fs-micro)
    font-weight: 600
    padding: 0 var(--nt-space-1)
    border-radius: var(--nt-radius-s)
    flex-shrink: 0
    background: color-mix(in srgb, var(--nt-accent) 15%, transparent)
    color: var(--nt-accent)

    &--a11y
      background: color-mix(in srgb, var(--nt-success) 15%, transparent)
      color: var(--nt-success)

    &--vision,
    &--vlm_direct,
    &--grounder
      background: color-mix(in srgb, var(--nt-info) 15%, transparent)
      color: var(--nt-info)

  &__degraded
    font-size: var(--nt-fs-micro)
    font-weight: 600
    padding: 0 var(--nt-space-1)
    border-radius: var(--nt-radius-s)
    flex-shrink: 0
    background: color-mix(in srgb, var(--nt-warn) 20%, transparent)
    color: var(--nt-warn)

  &__danger
    font-size: var(--nt-fs-micro)
    font-weight: 600
    padding: 0 var(--nt-space-1)
    border-radius: var(--nt-radius-s)
    flex-shrink: 0
    background: var(--nt-danger)
    color: var(--nt-on-accent)

  &__duration
    margin-left: auto
    font-family: var(--nt-font-mono)
    font-variant-numeric: tabular-nums
    font-size: var(--nt-fs-micro)
    color: var(--nt-text-3)
    flex-shrink: 0

  &__meta
    display: flex
    align-items: center
    gap: var(--nt-space-2)
    margin-top: var(--nt-space-1)
    font-size: var(--nt-fs-micro)
    color: var(--nt-text-2)

  &__result--ok
    color: var(--nt-success)

  &__result--failed
    color: var(--nt-danger)

  &__result--retry,
  &__result--cancelled
    color: var(--nt-warn)

  &__time
    margin-left: auto
    color: var(--nt-text-3)

  &__error
    margin-top: var(--nt-space-1)
    font-size: var(--nt-fs-micro)
    color: var(--nt-danger)
    word-break: break-all

  &__shot
    margin-top: var(--nt-space-1)
    font-family: var(--nt-font-mono)
    font-size: var(--nt-fs-micro)
    color: var(--nt-text-3)
    overflow: hidden
    text-overflow: ellipsis
    white-space: nowrap
</style>
