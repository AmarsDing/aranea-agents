import { describe, expect, it, vi } from 'vitest';
import { mount, flushPromises } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { i18n } from '../../i18n';
import McpServersPage from '../McpServersPage.vue';

vi.mock('../../features/mcp/api', () => ({
  listMcpServers: vi.fn(async () => []),
  listMcpServersPaged: vi.fn(async () => ({
    items: [],
    total: 0,
    page: 1,
    page_size: 20,
    summary: {
      enabled_agent_count: 103,
      total_agent_count: 324,
      total_server_count: 0,
      enabled_server_count: 0,
      healthy_server_count: 0,
      error_server_count: 0,
      total_tool_count: 0,
    },
  })),
  checkMcpRuntimes: vi.fn(async () => [{ name: 'docker', available: true, path: '/usr/bin/docker', version: '27' }]),
  createMcpServer: vi.fn(),
  updateMcpServer: vi.fn(),
  deleteMcpServer: vi.fn(),
  testMcpServer: vi.fn(),
  validateMcpServer: vi.fn(),
  listMcpUserCredentials: vi.fn(async () => []),
  upsertMcpUserCredential: vi.fn(),
  deleteMcpUserCredential: vi.fn(),
  inspectMcpServerTools: vi.fn(),
  callMcpServerTool: vi.fn(),
  listMcpServerAgents: vi.fn(async () => []),
}));

vi.mock('quasar', () => ({
  useQuasar: () => ({ notify: vi.fn() }),
  Notify: { create: vi.fn() },
}));

describe('McpServersPage real i18n mount', () => {
  it('mounts cleanly with real i18n and renders empty state', async () => {
    const target = document.createElement('div');
    target.id = 'app-tab-actions';
    document.body.appendChild(target);

    const pinia = createPinia();
    setActivePinia(pinia);

    const errors: unknown[] = [];
    const wrapper = mount(McpServersPage, {
      attachTo: document.body,
      global: {
        plugins: [pinia, i18n],
        stubs: {
          'q-page': { template: '<main class="q-page"><slot /></main>' },
          'q-btn': { template: '<button><slot /></button>' },
          'q-icon': { template: '<i />' },
          'q-input': { template: '<input />' },
          'q-select': { template: '<select />' },
          'q-tooltip': { template: '<span />' },
          'q-dialog': { template: '<div><slot /></div>' },
          'q-card': { template: '<div><slot /></div>' },
          'q-card-section': { template: '<div><slot /></div>' },
          'q-card-actions': { template: '<div><slot /></div>' },
          'q-tabs': { template: '<div><slot /></div>' },
          'q-tab': { template: '<div><slot /></div>' },
          'q-tab-panels': { template: '<div><slot /></div>' },
          'q-tab-panel': { template: '<div><slot /></div>' },
          'q-drawer': { template: '<div><slot /></div>' },
          'q-toggle': { template: '<input type="checkbox" />' },
          'q-spinner': { template: '<span />' },
          'q-spinner-dots': { template: '<span />' },
        },
        config: {
          errorHandler: (err) => {
            console.error('VUE_ERR:', err);
            errors.push(err);
          },
        },
      },
    });

    await flushPromises();
    expect(errors).toEqual([]);
    expect(wrapper.find('.mcp-empty-grid').exists()).toBe(true);
    expect(target.querySelectorAll('button').length).toBeGreaterThan(0);
    wrapper.unmount();
    target.remove();
  });
});
