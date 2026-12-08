<template>
  <section class="a2a-invoke-shell">
    <header class="a2a-card-head">
      <div class="a2a-card-head__title-row">
        <q-icon name="send" size="16px" color="primary" aria-hidden="true" />
        <h2 class="a2a-card-head__title">{{ t('connect.a2a.invokeTitle') }}</h2>
        <button type="button" class="app-hint-btn" :aria-label="t('connect.a2a.invokeTitle')">
          <q-icon name="error_outline" size="15px" aria-hidden="true" />
          <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="360px">
            {{ t('connect.a2a.invokeHint') }}
          </q-tooltip>
        </button>
      </div>
      <div class="a2a-card-head__actions">
        <q-btn
          flat
          dense
          no-caps
          size="sm"
          icon="data_object"
          :label="t('connect.a2a.invokeSamplePayload')"
          @click="fillSample"
        />
        <q-btn
          flat
          dense
          no-caps
          size="sm"
          icon="auto_fix_high"
          :label="t('connect.a2a.invokeFormatJson')"
          @click="formatPayload"
        />
        <q-btn
          color="primary"
          unelevated
          dense
          no-caps
          icon="send"
          :label="t('connect.a2a.invokeSubmit')"
          :loading="loading"
          @click="$emit('invoke')"
        />
      </div>
    </header>

    <div class="a2a-invoke-grid">
      <div class="a2a-field">
        <div class="a2a-field__label-row">
          <span class="a2a-field__label">{{ t('connect.a2a.invokeCallee') }} *</span>
        </div>
        <q-select
          v-if="agentOptions.length"
          v-model="calleeAgentId"
          dense
          outlined
          emit-value
          map-options
          use-input
          input-debounce="0"
          clearable
          :options="filteredAgentOptions"
          class="app-glass-control"
          @filter="onFilterAgent"
          @new-value="onNewAgentValue"
        >
          <template #no-option>
            <q-item dense>
              <q-item-section class="cx-inspect__empty">输入 Agent ID 后回车确认</q-item-section>
            </q-item>
          </template>
        </q-select>
        <q-input
          v-else
          v-model="calleeAgentId"
          dense
          outlined
          placeholder="输入目标 Agent ID"
          class="app-glass-control cx-num"
        />
      </div>

      <div class="a2a-field">
        <div class="a2a-field__label-row">
          <span class="a2a-field__label">{{ t('connect.a2a.invokeCapability') }} *</span>
        </div>
        <q-select
          v-if="capabilityOptions.length"
          v-model="capability"
          dense
          outlined
          emit-value
          map-options
          use-input
          input-debounce="0"
          clearable
          :options="filteredCapabilityOptions"
          class="app-glass-control cx-num"
          @filter="onFilterCapability"
          @new-value="onNewCapabilityValue"
        >
          <template #no-option>
            <q-item dense>
              <q-item-section class="cx-inspect__empty">输入能力名称后回车确认</q-item-section>
            </q-item>
          </template>
        </q-select>
        <q-input
          v-else
          v-model="capability"
          dense
          outlined
          placeholder="输入能力名称"
          class="app-glass-control cx-num"
        />
      </div>

      <div class="a2a-field">
        <div class="a2a-field__label-row">
          <span class="a2a-field__label">{{ t('connect.a2a.invokeWorkspace') }}</span>
          <button type="button" class="app-hint-btn" :aria-label="t('connect.a2a.invokeWorkspace')">
            <q-icon name="error_outline" size="15px" aria-hidden="true" />
            <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="320px">
              {{ t('connect.a2a.invokeWorkspaceHelp') }}
            </q-tooltip>
          </button>
        </div>
        <q-input v-model="workspace" dense outlined placeholder="默认当前工作区" class="app-glass-control cx-num" />
      </div>

      <div class="a2a-field">
        <div class="a2a-field__label-row">
          <span class="a2a-field__label">{{ t('connect.a2a.invokeTimeout') }}</span>
        </div>
        <q-input
          v-model.number="timeoutSeconds"
          dense
          outlined
          type="number"
          min="1"
          max="300"
          class="app-glass-control cx-num"
        />
      </div>

      <div class="a2a-field a2a-field--full">
        <div class="a2a-field__label-row">
          <span class="a2a-field__label">{{ t('connect.a2a.invokePayload') }}</span>
          <button type="button" class="app-hint-btn" :aria-label="t('connect.a2a.invokePayload')">
            <q-icon name="error_outline" size="15px" aria-hidden="true" />
            <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="300px">
              {{ t('connect.a2a.invokePayloadHelp') }}
            </q-tooltip>
          </button>
        </div>
        <q-input v-model="payloadJson" dense outlined type="textarea" rows="5" class="app-glass-control cx-num" />
      </div>
    </div>

    <div v-if="result" class="a2a-invoke-result">
      <div class="a2a-invoke-result__meta">
        <AppStatusChip :status="result.status" />
        <span class="a2a-invoke-result__id cx-num">ID: {{ result.invoke_id }}</span>
        <span class="a2a-invoke-result__status cx-num">{{ result.duration_ms }} ms</span>
      </div>
      <JsonCodeViewer :text="result.result_json || result.error_message" :show-toolbar="true" scroll-height="260px" />
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useQuasar } from 'quasar';
import { useI18n } from 'vue-i18n';
import AppStatusChip from '../common/AppStatusChip.vue';
import JsonCodeViewer from '../common/JsonCodeViewer.vue';
import type { A2AAgentCard, A2AInvokeResult } from '../../features/a2a/types';

