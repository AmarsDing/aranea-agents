import { defineComponent, ref } from 'vue';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { useNavStore } from '../../../stores/nav';
import {
  ONBOARDING_DONE_KEY,
  hasModelRoutePermission,
  quickSetupOnboardingModel,
  resetOnboardingCache,
  useTodayOnboarding,
} from '../useTodayOnboarding';

const mocks = vi.hoisted(() => ({
  listProviderModels: vi.fn(),
  createProviderModel: vi.fn(),
  updateProviderModel: vi.fn(),
  listAgents: vi.fn(),
  updateAgent: vi.fn(),
  listBridgeAgents: vi.fn(),
  listChannels: vi.fn(),
  listTaskSituations: vi.fn(),
}));

vi.mock('../../../services/kratos/llm_provider_model/v1/index', () => ({
  createLlmProviderModelServiceClient: () => ({
    ListProviderModels: mocks.listProviderModels,
    CreateProviderModel: mocks.createProviderModel,
    UpdateProviderModel: mocks.updateProviderModel,
  }),
}));
vi.mock('../../../services/kratos/agent/v1/index', () => ({
  createAgentServiceClient: () => ({
    ListAgents: mocks.listAgents,
    UpdateAgent: mocks.updateAgent,
  }),
}));
vi.mock('../../../services/kratos/agentbridge/v1/index', () => ({
  createAgentBridgeServiceClient: () => ({ ListAgents: mocks.listBridgeAgents }),
}));
vi.mock('../../../services/kratos/channel/v1/index', () => ({
  createChannelServiceClient: () => ({ ListChannels: mocks.listChannels }),
}));
vi.mock('../../../services/kratos/session/v1/index', () => ({
  createSessionV2ServiceClient: () => ({ ListTaskSituations: mocks.listTaskSituations }),
}));

function mountComposable(hasLocalActivity = ref(false)) {
  let state!: ReturnType<typeof useTodayOnboarding>;
  const Host = defineComponent({
    setup() {
      state = useTodayOnboarding(hasLocalActivity);
      return () => null;
    },
  });
  const wrapper = mount(Host);
  return { wrapper, state };
}

