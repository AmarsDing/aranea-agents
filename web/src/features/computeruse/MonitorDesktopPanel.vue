<template>
  <q-card flat bordered class="monitor-card cu-monitor">
    <!-- 单行头部工具栏：标题 + 健康状态 + 手动输入会话 ID + 刷新 -->
    <div class="cu-monitor__toolbar">
      <div class="cu-monitor__left">
        <q-icon name="desktop_windows" size="18px" class="cu-monitor__head-icon" aria-hidden="true" />
        <h2 class="cu-monitor__title">{{ t('ops.traces.desktop.sessionsTitle') }}</h2>
        <button type="button" class="app-hint-btn" :aria-label="t('computeruse.monitor.hint')">
          <q-icon name="error_outline" size="15px" aria-hidden="true" />
          <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="380px">
            {{ t('computeruse.monitor.hint') }}
          </q-tooltip>
        </button>

        <span class="app-stat-chip op-num">
          {{ t('ops.traces.desktop.sessionsCount', { n: sessions.length }) }}
        </span>

        <span class="cu-health-pill" :class="sidecarUp ? 'cu-health-pill--ok' : 'cu-health-pill--warn'">
          <span class="apm-status-dot" :class="sidecarUp ? 'apm-status-dot--ok' : 'apm-status-dot--warn'" />
          {{ sidecarUp ? t('ops.traces.desktop.sidecarUp') : t('ops.traces.desktop.sidecarDown') }}
          <span v-if="sidecarUp && statusInfo.platform" class="cu-health-pill__meta op-num">
            · {{ statusInfo.platform }}<template v-if="statusInfo.scaleFactor"> {{ statusInfo.scaleFactor }}x</template>
          </span>
        </span>

        <span class="cu-health-pill" :class="statusInfo.vision ? 'cu-health-pill--ok' : 'cu-health-pill--idle'">
          {{ statusInfo.vision ? t('ops.traces.desktop.visionOn') : t('ops.traces.desktop.visionOff') }}
        </span>
      </div>

      <div class="cu-monitor__right">
        <q-input
          v-model="sessionInput"
          dense
          outlined
          clearable
          class="cu-monitor__input"
          :placeholder="t('computeruse.monitor.sessionPlaceholder')"
          @keyup.enter="applySession"
        >
          <template #prepend>
            <q-icon name="tag" size="15px" />
          </template>
        </q-input>
        <q-btn
          unelevated
          dense
          no-caps
          class="app-accent-btn cu-monitor__load-btn"
          icon="play_arrow"
          :label="t('computeruse.monitor.load')"
          :disable="!sessionInput.trim()"
          @click="applySession"
        />
        <q-btn
          flat
          round
          dense
          icon="refresh"
          class="cu-monitor__load-btn"
          :loading="loadingSessions"
          :aria-label="t('ops.common.refresh')"
          @click="refreshAll"
        >
          <q-tooltip>{{ t('ops.common.refresh') }}</q-tooltip>
        </q-btn>
      </div>
    </div>

    <q-separator />

    <!-- 分栏主内容：左会话清单 / 右步骤时间线 -->
    <div class="cu-monitor__body">
      <aside class="cu-session-list">
        <div v-if="loadError" class="cu-session-list__error text-caption">
          {{ loadError }}
        </div>
        <div v-else-if="loadingSessions && sessions.length === 0" class="cu-session-list__empty">
          <q-spinner-dots color="accent" size="24px" />
        </div>
        <div v-else-if="sessions.length === 0" class="cu-session-list__empty">
          <q-icon name="desktop_access_disabled" size="28px" class="q-mb-xs" />
          <div class="cu-session-list__empty-title">{{ t('ops.traces.desktop.emptySessions') }}</div>
          <div class="cu-session-list__empty-hint">{{ t('ops.traces.desktop.emptySessionsHint') }}</div>
        </div>
        <div v-else class="cu-session-list__items" role="listbox" :aria-label="t('ops.traces.desktop.sessionsTitle')">
          <button
            v-for="item in sessions"
            :key="item.sessionId"
            type="button"
            role="option"
            :aria-selected="sessionId === item.sessionId"
            class="cu-session-item"
            :class="{ 'is-selected': sessionId === item.sessionId }"
            @click="selectSession(item.sessionId)"
          >
            <div class="cu-session-item__top">
              <span class="apm-status-dot" :class="`apm-status-dot--${sessionTone(item)}`" />
              <span class="cu-session-item__agent ellipsis">{{ item.agentKey || 'desktop-agent' }}</span>
              <span class="cu-session-item__status" :class="`cu-session-item__status--${sessionTone(item)}`">
                {{ sessionStatusLabel(item.status) }}
              </span>
            </div>

            <div class="cu-session-item__sub ellipsis">
              {{ item.goal || item.lastTarget || item.sessionId }}
            </div>

            <div class="cu-session-item__meta op-num">
              <span class="cu-session-item__id ellipsis">{{ shortId(item.sessionId) }}</span>
              <span>{{ t('ops.traces.desktop.stepsCount', { n: item.stepCount }) }}</span>
              <span v-if="item.failedCount > 0" class="cu-session-item__warn">
                {{ t('ops.traces.desktop.failedTag', { n: item.failedCount }) }}
              </span>
              <span v-if="item.dangerCount > 0" class="cu-session-item__danger">
                {{ t('ops.traces.desktop.dangerTag', { n: item.dangerCount }) }}
              </span>
              <span class="cu-session-item__time">{{ formatDate(item.updatedAt || item.createdAt) }}</span>
            </div>
          </button>
        </div>
      </aside>

      <section class="cu-session-detail">
        <CuStepStream
          v-if="sessionId"
          :session-id="sessionId"
          :readonly="!selectedSessionActive"
          :sidecar-down="!sidecarUp"
        />
        <div v-else class="cu-session-detail__empty">
          <q-icon name="touch_app" size="32px" class="q-mb-sm" />
          <div class="text-caption">{{ t('ops.traces.desktop.selectPrompt') }}</div>
        </div>
      </section>
    </div>
  </q-card>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { useRoute } from 'vue-router';
