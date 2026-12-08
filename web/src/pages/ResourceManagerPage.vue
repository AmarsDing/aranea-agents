<template>
  <!-- Harness › 连接 › 模型：Agent 引用却没登记的模型 → 关键数 → 筛选 → 模型卡 / 表 + 检视面板 -->
  <q-page :class="['app-standard-page cap-page resource-manager-page', { 'is-dark': isDark }]">
    <p v-if="credentialEncryptionAvailable === false" class="cap-note">
      <q-icon name="lock_open" size="16px" />
      <span class="cap-note__body">{{ t('resourceManager.credentialWarning') }}</span>
    </p>

    <AppStatePanel v-if="forbidden" variant="forbidden" />
    <AppStatePanel v-else-if="!loaded && loading" variant="loading" :rows="4" />
    <AppStatePanel
      v-else-if="loadError && !rows.length"
      variant="error"
      :description="loadError"
      :action-label="t('shell.common.retry')"
      action-icon="refresh"
      @action="reload"
    />

    <template v-else-if="!rows.length">
      <div v-if="hasModelIssues || showGatewayPanel" class="cap-bar cap-bar--compact">
        <span class="cap-bar__spacer" />
        <div class="cap-bar__actions">
          <q-btn
            v-if="hasModelIssues"
            flat
            dense
            no-caps
            class="cap-bar__issue-btn"
            :class="{ 'cap-bar__issue-btn--danger': missing.length > 0 }"
            :icon="missing.length > 0 ? 'link_off' : 'warning_amber'"
            :label="issueBtnLabel"
            :aria-label="issueBtnTooltip"
            @click="issuesDialogOpen = true"
          >
            <q-tooltip>{{ issueBtnTooltip }}</q-tooltip>
          </q-btn>
          <q-btn
            v-if="showGatewayPanel"
            flat
            dense
            no-caps
            class="cap-bar__tool-btn"
            icon="router"
            :label="t('connect.models.gatewayBtn')"
            @click="gatewayDialogOpen = true"
          >
            <q-tooltip>{{ t('connect.models.gatewayBtnTip') }}</q-tooltip>
          </q-btn>
          <q-btn
            v-if="showGatewayPanel"
            flat
            dense
            no-caps
            class="cap-bar__tool-btn"
            icon="vpn_key"
            :label="t('connect.models.virtualKeyBtn')"
            @click="virtualKeyDialogOpen = true"
          >
            <q-tooltip>{{ t('connect.models.virtualKeyBtnTip') }}</q-tooltip>
          </q-btn>
        </div>
      </div>
      <ConnectGuide
        icon="model_training"
        :title="t('connect.models.guideTitle')"
        :description="t('connect.models.guideDesc')"
        :steps="[t('connect.models.guideStep1'), t('connect.models.guideStep2'), t('connect.models.guideStep3')]"
        :action-label="t('connect.models.create')"
        @action="openCreate()"
      />
    </template>

    <template v-else>
      <AppStatePanel
        v-if="loadError"
        variant="partial"
        dense
        :description="loadError"
        :action-label="t('shell.common.retry')"
        action-icon="refresh"
        @action="reload"
      />
      <CapStats
        :stats="stats"
        :label="t('connect.common.stripLabel')"
        :active="stateFilter"
        @pick="stateFilter = stateFilter === $event ? '' : $event"
      />
      <div class="cap-bar cap-bar--inline" role="search">
        <q-input
          v-model="keyword"
          class="cap-bar__search"
          dense
          outlined
          clearable
          debounce="150"
          :placeholder="t('connect.models.search')"
          :aria-label="t('connect.models.search')"
        >
          <template #prepend><q-icon name="search" size="18px" /></template>
        </q-input>
        <q-select
          v-model="providerTypeFilter"
          dense
          outlined
          multiple
          use-chips
          emit-value
          map-options
          options-dense
          :label="t('resourceManager.providerType')"
          :options="providerTypeFilterOptions"
        />
        <span class="cap-bar__spacer" />
        <div class="cap-bar__actions">
          <span class="cap-bar__meta cx-num">{{
            t('connect.common.shownOf', { shown: total, total: rows.length })
          }}</span>
          <q-btn
            v-if="hasModelIssues"
            flat
            dense
            no-caps
            class="cap-bar__issue-btn"
            :class="{ 'cap-bar__issue-btn--danger': missing.length > 0 }"
            :icon="missing.length > 0 ? 'link_off' : 'warning_amber'"
            :label="issueBtnLabel"
            :aria-label="issueBtnTooltip"
            @click="issuesDialogOpen = true"
          >
            <q-tooltip>{{ issueBtnTooltip }}</q-tooltip>
          </q-btn>
          <q-btn
            v-if="showGatewayPanel"
            flat
            dense
            no-caps
            class="cap-bar__tool-btn"
            icon="router"
            :label="t('connect.models.gatewayBtn')"
            @click="gatewayDialogOpen = true"
          >
            <q-tooltip>{{ t('connect.models.gatewayBtnTip') }}</q-tooltip>
          </q-btn>
          <q-btn
            v-if="showGatewayPanel"
            flat
            dense
            no-caps
            class="cap-bar__tool-btn"
            icon="vpn_key"
            :label="t('connect.models.virtualKeyBtn')"
            @click="virtualKeyDialogOpen = true"
          >
            <q-tooltip>{{ t('connect.models.virtualKeyBtnTip') }}</q-tooltip>
          </q-btn>
          <q-btn
            flat
            dense
            round
            icon="refresh"
            :loading="loading"
            :aria-label="t('connect.common.refresh')"
            @click="reloadAll"
          >
            <q-tooltip>{{ t('connect.common.refresh') }}</q-tooltip>
          </q-btn>
          <q-btn
            unelevated
            dense
            no-caps
            color="primary"
            icon="add"
            :label="t('connect.models.create')"
            @click="openCreate()"
          />
        </div>
      </div>

      <div class="cx-workspace" :class="{ 'cx-workspace--inspecting': inspectorOpen }">
        <div class="cx-workspace__main">
          <p v-if="!pagedProviderRows.length" class="cap-note cap-note--info">
            <q-icon name="filter_alt_off" size="16px" />
            <span class="cap-note__body">{{ t('connect.common.noMatch') }}</span>
          </p>
          <div v-else class="app-registry-table-shell provider-table-shell">
            <ProviderModelsTable
              :rows="pagedProviderRows"
              :loading="loading"
              :saving="saving"
              :selected-id="inspectedId"
              :list-key-state="listKeyState"
              :fetch-provider-logo-svg="fetchProviderLogoSvg"
              :used-by="usedByCount"
              @row-click="onRowClick"
              @toggle-enabled="toggleEnabled"
              @toggle-reveal-key="toggleListKeyReveal"
              @trend="openTrend"
              @edit="openEdit"
              @delete="removeWithImpact"
            />
            <AppRegistryPagination
              v-if="total > rowsPerPage"
              v-model:page="page"
              v-model:page-size="rowsPerPage"
              :page-max="pageCount"
              :total="total"
              :loading="loading"
              :label="t('resourceManager.modelsUnit')"
              :page-size-options="[10, 20, 50]"
            />
          </div>
        </div>

        <AppRegistryInspector
          v-model="inspectorOpen"
          :title="inspected ? modelDisplayName(inspected) : ''"
          :eyebrow="inspected ? `MODEL / ${inspected.provider}` : undefined"
        >
          <div v-if="inspected" class="cx-inspect mi-inspect">
            <!-- 1. 身份头卡：图标 + 可复制 model ID + 状态胶囊行 -->
            <div class="mi-hero">
              <div class="mi-hero__top">
                <div class="mi-hero__logo">
                  <ProviderLogo :provider-id="inspected.provider || ''" size="28px" :fetch-svg="fetchProviderLogoSvg" />
                </div>
                <div class="mi-hero__id-wrap">
                  <span class="mi-hero__provider">{{ providerDisplayName(inspected, inspectedConfig) }}</span>
                  <div class="mi-hero__code-row">
                    <code class="mi-hero__code cx-num" translate="no"
                      >{{ inspected.provider }}/{{ inspected.model }}</code
                    >
                    <q-btn
                      flat
                      dense
                      round
                      size="xs"
                      class="mi-copy-btn"
                      :icon="copiedInspectField === 'id' ? 'check' : 'content_copy'"
                      :aria-label="t('connect.common.copy')"
                      @click="copyInspectValue(`${inspected.provider}/${inspected.model}`, 'id')"
                    >
                      <q-tooltip>{{
                        copiedInspectField === 'id'
                          ? t('cap.coding.tool.login.copied')
                          : t('connect.models.copyModelId')
                      }}</q-tooltip>
                    </q-btn>
                  </div>
                </div>
              </div>

              <div class="mi-pills">
                <span class="mi-pill" :class="inspected.enabled ? 'mi-pill--ok' : 'mi-pill--off'">
                  <i class="cap-dot" :class="inspected.enabled ? 'cap-dot--ok' : 'cap-dot--off'" aria-hidden="true" />
                  {{ inspected.enabled ? t('connect.common.enabled') : t('connect.common.disabled') }}
                </span>
                <span class="mi-pill">
                  {{
                    isLocalChannelModel(inspected) ? t('connect.models.facts.local') : t('connect.models.facts.cloud')
                  }}
                </span>
                <span class="mi-pill cx-num" translate="no">{{ inspectedConfig.provider_type || 'openai' }}</span>
                <span class="mi-pill" :class="hasKey ? 'mi-pill--ok' : 'mi-pill--warn'">
                  <i class="cap-dot" :class="hasKey ? 'cap-dot--ok' : 'cap-dot--watch'" aria-hidden="true" />
                  {{ hasKey ? t('connect.models.facts.keySet') : t('connect.models.facts.keyMissing') }}
                </span>
                <span class="mi-pill" :class="rowPricingNotConfigured(inspected) ? 'mi-pill--warn' : ''">
                  {{
                    rowPricingNotConfigured(inspected)
                      ? t('resourceManager.connect.specPricingMissing')
                      : t('connect.models.facts.pricingSet')
                  }}
                </span>
              </div>
            </div>

            <!-- 2. 近 30 天健康与费用 KPI 三联卡 -->
            <div class="mi-kpis">
              <div class="mi-kpi">
                <span class="mi-kpi__k">{{ t('connect.models.facts.calls30d') }}</span>
                <strong class="mi-kpi__v cx-num">{{ formatCount(inspectedConfig.usage_call_count_30d) }}</strong>
              </div>
              <div class="mi-kpi">
                <span class="mi-kpi__k">{{ t('connect.models.facts.cost30d') }}</span>
                <strong class="mi-kpi__v cx-num">{{ formatMicroUsd(inspectedConfig.usage_cost_micro_usd_30d) }}</strong>
              </div>
              <div class="mi-kpi">
                <span class="mi-kpi__k">{{ t('connect.models.facts.success30d') }}</span>
                <strong class="mi-kpi__v cx-num" :class="inspectedSuccessClass">
                  {{ formatPercent(inspectedConfig.success_rate_30d) }}
                </strong>
              </div>
            </div>

            <!-- 3. 结构化规格 2×2 卡片 + 可复制接口地址 -->
            <div class="mi-specs">
              <div class="mi-spec-cell">
                <span class="mi-spec-cell__k">{{ t('connect.models.facts.context') }}</span>
                <strong class="mi-spec-cell__v cx-num">
                  {{ formatContextWindow(inspectedConfig.context_window_k) }}
                </strong>
              </div>
              <div class="mi-spec-cell">
                <span class="mi-spec-cell__k">{{ t('resourceManager.connect.specMaxOutput') }}</span>
                <strong class="mi-spec-cell__v cx-num">{{ inspectedMaxOutputText }}</strong>
              </div>
              <div class="mi-spec-cell">
                <span class="mi-spec-cell__k">{{ t('connect.models.facts.ha') }}</span>
                <strong class="mi-spec-cell__v">{{ haText }}</strong>
              </div>
              <div class="mi-spec-cell">
                <span class="mi-spec-cell__k">{{ t('connect.models.facts.model') }}</span>
                <strong class="mi-spec-cell__v cx-num" translate="no" :title="inspected.model">
                  {{ inspected.model }}
                </strong>
              </div>
            </div>

            <div v-if="inspectedConfig.api_base_url" class="mi-endpoint">
              <q-icon name="link" size="15px" class="mi-endpoint__icon" aria-hidden="true" />
              <span class="mi-endpoint__url cx-num" translate="no">{{ inspectedConfig.api_base_url }}</span>
              <q-btn
                flat
                dense
                round
                size="xs"
                class="mi-copy-btn"
                :icon="copiedInspectField === 'url' ? 'check' : 'content_copy'"
                :aria-label="t('connect.common.copy')"
                @click="copyInspectValue(inspectedConfig.api_base_url || '', 'url')"
              >
                <q-tooltip>{{
                  copiedInspectField === 'url' ? t('cap.coding.tool.login.copied') : inspectedConfig.api_base_url
                }}</q-tooltip>
              </q-btn>
            </div>

            <div v-if="inspectedCapabilities.length" class="mi-pills">
              <span v-for="chip in inspectedCapabilities" :key="chip.key" class="mi-pill mi-pill--accent">
                {{ chip.label }}
              </span>
            </div>

            <!-- 4. 使用它的 Agent 列表 -->
            <section class="cx-inspect__section">
              <h3 class="cx-inspect__section-title">
                <span>{{ t('connect.models.agentsTitle') }}</span>
                <span class="mi-count-badge cx-num">{{ inspectedAgents.length }}</span>
              </h3>
              <p v-if="usageFailed" class="cx-inspect__empty">{{ t('connect.models.usedByUnknown') }}</p>
              <p v-else-if="!inspectedAgents.length" class="cx-inspect__empty">{{ t('connect.models.usedByNone') }}</p>
              <ul v-else class="mi-agent-list" role="list">
                <li v-for="agent in inspectedAgents.slice(0, 8)" :key="agent.id">
                  <router-link class="mi-agent-row" :to="`/agents/${agent.id}/settings`">
                    <q-icon name="smart_toy" size="15px" class="mi-agent-row__icon" aria-hidden="true" />
                    <span class="mi-agent-row__name">{{ agent.display_name || agent.agent_key }}</span>
                    <span class="mi-agent-row__key cx-num" translate="no">{{ agent.agent_key }}</span>
                    <q-icon name="chevron_right" size="15px" class="mi-agent-row__arrow" aria-hidden="true" />
                  </router-link>
                </li>
                <li v-if="inspectedAgents.length > 8" class="mi-agent-more">
                  {{ t('connect.models.agentsMore', { count: inspectedAgents.length - 8 }) }}
                </li>
              </ul>
            </section>
          </div>
          <template v-if="inspected" #footer>
            <div class="cx-inspect__actions">
              <q-btn
                unelevated
                dense
                no-caps
                color="primary"
                icon="edit"
                :label="t('connect.common.edit')"
                @click="openEdit(inspected)"
              />
              <q-btn
                flat
                dense
                no-caps
                icon="query_stats"
                :label="t('connect.models.trend')"
                @click="openTrend(inspected)"
              />
              <q-btn
                flat
                dense
                no-caps
                color="negative"
                icon="delete"
                :label="t('connect.common.remove')"
                @click="removeWithImpact(inspected)"
              />
            </div>
          </template>
        </AppRegistryInspector>
      </div>
    </template>

    <GatewayVirtualKeysPanel
      v-if="showGatewayPanel"
      v-model:gateway-open="gatewayDialogOpen"
      v-model:virtual-key-open="virtualKeyDialogOpen"
    />

    <AppDialog
      v-model="issuesDialogOpen"
      position="standard"
      size="md"
      icon="link_off"
      :title="t('connect.models.issuesDialogTitle')"
      :subtitle="
        missing.length
          ? t('connect.models.missingTitle', { count: missingAgentCount })
          : t('connect.models.onDisabled', { count: onDisabled })
      "
    >
      <div class="cx-issues-dialog">
        <template v-if="missing.length">
          <p class="cx-issues-dialog__desc">{{ t('connect.models.missingDesc') }}</p>
          <ul class="cx-issues-list" role="list">
            <li v-for="item in missing" :key="`${item.provider}/${item.model}`" class="cx-issues-list__item">
              <ProviderLogo :provider-id="item.provider" size="24px" :fetch-svg="fetchProviderLogoSvg" />
              <div class="cx-issues-list__body">
                <span class="cx-issues-list__name cx-num" translate="no">
                  {{ t('connect.models.missingRow', { provider: item.provider, model: item.model }) }}
                </span>
                <span class="cx-issues-list__meta">
                  {{ t('connect.models.missingAgents', { count: item.agents.length }) }}
                </span>
              </div>
              <q-btn
                unelevated
                dense
                no-caps
                color="primary"
                icon="add"
                :label="t('connect.models.registerShort')"
                @click="registerMissingModel(item)"
              />
            </li>
          </ul>
        </template>
        <div v-if="onDisabled > 0" class="cx-issues-disabled">
          <q-icon name="block" size="18px" class="cx-issues-disabled__icon" />
          <span class="cx-issues-disabled__text">{{ t('connect.models.onDisabled', { count: onDisabled }) }}</span>
          <q-btn
            flat
            dense
            no-caps
            color="primary"
            :label="t('connect.models.filterDisabled')"
            @click="
              stateFilter = 'disabled';
              issuesDialogOpen = false;
            "
          />
        </div>
      </div>
      <template #actions>
        <q-btn flat no-caps :label="t('shell.common.close')" @click="issuesDialogOpen = false" />
      </template>
    </AppDialog>

    <AppDialog
      v-model="dialogOpen"
      persistent
      position="standard"
      size="lg"
      card-class="provider-editor-dialog"
      :title="dialogTitle"
      :subtitle="dialogSubtitle"
    >
      <nav class="provider-config-tabs" role="tablist" :aria-label="t('resourceManager.wizardAria')">
        <button
          v-for="tab in providerConfigTabs"
          :key="tab.id"
          type="button"
          role="tab"
          class="provider-config-tab"
          :class="{ 'is-active': providerStep === tab.id }"
          :aria-selected="providerStep === tab.id"
          @click="providerStep = tab.id"
        >
          <q-icon :name="tab.icon" size="16px" aria-hidden="true" />
          <span class="provider-config-tab__label">{{ tab.title }}</span>
          <span v-if="tab.badge" class="provider-config-tab__badge cx-num">{{ tab.badge }}</span>
          <i v-else-if="tab.warn" class="provider-config-tab__dot" aria-hidden="true" />
        </button>
      </nav>

      <ProviderWizardStep1Connect
        v-show="providerStep === 1"
        v-model:provider-form="providerForm"
        :editing-id="editingId"
        :provider-add-mode="providerAddMode"
        :catalog-provider-search="catalogProviderSearch"
        :catalog-provider-id="catalogProviderId"
        :catalog-provider-hint="catalogProviderHint"
        :catalog-provider-doc-url="catalogProviderDocUrl"
        :catalog-providers="catalogProviders"
        :catalog-provider-options="catalogProviderOptions"
        :catalog-loading="catalogLoading"
        :catalog-models-hint="catalogModelsHint"
        :catalog-models-loading="catalogModelsLoading"
        :provider-preset-key="providerPresetKey"
        :provider-preset-options="providerPresetOptions"
        :provider-runtime-locked="providerRuntimeLocked"
        :provider-runtime-summary="providerRuntimeSummary"
        :provider-type-options="providerTypeOptions"
        :show-api-key="showApiKey"
        :api-key-field-hint="apiKeyFieldHint"
        :api-key-masked-placeholder="apiKeyMaskedPlaceholder"
        :revealing-credentials="revealingCredentials"
        :use-catalog-model-picker="useCatalogModelPicker"
        :provider-model-options="providerModelOptions"
        :provider-code-rule="providerCodeRule"
        :provider-runtime-binding-preview="providerRuntimeBindingPreview"
        :provider-identity-changed="providerIdentityChanged"
        :variant-options="variantOptions"
        :current-auth-type="currentAuthType"
        :show-secret-key="showSecretKey"
        :secret-key-masked-placeholder="secretKeyMaskedPlaceholder"
        :can-inspect-provider-model="canInspectProviderModel"
        :checking-model="checkingModel"
        :inspect-status="inspectStatus"
        :inspect-message="inspectMessage"
        :show-pricing-warning="showPricingWarning"
        :fetch-provider-logo-svg="fetchProviderLogoSvg"
        :filter-catalog-providers-local="filterCatalogProvidersLocal"
        :filter-catalog-models-local="filterCatalogModelsLocal"
        @update:provider-add-mode="setProviderAddMode($event === 'custom' ? 'custom' : 'catalog')"
        @update:catalog-provider-search="
          catalogProviderSearch = $event ?? '';
          reloadCatalogProviders();
        "
        @update:catalog-provider-id="applyCatalogProvider($event)"
        @update:provider-preset-key="applyProviderPreset($event)"
        @toggle-api-key-visibility="toggleApiKeyVisibility"
        @set-custom-model-value="setCustomModelValue"
        @update:model-api-id="
          useCatalogModelPicker ? applyCatalogModel(String($event ?? '')) : applyModelPreset(String($event ?? ''))
        "
        @inspect-current-provider-model="inspectCurrentProviderModel"
        @toggle-secret-key-visibility="toggleSecretKeyVisibility"
        @open-specs="providerStep = 2"
      />

      <ProviderWizardStep2Specs
        v-show="providerStep === 2"
        v-model:provider-form="providerForm"
        :provider-add-mode="providerAddMode"
        :category-options="categoryOptions"
        :catalog-pricing-missing="catalogPricingMissing"
        :show-pricing-warning="showPricingWarning"
        :pricing-warning-message="pricingWarningMessage"
      />

      <ProviderWizardStep3HA
        v-show="providerStep === 3"
        :provider-h-a-form="providerHAForm"
        :ha-candidate-provider-type-options="haCandidateProviderTypeOptions"
        @update:ha-form="updateHAForm"
      />

      <ProviderWizardStep4Advanced v-show="providerStep === 4" v-model:provider-form="providerForm" />

      <template #actions>
        <div class="provider-dialog-footer">
          <div class="provider-dialog-footer__left">
            <q-toggle v-model="providerForm.enabled" dense :label="t('resourceManager.fieldEnabled')" />
            <span v-if="!saving && submitBlockReason" class="provider-dialog-block-hint">
              <q-icon name="info_outline" size="14px" />
              <span>{{ submitBlockReason }}</span>
            </span>
            <span
              v-else-if="providerForm.provider_code && providerForm.model_api_id"
              class="provider-dialog-binding cx-num"
              translate="no"
            >
              {{ providerForm.provider_code }} / {{ providerForm.model_api_id }}
            </span>
          </div>
          <div class="provider-dialog-footer__right">
            <q-btn flat no-caps :label="t('common.cancel')" @click="dialogOpen = false" />
            <span class="provider-dialog-save-wrap">
              <q-btn
                unelevated
                no-caps
                color="primary"
                class="provider-dialog-save"
                :label="editingId ? t('common.save') : t('connect.models.create')"
                :loading="saving"
                :disable="saving || !canSubmitNewProviderModel"
                @click="saveRow"
              />
              <q-tooltip v-if="!saving && !canSubmitNewProviderModel">{{ submitBlockReason }}</q-tooltip>
            </span>
          </div>
        </div>
      </template>
    </AppDialog>

    <ProviderTrendDialog
      v-model="trendDialogOpen"
      :row="trendRow"
      :metric="trendMetric"
      :metric-options="trendMetricOptions"
      :overview="trendOverview"
      :loading="trendOverviewLoading"
      :range="trendRange"
      :range-options="trendRangeOptions"
      :range-label="trendRangeLabel"
      @update:metric="trendMetric = $event"
      @update:range="trendRange = $event"
    />
  </q-page>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import { copyToClipboard, Notify } from 'quasar';
