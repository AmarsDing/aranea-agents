import type { PlatformResourceInput } from '../platform/types';
import type { McpServerConfig, McpTransport } from './types';

export type McpPresetCategory = 'all' | 'search_docs' | 'dev_browser' | 'database' | 'productivity';

export type McpPresetFieldTarget = 'env' | 'arg_append' | 'auth_api_key' | 'header' | 'url';

export interface McpPresetField {
  key: string;
  labelKey: string;
  placeholder: string;
  hintKey?: string;
  secret?: boolean;
  required?: boolean;
  defaultValue?: string;
  target: McpPresetFieldTarget;
  targetName?: string;
}

export interface McpPreset {
  id: string;
  key: string;
  nameKey: string;
  category: Exclude<McpPresetCategory, 'all'>;
  icon: string;
  descKey: string;
  transport: McpTransport;
  runtime?: 'npx' | 'uvx' | 'docker' | 'node' | 'python';
  badgeKey: string;
  url?: string;
  command?: string;
  args?: string[];
  probe_mode?: 'connectivity' | 'auth_aware' | 'full_handshake';
  timeout_sec?: number;
  fields: McpPresetField[];
}

export const MCP_PRESET_CATEGORIES: Array<{ value: McpPresetCategory; labelKey: string }> = [
  { value: 'all', labelKey: 'cap.mcp.presets.catAll' },
  { value: 'search_docs', labelKey: 'cap.mcp.presets.catSearchDocs' },
  { value: 'dev_browser', labelKey: 'cap.mcp.presets.catDevBrowser' },
  { value: 'database', labelKey: 'cap.mcp.presets.catDatabase' },
  { value: 'productivity', labelKey: 'cap.mcp.presets.catProductivity' },
];

