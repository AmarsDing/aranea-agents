import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { effectScope, nextTick, reactive, ref } from 'vue';
import { useChatProviderOptions } from '../useChatProviderOptions';
import type { PlatformResource } from '../../../platform/types';
import type { useAppStore } from '../../../../stores/app';

const mocks = vi.hoisted(() => ({
  listChatOptions: vi.fn(),
  loadResource: vi.fn(),
}));

vi.mock('../../../../stores/chat/runtimeStore', () => ({
  useChatRuntimeStore: () => ({ listChatOptions: mocks.listChatOptions }),
}));

vi.mock('../../../../stores/platform', () => ({
  usePlatformStore: () => ({ loadResource: mocks.loadResource }),
}));

function makeCatalogModel(provider: string, model: string, id = `${provider}/${model}`): PlatformResource {
  return {
    id,
    resource: 'llm-provider-models',
    key: `${provider}/${model}`,
    name: model,
    description: '',
    status: 'active',
    enabled: true,
    sort_order: 0,
    parent_id: '',
    level: '',
    agent_id: '',
    provider,
    model,
    is_system: false,
    config_json: '{}',
    metadata_json: '{}',
    dept_lead_agent_id: '',
    dept_lead_config_json: '{}',
    created_at: '',
    updated_at: '',
    deleted_at: '',
  };
}

const cleanups: Array<() => void> = [];

beforeEach(() => {
  vi.clearAllMocks();
  localStorage.clear();
  mocks.listChatOptions.mockResolvedValue([]);
  mocks.loadResource.mockResolvedValue([
    makeCatalogModel('deepseek', 'deepseek-v4-flash', 'm-ds'),
    makeCatalogModel('qwen', 'qwen-max', 'm-qwen'),
  ]);
});

afterEach(() => {
  cleanups.splice(0).forEach((stop) => stop());
});

describe('useChatProviderOptions bidirectional agent model sync', () => {
  it('defaults to the selected agent model even when localStorage has an older model', async () => {
    localStorage.setItem('chat:model', 'deepseek/deepseek-v4-flash');
    const store = reactive({
      selectedAgent: { id: 'agent___spirit__', provider: 'qwen', model: 'qwen-max' },
    }) as unknown as ReturnType<typeof useAppStore>;

    const scope = effectScope();
    const opts = scope.run(() => useChatProviderOptions(store, { entityKind: () => 'agent' }))!;
    cleanups.push(() => scope.stop());

    await opts.loadChatOptions();
    expect(opts.modelProvider.value).toBe('qwen/qwen-max');
  });

  it('re-syncs the chat dropdown when the agent config changes or when switching agents', async () => {
    const store = reactive({
      selectedAgent: { id: 'agent___spirit__', provider: 'deepseek', model: 'deepseek-v4-flash' },
    }) as unknown as ReturnType<typeof useAppStore>;

    const scope = effectScope();
    const opts = scope.run(() => useChatProviderOptions(store, { entityKind: () => 'agent' }))!;
    cleanups.push(() => scope.stop());

    await opts.loadChatOptions();
    expect(opts.modelProvider.value).toBe('deepseek/deepseek-v4-flash');

    // Agent model updated from Agent Management / Settings
    store.selectedAgent = { id: 'agent___spirit__', provider: 'qwen', model: 'qwen-max' } as never;
    await nextTick();
    expect(opts.modelProvider.value).toBe('qwen/qwen-max');

    // Switch to another agent configured with deepseek
    store.selectedAgent = { id: 'agent-other', provider: 'deepseek', model: 'deepseek-v4-flash' } as never;
    await nextTick();
    expect(opts.modelProvider.value).toBe('deepseek/deepseek-v4-flash');
  });

  it('persists model switch from chat back to the selected agent configuration', async () => {
    const persist = vi.fn();
    const store = reactive({
      selectedAgent: { id: 'agent___spirit__', provider: 'deepseek', model: 'deepseek-v4-flash' },
    }) as unknown as ReturnType<typeof useAppStore>;

    const scope = effectScope();
    const opts = scope.run(() =>
      useChatProviderOptions(store, { entityKind: () => 'agent', onAgentModelPersist: persist }),
    )!;
    cleanups.push(() => scope.stop());

    await opts.loadChatOptions();
    opts.onProviderChange('qwen/qwen-max');

    expect(opts.modelProvider.value).toBe('qwen/qwen-max');
    expect(persist).toHaveBeenCalledWith('agent___spirit__', 'qwen', 'qwen-max');
  });

  it('uses localStorage fallback and does not persist to an agent in team mode', async () => {
    const persist = vi.fn();
    const entityKind = ref<'agent' | 'team'>('team');
    localStorage.setItem('chat:model', 'qwen/qwen-max');
    const store = reactive({
      selectedAgent: { id: 'agent___spirit__', provider: 'deepseek', model: 'deepseek-v4-flash' },
    }) as unknown as ReturnType<typeof useAppStore>;

    const scope = effectScope();
    const opts = scope.run(() =>
      useChatProviderOptions(store, { entityKind: () => entityKind.value, onAgentModelPersist: persist }),
    )!;
    cleanups.push(() => scope.stop());

    await opts.loadChatOptions();
    expect(opts.modelProvider.value).toBe('qwen/qwen-max');

    opts.onProviderChange('deepseek/deepseek-v4-flash');
    expect(persist).not.toHaveBeenCalled();
    expect(localStorage.getItem('chat:model')).toBe('deepseek/deepseek-v4-flash');
  });
});
