<template>
  <q-card flat bordered class="monitor-card monitor-log-stream-card">
    <div class="log-toolbar">
      <div class="log-toolbar__left">
        <div class="log-subtab-switch" role="tablist">
          <button
            type="button"
            role="tab"
            :aria-selected="subTab === 'flow'"
            class="log-subtab-switch__btn"
            :class="{ 'is-active': subTab === 'flow' }"
            @click="emit('update:subTab', 'flow')"
          >
            <q-icon name="timeline" size="15px" aria-hidden="true" />
            {{ t('monitorPage.logs.tabFlow') }}
          </button>
          <button
            type="button"
            role="tab"
            :aria-selected="subTab === 'process'"
            class="log-subtab-switch__btn"
            :class="{ 'is-active': subTab === 'process' }"
            @click="emit('update:subTab', 'process')"
          >
            <q-icon name="terminal" size="15px" aria-hidden="true" />
            {{ t('monitorPage.logs.tabProcess') }}
          </button>
        </div>

        <button type="button" class="app-hint-btn" :aria-label="t('ops.traces.processLog.hint')">
          <q-icon name="error_outline" size="15px" aria-hidden="true" />
          <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="380px">
            {{ t('ops.traces.processLog.hint') }}
          </q-tooltip>
        </button>

        <span class="apm-stream-badge log-stream-badge">
          <span class="apm-status-dot" :class="`apm-status-dot--${stateTone}`" />
          {{ stateText }}
        </span>

        <span class="app-stat-chip op-num">{{ filteredLines.length }}/{{ hub.processLines.value.length }}</span>

        <span
          v-if="hub.processState.value === 'error' && hub.errorHint.value"
          class="text-caption text-negative ellipsis"
        >
          {{ hub.errorHint.value }}
        </span>
      </div>

      <div class="log-toolbar__right">
        <q-input
          v-model="keyword"
          dense
          outlined
          clearable
          hide-bottom-space
          debounce="200"
          :placeholder="t('ops.traces.processLog.filterPlaceholder')"
          class="log-toolbar__search"
        >
          <template #prepend><q-icon name="search" size="16px" /></template>
        </q-input>

        <q-select
          v-model="sourceFilter"
          dense
          outlined
          clearable
          hide-bottom-space
          emit-value
          map-options
          options-dense
          :options="sourceOptions"
          :aria-label="t('ops.traces.processLog.sourcePlaceholder')"
          class="log-toolbar__source"
        >
          <template v-if="!sourceFilter" #selected>
            <span class="log-source-placeholder">{{ t('ops.traces.processLog.sourcePlaceholder') }}</span>
          </template>
        </q-select>

        <LogLevelToggle v-model="level" />

        <q-btn
          flat
          round
          dense
          :icon="followTail ? 'vertical_align_bottom' : 'pause_circle_outline'"
          :color="followTail ? 'accent' : undefined"
          class="log-toolbar__btn"
          :aria-label="followTail ? t('ops.traces.flowLog.followOn') : t('ops.traces.flowLog.followOff')"
          @click="toggleFollow"
        >
          <q-tooltip>{{ followTail ? t('ops.traces.flowLog.followOn') : t('ops.traces.flowLog.followOff') }}</q-tooltip>
        </q-btn>

        <q-btn
          flat
          dense
          no-caps
          class="log-toolbar__btn"
          :disable="!configEnabled"
          :icon="hub.processPaused.value ? 'play_arrow' : 'pause'"
          :label="hub.processPaused.value ? t('ops.traces.flowLog.resume') : t('ops.traces.flowLog.pause')"
          @click="togglePause"
        >
          <q-tooltip>{{ t('monitorPage.pauseHint') }}</q-tooltip>
        </q-btn>

        <q-btn
          flat
          round
          dense
          icon="download"
          class="log-toolbar__btn"
          :disable="filteredLines.length === 0"
          :aria-label="t('ops.traces.flowLog.exportJsonl')"
        >
          <q-tooltip>{{ t('ops.traces.flowLog.exportJsonl') }} / {{ t('ops.traces.flowLog.copyAll') }}</q-tooltip>
          <q-menu auto-close>
            <q-list dense>
              <q-item clickable @click="copyVisible">
                <q-item-section avatar><q-icon name="content_copy" size="16px" /></q-item-section>
                <q-item-section>{{ t('ops.traces.flowLog.copyAll') }}</q-item-section>
              </q-item>
              <q-item clickable @click="exportJsonl">
                <q-item-section avatar><q-icon name="data_object" size="16px" /></q-item-section>
                <q-item-section>{{ t('ops.traces.flowLog.exportJsonl') }}</q-item-section>
              </q-item>
            </q-list>
          </q-menu>
        </q-btn>

        <q-btn
          flat
          round
          dense
          icon="delete_sweep"
          class="log-toolbar__btn"
          :disable="hub.processLines.value.length === 0"
          :aria-label="t('ops.traces.processLog.clear')"
          @click="hub.clearProcess()"
        >
          <q-tooltip>{{ t('ops.traces.processLog.clear') }} · {{ t('monitorPage.clearViewHint') }}</q-tooltip>
        </q-btn>
      </div>
    </div>

    <q-separator />

    <div class="monitor-log-stream-body log-console-wrap">
      <div ref="consoleEl" class="monitor-log-console monitor-log-console--fill" @scroll.passive="onConsoleScroll">
        <div
          v-for="line in filteredLines"
          :key="line.id + line.created_at"
          class="monitor-log-line"
          :class="`monitor-log-line--${line.level.toLowerCase()}`"
        >
          <span class="monitor-log-time op-num">{{ formatDate(line.time) }}</span>
          <span class="monitor-log-level">[{{ line.level }}]</span>
          <span class="text-caption process-log-source">[{{ line.source }}]</span>
          <span class="log-line-msg">{{ line.message }}</span>
        </div>

        <div v-if="!filteredLines.length" class="process-log-empty">
          <div class="process-log-empty__text">{{ emptyText }}</div>
          <q-btn
            v-if="showStartCta"
            unelevated
            rounded
            no-caps
            dense
            class="app-accent-btn q-mt-sm"
            icon="play_arrow"
            :label="t('ops.traces.processLog.startStream')"
            @click="togglePause"
          />
        </div>
      </div>
    </div>
  </q-card>
