<template>
  <!--
    Harness › 连接 › 跨实例协作：
    公开端点条 → 关键数条 → 单行页签/子页签/操作栏 → 目录 / 接入对端 / 试调用 / 调用记录。
  -->
  <q-page class="app-standard-page cap-page a2a-page">
    <AppStatePanel v-if="forbidden && !hasAnyData" variant="forbidden" />

    <template v-else>
      <A2ARuntimeConfigBanner :config="runtimeConfig" :error="runtimeConfigError" @retry="reloadRuntimeConfig" />

      <CapStats :stats="stats" :label="t('connect.common.stripLabel')" :active="activeStatKey" @pick="pickStat" />

      <div class="cap-bar a2a-nav-bar">
        <div class="cap-seg" role="tablist" :aria-label="t('menu.a2a')">
          <button
            v-for="item in tabs"
            :key="item.key"
            type="button"
            role="tab"
            :aria-selected="tab === item.key"
            :aria-pressed="tab === item.key"
            @click="tab = item.key"
          >
            {{ item.label }}
          </button>
        </div>
        <span class="cap-bar__spacer" />
        <div class="a2a-nav-bar__right">
          <div v-if="subTabs.length" class="cap-seg" role="group">
            <button
              v-for="item in subTabs"
              :key="item.key"
              type="button"
              :aria-pressed="sub[tab] === item.key"
              @click="sub[tab] = item.key"
            >
              {{ item.label }}
            </button>
          </div>
          <button type="button" class="app-hint-btn" :aria-label="t('menu.a2a')">
            <q-icon name="error_outline" size="16px" aria-hidden="true" />
            <q-tooltip anchor="bottom middle" self="top middle" :offset="[0, 8]" max-width="380px">
              {{ t('connect.a2a.directoryWhat') }} {{ t('connect.a2a.directoryEmpty') }}
            </q-tooltip>
          </button>
          <q-btn
            flat
            dense
            round
            icon="refresh"
            :loading="activeLoading"
            :aria-label="t('connect.common.refresh')"
            @click="onReload"
          >
            <q-tooltip>{{ t('connect.common.refresh') }}</q-tooltip>
          </q-btn>
        </div>
      </div>

      <AppStatePanel
        v-if="error"
        variant="partial"
        dense
        :description="error"
        :action-label="t('shell.common.retry')"
        action-icon="refresh"
        @action="onReload"
      />

      <!-- 1. 目录（能力清单 / 端点与健康） -->
      <template v-if="tab === 'directory'">
        <section
          v-if="sub.directory === 'list' && !discover.agents.length && !loading && !discover.discoverHasFilter"
          class="ch-empty a2a-empty"
          :aria-label="t('connect.a2a.guideTitle')"
        >
          <header class="ch-empty__head">
            <div class="ch-empty__lead">
              <span class="ch-empty__icon" aria-hidden="true">
                <q-icon name="hub" size="20px" />
              </span>
              <div class="ch-empty__title-group">
                <div class="ch-empty__title-row">
                  <h2 class="ch-empty__title">{{ t('connect.a2a.guideTitle') }}</h2>
                  <button type="button" class="app-hint-btn" :aria-label="t('connect.a2a.guideTitle')">
                    <q-icon name="error_outline" size="15px" aria-hidden="true" />
                    <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="380px">
                      {{ t('connect.a2a.directoryEmpty') }}
                    </q-tooltip>
                  </button>
                </div>
                <ol class="ch-empty__steps" role="list">
                  <li v-for="(step, idx) in guideSteps" :key="step.short" class="ch-empty__step">
                    <span class="ch-empty__step-num cx-num">{{ idx + 1 }}</span>
                    <span class="ch-empty__step-label">{{ step.short }}</span>
                    <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="320px">
                      {{ step.detail }}
                    </q-tooltip>
                    <q-icon
                      v-if="idx < guideSteps.length - 1"
                      name="chevron_right"
                      size="14px"
                      class="ch-empty__step-sep"
                      aria-hidden="true"
                    />
                  </li>
                </ol>
              </div>
            </div>
            <div class="cap-bar__actions">
              <q-btn
                outline
                dense
                no-caps
                color="primary"
                icon="smart_toy"
                :label="t('connect.a2a.guideGoAgents')"
                to="/agents"
              />
              <q-btn
                outline
                dense
                no-caps
                color="primary"
                icon="domain_add"
                :label="t('connect.a2a.guideAddOrg')"
                @click="jumpToRegisterOrg"
              />
              <q-btn
                unelevated
                dense
                no-caps
                color="primary"
                icon="add"
                :label="t('connect.a2a.guideAddRemote')"
                @click="jumpToAddRemote"
              />
            </div>
          </header>
        </section>

        <A2ADiscoverPanel
          v-else-if="sub.directory === 'list'"
          v-model:workspace="discover.discoverWorkspace"
          v-model:capability="discover.discoverCapability"
          :agents="discover.agents"
          :loading="loading"
          :columns="discover.cardColumns"
          @discover="discover.loadDiscover"
          @try-invoke="onQuickDirectInvoke"
        />

        <A2AGatewayPanel
          v-else
          v-model:workspace="gateway.gatewayWorkspace"
          v-model:capability="gateway.gatewayCapability"
          v-model:check-health="gateway.gatewayCheckHealth"
          :entries="gateway.gatewayEntries"
          :loading="gateway.gatewayLoading"
          :columns="gateway.gatewayColumns"
          @discover="gateway.loadGateway"
          @try-invoke="onQuickDirectInvoke"
        />
      </template>

      <!-- 2. 接入对端（远程 Agent / 联邦组织 / 联邦目录） -->
      <template v-else-if="tab === 'peers'">
        <div v-if="sub.peers === 'remote'" class="a2a-panel">
          <AppPageToolbar>
            <q-input
              v-model="remote.remoteWorkspace"
              class="app-page-toolbar__field"
              dense
              outlined
              clearable
              :label="t('connect.a2a.remoteFilterWorkspace')"
              @keyup.enter="remote.loadRemote"
            />
            <template #actions>
              <q-btn
                flat
                dense
                round
                icon="restart_alt"
                :aria-label="t('connect.common.clearFilter')"
                @click="resetRemoteFilter"
              >
                <q-tooltip>{{ t('connect.common.clearFilter') }}</q-tooltip>
              </q-btn>
              <q-btn
                outline
                dense
                no-caps
                color="primary"
                icon="search"
                label="查询"
                :loading="remote.remoteLoading"
                @click="remote.loadRemote"
              />
              <q-btn
                unelevated
                dense
                no-caps
                color="primary"
                icon="add"
                :label="t('connect.a2a.addRemote')"
                @click="remoteAgentPanelRef?.openCreate()"
              />
            </template>
          </AppPageToolbar>

          <AppRegistryTable
            row-key="id"
            :rows="remote.remoteAgents"
            :columns="remote.remoteColumns"
            :loading="remote.remoteLoading"
            hide-pagination
            :pagination="{ rowsPerPage: 0 }"
            no-data-label="暂无已接入的远程 Agent"
          >
            <template #body-cell-display_name="slotProps">
              <q-td :props="slotProps">
                <div class="app-registry-cell-primary ellipsis">
                  {{ slotProps.row.display_name || slotProps.row.remote_url || '—' }}
                </div>
                <AppRegistryHoverTip :text="slotProps.row.remote_url" empty-label="—">
                  <span class="a2a-cell-sub cx-num ellipsis">{{ slotProps.row.remote_url || '—' }}</span>
                </AppRegistryHoverTip>
              </q-td>
            </template>
            <template #body-cell-org_id="slotProps">
              <q-td :props="slotProps">
                <span v-if="slotProps.row.org_id" class="a2a-org-tag">
                  <q-icon name="apartment" size="13px" aria-hidden="true" />
                  {{ resolveOrgName(slotProps.row.org_id) }}
                </span>
                <span v-else class="cx-inspect__empty">独立接入</span>
              </q-td>
            </template>
            <template #body-cell-workspace="slotProps">
              <q-td :props="slotProps">
                <span class="app-registry-cell-sub cx-num ellipsis">{{ slotProps.row.workspace || 'default' }}</span>
              </q-td>
            </template>
            <template #body-cell-auth_type="slotProps">
              <q-td :props="slotProps">
                {{ a2aAuthTypeLabel(slotProps.row.auth_type) }}
              </q-td>
            </template>
            <template #body-cell-enabled="slotProps">
              <q-td :props="slotProps">
                <q-toggle
                  :model-value="slotProps.row.enabled"
                  dense
                  :disable="remote.updatingRemoteId === slotProps.row.id"
                  :aria-label="slotProps.row.enabled ? t('connect.common.disable') : t('connect.common.enable')"
                  @update:model-value="onToggleRemoteEnabled(slotProps.row, Boolean($event))"
                />
              </q-td>
            </template>
            <template #body-cell-healthy="slotProps">
              <q-td :props="slotProps">
                <AppStatusChip
                  v-if="slotProps.row.last_health_at"
                  :status="slotProps.row.healthy ? 'healthy' : 'unhealthy'"
                  :tooltip="slotProps.row.last_health_error || formatA2ATime(slotProps.row.last_health_at)"
                />
                <span v-else class="cx-inspect__empty">{{ t('connect.a2a.unprobed') }}</span>
              </q-td>
            </template>
            <template #body-cell-actions="slotProps">
              <q-td :props="slotProps">
                <div class="app-registry-cell-actions">
                  <q-btn
                    flat
                    dense
                    round
                    color="primary"
                    icon="radar"
                    :loading="remote.probingRemoteId === slotProps.row.id"
                    :aria-label="t('connect.a2a.probeHealth')"
                    @click="onProbeRemote(slotProps.row)"
                  >
                    <q-tooltip>{{ t('connect.a2a.probeHealth') }}</q-tooltip>
                  </q-btn>
                  <q-btn
                    flat
                    dense
                    round
                    color="primary"
                    icon="edit"
                    :aria-label="t('connect.common.edit')"
                    @click="remoteAgentPanelRef?.openEdit(slotProps.row)"
                  >
                    <q-tooltip>{{ t('connect.common.edit') }}</q-tooltip>
                  </q-btn>
                  <q-btn
                    flat
                    dense
                    round
                    color="negative"
                    icon="delete"
                    :aria-label="t('connect.common.remove')"
                    @click="remote.confirmRemoveRemote(slotProps.row.id, slotProps.row.display_name)"
                  >
                    <q-tooltip>{{ t('connect.common.remove') }}</q-tooltip>
                  </q-btn>
                </div>
              </q-td>
            </template>
          </AppRegistryTable>
        </div>

        <FederationOrgPanel
          v-else-if="sub.peers === 'orgs'"
          ref="federationOrgPanelRef"
          :orgs="fedOrgs.list"
          :policies-by-callee="fedPolicies.byCalleeOrgId"
          :loading="fedOrgs.orgsLoading"
          :register-loading="fedOrgs.registerLoading"
          :policy-saving="fedPolicies.saving"
          :syncing-org-id="fedOrgs.syncingOrgId"
          :columns="fedOrgs.orgColumns"
          @register="onFedRegister"
          @set-trust="fedOrgs.submitSetTrust"
          @save-policy="onFedSavePolicy"
          @delete-policy="onFedDeletePolicy"
          @sync="fedOrgs.syncOrg"
          @remove="fedOrgs.confirmRemoveOrg"
        />

        <FederationDirectoryPanel
          v-else
          v-model:capability="fedDirectory.dirCapability"
          v-model:org-id="fedDirectory.dirOrgId"
          :entries="fedDirectory.entries"
          :orgs="fedOrgs.list"
          :loading="fedDirectory.dirLoading"
          :columns="fedDirectory.dirColumns"
          @search="fedDirectory.loadDirectory"
          @try-invoke="onQuickFederatedInvoke"
        />
      </template>

      <!-- 3. 试调用（直接调用 / 经联邦治理） -->
      <template v-else-if="tab === 'invoke'">
        <A2AInvokePanel
          v-if="sub.invoke === 'direct'"
          v-model:callee-agent-id="invoke.invokeForm.callee_agent_id"
          v-model:capability="invoke.invokeForm.capability"
          v-model:payload-json="invoke.invokeForm.payload_json"
          v-model:timeout-seconds="invoke.invokeForm.timeout_seconds"
          v-model:workspace="invoke.invokeForm.workspace"
          :discovered-agents="discover.agents"
          :loading="invoke.invokeLoading"
          :result="invoke.invokeResult"
          @invoke="onDirectInvoke"
        />
        <FederationInvokePanel
          v-else
          v-model:org-id="fedInvoke.invokeForm.org_id"
          v-model:agent-id="fedInvoke.invokeForm.agent_id"
          v-model:capability="fedInvoke.invokeForm.capability"
          v-model:payload-json="fedInvoke.invokeForm.payload_json"
          v-model:timeout-seconds="fedInvoke.invokeForm.timeout_seconds"
          :entries="fedDirectory.entries"
          :loading="fedInvoke.invokeLoading"
          :result="fedInvoke.invokeResult"
          @invoke="fedInvoke.submitInvoke"
        />
      </template>

      <!-- 4. 调用记录（A2A 调用 / 联邦调用） -->
      <template v-else>
        <A2AAuditPanel
          v-if="sub.audit === 'direct'"
          v-model:caller-agent-id="audit.auditCallerAgentId"
          v-model:callee-agent-id="audit.auditCalleeAgentId"
          :page="audit.auditPage"
          :page-size="audit.auditPageSize"
          :rows="audit.auditRows"
          :total="audit.auditTotal"
          :loading="audit.auditLoading"
          :columns="audit.auditColumns"
          @search="audit.onAuditSearch"
          @reset="audit.resetAuditFilters"
          @page-change="audit.onAuditPage"
          @page-size-change="audit.onAuditPageSize"
        />
        <FederationAuditPanel
          v-else
          v-model:callee-org-id="fedAudit.auditFilters.callee_org_id"
          v-model:decision="fedAudit.auditFilters.decision"
          v-model:status="fedAudit.auditFilters.status"
          :rows="fedAudit.log.items"
          :orgs="fedOrgs.list"
          :total="fedAudit.log.total"
          :loading="fedAudit.auditLoading"
          :columns="fedAudit.auditColumns"
          :page="fedAudit.auditPage"
          :page-size="fedAudit.auditPageSize"
          @search="fedAudit.onAuditSearch"
          @page-change="fedAudit.onAuditPage"
          @page-size-change="fedAudit.onAuditPageSize"
        />
      </template>

      <!-- 远程 Agent 注册 / 编辑弹框（全局挂载以便从空态直接拉起） -->
      <A2ARemoteAgentPanel
        ref="remoteAgentPanelRef"
        :loading="remote.remoteRegisterLoading || Boolean(remote.updatingRemoteId)"
        :discovering="remote.remoteDiscoverLoading"
        :preview="remote.remotePreview"
        :orgs="fedOrgs.list"
        @register="onRemoteRegister"
        @update="onRemoteUpdate"
        @discover="remote.previewRemote"
      />
    </template>
  </q-page>
