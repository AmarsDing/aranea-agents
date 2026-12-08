/** Agent settings persistence: save, load, reload, and advanced-save logic. */

import { ref } from 'vue';
import type { ComputedRef, Ref } from 'vue';
import type { Agent, AgentPromptFile, AgentRuntimeSettings } from './types';
import type { AgentAdvancedSettingsForm } from './agentRuntimeConfig';
import type { AgentRuntimeHydrateHooks } from './useAgentRuntimeConfig';

export interface UseAgentSettingsPersistenceDeps {
  form: Agent;
  $q: { notify: (opts: { type?: string; message: string }) => void };
  t: (key: string) => string;
  agentId: ComputedRef<string>;

  detailStore: {
    fetchById: (id: string) => Promise<Agent>;
    patch: (
      id: string,
      data: Partial<Omit<Agent, 'settings' | 'files' | 'config_json'>> & {
        settings?: Record<string, unknown>;
        files?: { name: string; body: string; sort_order: number }[];
        config_json?: string;
      },
    ) => Promise<Agent>;
  };
  appStore: {
    upsertAgent: (agent: Agent) => void;
  };
  channelsStore: {
    loadChannels: () => Promise<unknown>;
  };

  // Model picker
  selectedProviderModelID: Ref<string | null>;
  orphanProviderModel: Ref<boolean>;
  loadProviderModels: () => Promise<void>;

  // Model validation
  runAgentModelValidate: () => Promise<{ ok: boolean; message: string }>;

  // Planner form
  validatePlannerFormState: () => string | null;
  serializePlannerFormState: () => Record<string, unknown>;
  hydratePlannerForm: (kind?: string, configJson?: string) => void;

  // Ralph loop form
  validateRalphLoopFormState: () => string | null;
  serializeRalphLoopFormState: () => Record<string, unknown>;
  hydrateRalphLoopForm: (settings?: AgentRuntimeSettings | null) => void;

  // Runtime config
  hydrateSettings: (agent: Agent, hooks?: AgentRuntimeHydrateHooks) => void;
  buildSettingsPayload: (extras?: Record<string, unknown>) => Record<string, unknown>;
  buildConfigJson: (files: { name: string; body: string }[]) => string;
  onAdvancedSave: (payload: AgentAdvancedSettingsForm, save: () => void | Promise<void>) => Promise<void>;
  advancedState: AgentAdvancedSettingsForm;

  // Prompt files
  filesForSave: () => { name: string; body: string; sort_order: number }[];
  snapshotFiles: () => void;
  hydrateFiles: (files: AgentPromptFile[]) => void;
  refreshFileTokenEstimates: (id: string) => Promise<void>;

  // Prompt preview
  loadPromptPreview: () => Promise<void>;
  syncPreviewModeFromAgent: (mode: string) => void;

  // Avatar
  primeThumbnailCache: () => Promise<void>;

  // Tools catalog
  loadCatalogTools: () => Promise<void>;

  // Skill catalog
  loadSkillSlugOptions: () => Promise<void>;
  loadSkillTagOptions: () => Promise<void>;
  loadCodeExecutorCapabilities: () => Promise<void>;

  /** 加载或保存成功后调用：页面据此重置「未保存改动」基线 */
  onClean?: () => void;
}

