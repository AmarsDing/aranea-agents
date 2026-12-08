<template>
  <q-banner v-if="error" rounded class="app-page-error-banner" role="alert">
    A2A 运行配置加载失败：{{ error }}
    <template #action>
      <q-btn flat dense no-caps :label="t('shell.common.retry')" @click="emit('retry')" />
    </template>
  </q-banner>

  <section v-else-if="config" class="a2a-endpoint-strip" :aria-label="t('connect.a2a.endpointLabel')">
    <div class="a2a-endpoint-strip__lead">
      <span class="a2a-endpoint-strip__icon" aria-hidden="true">
        <q-icon name="hub" size="16px" />
      </span>
      <span class="a2a-endpoint-strip__label">{{ t('connect.a2a.endpointLabel') }}</span>
      <button type="button" class="app-hint-btn" :aria-label="t('connect.a2a.endpointLabel')">
        <q-icon name="error_outline" size="15px" aria-hidden="true" />
        <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="360px">
          {{ t('connect.a2a.endpointHelp') }}
        </q-tooltip>
      </button>
    </div>

    <div class="a2a-endpoint-strip__url-box">
      <code class="a2a-endpoint-strip__url cx-num" :title="config.public_base_url || ''">
        {{ config.public_base_url || '—' }}
      </code>
      <q-btn
        v-if="config.public_base_url"
        flat
        dense
        round
        size="sm"
        :icon="copied ? 'check' : 'content_copy'"
        :color="copied ? 'positive' : undefined"
        :aria-label="t('connect.common.copy')"
        @click="copyUrl"
      >
        <q-tooltip>{{ copied ? t('connect.common.copied') : t('connect.common.copy') }}</q-tooltip>
      </q-btn>
    </div>

    <div class="a2a-endpoint-strip__meta">
      <span class="a2a-endpoint-strip__source">
        {{ sourceLabel }}
      </span>
      <q-btn
        flat
        dense
        no-caps
        size="sm"
        icon="tune"
        class="a2a-endpoint-strip__settings-btn"
        :label="t('connect.a2a.endpointConfigure')"
        to="/settings"
      />
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue';
import { copyToClipboard, useQuasar } from 'quasar';
import { useI18n } from 'vue-i18n';
import type { A2ARuntimeConfig } from '../../features/a2a/types';

const props = defineProps<{
  config: A2ARuntimeConfig | null;
  /** 配置探测失败信息；非空时显示可重试错误，而不是静默隐藏横幅。 */
  error?: string;
}>();

const emit = defineEmits<{ retry: [] }>();
const { t } = useI18n();
const $q = useQuasar();
const copied = ref(false);

const sourceLabel = computed(() => {
  const s = props.config?.public_base_url_source;
  if (!s) return t('a2aSource.unconfigured');
  if (s === 'env') return t('a2aSource.environment');
  if (s === 'db') return t('menu.settings');
  if (s === 'config') return t('a2aSource.configFile');
  if (s === 'derived') return t('a2aSource.developmentDefault');
  return s;
});

async function copyUrl() {
  const url = props.config?.public_base_url?.trim();
  if (!url) return;
  try {
    await copyToClipboard(url);
    copied.value = true;
    $q.notify({ type: 'positive', message: t('connect.common.copied'), timeout: 1500 });
    window.setTimeout(() => {
      copied.value = false;
    }, 1800);
  } catch {
    $q.notify({ type: 'negative', message: '复制失败' });
  }
}
</script>
