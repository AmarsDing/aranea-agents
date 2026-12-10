<template>
  <section class="tm-panel" :class="{ 'tm-panel--paused': paused }" :aria-busy="!loaded && !demoMode">
    <!-- 顶栏：清爽标题 + 右侧状态筛选与功能图标 -->
    <header class="tm-panel__head">
      <div class="tm-panel__brand">
        <button
          type="button"
          class="tm-pulse-dot"
          :class="{
            'tm-pulse-dot--live': wsConnected && !paused,
            'tm-pulse-dot--paused': paused,
          }"
          :aria-pressed="!paused"
          :aria-label="t('today.mission.toggleStreamHint')"
          @click="emit('togglePause')"
        >
          <q-tooltip>{{ t('today.mission.toggleStreamHint') }}</q-tooltip>
        </button>
        <h2 class="tm-panel__title">{{ t('today.mission.title') }}</h2>
      </div>

      <div class="tm-panel__controls">
        <div class="tm-seg" role="tablist" :aria-label="t('today.inbox.filterLabel')">
          <button
            v-for="opt in filterTabs"
            :key="opt.key"
            type="button"
            role="tab"
            class="tm-seg__btn"
            :data-mission-filter="opt.key"
            :aria-selected="filter === opt.key"
            @click="filter = opt.key"
          >
            <span>{{ opt.label }}</span>
            <span v-if="opt.count > 0 || opt.key === 'all'" class="tm-seg__cnt today-mono">{{ opt.count }}</span>
          </button>
        </div>

        <button
          type="button"
          class="tm-head-icon"
          :class="{ 'tm-head-icon--active': demoMode }"
          :aria-pressed="demoMode"
          :aria-label="t('today.mission.demoBtn')"
          @click="emit('toggleDemo')"
        >
          <q-icon name="bolt" size="16px" />
          <q-tooltip>{{ t('today.mission.demoHint') }}</q-tooltip>
        </button>

        <button
          type="button"
          class="tm-head-icon"
          :class="{ 'tm-head-icon--active': focusMode }"
          :aria-pressed="focusMode"
          :aria-label="focusMode ? t('today.mission.exitFocus') : t('today.mission.enterFocus')"
          @click="emit('toggleFocus')"
        >
          <q-icon :name="focusMode ? 'close_fullscreen' : 'open_in_full'" size="15px" />
          <q-tooltip>{{ focusMode ? t('today.mission.exitFocus') : t('today.mission.enterFocus') }}</q-tooltip>
        </button>

        <router-link class="today-link" to="/approvals">{{ t('today.inbox.viewAll') }}</router-link>
      </div>
    </header>

    <p v-if="demoMode" class="tm-banner tm-banner--sim" role="status">
      {{ t('today.mission.demoBanner') }}
    </p>
    <p v-else-if="failed" class="today-note today-note--danger" role="alert">
      {{ t('today.inbox.failed') }}
    </p>
    <p v-else-if="degradedLabel" class="today-note today-note--warn" role="status">
      {{ t('today.inbox.degraded', { sources: degradedLabel }) }}
    </p>

    <p v-if="!loaded && !demoMode && missions.length === 0" class="today-empty">
      {{ t('today.inbox.loading') }}
    </p>

    <div v-else-if="missions.length === 0" class="tm-empty-box">
      <p class="tm-empty-box__text">{{ t('today.mission.empty') }}</p>
      <button type="button" class="tm-demo-cta" @click="emit('toggleDemo')">
        {{ t('today.mission.tryDemo') }}
      </button>
    </div>

    <!-- 主体双栏：左侧「任务卡 → 下属 Agent 头像列表」 : 右侧「执行检视舱」 -->
    <div v-else class="tm-body">
      <aside class="tm-tree-col" :aria-label="t('today.mission.treeAria')">
        <label class="tm-search">
          <q-icon name="search" size="15px" class="tm-search__icon" />
          <input
            ref="searchEl"
            v-model="keyword"
            type="search"
            autocomplete="off"
            spellcheck="false"
            class="tm-search__input"
            :placeholder="t('today.mission.searchPlaceholder')"
          />
        </label>

        <p v-if="filteredMissions.length === 0" class="today-empty">
          {{ t('today.inbox.filterEmpty') }}
        </p>

        <div
          v-else
          ref="listEl"
          class="tm-tree-scroll"
          role="tree"
          tabindex="0"
          :aria-label="t('today.mission.treeAria')"
          @keydown="onTreeKeydown"
          @mouseover="onTreeTipEnter"
          @mouseout="onTreeTipLeave"
          @focusin="onTreeTipEnter"
          @focusout="onTreeTipLeave"
          @pointerdown="clearHoverTip"
          @scroll.passive="clearHoverTip"
        >
          <MissionTreeCard
            v-for="m in filteredMissions"
            :key="m.id"
            :mission="m"
            :is-selected-task="sel.missionId === m.id && sel.kind === 'task'"
            :is-active-parent="sel.missionId === m.id && sel.kind !== 'task'"
            :selected-agent-id="sel.missionId === m.id ? sel.agentId : ''"
            :elapsed-tick="m.status === 'running' || m.origin === 'sim' ? pulseTick : 0"
            @pick-task="pickTask"
            @pick-agent="pickAgent"
            @contextmenu.prevent.stop="emit('itemContextmenu', $event, m)"
          />
        </div>

        <Teleport to="body">
          <div
            v-if="hoverTip"
            class="tm-float-tip"
            role="tooltip"
            :style="{ left: `${hoverTip.x}px`, top: `${hoverTip.y}px` }"
          >
            {{ hoverTip.text }}
          </div>
        </Teleport>

        <p v-if="!demoMode && inboxTotal > inboxShownCount" class="today-note">
          {{ t('today.inbox.more', { n: inboxTotal - inboxShownCount }) }}
        </p>
      </aside>

      <!-- 右栏：多态实时执行检视舱 -->
      <MissionInspectorStage
        v-if="currentMission"
        ref="stageEl"
        :mission="currentMission"
        :selection-kind="sel.kind"
        :selected-agent-id="sel.agentId"
        :selected-tool-id="sel.toolId"
        :busy="isCurrentBusy"
        :steer-busy="steerBusy"
        :loading-trace="Boolean(loadingTraceKey)"
        :batch-count="currentBatchCount"
        :paused="paused"
        @select-task="sel.kind = 'task'"
        @select-agent="onStageSelectAgent"
        @select-tool="onStageSelectTool"
        @decide="onStageDecide"
        @batch="emit('batch', $event)"
        @accept-delegated="emit('acceptDelegated', $event)"
        @steer="onStageSteer"
        @retry-sim="emit('retrySim', $event)"
        @retry-mission="onStageRetryMission"
        @stop-mission="onStageStopMission"
        @reassign-mission="onStageReassignMission"
        @open-chat="onStageOpenChat"
        @open-detail="onStageOpenDetail"
        @confirm-gate="onStageConfirmGate"
      />
      <p v-else class="today-empty">{{ t('today.inbox.selectHint') }}</p>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, nextTick, reactive, ref, shallowRef, watch } from 'vue';