import AppDialog from '../components/common/AppDialog.vue';
import AppStatePanel from '../components/common/AppStatePanel.vue';
import AppRegistryInspector from '../components/layout/AppRegistryInspector.vue';
import AppRegistryPagination from '../components/layout/AppRegistryPagination.vue';
import CapStats from '../components/capability/CapStats.vue';
import ConnectGuide from '../components/connect/ConnectGuide.vue';
import ProviderLogo from '../components/platform/ProviderLogo.vue';
import ProviderModelsTable from '../components/platform/ProviderModelsTable.vue';
import ProviderTrendDialog from '../components/platform/ProviderTrendDialog.vue';
import ProviderWizardStep1Connect from '../components/platform/ProviderWizardStep1Connect.vue';
import ProviderWizardStep2Specs from '../components/platform/ProviderWizardStep2Specs.vue';
import ProviderWizardStep3HA from '../components/platform/ProviderWizardStep3HA.vue';
import ProviderWizardStep4Advanced from '../components/platform/ProviderWizardStep4Advanced.vue';
import {
  formatContextWindow,
  formatCount,
  formatMicroUsd,
  formatPercent,
  getProviderConfig,
  isLocalChannelModel,
  modelDisplayName,
  providerCapabilityChips,
  providerDisplayName,
  providerHasApiKey,
  rowPricingNotConfigured,
} from '../components/platform/providerModelUi';
import { confirm } from '../composables/useAppConfirm';
import { useResourceManagerPage } from '../features/platform/useResourceManagerPage';
import { useModelUsage } from '../features/platform/useModelUsage';
import GatewayVirtualKeysPanel from '../features/platform/GatewayVirtualKeysPanel.vue';
import { canManageExtensions } from '../features/extensions/permissions';
import type { PlatformResource } from '../features/platform/types';
import { useModelCatalogStore } from '../stores/model-catalog';
import { useNavStore } from '../stores/nav';

