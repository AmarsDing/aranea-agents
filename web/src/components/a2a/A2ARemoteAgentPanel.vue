<template>
  <AppDialog
    :model-value="open"
    :title="isEdit ? t('connect.a2a.editRemote') : t('connect.a2a.addRemote')"
    size="lg"
    persistent
    :loading="loading"
    @update:model-value="onToggle"
  >
    <div class="a2a-dialog-grid">
      <div v-if="!isEdit" class="a2a-field a2a-field--full">
        <div class="a2a-field__label-row">
          <span class="a2a-field__label">远程 URL *</span>
        </div>
        <q-input
          v-model.trim="form.remote_url"
          dense
          outlined
          placeholder="https://peer.example.com/v1/a2a/public/agent-id"
          class="app-glass-control cx-num"
          :disable="loading"
        />
      </div>

      <div v-else class="a2a-field a2a-field--full">
        <div class="a2a-field__label-row">
          <span class="a2a-field__label">远程 URL</span>
        </div>
        <div class="a2a-readonly-code cx-num">{{ editTarget?.remote_url || '—' }}</div>
      </div>

      <div class="a2a-field">
        <div class="a2a-field__label-row">
          <span class="a2a-field__label">显示名称</span>
        </div>
        <q-input
          v-model.trim="form.display_name"
          dense
          outlined
          placeholder="留空时自动沿用远程 Agent Card 名称"
          class="app-glass-control"
          :disable="loading"
        />
      </div>

      <div class="a2a-field">
        <div class="a2a-field__label-row">
          <span class="a2a-field__label">工作区</span>
          <button type="button" class="app-hint-btn" aria-label="工作区说明">
            <q-icon name="error_outline" size="15px" aria-hidden="true" />
            <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="300px">
              {{ t('connect.a2a.remoteWorkspaceHelp') }}
            </q-tooltip>
          </button>
        </div>
        <q-input
          v-model.trim="form.workspace"
          dense
          outlined
          placeholder="default"
          class="app-glass-control"
          :disable="loading"
        />
      </div>

      <div class="a2a-field a2a-field--full">
        <div class="a2a-field__label-row">
          <span class="a2a-field__label">{{ t('connect.a2a.remoteOrgLabel') }}</span>
          <button type="button" class="app-hint-btn" :aria-label="t('connect.a2a.remoteOrgLabel')">
            <q-icon name="error_outline" size="15px" aria-hidden="true" />
            <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="340px">
              {{ t('connect.a2a.remoteOrgHelp') }}
            </q-tooltip>
          </button>
        </div>
        <q-select
          v-model="form.org_id"
          dense
          outlined
          emit-value
          map-options
          :options="orgOptions"
          class="app-glass-control"
          :disable="loading"
        />
      </div>

      <template v-if="!isEdit">
        <div class="a2a-field">
          <div class="a2a-field__label-row">
            <span class="a2a-field__label">鉴权类型</span>
          </div>
          <q-select
            v-model="form.auth_type"
            dense
            outlined
            emit-value
            map-options
            :options="authTypeOptions"
            class="app-glass-control"
            :disable="loading"
          />
        </div>

        <div v-if="form.auth_type === 'api_key' || form.auth_type === 'bearer'" class="a2a-field">
          <div class="a2a-field__label-row">
            <span class="a2a-field__label">{{ form.auth_type === 'bearer' ? 'Bearer Token' : 'API Key' }}</span>
          </div>
          <q-input
            v-model="authSecret"
            dense
            outlined
            :type="showSecret ? 'text' : 'password'"
            class="app-glass-control"
            :disable="loading"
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

        <template v-if="form.auth_type === 'mtls'">
          <div class="a2a-field">
            <div class="a2a-field__label-row">
              <span class="a2a-field__label">客户端证书路径</span>
            </div>
            <q-input v-model="mtls.cert_file" dense outlined class="app-glass-control cx-num" :disable="loading" />
          </div>
          <div class="a2a-field">
            <div class="a2a-field__label-row">
              <span class="a2a-field__label">私钥路径</span>
            </div>
            <q-input v-model="mtls.key_file" dense outlined class="app-glass-control cx-num" :disable="loading" />
          </div>
          <div class="a2a-field a2a-field--full">
            <div class="a2a-field__label-row">
              <span class="a2a-field__label">CA 证书路径</span>
              <button type="button" class="app-hint-btn" aria-label="CA 路径说明">
                <q-icon name="error_outline" size="15px" aria-hidden="true" />
                <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="280px">
                  {{ t('connect.a2a.remoteCaHelp') }}
                </q-tooltip>
              </button>
            </div>
            <q-input v-model="mtls.ca_file" dense outlined class="app-glass-control cx-num" :disable="loading" />
          </div>
        </template>

        <div v-if="preview" class="a2a-field a2a-field--full">
          <div class="a2a-register-preview">
            <div class="a2a-register-preview__meta">
              <q-icon name="verified" size="16px" color="positive" />
              <span class="a2a-register-preview__name">{{ preview.display_name || preview.agent_id }}</span>
              <span class="a2a-register-preview__id cx-num">{{ preview.agent_id }}</span>
            </div>
            <div class="app-registry-chip-wrap">
              <span v-for="c in preview.capabilities" :key="c.name" class="a2a-cap-chip cx-num">{{ c.name }}</span>
              <span v-if="!preview.capabilities.length" class="cx-inspect__empty">未声明能力</span>
            </div>
          </div>
        </div>
      </template>

      <div v-else class="a2a-field a2a-field--full">
        <q-toggle v-model="form.enabled" dense label="启用该远程 Agent" :disable="loading" />
      </div>
    </div>

    <template #actions>
      <q-btn
        v-if="!isEdit"
        outline
        dense
        no-caps
        color="primary"
        icon="radar"
        label="探测预览"
        :loading="discovering"
        :disable="loading"
        @click="onDiscover"
      />
      <q-space v-if="!isEdit" />
      <q-btn flat dense no-caps :label="t('common.cancel')" :disable="loading" @click="close" />
      <q-btn
        color="primary"
        unelevated
        dense
        no-caps
        :icon="isEdit ? 'save' : 'cloud_upload'"
        :label="isEdit ? t('common.save') : '注册接入'"
        :loading="loading"
        @click="onSubmit"
      />
    </template>
  </AppDialog>
