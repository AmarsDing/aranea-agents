import { describe, expect, it } from 'vitest';
import { createMCPServerServiceClient } from '../../../services/kratos/mcp_server/v1/index';

type RecordedCall = { path: string; method: string; body: string | null };

// Regression guard for the MCP server registry page: the rpc used to declare
// ListMCPServers(google.protobuf.Empty), so the generated client dropped
// page/pageSize/search and the request went out as a bare GET with no query,
// silently breaking server-side pagination and search.
describe('MCPServerService generated client', () => {
  it('ListMCPServers serializes page/pageSize/search into the query string', async () => {
    const calls: RecordedCall[] = [];
    const client = createMCPServerServiceClient((req) => {
      calls.push({ path: req.path, method: req.method, body: req.body });
      return Promise.resolve({ items: [], total: 0, page: 1, pageSize: 20 });
    });

    await client.ListMCPServers({
      page: 2,
      pageSize: 10,
      search: 'play wright',
      transport: 'streamable',
      enabled: 'true',
      healthStatus: 'ok',
    });

    expect(calls).toHaveLength(1);
    expect(calls[0].method).toBe('GET');
    expect(calls[0].body).toBeNull();
    expect(calls[0].path).toContain('page=2');
    expect(calls[0].path).toContain('pageSize=10');
    expect(calls[0].path).toContain('search=play%20wright');
    expect(calls[0].path).toContain('transport=streamable');
    expect(calls[0].path).toContain('enabled=true');
    expect(calls[0].path).toContain('healthStatus=ok');
  });

  it('ListMCPServers with no params sends a bare GET (legacy unpaginated path)', async () => {
    const calls: RecordedCall[] = [];
    const client = createMCPServerServiceClient((req) => {
      calls.push({ path: req.path, method: req.method, body: req.body });
      return Promise.resolve({ items: [], total: 0, page: 1, pageSize: 20 });
    });

    await client.ListMCPServers({
      page: undefined,
      pageSize: undefined,
      search: undefined,
      transport: undefined,
      enabled: undefined,
      healthStatus: undefined,
    });

    expect(calls).toHaveLength(1);
    expect(calls[0].path).toBe('v1/mcp-servers');
  });
});
