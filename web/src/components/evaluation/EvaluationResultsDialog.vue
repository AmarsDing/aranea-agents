<template>
  <AppDialog
    :model-value="open"
    :title="t('ops.evaluation.resultTitle', { id: runId })"
    size="xl"
    @update:model-value="$emit('update:open', $event)"
  >
    <AppRegistryTable
      :shell="false"
      :data-shell="true"
      :rows="rows"
      :columns="columns"
      row-key="id"
      :loading="loading"
      hide-pagination
      :pagination="{ rowsPerPage: 0 }"
    >
      <template #body-cell-case_id="slotProps">
        <q-td :props="slotProps">
          <AppRegistryHoverTip :text="slotProps.row.error_message">
            <span class="app-registry-cell-primary ellipsis op-num">{{ slotProps.row.case_id }}</span>
          </AppRegistryHoverTip>
        </q-td>
      </template>
      <template #body-cell-input="slotProps">
        <q-td :props="slotProps">
          <div class="app-registry-cell-sub ellipsis" :title="slotProps.row.input">
            {{ slotProps.row.input || t('ops.common.none') }}
          </div>
        </q-td>
      </template>
      <template #body-cell-actual_output="slotProps">
        <q-td :props="slotProps">
          <div class="app-registry-cell-sub ellipsis" :title="slotProps.row.actual_output">
            {{ slotProps.row.actual_output || t('ops.common.none') }}
          </div>
        </q-td>
      </template>
      <template #body-cell-llm_judge_score="slotProps">
        <q-td :props="slotProps">
          <span class="op-num">
            {{
              typeof slotProps.row.llm_judge_score === 'number' && !Number.isNaN(slotProps.row.llm_judge_score)
                ? slotProps.row.llm_judge_score.toFixed(2)
                : t('ops.common.none')
            }}
          </span>
        </q-td>
      </template>
      <template #body-cell-human_pass="slotProps">
        <q-td :props="slotProps">
          <q-btn-toggle
            :model-value="passValue(slotProps.row)"
            toggle-color="primary"
            dense
            no-caps
            unelevated
            :options="passOptions"
            @update:model-value="(v: string) => onPassChange(slotProps.row, v)"
          />
        </q-td>
      </template>
      <template #body-cell-human_score="slotProps">
        <q-td :props="slotProps">
          <q-input
            dense
            outlined
            type="number"
            step="0.01"
            min="0"
            max="1"
            :model-value="slotProps.row.human_score ?? ''"
            class="evaluation-score-input"
            @update:model-value="(v: string | number | null) => onScoreChange(slotProps.row, v)"
          />
        </q-td>
      </template>
      <template #body-cell-human_comment="slotProps">
        <q-td :props="slotProps">
          <q-input
            dense
            outlined
            :model-value="slotProps.row.human_comment ?? ''"
            :placeholder="t('ops.evaluation.notePlaceholder')"
            @update:model-value="(v: string | number | null) => onCommentChange(slotProps.row, String(v ?? ''))"
          />
        </q-td>
      </template>
      <template #body-cell-annotate="slotProps">
        <q-td :props="slotProps">
          <div class="app-registry-cell-actions">
            <q-btn
              dense
              flat
              round
              icon="visibility"
              color="primary"
              :aria-label="t('ops.common.detail')"
              @click="selectedResult = slotProps.row"
            >
              <q-tooltip>{{ t('ops.common.detail') }}</q-tooltip>
            </q-btn>
            <q-btn
              dense
              flat
              round
              icon="save"
              :color="dirtyIds.has(slotProps.row.id) ? 'warning' : 'primary'"
              :aria-label="t('ops.evaluation.saveBtn')"
              :loading="savingId === slotProps.row.id"
              @click="onAnnotate(slotProps.row)"
            >
              <q-badge v-if="dirtyIds.has(slotProps.row.id)" floating rounded color="warning" />
              <q-tooltip>{{ t('ops.evaluation.saveBtn') }}</q-tooltip>
            </q-btn>
            <q-btn
              v-if="slotProps.row.session_id || slotProps.row.trace_run_id"
              dense
              flat
              round
              icon="timeline"
              color="primary"
              :aria-label="t('evaluationPage.openTrace')"
              @click="$emit('open-trace', slotProps.row)"
            >
              <q-tooltip>{{ t('evaluationPage.openTrace') }}</q-tooltip>
            </q-btn>
          </div>
        </q-td>
      </template>
    </AppRegistryTable>

    <AppRegistryPagination
      :page="page"
      :page-size="pageSize"
      :page-max="pageMax"
      :total="total"
      :loading="loading"
      :label="t('ops.evaluation.caseCountUnit')"
      @update:page="emit('page-change', $event)"
      @update:page-size="emit('page-size-change', $event)"
    />

    <template #actions>
      <q-btn
        v-if="run"
        flat
        no-caps
        color="primary"
        icon="download"
        :label="t('ops.common.exportCsv')"
        :disable="!total"
        :loading="exporting"
        @click="$emit('export-csv')"
      />
      <q-btn
        v-if="run"
        flat
        no-caps
        color="primary"
        icon="code"
        :label="t('ops.common.exportJson')"
        :disable="!total"
        :loading="exporting"
        @click="$emit('export-json')"
      />
      <q-btn flat no-caps :label="t('ops.common.close')" @click="$emit('update:open', false)" />
    </template>
  </AppDialog>

  <!-- 用例结果深度检视抽屉 -->
  <AppDialog
    v-model="detailOpen"
    :title="t('ops.evaluation.caseDetail')"
    :subtitle="selectedResult?.case_id ?? ''"
    icon="fact_check"
    size="md"
    position="right"
  >
    <div v-if="selectedResult" class="eval-result-detail">
      <dl class="op-kv-grid eval-result-detail__dl">
        <div class="op-kv-grid__item">
          <dt class="op-kv-grid__label">Exact</dt>
          <dd class="op-kv-grid__val op-num">{{ String(selectedResult.exact_match) }}</dd>
        </div>
        <div class="op-kv-grid__item">
          <dt class="op-kv-grid__label">Contains</dt>
          <dd class="op-kv-grid__val op-num">{{ String(selectedResult.contains_match) }}</dd>
        </div>
        <div class="op-kv-grid__item">
          <dt class="op-kv-grid__label">{{ t('ops.evaluation.colJudgeScore') }}</dt>
          <dd class="op-kv-grid__val op-num">{{ selectedResult.llm_judge_score.toFixed(2) }}</dd>
        </div>
        <div class="op-kv-grid__item">
          <dt class="op-kv-grid__label">Tool</dt>
          <dd class="op-kv-grid__val op-num">{{ selectedResult.tool_call_accuracy.toFixed(2) }}</dd>
        </div>
      </dl>

      <section class="eval-result-detail__sec">
        <div class="eval-result-detail__head">
          <h3 class="eval-result-detail__title">{{ t('ops.evaluation.colInput') }}</h3>
          <q-btn
            v-if="selectedResult.input"
            flat
            dense
            no-caps
            size="sm"
            icon="content_copy"
            :label="t('ops.common.copy')"
            @click="copyText(selectedResult.input)"
          />
        </div>
        <pre class="op-code-block">{{ selectedResult.input || t('ops.common.none') }}</pre>
      </section>

      <section class="eval-result-detail__sec">
        <div class="eval-result-detail__head">
          <h3 class="eval-result-detail__title">{{ t('ops.evaluation.expectedOutput') }}</h3>
          <q-btn
            v-if="selectedExpectedOutput"
            flat
            dense
            no-caps
            size="sm"
            icon="content_copy"
            :label="t('ops.common.copy')"
            @click="copyText(selectedExpectedOutput)"
          />
        </div>
        <pre class="op-code-block">{{ selectedExpectedOutput || t('ops.common.none') }}</pre>
      </section>

      <section class="eval-result-detail__sec">
        <div class="eval-result-detail__head">
          <h3 class="eval-result-detail__title">{{ t('ops.evaluation.actualOutput') }}</h3>
          <q-btn
            v-if="selectedResult.actual_output"
            flat
            dense
            no-caps
            size="sm"
            icon="content_copy"
            :label="t('ops.common.copy')"
            @click="copyText(selectedResult.actual_output)"
          />
        </div>
        <pre class="op-code-block">{{ selectedResult.actual_output || t('ops.common.none') }}</pre>
      </section>

      <section v-if="formattedScoresJson" class="eval-result-detail__sec">
        <div class="eval-result-detail__head">
          <h3 class="eval-result-detail__title">{{ t('ops.evaluation.scoresDetail') }}</h3>
          <q-btn
            flat
            dense
            no-caps
            size="sm"
            icon="content_copy"
            :label="t('ops.common.copy')"
            @click="copyText(formattedScoresJson)"
          />
        </div>
        <pre class="op-code-block">{{ formattedScoresJson }}</pre>
      </section>

      <section v-if="selectedResult.error_message" class="eval-result-detail__sec">
        <div class="eval-result-detail__head">
          <h3 class="eval-result-detail__title eval-result-detail__title--danger">
            {{ t('evaluationPage.failureColError') }}
          </h3>
          <q-btn
            flat
            dense
            no-caps
            size="sm"
            icon="content_copy"
            :label="t('ops.common.copy')"
            @click="copyText(selectedResult.error_message)"
          />
        </div>
        <pre class="op-code-block">{{ selectedResult.error_message }}</pre>
      </section>
    </div>

    <template #actions>
      <q-btn
        v-if="selectedResult && (selectedResult.session_id || selectedResult.trace_run_id)"
        outline
        dense
        no-caps
        icon="timeline"
        :label="t('evaluationPage.openTrace')"
        @click="$emit('open-trace', selectedResult)"
      />
      <q-btn flat dense no-caps :label="t('ops.common.close')" @click="detailOpen = false" />
    </template>
  </AppDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useQuasar } from 'quasar';
