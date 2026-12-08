<template>
  <q-dialog :model-value="modelValue" @update:model-value="$emit('update:modelValue', $event)">
    <q-card v-if="agent" class="ar-qcfg">
      <!-- Header -->
      <header class="ar-qcfg__head">
        <agent-avatar-q :icon="agent.icon" :alt="agent.display_name" size="40px" />
        <div class="ar-qcfg__title-wrap">
          <div class="ar-qcfg__name-row">
            <h2 class="ar-qcfg__name">{{ form.display_name || agent.display_name || agent.agent_key }}</h2>
            <span class="ar-role" :class="`ar-role--${role}`">{{ t(`agentRoster.role.${role}`) }}</span>
            <span class="ar-st" :class="`ar-st--${form.status}`">
              <span class="ar-dot" aria-hidden="true" />{{
                t(`agentRoster.status.${form.status === 'inactive' ? 'inactive' : 'active'}`)
              }}
            </span>
          </div>
          <div v-if="path.length || boss" class="ar-qcfg__sub">
            <span v-if="path.length" class="ar-qcfg__path">
              {{ path.map((n) => n.name).join(' › ') }}
            </span>
            <span v-if="boss" class="ar-qcfg__boss">
              · {{ t('agentRoster.insp.reportsTo') }} {{ boss.display_name }}
            </span>
          </div>
        </div>
        <div class="ar-qcfg__head-acts">
          <q-btn
            flat
            dense
            round
            size="sm"
            :icon="agent.is_favorite ? 'star' : 'star_border'"
            :class="{ 'ar-star': agent.is_favorite }"
            :aria-label="t(agent.is_favorite ? 'agentRoster.actions.unfavorite' : 'agentRoster.actions.favorite')"
            @click="$emit('toggle-favorite', agent)"
          >
            <q-tooltip>{{
              t(agent.is_favorite ? 'agentRoster.actions.unfavorite' : 'agentRoster.actions.favorite')
            }}</q-tooltip>
          </q-btn>
          <q-btn
            flat
            dense
            round
            size="sm"
            icon="tag"
            :aria-label="t('agentRoster.actions.copyKey')"
            @click="$emit('copy-key', agent.agent_key)"
          >
            <q-tooltip>{{ t('agentRoster.actions.copyKey') }}</q-tooltip>
          </q-btn>
          <q-btn
            flat
            dense
            no-caps
            size="sm"
            icon="open_in_new"
            :label="t('agentRoster.quickConfig.fullSettings')"
            :to="`/agents/${agent.id}/settings`"
          />
          <q-btn
            flat
            dense
            round
            size="sm"
            icon="close"
            :aria-label="t('agentRoster.insp.close')"
            @click="$emit('update:modelValue', false)"
          />
        </div>
      </header>

      <!-- Tabs -->
      <nav class="ar-qcfg__tabs" role="tablist">
        <button
          v-for="item in TABS"
          :key="item.key"
          type="button"
          role="tab"
          class="ar-qcfg__tab"
          :class="{ 'ar-qcfg__tab--on': activeTab === item.key }"
          :aria-selected="activeTab === item.key"
          @click="activeTab = item.key"
        >
          <q-icon :name="item.icon" size="16px" aria-hidden="true" />
          <span>{{ t(`agentRoster.quickConfig.tabs.${item.key}`) }}</span>
        </button>
      </nav>

      <!-- Body -->
      <div class="ar-qcfg__body">
        <div v-if="loadingDetail" class="ar-qcfg__loading">
          <q-spinner color="primary" size="24px" />
          <span>{{ t('agentRoster.quickConfig.loading') }}</span>
        </div>

        <q-banner v-else-if="loadError" rounded class="ar-qcfg__err" role="alert">
          {{ loadError }}
          <template #action>
            <q-btn flat dense no-caps :label="t('shell.common.retry')" @click="$emit('retry')" />
          </template>
        </q-banner>

        <!-- Tab 1: Overview & Description -->
        <div v-else-if="activeTab === 'overview'" class="ar-qcfg__pane">
          <div class="ar-qcfg__field">
            <label class="ar-qcfg__label">{{ t('agentRoster.quickConfig.displayName') }}</label>
            <q-input v-model="form.display_name" dense outlined :placeholder="agent.agent_key" />
          </div>

          <div class="ar-qcfg__field">
            <label class="ar-qcfg__label">{{ t('agentRoster.quickConfig.description') }}</label>
            <q-input
              v-model="form.agent_description"
              outlined
              type="textarea"
              :rows="4"
              autogrow
              :placeholder="t('agentRoster.quickConfig.descriptionPlaceholder')"
            />
          </div>

          <div class="ar-qcfg__section">
            <div class="ar-qcfg__section-head">
              <span class="ar-qcfg__section-title">{{ t('agentRoster.quickConfig.promptFiles') }}</span>
              <router-link class="ar-link ar-qcfg__more" :to="`/agents/${agent.id}/settings?tab=files`">
                {{ t('agentRoster.quickConfig.editInSettings') }} →
              </router-link>
            </div>
            <div v-if="promptFiles.length" class="ar-qcfg__file-list">
              <router-link
                v-for="f in promptFiles"
                :key="f.name"
                class="ar-qcfg__file-chip"
                :to="`/agents/${agent.id}/settings?tab=files`"
              >
                <q-icon name="description" size="14px" aria-hidden="true" />
                <span class="ar-mono">{{ f.name }}</span>
              </router-link>
            </div>
            <p v-else class="ar-hint">{{ t('agentRoster.quickConfig.noPromptFiles') }}</p>
          </div>
        </div>

        <!-- Tab 2: Capabilities -->
        <div v-else-if="activeTab === 'capabilities'" class="ar-qcfg__pane">
          <div class="ar-qcfg__cap-grid">
            <!-- Tools -->
            <div class="ar-cap-box" :class="{ 'ar-cap-box--on': form.tools_enabled }">
              <div class="ar-cap-box__head">
                <span class="ar-cap-box__ic"><q-icon name="build" size="18px" /></span>
                <div class="ar-cap-box__meta">
                  <div class="ar-cap-box__title">{{ t('agentRoster.quickConfig.cap.tools') }}</div>
                  <div class="ar-cap-box__hint">{{ t('agentRoster.quickConfig.cap.toolsHint') }}</div>
                </div>
                <q-toggle v-model="form.tools_enabled" dense color="primary" />
              </div>
              <div v-if="form.tools_enabled" class="ar-cap-box__extra">
                <q-select
                  v-model="form.tools_profile"
                  dense
                  outlined
                  emit-value
                  map-options
                  :label="t('agentRoster.quickConfig.cap.toolsProfile')"
                  :options="toolsProfileOptions"
                />
              </div>
            </div>

            <!-- Skills -->
            <div class="ar-cap-box ar-cap-box--on">
              <div class="ar-cap-box__head">
                <span class="ar-cap-box__ic"><q-icon name="extension" size="18px" /></span>
                <div class="ar-cap-box__meta">
                  <div class="ar-cap-box__title">{{ t('agentRoster.quickConfig.cap.skills') }}</div>
                  <div class="ar-cap-box__hint">{{ t('agentRoster.quickConfig.cap.skillsHint') }}</div>
                </div>
                <router-link class="ar-link ar-qcfg__more" :to="`/agents/${agent.id}/settings?tab=skills`">
                  {{ t('agentRoster.quickConfig.configure') }}
                </router-link>
              </div>
              <div class="ar-cap-box__extra">
                <q-select
                  v-model="form.skill_load_mode"
                  dense
                  outlined
                  emit-value
                  map-options
                  :label="t('agentRoster.quickConfig.cap.skillLoadMode')"
                  :options="skillModeOptions"
                />
                <div v-if="skillSummary.allowed.length || skillSummary.denied.length" class="ar-qcfg__pills">
                  <span v-for="s in skillSummary.allowed.slice(0, 4)" :key="`a-${s}`" class="ar-chip"> + {{ s }} </span>
                  <span v-if="skillSummary.allowed.length > 4" class="ar-chip">
                    +{{ skillSummary.allowed.length - 4 }}
                  </span>
                  <span v-for="s in skillSummary.denied.slice(0, 2)" :key="`d-${s}`" class="ar-chip ar-bad">
                    - {{ s }}
                  </span>
                </div>
              </div>
            </div>

            <!-- Memory -->
            <div class="ar-cap-box" :class="{ 'ar-cap-box--on': form.memory_enabled }">
              <div class="ar-cap-box__head">
                <span class="ar-cap-box__ic"><q-icon name="psychology" size="18px" /></span>
                <div class="ar-cap-box__meta">
                  <div class="ar-cap-box__title">{{ t('agentRoster.quickConfig.cap.memory') }}</div>
                  <div class="ar-cap-box__hint">{{ t('agentRoster.quickConfig.cap.memoryHint') }}</div>
                </div>
                <q-toggle v-model="form.memory_enabled" dense color="primary" />
              </div>
              <div v-if="form.memory_enabled && memoryLayers.length" class="ar-qcfg__pills">
                <span v-for="layer in memoryLayers" :key="layer" class="ar-chip">{{ layer }}</span>
              </div>
            </div>

            <!-- Subagents -->
            <div class="ar-cap-box" :class="{ 'ar-cap-box--on': form.subagents_enabled }">
              <div class="ar-cap-box__head">
                <span class="ar-cap-box__ic"><q-icon name="hub" size="18px" /></span>
                <div class="ar-cap-box__meta">
                  <div class="ar-cap-box__title">{{ t('agentRoster.quickConfig.cap.subagents') }}</div>
                  <div class="ar-cap-box__hint">{{ t('agentRoster.quickConfig.cap.subagentsHint') }}</div>
                </div>
                <q-toggle v-model="form.subagents_enabled" dense color="primary" />
              </div>
            </div>

            <!-- Self Evolution -->
            <div class="ar-cap-box" :class="{ 'ar-cap-box--on': form.self_evolve }">
              <div class="ar-cap-box__head">
                <span class="ar-cap-box__ic"><q-icon name="auto_awesome" size="18px" /></span>
                <div class="ar-cap-box__meta">
                  <div class="ar-cap-box__title">{{ t('agentRoster.quickConfig.cap.evolution') }}</div>
                  <div class="ar-cap-box__hint">{{ t('agentRoster.quickConfig.cap.evolutionHint') }}</div>
                </div>
                <q-toggle v-model="form.self_evolve" dense color="primary" />
              </div>
            </div>

            <!-- Heartbeat -->
            <div class="ar-cap-box" :class="{ 'ar-cap-box--on': form.heartbeat_enabled }">
              <div class="ar-cap-box__head">
                <span class="ar-cap-box__ic"><q-icon name="monitor_heart" size="18px" /></span>
                <div class="ar-cap-box__meta">
                  <div class="ar-cap-box__title">{{ t('agentRoster.quickConfig.cap.heartbeat') }}</div>
                  <div class="ar-cap-box__hint">{{ t('agentRoster.quickConfig.cap.heartbeatHint') }}</div>
                </div>
                <q-toggle v-model="form.heartbeat_enabled" dense color="primary" />
              </div>
            </div>
          </div>
        </div>

        <!-- Tab 3: Main Settings -->
        <div v-else class="ar-qcfg__pane">
          <div class="ar-qcfg__row-2">
            <div class="ar-qcfg__field">
              <label class="ar-qcfg__label">{{ t('agentRoster.quickConfig.provider') }}</label>
              <q-select
                v-model="form.provider"
                dense
                outlined
                emit-value
                map-options
                :options="providerSelectOptions"
              />
            </div>
            <div class="ar-qcfg__field">
              <label class="ar-qcfg__label">{{ t('agentRoster.quickConfig.model') }}</label>
              <q-select
                v-model="form.model"
                dense
                outlined
                emit-value
                map-options
                use-input
                new-value-mode="add-unique"
                input-debounce="0"
                :options="modelSelectOptions"
              />
            </div>
          </div>

          <div class="ar-qcfg__field">
            <label class="ar-qcfg__label">{{ t('agentRoster.insp.promptMode') }}</label>
            <div class="ar-qcfg__mode-grid">
              <button
                v-for="m in promptModes"
                :key="m.value"
                type="button"
                class="ar-mode-card"
                :class="{ 'ar-mode-card--on': form.system_prompt_mode === m.value }"
                @click="form.system_prompt_mode = m.value"
              >
                <div class="ar-mode-card__top">
                  <span class="ar-mode-card__name">{{ m.label }}</span>
                  <span class="ar-mode-card__tok ar-mono">{{ m.tokens }}</span>
                </div>
                <div class="ar-mode-card__cap">{{ m.caption }}</div>
              </button>
            </div>
          </div>

          <div class="ar-qcfg__row-2">
            <div class="ar-qcfg__field">
              <label class="ar-qcfg__label">{{ t('agentRoster.insp.context') }}</label>
              <q-input v-model.number="form.context_window" dense outlined type="number" :min="4096" :step="4096" />
              <div class="ar-qcfg__presets">
                <button
                  v-for="preset in CONTEXT_PRESETS"
                  :key="preset.value"
                  type="button"
                  class="ar-preset-btn ar-mono"
                  :class="{ 'ar-preset-btn--on': form.context_window === preset.value }"
                  @click="form.context_window = preset.value"
                >
                  {{ preset.label }}
                </button>
              </div>
            </div>

            <div class="ar-qcfg__field">
              <label class="ar-qcfg__label">{{ t('agentRoster.col.status') }}</label>
              <q-select
                v-model="form.status"
                dense
                outlined
                emit-value
                map-options
                :disable="Boolean(agent.readonly)"
                :options="statusOptions"
              />
              <p v-if="agent.readonly" class="ar-hint">{{ t('agentRoster.quickConfig.readonlyStatusHint') }}</p>
            </div>
          </div>
        </div>
      </div>

      <!-- Footer -->
      <footer class="ar-qcfg__foot">
        <span v-if="dirty" class="settings-dirty">
          <span class="settings-dirty__dot" aria-hidden="true" />
          {{ t('agentRoster.quickConfig.unsaved') }}
        </span>
        <span v-else class="ar-hint">{{ t('agentRoster.quickConfig.savedHint') }}</span>
        <span class="ar-sp" />
        <q-btn
          v-if="dirty"
          flat
          dense
          no-caps
          :label="t('agentRoster.quickConfig.reset')"
          :disable="saving"
          @click="resetToLoaded"
        />
        <q-btn
          flat
          dense
          no-caps
          :label="t('agentRoster.insp.close')"
          :disable="saving"
          @click="$emit('update:modelValue', false)"
        />
        <q-btn
          unelevated
          dense
          no-caps
          color="primary"
          icon="save"
          :label="t('agentRoster.quickConfig.save')"
          :loading="saving"
          :disable="!dirty || loadingDetail"
          @click="save"
        />
      </footer>
    </q-card>
  </q-dialog>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import type { Agent, AgentRuntimeSettings } from '../../features/agents/types';
