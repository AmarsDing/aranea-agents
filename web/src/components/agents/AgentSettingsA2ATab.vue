<template>
  <section class="settings-section">
    <div class="section-heading">
      <div class="section-heading__main">
        <div class="section-title">
          <span class="section-title__text">A2A 远程代理</span>
        </div>
        <p class="settings-section__hint">此 Agent 通过 A2A 协议连接外部服务，无需本地 LLM。</p>
      </div>
    </div>
    <div class="q-gutter-y-md">
      <div class="as-form-row">
        <q-input
          v-model.trim="proxyForm.remote_url"
          class="as-field-lg"
          dense
          outlined
          input-class="ar-mono"
          label="远程 URL *"
          hint="远程 A2A 服务地址，须以 http:// 或 https:// 开头"
        />
        <q-input
          v-model.number="proxyForm.timeout_seconds"
          class="as-field-xs"
          dense
          outlined
          type="number"
          min="5"
          label="超时（秒）"
        />
        <q-select
          v-model="proxyForm.auth_type"
          class="as-field-sm"
          dense
          outlined
          emit-value
          map-options
          label="鉴权类型"
          :options="authTypeOptions"
        />
        <q-toggle v-model="proxyForm.enable_streaming" color="primary" label="流式响应" />
      </div>
      <q-input
        v-if="proxyForm.auth_type === 'api_key' || proxyForm.auth_type === 'bearer'"
        v-model="authSecret"
        class="as-field-lg"
        dense
        outlined
        input-class="ar-mono"
        :type="showSecret ? 'text' : 'password'"
        :label="proxyForm.auth_type === 'bearer' ? 'Bearer Token' : 'API Key'"
      >
        <template #append>
          <q-btn
            flat
            dense
            round
            class="pwd-vis-toggle"
            :icon="showSecret ? 'visibility_off' : 'visibility'"
            @click="showSecret = !showSecret"
          />
        </template>
      </q-input>
      <div v-if="proxyForm.auth_type === 'mtls'" class="app-form-field-grid app-form-field-grid--3col">
        <q-input v-model="mtls.cert_file" dense outlined input-class="ar-mono" label="客户端证书路径 (cert_file)" />
        <q-input v-model="mtls.key_file" dense outlined input-class="ar-mono" label="私钥路径 (key_file)" />
        <q-input v-model="mtls.ca_file" dense outlined input-class="ar-mono" label="CA 路径 (ca_file，可选)" />
      </div>
    </div>
    <div class="app-actions-bar app-actions-bar--start q-mt-md">
      <q-btn
        outline
        no-caps
        color="primary"
        icon="cable"
        :label="$t('agentSettings.a2aTestConnection')"
        :loading="testing"
        @click="testConnection"
      />
      <q-btn
        color="primary"
        unelevated
        no-caps
        icon="save"
        :label="$t('agentSettings.a2aSaveConnection')"
        :loading="saving"
        @click="saveProxy"
      />
    </div>
  </section>
</template>

<script setup lang="ts">
import type { A2AProxyConfig } from '../../features/agents/types';
import { useAgentA2AProxyTab } from '../../features/agents/useAgentA2AProxyTab';

const props = defineProps<{
  agentId: string;
  a2aProxy?: A2AProxyConfig;
}>();

const emit = defineEmits<{
  saved: [];
}>();

const { saving, testing, showSecret, authSecret, mtls, authTypeOptions, proxyForm, saveProxy, testConnection } =
  useAgentA2AProxyTab(
    () => props.agentId,
    () => props.a2aProxy,
    () => emit('saved'),
  );
</script>
