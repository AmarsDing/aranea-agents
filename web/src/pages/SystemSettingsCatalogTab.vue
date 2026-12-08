<template>
  <div class="sys-catalog">
    <q-banner v-if="error" rounded dense class="sys-error-banner" role="alert">
      <template #avatar>
        <q-icon name="error_outline" size="18px" />
      </template>
      {{ error }}
    </q-banner>

    <!-- 1. 顶部 KPI 状态条 -->
    <div v-if="status" class="sys-kpi-strip">
      <div class="sys-kpi">
        <span class="sys-kpi__label">{{ t('catalogTab.statusLabel') }}</span>
        <div class="sys-kpi__value">
          <AppStatusChip :status="status.catalogLoaded ? 'configured' : 'unconfigured'" />
        </div>
      </div>
      <div class="sys-kpi">
        <span class="sys-kpi__label">Provider</span>
        <span class="sys-kpi__num sys-mono">{{ status.providerCount ?? 0 }}</span>
      </div>
      <div class="sys-kpi">
        <span class="sys-kpi__label">Models</span>
        <span class="sys-kpi__num sys-mono">{{ status.modelCount ?? 0 }}</span>
      </div>
      <div class="sys-kpi">
        <span class="sys-kpi__label">{{ t('catalogTab.lastSync') }}</span>
        <span class="sys-kpi__meta sys-mono">{{ lastSyncLabel }}</span>
      </div>
      <div v-if="status.localPath" class="sys-kpi sys-kpi--path">
        <span class="sys-kpi__label">{{ t('catalogTab.localPath') }}</span>
        <div class="sys-path-row">
          <code class="sys-path-code">{{ status.localPath }}</code>
          <q-btn
            flat
            dense
            round
            size="sm"
            icon="content_copy"
            :aria-label="t('catalogTab.copyPath')"
            @click="copyLocalPath(status.localPath)"
          >
            <q-tooltip>{{ t('catalogTab.copyPath') }}</q-tooltip>
          </q-btn>
        </div>
      </div>
    </div>

    <!-- 2. 更新策略卡片（标题栏内联操作按钮） -->
    <section class="sys-card">
      <header class="sys-card__head">
        <div class="sys-card__title-group">
          <q-icon name="sync_alt" size="18px" class="sys-card__icon" aria-hidden="true" />
          <h2 class="sys-card__title">{{ t('catalogTab.policyTitle') }}</h2>
          <button type="button" class="app-hint-btn" :aria-label="t('settingsPage.helpAria')">
            <q-icon name="error_outline" size="15px" aria-hidden="true" />
            <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="360px">
              {{ t('catalogTab.catalogHint') }}
            </q-tooltip>
          </button>
        </div>

        <div class="sys-card__actions">
          <q-btn
            flat
            dense
            round
            icon="refresh"
            :loading="loading"
            :aria-label="t('catalogTab.refresh')"
            @click="loadAll"
          >
            <q-tooltip>{{ t('catalogTab.refresh') }}</q-tooltip>
          </q-btn>
          <q-btn
            flat
            dense
            no-caps
            icon="science"
            :loading="syncing"
            :label="t('catalogTab.dryRun')"
            @click="runSync(true)"
          />
          <q-btn
            outline
            dense
            no-caps
            color="primary"
            icon="sync"
            :loading="syncing"
            :label="t('catalogTab.syncNow')"
            @click="runSync(false)"
          />
          <q-btn
            color="primary"
            unelevated
            dense
            no-caps
            icon="save"
            :loading="savingPolicy"
            :label="t('catalogTab.savePolicy')"
            @click="handleSavePolicy"
          />
        </div>
      </header>

      <div class="sys-card__body">
        <q-form ref="policyFormRef" class="sys-policy-grid" @submit.prevent="handleSavePolicy">
          <q-input
            v-model="policyForm.sourceUrl"
            class="app-glass-control sys-mono-input"
            :label="t('catalogTab.sourceUrl')"
            outlined
            dense
            hide-bottom-space
          />
          <q-select
            v-model="policyForm.syncPolicy"
            class="app-glass-control"
            :label="t('catalogTab.syncPolicy')"
            outlined
            dense
            hide-bottom-space
            emit-value
            map-options
            :options="syncPolicyOptions"
          />
          <q-input
            v-model.number="policyForm.syncIntervalHours"
            class="app-glass-control"
            type="number"
            min="1"
            max="168"
            step="1"
            :label="t('catalogTab.syncInterval')"
            outlined
            dense
            hide-bottom-space
            :rules="[
              (v) =>
                (Number.isInteger(Number(v)) && Number(v) >= 1 && Number(v) <= 168) ||
                t('catalogTab.syncIntervalInvalid'),
            ]"
          />
          <q-select
            v-model="policyForm.autoApply"
            class="app-glass-control"
            :label="t('catalogTab.autoApply')"
            outlined
            dense
            hide-bottom-space
            emit-value
            map-options
            :options="autoApplyOptions"
          />
        </q-form>

        <div v-if="status?.lastSyncSummary" class="sys-sync-summary">
          <q-icon name="history" size="14px" />
          <span>{{ t('catalogTab.recent', { summary: status.lastSyncSummary }) }}</span>
        </div>
      </div>
    </section>

    <!-- 3. 目录检视区：分段子视图（默认展开 Provider 浏览，其余按需懒加载） -->
    <section class="sys-card">
      <header class="sys-card__head sys-card__head--wrap">
        <div class="sys-seg" role="tablist">
          <button
            type="button"
            role="tab"
            class="sys-seg__btn"
            :class="{ 'is-active': activeSection === 'browse' }"
            :aria-selected="activeSection === 'browse'"
            @click="switchSection('browse')"
          >
            <q-icon name="view_list" size="15px" />
            <span>{{ t('catalogTab.sectionBrowse') }}</span>
            <span v-if="providerBrowseTotal > 0" class="sys-seg__count sys-mono">{{ providerBrowseTotal }}</span>
          </button>
          <button
            type="button"
            role="tab"
            class="sys-seg__btn"
            :class="{ 'is-active': activeSection === 'json' }"
            :aria-selected="activeSection === 'json'"
            @click="switchSection('json')"
          >
            <q-icon name="data_object" size="15px" />
            <span>{{ t('catalogTab.sectionJson') }}</span>
          </button>
          <button
            type="button"
            role="tab"
            class="sys-seg__btn"
            :class="{ 'is-active': activeSection === 'migration' }"
            :aria-selected="activeSection === 'migration'"
            @click="switchSection('migration')"
          >
            <q-icon name="compare_arrows" size="15px" />
            <span>{{ t('catalogTab.sectionMigration') }}</span>
          </button>
          <button
            type="button"
            role="tab"
            class="sys-seg__btn"
            :class="{ 'is-active': activeSection === 'logs' }"
            :aria-selected="activeSection === 'logs'"
            @click="switchSection('logs')"
          >
            <q-icon name="receipt_long" size="15px" />
            <span>{{ t('catalogTab.sectionLogs') }}</span>
            <span v-if="logs.length > 0" class="sys-seg__count sys-mono">{{ logs.length }}</span>
          </button>
        </div>

        <button type="button" class="app-hint-btn" :aria-label="t('settingsPage.helpAria')">
          <q-icon name="error_outline" size="15px" aria-hidden="true" />
          <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="360px">
            {{ activeSectionHint }}
          </q-tooltip>
        </button>
      </header>

      <div class="sys-card__body">
        <!-- 子视图 A：Provider 浏览 -->
        <div v-if="activeSection === 'browse'" class="sys-catalog-pane">
          <div class="sys-inline-toolbar">
            <q-input
              v-model="providerBrowseQ"
              class="app-glass-control sys-inline-toolbar__search"
              dense
              outlined
              clearable
              hide-bottom-space
              debounce="300"
              :placeholder="t('catalogTab.searchProvider')"
              @update:model-value="loadProviderBrowse(true)"
            >
              <template #prepend>
                <q-icon name="search" size="16px" />
              </template>
            </q-input>

            <div class="sys-inline-toolbar__right">
              <span v-if="providerBrowseRange.total > 0" class="sys-meta-time sys-mono">
                {{
                  t('catalogTab.showing', {
                    from: providerBrowseRange.from,
                    to: providerBrowseRange.to,
                    total: providerBrowseRange.total,
                  })
                }}
              </span>
              <q-btn
                flat
                dense
                round
                icon="chevron_left"
                :disable="providerBrowseOffset <= 0"
                :aria-label="t('catalogTab.prevPage')"
                @click="providerBrowsePrev"
              >
                <q-tooltip>{{ t('catalogTab.prevPage') }}</q-tooltip>
              </q-btn>
              <q-btn
                flat
                dense
                round
                icon="chevron_right"
                :disable="providerBrowseOffset + providerBrowseItems.length >= providerBrowseTotal"
                :aria-label="t('catalogTab.nextPage')"
                @click="providerBrowseNext"
              >
                <q-tooltip>{{ t('catalogTab.nextPage') }}</q-tooltip>
              </q-btn>
            </div>
          </div>

          <div v-if="providerBrowseLoading && !providerBrowseItems.length" class="sys-diag-loading">
            <q-spinner-dots color="primary" size="26px" />
          </div>

          <div v-else-if="providerBrowseItems.length" class="sys-provider-grid">
            <div v-for="p in providerBrowseItems" :key="p.id" class="sys-provider-row">
              <div class="sys-provider-row__main">
                <span class="sys-provider-row__name">{{ p.name || p.id }}</span>
                <span class="sys-provider-row__id sys-mono">{{ p.id }}</span>
              </div>
              <div class="sys-provider-row__meta">
                <span class="app-stat-chip sys-mono">{{
                  t('catalogTab.modelsCount', { count: p.modelCount ?? 0 })
                }}</span>
                <q-btn
                  flat
                  dense
                  round
                  size="sm"
                  icon="data_object"
                  :aria-label="t('catalogTab.inspectJson')"
                  @click="inspectProviderJson(p.id || '')"
                >
                  <q-tooltip>{{ t('catalogTab.inspectJson') }}</q-tooltip>
                </q-btn>
                <a
                  v-if="providerDocHref(p.doc)"
                  :href="providerDocHref(p.doc)"
                  target="_blank"
                  rel="noopener"
                  class="sys-doc-link"
                >
                  {{ t('catalogTab.docLink') }}
                </a>
              </div>
            </div>
          </div>

          <div v-else class="sys-empty-line">
            <q-icon name="dns" size="18px" />
            <span>{{ t('catalogTab.noMatchingProvider') }}</span>
          </div>
        </div>

        <!-- 子视图 B：JSON 检索 -->
        <div v-else-if="activeSection === 'json'" class="sys-catalog-pane">
          <div class="sys-inline-toolbar">
            <q-input
              :model-value="jsonFilter"
              class="app-glass-control sys-inline-toolbar__search sys-mono-input"
              dense
              outlined
              clearable
              hide-bottom-space
              debounce="300"
              :placeholder="t('catalogTab.jsonSearchPlaceholder')"
              @update:model-value="onJsonFilterChange"
            >
              <template #prepend>
                <q-icon name="search" size="16px" />
              </template>
            </q-input>

            <div class="sys-inline-toolbar__right">
              <span class="sys-meta-time sys-mono">
                {{ t('catalogTab.matched', { total: jsonSearchTotal }) }}
                <template v-if="jsonSearchBlocks.length === 1">
                  · {{ t('catalogTab.currentItem', { index: jsonSearchOffset + 1 }) }}</template
                >
              </span>
              <q-btn
                flat
                dense
                round
                icon="chevron_left"
                :disable="jsonSearchOffset <= 0"
                :aria-label="t('catalogTab.prevPage')"
                @click="jsonSearchPrev"
              >
                <q-tooltip>{{ t('catalogTab.prevPage') }}</q-tooltip>
              </q-btn>
              <q-btn
                flat
                dense
                round
                icon="chevron_right"
                :disable="jsonSearchOffset + jsonSearchLimit >= jsonSearchTotal"
                :aria-label="t('catalogTab.nextPage')"
                @click="jsonSearchNext"
              >
                <q-tooltip>{{ t('catalogTab.nextPage') }}</q-tooltip>
              </q-btn>
            </div>
          </div>

          <q-banner v-if="jsonSearchLegacyMode" dense rounded class="settings-warning-banner">
            {{ t('catalogTab.legacyModeBanner') }}
          </q-banner>
          <q-banner v-if="jsonSearchTruncated" dense rounded class="settings-info-banner">
            {{ t('catalogTab.truncatedBanner', { cap: jsonSearchCap }) }}
          </q-banner>

          <div v-if="jsonSearchLoading" class="sys-diag-loading">
            <q-spinner-dots color="primary" size="28px" />
          </div>
          <JsonCodeViewer
            v-else-if="jsonSearchDisplayText"
            :text="jsonSearchDisplayText"
            scroll-height="460px"
            @copy-success="onCopySuccess"
            @copy-error="onCopyError"
          />
          <div v-else class="sys-empty-line">
            <q-icon name="data_object" size="18px" />
            <span>{{
              jsonSearchError || (jsonSearchQuery ? t('catalogTab.noMatchResult') : t('catalogTab.noCatalogData'))
            }}</span>
          </div>
        </div>

        <!-- 子视图 C：Provider 命名对齐 -->
        <div v-else-if="activeSection === 'migration'" class="sys-catalog-pane">
          <div class="sys-inline-toolbar">
            <div class="sys-inline-toolbar__left">
              <span v-if="migrationRules.length" class="sys-meta-time sys-mono">
                {{ t('catalogTab.builtinRules', { version: migrationVersion || '—' }) }}
                <template v-if="migrationLastApplied">
                  · {{ t('catalogTab.lastApplied', { time: formatTimestamp(migrationLastApplied) }) }}
                </template>
              </span>
            </div>
            <div class="sys-inline-toolbar__right">
              <q-btn
                outline
                dense
                no-caps
                color="primary"
                icon="preview"
                :loading="loadingMigration"
                :label="t('catalogTab.previewImpact')"
                @click="loadMigrationPreview"
              />
              <q-btn
                color="primary"
                unelevated
                dense
                no-caps
                icon="done_all"
                :loading="applyingMigration"
                :disable="!migrationItems?.length"
                :label="t('catalogTab.applyMigration')"
                @click="runApplyMigration"
              />
            </div>
          </div>

          <div v-if="migrationItems?.length" class="sys-migration-list">
            <div v-for="item in migrationItems" :key="item.legacyProvider" class="sys-migration-row">
              <div class="sys-migration-row__pair sys-mono">
                <span>{{ item.legacyProvider }}</span>
                <q-icon name="arrow_forward" size="14px" />
                <strong>{{ item.catalogProvider }}</strong>
              </div>
              <div class="sys-migration-row__stats sys-mono">
                LLM {{ item.llmRows ?? 0 }} · Agent {{ item.agents ?? 0 }} · Session {{ item.sessions ?? 0 }} · Eval
                {{ item.evalFields ?? 0 }} · Runtime {{ item.runtimeSettings ?? 0 }} · Skill {{ item.skills ?? 0 }} ·
                Embed {{ item.knowledgeEmbed ?? 0 }} · Research {{ item.webResearch ?? 0 }}
              </div>
            </div>
          </div>
          <div v-else-if="migrationLoaded" class="sys-empty-line">
            <q-icon name="check_circle_outline" size="18px" />
            <span>{{ t('catalogTab.noMigration') }}</span>
          </div>

          <div v-if="migrationRules.length" class="sys-rules-grid">
            <div v-for="rule in migrationRules" :key="rule.legacy" class="sys-rule-pill sys-mono">
              <span class="sys-rule-pill__from">{{ rule.legacy }}</span>
              <q-icon name="east" size="13px" />
              <span class="sys-rule-pill__to">{{ rule.catalog }}</span>
            </div>
          </div>
        </div>

        <!-- 子视图 D：同步日志 -->
        <div v-else class="sys-catalog-pane">
          <div v-if="logs.length" class="sys-log-list">
            <div v-for="entry in logs" :key="entry.id" class="sys-log-row">
              <div class="sys-log-row__main">
                <div class="sys-log-row__top">
                  <span class="sys-log-row__time sys-mono">{{ formatTimestamp(entry.startedAt) }}</span>
                  <span class="sys-log-row__id sys-mono">{{ entry.id }}</span>
                </div>
                <div class="sys-log-row__msg">{{ entry.message || '—' }}</div>
              </div>
              <AppStatusChip :status="entry.status || 'unknown'" />
            </div>
          </div>
          <div v-else class="sys-empty-line">
            <q-icon name="receipt_long" size="18px" />
            <span>{{ t('catalogTab.noSyncLogs') }}</span>
          </div>
        </div>
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue';
import type { QForm } from 'quasar';
import { useQuasar } from 'quasar';
import { useModelCatalogTab } from '../features/model-catalog/useModelCatalogTab';
import AppStatusChip from '../components/common/AppStatusChip.vue';
import JsonCodeViewer from '../components/common/JsonCodeViewer.vue';

