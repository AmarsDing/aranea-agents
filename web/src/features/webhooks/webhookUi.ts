import type { CapTone } from '../../components/capability/capTypes';
import type { WebhookEventType, WebhookRow } from './types';

export type WebhookHeaderEntry = {
  key: string;
  value: string;
};

export type WebhookFormModel = {
  name: string;
  url: string;
  secret: string;
  enabled: boolean;
  eventTypes: string[];
  headers: WebhookHeaderEntry[];
};

export type WebhookCreatePreset = {
  id: string;
  icon: string;
  tone: CapTone;
  titleKey: string;
  descKey: string;
  defaultNameKey: string;
  eventTypes: WebhookEventType[];
};

export type WebhookEventMeta = {
  value: WebhookEventType;
  icon: string;
  tone: CapTone;
  labelKey: string;
  descKey: string;
};

export type WebhookUrlInspection = {
  valid: boolean;
  protocol: 'https' | 'http' | '';
  host: string;
  isPrivate: boolean;
};

export type WebhookDiffField = 'name' | 'url' | 'enabled' | 'events' | 'headers';

export type WebhookDiffSummary = {
  changedFields: WebhookDiffField[];
  willChangeSecret: boolean;
  dirty: boolean;
};

export const WEBHOOK_EVENT_META: readonly WebhookEventMeta[] = [
  {
    value: 'run.completed',
    icon: 'check_circle',
    tone: 'ok',
    labelKey: 'webhooksPage.eventRunCompleted',
    descKey: 'connect.webhooks.eventsDesc.runCompleted',
  },
  {
    value: 'run.failed',
    icon: 'error_outline',
    tone: 'alert',
    labelKey: 'webhooksPage.eventRunFailed',
    descKey: 'connect.webhooks.eventsDesc.runFailed',
  },
  {
    value: 'run.cancelled',
    icon: 'cancel',
    tone: 'off',
    labelKey: 'webhooksPage.eventRunCancelled',
    descKey: 'connect.webhooks.eventsDesc.runCancelled',
  },
  {
    value: 'graph.task.status',
    icon: 'account_tree',
    tone: 'pending',
    labelKey: 'webhooksPage.eventGraphTaskStatus',
    descKey: 'connect.webhooks.eventsDesc.graphTaskStatus',
  },
  {
    value: 'opportunity.created',
    icon: 'insights',
    tone: 'running',
    labelKey: 'webhooksPage.eventOpportunityCreated',
    descKey: 'connect.webhooks.eventsDesc.opportunityCreated',
  },
] as const;

export const WEBHOOK_CREATE_PRESETS: readonly WebhookCreatePreset[] = [
  {
    id: 'run-alert',
    icon: 'notification_important',
    tone: 'alert',
    titleKey: 'connect.webhooks.presets.runAlertTitle',
    descKey: 'connect.webhooks.presets.runAlertDesc',
    defaultNameKey: 'connect.webhooks.presets.runAlertDefaultName',
    eventTypes: ['run.failed'],
  },
  {
    id: 'run-lifecycle',
    icon: 'sync_alt',
    tone: 'ok',
    titleKey: 'connect.webhooks.presets.runLifecycleTitle',
    descKey: 'connect.webhooks.presets.runLifecycleDesc',
    defaultNameKey: 'connect.webhooks.presets.runLifecycleDefaultName',
    eventTypes: ['run.completed', 'run.failed', 'run.cancelled'],
  },
  {
    id: 'graph-sync',
    icon: 'account_tree',
    tone: 'pending',
    titleKey: 'connect.webhooks.presets.graphSyncTitle',
    descKey: 'connect.webhooks.presets.graphSyncDesc',
    defaultNameKey: 'connect.webhooks.presets.graphSyncDefaultName',
    eventTypes: ['graph.task.status'],
  },
  {
    id: 'intel-opportunity',
    icon: 'insights',
    tone: 'running',
    titleKey: 'connect.webhooks.presets.intelOpportunityTitle',
    descKey: 'connect.webhooks.presets.intelOpportunityDesc',
    defaultNameKey: 'connect.webhooks.presets.intelOpportunityDefaultName',
    eventTypes: ['opportunity.created'],
  },
] as const;

export const WEBHOOK_HEADER_PRESETS: ReadonlyArray<{ key: string; valuePlaceholder: string }> = [
  { key: 'Authorization', valuePlaceholder: 'Bearer <token>' },
  { key: 'X-Api-Key', valuePlaceholder: '<api-key>' },
  { key: 'X-Source', valuePlaceholder: 'aranea-gateway' },
];

export function parseWebhookEvents(json: string | null | undefined): string[] {
  if (!json?.trim()) return [];
  try {
    const parsed = JSON.parse(json);
    return Array.isArray(parsed) ? parsed.filter((v): v is string => typeof v === 'string') : [];
  } catch {
    return [];
  }
}

