<template>
  <section class="op-panel evaluation-analytics-panel" :aria-label="t('evaluationPage.trendAndCompareTitle')">
    <header class="op-panel__head">
      <h2 class="op-panel__title">{{ t('evaluationPage.trendAndCompareTitle') }}</h2>
      <div class="op-panel__meta eval-analytics__controls">
        <q-select
          v-model="localAgentId"
          class="eval-analytics__agent-select"
          dense
          outlined
          emit-value
          map-options
          :options="agentOptions"
          label="Agent"
          @update:model-value="onAgentChange"
        />
        <q-btn
          flat
          dense
          round
          icon="refresh"
          :aria-label="t('ops.common.refresh')"
          :loading="trendLoading"
          @click="emit('refresh-trend')"
        >
          <q-tooltip>{{ t('ops.common.refresh') }}</q-tooltip>
        </q-btn>
      </div>
    </header>

    <div class="eval-analytics__section">
      <div class="eval-analytics__row-bar">
        <q-btn-toggle
          v-model="triggerFilter"
          dense
          no-caps
          unelevated
          toggle-color="primary"
          :options="triggerFilterOptions"
          @update:model-value="trendPage = 1"
        />
        <span class="op-panel__meta op-num">
          {{ t('evaluationPage.trendFilteredCount', { shown: filteredTrendPoints.length, total: trendPoints.length }) }}
        </span>
      </div>
      <p v-if="trendLoading" class="op-note">{{ t('evaluationPage.trendLoading') }}</p>
      <p v-else-if="!filteredTrendPoints.length" class="op-empty">
        {{ t('evaluationPage.trendEmpty') }}
      </p>
      <template v-else>
        <evaluation-trend-chart v-model:metric="trendMetric" class="q-mb-md" :points="filteredTrendPoints" />
        <AppRegistryTable
          :shell="false"
          :data-shell="true"
          column-persist-key="eval-trend"
          :rows="pagedTrendPoints"
          :columns="trendColumns"
          row-key="run_id"
          hide-pagination
          :pagination="{ rowsPerPage: 0 }"
        />
        <AppRegistryPagination
          v-model:page="trendPage"
          v-model:page-size="trendPageSize"
          :page-max="trendPageMax"
          :total="filteredTrendPoints.length"
          :loading="trendLoading"
          :label="t('evaluationPage.trendPagination')"
        />
      </template>
    </div>

    <div v-if="experimentPivots.length" class="eval-analytics__section eval-analytics__section--divided">
      <header class="op-panel__head">
        <h3 class="op-panel__title">{{ t('evaluationPage.experimentPivotTitle') }}</h3>
      </header>
      <div v-for="group in experimentPivots" :key="group.experiment_id" class="q-mb-md">
        <p class="op-note op-num">{{ group.experiment_id }}</p>
        <AppRegistryTable
          :shell="false"
          :data-shell="true"
          :rows="group.items"
          :columns="experimentPivotColumns"
          row-key="id"
          hide-pagination
          :pagination="{ rowsPerPage: 0 }"
        />
      </div>
    </div>

    <div class="eval-analytics__section eval-analytics__section--divided">
      <header class="op-panel__head">
        <h3 class="op-panel__title">{{ t('evaluationPage.compareSelected') }}</h3>
        <button type="button" class="app-hint-btn" :aria-label="t('evaluationPage.compareSelected')">
          <q-icon name="error_outline" size="16px" aria-hidden="true" />
          <q-tooltip anchor="bottom middle" self="top middle" :offset="[0, 8]" max-width="340px">
            {{ t('evaluationPage.compareSelectHint') }}
          </q-tooltip>
        </button>
        <div class="op-panel__meta">
          <q-btn
            outline
            dense
            no-caps
            color="primary"
            :label="t('evaluationPage.compareSelected')"
            :disable="localSelected.length < 2"
            :loading="compareLoading"
            @click="emitCompare"
          />
        </div>
      </header>

      <AppRegistryTable
        v-model:selected="localSelected"
        :shell="false"
        :data-shell="true"
        column-persist-key="eval-compare-select"
        selection="multiple"
        :rows="pagedCompareRuns"
        :columns="compareSelectColumns"
        row-key="id"
        hide-pagination
        :pagination="{ rowsPerPage: 0 }"
      />
      <AppRegistryPagination
        v-model:page="comparePage"
        v-model:page-size="comparePageSize"
        :page-max="comparePageMax"
        :total="runs.length"
        :label="t('evaluationPage.runsPagination')"
        class="q-mt-sm"
      />

      <template v-if="comparisons.length">
        <div v-if="datasetChanged" class="eval-warn-banner" role="alert">
          <q-icon name="warning_amber" size="18px" aria-hidden="true" />
          <span>{{ t('evaluationPage.datasetChangedWarning') }}</span>
        </div>
        <AppRegistryTable
          :shell="false"
          :data-shell="true"
          column-persist-key="eval-comparison"
          class="q-mt-md"
          :rows="pagedComparisons"
          :columns="comparisonColumns"
          row-key="run_id"
          hide-pagination
          :pagination="{ rowsPerPage: 0 }"
        >
          <template #body-cell-actions="scope">
            <q-td :props="scope">
              <div class="eval-analytics__vote-actions">
                <template v-if="scope.row.run_id === baselineRunId">
                  <span class="op-tag op-tag--off">{{ t('evaluationPage.compareBaseline') }}</span>
                  <q-btn
                    v-if="comparisons.length >= 2"
                    flat
                    dense
                    no-caps
                    color="primary"
                    size="sm"
                    icon="thumb_up"
                    :label="t('ops.evaluation.voteBaseline')"
                    :loading="preferenceSaving"
                    @click="emit('prefer', scope.row)"
                  />
                </template>
                <q-btn
                  v-else
                  flat
                  dense
                  no-caps
                  color="primary"
                  size="sm"
                  icon="thumb_up"
                  :label="t('evaluationPage.preferThisRun')"
                  :loading="preferenceSaving"
                  @click="emit('prefer', scope.row)"
                />
              </div>
            </q-td>
          </template>
        </AppRegistryTable>
        <AppRegistryPagination
          v-model:page="comparisonPage"
          v-model:page-size="comparisonPageSize"
          :page-max="comparisonPageMax"
          :total="comparisons.length"
          :label="t('evaluationPage.comparisonPagination')"
        />
      </template>

      <template v-if="preferences.length">
        <h4 class="op-panel__sub">{{ t('evaluationPage.preferenceTitle') }}</h4>
        <AppRegistryTable
          :shell="false"
          :data-shell="true"
          column-persist-key="eval-preferences"
          :rows="preferences"
          :columns="preferenceColumns"
          row-key="id"
          :loading="preferencesLoading"
          hide-pagination
          :pagination="{ rowsPerPage: 0 }"
        >
          <template #body-cell-winner_run_id="scope">
            <q-td :props="scope">
              <span class="app-registry-cell-sub ellipsis op-num" :title="scope.row.winner_run_id">{{
                scope.row.winner_run_id
              }}</span>
            </q-td>
          </template>
          <template #body-cell-loser="scope">
            <q-td :props="scope">
              <span class="app-registry-cell-sub ellipsis op-num" :title="scope.col.value">{{ scope.col.value }}</span>
            </q-td>
          </template>
        </AppRegistryTable>
      </template>
    </div>

    <div class="eval-analytics__section eval-analytics__section--divided">
      <header class="op-panel__head">
        <h3 class="op-panel__title">{{ t('evaluationPage.divergenceTitle') }}</h3>
        <button v-if="divergence" type="button" class="app-hint-btn" :aria-label="t('evaluationPage.divergenceTitle')">
          <q-icon name="error_outline" size="16px" aria-hidden="true" />
          <q-tooltip anchor="bottom middle" self="top middle" :offset="[0, 8]" max-width="340px">
            {{
              t('evaluationPage.divergenceMeta', {
                threshold: divergence.threshold.toFixed(2),
                total: divergence.annotated_total,
              })
            }}
          </q-tooltip>
        </button>
        <div class="op-panel__meta">
          <q-btn
            flat
            dense
            round
            icon="refresh"
            :aria-label="t('ops.common.refresh')"
            :loading="divergenceLoading"
            @click="emit('refresh-divergence')"
          >
            <q-tooltip>{{ t('ops.common.refresh') }}</q-tooltip>
          </q-btn>
        </div>
      </header>

      <p v-if="divergenceLoading && !divergence" class="op-note">
        {{ t('evaluationPage.divergenceLoading') }}
      </p>
      <AppStatePanel
        v-else-if="divergenceError"
        variant="partial"
        dense
        :title="t('evaluationPage.divergenceLoadFailed')"
        :description="`${divergenceError} ${t('evaluationPage.divergencePartialHint')}`"
        :action-label="t('shell.common.retry')"
        action-icon="refresh"
        @action="emit('refresh-divergence')"
      />
      <p v-else-if="!divergence || !divergence.annotated_total" class="op-empty">
        {{ t('evaluationPage.divergenceEmpty') }}
      </p>
      <template v-else>
        <div class="eval-analytics__stats">
          <div class="eval-analytics__stat">
            <span class="eval-analytics__stat-val op-num" :class="`eval-analytics__stat-val--${agreementTone}`">
              {{ formatPercent(divergence.agreement_rate) }}
            </span>
            <span class="eval-analytics__stat-label">{{ t('evaluationPage.divergenceAgreeRate') }}</span>
          </div>
          <div class="eval-analytics__stat">
            <span class="eval-analytics__stat-val op-num">{{ divergence.agree_count }}</span>
            <span class="eval-analytics__stat-label">{{ t('evaluationPage.divergenceAgree') }}</span>
          </div>
          <div class="eval-analytics__stat">
            <span class="eval-analytics__stat-val op-num">{{ divergence.diverge_count }}</span>
            <span class="eval-analytics__stat-label">{{ t('evaluationPage.divergenceDiverge') }}</span>
          </div>
          <div class="eval-analytics__stat">
            <span class="eval-analytics__stat-val eval-analytics__stat-val--watch op-num">
              {{ divergence.false_pass_count }}
            </span>
            <span class="eval-analytics__stat-label">{{ t('evaluationPage.divergenceFalsePass') }}</span>
          </div>
          <div class="eval-analytics__stat">
            <span class="eval-analytics__stat-val eval-analytics__stat-val--alert op-num">
              {{ divergence.false_fail_count }}
            </span>
            <span class="eval-analytics__stat-label">{{ t('evaluationPage.divergenceFalseFail') }}</span>
          </div>
        </div>

        <template v-if="divergence.divergent_cases.length">
          <AppRegistryTable
            :shell="false"
            :data-shell="true"
            column-persist-key="eval-divergence"
            :rows="pagedDivergentCases"
            :columns="divergenceColumns"
            row-key="result_id"
            hide-pagination
            :pagination="{ rowsPerPage: 0 }"
          >
            <template #body-cell-input="scope">
              <q-td :props="scope">
                <span class="app-registry-cell-sub ellipsis" :title="scope.row.input">{{ scope.row.input }}</span>
              </q-td>
            </template>
            <template #body-cell-human_pass="scope">
              <q-td :props="scope">
                <span class="op-tag" :class="scope.row.human_pass ? 'op-tag--ok' : 'op-tag--alert'">
                  {{ t(scope.row.human_pass ? 'evaluationPage.divergencePass' : 'evaluationPage.divergenceFail') }}
                </span>
              </q-td>
            </template>
            <template #body-cell-divergence_kind="scope">
              <q-td :props="scope">
                <span
                  class="op-tag"
                  :class="scope.row.divergence_kind === 'false_pass' ? 'op-tag--watch' : 'op-tag--alert'"
                >
                  {{
                    t(
                      scope.row.divergence_kind === 'false_pass'
                        ? 'evaluationPage.divergenceFalsePass'
                        : 'evaluationPage.divergenceFalseFail',
                    )
                  }}
                </span>
              </q-td>
            </template>
          </AppRegistryTable>
          <AppRegistryPagination
            v-model:page="divergencePage"
            v-model:page-size="divergencePageSize"
            :page-max="divergencePageMax"
            :total="divergence.divergent_cases.length"
            :loading="divergenceLoading"
            :label="t('evaluationPage.divergencePagination')"
          />
        </template>
        <p v-else class="op-empty">{{ t('evaluationPage.divergenceNoCases') }}</p>
      </template>
    </div>

    <div class="eval-analytics__section eval-analytics__section--divided">
      <header class="op-panel__head">
        <h3 class="op-panel__title">
          {{ t('evaluationPage.failureTitle') }}
          <span class="op-panel__count op-num">{{ failureGroupsTotal }}</span>
        </h3>
        <div class="op-panel__meta">
          <q-btn
            flat
            dense
            round
            icon="refresh"
            :aria-label="t('ops.common.refresh')"
            :loading="failureGroupsLoading"
            @click="emit('refresh-failures')"
          >
            <q-tooltip>{{ t('ops.common.refresh') }}</q-tooltip>
          </q-btn>
        </div>
      </header>
      <p v-if="failureGroupsLoading && !failureGroups.length" class="op-note">
        {{ t('evaluationPage.failureLoading') }}
      </p>
      <p v-else-if="!failureGroups.length" class="op-empty">
        {{ t('evaluationPage.failureEmpty') }}
      </p>
      <template v-else>
        <AppRegistryTable
          :shell="false"
          :data-shell="true"
          column-persist-key="eval-failure-groups"
          :rows="pagedFailureGroups"
          :columns="failureGroupColumns"
          row-key="error_message"
          hide-pagination
          :pagination="{ rowsPerPage: 0 }"
        >
          <template #body-cell-error_message="scope">
            <q-td :props="scope">
              <span class="app-registry-cell-sub ellipsis" :title="scope.row.error_message">{{
                scope.row.error_message
              }}</span>
            </q-td>
          </template>
        </AppRegistryTable>
        <AppRegistryPagination
          v-model:page="failurePage"
          v-model:page-size="failurePageSize"
          :page-max="failurePageMax"
          :total="failureGroups.length"
          :loading="failureGroupsLoading"
          :label="t('evaluationPage.failurePagination')"
        />
      </template>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import AppRegistryTable from '../layout/AppRegistryTable.vue';
