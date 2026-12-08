<template>
  <article
    class="monitor-alert-rule-row"
    :class="[
      `monitor-alert-rule-row--${rule.severity || 'warning'}`,
      { 'is-disabled': !rule.enabled, 'has-error': validationIssues.length > 0 },
    ]"
  >
    <!-- 顶部单行头：开关 + 名称 + 实时状态 + 快捷动作 -->
    <div class="rule-card__head">
      <q-toggle v-model="rule.enabled" dense :aria-label="t('monitorPage.alerts.rule.enabled')" />
      <q-input
        v-model="rule.name"
        dense
        outlined
        hide-bottom-space
        class="rule-card__name app-glass-control"
        :error="hasFieldError('name')"
        :placeholder="t('monitorPage.alerts.rule.name')"
        :aria-label="t('monitorPage.alerts.rule.name')"
      />
      <span class="rule-state-pill" :class="`rule-state-pill--${stateMeta.tone}`">
        <span class="op-dot" :class="`op-dot--${stateMeta.dotTone}`" aria-hidden="true" />
        {{ stateMeta.label }}
      </span>
      <q-btn
        flat
        dense
        round
        size="sm"
        icon="content_copy"
        class="rule-card__icon-btn"
        :aria-label="t('monitorPage.alerts.rule.duplicate')"
        @click="$emit('duplicate')"
      >
        <q-tooltip>{{ t('monitorPage.alerts.rule.duplicate') }}</q-tooltip>
      </q-btn>
      <q-btn
        flat
        dense
        round
        size="sm"
        icon="delete_outline"
        class="rule-card__delete"
        :aria-label="t('monitorPage.alerts.rule.delete')"
        @click="$emit('remove')"
      >
        <q-tooltip>{{ t('monitorPage.alerts.rule.delete') }}</q-tooltip>
      </q-btn>
    </div>

    <!-- 实时读数与阈值对比条 + 运行时触发遥测 -->
    <div v-if="selectedMetric || hasRuntimeMeta" class="rule-telemetry">
      <div v-if="selectedMetric" class="rule-telemetry__gauge">
        <div class="rule-telemetry__nums op-num">
          <span class="rule-telemetry__curr">
            {{ t('monitorPage.alerts.rule.currentValue') }}
            <strong>{{ formatMetricValue(selectedMetric.unit, selectedMetric.current_value) }}</strong>
          </span>
          <span class="rule-telemetry__sep">/</span>
          <span class="rule-telemetry__thresh">
            {{ t('monitorPage.alerts.rule.thresholdShort') }}
            {{ formatMetricValue(selectedMetric.unit, Number(rule.threshold) || 0) }}
          </span>
        </div>
        <div class="rule-telemetry__track" aria-hidden="true">
          <i
            class="rule-telemetry__fill"
            :class="`rule-telemetry__fill--${gaugeTone}`"
            :style="{ width: `${gaugePercent}%` }"
          />
        </div>
      </div>

      <div v-if="hasRuntimeMeta" class="rule-telemetry__meta op-num">
        <span v-if="rule.last_fired_at" class="rule-telemetry__chip">
          {{
            t('monitorPage.alerts.rule.lastFiredAt', {
              time: formatDate(rule.last_fired_at),
              value: formatMetricValue(selectedMetric?.unit ?? '', rule.last_fired_value),
            })
          }}
        </span>
        <span v-if="rule.recovered_at" class="rule-telemetry__chip rule-telemetry__chip--ok">
          {{ t('monitorPage.alerts.rule.recoveredAt', { time: formatDate(rule.recovered_at) }) }}
        </span>
      </div>
    </div>

    <!-- 分区 1：监控条件（3 列均衡铺满） -->
    <div class="rule-section-head">
      <q-icon name="monitor_heart" size="14px" aria-hidden="true" />
      <span>{{ t('monitorPage.alerts.rule.monitorSection') }}</span>
    </div>

    <div class="rule-grid-monitor">
      <div class="op-form-field">
        <span class="op-form-field__label">
          {{ t('monitorPage.alerts.rule.metric') }}
          <button
            v-if="selectedMetric"
            type="button"
            class="app-hint-btn"
            :aria-label="t('monitorPage.alerts.rule.metric')"
          >
            <q-icon name="error_outline" size="15px" aria-hidden="true" />
            <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="380px">
              {{ metricDescription(selectedMetric) }} ·
              {{
                t('monitorPage.alerts.catalog.suggested', {
                  threshold: formatMetricValue(selectedMetric.unit, selectedMetric.suggested_threshold),
                  window: selectedMetric.default_window_minutes,
                })
              }}
            </q-tooltip>
          </button>
        </span>
        <q-select
          :model-value="rule.metric_key"
          dense
          outlined
          hide-bottom-space
          emit-value
          map-options
          class="app-glass-control"
          :error="hasFieldError('metric_key')"
          :options="metricOptions"
          :aria-label="t('monitorPage.alerts.rule.metric')"
          @update:model-value="onMetricChange"
        />
      </div>

      <div class="op-form-field">
        <span class="op-form-field__label">
          {{ t('monitorPage.alerts.rule.threshold') }}
          <button
            v-if="thresholdHint"
            type="button"
            class="app-hint-btn"
            :aria-label="t('monitorPage.alerts.rule.threshold')"
          >
            <q-icon name="error_outline" size="15px" aria-hidden="true" />
            <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="320px">
              {{ thresholdHint }}
            </q-tooltip>
          </button>
          <button v-if="canApplySuggested" type="button" class="rule-suggest-btn" @click="applySuggestedDefaults">
            {{ t('monitorPage.alerts.rule.useSuggested') }}
          </button>
        </span>
        <q-input
          :model-value="rule.threshold"
          dense
          outlined
          hide-bottom-space
          type="number"
          step="any"
          min="0"
          class="app-glass-control"
          :error="hasFieldError('threshold')"
          :aria-label="t('monitorPage.alerts.rule.threshold')"
          @update:model-value="onThresholdChange"
        >
          <template v-if="selectedMetric?.unit === 'ratio'" #append>
            <span class="rule-ratio-suffix op-num"> = {{ ((Number(rule.threshold) || 0) * 100).toFixed(1) }}% </span>
          </template>
        </q-input>
      </div>

      <div class="op-form-field">
        <span class="op-form-field__label">
          {{ t('monitorPage.alerts.rule.window') }}
          <button type="button" class="app-hint-btn" :aria-label="t('monitorPage.alerts.rule.window')">
            <q-icon name="error_outline" size="15px" aria-hidden="true" />
            <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="320px">
              {{ t('monitorPage.alerts.rule.windowHint') }}
            </q-tooltip>
          </button>
        </span>
        <q-input
          :model-value="rule.window_minutes"
          dense
          outlined
          hide-bottom-space
          type="number"
          min="1"
          max="10080"
          class="app-glass-control"
          :error="hasFieldError('window_minutes')"
          :aria-label="t('monitorPage.alerts.rule.window')"
          @update:model-value="onWindowChange"
        />
      </div>
    </div>

    <!-- 分区 2：级别与通知（2 行均衡铺满，涵盖 reminder_minutes） -->
    <div class="rule-section-head rule-section-head--spaced">
      <q-icon name="notifications" size="14px" aria-hidden="true" />
      <span>{{ t('monitorPage.alerts.rule.notifySection') }}</span>
      <button type="button" class="app-hint-btn" :aria-label="t('monitorPage.alerts.rule.notifySection')">
        <q-icon name="error_outline" size="15px" aria-hidden="true" />
        <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="360px">
          {{ t('monitorPage.alerts.rule.notifyHint') }}
        </q-tooltip>
      </button>
    </div>

    <div class="rule-grid-notify-top">
      <div class="op-form-field">
        <span class="op-form-field__label">{{ t('monitorPage.alerts.rule.severity') }}</span>
        <q-select
          v-model="rule.severity"
          dense
          outlined
          hide-bottom-space
          emit-value
          map-options
          class="app-glass-control"
          :options="severityOptions"
          :aria-label="t('monitorPage.alerts.rule.severity')"
        />
      </div>

      <div class="op-form-field">
        <span class="op-form-field__label">
          {{ t('monitorPage.alerts.rule.cooldown') }}
          <button type="button" class="app-hint-btn" :aria-label="t('monitorPage.alerts.rule.cooldown')">
            <q-icon name="error_outline" size="15px" aria-hidden="true" />
            <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="320px">
              {{ t('monitorPage.alerts.rule.cooldownHint') }}
            </q-tooltip>
          </button>
        </span>
        <q-input
          v-model.number="rule.cooldown_minutes"
          dense
          outlined
          hide-bottom-space
          type="number"
          min="0"
          class="app-glass-control"
          :error="hasFieldError('cooldown_minutes')"
          :aria-label="t('monitorPage.alerts.rule.cooldown')"
        />
      </div>

      <div class="op-form-field">
        <span class="op-form-field__label">
          {{ t('monitorPage.alerts.rule.reminder') }}
          <button type="button" class="app-hint-btn" :aria-label="t('monitorPage.alerts.rule.reminder')">
            <q-icon name="error_outline" size="15px" aria-hidden="true" />
            <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="320px">
              {{ t('monitorPage.alerts.rule.reminderHint') }}
            </q-tooltip>
          </button>
        </span>
        <q-input
          v-model.number="rule.reminder_minutes"
          dense
          outlined
          hide-bottom-space
          type="number"
          min="0"
          placeholder="30"
          class="app-glass-control"
          :error="hasFieldError('reminder_minutes')"
          :aria-label="t('monitorPage.alerts.rule.reminder')"
        />
      </div>
    </div>

    <div class="rule-grid-notify-bottom">
      <div class="op-form-field">
        <span class="op-form-field__label">{{ t('monitorPage.alerts.rule.channel') }}</span>
        <q-select
          v-model="rule.notify_channel_id"
          dense
          outlined
          hide-bottom-space
          emit-value
          map-options
          clearable
          clear-value=""
          class="app-glass-control"
          :options="channelOptions"
          :aria-label="t('monitorPage.alerts.rule.channel')"
        />
      </div>

      <div class="op-form-field">
        <span class="op-form-field__label">{{ t('monitorPage.alerts.rule.webhook') }}</span>
        <q-input
          v-model="rule.notify_webhook_url"
          dense
          outlined
          hide-bottom-space
          placeholder="https://hooks.example.com/..."
          class="app-glass-control sys-mono-input"
          :error="hasFieldError('notify_webhook_url')"
          :aria-label="t('monitorPage.alerts.rule.webhook')"
        />
      </div>
    </div>

    <!-- 实时校验错误（阻塞保存时就地提示） -->
    <div v-if="validationIssues.length > 0" class="rule-card__errors" role="alert">
      <q-icon name="error_outline" size="15px" aria-hidden="true" />
      <span>{{ validationMessages.join(' · ') }}</span>
    </div>
  </article>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import type { AlertMetricInfo, MonitorAlertRule } from '../../features/monitor/types';
