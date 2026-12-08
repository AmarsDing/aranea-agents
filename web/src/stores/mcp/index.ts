import { defineStore } from 'pinia';
import { ref } from 'vue';
import {
  listMcpServers,
  listMcpServersPaged,
  createMcpServer,
  updateMcpServer,
  deleteMcpServer,
  testMcpServer,
  validateMcpServer,
  listMcpUserCredentials,
  upsertMcpUserCredential,
  deleteMcpUserCredential,
  checkMcpRuntimes,
  inspectMcpServerTools,
  callMcpServerTool,
  listMcpServerAgents,
  type PlatformResourceInput,
  type McpServerListQuery,
  type McpUsageSummary,
} from '../../features/mcp/api';
import type {
  McpRuntimeStatus,
  McpServerAgentRef,
  McpServerCallToolResult,
  McpServerInspectResult,
  McpServerRow,
  McpServerTestResult,
  McpServerValidateResult,
  McpUserCredential,
  McpUserCredentialInput,
} from '../../features/mcp/types';

export const useMcpStore = defineStore('mcp', () => {
  const servers = ref<McpServerRow[]>([]);
  const total = ref(0);
  const loading = ref(false);
  /** MCP 采纳汇总（使用方数量）；后端 best-effort，可能为 null。 */
  const usageSummary = ref<McpUsageSummary | null>(null);
  const runtimes = ref<McpRuntimeStatus[]>([]);
  const runtimesLoaded = ref(false);

  let loadSeq = 0;

  async function loadServers(query?: McpServerListQuery) {
    const seq = ++loadSeq;
    loading.value = true;
    try {
      if (query) {
        const result = await listMcpServersPaged(query);
        if (seq !== loadSeq) return result;
        servers.value = result.items;
        total.value = result.total;
        usageSummary.value = result.summary ?? null;
        return result;
      }
      const list = await listMcpServers();
      if (seq !== loadSeq) return { items: list, total: list.length, page: 1, page_size: list.length };
      servers.value = list;
      total.value = servers.value.length;
      return { items: servers.value, total: total.value, page: 1, page_size: total.value };
    } finally {
      if (seq === loadSeq) loading.value = false;
    }
  }

  async function addServer(payload: PlatformResourceInput) {
    const created = await createMcpServer(payload);
    servers.value.push(created);
    total.value += 1;
    return created;
  }

  async function editServer(id: string, payload: Partial<PlatformResourceInput>) {
    const updated = await updateMcpServer(id, payload);
    servers.value = servers.value.map((s) => (s.id === id ? updated : s));
    return updated;
  }

  async function removeServer(id: string) {
    await deleteMcpServer(id);
    servers.value = servers.value.filter((s) => s.id !== id);
    total.value = Math.max(0, total.value - 1);
  }

  async function test(id: string): Promise<McpServerTestResult> {
    return testMcpServer(id);
  }

  async function validate(enabled: boolean, configJson: string, serverId?: string): Promise<McpServerValidateResult> {
    return serverId ? validateMcpServer(enabled, configJson, serverId) : validateMcpServer(enabled, configJson);
  }

  async function loadRuntimes(force = false): Promise<McpRuntimeStatus[]> {
    if (runtimesLoaded.value && !force) return runtimes.value;
    try {
      runtimes.value = await checkMcpRuntimes();
      runtimesLoaded.value = true;
    } catch {
      // best-effort: do not block page load
    }
    return runtimes.value;
  }

  async function inspectServer(id: string): Promise<McpServerInspectResult> {
    return inspectMcpServerTools(id);
  }

  async function callTool(id: string, toolName: string, argumentsJson: string): Promise<McpServerCallToolResult> {
    return callMcpServerTool(id, toolName, argumentsJson);
  }

  async function fetchServerAgents(id: string): Promise<McpServerAgentRef[]> {
    return listMcpServerAgents(id);
  }

  async function fetchUserCredentials(mcpServerId: string, userId: string): Promise<McpUserCredential[]> {
    return listMcpUserCredentials(mcpServerId, userId);
  }

  async function saveUserCredential(mcpServerId: string, userId: string, input: McpUserCredentialInput) {
    return upsertMcpUserCredential(mcpServerId, userId, input);
  }

  async function removeUserCredential(mcpServerId: string, userId: string, credentialKey: string) {
    return deleteMcpUserCredential(mcpServerId, userId, credentialKey);
  }

  return {
    servers,
    total,
    loading,
    usageSummary,
    runtimes,
    runtimesLoaded,
    loadServers,
    loadRuntimes,
    addServer,
    editServer,
    removeServer,
    test,
    validate,
    inspectServer,
    callTool,
    fetchServerAgents,
    fetchUserCredentials,
    saveUserCredential,
    removeUserCredential,
  };
});