</template>

<script setup lang="ts">
import { computed, inject, nextTick, ref, watch, type Ref } from 'vue';
import { copyToClipboard } from 'quasar';
import { useI18n } from 'vue-i18n';
import type { MonitorLogHub } from '../../features/monitor/useLogStreamHub';
import { formatDate } from '../../features/monitor/utils';
import LogLevelToggle, { type LogLevel } from './LogLevelToggle.vue';

withDefaults(
  defineProps<{
    subTab?: 'flow' | 'process';
  }>(),
  { subTab: 'process' },
);

const emit = defineEmits<{
  'update:subTab': [value: 'flow' | 'process'];
  notify: [payload: { message: string; type: 'positive' | 'negative' | 'warning' }];
}>();

const { t } = useI18n();

const _hub = inject<MonitorLogHub>('monitorLogHub');
const _processLogConfigured = inject<Ref<boolean>>('processLogConfigured');
if (!_hub) {
  throw new Error('ProcessLogStream requires monitorLogHub');
}
if (!_processLogConfigured) {
  throw new Error('ProcessLogStream requires processLogConfigured');
}
const hub: MonitorLogHub = _hub;
const processLogConfigured: Ref<boolean> = _processLogConfigured;

const keyword = ref('');
const sourceFilter = ref<string | null>(null);
const level = ref<LogLevel>('INFO');
const followTail = ref(true);
const consoleEl = ref<HTMLElement | null>(null);

const levelRank: Record<string, number> = { DEBUG: 10, INFO: 20, WARN: 30, ERROR: 40 };

const sourceOptions = computed(() => {
  const seen = new Set<string>();
  for (const line of hub.processLines.value) {
    const source = String(line.source || '').trim();
    if (source) seen.add(source);
  }
  return Array.from(seen)
    .sort((a, b) => a.localeCompare(b))
    .map((source) => ({ label: source, value: source }));
});

const filteredLines = computed(() => {
  const q = keyword.value.trim().toLowerCase();
  const src = (sourceFilter.value || '').trim();
  const minRank = levelRank[level.value] ?? 20;
  return hub.processLines.value.filter((line) => {
    if ((levelRank[line.level] ?? 20) < minRank) return false;
    if (src && String(line.source || '') !== src) return false;
    if (!q) return true;
    return [line.level, line.message, line.source].some((value) =>
      String(value || '')
        .toLowerCase()
        .includes(q),
    );
  });
});

function scrollToBottom() {
  const el = consoleEl.value;
  if (el) el.scrollTop = el.scrollHeight;
}

watch(
  () => filteredLines.value.length,
  async () => {
    if (!followTail.value) return;
    await nextTick();
    scrollToBottom();
  },
);

function onConsoleScroll() {
  const el = consoleEl.value;
  if (!el) return;
  followTail.value = el.scrollHeight - el.scrollTop - el.clientHeight <= 28;
}

function toggleFollow() {
  followTail.value = !followTail.value;
  if (followTail.value) {
    void nextTick(scrollToBottom);
  }
}

const configEnabled = computed(() => processLogConfigured?.value ?? hub.processEnabled.value);

