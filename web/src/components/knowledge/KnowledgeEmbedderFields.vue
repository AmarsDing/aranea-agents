<template>
  <div class="sys-embed-grid">
    <q-select
      v-model="form.provider"
      class="app-glass-control"
      dense
      outlined
      hide-bottom-space
      :label="t('knowledgeEmbed.provider')"
      :options="providerOptions"
      emit-value
      map-options
    />
    <q-input
      v-model="form.model"
      class="app-glass-control sys-mono-input"
      dense
      outlined
      hide-bottom-space
      :label="t('knowledgeEmbed.model')"
    />
    <q-input
      v-model.number="form.dim"
      class="app-glass-control"
      dense
      outlined
      hide-bottom-space
      type="number"
      min="0"
      :label="t('knowledgeEmbed.dim')"
    />
    <q-input
      v-model="form.base_url"
      class="app-glass-control sys-mono-input"
      dense
      outlined
      hide-bottom-space
      :label="t('knowledgeEmbed.baseUrl')"
      placeholder="https://api.openai.com"
    />
    <q-input
      v-model="form.api_key"
      class="app-glass-control sys-embed-grid__full"
      dense
      outlined
      hide-bottom-space
      :label="t('knowledgeEmbed.apiKey')"
      :type="showApiKey ? 'text' : 'password'"
      :placeholder="hasApiKey ? t('knowledgeEmbed.apiKeyPlaceholderSet') : t('knowledgeEmbed.apiKeyPlaceholderEmpty')"
    >
      <template #append>
        <q-btn
          flat
          dense
          round
          size="sm"
          :icon="showApiKey ? 'visibility_off' : 'visibility'"
          :aria-label="showApiKey ? 'Hide' : 'Show'"
          @click="showApiKey = !showApiKey"
        />
      </template>
    </q-input>
    <div v-if="showStatus" class="sys-embed-grid__full app-actions-bar app-actions-bar--start">
      <AppStatusChip :status="configured ? 'configured' : 'unconfigured'" />
      <slot name="actions" />
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref } from 'vue';
import { useI18n } from 'vue-i18n';
import AppStatusChip from '../common/AppStatusChip.vue';
import {
  KNOWLEDGE_EMBED_PROVIDER_OPTIONS,
  type KnowledgeEmbedFormState,
} from '../../features/knowledge/embedder-constants';

const form = defineModel<KnowledgeEmbedFormState>('form', { required: true });

defineProps<{
  configured?: boolean;
  hasApiKey?: boolean;
  showStatus?: boolean;
}>();

const { t } = useI18n();
const providerOptions = KNOWLEDGE_EMBED_PROVIDER_OPTIONS;
const showApiKey = ref(false);
</script>