import { useRouter } from 'vue-router';
import { useI18n } from 'vue-i18n';
import { batchableLowRisk, primaryAction, type DelegatedRow } from '../../features/today/logic';
import type {
  InboxAction,
  InboxItemRow,
  MissionAgentNode,
  MissionItem,
  MissionToolSpan,
} from '../../features/today/liveMission';
import MissionInspectorStage from './MissionInspectorStage.vue';
import MissionTreeCard from './MissionTreeCard.vue';

const props = defineProps<{
  missions: MissionItem[];
  inboxRows: InboxItemRow[];
  inboxTotal: number;
  loaded: boolean;
  failed: boolean;
  degraded: string[];
  busyIds: Set<string>;
  taskBusyIds: Set<string>;
  wsConnected: boolean;
  paused: boolean;
  demoMode: boolean;
  focusMode: boolean;
  pulseTick: number;
  loadingTraceKey: string;
  steerBusy: boolean;
}>();

const emit = defineEmits<{
  decide: [row: InboxItemRow, action: InboxAction, note: string];
  batch: [source: string];
  acceptDelegated: [row: DelegatedRow];
  inspect: [mission: MissionItem, agent: MissionAgentNode | null];
  steer: [mission: MissionItem, agent: MissionAgentNode, text: string, done?: (ok: boolean) => void];
  togglePause: [];
  toggleDemo: [];
  toggleFocus: [];
  retrySim: [missionId: string];
  retryMission: [mission: MissionItem, agent: MissionAgentNode | null];
  stopMission: [mission: MissionItem, agent: MissionAgentNode | null];
  reassignMission: [mission: MissionItem, agent: MissionAgentNode | null];
  openChat: [mission: MissionItem, agent: MissionAgentNode | null];
  openDetail: [mission: MissionItem];
  confirmGate: [mission: MissionItem, agent: MissionAgentNode, decision: 'approve' | 'deny'];
  itemContextmenu: [event: MouseEvent, mission: MissionItem];
}>();

