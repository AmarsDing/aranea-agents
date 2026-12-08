<!-- web/src/components/evaluation/EvaluationFeedbackPanel.vue -->
<!-- P1-2 负反馈待审查列表：读取 monitor_events(chat.user_feedback, status=warning)，
     元数据自包含（input/output 快照），一键转为评估用例。 -->
<template>
  <section
    v-bind="$attrs"
    class="op-panel evaluation-feedback-panel"
    :aria-label="t('evaluationPage.feedbackReviewTitle')"
  >
    <header class="op-panel__head">
      <h2 class="op-panel__title">
        {{ t('evaluationPage.feedbackReviewTitle') }}
        <span class="op-panel__count op-num">{{ rows.length }}</span>
      </h2>
      <button type="button" class="app-hint-btn" :aria-label="t('evaluationPage.feedbackReviewTitle')">
        <q-icon name="error_outline" size="16px" aria-hidden="true" />
        <q-tooltip anchor="bottom middle" self="top middle" :offset="[0, 8]" max-width="360px">
          {{ t('evaluationPage.feedbackReviewSubtitle') }}
        </q-tooltip>
      </button>
      <div class="op-panel__meta">
        <q-btn
          flat
          round
          dense
          icon="refresh"
          :aria-label="t('ops.common.refresh')"
          :loading="loading"
          @click="onRefresh"
        >
          <q-tooltip>{{ t('ops.common.refresh') }}</q-tooltip>
        </q-btn>
      </div>
    </header>

    <AppStatePanel
      v-if="loadError"
      variant="error"
      dense
      :description="t('evaluationPage.feedbackLoadFailed')"
      :action-label="t('ops.common.retry')"
      action-icon="refresh"
      @action="onRefresh"
    />

    <AppRegistryTable
      v-else
      :shell="false"
      :data-shell="true"
      :rows="rows"
      :columns="columns"
      row-key="id"
      :loading="loading"
      hide-pagination
      :pagination="{ rowsPerPage: 0 }"
    >
      <template #body-cell-input="scope">
        <q-td :props="scope">
          <span class="evaluation-feedback-panel__cell ellipsis-2-lines" :title="scope.row.input">
            {{ scope.row.input || t('ops.common.none') }}
          </span>
        </q-td>
      </template>
      <template #body-cell-output="scope">
        <q-td :props="scope">
          <span class="evaluation-feedback-panel__cell ellipsis-2-lines" :title="scope.row.output">
            {{ scope.row.output || t('ops.common.none') }}
          </span>
        </q-td>
      </template>
      <template #body-cell-actions="scope">
        <q-td :props="scope">
          <q-btn
            flat
            dense
            no-caps
            size="sm"
            color="primary"
            icon="playlist_add_check"
            :label="t('evaluationPage.feedbackConvertToCase')"
            :disable="!scope.row.input"
            @click="convert(scope.row)"
          />
        </q-td>
      </template>
      <template #no-data>
        <p class="op-empty">{{ t('evaluationPage.feedbackReviewEmpty') }}</p>
      </template>
    </AppRegistryTable>
  </section>

  <AddEvalCaseDialog
    v-model:open="caseOpen"
    :mode="caseMode"
    :dataset-id="caseDatasetId"
    :dataset-options="caseDatasetOptions"
    :datasets-loading="caseDatasetsLoading"
    :new-dataset-name="caseNewDatasetName"
    :input="caseInput"
    :expected-output="caseExpectedOutput"
    :rubric="caseRubric"
    :submitting="caseSubmitting"
    @update:mode="caseMode = $event"
    @update:dataset-id="caseDatasetId = $event"
    @update:new-dataset-name="caseNewDatasetName = $event"
    @update:input="caseInput = $event"
    @update:expected-output="caseExpectedOutput = $event"
    @update:rubric="caseRubric = $event"
    @submit="onSubmitCase"
  />
</template>

<script setup lang="ts">
import { computed, onMounted } from 'vue';
import { useI18n } from 'vue-i18n';
import { useQuasar } from 'quasar';
import AppStatePanel from '../common/AppStatePanel.vue';
import AppRegistryTable from '../layout/AppRegistryTable.vue';
import AddEvalCaseDialog from './AddEvalCaseDialog.vue';
import { useAddToEvalDataset } from '../../features/evaluation/useAddToEvalDataset';
import { useFeedbackReview, type FeedbackReviewRow } from '../../features/evaluation/useFeedbackReview';
import { useEvaluationStore } from '../../stores/evaluation';

// Fragment root (section + dialog): keep parent-passed class (q-mt-md) on the panel.
defineOptions({ inheritAttrs: false });

const emit = defineEmits<{
  'case-added': [];
}>();

const { t } = useI18n();
const $q = useQuasar();
const evaluationStore = useEvaluationStore();
const { loading, loadError, rows, load } = useFeedbackReview();
const {
  open: caseOpen,
  submitting: caseSubmitting,
  datasetsLoading: caseDatasetsLoading,
  datasetOptions: caseDatasetOptions,
  mode: caseMode,
  datasetId: caseDatasetId,
  newDatasetName: caseNewDatasetName,
  input: caseInput,
  expectedOutput: caseExpectedOutput,
  rubric: caseRubric,
  openWith,
  submit: submitCase,
} = useAddToEvalDataset();

const columns = computed(() => [
  { name: 'time', label: t('evaluationPage.feedbackColTime'), field: 'time', align: 'left' as const },
  { name: 'input', label: t('evaluationPage.feedbackColInput'), field: 'input', align: 'left' as const },
  { name: 'output', label: t('evaluationPage.feedbackColOutput'), field: 'output', align: 'left' as const },
  { name: 'comment', label: t('evaluationPage.feedbackColComment'), field: 'comment', align: 'left' as const },
  { name: 'actions', label: t('common.actions'), field: 'actions', align: 'right' as const },
]);

async function onRefresh() {
  await load();
  if (loadError.value) {
    $q.notify({ type: 'negative', message: t('evaluationPage.feedbackLoadFailed') });
  }
}

function convert(row: FeedbackReviewRow) {
  void openWith({
    input: row.input,
    expected_output: row.output,
    source_task_id: row.task_id || undefined,
    source_session_id: row.session_id || undefined,
    badcase: true,
    default_rubric: row.comment || undefined,
  });
}

async function onSubmitCase() {
  const ok = await submitCase();
  if (ok) {
    await evaluationStore.loadDatasets({ limit: 100 }).catch(() => {});
    emit('case-added');
  }
}

onMounted(onRefresh);
</script>

<style lang="sass" scoped>
.evaluation-feedback-panel__cell
  display: inline-block
  max-width: 320px
  vertical-align: middle
</style>
