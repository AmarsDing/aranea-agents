import { computed, onMounted, onScopeDispose, ref, watch, type Ref } from 'vue';
import { createAgentServiceClient } from '../../services/kratos/agent/v1/index';
import { createAgentBridgeServiceClient } from '../../services/kratos/agentbridge/v1/index';
import { createChannelServiceClient } from '../../services/kratos/channel/v1/index';
import { createLlmProviderModelServiceClient } from '../../services/kratos/llm_provider_model/v1/index';
import { createSessionV2ServiceClient } from '../../services/kratos/session/v1/index';
import { requestHandler } from '../../services/axiosHandler';
import { useNavStore } from '../../stores/nav';

export const ONBOARDING_DISMISSED_KEY = 'aranea.onboarding.dismissed.v1';
export const ONBOARDING_DONE_KEY = 'aranea.onboarding.done.v1';

const MODEL_ROUTE_PERMISSIONS = new Set(['*', 'model.route', 'model.*']);
const NON_CHAT_MODEL_RE = /(?:embed|rerank|whisper|tts|dall-e|flux|imagen|moderation|sora|kling)/i;

export function isChatCapableModel(model: { model?: string; capabilities?: { text?: boolean } | null }): boolean {
  if (model.capabilities?.text === false) return false;
  return !NON_CHAT_MODEL_RE.test(model.model ?? '');
}

export type OnboardingStepKey = 'model' | 'agents' | 'connect' | 'firstTask';

export interface OnboardingStep {
  key: OnboardingStepKey;
  icon: string;
  done: boolean;
  optional?: boolean;
  to?: string;
  actionKind: 'route' | 'delegate';
  titleKey: string;
  descKey: string;
  ctaKey: string;
}

export type OnboardingQuickPresetId = 'deepseek' | 'openai' | 'anthropic' | 'alibaba-cn' | 'ollama';

export interface OnboardingQuickPreset {
  id: OnboardingQuickPresetId;
  labelKey: string;
  providerCode: string;
  providerDisplayName: string;
  providerType: 'openai' | 'anthropic' | 'ollama';
  variant?: 'openai' | 'deepseek' | 'qwen';
  apiBaseUrl: string;
  defaultModel: string;
  requiresApiKey: boolean;
}

export const ONBOARDING_QUICK_PRESETS: readonly OnboardingQuickPreset[] = [
  {
    id: 'deepseek',
    labelKey: 'shell.onboarding.presetDeepseek',
    providerCode: 'deepseek',
    providerDisplayName: 'DeepSeek',
    providerType: 'openai',
    variant: 'deepseek',
    apiBaseUrl: 'https://api.deepseek.com',
    defaultModel: 'deepseek-chat',
    requiresApiKey: true,
  },
  {
    id: 'openai',
    labelKey: 'shell.onboarding.presetOpenai',
    providerCode: 'openai',
    providerDisplayName: 'OpenAI',
    providerType: 'openai',
    variant: 'openai',
    apiBaseUrl: 'https://api.openai.com/v1',
    defaultModel: 'gpt-4o-mini',
    requiresApiKey: true,
  },
  {
    id: 'anthropic',
    labelKey: 'shell.onboarding.presetAnthropic',
    providerCode: 'anthropic',
    providerDisplayName: 'Anthropic',
    providerType: 'anthropic',
    apiBaseUrl: 'https://api.anthropic.com',
    defaultModel: 'claude-sonnet-4-5',
    requiresApiKey: true,
  },
  {
    id: 'alibaba-cn',
    labelKey: 'shell.onboarding.presetDashscope',
    providerCode: 'alibaba-cn',
    providerDisplayName: 'DashScope',
    providerType: 'openai',
    variant: 'qwen',
    apiBaseUrl: 'https://dashscope.aliyuncs.com/compatible-mode/v1',
    defaultModel: 'qwen-plus',
    requiresApiKey: true,
  },
  {
    id: 'ollama',
    labelKey: 'shell.onboarding.presetOllama',
    providerCode: 'ollama',
    providerDisplayName: 'Ollama',
    providerType: 'ollama',
    apiBaseUrl: 'http://localhost:11434',
    defaultModel: 'qwen2.5:7b',
    requiresApiKey: false,
  },
];

