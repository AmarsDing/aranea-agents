<template>
  <section
    class="tm-group"
    :class="[
      `tm-group--st-${mission.status}`,
      {
        'tm-group--selected': isSelectedTask,
        'tm-group--active-parent': isActiveParent,
      },
    ]"
    @click="onCardClick"
  >
    <!-- Card 左侧 3px 色条直接表示任务状态；任务下只摆 Agent 头像，悬停看名称、点击看该 Agent 执行内容 -->
    <button
      type="button"
      class="tm-task-btn"
      :data-mission-node="`task:${mission.id}`"
      @click="emit('pickTask', mission)"
    >
      <span class="tm-task-btn__top">
        <span class="tm-task-btn__title" :title="mission.title">{{ mission.title }}</span>
        <span class="tm-task-btn__clock today-mono">{{ elapsedText }}</span>
      </span>
    </button>

    <!-- 第 2 层：任务下属 Agent 头像 + 实时遥测（Tokens · 花费 · 实时状态），具体执行步骤收敛在右侧聊天框 -->
    <div v-if="mission.agents.length > 0" class="tm-avatar-bar" role="group">
      <button
        v-for="ag in mission.agents"
        :key="ag.id"
        type="button"
        class="tm-avatar-chip"
        :class="[
          `tm-avatar-chip--${ag.status}`,
          {
            'tm-avatar-chip--selected': isActiveParent && selectedAgentId === ag.id,
          },
        ]"
        :aria-label="ag.displayName"
        :data-tm-tip="agentTipText(ag)"
        :data-mission-node="`agent:${mission.id}:${ag.id}`"
        @click="emit('pickAgent', mission, ag)"
      >
        <img v-if="ag.toolLogoSrc" :src="ag.toolLogoSrc" :alt="ag.displayName" class="tm-agent-logo" />
        <AgentAvatarQ v-else :icon="ag.avatarIcon" :alt="ag.displayName" size="24px" avatar-class="tm-agent-avatar" />
      </button>

      <span class="tm-card-metrics today-mono" translate="no">
        <span v-if="tokenLabel" class="tm-card-metric">{{ tokenLabel }}</span>
        <span v-if="costLabel" class="tm-card-metric">{{ costLabel }}</span>
        <span v-if="statusMetaLabel" class="tm-card-state" :class="`tm-text--${mission.status}`">
          {{ statusMetaLabel }}
        </span>
      </span>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import AgentAvatarQ from '../avatar/AgentAvatarQ.vue';
import { clock } from '../../features/today/logic';
import type { MissionAgentNode, MissionItem, MissionToolSpan } from '../../features/today/liveMission';
import { formatUsdCompact } from '../../features/usage/moneyFormat';

const props = defineProps<{
  mission: MissionItem;
  isSelectedTask: boolean;
  isActiveParent: boolean;
  /** 仅当前卡片被选中时传入有效 agentId，未选中卡片恒定为空串，避免切换时全表重渲染 */
  selectedAgentId: string;
  /** 仅当前卡片处于 tool 选中态时传入有效 toolId，其余恒定为空串 */
  selectedToolId: string;
  /** 仅运行中/演练任务接收真实秒级时钟，静态历史任务恒定传 0 */
  elapsedTick: number;
}>();

const emit = defineEmits<{
  pickTask: [mission: MissionItem];
  pickAgent: [mission: MissionItem, agent: MissionAgentNode];
  pickTool: [mission: MissionItem, agent: MissionAgentNode, tool: MissionToolSpan];
}>();

const { t } = useI18n();

const tokenLabel = computed(() => {
  let sum = 0;
  for (const ag of props.mission.agents) {
    const tok = ag.totalTokens || ag.contextUsedTokens || 0;
    if (tok > 0) sum += tok;
  }
  if (sum <= 0) return '';
  if (sum >= 1_000_000) return `${(sum / 1_000_000).toFixed(1)}M tok`;
  if (sum >= 1_000) return `${(sum / 1_000).toFixed(1)}k tok`;
  return `${sum} tok`;
});

const costLabel = computed(() => {
  let sum = 0;
  for (const ag of props.mission.agents) {
    if (ag.costMicroUsd && ag.costMicroUsd > 0) sum += ag.costMicroUsd;
  }
  return sum > 0 ? formatUsdCompact(sum) : '';
});

const statusMetaLabel = computed(() => {
  const m = props.mission;
  const runner = m.agents.find((a) => a.status === 'running' && a.tokensPerSec !== null);
  if (runner) return `${t('today.mission.status.running')} · ${runner.tokensPerSec} tok/s`;
  return t(`today.mission.status.${m.status}`);
});

const staticClockText = computed(() => (props.mission.createdAt ? clock(props.mission.createdAt) : ''));

const activeStartMs = computed(() => {
  const m = props.mission;
  if (m.status !== 'running' && m.origin !== 'sim') return NaN;
  return new Date(m.activeSince || m.createdAt).getTime();
});

