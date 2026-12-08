import type { PlatformResourceInput } from '../platform/types';
import type { McpServerConfig, McpServerRow, McpTransport } from './types';
import { parseJSON } from './utils';

export interface McpParsedImportItem {
  key: string;
  name: string;
  description: string;
  transport: McpTransport;
  endpointSummary: string;
  hasSecrets: boolean;
  conflict: boolean;
  payload: PlatformResourceInput;
}

export interface McpJsonImportParseResult {
  items: McpParsedImportItem[];
  errors: string[];
}

export interface McpQuickInputParsed {
  key: string;
  displayName: string;
  transport: McpTransport;
  url: string;
  command: string;
  args: string[];
}

/** Convert arbitrary name / npm package / hostname into a valid MCP server key slug. */
export function slugifyMcpKey(raw: string): string {
  let text = raw.trim().toLowerCase();
  const scoped = /^@([^/]+)\/(.+)$/.exec(text);
  if (scoped) {
    const [, scope, pkg] = scoped;
    const strippedPkg = pkg.replace(/^(mcp-server-|server-|mcp-)/, '').replace(/(-mcp|-server)$/, '');
    text = !strippedPkg || strippedPkg === 'mcp' || strippedPkg === 'server' ? scope : strippedPkg;
  } else {
    text = text.replace(/^(mcp-server-|server-|mcp-)/, '');
  }
  const cleaned = text.replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '');
  return cleaned || 'mcp-server';
}

function normalizeImportTransport(rawType: unknown, hasCommand: boolean, url: string): McpTransport {
  const t = String(rawType ?? '')
    .trim()
    .toLowerCase();
  if (t === 'stdio') return 'stdio';
  if (t === 'sse') return 'sse';
  if (t === 'streamable' || t === 'streamable_http' || t === 'streamablehttp' || t === 'http') {
    return 'streamable_http';
  }
  if (hasCommand) return 'stdio';
  if (/\/sse(\?|$)/i.test(url)) return 'sse';
  return 'streamable_http';
}

function toStringRecord(val: unknown): Record<string, string> {
  if (!val || typeof val !== 'object' || Array.isArray(val)) return {};
  const out: Record<string, string> = {};
  for (const [k, v] of Object.entries(val as Record<string, unknown>)) {
    const key = k.trim();
    if (!key || v === undefined || v === null) continue;
    out[key] = String(v);
  }
  return out;
}

function recordHasSecret(rec: Record<string, string>): boolean {
  return Object.keys(rec).some((k) => /authorization|token|secret|password|key|cookie|bearer/i.test(k));
}

function parseSingleEntry(
  rawKey: string,
  entry: Record<string, unknown>,
  existingKeys: Set<string>,
): { item?: McpParsedImportItem; error?: string } {
  const url = String(entry.url ?? entry.serverUrl ?? entry.baseUrl ?? '').trim();
  const command = String(entry.command ?? '').trim();
  const args = Array.isArray(entry.args) ? entry.args.map((a) => String(a)).filter(Boolean) : [];
  const headers = toStringRecord(entry.headers);
  const env = toStringRecord(entry.env);
  const transport = normalizeImportTransport(entry.transport ?? entry.type, Boolean(command) && !url, url);

  if (transport === 'stdio' && !command) {
    return { error: `[${rawKey}] missing required "command" field` };
  }
  if (transport !== 'stdio' && !/^https?:\/\//i.test(url)) {
    return { error: `[${rawKey}] missing valid http(s) "url" field` };
  }

  // 自动识别 Authorization: Bearer <token> 提升到 auth.api_key，保留其他 headers
  let auth: McpServerConfig['auth'] | undefined;
  const cleanHeaders: Record<string, string> = {};
  for (const [hk, hv] of Object.entries(headers)) {
    if (hk.toLowerCase() === 'authorization' && /^bearer\s+/i.test(hv) && !auth) {
      auth = {
        type: 'api_key',
        api_key: hv.replace(/^bearer\s+/i, '').trim(),
        header_name: '',
      };
    } else {
      cleanHeaders[hk] = hv;
    }
  }

  const key = slugifyMcpKey(rawKey);
  const displayName = String(entry.name ?? entry.display_name ?? rawKey).trim() || key;
  const description = String(entry.description ?? '').trim();
  const timeoutSec = Number(entry.timeout_sec ?? entry.timeout ?? 60) || 60;

  const config: McpServerConfig = {
    transport,
    url: transport === 'stdio' ? '' : url,
    command: transport === 'stdio' ? command : '',
    args: transport === 'stdio' ? args : [],
    headers: transport === 'stdio' ? {} : cleanHeaders,
    env,
    ...(auth ? { auth } : {}),
    tool_prefix: String(entry.tool_prefix ?? '').trim(),
    timeout_sec: timeoutSec,
    session_reconnect_max: transport === 'stdio' ? 0 : 2,
    require_user_credentials: Boolean(entry.require_user_credentials),
    allow_adhoc_http: Boolean(entry.allow_adhoc_http),
    probe_mode: auth ? 'auth_aware' : 'full_handshake',
  };

  const endpointSummary = transport === 'stdio' ? [command, ...args].join(' ') : url;
  const hasSecrets = Boolean(auth) || recordHasSecret(cleanHeaders) || recordHasSecret(env);

  return {
    item: {
      key,
      name: displayName,
      description,
      transport,
      endpointSummary,
      hasSecrets,
      conflict: existingKeys.has(key.toLowerCase()),
      payload: {
        key,
        name: displayName,
        description,
        enabled: entry.disabled === true ? false : entry.enabled !== false,
        status: 'active',
        sort_order: 0,
        config_json: JSON.stringify(config),
        metadata_json: '{}',
      },
    },
  };
}

