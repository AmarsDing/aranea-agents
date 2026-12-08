<template>
  <!-- API 网关弹框 -->
  <AppDialog
    v-model="gatewayOpen"
    position="standard"
    size="lg"
    icon="router"
    :title="t('connect.models.gatewayDialogTitle')"
  >
    <div class="gw-dlg">
      <div class="gw-dlg__metrics">
        <div class="gw-dlg__metric">
          <span class="gw-dlg__metric-label">{{ t('cap.extensionsHub.modelsCount') }}</span>
          <strong class="gw-dlg__metric-val cx-num">{{ overview?.gateway.models.length ?? '—' }}</strong>
        </div>
        <div class="gw-dlg__metric">
          <span class="gw-dlg__metric-label">{{ t('cap.extensionsHub.gatewayRequests') }}</span>
          <strong class="gw-dlg__metric-val cx-num">{{ overview?.gateway.recent_requests ?? '—' }}</strong>
        </div>
        <div class="gw-dlg__metric">
          <span class="gw-dlg__metric-label">{{ t('cap.extensionsHub.gatewayCost') }}</span>
          <strong class="gw-dlg__metric-val cx-num">
            {{ overview ? formatMicroUsdAsUsd(overview.gateway.total_cost_micro) : '—' }}
          </strong>
        </div>
        <div class="gw-dlg__metric">
          <span class="gw-dlg__metric-label">{{ t('cap.extensionsHub.redactedHits') }}</span>
          <strong class="gw-dlg__metric-val cx-num">{{ overview?.gateway.redacted_hits ?? '—' }}</strong>
        </div>
      </div>

      <p
        v-if="gatewayStatus"
        class="gw-dlg__status"
        :class="{ 'gw-dlg__status--error': gatewayError }"
        :role="gatewayError ? 'alert' : 'status'"
        aria-live="polite"
      >
        {{ gatewayStatus }}
      </p>

      <section class="gw-dlg__section">
        <div class="gw-dlg__section-head">
          <span class="gw-dlg__section-title">{{ t('connect.models.gatewayRegisterSection') }}</span>
          <q-btn
            flat
            dense
            round
            icon="refresh"
            :loading="loading"
            :aria-label="t('cap.extensionsHub.refresh')"
            @click="() => loadOverview()"
          >
            <q-tooltip>{{ t('cap.extensionsHub.refresh') }}</q-tooltip>
          </q-btn>
        </div>

        <div class="gw-dlg__grid-3">
          <q-input v-model="memberForm.id" dense outlined :label="t('cap.extensionsHub.memberId')">
            <q-tooltip>{{ t('connect.models.gatewayMemberIdTip') }}</q-tooltip>
          </q-input>
          <q-input v-model="memberForm.provider_name" dense outlined :label="t('cap.extensionsHub.providerName')">
            <q-tooltip>{{ t('connect.models.gatewayProviderTip') }}</q-tooltip>
          </q-input>
          <q-input v-model="memberForm.model" dense outlined :label="t('cap.extensionsHub.modelId')">
            <q-tooltip>{{ t('connect.models.gatewayModelTip') }}</q-tooltip>
          </q-input>

          <q-select
            v-model="memberForm.protocol"
            dense
            outlined
            emit-value
            map-options
            options-dense
            :options="protocolOptions"
            :label="t('cap.extensionsHub.protocol')"
          >
            <q-tooltip>{{ t('connect.models.gatewayProtocolTip') }}</q-tooltip>
          </q-select>
          <q-select
            v-model="memberForm.auth_kind"
            dense
            outlined
            emit-value
            map-options
            options-dense
            :options="authKindOptions"
            :label="t('cap.extensionsHub.authKind')"
          >
            <q-tooltip>{{ t('connect.models.gatewayAuthKindTip') }}</q-tooltip>
          </q-select>
          <q-input
            v-model="memberForm.api_key"
            dense
            outlined
            autocomplete="new-password"
            :type="showMemberApiKey ? 'text' : 'password'"
            :label="t('cap.extensionsHub.apiKey')"
          >
            <template #append>
              <q-btn
                flat
                dense
                round
                class="pwd-vis-toggle"
                :icon="showMemberApiKey ? 'visibility_off' : 'visibility'"
                :aria-label="
                  showMemberApiKey ? t('resourceManager.connect.hideApiKey') : t('resourceManager.connect.showApiKey')
                "
                @click="showMemberApiKey = !showMemberApiKey"
              />
            </template>
            <q-tooltip>{{ t('connect.models.gatewayApiKeyTip') }}</q-tooltip>
          </q-input>
        </div>

        <div class="gw-dlg__submit-row">
          <q-input
            v-model="memberForm.base_url"
            class="gw-dlg__url-input"
            dense
            outlined
            :label="t('cap.extensionsHub.baseUrl')"
          >
            <q-tooltip>{{ t('connect.models.gatewayBaseUrlTip') }}</q-tooltip>
          </q-input>
          <q-btn
            unelevated
            dense
            no-caps
            color="primary"
            icon="add"
            class="gw-dlg__submit-btn"
            :loading="submitting"
            :disable="submitting"
            :label="t('cap.extensionsHub.registerMemberBtn')"
            @click="onRegisterMember"
          />
        </div>
      </section>

      <section class="gw-dlg__section">
        <div class="gw-dlg__section-head">
          <span class="gw-dlg__section-title">
            {{ t('connect.models.gatewayMembersList') }}
            <span class="gw-dlg__count cx-num">{{ overview?.gateway.models.length ?? 0 }}</span>
          </span>
        </div>
        <div v-if="overview?.gateway.models.length" class="gw-dlg__member-grid">
          <div v-for="model in overview.gateway.models" :key="model" class="gw-dlg__member-card">
            <q-icon name="hub" size="16px" class="gw-dlg__member-icon" aria-hidden="true" />
            <span class="gw-dlg__member-id cx-num" translate="no">{{ model }}</span>
            <q-tooltip>{{ model }}</q-tooltip>
          </div>
        </div>
        <p v-else class="gw-dlg__empty">{{ t('connect.models.gatewayMembersEmpty') }}</p>
      </section>
    </div>

    <template #actions>
      <q-btn flat no-caps :label="t('shell.common.close')" @click="gatewayOpen = false" />
    </template>
  </AppDialog>

  <!-- 虚拟 Key 弹框 -->
  <AppDialog
    v-model="virtualKeyOpen"
    position="standard"
    size="md"
    icon="vpn_key"
    :title="t('connect.models.virtualKeyDialogTitle')"
  >
    <div class="gw-dlg">
      <p
        v-if="keyStatus"
        class="gw-dlg__status"
        :class="{ 'gw-dlg__status--error': keyError }"
        :role="keyError ? 'alert' : 'status'"
        aria-live="polite"
      >
        {{ keyStatus }}
      </p>

      <div class="gw-dlg__grid-3">
        <q-input v-model="keyForm.agent_key" dense outlined :label="t('cap.extensionsHub.agentKey')">
          <q-tooltip>{{ t('connect.models.vkAgentKeyTip') }}</q-tooltip>
        </q-input>
        <q-input
          v-model.number="keyForm.budget_usd"
          dense
          outlined
          type="number"
          step="0.1"
          min="0"
          prefix="$"
          :label="t('cap.extensionsHub.budgetUsd')"
        >
          <q-tooltip>{{ t('connect.models.vkBudgetTip') }}</q-tooltip>
        </q-input>
        <q-input
          v-model.number="keyForm.ttl_minutes"
          dense
          outlined
          type="number"
          min="1"
          :label="t('cap.extensionsHub.ttlMinutes')"
        >
          <q-tooltip>{{ t('connect.models.vkTtlTip') }}</q-tooltip>
        </q-input>
      </div>

      <div v-if="issuedKey" class="gw-dlg__issued">
        <div class="gw-dlg__issued-head">
          <span class="gw-dlg__section-title">{{ t('cap.extensionsHub.issuedTokenLabel') }}</span>
          <span class="gw-dlg__badge cx-num">
            {{ formatMicroUsdAsUsd(issuedKey.budget_micro_usd) }}
          </span>
        </div>
        <div class="gw-dlg__token-row">
          <code class="gw-dlg__token cx-num" translate="no">{{ issuedKey.token }}</code>
          <q-btn
            flat
            dense
            no-caps
            color="primary"
            :icon="copiedTarget === 'token' ? 'check' : 'content_copy'"
            :label="copiedTarget === 'token' ? t('cap.coding.tool.login.copied') : t('connect.common.copy')"
            @click="copyText(issuedKey.token, 'token')"
          />
        </div>
        <div v-if="issuedKey.fleet_env.length" class="gw-dlg__env-box">
          <div class="gw-dlg__env-head">
            <span class="gw-dlg__env-label">Fleet CLI</span>
            <q-btn
              flat
              dense
              no-caps
              size="sm"
              :icon="copiedTarget === 'env' ? 'check' : 'content_copy'"
              :label="copiedTarget === 'env' ? t('cap.coding.tool.login.copied') : t('connect.common.copy')"
              @click="copyText(issuedKey.fleet_env.join('\n'), 'env')"
            />
          </div>
          <ul class="gw-dlg__env-list" role="list">
            <li v-for="line in issuedKey.fleet_env" :key="line" class="gw-dlg__env-item cx-num" translate="no">
              {{ line }}
            </li>
          </ul>
        </div>
      </div>
    </div>

    <template #actions>
      <q-btn flat no-caps :label="t('shell.common.close')" @click="virtualKeyOpen = false" />
      <q-btn
        unelevated
        no-caps
        color="primary"
        icon="vpn_key"
        :loading="submitting"
        :disable="submitting"
        :label="t('cap.extensionsHub.issueKeyBtn')"
        @click="onIssueKey"
      />
    </template>
  </AppDialog>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { copyToClipboard, Notify } from 'quasar';
