<template>
  <!--
    Harness › 运行与治理 › 实时运转（/monitor/live）：单屏双栏指挥视图。
    左：统一在岗员工状态板（整合正在运行 / 刚刚结束 / 编码终端 / 在岗，三层级自适应零滚动，点击查详情）；
    右：独立实时动态流（单屏内部滚动，点击员工事件联动打开详情）。
  -->
  <q-page class="app-standard-page op-page op-page--live">
    <header class="op-toolbar">
      <div class="op-toolbar__left">
        <h1 class="op-toolbar__title">{{ t('ops.live.title') }}</h1>
        <button type="button" class="app-hint-btn" :aria-label="t('ops.live.title')">
          <q-icon name="error_outline" size="16px" aria-hidden="true" />
          <q-tooltip anchor="bottom middle" self="top middle" :offset="[0, 8]" max-width="400px">
            {{ t('ops.live.hint') }}
          </q-tooltip>
        </button>
      </div>
      <div class="op-toolbar__right">
        <span class="op-live-ws" :class="{ 'is-off': !stream.connected.value }" role="status">
          <span class="op-dot" :class="stream.connected.value ? 'op-dot--run' : 'op-dot--alert'" aria-hidden="true" />
          {{ stream.connected.value ? t('ops.live.wsOn') : t('ops.live.wsOff') }}
          <span class="op-num">· {{ t('ops.live.rate', { n: stream.eventRatePerMin.value }) }}</span>
        </span>
        <q-btn
          flat
          round
          dense
          icon="refresh"
          :loading="refreshing"
          :aria-label="t('ops.common.refresh')"
          @click="refreshAll"
        >
          <q-tooltip>{{ t('ops.common.refresh') }}</q-tooltip>
        </q-btn>
      </div>
    </header>

    <div class="op-kpis op-kpis--compact" role="list">
      <component
        :is="k.to ? 'router-link' : 'div'"
        v-for="k in kpis"
        :key="k.key"
        :to="k.to"
        class="op-kpi"
        :class="[`op-kpi--${k.tone}`, { 'op-kpi--link': k.to }]"
        role="listitem"
      >
        <span class="op-kpi__label">{{ k.label }}</span>
        <span class="op-kpi__value op-num">{{ k.value }}</span>
        <span class="op-kpi__sub">{{ k.sub }}</span>
      </component>
    </div>

    <div class="op-live-main">
      <LiveStaffBoard
        :items="staffBoard.items"
        :counts="staffBoard.counts"
        :loaded="loaded && pageState.rosterLoaded.value"
        :error-message="combinedError"
        :selected-key="detailOpen ? selectedAgentKey : ''"
        :now-ms="now"
        :unmatched-count="unmatchedTotal"
        :unmatched-has-error="unmatchedHasError"
        @select="openAgentDetail"
        @open-unmatched="unmatchedOpen = true"
      />

      <section class="op-panel op-feed op-live-feed" :aria-label="t('ops.live.feed')">
        <header class="op-panel__head">
          <h2 class="op-panel__title">
            {{ t('ops.live.feed') }}
            <span class="op-panel__count op-num">{{ feed.length }}</span>
          </h2>
          <button type="button" class="app-hint-btn" :aria-label="t('ops.live.feed')">
            <q-icon name="error_outline" size="16px" aria-hidden="true" />
            <q-tooltip anchor="bottom middle" self="top middle" :offset="[0, 8]" max-width="360px">
              {{ t('ops.live.feedHint') }}
            </q-tooltip>
          </button>
          <router-link class="op-link op-panel__meta" to="/monitor/logs">
            {{ t('ops.common.viewAll') }}
          </router-link>
        </header>
        <p v-if="!feed.length" class="op-empty">{{ t('ops.live.feedEmpty') }}</p>
        <ol v-else class="op-feed__list" aria-live="polite">
          <li v-for="line in feed" :key="line.id" class="op-feed__line" :class="`op-feed__line--${line.kind}`">
            <span class="op-feed__time op-num">{{ clock(line.at) }}</span>
            <button
              v-if="line.who && staffByKey.has(line.agentKey)"
              type="button"
              class="op-feed__who op-feed__who-btn"
              @click="openAgentByKey(line.agentKey)"
            >
              {{ line.who }}
            </button>
            <span v-else-if="line.who" class="op-feed__who">{{ line.who }}</span>
            <span class="op-feed__text">{{ line.text }}</span>
          </li>
        </ol>
      </section>
    </div>

    <LiveAgentDetailDrawer
      v-model:open="detailOpen"
      :agent="selectedAgent"
      :feed-lines="selectedAgentFeed"
      :now-ms="now"
    />

    <!-- 未归属到单个在编员工的团队/编排运行与编码终端（工具栏告警钮按需弹框） -->
    <AppDialog v-model="unmatchedOpen" :title="t('ops.live.staffBoard.otherRunsTitle')" size="md">
      <div class="op-live-other">
        <section v-if="staffBoard.unmatchedRunning.length || staffBoard.unmatchedTerminals.length">
          <h3 class="op-panel__sub">{{ t('ops.live.running') }}</h3>
          <ul class="op-list">
            <li v-for="r in staffBoard.unmatchedRunning" :key="r.id">
              <router-link class="op-row" :to="traceLink(r.id)" @click="unmatchedOpen = false">
                <span class="op-dot op-dot--run" aria-hidden="true" />
                <span class="op-row__main">
                  <span class="op-row__title">{{ runTitle(r) }}</span>
                  <span class="op-row__sub">{{ runSub(r) }}</span>
                </span>
                <span class="op-row__num op-num">{{ elapsed(r.created_at) }}</span>
              </router-link>
            </li>
            <li v-for="term in staffBoard.unmatchedTerminals" :key="term.id">
              <router-link
                class="op-row"
                :to="{ path: '/fleet', query: term.workspaceId ? { ws: term.workspaceId } : undefined }"
                @click="unmatchedOpen = false"
              >
                <span
                  class="op-dot"
                  :class="term.status === 'needs_input' ? 'op-dot--watch' : 'op-dot--run'"
                  aria-hidden="true"
                />
                <span class="op-row__main">
                  <span class="op-row__title">{{ term.title || term.agent }}</span>
                  <span class="op-row__sub">{{ term.preview || term.agent }}</span>
                </span>
                <span class="op-tag" :class="term.status === 'needs_input' ? 'op-tag--watch' : 'op-tag--run'">
                  {{ t(`ops.live.terminal.${term.status}`) }}
                </span>
              </router-link>
            </li>
          </ul>
        </section>

        <section v-if="staffBoard.unmatchedRecent.length">
          <h3 class="op-panel__sub">{{ t('ops.live.recent') }}</h3>
          <ul class="op-list">
            <li v-for="r in staffBoard.unmatchedRecent.slice(0, 12)" :key="r.id">
              <router-link class="op-row" :to="traceLink(r.id)" @click="unmatchedOpen = false">
                <span class="op-dot" :class="`op-dot--${runTone(r.status)}`" aria-hidden="true" />
                <span class="op-row__main">
                  <span class="op-row__title">{{ runTitle(r) }}</span>
                  <span class="op-row__sub">{{ runSub(r) }}</span>
                </span>
                <span class="op-tag" :class="`op-tag--${runTone(r.status)}`">{{ runStatus(r.status) }}</span>
                <span class="op-row__time op-num">{{ relativeTime(t, r.updated_at || r.created_at) }}</span>
              </router-link>
            </li>
          </ul>
        </section>
      </div>
      <template #actions>
        <q-btn flat no-caps dense :label="t('ops.common.close')" @click="unmatchedOpen = false" />
      </template>
    </AppDialog>
  </q-page>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import AppDialog from '../components/common/AppDialog.vue';
