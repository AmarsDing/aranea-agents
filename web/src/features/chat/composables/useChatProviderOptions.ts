import { ref, watch } from 'vue';
import { usePlatformStore } from '../../../stores/platform';
import { useChatRuntimeStore } from '../../../stores/chat/runtimeStore';
import type { PlatformResource } from '../../platform/types';
import type { ChatOption } from '../types';
import {
  loadDialogModeFromStorage,
  loadModelFromStorage,
  saveDialogModeToStorage,
  saveModelToStorage,
  CHAT_MODE_OPTIONS,
} from '../../../config/chatOptions';
import { modelSupportsThinking, thinkingEffortOptionsForModel, type ThinkingEffortOption } from '../modelCapabilities';
import { plannerFormFromSettings } from '../../agents/plannerConfig';
import { getProviderModelValue } from './chatWorkspaceUtils';
import type { useAppStore } from '../../../stores/app';

const LS_KEY_THINKING_EFFORT = 'chat.thinkingEffort';

function loadThinkingEffortFromStorage(): string {
  try {
    return localStorage.getItem(LS_KEY_THINKING_EFFORT) ?? '';
  } catch {
    return '';
  }
}

function saveThinkingEffortToStorage(value: string) {
  try {
    if (!value) localStorage.removeItem(LS_KEY_THINKING_EFFORT);
    else localStorage.setItem(LS_KEY_THINKING_EFFORT, value);
  } catch {
    /* ignore */
  }
}

export type ChatProviderOption = {
  label: string;
  value: string;
  caption?: string;
  supportsThinking?: boolean;
  effortOptions?: ThinkingEffortOption[];
};

type Store = ReturnType<typeof useAppStore>;

export interface ChatProviderOptionsConfig {
  entityKind?: () => 'agent' | 'team';
  onAgentModelPersist?: (agentId: string, provider: string, model: string) => Promise<void> | void;
  onAgentThinkingEffortPersist?: (agentId: string, effort: string) => Promise<void> | void;
}

function chatModelOptionsToPlatform(rows: ChatOption[]): PlatformResource[] {
  return rows
    .filter((item) => item.enabled !== false)
    .map((item, index) => {
      let provider = '';
      let model = '';
      let capabilities: PlatformResource['capabilities'];
      try {
        const meta = JSON.parse(item.metadata_json || '{}') as {
          provider?: string;
          model?: string;
          capabilities?: PlatformResource['capabilities'];
        };
        provider = meta.provider ?? '';
        model = meta.model ?? '';
        capabilities = meta.capabilities;
      } catch {
        /* ignore */
      }
      return {
        id: item.key || `chat-opt-${index}`,
        resource: 'llm-provider-models' as const,
        key: item.key,
        name: item.label || item.key,
        description: '',
        status: 'active',
        enabled: item.enabled,
        sort_order: item.sort_order,
        parent_id: '',
        level: '',
        agent_id: '',
        provider,
        model,
        is_system: false,
        config_json: '{}',
        metadata_json: item.metadata_json,
        dept_lead_agent_id: '',
        dept_lead_config_json: '{}',
        capabilities,
        created_at: '',
        updated_at: '',
        deleted_at: '',
      };
    });
}