import AppDialog from '../../components/common/AppDialog.vue';
import {
  fetchExtensionsOverview,
  issueGatewayVirtualKey,
  registerGatewayMember,
  type ExtensionsOverviewResponse,
  type IssuedVirtualKeyResponse,
} from '../extensions/api';
import { formatMicroUsdAsUsd, usdToMicroUsd } from '../extensions/formatUsd';

const { t } = useI18n();

const gatewayOpen = defineModel<boolean>('gatewayOpen', { default: false });
const virtualKeyOpen = defineModel<boolean>('virtualKeyOpen', { default: false });

const loading = ref(false);
const submitting = ref(false);
const showMemberApiKey = ref(false);
const gatewayStatus = ref('');
const gatewayError = ref(false);
const keyStatus = ref('');
const keyError = ref(false);
const copiedTarget = ref<'' | 'token' | 'env'>('');
const overview = ref<ExtensionsOverviewResponse | null>(null);
const issuedKey = ref<IssuedVirtualKeyResponse | null>(null);

const protocolOptions = [
  { label: 'OpenAI Chat', value: 'openai-chat' },
  { label: 'OpenAI Responses', value: 'openai-responses' },
  { label: 'Anthropic', value: 'anthropic' },
  { label: 'Gemini', value: 'gemini' },
] as const;

