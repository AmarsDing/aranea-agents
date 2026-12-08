<template>
  <AppDialog
    :model-value="open"
    :title="datasetName ? `${t('evaluationPage.uploadCases')} · ${datasetName}` : t('evaluationPage.uploadCases')"
    icon="upload_file"
    size="md"
    persistent
    :loading="loading"
    @update:model-value="$emit('update:open', $event)"
  >
    <div class="eval-upload-form">
      <div class="eval-upload-form__bar">
        <div class="op-form-field__label">
          <span>{{ t('evaluationPage.uploadJsonLabel') }}</span>
          <button type="button" class="app-hint-btn" :aria-label="t('evaluationPage.uploadJsonLabel')">
            <q-icon name="error_outline" size="16px" aria-hidden="true" />
            <q-tooltip anchor="bottom middle" self="top middle" :offset="[0, 8]" max-width="360px">
              {{ t('evaluationPage.uploadHint') }}
            </q-tooltip>
          </button>
        </div>
        <div class="eval-upload-form__tools">
          <input
            ref="fileInput"
            type="file"
            accept=".json,.jsonl,application/json"
            class="eval-upload-form__file-input"
            @change="onFilePick"
          />
          <q-btn
            outline
            dense
            no-caps
            icon="folder_open"
            :label="t('ops.evaluation.uploadFileBtn')"
            @click="fileInput?.click()"
          />
          <q-btn
            flat
            dense
            no-caps
            icon="auto_fix_high"
            :label="t('ops.evaluation.uploadSampleBtn')"
            @click="fillSample"
          />
        </div>
      </div>

      <q-input
        :model-value="text"
        dense
        outlined
        type="textarea"
        rows="10"
        input-class="op-num"
        :placeholder="t('evaluationPage.uploadJsonPlaceholder')"
        :aria-label="t('evaluationPage.uploadJsonLabel')"
        @update:model-value="$emit('update:text', String($event ?? ''))"
      />

      <p v-if="parsed.error" class="op-note op-note--danger" role="alert">
        {{ t('ops.evaluation.uploadInvalidJson', { msg: parsed.error }) }}
      </p>
      <div v-else-if="parsed.items.length > 0" class="eval-upload-form__status" aria-live="polite">
        <span class="op-tag op-tag--ok op-num">
          {{ t('ops.evaluation.uploadPreviewCount', { n: parsed.items.length }) }}
        </span>
      </div>
    </div>

    <template #actions>
      <q-btn flat no-caps :label="t('common.cancel')" @click="$emit('update:open', false)" />
      <q-btn
        color="primary"
        unelevated
        no-caps
        :label="t('evaluationPage.uploadSubmit')"
        :loading="loading"
        :disable="!text?.trim() || Boolean(parsed.error) || parsed.items.length === 0"
        @click="$emit('submit')"
      />
    </template>
  </AppDialog>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import AppDialog from '../common/AppDialog.vue';
import { parseUploadCasesText } from '../../features/evaluation/parseUploadCases';

const SAMPLE_CASES = JSON.stringify(
  [
    {
      input: 'What is the capital of France?',
      expected_output: 'Paris',
      metadata_json: '{"rubric":"Must clearly state Paris."}',
    },
    {
      input: 'Summarize the key risk in one sentence.',
      expected_output: '',
      metadata_json: '{"rubric":"Concise single-sentence risk summary."}',
    },
  ],
  null,
  2,
);

const { t } = useI18n();

const props = defineProps<{ open: boolean; text: string; loading: boolean; datasetName?: string }>();
const emit = defineEmits<{
  'update:open': [value: boolean];
  'update:text': [value: string];
  submit: [];
}>();

const fileInput = ref<HTMLInputElement | null>(null);
const parsed = computed(() => parseUploadCasesText(props.text));

async function onFilePick(evt: Event) {
  const target = evt.target as HTMLInputElement | null;
  const file = target?.files?.[0];
  if (!file) return;
  try {
    const content = await file.text();
    emit('update:text', content);
  } finally {
    if (target) target.value = '';
  }
}

function fillSample() {
  emit('update:text', SAMPLE_CASES);
}
</script>

<style scoped lang="sass">
.eval-upload-form
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)
  width: 100%

  &__bar
    display: flex
    flex-wrap: wrap
    align-items: center
    justify-content: space-between
    gap: var(--nt-space-2)

  &__tools
    display: flex
    align-items: center
    gap: var(--nt-space-2)

  &__file-input
    display: none

  &__status
    display: flex
    align-items: center
    gap: var(--nt-space-2)
</style>