import { alertRuleStateOf, formatDate, formatMetricValue, metricI18nKey } from '../../features/monitor/utils';
import type { AlertRuleValidationIssue } from '../../features/monitor/alertRuleValidation';

const rule = defineModel<MonitorAlertRule>('rule', { required: true });

const props = withDefaults(
  defineProps<{
    metrics: AlertMetricInfo[];
    channelOptions: { label: string; value: string }[];
    validationIssues?: AlertRuleValidationIssue[];
  }>(),
  { validationIssues: () => [] },
);

defineEmits<{
  duplicate: [];
  remove: [];
}>();

const { t, te } = useI18n();

const metricsByKey = computed(() => new Map(props.metrics.map((m) => [m.key, m])));
const selectedMetric = computed(() => metricsByKey.value.get(rule.value.metric_key));

const errorFields = computed(() => new Set(props.validationIssues.map((i) => i.field)));
function hasFieldError(field: AlertRuleValidationIssue['field']): boolean {
  return errorFields.value.has(field);
}

const validationMessages = computed(() =>
  props.validationIssues.map((issue) => t(`monitorPage.alerts.validation.${issue.code}`)),
);

const hasRuntimeMeta = computed(() => Boolean(rule.value.last_fired_at || rule.value.recovered_at));

const gaugePercent = computed(() => {
  const m = selectedMetric.value;
  const threshold = Number(rule.value.threshold);
  if (!m || !Number.isFinite(threshold) || threshold <= 0) return 0;
  const pct = (m.current_value / threshold) * 100;
  return Math.max(0, Math.min(100, Math.round(pct)));
});

