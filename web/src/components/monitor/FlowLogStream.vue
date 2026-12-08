<template>
  <q-card flat bordered class="monitor-card monitor-log-stream-card">
    <div class="log-toolbar">
      <div class="log-toolbar__left">
        <!-- 子页签分段切换（流程日志 | 进程日志），与标题、状态融为单行 -->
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

        <button type="button" class="app-hint-btn" :aria-label="t('ops.traces.flowLog.hint')">
          <q-icon name="error_outline" size="15px" aria-hidden="true" />
          <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="380px">
            {{ t('ops.traces.flowLog.hint') }}
          </q-tooltip>
        </button>

        <span class="apm-stream-badge log-stream-badge">
          <span class="apm-status-dot" :class="`apm-status-dot--${stateTone}`" />
          {{ stateText }}
        </span>

        <span class="app-stat-chip op-num">{{ filteredLines.length }}/{{ hub.flowLines.value.length }}</span>

        <span v-if="hub.flowState.value === 'error' && hub.errorHint.value" class="text-caption text-negative ellipsis">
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
          :placeholder="t('ops.traces.flowLog.filterPlaceholder')"
          class="log-toolbar__search"
        >
          <template #prepend><q-icon name="search" size="16px" /></template>
        </q-input>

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
          round
          dense
          icon="history"
          class="log-toolbar__btn"
          :loading="flowHistoryLoading"
          :aria-label="t('ops.traces.flowLog.refreshHistory')"
          @click="refreshFlowHistory?.()"
        >
          <q-tooltip>{{ t('ops.traces.flowLog.refreshHistory') }}</q-tooltip>
        </q-btn>

        <q-btn
          flat
          round
          dense
          :icon="hub.flowPaused.value ? 'play_arrow' : 'pause'"
          class="log-toolbar__btn"
          :aria-label="hub.flowPaused.value ? t('ops.traces.flowLog.resume') : t('ops.traces.flowLog.pause')"
          @click="togglePause"
        >
          <q-tooltip
            >{{ hub.flowPaused.value ? t('ops.traces.flowLog.resume') : t('ops.traces.flowLog.pause') }} ·
            {{ t('monitorPage.pauseHint') }}</q-tooltip
          >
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
          :disable="hub.flowLines.value.length === 0"
          :aria-label="t('ops.traces.flowLog.clear')"
          @click="emit('clear')"
        >
          <q-tooltip>{{ t('ops.traces.flowLog.clear') }} · {{ t('monitorPage.clearViewHint') }}</q-tooltip>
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
          :class="lineClass(line)"
        >
          <span class="monitor-log-time op-num">{{ formatDate(line.time) }}</span>
          <span class="monitor-log-level">[{{ line.level }}]</span>
          <span v-if="line.source && line.source !== 'flow'" class="log-line-source">[{{ line.source }}]</span>
          <span v-if="line.title && line.title !== line.message" class="monitor-log-title text-weight-medium">
            {{ line.title }}
          </span>
          <span class="log-line-msg">{{ line.message }}</span>
          <span v-if="line.hint" class="text-caption flow-log-hint">
            {{ t('ops.traces.flowLog.tipPrefix') }}{{ line.hint }}
          </span>
          <button v-if="line.trace_id" type="button" class="log-trace-link" @click="emit('openTrace', line.trace_id)">
            {{ shortTrace(line.trace_id) }}
            <q-tooltip>{{ t('ops.traces.flowLog.openTrace') }} ({{ line.trace_id }})</q-tooltip>
          </button>
        </div>
        <div v-if="!filteredLines.length" class="monitor-log-empty">{{ emptyText }}</div>
      </div>
    </div>
  </q-card>
</template>

<script setup lang="ts">
import { computed, inject, nextTick, ref, watch, type Ref } from 'vue';
import { copyToClipboard } from 'quasar';
import { useI18n } from 'vue-i18n';
import type { MonitorLogHub } from '../../features/monitor/useLogStreamHub';
import type { MonitorLogLine } from '../../features/monitor/types';
import { formatDate } from '../../features/monitor/utils';
import LogLevelToggle, { type LogLevel } from './LogLevelToggle.vue';

withDefaults(
  defineProps<{
    subTab?: 'flow' | 'process';
  }>(),
  { subTab: 'flow' },
);

const emit = defineEmits<{
  'update:subTab': [value: 'flow' | 'process'];
  clear: [];
  openTrace: [traceId: string];
  notify: [payload: { message: string; type: 'positive' | 'negative' | 'warning' }];
}>();

