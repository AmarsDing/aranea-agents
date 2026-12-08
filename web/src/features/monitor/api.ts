import { createMonitorService } from '../../services/index';
import { GLOBAL_WS_SESSION_ID } from '../../config/runtime';
import type {
  AlertMetricInfo,
  AuditLog,
  AuditQuery,
  CodeExecutorCapability,
  HealRecord,
  HealStats,
  MonitorEventsQuery,
  MonitorTraceDetail,
  MonitorTraceListResult,
  MonitorTracesQuery,
  MonitorTraceRow,
  MonitorAlertRule,
  MonitorLogLine,
  MonitorLogSnapshot,
  PaginatedResult,
  PlatformResource,
  RunnerMetricsSummary,
  SelfCheckReport,
  TeamRunEvent,
} from './types';

export type { CodeExecutorCapability } from './types';
import { createMonitorStream } from '../../realtime/useMonitorStream';
import { createV2EventStream } from '../../realtime/useV2EventStream';
import type { WsSessionStream } from '../../realtime/createWsSessionStream';
import type { MonitorEvent } from '../../realtime/monitorEvent';
import { flowSeverityToLevel, monitorLogLineFromFlowEvent } from './flow';
import { normalizeLogLevel } from './utils';
import { teamRunEventFromV2Event } from '../teams/teamRunEventFromV2Event';

const monitor = createMonitorService();

export async function listFlowLogs(params: {
  traceId?: string;
  sessionId?: string;
  runId?: string;
  severity?: string;
  domain?: string;
  since?: string;
  until?: string;
  limit?: number;
  offset?: number;
}): Promise<{ items: MonitorLogLine[]; total: number }> {
  const data = await monitor.ListFlowLogs({
    traceId: params.traceId,
    sessionId: params.sessionId,
    runId: params.runId,
    severity: params.severity,
    domain: params.domain,
    since: params.since,
    until: params.until,
    limit: params.limit,
    offset: params.offset,
  });
  const items = (data.items ?? []).map((row) => {
    const r = obj(row);
    const severity = String(r.severity ?? 'info');
    const title = String(r.title ?? '');
    const rawMsg = String(r.message ?? '');
    return {
      id: String(r.id ?? ''),
      time: String(r.createdAt ?? r.created_at ?? ''),
      level: flowSeverityToLevel(severity),
      message: rawMsg || title || String(r.stepId ?? r.step_id ?? ''),
      source: String(r.agentKey ?? r.agent_key ?? 'flow'),
      created_at: String(r.createdAt ?? r.created_at ?? ''),
      kind: 'flow' as const,
      severity,
      title,
      hint: String(r.hint ?? ''),
      step_id: String(r.stepId ?? r.step_id ?? ''),
      trace_id: String(r.traceId ?? r.trace_id ?? ''),
      run_id: String(r.runId ?? r.run_id ?? ''),
      session_id: String(r.sessionId ?? r.session_id ?? ''),
    };
  });
  return { items, total: Number(data.total ?? items.length) };
}

function obj(v: unknown): Record<string, unknown> {
  return v !== null && typeof v === 'object' ? (v as Record<string, unknown>) : {};
}

function auditFromWire(raw: unknown): AuditLog {
  const r = obj(raw);
  return {
    id: String(r.id ?? ''),
    action: String(r.action ?? ''),
    resource: String(r.resource ?? ''),
    resource_id: String(r.resource_id ?? r.resourceId ?? ''),
    request_id: String(r.request_id ?? r.requestId ?? ''),
    detail: String(r.detail ?? ''),
    created_at: String(r.created_at ?? r.createdAt ?? ''),
    actor: String(r.actor ?? ''),
    ip: String(r.ip ?? ''),
    user_agent: String(r.user_agent ?? r.userAgent ?? ''),
    severity: String(r.severity ?? ''),
    metadata_json: String(r.metadata_json ?? r.metadataJson ?? ''),
  };
}

