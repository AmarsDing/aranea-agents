<template>
  <AppDialog
    :model-value="open"
    :title="t('evaluationPage.casesTitle')"
    size="lg"
    persistent
    @update:model-value="$emit('update:open', $event)"
  >
    <div class="eval-cases-bar">
      <q-input
        v-model="search"
        class="eval-cases-bar__search"
        dense
        outlined
        clearable
        :placeholder="t('ops.common.search')"
        :aria-label="t('ops.common.search')"
      >
        <template #prepend>
          <q-icon name="search" size="18px" />
        </template>
      </q-input>
      <span class="op-panel__meta op-num">
        {{ t('ops.evaluation.casesTotal', { n: filteredRows.length }) }}
      </span>
      <q-btn
        color="primary"
        unelevated
        dense
        no-caps
        icon="add"
        :label="t('evaluationPage.uploadCases')"
        @click="$emit('add-case')"
      />
    </div>

    <AppStatePanel
      v-if="!loading && filteredRows.length === 0"
      variant="empty"
      dense
      icon="playlist_add"
      :title="t('evaluationPage.casesTitle')"
      :action-label="search.trim() ? t('ops.common.reset') : t('evaluationPage.uploadCases')"
      @action="search.trim() ? (search = '') : $emit('add-case')"
    />

    <AppRegistryTable
      v-else
      :shell="false"
      :data-shell="true"
      :rows="filteredRows"
      :columns="columns"
      row-key="id"
      :loading="loading"
      hide-pagination
      :pagination="{ rowsPerPage: 0 }"
    >
      <template #body-cell-input="slotProps">
        <q-td :props="slotProps">
          <span class="app-registry-cell-sub ellipsis" :title="slotProps.row.input">{{ slotProps.row.input }}</span>
        </q-td>
      </template>
      <template #body-cell-expected_output="slotProps">
        <q-td :props="slotProps">
          <span class="app-registry-cell-sub ellipsis" :title="slotProps.row.expected_output">{{
            slotProps.row.expected_output || t('ops.common.none')
          }}</span>
        </q-td>
      </template>
      <template #body-cell-actions="slotProps">
        <q-td :props="slotProps">
          <div class="app-registry-cell-actions">
            <q-btn
              flat
              dense
              round
              icon="edit"
              color="primary"
              :aria-label="t('evaluationPage.caseEdit')"
              @click="$emit('edit', slotProps.row)"
            />
            <q-btn
              flat
              dense
              round
              icon="delete"
              color="negative"
              :aria-label="t('evaluationPage.caseDelete')"
              @click="$emit('remove', slotProps.row)"
            />
          </div>
        </q-td>
      </template>
    </AppRegistryTable>

    <div v-if="editId" class="eval-case-editor">
      <q-input
        :model-value="editInput"
        dense
        outlined
        type="textarea"
        autogrow
        :label="t('evaluationPage.caseInput')"
        @update:model-value="$emit('update:editInput', String($event ?? ''))"
      />
      <q-input
        :model-value="editExpected"
        dense
        outlined
        type="textarea"
        autogrow
        :label="t('evaluationPage.caseExpected')"
        @update:model-value="$emit('update:editExpected', String($event ?? ''))"
      />
      <div class="op-form-field">
        <span class="op-form-field__label">
          {{ t('ops.evaluation.metadataLabel') }}
        </span>
        <q-input
          :model-value="editMetadata"
          dense
          outlined
          type="textarea"
          autogrow
          input-class="op-num"
          placeholder='{"rubric": "..."}'
          @update:model-value="$emit('update:editMetadata', String($event ?? ''))"
        />
        <p v-if="metadataError" class="op-note op-note--danger" role="alert">
          {{ metadataError }}
        </p>
      </div>
      <div class="app-actions-bar app-actions-bar--end">
        <q-btn flat no-caps :label="t('evaluationPage.caseEditCancel')" @click="$emit('cancel-edit')" />
        <q-btn
          color="primary"
          unelevated
          no-caps
          :label="t('evaluationPage.caseSave')"
          :loading="saving"
          :disable="!editInput.trim() || Boolean(metadataError)"
          @click="$emit('save')"
        />
      </div>
    </div>

    <template #actions>
      <q-btn flat no-caps :label="t('evaluationPage.casesClose')" @click="$emit('update:open', false)" />
    </template>
  </AppDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import type { QTableColumn } from 'quasar';
import AppDialog from '../common/AppDialog.vue';
import AppStatePanel from '../common/AppStatePanel.vue';
import AppRegistryTable from '../layout/AppRegistryTable.vue';
import type { EvalCase } from '../../features/evaluation/types';

const { t } = useI18n();

const props = withDefaults(
  defineProps<{
    open: boolean;
    rows: EvalCase[];
    columns: QTableColumn<EvalCase>[];
    loading: boolean;
    saving: boolean;
    editId: string;
    editInput: string;
    editExpected: string;
    editMetadata?: string;
  }>(),
  { editMetadata: '' },
);

defineEmits<{
  'update:open': [value: boolean];
  'update:editInput': [value: string];
  'update:editExpected': [value: string];
  'update:editMetadata': [value: string];
  edit: [row: EvalCase];
  remove: [row: EvalCase];
  'add-case': [];
  save: [];
  'cancel-edit': [];
}>();

const search = ref('');

watch(
  () => props.open,
  (isOpen) => {
    if (!isOpen) search.value = '';
  },
);

const filteredRows = computed(() => {
  const q = search.value.trim().toLowerCase();
  if (!q) return props.rows;
  return props.rows.filter(
    (r) =>
      r.input.toLowerCase().includes(q) ||
      (r.expected_output ?? '').toLowerCase().includes(q) ||
      (r.metadata_json ?? '').toLowerCase().includes(q),
  );
});

const metadataError = computed(() => {
  const raw = (props.editMetadata ?? '').trim();
  if (!raw) return '';
  try {
    const parsed: unknown = JSON.parse(raw);
    if (parsed === null || typeof parsed !== 'object' || Array.isArray(parsed)) {
      return t('ops.evaluation.metadataInvalid');
    }
    return '';
  } catch {
    return t('ops.evaluation.metadataInvalid');
  }
});
</script>

<style scoped lang="sass">
.eval-cases-bar
  display: flex
  flex-wrap: nowrap
  align-items: center
  gap: var(--nt-space-2)
  margin-bottom: var(--nt-space-3)

  &__search
    flex: 1 1 auto
    min-width: 0

.eval-case-editor
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)
  margin-top: var(--nt-space-4)
  padding-top: var(--nt-space-3)
  border-top: 1px solid var(--nt-border-1)
  width: 100%
</style>
