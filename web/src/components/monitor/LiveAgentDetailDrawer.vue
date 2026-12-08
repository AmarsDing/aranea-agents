<template>
  <!--
    实时运转 › 员工实时详情抽屉：点击任意在岗员工小 UI 后滑出，集中展示该员工的
    当前运行、编码终端、实时心跳与工具记录、近期结束运行及关联实时动态。
  -->
  <AppDialog
    :model-value="open"
    :title="agent?.name || t('ops.live.staffDetail.title')"
    :subtitle="subtitle"
    size="md"
    @update:model-value="emit('update:open', $event)"
  >
    <template v-if="agent" #header-prefix>
      <AgentAvatarQ :icon="agent.icon" :alt="agent.name" size="32px" rounded />
      <span class="op-tag" :class="`op-tag--${agent.tone}`">
        {{ t(`ops.live.staffStatus.${agent.status}`) }}
      </span>
    </template>

    <div v-if="agent" class="staff-detail">
      <!-- 概览键值网格 -->
      <div class="op-kv-grid">
        <div class="op-kv-grid__item">
          <span class="op-kv-grid__label">{{ t('ops.live.staffDetail.status') }}</span>
          <span class="op-kv-grid__val">{{ t(`ops.live.staffStatus.${agent.status}`) }}</span>
        </div>
        <div class="op-kv-grid__item">
          <span class="op-kv-grid__label">{{ t('ops.live.staffDetail.dept') }}</span>
          <span class="op-kv-grid__val">{{ agent.deptName || t('ops.live.unassigned') }}</span>
        </div>
        <div class="op-kv-grid__item">
          <span class="op-kv-grid__label">{{ t('ops.live.staffDetail.runningCount') }}</span>
          <span class="op-kv-grid__val op-num">{{ agent.runningTraces.length + agent.terminals.length }}</span>
        </div>
        <div class="op-kv-grid__item">
          <span class="op-kv-grid__label">{{ t('ops.live.staffDetail.recentCount') }}</span>
          <span class="op-kv-grid__val op-num">{{ agent.recentTraces.length }}</span>
        </div>
      </div>

      <!-- 等待确认提示 -->
      <div v-if="agent.waitingConfirm" class="staff-detail__alert" role="status">
        <span class="op-dot op-dot--watch" aria-hidden="true" />
        <span class="staff-detail__alert-text">{{ t('ops.live.staffDetail.waitingHint') }}</span>
        <router-link class="op-link" to="/workbench" @click="emit('update:open', false)">
          {{ t('ops.live.staffDetail.goWorkbench') }}
        </router-link>
      </div>

      <!-- 正在运行 -->
      <section v-if="agent.runningTraces.length || agent.terminals.length" class="staff-detail__section">
        <h3 class="staff-detail__heading">
          {{ t('ops.live.running') }}
          <span class="op-panel__count op-num">{{ agent.runningTraces.length + agent.terminals.length }}</span>
        </h3>
        <ul class="op-list">
          <li v-for="r in agent.runningTraces" :key="r.id">
            <router-link class="op-row" :to="traceLink(r.id)" @click="emit('update:open', false)">
              <span class="op-dot op-dot--run" aria-hidden="true" />
              <span class="op-row__main">
                <span class="op-row__title">{{ runTitle(r) }}</span>
                <span class="op-row__sub">{{ runSub(r) }}</span>
              </span>
              <span class="op-row__num op-num">{{ elapsed(r.created_at) }}</span>
            </router-link>
          </li>
          <li v-for="term in agent.terminals" :key="term.id">
            <router-link
              class="op-row"
              :to="{ path: '/fleet', query: term.workspaceId ? { ws: term.workspaceId } : undefined }"
              @click="emit('update:open', false)"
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

      <!-- 实时心跳（思考摘录 & 最近工具调用） -->
      <section
        v-if="agent.liveState && (agent.liveState.lastThinking || agent.liveState.recentTools.length)"
        class="staff-detail__section"
      >
        <h3 class="staff-detail__heading">{{ t('ops.live.staffDetail.liveActivity') }}</h3>
        <p v-if="agent.liveState.lastThinking" class="staff-detail__thinking">
          {{ agent.liveState.lastThinking }}
        </p>
        <ul v-if="agent.liveState.recentTools.length" class="op-list">
          <li v-for="(tb, idx) in agent.liveState.recentTools" :key="`${tb.toolName}-${idx}`" class="op-row">
            <span class="op-dot" :class="tb.errorCode ? 'op-dot--alert' : 'op-dot--ok'" aria-hidden="true" />
            <span class="op-row__main">
              <span class="op-row__title op-num">{{ tb.toolName }}</span>
              <span v-if="tb.errorCode" class="op-row__sub">{{ tb.errorCode }}</span>
            </span>
            <span class="op-row__num op-num">{{ formatDuration(tb.durationMs) }}</span>
          </li>
        </ul>
      </section>

      <!-- 近期结束 -->
      <section v-if="agent.recentTraces.length" class="staff-detail__section">
        <h3 class="staff-detail__heading">
          {{ t('ops.live.recent') }}
          <span class="op-panel__count op-num">{{ agent.recentTraces.length }}</span>
        </h3>
        <ul class="op-list">
          <li v-for="r in agent.recentTraces.slice(0, 8)" :key="r.id">
            <router-link class="op-row" :to="traceLink(r.id)" @click="emit('update:open', false)">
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

      <!-- 关联实时动态 -->
      <section v-if="feedLines.length" class="staff-detail__section">
        <h3 class="staff-detail__heading">
          {{ t('ops.live.staffDetail.relatedFeed') }}
          <span class="op-panel__count op-num">{{ feedLines.length }}</span>
        </h3>
        <ol class="op-feed__list staff-detail__feed">
          <li v-for="line in feedLines" :key="line.id" class="op-feed__line" :class="`op-feed__line--${line.kind}`">
            <span class="op-feed__time op-num">{{ clock(line.at) }}</span>
            <span class="op-feed__text">{{ line.text }}</span>
          </li>
        </ol>
      </section>

      <!-- 纯待工无记录空态 -->
      <p
        v-if="
          !agent.waitingConfirm &&
          !agent.runningTraces.length &&
          !agent.terminals.length &&
          !agent.recentTraces.length &&
          !feedLines.length
        "
        class="op-empty"
      >
        {{ t('ops.live.staffDetail.idleEmpty') }}
      </p>
    </div>

    <template v-if="agent" #actions>
      <q-btn
        flat
        no-caps
        dense
        icon="timeline"
        :label="t('ops.live.staffDetail.openTraces')"
        :to="{ path: '/monitor/logs', query: { tab: 'traces', keyword: agent.key } }"
        @click="emit('update:open', false)"
      />
      <q-btn
        v-if="agent.agentId"
        flat
        no-caps
        dense
        color="accent"
        icon="tune"
        :label="t('ops.live.staffDetail.openSettings')"
        :to="`/agents/${agent.agentId}/settings`"
        @click="emit('update:open', false)"
      />
      <q-btn flat no-caps dense :label="t('ops.common.close')" @click="emit('update:open', false)" />
    </template>
  </AppDialog>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import AppDialog from '../common/AppDialog.vue';