function platformResourceFromWire(raw: unknown): PlatformResource {
  const r = obj(raw);
  const resource = String(r.resource ?? '');
  const resourceKind = resource === 'monitor-traces' ? ('monitor-traces' as const) : ('monitor-events' as const);
  return {
    id: String(r.id ?? ''),
    resource: resourceKind,
    key: String(r.key ?? ''),
    name: String(r.name ?? ''),
    description: String(r.description ?? ''),
    status: String(r.status ?? ''),
    enabled: Boolean(r.enabled ?? true),
    sort_order: Number(r.sort_order ?? r.sortOrder ?? 0),
    parent_id: String(r.parent_id ?? r.parentId ?? ''),
    level: String(r.level ?? ''),
    agent_id: String(r.agent_id ?? r.agentId ?? ''),
    provider: String(r.provider ?? ''),
    model: String(r.model ?? ''),
    is_system: Boolean(r.is_system ?? r.isSystem ?? false),
    config_json: String(r.config_json ?? r.configJson ?? '{}'),
    metadata_json: String(r.metadata_json ?? r.metadataJson ?? '{}'),
    dept_lead_agent_id: '',
    dept_lead_config_json: '{}',
    created_at: String(r.created_at ?? r.createdAt ?? ''),
    updated_at: String(r.updated_at ?? r.updatedAt ?? ''),
    deleted_at: String(r.deleted_at ?? r.deletedAt ?? ''),
  };
}

function logLineFromWire(raw: unknown): MonitorLogLine {
  const r = obj(raw);
  return {
    id: String(r.id ?? ''),
    time: String(r.time ?? ''),
    level: normalizeLogLevel(String(r.level ?? '')),
    message: String(r.message ?? ''),
    source: String(r.source ?? ''),
    created_at: String(r.created_at ?? r.createdAt ?? ''),
  };
}

export async function listMonitorAudit(query: AuditQuery = {}): Promise<PaginatedResult<AuditLog>> {
  const res = await monitor.ListAuditLogs({
    limit: query.limit ?? 200,
    offset: query.offset ?? 0,
    action: query.action ?? '',
    resource: query.resource ?? '',
    actor: query.actor ?? '',
    keyword: query.keyword ?? '',
    excludeSystem: query.exclude_system ?? false,
  });
  const items = (res.items ?? []).map((item: unknown) => auditFromWire(item));
  return { items, total: Number(res.total ?? items.length) };
}

export async function deleteAuditLogs(): Promise<number> {
  const res = await monitor.DeleteAuditLogs({ confirm: 'CONFIRM' });
  return Number(res.deleted ?? 0);
}

export async function listMonitorEvents(query: MonitorEventsQuery = {}): Promise<PaginatedResult<PlatformResource>> {
  const res = await monitor.ListMonitorEvents({
    limit: query.limit,
    offset: query.offset,
    eventType: query.event_type,
    agentId: query.agent_id,
    status: query.status,
    eventTypes: query.event_types,
    excludeEventTypes: query.exclude_event_types,
    hideLinkedCompletions: query.hide_linked_completions,
    keyword: query.keyword,
  });
  const items = (res.items ?? []).map((item: unknown) => platformResourceFromWire(item));
  return { items, total: Number(res.total ?? items.length) };
}

export async function getMonitorEvent(id: string): Promise<PlatformResource> {
  const row = await monitor.GetMonitorEvent({ id });
  return platformResourceFromWire(row as unknown);
}

export async function getMonitorLogs(): Promise<MonitorLogSnapshot> {
  const data = await monitor.GetMonitorLogs({});
  return {
    items: (data.items ?? []).map((line: unknown) => logLineFromWire(line)),
    enabled: Boolean(data.enabled),
    message: data.message ?? '',
  };
}

type MonitorWsSub = {
  close: () => void;
  connected: WsSessionStream['connected'];
  enableLog?: (enabled: boolean) => void;
};

function resolveMonitorSessionId(sessionId?: string): string {
  const trimmed = String(sessionId ?? '').trim();
  if (!trimmed || trimmed === 'monitor') {
    return GLOBAL_WS_SESSION_ID;
  }
  return trimmed;
}

