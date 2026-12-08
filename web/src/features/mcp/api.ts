/**
 * MCP 服务器：**`createMCPServerService()`** 生成客户端 → **`/v1/mcp-servers`**。
 * 更新操作先 GET 获取当前状态，merge 后再 PATCH，与 channel 保持一致的全字段替换语义。
 */
import { createMCPServerService } from '../../services';
import type { PlatformResourceInput } from '../platform/types';
import { asRecord, pickBool, pickI32, pickStr } from '../../shared/wireJson';
import type {
  McpRuntimeStatus,
  McpServerAgentRef,
  McpServerCallToolResult,
  McpServerInspectResult,
  McpServerResourceInfo,
  McpServerRow,
  McpServerTestResult,
  McpServerToolInfo,
  McpServerValidateResult,
  McpUserCredential,
  McpUserCredentialInput,
} from './types';

export type { PlatformResource, PlatformResourceInput } from '../platform/types';

const svc = createMCPServerService();

function mcpRowToPlatform(raw: unknown): McpServerRow {
  const r = asRecord(raw);
  return {
    id: pickStr(r, 'id', 'id'),
    resource: 'mcp-servers',
    key: pickStr(r, 'key', 'key'),
    name: pickStr(r, 'name', 'name'),
    description: pickStr(r, 'description', 'description'),
    status: pickStr(r, 'status', 'status'),
    enabled: pickBool(r, 'enabled', 'enabled'),
    sort_order: pickI32(r, 'sort_order', 'sortOrder'),
    parent_id: '',
    level: '',
    agent_id: '',
    provider: '',
    model: '',
    is_system: false,
    shared: pickBool(r, 'shared', 'shared'),
    // 会挂载它的 Agent 数；后端没算出来时为 null
    agent_count: (r.agent_count ?? r.agentCount) == null ? null : Number(r.agent_count ?? r.agentCount),
    config_json: pickStr(r, 'config_json', 'configJson'),
    metadata_json: pickStr(r, 'metadata_json', 'metadataJson'),
    dept_lead_agent_id: '',
    dept_lead_config_json: '{}',
    created_at: pickStr(r, 'created_at', 'createdAt'),
    updated_at: pickStr(r, 'updated_at', 'updatedAt'),
    deleted_at: pickStr(r, 'deleted_at', 'deletedAt'),
  };
}

export type McpServerListQuery = {
  page?: number;
  page_size?: number;
  search?: string;
  transport?: string;
  enabled?: string;
  health_status?: string;
};

/** MCP 采纳与全量目录汇总：不随分页/筛选波动。 */
export type McpUsageSummary = {
  enabled_agent_count: number;
  total_agent_count: number;
  total_server_count?: number;
  enabled_server_count?: number;
  healthy_server_count?: number;
  error_server_count?: number;
  total_tool_count?: number;
};

export type McpServerListResult = {
  items: McpServerRow[];
  total: number;
  page: number;
  page_size: number;
  /** best-effort：后端未注入 AgentUsecase 或计算失败时缺省。 */
  summary?: McpUsageSummary;
};

/** Full catalog (no page params) — pickers / platform resource manager. */
export async function listMcpServers(): Promise<McpServerRow[]> {
  const res = asRecord(
    await svc.ListMCPServers({
      page: undefined,
      pageSize: undefined,
      search: undefined,
      transport: undefined,
      enabled: undefined,
      healthStatus: undefined,
    }),
  );
  const items = res.items ?? res.Items;
  return Array.isArray(items) ? items.map(mcpRowToPlatform) : [];
}

/** Admin registry page — server pagination. */
export async function listMcpServersPaged(query: McpServerListQuery = {}): Promise<McpServerListResult> {
  const page = query.page ?? 1;
  const pageSize = query.page_size ?? 20;
  const res = asRecord(
    await svc.ListMCPServers({
      page,
      pageSize,
      search: query.search?.trim() || undefined,
      transport: query.transport?.trim() || undefined,
      enabled: query.enabled?.trim() || undefined,
      healthStatus: query.health_status?.trim() || undefined,
    }),
  );
  const items = res.items ?? res.Items;
  const summary = extractUsageSummary(res);
  return {
    items: Array.isArray(items) ? items.map(mcpRowToPlatform) : [],
    total: Number(res.total ?? 0),
    page: Number(res.page ?? page),
    page_size: Number(res.pageSize ?? res.page_size ?? pageSize),
    summary,
  };
}

