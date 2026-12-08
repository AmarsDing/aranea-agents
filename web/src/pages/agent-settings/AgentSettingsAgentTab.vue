<template>
  <div class="settings-grid settings-grid--wide">
    <agent-settings-prompt-section
      :system-prompt-mode="form.system_prompt_mode"
      :prompt-modes="promptModes"
      @update:system-prompt-mode="form.system_prompt_mode = $event"
    />

    <section class="settings-section">
      <div class="section-heading">
        <div class="section-heading__main">
          <div class="section-title">
            <span class="section-title__text">{{ $t('domains.agentSettings.personality') }}</span>
          </div>
          <p class="settings-section__hint">{{ $t('domains.agentSettings.personalityHint') }}</p>
        </div>
        <div class="settings-section__actions">
          <q-toggle v-model="form.is_default" dense :label="$t('domains.agentSettings.defaultAgent')" />
        </div>
      </div>
      <div class="as-form-identity">
        <q-input v-model="form.display_name" dense outlined :label="$t('domains.agentSettings.displayName')" />
        <q-input
          v-model="form.agent_key"
          dense
          outlined
          readonly
          input-class="ar-mono"
          :label="$t('domains.agentSettings.agentKey')"
        >
          <template #append>
            <q-btn
              flat
              round
              dense
              icon="content_copy"
              :aria-label="$t('agentAssembly.copyKeyTip')"
              @click="$emit('copy-key')"
            />
          </template>
        </q-input>
        <q-select
          v-model="form.status"
          dense
          outlined
          emit-value
          map-options
          :label="$t('domains.agentSettings.status')"
          :options="statusOptions"
        />
        <taxonomy-picker
          :model-value="form.taxonomy_position_id || null"
          :tree="taxonomyTree"
          :label="$t('agentsPage.taxonomy.labelOptional')"
          :placeholder="$t('domains.agentSettings.taxonomyPlaceholder')"
          @update:model-value="form.taxonomy_position_id = $event ?? ''"
        />
      </div>
      <div class="q-mt-md">
        <div class="desc-field-head">
          <span class="desc-field-head__label">{{ $t('domains.agentSettings.summaryLabel') }}</span>
          <!-- PGO-3-WEB-03: AI Refine button for agent description -->
          <AiRefineButton
            scope="agent.description"
            :resource-id="agentId"
            :text="form.agent_description ?? ''"
            :refine-fn="refinePromptField"
            flat
            dense
            size="sm"
            :label="$t('domains.agentSettings.refineDescription')"
            @apply="
              (v: string) => {
                form.agent_description = v;
              }
            "
            @error="(msg: string) => emit('refine-error', msg)"
          />
        </div>
        <q-input
          v-model="form.agent_description"
          class="app-field-long"
          outlined
          autogrow
          type="textarea"
          :placeholder="$t('domains.agentSettings.descriptionPlaceholder')"
        />
      </div>
    </section>

    <section class="settings-section">
      <div class="section-heading">
        <div class="section-heading__main">
          <div class="section-title">
            <span class="section-title__text">{{ $t('domains.agentSettings.model') }}</span>
          </div>
          <p class="settings-section__hint">{{ $t('domains.agentSettings.modelSectionHint') }}</p>
        </div>
        <div v-if="form.provider && form.model" class="settings-section__actions">
          <span v-if="checkingAgentModel" class="settings-chip">
            <q-icon name="hourglass_empty" size="13px" aria-hidden="true" />
            <span>{{ $t('domains.agentSettings.modelChecking') }}</span>
          </span>
          <span v-else-if="agentModelCheckOk === true" class="model-status-pill model-status-pill--ok">
            <q-icon name="check_circle" size="13px" aria-hidden="true" />
            <span>{{ $t('domains.agentSettings.modelAvailable') }}</span>
          </span>
          <span v-else-if="agentModelCheckOk === false" class="model-status-pill model-status-pill--bad">
            <q-icon name="error" size="13px" aria-hidden="true" />
            <span>{{ agentModelCheckMessage || $t('domains.agentSettings.modelUnavailable') }}</span>
          </span>
        </div>
      </div>
      <div class="as-form-row">
        <q-select
          v-model="selectedProviderModelId"
          class="as-field-lg"
          dense
          outlined
          emit-value
          map-options
          use-input
          input-debounce="0"
          :label="$t('domains.agentSettings.model')"
          :hint="$t('domains.agentSettings.modelHint')"
          :options="filteredProviderModelOptions"
          :loading="loadingProviderModels || checkingAgentModel"
          @filter="(val, update) => $emit('filter-provider-models', val, update)"
          @popup-show="$emit('reset-provider-model-filter')"
        >
          <template #option="scope">
            <q-item v-bind="scope.itemProps">
              <q-item-section>
                <q-item-label>{{ scope.opt.label }}</q-item-label>
                <q-item-label caption>{{ scope.opt.caption }}</q-item-label>
              </q-item-section>
            </q-item>
          </template>
        </q-select>
        <p class="settings-section__hint q-pt-sm">
          {{ $t('domains.agentSettings.costCapPrefix') }}
          <q-btn
            flat
            dense
            size="sm"
            color="primary"
            no-caps
            :label="$t('domains.agentSettings.costCapTab')"
            @click="$emit('open-permissions-tab')"
          />
          {{ $t('domains.agentSettings.costCapSuffix') }}
        </p>
      </div>
      <q-banner v-if="orphanProviderModel" rounded class="q-mt-sm settings-warning-banner" dense>
        {{ $t('domains.agentSettings.orphanProviderPrefix') }}
        <code>{{ form.provider }} / {{ form.model }}</code
        >{{ $t('domains.agentSettings.orphanProviderSuffix') }}
        <template #action>
          <q-btn
            flat
            no-caps
            color="primary"
            :label="$t('domains.agentSettings.openModelManager')"
            @click="$emit('open-provider-manager')"
          />
        </template>
      </q-banner>
      <q-banner v-else-if="disabledCatalogMatch" rounded class="q-mt-sm settings-warning-banner" dense>
        {{ $t('domains.agentSettings.disabledModelBanner') }}
        <template #action>
          <q-btn
            flat
            no-caps
            color="primary"
            :label="$t('domains.agentSettings.openModelManager')"
            @click="$emit('open-provider-manager')"
          />
        </template>
      </q-banner>
    </section>

    <section class="settings-section">
      <div class="section-heading">
        <div class="section-heading__main">
          <div class="section-title">
            <span class="section-title__text">{{ $t('domains.agentSettings.collaboration') }}</span>
          </div>
          <p class="settings-section__hint">{{ $t('domains.agentSettings.collaborationHint') }}</p>
        </div>
      </div>

      <div class="settings-subsection-grid">
        <div class="settings-subsection settings-subsection--span">
          <div class="settings-subsection__head row items-center justify-between">
            <div>
              <div class="settings-subsection__title">{{ $t('domains.agentSettings.subagents') }}</div>
              <p class="settings-subsection__hint">{{ $t('domains.agentSettings.subagentsHint') }}</p>
            </div>
            <q-toggle v-model="config.subagents.enabled" />
          </div>
          <div v-if="config.subagents.enabled" class="app-form-field-grid app-form-field-grid--4col">
            <q-input
              v-model.number="config.subagents.max_concurrency"
              dense
              outlined
              type="number"
              :label="$t('domains.agentSettings.maxConcurrency')"
            />
            <q-input
              v-model.number="config.subagents.max_generation_depth"
              dense
              outlined
              type="number"
              :label="$t('domains.agentSettings.maxGenerationDepth')"
            />
            <q-input
              v-model.number="config.subagents.max_children_per_agent"
              dense
              outlined
              type="number"
              :label="$t('domains.agentSettings.maxChildrenPerAgent')"
            />
            <q-input
              v-model="config.subagents.model_override"
              dense
              outlined
              :label="$t('domains.agentSettings.modelOverride')"
              :placeholder="$t('domains.agentSettings.modelOverridePlaceholder')"
            />
          </div>
        </div>
      </div>

      <p class="settings-section__hint q-mt-md">
        {{ $t('domains.agentSettings.memoryHintPrefix') }}
        <q-btn
          flat
          dense
          size="sm"
          color="primary"
          no-caps
          :label="$t('domains.agentSettings.memoryTab')"
          @click="$emit('open-memory-tab')"
        />
        {{ $t('agentSettings.memoryTabGotoSuffix') }}
      </p>
    </section>

    <agent-channel-refs-section :agent-id="agentId" :agent-key="form.agent_key" />

    <!-- 高级运行参数：默认折叠（专业模式下自动展开），将 Ralph Loop / 规划 / 意图 Pass / 截断与超时等工程参数收口 -->
    <section class="settings-section settings-advanced-runtime">
      <button
        type="button"
        class="settings-advanced-runtime__head"
        :aria-expanded="advancedRuntimeOpen"
        @click="advancedRuntimeOpen = !advancedRuntimeOpen"
      >
        <div class="settings-advanced-runtime__text">
          <div class="section-title">
            <span class="section-title__text">{{ $t('domains.agentSettings.advancedRuntimeTitle') }}</span>
          </div>
          <p class="settings-section__hint">{{ $t('domains.agentSettings.advancedRuntimeHint') }}</p>
        </div>
        <span class="settings-advanced-runtime__toggle">
          <span>{{
            advancedRuntimeOpen ? $t('agentAssembly.advancedCollapse') : $t('agentAssembly.advancedExpand')
          }}</span>
          <q-icon :name="advancedRuntimeOpen ? 'expand_less' : 'expand_more'" size="18px" />
        </span>
      </button>

      <div v-if="advancedRuntimeOpen" class="settings-advanced-runtime__body">
        <agent-planner-section v-model:form="plannerForm" :model-provider="form.provider" />
        <agent-ralph-loop-section v-model:form="ralphLoopForm" />

        <div class="settings-subsection-grid">
          <div v-if="config.subagents.enabled" class="settings-subsection settings-subsection--span">
            <div class="settings-subsection__head">
              <div>
                <div class="settings-subsection__title">{{ $t('domains.agentSettings.subagentsAdvancedTitle') }}</div>
                <p class="settings-subsection__hint">{{ $t('domains.agentSettings.subagentsAdvancedHint') }}</p>
              </div>
            </div>
            <div class="app-form-field-grid app-form-field-grid--4col">
              <q-input
                v-model.number="config.subagents.archive_after_minutes"
                dense
                outlined
                type="number"
                :label="$t('domains.agentSettings.archiveAfterMinutes')"
              />
              <q-input
                v-model.number="config.subagents.max_retries"
                dense
                outlined
                type="number"
                :label="$t('domains.agentSettings.maxRetries')"
              />
              <q-input
                v-model.number="config.subagents.stored_result_runes"
                dense
                outlined
                type="number"
                min="100"
                :label="$t('domains.agentSettings.storedResultRunes')"
                :hint="$t('domains.agentSettings.storedResultRunesHint')"
              />
              <q-input
                v-model.number="config.subagents.stored_summary_runes"
                dense
                outlined
                type="number"
                min="50"
                :label="$t('domains.agentSettings.storedSummaryRunes')"
                :hint="$t('domains.agentSettings.storedSummaryRunesHint')"
              />
            </div>
          </div>

          <div class="settings-subsection settings-subsection--span">
            <div class="settings-subsection__head row items-center justify-between">
              <div>
                <div class="settings-subsection__title">{{ $t('domains.agentSettings.intentPass') }}</div>
                <p class="settings-subsection__hint">
                  {{ $t('domains.agentSettings.intentPassHintPrefix') }}
                  <code>ARANEA_INTENT_PASS=0</code>
                  {{ $t('domains.agentSettings.intentPassHintSuffix') }}
                </p>
              </div>
              <q-toggle v-model="config.intent_pass.enabled" />
            </div>
          </div>

          <div v-if="form.agent_key === SPIRIT_AGENT_KEY" class="settings-subsection settings-subsection--span">
            <div class="settings-subsection__head">
              <div>
                <div class="settings-subsection__title">{{ $t('domains.agentSettings.spiritConfig') }}</div>
                <p class="settings-subsection__hint">{{ $t('domains.agentSettings.spiritConfigHint') }}</p>
              </div>
            </div>
            <div class="app-form-field-grid app-form-field-grid--4col">
              <q-input
                v-model.number="config.spirit.max_concurrent_teams"
                dense
                outlined
                type="number"
                min="1"
                :label="$t('domains.agentSettings.maxConcurrentTeams')"
                :hint="$t('domains.agentSettings.maxConcurrentTeamsHint')"
              />
              <q-input
                v-model.number="config.spirit.max_team_concurrency"
                dense
                outlined
                type="number"
                min="1"
                :label="$t('domains.agentSettings.maxTeamConcurrency')"
                :hint="$t('domains.agentSettings.maxTeamConcurrencyHint')"
              />
              <q-input
                v-model.number="config.spirit.team_timeout_seconds"
                dense
                outlined
                type="number"
                min="60"
                :label="$t('domains.agentSettings.teamTimeout')"
                :hint="$t('domains.agentSettings.teamTimeoutHint')"
              />
              <q-input
                v-model.number="config.spirit.auto_archive_seconds"
                dense
                outlined
                type="number"
                min="0"
                :label="$t('domains.agentSettings.autoArchive')"
                :hint="$t('domains.agentSettings.autoArchiveHint')"
              />
              <q-input
                v-model.number="config.spirit.max_session_depth"
                dense
                outlined
                type="number"
                min="1"
                :label="$t('domains.agentSettings.maxSessionDepth')"
                :hint="$t('domains.agentSettings.maxSessionDepthHint')"
              />
              <q-input
                v-model.number="config.spirit.verification_truncate_chars"
                dense
                outlined
                type="number"
                min="500"
                :label="$t('domains.agentSettings.verificationTruncate')"
                :hint="$t('domains.agentSettings.verificationTruncateHint')"
              />
              <q-input
                v-model.number="config.spirit.timeout_handler_db_timeout_seconds"
                dense
                outlined
                type="number"
                min="5"
                :label="$t('domains.agentSettings.timeoutHandlerDbTimeout')"
                :hint="$t('domains.agentSettings.timeoutHandlerDbTimeoutHint')"
              />
            </div>
          </div>
        </div>
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue';
const form = defineModel<Agent>('form', { required: true });
const config = defineModel<AgentRuntimeConfigForm>('config', { required: true });
import { useProMode } from '../../features/prefs/proMode';
import type { Agent } from '../../features/agents/types';
import { SPIRIT_AGENT_KEY } from '../../features/spirit/types';
import type { AgentRuntimeConfigForm } from '../../features/agents/agentRuntimeConfig';
import AgentChannelRefsSection from './AgentChannelRefsSection.vue';
import AgentSettingsPromptSection from './AgentSettingsPromptSection.vue';
import TaxonomyPicker from '../../components/agents/TaxonomyPicker.vue';
import type { PlatformResourceTreeNode } from '../../features/platform/types';
import AgentPlannerSection from '../../components/agents/AgentPlannerSection.vue';
import AgentRalphLoopSection from '../../components/agents/AgentRalphLoopSection.vue';
import AiRefineButton from '../../components/agents/AIRefineButton.vue';
import { refinePromptField } from '../../features/agents/aiRefine';
import type { PlannerFormState } from '../../features/agents/plannerConfig';
import type { RalphLoopFormState } from '../../features/agents/ralphLoopConfig';

