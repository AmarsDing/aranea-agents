<template>
  <div class="a2a-panel">
    <AppPageToolbar>
      <q-input
        v-model="search"
        class="app-page-toolbar__field"
        dense
        outlined
        clearable
        :placeholder="t('connect.a2a.orgSearch')"
        :aria-label="t('connect.a2a.orgSearch')"
      >
        <template #prepend><q-icon name="search" size="16px" /></template>
      </q-input>
      <template #actions>
        <button type="button" class="app-hint-btn" :aria-label="t('a2a.federation.orgFieldDomain')">
          <q-icon name="error_outline" size="16px" aria-hidden="true" />
          <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="340px">
            {{ t('connect.a2a.orgDomainHelp') }}
          </q-tooltip>
        </button>
        <q-btn
          unelevated
          dense
          no-caps
          color="primary"
          icon="add"
          :label="t('a2a.federation.orgRegister')"
          @click="registerOpen = true"
        />
      </template>
    </AppPageToolbar>

    <AppRegistryTable
      row-key="id"
      :rows="filteredOrgs"
      :columns="columns"
      :loading="loading"
      hide-pagination
      :pagination="{ rowsPerPage: 0 }"
      :no-data-label="t('a2a.federation.orgEmpty')"
    >
      <template #body-cell-name="slotProps">
        <q-td :props="slotProps">
          <div class="app-registry-cell-primary ellipsis">{{ slotProps.row.name }}</div>
        </q-td>
      </template>
      <template #body-cell-domain="slotProps">
        <q-td :props="slotProps">
          <span class="app-registry-cell-sub cx-num ellipsis">{{ slotProps.row.domain }}</span>
        </q-td>
      </template>
      <template #body-cell-trust_level="slotProps">
        <q-td :props="slotProps">
          <AppStatusChip :status="slotProps.row.trust_level || 'neutral'" />
        </q-td>
      </template>
      <template #body-cell-policy="slotProps">
        <q-td :props="slotProps">
          <button
            type="button"
            class="a2a-policy-pill cx-num"
            :class="policyPillClass(slotProps.row.id)"
            @click="openPolicyDialog(slotProps.row)"
          >
            {{ policySummary(slotProps.row.id) }}
            <q-tooltip>{{ t('connect.a2a.policyBtn') }}</q-tooltip>
          </button>
        </q-td>
      </template>
      <template #body-cell-auth_type="slotProps">
        <q-td :props="slotProps">
          <span>{{ a2aAuthTypeLabel(slotProps.row.auth_type) }}</span>
          <span v-if="slotProps.row.auth_type && slotProps.row.auth_type !== 'none'" class="cx-inspect__empty">
            ·
            {{
              slotProps.row.auth_config_set
                ? t('a2a.federation.orgAuthConfigured')
                : t('a2a.federation.orgAuthNotConfigured')
            }}
          </span>
        </q-td>
      </template>
      <template #body-cell-status="slotProps">
        <q-td :props="slotProps">
          <AppStatusChip :status="slotProps.row.status || 'active'" />
        </q-td>
      </template>
      <template #body-cell-joined_at="slotProps">
        <q-td :props="slotProps">
          <span class="a2a-cell-sub cx-num">{{ formatA2ATime(slotProps.row.joined_at) }}</span>
        </q-td>
      </template>
      <template #body-cell-actions="slotProps">
        <q-td :props="slotProps">
          <div class="app-registry-cell-actions">
            <q-btn
              flat
              dense
              round
              icon="shield"
              color="primary"
              :aria-label="t('a2a.federation.orgEditTrust')"
              @click="openTrustDialog(slotProps.row)"
            >
              <q-tooltip>{{ t('a2a.federation.orgEditTrust') }}</q-tooltip>
            </q-btn>
            <q-btn
              flat
              dense
              round
              icon="tune"
              color="primary"
              :aria-label="t('connect.a2a.policyBtn')"
              @click="openPolicyDialog(slotProps.row)"
            >
              <q-tooltip>{{ t('connect.a2a.policyBtn') }}</q-tooltip>
            </q-btn>
            <q-btn
              flat
              dense
              round
              icon="sync"
              color="primary"
              :loading="syncingOrgId === slotProps.row.id"
              :aria-label="t('a2a.federation.orgSyncCards')"
              @click="emit('sync', slotProps.row)"
            >
              <q-tooltip>{{ t('a2a.federation.orgSyncCards') }}</q-tooltip>
            </q-btn>
            <q-btn
              flat
              dense
              round
              icon="delete"
              color="negative"
              :aria-label="t('a2a.federation.orgDelete')"
              @click="emit('remove', slotProps.row)"
            >
              <q-tooltip>{{ t('a2a.federation.orgDelete') }}</q-tooltip>
            </q-btn>
          </div>
        </q-td>
      </template>
    </AppRegistryTable>

    <!-- 注册组织 Dialog -->
    <AppDialog
      v-model="registerOpen"
      :title="t('a2a.federation.orgRegisterTitle')"
      size="lg"
      persistent
      :loading="registerLoading"
    >
      <div class="a2a-dialog-grid">
        <div class="a2a-field">
          <div class="a2a-field__label-row">
            <span class="a2a-field__label">{{ t('a2a.federation.orgFieldName') }} *</span>
          </div>
          <q-input
            v-model.trim="registerForm.name"
            dense
            outlined
            class="app-glass-control"
            :disable="registerLoading"
          />
        </div>
        <div class="a2a-field">
          <div class="a2a-field__label-row">
            <span class="a2a-field__label">{{ t('a2a.federation.orgFieldDomain') }} *</span>
            <button type="button" class="app-hint-btn" :aria-label="t('a2a.federation.orgFieldDomain')">
              <q-icon name="error_outline" size="15px" aria-hidden="true" />
              <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="320px">
                {{ t('connect.a2a.orgDomainHelp') }}
              </q-tooltip>
            </button>
          </div>
          <q-input
            v-model.trim="registerForm.domain"
            dense
            outlined
            placeholder="acme.example.com"
            class="app-glass-control cx-num"
            :disable="registerLoading"
          />
        </div>
        <div class="a2a-field a2a-field--full">
          <div class="a2a-field__label-row">
            <span class="a2a-field__label">{{ t('a2a.federation.orgFieldPublicBaseUrl') }}</span>
          </div>
          <q-input
            v-model.trim="registerForm.public_base_url"
            dense
            outlined
            placeholder="https://acme.example.com/v1/a2a/public"
            class="app-glass-control cx-num"
            :disable="registerLoading"
          />
        </div>
        <div class="a2a-field">
          <div class="a2a-field__label-row">
            <span class="a2a-field__label">{{ t('a2a.federation.orgFieldTrustLevel') }}</span>
          </div>
          <q-select
            v-model="registerForm.trust_level"
            dense
            outlined
            emit-value
            map-options
            :options="trustOptions"
            class="app-glass-control"
            :disable="registerLoading"
          />
        </div>
        <div class="a2a-field">
          <div class="a2a-field__label-row">
            <span class="a2a-field__label">{{ t('a2a.federation.orgFieldAuthType') }}</span>
          </div>
          <q-select
            v-model="registerForm.auth_type"
            dense
            outlined
            emit-value
            map-options
            :options="authTypeOptions"
            class="app-glass-control"
            :disable="registerLoading"
          />
        </div>
        <div
          v-if="registerForm.auth_type === 'api_key' || registerForm.auth_type === 'bearer'"
          class="a2a-field a2a-field--full"
        >
          <div class="a2a-field__label-row">
            <span class="a2a-field__label">{{ registerForm.auth_type === 'bearer' ? 'Bearer Token' : 'API Key' }}</span>
          </div>
          <q-input
            v-model="authSecret"
            dense
            outlined
            class="app-glass-control"
            :type="showSecret ? 'text' : 'password'"
            :disable="registerLoading"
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
        </div>
        <template v-if="registerForm.auth_type === 'mtls'">
          <div class="a2a-field">
            <div class="a2a-field__label-row">
              <span class="a2a-field__label">{{ t('a2a.federation.orgFieldCertFile') }}</span>
            </div>
            <q-input
              v-model="mtls.cert_file"
              dense
              outlined
              class="app-glass-control cx-num"
              :disable="registerLoading"
            />
          </div>
          <div class="a2a-field">
            <div class="a2a-field__label-row">
              <span class="a2a-field__label">{{ t('a2a.federation.orgFieldKeyFile') }}</span>
            </div>
            <q-input
              v-model="mtls.key_file"
              dense
              outlined
              class="app-glass-control cx-num"
              :disable="registerLoading"
            />
          </div>
          <div class="a2a-field a2a-field--full">
            <div class="a2a-field__label-row">
              <span class="a2a-field__label">{{ t('a2a.federation.orgFieldCaFile') }}</span>
            </div>
            <q-input
              v-model="mtls.ca_file"
              dense
              outlined
              class="app-glass-control cx-num"
              :disable="registerLoading"
            />
          </div>
        </template>
      </div>
      <template #actions>
        <q-btn
          flat
          dense
          no-caps
          :label="t('common.cancel')"
          :disable="registerLoading"
          @click="registerOpen = false"
        />
        <q-btn
          color="primary"
          unelevated
          dense
          no-caps
          :label="t('a2a.federation.orgRegister')"
          :loading="registerLoading"
          @click="onRegisterSubmit"
        />
      </template>
    </AppDialog>

    <!-- 信任等级编辑 Dialog -->
    <AppDialog
      :model-value="trustTarget !== null"
      :title="`${t('a2a.federation.orgEditTrust')} · ${trustTarget?.name ?? ''}`"
      size="sm"
      persistent
      @update:model-value="onTrustDialogToggle"
    >
      <div class="a2a-field">
        <div class="a2a-field__label-row">
          <span class="a2a-field__label">{{ t('a2a.federation.orgFieldTrustLevel') }}</span>
        </div>
        <q-select
          v-model="trustDraft"
          dense
          outlined
          emit-value
          map-options
          :options="trustOptions"
          class="app-glass-control"
        />
      </div>
      <template #actions>
        <q-btn flat dense no-caps :label="t('common.cancel')" @click="trustTarget = null" />
        <q-btn color="primary" unelevated dense no-caps :label="t('common.confirm')" @click="onTrustSubmit" />
      </template>
    </AppDialog>

    <!-- 出站调用策略 Dialog -->
    <AppDialog
      :model-value="policyTarget !== null"
      :title="t('connect.a2a.policyDialogTitle', { name: policyTarget?.name || policyTarget?.domain || '' })"
      size="md"
      persistent
      :loading="policySaving"
      @update:model-value="onPolicyDialogToggle"
    >
      <div class="a2a-dialog-grid">
        <div class="a2a-field a2a-field--full">
          <div class="a2a-field__label-row">
            <span class="a2a-field__label">{{ t('connect.a2a.policyActionLabel') }}</span>
          </div>
          <q-select
            v-model="policyDraft.action"
            dense
            outlined
            emit-value
            map-options
            :options="policyActionOptions"
            class="app-glass-control"
            :disable="policySaving"
          />
        </div>
        <div class="a2a-field">
          <div class="a2a-field__label-row">
            <span class="a2a-field__label">{{ t('connect.a2a.policyMaxPerMin') }}</span>
            <button type="button" class="app-hint-btn" :aria-label="t('connect.a2a.policyMaxPerMin')">
              <q-icon name="error_outline" size="15px" aria-hidden="true" />
              <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="320px">
                {{ t('connect.a2a.policyQuotaHelp') }}
              </q-tooltip>
            </button>
          </div>
          <q-input
            v-model.number="policyDraft.max_per_min"
            dense
            outlined
            type="number"
            min="0"
            class="app-glass-control cx-num"
            :disable="policySaving || policyDraft.action === 'deny'"
          />
        </div>
        <div class="a2a-field">
          <div class="a2a-field__label-row">
            <span class="a2a-field__label">{{ t('connect.a2a.policyDailyQuota') }}</span>
          </div>
          <q-input
            v-model.number="policyDraft.daily_quota"
            dense
            outlined
            type="number"
            min="0"
            class="app-glass-control cx-num"
            :disable="policySaving || policyDraft.action === 'deny'"
          />
        </div>
      </div>
      <template #actions>
        <q-btn
          v-if="existingPolicyForTarget"
          flat
          dense
          no-caps
          color="negative"
          :label="t('connect.a2a.policyReset')"
          :disable="policySaving"
          @click="onPolicyDelete"
        />
        <q-space v-if="existingPolicyForTarget" />
        <q-btn flat dense no-caps :label="t('common.cancel')" :disable="policySaving" @click="policyTarget = null" />
        <q-btn
          color="primary"
          unelevated
          dense
          no-caps
          :label="t('common.save')"
          :loading="policySaving"
          @click="onPolicySubmit"
        />
      </template>
    </AppDialog>
  </div>