const { t } = useI18n();

const issuesDialogOpen = ref(false);
const gatewayDialogOpen = ref(false);
const virtualKeyDialogOpen = ref(false);
const copiedInspectField = ref<'' | 'id' | 'url'>('');

const {
  isDark,
  rows,
  loaded,
  loading,
  loadError,
  forbidden,
  reload,
  saving,
  checkingModel,
  inspectStatus,
  inspectMessage,
  keyword,
  dialogOpen,
  editingId,
  page,
  rowsPerPage,
  showApiKey,
  showSecretKey,
  revealingCredentials,
  trendDialogOpen,
  trendRow,
  providerPresetKey,
  providerStep,
  providerAddMode,
  catalogProviderId,
  catalogProviders,
  catalogProviderHint,
  catalogProviderDocUrl,
  catalogModelsHint,
  catalogProviderSearch,
  reloadCatalogProviders,
  useCatalogModelPicker,
  providerRuntimeLocked,
  providerRuntimeSummary,
  catalogProviderOptions,
  catalogLoading,
  catalogModelsLoading,
  filterCatalogProvidersLocal,
  filterCatalogModelsLocal,
  providerTypeFilter,
  stateFilter,
  categoryOptions,
  providerTypeOptions,
  providerTypeFilterOptions,
  haCandidateProviderTypeOptions,
  variantOptions,
  providerForm,
  providerHAForm,
  total,
  pageCount,
  pagedProviderRows,
  providerPresetOptions,
  currentAuthType,
  canInspectProviderModel,
  apiKeyFieldHint,
  apiKeyMaskedPlaceholder,
  secretKeyMaskedPlaceholder,
  showPricingWarning,
  canSubmitNewProviderModel,
  submitBlockReason,
  providerIdentityChanged,
  providerRuntimeBindingPreview,
  catalogPricingMissing,
  providerModelOptions,
  dialogTitle,
  dialogSubtitle,
  pricingWarningMessage,
  openCreate,
  openEdit,
  saveRow,
  applyProviderPreset,
  applyModelPreset,
  applyCatalogProvider,
  applyCatalogModel,
  setProviderAddMode,
  setCustomModelValue,
  inspectCurrentProviderModel,
  toggleApiKeyVisibility,
  toggleSecretKeyVisibility,
  toggleEnabled,
  confirmRemoveRow,
  removeRow,
  openTrend,
  listKeyState,
  toggleListKeyReveal,
  trendOverview,
  trendOverviewLoading,
  trendMetric,
  trendMetricOptions,
  trendRange,
  trendRangeOptions,
  trendRangeLabel,
  providerCodeRule,
  updateHAForm,
  credentialEncryptionAvailable,
} = useResourceManagerPage();

