<template>
  <AppDialog
    :model-value="open"
    :title="t('ops.evaluation.run')"
    size="md"
    persistent
    :loading="loading"
    @update:model-value="$emit('update:open', $event)"
  >
    <div class="eval-run-form">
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
          <span class="op-form-field__label">
            {{ t('evaluationPage.runNumRunsLabel') }}
            <button type="button" class="app-hint-btn" :aria-label="t('evaluationPage.runNumRunsLabel')">
              <q-icon name="error_outline" size="16px" aria-hidden="true" />
              <q-tooltip anchor="bottom middle" self="top middle" :offset="[0, 8]" max-width="320px">
                {{ t('evaluationPage.runNumRunsHint') }}
              </q-tooltip>
            </button>
          </span>
          <q-input
            :model-value="numRuns"
            dense
            outlined
            type="number"
            min="1"
            max="20"
            :aria-label="t('evaluationPage.runNumRunsLabel')"
            @update:model-value="$emit('update:numRuns', Math.min(Math.max(Number($event) || 1, 1), 20))"
          />
        </div>
      </div>

      <div class="op-form-field">
        <span class="op-form-field__label">{{ t('evaluationPage.runMetricsLabel') }}</span>
        <div class="eval-run-form__chips">
          <button
            v-for="m in KNOWN_METRICS"
            :key="m"
            type="button"
            class="eval-metric-chip op-num"
            :class="{ 'eval-metric-chip--active': selectedMetricSet.has(m) }"
            :aria-pressed="selectedMetricSet.has(m)"
            @click="toggleMetric(m)"
          >
            {{ m }}
          </button>
        </div>
        <q-input
          :model-value="metrics"
          dense
          outlined
          input-class="op-num"
          placeholder="exact_match,contains_match,llm_as_judge"
          :aria-label="t('evaluationPage.runMetricsLabel')"
          @update:model-value="$emit('update:metrics', String($event ?? ''))"
        />
      </div>

      <div class="op-form-grid-2">
        <div class="op-form-field">
          <span class="op-form-field__label">
            {{ t('evaluationPage.experimentModel') }}
            <button type="button" class="app-hint-btn" :aria-label="t('evaluationPage.experimentModel')">
              <q-icon name="error_outline" size="16px" aria-hidden="true" />
              <q-tooltip anchor="bottom middle" self="top middle" :offset="[0, 8]" max-width="320px">
                {{ t('evaluationPage.experimentModelHint') }}
              </q-tooltip>
            </button>
          </span>
          <q-input
            :model-value="model"
            dense
            outlined
            :aria-label="t('evaluationPage.experimentModel')"
            @update:model-value="$emit('update:model', String($event ?? ''))"
          />
        </div>
        <div class="op-form-field">
          <span class="op-form-field__label">
            {{ t('evaluationPage.experimentModels') }}
            <button type="button" class="app-hint-btn" :aria-label="t('evaluationPage.experimentModels')">
              <q-icon name="error_outline" size="16px" aria-hidden="true" />
              <q-tooltip anchor="bottom middle" self="top middle" :offset="[0, 8]" max-width="320px">
                {{ t('evaluationPage.experimentModelsHint') }}
              </q-tooltip>
            </button>
          </span>
          <q-select
            :model-value="extraModels"
            dense
            outlined
            multiple
            use-input
            use-chips
            hide-dropdown-icon
            new-value-mode="add-unique"
            :options="[]"
            :aria-label="t('evaluationPage.experimentModels')"
            @update:model-value="$emit('update:extraModels', (($event as string[]) ?? []).map(String))"
          />
        </div>
      </div>

      <div class="op-form-grid-2">
        <div class="op-form-field">
          <span class="op-form-field__label">
            {{ t('evaluationPage.experimentTools') }}
            <button type="button" class="app-hint-btn" :aria-label="t('evaluationPage.experimentTools')">
              <q-icon name="error_outline" size="16px" aria-hidden="true" />
              <q-tooltip anchor="bottom middle" self="top middle" :offset="[0, 8]" max-width="320px">
                {{ t('evaluationPage.experimentToolsHint') }}
              </q-tooltip>
            </button>
          </span>
          <q-input
            :model-value="tools"
            dense
            outlined
            :aria-label="t('evaluationPage.experimentTools')"
            @update:model-value="$emit('update:tools', String($event ?? ''))"
          />
        </div>
        <div class="op-form-field">
          <span class="op-form-field__label">
            {{ t('evaluationPage.experimentExtraTools') }}
            <button type="button" class="app-hint-btn" :aria-label="t('evaluationPage.experimentExtraTools')">
              <q-icon name="error_outline" size="16px" aria-hidden="true" />
              <q-tooltip anchor="bottom middle" self="top middle" :offset="[0, 8]" max-width="320px">
                {{ t('evaluationPage.experimentExtraToolsHint') }}
              </q-tooltip>
            </button>
          </span>
          <q-select
            :model-value="extraTools"
            dense
            outlined
            multiple
            use-input
            use-chips
            hide-dropdown-icon
            new-value-mode="add-unique"
            :options="[]"
            :aria-label="t('evaluationPage.experimentExtraTools')"
            @update:model-value="$emit('update:extraTools', (($event as string[]) ?? []).map(String))"
          />
        </div>
      </div>

      <div class="op-form-field">
        <span class="op-form-field__label">
          {{ t('evaluationPage.experimentAgents') }}
          <button type="button" class="app-hint-btn" :aria-label="t('evaluationPage.experimentAgents')">
            <q-icon name="error_outline" size="16px" aria-hidden="true" />
            <q-tooltip anchor="bottom middle" self="top middle" :offset="[0, 8]" max-width="320px">
              {{ t('evaluationPage.experimentAgentsHint') }}
            </q-tooltip>
          </button>
        </span>
        <q-select
          :model-value="extraAgentIds"
          dense
          outlined
          multiple
          emit-value
          map-options
          use-chips
          :options="agentOptions"
          :aria-label="t('evaluationPage.experimentAgents')"
          @update:model-value="$emit('update:extraAgentIds', (($event as string[]) ?? []).map(String))"
        />
      </div>

      <div class="op-form-field">
        <span class="op-form-field__label">
          {{ t('evaluationPage.experimentPrompt') }}
          <button type="button" class="app-hint-btn" :aria-label="t('evaluationPage.experimentPrompt')">
            <q-icon name="error_outline" size="16px" aria-hidden="true" />
            <q-tooltip anchor="bottom middle" self="top middle" :offset="[0, 8]" max-width="320px">
              {{ t('evaluationPage.experimentPromptHint') }}
            </q-tooltip>
          </button>
        </span>
        <q-input
          :model-value="prompt"
          dense
          outlined
          type="textarea"
          autogrow
          :aria-label="t('evaluationPage.experimentPrompt')"
          @update:model-value="$emit('update:prompt', String($event ?? ''))"
        />
      </div>

      <div class="eval-run-form__footer-meta">
        <q-toggle
          :model-value="userSimulation"
          :label="t('evaluationPage.userSimulationLabel')"
          @update:model-value="$emit('update:userSimulation', Boolean($event))"
        />
        <span v-if="versionLabel" class="op-tag op-tag--run op-num">
          {{ t('evaluationPage.versionPinned', { version: versionLabel }) }}
        </span>
      </div>

      <div v-if="agentId" class="eval-run-form__preview">
        <span class="op-tag op-tag--run op-num">
          {{ t('ops.evaluation.variantPreview', { n: variantCount }) }}
        </span>
        <span v-if="variantCount > 3" class="op-note op-note--warn" role="alert">
          {{ t('ops.evaluation.variantLimitWarn') }}
        </span>
      </div>
    </div>

    <template #actions>
      <q-btn flat no-caps :label="t('common.cancel')" @click="$emit('update:open', false)" />
      <q-btn
        color="primary"
        unelevated
        no-caps
        :label="t('evaluationPage.runSubmit')"
        :loading="loading"
        :disable="!agentId"
        @click="$emit('submit')"
      />
    </template>
  </AppDialog>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import AppDialog from '../../components/common/AppDialog.vue';

