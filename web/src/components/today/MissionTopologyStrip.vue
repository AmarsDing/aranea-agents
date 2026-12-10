<template>
  <section class="tm-topo" :class="{ 'tm-topo--paused': paused }" :aria-label="t('today.mission.topoAria')">
    <!-- 顶部光学地平线 -->
    <span class="tm-topo__horizon" aria-hidden="true" />

    <div class="tm-topo__stage" role="group" :aria-label="mission.title">
      <!-- 态 A：多 Agent 协同拓扑（统筹主脑 ──▶ 多路子 Agent / 部门主管 ──▶ 拍板汇总门） -->
      <div v-if="workers.length > 0" class="tm-topo__grid">
        <!-- 左端：统筹主脑卡片（若存在主脑角色）或并列协同触发源卡片（如多路编码工具并行） -->
        <div class="tm-topo__col tm-topo__col--side">
          <button
            v-if="leadAgent"
            type="button"
            class="tm-topo__card tm-topo__card--anchor"
            :class="[`tm-topo__card--${leadAgent.status}`, { 'tm-topo__card--selected': isLeadSelected }]"
            :aria-pressed="isLeadSelected"
            :title="`${leadAgent.displayName} · ${statusShort(leadAgent)}`"
            @click="emit('selectAgent', leadAgent.id)"
          >
            <span v-if="isLeadSelected" class="tm-topo__prism" aria-hidden="true" />

            <span class="tm-topo__card-top">
              <span class="tm-topo__label">{{ leadAgent.displayName }}</span>
              <span class="tm-topo__dot" aria-hidden="true" />
            </span>
            <span class="tm-topo__card-foot">
              <span class="tm-topo__meta" translate="no">{{ statusShort(leadAgent) }}</span>
            </span>

            <span
              class="tm-topo__port tm-topo__port--right"
              :class="{
                'tm-topo__port--active': isLeadSelected || hasSelectedWorker || hasRunningWorker,
              }"
              aria-hidden="true"
            />
          </button>

          <button
            v-else
            type="button"
            class="tm-topo__card tm-topo__card--anchor tm-topo__card--ok"
            :title="`${triggerLabel} · ${engineLabel}`"
            @click="emit('selectTask')"
          >
            <span class="tm-topo__card-top">
              <span class="tm-topo__label">{{ triggerLabel }}</span>
              <span class="tm-topo__dot" aria-hidden="true" />
            </span>
            <span class="tm-topo__card-foot">
              <span class="tm-topo__meta" translate="no">{{ engineLabel }}</span>
            </span>
            <span
              class="tm-topo__port tm-topo__port--right"
              :class="{
                'tm-topo__port--active': hasSelectedWorker || hasRunningWorker,
              }"
              aria-hidden="true"
            />
          </button>
        </div>

        <!-- 左段光缆：统筹主脑 ──▶ 各并行子 Agent -->
        <svg class="tm-topo__wires" :viewBox="`0 0 100 ${stageHeight}`" preserveAspectRatio="none" aria-hidden="true">
          <path
            v-for="(worker, idx) in workers"
            :key="`in-base-${worker.id}`"
            class="tm-topo__wire-base"
            :class="edgeStateClass(worker, 'in')"
            :d="branchInPath(workerCenterY(idx))"
            vector-effect="non-scaling-stroke"
          />
          <g v-for="(worker, idx) in workers" :key="`in-fx-${worker.id}`">
            <path
              v-if="edgeGlowActive(worker, 'in')"
              class="tm-topo__wire-glow"
              :class="edgeStateClass(worker, 'in')"
              :d="branchInPath(workerCenterY(idx))"
              vector-effect="non-scaling-stroke"
            />
            <path
              v-if="edgeGlowActive(worker, 'in')"
              class="tm-topo__wire-base"
              :class="edgeStateClass(worker, 'in')"
              :d="branchInPath(workerCenterY(idx))"
              vector-effect="non-scaling-stroke"
            />
            <path
              v-if="edgePulseActive(worker, 'in')"
              class="tm-topo__wire-pulse"
              :class="edgeStateClass(worker, 'in')"
              :d="branchInPath(workerCenterY(idx))"
              pathLength="100"
              vector-effect="non-scaling-stroke"
            />
          </g>
        </svg>

        <!-- 中段：并行执行子 Agent / 部门卡片 -->
        <div class="tm-topo__col tm-topo__col--workers">
          <button
            v-for="worker in workers"
            :key="worker.id"
            type="button"
            class="tm-topo__card tm-topo__card--worker"
            :class="[`tm-topo__card--${worker.status}`, { 'tm-topo__card--selected': isWorkerSelected(worker) }]"
            :aria-pressed="isWorkerSelected(worker)"
            :title="`${worker.displayName} · ${statusShort(worker)}`"
            @click="emit('selectAgent', worker.id)"
          >
            <span v-if="isWorkerSelected(worker)" class="tm-topo__prism" aria-hidden="true" />

            <span
              class="tm-topo__port tm-topo__port--left"
              :class="{
                'tm-topo__port--active': isWorkerSelected(worker) || worker.status === 'running',
                'tm-topo__port--alert': worker.status === 'alert',
              }"
              aria-hidden="true"
            />
            <span class="tm-topo__dot" aria-hidden="true" />
            <span class="tm-topo__label">{{ worker.displayName }}</span>
            <span class="tm-topo__badge" translate="no">{{ statusShort(worker) }}</span>
            <span
              class="tm-topo__port tm-topo__port--right"
              :class="{
                'tm-topo__port--active': isWorkerSelected(worker) || worker.status === 'running',
                'tm-topo__port--alert': worker.status === 'alert',
              }"
              aria-hidden="true"
            />
          </button>
        </div>

        <!-- 右段光缆：各并行子 Agent ──▶ 拍板汇总门 -->
        <svg class="tm-topo__wires" :viewBox="`0 0 100 ${stageHeight}`" preserveAspectRatio="none" aria-hidden="true">
          <path
            v-for="(worker, idx) in workers"
            :key="`out-base-${worker.id}`"
            class="tm-topo__wire-base"
            :class="edgeStateClass(worker, 'out')"
            :d="branchOutPath(workerCenterY(idx))"
            vector-effect="non-scaling-stroke"
          />
          <g v-for="(worker, idx) in workers" :key="`out-fx-${worker.id}`">
            <path
              v-if="edgeGlowActive(worker, 'out')"
              class="tm-topo__wire-glow"
              :class="edgeStateClass(worker, 'out')"
              :d="branchOutPath(workerCenterY(idx))"
              vector-effect="non-scaling-stroke"
            />
            <path
              v-if="edgeGlowActive(worker, 'out')"
              class="tm-topo__wire-base"
              :class="edgeStateClass(worker, 'out')"
              :d="branchOutPath(workerCenterY(idx))"
              vector-effect="non-scaling-stroke"
            />
            <path
              v-if="edgePulseActive(worker, 'out')"
              class="tm-topo__wire-pulse"
              :class="edgeStateClass(worker, 'out')"
              :d="branchOutPath(workerCenterY(idx))"
              pathLength="100"
              vector-effect="non-scaling-stroke"
            />
          </g>
        </svg>

        <!-- 右端：任务拍板 / 汇总门卡片 -->
        <div class="tm-topo__col tm-topo__col--side">
          <button
            type="button"
            class="tm-topo__card tm-topo__card--anchor tm-topo__card--gate"
            :class="[`tm-topo__card--${gateStatus}`, { 'tm-topo__card--selected': isGateSelected }]"
            :aria-pressed="isGateSelected"
            :title="`${gateTitleLabel} · ${gateSubLabel}`"
            @click="emit('selectTask')"
          >
            <span v-if="isGateSelected" class="tm-topo__prism" aria-hidden="true" />

            <span
              class="tm-topo__port tm-topo__port--left"
              :class="{
                'tm-topo__port--active': isGateSelected || hasSelectedWorker || hasRunningWorker,
                'tm-topo__port--warn': gateStatus === 'watch' && !isGateSelected,
                'tm-topo__port--alert': gateStatus === 'alert',
              }"
              aria-hidden="true"
            />
            <span class="tm-topo__card-top">
              <span class="tm-topo__label">{{ gateTitleLabel }}</span>
              <span class="tm-topo__dot" aria-hidden="true" />
            </span>
            <span class="tm-topo__card-foot">
              <span class="tm-topo__meta" translate="no">{{ gateSubLabel }}</span>
            </span>
          </button>
        </div>
      </div>

      <!-- 态 B：单 Agent 全链路执行流图（触发源 ──▶ 执行 Agent ──▶ 卡点/结果门） -->
      <div v-else class="tm-topo__grid tm-topo__grid--single">
        <!-- 卡片 1：触发源 -->
        <div class="tm-topo__col tm-topo__col--side">
          <button
            type="button"
            class="tm-topo__card tm-topo__card--anchor tm-topo__card--ok"
            :title="`${triggerLabel} · ${engineLabel}`"
            @click="emit('selectTask')"
          >
            <span class="tm-topo__card-top">
              <span class="tm-topo__label">{{ triggerLabel }}</span>
              <span class="tm-topo__dot" aria-hidden="true" />
            </span>
            <span class="tm-topo__card-foot">
              <span class="tm-topo__meta" translate="no">{{ engineLabel }}</span>
            </span>
            <span
              class="tm-topo__port tm-topo__port--right"
              :class="{ 'tm-topo__port--active': selectionKind === 'agent' || mission.status === 'running' }"
              aria-hidden="true"
            />
          </button>
        </div>

        <!-- 左段光缆 -->
        <svg class="tm-topo__wires" viewBox="0 0 100 72" preserveAspectRatio="none" aria-hidden="true">
          <path
            class="tm-topo__wire-base"
            :class="singleEdgeClass('in')"
            d="M 0 36 L 100 36"
            vector-effect="non-scaling-stroke"
          />
          <path
            v-if="selectionKind === 'agent' || isGateSelected || mission.status === 'running'"
            class="tm-topo__wire-glow"
            :class="singleEdgeClass('in')"
            d="M 0 36 L 100 36"
            vector-effect="non-scaling-stroke"
          />
          <path
            v-if="(selectionKind === 'agent' || isGateSelected || mission.status === 'running') && !paused"
            class="tm-topo__wire-pulse"
            :class="singleEdgeClass('in')"
            d="M 0 36 L 100 36"
            pathLength="100"
            vector-effect="non-scaling-stroke"
          />
        </svg>

        <!-- 卡片 2：执行 Agent -->
        <div class="tm-topo__col tm-topo__col--side">
          <button
            v-if="leadAgent"
            type="button"
            class="tm-topo__card tm-topo__card--anchor"
            :class="[`tm-topo__card--${leadAgent.status}`, { 'tm-topo__card--selected': selectionKind === 'agent' }]"
            :aria-pressed="selectionKind === 'agent'"
            :title="`${leadAgent.displayName} · ${singleAgentMeta}`"
            @click="emit('selectAgent', leadAgent.id)"
          >
            <span v-if="selectionKind === 'agent'" class="tm-topo__prism" aria-hidden="true" />

            <span
              class="tm-topo__port tm-topo__port--left"
              :class="{ 'tm-topo__port--active': selectionKind === 'agent' || mission.status === 'running' }"
              aria-hidden="true"
            />
            <span class="tm-topo__card-top">
              <span class="tm-topo__label">{{ leadAgent.displayName }}</span>
              <span class="tm-topo__dot" aria-hidden="true" />
            </span>
            <span class="tm-topo__card-foot">
              <span class="tm-topo__meta" translate="no">{{ singleAgentMeta }}</span>
            </span>
            <span
              class="tm-topo__port tm-topo__port--right"
              :class="{
                'tm-topo__port--active': selectionKind === 'agent' || isGateSelected || mission.status === 'running',
                'tm-topo__port--alert': mission.status === 'alert',
              }"
              aria-hidden="true"
            />
          </button>
        </div>

        <!-- 右段光缆 -->
        <svg class="tm-topo__wires" viewBox="0 0 100 72" preserveAspectRatio="none" aria-hidden="true">
          <path
            class="tm-topo__wire-base"
            :class="singleEdgeClass('out')"
            d="M 0 36 L 100 36"
            vector-effect="non-scaling-stroke"
          />
          <path
            v-if="
              selectionKind === 'agent' || isGateSelected || mission.status === 'running' || mission.status === 'alert'
            "
            class="tm-topo__wire-glow"
            :class="singleEdgeClass('out')"
            d="M 0 36 L 100 36"
            vector-effect="non-scaling-stroke"
          />
          <path
            v-if="(selectionKind === 'agent' || isGateSelected || mission.status === 'running') && !paused"
            class="tm-topo__wire-pulse"
            :class="singleEdgeClass('out')"
            d="M 0 36 L 100 36"
            pathLength="100"
            vector-effect="non-scaling-stroke"
          />
        </svg>

        <!-- 卡片 3：结果 / 处置门 -->
        <div class="tm-topo__col tm-topo__col--side">
          <button
            type="button"
            class="tm-topo__card tm-topo__card--anchor tm-topo__card--gate"
            :class="[`tm-topo__card--${mission.status}`, { 'tm-topo__card--selected': isGateSelected }]"
            :aria-pressed="isGateSelected"
            :title="`${mission.errorCode || gateTitleLabel} · ${gateSubLabel}`"
            @click="emit('selectTask')"
          >
            <span v-if="isGateSelected" class="tm-topo__prism" aria-hidden="true" />

            <span
              class="tm-topo__port tm-topo__port--left"
              :class="{
                'tm-topo__port--active': isGateSelected || selectionKind === 'agent' || mission.status === 'running',
                'tm-topo__port--warn': mission.status === 'watch' && !isGateSelected,
                'tm-topo__port--alert': mission.status === 'alert',
              }"
              aria-hidden="true"
            />
            <span class="tm-topo__card-top">
              <span class="tm-topo__label">{{ mission.errorCode || gateTitleLabel }}</span>
              <span class="tm-topo__dot" aria-hidden="true" />
            </span>
            <span class="tm-topo__card-foot">
              <span class="tm-topo__meta" translate="no">{{ gateSubLabel }}</span>
            </span>
          </button>
        </div>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import type { MissionAgentNode, MissionItem, MissionStatus } from '../../features/today/liveMission';