/**
 * 解析主流客户端的 MCP JSON 配置：
 * 1. { "mcpServers": { "name": { ... } } }（Cursor / Claude Desktop / Cherry Studio / Cline）
 * 2. { "servers": { "name": { ... } } }（VS Code）
 * 3. 单个服务器对象 { "command": ..., "args": [...] } 或 { "url": "..." }
 */
export function parseMcpJsonImport(rawText: string, existingKeys: string[] = []): McpJsonImportParseResult {
  const trimmed = rawText.trim();
  if (!trimmed) return { items: [], errors: [] };

  let parsed: unknown;
  try {
    parsed = JSON.parse(trimmed);
  } catch (err) {
    return {
      items: [],
      errors: [`JSON syntax error: ${err instanceof Error ? err.message : String(err)}`],
    };
  }

  if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
    return { items: [], errors: ['Expected a JSON object such as {"mcpServers": {...}}'] };
  }

  const existingSet = new Set(existingKeys.map((k) => k.trim().toLowerCase()));
  const root = parsed as Record<string, unknown>;
  const mapSource =
    (root.mcpServers && typeof root.mcpServers === 'object' && !Array.isArray(root.mcpServers)
      ? (root.mcpServers as Record<string, unknown>)
      : null) ||
    (root.servers && typeof root.servers === 'object' && !Array.isArray(root.servers)
      ? (root.servers as Record<string, unknown>)
      : null);

  const items: McpParsedImportItem[] = [];
  const errors: string[] = [];

  if (mapSource) {
    const entries = Object.entries(mapSource);
    if (entries.length === 0) {
      return { items: [], errors: ['mcpServers object is empty'] };
    }
    for (const [rawKey, val] of entries) {
      if (!val || typeof val !== 'object' || Array.isArray(val)) {
        errors.push(`[${rawKey}] invalid server entry`);
        continue;
      }
      const res = parseSingleEntry(rawKey, val as Record<string, unknown>, existingSet);
      if (res.error) errors.push(res.error);
      if (res.item) items.push(res.item);
    }
    return { items, errors };
  }

  // 单个服务器对象
  if ('command' in root || 'url' in root || 'serverUrl' in root) {
    const guessedName =
      String(root.key ?? root.name ?? '').trim() ||
      (typeof root.url === 'string' ? guessNameFromUrl(root.url) : guessNameFromArgs(root.command, root.args));
    const res = parseSingleEntry(guessedName, root, existingSet);
    if (res.error) errors.push(res.error);
    if (res.item) items.push(res.item);
    return { items, errors };
  }

  // 裸映射 { "context7": { "url": "..." }, ... }
  const bareEntries = Object.entries(root);
  for (const [rawKey, val] of bareEntries) {
    if (!val || typeof val !== 'object' || Array.isArray(val)) {
      errors.push(`[${rawKey}] invalid server entry`);
      continue;
    }
    const res = parseSingleEntry(rawKey, val as Record<string, unknown>, existingSet);
    if (res.error) errors.push(res.error);
    if (res.item) items.push(res.item);
  }
  return { items, errors };
}

function guessNameFromUrl(rawUrl: string): string {
  try {
    const u = new URL(rawUrl);
    const parts = u.hostname.split('.').filter((p) => p && p !== 'mcp' && p !== 'api' && p !== 'www');
    return parts[0] || u.hostname;
  } catch {
    return 'remote-mcp';
  }
}