/** Live monitor logs via `WS /v1/ws` (`session_id=*` for admin-wide stream). */
export function subscribeMonitorLogsWs(
  sessionId: string,
  onLine: (line: MonitorLogLine) => void,
  /** @deprecated Error events no longer arrive via the monitor channel; reserved for API compat. */
  _onError?: (error: string) => void,
  onConnected?: () => void,
): MonitorWsSub {
  const stream = createMonitorStream({
    sessionId: resolveMonitorSessionId(sessionId),
    channels: ['monitor', 'system'],
    autoConnect: false,
    logEnabled: false,
    onConnected: () => onConnected?.(),
    onMonitorEvent: (ev: MonitorEvent) => {
      switch (ev.type) {
        case 'flow_log': {
          const line = monitorLogLineFromFlowEvent(ev);
          if (line) onLine(line);
          return;
        }
        case 'log': {
          if (ev.metadata?.flow_step || ev.metadata?.schema_version === 'flow_log/v1') {
            return;
          }
          const metaLevel = ev.metadata?.level as string | undefined;
          const level = normalizeLogLevel((ev.level as string | undefined) ?? metaLevel);
          onLine({
            id: ev.id,
            time: ev.timestamp,
            level,
            message: ev.message ?? '',
            source: ev.source ?? 'monitor',
            created_at: ev.timestamp,
            kind: 'process',
          });
          return;
        }
        default:
          return;
      }
    },
  });

  stream.connect();

  return {
    close: () => stream.disconnect(),
    connected: stream.connected,
    enableLog: (enabled: boolean) => stream.enableLog(enabled),
  };
}

export { createMonitorLogHub, useMonitorLogHub } from './useLogStreamHub';
export type { MonitorLogHub } from './useLogStreamHub';

/** Team / runtime monitor events via `WS /v1/ws` (global `session_id=*` by default). */
export function subscribeMonitorRuntimeEventsWs(
  sessionId: string,
  onEvent: (event: TeamRunEvent) => void,
  onError?: (error: string) => void,
  onConnected?: () => void,
  onDisconnected?: () => void,
): MonitorWsSub {
  const stream = createV2EventStream({
    sessionId: resolveMonitorSessionId(sessionId),
    channels: ['monitor', 'team', 'system'],
    autoConnect: false,
    logEnabled: false,
    onConnected: () => onConnected?.(),
    onDisconnected: () => onDisconnected?.(),
    onServerShutdown: (reason) => onError?.(reason || 'Server shutdown'),
    onV2Event: (envelope) => {
      const mapped = teamRunEventFromV2Event(envelope);
      if (mapped) onEvent(mapped);
    },
  });

  stream.connect();

  return {
    close: () => stream.disconnect(),
    connected: stream.connected,
  };
}

function traceRowFromWire(raw: unknown): MonitorTraceRow {
  const r = obj(raw);
  const configJson = String(r.config_json ?? r.configJson ?? '{}');
  let durationMs = 0;
  let totalTokens = 0;
  let totalCostUsd = 0;
  let domain = '';
  try {
    const cfg = JSON.parse(configJson || '{}') as Record<string, unknown>;
    durationMs = Number(cfg.duration_ms ?? 0);
    totalTokens = Number(cfg.total_tokens ?? 0);
    totalCostUsd = Number(cfg.total_cost_usd ?? 0);
    domain = String(cfg.domain ?? '');
  } catch {
    /* ignore */
  }
  return {
    id: String(r.id ?? ''),
    resource: String(r.resource ?? 'monitor-traces'),
    key: String(r.key ?? ''),
    name: String(r.name ?? ''),
    description: String(r.description ?? ''),
    status: String(r.status ?? ''),
    enabled: Boolean(r.enabled ?? true),
    sort_order: Number(r.sort_order ?? r.sortOrder ?? 0),
    parent_id: String(r.parent_id ?? r.parentId ?? ''),
    level: String(r.level ?? ''),
    agent_id: String(r.agent_id ?? r.agentId ?? ''),
    provider: String(r.provider ?? ''),
    model: String(r.model ?? ''),
    config_json: configJson,
    metadata_json: String(r.metadata_json ?? r.metadataJson ?? '{}'),
    created_at: String(r.created_at ?? r.createdAt ?? ''),
    updated_at: String(r.updated_at ?? r.updatedAt ?? ''),
    deleted_at: String(r.deleted_at ?? r.deletedAt ?? ''),
    agent_name: String(r.agent_name ?? r.agentName ?? ''),
    team_name: String(r.team_name ?? r.teamName ?? ''),
    session_id: String(r.session_id ?? r.sessionId ?? ''),
    run_id: String(r.run_id ?? r.runId ?? ''),
    duration_ms: durationMs,
    total_tokens: totalTokens,
    total_cost_usd: totalCostUsd,
    domain,
  };
}

