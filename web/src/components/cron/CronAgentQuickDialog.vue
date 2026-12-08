<!--
  定时任务页：点击执行者（Agent）名称后弹出的高频设置抽屉（仅 props / emits）。
-->
<template>
  <AppDialog
    :model-value="modelValue"
    :title="agent ? form.display_name || agent.display_name || agent.agent_key : $t('scheduling.agentCard.dialogTitle')"
    :subtitle="agent?.agent_key || ''"
    :loading="Boolean(saving)"
    @update:model-value="emit('update:modelValue', $event)"
  >
    <div v-if="agent" class="cron-agent-dlg">
      <p v-if="serverError" class="cron-agent-dlg__error" role="alert">{{ serverError }}</p>

      <!-- 1. 模型与配额 -->
      <section class="cron-agent-sec">
        <header class="cron-agent-sec__head">
          <h3>{{ $t('scheduling.agentCard.sectionModel') }}</h3>
        </header>

        <div class="cron-agent-dlg__model-row">
          <q-select
            v-model="form.provider"
            class="cron-agent-dlg__select"
            dense
            outlined
            hide-bottom-space
            emit-value
            map-options
            use-input
            fill-input
            hide-selected
            new-value-mode="add-unique"
            input-debounce="0"
            :disable="Boolean(saving)"
            :options="providerSelectOptions"
            :label="$t('scheduling.agentCard.provider')"
          />
          <q-select
            v-model="form.model"
            class="cron-agent-dlg__select"
            dense
            outlined
            hide-bottom-space
            emit-value
            map-options
            use-input
            fill-input
            hide-selected
            new-value-mode="add-unique"
            input-debounce="0"
            :disable="Boolean(saving)"
            :options="modelSelectOptions"
            :label="$t('scheduling.agentCard.model')"
          />
        </div>

        <div class="cron-agent-dlg__field">
          <span class="cron-agent-dlg__label">{{ $t('scheduling.agentCard.promptMode') }}</span>
          <div class="cron-agent-seg" role="radiogroup" :aria-label="$t('scheduling.agentCard.promptMode')">
            <button
              v-for="m in promptModes"
              :key="m.value"
              type="button"
              role="radio"
              class="cron-agent-seg__item"
              :class="{ 'is-active': form.system_prompt_mode === m.value }"
              :aria-checked="form.system_prompt_mode === m.value"
              :disabled="Boolean(saving)"
              @click="form.system_prompt_mode = m.value"
            >
              <span>{{ m.label }}</span>
              <span class="mono cron-agent-seg__tok">{{ m.tokens.replace(/\s*tokens$/i, '') }}</span>
              <q-tooltip>{{ m.caption }}（{{ m.tokens }}）</q-tooltip>
            </button>
          </div>
        </div>

        <div class="cron-agent-dlg__grid">
          <div class="cron-agent-dlg__ctx">
            <q-input
              v-model.number="form.context_window"
              type="number"
              min="4096"
              step="4096"
              dense
              outlined
              hide-bottom-space
              :disable="Boolean(saving)"
              :label="$t('scheduling.agentCard.contextWindow')"
            />
            <div class="cron-agent-dlg__presets">
              <button
                v-for="preset in CONTEXT_PRESETS"
                :key="preset.value"
                type="button"
                class="cron-agent-dlg__preset mono"
                :class="{ 'is-active': form.context_window === preset.value }"
                :disabled="Boolean(saving)"
                @click="form.context_window = preset.value"
              >
                {{ preset.label }}
              </button>
            </div>
          </div>
          <q-input
            v-model.number="form.budget_monthly_dollars"
            type="number"
            min="0"
            step="0.01"
            prefix="$"
            dense
            outlined
            hide-bottom-space
            :disable="Boolean(saving)"
            :label="$t('scheduling.agentCard.budget')"
          />
        </div>
      </section>

      <!-- 2. 能力与执行 -->
      <section class="cron-agent-sec">
        <header class="cron-agent-sec__head">
          <h3>{{ $t('scheduling.agentCard.sectionCapabilities') }}</h3>
          <q-spinner v-if="loadingDetail" size="14px" color="primary" />
        </header>

        <div class="cron-agent-caps">
          <label class="cron-agent-cap" :class="{ 'is-on': form.tools_enabled }">
            <q-icon name="build" size="16px" class="cron-agent-cap__ico" />
            <span class="cron-agent-cap__name">{{ $t('scheduling.agentCard.capTools') }}</span>
            <q-toggle v-model="form.tools_enabled" dense size="sm" :disable="Boolean(saving)" />
          </label>
          <label class="cron-agent-cap" :class="{ 'is-on': form.memory_enabled }">
            <q-icon name="psychology" size="16px" class="cron-agent-cap__ico" />
            <span class="cron-agent-cap__name">{{ $t('scheduling.agentCard.capMemory') }}</span>
            <q-toggle v-model="form.memory_enabled" dense size="sm" :disable="Boolean(saving)" />
          </label>
          <label class="cron-agent-cap" :class="{ 'is-on': form.subagents_enabled }">
            <q-icon name="account_tree" size="16px" class="cron-agent-cap__ico" />
            <span class="cron-agent-cap__name">{{ $t('scheduling.agentCard.capSubagents') }}</span>
            <q-toggle v-model="form.subagents_enabled" dense size="sm" :disable="Boolean(saving)" />
          </label>
          <label class="cron-agent-cap" :class="{ 'is-on': form.self_evolve }">
            <q-icon name="auto_awesome" size="16px" class="cron-agent-cap__ico" />
            <span class="cron-agent-cap__name">{{ $t('scheduling.agentCard.capSelfEvolve') }}</span>
            <q-toggle v-model="form.self_evolve" dense size="sm" :disable="Boolean(saving)" />
          </label>
          <label class="cron-agent-cap" :class="{ 'is-on': form.heartbeat_enabled }">
            <q-icon name="favorite_border" size="16px" class="cron-agent-cap__ico" />
            <span class="cron-agent-cap__name">{{ $t('scheduling.agentCard.capHeartbeat') }}</span>
            <q-toggle v-model="form.heartbeat_enabled" dense size="sm" :disable="Boolean(saving)" />
          </label>
          <label class="cron-agent-cap" :class="{ 'is-on': form.active, 'is-locked': Boolean(agent.readonly) }">
            <q-icon name="power_settings_new" size="16px" class="cron-agent-cap__ico" />
            <span class="cron-agent-cap__name">{{ $t('scheduling.agentCard.status') }}</span>
            <span class="cron-agent-dlg__toggle-wrap">
              <q-toggle v-model="form.active" dense size="sm" :disable="Boolean(agent.readonly) || Boolean(saving)" />
              <q-tooltip v-if="agent.readonly">{{ $t('agentRoster.quickConfig.readonlyStatusHint') }}</q-tooltip>
            </span>
          </label>
        </div>

        <div class="cron-agent-dlg__grid">
          <q-select
            v-model="form.tools_profile"
            dense
            outlined
            hide-bottom-space
            emit-value
            map-options
            :disable="!form.tools_enabled || Boolean(saving)"
            :options="toolsProfileOptions"
            :label="$t('scheduling.agentCard.toolsProfile')"
          />
          <q-select
            v-model="form.skill_load_mode"
            dense
            outlined
            hide-bottom-space
            emit-value
            map-options
            :disable="Boolean(saving)"
            :options="skillModeOptions"
            :label="$t('scheduling.agentCard.skillLoadMode')"
          />
        </div>
      </section>

      <!-- 3. 基础信息 -->
      <section class="cron-agent-sec">
        <header class="cron-agent-sec__head">
          <h3>{{ $t('scheduling.agentCard.sectionIdentity') }}</h3>
        </header>

        <q-input
          v-model="form.display_name"
          dense
          outlined
          hide-bottom-space
          :disable="Boolean(saving)"
          :placeholder="agent.agent_key"
          :label="$t('scheduling.agentCard.displayName')"
        />

        <q-input
          v-model="form.agent_description"
          type="textarea"
          :rows="2"
          autogrow
          dense
          outlined
          hide-bottom-space
          :disable="Boolean(saving)"
          :label="$t('scheduling.agentCard.description')"
        />
      </section>
    </div>

    <template #actions>
      <q-btn
        v-if="agent"
        flat
        dense
        no-caps
        icon="open_in_new"
        :label="$t('scheduling.agentCard.openFullSettings')"
        @click="emit('open-full', agent.id)"
      />
      <span v-if="dirty" class="cron-agent-dlg__dirty">
        <i class="cron-agent-dlg__dirty-dot" aria-hidden="true" />
        {{ $t('agentRoster.quickConfig.unsaved') }}
      </span>
      <q-space />
      <q-btn
        flat
        rounded
        class="app-dialog-muted-btn"
        :label="$t('common.cancel')"
        :disable="Boolean(saving)"
        @click="emit('update:modelValue', false)"
      />
      <q-btn
        v-if="agent"
        rounded
        unelevated
        class="app-dialog-accent-btn"
        :label="$t('common.save')"
        :loading="Boolean(saving)"
        :disable="!dirty || Boolean(saving)"
        @click="onSave"
      />
    </template>
  </AppDialog>
