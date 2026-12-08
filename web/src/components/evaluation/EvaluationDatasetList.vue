<template>
  <section class="op-panel evaluation-dataset-list" :aria-label="t('ops.evaluation.datasetListTitle')">
    <header class="op-panel__head">
      <h2 class="op-panel__title">
        {{ t('ops.evaluation.datasetListTitle') }}
        <span class="op-panel__count op-num">{{ datasets.length }}</span>
      </h2>
    </header>

    <div v-if="error" class="op-note op-note--danger" role="alert">
      {{ error }}
    </div>
    <p v-else-if="!loading && !datasets.length" class="op-empty">
      {{ t('ops.evaluation.noDatasets') }}
    </p>
    <ul v-else-if="datasets.length" class="op-list">
      <li v-for="ds in datasets" :key="ds.id">
        <button
          type="button"
          class="op-row eval-ds-item"
          :class="{ 'eval-ds-item--active': selectedId === ds.id }"
          :aria-pressed="selectedId === ds.id"
          @click="$emit('select', ds.id)"
        >
          <span class="op-row__main">
            <span class="op-row__title" :title="ds.name">{{ ds.name }}</span>
            <span class="op-row__sub op-num">{{ ds.case_count }} {{ t('ops.evaluation.caseCountUnit') }}</span>
          </span>
        </button>
      </li>
    </ul>
  </section>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n';
import type { EvalDataset } from '../../features/evaluation/types';

const { t } = useI18n();

defineProps<{
  datasets: EvalDataset[];
  selectedId: string;
  loading?: boolean;
  /** 数据集列表加载失败：置位后不得再渲染空态（五态契约：失败与空数据互斥）。 */
  error?: string;
}>();

defineEmits<{
  select: [id: string];
}>();
</script>

<style scoped lang="sass">
.eval-ds-item--active
  background: var(--nt-accent-soft)
  border-color: var(--nt-accent-border)

  .op-row__title
    color: var(--nt-text-0)
    font-weight: 600
</style>