export interface OnboardingReadinessSnapshot {
  hasModel: boolean;
  hasAgents: boolean;
  hasConnect: boolean;
  hasTask: boolean;
}

interface ProbeOutcome {
  snapshot: OnboardingReadinessSnapshot;
  confirmed: {
    model: boolean;
    agents: boolean;
    connect: boolean;
    task: boolean;
  };
}

let cachedAllDone = false;
const activeRefreshers = new Set<() => Promise<void>>();

const silentHandler: typeof requestHandler = (req) =>
  requestHandler(req, { service: 'TodayOnboarding', method: 'Probe', skipErrorNotify: true });

export function hasModelRoutePermission(permissions: readonly string[], loaded: boolean): boolean {
  if (!loaded) return true;
  return permissions.some((code) => MODEL_ROUTE_PERMISSIONS.has(code));
}

export function resetOnboardingCache(): void {
  cachedAllDone = false;
}

export async function quickSetupOnboardingModel(input: {
  presetId: OnboardingQuickPresetId;
  apiKey: string;
  modelId: string;
}): Promise<{ provider: string; model: string }> {
  const preset = ONBOARDING_QUICK_PRESETS.find((item) => item.id === input.presetId) ?? ONBOARDING_QUICK_PRESETS[0]!;
  const trimmedKey = input.apiKey.trim();
  const trimmedModel = input.modelId.trim() || preset.defaultModel;
  const modelsClient = createLlmProviderModelServiceClient(requestHandler);
  const agentsClient = createAgentServiceClient(requestHandler);

  const resourceKey = `${preset.providerCode}:${trimmedModel}`;
  const quickCfg: Record<string, unknown> = {
    provider_type: preset.providerType,
    ...(preset.variant ? { variant: preset.variant } : {}),
    provider_display_name: preset.providerDisplayName,
    api_base_url: preset.apiBaseUrl,
    api_key_set: Boolean(trimmedKey),
    ...(trimmedKey ? { api_key: trimmedKey } : {}),
    enable_token_tailoring: true,
    reasoning_content_backfill: true,
    keep_alive_minutes: 5,
    model_rating: 60,
  };
  const configJson = JSON.stringify(quickCfg);
  const metadataJson = JSON.stringify({ model_rating: 60, source: 'onboarding-quick-setup' });
  const capabilities = {
    text: true,
    vision: false,
    audio: false,
    file: false,
    toolCall: true,
    cache: false,
    thinking: false,
    textOnly: false,
  };

  let existingHit:
    | NonNullable<Awaited<ReturnType<typeof modelsClient.ListProviderModels>>['items']>[number]
    | undefined;
  if (typeof modelsClient.ListProviderModels === 'function') {
    try {
      const list = await modelsClient.ListProviderModels({ page: 1, pageSize: 50, search: trimmedModel });
      existingHit = (list.items ?? []).find(
        (m) => m.key === resourceKey || (m.provider === preset.providerCode && m.model === trimmedModel),
      );
    } catch {
      existingHit = undefined;
    }
  }

  if (existingHit?.id && typeof modelsClient.UpdateProviderModel === 'function') {
    let existingCfg: Record<string, unknown> = {};
    try {
      const parsed: unknown = JSON.parse(existingHit.configJson || '{}');
      if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
        existingCfg = parsed as Record<string, unknown>;
      }
    } catch {
      existingCfg = {};
    }
    await modelsClient.UpdateProviderModel({
      id: existingHit.id,
      providerModel: {
        ...existingHit,
        enabled: true,
        provider: preset.providerCode,
        model: trimmedModel,
        configJson: JSON.stringify({ ...existingCfg, ...quickCfg }),
        metadataJson: existingHit.metadataJson || metadataJson,
      },
    });
  } else {
    await modelsClient.CreateProviderModel({
      key: resourceKey,
      name: trimmedModel,
      description: '',
      status: 'active',
      enabled: true,
      sortOrder: 0,
      provider: preset.providerCode,
      model: trimmedModel,
      configJson,
      metadataJson,
      capabilities,
      channelClass: preset.providerType === 'ollama' ? 'local' : 'cloud',
    });
  }

  // 自动对齐 __spirit__ 到刚启用/创建的聊天模型
  if (typeof agentsClient.ListAgents === 'function' && typeof agentsClient.UpdateAgent === 'function') {
    try {
      const agentsRes = await agentsClient.ListAgents({
        keyword: undefined,
        status: undefined,
        provider: undefined,
        orgNodeId: undefined,
        createdBy: undefined,
        limit: 50,
        offset: 0,
      });
      const spirit = (agentsRes.items ?? []).find((a) => a.agentKey === '__spirit__');
      if (spirit?.id && (spirit.provider !== preset.providerCode || spirit.model !== trimmedModel)) {
        await agentsClient.UpdateAgent({
          id: spirit.id,
          agent: {
            ...spirit,
            provider: preset.providerCode,
            model: trimmedModel,
          },
        });
      }
    } catch {
      // 模型已创建成功；若 Agent 更新无权限不阻断主流程
    }
  }

  cachedAllDone = false;
  try {
    window.localStorage.removeItem(ONBOARDING_DONE_KEY);
  } catch {
    // ignore storage errors
  }
  await Promise.allSettled([...activeRefreshers].map((fn) => fn()));
  return { provider: preset.providerCode, model: trimmedModel };
}

