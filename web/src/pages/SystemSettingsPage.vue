<template>
  <q-page class="app-standard-page system-settings-page">
    <div class="app-page-shell">
      <div class="sys-settings-shell">
        <!-- 吸顶单行页签 + 内联操作栏（AGENTS.md §6 第 19 条） -->
        <header class="sys-settings-bar">
          <div class="sys-tabs" role="tablist">
            <button
              v-for="tab in tabs"
              :key="tab.name"
              type="button"
              role="tab"
              class="sys-tab"
              :class="{ 'is-active': settingsTab === tab.name }"
              :aria-selected="settingsTab === tab.name"
              @click="selectTab(tab.name)"
            >
              <q-icon :name="tab.icon" size="16px" aria-hidden="true" />
              <span>{{ tab.label }}</span>
            </button>
          </div>

          <div v-if="isFormTab" class="sys-bar-actions">
            <span v-if="isDirty" class="sys-dirty-pill">
              <span class="sys-dirty-pill__dot" />
              {{ t('settingsPage.unsavedChanges') }}
            </span>
            <span v-else-if="lastSavedLabel" class="sys-meta-time sys-mono">
              {{ lastSavedLabel }}
            </span>

            <q-btn
              flat
              dense
              round
              icon="refresh"
              :loading="loading"
              :aria-label="t('settingsPage.reload')"
              @click="load"
            >
              <q-tooltip>{{ t('settingsPage.reload') }}</q-tooltip>
            </q-btn>

            <q-btn
              color="primary"
              unelevated
              dense
              no-caps
              icon="save"
              :class="{ 'sys-save-btn--dirty': isDirty }"
              :loading="saving"
              :label="t('settingsPage.save')"
              @click="handleSave"
            />
          </div>
        </header>

        <q-tab-panels v-model="settingsTab" animated keep-alive class="sys-tab-panels">
          <!-- Tab 1: 常规 -->
          <q-tab-panel name="general" class="sys-tab-panel">
            <q-banner v-if="error" rounded dense class="sys-error-banner q-mb-md" role="alert">
              <template #avatar>
                <q-icon name="error_outline" size="18px" />
              </template>
              {{ error }}
            </q-banner>

            <q-form ref="generalFormRef" class="sys-bento-grid" @submit.prevent="handleSave">
              <!-- Row 1: 路径（通栏 2 列） -->
              <section class="sys-card sys-span-full">
                <header class="sys-card__head">
                  <div class="sys-card__title-group">
                    <q-icon name="folder_open" size="18px" class="sys-card__icon" aria-hidden="true" />
                    <h2 class="sys-card__title">{{ t('settingsPage.pathsTitle') }}</h2>
                    <button type="button" class="app-hint-btn" :aria-label="t('settingsPage.helpAria')">
                      <q-icon name="error_outline" size="15px" aria-hidden="true" />
                      <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="360px">
                        {{ t('settingsPage.rootDirHint') }}
                      </q-tooltip>
                    </button>
                  </div>
                </header>
                <div class="sys-card__body">
                  <div class="sys-form-2col">
                    <q-input
                      v-model="rootDir"
                      class="app-glass-control sys-mono-input"
                      :label="t('settingsPage.rootDir')"
                      outlined
                      dense
                      hide-bottom-space
                    />
                    <q-input
                      v-model="workDir"
                      class="app-glass-control sys-mono-input"
                      :label="t('settingsPage.workDir')"
                      outlined
                      dense
                      hide-bottom-space
                    >
                      <template #append>
                        <button type="button" class="app-hint-btn" :aria-label="t('settingsPage.helpAria')">
                          <q-icon name="error_outline" size="15px" aria-hidden="true" />
                          <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="320px">
                            {{ t('settingsPage.workDirHint') }}
                          </q-tooltip>
                        </button>
                      </template>
                    </q-input>
                  </div>
                </div>
              </section>

              <!-- Row 2: A2A 公开端点 | 全平台月预算（对称双列） -->
              <section class="sys-card">
                <header class="sys-card__head">
                  <div class="sys-card__title-group">
                    <q-icon name="link" size="18px" class="sys-card__icon" aria-hidden="true" />
                    <h2 class="sys-card__title">{{ t('settingsPage.a2aPublicBaseTitle') }}</h2>
                    <button type="button" class="app-hint-btn" :aria-label="t('settingsPage.helpAria')">
                      <q-icon name="error_outline" size="15px" aria-hidden="true" />
                      <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="360px">
                        {{ t('settingsPage.a2aPublicBaseHint') }}
                      </q-tooltip>
                    </button>
                  </div>
                </header>
                <div class="sys-card__body">
                  <q-input
                    v-model.trim="a2aPublicBaseUrl"
                    class="app-glass-control sys-mono-input"
                    :label="t('settingsPage.a2aPublicBaseUrl')"
                    placeholder="https://example.com"
                    outlined
                    dense
                    hide-bottom-space
                  />
                  <div class="sys-kv-pill">
                    <q-icon name="bolt" size="14px" />
                    <span class="sys-mono">{{ effectiveA2AHint }}</span>
                  </div>
                </div>
              </section>

              <section class="sys-card">
                <header class="sys-card__head">
                  <div class="sys-card__title-group">
                    <q-icon name="account_balance_wallet" size="18px" class="sys-card__icon" aria-hidden="true" />
                    <h2 class="sys-card__title">{{ t('settingsPage.globalQuotaTitle') }}</h2>
                    <button type="button" class="app-hint-btn" :aria-label="t('settingsPage.helpAria')">
                      <q-icon name="error_outline" size="15px" aria-hidden="true" />
                      <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="360px">
                        {{ t('settingsPage.globalQuotaHint') }}
                      </q-tooltip>
                    </button>
                  </div>
                  <span class="app-stat-chip sys-mono">{{ t('settingsPage.globalQuotaZeroHint') }}</span>
                </header>
                <div class="sys-card__body">
                  <q-input
                    v-model.number="globalMonthlyUsd"
                    class="app-glass-control"
                    :label="t('settingsPage.globalQuotaUsd')"
                    outlined
                    dense
                    hide-bottom-space
                    type="number"
                    min="0"
                    max="1000000"
                    step="0.01"
                    prefix="$"
                    suffix="USD / mo"
                    :rules="[
                      (v) =>
                        v === null ||
                        v === '' ||
                        (Number.isFinite(Number(v)) && Number(v) >= 0 && Number(v) <= 1000000) ||
                        t('settingsPage.globalQuotaInvalid'),
                    ]"
                  />
                </div>
              </section>

              <!-- Row 3: 凭据加密密钥 | MCP AdHoc HTTP（对称紧凑双列） -->
              <section class="sys-card sys-card--inline">
                <div class="sys-card__title-group">
                  <q-icon name="vpn_key" size="18px" class="sys-card__icon" aria-hidden="true" />
                  <h2 class="sys-card__title">{{ t('settingsPage.credentialKeyTitle') }}</h2>
                  <button type="button" class="app-hint-btn" :aria-label="t('settingsPage.helpAria')">
                    <q-icon name="error_outline" size="15px" aria-hidden="true" />
                    <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="360px">
                      {{ t('settingsPage.credentialKeyHint') }}
                    </q-tooltip>
                  </button>
                </div>
                <div class="sys-inline-control">
                  <AppStatusChip
                    :status="credentialKeyConfigured ? 'configured' : 'unconfigured'"
                    :tooltip="
                      credentialKeyConfigured
                        ? t('settingsPage.credentialKeyConfigured')
                        : t('settingsPage.credentialKeyPending')
                    "
                  />
                </div>
              </section>

              <section class="sys-card sys-card--inline">
                <div class="sys-card__title-group">
                  <q-icon name="hub" size="18px" class="sys-card__icon" aria-hidden="true" />
                  <h2 class="sys-card__title">{{ t('settingsPage.mcpAdhocTitle') }}</h2>
                  <button type="button" class="app-hint-btn" :aria-label="t('settingsPage.helpAria')">
                    <q-icon name="error_outline" size="15px" aria-hidden="true" />
                    <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="380px">
                      {{ t('settingsPage.mcpAdhocHint') }}
                    </q-tooltip>
                  </button>
                </div>
                <div class="sys-inline-control">
                  <q-toggle v-model="mcpAllowAdhocHttp" dense :aria-label="t('settingsPage.mcpAdhocToggle')" />
                  <AppStatusChip :status="mcpAllowAdhocHttp ? 'enabled' : 'disabled'" />
                </div>
              </section>

              <!-- Row 4: Web 研究（通栏，标题栏右对齐状态 + 测试连接） -->
              <section class="sys-card sys-span-full">
                <header class="sys-card__head">
                  <div class="sys-card__title-group">
                    <q-icon name="travel_explore" size="18px" class="sys-card__icon" aria-hidden="true" />
                    <h2 class="sys-card__title">{{ t('settingsPage.webResearchTitle') }}</h2>
                    <button type="button" class="app-hint-btn" :aria-label="t('settingsPage.helpAria')">
                      <q-icon name="error_outline" size="15px" aria-hidden="true" />
                      <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="380px">
                        {{ t('settingsPage.webResearchHint') }}
                      </q-tooltip>
                    </button>
                  </div>
                  <div class="sys-card__actions">
                    <AppStatusChip :status="webResearchConfigured ? 'configured' : 'unconfigured'" />
                    <q-btn
                      outline
                      dense
                      no-caps
                      color="primary"
                      icon="science"
                      :label="t('settingsPage.webResearch.testConnection')"
                      :loading="webResearchTesting"
                      :disable="webResearchTesting"
                      @click="testWebResearchConnection"
                    />
                  </div>
                </header>
                <div class="sys-card__body">
                  <web-research-fields
                    v-model:form="webResearchForm"
                    :configured="webResearchConfigured"
                    :has-api-key="webResearchHasApiKey"
                    :testing="webResearchTesting"
                    @test="testWebResearchConnection"
                  />
                </div>
              </section>

              <!-- Row 5: Knowledge Embedder 默认（通栏） -->
              <section class="sys-card sys-span-full">
                <header class="sys-card__head">
                  <div class="sys-card__title-group">
                    <q-icon name="model_training" size="18px" class="sys-card__icon" aria-hidden="true" />
                    <h2 class="sys-card__title">{{ t('settingsPage.knowledgeEmbedTitle') }}</h2>
                    <button type="button" class="app-hint-btn" :aria-label="t('settingsPage.helpAria')">
                      <q-icon name="error_outline" size="15px" aria-hidden="true" />
                      <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="380px">
                        {{ t('settingsPage.knowledgeEmbedHint') }}
                      </q-tooltip>
                    </button>
                  </div>
                  <AppStatusChip :status="knowledgeEmbedConfigured ? 'configured' : 'unconfigured'" />
                </header>
                <div class="sys-card__body">
                  <knowledge-embedder-fields
                    v-model:form="knowledgeEmbedForm"
                    :configured="knowledgeEmbedConfigured"
                    :has-api-key="knowledgeEmbedHasApiKey"
                  />
                </div>
              </section>

              <!-- Row 6: 评估 LLM | 默认 Refine LLM（对称双列） -->
              <section class="sys-card">
                <header class="sys-card__head">
                  <div class="sys-card__title-group">
                    <q-icon name="rate_review" size="18px" class="sys-card__icon" aria-hidden="true" />
                    <h2 class="sys-card__title">{{ t('settingsPage.evalLLM.title') }}</h2>
                    <button type="button" class="app-hint-btn" :aria-label="t('settingsPage.helpAria')">
                      <q-icon name="error_outline" size="15px" aria-hidden="true" />
                      <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="360px">
                        {{ t('settingsPage.evalLLM.hint') }}
                      </q-tooltip>
                    </button>
                  </div>
                  <AppStatusChip :status="evalLLMConfigured ? 'configured' : 'unconfigured'" />
                </header>
                <div class="sys-card__body">
                  <div class="sys-form-2col">
                    <q-input
                      v-model="evalLLMForm.simProvider"
                      class="app-glass-control sys-mono-input"
                      :label="t('settingsPage.evalLLM.simProvider')"
                      outlined
                      dense
                      hide-bottom-space
                    />
                    <q-input
                      v-model="evalLLMForm.simModel"
                      class="app-glass-control sys-mono-input"
                      :label="t('settingsPage.evalLLM.simModel')"
                      outlined
                      dense
                      hide-bottom-space
                    />
                    <q-input
                      v-model="evalLLMForm.judgeProvider"
                      class="app-glass-control sys-mono-input"
                      :label="t('settingsPage.evalLLM.judgeProvider')"
                      outlined
                      dense
                      hide-bottom-space
                    />
                    <q-input
                      v-model="evalLLMForm.judgeModel"
                      class="app-glass-control sys-mono-input"
                      :label="t('settingsPage.evalLLM.judgeModel')"
                      outlined
                      dense
                      hide-bottom-space
                    />
                  </div>
                </div>
              </section>

              <section class="sys-card">
                <header class="sys-card__head">
                  <div class="sys-card__title-group">
                    <q-icon name="auto_fix_high" size="18px" class="sys-card__icon" aria-hidden="true" />
                    <h2 class="sys-card__title">{{ t('settingsPage.refineLLM.title') }}</h2>
                    <button type="button" class="app-hint-btn" :aria-label="t('settingsPage.helpAria')">
                      <q-icon name="error_outline" size="15px" aria-hidden="true" />
                      <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="360px">
                        {{ t('settingsPage.refineLLM.hint') }}
                      </q-tooltip>
                    </button>
                  </div>
                  <AppStatusChip :status="refineLLMConfigured ? 'configured' : 'unconfigured'" />
                </header>
                <div class="sys-card__body">
                  <div class="sys-form-2col">
                    <q-input
                      v-model="refineLLMForm.provider"
                      class="app-glass-control sys-mono-input"
                      :label="t('settingsPage.refineLLM.provider')"
                      outlined
                      dense
                      hide-bottom-space
                    />
                    <q-input
                      v-model="refineLLMForm.model"
                      class="app-glass-control sys-mono-input"
                      :label="t('settingsPage.refineLLM.model')"
                      outlined
                      dense
                      hide-bottom-space
                    />
                    <q-input
                      v-model="refineLLMForm.baseUrl"
                      class="app-glass-control sys-mono-input"
                      :label="t('settingsPage.refineLLM.baseUrl')"
                      outlined
                      dense
                      hide-bottom-space
                    />
                    <q-input
                      v-model="refineLLMForm.apiKey"
                      class="app-glass-control sys-mono-input"
                      :label="t('settingsPage.refineLLM.apiKey')"
                      :type="showRefineKey ? 'text' : 'password'"
                      :placeholder="
                        refineLLMHasApiKey
                          ? t('settingsPage.refineLLM.apiKeyPlaceholderSet')
                          : t('settingsPage.refineLLM.apiKeyPlaceholderEmpty')
                      "
                      outlined
                      dense
                      hide-bottom-space
                    >
                      <template #append>
                        <q-btn
                          flat
                          dense
                          round
                          size="sm"
                          :icon="showRefineKey ? 'visibility_off' : 'visibility'"
                          @click="showRefineKey = !showRefineKey"
                        />
                      </template>
                    </q-input>
                  </div>
                </div>
              </section>

              <!-- Row 7: 附带生态（通栏） -->
              <section class="sys-card sys-span-full">
                <header class="sys-card__head">
                  <div class="sys-card__title-group">
                    <q-icon name="park" size="18px" class="sys-card__icon" aria-hidden="true" />
                    <h2 class="sys-card__title">{{ t('settingsPage.ecosystemTitle') }}</h2>
                    <button type="button" class="app-hint-btn" :aria-label="t('settingsPage.helpAria')">
                      <q-icon name="error_outline" size="15px" aria-hidden="true" />
                      <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="340px">
                        {{ t('settingsPage.ecosystemHint') }}
                      </q-tooltip>
                    </button>
                  </div>
                  <q-btn
                    v-if="unloadedIndustries.length > 0"
                    outline
                    dense
                    no-caps
                    color="primary"
                    icon="download"
                    :label="t('settingsPage.ecosystemLoadAll')"
                    :loading="ecosystemActionLoading === '__all__'"
                    @click="handleLoadAll"
                  />
                </header>
                <div class="sys-card__body">
                  <div v-if="ecosystemLoading" class="sys-diag-loading">
                    <q-spinner-dots color="primary" size="24px" />
                    <span>{{ t('settingsPage.ecosystemLoading') }}</span>
                  </div>

                  <div v-else-if="ecosystemEntries.length > 0" class="ecosystem-industry-list">
                    <div v-for="[industry, info] in ecosystemEntries" :key="industry" class="ecosystem-industry-row">
                      <div class="ecosystem-industry-row__label">
                        <span class="sys-eco-name">{{ industry }}</span>
                        <AppStatusChip :status="info.loaded ? 'configured' : 'unconfigured'" />
                      </div>
                      <div v-if="info.loaded" class="ecosystem-industry-row__stats sys-mono">
                        <span>Agent: {{ info.agents ?? 0 }}</span>
                        <span>Team: {{ info.teams ?? 0 }}</span>
                        <span>
                          {{ t('settingsPage.ecosystemTaxonomyNodes') }}:
                          {{ info.org_nodes ?? info.taxonomy_nodes ?? 0 }}
                        </span>
                      </div>
                      <div class="ecosystem-industry-row__action">
                        <q-btn
                          v-if="!info.loaded"
                          flat
                          dense
                          no-caps
                          color="primary"
                          icon="download"
                          :label="t('settingsPage.ecosystemLoad')"
                          :loading="ecosystemActionLoading === industry"
                          @click="handleLoadIndustry(industry)"
                        />
                        <q-btn
                          v-else
                          flat
                          dense
                          no-caps
                          color="negative"
                          icon="delete_outline"
                          :label="t('settingsPage.ecosystemUnload')"
                          :loading="ecosystemActionLoading === industry"
                          @click="confirmUnloadIndustry(industry, info)"
                        />
                      </div>
                    </div>
                  </div>

                  <div v-else class="sys-empty-line">
                    <q-icon name="info_outline" size="16px" />
                    <span>{{ t('settingsPage.ecosystemEmpty') }}</span>
                  </div>
                </div>
              </section>
            </q-form>
          </q-tab-panel>

          <!-- Tab 2: 语音服务 -->
          <q-tab-panel name="speech" class="sys-tab-panel">
            <q-banner v-if="error" rounded dense class="sys-error-banner q-mb-md" role="alert">
              <template #avatar>
                <q-icon name="error_outline" size="18px" />
              </template>
              {{ error }}
            </q-banner>

            <q-form ref="speechFormRef" @submit.prevent="handleSave">
              <speech-service-fields
                v-model:form="speechForm"
                :asr-configured="speechAsrConfigured"
                :asr-has-api-key="speechAsrHasApiKey"
                :tts-configured="speechTtsConfigured"
                :tts-has-api-key="speechTtsHasApiKey"
              />
            </q-form>
          </q-tab-panel>

          <!-- Tab 3: 模型目录 -->
          <q-tab-panel name="catalog" class="sys-tab-panel">
            <SystemSettingsCatalogTab />
          </q-tab-panel>

          <!-- Tab 4: 运行时体检 -->
          <q-tab-panel name="diagnostics" class="sys-tab-panel">
            <RuntimeDiagnosticsPanel />
          </q-tab-panel>

          <!-- Tab 5: 告警规则 -->
          <q-tab-panel v-if="canManageAlerts" name="alerts" class="sys-tab-panel">
            <AlertRulesSettingsPanel v-if="alertsTabActivated" />
          </q-tab-panel>
        </q-tab-panels>
      </div>
    </div>

    <AppDialog v-model="unloadDialogVisible" persistent size="sm" :title="t('settingsPage.unloadConfirmTitle')">
      <p>{{ t('settingsPage.unloadConfirmHint', { industry: unloadTargetIndustry }) }}</p>
      <ul class="q-pl-md q-mt-sm">
        <li>{{ t('settingsPage.unloadConfirmAgents', { count: unloadTargetInfo?.agents ?? 0 }) }}</li>
        <li>{{ t('settingsPage.unloadConfirmTeams', { count: unloadTargetInfo?.teams ?? 0 }) }}</li>
        <li>
          {{
            t('settingsPage.unloadConfirmTaxonomyNodes', {
              count: unloadTargetInfo?.org_nodes ?? unloadTargetInfo?.taxonomy_nodes ?? 0,
            })
          }}
        </li>
      </ul>
      <q-banner dense rounded class="settings-warning-banner q-mt-md">
        {{ t('settingsPage.unloadConfirmWarning') }}
      </q-banner>
      <template #actions>
        <q-btn flat no-caps :label="t('common.cancel')" @click="unloadDialogVisible = false" />
        <q-btn
          unelevated
          no-caps
          color="negative"
          :label="t('settingsPage.unloadConfirmAction')"
          :loading="ecosystemActionLoading === unloadTargetIndustry"
          @click="handleUnloadConfirmed"
        />
      </template>
    </AppDialog>
  </q-page>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import type { QForm } from 'quasar';