import type { RosterRole } from '../../features/agents/roster';
import type { PlatformResource, PlatformResourceTreeNode } from '../../features/platform/types';
import { promptModes, statusOptions } from './agentUi';
import AgentAvatarQ from '../avatar/AgentAvatarQ.vue';

export type QuickConfigTab = 'overview' | 'capabilities' | 'settings';

const TABS: Array<{ key: QuickConfigTab; icon: string }> = [
  { key: 'overview', icon: 'badge' },
  { key: 'capabilities', icon: 'extension' },
  { key: 'settings', icon: 'tune' },
];

const toolsProfileOptions = computed(() => [
  { label: t('agentRoster.quickConfig.toolsProfile.coding'), value: 'coding' },
  { label: t('agentRoster.quickConfig.toolsProfile.full'), value: 'full' },
  { label: t('agentRoster.quickConfig.toolsProfile.minimal'), value: 'minimal' },
  { label: t('agentRoster.quickConfig.toolsProfile.readonly'), value: 'readonly' },
]);

const skillModeOptions = computed(() => [
  { label: t('agentRoster.quickConfig.skillMode.progressive'), value: 'progressive' },
  { label: t('agentRoster.quickConfig.skillMode.session'), value: 'session' },
]);

const CONTEXT_PRESETS = [
  { label: '32K', value: 32768 },
  { label: '64K', value: 65536 },
  { label: '128K', value: 131072 },
  { label: '200K', value: 200000 },
];