export const MCP_PRESETS: McpPreset[] = [
  {
    id: 'context7',
    key: 'context7',
    nameKey: 'cap.mcp.presets.items.context7.name',
    category: 'search_docs',
    icon: 'menu_book',
    descKey: 'cap.mcp.presets.items.context7.desc',
    transport: 'streamable_http',
    badgeKey: 'cap.mcp.presets.badges.noKey',
    url: 'https://mcp.context7.com/mcp',
    probe_mode: 'full_handshake',
    timeout_sec: 30,
    fields: [
      {
        key: 'api_key',
        labelKey: 'cap.mcp.presets.items.context7.apiKeyLabel',
        placeholder: 'ctx7sk-...',
        secret: true,
        required: false,
        target: 'header',
        targetName: 'CONTEXT7_API_KEY',
      },
    ],
  },
  {
    id: 'playwright',
    key: 'playwright',
    nameKey: 'cap.mcp.presets.items.playwright.name',
    category: 'dev_browser',
    icon: 'web',
    descKey: 'cap.mcp.presets.items.playwright.desc',
    transport: 'stdio',
    runtime: 'npx',
    badgeKey: 'cap.mcp.presets.badges.noKey',
    command: 'npx',
    args: ['-y', '@playwright/mcp@latest'],
    probe_mode: 'full_handshake',
    timeout_sec: 90,
    fields: [],
  },
  {
    id: 'filesystem',
    key: 'filesystem',
    nameKey: 'cap.mcp.presets.items.filesystem.name',
    category: 'dev_browser',
    icon: 'folder_open',
    descKey: 'cap.mcp.presets.items.filesystem.desc',
    transport: 'stdio',
    runtime: 'npx',
    badgeKey: 'cap.mcp.presets.badges.localDir',
    command: 'npx',
    args: ['-y', '@modelcontextprotocol/server-filesystem'],
    probe_mode: 'full_handshake',
    timeout_sec: 60,
    fields: [
      {
        key: 'root_dir',
        labelKey: 'cap.mcp.presets.items.filesystem.rootDirLabel',
        placeholder: '/data/projects',
        hintKey: 'cap.mcp.presets.items.filesystem.rootDirHint',
        required: true,
        target: 'arg_append',
      },
    ],
  },
  {
    id: 'fetch',
    key: 'fetch',
    nameKey: 'cap.mcp.presets.items.fetch.name',
    category: 'search_docs',
    icon: 'travel_explore',
    descKey: 'cap.mcp.presets.items.fetch.desc',
    transport: 'stdio',
    runtime: 'uvx',
    badgeKey: 'cap.mcp.presets.badges.noKey',
    command: 'uvx',
    args: ['mcp-server-fetch'],
    probe_mode: 'full_handshake',
    timeout_sec: 60,
    fields: [],
  },
  {
    id: 'github',
    key: 'github',
    nameKey: 'cap.mcp.presets.items.github.name',
    category: 'dev_browser',
    icon: 'code',
    descKey: 'cap.mcp.presets.items.github.desc',
    transport: 'streamable_http',
    badgeKey: 'cap.mcp.presets.badges.needsToken',
    url: 'https://api.githubcopilot.com/mcp/',
    probe_mode: 'auth_aware',
    timeout_sec: 45,
    fields: [
      {
        key: 'token',
        labelKey: 'cap.mcp.presets.items.github.tokenLabel',
        placeholder: 'ghp_... / github_pat_...',
        hintKey: 'cap.mcp.presets.items.github.tokenHint',
        secret: true,
        required: true,
        target: 'auth_api_key',
      },
    ],
  },
  {
    id: 'postgres',
    key: 'postgres',
    nameKey: 'cap.mcp.presets.items.postgres.name',
    category: 'database',
    icon: 'storage',
    descKey: 'cap.mcp.presets.items.postgres.desc',
    transport: 'stdio',
    runtime: 'npx',
    badgeKey: 'cap.mcp.presets.badges.needsDsn',
    command: 'npx',
    args: ['-y', '@modelcontextprotocol/server-postgres'],
    probe_mode: 'full_handshake',
    timeout_sec: 60,
    fields: [
      {
        key: 'dsn',
        labelKey: 'cap.mcp.presets.items.postgres.dsnLabel',
        placeholder: 'postgresql://readonly:pass@127.0.0.1:5432/mydb',
        hintKey: 'cap.mcp.presets.items.postgres.dsnHint',
        secret: true,
        required: true,
        target: 'arg_append',
      },
    ],
  },
  {
    id: 'sequential-thinking',
    key: 'sequential-thinking',
    nameKey: 'cap.mcp.presets.items.sequential.name',
    category: 'productivity',
    icon: 'psychology',
    descKey: 'cap.mcp.presets.items.sequential.desc',
    transport: 'stdio',
    runtime: 'npx',
    badgeKey: 'cap.mcp.presets.badges.noKey',
    command: 'npx',
    args: ['-y', '@modelcontextprotocol/server-sequential-thinking'],
    probe_mode: 'full_handshake',
    timeout_sec: 60,
    fields: [],
  },
  {
    id: 'memory-graph',
    key: 'memory-graph',
    nameKey: 'cap.mcp.presets.items.memory.name',
    category: 'database',
    icon: 'hub',
    descKey: 'cap.mcp.presets.items.memory.desc',
    transport: 'stdio',
    runtime: 'npx',
    badgeKey: 'cap.mcp.presets.badges.noKey',
    command: 'npx',
    args: ['-y', '@modelcontextprotocol/server-memory'],
    probe_mode: 'full_handshake',
    timeout_sec: 60,
    fields: [],
  },
  {
    id: 'tavily',
    key: 'tavily',
    nameKey: 'cap.mcp.presets.items.tavily.name',
    category: 'search_docs',
    icon: 'search',
    descKey: 'cap.mcp.presets.items.tavily.desc',
    transport: 'streamable_http',
    badgeKey: 'cap.mcp.presets.badges.needsApiKey',
    url: 'https://mcp.tavily.com/mcp/',
    probe_mode: 'auth_aware',
    timeout_sec: 45,
    fields: [
      {
        key: 'api_key',
        labelKey: 'cap.mcp.presets.items.tavily.apiKeyLabel',
        placeholder: 'tvly-...',
        secret: true,
        required: true,
        target: 'auth_api_key',
      },
    ],
  },
  {
    id: 'brave-search',
    key: 'brave-search',
    nameKey: 'cap.mcp.presets.items.brave.name',
    category: 'search_docs',
    icon: 'public',
    descKey: 'cap.mcp.presets.items.brave.desc',
    transport: 'stdio',
    runtime: 'npx',
    badgeKey: 'cap.mcp.presets.badges.needsApiKey',
    command: 'npx',
    args: ['-y', '@modelcontextprotocol/server-brave-search'],
    probe_mode: 'full_handshake',
    timeout_sec: 60,
    fields: [
      {
        key: 'api_key',
        labelKey: 'cap.mcp.presets.items.brave.apiKeyLabel',
        placeholder: 'BSA...',
        secret: true,
        required: true,
        target: 'env',
        targetName: 'BRAVE_API_KEY',
      },
    ],
  },
  {
    id: 'notion',
    key: 'notion',
    nameKey: 'cap.mcp.presets.items.notion.name',
    category: 'productivity',
    icon: 'description',
    descKey: 'cap.mcp.presets.items.notion.desc',
    transport: 'streamable_http',
    badgeKey: 'cap.mcp.presets.badges.needsToken',
    url: 'https://mcp.notion.com/mcp',
    probe_mode: 'auth_aware',
    timeout_sec: 45,
    fields: [
      {
        key: 'token',
        labelKey: 'cap.mcp.presets.items.notion.tokenLabel',
        placeholder: 'ntn_... / secret_...',
        secret: true,
        required: true,
        target: 'auth_api_key',
      },
    ],
  },
  {
    id: 'linear',
    key: 'linear',
    nameKey: 'cap.mcp.presets.items.linear.name',
    category: 'productivity',
    icon: 'checklist',
    descKey: 'cap.mcp.presets.items.linear.desc',
    transport: 'sse',
    badgeKey: 'cap.mcp.presets.badges.needsApiKey',
    url: 'https://mcp.linear.app/sse',
    probe_mode: 'auth_aware',
    timeout_sec: 45,
    fields: [
      {
        key: 'api_key',
        labelKey: 'cap.mcp.presets.items.linear.apiKeyLabel',
        placeholder: 'lin_api_...',
        secret: true,
        required: true,
        target: 'auth_api_key',
      },
    ],
  },
];