type CatalogSection = 'browse' | 'json' | 'migration' | 'logs';
const activeSection = ref<CatalogSection>('browse');
const policyFormRef = ref<QForm | null>(null);
const $q = useQuasar();

const {
  loading,
  savingPolicy,
  syncing,
  error,
  status,
  policyForm,
  logs,
  loadingMigration,
  applyingMigration,
  migrationLoaded,
  migrationItems,
  migrationRules,
  migrationVersion,
  migrationLastApplied,
  providerBrowseQ,
  providerBrowseItems,
  providerBrowseTotal,
  providerBrowseOffset,
  providerBrowseLoading,
  providerBrowseRange,
  jsonFilter,
  jsonSearchBlocks,
  jsonSearchTotal,
  jsonSearchOffset,
  jsonSearchLimit,
  jsonSearchCap,
  jsonSearchLoading,
  jsonSearchError,
  jsonSearchLegacyMode,
  jsonSearchTruncated,
  syncPolicyOptions,
  autoApplyOptions,
  lastSyncLabel,
  jsonSearchDisplayText,
  jsonSearchQuery,
  formatTimestamp,
  loadAll,
  savePolicy,
  runSync,
  loadMigrationPreview,
  ensureMigrationRulesLoaded,
  runApplyMigration,
  loadProviderBrowse,
  providerBrowsePrev,
  providerBrowseNext,
  providerDocHref,
  onJsonFilterChange,
  ensureJsonLoaded,
  jsonSearchPrev,
  jsonSearchNext,
  t,
  onCopySuccess,
  onCopyError,
} = useModelCatalogTab();

const activeSectionHint = computed(() => {
  switch (activeSection.value) {
    case 'json':
      return t('catalogTab.jsonBrowseHint');
    case 'migration':
      return t('catalogTab.migrationHint');
    case 'logs':
      return t('catalogTab.syncLogsTitle');
    default:
      return t('catalogTab.browseHint');
  }
});

function switchSection(next: CatalogSection) {
  activeSection.value = next;
  if (next === 'json') {
    void ensureJsonLoaded();
  } else if (next === 'migration') {
    void ensureMigrationRulesLoaded();
  }
}

function inspectProviderJson(providerId: string) {
  activeSection.value = 'json';
  onJsonFilterChange(providerId);
}

async function handleSavePolicy() {
  await savePolicy(() => (policyFormRef.value ? policyFormRef.value.validate() : true));
}

async function copyLocalPath(path?: string) {
  if (!path) return;
  try {
    await navigator.clipboard.writeText(path);
    $q.notify({ type: 'positive', message: t('catalogTab.pathCopied'), timeout: 1200 });
  } catch {
    onCopyError('复制失败');
  }
}
</script>