const WORKER_HEIGHT = 44;
const WORKER_GAP = 12;
const MIN_STAGE_HEIGHT = 88;

const props = defineProps<{
  mission: MissionItem;
  selectionKind: 'task' | 'agent' | 'tool';
  selectedAgentId: string;
  paused: boolean;
}>();

const emit = defineEmits<{
  selectTask: [];
  selectAgent: [agentId: string];
}>();

const { t, te } = useI18n();

// 若多 Agent 中首节点并非统筹主脑（如 Claude Code + Codex 多 worktree 并行对等协作），全部作为并行中段节点绘制，避免误画为上下级串联
const hasExplicitLead = computed(() => props.mission.agents.length > 1 && props.mission.agents[0]?.role === 'lead');
const leadAgent = computed(() => {
  if (props.mission.agents.length <= 1) return props.mission.agents[0] ?? null;
  return hasExplicitLead.value ? (props.mission.agents[0] ?? null) : null;
});
const workers = computed(() => {
  if (props.mission.agents.length <= 1) return [];
  return hasExplicitLead.value ? props.mission.agents.slice(1, 5) : props.mission.agents.slice(0, 4);
});

const isLeadSelected = computed(
  () => Boolean(leadAgent.value && props.selectedAgentId === leadAgent.value.id) && props.selectionKind !== 'task',
);
const isGateSelected = computed(() => props.selectionKind === 'task');
const hasSelectedWorker = computed(() => workers.value.some((w) => isWorkerSelected(w)));
const hasRunningWorker = computed(() => workers.value.some((w) => w.status === 'running'));

