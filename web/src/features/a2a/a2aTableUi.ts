import type { QTableColumn } from 'quasar';
import { i18n } from '../../i18n';
import type { A2AAgentCard, A2AAuditEntry, A2AGatewayEntry, A2ARemoteAgent } from './types';
import { REGISTRY_COL_W, registryCol, registryColActions } from '../ui/registryTableColumns';

const gt = (key: string) => i18n.global.t(key);

export const A2A_AUTH_TYPE_LABELS: Record<string, string> = {
  none: '无',
  api_key: 'API Key',
  bearer: 'Bearer',
  mtls: 'mTLS',
};

export function a2aAuthTypeLabel(type: string) {
  if (!type) return A2A_AUTH_TYPE_LABELS.none;
  return A2A_AUTH_TYPE_LABELS[type] ?? type;
}

/** 格式化 ISO/RFC3339 时间戳为紧凑本地时间，异常时原文兜底 */
export function formatA2ATime(raw?: string): string {
  if (!raw) return '—';
  const d = new Date(raw);
  if (Number.isNaN(d.getTime())) return raw;
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}

/** A2A Discover 卡片列表 */
export const A2A_CARD_TABLE_COLUMNS: QTableColumn<A2AAgentCard>[] = [
  registryCol<A2AAgentCard>(
    'display_name',
    gt('connect.a2a.colNameId'),
    'display_name',
    'left',
    REGISTRY_COL_W.nameWide,
    {
      cardRole: 'title',
    },
  ),
  registryCol<A2AAgentCard>('source', gt('connect.a2a.colSource'), 'source', 'left', REGISTRY_COL_W.status, {
    cardRole: 'meta',
  }),
  registryCol<A2AAgentCard>('workspace', gt('connect.a2a.colWorkspace'), 'workspace', 'left', REGISTRY_COL_W.metric, {
    cardRole: 'meta',
  }),
  registryCol<A2AAgentCard>('enabled', gt('connect.a2a.colStatus'), 'enabled', 'left', REGISTRY_COL_W.status, {
    cardRole: 'status',
  }),
  registryCol<A2AAgentCard>(
    'capabilities',
    gt('connect.a2a.colCapabilities'),
    'capabilities',
    'left',
    REGISTRY_COL_W.content,
  ),
  registryColActions<A2AAgentCard>(REGISTRY_COL_W.actions, ''),
];

/** A2A Remote 列表 */
export const A2A_REMOTE_TABLE_COLUMNS: QTableColumn<A2ARemoteAgent>[] = [
  registryCol<A2ARemoteAgent>(
    'display_name',
    gt('connect.a2a.colNameUrl'),
    'display_name',
    'left',
    REGISTRY_COL_W.nameWide,
    { cardRole: 'title' },
  ),
  registryCol<A2ARemoteAgent>('org_id', gt('connect.a2a.colOrg'), 'org_id', 'left', REGISTRY_COL_W.name, {
    cardRole: 'meta',
  }),
  registryCol<A2ARemoteAgent>('workspace', gt('connect.a2a.colWorkspace'), 'workspace', 'left', REGISTRY_COL_W.metric, {
    cardRole: 'meta',
  }),
  registryCol<A2ARemoteAgent>('auth_type', gt('connect.a2a.colAuth'), 'auth_type', 'left', REGISTRY_COL_W.metric, {
    cardRole: 'meta',
  }),
  registryCol<A2ARemoteAgent>('enabled', gt('connect.a2a.colEnabled'), 'enabled', 'left', REGISTRY_COL_W.status),
  registryCol<A2ARemoteAgent>('healthy', gt('connect.a2a.colHealth'), 'healthy', 'left', REGISTRY_COL_W.status, {
    cardRole: 'status',
  }),
  registryColActions<A2ARemoteAgent>(REGISTRY_COL_W.actionsWide, ''),
];

/** A2A 审计列表 */
export const A2A_AUDIT_TABLE_COLUMNS: QTableColumn<A2AAuditEntry>[] = [
  registryCol<A2AAuditEntry>('created_at', gt('connect.a2a.colTime'), 'created_at', 'left', REGISTRY_COL_W.time),
  registryCol<A2AAuditEntry>(
    'caller_agent_id',
    gt('connect.a2a.colCaller'),
    'caller_agent_id',
    'left',
    REGISTRY_COL_W.agent,
  ),
  registryCol<A2AAuditEntry>(
    'callee_agent_id',
    gt('connect.a2a.colCallee'),
    'callee_agent_id',
    'left',
    REGISTRY_COL_W.agent,
  ),
  registryCol<A2AAuditEntry>(
    'capability',
    gt('connect.a2a.colCapabilities'),
    'capability',
    'left',
    REGISTRY_COL_W.category,
  ),
  registryCol<A2AAuditEntry>('status', gt('connect.a2a.colStatus'), 'status', 'left', REGISTRY_COL_W.status),
  registryCol<A2AAuditEntry>(
    'duration_ms',
    gt('connect.a2a.colDuration'),
    'duration_ms',
    'right',
    REGISTRY_COL_W.metric,
  ),
];

/** A2A Gateway 联邦列表 */
export const A2A_GATEWAY_TABLE_COLUMNS: QTableColumn<A2AGatewayEntry>[] = [
  registryCol<A2AGatewayEntry>('source', gt('connect.a2a.colSource'), 'source', 'left', REGISTRY_COL_W.status, {
    cardRole: 'meta',
  }),
  registryCol<A2AGatewayEntry>(
    'display_name',
    gt('connect.a2a.colNameId'),
    (row) => row.card.display_name,
    'left',
    REGISTRY_COL_W.nameWide,
    { cardRole: 'title' },
  ),
  registryCol<A2AGatewayEntry>(
    'workspace',
    gt('connect.a2a.colWorkspace'),
    (row) => row.card.workspace,
    'left',
    REGISTRY_COL_W.metric,
    { cardRole: 'meta' },
  ),
  registryCol<A2AGatewayEntry>(
    'capabilities',
    gt('connect.a2a.colCapabilities'),
    (row) => row.card.capabilities,
    'left',
    REGISTRY_COL_W.category,
  ),
  registryCol<A2AGatewayEntry>('healthy', gt('connect.a2a.colHealth'), 'healthy', 'left', REGISTRY_COL_W.status, {
    cardRole: 'status',
  }),
  registryCol<A2AGatewayEntry>(
    'endpoint_url',
    gt('connect.a2a.colEndpointUrl'),
    'endpoint_url',
    'left',
    REGISTRY_COL_W.nameWide,
  ),
  registryColActions<A2AGatewayEntry>(REGISTRY_COL_W.actions, ''),
];