export function getWebhookEventMeta(value: string): WebhookEventMeta | undefined {
  return WEBHOOK_EVENT_META.find((item) => item.value === value);
}

/** 仅做格式预检（http/https + 可解析），同时识别常见本地/内网地址以给出提示。 */
export function inspectWebhookUrl(raw: string | null | undefined): WebhookUrlInspection {
  const trimmed = (raw ?? '').trim();
  if (!trimmed) {
    return { valid: false, protocol: '', host: '', isPrivate: false };
  }
  try {
    const parsed = new URL(trimmed);
    if (parsed.protocol !== 'https:' && parsed.protocol !== 'http:') {
      return { valid: false, protocol: '', host: '', isPrivate: false };
    }
    const hostname = parsed.hostname.toLowerCase();
    const isPrivate =
      hostname === 'localhost' ||
      hostname === '::1' ||
      hostname === '[::1]' ||
      hostname.endsWith('.local') ||
      hostname.endsWith('.internal') ||
      /^127\./.test(hostname) ||
      /^10\./.test(hostname) ||
      /^192\.168\./.test(hostname) ||
      /^172\.(1[6-9]|2\d|3[01])\./.test(hostname);
    return {
      valid: true,
      protocol: parsed.protocol === 'https:' ? 'https' : 'http',
      host: parsed.host,
      isPrivate,
    };
  } catch {
    return { valid: false, protocol: '', host: '', isPrivate: false };
  }
}

export function isValidWebhookUrl(raw: string | null | undefined): boolean {
  return inspectWebhookUrl(raw).valid;
}

/** 生成 24 字节加密随机 HMAC 签名密钥（whsec_<48-hex>）。 */
export function generateSigningSecret(): string {
  const bytes = new Uint8Array(24);
  if (typeof globalThis.crypto !== 'undefined' && typeof globalThis.crypto.getRandomValues === 'function') {
    globalThis.crypto.getRandomValues(bytes);
  } else {
    for (let i = 0; i < bytes.length; i += 1) {
      bytes[i] = Math.floor(Math.random() * 256);
    }
  }
  const hex = Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('');
  return `whsec_${hex}`;
}

export function formatFullWebhookTime(value: string | null | undefined): string {
  if (!value) return '—';
  const d = new Date(value);
  if (Number.isNaN(d.getTime())) return value;
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}

function normalizeHeadersMap(entries: WebhookHeaderEntry[]): Record<string, string> {
  const map: Record<string, string> = {};
  for (const item of entries) {
    const k = item.key.trim();
    const v = item.value.trim();
    if (k && v) map[k] = v;
  }
  return map;
}

function headersEqual(a: Record<string, string>, b: Record<string, string>): boolean {
  const aKeys = Object.keys(a).sort();
  const bKeys = Object.keys(b).sort();
  if (aKeys.length !== bKeys.length) return false;
  return aKeys.every((k, idx) => k === bKeys[idx] && a[k] === b[k]);
}

function eventsEqual(a: string[], b: string[]): boolean {
  const sortedA = [...new Set(a)].sort();
  const sortedB = [...new Set(b)].sort();
  if (sortedA.length !== sortedB.length) return false;
  return sortedA.every((item, idx) => item === sortedB[idx]);
}

/** 计算表单相对原始记录的变更，用于编辑态变更摘要和关闭前未保存提示。 */
export function computeWebhookDiff(original: WebhookRow | null, form: WebhookFormModel): WebhookDiffSummary {
  if (!original) {
    const hasHeaders = form.headers.some((h) => h.key.trim() || h.value.trim());
    const dirty = Boolean(
      form.name.trim() ||
      form.url.trim() ||
      form.secret.trim() ||
      form.eventTypes.length > 0 ||
      hasHeaders ||
      !form.enabled,
    );
    return {
      changedFields: [],
      willChangeSecret: Boolean(form.secret.trim()),
      dirty,
    };
  }

  const changedFields: WebhookDiffField[] = [];
  if (form.name.trim() !== original.name) changedFields.push('name');
  if (form.url.trim() !== original.url) changedFields.push('url');
  if (form.enabled !== original.enabled) changedFields.push('enabled');
  if (!eventsEqual(form.eventTypes, parseWebhookEvents(original.event_types_json))) {
    changedFields.push('events');
  }
  if (!headersEqual(normalizeHeadersMap(form.headers), original.headers ?? {})) {
    changedFields.push('headers');
  }
  const willChangeSecret = Boolean(form.secret.trim());
  return {
    changedFields,
    willChangeSecret,
    dirty: changedFields.length > 0 || willChangeSecret,
  };
}