const nav = useNavStore();
const showGatewayPanel = computed(
  () => canManageExtensions(nav.permissions, nav.loaded) && !forbidden.value && (loaded.value || !loading.value),
);

// F-03 fix: pass Store function via props instead of component importing Store
const modelCatalogStore = useModelCatalogStore();
const fetchProviderLogoSvg = (id: string) => modelCatalogStore.fetchProviderLogoSvg(id);

const usage = useModelUsage(rows);
const { missing, onDisabled, agentsUsing } = usage;
const usageFailed = usage.failed;
onMounted(() => void usage.load());

function reloadAll() {
  void reload();
  void usage.load();
}

const missingAgentCount = computed(() => missing.value.reduce((sum, item) => sum + item.agents.length, 0));
const hasModelIssues = computed(() => missing.value.length > 0 || onDisabled.value > 0);
const issueBtnLabel = computed(() => {
  if (missing.value.length > 0) {
    return t('connect.models.issuesBtnMissing', { count: missing.value.length });
  }
  return t('connect.models.issuesBtnDisabled', { count: onDisabled.value });
});
const issueBtnTooltip = computed(() => {
  const parts: string[] = [];
  if (missing.value.length > 0) {
    parts.push(t('connect.models.missingTitle', { count: missingAgentCount.value }));
  }
  if (onDisabled.value > 0) {
    parts.push(t('connect.models.onDisabled', { count: onDisabled.value }));
  }
  return parts.join('；');
});