const props = withDefaults(
  defineProps<{
    modelValue: boolean;
    agent: Agent | null;
    detail?: Agent | null;
    loadingDetail?: boolean;
    loadError?: string;
    saving?: boolean;
    providerOptions?: Array<{ label: string; value: string }>;
    providerModels?: PlatformResource[];
    role: RosterRole;
    path: PlatformResourceTreeNode[];
    boss?: Agent;
    initialTab?: QuickConfigTab;
  }>(),
  {
    detail: null,
    loadingDetail: false,
    loadError: '',
    saving: false,
    providerOptions: () => [],
    providerModels: () => [],
    boss: undefined,
    initialTab: 'overview',
  },
);

const emit = defineEmits<{
  'update:modelValue': [value: boolean];
  save: [id: string, payload: Partial<Agent>];
  retry: [];
  'toggle-favorite': [agent: Agent];
  'copy-key': [key: string];
}>();

const { t } = useI18n();

const activeTab = ref<QuickConfigTab>('overview');
const loadedAgent = computed(() =>
  props.detail && props.agent && props.detail.id === props.agent.id ? props.detail : null,
);

type QuickForm = {
  display_name: string;
  agent_description: string;
  provider: string;
  model: string;
  system_prompt_mode: string;
  context_window: number;
  status: string;
  tools_enabled: boolean;
  tools_profile: string;
  skill_load_mode: string;
  memory_enabled: boolean;
  subagents_enabled: boolean;
  self_evolve: boolean;
  heartbeat_enabled: boolean;
};

