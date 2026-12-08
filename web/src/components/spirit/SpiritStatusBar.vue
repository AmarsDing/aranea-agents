<template>
  <!-- 仅在存在团队编排状态芯片时展示，避免在常规对话与观测视图中占据底部空间 -->
  <div v-if="visible" class="spirit-status-bar">
    <div class="spirit-status-bar__inner">
      <div class="spirit-status-bar__left">
        <div v-if="complexityLevel" class="spirit-status-bar__item">
          <q-icon :name="complexityIcon" size="13px" :class="`spirit-status-bar__tone--${complexityTone}`" />
          <span>{{ complexityLabel }}</span>
          <q-tooltip v-if="complexityReason" :delay="300">{{ complexityReason }}</q-tooltip>
        </div>
        <button
          v-if="runningTeamCount > 0"
          type="button"
          class="spirit-status-bar__item spirit-status-bar__item--clickable"
          @click="emit('click-running')"
        >
          <q-icon name="bolt" size="13px" class="spirit-status-bar__tone--accent" />
          <span>{{ t('spirit.runningCount', { count: runningTeamCount }) }}</span>
        </button>
        <button
          v-if="interruptedTeamCount > 0"
          type="button"
          class="spirit-status-bar__item spirit-status-bar__item--clickable"
          @click="emit('click-interrupted')"
        >
          <q-icon name="pause_circle" size="13px" class="spirit-status-bar__tone--warning" />
          <span>{{ t('spirit.interruptedCount', { count: interruptedTeamCount }) }}</span>
        </button>
        <div v-if="checkpointStep" class="spirit-status-bar__item spirit-status-bar__item--hide-sm">
          <q-icon name="flag" size="13px" class="spirit-status-bar__tone--muted" />
          <span class="ellipsis">{{ checkpointStep }}</span>
        </div>
        <div v-if="totalTeamCount > 0" class="spirit-status-bar__item spirit-status-bar__item--hide-sm">
          <q-icon
            :name="allCompleted ? 'task_alt' : 'bar_chart'"
            size="13px"
            :class="allCompleted ? 'spirit-status-bar__tone--success' : 'spirit-status-bar__tone--muted'"
          />
          <span>{{ t('spirit.teamProgressLabel', { done: completedTeamCount, total: totalTeamCount }) }}</span>
          <q-linear-progress
            :value="totalTeamCount > 0 ? completedTeamCount / totalTeamCount : 0"
            size="3px"
            rounded
            :color="progressColor"
            class="spirit-status-bar__quota-bar"
          />
        </div>
        <div v-if="dqScore != null" class="spirit-status-bar__item spirit-status-bar__item--hide-sm">
          <q-icon name="verified" size="13px" :class="`spirit-status-bar__tone--${dqTone}`" />
          <span class="text-mono" :class="`spirit-status-bar__tone--${dqTone}`">DQ {{ dqScore.toFixed(2) }}</span>
          <q-tooltip :delay="300">{{ t('spirit.dqScoreTooltip') }}</q-tooltip>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import { COMPLEXITY_CONFIG } from '../../features/spirit/spiritUi';

const { t } = useI18n();

const props = defineProps<{
  runningTeamCount: number;
  interruptedTeamCount: number;
  completedTeamCount: number;
  totalTeamCount: number;
  complexityLevel?: string | null;
  complexityReason?: string | null;
  checkpointStep?: string | null;
  dqScore?: number | null;
  viewMode?: 'chat' | 'observe';
  composerVisible?: boolean;
}>();

const emit = defineEmits<{
  'click-running': [];
  'click-interrupted': [];
  'toggle-view': [];
  'toggle-composer': [];
}>();

const visible = computed(
  () =>
    Boolean(props.complexityLevel) ||
    props.runningTeamCount > 0 ||
    props.interruptedTeamCount > 0 ||
    props.totalTeamCount > 0 ||
    Boolean(props.checkpointStep) ||
    props.dqScore != null,
);

const complexityLabel = computed(() => {
  if (!props.complexityLevel) return '';
  return COMPLEXITY_CONFIG[props.complexityLevel]?.label ?? props.complexityLevel;
});
const complexityIcon = computed(() => {
  if (!props.complexityLevel) return 'tune';
  return COMPLEXITY_CONFIG[props.complexityLevel]?.icon ?? 'tune';
});
const complexityTone = computed(() => {
  switch (props.complexityLevel) {
    case 'simple':
      return 'success';
    case 'moderate':
      return 'warning';
    case 'complex':
      return 'accent';
    default:
      return 'muted';
  }
});
const dqTone = computed(() => {
  const score = props.dqScore;
  if (score == null) return 'muted';
  if (score > 0.7) return 'success';
  if (score >= 0.5) return 'warning';
  return 'danger';
});
const allCompleted = computed(() => props.totalTeamCount > 0 && props.completedTeamCount >= props.totalTeamCount);
const progressColor = computed(() => (allCompleted.value ? 'positive' : 'accent'));
</script>

<style scoped lang="sass">
.spirit-status-bar
  flex-shrink: 0
  padding: 0 var(--nt-space-4) var(--nt-space-2)

.spirit-status-bar__inner
  display: flex
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-2)
  min-height: 26px
  padding: 2px var(--nt-space-1)
  border-top: 1px solid var(--nt-border-0)
  font-size: var(--nt-fs-micro)
  color: var(--nt-text-2)

.spirit-status-bar__left
  display: flex
  align-items: center
  gap: 6px
  min-width: 0
  flex: 1
  overflow-x: auto
  scrollbar-width: none

  &::-webkit-scrollbar
    display: none

.spirit-status-bar__item
  display: inline-flex
  align-items: center
  gap: 4px
  height: 24px
  padding: 0 6px
  border: 1px solid transparent
  border-radius: var(--nt-radius-s)
  background: transparent
  color: var(--nt-text-2)
  font-size: var(--nt-fs-micro)
  line-height: 1
  white-space: nowrap
  flex-shrink: 0

.spirit-status-bar__item--clickable
  cursor: pointer
  transition: background-color var(--nt-transition), border-color var(--nt-transition), color var(--nt-transition)

  &:hover
    background: var(--nt-tile-hover)
    border-color: var(--nt-border-1)
    color: var(--nt-text-0)

.spirit-status-bar__tone--accent
  color: var(--nt-accent)

.spirit-status-bar__tone--success
  color: var(--nt-success)

.spirit-status-bar__tone--warning
  color: var(--nt-warn)

.spirit-status-bar__tone--danger
  color: var(--nt-danger)

.spirit-status-bar__tone--muted
  color: var(--nt-text-3)

.spirit-status-bar__item--hide-sm
  @media (max-width: 720px)
    display: none

.spirit-status-bar__quota-bar
  width: 32px
  flex-shrink: 0

.text-mono
  font-family: var(--nt-font-mono)
  font-variant-numeric: tabular-nums
</style>
