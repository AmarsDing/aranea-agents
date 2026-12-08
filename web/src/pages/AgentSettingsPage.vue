<template>
  <q-page :class="['agent-settings', { 'agent-settings--files-fill': tab === 'files' }]">
    <q-card flat bordered :class="['settings-shell', { 'settings-shell--fill': tab === 'files' }]">
      <agent-settings-header
        :agent="form"
        :show-evolving="showEvolving"
        :favorite="form.is_favorite"
        :saving="saving"
        :dirty="dirty"
        @back="goBack"
        @change-avatar="avatarPickerOpen = true"
        @copy-key="copyKey"
        @open-prompt="promptDialog = true"
        @open-advanced="advancedDialog = true"
        @toggle-favorite="toggleFavorite"
        @save="saveAgent"
      />

      <q-banner v-if="loadError" rounded role="alert" class="bg-negative text-white q-ma-md">
        <template #avatar>
          <q-icon name="error" />
        </template>
        {{ loadError }}
        <template #action>
          <q-btn flat color="white" :label="t('agentSettings.retry')" @click="loadInitial" />
        </template>
      </q-banner>

      <template v-if="!loadError">
        <div class="as-layout">
          <!-- 分区导航：按业务分组（身份与大脑 / 能力 / 护栏 / 连接 / 成长），键与 ?tab= 深链一致 -->
          <nav class="as-nav" :aria-label="t('agentAssembly.navAria')">
            <button
              type="button"
              class="as-nav__b as-nav__b--overview"
              :class="{ 'as-nav__b--on': tab === 'overview' }"
              :aria-current="tab === 'overview' ? 'page' : undefined"
              @click="tab = 'overview'"
            >
              <q-icon name="dashboard" size="18px" class="as-nav__ic" aria-hidden="true" />
              <span class="as-nav__label">{{ t('agentAssembly.overview') }}</span>
            </button>
            <div class="as-nav__divider" aria-hidden="true" />
            <template v-for="g in NAV_GROUPS" :key="g.key">
              <div class="as-nav__g">{{ t(`agentAssembly.group.${g.key}`) }}</div>
              <button
                v-for="item in g.items"
                :key="item.tab"
                type="button"
                class="as-nav__b"
                :class="{ 'as-nav__b--on': tab === item.tab }"
                :aria-current="tab === item.tab ? 'page' : undefined"
                @click="tab = item.tab"
              >
                <q-icon :name="item.icon" size="18px" class="as-nav__ic" aria-hidden="true" />
                <span class="as-nav__label">{{ t(`agentSettings.tabs.${item.tab}`) }}</span>
                <span v-if="navMeta[item.tab]?.badge" class="as-nav__badge" :class="navMeta[item.tab]?.badgeClass">
                  {{ navMeta[item.tab]?.badge }}
                </span>
                <span
                  v-else-if="navMeta[item.tab]?.dot"
                  class="as-nav__dot"
                  :class="navMeta[item.tab]?.dotClass"
                  aria-hidden="true"
                />
              </button>
            </template>
          </nav>

          <q-tab-panels
            v-model="tab"
            animated
            keep-alive
            transition-prev="fade"
            transition-next="fade"
            :transition-duration="140"
            class="settings-panels as-panels"
          >
            <q-tab-panel name="overview">
              <agent-settings-overview
                :form="form"
                :config="config"
                :planner-form="plannerForm"
                :advanced="advancedState"
                :org-path="overviewOrgPath"
                :role-label="overviewRoleLabel"
                :file-count="files.length"
                :file-tokens="overviewFileTokens"
                :model-ok="agentModelCheckOk"
                :channel-name="overviewChannelName"
                @go="tab = $event"
              />
            </q-tab-panel>

            <q-tab-panel name="agent">
              <agent-settings-agent-tab
                v-model:planner-form="plannerForm"
                v-model:ralph-loop-form="ralphLoopForm"
                v-model:selected-provider-model-id="selectedProviderModelIDModel"
                v-model:form="form"
                v-model:config="config"
                :agent-id="agentId"
                :taxonomy-tree="taxonomyTree"
                :prompt-modes="promptModes"
                :status-options="statusOptions"
                :filtered-provider-model-options="filteredProviderModelOptions"
                :loading-provider-models="loadingProviderModels"
                :orphan-provider-model="orphanProviderModel"
                :disabled-catalog-match="disabledCatalogMatch"
                :checking-agent-model="checkingAgentModel"
                :agent-model-check-ok="agentModelCheckOk"
                :agent-model-check-message="agentModelCheckMessage"
                @copy-key="copyKey"
                @open-permissions-tab="tab = 'permissions'"
                @open-memory-tab="tab = 'memory'"
                @open-provider-manager="openProviderManager"
                @filter-provider-models="filterProviderModels"
                @reset-provider-model-filter="resetProviderModelFilter"
                @refine-error="onRefineError"
              />
            </q-tab-panel>

            <q-tab-panel name="files" class="settings-tab-panel-fill">
              <agent-files-panel
                v-model:active-file="activeFile"
                v-model:splitter="fileSplitter"
                :files="files"
                :file-token-by-name="fileTokenByName"
                :dirty="fileDirty"
                :agent-id="toValue(agentId)"
                :system-prompt-mode="form.system_prompt_mode"
                :available-optional-files="availableOptionalFiles"
                :refine-fn="refinePromptField"
                @update-file-body="updateFileBody"
                @confirm-reload="confirmFileReload"
                @save="saveAgent"
                @add-optional-file="addOptionalFile"
                @remove-file="confirmRemoveFile"
                @refine-error="onRefineError"
              />
            </q-tab-panel>

            <q-tab-panel name="skills">
              <agent-settings-skills-tab
                v-model:config="config"
                :agent-id="toValue(agentId)"
                :skill-slug-options="skillSlugOptions"
                :loading-skill-slugs="loadingSkillSlugs"
                :skill-tag-options="skillTagOptions"
                :loading-skill-tags="loadingSkillTags"
                :code-executor-capabilities="codeExecutorCapabilities"
                :tool-profile-options="toolProfileOptions"
                :tool-select-options="toolSelectOptions"
                :loading-catalog-tools="loadingCatalogTools"
                :tool-conflicts="toolConflicts"
                @load-skill-slugs="loadSkillSlugOptions"
                @reset-skill-defaults="confirmResetSkillDefaults"
              />
            </q-tab-panel>

            <q-tab-panel name="memory">
              <agent-settings-memory-tab
                v-model:config="config"
                :truncate-strategy-options="truncateStrategyOptions"
                :snapshot-mode-options="snapshotModeOptions"
                :memory-scope-options="memoryScopeOptions"
                :pii-policy-options="piiPolicyOptions"
                @open-evolution-tab="tab = 'evolution'"
              />
            </q-tab-panel>

            <q-tab-panel name="permissions">
              <div class="settings-grid settings-grid--wide">
                <agent-usage-quota-panel v-if="form.id" :agent-id="form.id" />
                <q-banner v-else rounded class="settings-placeholder-banner">{{
                  t('agentSettings.quotaNeedAgent')
                }}</q-banner>
              </div>
            </q-tab-panel>

            <q-tab-panel name="hooks">
              <div class="settings-grid settings-grid--wide">
                <section class="settings-section">
                  <agent-hooks-panel
                    :agent-id="agentId"
                    :agent-key="form.agent_key"
                    :tool-options="toolSelectOptions"
                    :loading-tool-options="loadingCatalogTools"
                  />
                </section>
              </div>
            </q-tab-panel>

            <q-tab-panel name="a2a">
              <agent-settings-a2-a-tab
                v-if="form.agent_kind === 'a2a_proxy'"
                :agent-id="agentId"
                :a2a-proxy="form.a2a_proxy_config"
                @saved="reloadAgent"
              />
              <agent-settings-a2-a-endpoint-tab v-else :agent-id="agentId" />
            </q-tab-panel>

            <q-tab-panel name="evolution">
              <agent-evolution-panel
                v-model:evolution="config.evolution"
                v-model:evolution-settings="config.evolutionSettings"
                v-model:guardrails="config.evolution_guardrails"
                v-model:eval-auto="config.evaluation"
                :agent-id="agentId"
                :eval-dataset-options="evalDatasetOptions"
                :loading-eval-datasets="loadingEvalDatasets"
                @load-eval-datasets="loadEvalDatasetOptions"
                @files-changed="reloadAgent"
              />
            </q-tab-panel>

            <q-tab-panel name="learning">
              <agent-learning-loop-panel :agent-id="agentId" />
            </q-tab-panel>
          </q-tab-panels>
        </div>
      </template>
      <q-inner-loading :showing="pageLoading" />
    </q-card>

    <agent-prompt-preview-dialog
      v-model:open="promptDialog"
      v-model:mode="previewMode"
      :modes="promptModes"
      :instruction-text="promptInstructionText"
      :static-tokens="promptStaticTokens"
      :runtime-tokens="promptRuntimeTokens"
      :sections="promptPreviewSections"
    />

    <agent-advanced-dialog
      v-model:open="advancedDialog"
      :saving="saving"
      :channel-options="advancedChannelOptions"
      :loading-channels="loadingAdvancedChannels"
      :channel-id="advancedState.channel_id"
      :chat-id-input="advancedState.chat_id"
      :workspace-input="advancedState.workspace"
      :reasoning-mode-input="advancedState.reasoning_mode"
      :reasoning-level-input="advancedState.reasoning_level"
      :compaction-enabled-input="advancedState.context_compaction_enabled"
      :session-summary-enabled-input="advancedState.session_summary_enabled"
      @save="onAdvancedSave"
    />
    <agent-avatar-picker v-model="form.icon" v-model:open="avatarPickerOpen" />
  </q-page>