</template>

<script setup lang="ts">
import { computed, reactive, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import type { Agent, AgentRuntimeSettings } from '../../features/agents/types';
import type { PlatformResource } from '../../features/platform/types';
import { promptModes } from '../agents/agentUi';
import AppDialog from '../common/AppDialog.vue';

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
    loadingDetail?: boolean;
    providerOptions?: Array<{ label: string; value: string }>;
    providerModels?: PlatformResource[];
    saving?: boolean;
    serverError?: string;
  }>(),
  {
    loadingDetail: false,
    providerOptions: () => [],
    providerModels: () => [],
    saving: false,
    serverError: '',
  },
);

const emit = defineEmits<{
  'update:modelValue': [open: boolean];
  save: [payload: { id: string; patch: Partial<Agent> }];
  'open-full': [agentId: string];
}>();

const { t } = useI18n();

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

type QuickFormState = {
  display_name: string;
  provider: string;
  model: string;
  system_prompt_mode: string;
  context_window: number;
  budget_monthly_dollars: number;
  active: boolean;
  agent_description: string;
  tools_enabled: boolean;
  tools_profile: string;
  skill_load_mode: string;
  memory_enabled: boolean;
  subagents_enabled: boolean;
  self_evolve: boolean;
  heartbeat_enabled: boolean;
};