const { t, te } = useI18n();
const router = useRouter();

const listEl = ref<HTMLElement | null>(null);
const searchEl = ref<HTMLInputElement | null>(null);
const stageEl = ref<{ openReject: () => void } | null>(null);

const filter = ref<'all' | 'running' | 'watch' | 'alert' | 'ok'>('all');
const keyword = ref('');

const sel = reactive<{
  kind: 'task' | 'agent' | 'tool';
  missionId: string;
  agentId: string;
  toolId: string;
}>({
  kind: 'task',
  missionId: '',
  agentId: '',
  toolId: '',
});

const inboxShownCount = computed(() => props.missions.filter((m) => m.origin === 'inbox').length);
const degradedLabel = computed(() => props.degraded.map(sourceLabel).join('、'));

const filterTabs = computed(() => {
  let running = 0;
  let watchCount = 0;
  let alertCount = 0;
  let okCount = 0;
  for (const m of props.missions) {
    if (m.status === 'running' || m.agents.some((a) => a.status === 'running')) running += 1;
    if (m.status === 'watch' || m.agents.some((a) => a.status === 'watch')) watchCount += 1;
    if (m.status === 'alert' || m.agents.some((a) => a.status === 'alert')) alertCount += 1;
    if (m.status === 'ok') okCount += 1;
  }
  const tabs: Array<{ key: 'all' | 'running' | 'watch' | 'alert' | 'ok'; label: string; count: number }> = [
    { key: 'all', label: t('today.inbox.filter.all'), count: props.missions.length },
    { key: 'running', label: t('today.mission.filter.running'), count: running },
    { key: 'watch', label: t('today.mission.filter.watch'), count: watchCount },
    { key: 'alert', label: t('today.mission.filter.alert'), count: alertCount },
  ];
  if (okCount > 0 || filter.value === 'ok') {
    tabs.push({ key: 'ok', label: t('today.mission.filter.ok'), count: okCount });
  }
  return tabs;
});

const filteredMissions = computed(() => {
  const q = keyword.value.trim().toLowerCase();
  return props.missions.filter((m) => {
    if (filter.value === 'running' && m.status !== 'running' && !m.agents.some((a) => a.status === 'running')) {
      return false;
    }
    if (filter.value === 'watch' && m.status !== 'watch' && !m.agents.some((a) => a.status === 'watch')) {
      return false;
    }
    if (filter.value === 'alert' && m.status !== 'alert' && !m.agents.some((a) => a.status === 'alert')) {
      return false;
    }
    if (filter.value === 'ok' && m.status !== 'ok') {
      return false;
    }
    if (!q) return true;
    return (
      m.title.toLowerCase().includes(q) ||
      m.agents.some(
        (a) => a.displayName.toLowerCase().includes(q) || a.tools.some((tl) => tl.name.toLowerCase().includes(q)),
      )
    );
  });
});

const hoverTip = shallowRef<{ text: string; x: number; y: number } | null>(null);
let hoverTipTarget: HTMLElement | null = null;