describe('useTodayOnboarding', () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    window.localStorage.clear();
    resetOnboardingCache();
    vi.clearAllMocks();
    mocks.listProviderModels.mockResolvedValue({ total: 1, items: [{ id: 'm1' }] });
    mocks.createProviderModel.mockResolvedValue({ id: 'm-new' });
    mocks.updateProviderModel.mockResolvedValue({ id: 'm1' });
    mocks.listAgents.mockResolvedValue({ total: 1, items: [{ id: 'a1' }] });
    mocks.updateAgent.mockResolvedValue({ id: 'a1' });
    mocks.listBridgeAgents.mockResolvedValue({ items: [{ agentKey: 'claude' }] });
    mocks.listChannels.mockResolvedValue({ total: 0, items: [] });
    mocks.listTaskSituations.mockResolvedValue({ total: 1, items: [{ id: 's1' }] });
  });

  afterEach(() => {
    window.localStorage.clear();
    resetOnboardingCache();
  });

  it('checks model route permissions properly', () => {
    expect(hasModelRoutePermission([], false)).toBe(true);
    expect(hasModelRoutePermission([], true)).toBe(false);
    expect(hasModelRoutePermission(['office.task'], true)).toBe(false);
    expect(hasModelRoutePermission(['*'], true)).toBe(true);
    expect(hasModelRoutePermission(['model.route'], true)).toBe(true);
    expect(hasModelRoutePermission(['model.*'], true)).toBe(true);
  });

  it('skips ListProviderModels when loaded permissions lack model.route/model.*/*', async () => {
    const nav = useNavStore();
    nav.loaded = true;
    nav.visiblePaths = ['/models', '/agents', '/settings/coding-tools', '/channels'];
    nav.permissions = ['agent.read', 'coding.manage'];

    mocks.listAgents.mockResolvedValue({ total: 0, items: [] });

    const { wrapper, state } = mountComposable();
    await flushPromises();

    expect(mocks.listProviderModels).not.toHaveBeenCalled();
    expect(state.steps.value.find((s) => s.key === 'model')?.done).toBe(true);
    expect(state.steps.value.find((s) => s.key === 'agents')?.done).toBe(false);
    expect(state.visible.value).toBe(true);
    wrapper.unmount();
  });

  it('treats rejected (403/5xx) probes as indeterminate and does not falsely mark incomplete or persist done', async () => {
    const nav = useNavStore();
    nav.loaded = true;
    nav.visiblePaths = ['/models', '/agents', '/settings/coding-tools', '/channels'];
    nav.permissions = ['*'];

    mocks.listProviderModels.mockRejectedValue(Object.assign(new Error('403 Forbidden'), { status: 403 }));
    mocks.listAgents.mockRejectedValue(new Error('500 Internal Server Error'));
    mocks.listBridgeAgents.mockResolvedValue({ items: [] });
    mocks.listChannels.mockRejectedValue(new Error('network error'));
    mocks.listTaskSituations.mockRejectedValue(new Error('timeout'));

    const { wrapper, state } = mountComposable();
    await flushPromises();

    // No probe positively succeeded with 0 across an entire step -> all indeterminate (done=true, hidden)
    expect(state.allDone.value).toBe(true);
    expect(state.visible.value).toBe(false);
    // Must NOT persist confirmed done because probes rejected
    expect(window.localStorage.getItem(ONBOARDING_DONE_KEY)).toBeNull();
    wrapper.unmount();
  });

  it('resolves Step 3 CTA dynamically to /channels when /settings/coding-tools is hidden', async () => {
    const nav = useNavStore();
    nav.loaded = true;
    nav.visiblePaths = ['/models', '/agents', '/channels'];
    nav.permissions = ['*'];

    mocks.listChannels.mockResolvedValue({ total: 0, items: [] });

    const { wrapper, state } = mountComposable();
    await flushPromises();

    const connectStep = state.steps.value.find((s) => s.key === 'connect');
    expect(connectStep?.done).toBe(false);
    expect(connectStep?.to).toBe('/channels');
    expect(mocks.listBridgeAgents).not.toHaveBeenCalled();
    wrapper.unmount();

    // When /settings/coding-tools IS visible, Step 3 targets /settings/coding-tools
    nav.visiblePaths = ['/models', '/agents', '/settings/coding-tools', '/channels'];
    const second = mountComposable();
    await flushPromises();
    expect(second.state.steps.value.find((s) => s.key === 'connect')?.to).toBe('/settings/coding-tools');
    second.wrapper.unmount();
  });

  it('caches confirmed allDone in module state + localStorage and skips RPCs on subsequent visits', async () => {
    const nav = useNavStore();
    nav.loaded = true;
    nav.visiblePaths = ['/models', '/agents', '/settings/coding-tools', '/channels'];
    nav.permissions = ['*'];

    const first = mountComposable();
    await flushPromises();

    expect(first.state.allDone.value).toBe(true);
    expect(first.state.visible.value).toBe(false);
    expect(window.localStorage.getItem(ONBOARDING_DONE_KEY)).toBe('1');
    expect(mocks.listProviderModels).toHaveBeenCalledTimes(1);
    first.wrapper.unmount();

    // Second mount in same session (module cache) -> 0 RPCs
    vi.clearAllMocks();
    const second = mountComposable();
    await flushPromises();
    expect(second.state.allDone.value).toBe(true);
    expect(second.state.visible.value).toBe(false);
    expect(mocks.listProviderModels).not.toHaveBeenCalled();
    expect(mocks.listAgents).not.toHaveBeenCalled();
    expect(mocks.listBridgeAgents).not.toHaveBeenCalled();
    expect(mocks.listChannels).not.toHaveBeenCalled();
    expect(mocks.listTaskSituations).not.toHaveBeenCalled();
    second.wrapper.unmount();

    // Simulated page reload (reset module cache, keep localStorage) -> still 0 RPCs
    resetOnboardingCache();
    vi.clearAllMocks();
    const third = mountComposable();
    await flushPromises();
    expect(third.state.allDone.value).toBe(true);
    expect(mocks.listProviderModels).not.toHaveBeenCalled();
    expect(mocks.listTaskSituations).not.toHaveBeenCalled();
    third.wrapper.unmount();
  });

  it('marks connect step optional so steps 1, 2, 4 complete allDone even without coding tools or channels', async () => {
    const nav = useNavStore();
    nav.loaded = true;
    nav.visiblePaths = ['/models', '/agents', '/settings/coding-tools', '/channels'];
    nav.permissions = ['*'];

    mocks.listBridgeAgents.mockResolvedValue({ items: [] });
    mocks.listChannels.mockResolvedValue({ total: 0, items: [] });

    const { wrapper, state } = mountComposable();
    await flushPromises();

    const connectStep = state.steps.value.find((s) => s.key === 'connect');
    expect(connectStep?.optional).toBe(true);
    expect(connectStep?.done).toBe(false);
    expect(state.allDone.value).toBe(true);
    expect(state.visible.value).toBe(false);
    wrapper.unmount();
  });

  it('auto-aligns orphan __spirit__ model to the first enabled catalog model and supports quickSetupOnboardingModel', async () => {
    const nav = useNavStore();
    nav.loaded = true;
    nav.visiblePaths = ['/models', '/agents', '/settings/coding-tools', '/channels'];
    nav.permissions = ['*'];

    mocks.listProviderModels.mockResolvedValue({
      total: 1,
      items: [{ id: 'm1', enabled: true, provider: 'deepseek', model: 'deepseek-chat' }],
    });
    mocks.listAgents.mockResolvedValue({
      total: 1,
      items: [{ id: 'sp-1', agentKey: '__spirit__', provider: 'openai', model: 'missing-model' }],
    });
    mocks.listTaskSituations.mockResolvedValue({ total: 0, items: [] });

    const { wrapper, state } = mountComposable();
    await flushPromises();

    expect(mocks.updateAgent).toHaveBeenCalledWith(
      expect.objectContaining({
        id: 'sp-1',
        agent: expect.objectContaining({ provider: 'deepseek', model: 'deepseek-chat' }),
      }),
    );
    expect(state.steps.value.find((s) => s.key === 'model')?.done).toBe(true);
    expect(state.steps.value.find((s) => s.key === 'firstTask')?.done).toBe(false);

    mocks.listProviderModels.mockResolvedValue({ total: 0, items: [] });
    await quickSetupOnboardingModel({
      presetId: 'deepseek',
      apiKey: 'sk-test-123',
      modelId: 'deepseek-reasoner',
    });
    expect(mocks.createProviderModel).toHaveBeenCalledWith(
      expect.objectContaining({
        key: 'deepseek:deepseek-reasoner',
        provider: 'deepseek',
        model: 'deepseek-reasoner',
        enabled: true,
      }),
    );
    wrapper.unmount();
  });

  it('merges existing configJson on UpdateProviderModel and rethrows update failures without falling back to Create', async () => {
    mocks.listProviderModels.mockResolvedValue({
      total: 1,
      items: [
        {
          id: 'm-existing',
          key: 'deepseek:deepseek-chat',
          provider: 'deepseek',
          model: 'deepseek-chat',
          enabled: false,
          configJson: JSON.stringify({
            context_window_k: 128,
            max_output_tokens: 8192,
            cost: { input: 0.14 },
            ha_candidates: ['backup-1'],
          }),
          metadataJson: '{"custom":true}',
        },
      ],
    });

    await quickSetupOnboardingModel({
      presetId: 'deepseek',
      apiKey: 'sk-merged',
      modelId: 'deepseek-chat',
    });

    expect(mocks.createProviderModel).not.toHaveBeenCalled();
    expect(mocks.updateProviderModel).toHaveBeenCalledTimes(1);
    const updateArg = mocks.updateProviderModel.mock.calls[0]?.[0] as {
      id: string;
      providerModel: { configJson: string };
    };
    const mergedCfg = JSON.parse(updateArg.providerModel.configJson) as Record<string, unknown>;
    expect(mergedCfg.context_window_k).toBe(128);
    expect(mergedCfg.max_output_tokens).toBe(8192);
    expect(mergedCfg.cost).toEqual({ input: 0.14 });
    expect(mergedCfg.ha_candidates).toEqual(['backup-1']);
    expect(mergedCfg.api_key).toBe('sk-merged');

    mocks.updateProviderModel.mockRejectedValueOnce(new Error('update failed 500'));
    await expect(
      quickSetupOnboardingModel({
        presetId: 'deepseek',
        apiKey: 'sk-merged',
        modelId: 'deepseek-chat',
      }),
    ).rejects.toThrow('update failed 500');
    expect(mocks.createProviderModel).not.toHaveBeenCalled();
  });

  it('skips non-chat models when auto-aligning orphan __spirit__', async () => {
    const nav = useNavStore();
    nav.loaded = true;
    nav.visiblePaths = ['/models', '/agents', '/settings/coding-tools', '/channels'];
    nav.permissions = ['*'];

    mocks.listProviderModels.mockResolvedValue({
      total: 4,
      items: [
        { id: 'm-emb', enabled: true, provider: 'openai', model: 'text-embedding-3-large' },
        { id: 'm-img', enabled: true, provider: 'openai', model: 'dall-e-3', capabilities: { text: false } },
        { id: 'm-tts', enabled: true, provider: 'openai', model: 'tts-1' },
        { id: 'm-chat', enabled: true, provider: 'deepseek', model: 'deepseek-chat', capabilities: { text: true } },
      ],
    });
    mocks.listAgents.mockResolvedValue({
      total: 1,
      items: [{ id: 'sp-1', agentKey: '__spirit__', provider: 'openai', model: 'missing-model' }],
    });

    const { wrapper } = mountComposable();
    await flushPromises();

    expect(mocks.updateAgent).toHaveBeenCalledWith(
      expect.objectContaining({
        id: 'sp-1',
        agent: expect.objectContaining({ provider: 'deepseek', model: 'deepseek-chat' }),
      }),
    );
    wrapper.unmount();
  });
});