import { useI18n } from 'vue-i18n';
import AppDialog from '../common/AppDialog.vue';
import AppRegistryTable from '../layout/AppRegistryTable.vue';
import AppRegistryHoverTip from '../layout/AppRegistryHoverTip.vue';
import AppRegistryPagination from '../layout/AppRegistryPagination.vue';
import type { EvalCaseResult, EvalRun } from '../../features/evaluation/types';
import type { RegistryTableColumn } from '../../features/ui/registryTableColumns';

const $q = useQuasar();
const { t } = useI18n();

const props = withDefaults(
  defineProps<{
    open: boolean;
    runId: string;
    run?: EvalRun | null;
    rows: EvalCaseResult[];
    expectedByCaseId?: Record<string, string>;
    total: number;
    loading: boolean;
    savingId?: string;
    exporting?: boolean;
    columns: RegistryTableColumn<EvalCaseResult>[];
    page: number;
    pageSize: number;
  }>(),
  { expectedByCaseId: () => ({}) },
);

const emit = defineEmits<{
  'update:open': [value: boolean];
  annotate: [row: EvalCaseResult];
  'open-trace': [row: EvalCaseResult];
  'update-row': [row: EvalCaseResult];
  'page-change': [page: number];
  'page-size-change': [pageSize: number];
  'export-csv': [];
  'export-json': [];
}>();