export async function listMonitorTraces(query: MonitorTracesQuery = {}): Promise<MonitorTraceListResult> {
  const res = await monitor.ListMonitorTraces({
    limit: query.limit,
    offset: query.offset,
    agentId: query.agent_id,
    provider: query.provider,
    model: query.model,
    status: query.status,
    keyword: query.keyword,
    excludeInternal: query.exclude_internal,
    domain: query.domain,
  });
  const items = (res.items ?? []).map((item: unknown) => traceRowFromWire(item));
  const r = res as Record<string, unknown>;
  return {
    items,
    total: Number(res.total ?? items.length),
    status_counts: strNumMap(r.status_counts ?? r.statusCounts),
    domain_counts: strNumMap(r.domain_counts ?? r.domainCounts),
  };
}

/** map<string,int32> wire → Record<string, number>（容忍缺失/空） */
function strNumMap(raw: unknown): Record<string, number> {
  const out: Record<string, number> = {};
  if (!raw || typeof raw !== 'object') return out;
  for (const [k, v] of Object.entries(raw as Record<string, unknown>)) {
    const n = Number(v);
    if (Number.isFinite(n)) out[k] = n;
  }
  return out;
}

/** @deprecated Use listMonitorTraces instead. */
export async function listMonitorTraceEvents(query: MonitorTracesQuery = {}): Promise<MonitorTraceRow[]> {
  const result = await listMonitorTraces(query);
  return result.items;
}

function traceDetailFromWire(raw: unknown): MonitorTraceDetail {
  const r = obj(raw);
  const traceRaw = r.trace ?? r.Trace;
  return {
    trace: traceRowFromWire(traceRaw),
    config_json: String(r.config_json ?? r.configJson ?? '{}'),
    metadata_json: String(r.metadata_json ?? r.metadataJson ?? '{}'),
    spans_json: String(r.spans_json ?? r.spansJson ?? '[]'),
  };
}

export async function getMonitorTrace(id: string): Promise<MonitorTraceDetail> {
  const res = await monitor.GetMonitorTrace({ id });
  return traceDetailFromWire(res);
}

function alertRuleFromWire(raw: unknown): MonitorAlertRule {
  const r = obj(raw);
  return {
    id: String(r.id ?? ''),
    name: String(r.name ?? ''),
    metric_key: String(r.metric_key ?? r.metricKey ?? ''),
    threshold: Number(r.threshold ?? 0),
    window_minutes: Number(r.window_minutes ?? r.windowMinutes ?? 60),
    enabled: Boolean(r.enabled ?? true),
    severity: String(r.severity ?? 'warning'),
    notify_webhook_url: String(r.notify_webhook_url ?? r.notifyWebhookUrl ?? ''),
    notify_channel_id: String(r.notify_channel_id ?? r.notifyChannelId ?? ''),
    cooldown_minutes: Number(r.cooldown_minutes ?? r.cooldownMinutes ?? 60),
    firing_state: String(r.firing_state ?? r.firingState ?? ''),
    last_fired_at: String(r.last_fired_at ?? r.lastFiredAt ?? ''),
    last_fired_value: Number(r.last_fired_value ?? r.lastFiredValue ?? 0),
    recovered_at: String(r.recovered_at ?? r.recoveredAt ?? ''),
    reminder_minutes: Number(r.reminder_minutes ?? r.reminderMinutes ?? 0),
  };
}