const stackHeight = computed(() => {
  const count = workers.value.length;
  if (count <= 0) return MIN_STAGE_HEIGHT;
  return count * WORKER_HEIGHT + (count - 1) * WORKER_GAP;
});

const stageHeight = computed(() => Math.max(MIN_STAGE_HEIGHT, stackHeight.value));
const midY = computed(() => stageHeight.value / 2);

const triggerLabel = computed(() => {
  const key = `today.source.${props.mission.source}`;
  if (te(key)) return t(key);
  return props.mission.origin === 'delegated' ? t('today.mission.triggerDelegated') : t('today.mission.triggerAuto');
});

const engineLabel = computed(() => {
  if (props.mission.source === 'coding_task') return 'ACP CLI';
  if (props.mission.writerMode === 'rule' || props.mission.source === 'cron_failure') {
    return t('today.mission.writerShort.rule');
  }
  return t('today.mission.writerShort.model');
});

const singleAgentMeta = computed(() => {
  const ag = leadAgent.value;
  if (!ag) return '';
  if (ag.tools.length > 0) return t('today.mission.stepsCount', { n: ag.tools.length });
  return statusShort(ag);
});

const gateStatus = computed<MissionStatus>(() => {
  if (props.mission.status === 'alert' || workers.value.some((w) => w.status === 'alert')) return 'alert';
  if (props.mission.status === 'watch' || workers.value.some((w) => w.status === 'watch')) return 'watch';
  return props.mission.status;
});

