<template>
  <!--
    实时运转 › 在岗员工统一面板（单屏零滚动，三层级自适应：lg 最大 / md 中 / sm 小）。
    纯展示组件：只消费父页传入的聚合数据与回调，不触碰 store / api。
  -->
  <section
    class="op-panel live-staff"
    :aria-label="t('ops.live.staffBoard.title')"
    :aria-busy="!loaded ? 'true' : 'false'"
  >
    <header class="op-panel__head live-staff__head">
      <div class="live-staff__head-left">
        <h2 class="op-panel__title">
          {{ t('ops.live.staffBoard.title') }}
          <span class="op-panel__count op-num">{{ items.length }}</span>
        </h2>

        <div class="live-staff__legend" role="group" :aria-label="t('ops.live.staffBoard.filterAria')">
          <button
            v-for="s in STATUS_ORDER"
            :key="s"
            type="button"
            class="live-staff__filter"
            :class="[
              `live-staff__filter--${staffToneOf(s)}`,
              { 'is-active': statusFilter === s, 'is-zero': counts[s] === 0 && statusFilter !== s },
            ]"
            :aria-pressed="statusFilter === s"
            @click="toggleStatusFilter(s)"
          >
            <span class="op-dot" :class="`op-dot--${staffToneOf(s)}`" aria-hidden="true" />
            <span class="live-staff__filter-label">{{ t(`ops.live.staffStatus.${s}`) }}</span>
            <span class="live-staff__filter-num op-num">{{ counts[s] }}</span>
          </button>
        </div>
      </div>

      <div class="live-staff__head-right">
        <button
          v-if="unmatchedCount > 0"
          type="button"
          class="op-alert-pill"
          :class="{ 'op-alert-pill--danger': unmatchedHasError }"
          @click="emit('openUnmatched')"
        >
          <q-icon name="hub" size="14px" aria-hidden="true" />
          <span>{{ t('ops.live.staffBoard.otherRuns', { n: unmatchedCount }) }}</span>
        </button>

        <div class="live-staff__tier-switch" role="group" :aria-label="t('ops.live.staffBoard.tierAria')">
          <button
            v-for="opt in tierOptions"
            :key="opt.value"
            type="button"
            class="live-staff__tier-btn"
            :class="{
              'is-active': densityPref === opt.value,
              'is-resolved': densityPref === 'auto' && opt.value === layout.tier,
            }"
            :disabled="opt.disabled"
            :aria-pressed="densityPref === opt.value"
            :title="opt.disabled ? t('ops.live.staffBoard.tierOverflowHint') : opt.label"
            @click="setDensityPref(opt.value)"
          >
            {{ opt.label }}
          </button>
        </div>

        <router-link class="op-link live-staff__org-link" to="/settings/organization">
          {{ t('ops.live.org') }}
        </router-link>
      </div>
    </header>

    <p v-if="errorMessage" class="op-note op-note--danger" role="alert">
      {{ t('ops.common.loadFailed', { msg: errorMessage }) }}
    </p>

    <div ref="stageRef" class="live-staff__stage" @contextmenu.prevent>
      <div v-if="!loaded" class="live-staff__skeleton" aria-hidden="true">
        <q-skeleton v-for="n in 12" :key="n" type="rect" height="64px" class="live-staff__skeleton-item" />
      </div>

      <div v-else-if="!items.length" class="live-staff__empty-wrap">
        <p class="op-empty">{{ t('ops.live.noRoster') }}</p>
      </div>

      <div v-else-if="!visibleItems.length" class="live-staff__empty-wrap">
        <p class="op-empty">
          {{ t('ops.live.staffBoard.filterEmpty') }}
          <button type="button" class="live-staff__reset-btn" @click="statusFilter = 'all'">
            {{ t('ops.common.reset') }}
          </button>
        </p>
      </div>

      <div
        v-else
        class="live-staff__grid"
        :class="`live-staff__grid--${layout.tier}`"
        :style="gridStyle"
        role="list"
        @mouseleave="clearHover"
      >
        <button
          v-for="agent in visibleItems"
          :key="agent.key"
          type="button"
          role="listitem"
          class="live-staff-tile"
          :class="[
            `live-staff-tile--${layout.tier}`,
            `live-staff-tile--${agent.tone}`,
            { 'is-selected': selectedKey === agent.key },
          ]"
          :aria-label="tileAriaLabel(agent)"
          @click="emit('select', agent)"
          @mouseenter="onTileEnter(agent, $event)"
          @focus="onTileEnter(agent, $event)"
          @blur="clearHover"
        >
          <!-- 最大层级（lg）：32px 头像 + 名称 + 状态标签 + 摘要 -->
          <template v-if="layout.tier === 'lg'">
            <span class="live-staff-tile__avatar-wrap">
              <AgentAvatarQ :icon="agent.icon" :alt="agent.name" size="32px" rounded />
              <span
                class="live-staff-tile__avatar-dot"
                :class="`live-staff-tile__avatar-dot--${agent.tone}`"
                aria-hidden="true"
              />
            </span>
            <span class="live-staff-tile__body">
              <span class="live-staff-tile__top">
                <span class="live-staff-tile__name">{{ agent.name }}</span>
                <span class="live-staff-tile__badge" :class="`live-staff-tile__badge--${agent.tone}`">
                  {{ t(`ops.live.staffStatus.${agent.status}`) }}
                </span>
              </span>
              <span class="live-staff-tile__meta">{{ agentSummary(agent) }}</span>
            </span>
          </template>

          <!-- 中层级（md）：20px 小头像 + 精简名称 + 状态点 -->
          <template v-else-if="layout.tier === 'md'">
            <AgentAvatarQ
              :icon="agent.icon"
              :alt="agent.name"
              size="20px"
              rounded
              class="live-staff-tile__mini-avatar"
            />
            <span class="live-staff-tile__name">{{ agent.name }}</span>
            <span class="live-staff-dot" :class="`live-staff-dot--${agent.tone}`" aria-hidden="true" />
          </template>

          <!-- 小层级（sm）：纯状态点（悬停显示名称与详情） -->
          <template v-else>
            <span
              class="live-staff-dot live-staff-dot--matrix"
              :class="`live-staff-dot--${agent.tone}`"
              :style="dotStyle"
              aria-hidden="true"
            />
          </template>
        </button>
      </div>
    </div>

    <!-- 单一共享悬浮名片：支持千人级点阵零开销悬停显示名称、状态、部门与动态 -->
    <Teleport to="body">
      <div
        v-if="hoveredAgent && tooltipPos"
        class="live-staff-tooltip"
        :class="`live-staff-tooltip--${tooltipPos.placement}`"
        :style="{ left: `${tooltipPos.left}px`, top: `${tooltipPos.top}px` }"
        role="tooltip"
      >
        <div class="live-staff-tooltip__head">
          <span class="op-dot" :class="`op-dot--${hoveredAgent.tone}`" aria-hidden="true" />
          <span class="live-staff-tooltip__name">{{ hoveredAgent.name }}</span>
          <span class="op-tag" :class="`op-tag--${hoveredAgent.tone}`">
            {{ t(`ops.live.staffStatus.${hoveredAgent.status}`) }}
          </span>
        </div>
        <div v-if="hoveredAgent.deptName || hoveredAgent.positionName" class="live-staff-tooltip__dept">
          {{ [hoveredAgent.deptName, hoveredAgent.positionName].filter(Boolean).join(' · ') }}
        </div>
        <div class="live-staff-tooltip__summary">{{ agentSummary(hoveredAgent) }}</div>
      </div>
    </Teleport>
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import AgentAvatarQ from '../avatar/AgentAvatarQ.vue';
import { relativeTime } from '../../features/monitor/eventView';
import {
  computeBoardLayout,
  staffToneOf,
  type StaffAgentItem,
  type StaffDensityPreference,
  type StaffLiveStatus,
} from '../../features/monitor/liveStaffBoard';