function onTreeTipEnter(event: Event) {
  const target = (event.target as HTMLElement | null)?.closest<HTMLElement>('[data-tm-tip]');
  if (!target || target === hoverTipTarget) return;
  const text = target.dataset.tmTip;
  if (!text) return;
  hoverTipTarget = target;
  const rect = target.getBoundingClientRect();
  hoverTip.value = {
    text,
    x: Math.round(rect.left + rect.width / 2),
    y: Math.round(rect.top - 6),
  };
}

function onTreeTipLeave(event: Event) {
  if (!hoverTipTarget) return;
  const related = (event as MouseEvent | FocusEvent).relatedTarget as Node | null;
  if (related && hoverTipTarget.contains(related)) return;
  clearHoverTip();
}

function clearHoverTip() {
  hoverTipTarget = null;
  if (hoverTip.value) hoverTip.value = null;
}

const filteredMissionMap = computed(() => {
  const map = new Map<string, MissionItem>();
  for (const m of filteredMissions.value) map.set(m.id, m);
  return map;
});

// 默认只展开当前选中的那 1 条任务，让左侧列表疏朗干净、不再密密麻麻
watch(
  filteredMissions,
  (list) => {
    const first = list[0];
    if (!first) return;
    if (!filteredMissionMap.value.has(sel.missionId)) {
      sel.missionId = first.id;
      sel.agentId = first.agents[0]?.id ?? '';
      sel.toolId = '';
      sel.kind = 'task';
      emit('inspect', first, first.agents[0] ?? null);
      return;
    }
    // 仍在列表里的任务：选中的 Agent / 工具消失时回落，避免右侧静默显示别的 Agent、左侧无高亮
    const cur = filteredMissionMap.value.get(sel.missionId)!;
    const agentAlive = cur.agents.find((a) => a.id === sel.agentId);
    if (!agentAlive) {
      sel.agentId = cur.agents[0]?.id ?? '';
      sel.toolId = '';
      if (sel.kind !== 'task') sel.kind = cur.agents.length > 0 ? 'agent' : 'task';
    } else if (sel.kind === 'tool' && !agentAlive.tools.some((tl) => tl.id === sel.toolId)) {
      sel.toolId = '';
      sel.kind = 'agent';
    }
  },
  { immediate: true },
);

// 对话线程进入新一轮（卡片 id 不变、当前轮次的编码任务换了）时，自动重新拉取右侧对话与过程
watch(
  () => {
    const m = filteredMissionMap.value.get(sel.missionId);
    return m ? `${m.id}|${m.agents.map((a) => a.codingTaskId || a.sessionId).join(',')}` : '';
  },
  (sig, prev) => {
    if (!sig || !prev || sig.split('|')[0] !== prev.split('|')[0]) return;
    const m = filteredMissionMap.value.get(sel.missionId);
    if (!m) return;
    emit('inspect', m, m.agents.find((a) => a.id === sel.agentId) ?? m.agents[0] ?? null);
  },
);

const currentMission = computed(() => filteredMissionMap.value.get(sel.missionId) ?? filteredMissions.value[0] ?? null);

const isCurrentBusy = computed(() => {
  const m = currentMission.value;
  if (!m) return false;
  if (m.inboxRow && props.busyIds.has(m.inboxRow.id)) return true;
  if (m.delegatedRow?.officeTaskId && props.taskBusyIds.has(m.delegatedRow.officeTaskId)) return true;
  return false;
});

const currentBatchCount = computed(() => {
  const row = currentMission.value?.inboxRow;
  if (!row || row.risk_level !== 'low') return 0;
  return batchableLowRisk(props.inboxRows, row.source).length;
});

function pickTask(m: MissionItem) {
  const nextAgentId = m.agents[0]?.id ?? '';
  if (sel.kind === 'task' && sel.missionId === m.id && sel.agentId === nextAgentId && sel.toolId === '') {
    return;
  }
  sel.kind = 'task';
  sel.missionId = m.id;
  sel.agentId = nextAgentId;
  sel.toolId = '';
  emit('inspect', m, m.agents[0] ?? null);
}