</template>

<script setup lang="ts">
import { computed, nextTick, reactive, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import AppStatePanel from '../components/common/AppStatePanel.vue';
import AppStatusChip from '../components/common/AppStatusChip.vue';
import AppPageToolbar from '../components/layout/AppPageToolbar.vue';
import AppRegistryTable from '../components/layout/AppRegistryTable.vue';
import AppRegistryHoverTip from '../components/layout/AppRegistryHoverTip.vue';
import CapStats from '../components/capability/CapStats.vue';
import A2ADiscoverPanel from '../components/a2a/A2ADiscoverPanel.vue';
import A2AAuditPanel from '../components/a2a/A2AAuditPanel.vue';
import A2AInvokePanel from '../components/a2a/A2AInvokePanel.vue';
import A2ARemoteAgentPanel from '../components/a2a/A2ARemoteAgentPanel.vue';
import A2ARuntimeConfigBanner from '../components/a2a/A2ARuntimeConfigBanner.vue';
import A2AGatewayPanel from '../components/a2a/A2AGatewayPanel.vue';
import FederationOrgPanel from '../components/a2a/federation/FederationOrgPanel.vue';
import FederationDirectoryPanel from '../components/a2a/federation/FederationDirectoryPanel.vue';
import FederationInvokePanel from '../components/a2a/federation/FederationInvokePanel.vue';
import FederationAuditPanel from '../components/a2a/federation/FederationAuditPanel.vue';
import { useA2APage } from '../features/a2a/useA2APage';
import { useFederationPage } from '../features/a2a/useFederationPage';
import { a2aAuthTypeLabel, formatA2ATime } from '../features/a2a/a2aTableUi';
import type {
  A2AAgentCard,
  A2ARemoteAgent,
  RegisterRemoteAgentInput,
  UpdateRemoteAgentInput,
} from '../features/a2a/types';
import type {
  FederationAgentEntry,
  RegisterFederationOrgInput,
  UpsertFederationPolicyInput,
} from '../features/a2a/federationTypes';

type TabKey = 'directory' | 'peers' | 'invoke' | 'audit';

const { t } = useI18n();
const {
  error,
  forbidden,
  loading,
  reload,
  runtimeConfig,
  runtimeConfigError,
  reloadRuntimeConfig,
  discover,
  invoke,
  audit,
  remote,
  gateway,
} = useA2APage();
const {
  fedTab,
  reload: reloadFederation,
  orgs: fedOrgs,
  policies: fedPolicies,
  directory: fedDirectory,
  invoke: fedInvoke,
  audit: fedAudit,
} = useFederationPage();

const tab = ref<TabKey>('directory');
const sub = reactive<Record<TabKey, string>>({
  directory: 'list',
  peers: 'remote',
  invoke: 'direct',
  audit: 'direct',
});

const tabs = computed(() => [
  { key: 'directory' as const, label: t('connect.a2a.tabDirectory') },
  { key: 'peers' as const, label: t('connect.a2a.tabPeers') },
  { key: 'invoke' as const, label: t('connect.a2a.tabInvoke') },
  { key: 'audit' as const, label: t('connect.a2a.tabAudit') },
]);

const subTabs = computed(() => {
  const map: Record<TabKey, Array<{ key: string; label: string }>> = {
    directory: [
      { key: 'list', label: t('connect.a2a.dirList') },
      { key: 'gateway', label: t('connect.a2a.dirGateway') },
    ],
    peers: [
      { key: 'remote', label: t('connect.a2a.peersRemote') },
      { key: 'orgs', label: t('connect.a2a.peersOrgs') },
      { key: 'directory', label: t('connect.a2a.peersDirectory') },
    ],
    invoke: [
      { key: 'direct', label: t('connect.a2a.invokeDirect') },
      { key: 'federated', label: t('connect.a2a.invokeFederated') },
    ],
    audit: [
      { key: 'direct', label: t('connect.a2a.auditDirect') },
      { key: 'federated', label: t('connect.a2a.auditFederated') },
    ],
  };
  return map[tab.value];
});

const guideSteps = computed(() => [
  { short: t('connect.a2a.guideStepShort1'), detail: t('connect.a2a.guideStep1') },
  { short: t('connect.a2a.guideStepShort2'), detail: t('connect.a2a.guideStep2') },
  { short: t('connect.a2a.guideStepShort3'), detail: t('connect.a2a.guideStep3') },
]);

const stats = computed(() => [
  {
    key: 'directory',
    label: t('connect.a2a.statLocal'),
    value: discover.localExposedCount,
    sub: t('connect.a2a.statLocalSub', { local: discover.localExposedCount, remote: discover.remoteExposedCount }),
    clickable: true,
  },
  {
    key: 'peers',
    label: t('connect.a2a.statRemote'),
    value: remote.remoteAgents.length,
    clickable: true,
  },
  {
    key: 'peers-orgs',
    label: t('connect.a2a.statOrgs'),
    value: fedOrgs.list.length,
    clickable: true,
  },
  {
    key: 'audit',
    label: t('connect.a2a.statCalls'),
    value: audit.auditTotal + fedAudit.log.total,
    sub: t('connect.a2a.statCallsSub', { direct: audit.auditTotal, federated: fedAudit.log.total }),
    clickable: true,
  },
]);

const activeStatKey = computed(() => {
  if (tab.value === 'directory') return 'directory';
  if (tab.value === 'peers') return sub.peers === 'orgs' ? 'peers-orgs' : 'peers';
  if (tab.value === 'audit') return 'audit';
  return '';
});

function pickStat(key: string) {
  if (key === 'directory') {
    tab.value = 'directory';
    sub.directory = 'list';
  } else if (key === 'peers') {
    tab.value = 'peers';
    sub.peers = 'remote';
  } else if (key === 'peers-orgs') {
    tab.value = 'peers';
    sub.peers = 'orgs';
  } else if (key === 'audit') {
    tab.value = 'audit';
    sub.audit = 'direct';
  }
}

const remoteAgentPanelRef = ref<InstanceType<typeof A2ARemoteAgentPanel> | null>(null);
const federationOrgPanelRef = ref<InstanceType<typeof FederationOrgPanel> | null>(null);

const orgNameMap = computed(() => {
  const m = new Map<string, string>();
  for (const o of fedOrgs.list) {
    m.set(o.id, o.name || o.domain);
  }
  return m;
});

function resolveOrgName(orgId: string): string {
  return orgNameMap.value.get(orgId) ?? orgId;
}

const hasAnyData = computed(
  () =>
    discover.agents.length > 0 ||
    gateway.gatewayEntries.length > 0 ||
    remote.remoteAgents.length > 0 ||
    fedOrgs.list.length > 0 ||
    fedDirectory.entries.length > 0 ||
    fedAudit.log.items.length > 0 ||
    audit.auditRows.length > 0,
);

watch(
  () => [tab.value, sub[tab.value]] as const,
  ([key, subKey]) => {
    if (key === 'peers' && subKey !== 'remote') fedTab.value = subKey === 'orgs' ? 'orgs' : 'directory';
    else if (key === 'invoke' && subKey === 'federated') fedTab.value = 'invoke';
    else if (key === 'audit' && subKey === 'federated') fedTab.value = 'audit';
    if (key === 'directory' && subKey === 'gateway' && !gateway.gatewayEntries.length) void gateway.loadGateway();
  },
);

const onFederation = computed(
  () =>
    (tab.value === 'peers' && sub.peers !== 'remote') || (tab.value !== 'directory' && sub[tab.value] === 'federated'),
);

const activeLoading = computed(() => {
  if (onFederation.value) {
    if (tab.value === 'peers') return sub.peers === 'orgs' ? fedOrgs.orgsLoading : fedDirectory.dirLoading;
    if (tab.value === 'audit') return fedAudit.auditLoading;
    return fedDirectory.dirLoading;
  }
  if (tab.value === 'directory') return sub.directory === 'gateway' ? gateway.gatewayLoading : loading.value;
  if (tab.value === 'peers') return remote.remoteLoading;
  if (tab.value === 'audit') return audit.auditLoading;
  return loading.value;
});

function onReload() {
  if (runtimeConfigError.value) void reloadRuntimeConfig();
  if (onFederation.value) reloadFederation();
  else if (tab.value === 'directory')
    void (sub.directory === 'gateway' ? gateway.loadGateway() : discover.loadDiscover());
  else if (tab.value === 'peers') void remote.loadRemote();
  else if (tab.value === 'audit') void audit.loadAudit();
  else reload();
}

function resetRemoteFilter() {
  remote.remoteWorkspace = '';
  void remote.loadRemote();
}

function jumpToAddRemote() {
  tab.value = 'peers';
  sub.peers = 'remote';
  void nextTick(() => remoteAgentPanelRef.value?.openCreate());
}

function jumpToRegisterOrg() {
  tab.value = 'peers';
  sub.peers = 'orgs';
  void nextTick(() => federationOrgPanelRef.value?.openRegisterDialog());
}

function onQuickDirectInvoke(payload: { card: A2AAgentCard; capability: string }) {
  invoke.invokeForm.callee_agent_id = payload.card.agent_id;
  invoke.invokeForm.capability = payload.capability || payload.card.capabilities[0]?.name || '';
  invoke.invokeForm.workspace = payload.card.workspace || '';
  tab.value = 'invoke';
  sub.invoke = 'direct';
}

function onQuickFederatedInvoke(payload: { entry: FederationAgentEntry; capability: string }) {
  fedInvoke.invokeForm.org_id = payload.entry.org.id;
  fedInvoke.invokeForm.agent_id = payload.entry.remote_agent.id;
  fedInvoke.invokeForm.capability = payload.capability || payload.entry.card.capabilities[0]?.name || '';
  tab.value = 'invoke';
  sub.invoke = 'federated';
}

async function onRemoteRegister(input: RegisterRemoteAgentInput) {
  if (await remote.submitRemoteRegister(input)) {
    remoteAgentPanelRef.value?.resetForm();
    remoteAgentPanelRef.value?.close();
    if (input.org_id) void fedDirectory.loadDirectory();
  }
}

async function onRemoteUpdate(payload: { id: string; input: UpdateRemoteAgentInput }) {
  if (await remote.submitRemoteUpdate(payload.id, payload.input)) {
    remoteAgentPanelRef.value?.close();
    void fedDirectory.loadDirectory();
  }
}

async function onToggleRemoteEnabled(agent: A2ARemoteAgent, enabled: boolean) {
  await remote.toggleRemoteEnabled(agent, enabled);
  if (agent.org_id) void fedDirectory.loadDirectory();
}

async function onProbeRemote(agent: A2ARemoteAgent) {
  await remote.probeRemote(agent);
  if (agent.org_id) void fedDirectory.loadDirectory();
}

async function onFedRegister(input: RegisterFederationOrgInput) {
  const ok = await fedOrgs.submitRegister(input);
  if (ok) federationOrgPanelRef.value?.closeRegisterDialog();
}

async function onFedSavePolicy(input: UpsertFederationPolicyInput) {
  const ok = await fedPolicies.savePolicy(input);
  if (ok) federationOrgPanelRef.value?.closePolicyDialog();
}

async function onFedDeletePolicy(id: string) {
  const ok = await fedPolicies.removePolicy(id);
  if (ok) federationOrgPanelRef.value?.closePolicyDialog();
}

async function onDirectInvoke() {
  await invoke.submitInvoke();
  void audit.loadAudit();
}
</script>