export function useChatProviderOptions(store: Store, options?: ChatProviderOptionsConfig) {
  const dialogMode = ref(loadDialogModeFromStorage('default'));
  const modelProvider = ref(loadModelFromStorage(''));
  const thinkingEffort = ref(loadThinkingEffortFromStorage());
  const modeOpts = ref<Array<{ label: string; value: string }>>(
    CHAT_MODE_OPTIONS.map((o) => ({ label: o.label, value: o.value })),
  );
  const providerModels = ref<PlatformResource[]>([]);
  const provOpts = ref<ChatProviderOption[]>([]);

  function syncThinkingEffortFromAgent() {
    if (isTeamMode() || !store.selectedAgent) {
      thinkingEffort.value = loadThinkingEffortFromStorage();
      return;
    }
    const form = plannerFormFromSettings(store.selectedAgent.planner_kind, store.selectedAgent.planner_config_json);
    if (form.kind === 'builtin') {
      if (form.builtin.thinking_enabled === false) {
        thinkingEffort.value = 'off';
        return;
      }
      if (form.builtin.reasoning_effort) {
        thinkingEffort.value = form.builtin.reasoning_effort;
        return;
      }
    }
    thinkingEffort.value = '';
  }

  function isTeamMode() {
    return options?.entityKind?.() === 'team';
  }

  function syncSelectedModel() {
    if (!providerModels.value.length) return;
    // 对话窗口默认跟随当前 Agent 的配置模型；仅在团队模式或 Agent 未配置模型时回退到浏览器记忆/目录首项。
    if (!isTeamMode() && store.selectedAgent) {
      const agProvider = (store.selectedAgent.provider ?? '').trim();
      const agModel = (store.selectedAgent.model ?? '').trim();
      if (agProvider && agModel) {
        const matched = providerModels.value.find((item) => item.provider === agProvider && item.model === agModel);
        modelProvider.value = matched ? getProviderModelValue(matched) : '';
        return;
      }
    }
    const current = providerModels.value.find((item) => getProviderModelValue(item) === modelProvider.value);
    if (current) return;
    const storedVal = loadModelFromStorage('');
    const stored = storedVal
      ? providerModels.value.find((item) => getProviderModelValue(item) === storedVal)
      : undefined;
    const nextModel = stored ?? providerModels.value[0];
    if (nextModel) {
      modelProvider.value = getProviderModelValue(nextModel);
    }
  }

  watch(
    () => [
      isTeamMode(),
      store.selectedAgent?.id ?? '',
      store.selectedAgent?.provider ?? '',
      store.selectedAgent?.model ?? '',
      store.selectedAgent?.planner_kind ?? '',
      store.selectedAgent?.planner_config_json ?? '',
    ],
    () => {
      syncSelectedModel();
      syncThinkingEffortFromAgent();
    },
    { immediate: true },
  );

  async function loadChatOptions() {
    const runtimeStore = useChatRuntimeStore();
    let modeRows: ChatOption[] = [];
    try {
      modeRows = await runtimeStore.listChatOptions('dialog_mode');
    } catch {
      /* keep fallback */
    }
    let modelRows: PlatformResource[] = [];
    try {
      const platformStore = usePlatformStore();
      modelRows = (await platformStore.loadResource('llm-provider-models')) as PlatformResource[];
    } catch {
      /* keep empty */
    }
    if (!modelRows.length) {
      try {
        const catalogModels = await runtimeStore.listChatOptions('model');
        if (catalogModels.length) {
          modelRows = chatModelOptionsToPlatform(catalogModels);
        }
      } catch {
        /* ignore */
      }
    }
    if (modeRows.length) {
      modeOpts.value = modeRows.map((item) => ({ label: item.label, value: item.key }));
    }
    providerModels.value = modelRows.filter((item) => item.enabled !== false);
    if (providerModels.value.length) {
      provOpts.value = providerModels.value.map((item) => {
        const supportsThinking = modelSupportsThinking(item);
        return {
          label: item.name || item.model,
          value: getProviderModelValue(item),
          caption: `${item.provider} / ${item.model}`,
          supportsThinking,
          effortOptions: supportsThinking ? thinkingEffortOptionsForModel(item) : [],
        };
      });
      syncSelectedModel();
      syncThinkingEffortFromAgent();
    }
  }

  function onModeChange(value: string) {
    dialogMode.value = value;
    saveDialogModeToStorage(value);
  }

  function onProviderChange(value: string) {
    modelProvider.value = value;
    const picked = providerModels.value.find((item) => getProviderModelValue(item) === value);
    if (isTeamMode() || !store.selectedAgent?.id) {
      saveModelToStorage(value);
      return;
    }
    if (!picked?.provider || !picked?.model) return;
    if (store.selectedAgent.provider === picked.provider && store.selectedAgent.model === picked.model) {
      return;
    }
    void options?.onAgentModelPersist?.(store.selectedAgent.id, picked.provider, picked.model);
  }

  function onThinkingEffortChange(value: string) {
    thinkingEffort.value = value;
    if (isTeamMode() || !store.selectedAgent?.id) {
      saveThinkingEffortToStorage(value);
      return;
    }
    void options?.onAgentThinkingEffortPersist?.(store.selectedAgent.id, value);
  }

  return {
    dialogMode,
    modelProvider,
    thinkingEffort,
    modeOpts,
    providerModels,
    provOpts,
    loadChatOptions,
    onModeChange,
    onProviderChange,
    onThinkingEffortChange,
  };
}