import LiveStaffBoard from '../components/monitor/LiveStaffBoard.vue';
import LiveAgentDetailDrawer from '../components/monitor/LiveAgentDetailDrawer.vue';
import { useLiveOps } from '../features/monitor/useLiveOps';
import { buildStaffBoardData, type StaffAgentItem, type StaffTone } from '../features/monitor/liveStaffBoard';
import { useWorkbenchStream } from '../features/workbench/useWorkbenchStream';
import { useWorkbenchPage } from '../features/workbench/useWorkbenchPage';
import { relativeTime } from '../features/monitor/eventView';
import { formatCompactCount } from '../features/usage/moneyFormat';
import type { MonitorTraceRow } from '../features/monitor/types';

const { t, te } = useI18n();

const {
  running,
  runningTotal,
  recent,
  runsError,
  busyTerminals,
  terminalsError,
  inbox,
  hour,
  loaded,
  refreshing,
  refresh,
} = useLiveOps();
const stream = useWorkbenchStream();
const pageState = useWorkbenchPage();

// 秒表：正在跑的运行显示已跑多久
const now = ref(Date.now());
let tick: ReturnType<typeof setInterval> | null = null;

onMounted(async () => {
  tick = setInterval(() => (now.value = Date.now()), 5000);
  void pageState.loadRoster();
  try {
    const backfill = await pageState.fetchDecisionBackfill();
    stream.backfill(backfill.lines, backfill.humanDoneCount);
  } catch (err) {
    console.warn('[monitor-live] decision backfill failed:', err);
  }
});

onUnmounted(() => {
  if (tick) clearInterval(tick);
});

function refreshAll() {
  void refresh();
  void pageState.loadRoster();
}

const combinedError = computed(() => [runsError.value, terminalsError.value].filter(Boolean).join(' · '));

const staffBoard = computed(() =>
  buildStaffBoardData({
    agents: pageState.allAgents.value,
    agentIdByKey: pageState.agentIdByKey.value,
    running: running.value,
    recent: recent.value,
    busyTerminals: busyTerminals.value,
    liveAgents: stream.liveAgents,
    waitingAgents: stream.waitingAgents,
  }),
);