import AppDialog from '../components/common/AppDialog.vue';
import KnowledgeEmbedderFields from '../components/knowledge/KnowledgeEmbedderFields.vue';
import AppStatusChip from '../components/common/AppStatusChip.vue';
import WebResearchFields from '../components/settings/WebResearchFields.vue';
import SpeechServiceFields from '../components/settings/SpeechServiceFields.vue';
import SystemSettingsCatalogTab from './SystemSettingsCatalogTab.vue';
import RuntimeDiagnosticsPanel from '../components/settings/RuntimeDiagnosticsPanel.vue';
import AlertRulesSettingsPanel from '../components/settings/AlertRulesSettingsPanel.vue';
import { useSystemSettingsPage } from '../features/system-settings/useSystemSettingsPage';
import { useEcosystemPreset } from '../features/system-settings/useEcosystemPreset';
import { useNavStore } from '../stores/nav';

type SettingsTabName = 'general' | 'speech' | 'catalog' | 'diagnostics' | 'alerts';
const VALID_TABS: readonly SettingsTabName[] = ['general', 'speech', 'catalog', 'diagnostics', 'alerts'];

const route = useRoute();
const router = useRouter();
const navStore = useNavStore();

const canManageAlerts = computed(() => navStore.isPathVisible('/monitor/logs'));