import CuStepStream from './CuStepStream.vue';
import { createComputerUseService } from '../../services/index';
import type { ComputerUseSessionSummary } from '../../services/kratos/computeruse/v1';
import { createMonitorStream } from '../../realtime/useMonitorStream';
import { GLOBAL_WS_SESSION_ID } from '../../config/runtime';
import { formatDate } from '../monitor/utils';

type SessionItem = {
  sessionId: string;
  agentKey: string;
  status: string;
  goal: string;
  stepCount: number;
  failedCount: number;
  dangerCount: number;
  lastTarget: string;
  lastResult: string;
  createdAt: string;
  updatedAt: string;
  active: boolean;
};

const { t } = useI18n();
const route = useRoute();
const initial = String(route.query.cu_session || '').trim();
const sessionInput = ref(initial);
const sessionId = ref(initial);

const sessions = ref<SessionItem[]>([]);
const loadingSessions = ref(false);
const loadError = ref('');
const statusInfo = ref<{ sidecar: string; platform: string; scaleFactor: number; vision: boolean }>({
  sidecar: 'down',
  platform: '',
  scaleFactor: 0,
  vision: false,
});

const sidecarUp = computed(() => statusInfo.value.sidecar === 'up');

const selectedSessionActive = computed(() => {
  const cur = sessions.value.find((s) => s.sessionId === sessionId.value);
  return Boolean(cur?.active);
});

function normalizeSummary(raw: ComputerUseSessionSummary): SessionItem {
  return {
    sessionId: raw.sessionId ?? '',
    agentKey: raw.agentKey ?? '',
    status: raw.status ?? 'recorded',
    goal: raw.goal ?? '',
    stepCount: Number(raw.stepCount ?? 0),
    failedCount: Number(raw.failedCount ?? 0),
    dangerCount: Number(raw.dangerCount ?? 0),
    lastTarget: raw.lastTarget ?? '',
    lastResult: raw.lastResult ?? '',
    createdAt: raw.createdAt ?? '',
    updatedAt: raw.updatedAt ?? '',
    active: Boolean(raw.active),
  };
}

async function fetchStatus() {
  try {
    const st = await createComputerUseService().GetComputerUseStatus({});
    statusInfo.value = {
      sidecar: st.sidecar ?? 'down',
      platform: st.platform ?? '',
      scaleFactor: Number(st.scaleFactor ?? 0),
      vision: Boolean(st.vision),
    };
  } catch {
    statusInfo.value = { sidecar: 'down', platform: '', scaleFactor: 0, vision: false };
  }
}