const gaugeTone = computed<'ok' | 'watch' | 'alert'>(() => {
  if (gaugePercent.value >= 100) return 'alert';
  if (gaugePercent.value >= 75) return 'watch';
  return 'ok';
});

const canApplySuggested = computed(() => {
  const m = selectedMetric.value;
  if (!m) return false;
  return (
    Number(rule.value.threshold) !== m.suggested_threshold ||
    Number(rule.value.window_minutes) !== m.default_window_minutes
  );
});

const metricOptions = computed(() => {
  const options = props.metrics.map((m) => ({ label: `${metricName(m)} (${m.key})`, value: m.key }));
  // Legacy rules may target a metric that is no longer registered; keep the
  // raw key selectable so the form never silently drops it.
  if (rule.value.metric_key && !metricsByKey.value.has(rule.value.metric_key)) {
    options.push({
      label: `${rule.value.metric_key} (${t('monitorPage.alerts.rule.unknownMetric')})`,
      value: rule.value.metric_key,
    });
  }
  return options;
});

const severityOptions = computed(() => [
  { label: t('monitorPage.alerts.severity.info'), value: 'info' },
  { label: t('monitorPage.alerts.severity.warning'), value: 'warning' },
  { label: t('monitorPage.alerts.severity.critical'), value: 'critical' },
]);