const form = reactive<QuickForm>({
  display_name: '',
  agent_description: '',
  provider: '',
  model: '',
  system_prompt_mode: 'complete',
  context_window: 65536,
  status: 'active',
  tools_enabled: true,
  tools_profile: 'coding',
  skill_load_mode: 'progressive',
  memory_enabled: true,
  subagents_enabled: true,
  self_evolve: false,
  heartbeat_enabled: false,
});

const baseline = ref('');

function snapshotForm(): string {
  return JSON.stringify(form);
}

function hydrateForm(src: Agent) {
  const s = src.settings;
  form.display_name = src.display_name || '';
  form.agent_description = src.agent_description || '';
  form.provider = src.provider || '';
  form.model = src.model || '';
  form.system_prompt_mode = src.system_prompt_mode || 'complete';
  form.context_window = src.context_window || 65536;
  form.status = src.status === 'inactive' ? 'inactive' : 'active';
  form.tools_enabled = s?.tools_enabled ?? true;
  form.tools_profile = s?.tools_profile || 'coding';
  form.skill_load_mode = s?.skill_load_mode || 'progressive';
  form.memory_enabled = s?.memory_enabled ?? true;
  form.subagents_enabled = s?.subagents_enabled ?? true;
  form.self_evolve = s?.self_evolve ?? false;
  form.heartbeat_enabled = s?.heartbeat_enabled ?? false;
  baseline.value = snapshotForm();
}