</template>

<script setup lang="ts">
import { computed, toValue, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import AgentAvatarPicker from '../components/avatar/AgentAvatarPicker.vue';
import AgentEvolutionPanel from '../components/agents/AgentEvolutionPanel.vue';
import AgentLearningLoopPanel from '../components/agents/AgentLearningLoopPanel.vue';
import AgentFilesPanel from '../components/agents/AgentFilesPanel.vue';
import { refinePromptField } from '../features/agents/aiRefine';
import AgentSettingsHeader from '../components/agents/AgentSettingsHeader.vue';
import AgentAdvancedDialog from '../components/agents/AgentAdvancedDialog.vue';
import AgentHooksPanel from '../components/agents/AgentHooksPanel.vue';
import AgentPromptPreviewDialog from '../components/agents/AgentPromptPreviewDialog.vue';
import AgentSettingsAgentTab from './agent-settings/AgentSettingsAgentTab.vue';
import AgentSettingsMemoryTab from './agent-settings/AgentSettingsMemoryTab.vue';
import AgentSettingsSkillsTab from './agent-settings/AgentSettingsSkillsTab.vue';
import AgentSettingsOverview from './agent-settings/AgentSettingsOverview.vue';
import AgentSettingsA2ATab from '../components/agents/AgentSettingsA2ATab.vue';
import AgentSettingsA2AEndpointTab from '../components/agents/AgentSettingsA2AEndpointTab.vue';
import AgentUsageQuotaPanel from '../components/agents/AgentUsageQuotaPanel.vue';
import { useAgentSettingsPage } from '../features/agents/useAgentSettingsPage';

const { t } = useI18n();

const {
  tab,
  form,
  config,
  plannerForm,
  ralphLoopForm,
  saving,
  router,
  taxonomyTree,
  avatarPickerOpen,
  promptDialog,
  advancedDialog,
  loadError,
  pageLoading,
  toggleFavorite,
  reloadAgent,
  loadInitial,
  saveAgent,
  confirmFileReload,
  promptModes,
  statusOptions,
  copyKey,
  selectedProviderModelIDModel,
  filteredProviderModelOptions,
  loadingProviderModels,
  orphanProviderModel,
  disabledCatalogMatch,
  checkingAgentModel,
  agentModelCheckOk,
  agentModelCheckMessage,
  openProviderManager,
  filterProviderModels,
  resetProviderModelFilter,
  toolProfileOptions,
  toolSelectOptions,
  loadingCatalogTools,
  toolConflicts,
  agentId,
  availableOptionalFiles,
  addOptionalFile,
  confirmRemoveFile,
  onRefineError,
  activeFile,
  fileSplitter,
  files,
  fileDirty,
  updateFileBody,
  truncateStrategyOptions,
  snapshotModeOptions,
  memoryScopeOptions,
  piiPolicyOptions,
  loadSkillSlugOptions,
  confirmResetSkillDefaults,
  loadingSkillSlugs,
  skillSlugOptions,
  loadingSkillTags,
  skillTagOptions,
  codeExecutorCapabilities,
  showEvolving,
  fileTokenByName,
  tokenEstimateFor,
  previewMode,
  promptPreview,
  advancedState,
  onAdvancedSave,
  advancedChannelOptions,
  loadingAdvancedChannels,
  evalDatasetOptions,
  loadingEvalDatasets,
  loadEvalDatasetOptions,
  dirty,
  overviewOrgPath,
  overviewRoleLabel,
  overviewFileTokens,
  overviewChannelName,
} = useAgentSettingsPage();

const NAV_GROUPS = [
  {
    key: 'identity',
    items: [
      { tab: 'agent', icon: 'badge' },
      { tab: 'files', icon: 'description' },
    ],
  },
  {
    key: 'ability',
    items: [
      { tab: 'skills', icon: 'build' },
      { tab: 'memory', icon: 'psychology' },
    ],
  },
  {
    key: 'guard',
    items: [
      { tab: 'permissions', icon: 'savings' },
      { tab: 'hooks', icon: 'webhook' },
    ],
  },
  { key: 'reach', items: [{ tab: 'a2a', icon: 'hub' }] },
  {
    key: 'growth',
    items: [
      { tab: 'evolution', icon: 'auto_awesome' },
      { tab: 'learning', icon: 'school' },
    ],
  },
] as const;

type NavItemMeta = {
  badge?: string;
  badgeClass?: string;
  dot?: boolean;
  dotClass?: string;
};

const navMeta = computed<Record<string, NavItemMeta>>(() => {
  const pending = form.pending_evolution_count ?? 0;
  const meta: Record<string, NavItemMeta> = {
    skills: {
      dot: true,
      dotClass: config.tools.enabled ? 'as-nav__dot--on' : 'as-nav__dot--off',
    },
    memory: {
      dot: true,
      dotClass: config.memory.enabled ? 'as-nav__dot--on' : 'as-nav__dot--off',
    },
  };
  if (files.length > 0) {
    meta.files = { badge: String(files.length) };
  }
  if (form.agent_kind === 'a2a_proxy') {
    meta.a2a = { badge: t('agentAssembly.navProxyBadge'), badgeClass: 'as-nav__badge--accent' };
  }
  if (pending > 0) {
    meta.evolution = { badge: String(pending), badgeClass: 'as-nav__badge--warn' };
  }
  return meta;
});

/** Return to the previous page (e.g. chat); fall back to agents list. */
function goBack() {
  if (window.history.length > 1) {
    router.back();
  } else {
    router.push({ name: 'agents' });
  }
}

// 切换左侧分区时，若当前页面已向下滚动过深，回到顶部避免落在新分区中部。
watch(tab, () => {
  if (typeof window !== 'undefined' && window.scrollY > 120) {
    window.scrollTo({ top: 0, behavior: 'auto' });
  }
});

const promptInstructionText = computed(() => {
  const p = toValue(promptPreview);
  const instruction = String(p.instruction ?? '').trim();
  if (instruction) return instruction;
  const summary = String(p.summary ?? '').trim();
  return summary || '（当前模式下无 System Prompt 内容）';
});

const promptStaticTokens = computed(() => {
  const p = toValue(promptPreview);
  if (p.static_total_tokens > 0) return p.static_total_tokens;
  return tokenEstimateFor(promptInstructionText.value);
});

const promptRuntimeTokens = computed(() => {
  const p = toValue(promptPreview);
  if (p.runtime_overlay_est_tokens > 0) return p.runtime_overlay_est_tokens;
  return p.sections
    .filter((row) => row.source === 'runtime' && row.est_tokens > 0)
    .reduce((sum, row) => sum + row.est_tokens, 0);
});

const promptPreviewSections = computed(() => toValue(promptPreview).sections);
</script>
