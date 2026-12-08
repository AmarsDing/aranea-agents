import { defineStore } from 'pinia';
import { ref } from 'vue';
import {
  discoverAgents,
  discoverRemoteAgent,
  deleteRemoteAgent,
  gatewayDiscoverAgents,
  getA2AConfig,
  getAgentCard,
  invokeA2A,
  listA2AAudit,
  listRemoteAgents,
  probeRemoteAgent,
  registerRemoteAgent,
  updateAgentCard,
  updateRemoteAgent,
} from '../../features/a2a/api';
import {
  deleteFederationOrg,
  deleteFederationPolicy,
  discoverFederationAgents,
  invokeFederatedAgent,
  listFederationOrgs,
  listFederationPolicies,
  queryFederationAuditLogs,
  registerFederationOrg,
  setFederationTrustLevel,
  syncFederationOrgCards,
  upsertFederationPolicy,
} from '../../features/a2a/federationApi';
import type {
  FederatedInvokeInput,
  FederatedInvokeResult,
  FederationAgentEntry,
  FederationAuditFilter,
  FederationAuditResult,
  FederationOrg,
  FederationPolicy,
  RegisterFederationOrgInput,
  UpsertFederationPolicyInput,
} from '../../features/a2a/federationTypes';
import type {
  A2AAgentCard,
  A2AAuditEntry,
  A2AGatewayEntry,
  A2AInvokeInput,
  A2AInvokeResult,
  A2ARemoteAgent,
  A2ARuntimeConfig,
  DiscoverParams,
  DiscoverRemoteInput,
  ListAuditParams,
  ListAuditResult,
  RegisterRemoteAgentInput,
  UpdateAgentCardInput,
  UpdateRemoteAgentInput,
} from '../../features/a2a/types';