import AgentAvatarQ from '../avatar/AgentAvatarQ.vue';
import { relativeTime } from '../../features/monitor/eventView';
import { formatCompactCount } from '../../features/usage/moneyFormat';
import type { MonitorTraceRow } from '../../features/monitor/types';
import type { StaffAgentItem, StaffTone } from '../../features/monitor/liveStaffBoard';
import type { LogLine } from '../../features/workbench/types';

const props = defineProps<{
  open: boolean;
  agent: StaffAgentItem | null;
  feedLines: readonly LogLine[];
  nowMs: number;
}>();

const emit = defineEmits<{
  'update:open': [value: boolean];
}>();

const { t, te } = useI18n();

const subtitle = computed(() => {
  const a = props.agent;
  if (!a) return '';
  return [a.deptName, a.positionName, a.key].filter(Boolean).join(' · ');
});

function traceLink(id: string) {
  return { path: '/monitor/logs', query: { trace: id } };
}

function runTitle(r: MonitorTraceRow) {
  return r.description || r.team_name || r.agent_name || r.name;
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
  const ms = props.nowMs - Date.parse(iso);
  if (!Number.isFinite(ms) || ms < 0) return t('ops.common.none');
  const s = Math.floor(ms / 1000);
  if (s < 60) return `${s}s`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m}m${String(s % 60).padStart(2, '0')}s`;
  return `${Math.floor(m / 60)}h${String(m % 60).padStart(2, '0')}m`;
}

function formatDuration(ms: number) {
  if (!Number.isFinite(ms) || ms <= 0) return t('ops.common.none');
  if (ms < 1000) return `${Math.round(ms)}ms`;
  return `${(ms / 1000).toFixed(1).replace(/\.0$/, '')}s`;
}

function clock(iso: string) {
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? '' : d.toLocaleTimeString([], { hour12: false });
}
</script>

<style scoped lang="sass">
.staff-detail
  display: flex
  flex-direction: column
  gap: var(--nt-space-4)

.staff-detail__alert
  display: flex
  align-items: center
  gap: var(--nt-space-2)
  padding: var(--nt-space-2) var(--nt-space-3)
  border: 1px solid color-mix(in srgb, var(--nt-warn) 38%, transparent)
  border-radius: var(--nt-radius-m)
  background: color-mix(in srgb, var(--nt-warn) 10%, transparent)
  font-size: var(--nt-fs-caption)

.staff-detail__alert-text
  flex: 1 1 0
  color: var(--nt-text-1)

.staff-detail__section
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)

.staff-detail__heading
  display: inline-flex
  align-items: center
  margin: 0
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  font-weight: 600
  line-height: 1.35

.staff-detail__thinking
  margin: 0
  padding: var(--nt-space-2) var(--nt-space-3)
  border-radius: var(--nt-radius-m)
  background: var(--nt-tile-bg, var(--nt-data-raised))
  border: 1px solid var(--nt-border-0)
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  line-height: 1.5

.staff-detail__feed
  max-height: 220px

  .op-feed__line
    grid-template-columns: auto minmax(0, 1fr)
</style>