export async function listMonitorAlertRules(): Promise<MonitorAlertRule[]> {
  const res = await monitor.ListMonitorAlertRules({});
  const items = (res as { items?: unknown[] }).items ?? [];
  return items.map(alertRuleFromWire);
}

function alertMetricFromWire(raw: unknown): AlertMetricInfo {
  const r = obj(raw);
  return {
    key: String(r.key ?? ''),
    name: String(r.name ?? ''),
    description: String(r.description ?? ''),
    unit: String(r.unit ?? 'count'),
    default_window_minutes: Number(r.default_window_minutes ?? r.defaultWindowMinutes ?? 60),
    suggested_threshold: Number(r.suggested_threshold ?? r.suggestedThreshold ?? 0),
    current_value: Number(r.current_value ?? r.currentValue ?? 0),
    evaluated_at: String(r.evaluated_at ?? r.evaluatedAt ?? ''),
  };
}

export async function listAlertMetrics(): Promise<AlertMetricInfo[]> {
  const res = await monitor.ListAlertMetrics({});
  const items = (res as { items?: unknown[] }).items ?? [];
  return items.map(alertMetricFromWire);
}

export async function putMonitorAlertRules(rules: MonitorAlertRule[]): Promise<MonitorAlertRule[]> {
  const res = await monitor.PutMonitorAlertRules({
    items: rules.map((r) => ({
      id: r.id,
      name: r.name,
      metricKey: r.metric_key,
      threshold: r.threshold,
      windowMinutes: r.window_minutes,
      enabled: r.enabled,
      severity: r.severity,
      notifyWebhookUrl: r.notify_webhook_url ?? '',
      notifyChannelId: r.notify_channel_id ?? '',
      cooldownMinutes: r.cooldown_minutes ?? 60,
      firingState: r.firing_state,
      lastFiredAt: r.last_fired_at,
      lastFiredValue: r.last_fired_value,
      recoveredAt: r.recovered_at,
      reminderMinutes: r.reminder_minutes,
    })),
  });
  const items = (res as { items?: unknown[] }).items ?? [];
  return items.map(alertRuleFromWire);
}

export type { RunnerMetricsSummary } from './types';

export async function getRunnerMetrics(windowMinutes = 60): Promise<RunnerMetricsSummary> {
  const res = await monitor.GetRunnerMetrics({ windowMinutes });
  const r = obj(res);
  const optNum = (snake: unknown, camel: unknown): number | undefined => {
    const raw = snake ?? camel;
    return raw != null ? Number(raw) : undefined;
  };
  return {
    window_minutes: Number(r.window_minutes ?? r.windowMinutes ?? windowMinutes),
    total_runs: Number(r.total_runs ?? r.totalRuns ?? 0),
    error_runs: Number(r.error_runs ?? r.errorRuns ?? 0),
    error_rate: Number(r.error_rate ?? r.errorRate ?? 0),
    success_rate: Number(r.success_rate ?? r.successRate ?? 0),
    avg_duration_ms: optNum(r.avg_duration_ms, r.avgDurationMs),
    p50_duration_ms: optNum(r.p50_duration_ms, r.p50DurationMs),
    p95_duration_ms: optNum(r.p95_duration_ms, r.p95DurationMs),
    p99_duration_ms: optNum(r.p99_duration_ms, r.p99DurationMs),
  };
}

export async function getCodeExecutorCapabilities(): Promise<CodeExecutorCapability[]> {
  const res = await monitor.GetCodeExecutorCapabilities({});
  const backends = (res as { backends?: unknown[] }).backends ?? [];
  return backends.map((raw) => {
    const r = obj(raw);
    return {
      type: String(r.type ?? ''),
      available: Boolean(r.available ?? false),
      reason: String(r.reason ?? ''),
    };
  });
}