/** 从 list 响应提取 MCP 采纳与目录汇总；字段缺省/非数时返回 undefined（best-effort）。 */
function extractUsageSummary(res: Record<string, unknown>): McpUsageSummary | undefined {
  const raw = asRecord(res.summary ?? (res as { Summary?: unknown }).Summary);
  if (!raw || Object.keys(raw).length === 0) return undefined;
  const enabled = Number(raw.enabled_agent_count ?? raw.enabledAgentCount ?? 0);
  const total = Number(raw.total_agent_count ?? raw.totalAgentCount ?? 0);
  const pickOptNum = (a: unknown, b: unknown): number | undefined => {
    const v = a ?? b;
    if (v === undefined || v === null || v === '') return undefined;
    const n = Number(v);
    return Number.isFinite(n) ? n : undefined;
  };
  return {
    enabled_agent_count: Number.isFinite(enabled) ? enabled : 0,
    total_agent_count: Number.isFinite(total) ? total : 0,
    total_server_count: pickOptNum(raw.total_server_count, raw.totalServerCount),
    enabled_server_count: pickOptNum(raw.enabled_server_count, raw.enabledServerCount),
    healthy_server_count: pickOptNum(raw.healthy_server_count, raw.healthyServerCount),
    error_server_count: pickOptNum(raw.error_server_count, raw.errorServerCount),
    total_tool_count: pickOptNum(raw.total_tool_count, raw.totalToolCount),
  };
}

export async function createMcpServer(payload: PlatformResourceInput): Promise<McpServerRow> {
  const row = await svc.CreateMCPServer({
    key: payload.key,
    name: payload.name,
    description: payload.description ?? '',
    status: payload.status ?? 'active',
    enabled: payload.enabled ?? true,
    sortOrder: payload.sort_order ?? 0,
    configJson: payload.config_json ?? '{}',
    metadataJson: payload.metadata_json ?? '{}',
  });
  return mcpRowToPlatform(row);
}

export async function updateMcpServer(id: string, payload: Partial<PlatformResourceInput>): Promise<McpServerRow> {
  const cur = asRecord(await svc.GetMCPServer({ id }));
  const row = await svc.UpdateMCPServer({
    id,
    mcpServer: {
      id,
      key: payload.key ?? pickStr(cur, 'key', 'key'),
      name: payload.name ?? pickStr(cur, 'name', 'name'),
      description: payload.description ?? pickStr(cur, 'description', 'description'),
      status: payload.status ?? pickStr(cur, 'status', 'status'),
      enabled: payload.enabled !== undefined ? payload.enabled : pickBool(cur, 'enabled', 'enabled'),
      sortOrder: payload.sort_order !== undefined ? payload.sort_order : pickI32(cur, 'sort_order', 'sortOrder'),
      configJson: payload.config_json ?? pickStr(cur, 'config_json', 'configJson'),
      metadataJson: payload.metadata_json ?? pickStr(cur, 'metadata_json', 'metadataJson'),
      createdAt: pickStr(cur, 'created_at', 'createdAt'),
      updatedAt: pickStr(cur, 'updated_at', 'updatedAt'),
      deletedAt: pickStr(cur, 'deleted_at', 'deletedAt'),
      // Derived read-only response field; keep it absent from the update payload.
      shared: undefined,
    },
  });
  return mcpRowToPlatform(row);
}

export async function deleteMcpServer(id: string): Promise<void> {
  await svc.DeleteMCPServer({ id });
}

export async function validateMcpServer(
  enabled: boolean,
  configJson: string,
  serverId?: string,
): Promise<McpServerValidateResult> {
  const res = asRecord(
    await svc.ValidateMCPServer({
      enabled,
      configJson,
      serverId: serverId?.trim() || undefined,
    }),
  );
  const detailsJson = pickStr(res, 'details_json', 'detailsJson');
  let details: Record<string, unknown> | undefined;
  if (detailsJson) {
    try {
      details = JSON.parse(detailsJson) as Record<string, unknown>;
    } catch {
      details = undefined;
    }
  }
  return {
    ok: pickBool(res, 'ok', 'ok'),
    status: pickStr(res, 'status', 'status'),
    message: pickStr(res, 'message', 'message'),
    details,
  };
}

export async function testMcpServer(id: string): Promise<McpServerTestResult> {
  const res = asRecord(await svc.TestMCPServer({ id }));
  const detailsJson = pickStr(res, 'details_json', 'detailsJson');
  let details: Record<string, unknown> | undefined;
  if (detailsJson) {
    try {
      details = JSON.parse(detailsJson) as Record<string, unknown>;
    } catch {
      details = undefined;
    }
  }
  return {
    ok: pickBool(res, 'ok', 'ok'),
    status: pickStr(res, 'status', 'status'),
    message: pickStr(res, 'message', 'message'),
    details,
  };
}