const STATUS_ORDER: readonly StaffLiveStatus[] = ['active', 'waiting', 'failed', 'done', 'idle'];

const props = withDefaults(
  defineProps<{
    items: readonly StaffAgentItem[];
    counts: Readonly<Record<StaffLiveStatus, number>>;
    loaded: boolean;
    errorMessage?: string;
    selectedKey?: string;
    nowMs: number;
    unmatchedCount?: number;
    unmatchedHasError?: boolean;
  }>(),
  {
    errorMessage: '',
    selectedKey: '',
    unmatchedCount: 0,
    unmatchedHasError: false,
  },
);

const emit = defineEmits<{
  select: [agent: StaffAgentItem];
  openUnmatched: [];
}>();

const { t, te } = useI18n();

const stageRef = ref<HTMLElement | null>(null);
const stageWidth = ref(760);
const stageHeight = ref(520);
const statusFilter = ref<'all' | StaffLiveStatus>('all');
const densityPref = ref<StaffDensityPreference>('auto');

let ro: ResizeObserver | null = null;

function measureStage() {
  const el = stageRef.value;
  if (!el) return;
  const rect = el.getBoundingClientRect();
  if (rect.width > 0) stageWidth.value = rect.width;
  if (rect.height > 0) stageHeight.value = rect.height;
}