import AppRegistryPagination from '../layout/AppRegistryPagination.vue';
import AppStatePanel from '../common/AppStatePanel.vue';
import EvaluationTrendChart from './EvaluationTrendChart.vue';

import type {
  EvalFailureGroup,
  EvalRun,
  EvalRunComparison,
  EvalRunPreference,
  EvalTrendPoint,
  JudgeDivergence,
} from '../../features/evaluation/types';
import {
  buildEvalCompareColumns,
  buildEvalDivergenceColumns,
  buildEvalExperimentPivotColumns,
  buildEvalFailureGroupColumns,
  buildEvalPreferenceColumns,
  buildEvalRecentRunColumns,
  buildEvalTrendColumns,
} from '../../features/evaluation/evaluationTableUi';

const props = defineProps<{
  agentId: string;
  agentOptions: { label: string; value: string }[];
  runs: EvalRun[];
  trendPoints: EvalTrendPoint[];
  comparisons: EvalRunComparison[];
  divergence: JudgeDivergence | null;
  divergenceError?: string;
  trendLoading: boolean;
  compareLoading: boolean;
  divergenceLoading: boolean;
  failureGroups: EvalFailureGroup[];
  failureGroupsTotal: number;
  failureGroupsLoading: boolean;
  preferences: EvalRunPreference[];
  preferencesLoading: boolean;
  preferenceSaving: boolean;
  datasetChanged: boolean;
  experimentPivots?: { experiment_id: string; items: EvalRun[] }[];
}>();

