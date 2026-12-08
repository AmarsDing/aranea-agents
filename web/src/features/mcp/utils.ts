export function parseJSON<T>(value: string | undefined, fallback: T): T {
  if (!value) return fallback;
  try {
    return JSON.parse(value) as T;
  } catch {
    return fallback;
  }
}

export type McpTestResult = { ok: boolean; message?: string; status?: string };

/**
 * Only downgrade stdio probe notifications to info when no live handshake tool
 * discovery ran (LookPath-only check without a discovered tool count).
 */
export function mcpTestNotify(result: McpTestResult): { type: string; message: string } {
  const base = result.message || result.status || '';
  const hasDiscoveredTools = /\d+/.test(base) && !/lookpath/i.test(base);
  const isStdioProbeOnly = result.ok && /stdio/i.test(base) && !hasDiscoveredTools;
  return {
    type: result.ok ? (isStdioProbeOnly ? 'info' : 'positive') : 'warning',
    message: base,
  };
}

/** Return an i18n diagnostic key for common MCP failure classes (SSRF / Auth / Runtime / Timeout / Refused). */
export function diagnoseMcpErrorKey(message?: string): string {
  const msg = (message || '').trim();
  if (!msg) return '';
  if (/ssrf|private|loopback|blocked|127\.0\.0\.1|localhost/i.test(msg)) {
    return 'cap.mcp.diag.ssrf';
  }
  if (/401|403|unauthorized|forbidden|auth/i.test(msg)) {
    return 'cap.mcp.diag.auth';
  }
  if (/lookpath|executable file not found|path|enoent/i.test(msg)) {
    return 'cap.mcp.diag.runtime';
  }
  if (/timeout|deadline exceeded/i.test(msg)) {
    return 'cap.mcp.diag.timeout';
  }
  if (/connection refused|refused/i.test(msg)) {
    return 'cap.mcp.diag.refused';
  }
  return '';
}