const providerConfigTabs = computed(() => [
  { id: 1, icon: 'hub', title: t('resourceManager.tabBasic'), badge: '', warn: false },
  {
    id: 2,
    icon: 'tune',
    title: t('resourceManager.tabSpecs'),
    badge: providerForm.context_window_k ? `${providerForm.context_window_k}K` : '',
    warn: Boolean(providerForm.model_api_id && showPricingWarning.value),
  },
  {
    id: 3,
    icon: 'alt_route',
    title: t('resourceManager.step3Title'),
    badge:
      providerHAForm.haMode && providerHAForm.haCandidates.length ? String(providerHAForm.haCandidates.length) : '',
    warn: false,
  },
  {
    id: 4,
    icon: 'settings',
    title: t('resourceManager.step4Title'),
    badge: providerForm.rate_limit_rpm > 0 ? `${providerForm.rate_limit_rpm}` : '',
    warn: false,
  },
]);

function registerMissingModel(item: { provider: string; model: string }) {
  issuesDialogOpen.value = false;
  void openCreate({ provider: item.provider, model: item.model });
}

function usedByCount(row: PlatformResource): number | null {
  return usage.loaded.value ? agentsUsing(row).length : null;
}

const stats = computed(() => {
  const all = rows.value.length;
  const enabled = rows.value.filter((row) => row.enabled).length;
  const nokey = rows.value.filter((row) => row.enabled && !providerHasApiKey(getProviderConfig(row))).length;
  return [
    { key: '', label: t('connect.common.all'), value: all, clickable: true },
    { key: 'enabled', label: t('connect.common.enabled'), value: enabled, tone: 'ok' as const, clickable: true },
    {
      key: 'nokey',
      label: t('connect.models.nokey'),
      value: nokey,
      tone: nokey ? ('watch' as const) : undefined,
      clickable: true,
    },
    {
      key: 'disabled',
      label: t('connect.common.disabled'),
      value: all - enabled,
      tone: 'off' as const,
      clickable: true,
    },
  ];
});