function guessNameFromArgs(command: unknown, args: unknown): string {
  if (Array.isArray(args)) {
    for (const item of args) {
      const s = String(item ?? '').trim();
      if (!s || s.startsWith('-')) continue;
      const pkg = s.replace(/@(latest|[0-9].*)$/, '');
      return slugifyMcpKey(pkg);
    }
  }
  return slugifyMcpKey(String(command ?? 'stdio-mcp'));
}

/** 带引号感知的命令行拆分，用于智能解析 `npx -y @playwright/mcp@latest` 等粘贴内容。 */
export function splitShellArgs(line: string): string[] {
  const out: string[] = [];
  let cur = '';
  let quote: '"' | "'" | '' = '';
  for (let i = 0; i < line.length; i++) {
    const ch = line[i];
    if (quote) {
      if (ch === quote) {
        quote = '';
      } else {
        cur += ch;
      }
      continue;
    }
    if (ch === '"' || ch === "'") {
      quote = ch;
      continue;
    }
    if (/\s/.test(ch)) {
      if (cur) {
        out.push(cur);
        cur = '';
      }
      continue;
    }
    cur += ch;
  }
  if (cur) out.push(cur);
  return out;
}

/** 智能解析单行 URL 或命令行（如 `npx -y ...` / `uvx ...` / `https://.../mcp`）。 */
export function parseMcpQuickInput(raw: string): McpQuickInputParsed | null {
  const text = raw.trim();
  if (!text) return null;
  if (/^https?:\/\//i.test(text)) {
    const transport: McpTransport = /\/sse(\?|$)/i.test(text) ? 'sse' : 'streamable_http';
    const guessed = guessNameFromUrl(text);
    return {
      key: slugifyMcpKey(guessed),
      displayName: guessed,
      transport,
      url: text,
      command: '',
      args: [],
    };
  }
  const tokens = splitShellArgs(text);
  if (tokens.length === 0) return null;
  const [command, ...args] = tokens;
  const guessed = guessNameFromArgs(command, args);
  return {
    key: slugifyMcpKey(guessed),
    displayName: guessed,
    transport: 'stdio',
    url: '',
    command,
    args,
  };
}

/** 导出单台 MCP 服务器为标准 Cursor / Claude / Cherry Studio JSON 片段。 */
export function exportServerToMcpJson(row: McpServerRow): string {
  const cfg = parseJSON<McpServerConfig>(row.config_json, {});
  const entry: Record<string, unknown> = {};
  if (cfg.transport === 'stdio') {
    entry.command = cfg.command || '';
    if (cfg.args?.length) entry.args = cfg.args;
    if (cfg.env && Object.keys(cfg.env).length) entry.env = cfg.env;
  } else {
    entry.type = cfg.transport === 'sse' ? 'sse' : 'streamableHttp';
    entry.url = cfg.url || '';
    const headers: Record<string, string> = { ...(cfg.headers ?? {}) };
    if (cfg.auth?.type) {
      const hName = cfg.auth.header_name?.trim() || 'Authorization';
      if (!headers[hName]) {
        headers[hName] = hName.toLowerCase() === 'authorization' ? 'Bearer <YOUR_TOKEN>' : '<YOUR_API_KEY>';
      }
    }
    if (Object.keys(headers).length) entry.headers = headers;
  }
  return JSON.stringify({ mcpServers: { [row.key]: entry } }, null, 2);
}

/** 生成外部客户端（Cursor / Claude Code / Cherry Studio）接入 Aranea 自身 MCP Hub 的 JSON 配置。 */
export function buildAraneaHubExportConfig(origin: string, mode: 'hub' | 'control-plane'): string {
  const base = origin.replace(/\/+$/, '');
  if (mode === 'control-plane') {
    return JSON.stringify(
      {
        mcpServers: {
          'aranea-control-plane': {
            type: 'streamableHttp',
            url: `${base}/mcp`,
            headers: {
              Authorization: 'Bearer <YOUR_AUTOMATION_DEVICE_TOKEN>',
            },
          },
        },
      },
      null,
      2,
    );
  }
  return JSON.stringify(
    {
      mcpServers: {
        'aranea-mcp-hub': {
          type: 'streamableHttp',
          url: `${base}/mcp/hub/`,
          headers: {
            Authorization: 'Bearer <YOUR_ARANEA_ADMIN_TOKEN>',
          },
        },
      },
    },
    null,
    2,
  );
}