const gateTitleLabel = computed(() =>
  gateStatus.value === 'ok' ? t('today.mission.status.ok') : t('today.mission.gateShort'),
);

const gateSubLabel = computed(() => statusText(gateStatus.value));

function isWorkerSelected(worker: MissionAgentNode): boolean {
  return props.selectedAgentId === worker.id && props.selectionKind !== 'task';
}

function workerCenterY(idx: number): number {
  const offsetTop = (stageHeight.value - stackHeight.value) / 2;
  return offsetTop + idx * (WORKER_HEIGHT + WORKER_GAP) + WORKER_HEIGHT / 2;
}

function branchInPath(cy: number): string {
  const my = midY.value;
  return `M 0 ${my} C 52 ${my}, 48 ${cy}, 100 ${cy}`;
}

function branchOutPath(cy: number): string {
  const my = midY.value;
  return `M 0 ${cy} C 52 ${cy}, 48 ${my}, 100 ${my}`;
}

function edgeStateClass(worker: MissionAgentNode, side: 'in' | 'out') {
  const selected = isWorkerSelected(worker);
  const sideSelected = side === 'in' ? isLeadSelected.value : isGateSelected.value;
  return {
    'tm-topo__wire--selected': selected,
    'tm-topo__wire--soft': !selected && sideSelected,
    'tm-topo__wire--flow': worker.status === 'running',
    'tm-topo__wire--alert': worker.status === 'alert',
  };
}

function edgeGlowActive(worker: MissionAgentNode, side: 'in' | 'out'): boolean {
  if (isWorkerSelected(worker)) return true;
  if (worker.status === 'running' || worker.status === 'alert') return true;
  return side === 'in' ? isLeadSelected.value : isGateSelected.value;
}

function edgePulseActive(worker: MissionAgentNode, side: 'in' | 'out'): boolean {
  if (props.paused) return false;
  if (isWorkerSelected(worker) || worker.status === 'running') return true;
  return side === 'in' ? isLeadSelected.value : isGateSelected.value;
}

function singleEdgeClass(side: 'in' | 'out') {
  const agentSel = props.selectionKind === 'agent';
  const gateSel = isGateSelected.value;
  return {
    'tm-topo__wire--selected': agentSel || (side === 'out' && gateSel),
    'tm-topo__wire--soft': side === 'in' && gateSel,
    'tm-topo__wire--flow': props.mission.status === 'running',
    'tm-topo__wire--alert': side === 'out' && props.mission.status === 'alert',
  };
}

function statusText(st: MissionStatus): string {
  return t(`today.mission.status.${st}`);
}

function statusShort(agent: MissionAgentNode): string {
  if (agent.status === 'running' && agent.tokensPerSec !== null) {
    return `${agent.tokensPerSec} tok/s`;
  }
  return statusText(agent.status);
}
</script>

<style scoped>
/* ══ 科技感清透玻璃拓扑舞台（清晰蓝图网格 + 透底光斑，让玻璃卡片真正清澈见底） ══ */
.tm-topo {
  position: relative;
  flex: none;
  padding: var(--nt-space-6) var(--nt-space-4);
  overflow: hidden;
  background:
    linear-gradient(color-mix(in srgb, var(--nt-accent) 13%, transparent) 1px, transparent 1px),
    linear-gradient(90deg, color-mix(in srgb, var(--nt-accent) 13%, transparent) 1px, transparent 1px),
    radial-gradient(ellipse 68% 90% at 50% 50%, color-mix(in srgb, var(--nt-bg-2) 52%, transparent), transparent 78%),
    color-mix(in srgb, var(--nt-data-inset) 92%, var(--nt-bg-0));
  background-size:
    20px 20px,
    20px 20px,
    auto,
    auto;
  border-bottom: 1px solid color-mix(in srgb, var(--nt-text-0) 7%, transparent);
}

/* 顶部光学地平线 */
.tm-topo__horizon {
  position: absolute;
  top: 0;
  right: 16%;
  left: 16%;
  height: 1px;
  background: linear-gradient(
    90deg,
    transparent 0%,
    color-mix(in srgb, var(--nt-accent) 24%, transparent) 36%,
    color-mix(in srgb, var(--nt-ink-inverse) 20%, var(--nt-accent)) 50%,
    color-mix(in srgb, var(--nt-accent) 24%, transparent) 64%,
    transparent 100%
  );
  pointer-events: none;
}

.tm-topo__stage {
  position: relative;
  z-index: 1;
  width: 100%;
}

/* ══ 5 列舒展网格：左卡片 | 光缆 | 中卡片 | 光缆 | 右卡片 ══ */
.tm-topo__grid {
  display: grid;
  grid-template-columns:
    minmax(0, 1.06fr)
    clamp(24px, 6.5%, 48px)
    minmax(0, 1.42fr)
    clamp(24px, 6.5%, 48px)
    minmax(0, 1.06fr);
  align-items: stretch;
  min-height: 88px;
}

.tm-topo__grid--single {
  grid-template-columns:
    minmax(0, 1fr)
    clamp(26px, 7%, 52px)
    minmax(0, 1.16fr)
    clamp(26px, 7%, 52px)
    minmax(0, 1fr);
  min-height: 72px;
}

.tm-topo__col {
  display: flex;
  flex-direction: column;
  justify-content: center;
  min-width: 0;
}

.tm-topo__col--workers {
  gap: var(--nt-space-3);
}

/* ══ 光纤贝塞尔连线（轻盈通透光轨） ══ */
.tm-topo__wires {
  display: block;
  width: 100%;
  height: 100%;
  overflow: visible;
  pointer-events: none;
}