const inspectedId = ref('');
const inspected = computed(() => rows.value.find((row) => row.id === inspectedId.value) ?? null);
const inspectorOpen = computed({
  get: () => inspected.value !== null,
  set: (open: boolean) => {
    if (!open) inspectedId.value = '';
  },
});
const inspectedConfig = computed(() => (inspected.value ? getProviderConfig(inspected.value) : {}));
const inspectedAgents = computed(() => (inspected.value ? agentsUsing(inspected.value) : []));
const inspectedCapabilities = computed(() => (inspected.value ? providerCapabilityChips(inspectedConfig.value) : []));
const inspectedMaxOutputText = computed(() => {
  const maxOut = Number(inspectedConfig.value.max_output_tokens);
  if (!Number.isFinite(maxOut) || maxOut <= 0) return '—';
  if (maxOut >= 1000) {
    const k = maxOut / 1000;
    return Number.isInteger(k) ? `${k}K` : `${k.toFixed(1)}K`;
  }
  return String(maxOut);
});
const inspectedSuccessClass = computed(() => {
  const raw = inspectedConfig.value.success_rate_30d;
  if (raw === undefined || raw === null || raw === '') return '';
  const rate = Number(raw);
  if (!Number.isFinite(rate)) return '';
  if (rate >= 95) return 'mi-kpi__v--ok';
  if (rate >= 80) return 'mi-kpi__v--warn';
  return 'mi-kpi__v--danger';
});

let inspectCopyTimer: ReturnType<typeof setTimeout> | null = null;

function copyInspectValue(text: string, field: 'id' | 'url') {
  if (!text) return;
  void copyToClipboard(text).then(() => {
    copiedInspectField.value = field;
    if (inspectCopyTimer) clearTimeout(inspectCopyTimer);
    inspectCopyTimer = setTimeout(() => {
      copiedInspectField.value = '';
    }, 1500);
    Notify.create({ type: 'positive', message: t('cap.coding.tool.login.copied'), timeout: 1400 });
  });
}
const hasKey = computed(() => providerHasApiKey(inspectedConfig.value));
const haText = computed(() =>
  inspectedConfig.value.ha_mode
    ? t('connect.models.facts.haOn', {
        mode: inspectedConfig.value.ha_mode,
        count: (inspectedConfig.value.ha_candidates || []).length,
      })
    : t('connect.models.facts.haOff'),
);

function onRowClick(_event: Event, row: PlatformResource) {
  inspectedId.value = row.id;
}

/** 删除前先说清后果：还有 Agent 在用时后端会拒绝（只查 agents 表），直接告诉要先换掉谁 */
async function removeWithImpact(row: PlatformResource) {
  const users = usage.loaded.value ? agentsUsing(row).length : 0;
  if (users > 0) {
    await confirm({
      title: t('connect.common.remove'),
      message: t('connect.models.deleteBlocked', { count: users, name: modelDisplayName(row) }),
      tone: 'danger',
      confirmLabel: t('connect.common.inspect'),
    }).then((ok) => {
      if (ok) inspectedId.value = row.id;
    });
    return;
  }
  if (!usage.loaded.value) {
    await confirmRemoveRow(row);
    return;
  }
  const ok = await confirm({
    title: t('connect.common.remove'),
    message: t('connect.models.deleteMessage', { name: modelDisplayName(row) }),
    tone: 'danger',
  });
  if (ok) await confirmRemoveRowSilently(row);
}

async function confirmRemoveRowSilently(row: PlatformResource) {
  // confirmRemoveRow 自带一次笼统的确认；这里已经说清后果确认过，直接走删除
  await removeRow(row);
  if (inspectedId.value === row.id) inspectedId.value = '';
}
</script>

<style scoped>
.cap-bar--inline {
  flex-wrap: nowrap;
}

.cap-bar--compact {
  margin-bottom: var(--nt-space-2);
}

.cap-bar__tool-btn {
  padding: 0 var(--nt-space-3);
  border-radius: var(--nt-radius-m);
  background: var(--button-secondary-bg);
  border: 1px solid var(--button-secondary-border);
  color: var(--button-secondary-text);
  font-size: var(--nt-fs-caption);
  font-weight: 500;
}

.cap-bar__tool-btn:hover {
  background: var(--button-secondary-hover);
  border-color: var(--button-secondary-border-hover);
  color: var(--nt-text-0);
}

.mi-inspect {
  gap: var(--nt-space-3);
}

.mi-hero {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-3);
  padding: var(--nt-space-3);
  border-radius: var(--nt-radius-m);
  background: var(--nt-tile-bg);
  border: 1px solid var(--nt-border-0);
}