function readDismissed(): boolean {
  try {
    return window.localStorage.getItem(ONBOARDING_DISMISSED_KEY) === '1';
  } catch {
    return false;
  }
}

function writeDismissed(value: boolean): void {
  try {
    window.localStorage.setItem(ONBOARDING_DISMISSED_KEY, value ? '1' : '0');
  } catch {
    // Private browsing / restricted storage: keep in-memory only
  }
}

function readConfirmedDone(): boolean {
  if (cachedAllDone) return true;
  try {
    if (window.localStorage.getItem(ONBOARDING_DONE_KEY) === '1') {
      cachedAllDone = true;
      return true;
    }
  } catch {
    // Private browsing / restricted storage
  }
  return false;
}

function writeConfirmedDone(): void {
  cachedAllDone = true;
  try {
    window.localStorage.setItem(ONBOARDING_DONE_KEY, '1');
  } catch {
    // Private browsing / restricted storage: keep in-memory only
  }
}

async function probeReadiness(canSeePath: (path: string) => boolean, canCheckModels: boolean): Promise<ProbeOutcome> {
  const modelsClient = createLlmProviderModelServiceClient(silentHandler);
  const agentsClient = createAgentServiceClient(silentHandler);
  const bridgeClient = createAgentBridgeServiceClient(silentHandler);
  const channelsClient = createChannelServiceClient(silentHandler);
  const sessionClient = createSessionV2ServiceClient(silentHandler);

  const probeModels = canSeePath('/models') && canCheckModels;
  const probeAgents = canSeePath('/agents');
  const probeCoding = canSeePath('/settings/coding-tools');
  const probeChannels = canSeePath('/channels');

  const [modelsRes, agentsRes, codingRes, channelsRes, sessionsRes] = await Promise.allSettled([
    probeModels ? modelsClient.ListProviderModels({ page: 1, pageSize: 50, search: undefined }) : Promise.resolve(null),
    probeAgents
      ? agentsClient.ListAgents({
          keyword: undefined,
          status: undefined,
          provider: undefined,
          orgNodeId: undefined,
          createdBy: undefined,
          limit: 50,
          offset: 0,
        })
      : Promise.resolve(null),
    probeCoding ? bridgeClient.ListAgents({}) : Promise.resolve(null),
    probeChannels
      ? channelsClient.ListChannels({ page: 1, pageSize: 1, search: undefined, type: undefined, status: undefined })
      : Promise.resolve(null),
    sessionClient.ListTaskSituations({
      sessionId: undefined,
      status: undefined,
      keyword: undefined,
      limit: 1,
      offset: undefined,
      sortBy: 'updated_at',
      sortOrder: 'desc',
    }),
  ]);

  // Treat rejected probes (403/5xx/network) as indeterminate/skipped:
  // ONLY mark a step incomplete when the probe positively succeeds with 0 enabled items
  // OR when __spirit__ is bound to an orphan/disabled model and cannot be auto-aligned.
  let hasModel = true;
  if (probeModels && modelsRes.status === 'fulfilled' && modelsRes.value !== null) {
    const rawItems = modelsRes.value.items ?? [];
    const totalCount = Number(modelsRes.value.total ?? rawItems.length ?? 0);
    const enabledModels = rawItems.filter((item) => item.enabled !== false);
    if (totalCount === 0 || (rawItems.length > 0 && enabledModels.length === 0)) {
      hasModel = false;
    } else if (probeAgents && agentsRes.status === 'fulfilled' && agentsRes.value !== null) {
      const spirit = (agentsRes.value.items ?? []).find((a) => a.agentKey === '__spirit__');
      const catalogPairs = enabledModels.filter((m) => Boolean(m.provider && m.model));
      const chatCandidates = catalogPairs.filter((m) => isChatCapableModel(m));
      if (spirit && catalogPairs.length > 0) {
        let spiritBound = catalogPairs.some((m) => m.provider === spirit.provider && m.model === spirit.model);
        if (!spiritBound && spirit.id && typeof agentsClient.UpdateAgent === 'function') {
          const firstModel = chatCandidates[0];
          if (firstModel) {
            try {
              await agentsClient.UpdateAgent({
                id: spirit.id,
                agent: {
                  ...spirit,
                  provider: firstModel.provider,
                  model: firstModel.model,
                },
              });
              spiritBound = true;
            } catch {
              spiritBound = false;
            }
          }
        }
        hasModel = spiritBound;
      }
    }
  }
  const modelConfirmed = !probeModels || modelsRes.status === 'fulfilled';

  const agentsPositivelyEmpty =
    probeAgents &&
    agentsRes.status === 'fulfilled' &&
    agentsRes.value !== null &&
    Number(agentsRes.value.total ?? agentsRes.value.items?.length ?? 0) === 0;
  const hasAgents = !agentsPositivelyEmpty;
  const agentsConfirmed = !probeAgents || agentsRes.status === 'fulfilled';

  const codingHasItem =
    probeCoding &&
    codingRes.status === 'fulfilled' &&
    codingRes.value !== null &&
    (codingRes.value.items?.length ?? 0) > 0;
  const codingEmpty =
    probeCoding &&
    codingRes.status === 'fulfilled' &&
    codingRes.value !== null &&
    (codingRes.value.items?.length ?? 0) === 0;
  const channelHasItem =
    probeChannels &&
    channelsRes.status === 'fulfilled' &&
    channelsRes.value !== null &&
    Number(channelsRes.value.total ?? channelsRes.value.items?.length ?? 0) > 0;
  const channelEmpty =
    probeChannels &&
    channelsRes.status === 'fulfilled' &&
    channelsRes.value !== null &&
    Number(channelsRes.value.total ?? channelsRes.value.items?.length ?? 0) === 0;
  const connectPositivelyEmpty =
    (probeCoding || probeChannels) &&
    !codingHasItem &&
    !channelHasItem &&
    (!probeCoding || codingEmpty) &&
    (!probeChannels || channelEmpty);
  const hasConnect = !connectPositivelyEmpty;
  const connectConfirmed =
    (!probeCoding && !probeChannels) ||
    codingHasItem ||
    channelHasItem ||
    ((!probeCoding || codingRes.status === 'fulfilled') && (!probeChannels || channelsRes.status === 'fulfilled'));

  const taskPositivelyEmpty =
    sessionsRes.status === 'fulfilled' && Number(sessionsRes.value.total ?? sessionsRes.value.items?.length ?? 0) === 0;
  const hasTask = !taskPositivelyEmpty;
  const taskConfirmed = sessionsRes.status === 'fulfilled';

  return {
    snapshot: { hasModel, hasAgents, hasConnect, hasTask },
    confirmed: {
      model: modelConfirmed,
      agents: agentsConfirmed,
      connect: connectConfirmed,
      task: taskConfirmed,
    },
  };
}