const stateMeta = computed(() => {
  const state = alertRuleStateOf(rule.value, selectedMetric.value);
  switch (state) {
    case 'firing':
      return { tone: 'firing', dotTone: 'alert', label: t('monitorPage.alerts.rule.state.firing') };
    case 'disabled':
      return { tone: 'idle', dotTone: 'off', label: t('monitorPage.alerts.rule.state.disabled') };
    case 'unknown':
      return { tone: 'error', dotTone: 'alert', label: t('monitorPage.alerts.rule.state.unknown') };
    default:
      return { tone: 'ok', dotTone: 'ok', label: t('monitorPage.alerts.rule.state.ok') };
  }
});

const thresholdHint = computed(() => {
  if (selectedMetric.value?.unit !== 'ratio') return '';
  const pct = ((Number(rule.value.threshold) || 0) * 100).toFixed(1);
  return t('monitorPage.alerts.rule.thresholdRatioHint', { value: pct });
});

function metricName(m: AlertMetricInfo): string {
  const key = metricI18nKey(m.key, 'name');
  return te(key) ? t(key) : m.name;
}

function metricDescription(m: AlertMetricInfo): string {
  const key = metricI18nKey(m.key, 'description');
  return te(key) ? t(key) : m.description;
}

function onMetricChange(key: string) {
  rule.value.metric_key = key;
  // 切换指标后清除旧的服务端 firing_state，立即按新指标重算实时预览状态
  rule.value.firing_state = '';
  const m = metricsByKey.value.get(key);
  if (!m) return;
  if (!rule.value.name.trim()) {
    rule.value.name = metricName(m);
  }
  rule.value.threshold = m.suggested_threshold;
  rule.value.window_minutes = m.default_window_minutes;
}

function onThresholdChange(val: string | number | null) {
  rule.value.threshold = val === '' || val === null ? 0 : Number(val);
  // 阈值变化后清掉旧服务端 firing_state，使状态徽章即时反映新阈值
  rule.value.firing_state = '';
}

function onWindowChange(val: string | number | null) {
  rule.value.window_minutes = val === '' || val === null ? 0 : Number(val);
  rule.value.firing_state = '';
}

function applySuggestedDefaults() {
  const m = selectedMetric.value;
  if (!m) return;
  rule.value.threshold = m.suggested_threshold;
  rule.value.window_minutes = m.default_window_minutes;
  rule.value.firing_state = '';
}
</script>

<style scoped lang="sass">
.monitor-alert-rule-row
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)
  padding: var(--nt-space-4)
  border-radius: var(--nt-radius-l)
  border: 1px solid var(--nt-border-1)
  border-left: 3px solid transparent
  background: color-mix(in srgb, var(--nt-bg-2) 48%, var(--nt-bg-1))
  transition: border-color var(--nt-transition), opacity var(--nt-transition)

  &--info
    border-left-color: var(--nt-info)

  &--warning
    border-left-color: var(--nt-warn)

  &--critical
    border-left-color: var(--nt-danger)

  &.is-disabled
    opacity: 0.72

  &.has-error
    border-color: color-mix(in srgb, var(--nt-danger) 50%, var(--nt-border-1))

body:not(.body--dark) .monitor-alert-rule-row
  background: var(--nt-bg-1)

.rule-card__head
  display: flex
  align-items: center
  gap: var(--nt-space-2)

.rule-card__name
  flex: 1 1 auto
  min-width: 0

.rule-card__icon-btn
  color: var(--nt-text-2)
  flex: none

  &:hover
    color: var(--nt-accent)

.rule-card__delete
  color: var(--nt-danger)
  flex: none