function pickAgent(m: MissionItem, ag: MissionAgentNode) {
  const nextToolId = ag.tools[0]?.id ?? '';
  if (sel.kind === 'agent' && sel.missionId === m.id && sel.agentId === ag.id && sel.toolId === nextToolId) {
    return;
  }
  sel.kind = 'agent';
  sel.missionId = m.id;
  sel.agentId = ag.id;
  sel.toolId = nextToolId;
  emit('inspect', m, ag);
}

function pickTool(m: MissionItem, ag: MissionAgentNode, tl: MissionToolSpan) {
  if (sel.kind === 'tool' && sel.missionId === m.id && sel.agentId === ag.id && sel.toolId === tl.id) {
    return;
  }
  sel.kind = 'tool';
  sel.missionId = m.id;
  sel.agentId = ag.id;
  sel.toolId = tl.id;
  emit('inspect', m, ag);
}

function onStageSelectAgent(agentId: string) {
  const m = currentMission.value;
  if (!m) return;
  const ag = m.agents.find((a) => a.id === agentId);
  if (ag) pickAgent(m, ag);
}

function onStageSelectTool(agentId: string, toolId: string) {
  const m = currentMission.value;
  if (!m) return;
  const ag = m.agents.find((a) => a.id === agentId);
  const tl = ag?.tools.find((x) => x.id === toolId);
  if (ag && tl) pickTool(m, ag, tl);
}

function onStageDecide(action: InboxAction, note: string) {
  const row = currentMission.value?.inboxRow;
  if (row) emit('decide', row, action, note);
}

function onStageSteer(agent: MissionAgentNode, text: string, done?: (ok: boolean) => void) {
  const m = currentMission.value;
  if (m) emit('steer', m, agent, text, done);
}

function onStageRetryMission(agent: MissionAgentNode | null) {
  const m = currentMission.value;
  if (m) emit('retryMission', m, agent);
}

function onStageStopMission(agent: MissionAgentNode | null) {
  const m = currentMission.value;
  if (m) emit('stopMission', m, agent);
}

function onStageReassignMission(agent: MissionAgentNode | null) {
  const m = currentMission.value;
  if (m) emit('reassignMission', m, agent);
}

function onStageOpenChat(agent: MissionAgentNode | null) {
  const m = currentMission.value;
  if (m) emit('openChat', m, agent);
}

function onStageOpenDetail() {
  const m = currentMission.value;
  if (m) emit('openDetail', m);
}

function onStageConfirmGate(agent: MissionAgentNode, decision: 'approve' | 'deny') {
  const m = currentMission.value;
  if (m) emit('confirmGate', m, agent, decision);
}

function sourceLabel(source: string): string {
  const key = `today.source.${source}`;
  return te(key) ? t(key) : source;
}

function onTreeKeydown(event: KeyboardEvent) {
  if (event.ctrlKey || event.metaKey || event.altKey) return;
  const key = event.key.length === 1 ? event.key.toLowerCase() : event.key;
  // 焦点在卡片内的按钮上时，Enter / Space 交给按钮自身（切换任务 / Agent），绝不误触「批准」「暂停」「驳回」
  const onChildControl =
    event.target !== listEl.value && Boolean((event.target as HTMLElement | null)?.closest('button'));
  if (onChildControl && (key === 'Enter' || key === ' ' || key === 'r' || key === 'o')) return;

  if (key === '/') {
    event.preventDefault();
    searchEl.value?.focus();
    return;
  }
  if (key === ' ') {
    event.preventDefault();
    emit('togglePause');
    return;
  }
  if (key === 'ArrowDown' || key === 'j' || key === 'ArrowUp' || key === 'k') {
    event.preventDefault();
    const nodes = Array.from(listEl.value?.querySelectorAll<HTMLButtonElement>('[data-mission-node]') ?? []);
    if (!nodes.length) return;
    // 左栏只有任务与 Agent 两级节点；工具选中态按所属 Agent 定位
    const activeToken = sel.kind === 'task' ? `task:${sel.missionId}` : `agent:${sel.missionId}:${sel.agentId}`;
    let idx = nodes.findIndex((el) => el.dataset.missionNode === activeToken);
    if (idx < 0) idx = nodes.findIndex((el) => el.dataset.missionNode === `task:${sel.missionId}`);
    const delta = key === 'ArrowDown' || key === 'j' ? 1 : -1;
    const next = nodes[Math.max(0, Math.min(nodes.length - 1, (idx < 0 ? 0 : idx) + delta))];
    next?.click();
    next?.scrollIntoView({ block: 'nearest' });
    return;
  }
  if (key === 'ArrowLeft' && currentMission.value) {
    event.preventDefault();
    sel.kind = 'task';
    return;
  }
  if (key === 'ArrowRight' && currentMission.value) {
    event.preventDefault();
    const ag = currentMission.value.agents[0];
    if (ag) pickAgent(currentMission.value, ag);
    return;
  }
  if (key === 'Enter' && currentMission.value) {
    const row = currentMission.value.inboxRow;
    if (row) {
      const act = primaryAction(row);
      if (act) emit('decide', row, act, '');
      else if (row.link) void router.push(row.link);
    } else if (currentMission.value.link) {
      void router.push(currentMission.value.link);
    }
    return;
  }
  if (key === 'r') {
    stageEl.value?.openReject();
    return;
  }
  if (key === 'o' && currentMission.value?.link) {
    void router.push(currentMission.value.link);
  }
}