const emit = defineEmits<{
  'update:agentId': [value: string];
  'refresh-trend': [];
  'refresh-divergence': [];
  'refresh-failures': [];
  compare: [runIds: string[]];
  prefer: [row: EvalRunComparison];
}>();

const localAgentId = ref(props.agentId);
const localSelected = ref<EvalRun[]>([]);

const trendPage = ref(1);
const trendPageSize = ref(5);
const comparePage = ref(1);
const comparePageSize = ref(5);
const comparisonPage = ref(1);
const comparisonPageSize = ref(10);
const divergencePage = ref(1);
const divergencePageSize = ref(5);
const failurePage = ref(1);
const failurePageSize = ref(5);

// P2-2: split the trend series by trigger_source ('' = all).
const triggerFilter = ref('');
const trendMetric = ref('exact_match_score');

const trendPageMax = computed(() => Math.max(1, Math.ceil(filteredTrendPoints.value.length / trendPageSize.value)));
const comparePageMax = computed(() => Math.max(1, Math.ceil(props.runs.length / comparePageSize.value)));
const comparisonPageMax = computed(() => Math.max(1, Math.ceil(props.comparisons.length / comparisonPageSize.value)));
const divergencePageMax = computed(() =>
  Math.max(1, Math.ceil((props.divergence?.divergent_cases.length ?? 0) / divergencePageSize.value)),
);

