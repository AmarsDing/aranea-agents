<template>
  <div class="graph-time-travel-panel q-mt-md">
    <div class="graph-time-travel-panel__title q-mb-sm">{{ t('graphs.timeTravelTitle') }}</div>

    <div class="row q-col-gutter-sm items-end q-mb-md">
      <q-input
        :model-value="stepIndex"
        class="col"
        dense
        outlined
        type="number"
        :label="t('graphs.timeTravelStepIndex')"
        @update:model-value="$emit('update:stepIndex', Number($event))"
      />
      <q-btn
        color="primary"
        outline
        dense
        :label="t('graphs.timeTravelButton')"
        :loading="timeTravelLoading"
        @click="$emit('timeTravel')"
      />
    </div>

    <q-slider
      :model-value="stepIndex"
      :min="0"
      :max="maxStep"
      :step="1"
      label
      label-always
      color="primary"
      class="q-mb-md"
      @update:model-value="$emit('update:stepIndex', Number($event))"
    />

    <template v-if="selectedCheckpoint">
      <div class="graph-time-travel-panel__meta q-mb-sm">
        <div class="text-caption app-text-secondary">{{ t('graphs.timeTravelSelectedCheckpoint') }}</div>
        <div class="graph-time-travel-panel__badges">
          <span class="graph-time-travel-panel__badge">
            {{
              checkpointNodeLabel
                ? t('domains.graphEditor.checkpointStepNode', {
                    step: selectedCheckpoint.step,
                    node: checkpointNodeLabel,
                  })
                : t('domains.graphEditor.checkpointStepOnly', { step: selectedCheckpoint.step })
            }}
          </span>
        </div>
        <div class="graph-time-travel-panel__mono">{{ selectedCheckpoint.checkpointId }}</div>
      </div>
    </template>

    <q-spinner v-if="snapshotLoading" color="primary" size="28px" />
    <template v-else-if="statePatchJson">
      <div v-if="currentSnapshotObj" class="graph-diff-box q-mb-md" data-test="graph-time-travel-diff">
        <div class="graph-diff-box__head">
          <span class="graph-diff-box__title">{{ t('domains.graphEditor.diffTitle') }}</span>
          <span class="graph-diff-box__sub">
            {{
              effectivePrevSnapshot != null
                ? t('domains.graphEditor.diffAgainstPrev')
                : t('domains.graphEditor.diffInitialStep')
            }}
          </span>
        </div>
        <div v-if="!diffEntries.length" class="graph-diff-box__empty">
          {{ t('domains.graphEditor.diffNoChanges') }}
        </div>
        <ul v-else class="graph-diff-box__list" role="list">
          <li
            v-for="entry in diffEntries"
            :key="entry.key"
            class="graph-diff-row"
            :class="`graph-diff-row--${entry.kind}`"
          >
            <span class="graph-diff-row__sign" :aria-label="t(`domains.graphEditor.diff${capitalize(entry.kind)}`)">
              {{ entry.kind === 'added' ? '+' : entry.kind === 'removed' ? '-' : '~' }}
            </span>
            <span class="graph-diff-row__key">{{ entry.key }}</span>
            <span v-if="entry.kind === 'added'" class="graph-diff-row__val graph-diff-row__val--new">
              {{ entry.newValue }}
            </span>
            <span v-else-if="entry.kind === 'removed'" class="graph-diff-row__val graph-diff-row__val--old">
              {{ entry.oldValue }}
            </span>
            <span v-else class="graph-diff-row__val">
              <span class="graph-diff-row__val--old">{{ entry.oldValue }}</span>
              <span class="graph-diff-row__arrow">→</span>
              <span class="graph-diff-row__val--new">{{ entry.newValue }}</span>
            </span>
          </li>
        </ul>
      </div>

      <q-input
        :model-value="statePatchJson"
        dense
        outlined
        autogrow
        type="textarea"
        class="app-field-long"
        :label="t('graphs.timeTravelSnapshotLabel')"
        @update:model-value="$emit('update:statePatchJson', String($event ?? ''))"
      />
      <div class="row q-gutter-sm q-mt-sm">
        <q-btn
          color="primary"
          flat
          dense
          :label="t('graphs.timeTravelApplyEdit')"
          :loading="editLoading"
          @click="$emit('applyEdit')"
        />
      </div>
    </template>
    <div v-else class="text-caption app-text-secondary">{{ t('graphs.timeTravelEmptyHint') }}</div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import type { CheckpointInfo } from '../../features/graph/types';
import {
  computeStateDiff,
  getCachedPrevStateSnapshot,
  type StateDiffKind,
} from '../../features/graph/runtime/useGraphTimeTravel';