.tm-topo__wire-base {
  fill: none;
  stroke: color-mix(in srgb, var(--nt-border-2) 56%, transparent);
  stroke-width: 1.3;
  transition:
    stroke var(--nt-transition),
    opacity var(--nt-transition);
}

.tm-topo__wire-base.tm-topo__wire--soft {
  stroke: color-mix(in srgb, var(--nt-accent) 40%, var(--nt-border-2));
}

.tm-topo__wire-base.tm-topo__wire--flow {
  stroke: color-mix(in srgb, var(--nt-run) 74%, transparent);
  stroke-width: 1.45;
}

.tm-topo__wire-base.tm-topo__wire--alert {
  stroke: color-mix(in srgb, var(--nt-danger) 64%, transparent);
  stroke-width: 1.45;
}

.tm-topo__wire-base.tm-topo__wire--selected {
  stroke: color-mix(in srgb, var(--nt-accent) 70%, transparent);
  stroke-width: 1.55;
}

.tm-topo__wire-glow {
  fill: none;
  stroke: color-mix(in srgb, var(--nt-accent) 15%, transparent);
  stroke-width: 4.5;
  stroke-linecap: round;
  transition: stroke var(--nt-transition);
}

.tm-topo__wire-glow.tm-topo__wire--soft {
  stroke: color-mix(in srgb, var(--nt-accent) 10%, transparent);
  stroke-width: 3.5;
}

.tm-topo__wire-glow.tm-topo__wire--flow {
  stroke: color-mix(in srgb, var(--nt-run) 20%, transparent);
}

.tm-topo__wire-glow.tm-topo__wire--alert {
  stroke: color-mix(in srgb, var(--nt-danger) 18%, transparent);
}

.tm-topo__wire-glow.tm-topo__wire--selected {
  stroke: color-mix(in srgb, var(--nt-accent) 18%, transparent);
  stroke-width: 5;
}

.tm-topo__wire-pulse {
  fill: none;
  stroke: color-mix(in srgb, var(--nt-ink-inverse) 32%, var(--nt-accent));
  stroke-width: 1.8;
  stroke-linecap: round;
  stroke-dasharray: 18 82;
  opacity: 62%;
  animation: tm-fiber-pulse 2.4s linear infinite;
}

.tm-topo__wire-pulse.tm-topo__wire--soft {
  opacity: 38%;
  animation-duration: 3.2s;
}

.tm-topo__wire-pulse.tm-topo__wire--flow {
  stroke: color-mix(in srgb, var(--nt-ink-inverse) 26%, var(--nt-run));
  stroke-dasharray: 20 80;
  opacity: 76%;
  animation-duration: 1.45s;
}

.tm-topo__wire-pulse.tm-topo__wire--selected {
  stroke: color-mix(in srgb, var(--nt-ink-inverse) 34%, var(--nt-accent));
  stroke-width: 1.9;
  stroke-dasharray: 22 78;
  opacity: 72%;
  animation-duration: 2s;
}

.tm-topo--paused .tm-topo__wire-pulse {
  animation: none;
}

@keyframes tm-fiber-pulse {
  from {
    stroke-dashoffset: 100;
  }

  to {
    stroke-dashoffset: 0;
  }
}

/* ══ 清透薄玻璃卡片（中心微聚光、向外渐隐至全透明 · 低模糊透出底网格 · 柔弱羽化边缘） ══ */
.tm-topo__card {
  position: relative;
  display: flex;
  flex: none;
  width: 100%;
  min-width: 0;
  margin: 0;
  color: var(--nt-text-0);
  font-family: var(--nt-font-sans);
  text-align: left;
  cursor: pointer;
  border: 0;
  border-radius: var(--nt-radius-l);
  background: radial-gradient(
    ellipse 78% 82% at 50% 48%,
    color-mix(in srgb, var(--nt-ink-inverse) 10%, transparent) 0%,
    color-mix(in srgb, var(--nt-ink-inverse) 5%, transparent) 48%,
    color-mix(in srgb, var(--nt-accent) 2%, transparent) 78%,
    transparent 100%
  );
  box-shadow:
    inset 0 1px 5px color-mix(in srgb, var(--nt-ink-inverse) 11%, transparent),
    inset 0 -1px 5px color-mix(in srgb, var(--nt-ink) 12%, transparent),
    0 6px 20px color-mix(in srgb, var(--nt-ink) 15%, transparent);
  backdrop-filter: blur(1.5px) brightness(1.06);
  -webkit-backdrop-filter: blur(1.5px) brightness(1.06);
  transition:
    background var(--nt-transition),
    box-shadow var(--nt-transition),
    backdrop-filter var(--nt-transition);
}

/* 柔弱光学折射边缘（极轻雾光包边，配合边缘全透明自然过渡） */
.tm-topo__card::before {
  position: absolute;
  inset: 0;
  padding: 1px;
  border-radius: inherit;
  background: linear-gradient(
    135deg,
    color-mix(in srgb, var(--nt-ink-inverse) 14%, transparent) 0%,
    color-mix(in srgb, var(--nt-ink-inverse) 4%, transparent) 38%,
    color-mix(in srgb, var(--nt-ink-inverse) 2%, transparent) 68%,
    color-mix(in srgb, var(--nt-accent) 10%, transparent) 100%
  );
  mask:
    linear-gradient(var(--nt-ink) 0 0) content-box,
    linear-gradient(var(--nt-ink) 0 0);
  mask-composite: exclude;
  pointer-events: none;
  content: '';
}

.tm-topo__card--anchor {
  flex-direction: column;
  justify-content: space-between;
  gap: var(--nt-space-2);
  height: 72px;
  padding: var(--nt-space-3) var(--nt-space-3);
}

.tm-topo__card--worker {
  align-items: center;
  gap: var(--nt-space-2);
  height: 44px;
  padding: 0 var(--nt-space-3);
  border-radius: var(--nt-radius-m);
}