const pagedTrendPoints = computed(() => {
  const start = (trendPage.value - 1) * trendPageSize.value;
  return filteredTrendPoints.value.slice(start, start + trendPageSize.value);
});
const pagedCompareRuns = computed(() => {
  const start = (comparePage.value - 1) * comparePageSize.value;
  return props.runs.slice(start, start + comparePageSize.value);
});
const pagedComparisons = computed(() => {
  const start = (comparisonPage.value - 1) * comparisonPageSize.value;
  return props.comparisons.slice(start, start + comparisonPageSize.value);
});
const pagedDivergentCases = computed(() => {
  const cases = props.divergence?.divergent_cases ?? [];
  const start = (divergencePage.value - 1) * divergencePageSize.value;
  return cases.slice(start, start + divergencePageSize.value);
});

const { t } = useI18n();

const triggerFilterOptions = computed(() => [
  { label: t('evaluationPage.triggerFilterAll'), value: '' },
  { label: t('evaluationPage.triggerFilterManual'), value: 'manual' },
  { label: t('evaluationPage.triggerFilterOnline'), value: 'after_turn' },
  { label: t('evaluationPage.triggerFilterGate'), value: 'gate' },
]);

const filteredTrendPoints = computed(() => {
  if (!triggerFilter.value) return props.trendPoints;
  return props.trendPoints.filter((p) => p.trigger_source === triggerFilter.value);
});