const plannerForm = defineModel<PlannerFormState>('plannerForm', { required: true });
const ralphLoopForm = defineModel<RalphLoopFormState>('ralphLoopForm', { required: true });
const selectedProviderModelId = defineModel<string>('selectedProviderModelId', { default: '' });

withDefaults(
  defineProps<{
    agentId?: string;
    taxonomyTree?: PlatformResourceTreeNode[];
    promptModes?: { value: string; label: string; caption: string; tokens: string }[];
    statusOptions?: { label: string; value: string }[];
    filteredProviderModelOptions?: { label: string; value: string; caption?: string }[];
    loadingProviderModels?: boolean;
    orphanProviderModel?: boolean;
    disabledCatalogMatch?: boolean;
    checkingAgentModel?: boolean;
    agentModelCheckOk?: boolean | null;
    agentModelCheckMessage?: string;
  }>(),
  {
    agentId: '',
    taxonomyTree: () => [],
    promptModes: () => [],
    statusOptions: () => [],
    filteredProviderModelOptions: () => [],
    loadingProviderModels: false,
    orphanProviderModel: false,
    disabledCatalogMatch: false,
    checkingAgentModel: false,
    agentModelCheckOk: null,
    agentModelCheckMessage: '',
  },
);

const emit = defineEmits<{
  'copy-key': [];
  'open-permissions-tab': [];
  'open-memory-tab': [];
  'open-provider-manager': [];
  'filter-provider-models': [val: string, update: (fn: () => void) => void];
  'reset-provider-model-filter': [];
  'refine-error': [message: string];
}>();