.tm-topo__card:hover {
  background: radial-gradient(
    ellipse 80% 84% at 50% 48%,
    color-mix(in srgb, var(--nt-accent) 6%, color-mix(in srgb, var(--nt-ink-inverse) 11%, transparent)) 0%,
    color-mix(in srgb, var(--nt-accent) 4%, color-mix(in srgb, var(--nt-ink-inverse) 4%, transparent)) 50%,
    color-mix(in srgb, var(--nt-accent) 2%, transparent) 80%,
    transparent 100%
  );
  box-shadow:
    inset 0 1px 6px color-mix(in srgb, var(--nt-ink-inverse) 16%, transparent),
    inset 0 -1px 5px color-mix(in srgb, var(--nt-ink) 14%, transparent),
    0 8px 22px color-mix(in srgb, var(--nt-ink) 18%, transparent);
  backdrop-filter: blur(2px) brightness(1.1);
  -webkit-backdrop-filter: blur(2px) brightness(1.1);
}

.tm-topo__card:hover::before {
  background: linear-gradient(
    135deg,
    color-mix(in srgb, var(--nt-ink-inverse) 20%, transparent) 0%,
    color-mix(in srgb, var(--nt-accent) 8%, transparent) 40%,
    color-mix(in srgb, var(--nt-ink-inverse) 3%, transparent) 70%,
    color-mix(in srgb, var(--nt-accent) 16%, transparent) 100%
  );
}

.tm-topo__card:focus-visible {
  z-index: 4;
  outline: var(--focus-ring);
  outline-offset: 4px;
}

/* 告警卡片：极淡柔红边缘折光 */
.tm-topo__card--alert::before {
  background: linear-gradient(
    135deg,
    color-mix(in srgb, var(--nt-ink-inverse) 14%, transparent) 0%,
    color-mix(in srgb, var(--nt-ink-inverse) 4%, transparent) 40%,
    color-mix(in srgb, var(--nt-danger) 4%, transparent) 70%,
    color-mix(in srgb, var(--nt-danger) 14%, transparent) 100%
  );
}

/* 拍板汇总门（中心暖琥珀柔光、向外渐隐透明） */
.tm-topo__card--watch.tm-topo__card--gate {
  background: radial-gradient(
    ellipse 78% 82% at 50% 48%,
    color-mix(in srgb, var(--nt-warn) 9%, color-mix(in srgb, var(--nt-ink-inverse) 5%, transparent)) 0%,
    color-mix(in srgb, var(--nt-warn) 4%, transparent) 52%,
    color-mix(in srgb, var(--nt-warn) 1%, transparent) 80%,
    transparent 100%
  );
}

.tm-topo__card--watch.tm-topo__card--gate::before {
  background: linear-gradient(
    135deg,
    color-mix(in srgb, var(--nt-warn) 18%, transparent) 0%,
    color-mix(in srgb, var(--nt-warn) 6%, transparent) 40%,
    color-mix(in srgb, var(--nt-ink-inverse) 2%, transparent) 70%,
    color-mix(in srgb, var(--nt-warn) 15%, transparent) 100%
  );
}

/* ══ 深度美工 · 选中态（中心冰青晶核向边缘渐隐至全透明 · 柔光羽化边 · 零位移对齐） ══ */
.tm-topo__card.tm-topo__card--selected,
.tm-topo__card.tm-topo__card--selected:hover,
.tm-topo__card--watch.tm-topo__card--gate.tm-topo__card--selected,
.tm-topo__card--watch.tm-topo__card--gate.tm-topo__card--selected:hover {
  z-index: 3;
  border: 0;
  background: radial-gradient(
    ellipse 76% 80% at 50% 46%,
    color-mix(in srgb, var(--nt-accent) 16%, color-mix(in srgb, var(--nt-ink-inverse) 5%, transparent)) 0%,
    color-mix(in srgb, var(--nt-accent) 8%, transparent) 48%,
    color-mix(in srgb, var(--nt-accent-2) 4%, transparent) 76%,
    transparent 100%
  );
  box-shadow:
    inset 0 1px 6px color-mix(in srgb, var(--nt-accent) 24%, color-mix(in srgb, var(--nt-ink-inverse) 12%, transparent)),
    inset 0 -1px 5px color-mix(in srgb, var(--nt-ink) 14%, transparent),
    inset 0 0 12px color-mix(in srgb, var(--nt-accent) 7%, transparent),
    0 8px 24px color-mix(in srgb, var(--nt-ink) 18%, transparent),
    0 0 18px color-mix(in srgb, var(--nt-accent) 14%, transparent);
  backdrop-filter: blur(2px) brightness(1.1);
  -webkit-backdrop-filter: blur(2px) brightness(1.1);
}

/* 选中态柔和冰青折光边 */
.tm-topo__card.tm-topo__card--selected::before,
.tm-topo__card.tm-topo__card--selected:hover::before,
.tm-topo__card--watch.tm-topo__card--gate.tm-topo__card--selected::before,
.tm-topo__card--watch.tm-topo__card--gate.tm-topo__card--selected:hover::before {
  padding: 1px;
  background: linear-gradient(
    135deg,
    color-mix(in srgb, var(--nt-accent) 28%, color-mix(in srgb, var(--nt-ink-inverse) 12%, transparent)) 0%,
    color-mix(in srgb, var(--nt-accent) 14%, transparent) 36%,
    color-mix(in srgb, var(--nt-accent) 5%, transparent) 66%,
    color-mix(in srgb, var(--nt-accent) 20%, transparent) 100%
  );
}