const stateText = computed(() => {
  if (!configEnabled.value) return t('ops.traces.processLog.disabled');
  return t(`ops.traces.flowLog.state.${hub.processState.value}`);
});

const stateTone = computed(() => {
  if (!configEnabled.value) return 'idle';
  const s = hub.processState.value;
  if (s === 'live') return 'running';
  if (s === 'connected') return 'ok';
  if (s === 'error') return 'error';
  if (s === 'paused') return 'idle';
  return 'info';
});

const showStartCta = computed(
  () => configEnabled.value && hub.processPaused.value && hub.processLines.value.length === 0,
);

const emptyText = computed(() => {
  if (!configEnabled.value) {
    return t('ops.traces.processLog.emptyConfigOff');
  }
  if (hub.processLines.value.length > 0) {
    return t('ops.traces.processLog.emptyFiltered');
  }
  if (hub.processPaused.value) {
    return t('ops.traces.processLog.emptyPaused');
  }
  if (hub.processState.value === 'error') {
    return hub.errorHint.value || t('monitorPage.logs.reconnecting');
  }
  if (hub.processState.value === 'connecting') {
    return t('ops.traces.flowLog.state.connecting');
  }
  return t('ops.traces.processLog.emptyLive');
});

function togglePause() {
  hub.setProcessPaused(!hub.processPaused.value);
}

async function copyVisible() {
  const text = filteredLines.value
    .map((l) => `${formatDate(l.time)} [${l.level}] [${l.source}] ${l.message}`)
    .join('\n');
  await copyToClipboard(text);
  emit('notify', { message: t('ops.common.copied'), type: 'positive' });
}

function exportJsonl() {
  if (!filteredLines.value.length) return;
  const content = filteredLines.value.map((l) => JSON.stringify(l)).join('\n');
  const blob = new Blob([content], { type: 'application/x-ndjson;charset=utf-8' });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = `process-logs-${new Date().toISOString().slice(0, 10)}.jsonl`;
  a.click();
  URL.revokeObjectURL(url);
}
</script>

<style scoped>
.log-toolbar {
  display: flex;
  flex-wrap: nowrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--nt-space-3);
  min-height: 44px;
  padding: var(--nt-space-2) var(--nt-space-4);
}

.log-toolbar__left {
  display: flex;
  flex: 1 1 auto;
  flex-wrap: nowrap;
  align-items: center;
  gap: var(--nt-space-2);
  min-width: 0;
}

.log-toolbar__right {
  display: flex;
  flex: 0 0 auto;
  flex-wrap: nowrap;
  align-items: center;
  gap: var(--nt-space-2);
}

.log-subtab-switch {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  padding: 2px;
  border-radius: var(--nt-radius-m);
  border: 1px solid var(--nt-glass-border);
  background: color-mix(in srgb, var(--nt-glass-bg) 55%, transparent);
  flex-shrink: 0;
}

.log-subtab-switch__btn {
  appearance: none;
  border: none;
  background: transparent;
  color: var(--nt-text-2);
  display: inline-flex;
  align-items: center;
  gap: var(--nt-space-1);
  height: 28px;
  padding: 0 var(--nt-space-3);
  border-radius: var(--nt-radius-s);
  font-size: var(--nt-fs-caption);
  font-weight: 500;
  white-space: nowrap;
  cursor: pointer;
  transition:
    background var(--nt-transition),
    color var(--nt-transition);
}

.log-subtab-switch__btn:hover {
  color: var(--nt-text-0);
}

.log-subtab-switch__btn.is-active {
  background: var(--nt-accent-soft);
  color: var(--nt-accent);
  font-weight: 600;
}

.log-subtab-switch__btn:focus-visible {
  outline: var(--focus-ring);
  outline-offset: 2px;
}

.log-stream-badge {
  white-space: nowrap;
  flex-shrink: 0;
}

.log-toolbar__search {
  width: 184px;
}

.log-toolbar__source {
  width: 128px;
}

.log-source-placeholder {
  color: var(--nt-text-3);
  font-size: var(--nt-fs-caption);
}

.log-toolbar__btn {
  white-space: nowrap;
  flex-shrink: 0;
}

.log-console-wrap {
  padding: var(--nt-space-3);
}

.process-log-source {
  color: var(--nt-text-3);
  flex-shrink: 0;
}

.log-line-msg {
  color: var(--nt-text-1);
}

.process-log-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  padding: var(--nt-space-5) var(--nt-space-4);
  text-align: center;
  color: var(--nt-text-3);
}

.process-log-empty__text {
  font-family: var(--font-body);
  font-size: var(--nt-fs-caption);
  max-width: 56ch;
}

@media (width <= 1240px) {
  .log-toolbar {
    flex-wrap: wrap;
  }

  .log-toolbar__right {
    flex-wrap: wrap;
  }
}
</style>