export function useTodayOnboarding(hasLocalActivity?: Ref<boolean>) {
  const nav = useNavStore();
  const dismissed = ref(readDismissed());
  const initiallyDone = readConfirmedDone();
  const checked = ref(initiallyDone);
  const readiness = ref<OnboardingReadinessSnapshot>(
    initiallyDone
      ? { hasModel: true, hasAgents: true, hasConnect: true, hasTask: true }
      : { hasModel: false, hasAgents: false, hasConnect: false, hasTask: false },
  );
  const confirmed = ref({
    model: initiallyDone,
    agents: initiallyDone,
    connect: initiallyDone,
    task: initiallyDone,
  });

  const steps = computed<OnboardingStep[]>(() => [
    {
      key: 'model',
      icon: 'model_training',
      done: readiness.value.hasModel,
      to: '/models',
      actionKind: 'route',
      titleKey: 'today.onboarding.steps.model.title',
      descKey: 'today.onboarding.steps.model.desc',
      ctaKey: 'today.onboarding.steps.model.cta',
    },
    {
      key: 'agents',
      icon: 'groups',
      done: readiness.value.hasAgents,
      to: '/agents',
      actionKind: 'route',
      titleKey: 'today.onboarding.steps.agents.title',
      descKey: 'today.onboarding.steps.agents.desc',
      ctaKey: 'today.onboarding.steps.agents.cta',
    },
    {
      key: 'connect',
      icon: 'code',
      done: readiness.value.hasConnect,
      optional: true,
      to: nav.isPathVisible('/settings/coding-tools') ? '/settings/coding-tools' : '/channels',
      actionKind: 'route',
      titleKey: 'today.onboarding.steps.connect.title',
      descKey: 'today.onboarding.steps.connect.desc',
      ctaKey: 'today.onboarding.steps.connect.cta',
    },
    {
      key: 'firstTask',
      icon: 'assignment_ind',
      done: readiness.value.hasTask || Boolean(hasLocalActivity?.value),
      actionKind: 'delegate',
      titleKey: 'today.onboarding.steps.firstTask.title',
      descKey: 'today.onboarding.steps.firstTask.desc',
      ctaKey: 'today.onboarding.steps.firstTask.cta',
    },
  ]);

  const completedCount = computed(() => steps.value.filter((step) => step.done).length);
  const requiredSteps = computed(() => steps.value.filter((step) => !step.optional));
  const allDone = computed(() => requiredSteps.value.length > 0 && requiredSteps.value.every((step) => step.done));
  const allConfirmed = computed(
    () => confirmed.value.model && confirmed.value.agents && (confirmed.value.task || Boolean(hasLocalActivity?.value)),
  );
  const visible = computed(() => !dismissed.value && checked.value && !allDone.value);

  function persistIfConfirmedDone(): void {
    if (checked.value && allDone.value && allConfirmed.value) {
      writeConfirmedDone();
    }
  }

  watch([checked, allDone, allConfirmed], persistIfConfirmedDone);

  async function refresh(): Promise<void> {
    if (dismissed.value || readConfirmedDone()) {
      if (readConfirmedDone()) {
        readiness.value = { hasModel: true, hasAgents: true, hasConnect: true, hasTask: true };
        confirmed.value = { model: true, agents: true, connect: true, task: true };
        checked.value = true;
      }
      return;
    }
    try {
      const outcome = await probeReadiness(nav.isPathVisible, hasModelRoutePermission(nav.permissions, nav.loaded));
      readiness.value = outcome.snapshot;
      confirmed.value = outcome.confirmed;
    } catch {
      // Never surface errors from passive onboarding probe
    } finally {
      checked.value = true;
      persistIfConfirmedDone();
    }
  }

  function dismiss(): void {
    dismissed.value = true;
    writeDismissed(true);
  }

  activeRefreshers.add(refresh);
  onScopeDispose(() => {
    activeRefreshers.delete(refresh);
  });

  onMounted(() => {
    void refresh();
  });

  return {
    steps,
    completedCount,
    allDone,
    dismissed,
    checked,
    visible,
    dismiss,
    refresh,
  };
}