export const useA2AStore = defineStore('a2a', () => {
  const agentCards = ref<A2AAgentCard[]>([]);
  const auditLog = ref<A2AAuditEntry[]>([]);
  const auditTotal = ref(0);
  const remoteAgents = ref<A2ARemoteAgent[]>([]);
  const gatewayEntries = ref<A2AGatewayEntry[]>([]);
  const loading = ref(false);
  const runtimeConfig = ref<A2ARuntimeConfig | null>(null);
  /** 运行配置探测失败；非空时横幅须显示可重试错误，而不是静默隐藏成「未配置」。 */
  const runtimeConfigError = ref('');

  async function loadRuntimeConfig() {
    runtimeConfigError.value = '';
    try {
      runtimeConfig.value = await getA2AConfig();
    } catch (error) {
      runtimeConfig.value = null;
      runtimeConfigError.value = error instanceof Error ? error.message : String(error);
    }
    return runtimeConfig.value;
  }

  async function discover(params: DiscoverParams = {}): Promise<A2AAgentCard[]> {
    loading.value = true;
    try {
      agentCards.value = await discoverAgents(params);
      return agentCards.value;
    } finally {
      loading.value = false;
    }
  }

  async function refreshCard(agentId: string): Promise<A2AAgentCard> {
    const card = await getAgentCard(agentId);
    agentCards.value = agentCards.value.map((c) => (c.agent_id === agentId ? card : c));
    return card;
  }

  async function updateCard(agentId: string, input: UpdateAgentCardInput): Promise<A2AAgentCard> {
    const updated = await updateAgentCard(agentId, input);
    agentCards.value = agentCards.value.map((c) => (c.agent_id === agentId ? updated : c));
    return updated;
  }

  /** 发起 A2A 调用（EP-A2A-01：经 ChatService 派发目标 Agent）。 */
  async function invoke(input: A2AInvokeInput): Promise<A2AInvokeResult> {
    return invokeA2A(input);
  }

  async function loadAudit(params: ListAuditParams = {}): Promise<ListAuditResult> {
    const result = await listA2AAudit(params);
    auditLog.value = result.items;
    auditTotal.value = result.total;
    return result;
  }

  async function loadRemoteAgents(workspace = ''): Promise<A2ARemoteAgent[]> {
    remoteAgents.value = await listRemoteAgents(workspace);
    return remoteAgents.value;
  }

  async function registerRemote(input: RegisterRemoteAgentInput): Promise<A2ARemoteAgent> {
    const created = await registerRemoteAgent(input);
    remoteAgents.value = [created, ...remoteAgents.value.filter((r) => r.id !== created.id)];
    return created;
  }

  async function updateRemote(id: string, input: UpdateRemoteAgentInput): Promise<A2ARemoteAgent> {
    const updated = await updateRemoteAgent(id, input);
    remoteAgents.value = remoteAgents.value.map((r) => (r.id === updated.id ? updated : r));
    return updated;
  }

  async function probeRemote(id: string): Promise<A2ARemoteAgent> {
    const updated = await probeRemoteAgent(id);
    remoteAgents.value = remoteAgents.value.map((r) => (r.id === updated.id ? updated : r));
    return updated;
  }

  async function removeRemote(id: string): Promise<void> {
    await deleteRemoteAgent(id);
    remoteAgents.value = remoteAgents.value.filter((r) => r.id !== id);
  }

  async function previewRemote(input: DiscoverRemoteInput): Promise<A2AAgentCard> {
    return discoverRemoteAgent(input);
  }

  async function loadGateway(
    params: { workspace?: string; capability?: string; checkHealth?: boolean } = {},
  ): Promise<A2AGatewayEntry[]> {
    gatewayEntries.value = await gatewayDiscoverAgents({
      workspace: params.workspace,
      capability: params.capability,
      check_health: params.checkHealth,
    });
    return gatewayEntries.value;
  }

  // ---------- 联邦 A2A 网络 ----------

  const federationOrgs = ref<FederationOrg[]>([]);
  const federationPolicies = ref<FederationPolicy[]>([]);
  const federationAgents = ref<FederationAgentEntry[]>([]);
  const federationAuditLog = ref<FederationAuditResult>({ items: [], total: 0 });

  async function loadFederationOrgs(): Promise<FederationOrg[]> {
    federationOrgs.value = await listFederationOrgs();
    return federationOrgs.value;
  }

  async function registerFederation(input: RegisterFederationOrgInput): Promise<FederationOrg> {
    const org = await registerFederationOrg(input);
    federationOrgs.value = [org, ...federationOrgs.value.filter((o) => o.id !== org.id)];
    return org;
  }

  async function removeFederationOrg(id: string): Promise<void> {
    await deleteFederationOrg(id);
    federationOrgs.value = federationOrgs.value.filter((o) => o.id !== id);
  }

  async function updateFederationTrust(id: string, trustLevel: string): Promise<FederationOrg> {
    const org = await setFederationTrustLevel(id, trustLevel);
    federationOrgs.value = federationOrgs.value.map((o) => (o.id === org.id ? org : o));
    return org;
  }

  async function loadFederationPolicies(): Promise<FederationPolicy[]> {
    federationPolicies.value = await listFederationPolicies();
    return federationPolicies.value;
  }

  async function saveFederationPolicy(input: UpsertFederationPolicyInput): Promise<FederationPolicy> {
    const saved = await upsertFederationPolicy(input);
    const exists = federationPolicies.value.some((p) => p.id === saved.id);
    federationPolicies.value = exists
      ? federationPolicies.value.map((p) => (p.id === saved.id ? saved : p))
      : [...federationPolicies.value, saved];
    return saved;
  }

  async function removeFederationPolicy(id: string): Promise<void> {
    await deleteFederationPolicy(id);
    federationPolicies.value = federationPolicies.value.filter((p) => p.id !== id);
  }

  /** 手动同步某组织的远程 Agent Card（FED-F7），返回成功同步数量。 */
  async function syncFederationCards(orgId: string): Promise<number> {
    return syncFederationOrgCards(orgId);
  }

  async function loadFederationDirectory(
    params: { capability?: string; org_id?: string } = {},
  ): Promise<FederationAgentEntry[]> {
    federationAgents.value = await discoverFederationAgents(params);
    return federationAgents.value;
  }

  async function invokeFederated(input: FederatedInvokeInput): Promise<FederatedInvokeResult> {
    return invokeFederatedAgent(input);
  }

  async function loadFederationAudit(params: FederationAuditFilter = {}): Promise<FederationAuditResult> {
    federationAuditLog.value = await queryFederationAuditLogs(params);
    return federationAuditLog.value;
  }

  return {
    agentCards,
    auditLog,
    auditTotal,
    remoteAgents,
    gatewayEntries,
    loading,
    runtimeConfig,
    runtimeConfigError,
    loadRuntimeConfig,
    discover,
    refreshCard,
    updateCard,
    invoke,
    loadAudit,
    loadRemoteAgents,
    registerRemote,
    updateRemote,
    probeRemote,
    removeRemote,
    previewRemote,
    loadGateway,
    // 联邦
    federationOrgs,
    federationPolicies,
    federationAgents,
    federationAuditLog,
    loadFederationOrgs,
    registerFederation,
    removeFederationOrg,
    updateFederationTrust,
    loadFederationPolicies,
    saveFederationPolicy,
    removeFederationPolicy,
    syncFederationCards,
    loadFederationDirectory,
    invokeFederated,
    loadFederationAudit,
  };
});