const pageMax = computed(() => Math.max(1, Math.ceil(Math.max(0, props.total) / props.pageSize)));

const passOptions = computed(() => [
  { label: t('ops.common.none'), value: 'unset' },
  { label: t('ops.evaluation.passLabel'), value: 'pass' },
  { label: t('ops.evaluation.failLabel'), value: 'fail' },
]);

const dirtyIds = ref<Set<string>>(new Set());
const selectedResult = ref<EvalCaseResult | null>(null);
const detailOpen = computed({
  get: () => selectedResult.value !== null,
  set: (v: boolean) => {
    if (!v) selectedResult.value = null;
  },
});

const selectedExpectedOutput = computed(() => {
  const row = selectedResult.value;
  if (!row) return '';
  return props.expectedByCaseId[row.case_id] ?? '';
});

const formattedScoresJson = computed(() => {
  const raw = (selectedResult.value?.scores_json ?? '').trim();
  if (!raw || raw === '{}') return '';
  try {
    return JSON.stringify(JSON.parse(raw), null, 2);
  } catch {
    return raw;
  }
});

watch(
  () => [props.open, props.runId, props.page],
  () => {
    dirtyIds.value = new Set();
    if (!props.open) selectedResult.value = null;
  },
);

watch(
  () => props.savingId,
  (next, prev) => {
    if (prev && !next && dirtyIds.value.has(prev)) {
      const copy = new Set(dirtyIds.value);
      copy.delete(prev);
      dirtyIds.value = copy;
    }
  },
);

function markDirty(id: string) {
  if (dirtyIds.value.has(id)) return;
  const copy = new Set(dirtyIds.value);
  copy.add(id);
  dirtyIds.value = copy;
}

function passValue(row: EvalCaseResult) {
  if (row.human_pass === true) return 'pass';
  if (row.human_pass === false) return 'fail';
  return 'unset';
}

function onPassChange(row: EvalCaseResult, v: string) {
  const next = { ...row };
  if (v === 'pass') next.human_pass = true;
  else if (v === 'fail') next.human_pass = false;
  else next.human_pass = null;
  markDirty(row.id);
  emit('update-row', next);
}

function onScoreChange(row: EvalCaseResult, v: string | number | null) {
  const next = { ...row };
  if (v === '' || v === null) {
    next.human_score = null;
  } else {
    const num = Number(v);
    if (Number.isNaN(num)) return;
    next.human_score = Math.min(1, Math.max(0, num));
  }
  markDirty(row.id);
  emit('update-row', next);
}

function onCommentChange(row: EvalCaseResult, v: string) {
  markDirty(row.id);
  emit('update-row', { ...row, human_comment: v });
}

function onAnnotate(row: EvalCaseResult) {
  emit('annotate', row);
}

async function copyText(text: string) {
  try {
    await navigator.clipboard.writeText(text);
    $q.notify({ type: 'positive', message: t('ops.common.copied'), timeout: 1500 });
  } catch {
    // Clipboard unavailable.
  }
}
</script>

<style scoped lang="sass">
.eval-result-detail
  display: flex
  flex-direction: column
  gap: var(--nt-space-4)

  &__dl
    margin: 0

    dd
      margin: 0

  &__sec
    display: flex
    flex-direction: column
    gap: var(--nt-space-2)

  &__head
    display: flex
    align-items: center
    justify-content: space-between
    gap: var(--nt-space-2)

  &__title
    margin: 0
    color: var(--nt-text-1)
    font-size: var(--nt-fs-panel)
    font-weight: 600
    line-height: 1.35

    &--danger
      color: var(--nt-danger)
</style>