const authKindOptions = computed(() => [
  { label: t('connect.models.gatewayAuthApiKey'), value: 'api_key' },
  { label: 'Coding Plan', value: 'coding_plan' },
  { label: t('connect.models.gatewayAuthLocal'), value: 'local_model' },
]);

const keyForm = reactive({
  agent_key: 'claude',
  budget_usd: 0.5,
  ttl_minutes: 120,
});

const memberForm = reactive({
  id: '',
  provider_name: 'deepseek',
  protocol: 'openai-chat' as 'openai-chat' | 'openai-responses' | 'anthropic' | 'gemini',
  base_url: 'https://api.deepseek.com',
  model: 'deepseek-chat',
  auth_kind: 'api_key' as 'api_key' | 'coding_plan' | 'local_model',
  api_key: '',
});

watch(gatewayOpen, (open) => {
  if (open && !overview.value && !loading.value) {
    void loadOverview();
  }
});

async function loadOverview(preserveStatus = false) {
  loading.value = true;
  if (!preserveStatus) {
    gatewayError.value = false;
  }
  try {
    overview.value = await fetchExtensionsOverview();
    if (!preserveStatus) {
      gatewayStatus.value = '';
    }
  } catch (err) {
    gatewayError.value = true;
    gatewayStatus.value = `${t('cap.extensionsHub.actionFailed')}: ${err instanceof Error ? err.message : String(err)}`;
  } finally {
    loading.value = false;
  }
}