function parseTabQuery(raw: unknown): SettingsTabName {
  const val = String(Array.isArray(raw) ? (raw[0] ?? '') : (raw ?? ''))
    .trim()
    .toLowerCase() as SettingsTabName;
  if (VALID_TABS.includes(val)) {
    if (val === 'alerts' && !canManageAlerts.value) return 'general';
    return val;
  }
  return 'general';
}

const settingsTab = ref<SettingsTabName>(parseTabQuery(route.query.tab));
const alertsTabActivated = ref(settingsTab.value === 'alerts');
const generalFormRef = ref<QForm | null>(null);
const speechFormRef = ref<QForm | null>(null);
const showRefineKey = ref(false);

watch(
  () => route.query.tab,
  (tab) => {
    const next = parseTabQuery(tab);
    if (next !== settingsTab.value) settingsTab.value = next;
  },
);

watch(
  settingsTab,
  (tab) => {
    if (tab === 'alerts') alertsTabActivated.value = true;
  },
  { immediate: true },
);

watch(canManageAlerts, (allowed) => {
  if (!allowed && settingsTab.value === 'alerts') {
    selectTab('general');
  }
});

function selectTab(name: SettingsTabName) {
  settingsTab.value = name;
  const current = String(route.query.tab ?? '');
  const desired = name === 'general' ? '' : name;
  if (current === desired) return;
  const nextQuery = { ...route.query };
  if (desired) {
    nextQuery.tab = desired;
  } else {
    delete nextQuery.tab;
  }
  void router.replace({ query: nextQuery });
}