const dirty = computed(() => Boolean(baseline.value) && snapshotForm() !== baseline.value);

const promptFiles = computed(() => loadedAgent.value?.files ?? []);

const skillSummary = computed(() => {
  const raw = loadedAgent.value?.settings?.skill_runtime_json;
  if (!raw) return { allowed: [] as string[], denied: [] as string[] };
  try {
    const parsed = JSON.parse(raw) as { allowed_slugs?: string[]; denied_slugs?: string[] };
    return {
      allowed: Array.isArray(parsed.allowed_slugs) ? parsed.allowed_slugs : [],
      denied: Array.isArray(parsed.denied_slugs) ? parsed.denied_slugs : [],
    };
  } catch {
    return { allowed: [] as string[], denied: [] as string[] };
  }
});

const memoryLayers = computed(() => {
  const s = loadedAgent.value?.settings;
  if (!s) return [];
  const layers: string[] = [];
  if (s.l1_enabled) layers.push(t('agentRoster.quickConfig.memoryLayers.l1'));
  if (s.l2_episode_enabled) layers.push(t('agentRoster.quickConfig.memoryLayers.l2'));
  if (s.l3_enabled) layers.push(t('agentRoster.quickConfig.memoryLayers.l3'));
  if (s.l4_enabled) layers.push(t('agentRoster.quickConfig.memoryLayers.l4'));
  return layers;
});