</template>

<script setup lang="ts">
import { computed, reactive, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import AppDialog from '../common/AppDialog.vue';
import type {
  A2AAgentCard,
  A2ARemoteAgent,
  DiscoverRemoteInput,
  RegisterRemoteAgentInput,
  UpdateRemoteAgentInput,
} from '../../features/a2a/types';
import type { FederationOrg } from '../../features/a2a/federationTypes';
import { buildA2AAuthJSON, A2A_AUTH_TYPE_OPTIONS } from '../../features/a2a/authUtils';

const props = defineProps<{
  loading: boolean;
  discovering: boolean;
  preview: A2AAgentCard | null;
  orgs: FederationOrg[];
}>();

const emit = defineEmits<{
  register: [payload: RegisterRemoteAgentInput];
  update: [payload: { id: string; input: UpdateRemoteAgentInput }];
  discover: [payload: DiscoverRemoteInput];
}>();

const { t } = useI18n();

const open = ref(false);
const editTarget = ref<A2ARemoteAgent | null>(null);
const isEdit = computed(() => editTarget.value !== null);

const showSecret = ref(false);
const authSecret = ref('');
const form = reactive({
  workspace: '',
  remote_url: '',
  display_name: '',
  auth_type: 'none',
  org_id: '',
  enabled: true,
});
const mtls = reactive({ cert_file: '', key_file: '', ca_file: '' });

const authTypeOptions = A2A_AUTH_TYPE_OPTIONS;
const orgOptions = computed(() => [
  { label: t('connect.a2a.remoteOrgNone'), value: '' },
  ...props.orgs.map((o) => ({ label: `${o.name || o.domain} (${o.domain})`, value: o.id })),
]);

function openCreate(defaultOrgId = '') {
  editTarget.value = null;
  resetForm();
  form.org_id = defaultOrgId;
  open.value = true;
}

function openEdit(agent: A2ARemoteAgent) {
  editTarget.value = agent;
  form.remote_url = agent.remote_url;
  form.display_name = agent.display_name || '';
  form.workspace = agent.workspace || '';
  form.org_id = agent.org_id || '';
  form.enabled = agent.enabled;
  open.value = true;
}

function close() {
  open.value = false;
}

function onToggle(v: boolean) {
  open.value = v;
}

function onDiscover() {
  emit('discover', {
    remote_url: form.remote_url.trim(),
    auth_type: form.auth_type,
    auth_config_json: buildA2AAuthJSON(form.auth_type ?? 'none', authSecret.value, mtls),
  });
}

function onSubmit() {
  if (editTarget.value) {
    emit('update', {
      id: editTarget.value.id,
      input: {
        display_name: form.display_name.trim(),
        workspace: form.workspace.trim(),
        org_id: form.org_id,
        enabled: form.enabled,
      },
    });
    return;
  }
  emit('register', {
    workspace: form.workspace.trim(),
    remote_url: form.remote_url.trim(),
    display_name: form.display_name.trim(),
    auth_type: form.auth_type,
    auth_config_json: buildA2AAuthJSON(form.auth_type ?? 'none', authSecret.value, mtls),
    enabled: true,
    org_id: form.org_id,
  });
}

function resetForm() {
  form.workspace = '';
  form.remote_url = '';
  form.display_name = '';
  form.auth_type = 'none';
  form.org_id = '';
  form.enabled = true;
  authSecret.value = '';
  mtls.cert_file = '';
  mtls.key_file = '';
  mtls.ca_file = '';
}

defineExpose({ openCreate, openEdit, close, resetForm });
</script>