function mcpUserCredFromWire(raw: unknown): McpUserCredential {
  const r = asRecord(raw);
  return {
    id: pickStr(r, 'id', 'id'),
    mcp_server_id: pickStr(r, 'mcp_server_id', 'mcpServerId'),
    user_id: pickStr(r, 'user_id', 'userId'),
    credential_key: pickStr(r, 'credential_key', 'credentialKey'),
    status: pickStr(r, 'status', 'status'),
    configured: pickBool(r, 'configured', 'configured'),
    masked_preview: pickStr(r, 'masked_preview', 'maskedPreview'),
    created_at: pickStr(r, 'created_at', 'createdAt'),
    updated_at: pickStr(r, 'updated_at', 'updatedAt'),
  };
}

export async function listMcpUserCredentials(mcpServerId: string, userId: string): Promise<McpUserCredential[]> {
  const res = asRecord(await svc.ListMCPServerUserCredentials({ mcpServerId, userId }));
  const items = res.items ?? res.Items;
  return Array.isArray(items) ? items.map(mcpUserCredFromWire) : [];
}

export async function upsertMcpUserCredential(
  mcpServerId: string,
  userId: string,
  input: McpUserCredentialInput,
): Promise<McpUserCredential> {
  const row = await svc.UpsertMCPServerUserCredential({
    mcpServerId,
    userId,
    credentialKey: input.credential_key,
    secret: input.secret,
    status: input.status ?? 'active',
  });
  return mcpUserCredFromWire(row);
}

export async function deleteMcpUserCredential(
  mcpServerId: string,
  userId: string,
  credentialKey: string,
): Promise<void> {
  await svc.DeleteMCPServerUserCredential({ mcpServerId, userId, credentialKey });
}

export async function checkMcpRuntimes(): Promise<McpRuntimeStatus[]> {
  const res = asRecord(await svc.CheckMCPRuntimes({}));
  const list = res.runtimes ?? res.Runtimes;
  if (!Array.isArray(list)) return [];
  return list.map((raw) => {
    const r = asRecord(raw);
    return {
      name: pickStr(r, 'name', 'name'),
      available: pickBool(r, 'available', 'available'),
      path: pickStr(r, 'path', 'path'),
      version: pickStr(r, 'version', 'version'),
    };
  });
}

export async function inspectMcpServerTools(id: string): Promise<McpServerInspectResult> {
  const res = asRecord(await svc.InspectMCPServerTools({ id }));
  const rawTools = res.tools ?? res.Tools;
  const rawResources = res.resources ?? res.Resources;
  const tools: McpServerToolInfo[] = Array.isArray(rawTools)
    ? rawTools.map((raw) => {
        const r = asRecord(raw);
        return {
          name: pickStr(r, 'name', 'name'),
          description: pickStr(r, 'description', 'description'),
          input_schema_json: pickStr(r, 'input_schema_json', 'inputSchemaJson') || '{"type":"object","properties":{}}',
          disabled: pickBool(r, 'disabled', 'disabled'),
        };
      })
    : [];
  const resources: McpServerResourceInfo[] = Array.isArray(rawResources)
    ? rawResources.map((raw) => {
        const r = asRecord(raw);
        return {
          name: pickStr(r, 'name', 'name'),
          uri: pickStr(r, 'uri', 'uri'),
          description: pickStr(r, 'description', 'description'),
          mime_type: pickStr(r, 'mime_type', 'mimeType'),
        };
      })
    : [];
  return {
    ok: pickBool(res, 'ok', 'ok'),
    message: pickStr(res, 'message', 'message'),
    duration_ms: Number(res.duration_ms ?? res.durationMs ?? 0),
    tools,
    resources,
  };
}

export async function callMcpServerTool(
  id: string,
  toolName: string,
  argumentsJson: string,
): Promise<McpServerCallToolResult> {
  const res = asRecord(
    await svc.CallMCPServerTool({
      id,
      toolName,
      argumentsJson: argumentsJson || '{}',
    }),
  );
  return {
    ok: pickBool(res, 'ok', 'ok'),
    result_json: pickStr(res, 'result_json', 'resultJson'),
    error_message: pickStr(res, 'error_message', 'errorMessage'),
    duration_ms: Number(res.duration_ms ?? res.durationMs ?? 0),
  };
}

export async function listMcpServerAgents(id: string): Promise<McpServerAgentRef[]> {
  const res = asRecord(await svc.ListMCPServerAgents({ id }));
  const list = res.items ?? res.Items;
  if (!Array.isArray(list)) return [];
  return list.map((raw) => {
    const r = asRecord(raw);
    return {
      agent_id: pickStr(r, 'agent_id', 'agentId'),
      agent_key: pickStr(r, 'agent_key', 'agentKey'),
      display_name: pickStr(r, 'display_name', 'displayName'),
      mode: pickStr(r, 'mode', 'mode'),
    };
  });
}