const {
  t,
  rootDir,
  workDir,
  a2aPublicBaseUrl,
  effectiveA2AHint,
  globalMonthlyUsd,
  mcpAllowAdhocHttp,
  credentialKeyConfigured,
  knowledgeEmbedForm,
  evalLLMForm,
  webResearchForm,
  speechForm,
  speechAsrConfigured,
  speechAsrHasApiKey,
  speechTtsConfigured,
  speechTtsHasApiKey,
  knowledgeEmbedConfigured,
  webResearchConfigured,
  webResearchHasApiKey,
  webResearchTesting,
  knowledgeEmbedHasApiKey,
  evalLLMConfigured,
  refineLLMForm,
  refineLLMConfigured,
  refineLLMHasApiKey,
  lastSavedLabel,
  isDirty,
  loading,
  saving,
  error,
  load,
  testWebResearchConnection,
  save,
} = useSystemSettingsPage();

const tabs = computed<{ name: SettingsTabName; label: string; icon: string }[]>(() => {
  const list: { name: SettingsTabName; label: string; icon: string }[] = [
    { name: 'general', label: t('settingsPage.tabGeneral'), icon: 'tune' },
    { name: 'speech', label: t('settingsPage.tabSpeech'), icon: 'record_voice_over' },
    { name: 'catalog', label: t('settingsPage.tabCatalog'), icon: 'dns' },
    { name: 'diagnostics', label: t('settingsPage.tabDiagnostics'), icon: 'health_and_safety' },
  ];
  if (canManageAlerts.value) {
    list.push({ name: 'alerts', label: t('settingsPage.tabAlerts'), icon: 'notifications_active' });
  }
  return list;
});

const isFormTab = computed(() => settingsTab.value === 'general' || settingsTab.value === 'speech');

async function handleSave() {
  const formRef = settingsTab.value === 'speech' ? speechFormRef.value : generalFormRef.value;
  await save(() => (formRef ? formRef.validate() : true));
}

const {
  ecosystemLoading,
  ecosystemActionLoading,
  unloadDialogVisible,
  unloadTargetIndustry,
  unloadTargetInfo,
  ecosystemEntries,
  unloadedIndustries,
  handleLoadIndustry,
  handleLoadAll,
  confirmUnloadIndustry,
  handleUnloadConfirmed,
} = useEcosystemPreset();
</script>