/* 选中态极轻丝缎玻璃扫光 */
.tm-topo__card--selected::after {
  position: absolute;
  inset: 0;
  border-radius: inherit;
  background: linear-gradient(
    112deg,
    transparent 20%,
    color-mix(in srgb, var(--nt-ink-inverse) 6%, color-mix(in srgb, var(--nt-accent) 7%, transparent)) 50%,
    transparent 80%
  );
  background-size: 260% 100%;
  background-position: 150% 0;
  opacity: 80%;
  pointer-events: none;
  content: '';
  animation: tm-glass-sheen 5.2s cubic-bezier(0.4, 0, 0.2, 1) infinite;
}

.tm-topo--paused .tm-topo__card--selected::after {
  animation: none;
  background-position: 50% 0;
  opacity: 32%;
}

@keyframes tm-glass-sheen {
  0% {
    background-position: 150% 0;
  }

  56% {
    background-position: -50% 0;
  }

  100% {
    background-position: -50% 0;
  }
}

/* 选中态顶缘柔焦切面微光（带轻微模糊，不锋利） */
.tm-topo__prism {
  position: absolute;
  top: 0;
  left: 50%;
  width: 42%;
  height: 2px;
  transform: translateX(-50%);
  border-radius: var(--nt-radius-pill);
  background: linear-gradient(
    90deg,
    transparent 0%,
    color-mix(in srgb, var(--nt-accent) 44%, transparent) 28%,
    color-mix(in srgb, var(--nt-ink-inverse) 28%, var(--nt-accent)) 50%,
    color-mix(in srgb, var(--nt-accent) 44%, transparent) 72%,
    transparent 100%
  );
  filter: blur(0.8px);
  pointer-events: none;
}

/* ══ 卡片内部排版 ══ */
.tm-topo__card-top {
  position: relative;
  z-index: 1;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--nt-space-2);
  min-width: 0;
}

.tm-topo__card-foot {
  position: relative;
  z-index: 1;
  display: flex;
  align-items: center;
  min-width: 0;
}

/* ══ 澄澈发光圆点状态灯 ══ */
.tm-topo__dot {
  position: relative;
  z-index: 1;
  flex: none;
  width: 7px;
  height: 7px;
  color: var(--nt-text-3);
  border-radius: var(--nt-radius-pill);
  background: radial-gradient(
    circle at 35% 32%,
    color-mix(in srgb, var(--nt-ink-inverse) 32%, currentcolor) 0%,
    currentcolor 70%
  );
  box-shadow:
    0 0 0 3px color-mix(in srgb, currentcolor 15%, transparent),
    0 0 7px color-mix(in srgb, currentcolor 44%, transparent);
  transition:
    color var(--nt-transition),
    box-shadow var(--nt-transition),
    transform var(--nt-transition);
}

.tm-topo__card--running .tm-topo__dot {
  color: var(--nt-run);
  animation: tm-dot-breathe 1.8s ease-in-out infinite;
}

.tm-topo__card--watch .tm-topo__dot {
  color: var(--nt-warn);
}

.tm-topo__card--alert .tm-topo__dot {
  color: var(--nt-danger);
}

.tm-topo__card--ok .tm-topo__dot {
  color: var(--nt-success);
}

.tm-topo__card--selected .tm-topo__dot {
  box-shadow:
    0 0 0 3px color-mix(in srgb, currentcolor 20%, transparent),
    0 0 9px color-mix(in srgb, currentcolor 58%, transparent);
}

.tm-topo__card--selected.tm-topo__card--idle .tm-topo__dot {
  color: var(--nt-accent);
}

.tm-topo--paused .tm-topo__card--running .tm-topo__dot {
  animation: none;
}

@keyframes tm-dot-breathe {
  0%,
  100% {
    transform: scale(1);
    opacity: 100%;
  }

  50% {
    transform: scale(0.86);
    opacity: 52%;
  }
}

/* ══ 卡片标题与清透水滴状态胶囊 ══ */
.tm-topo__label {
  position: relative;
  z-index: 1;
  flex: 1;
  min-width: 0;
  overflow: hidden;
  color: var(--nt-text-0);
  font-size: var(--nt-fs-panel);
  font-weight: 600;
  line-height: 1.3;
  text-overflow: ellipsis;
  white-space: nowrap;
  transition: color var(--nt-transition);
}

.tm-topo__card--worker .tm-topo__label {
  font-size: var(--nt-fs-caption);
}

.tm-topo__meta {
  display: inline-flex;
  align-items: center;
  max-width: 100%;
  overflow: hidden;
  padding: 2px var(--nt-space-2);
  border: 0;
  border-radius: var(--nt-radius-pill);
  background: color-mix(in srgb, var(--nt-ink-inverse) 7%, transparent);
  color: var(--nt-text-1);
  font-family: var(--nt-font-mono);
  font-size: var(--nt-fs-micro);
  font-variant-numeric: tabular-nums;
  line-height: 1.35;
  text-overflow: ellipsis;
  white-space: nowrap;
  transition:
    background var(--nt-transition),
    color var(--nt-transition);
}

.tm-topo__card--ok .tm-topo__meta {
  background: color-mix(in srgb, var(--nt-success) 13%, transparent);
  color: color-mix(in srgb, var(--nt-success) 86%, var(--nt-text-0));
}

.tm-topo__card--watch .tm-topo__meta {
  background: color-mix(in srgb, var(--nt-warn) 13%, transparent);
  color: color-mix(in srgb, var(--nt-warn) 88%, var(--nt-text-0));
}

.tm-topo__card--alert .tm-topo__meta {
  background: color-mix(in srgb, var(--nt-danger) 14%, transparent);
  color: color-mix(in srgb, var(--nt-danger) 82%, var(--nt-text-0));
}

.tm-topo__card--running .tm-topo__meta {
  background: color-mix(in srgb, var(--nt-run) 14%, transparent);
  color: var(--nt-run);
}

.tm-topo__card--selected.tm-topo__card--idle .tm-topo__meta {
  background: color-mix(in srgb, var(--nt-accent) 14%, transparent);
  color: var(--nt-accent);
}

