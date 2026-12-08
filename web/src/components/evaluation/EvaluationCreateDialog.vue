<template>
  <AppDialog
    :model-value="open"
    :title="resolvedTitle"
    size="sm"
    position="standard"
    persistent
    :loading="loading"
    @update:model-value="$emit('update:open', $event)"
  >
    <div class="eval-form-stack">
      <q-input
        :model-value="name"
        dense
        outlined
        :label="t('ops.evaluation.nameLabel')"
        :rules="[(val) => !!val?.trim() || t('ops.evaluation.nameRequired')]"
        @update:model-value="$emit('update:name', String($event ?? ''))"
      />
      <q-input
        :model-value="description"
        dense
        outlined
        type="textarea"
        :label="t('ops.evaluation.descLabel')"
        autogrow
        @update:model-value="$emit('update:description', String($event ?? ''))"
      />
    </div>
    <template #actions>
      <q-btn flat no-caps :label="t('ops.evaluation.cancelBtn')" @click="$emit('update:open', false)" />
      <q-btn
        color="primary"
        unelevated
        no-caps
        :label="resolvedSubmitLabel"
        :loading="loading"
        :disable="!name?.trim()"
        @click="$emit('submit')"
      />
    </template>
  </AppDialog>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import AppDialog from '../../components/common/AppDialog.vue';

const { t } = useI18n();

const props = defineProps<{
  open: boolean;
  name: string;
  description: string;
  loading: boolean;
  title?: string;
  submitLabel?: string;
}>();

defineEmits<{
  'update:open': [value: boolean];
  'update:name': [value: string];
  'update:description': [value: string];
  submit: [];
}>();

const resolvedTitle = computed(() => props.title || t('ops.evaluation.createDatasetTitle'));
const resolvedSubmitLabel = computed(() => props.submitLabel || t('ops.evaluation.createBtn'));
</script>

<style scoped lang="sass">
.eval-form-stack
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)
  width: 100%
</style>