const providerSelectOptions = computed(() => {
  const opts = [...props.providerOptions];
  if (form.provider && !opts.some((o) => o.value === form.provider)) {
    opts.unshift({ label: form.provider, value: form.provider });
  }
  return opts;
});

const modelSelectOptions = computed(() => {
  const opts = props.providerModels
    .filter((row) => row.provider === form.provider)
    .map((row) => ({ label: row.name || row.model, value: row.model }));
  if (form.model && !opts.some((o) => o.value === form.model)) {
    opts.unshift({ label: form.model, value: form.model });
  }
  return opts;
});

watch(
  () => form.provider,
  (next, prev) => {
    if (!prev || next === prev || props.loadingDetail) return;
    const candidates = props.providerModels.filter((row) => row.provider === next);
    if (candidates.length && !candidates.some((c) => c.model === form.model)) {
      form.model = candidates[0]?.model ?? '';
    }
  },
);

watch(
  () => [props.modelValue, props.agent?.id, loadedAgent.value?.updated_at] as const,
  ([open, id]) => {
    if (!open || !id) return;
    const src = loadedAgent.value ?? props.agent;
    if (src) hydrateForm(src);
  },
  { immediate: true },
);

watch(
  () => [props.modelValue, props.initialTab] as const,
  ([open, tab]) => {
    if (open) activeTab.value = tab;
  },
);

function resetToLoaded() {
  if (loadedAgent.value) hydrateForm(loadedAgent.value);
  else if (props.agent) hydrateForm(props.agent);
}

function save() {
  if (!props.agent || props.saving || !dirty.value) return;
  const baseSettings: Partial<AgentRuntimeSettings> = loadedAgent.value?.settings
    ? { ...loadedAgent.value.settings }
    : {};
  const mergedSettings = {
    ...baseSettings,
    tools_enabled: form.tools_enabled,
    tools_profile: form.tools_profile,
    skill_load_mode: form.skill_load_mode,
    memory_enabled: form.memory_enabled,
    subagents_enabled: form.subagents_enabled,
    self_evolve: form.self_evolve,
    heartbeat_enabled: form.heartbeat_enabled,
  } as AgentRuntimeSettings;

  const baseAgent = loadedAgent.value ?? props.agent;
  const payload: Partial<Agent> = {
    display_name: form.display_name.trim() || props.agent.display_name,
    agent_description: form.agent_description,
    provider: form.provider,
    model: form.model,
    icon: baseAgent.icon,
    taxonomy_position_id: baseAgent.taxonomy_position_id,
    position_key: baseAgent.position_key,
    agent_variant: baseAgent.agent_variant,
    variant_description: baseAgent.variant_description,
    budget_monthly_cents: baseAgent.budget_monthly_cents,
    agent_kind: baseAgent.agent_kind,
    a2a_proxy_config: baseAgent.a2a_proxy_config,
    system_prompt_mode: form.system_prompt_mode,
    context_window: Number(form.context_window) || 65536,
    settings: mergedSettings,
  };
  if (!props.agent.readonly) {
    payload.status = form.status;
  }

  emit('save', props.agent.id, payload);
}
</script>