// Baseline is always the first comparison row (backend sorts by created_at asc).
const baselineRunId = computed(() => props.comparisons[0]?.run_id ?? '');

const failurePageMax = computed(() => Math.max(1, Math.ceil(props.failureGroups.length / failurePageSize.value)));
const pagedFailureGroups = computed(() => {
  const start = (failurePage.value - 1) * failurePageSize.value;
  return props.failureGroups.slice(start, start + failurePageSize.value);
});

watch(
  () => props.agentId,
  (v) => {
    localAgentId.value = v;
  },
);

// B3: silent run polling replaces the runs array wholesale — watching the array
// identity wiped the compare selection on every poll tick. Watch the stable ID
// set instead: prune only selections whose run disappeared, and refresh the
// kept rows to the latest objects (status/score updates).
watch(
  () => props.runs.map((r) => r.id).join('\n'),
  () => {
    const byId = new Map(props.runs.map((r) => [r.id, r]));
    const kept = localSelected.value.filter((r) => byId.has(r.id)).map((r) => byId.get(r.id)!);
    if (kept.length !== localSelected.value.length || kept.some((r, i) => r !== localSelected.value[i])) {
      localSelected.value = kept;
    }
    if (comparePage.value > comparePageMax.value) {
      comparePage.value = comparePageMax.value;
    }
  },
);