</template>

<script setup lang="ts">
import { computed, reactive, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import AppDialog from '../../common/AppDialog.vue';
import AppStatusChip from '../../common/AppStatusChip.vue';
import AppPageToolbar from '../../layout/AppPageToolbar.vue';
import AppRegistryTable from '../../layout/AppRegistryTable.vue';
import type {
  FederationOrg,
  FederationPolicy,
  RegisterFederationOrgInput,
  UpsertFederationPolicyInput,
} from '../../../features/a2a/federationTypes';
import { federationTrustOptions } from '../../../features/a2a/federationUi';
import { a2aAuthTypeLabel, formatA2ATime } from '../../../features/a2a/a2aTableUi';
import { A2A_AUTH_TYPE_OPTIONS, buildA2AAuthJSON } from '../../../features/a2a/authUtils';
import type { RegistryTableColumn } from '../../../features/ui/registryTableColumns';

const props = defineProps<{
  orgs: FederationOrg[];
  policiesByCallee: Map<string, FederationPolicy>;
  loading: boolean;
  registerLoading: boolean;
  policySaving: boolean;
  syncingOrgId: string;
  columns: RegistryTableColumn<FederationOrg>[];
}>();

const emit = defineEmits<{
  register: [payload: RegisterFederationOrgInput];
  setTrust: [payload: { id: string; trust_level: string }];
  savePolicy: [payload: UpsertFederationPolicyInput];
  deletePolicy: [id: string];
  sync: [org: FederationOrg];
  remove: [org: FederationOrg];
}>();

const { t } = useI18n();

const search = ref('');
const filteredOrgs = computed(() => {
  const q = (search.value ?? '').trim().toLowerCase();
  if (!q) return props.orgs;
  return props.orgs.filter(
    (o) =>
      o.name.toLowerCase().includes(q) ||
      o.domain.toLowerCase().includes(q) ||
      o.public_base_url.toLowerCase().includes(q),
  );
});

const registerOpen = ref(false);
const showSecret = ref(false);
const authSecret = ref('');
const registerForm = reactive({
  name: '',
  domain: '',
  public_base_url: '',
  trust_level: 'neutral',
  auth_type: 'none',
});
const mtls = reactive({ cert_file: '', key_file: '', ca_file: '' });

const trustTarget = ref<FederationOrg | null>(null);
const trustDraft = ref('neutral');

const policyTarget = ref<FederationOrg | null>(null);
const policyDraft = reactive({
  action: 'allow',
  max_per_min: 0,
  daily_quota: 0,
});

const existingPolicyForTarget = computed(() =>
  policyTarget.value ? (props.policiesByCallee.get(policyTarget.value.id) ?? null) : null,
);

const trustOptions = computed(() => federationTrustOptions(t));
const authTypeOptions = A2A_AUTH_TYPE_OPTIONS;
const policyActionOptions = computed(() => [
  { label: t('connect.a2a.policyAllow'), value: 'allow' },
  { label: t('connect.a2a.policyDeny'), value: 'deny' },
]);

function policySummary(orgId: string): string {
  const p = props.policiesByCallee.get(orgId);
  if (!p) return t('connect.a2a.policyDefault');
  if (p.action === 'deny' || p.action === 'approval') return t('connect.a2a.policyDeny');
  const parts: string[] = [t('connect.a2a.policyAllow')];
  if (p.max_per_min > 0) parts.push(t('connect.a2a.policyPerMinUnit', { n: p.max_per_min }));
  if (p.daily_quota > 0) parts.push(t('connect.a2a.policyPerDayUnit', { n: p.daily_quota }));
  return parts.join(' · ');
}

function policyPillClass(orgId: string): string {
  const p = props.policiesByCallee.get(orgId);
  if (!p) return 'a2a-policy-pill--default';
  if (p.action === 'deny' || p.action === 'approval') return 'a2a-policy-pill--deny';
  return 'a2a-policy-pill--allow';
}

function openRegisterDialog() {
  registerOpen.value = true;
}

function onRegisterSubmit() {
  emit('register', {
    name: registerForm.name.trim(),
    domain: registerForm.domain.trim(),
    public_base_url: registerForm.public_base_url.trim(),
    trust_level: registerForm.trust_level,
    auth_type: registerForm.auth_type,
    auth_config_json: buildA2AAuthJSON(registerForm.auth_type, authSecret.value, mtls) ?? '',
  });
}

function closeRegisterDialog() {
  registerOpen.value = false;
  registerForm.name = '';
  registerForm.domain = '';
  registerForm.public_base_url = '';
  registerForm.trust_level = 'neutral';
  registerForm.auth_type = 'none';
  authSecret.value = '';
  mtls.cert_file = '';
  mtls.key_file = '';
  mtls.ca_file = '';
}

function openTrustDialog(org: FederationOrg) {
  trustTarget.value = org;
  trustDraft.value = org.trust_level || 'neutral';
}

function onTrustDialogToggle(v: boolean) {
  if (!v) trustTarget.value = null;
}

function onTrustSubmit() {
  if (!trustTarget.value) return;
  emit('setTrust', { id: trustTarget.value.id, trust_level: trustDraft.value });
  trustTarget.value = null;
}

function openPolicyDialog(org: FederationOrg) {
  policyTarget.value = org;
  const existing = props.policiesByCallee.get(org.id);
  policyDraft.action = existing?.action === 'deny' || existing?.action === 'approval' ? 'deny' : 'allow';
  policyDraft.max_per_min = existing?.max_per_min ?? 0;
  policyDraft.daily_quota = existing?.daily_quota ?? 0;
}

function onPolicyDialogToggle(v: boolean) {
  if (!v) policyTarget.value = null;
}

function closePolicyDialog() {
  policyTarget.value = null;
}

function onPolicySubmit() {
  if (!policyTarget.value) return;
  emit('savePolicy', {
    caller_org_id: 'local',
    callee_org_id: policyTarget.value.id,
    action: policyDraft.action,
    max_per_min: Math.max(0, Number(policyDraft.max_per_min) || 0),
    daily_quota: Math.max(0, Number(policyDraft.daily_quota) || 0),
  });
}

function onPolicyDelete() {
  if (!existingPolicyForTarget.value) return;
  emit('deletePolicy', existingPolicyForTarget.value.id);
}

defineExpose({ openRegisterDialog, closeRegisterDialog, closePolicyDialog });
</script>
