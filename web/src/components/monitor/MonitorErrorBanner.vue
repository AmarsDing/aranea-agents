<template>
  <q-banner rounded role="alert" class="app-error-banner monitor-error-banner q-mb-md">
    {{ message }}
    <template #action>
      <q-btn
        flat
        dense
        :label="actionLabel || t('ops.common.retry')"
        class="app-error-banner__action monitor-error-banner__action"
        @click="$emit('retry')"
      />
    </template>
  </q-banner>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n';

const { t } = useI18n();
withDefaults(defineProps<{ message: string; actionLabel?: string }>(), {
  actionLabel: '',
});
defineEmits<{ retry: [] }>();
</script>
