import { describe, it, expect } from 'vitest';
import {
  buildAraneaHubExportConfig,
  exportServerToMcpJson,
  parseMcpJsonImport,
  parseMcpQuickInput,
  slugifyMcpKey,
} from '../importers';
import { buildPayloadFromPreset, MCP_PRESETS } from '../presets';
import { diagnoseMcpErrorKey, mcpTestNotify } from '../utils';
import type { McpServerRow } from '../types';

describe('MCP importers', () => {
  it('slugifies package names and arbitrary labels cleanly', () => {
    expect(slugifyMcpKey('@modelcontextprotocol/server-filesystem')).toBe('filesystem');
    expect(slugifyMcpKey('mcp-server-fetch')).toBe('fetch');
    expect(slugifyMcpKey('My Custom Server!')).toBe('my-custom-server');
  });

  it('parses Cursor/Claude mcpServers JSON with stdio + HTTP + Bearer auth + conflict detection', () => {
    const raw = JSON.stringify({
      mcpServers: {
        context7: {
          type: 'streamableHttp',
          url: 'https://mcp.context7.com/mcp',
          headers: {
            Authorization: 'Bearer secret-token-123',
            'X-Custom': 'yes',
          },
        },
        filesystem: {
          command: 'npx',
          args: ['-y', '@modelcontextprotocol/server-filesystem', '/tmp'],
          env: { DEBUG_KEY: 'abc' },
        },
      },
    });

    const res = parseMcpJsonImport(raw, ['filesystem']);
    expect(res.errors).toEqual([]);
    expect(res.items).toHaveLength(2);

    const ctx7 = res.items.find((i) => i.key === 'context7')!;
    expect(ctx7.transport).toBe('streamable_http');
    expect(ctx7.conflict).toBe(false);
    expect(ctx7.hasSecrets).toBe(true);
    const ctx7Cfg = JSON.parse(ctx7.payload.config_json ?? '{}');
    expect(ctx7Cfg.auth).toEqual({ type: 'api_key', api_key: 'secret-token-123', header_name: '' });
    expect(ctx7Cfg.headers).toEqual({ 'X-Custom': 'yes' });

    const fsItem = res.items.find((i) => i.key === 'filesystem')!;
    expect(fsItem.transport).toBe('stdio');
    expect(fsItem.conflict).toBe(true);
    const fsCfg = JSON.parse(fsItem.payload.config_json ?? '{}');
    expect(fsCfg.command).toBe('npx');
    expect(fsCfg.args).toEqual(['-y', '@modelcontextprotocol/server-filesystem', '/tmp']);
    expect(fsCfg.env).toEqual({ DEBUG_KEY: 'abc' });
  });

  it('parses VS Code servers JSON and returns syntax error on invalid JSON', () => {
    const vsRes = parseMcpJsonImport(JSON.stringify({ servers: { linear: { url: 'https://mcp.linear.app/sse' } } }));
    expect(vsRes.errors).toEqual([]);
    expect(vsRes.items[0].transport).toBe('sse');

    const bad = parseMcpJsonImport('{not-json');
    expect(bad.items).toHaveLength(0);
    expect(bad.errors[0]).toContain('JSON');
  });

  it('parses 1-line quick commands and URLs', () => {
    const cmd = parseMcpQuickInput('npx -y @playwright/mcp@latest --headless');
    expect(cmd).toEqual({
      key: 'playwright',
      displayName: 'playwright',
      transport: 'stdio',
      url: '',
      command: 'npx',
      args: ['-y', '@playwright/mcp@latest', '--headless'],
    });

    const quoted = parseMcpQuickInput('npx -y @modelcontextprotocol/server-filesystem "C:/My Projects"');
    expect(quoted?.args).toEqual(['-y', '@modelcontextprotocol/server-filesystem', 'C:/My Projects']);

    const http = parseMcpQuickInput('https://mcp.context7.com/mcp');
    expect(http?.transport).toBe('streamable_http');
    expect(http?.key).toBe('context7');

    const sse = parseMcpQuickInput('https://mcp.linear.app/sse');
    expect(sse?.transport).toBe('sse');
  });

  it('exports server row and Aranea Hub configs as standard mcpServers JSON', () => {
    const row = {
      key: 'context7',
      config_json: JSON.stringify({
        transport: 'streamable_http',
        url: 'https://mcp.context7.com/mcp',
        auth: { type: 'api_key' },
      }),
    } as McpServerRow;
    const exported = JSON.parse(exportServerToMcpJson(row));
    expect(exported.mcpServers.context7.url).toBe('https://mcp.context7.com/mcp');
    expect(exported.mcpServers.context7.headers.Authorization).toBe('Bearer <YOUR_TOKEN>');

    const hub = JSON.parse(buildAraneaHubExportConfig('https://aranea.example.com/', 'hub'));
    expect(hub.mcpServers['aranea-mcp-hub'].url).toBe('https://aranea.example.com/mcp/hub/');
    const cp = JSON.parse(buildAraneaHubExportConfig('https://aranea.example.com', 'control-plane'));
    expect(cp.mcpServers['aranea-control-plane'].url).toBe('https://aranea.example.com/mcp');
  });
});

describe('MCP presets & diagnostics', () => {
  it('builds valid payload from filesystem and github presets', () => {
    const fsPreset = MCP_PRESETS.find((p) => p.id === 'filesystem')!;
    const fsPayload = buildPayloadFromPreset(fsPreset, { root_dir: '/data/code' });
    const fsCfg = JSON.parse(fsPayload.config_json ?? '{}');
    expect(fsCfg.command).toBe('npx');
    expect(fsCfg.args).toContain('/data/code');

    const ghPreset = MCP_PRESETS.find((p) => p.id === 'github')!;
    const ghPayload = buildPayloadFromPreset(ghPreset, { token: 'ghp_test123' }, 'github-work');
    expect(ghPayload.key).toBe('github-work');
    const ghCfg = JSON.parse(ghPayload.config_json ?? '{}');
    expect(ghCfg.auth.api_key).toBe('ghp_test123');
  });

  it('classifies stdio handshake success as positive and LookPath-only as info', () => {
    expect(mcpTestNotify({ ok: true, message: 'stdio 握手成功，发现 8 个工具' }).type).toBe('positive');
    expect(mcpTestNotify({ ok: true, message: 'stdio 命令校验通过，未在测试中启动子进程' }).type).toBe('info');
    expect(mcpTestNotify({ ok: false, message: 'HTTP 401' }).type).toBe('warning');
  });

  it('produces actionable diagnostics for SSRF and auth errors', () => {
    expect(diagnoseMcpErrorKey('mcp url failed SSRF check: loopback blocked')).toBe('cap.mcp.diag.ssrf');
    expect(diagnoseMcpErrorKey('HTTP 401 Unauthorized')).toBe('cap.mcp.diag.auth');
    expect(diagnoseMcpErrorKey('executable file not found in PATH')).toBe('cap.mcp.diag.runtime');
  });
});