onMounted(() => {
  measureStage();
  if (typeof ResizeObserver !== 'undefined' && stageRef.value) {
    ro = new ResizeObserver((entries) => {
      const entry = entries[0];
      if (!entry) return;
      const { width, height } = entry.contentRect;
      if (width > 0) stageWidth.value = width;
      if (height > 0) stageHeight.value = height;
    });
    ro.observe(stageRef.value);
  }
});

onBeforeUnmount(() => {
  ro?.disconnect();
  ro = null;
});

const visibleItems = computed(() => {
  if (statusFilter.value === 'all') return props.items;
  return props.items.filter((x) => x.status === statusFilter.value);
});

const layout = computed(() =>
  computeBoardLayout(stageWidth.value, stageHeight.value, visibleItems.value.length, densityPref.value),
);

const tierOptions = computed(() => [
  { value: 'auto' as StaffDensityPreference, label: t('ops.live.staffBoard.tierAuto'), disabled: false },
  { value: 'lg' as StaffDensityPreference, label: t('ops.live.staffBoard.tierLg'), disabled: !layout.value.fitsLg },
  { value: 'md' as StaffDensityPreference, label: t('ops.live.staffBoard.tierMd'), disabled: !layout.value.fitsMd },
  { value: 'sm' as StaffDensityPreference, label: t('ops.live.staffBoard.tierSm'), disabled: false },
]);

function setDensityPref(pref: StaffDensityPreference) {
  densityPref.value = pref;
  clearHover();
}

function toggleStatusFilter(s: StaffLiveStatus) {
  statusFilter.value = statusFilter.value === s ? 'all' : s;
  clearHover();
}

const gridStyle = computed(() => {
  const l = layout.value;
  if (l.tier === 'sm') {
    return {
      gridTemplateColumns: `repeat(${l.cols}, ${l.cellWidth}px)`,
      gridAutoRows: `${l.rowHeight}px`,
      gap: `${l.gap}px`,
    };
  }
  return {
    gridTemplateColumns: `repeat(${l.cols}, minmax(0, 1fr))`,
    gridAutoRows: `${l.rowHeight}px`,
    gap: `${l.gap}px`,
  };
});

const dotStyle = computed(() => ({
  width: `${layout.value.dotSize}px`,
  height: `${layout.value.dotSize}px`,
}));