const { t } = useI18n();

const _hub = inject<MonitorLogHub>('monitorLogHub');
if (!_hub) {
  throw new Error('FlowLogStream requires monitorLogHub');
}
const hub: MonitorLogHub = _hub;
const flowHistoryLoading = inject<Ref<boolean>>('flowHistoryLoading', ref(false));
const refreshFlowHistory = inject<(() => Promise<void>) | undefined>('refreshFlowHistory', undefined);

const keyword = ref('');
const level = ref<LogLevel>('INFO');
const followTail = ref(true);
const consoleEl = ref<HTMLElement | null>(null);

const levelRank: Record<string, number> = { DEBUG: 10, INFO: 20, WARN: 30, ERROR: 40 };

const filteredLines = computed(() => {
  const q = keyword.value.trim().toLowerCase();
  const minRank = levelRank[level.value] ?? 20;
  return hub.flowLines.value.filter((line) => {
    if ((levelRank[line.level] ?? 20) < minRank) return false;
    if (!q) return true;
    return [line.level, line.message, line.source, line.title, line.step_id, line.trace_id].some((value) =>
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
  const nearBottom = el.scrollHeight - el.scrollTop - el.clientHeight <= 28;
  followTail.value = nearBottom;
}

function toggleFollow() {
  followTail.value = !followTail.value;
  if (followTail.value) {
    void nextTick(scrollToBottom);
  }
}

const stateText = computed(() => t(`ops.traces.flowLog.state.${hub.flowState.value}`));
const stateTone = computed(() => {
  const s = hub.flowState.value;
  if (s === 'live') return 'running';
  if (s === 'connected') return 'ok';
  if (s === 'error') return 'error';
  if (s === 'paused') return 'idle';
  return 'info';
});

const emptyText = computed(() => {
  if (hub.flowState.value === 'error') {
    return hub.errorHint.value || t('monitorPage.logs.reconnecting');
  }
  if (hub.flowLines.value.length > 0) {
    return t('ops.traces.flowLog.emptyFiltered');
  }
  if (hub.flowState.value === 'connecting') {
    return t('ops.traces.flowLog.state.connecting');
  }
  return t('ops.traces.flowLog.emptyLive');
});

function lineClass(line: MonitorLogLine): string {
  const base = `monitor-log-line--${line.level.toLowerCase()}`;
  const sev = (line.severity || 'info').toLowerCase();
  return `${base} monitor-log-line--flow monitor-log-line--flow-${sev}`;
}

function shortTrace(id: string): string {
  return id.length > 10 ? `#${id.slice(0, 8)}` : `#${id}`;
}

function togglePause() {
  hub.setFlowPaused(!hub.flowPaused.value);
}

async function copyVisible() {
  const text = filteredLines.value
    .map((l) => `${formatDate(l.time)} [${l.level}] ${l.title ? `${l.title} — ` : ''}${l.message}`)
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
  a.download = `flow-logs-${new Date().toISOString().slice(0, 10)}.jsonl`;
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
  width: 210px;
}

.log-toolbar__btn {
  white-space: nowrap;
  flex-shrink: 0;
}

.log-console-wrap {
  padding: var(--nt-space-3);
}

.log-line-source {
  color: var(--nt-text-3);
  flex-shrink: 0;
}

.log-line-msg {
  color: var(--nt-text-1);
}

.flow-log-hint {
  color: var(--nt-text-3);
  margin-left: var(--nt-space-1);
}

.log-trace-link {
  appearance: none;
  border: 1px solid color-mix(in srgb, var(--nt-accent) 32%, transparent);
  background: color-mix(in srgb, var(--nt-accent) 10%, transparent);
  color: var(--nt-accent);
  font-family: var(--nt-font-mono);
  font-size: var(--nt-fs-micro);
  line-height: 1;
  padding: 2px var(--nt-space-2);
  border-radius: var(--nt-radius-s);
  cursor: pointer;
  margin-left: auto;
  flex-shrink: 0;
  transition: background var(--nt-transition);
}

.log-trace-link:hover {
  background: color-mix(in srgb, var(--nt-accent) 22%, transparent);
}

.log-trace-link:focus-visible {
  outline: var(--focus-ring);
  outline-offset: 2px;
}

@media (width <= 1180px) {
  .log-toolbar {
    flex-wrap: wrap;
  }

  .log-toolbar__right {
    flex-wrap: wrap;
  }
}
</style>