const { pro: proMode } = useProMode();
const advancedRuntimeOpen = ref(proMode.value);
watch(proMode, (on) => {
  advancedRuntimeOpen.value = on;
});
</script>

<style scoped>
.settings-advanced-runtime__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--nt-space-3);
  width: 100%;
  padding: 0;
  background: transparent;
  border: 0;
  color: inherit;
  text-align: left;
  cursor: pointer;
}

.settings-advanced-runtime__head:focus-visible {
  outline: var(--focus-ring);
  outline-offset: 2px;
  border-radius: var(--nt-radius-s);
}

.settings-advanced-runtime__text {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: var(--nt-space-1) var(--nt-space-3);
  flex: 1;
  min-width: 0;
}

.settings-advanced-runtime__body {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-4);
  margin-top: var(--nt-space-4);
  padding-top: var(--nt-space-4);
  border-top: 1px solid var(--nt-border-1);
}

.settings-advanced-runtime__toggle {
  display: inline-flex;
  align-items: center;
  gap: var(--nt-space-1);
  flex: none;
  height: 28px;
  padding: 0 var(--nt-space-3);
  border: 1px solid var(--nt-border-1);
  border-radius: var(--nt-radius-s);
  background: var(--nt-tile-bg);
  color: var(--nt-text-2);
  font-size: var(--nt-fs-caption);
  font-weight: 500;
  transition:
    border-color var(--nt-transition),
    color var(--nt-transition),
    background var(--nt-transition);
}

.settings-advanced-runtime__head:hover .settings-advanced-runtime__toggle {
  border-color: var(--nt-accent-border);
  background: var(--nt-accent-soft);
  color: var(--nt-accent);
}

.model-status-pill {
  display: inline-flex;
  align-items: center;
  gap: var(--nt-space-1);
  height: 24px;
  padding: 0 var(--nt-space-2);
  border: 1px solid var(--nt-border-1);
  border-radius: var(--nt-radius-pill);
  font-size: var(--nt-fs-micro);
  font-weight: 600;
  white-space: nowrap;
}

.model-status-pill--ok {
  border-color: color-mix(in srgb, var(--nt-success) 38%, transparent);
  background: color-mix(in srgb, var(--nt-success) 12%, transparent);
  color: var(--nt-success);
}

.model-status-pill--bad {
  border-color: color-mix(in srgb, var(--nt-danger) 40%, transparent);
  background: color-mix(in srgb, var(--nt-danger) 12%, transparent);
  color: var(--nt-danger);
}
</style>