const emptyState = (): QuickFormState => ({
  display_name: '',
  provider: '',
  model: '',
  system_prompt_mode: 'complete',
  context_window: 65536,
  budget_monthly_dollars: 0,
  active: true,
  agent_description: '',
  tools_enabled: true,
  tools_profile: 'coding',
  skill_load_mode: 'progressive',
  memory_enabled: true,
  subagents_enabled: false,
  self_evolve: false,
  heartbeat_enabled: false,
});

const form = reactive<QuickFormState>(emptyState());
const initialSnapshot = reactive<QuickFormState>(emptyState());

function buildSnapshot(agent: Agent): QuickFormState {
  const s = agent.settings;
  return {
    display_name: agent.display_name || '',
    provider: agent.provider || '',
    model: agent.model || '',
    system_prompt_mode: agent.system_prompt_mode || 'complete',
    context_window: Number(agent.context_window || 0) || 65536,
    budget_monthly_dollars: Number(((agent.budget_monthly_cents || 0) / 100).toFixed(2)),
    active: agent.status !== 'inactive',
    agent_description: agent.agent_description || '',
    tools_enabled: s?.tools_enabled ?? true,
    tools_profile: s?.tools_profile || 'coding',
    skill_load_mode: s?.skill_load_mode || 'progressive',
    memory_enabled: s?.memory_enabled ?? true,
    subagents_enabled: s?.subagents_enabled ?? false,
    self_evolve: s?.self_evolve ?? false,
    heartbeat_enabled: s?.heartbeat_enabled ?? false,
  };
}

watch(
  () => [props.modelValue, props.agent] as const,
  ([open, agent]) => {
    if (!open || !agent) return;
    const snap = buildSnapshot(agent);
    Object.assign(form, snap);
    Object.assign(initialSnapshot, snap);
  },
  { immediate: true },
);

const providerSelectOptions = computed(() => {
  const opts = [...props.providerOptions];
  if (form.provider && !opts.some((o) => o.value === form.provider)) {
    opts.unshift({ label: form.provider, value: form.provider });
  }
  return opts;
});