async function fetchSessions() {
  loadingSessions.value = true;
  loadError.value = '';
  try {
    const resp = await createComputerUseService().ListComputerUseSessions({ limit: 50 });
    sessions.value = (resp.items ?? []).map(normalizeSummary).filter((s) => s.sessionId);
    if (!sessionId.value && sessions.value.length > 0) {
      selectSession(sessions.value[0].sessionId);
    }
  } catch (err) {
    loadError.value = err instanceof Error ? err.message : t('ops.traces.desktop.loadFailed');
  } finally {
    loadingSessions.value = false;
  }
}

async function refreshAll() {
  await Promise.all([fetchStatus(), fetchSessions()]);
}

function selectSession(id: string) {
  sessionId.value = id;
  sessionInput.value = id;
}

function applySession() {
  const next = sessionInput.value.trim();
  if (!next) return;
  sessionId.value = next;
}

function shortId(id: string): string {
  return id.length > 16 ? `${id.slice(0, 10)}…${id.slice(-4)}` : id;
}

function sessionTone(item: SessionItem): string {
  if (item.active) return 'running';
  if (item.status === 'failed' || item.failedCount > 0) return 'error';
  if (item.status === 'cancelled') return 'warn';
  if (item.status === 'done' || item.status === 'recorded') return 'ok';
  return 'idle';
}

function sessionStatusLabel(status: string): string {
  const known = [
    'idle',
    'observing',
    'grounding',
    'acting',
    'awaiting_confirm',
    'done',
    'failed',
    'cancelled',
    'recorded',
  ];
  return known.includes(status) ? t(`ops.traces.desktop.status.${status}`) : status;
}

watch(
  () => route.query.cu_session,
  (val) => {
    const next = String(val || '').trim();
    if (next && next !== sessionId.value) {
      selectSession(next);
    }
  },
);

// 监听实时 computeruse.step 事件，自动刷新会话清单（防抖 600ms）
let refreshTimer: ReturnType<typeof setTimeout> | null = null;
const wsStream = createMonitorStream({
  sessionId: GLOBAL_WS_SESSION_ID,
  channels: ['monitor'],
  autoConnect: false,
  onMonitorEvent: (ev) => {
    if (ev.type !== 'computeruse.step') return;
    if (refreshTimer != null) clearTimeout(refreshTimer);
    refreshTimer = setTimeout(() => {
      refreshTimer = null;
      void fetchSessions();
    }, 600);
  },
});

onMounted(() => {
  void refreshAll();
  wsStream.connect();
});

onUnmounted(() => {
  if (refreshTimer != null) {
    clearTimeout(refreshTimer);
    refreshTimer = null;
  }
  wsStream.disconnect();
});
</script>

<style scoped>
.cu-monitor__toolbar {
  display: flex;
  flex-wrap: nowrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--nt-space-3);
  min-height: 44px;
  padding: var(--nt-space-2) var(--nt-space-4);
}

.cu-monitor__left {
  display: flex;
  flex: 1 1 auto;
  flex-wrap: nowrap;
  align-items: center;
  gap: var(--nt-space-2);
  min-width: 0;
}

.cu-monitor__right {
  display: flex;
  flex: 0 0 auto;
  flex-wrap: nowrap;
  align-items: center;
  gap: var(--nt-space-2);
}

.cu-monitor__head-icon {
  color: var(--nt-accent);
  flex-shrink: 0;
}

.cu-monitor__title {
  margin: 0;
  font-size: var(--nt-fs-title);
  font-weight: 600;
  line-height: 1.35;
  color: var(--nt-text-0);
  white-space: nowrap;
}

.cu-health-pill {
  display: inline-flex;
  align-items: center;
  gap: var(--nt-space-1);
  height: 24px;
  padding: 0 var(--nt-space-2);
  border-radius: var(--nt-radius-pill);
  font-size: var(--nt-fs-micro);
  font-weight: 500;
  white-space: nowrap;
  flex-shrink: 0;
  border: 1px solid var(--nt-border-1);
  background: var(--nt-tile-bg, var(--nt-data-raised));
  color: var(--nt-text-2);
}

.cu-health-pill .apm-status-dot {
  width: 7px;
  height: 7px;
}