function focusList() {
  listEl.value?.focus();
}

function selectInboxId(inboxId: string) {
  const target = props.missions.find((m) => m.inboxRow?.id === inboxId);
  if (target) {
    filter.value = 'all';
    pickTask(target);
    void nextTick(() => listEl.value?.focus());
  }
}

defineExpose({ focusList, selectInboxId });
</script>

<style scoped>
.tm-panel {
  display: flex;
  flex-direction: column;
  min-width: 0;
  min-height: 0;
  overflow: hidden;
}

.tm-panel__head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--nt-space-2) var(--nt-space-3);
  margin: 0 0 var(--nt-space-2);
  padding-bottom: var(--nt-space-2);
  border-bottom: 1px solid var(--nt-border-1);
}

.tm-panel__brand {
  display: flex;
  align-items: center;
  gap: var(--nt-space-2);
  min-width: 0;
}

/* 极简同步呼吸灯（去掉冗长 LIVE · WS 胶囊） */
.tm-pulse-dot {
  width: 8px;
  height: 8px;
  padding: 0;
  border: 0;
  border-radius: var(--nt-radius-pill);
  background: var(--nt-accent);
}

.tm-pulse-dot--live {
  background: var(--nt-run);
  box-shadow: 0 0 8px var(--nt-run);
}

.tm-pulse-dot--paused {
  background: var(--nt-text-3);
  box-shadow: none;
}

.tm-panel__title {
  margin: 0;
  color: var(--nt-text-0);
  font-size: var(--nt-fs-title);
  font-weight: 600;
  line-height: 1.3;
  white-space: nowrap;
}

.tm-panel__controls {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--nt-space-2);
}

.tm-seg {
  display: inline-flex;
  align-items: center;
  gap: var(--nt-space-1);
  padding: calc(var(--nt-space-1) / 2);
  border: 1px solid var(--nt-field-border);
  border-radius: var(--nt-radius-m);
  background: var(--nt-field-bg);
}

.tm-seg__btn {
  display: inline-flex;
  align-items: center;
  gap: var(--nt-space-1);
  height: 26px;
  padding: 0 var(--nt-space-2);
  border: 1px solid transparent;
  border-radius: var(--nt-radius-s);
  background: transparent;
  color: var(--nt-text-2);
  font-size: var(--nt-fs-caption);
  white-space: nowrap;
  transition:
    background var(--nt-transition),
    color var(--nt-transition),
    border-color var(--nt-transition);
}

.tm-seg__btn:hover {
  color: var(--nt-text-0);
}

.tm-seg__btn[aria-selected='true'] {
  background: var(--nt-accent-soft);
  border-color: var(--nt-accent-border);
  color: var(--nt-text-0);
  font-weight: 600;
}

.tm-seg__cnt {
  color: var(--nt-text-3);
  font-size: var(--nt-fs-micro);
}

