<template>
  <div class="sys-wr-grid">
    <q-select
      v-model="form.provider"
      class="app-glass-control"
      dense
      outlined
      hide-bottom-space
      :label="t('settingsPage.webResearch.provider')"
      :options="providerOptions"
      emit-value
      map-options
    />
    <q-select
      v-model="form.search_depth"
      class="app-glass-control"
      dense
      outlined
      hide-bottom-space
      :label="t('settingsPage.webResearch.searchDepth')"
      :options="depthOptions"
      emit-value
      map-options
      :disable="form.provider !== 'tavily'"
    />
    <q-input
      v-model="form.api_key"
      class="app-glass-control sys-wr-grid__apikey"
      dense
      outlined
      hide-bottom-space
      :label="apiKeyLabel"
      :type="showApiKey ? 'text' : 'password'"
      :placeholder="hasApiKey ? t('settingsPage.webResearch.apiKeySet') : t('settingsPage.webResearch.apiKeyEmpty')"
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

    <q-input
      v-model.number="form.max_results"
      class="app-glass-control"
      dense
      outlined
      hide-bottom-space
      type="number"
      min="1"
      max="20"
      :label="t('settingsPage.webResearch.maxResults')"
      :rules="[(v) => (Number.isInteger(Number(v)) && Number(v) >= 1 && Number(v) <= 20) || '1–20']"
    />
    <q-input
      v-model.number="form.fetch_top"
      class="app-glass-control"
      dense
      outlined
      hide-bottom-space
      type="number"
      min="1"
      max="20"
      :label="t('settingsPage.webResearch.fetchTop')"
      :rules="[(v) => (Number.isInteger(Number(v)) && Number(v) >= 1 && Number(v) <= 20) || '1–20']"
    />
    <q-input
      v-model.number="form.timeout_sec"
      class="app-glass-control"
      dense
      outlined
      hide-bottom-space
      type="number"
      min="5"
      max="120"
      :label="t('settingsPage.webResearch.timeoutSec')"
      :rules="[(v) => (Number.isInteger(Number(v)) && Number(v) >= 5 && Number(v) <= 120) || '5–120']"
    />
    <q-input
      v-model="form.http_proxy"
      class="app-glass-control sys-wr-grid__proxy sys-mono-input"
      dense
      outlined
      hide-bottom-space
      :label="t('settingsPage.webResearch.httpProxy')"
      placeholder="http://127.0.0.1:7890"
    >
      <template #append>
        <button type="button" class="app-hint-btn" :aria-label="t('settingsPage.helpAria')">
          <q-icon name="error_outline" size="15px" aria-hidden="true" />
          <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="320px">
            {{ t('settingsPage.webResearch.httpProxyHint') }}
          </q-tooltip>
        </button>
      </template>
    </q-input>

    <div v-if="showStatus" class="sys-wr-grid__footer app-actions-bar app-actions-bar--start">
      <AppStatusChip :status="configured ? 'configured' : 'unconfigured'" />
      <q-btn
        outline
        dense
        no-caps
        color="primary"
        icon="science"
        :label="t('settingsPage.webResearch.testConnection')"
        :loading="testing"
        :disable="testing"
        @click="$emit('test')"
      />
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import AppStatusChip from '../common/AppStatusChip.vue';
import {
  WEB_RESEARCH_DEPTH_OPTIONS,
  WEB_RESEARCH_PROVIDER_OPTIONS,
  type WebResearchFormState,
} from '../../features/system-settings/web-research';

const form = defineModel<WebResearchFormState>('form', { required: true });

defineProps<{
  configured?: boolean;
  hasApiKey?: boolean;
  showStatus?: boolean;
  testing?: boolean;
}>();

defineEmits<{
  test: [];
}>();

const { t } = useI18n();
const providerOptions = WEB_RESEARCH_PROVIDER_OPTIONS;
const depthOptions = WEB_RESEARCH_DEPTH_OPTIONS;
const showApiKey = ref(false);

const apiKeyLabel = computed(() =>
  form.value.provider === 'deepseek'
    ? t('settingsPage.webResearch.deepseekApiKey')
    : form.value.provider === 'serpapi'
      ? t('settingsPage.webResearch.serpApiKey')
      : t('settingsPage.webResearch.tavilyApiKey'),
);
</script>