async function onIssueKey() {
  if (submitting.value) return;
  const agentKey = keyForm.agent_key.trim();
  const budgetUsd = Number(keyForm.budget_usd);
  const ttlMinutes = Number(keyForm.ttl_minutes);
  if (!agentKey || !Number.isFinite(budgetUsd) || budgetUsd < 0 || !Number.isFinite(ttlMinutes) || ttlMinutes < 1) {
    keyError.value = true;
    keyStatus.value = t('cap.extensionsHub.actionFailed');
    return;
  }
  submitting.value = true;
  keyError.value = false;
  try {
    issuedKey.value = await issueGatewayVirtualKey({
      agent_key: agentKey,
      budget_micro_usd: usdToMicroUsd(budgetUsd),
      ttl_minutes: Math.floor(ttlMinutes),
    });
    keyStatus.value = t('cap.extensionsHub.actionOk');
  } catch (err) {
    keyError.value = true;
    keyStatus.value = `${t('cap.extensionsHub.actionFailed')}: ${err instanceof Error ? err.message : String(err)}`;
  } finally {
    submitting.value = false;
  }
}

async function onRegisterMember() {
  if (submitting.value) return;
  if (!memberForm.id.trim() || !memberForm.base_url.trim() || !memberForm.model.trim()) {
    gatewayError.value = true;
    gatewayStatus.value = t('cap.extensionsHub.actionFailed');
    return;
  }
  submitting.value = true;
  gatewayError.value = false;
  try {
    await registerGatewayMember({
      ...memberForm,
      id: memberForm.id.trim(),
      provider_name: memberForm.provider_name.trim(),
      base_url: memberForm.base_url.trim(),
      model: memberForm.model.trim(),
      api_key: memberForm.api_key.trim(),
    });
    memberForm.api_key = '';
    gatewayStatus.value = t('cap.extensionsHub.actionOk');
    await loadOverview(true);
  } catch (err) {
    gatewayError.value = true;
    gatewayStatus.value = `${t('cap.extensionsHub.actionFailed')}: ${err instanceof Error ? err.message : String(err)}`;
  } finally {
    submitting.value = false;
  }
}

let copyTimer: ReturnType<typeof setTimeout> | null = null;

function copyText(text: string, target: 'token' | 'env') {
  void copyToClipboard(text)
    .then(() => {
      copiedTarget.value = target;
      if (copyTimer) clearTimeout(copyTimer);
      copyTimer = setTimeout(() => {
        copiedTarget.value = '';
      }, 1600);
      Notify.create({ type: 'positive', message: t('cap.coding.tool.login.copied'), timeout: 1500 });
    })
    .catch(() => {
      Notify.create({ type: 'negative', message: t('cap.extensionsHub.actionFailed'), timeout: 2000 });
    });
}
</script>

<style scoped>
.gw-dlg {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-4);
}

.gw-dlg__metrics {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: var(--nt-space-3);
}

.gw-dlg__metric {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-1);
  padding: var(--nt-space-3);
  border-radius: var(--nt-radius-m);
  background: var(--nt-tile-bg);
  border: 1px solid var(--nt-border-0);
}

.gw-dlg__metric-label {
  color: var(--nt-text-2);
  font-size: var(--nt-fs-micro);
}

.gw-dlg__metric-val {
  color: var(--nt-text-0);
  font-size: var(--nt-fs-num-lg);
  font-weight: 600;
  line-height: 1.2;
}

.gw-dlg__status {
  margin: 0;
  padding: var(--nt-space-2) var(--nt-space-3);
  border-radius: var(--nt-radius-m);
  background: color-mix(in srgb, var(--nt-success) 12%, transparent);
  border: 1px solid color-mix(in srgb, var(--nt-success) 34%, transparent);
  color: var(--nt-success);
  font-size: var(--nt-fs-caption);
}