.tm-seg__btn[aria-selected='true'] .tm-seg__cnt {
  color: var(--nt-accent);
}

/* 顶栏紧凑纯图标切换按钮 */
.tm-head-icon {
  display: inline-grid;
  place-items: center;
  width: 28px;
  height: 28px;
  padding: 0;
  border: 1px solid var(--nt-border-1);
  border-radius: var(--nt-radius-s);
  background: var(--nt-tile-bg);
  color: var(--nt-text-2);
  transition:
    border-color var(--nt-transition),
    color var(--nt-transition),
    background var(--nt-transition);
}

.tm-head-icon:hover {
  border-color: var(--nt-accent-border);
  color: var(--nt-text-0);
}

.tm-head-icon--active {
  border-color: var(--nt-accent);
  background: var(--nt-accent-soft);
  color: var(--nt-accent);
}

.tm-banner {
  margin: 0 0 var(--nt-space-2);
  padding: var(--nt-space-1) var(--nt-space-3);
  border-radius: var(--nt-radius-s);
  font-size: var(--nt-fs-caption);
}

.tm-banner--sim {
  border: 1px dashed var(--nt-accent-border);
  background: var(--nt-accent-soft);
  color: var(--nt-text-1);
}

.tm-empty-box {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: var(--nt-space-3);
  padding: var(--nt-space-6) var(--nt-space-4);
  border: 1px dashed var(--nt-border-1);
  border-radius: var(--nt-radius-m);
  background: var(--nt-tile-bg);
}

.tm-empty-box__text {
  margin: 0;
  color: var(--nt-text-2);
  font-size: var(--nt-fs-panel);
}

.tm-demo-cta {
  height: 30px;
  padding: 0 var(--nt-space-3);
  border: 1px solid var(--nt-accent-border);
  border-radius: var(--nt-radius-s);
  background: var(--nt-accent-soft);
  color: var(--nt-accent);
  font-size: var(--nt-fs-caption);
  font-weight: 600;
}

.tm-body {
  display: grid;
  flex: 1;
  grid-template-columns: minmax(210px, 0.76fr) minmax(0, 1.44fr);
  gap: var(--nt-space-3);
  min-width: 0;
  min-height: 0;
}

.tm-tree-col {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-2);
  min-width: 0;
  min-height: 0;
}

.tm-search {
  display: flex;
  align-items: center;
  gap: var(--nt-space-2);
  height: 30px;
  padding: 0 var(--nt-space-2);
  border: 1px solid var(--nt-field-border);
  border-radius: var(--nt-radius-s);
  background: var(--nt-field-bg);
}

.tm-search:focus-within {
  border-color: var(--nt-accent-border);
}

.tm-search__icon {
  color: var(--nt-text-3);
}

.tm-search__input {
  flex: 1;
  min-width: 0;
  border: 0;
  background: transparent;
  color: var(--nt-text-0);
  font-size: var(--nt-fs-caption);
  outline: none;
}

.tm-search__input::placeholder {
  color: var(--nt-text-3);
}

.tm-tree-scroll {
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: var(--nt-space-2);
  min-height: 0;
  overflow-y: auto;
  padding-right: var(--nt-space-1);
  contain: layout style;
}

.tm-tree-scroll:focus-visible {
  outline: var(--focus-ring);
  outline-offset: 2px;
}

:global(.tm-float-tip) {
  position: fixed;
  z-index: 9999;
  max-width: 260px;
  padding: calc(var(--nt-space-1) / 2) var(--nt-space-2);
  border: 1px solid var(--nt-border-1);
  border-radius: var(--nt-radius-s);
  background: var(--nt-data-raised);
  box-shadow: var(--nt-shadow-depth);
  color: var(--nt-text-0);
  font-size: var(--nt-fs-micro);
  line-height: 1.4;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  pointer-events: none;
  transform: translate(-50%, -100%);
}

@media (width <= 920px) {
  .tm-body {
    grid-template-columns: minmax(0, 1fr);
  }

  .tm-tree-scroll {
    max-height: 280px;
  }
}
</style>