.tm-topo__badge {
  position: relative;
  z-index: 1;
  flex: none;
  padding: 2px var(--nt-space-2);
  border: 0;
  border-radius: var(--nt-radius-pill);
  background: color-mix(in srgb, var(--nt-ink-inverse) 7%, transparent);
  color: var(--nt-text-1);
  font-family: var(--nt-font-mono);
  font-size: var(--nt-fs-micro);
  font-variant-numeric: tabular-nums;
  line-height: 1.35;
  transition:
    background var(--nt-transition),
    color var(--nt-transition);
}

.tm-topo__card--selected .tm-topo__badge {
  background: color-mix(in srgb, var(--nt-accent) 14%, transparent);
  color: var(--nt-accent);
}

.tm-topo__card--running .tm-topo__badge {
  background: color-mix(in srgb, var(--nt-run) 14%, transparent);
  color: var(--nt-run);
}

.tm-topo__card--ok .tm-topo__badge {
  background: color-mix(in srgb, var(--nt-success) 13%, transparent);
  color: var(--nt-success);
}

.tm-topo__card--watch .tm-topo__badge {
  background: color-mix(in srgb, var(--nt-warn) 13%, transparent);
  color: var(--nt-warn);
}

.tm-topo__card--alert .tm-topo__badge {
  background: color-mix(in srgb, var(--nt-danger) 14%, transparent);
  color: color-mix(in srgb, var(--nt-danger) 82%, var(--nt-text-0));
}

/* ══ 轻盈光学对接珠点（连线端点严格居中） ══ */
.tm-topo__port {
  position: absolute;
  top: 50%;
  z-index: 2;
  width: 5px;
  height: 5px;
  transform: translateY(-50%);
  border: 0;
  border-radius: var(--nt-radius-pill);
  background: color-mix(in srgb, var(--nt-border-2) 64%, transparent);
  box-shadow: 0 0 0 1px color-mix(in srgb, var(--nt-bg-0) 40%, transparent);
  pointer-events: none;
  transition:
    background var(--nt-transition),
    box-shadow var(--nt-transition);
}

.tm-topo__port--left {
  left: -2.5px;
}

.tm-topo__port--right {
  right: -2.5px;
}

.tm-topo__port--active {
  background: color-mix(in srgb, var(--nt-ink-inverse) 22%, var(--nt-accent));
  box-shadow: 0 0 6px color-mix(in srgb, var(--nt-accent) 60%, transparent);
}

.tm-topo__port--warn {
  background: color-mix(in srgb, var(--nt-warn) 82%, transparent);
  box-shadow: 0 0 5px color-mix(in srgb, var(--nt-warn) 48%, transparent);
}

.tm-topo__port--alert {
  background: color-mix(in srgb, var(--nt-danger) 86%, transparent);
  box-shadow: 0 0 6px color-mix(in srgb, var(--nt-danger) 54%, transparent);
}

/* ══ 蓝图纸浅色主题适配（中心向外渐隐白玻璃） ══ */
:global(body:not(.body--dark)) .tm-topo__card {
  background: radial-gradient(
    ellipse 78% 82% at 50% 48%,
    color-mix(in srgb, var(--nt-ink-inverse) 54%, transparent) 0%,
    color-mix(in srgb, var(--nt-ink-inverse) 26%, transparent) 52%,
    color-mix(in srgb, var(--nt-ink-inverse) 6%, transparent) 82%,
    transparent 100%
  );
  box-shadow:
    inset 0 1px 4px color-mix(in srgb, var(--nt-ink-inverse) 82%, transparent),
    0 6px 18px color-mix(in srgb, var(--nt-ink) 6%, transparent);
}

:global(body:not(.body--dark)) .tm-topo__card.tm-topo__card--selected {
  background: radial-gradient(
    ellipse 76% 80% at 50% 46%,
    color-mix(in srgb, var(--nt-accent) 14%, color-mix(in srgb, var(--nt-ink-inverse) 56%, transparent)) 0%,
    color-mix(in srgb, var(--nt-accent) 6%, color-mix(in srgb, var(--nt-ink-inverse) 26%, transparent)) 52%,
    transparent 100%
  );
  box-shadow:
    inset 0 1px 6px color-mix(in srgb, var(--nt-ink-inverse) 88%, transparent),
    0 8px 20px color-mix(in srgb, var(--nt-accent) 12%, transparent);
}

/* ══ 节能档 / 减少动态无障碍降级（无模糊时补极细边界保证轮廓可读） ══ */
:global(html[data-visual-quality='eco']) .tm-topo__card {
  border: 1px solid var(--nt-border-1);
  backdrop-filter: none;
  -webkit-backdrop-filter: none;
  box-shadow: none;
}

:global(html[data-visual-quality='eco']) .tm-topo__card.tm-topo__card--selected {
  border: 1px solid var(--nt-accent-border);
  backdrop-filter: none;
  -webkit-backdrop-filter: none;
  box-shadow: none;
}

:global(html[data-visual-quality='eco']) .tm-topo__card::before,
:global(html[data-visual-quality='eco']) .tm-topo__card--selected::after,
:global(html[data-visual-quality='eco']) .tm-topo__wire-glow,
:global(html[data-visual-quality='eco']) .tm-topo__wire-pulse {
  display: none;
}

@media (prefers-reduced-motion: reduce) {
  .tm-topo__wire-pulse,
  .tm-topo__card--selected::after,
  .tm-topo__card--running .tm-topo__dot {
    animation: none;
  }
}

:global(html[data-motion='reduced']) .tm-topo__wire-pulse,
:global(html[data-motion='reduced']) .tm-topo__card--selected::after,
:global(html[data-motion='reduced']) .tm-topo__card--running .tm-topo__dot {
  animation: none;
}
</style>