function elapsed(iso: string): string {
  const ms = props.nowMs - Date.parse(iso);
  if (!Number.isFinite(ms) || ms < 0) return '';
  const s = Math.floor(ms / 1000);
  if (s < 60) return `${s}s`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m}m${String(s % 60).padStart(2, '0')}s`;
  return `${Math.floor(m / 60)}h${String(m % 60).padStart(2, '0')}m`;
}

function domainLabel(domain: string | undefined): string {
  if (!domain) return '';
  return te(`ops.live.domain.${domain}`) ? t(`ops.live.domain.${domain}`) : domain;
}

function agentSummary(agent: StaffAgentItem): string {
  if (agent.status === 'waiting') {
    const term = agent.terminals.find((x) => x.status === 'needs_input');
    if (term) return term.title || t('ops.live.terminal.needs_input');
    if (agent.liveState?.statusWord) return `${t('ops.live.staffBoard.waitingAction')} · ${agent.liveState.statusWord}`;
    return t('ops.live.staffBoard.waitingAction');
  }
  if (agent.status === 'active') {
    const run = agent.runningTraces[0];
    if (run) {
      const dur = elapsed(run.created_at);
      const kind = domainLabel(run.domain || run.name);
      return [kind, run.model, dur].filter(Boolean).join(' · ');
    }
    const term = agent.terminals[0];
    if (term) return `${t(`ops.live.terminal.${term.status}`)} · ${term.title || term.agent}`;
    if (agent.liveState?.statusWord) return agent.liveState.statusWord;
    return t('ops.live.staffStatus.active');
  }
  if (agent.status === 'failed') {
    const last = agent.recentTraces[0];
    if (last) {
      const when = relativeTime(t, last.updated_at || last.created_at);
      const kind = domainLabel(last.domain || last.name);
      return [kind, last.model, when].filter(Boolean).join(' · ');
    }
    if (agent.liveState?.lastErrorCode) return agent.liveState.lastErrorCode;
    return t('ops.live.staffStatus.failed');
  }
  if (agent.status === 'done') {
    const last = agent.recentTraces[0];
    if (last) {
      const when = relativeTime(t, last.updated_at || last.created_at);
      const kind = domainLabel(last.domain || last.name);
      return [kind, last.model, when].filter(Boolean).join(' · ');
    }
    return t('ops.live.staffStatus.done');
  }
  return agent.deptName || agent.positionName || t('ops.live.unassigned');
}

function tileAriaLabel(agent: StaffAgentItem): string {
  return `${agent.name} · ${t(`ops.live.staffStatus.${agent.status}`)}`;
}

// ——— 单一共享悬浮名片定位 ———
const hoveredKey = ref('');
const tooltipPos = ref<{ left: number; top: number; placement: 'top' | 'bottom' } | null>(null);

const hoveredAgent = computed(() => {
  if (!hoveredKey.value) return null;
  return props.items.find((x) => x.key === hoveredKey.value) ?? null;
});

function onTileEnter(agent: StaffAgentItem, evt: Event) {
  const el = evt.currentTarget as HTMLElement | null;
  if (!el) return;
  const rect = el.getBoundingClientRect();
  const vw = window.innerWidth || 1280;
  const placeBelow = rect.top < 110;
  const centerX = rect.left + rect.width / 2;
  const clampedX = Math.max(120, Math.min(vw - 120, centerX));
  hoveredKey.value = agent.key;
  tooltipPos.value = {
    left: clampedX,
    top: placeBelow ? rect.bottom + 8 : rect.top - 8,
    placement: placeBelow ? 'bottom' : 'top',
  };
}

function clearHover() {
  hoveredKey.value = '';
  tooltipPos.value = null;
}

watch(
  () => props.selectedKey,
  () => clearHover(),
);
</script>

<style scoped lang="sass">
.live-staff
  display: flex
  flex-direction: column
  min-height: 0
  height: 100%

.live-staff__head
  display: flex
  flex-wrap: nowrap
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-2)
  flex: 0 0 auto

.live-staff__head-left
  display: flex
  flex: 1 1 auto
  flex-wrap: nowrap
  align-items: center
  gap: var(--nt-space-3)
  min-width: 0
  overflow: hidden

.live-staff__head-right
  display: flex
  flex: 0 0 auto
  flex-wrap: nowrap
  align-items: center
  gap: var(--nt-space-2)

.live-staff__legend
  display: flex
  flex-wrap: nowrap
  align-items: center
  gap: var(--nt-space-1)
  min-width: 0
  overflow: hidden

.live-staff__filter
  display: inline-flex
  flex: 0 0 auto
  align-items: center
  gap: var(--nt-space-1)
  height: 26px
  padding: 0 var(--nt-space-2)
  border: 1px solid var(--nt-border-0)
  border-radius: var(--nt-radius-s)
  background: var(--nt-tile-bg, var(--nt-data-raised))
  color: var(--nt-text-2)
  font: inherit
  font-size: var(--nt-fs-caption)
  white-space: nowrap
  cursor: pointer
  transition: background var(--nt-transition), border-color var(--nt-transition), color var(--nt-transition), opacity var(--nt-transition)

  &:hover
    background: var(--nt-tile-hover, var(--nt-accent-soft))
    border-color: var(--nt-border-1)
    color: var(--nt-text-0)

  &.is-zero
    opacity: 0.58

  &.is-active
    background: var(--nt-tab-active-bg, var(--nt-accent-soft))
    border-color: var(--nt-tab-active-border, var(--nt-accent-border))
    color: var(--nt-text-0)

  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 2px

.live-staff__filter-num
  color: var(--nt-text-1)
  font-weight: 600

.live-staff__tier-switch
  display: inline-flex
  align-items: center
  padding: calc(var(--nt-space-1) / 2)
  border: 1px solid var(--nt-tab-track-border, var(--nt-border-1))
  border-radius: var(--nt-radius-s)
  background: var(--nt-tab-track-bg, var(--nt-tile-bg))

.live-staff__tier-btn
  height: 22px
  padding: 0 var(--nt-space-2)
  border: 1px solid transparent
  border-radius: var(--nt-radius-s)
  background: transparent
  color: var(--nt-text-2)
  font: inherit
  font-size: var(--nt-fs-micro)
  font-weight: 500
  white-space: nowrap
  cursor: pointer
  transition: background var(--nt-transition), color var(--nt-transition), border-color var(--nt-transition)

  &:hover:not(:disabled)
    color: var(--nt-text-0)

  &.is-active
    background: var(--nt-tab-active-bg, var(--nt-accent-soft))
    border-color: var(--nt-tab-active-border, var(--nt-accent-border))
    color: var(--nt-text-0)

  &.is-resolved:not(.is-active)
    color: var(--nt-accent)

  &:disabled
    opacity: 0.35
    cursor: not-allowed

  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 2px

.live-staff__org-link
  flex: 0 0 auto
  white-space: nowrap

// 核心：员工栏严格禁止滚动条，由 ResizeObserver + 三层级算法自适应铺满
.live-staff__stage
  flex: 1 1 0
  min-height: 0
  overflow: hidden
  display: flex
  flex-direction: column

.live-staff__skeleton
  display: grid
  grid-template-columns: repeat(auto-fill, minmax(160px, 1fr))
  gap: var(--nt-space-2)

.live-staff__skeleton-item
  border-radius: var(--nt-radius-m)

.live-staff__empty-wrap
  flex: 1 1 0
  display: flex
  align-items: center
  justify-content: center

.live-staff__reset-btn
  margin-left: var(--nt-space-2)
  padding: 0 var(--nt-space-2)
  border: 1px solid var(--nt-accent-border)
  border-radius: var(--nt-radius-s)
  background: var(--nt-accent-soft)
  color: var(--nt-accent)
  font: inherit
  font-size: var(--nt-fs-caption)
  cursor: pointer

.live-staff__grid
  display: grid
  align-content: start
  width: 100%
  height: 100%
  overflow: hidden

.live-staff__grid--sm
  justify-content: start

// ——— 通用员工小 UI 瓦片 ———
.live-staff-tile
  --staff-tone: var(--nt-text-3)
  position: relative
  display: flex
  align-items: center
  min-width: 0
  min-height: 0
  margin: 0
  padding: 0
  border: 1px solid var(--nt-border-0)
  border-radius: var(--nt-radius-m)
  background: var(--nt-tile-bg, var(--nt-data-raised))
  color: inherit
  font: inherit
  text-align: left
  cursor: pointer
  transition: background var(--nt-transition), border-color var(--nt-transition), box-shadow var(--nt-transition), transform var(--nt-transition)

  &:hover
    background: var(--nt-tile-hover, var(--nt-accent-soft))
    border-color: var(--nt-border-2)

  &.is-selected
    border-color: var(--nt-accent-border)
    background: var(--nt-accent-soft)

  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 2px
    z-index: 2

  &--run
    --staff-tone: var(--nt-run, var(--nt-accent))
    border-color: color-mix(in srgb, var(--staff-tone) 34%, transparent)
    background: color-mix(in srgb, var(--staff-tone) 9%, var(--nt-tile-bg, var(--nt-data-raised)))

  &--watch
    --staff-tone: var(--nt-warn)
    border-color: color-mix(in srgb, var(--staff-tone) 40%, transparent)
    background: color-mix(in srgb, var(--staff-tone) 10%, var(--nt-tile-bg, var(--nt-data-raised)))

  &--alert
    --staff-tone: var(--nt-danger)
    border-color: color-mix(in srgb, var(--staff-tone) 40%, transparent)
    background: color-mix(in srgb, var(--staff-tone) 10%, var(--nt-tile-bg, var(--nt-data-raised)))

  &--ok
    --staff-tone: var(--nt-success)
    border-color: color-mix(in srgb, var(--staff-tone) 26%, transparent)
    background: color-mix(in srgb, var(--staff-tone) 6%, var(--nt-tile-bg, var(--nt-data-raised)))

  &--off
    --staff-tone: var(--nt-text-3)

// 层级 1：最大（lg）—— 头像 + 名称 + 状态徽章 + 上下文摘要
.live-staff-tile--lg
  gap: var(--nt-space-3)
  padding: var(--nt-space-2) var(--nt-space-3)

  &::before
    position: absolute
    top: var(--nt-space-2)
    bottom: var(--nt-space-2)
    left: 0
    width: 3px
    border-radius: 0 var(--nt-radius-s) var(--nt-radius-s) 0
    background: var(--staff-tone)
    opacity: 0.85
    content: ''

  &.live-staff-tile--off::before
    opacity: 0.35

.live-staff-tile__avatar-wrap
  position: relative
  flex: 0 0 auto
  display: inline-flex

.live-staff-tile__avatar-dot
  position: absolute
  right: -2px
  bottom: -2px
  width: 10px
  height: 10px
  border: 2px solid var(--nt-bg-1)
  border-radius: var(--nt-radius-pill)
  background: var(--staff-tone)

  &--run
    animation: live-staff-pulse 2s ease-in-out infinite

  &--watch
    animation: live-staff-pulse 2.4s ease-in-out infinite

.live-staff-tile__body
  display: flex
  flex: 1 1 0
  flex-direction: column
  gap: calc(var(--nt-space-1) / 2)
  min-width: 0

.live-staff-tile__top
  display: flex
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-1)
  min-width: 0

.live-staff-tile__name
  flex: 1 1 0
  min-width: 0
  overflow: hidden
  color: var(--nt-text-0)
  font-size: var(--nt-fs-body)
  font-weight: 500
  line-height: 1.3
  text-overflow: ellipsis
  white-space: nowrap

.live-staff-tile__badge
  flex: 0 0 auto
  padding: 0 var(--nt-space-1)
  border-radius: var(--nt-radius-s)
  background: color-mix(in srgb, var(--staff-tone) 16%, transparent)
  color: var(--staff-tone)
  font-size: var(--nt-fs-micro)
  font-weight: 500
  line-height: 18px
  white-space: nowrap

.live-staff-tile__meta
  overflow: hidden
  color: var(--nt-text-3)
  font-size: var(--nt-fs-caption)
  line-height: 1.3
  text-overflow: ellipsis
  white-space: nowrap

// 层级 2：中（md）—— 紧凑小头像 + 名称 + 右侧状态点
.live-staff-tile--md
  gap: var(--nt-space-2)
  padding: 0 var(--nt-space-2)
  border-radius: var(--nt-radius-s)

  .live-staff-tile__name
    font-size: var(--nt-fs-caption)
    color: var(--nt-text-1)

.live-staff-tile__mini-avatar
  flex: 0 0 auto

// 层级 3：小（sm）—— 纯状态点阵
.live-staff-tile--sm
  justify-content: center
  border-radius: var(--nt-radius-s)

  &:hover
    border-color: var(--staff-tone)
    transform: scale(1.12)
    z-index: 2

.live-staff-dot
  flex: 0 0 auto
  width: 8px
  height: 8px
  border-radius: var(--nt-radius-pill)
  background: var(--staff-tone)

  &--run
    background: var(--nt-run, var(--nt-accent))
    box-shadow: 0 0 0 3px color-mix(in srgb, var(--nt-run, var(--nt-accent)) 22%, transparent)
    animation: live-staff-pulse 2s ease-in-out infinite

  &--watch
    background: var(--nt-warn)
    box-shadow: 0 0 0 3px color-mix(in srgb, var(--nt-warn) 22%, transparent)
    animation: live-staff-pulse 2.4s ease-in-out infinite

  &--alert
    background: var(--nt-danger)
    box-shadow: 0 0 0 2px color-mix(in srgb, var(--nt-danger) 24%, transparent)

  &--ok
    background: var(--nt-success)

  &--off
    background: var(--nt-text-3)
    opacity: 0.65

@keyframes live-staff-pulse
  0%, 100%
    opacity: 1
  50%
    opacity: 0.45

// 尊重降级模式与减少动效
:global(html[data-motion='reduced']) .live-staff-tile__avatar-dot,
:global(html[data-motion='reduced']) .live-staff-dot,
:global(html[data-visual-quality='eco']) .live-staff-tile__avatar-dot,
:global(html[data-visual-quality='eco']) .live-staff-dot
  animation: none

:global(html[data-visual-quality='eco']) .live-staff-dot
  box-shadow: none

@media (max-width: 1279px)
  .live-staff__filter-label
    display: none

@media (max-width: 799px)
  .live-staff__head
    flex-wrap: wrap

  .live-staff__head-left
    flex-wrap: wrap
</style>

<style lang="sass">
// 共享悬浮名片（Teleport 到 body，需全局类名且走 --nt-* 令牌）
.live-staff-tooltip
  position: fixed
  z-index: 6000
  min-width: 180px
  max-width: 280px
  padding: var(--nt-space-2) var(--nt-space-3)
  border: 1px solid var(--nt-glass-border)
  border-radius: var(--nt-radius-m)
  background: var(--nt-glass-bg)
  box-shadow: inset 0 1px 0 var(--nt-glass-highlight), var(--nt-shadow-depth)
  backdrop-filter: var(--nt-glass-filter)
  color: var(--nt-text-1)
  pointer-events: none
  transform: translate(-50%, -100%)

  &--bottom
    transform: translate(-50%, 0)

  &__head
    display: flex
    align-items: center
    gap: var(--nt-space-2)

  &__name
    flex: 1 1 0
    min-width: 0
    overflow: hidden
    color: var(--nt-text-0)
    font-size: var(--nt-fs-body)
    font-weight: 600
    text-overflow: ellipsis
    white-space: nowrap

  &__dept
    margin-top: var(--nt-space-1)
    color: var(--nt-text-3)
    font-size: var(--nt-fs-micro)
    overflow: hidden
    text-overflow: ellipsis
    white-space: nowrap

  &__summary
    margin-top: var(--nt-space-1)
    color: var(--nt-text-2)
    font-size: var(--nt-fs-caption)
    line-height: 1.4
    overflow: hidden
    text-overflow: ellipsis
    white-space: nowrap
</style>