.rule-telemetry
  display: flex
  flex-wrap: wrap
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-2) var(--nt-space-4)
  padding: var(--nt-space-2) var(--nt-space-3)
  border: 1px solid var(--nt-border-0)
  border-radius: var(--nt-radius-m)
  background: var(--nt-data-inset)

  &__gauge
    display: flex
    align-items: center
    gap: var(--nt-space-3)
    flex: 1 1 260px
    min-width: 0

  &__nums
    display: inline-flex
    align-items: baseline
    gap: var(--nt-space-1)
    font-size: var(--nt-fs-caption)
    white-space: nowrap

  &__curr
    color: var(--nt-text-1)

    strong
      color: var(--nt-text-0)
      font-weight: 600

  &__sep,
  &__thresh
    color: var(--nt-text-3)

  &__track
    flex: 1 1 80px
    height: 6px
    min-width: 64px
    max-width: 220px
    overflow: hidden
    border-radius: var(--nt-radius-pill)
    background: var(--nt-border-0)

  &__fill
    display: block
    height: 100%
    border-radius: inherit
    transition: width var(--nt-transition)

    &--ok
      background: var(--nt-success)

    &--watch
      background: var(--nt-warn)

    &--alert
      background: var(--nt-danger)

  &__meta
    display: inline-flex
    flex-wrap: wrap
    align-items: center
    gap: var(--nt-space-2)

  &__chip
    padding: 1px var(--nt-space-2)
    border: 1px solid var(--nt-border-0)
    border-radius: var(--nt-radius-s)
    background: var(--nt-tile-bg, var(--nt-data-raised))
    color: var(--nt-text-2)
    font-size: var(--nt-fs-micro)

    &--ok
      color: var(--nt-success)
      border-color: color-mix(in srgb, var(--nt-success) 30%, transparent)

.rule-section-head
  display: flex
  align-items: center
  gap: var(--nt-space-1)
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  font-weight: 600

  &--spaced
    padding-top: var(--nt-space-2)
    border-top: 1px solid var(--nt-border-0)

.rule-grid-monitor
  display: grid
  grid-template-columns: minmax(0, 1.55fr) minmax(0, 1fr) minmax(0, 0.85fr)
  gap: var(--nt-space-3)
  width: 100%

  @media (width <= 899px)
    grid-template-columns: minmax(0, 1fr)

.rule-grid-notify-top
  display: grid
  grid-template-columns: repeat(3, minmax(0, 1fr))
  gap: var(--nt-space-3)
  width: 100%

  @media (width <= 899px)
    grid-template-columns: minmax(0, 1fr)

.rule-grid-notify-bottom
  display: grid
  grid-template-columns: minmax(0, 1fr) minmax(0, 1.6fr)
  gap: var(--nt-space-3)
  width: 100%

  @media (width <= 899px)
    grid-template-columns: minmax(0, 1fr)

.rule-suggest-btn
  margin-left: auto
  padding: 0 var(--nt-space-1)
  border: 0
  border-radius: var(--nt-radius-s)
  background: transparent
  color: var(--nt-accent)
  font: inherit
  font-size: var(--nt-fs-micro)
  font-weight: 500
  cursor: pointer

  &:hover
    text-decoration: underline

  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 2px

.rule-ratio-suffix
  padding: 1px 6px
  border-radius: var(--nt-radius-s)
  background: var(--nt-data-inset)
  color: var(--nt-accent)
  font-size: var(--nt-fs-micro)
  white-space: nowrap

.rule-state-pill
  display: inline-flex
  flex: none
  align-items: center
  gap: var(--nt-space-1)
  padding: calc(var(--nt-space-1) / 2) var(--nt-space-2)
  border-radius: var(--nt-radius-pill)
  font-size: var(--nt-fs-micro)
  font-weight: 600
  white-space: nowrap
  border: 1px solid var(--nt-border-1)
  background: var(--nt-data-inset)

  &--ok
    color: var(--nt-success)
    border-color: color-mix(in srgb, var(--nt-success) 32%, transparent)

  &--firing
    color: var(--nt-danger)
    border-color: color-mix(in srgb, var(--nt-danger) 40%, transparent)
    background: color-mix(in srgb, var(--nt-danger) 12%, transparent)

  &--error
    color: var(--nt-danger)
    border-color: color-mix(in srgb, var(--nt-danger) 36%, transparent)

  &--idle
    color: var(--nt-text-3)

.rule-card__errors
  display: flex
  align-items: center
  gap: var(--nt-space-2)
  padding: var(--nt-space-2) var(--nt-space-3)
  border: 1px solid color-mix(in srgb, var(--nt-danger) 38%, transparent)
  border-radius: var(--nt-radius-m)
  background: color-mix(in srgb, var(--nt-danger) 10%, transparent)
  color: var(--nt-danger)
  font-size: var(--nt-fs-caption)
</style>
