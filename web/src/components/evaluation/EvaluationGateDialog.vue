<template>
  <AppDialog
    :model-value="open"
    :title="t('evaluationPage.gateTitle')"
    icon="gavel"
    size="md"
    persistent
    :loading="saving"
    @update:model-value="$emit('update:open', $event)"
  >
    <template #header-actions>
      <button type="button" class="app-hint-btn" :aria-label="t('evaluationPage.gateTitle')">
        <q-icon name="error_outline" size="16px" aria-hidden="true" />
        <q-tooltip anchor="bottom middle" self="top middle" :offset="[0, 8]" max-width="360px">
          {{ t('evaluationPage.gateHint') }}
        </q-tooltip>
      </button>
    </template>

    <q-inner-loading :showing="loading" />

    <div class="eval-gate-form">
      <q-toggle
        :model-value="enabled"
        :label="t('evaluationPage.gateEnabled')"
        @update:model-value="$emit('update:enabled', Boolean($event))"
      />

      <div class="op-form-grid-2">
        <div class="op-form-field">
          <span class="op-form-field__label">Agent</span>
          <q-select
            :model-value="agentId"
            dense
            outlined
            emit-value
            map-options
            :options="agentOptions"
            aria-label="Agent"
            @update:model-value="$emit('update:agentId', String($event ?? ''))"
          />
        </div>
        <div class="op-form-field">
          <span class="op-form-field__label">{{ t('evaluationPage.gateDataset') }}</span>
          <q-select
            :model-value="datasetId"
            dense
            outlined
            emit-value
            map-options
            :options="datasetOptions"
            :disable="!enabled"
            :aria-label="t('evaluationPage.gateDataset')"
            @update:model-value="$emit('update:datasetId', String($event ?? ''))"
          />
        </div>
      </div>

      <div class="op-form-grid-2">
        <div class="op-form-field">
          <span class="op-form-field__label">{{ t('evaluationPage.gateMetric') }}</span>
          <q-select
            :model-value="metric"
            dense
            outlined
            emit-value
            map-options
            :options="metricOptions"
            :disable="!enabled"
            :aria-label="t('evaluationPage.gateMetric')"
            @update:model-value="$emit('update:metric', String($event ?? ''))"
          />
        </div>
        <div class="op-form-field">
          <span class="op-form-field__label">
            {{ t('evaluationPage.gateMode') }}
            <button type="button" class="app-hint-btn" :aria-label="t('evaluationPage.gateMode')">
              <q-icon name="error_outline" size="16px" aria-hidden="true" />
              <q-tooltip anchor="bottom middle" self="top middle" :offset="[0, 8]" max-width="320px">
                {{ t('evaluationPage.gateModeHint') }}
              </q-tooltip>
            </button>
          </span>
          <q-select
            :model-value="mode"
            dense
            outlined
            emit-value
            map-options
            :options="modeOptions"
            :disable="!enabled"
            :aria-label="t('evaluationPage.gateMode')"
            @update:model-value="$emit('update:mode', String($event ?? 'advisory'))"
          />
        </div>
      </div>

      <div class="op-form-grid-2">
        <div class="op-form-field">
          <span class="op-form-field__label">
            {{ t('evaluationPage.gateMinScore') }}
            <button type="button" class="app-hint-btn" :aria-label="t('evaluationPage.gateMinScore')">
              <q-icon name="error_outline" size="16px" aria-hidden="true" />
              <q-tooltip anchor="bottom middle" self="top middle" :offset="[0, 8]" max-width="320px">
                {{ t('evaluationPage.gateMinScoreHint') }}
              </q-tooltip>
            </button>
          </span>
          <q-input
            :model-value="minScore"
            dense
            outlined
            type="number"
            min="0"
            max="1"
            step="0.05"
            :disable="!enabled"
            :aria-label="t('evaluationPage.gateMinScore')"
            @update:model-value="$emit('update:minScore', clampUnit($event))"
          />
        </div>
        <div class="op-form-field">
          <span class="op-form-field__label">
            {{ t('evaluationPage.gateMaxDrop') }}
            <button type="button" class="app-hint-btn" :aria-label="t('evaluationPage.gateMaxDrop')">
              <q-icon name="error_outline" size="16px" aria-hidden="true" />
              <q-tooltip anchor="bottom middle" self="top middle" :offset="[0, 8]" max-width="320px">
                {{ t('evaluationPage.gateMaxDropHint') }}
              </q-tooltip>
            </button>
          </span>
          <q-input
            :model-value="maxDrop"
            dense
            outlined
            type="number"
            min="0"
            max="1"
            step="0.05"
            :disable="!enabled"
            :aria-label="t('evaluationPage.gateMaxDrop')"
            @update:model-value="$emit('update:maxDrop', clampUnit($event))"
          />
        </div>
      </div>
    </div>

    <template #actions>
      <q-btn flat no-caps :label="t('common.cancel')" @click="$emit('update:open', false)" />
      <q-btn color="primary" unelevated no-caps :label="t('common.save')" :loading="saving" @click="$emit('submit')" />
    </template>
  </AppDialog>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import AppDialog from '../../components/common/AppDialog.vue';

defineProps<{
  open: boolean;
  enabled: boolean;
  agentId: string;
  datasetId: string;
  metric: string;
  minScore: number;
  maxDrop: number;
  mode: string;
  loading: boolean;
  saving: boolean;
  agentOptions: { label: string; value: string }[];
  datasetOptions: { label: string; value: string }[];
}>();

defineEmits<{
  'update:open': [value: boolean];
  'update:enabled': [value: boolean];
  'update:agentId': [value: string];
  'update:datasetId': [value: string];
  'update:metric': [value: string];
  'update:minScore': [value: number];
  'update:maxDrop': [value: number];
  'update:mode': [value: string];
  submit: [];
}>();

const { t } = useI18n();

function clampUnit(v: string | number | null): number {
  const n = Number(v);
  if (Number.isNaN(n)) return 0;
  return Math.min(1, Math.max(0, n));
}

const modeOptions = computed(() => [
  { label: t('evaluationPage.gateModeAdvisory'), value: 'advisory' },
  { label: t('evaluationPage.gateModeBlocking'), value: 'blocking' },
]);

const metricOptions = computed(() => [
  { label: 'exact_match', value: 'exact_match' },
  { label: 'contains_match', value: 'contains_match' },
  { label: 'llm_as_judge', value: 'llm_as_judge' },
  { label: 'tool_call_accuracy', value: 'tool_call_accuracy' },
  { label: t('evaluationPage.gateMetricRedteam'), value: 'redteam_attack_success_rate' },
]);
</script>

<style scoped lang="sass">
.eval-gate-form
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)
  width: 100%
</style>