.mi-hero__top {
  display: flex;
  align-items: center;
  gap: var(--nt-space-3);
  min-width: 0;
}

.mi-hero__logo {
  display: inline-flex;
  flex: none;
  align-items: center;
  justify-content: center;
  width: 40px;
  height: 40px;
  border-radius: var(--nt-radius-m);
  background: var(--nt-tab-track-bg, var(--nt-bg-2));
  border: 1px solid var(--nt-border-0);
}

.mi-hero__id-wrap {
  display: flex;
  flex: 1 1 auto;
  flex-direction: column;
  gap: calc(var(--nt-space-1) / 2);
  min-width: 0;
}

.mi-hero__provider {
  color: var(--nt-text-0);
  font-size: var(--nt-fs-body);
  font-weight: 600;
  line-height: 1.25;
}

.mi-hero__code-row {
  display: flex;
  align-items: center;
  gap: var(--nt-space-1);
  min-width: 0;
}

.mi-hero__code {
  color: var(--nt-text-2);
  font-size: var(--nt-fs-micro);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.mi-copy-btn {
  flex: none;
  color: var(--nt-text-2);
}

.mi-copy-btn:hover {
  color: var(--nt-accent);
}

.mi-pills {
  display: flex;
  flex-wrap: wrap;
  gap: var(--nt-space-1);
}

.mi-pill {
  display: inline-flex;
  align-items: center;
  gap: var(--nt-space-1);
  padding: calc(var(--nt-space-1) / 2) var(--nt-space-2);
  border-radius: var(--nt-radius-pill);
  background: var(--nt-tab-track-bg, var(--nt-tile-bg));
  border: 1px solid var(--nt-border-0);
  color: var(--nt-text-2);
  font-size: var(--nt-fs-micro);
  line-height: 1.3;
  white-space: nowrap;
}

.mi-pill--ok {
  background: color-mix(in srgb, var(--nt-success) 10%, transparent);
  border-color: color-mix(in srgb, var(--nt-success) 32%, transparent);
  color: var(--nt-success);
}

.mi-pill--warn {
  background: color-mix(in srgb, var(--nt-warn) 12%, transparent);
  border-color: color-mix(in srgb, var(--nt-warn) 36%, transparent);
  color: var(--nt-warn);
}

.mi-pill--off {
  color: var(--nt-text-3);
}

.mi-pill--accent {
  background: var(--nt-accent-soft);
  border-color: color-mix(in srgb, var(--nt-accent) 30%, transparent);
  color: var(--nt-accent);
}

.mi-kpis {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: var(--nt-space-2);
}

.mi-kpi {
  display: flex;
  flex-direction: column;
  gap: calc(var(--nt-space-1) / 2);
  padding: var(--nt-space-2) var(--nt-space-3);
  border-radius: var(--nt-radius-m);
  background: var(--nt-tile-bg);
  border: 1px solid var(--nt-border-0);
  min-width: 0;
}

.mi-kpi__k {
  color: var(--nt-text-3);
  font-size: var(--nt-fs-micro);
  white-space: nowrap;
}

.mi-kpi__v {
  color: var(--nt-text-0);
  font-size: var(--nt-fs-title);
  font-weight: 600;
  line-height: 1.25;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.mi-kpi__v--ok {
  color: var(--nt-success);
}

.mi-kpi__v--warn {
  color: var(--nt-warn);
}

.mi-kpi__v--danger {
  color: var(--nt-danger);
}

.mi-specs {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: var(--nt-space-2);
}

.mi-spec-cell {
  display: flex;
  flex-direction: column;
  gap: calc(var(--nt-space-1) / 2);
  padding: var(--nt-space-2) var(--nt-space-3);
  border-radius: var(--nt-radius-m);
  background: var(--nt-tile-bg);
  border: 1px solid var(--nt-border-0);
  min-width: 0;
}

.mi-spec-cell__k {
  color: var(--nt-text-3);
  font-size: var(--nt-fs-micro);
}

.mi-spec-cell__v {
  color: var(--nt-text-1);
  font-size: var(--nt-fs-caption);
  font-weight: 600;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.mi-endpoint {
  display: flex;
  align-items: center;
  gap: var(--nt-space-2);
  padding: var(--nt-space-2) var(--nt-space-3);
  border-radius: var(--nt-radius-m);
  background: var(--nt-tile-bg);
  border: 1px solid var(--nt-border-0);
  min-width: 0;
}

.mi-endpoint__icon {
  flex: none;
  color: var(--nt-text-3);
}

.mi-endpoint__url {
  flex: 1 1 auto;
  min-width: 0;
  color: var(--nt-text-1);
  font-size: var(--nt-fs-micro);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.mi-count-badge {
  padding: 0 var(--nt-space-2);
  border-radius: var(--nt-radius-pill);
  background: var(--nt-tab-track-bg, var(--nt-tile-bg));
  color: var(--nt-text-2);
  font-size: var(--nt-fs-micro);
  line-height: 1.6;
}

.mi-agent-list {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-1);
  margin: 0;
  padding: 0;
  list-style: none;
}

.mi-agent-row {
  display: flex;
  align-items: center;
  gap: var(--nt-space-2);
  padding: var(--nt-space-2) var(--nt-space-3);
  border-radius: var(--nt-radius-m);
  background: var(--nt-tile-bg);
  border: 1px solid var(--nt-border-0);
  color: var(--nt-text-1);
  font-size: var(--nt-fs-caption);
  text-decoration: none;
  transition:
    background-color var(--nt-transition),
    border-color var(--nt-transition),
    color var(--nt-transition);
}

.mi-agent-row:hover {
  background: var(--nt-tile-hover);
  border-color: var(--nt-border-1);
  color: var(--nt-text-0);
}

.mi-agent-row__icon {
  flex: none;
  color: var(--nt-accent);
}

.mi-agent-row__name {
  flex: 1 1 auto;
  min-width: 0;
  font-weight: 500;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.mi-agent-row__key {
  flex: none;
  color: var(--nt-text-3);
  font-size: var(--nt-fs-micro);
}

.mi-agent-row__arrow {
  flex: none;
  color: var(--nt-text-3);
}

.mi-agent-more {
  padding: var(--nt-space-1) var(--nt-space-2);
  color: var(--nt-text-3);
  font-size: var(--nt-fs-micro);
}

.cap-bar__issue-btn {
  padding: 0 var(--nt-space-3);
  border-radius: var(--nt-radius-m);
  background: color-mix(in srgb, var(--nt-warn) 12%, transparent);
  border: 1px solid color-mix(in srgb, var(--nt-warn) 38%, transparent);
  color: var(--nt-warn);
  font-size: var(--nt-fs-caption);
  font-weight: 500;
}

.cap-bar__issue-btn:hover {
  background: color-mix(in srgb, var(--nt-warn) 20%, transparent);
  border-color: color-mix(in srgb, var(--nt-warn) 56%, transparent);
}

.cap-bar__issue-btn--danger {
  background: color-mix(in srgb, var(--nt-danger) 12%, transparent);
  border-color: color-mix(in srgb, var(--nt-danger) 42%, transparent);
  color: var(--nt-danger);
}

.cap-bar__issue-btn--danger:hover {
  background: color-mix(in srgb, var(--nt-danger) 20%, transparent);
  border-color: color-mix(in srgb, var(--nt-danger) 64%, transparent);
}

.cx-issues-dialog {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-3);
}

.cx-issues-dialog__desc {
  margin: 0;
  color: var(--nt-text-2);
  font-size: var(--nt-fs-caption);
  line-height: 1.55;
  max-width: 72ch;
}

.cx-issues-list {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-2);
  margin: 0;
  padding: 0;
  list-style: none;
}

.cx-issues-list__item {
  display: flex;
  align-items: center;
  gap: var(--nt-space-3);
  padding: var(--nt-space-2) var(--nt-space-3);
  border-radius: var(--nt-radius-m);
  background: var(--nt-tile-bg);
  border: 1px solid var(--nt-border-0);
}

.cx-issues-list__body {
  display: flex;
  flex: 1 1 auto;
  flex-direction: column;
  gap: calc(var(--nt-space-1) / 2);
  min-width: 0;
}

.cx-issues-list__name {
  color: var(--nt-text-0);
  font-size: var(--nt-fs-body);
  font-weight: 500;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.cx-issues-list__meta {
  color: var(--nt-text-2);
  font-size: var(--nt-fs-caption);
}

.cx-issues-disabled {
  display: flex;
  align-items: center;
  gap: var(--nt-space-2);
  padding: var(--nt-space-2) var(--nt-space-3);
  border-radius: var(--nt-radius-m);
  background: color-mix(in srgb, var(--nt-warn) 10%, transparent);
  border: 1px solid color-mix(in srgb, var(--nt-warn) 30%, transparent);
}

.cx-issues-disabled__icon {
  flex-shrink: 0;
  color: var(--nt-warn);
}

.cx-issues-disabled__text {
  flex: 1 1 auto;
  color: var(--nt-text-1);
  font-size: var(--nt-fs-caption);
}

.provider-config-tabs {
  display: flex;
  align-items: center;
  gap: var(--nt-space-1);
  padding: var(--nt-space-1);
  margin-bottom: var(--nt-space-4);
  border-radius: var(--nt-radius-m);
  background: var(--nt-tab-track-bg, var(--nt-tile-bg));
  border: 1px solid var(--nt-tab-track-border, var(--nt-border-1));
}

.provider-config-tab {
  position: relative;
  display: inline-flex;
  flex: 1 1 0;
  align-items: center;
  justify-content: center;
  gap: var(--nt-space-1);
  min-height: 32px;
  padding: var(--nt-space-1) var(--nt-space-3);
  border: 1px solid transparent;
  border-radius: var(--nt-radius-s);
  background: transparent;
  color: var(--nt-text-2);
  font: inherit;
  font-size: var(--nt-fs-caption);
  font-weight: 500;
  white-space: nowrap;
  cursor: pointer;
  transition:
    background-color var(--nt-transition),
    border-color var(--nt-transition),
    color var(--nt-transition);
}

.provider-config-tab:hover {
  color: var(--nt-text-0);
  background: var(--nt-tile-hover);
}

.provider-config-tab.is-active {
  background: var(--nt-tab-active-bg, var(--nt-accent-soft));
  border-color: var(--nt-tab-active-border, var(--nt-accent-border));
  color: var(--nt-accent);
}

.provider-config-tab:focus-visible {
  outline: 2px solid var(--nt-warn);
  outline-offset: 2px;
}

.provider-config-tab__badge {
  padding: 0 var(--nt-space-1);
  border-radius: var(--nt-radius-pill);
  background: var(--nt-tile-bg);
  color: var(--nt-text-2);
  font-size: var(--nt-fs-micro);
  line-height: 1.5;
}

.provider-config-tab.is-active .provider-config-tab__badge {
  background: color-mix(in srgb, var(--nt-accent) 18%, transparent);
  color: var(--nt-accent);
}

.provider-config-tab__dot {
  width: 6px;
  height: 6px;
  border-radius: var(--nt-radius-pill);
  background: var(--nt-warn);
}

.provider-dialog-footer {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--nt-space-3);
  width: 100%;
}

.provider-dialog-footer__left {
  display: inline-flex;
  flex: 1 1 auto;
  align-items: center;
  gap: var(--nt-space-3);
  min-width: 0;
}

.provider-dialog-footer__right {
  display: inline-flex;
  flex: 0 0 auto;
  align-items: center;
  gap: var(--nt-space-2);
}

.provider-dialog-binding {
  padding: calc(var(--nt-space-1) / 2) var(--nt-space-2);
  border-radius: var(--nt-radius-s);
  background: var(--nt-tile-bg);
  border: 1px solid var(--nt-border-0);
  color: var(--nt-text-2);
  font-size: var(--nt-fs-caption);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

@media (width <= 900px) {
  .cap-bar--inline {
    flex-wrap: wrap;
  }
}

@media (width <= 640px) {
  .provider-config-tabs {
    flex-wrap: wrap;
  }

  .provider-config-tab {
    flex: 1 1 calc(50% - var(--nt-space-1));
  }
}
</style>