const props = defineProps<{
  selectedCheckpoint: CheckpointInfo | null;
  statePatchJson: string;
  snapshotLoading: boolean;
  editLoading: boolean;
  timeTravelLoading: boolean;
  stepIndex: number;
  maxStep?: number;
  prevStateSnapshot?: Record<string, unknown> | null;
  associatedNodeId?: string;
}>();

defineEmits<{
  'update:statePatchJson': [value: string];
  'update:stepIndex': [value: number];
  timeTravel: [];
  applyEdit: [];
}>();

const { t } = useI18n();

const checkpointNodeLabel = computed(() => {
  if (props.associatedNodeId?.trim()) return props.associatedNodeId.trim();
  const src = props.selectedCheckpoint?.source?.trim() ?? '';
  return src && src !== 'loop' && src !== 'input' ? src : src;
});

const currentSnapshotObj = computed<Record<string, unknown> | null>(() => {
  const raw = props.statePatchJson?.trim();
  if (!raw) return null;
  try {
    const parsed: unknown = JSON.parse(raw);
    return parsed && typeof parsed === 'object' && !Array.isArray(parsed) ? (parsed as Record<string, unknown>) : null;
  } catch {
    return null;
  }
});

const effectivePrevSnapshot = computed<Record<string, unknown> | null | undefined>(() => {
  if (props.prevStateSnapshot !== undefined) return props.prevStateSnapshot;
  if (!props.selectedCheckpoint) return undefined;
  return getCachedPrevStateSnapshot(props.selectedCheckpoint.checkpointId);
});

const diffEntries = computed(() => computeStateDiff(effectivePrevSnapshot.value ?? null, currentSnapshotObj.value));

function capitalize(kind: StateDiffKind): 'Added' | 'Removed' | 'Changed' {
  if (kind === 'added') return 'Added';
  if (kind === 'removed') return 'Removed';
  return 'Changed';
}
</script>

<style scoped lang="sass">
.graph-time-travel-panel__meta
  display: grid
  gap: var(--nt-space-1)

.graph-time-travel-panel__badges
  display: flex
  flex-wrap: wrap
  gap: var(--nt-space-1)

.graph-time-travel-panel__badge
  display: inline-flex
  align-items: center
  padding: 2px var(--nt-space-2)
  border-radius: var(--nt-radius-pill)
  border: 1px solid var(--nt-accent-border)
  background: var(--nt-bg-2)
  color: var(--nt-accent)
  font-size: var(--nt-fs-micro)
  font-family: var(--nt-font-mono, monospace)

.graph-diff-box
  display: grid
  gap: var(--nt-space-2)
  padding: var(--nt-space-3)
  border-radius: var(--nt-radius-m)
  border: 1px solid var(--nt-border-1)
  background: var(--nt-data-bg)

.graph-diff-box__head
  display: flex
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-2)

.graph-diff-box__title
  font-size: var(--nt-fs-caption)
  font-weight: 600
  color: var(--nt-text-0)

.graph-diff-box__sub
  font-size: var(--nt-fs-micro)
  color: var(--nt-text-2)

.graph-diff-box__empty
  font-size: var(--nt-fs-caption)
  color: var(--nt-text-2)

.graph-diff-box__list
  display: grid
  gap: var(--nt-space-1)
  margin: 0
  padding: 0
  list-style: none
  max-height: 220px
  overflow-y: auto

.graph-diff-row
  display: grid
  grid-template-columns: 16px auto minmax(0, 1fr)
  align-items: baseline
  gap: var(--nt-space-2)
  padding: var(--nt-space-1) var(--nt-space-2)
  border-radius: var(--nt-radius-s)
  background: var(--nt-bg-2)
  font-family: var(--nt-font-mono, monospace)
  font-size: var(--nt-fs-micro)
  &--added .graph-diff-row__sign
    color: var(--nt-success, var(--nt-up))
  &--removed .graph-diff-row__sign
    color: var(--nt-danger)
  &--changed .graph-diff-row__sign
    color: var(--nt-warn)

.graph-diff-row__sign
  font-weight: 700
  text-align: center

.graph-diff-row__key
  color: var(--nt-text-0)
  font-weight: 600

.graph-diff-row__val
  min-width: 0
  overflow-wrap: anywhere
  color: var(--nt-text-1)
  &--old
    color: var(--nt-danger)
    text-decoration: line-through
  &--new
    color: var(--nt-success, var(--nt-up))

.graph-diff-row__arrow
  margin-inline: var(--nt-space-1)
  color: var(--nt-text-3)
</style>