const modelSelectOptions = computed(() => {
  const opts = props.providerModels
    .filter((row) => row.enabled && row.provider === form.provider && row.model)
    .map((row) => ({ label: row.name || row.model, value: row.model }));
  if (form.model && !opts.some((o) => o.value === form.model)) {
    opts.unshift({ label: form.model, value: form.model });
  }
  return opts;
});

watch(
  () => form.provider,
  (next, prev) => {
    if (!prev || next === prev || !props.modelValue) return;
    const candidates = props.providerModels.filter((row) => row.enabled && row.provider === next && row.model);
    if (candidates.length && !candidates.some((c) => c.model === form.model)) {
      form.model = candidates[0]?.model ?? '';
    }
  },
);

const dirty = computed(
  () =>
    form.display_name.trim() !== initialSnapshot.display_name.trim() ||
    form.provider.trim() !== initialSnapshot.provider ||
    form.model.trim() !== initialSnapshot.model ||
    form.system_prompt_mode !== initialSnapshot.system_prompt_mode ||
    Number(form.context_window || 0) !== initialSnapshot.context_window ||
    Number(form.budget_monthly_dollars || 0) !== initialSnapshot.budget_monthly_dollars ||
    form.active !== initialSnapshot.active ||
    form.agent_description.trim() !== initialSnapshot.agent_description.trim() ||
    form.tools_enabled !== initialSnapshot.tools_enabled ||
    form.tools_profile !== initialSnapshot.tools_profile ||
    form.skill_load_mode !== initialSnapshot.skill_load_mode ||
    form.memory_enabled !== initialSnapshot.memory_enabled ||
    form.subagents_enabled !== initialSnapshot.subagents_enabled ||
    form.self_evolve !== initialSnapshot.self_evolve ||
    form.heartbeat_enabled !== initialSnapshot.heartbeat_enabled,
);

function onSave() {
  if (!props.agent || !dirty.value) return;
  const a = props.agent;
  const budgetCents = Math.max(0, Math.round(Number(form.budget_monthly_dollars || 0) * 100));
  const ctxWindow = Math.max(0, Math.round(Number(form.context_window || 0))) || 65536;
  const mergedSettings = {
    ...(a.settings ?? {}),
    tools_enabled: form.tools_enabled,
    tools_profile: form.tools_profile,
    skill_load_mode: form.skill_load_mode,
    memory_enabled: form.memory_enabled,
    subagents_enabled: form.subagents_enabled,
    self_evolve: form.self_evolve,
    heartbeat_enabled: form.heartbeat_enabled,
  } as AgentRuntimeSettings;

  const patch: Partial<Agent> = {
    display_name: form.display_name.trim() || a.display_name,
    icon: a.icon,
    taxonomy_position_id: a.taxonomy_position_id,
    position_key: a.position_key,
    agent_variant: a.agent_variant,
    variant_description: a.variant_description,
    agent_kind: a.agent_kind,
    a2a_proxy_config: a.a2a_proxy_config,
    system_prompt_mode: form.system_prompt_mode,
    provider: form.provider.trim(),
    model: form.model.trim(),
    context_window: ctxWindow,
    budget_monthly_cents: budgetCents,
    agent_description: form.agent_description.trim(),
    settings: mergedSettings,
  };
  if (!a.readonly) {
    patch.status = form.active ? 'active' : 'inactive';
  }
  emit('save', { id: a.id, patch });
}
</script>

<style scoped lang="sass">
.mono
  font-family: var(--nt-font-mono)
  font-variant-numeric: tabular-nums
.cron-agent-dlg
  display: flex
  flex-direction: column
  gap: var(--nt-space-4)
.cron-agent-dlg__error
  margin: 0
  padding: var(--nt-space-2) var(--nt-space-3)
  border: 1px solid var(--nt-danger)
  border-radius: var(--nt-radius-m)
  color: var(--nt-danger)
  font-size: var(--nt-fs-caption)
.cron-agent-sec
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)
  & + .cron-agent-sec
    padding-top: var(--nt-space-4)
    border-top: 1px solid var(--nt-border-1)
.cron-agent-sec__head
  display: flex
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-2)
  h3
    margin: 0
    color: var(--nt-text-2)
    font-size: var(--nt-fs-micro)
    font-weight: 600
    letter-spacing: 0.04em
    line-height: 1.35
    text-transform: uppercase