const elapsedText = computed(() => {
  const startMs = activeStartMs.value;
  if (Number.isFinite(startMs)) {
    void props.elapsedTick;
    const sec = Math.max(1, Math.floor((Date.now() - startMs) / 1000));
    if (sec < 3600) {
      const mm = String(Math.floor(sec / 60)).padStart(2, '0');
      const ss = String(sec % 60).padStart(2, '0');
      return `${mm}:${ss}`;
    }
  }
  return staticClockText.value;
});

function onCardClick(event: MouseEvent) {
  const target = event.target as HTMLElement | null;
  // 卡片内部的子按钮（标题按钮 / Agent 头像 / 工具行）各自已有独立 click，其余整卡空白与元信息区统一触发切换任务
  if (target?.closest('button')) return;
  emit('pickTask', missionForEmit.value);
}

const missionForEmit = computed(() => props.mission);

function agentTipText(ag: MissionAgentNode): string {
  const tag =
    ag.status === 'running' && ag.tokensPerSec !== null
      ? `${ag.tokensPerSec} tok/s`
      : t(`today.mission.status.${ag.status}`);
  return `${ag.displayName} · ${tag}`;
}
</script>

<style scoped>
/* ══ 任务卡片：左侧 3px 色条直接表达状态（运行中/待拍板/异常/完成），开启布局/绘制隔离与按需渲染 ══ */
.tm-group {
  flex: none;
  border: 1px solid var(--nt-border-0);
  border-left: 3px solid var(--nt-border-2);
  border-radius: var(--nt-radius-m);
  background: var(--nt-tile-bg);
  cursor: pointer;
  contain: layout style paint;
  content-visibility: auto;
  contain-intrinsic-size: auto 74px;
  transition:
    border-color var(--nt-transition),
    background var(--nt-transition);
}

.tm-group--st-running {
  border-left-color: var(--nt-run);
}

.tm-group--st-watch {
  border-left-color: var(--nt-warn);
}

.tm-group--st-alert {
  border-left-color: var(--nt-danger);
}

.tm-group--st-ok {
  border-left-color: var(--nt-success);
}

.tm-group:hover {
  border-color: var(--nt-accent-border);
  border-left-width: 3px;
}

.tm-group:not(.tm-group--selected):hover {
  background: var(--nt-tile-hover);
}

.tm-group--selected {
  border-color: var(--nt-accent-border);
  border-left-width: 3px;
  background: var(--nt-accent-soft);
}

.tm-group--active-parent {
  border-color: var(--nt-border-2);
  border-left-width: 3px;
}

.tm-task-btn {
  display: flex;
  flex-direction: column;
  width: 100%;
  min-width: 0;
  padding: var(--nt-space-2) var(--nt-space-3) var(--nt-space-1);
  border: 0;
  background: transparent;
  text-align: left;
  cursor: pointer;
}

.tm-task-btn__top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--nt-space-2);
  width: 100%;
}

.tm-task-btn__title {
  overflow: hidden;
  color: var(--nt-text-0);
  font-size: var(--nt-fs-panel);
  font-weight: 600;
  line-height: 1.4;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.tm-task-btn__clock {
  flex: none;
  color: var(--nt-text-3);
  font-size: var(--nt-fs-micro);
}

/* 第 2 层：任务下的 Agent 头像栏（仅头像，无文字堆叠、无圆点） */
.tm-avatar-bar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--nt-space-1);
  padding: 0 var(--nt-space-3) var(--nt-space-2);
}

.tm-avatar-chip {
  display: inline-grid;
  place-items: center;
  width: 28px;
  height: 28px;
  padding: 0;
  border: 1px solid transparent;
  border-radius: var(--nt-radius-pill);
  background: transparent;
  cursor: pointer;
  transition:
    transform var(--nt-transition),
    border-color var(--nt-transition),
    box-shadow var(--nt-transition);
}

.tm-avatar-chip--running {
  border-color: var(--nt-run);
}

.tm-avatar-chip--alert {
  border-color: color-mix(in srgb, var(--nt-danger) 65%, transparent);
}

.tm-avatar-chip--selected {
  border-color: var(--nt-accent);
  box-shadow: 0 0 0 2px var(--nt-accent-soft);
}

.tm-avatar-chip:hover {
  transform: translateY(-1px);
  border-color: var(--nt-accent-border);
}

.tm-agent-avatar {
  flex: none;
}

.tm-agent-logo {
  flex: none;
  width: 24px;
  height: 24px;
  border-radius: var(--nt-radius-pill);
  object-fit: cover;
}

.tm-card-metrics {
  display: inline-flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: flex-end;
  gap: 6px;
  margin-left: auto;
  font-size: var(--nt-fs-micro);
}

.tm-card-metric {
  padding: 0 5px;
  border: 1px solid var(--nt-border-0);
  border-radius: var(--nt-radius-s);
  background: var(--nt-data-inset);
  color: var(--nt-text-2);
  line-height: 1.5;
}

.tm-card-state {
  font-weight: 600;
}

.tm-text--running {
  color: var(--nt-run);
}

.tm-text--watch {
  color: var(--nt-warn);
}

.tm-text--alert {
  color: var(--nt-danger);
}

.tm-text--ok {
  color: var(--nt-success);
}

.tm-text--idle {
  color: var(--nt-text-3);
}
</style>