function selfCheckResultFromWire(raw: unknown): SelfCheckReport['check_results'][number] {
  const r = obj(raw);
  return {
    check_id: String(r.checkId ?? r.check_id ?? ''),
    checker: String(r.checker ?? ''),
    status: String(r.status ?? 'passed') as SelfCheckReport['check_results'][number]['status'],
    message: String(r.message ?? ''),
    details_json: String(r.detailsJson ?? r.details_json ?? ''),
    checked_at: String(r.checkedAt ?? r.checked_at ?? ''),
  };
}

function repairActionFromWire(raw: unknown): SelfCheckReport['repair_actions'][number] {
  const r = obj(raw);
  return {
    success: Boolean(r.success ?? false),
    action: String(r.action ?? ''),
    message: String(r.message ?? ''),
  };
}

function selfCheckReportFromWire(raw: unknown): SelfCheckReport {
  const r = obj(raw);
  const checkResults = (r.checkResults ?? r.check_results ?? []) as unknown[];
  const repairActions = (r.repairActions ?? r.repair_actions ?? []) as unknown[];
  return {
    id: String(r.id ?? ''),
    check_results: checkResults.map(selfCheckResultFromWire),
    overall_status: String(r.overallStatus ?? r.overall_status ?? 'passed') as SelfCheckReport['overall_status'],
    repair_actions: repairActions.map(repairActionFromWire),
    started_at: String(r.startedAt ?? r.started_at ?? ''),
    finished_at: String(r.finishedAt ?? r.finished_at ?? ''),
    duration_ms: Number(r.durationMs ?? r.duration_ms ?? 0),
  };
}

export async function triggerSelfCheck(): Promise<SelfCheckReport> {
  const res = await monitor.TriggerSelfCheck({});
  const report = (res as { report?: unknown }).report;
  return selfCheckReportFromWire(report);
}

export async function listSelfCheckReports(limit = 20, offset = 0): Promise<PaginatedResult<SelfCheckReport>> {
  const res = await monitor.ListSelfCheckReports({ limit, offset });
  const items = ((res as { items?: unknown[] }).items ?? []).map(selfCheckReportFromWire);
  return { items, total: Number((res as { total?: number }).total ?? items.length) };
}

export async function getHealStats(): Promise<HealStats> {
  const r = obj(await monitor.GetHealStats({}));
  const top = (r.topFailRules ?? []) as unknown[];
  return {
    total: Number(r.totalHeals ?? 0),
    success_rate: Number(r.successRate ?? 0),
    top_fail_rules: top.map((x) => ({ rule_id: String(obj(x).ruleId ?? ''), count: Number(obj(x).count ?? 0) })),
  };
}

export async function listHealRecords(limit = 10): Promise<PaginatedResult<HealRecord>> {
  const res = obj(
    await monitor.ListHealRecords({ limit, offset: 0, ruleId: undefined, status: undefined, sessionId: undefined }),
  );
  const items = ((res.items ?? []) as unknown[]).map((raw) => {
    const r = obj(raw);
    return {
      id: String(r.id ?? ''),
      rule_id: String(r.ruleId ?? ''),
      trigger_type: String(r.triggerType ?? ''),
      fix_action_type: String(r.fixActionType ?? ''),
      status: String(r.status ?? ''),
      reason: String(r.reason ?? ''),
      session_id: String(r.sessionId ?? r.session_id ?? ''),
      trace_id: String(r.traceId ?? r.trace_id ?? ''),
      created_at: String(r.createdAt ?? r.created_at ?? ''),
      confidence: r.confidence != null ? Number(r.confidence) : undefined,
      runtime_heal_attempts:
        (r.runtimeHealAttempts ?? r.runtime_heal_attempts) != null
          ? Number(r.runtimeHealAttempts ?? r.runtime_heal_attempts)
          : undefined,
    };
  });
  return { items, total: Number(res.total ?? items.length) };
}
