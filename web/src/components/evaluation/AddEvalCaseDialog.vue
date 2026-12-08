<template>
  <AppDialog
    :model-value="open"
    :title="t('evaluationPage.addCaseTitle')"
    size="md"
    persistent
    :loading="submitting"
    @update:model-value="$emit('update:open', $event)"
  >
    <div class="add-eval-case-form">
      <div class="op-form-grid-2">
        <div class="op-form-field">
          <q-btn-toggle
            :model-value="mode"
            dense
            no-caps
            unelevated
            toggle-color="primary"
            :options="[
              { label: t('evaluationPage.addCaseModeExisting'), value: 'existing', disable: !datasetOptions.length },
              { label: t('evaluationPage.addCaseModeNew'), value: 'new' },
            ]"
            @update:model-value="$emit('update:mode', $event)"
          />
        </div>
        <div class="op-form-field">
          <q-select
            v-if="mode === 'existing'"
            :model-value="datasetId"
            dense
            outlined
            emit-value
            map-options
            :options="datasetOptions"
            :loading="datasetsLoading"
            :label="t('evaluationPage.addCaseDatasetExisting')"
            @update:model-value="$emit('update:datasetId', String($event ?? ''))"
          />
          <q-input
            v-else
            :model-value="newDatasetName"
            dense
            outlined
            :label="t('evaluationPage.addCaseDatasetNew')"
            @update:model-value="$emit('update:newDatasetName', String($event ?? ''))"
          />
        </div>
      </div>

      <div class="op-form-field">
        <span class="op-form-field__label">{{ t('evaluationPage.addCaseInput') }}</span>
        <q-input
          :model-value="input"
          dense
          outlined
          type="textarea"
          rows="4"
          :aria-label="t('evaluationPage.addCaseInput')"
          @update:model-value="$emit('update:input', String($event ?? ''))"
        />
      </div>

      <div class="op-form-field">
        <span class="op-form-field__label">
          {{ t('evaluationPage.addCaseExpected') }}
          <button type="button" class="app-hint-btn" :aria-label="t('evaluationPage.addCaseExpected')">
            <q-icon name="error_outline" size="16px" aria-hidden="true" />
            <q-tooltip anchor="bottom middle" self="top middle" :offset="[0, 8]" max-width="340px">
              {{ t('evaluationPage.addCaseExpectedHint') }}
            </q-tooltip>
          </button>
        </span>
        <q-input
          :model-value="expectedOutput"
          dense
          outlined
          type="textarea"
          rows="5"
          :aria-label="t('evaluationPage.addCaseExpected')"
          @update:model-value="$emit('update:expectedOutput', String($event ?? ''))"
        />
      </div>

      <div class="op-form-field">
        <span class="op-form-field__label">
          {{ t('evaluationPage.addCaseRubric') }}
          <button type="button" class="app-hint-btn" :aria-label="t('evaluationPage.addCaseRubric')">
            <q-icon name="error_outline" size="16px" aria-hidden="true" />
            <q-tooltip anchor="bottom middle" self="top middle" :offset="[0, 8]" max-width="340px">
              {{ t('evaluationPage.addCaseRubricHint') }}
            </q-tooltip>
          </button>
        </span>
        <q-input
          :model-value="rubric"
          dense
          outlined
          type="textarea"
          rows="3"
          :aria-label="t('evaluationPage.addCaseRubric')"
          @update:model-value="$emit('update:rubric', String($event ?? ''))"
        />
      </div>
    </div>

    <template #actions>
      <q-btn flat no-caps :label="t('common.cancel')" @click="$emit('update:open', false)" />
      <q-btn
        color="primary"
        unelevated
        no-caps
        :label="t('evaluationPage.addCaseSubmit')"
        :loading="submitting"
        :disable="!input?.trim()"
        @click="$emit('submit')"
      />
    </template>
  </AppDialog>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n';
import AppDialog from '../../components/common/AppDialog.vue';

const { t } = useI18n();

defineProps<{
  open: boolean;
  mode: 'existing' | 'new';
  datasetId: string;
  datasetOptions: { label: string; value: string }[];
  datasetsLoading: boolean;
  newDatasetName: string;
  input: string;
  expectedOutput: string;
  rubric: string;
  submitting: boolean;
}>();

defineEmits<{
  'update:open': [value: boolean];
  'update:mode': [value: 'existing' | 'new'];
  'update:datasetId': [value: string];
  'update:newDatasetName': [value: string];
  'update:input': [value: string];
  'update:expectedOutput': [value: string];
  'update:rubric': [value: string];
  submit: [];
}>();
</script>

<style scoped lang="sass">
.add-eval-case-form
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)
  width: 100%
</style>
