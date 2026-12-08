<template>
  <section class="a2a-invoke-shell">
    <header class="a2a-card-head">
      <div class="a2a-card-head__title-row">
        <q-icon name="verified_user" size="16px" color="primary" aria-hidden="true" />
        <h2 class="a2a-card-head__title">{{ t('a2a.federation.invokeTitle') }}</h2>
        <button type="button" class="app-hint-btn" :aria-label="t('a2a.federation.invokeTitle')">
          <q-icon name="error_outline" size="15px" aria-hidden="true" />
          <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="380px">
            {{ t('connect.a2a.invokeFedHint') }}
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
          :label="t('a2a.federation.invokeSubmit')"
          :loading="loading"
          @click="emit('invoke')"
        />
      </div>
    </header>

    <div class="a2a-invoke-grid">
      <div class="a2a-field">
        <div class="a2a-field__label-row">
          <span class="a2a-field__label">{{ t('a2a.federation.invokeOrg') }} *</span>
        </div>
        <q-select
          v-model="orgId"
          dense
          outlined
          emit-value
          map-options
          :options="orgOptions"
          class="app-glass-control"
        />
      </div>

      <div class="a2a-field">
        <div class="a2a-field__label-row">
          <span class="a2a-field__label">{{ t('a2a.federation.invokeAgent') }} *</span>
        </div>
        <q-select
          v-model="agentId"
          dense
          outlined
          emit-value
          map-options
          :options="agentOptions"
          class="app-glass-control"
        />
      </div>

      <div class="a2a-field">
        <div class="a2a-field__label-row">
          <span class="a2a-field__label">{{ t('a2a.federation.invokeCapability') }} *</span>
        </div>
        <q-select
          v-model="capability"
          dense
          outlined
          emit-value
          map-options
          :options="capabilityOptions"
          class="app-glass-control cx-num"
        />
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
              {{ t('a2a.federation.invokePayloadHint') }}
            </q-tooltip>
          </button>
        </div>
        <q-input v-model="payloadJson" dense outlined type="textarea" rows="5" class="app-glass-control cx-num" />
      </div>
    </div>

    <div v-if="result" class="a2a-invoke-result">
      <div class="a2a-invoke-result__meta">
        <AppStatusChip :status="result.status" />
        <span class="a2a-invoke-result__id cx-num">{{ t('a2a.federation.invokeAuditId') }}: {{ result.audit_id }}</span>
        <span class="a2a-invoke-result__status cx-num">{{ result.latency_ms }} ms</span>
      </div>
      <JsonCodeViewer :text="result.result_json || result.error_message" :show-toolbar="true" scroll-height="260px" />
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, watch } from 'vue';
import { useQuasar } from 'quasar';
import { useI18n } from 'vue-i18n';
import AppStatusChip from '../../common/AppStatusChip.vue';
import JsonCodeViewer from '../../common/JsonCodeViewer.vue';
import type { FederatedInvokeResult, FederationAgentEntry } from '../../../features/a2a/federationTypes';

const props = defineProps<{
  entries: FederationAgentEntry[];
  loading: boolean;
  result: FederatedInvokeResult | null;
}>();

const emit = defineEmits<{ invoke: [] }>();

const orgId = defineModel<string>('orgId', { default: '' });
const agentId = defineModel<string>('agentId', { default: '' });
const capability = defineModel<string>('capability', { default: '' });
const payloadJson = defineModel<string>('payloadJson', { default: '{}' });
const timeoutSeconds = defineModel<number>('timeoutSeconds', { default: 30 });

const { t } = useI18n();
const $q = useQuasar();

const orgOptions = computed(() => {
  const seen = new Map<string, string>();
  for (const e of props.entries) {
    if (!seen.has(e.org.id)) seen.set(e.org.id, e.org.name || e.org.domain);
  }
  return [...seen.entries()].map(([value, label]) => ({ label, value }));
});

const agentOptions = computed(() =>
  props.entries
    .filter((e) => e.org.id === orgId.value)
    .map((e) => ({
      label: `${e.card.display_name || e.card.agent_id} (${e.remote_agent.id})`,
      value: e.remote_agent.id,
    })),
);

const capabilityOptions = computed(() => {
  const entry = props.entries.find((e) => e.org.id === orgId.value && e.remote_agent.id === agentId.value);
  return (entry?.card.capabilities ?? []).map((c) => ({ label: c.name, value: c.name }));
});

watch(orgId, (nextOrg, prevOrg) => {
  if (nextOrg === prevOrg) return;
  const stillValid = props.entries.some((e) => e.org.id === nextOrg && e.remote_agent.id === agentId.value);
  if (!stillValid) {
    agentId.value = '';
    capability.value = '';
  }
});

watch(agentId, (nextAgent, prevAgent) => {
  if (nextAgent === prevAgent) return;
  const entry = props.entries.find((e) => e.org.id === orgId.value && e.remote_agent.id === nextAgent);
  const validCap = entry?.card.capabilities.some((c) => c.name === capability.value);
  if (!validCap) {
    capability.value = entry?.card.capabilities[0]?.name ?? '';
  }
});

function fillSample() {
  payloadJson.value = JSON.stringify({ message: t('connect.a2a.invokeSampleText') }, null, 2);
}

function formatPayload() {
  const raw = (payloadJson.value ?? '').trim() || '{}';
  try {
    payloadJson.value = JSON.stringify(JSON.parse(raw), null, 2);
  } catch {
    $q.notify({ type: 'warning', message: t('connect.a2a.invokeInvalidJsonFormat') });
  }
}
</script>