export function buildPayloadFromPreset(
  preset: McpPreset,
  values: Record<string, string>,
  overrideKey?: string,
  resolvedText?: { name?: string; description?: string },
): PlatformResourceInput {
  const args = [...(preset.args ?? [])];
  const env: Record<string, string> = {};
  const headers: Record<string, string> = {};
  let url = preset.url ?? '';
  let authApiKey = '';

  for (const field of preset.fields) {
    const val = (values[field.key] ?? field.defaultValue ?? '').trim();
    if (!val) continue;
    switch (field.target) {
      case 'arg_append':
        args.push(val);
        break;
      case 'env':
        env[field.targetName || field.key] = val;
        break;
      case 'header':
        headers[field.targetName || field.key] = val;
        break;
      case 'auth_api_key':
        authApiKey = val;
        break;
      case 'url':
        url = val;
        break;
    }
  }

  const config: McpServerConfig = {
    transport: preset.transport,
    url: preset.transport === 'stdio' ? '' : url,
    command: preset.transport === 'stdio' ? (preset.command ?? '') : '',
    args: preset.transport === 'stdio' ? args : [],
    headers: preset.transport === 'stdio' ? {} : headers,
    env,
    tool_prefix: '',
    timeout_sec: preset.timeout_sec ?? 60,
    session_reconnect_max: preset.transport === 'stdio' ? 0 : 2,
    require_user_credentials: false,
    allow_adhoc_http: false,
    probe_mode: preset.probe_mode ?? 'full_handshake',
  };

  if (authApiKey) {
    config.auth = {
      type: 'api_key',
      api_key: authApiKey,
      header_name: '',
    };
  }

  const key = (overrideKey || preset.key).trim();
  return {
    key,
    name: resolvedText?.name?.trim() || key,
    description: resolvedText?.description?.trim() || '',
    enabled: true,
    status: 'active',
    sort_order: 0,
    config_json: JSON.stringify(config),
    metadata_json: '{}',
  };
}