.cron-agent-dlg__model-row
  display: grid
  grid-template-columns: minmax(112px, 0.72fr) minmax(0, 1.28fr)
  gap: var(--nt-space-3)
  align-items: start
.cron-agent-dlg__select
  min-width: 0
  :deep(.q-field__native)
    flex-wrap: nowrap
    overflow: hidden
  :deep(.q-field__input)
    min-width: 0
    overflow: hidden
    text-overflow: ellipsis
    white-space: nowrap
.cron-agent-dlg__grid
  display: grid
  grid-template-columns: repeat(2, minmax(0, 1fr))
  gap: var(--nt-space-3)
  align-items: start
.cron-agent-dlg__field
  display: flex
  flex-direction: column
  gap: var(--nt-space-1)
.cron-agent-dlg__label
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)
.cron-agent-seg
  display: grid
  grid-template-columns: repeat(4, minmax(0, 1fr))
  padding: 2px
  border: 1px solid var(--nt-border-1)
  border-radius: var(--nt-radius-m)
  background: var(--nt-bg-1)
.cron-agent-seg__item
  display: flex
  flex-direction: column
  align-items: center
  justify-content: center
  gap: 1px
  min-height: 40px
  padding: var(--nt-space-1) var(--nt-space-2)
  border: 0
  border-radius: var(--nt-radius-s)
  background: transparent
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  line-height: 1.25
  cursor: pointer
  transition: background-color 140ms ease, color 140ms ease
  &:hover:not(:disabled)
    color: var(--nt-text-0)
  &.is-active
    background: var(--nt-accent-soft)
    color: var(--nt-accent)
    font-weight: 600
    .cron-agent-seg__tok
      color: var(--nt-accent)
  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 2px
.cron-agent-seg__tok
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)
  font-weight: 400
.cron-agent-dlg__ctx
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)
.cron-agent-dlg__presets
  display: flex
  flex-wrap: wrap
  gap: var(--nt-space-1)
.cron-agent-dlg__preset
  padding: 2px var(--nt-space-2)
  border: 1px solid var(--nt-border-1)
  border-radius: var(--nt-radius-s)
  background: transparent
  color: var(--nt-text-2)
  font-size: var(--nt-fs-micro)
  cursor: pointer
  transition: border-color 140ms ease, color 140ms ease, background-color 140ms ease
  &:hover:not(:disabled)
    border-color: var(--nt-accent)
    color: var(--nt-accent)
  &.is-active
    border-color: var(--nt-accent)
    background: var(--nt-accent-soft)
    color: var(--nt-accent)
  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 2px
.cron-agent-caps
  display: grid
  grid-template-columns: repeat(2, minmax(0, 1fr))
  gap: var(--nt-space-2)
.cron-agent-cap
  display: flex
  align-items: center
  gap: var(--nt-space-2)
  min-height: 40px
  padding: var(--nt-space-1) var(--nt-space-3)
  border: 1px solid var(--nt-border-1)
  border-radius: var(--nt-radius-m)
  background: var(--nt-bg-1)
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  cursor: pointer
  transition: border-color 140ms ease, background-color 140ms ease
  &.is-on
    border-color: color-mix(in srgb, var(--nt-accent) 42%, var(--nt-border-1))
    background: color-mix(in srgb, var(--nt-accent-soft) 55%, var(--nt-bg-1))
    color: var(--nt-text-0)
    .cron-agent-cap__ico
      color: var(--nt-accent)
  &.is-locked
    cursor: default
    opacity: 0.78
.cron-agent-cap__ico
  flex: none
  color: var(--nt-text-3)
.cron-agent-cap__name
  flex: 1
  min-width: 0
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap
.cron-agent-dlg__toggle-wrap
  display: inline-flex
  align-items: center
.cron-agent-dlg__dirty
  display: inline-flex
  align-items: center
  gap: var(--nt-space-1)
  color: var(--nt-warn)
  font-size: var(--nt-fs-micro)
.cron-agent-dlg__dirty-dot
  width: 6px
  height: 6px
  border-radius: 50%
  background: var(--nt-warn)
@media (max-width: 599px)
  .cron-agent-dlg__model-row,
  .cron-agent-dlg__grid,
  .cron-agent-caps
    grid-template-columns: minmax(0, 1fr)
</style>