export function useAgentSettingsPersistence(deps: UseAgentSettingsPersistenceDeps) {
  const loadError = ref('');
  const pageLoading = ref(true);
  const modelChanged = ref(false);
  const advancedDialog = ref(false);
  const saving = ref(false);

  function runtimeHydrateHooks(): AgentRuntimeHydrateHooks {
    return {
      onFromSettings: (agent: Agent) => {
        deps.hydratePlannerForm(agent.settings?.planner_kind, agent.settings?.planner_config_json);
        deps.hydrateRalphLoopForm(agent.settings ?? null);
      },
      onFromConfigJson: () => {
        deps.hydratePlannerForm();
        deps.hydrateRalphLoopForm();
      },
    };
  }

  let loadSeq = 0;

  async function applyLoadedAgent(agent: Agent | null | undefined, expectedSeq?: number) {
    const isStale = () => expectedSeq !== undefined && expectedSeq !== loadSeq;
    if (isStale()) return false;
    if (!agent?.id) {
      loadError.value = '未找到该 Agent';
      return false;
    }
    Object.assign(deps.form, agent);
    // 存量行 system_prompt_mode 可能为空串（wire 层仅对缺省回退），归一化为默认模式，
    // 否则提示模式卡片严格相等无选中态，与头部 chip 的兜底显示矛盾
    deps.form.system_prompt_mode ||= 'complete';
    deps.hydrateSettings(agent, runtimeHydrateHooks());
    deps.appStore.upsertAgent(agent);
    // Hydrate before snapshot: the initial snapshot must capture the server
    // bodies, otherwise the dirty check compares against built-in templates
    // and reloadActiveFile would roll back to templates instead of server state.
    if (agent.files?.length) {
      deps.hydrateFiles(agent.files);
    } else {
      deps.hydrateFiles([]);
    }
    deps.snapshotFiles();
    deps.syncPreviewModeFromAgent(deps.form.system_prompt_mode);
    try {
      await deps.loadPromptPreview();
    } catch {
      // Prompt preview failure must not block loading the settings page.
    }
    if (isStale()) return false;
    await deps.primeThumbnailCache();
    if (isStale()) return false;
    void deps.refreshFileTokenEstimates(deps.form.id);
    modelChanged.value = false;
    deps.onClean?.();
    return true;
  }

  async function saveAgent(): Promise<boolean> {
    if (saving.value) return false;
    if (!deps.selectedProviderModelID.value) {
      // Allow empty model (agent will inherit from chat interface at runtime).
      // Only block if the model was explicitly set but is orphaned/disabled.
      if (deps.orphanProviderModel.value) {
        deps.$q.notify({
          type: 'negative',
          message: '当前模型不在 Provider 目录或已禁用，请在「模型管理」修正后重新选择',
        });
        return false;
      }
    }
    saving.value = true;
    try {
      if (modelChanged.value) {
        // Skip model validation when clearing the model (agent will inherit from chat interface).
        if (deps.form.provider || deps.form.model) {
          const modelResult = await deps.runAgentModelValidate();
          if (!modelResult.ok) {
            deps.$q.notify({
              type: 'negative',
              message: modelResult.message || '模型不可用，请检查 Provider 管理中的目录配置',
            });
            return false;
          }
        }
      }
      const plannerErr = deps.validatePlannerFormState();
      if (plannerErr) {
        deps.$q.notify({ type: 'negative', message: plannerErr });
        return false;
      }
      const ralphErr = deps.validateRalphLoopFormState();
      if (ralphErr) {
        deps.$q.notify({ type: 'negative', message: ralphErr });
        return false;
      }
      const fileRows = deps.filesForSave();
      const { settings: loadedSettings, ...formWithoutSettings } = deps.form;
      // Preserve proto-carried AgentRuntimeSettings fields that do not have
      // dedicated UI editors (e.g. memory_compact_enabled, l0_snapshot_enabled,
      // recall budgets, circuit breaker, compression ratios) beneath form values.
      const mergedSettings = {
        ...(loadedSettings ?? {}),
        ...deps.buildSettingsPayload({
          ...deps.serializePlannerFormState(),
          ...deps.serializeRalphLoopFormState(),
        }),
      };
      const updated = await deps.detailStore.patch(deps.form.id, {
        ...formWithoutSettings,
        settings: mergedSettings,
        files: fileRows.map(({ name, body, sort_order }) => ({ name, body, sort_order })),
        config_json: deps.buildConfigJson(fileRows),
      });
      Object.assign(deps.form, updated);
      deps.hydrateSettings(updated, runtimeHydrateHooks());
      deps.appStore.upsertAgent(updated);
      deps.hydrateFiles(updated.files ?? []);
      deps.snapshotFiles();
      try {
        await deps.loadPromptPreview();
      } catch {
        // ignore preview refresh error after save
      }
      await deps.primeThumbnailCache();
      void deps.refreshFileTokenEstimates(deps.form.id);
      modelChanged.value = false;
      deps.onClean?.();
      deps.$q.notify({ type: 'positive', message: '已保存' });
      return true;
    } catch (e) {
      deps.$q.notify({ type: 'negative', message: e instanceof Error ? e.message : '保存失败' });
      return false;
    } finally {
      saving.value = false;
    }
  }

  async function handleAdvancedSave(payload: AgentAdvancedSettingsForm) {
    const prev = { ...deps.advancedState };
    let saved = false;
    try {
      await deps.onAdvancedSave(payload, async () => {
        saved = await saveAgent();
      });
      if (saved) {
        advancedDialog.value = false;
      } else {
        Object.assign(deps.advancedState, prev);
      }
    } catch {
      Object.assign(deps.advancedState, prev);
    }
  }

  async function reloadAgent() {
    const id = deps.agentId.value;
    if (!id) return;
    const seq = ++loadSeq;
    try {
      const agent = await deps.detailStore.fetchById(id);
      if (seq !== loadSeq) return;
      await applyLoadedAgent(agent, seq);
    } catch (e) {
      if (seq !== loadSeq) return;
      deps.$q.notify({ type: 'negative', message: e instanceof Error ? e.message : '刷新 Agent 失败' });
    } finally {
      if (seq === loadSeq) {
        pageLoading.value = false;
      }
    }
  }

  async function switchAgent(newId: string) {
    const id = newId.trim();
    if (!id) return;
    const seq = ++loadSeq;
    loadError.value = '';
    pageLoading.value = true;
    try {
      const agent = await deps.detailStore.fetchById(id);
      if (seq !== loadSeq) return;
      await applyLoadedAgent(agent, seq);
    } catch (e) {
      if (seq !== loadSeq) return;
      loadError.value = e instanceof Error ? e.message : deps.t('domains.agentSettings.loadFailed');
    } finally {
      if (seq === loadSeq) {
        pageLoading.value = false;
      }
    }
  }

  async function loadInitial() {
    const id = deps.agentId.value;
    const seq = ++loadSeq;
    if (!id) {
      loadError.value = '缺少 Agent ID';
      pageLoading.value = false;
      return;
    }
    loadError.value = '';
    pageLoading.value = true;
    try {
      const [agent] = await Promise.all([
        deps.detailStore.fetchById(id),
        deps.loadProviderModels(),
        deps.loadCatalogTools(),
        deps.loadSkillSlugOptions(),
        deps.loadSkillTagOptions(),
        deps.loadCodeExecutorCapabilities(),
        deps.channelsStore.loadChannels().catch(() => {}),
      ]);
      if (seq !== loadSeq) return;
      await applyLoadedAgent(agent, seq);
    } catch (e) {
      if (seq !== loadSeq) return;
      loadError.value = e instanceof Error ? e.message : deps.t('domains.agentSettings.loadFailed');
    } finally {
      if (seq === loadSeq) {
        pageLoading.value = false;
      }
    }
  }

  return {
    loadError,
    pageLoading,
    modelChanged,
    advancedDialog,
    saveAgent,
    handleAdvancedSave,
    reloadAgent,
    switchAgent,
    loadInitial,
    applyLoadedAgent,
  };
}
