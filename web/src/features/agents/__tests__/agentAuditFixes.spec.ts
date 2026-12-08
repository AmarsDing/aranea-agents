import { describe, expect, it, vi, beforeEach } from 'vitest';
import { reactive, ref, computed } from 'vue';
import { setActivePinia, createPinia } from 'pinia';
import {
  defaultAgentAdvancedSettings,
  defaultAgentRuntimeConfig,
} from '../agentRuntimeConfig';
import { hydrateAgentRuntime } from '../agentRuntimeConfigHydrate';
import { buildAgentConfigJson, buildRuntimeSettingsPayload } from '../agentRuntimeConfigSerialize';
import { normalizeRuntimeSettingsFromWire, runtimeSettingsToWire } from '../wireNormalize';
import { serializePlannerForm, validatePlannerForm, defaultPlannerForm } from '../plannerConfig';
import { useAgentSettingsPersistence } from '../useAgentSettingsPersistence';
import { useAppStore } from '../../../stores/app';
import { emitSessionMutation } from '../../../stores/sessionMutationBus';
import type { Agent, AgentRuntimeSettings } from '../types';

function makeAgent(id: string, overrides: Partial<Agent> = {}): Agent {
  return {
    id,
    agent_key: id,
    display_name: `Agent ${id}`,
    provider: 'openai',
    model: 'gpt-4o',
    status: 'active',
    is_default: false,
    is_favorite: false,
    icon: 'smart_toy',
    agent_description: '',
    system_prompt_mode: 'complete',
    context_window: 128000,
    budget_monthly_cents: 0,
    taxonomy_position_id: '',
    config_json: '{}',
    created_at: '',
    updated_at: '',
    deleted_at: '',
    ...overrides,
  };
}