.cu-health-pill--ok {
  color: var(--nt-success);
  border-color: color-mix(in srgb, var(--nt-success) 35%, transparent);
  background: color-mix(in srgb, var(--nt-success) 10%, transparent);
}

.cu-health-pill--warn {
  color: var(--nt-warn);
  border-color: color-mix(in srgb, var(--nt-warn) 35%, transparent);
  background: color-mix(in srgb, var(--nt-warn) 10%, transparent);
}

.cu-health-pill__meta {
  opacity: 85%;
}

.cu-monitor__input {
  width: 220px;
}

.cu-monitor__load-btn {
  white-space: nowrap;
  flex-shrink: 0;
}

.cu-monitor__body {
  display: grid;
  grid-template-columns: minmax(260px, 340px) minmax(0, 1fr);
  min-height: 460px;
}

.cu-session-list {
  border-right: 1px solid var(--nt-border-1);
  display: flex;
  flex-direction: column;
  min-width: 0;
  max-height: 68vh;
  overflow-y: auto;
}

.cu-session-list__items {
  display: flex;
  flex-direction: column;
}

.cu-session-item {
  appearance: none;
  border: none;
  border-bottom: 1px solid var(--nt-border-0);
  background: transparent;
  text-align: left;
  padding: var(--nt-space-3) var(--nt-space-4);
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-1);
  cursor: pointer;
  color: inherit;
  transition: background var(--nt-transition);
}

.cu-session-item:hover {
  background: var(--nt-tile-hover, var(--nt-accent-soft));
}

.cu-session-item.is-selected {
  background: var(--nt-accent-soft);
  box-shadow: inset 2px 0 0 var(--nt-accent);
}

.cu-session-item:focus-visible {
  outline: var(--focus-ring);
  outline-offset: -2px;
}

.cu-session-item__top {
  display: flex;
  align-items: center;
  gap: var(--nt-space-2);
  min-width: 0;
}

.cu-session-item__top .apm-status-dot {
  width: 7px;
  height: 7px;
  flex-shrink: 0;
}

.cu-session-item__agent {
  font-size: var(--nt-fs-panel);
  font-weight: 600;
  color: var(--nt-text-0);
  flex: 1 1 auto;
  min-width: 0;
}

.cu-session-item__status {
  font-size: var(--nt-fs-micro);
  font-weight: 600;
  flex-shrink: 0;
  color: var(--nt-text-2);
}

.cu-session-item__status--running {
  color: var(--nt-accent);
}

.cu-session-item__status--ok {
  color: var(--nt-success);
}

.cu-session-item__status--warn {
  color: var(--nt-warn);
}

.cu-session-item__status--error {
  color: var(--nt-danger);
}

.cu-session-item__sub {
  font-size: var(--nt-fs-caption);
  color: var(--nt-text-2);
}

.cu-session-item__meta {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--nt-space-2);
  font-size: var(--nt-fs-micro);
  color: var(--nt-text-3);
}

.cu-session-item__id {
  max-width: 110px;
}

.cu-session-item__warn {
  color: var(--nt-warn);
}

.cu-session-item__danger {
  color: var(--nt-danger);
}

.cu-session-item__time {
  margin-left: auto;
}

.cu-session-list__empty,
.cu-session-list__error,
.cu-session-detail__empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  text-align: center;
  padding: var(--nt-space-5) var(--nt-space-4);
  color: var(--nt-text-3);
  min-height: 220px;
}

.cu-session-list__error {
  color: var(--nt-danger);
}

.cu-session-list__empty-title {
  font-size: var(--nt-fs-panel);
  font-weight: 600;
  color: var(--nt-text-1);
  margin-bottom: var(--nt-space-1);
}

.cu-session-list__empty-hint {
  font-size: var(--nt-fs-caption);
  max-width: 32ch;
}

.cu-session-detail {
  padding: var(--nt-space-4);
  min-width: 0;
  max-height: 68vh;
  overflow-y: auto;
}

@media (width <= 1080px) {
  .cu-monitor__toolbar {
    flex-wrap: wrap;
  }

  .cu-monitor__body {
    grid-template-columns: minmax(0, 1fr);
  }

  .cu-session-list {
    border-right: none;
    border-bottom: 1px solid var(--nt-border-1);
    max-height: 260px;
  }
}
</style>