const KNOWN_METRICS = [
  'exact_match',
  'contains_match',
  'llm_as_judge',
  'tool_call_accuracy',
  'faithfulness',
  'context_precision',
] as const;

const { t } = useI18n();

const props = defineProps<{
  open: boolean;
  agentId: string;
  metrics: string;
  numRuns: number;
  userSimulation: boolean;
  extraAgentIds: string[];
  model: string;
  extraModels: string[];
  prompt: string;
  tools: string;
  extraTools: string[];
  versionLabel: string;
  loading: boolean;
  agentOptions: { label: string; value: string }[];
}>();

const emit = defineEmits<{
  'update:open': [value: boolean];
  'update:agentId': [value: string];
  'update:metrics': [value: string];
  'update:numRuns': [value: number];
  'update:userSimulation': [value: boolean];
  'update:extraAgentIds': [value: string[]];
  'update:model': [value: string];
  'update:extraModels': [value: string[]];
  'update:prompt': [value: string];
  'update:tools': [value: string];
  'update:extraTools': [value: string[]];
  submit: [];
}>();

const selectedMetricList = computed(() =>
  props.metrics
    .split(',')
    .map((m) => m.trim())
    .filter(Boolean),
);

const selectedMetricSet = computed(() => new Set(selectedMetricList.value));

function toggleMetric(metric: string) {
  const next = new Set(selectedMetricList.value);
  if (next.has(metric)) next.delete(metric);
  else next.add(metric);
  emit('update:metrics', Array.from(next).join(','));
}

const variantCount = computed(() => {
  if (!props.agentId) return 0;
  const agents = [props.agentId, ...props.extraAgentIds.filter((id) => id && id !== props.agentId)];
  const models = [props.model.trim(), ...props.extraModels.map((m) => m.trim()).filter(Boolean)].filter(
    (m, i, all) => all.indexOf(m) === i,
  );
  const tools = [props.tools.trim(), ...props.extraTools.map((x) => x.trim()).filter(Boolean)].filter(
    (x, i, all) => all.indexOf(x) === i,
  );
  return agents.length * Math.max(1, models.length) * Math.max(1, tools.length);
});
</script>

<style scoped lang="sass">
.eval-run-form
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)
  width: 100%

  &__chips
    display: flex
    flex-wrap: wrap
    gap: var(--nt-space-1)
    margin-bottom: var(--nt-space-1)

  &__footer-meta
    display: flex
    flex-wrap: wrap
    align-items: center
    justify-content: space-between
    gap: var(--nt-space-2)

  &__preview
    display: flex
    flex-wrap: wrap
    align-items: center
    gap: var(--nt-space-2)

.eval-metric-chip
  padding: 2px var(--nt-space-2)
  border: 1px solid var(--nt-border-1)
  border-radius: var(--nt-radius-s)
  background: var(--nt-tile-bg, var(--nt-data-raised))
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  cursor: pointer
  transition: background var(--nt-transition), border-color var(--nt-transition), color var(--nt-transition)

  &:hover
    border-color: var(--nt-accent-border)
    color: var(--nt-text-0)

  &--active
    background: var(--nt-accent-soft)
    border-color: var(--nt-accent-border)
    color: var(--nt-accent)
</style>