describe('Agent frontend audit fixes', () => {
  beforeEach(() => {
    setActivePinia(createPinia());
  });

  it('defaultAgentAdvancedSettings aligns compaction & summary defaults with backend (true)', () => {
    const adv = defaultAgentAdvancedSettings();
    expect(adv.context_compaction_enabled).toBe(true);
    expect(adv.session_summary_enabled).toBe(true);
  });

  it('clearable null values do not throw in buildAgentConfigJson or plannerConfig', () => {
    const cfg = defaultAgentRuntimeConfig();
    (cfg.evaluation as unknown as Record<string, unknown>).dataset_id = null;
    (cfg.evaluation as unknown as Record<string, unknown>).metrics = null;
    const raw = buildAgentConfigJson(cfg, []);
    const parsed = JSON.parse(raw) as { evaluation: { dataset_id: string; metrics: string } };
    expect(parsed.evaluation.dataset_id).toBe('');
    expect(parsed.evaluation.metrics).toBe('');

    const planner = defaultPlannerForm();
    planner.kind = 'builtin';
    (planner.builtin as unknown as Record<string, unknown>).reasoning_effort = null;
    expect(validatePlannerForm(planner)).toBeNull();
    expect(() => serializePlannerForm(planner)).not.toThrow();
  });

  it('hydrateAgentRuntime resets stale state across agent switches and preserves L3/L4 fields', () => {
    const cfg = reactive(defaultAgentRuntimeConfig());
    const adv = reactive(defaultAgentAdvancedSettings());

    const agentA = makeAgent('agent-a', {
      settings: {
        agent_id: 'agent-a',
        channel_id: 'ch-1',
        l3_enabled: true,
        l4_enabled: true,
      } as AgentRuntimeSettings,
      config_json: JSON.stringify({
        evaluation: { auto_after_turn: true, dataset_id: 'ds-a' },
        knowledge: { grounded_only: true },
        parallel_config: { max_concurrent_teams: 9 },
        memoryL3: { pii_policy: 'block' },
        memoryL4: { decay_interval_hours: 72, decay_overrides_json: '{"a":1}' },
      }),
    });
    hydrateAgentRuntime(cfg, adv, agentA);
    expect(cfg.evaluation.dataset_id).toBe('ds-a');
    expect(cfg.knowledge.grounded_only).toBe(true);
    expect(cfg.spirit.max_concurrent_teams).toBe(9);
    expect(cfg.memoryL3.pii_policy).toBe('block');
    expect(cfg.memoryL4.decay_interval_hours).toBe(72);
    expect(adv.channel_id).toBe('ch-1');

    // Switch to Agent B without evaluation/knowledge/parallel_config/settings
    const agentB = makeAgent('agent-b', { settings: undefined, config_json: '{}' });
    hydrateAgentRuntime(cfg, adv, agentB);
    expect(cfg.evaluation.dataset_id).toBe('');
    expect(cfg.knowledge.grounded_only).toBe(false);
    expect(adv.channel_id).toBe('');
  });

  it('saveAgent preserves proto-carried settings without UI editors and handleAdvancedSave keeps dialog open on failure', async () => {
    const patchSpy = vi.fn(async (_id: string, payload: Record<string, unknown>) => ({
      ...makeAgent('agent-1'),
      settings: payload.settings as AgentRuntimeSettings,
      files: [{ id: 'f1', agent_id: 'agent-1', name: 'IDENTITY.md', body: 'hi', sort_order: 10 }],
    }));
    const hydrateFilesSpy = vi.fn();
    const form = reactive(
      makeAgent('agent-1', {
        settings: {
          agent_id: 'agent-1',
          memory_compact_enabled: true,
          l0_snapshot_enabled: true,
          l2_recall_budget_tokens: 1200,
          tools_circuit_breaker_enabled: true,
          compression_buffer_ratio: 0.2,
        } as unknown as AgentRuntimeSettings,
      }),
    );
    const advancedState = reactive(defaultAgentAdvancedSettings());

    const persistence = useAgentSettingsPersistence({
      form,
      $q: { notify: vi.fn() },
      t: (k) => k,
      agentId: computed(() => form.id),
      detailStore: { fetchById: vi.fn(), patch: patchSpy },
      appStore: { upsertAgent: vi.fn() },
      channelsStore: { loadChannels: vi.fn(async () => []) },
      selectedProviderModelID: ref('openai/gpt-4o'),
      orphanProviderModel: ref(false),
      loadProviderModels: vi.fn(async () => {}),
      runAgentModelValidate: vi.fn(async () => ({ ok: true, message: '' })),
      validatePlannerFormState: () => null,
      serializePlannerFormState: () => ({}),
      hydratePlannerForm: vi.fn(),
      validateRalphLoopFormState: () => null,
      serializeRalphLoopFormState: () => ({}),
      hydrateRalphLoopForm: vi.fn(),
      hydrateSettings: vi.fn(),
      buildSettingsPayload: () => ({ tools_enabled: true }),
      buildConfigJson: () => '{}',
      onAdvancedSave: async (payload, save) => {
        Object.assign(advancedState, payload);
        await save();
      },
      advancedState,
      filesForSave: () => [{ name: 'IDENTITY.md', body: 'hi', sort_order: 10 }],
      snapshotFiles: vi.fn(),
      hydrateFiles: hydrateFilesSpy,
      refreshFileTokenEstimates: vi.fn(async () => {}),
      loadPromptPreview: vi.fn(async () => {}),
      syncPreviewModeFromAgent: vi.fn(),
      primeThumbnailCache: vi.fn(async () => {}),
      loadCatalogTools: vi.fn(async () => {}),
      loadSkillSlugOptions: vi.fn(async () => {}),
      loadSkillTagOptions: vi.fn(async () => {}),
      loadCodeExecutorCapabilities: vi.fn(async () => {}),
    });

    const ok = await persistence.saveAgent();
    expect(ok).toBe(true);
    const sentSettings = (patchSpy.mock.calls[0][1] as { settings: Record<string, unknown> }).settings;
    expect(sentSettings.memory_compact_enabled).toBe(true);
    expect(sentSettings.l0_snapshot_enabled).toBe(true);
    expect(sentSettings.l2_recall_budget_tokens).toBe(1200);
    expect(sentSettings.tools_circuit_breaker_enabled).toBe(true);
    expect(sentSettings.compression_buffer_ratio).toBe(0.2);
    expect(sentSettings.tools_enabled).toBe(true);
    expect(hydrateFilesSpy).toHaveBeenCalledTimes(1);

    // Failure in handleAdvancedSave keeps dialog open and reverts advancedState
    patchSpy.mockRejectedValueOnce(new Error('server error'));
    persistence.advancedDialog.value = true;
    await persistence.handleAdvancedSave({ ...advancedState, workspace: '/bad' });
    expect(persistence.advancedDialog.value).toBe(true);
    expect(advancedState.workspace).toBe('');
  });

  it('useAppStore removes deleted agent and reassigns selectedAgent on agent_removed mutation', () => {
    const appStore = useAppStore();
    const a1 = makeAgent('a1');
    const a2 = makeAgent('a2');
    appStore.agents = [a1, a2];
    appStore.selectedAgent = a1;

    emitSessionMutation({ type: 'agent_removed', agentId: 'a1' });
    expect(appStore.agents.map((a) => a.id)).toEqual(['a2']);
    expect(appStore.selectedAgent?.id).toBe('a2');
  });

  it('round-trips L4 decay proto fields through wireNormalize, hydrate, and serialize', () => {
    const normalized = normalizeRuntimeSettingsFromWire({
      agentId: 'agent-l4',
      l4Enabled: true,
      l4DecayIntervalHours: 48,
      l4DecayOverridesJson: '{"identity":720}',
    });
    expect(normalized?.l4_decay_interval_hours).toBe(48);
    expect(normalized?.l4_decay_overrides_json).toBe('{"identity":720}');

    const cfg = reactive(defaultAgentRuntimeConfig());
    const adv = reactive(defaultAgentAdvancedSettings());
    // Stale config_json.memoryL4 must NOT overwrite first-class proto settings.
    hydrateAgentRuntime(
      cfg,
      adv,
      makeAgent('agent-l4', {
        settings: normalized,
        config_json: JSON.stringify({ memoryL4: { decay_interval_hours: 999, decay_overrides_json: '{"stale":1}' } }),
      }),
    );
    expect(cfg.memoryL4.decay_interval_hours).toBe(48);
    expect(cfg.memoryL4.decay_overrides_json).toBe('{"identity":720}');

    const payload = buildRuntimeSettingsPayload(cfg, adv, { agent_id: 'agent-l4' });
    expect(payload.l4_decay_interval_hours).toBe(48);
    expect(payload.l4_decay_overrides_json).toBe('{"identity":720}');

    const wire = runtimeSettingsToWire(payload);
    expect(wire.l4DecayIntervalHours).toBe(48);
    expect(wire.l4DecayOverridesJson).toBe('{"identity":720}');
  });
});