const staffByKey = computed(() => new Map(staffBoard.value.items.map((a) => [a.key, a])));
const nameOf = computed(() => new Map(pageState.allAgents.value.map((a) => [a.key, a.name])));

const unmatchedTotal = computed(
  () =>
    staffBoard.value.unmatchedRunning.length +
    staffBoard.value.unmatchedTerminals.length +
    staffBoard.value.unmatchedRecent.length,
);

const unmatchedHasError = computed(() =>
  staffBoard.value.unmatchedRecent.some((r) => r.status === 'error' || r.status === 'failed' || r.status === 'timeout'),
);

const detailOpen = ref(false);
const selectedAgentKey = ref('');
const unmatchedOpen = ref(false);

const selectedAgent = computed<StaffAgentItem | null>(() => {
  if (!selectedAgentKey.value) return null;
  return staffByKey.value.get(selectedAgentKey.value) ?? null;
});

const selectedAgentFeed = computed(() => {
  if (!selectedAgentKey.value) return [];
  return stream.logLines.value.filter((line) => line.agentKey === selectedAgentKey.value).slice(0, 20);
});

function openAgentDetail(agent: StaffAgentItem) {
  selectedAgentKey.value = agent.key;
  detailOpen.value = true;
}

function openAgentByKey(agentKey: string) {
  const target = staffByKey.value.get(agentKey);
  if (!target) return;
  openAgentDetail(target);
}

const kpis = computed(() => {
  const h = hour.value;
  const failed = h?.error_runs ?? 0;
  const activeAgents = staffBoard.value.counts.active + staffBoard.value.counts.waiting;
  return [
    {
      key: 'running',
      label: t('ops.live.kpi.running'),
      value: String(runningTotal.value),
      sub: t('ops.live.kpi.runningSub', { n: busyTerminals.value.length }),
      tone: (runningTotal.value || busyTerminals.value.length ? 'run' : 'off') as StaffTone,
      to: '/monitor/logs?status=running',
    },
    {
      key: 'waiting',
      label: t('ops.live.kpi.waiting'),
      value: inbox.value ? String(inbox.value.total) : t('ops.common.none'),
      sub: t('ops.live.kpi.waitingSub', { n: inbox.value?.highRisk ?? 0 }),
      tone: (inbox.value?.highRisk ? 'alert' : inbox.value?.total ? 'watch' : 'ok') as StaffTone,
      to: '/workbench',
    },
    {
      key: 'hour',
      label: t('ops.live.kpi.hour'),
      value: h ? String(Math.max(0, h.total_runs - failed)) : t('ops.common.none'),
      sub: t('ops.live.kpi.hourSub', { failed }),
      tone: (failed ? 'watch' : 'ok') as StaffTone,
      to: failed ? '/monitor/logs?status=error' : undefined,
    },
    {
      key: 'agents',
      label: t('ops.live.kpi.agents'),
      value: String(activeAgents),
      sub: t('ops.live.kpi.agentsSub', { n: pageState.allAgents.value.length }),
      tone: (activeAgents ? 'run' : 'off') as StaffTone,
    },
  ];
});

const feed = computed(() =>
  stream.logLines.value.slice(0, 60).map((line) => ({
    ...line,
    who: line.agentKey ? (nameOf.value.get(line.agentKey) ?? line.agentKey) : '',
  })),
);

function traceLink(id: string) {
  return { path: '/monitor/logs', query: { trace: id } };
}

function runTitle(r: MonitorTraceRow) {
  return r.agent_name || r.team_name || r.description || r.name;
}

function runSub(r: MonitorTraceRow) {
  const domain = r.domain || r.name;
  const kind = te(`ops.live.domain.${domain}`) ? t(`ops.live.domain.${domain}`) : domain;
  const parts = [kind === runTitle(r) ? '' : kind, r.model];
  if (r.total_tokens) parts.push(`${formatCompactCount(r.total_tokens)} Token`);
  return parts.filter(Boolean).join(' · ');
}

function runTone(status: string): StaffTone {
  if (status === 'ok') return 'ok';
  if (status === 'running') return 'run';
  if (status === 'cancelled' || status === 'interrupted') return 'off';
  return 'alert';
}

function runStatus(status: string) {
  return te(`ops.live.status.${status}`) ? t(`ops.live.status.${status}`) : status;
}

function elapsed(iso: string) {
  const ms = now.value - Date.parse(iso);
  if (!Number.isFinite(ms) || ms < 0) return t('ops.common.none');
  const s = Math.floor(ms / 1000);
  if (s < 60) return `${s}s`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m}m${String(s % 60).padStart(2, '0')}s`;
  return `${Math.floor(m / 60)}h${String(m % 60).padStart(2, '0')}m`;
}

function clock(iso: string) {
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? '' : d.toLocaleTimeString([], { hour12: false });
}
</script>

<style scoped lang="sass">
.op-live-other
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)

.op-feed__who-btn
  padding: 0
  border: 0
  background: transparent
  font: inherit
  cursor: pointer

  &:hover
    text-decoration: underline

  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 2px
</style>