watch(
  () => props.trendPoints,
  () => {
    trendPage.value = 1;
  },
);

watch(
  () => props.comparisons,
  () => {
    comparisonPage.value = 1;
  },
);

watch(
  () => props.divergence,
  () => {
    divergencePage.value = 1;
  },
);

watch(
  () => props.failureGroups,
  () => {
    failurePage.value = 1;
  },
);

watch(trendPageSize, () => {
  trendPage.value = 1;
});
watch(comparePageSize, () => {
  comparePage.value = 1;
});
watch(comparisonPageSize, () => {
  comparisonPage.value = 1;
});
watch(divergencePageSize, () => {
  divergencePage.value = 1;
});
watch(failurePageSize, () => {
  failurePage.value = 1;
});

const trendColumns = computed(() => buildEvalTrendColumns(t));
const experimentPivotColumns = computed(() => buildEvalExperimentPivotColumns(t));
const experimentPivots = computed(() => props.experimentPivots ?? []);
const compareSelectColumns = computed(() => buildEvalRecentRunColumns(t));
const comparisonColumns = computed(() => buildEvalCompareColumns());
const divergenceColumns = computed(() => buildEvalDivergenceColumns(t));
const failureGroupColumns = computed(() => buildEvalFailureGroupColumns(t));
const preferenceColumns = computed(() => buildEvalPreferenceColumns(t));

function formatPercent(v: number): string {
  return `${(v * 100).toFixed(1)}%`;
}

const agreementTone = computed(() => {
  const rate = props.divergence?.agreement_rate ?? 0;
  if (rate >= 0.8) return 'ok';
  if (rate >= 0.6) return 'watch';
  return 'alert';
});

function onAgentChange(v: string) {
  emit('update:agentId', v);
  emit('refresh-trend');
}

function emitCompare() {
  emit(
    'compare',
    localSelected.value.map((r) => r.id),
  );
}
</script>

<style scoped lang="sass">
.eval-analytics__controls
  display: flex
  align-items: center
  gap: var(--nt-space-2)

.eval-analytics__agent-select
  min-width: 180px

.eval-analytics__section
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)

  &--divided
    margin-top: var(--nt-space-4)
    padding-top: var(--nt-space-4)
    border-top: 1px solid var(--nt-border-1)

.eval-analytics__row-bar
  display: flex
  flex-wrap: wrap
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-2)

.eval-analytics__vote-actions
  display: inline-flex
  align-items: center
  gap: var(--nt-space-2)

.eval-warn-banner
  display: flex
  align-items: center
  gap: var(--nt-space-2)
  margin-top: var(--nt-space-3)
  padding: var(--nt-space-2) var(--nt-space-3)
  border: 1px solid color-mix(in srgb, var(--nt-warn) 40%, transparent)
  border-radius: var(--nt-radius-m)
  background: color-mix(in srgb, var(--nt-warn) 14%, transparent)
  color: var(--nt-warn)
  font-size: var(--nt-fs-caption)

.eval-analytics__stats
  display: flex
  flex-wrap: wrap
  gap: var(--nt-space-4)
  margin-bottom: var(--nt-space-3)

.eval-analytics__stat
  display: flex
  flex-direction: column
  gap: 2px

.eval-analytics__stat-val
  color: var(--nt-text-0)
  font-size: var(--nt-fs-num-lg)
  font-weight: 600
  line-height: 1.3

  &--ok
    color: var(--nt-success)

  &--watch
    color: var(--nt-warn)

  &--alert
    color: var(--nt-danger)

.eval-analytics__stat-label
  color: var(--nt-text-3)
  font-size: var(--nt-fs-caption)
</style>