.gw-dlg__status--error {
  background: color-mix(in srgb, var(--nt-danger) 12%, transparent);
  border-color: color-mix(in srgb, var(--nt-danger) 36%, transparent);
  color: var(--nt-danger);
}

.gw-dlg__section {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-3);
}

.gw-dlg__section-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--nt-space-2);
}

.gw-dlg__section-title {
  display: inline-flex;
  align-items: center;
  gap: var(--nt-space-2);
  color: var(--nt-text-0);
  font-size: var(--nt-fs-panel);
  font-weight: 600;
}

.gw-dlg__count {
  padding: 0 var(--nt-space-2);
  border-radius: var(--nt-radius-pill);
  background: var(--nt-tab-track-bg, var(--nt-tile-bg));
  color: var(--nt-text-2);
  font-size: var(--nt-fs-micro);
  line-height: 1.6;
}

.gw-dlg__grid-3 {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: var(--nt-space-3);
}

.gw-dlg__submit-row {
  display: flex;
  align-items: center;
  gap: var(--nt-space-2);
}

.gw-dlg__url-input {
  flex: 1 1 auto;
  min-width: 0;
}

.gw-dlg__submit-btn {
  flex: 0 0 auto;
  min-height: 40px;
  padding: 0 var(--nt-space-4);
  white-space: nowrap;
}

.gw-dlg__member-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
  gap: var(--nt-space-2);
}

.gw-dlg__member-card {
  display: flex;
  align-items: center;
  gap: var(--nt-space-2);
  padding: var(--nt-space-2) var(--nt-space-3);
  border-radius: var(--nt-radius-m);
  background: var(--nt-tile-bg);
  border: 1px solid var(--nt-border-0);
  min-width: 0;
}

.gw-dlg__member-icon {
  flex-shrink: 0;
  color: var(--nt-accent);
}

.gw-dlg__member-id {
  color: var(--nt-text-0);
  font-size: var(--nt-fs-caption);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.gw-dlg__empty {
  margin: 0;
  color: var(--nt-text-3);
  font-size: var(--nt-fs-caption);
}

.gw-dlg__issued {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-3);
  padding: var(--nt-space-3);
  border-radius: var(--nt-radius-m);
  background: var(--nt-tile-bg);
  border: 1px solid var(--nt-border-1);
}

.gw-dlg__issued-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--nt-space-2);
}

.gw-dlg__badge {
  padding: calc(var(--nt-space-1) / 2) var(--nt-space-2);
  border-radius: var(--nt-radius-pill);
  background: var(--nt-accent-soft);
  border: 1px solid var(--nt-accent-border);
  color: var(--nt-accent);
  font-size: var(--nt-fs-micro);
}

.gw-dlg__token-row {
  display: flex;
  align-items: center;
  gap: var(--nt-space-2);
  padding: var(--nt-space-2) var(--nt-space-3);
  border-radius: var(--nt-radius-s);
  background: var(--nt-tab-track-bg, var(--nt-data-bg));
  border: 1px solid var(--nt-border-0);
}

.gw-dlg__token {
  flex: 1 1 auto;
  min-width: 0;
  color: var(--nt-text-0);
  font-size: var(--nt-fs-caption);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.gw-dlg__env-box {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-1);
}

.gw-dlg__env-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.gw-dlg__env-label {
  color: var(--nt-text-2);
  font-size: var(--nt-fs-micro);
  font-weight: 600;
}

.gw-dlg__env-list {
  display: flex;
  flex-direction: column;
  gap: calc(var(--nt-space-1) / 2);
  margin: 0;
  padding: var(--nt-space-2) var(--nt-space-3);
  border-radius: var(--nt-radius-s);
  background: var(--nt-tab-track-bg, var(--nt-data-bg));
  border: 1px solid var(--nt-border-0);
  list-style: none;
}

.gw-dlg__env-item {
  color: var(--nt-text-1);
  font-size: var(--nt-fs-micro);
  overflow-wrap: anywhere;
}

@media (width <= 768px) {
  .gw-dlg__metrics {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .gw-dlg__grid-3 {
    grid-template-columns: minmax(0, 1fr);
  }

  .gw-dlg__submit-row {
    flex-direction: column;
    align-items: stretch;
  }
}
</style>
