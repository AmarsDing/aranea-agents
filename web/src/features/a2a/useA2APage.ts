import { i18n as workflowI18n } from '../../i18n';
import { computed, onMounted, reactive, ref } from 'vue';
import { storeToRefs } from 'pinia';
import { useQuasar } from 'quasar';
import { confirm } from '../../composables/useAppConfirm';
import type {
  A2AAgentCard,
  A2AInvokeResult,
  A2ARemoteAgent,
  RegisterRemoteAgentInput,
  UpdateRemoteAgentInput,
  DiscoverRemoteInput,
} from './types';
import { useA2AStore } from '../../stores/a2a';
import { A2A_AUDIT_PAGE_SIZE_DEFAULT } from '../constants/queryLimits';
import { isForbiddenApiError } from '../../utils/kratosError';

import {
  A2A_AUDIT_TABLE_COLUMNS,
  A2A_CARD_TABLE_COLUMNS,
  A2A_GATEWAY_TABLE_COLUMNS,
  A2A_REMOTE_TABLE_COLUMNS,
} from './a2aTableUi';

export function useA2APage() {
  const $q = useQuasar();
  const a2aStore = useA2AStore();
  const {
    agentCards: agents,
    auditLog: auditRows,
    auditTotal,
    remoteAgents,
    gatewayEntries,
    loading,
    runtimeConfig,
    runtimeConfigError,
  } = storeToRefs(a2aStore);

  const tab = ref('discover');
  const auditPage = ref(1);
  const auditPageSize = ref(A2A_AUDIT_PAGE_SIZE_DEFAULT);
  const auditCallerAgentId = ref('');
  const auditCalleeAgentId = ref('');
  const auditLoading = ref(false);
  const invokeLoading = ref(false);
  const remoteLoading = ref(false);
  const remoteDiscoverLoading = ref(false);
  const remoteRegisterLoading = ref(false);
  const probingRemoteId = ref('');
  const updatingRemoteId = ref('');
  const gatewayLoading = ref(false);
  const error = ref('');
  /** 列表接口 403：页面据此渲染 forbidden 态（无重试）。 */
  const forbidden = ref(false);
  const invokeResult = ref<A2AInvokeResult | null>(null);
  const remotePreview = ref<A2AAgentCard | null>(null);

  const discoverWorkspace = ref('');
  const discoverCapability = ref('');
  const remoteWorkspace = ref('');
  const gatewayWorkspace = ref('');
  const gatewayCapability = ref('');
  const gatewayCheckHealth = ref(false);
  const invokeForm = ref({
    callee_agent_id: '',
    capability: '',
    payload_json: '{}',
    timeout_seconds: 30,
    workspace: '',
  });

  const cardColumns = A2A_CARD_TABLE_COLUMNS;
  const remoteColumns = A2A_REMOTE_TABLE_COLUMNS;
  const auditColumns = A2A_AUDIT_TABLE_COLUMNS;
  const gatewayColumns = A2A_GATEWAY_TABLE_COLUMNS;

  const discoverHasFilter = computed(() =>
    Boolean((discoverWorkspace.value ?? '').trim() || (discoverCapability.value ?? '').trim()),
  );
  const localExposedCount = computed(() => agents.value.filter((a) => a.source !== 'remote').length);
  const remoteExposedCount = computed(() => agents.value.filter((a) => a.source === 'remote').length);

  function auditStatusColor(status: string) {
    if (status === 'success') return 'positive';
    if (status === 'error' || status === 'timeout') return 'negative';
    return 'grey';
  }

  async function loadDiscover() {
    error.value = '';
    forbidden.value = false;
    try {
      await a2aStore.discover({
        workspace: (discoverWorkspace.value ?? '').trim(),
        capability: (discoverCapability.value ?? '').trim(),
      });
    } catch (e) {
      forbidden.value = isForbiddenApiError(e);
      error.value = e instanceof Error ? e.message : '发现失败';
    }
  }

  async function loadRemote() {
    remoteLoading.value = true;
    error.value = '';
    forbidden.value = false;
    try {
      await a2aStore.loadRemoteAgents((remoteWorkspace.value ?? '').trim());
    } catch (e) {
      forbidden.value = isForbiddenApiError(e);
      error.value = e instanceof Error ? e.message : '加载远程注册失败';
    } finally {
      remoteLoading.value = false;
    }
  }

  async function loadAudit() {
    auditLoading.value = true;
    error.value = '';
    forbidden.value = false;
    try {
      const limit = auditPageSize.value;
      let page = auditPage.value;
      const knownMax = Math.max(1, Math.ceil(Math.max(0, auditTotal.value) / limit) || 1);
      if (auditTotal.value > 0 && page > knownMax) {
        page = knownMax;
        auditPage.value = page;
      }
      const auditParams = {
        caller_agent_id: (auditCallerAgentId.value ?? '').trim(),
        callee_agent_id: (auditCalleeAgentId.value ?? '').trim(),
        limit,
        offset: (page - 1) * limit,
      };
      await a2aStore.loadAudit(auditParams);
      const maxPage = Math.max(1, Math.ceil(Math.max(0, auditTotal.value) / limit));
      if (auditPage.value > maxPage) {
        auditPage.value = maxPage;
        await a2aStore.loadAudit({ ...auditParams, offset: (auditPage.value - 1) * limit });
      }
    } catch (e) {
      forbidden.value = isForbiddenApiError(e);
      error.value = e instanceof Error ? e.message : '加载审计失败';
    } finally {
      auditLoading.value = false;
    }
  }

  function onAuditSearch() {
    auditPage.value = 1;
    void loadAudit();
  }

  function resetAuditFilters() {
    auditCallerAgentId.value = '';
    auditCalleeAgentId.value = '';
    auditPage.value = 1;
    void loadAudit();
  }

  function onAuditPage(page: number) {
    if (page === auditPage.value) return;
    auditPage.value = page;
    void loadAudit();
  }

  function onAuditPageSize(pageSize: number) {
    if (pageSize === auditPageSize.value && auditPage.value === 1) {
      void loadAudit();
      return;
    }
    auditPageSize.value = pageSize;
    auditPage.value = 1;
    void loadAudit();
  }

  async function submitInvoke() {
    const callee = (invokeForm.value.callee_agent_id ?? '').trim();
    const capability = (invokeForm.value.capability ?? '').trim();
    if (!callee || !capability) {
      $q.notify({ type: 'warning', message: '请填写 Agent ID 与 Capability' });
      return;
    }
    const rawPayload = (invokeForm.value.payload_json ?? '').trim() || '{}';
    try {
      JSON.parse(rawPayload);
    } catch {
      $q.notify({ type: 'warning', message: workflowI18n.global.t('a2aSource.invalidJson') });
      return;
    }
    invokeLoading.value = true;
    invokeResult.value = null;
    try {
      invokeResult.value = await a2aStore.invoke({
        callee_agent_id: callee,
        capability,
        payload_json: rawPayload,
        timeout_seconds: invokeForm.value.timeout_seconds || 30,
        workspace: (invokeForm.value.workspace ?? '').trim(),
      });
      const status = invokeResult.value.status;
      $q.notify({
        type: status === 'success' ? 'positive' : status === 'error' || status === 'timeout' ? 'negative' : 'info',
        message: workflowI18n.global.t('connect.a2a.invokeResultToast', { status }),
      });
    } catch (e) {
      $q.notify({ type: 'negative', message: e instanceof Error ? e.message : 'Invoke 失败' });
    } finally {
      invokeLoading.value = false;
    }
  }

  /** 注册成功返回 true；失败时表单保留，调用方据此决定是否清空 */
  async function submitRemoteRegister(input: RegisterRemoteAgentInput): Promise<boolean> {
    if (!input.remote_url?.trim()) {
      $q.notify({ type: 'warning', message: '请填写远程 URL' });
      return false;
    }
    remoteRegisterLoading.value = true;
    try {
      await a2aStore.registerRemote(input);
      remotePreview.value = null;
      $q.notify({ type: 'positive', message: '远程 Agent 已注册' });
      await loadRemote();
      await loadDiscover();
      return true;
    } catch (e) {
      $q.notify({ type: 'negative', message: e instanceof Error ? e.message : '注册失败' });
      return false;
    } finally {
      remoteRegisterLoading.value = false;
    }
  }

  async function previewRemote(input: DiscoverRemoteInput) {
    if (!input.remote_url?.trim()) {
      $q.notify({ type: 'warning', message: '请填写远程 URL' });
      return;
    }
    remoteDiscoverLoading.value = true;
    remotePreview.value = null;
    try {
      remotePreview.value = await a2aStore.previewRemote(input);
    } catch (e) {
      $q.notify({ type: 'negative', message: e instanceof Error ? e.message : 'Discover 失败' });
    } finally {
      remoteDiscoverLoading.value = false;
    }
  }

  async function submitRemoteUpdate(id: string, input: UpdateRemoteAgentInput): Promise<boolean> {
    updatingRemoteId.value = id;
    try {
      await a2aStore.updateRemote(id, input);
      $q.notify({ type: 'positive', message: workflowI18n.global.t('connect.a2a.remoteUpdated') });
      await loadDiscover();
      return true;
    } catch (e) {
      $q.notify({
        type: 'negative',
        message: e instanceof Error ? e.message : workflowI18n.global.t('connect.a2a.updateFailed'),
      });
      return false;
    } finally {
      updatingRemoteId.value = '';
    }
  }

  async function toggleRemoteEnabled(agent: A2ARemoteAgent, enabled: boolean) {
    await submitRemoteUpdate(agent.id, { enabled });
  }

  async function probeRemote(agent: A2ARemoteAgent) {
    probingRemoteId.value = agent.id;
    try {
      const updated = await a2aStore.probeRemote(agent.id);
      if (updated.healthy) {
        $q.notify({ type: 'positive', message: workflowI18n.global.t('connect.a2a.probeOk') });
      } else {
        $q.notify({
          type: 'warning',
          message: workflowI18n.global.t('connect.a2a.probeFail', {
            error: updated.last_health_error || workflowI18n.global.t('connect.a2a.unreachable'),
          }),
        });
      }
      await loadDiscover();
    } catch (e) {
      $q.notify({
        type: 'negative',
        message: e instanceof Error ? e.message : workflowI18n.global.t('connect.a2a.probeFailed'),
      });
    } finally {
      probingRemoteId.value = '';
    }
  }

  async function removeRemote(id: string) {
    remoteLoading.value = true;
    try {
      await a2aStore.removeRemote(id);
      $q.notify({ type: 'positive', message: '已删除' });
      await loadRemote();
      await loadDiscover();
    } catch (e) {
      $q.notify({ type: 'negative', message: e instanceof Error ? e.message : '删除失败' });
    } finally {
      remoteLoading.value = false;
    }
  }

  async function confirmRemoveRemote(id: string, name: string) {
    const ok = await confirm({
      title: '确认删除',
      message: workflowI18n.global.t('a2aSource.confirmDeleteRemote', { name: name || id }),
      tone: 'danger',
    });
    if (!ok) return;
    await removeRemote(id);
  }

  async function loadGateway() {
    gatewayLoading.value = true;
    error.value = '';
    forbidden.value = false;
    try {
      await a2aStore.loadGateway({
        workspace: (gatewayWorkspace.value ?? '').trim(),
        capability: (gatewayCapability.value ?? '').trim(),
        checkHealth: gatewayCheckHealth.value,
      });
    } catch (e) {
      forbidden.value = isForbiddenApiError(e);
      error.value = e instanceof Error ? e.message : 'Gateway 发现失败';
    } finally {
      gatewayLoading.value = false;
    }
  }

  function reload() {
    if (tab.value === 'discover') void loadDiscover();
    else if (tab.value === 'audit') void loadAudit();
    else if (tab.value === 'remote') void loadRemote();
    else if (tab.value === 'gateway') void loadGateway();
    else if (tab.value === 'invoke') void loadDiscover();
  }

  onMounted(() => {
    void loadDiscover();
    void loadAudit();
    void loadRemote();
    void a2aStore.loadRuntimeConfig();
  });

  return {
    // Shared
    tab,
    error,
    forbidden,
    loading,
    reload,
    runtimeConfig,
    runtimeConfigError,
    reloadRuntimeConfig: a2aStore.loadRuntimeConfig,

    // Discover tab
    discover: reactive({
      agents,
      discoverWorkspace,
      discoverCapability,
      discoverHasFilter,
      localExposedCount,
      remoteExposedCount,
      cardColumns,
      loadDiscover,
    }),

    // Invoke tab
    invoke: reactive({
      invokeForm,
      invokeLoading,
      invokeResult,
      submitInvoke,
    }),

    // Audit tab
    audit: reactive({
      auditRows,
      auditTotal,
      auditLoading,
      auditColumns,
      auditStatusColor,
      auditCallerAgentId,
      auditCalleeAgentId,
      auditPage,
      auditPageSize,
      onAuditSearch,
      resetAuditFilters,
      onAuditPage,
      onAuditPageSize,
      loadAudit,
    }),

    // Remote tab
    remote: reactive({
      remoteAgents,
      remoteWorkspace,
      remoteLoading,
      remoteDiscoverLoading,
      remoteRegisterLoading,
      probingRemoteId,
      updatingRemoteId,
      remotePreview,
      remoteColumns,
      loadRemote,
      submitRemoteRegister,
      submitRemoteUpdate,
      toggleRemoteEnabled,
      probeRemote,
      previewRemote,
      removeRemote,
      confirmRemoveRemote,
    }),

    // Gateway tab
    gateway: reactive({
      gatewayEntries,
      gatewayWorkspace,
      gatewayCapability,
      gatewayCheckHealth,
      gatewayLoading,
      gatewayColumns,
      loadGateway,
    }),
  };
}