const props = defineProps<{
  loading: boolean;
  result: A2AInvokeResult | null;
  discoveredAgents?: A2AAgentCard[];
}>();

const calleeAgentId = defineModel<string>('calleeAgentId', { default: '' });
const capability = defineModel<string>('capability', { default: '' });
const payloadJson = defineModel<string>('payloadJson', { default: '{}' });
const timeoutSeconds = defineModel<number>('timeoutSeconds', { default: 30 });
const workspace = defineModel<string>('workspace', { default: '' });

defineEmits<{ invoke: [] }>();

const { t } = useI18n();
const $q = useQuasar();

watch(calleeAgentId, (v, old) => {
  if (v == null) {
    calleeAgentId.value = '';
    return;
  }
  if (v && v !== old) {
    const agent = (props.discoveredAgents ?? []).find((a) => a.agent_id === v);
    if (agent) {
      if (agent.workspace && !workspace.value) workspace.value = agent.workspace;
      const validCap = agent.capabilities.some((c) => c.name === capability.value);
      if (!validCap) {
        capability.value = agent.capabilities[0]?.name ?? '';
      }
    }
  }
});
watch(capability, (v) => {
  if (v == null) capability.value = '';
});

const agentOptions = computed(() =>
  (props.discoveredAgents ?? [])
    .filter((a) => a.enabled)
    .map((a) => ({
      label: `${a.display_name || a.agent_id} (${a.agent_id})`,
      value: a.agent_id,
    })),
);

const capabilityOptions = computed(() => {
  const agent = (props.discoveredAgents ?? []).find((a) => a.agent_id === calleeAgentId.value);
  if (!agent) return [];
  return agent.capabilities.map((c) => ({ label: c.name, value: c.name }));
});

const filteredAgentOptions = ref(agentOptions.value);
const filteredCapabilityOptions = ref(capabilityOptions.value);

function onFilterAgent(val: string, update: (fn: () => void) => void) {
  update(() => {
    const needle = val.toLowerCase();
    filteredAgentOptions.value = agentOptions.value.filter(
      (o) => o.label.toLowerCase().includes(needle) || o.value.toLowerCase().includes(needle),
    );
  });
}

function onNewAgentValue(val: string, done: (item?: string, mode?: 'add' | 'toggle' | 'add-unique') => void) {
  done(val, 'add-unique');
}

function onFilterCapability(val: string, update: (fn: () => void) => void) {
  update(() => {
    const needle = val.toLowerCase();
    filteredCapabilityOptions.value = capabilityOptions.value.filter(
      (o) => o.label.toLowerCase().includes(needle) || o.value.toLowerCase().includes(needle),
    );
  });
}

function onNewCapabilityValue(val: string, done: (item?: string, mode?: 'add' | 'toggle' | 'add-unique') => void) {
  done(val, 'add-unique');
}

function fillSample() {
  payloadJson.value = JSON.stringify({ message: '你好，请简短介绍一下你的能力' }, null, 2);
}

function formatPayload() {
  const raw = (payloadJson.value ?? '').trim() || '{}';
  try {
    payloadJson.value = JSON.stringify(JSON.parse(raw), null, 2);
  } catch {
    $q.notify({ type: 'warning', message: 'JSON 格式无效，无法格式化' });
  }
}

watch(agentOptions, (opts) => {
  filteredAgentOptions.value = opts;
});
watch(capabilityOptions, (opts) => {
  filteredCapabilityOptions.value = opts;
});
</script>
