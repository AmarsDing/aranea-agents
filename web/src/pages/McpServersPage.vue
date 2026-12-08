<template>
  <q-page class="app-standard-page cap-page mcp-page">
    <Teleport defer to="#app-tab-actions">
      <q-btn
        flat
        dense
        round
        icon="share"
        :title="t('cap.mcp.hubConnect.openBtn')"
        :aria-label="t('cap.mcp.hubConnect.openBtn')"
        @click="hubConnectOpen = true"
      />
      <q-btn
        outline
        dense
        no-caps
        color="primary"
        icon="data_object"
        :label="t('cap.mcp.import.openBtn')"
        @click="openWizard('json')"
      />
      <q-btn
        flat
        dense
        round
        icon="refresh"
        :title="t('cap.common.refresh')"
        :aria-label="t('cap.common.refresh')"
        :loading="loading"
        @click="loadRows(true)"
      />
      <q-btn
        unelevated
        dense
        no-caps
        color="primary"
        icon="add"
        :label="t('cap.mcp.create')"
        @click="openWizard('presets')"
      />
    </Teleport>

    <!-- 顶部分段视图切换：服务器管理 | MCP Hub 按需工具发现 -->
    <div v-if="showMcpHubPanel" class="mcp-view-bar">
      <div class="cap-seg" role="tablist" :aria-label="t('cap.mcp.viewSwitchLabel')">
        <button
          type="button"
          role="tab"
          :aria-selected="activeView === 'servers'"
          :aria-pressed="activeView === 'servers'"
          @click="activeView = 'servers'"
        >
          {{ t('cap.mcp.viewServers') }}
          <span class="mcp-view-bar__count cap-mono">{{ totalServerCount }}</span>
        </button>
        <button
          type="button"
          role="tab"
          :aria-selected="activeView === 'hub'"
          :aria-pressed="activeView === 'hub'"
          @click="activeView = 'hub'"
        >
          {{ t('cap.mcp.viewHub') }}
        </button>
      </div>
      <q-btn
        flat
        dense
        no-caps
        size="sm"
        color="primary"
        icon="bolt"
        data-test="mcp-open-grant"
        :label="grantButtonLabel"
        @click="grantDialogOpen = true"
      />
    </div>

    <!-- 视图 B：MCP Hub 聚合检索与双向连接 -->
    <template v-if="activeView === 'hub' && showMcpHubPanel">
      <McpHubDiscoveryPanel embedded />
    </template>

    <!-- 视图 A：MCP 服务器管理 -->
    <template v-else>
      <template v-if="totalServerCount > 0 || filtersActive">
        <CapStats :stats="stats" :label="t('cap.common.statsLabel')" :active="activeStatKey" @pick="onPickStat" />

        <!-- 有可用服务器却没有 Agent 开 MCP：提示一键授权 -->
        <div v-if="showUnusedWarning" class="cap-note" role="note">
          <q-icon name="warning_amber" size="16px" aria-hidden="true" />
          <span class="cap-note__body">{{ t('shell.mcp.unusedWarning') }}</span>
          <q-btn
            flat
            dense
            no-caps
            color="primary"
            icon="bolt"
            :label="t('cap.mcp.grant.openBtn')"
            @click="grantDialogOpen = true"
          />
        </div>
        <p v-else-if="mcpGuideVisible" class="cap-note cap-note--info" role="note">
          <q-icon name="info" size="16px" aria-hidden="true" />
          <span class="cap-note__body">{{ t('shell.mcp.guide') }}</span>
          <q-btn
            flat
            dense
            round
            size="sm"
            icon="close"
            :aria-label="t('shell.mcp.dismissGuide')"
            @click="dismissMcpGuide"
          />
        </p>

        <div class="cap-bar" role="search">
          <q-input
            v-model="search"
            class="cap-bar__search"
            dense
            outlined
            clearable
            debounce="200"
            :placeholder="t('shell.mcp.searchPlaceholder')"
            :aria-label="t('shell.mcp.searchPlaceholder')"
          >
            <template #prepend><q-icon name="search" size="18px" /></template>
          </q-input>

          <div class="cap-seg" role="group" :aria-label="t('cap.common.statusFilter')">
            <button
              v-for="opt in statusSegments"
              :key="opt.value"
              type="button"
              :aria-pressed="statusFilter === opt.value"
              @click="statusFilter = opt.value"
            >
              {{ opt.label }}
            </button>
          </div>

          <q-select
            v-model="transportFilter"
            dense
            outlined
            clearable
            emit-value
            map-options
            options-dense
            :label="t('cap.mcp.transport')"
            :options="transportFilterOptions"
          />

          <span class="cap-bar__spacer" />

          <q-btn
            v-if="filtersActive"
            flat
            dense
            no-caps
            icon="filter_alt_off"
            :label="t('cap.common.reset')"
            @click="resetFilters"
          />
        </div>
      </template>

      <AppStatePanel v-if="pageState === 'loading'" variant="loading" :rows="5" />
      <AppStatePanel
        v-else-if="pageState === 'error'"
        variant="error"
        :title="error"
        :action-label="t('shell.common.retry')"
        action-icon="refresh"
        @action="loadRows(true)"
      />
      <AppStatePanel v-else-if="pageState === 'forbidden'" variant="forbidden" />
      <AppStatePanel
        v-else-if="pageState === 'empty' && filtersActive"
        variant="empty"
        icon="hub"
        :title="t('cap.mcp.emptyFiltered')"
        :action-label="t('cap.common.reset')"
        action-icon="filter_alt_off"
        @action="resetFilters"
      />

      <!-- 空态重构：65:35 非对称主从工作台（左侧精选模板一键接入 + 右侧极速导入与 Agent 授权） -->
      <section v-else-if="pageState === 'empty'" class="mcp-empty-grid" :aria-label="t('cap.mcp.emptyTitle')">
        <!-- 主区（65%）：精选 MCP 预设模板 -->
        <div class="cap-section mcp-empty-main">
          <div class="cap-section__head">
            <span class="cap-card__icon" aria-hidden="true"><q-icon name="apps" size="18px" /></span>
            <div class="cap-section__text">
              <h2 class="cap-section__title">{{ t('cap.mcp.emptyTitle') }}</h2>
              <p class="cap-section__hint">{{ t('cap.mcp.emptyDesc') }}</p>
            </div>
            <q-btn
              flat
              dense
              no-caps
              color="primary"
              :label="t('cap.mcp.presets.viewAll', { n: MCP_PRESETS.length })"
              @click="openWizard('presets')"
            />
          </div>

          <div class="cap-seg" role="group" :aria-label="t('cap.mcp.presets.categoryLabel')">
            <button
              v-for="cat in MCP_PRESET_CATEGORIES"
              :key="cat.value"
              type="button"
              :aria-pressed="emptyCategory === cat.value"
              @click="emptyCategory = cat.value"
            >
              {{ t(cat.labelKey) }}
            </button>
          </div>

          <div class="mcp-empty-presets">
            <button
              v-for="preset in featuredPresets"
              :key="preset.id"
              type="button"
              class="mcp-preset-tile"
              @click="openPreset(preset.id)"
            >
              <div class="mcp-preset-tile__head">
                <span class="mcp-preset-tile__icon" aria-hidden="true">
                  <q-icon :name="preset.icon" size="18px" />
                </span>
                <span class="mcp-preset-tile__name">{{ t(preset.nameKey) }}</span>
                <span class="cap-tag">{{ t(preset.badgeKey) }}</span>
              </div>
              <p class="mcp-preset-tile__desc">{{ t(preset.descKey) }}</p>
              <div class="mcp-preset-tile__foot">
                <span class="cap-mono">
                  {{
                    preset.transport === 'stdio'
                      ? `stdio · ${preset.runtime}`
                      : preset.transport === 'sse'
                        ? 'SSE'
                        : 'Streamable HTTP'
                  }}
                </span>
                <span class="mcp-preset-tile__cta">{{ t('cap.mcp.presets.quickAdd') }} →</span>
              </div>
            </button>
          </div>

          <div v-if="runtimes.length" class="mcp-runtime-strip" :aria-label="t('cap.mcp.runtimes.label')">
            <span class="mcp-runtime-strip__label">{{ t('cap.mcp.runtimes.hostLabel') }}</span>
            <span
              v-for="rt in runtimes"
              :key="rt.name"
              class="mcp-runtime-pill cap-mono"
              :class="rt.available ? 'mcp-runtime-pill--ok' : 'mcp-runtime-pill--miss'"
              :title="
                rt.available ? `${rt.path}${rt.version ? ` (${rt.version})` : ''}` : t('cap.mcp.runtimes.missing')
              "
            >
              <i class="cap-dot" :class="rt.available ? 'cap-dot--ok' : 'cap-dot--off'" aria-hidden="true" />
              {{ rt.name }}
            </span>
          </div>
        </div>

        <!-- 辅区（35%）：极速导入双通道 + Agent 授权现状 -->
        <aside class="mcp-empty-side">
          <div class="cap-section mcp-side-card">
            <div class="mcp-side-card__head">
              <span class="mcp-preset-tile__icon" aria-hidden="true"><q-icon name="data_object" size="18px" /></span>
              <div>
                <h3 class="mcp-side-card__title">{{ t('cap.mcp.import.sideTitle') }}</h3>
                <p class="mcp-side-card__desc">{{ t('cap.mcp.import.sideDesc') }}</p>
              </div>
            </div>
            <q-btn
              outline
              dense
              no-caps
              color="primary"
              icon="content_paste"
              :label="t('cap.mcp.import.pasteBtn')"
              @click="openWizard('json')"
            />
          </div>

          <div class="cap-section mcp-side-card">
            <div class="mcp-side-card__head">
              <span class="mcp-preset-tile__icon" aria-hidden="true"><q-icon name="auto_fix_high" size="18px" /></span>
              <div>
                <h3 class="mcp-side-card__title">{{ t('cap.mcp.wizard.quickSideTitle') }}</h3>
                <p class="mcp-side-card__desc">{{ t('cap.mcp.wizard.quickSideDesc') }}</p>
              </div>
            </div>
            <q-input
              v-model="emptyQuickInput"
              dense
              outlined
              :placeholder="t('cap.mcp.wizard.quickPlaceholder')"
              @keyup.enter="openQuickInput"
            />
            <q-btn
              outline
              dense
              no-caps
              color="primary"
              icon="arrow_forward"
              :label="t('cap.mcp.wizard.quickParseBtn')"
              :disable="!emptyQuickInput.trim()"
              @click="openQuickInput"
            />
          </div>

          <div class="cap-section mcp-side-card">
            <div class="mcp-side-card__head">
              <span class="mcp-preset-tile__icon" aria-hidden="true"><q-icon name="smart_toy" size="18px" /></span>
              <div>
                <h3 class="mcp-side-card__title">{{ t('cap.mcp.step3') }}</h3>
                <p class="mcp-side-card__desc">
                  {{
                    usageEnabledAgents != null
                      ? t('cap.mcp.optedInNoServer', { n: usageEnabledAgents, total: usageTotalAgents ?? '—' })
                      : t('cap.mcp.step3Desc')
                  }}
                </p>
              </div>
            </div>
            <q-btn
              flat
              dense
              no-caps
              color="primary"
              icon="bolt"
              :label="t('cap.mcp.grant.manageBtn')"
              @click="grantDialogOpen = true"
            />
          </div>
        </aside>
      </section>

      <template v-else>
        <AppStatePanel
          v-if="pageState === 'partial'"
          variant="partial"
          dense
          :description="error"
          :action-label="t('shell.common.retry')"
          action-icon="refresh"
          @action="loadRows(true)"
        />
        <McpServersTable
          :rows="pagedRows"
          :loading="loading"
          :total="total"
          :testing-id="testingId"
          :toggling-id="togglingId"
          :active-id="detailOpen ? detailServer?.id : ''"
          :health-tone="healthTone"
          :health-tooltip="healthTooltip"
          @inspect="openDetail"
          @edit="openEdit"
          @delete="confirmDelete"
          @test="testRow"
          @credentials="openCredentials"
          @toggle-enabled="toggleEnabled"
        />

        <AppRegistryPagination
          v-model:page="page"
          v-model:page-size="pageSize"
          :page-max="pageMax"
          :total="total"
          :loading="loading"
          :label="t('shell.mcp.paginationUnit')"
          :page-size-options="[10, 20, 50]"
        />
      </template>
    </template>

    <McpServerDetailDrawer
      :open="detailOpen"
      :server="detailServer"
      :initial-tab="detailTab"
      :testing="Boolean(detailServer && testingId === detailServer.id)"
      @close="closeDetail"
      @edit="openEdit"
      @test="testRow"
      @credentials="openCredentials"
      @open-grant="grantDialogOpen = true"
      @updated="loadRows()"
    />

    <McpServerFormDialog
      v-model="editorOpen"
      :row="editingRow"
      :initial-mode="wizardMode"
      :initial-preset-id="wizardPresetId"
      :initial-quick-input="wizardQuickInput"
      :existing-keys="existingKeys"
      :runtimes="runtimes"
      @saved="handleServerSaved"
      @tested="handleServerTested"
    />
    <McpAgentGrantDialog v-model="grantDialogOpen" @granted="loadRows()" />
    <McpHubConnectDialog v-model="hubConnectOpen" />
    <McpUserCredentialDialog
      v-model="credDialogOpen"
      :mcp-server-id="credServer?.id ?? ''"
      :server-label="credServer?.name || credServer?.key || ''"
      :user-id="credUserId"
      :user-label="credUserLabel"
      @saved="loadRows"
    />
  </q-page>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import AppRegistryPagination from '../components/layout/AppRegistryPagination.vue';
import AppStatePanel from '../components/common/AppStatePanel.vue';
import CapStats from '../components/capability/CapStats.vue';
import type { CapTone } from '../components/capability/capTypes';
import McpServersTable from '../components/mcp/McpServersTable.vue';
import McpAgentGrantDialog from '../features/mcp/McpAgentGrantDialog.vue';
import McpHubConnectDialog from '../features/mcp/McpHubConnectDialog.vue';
import McpHubDiscoveryPanel from '../features/mcp/McpHubDiscoveryPanel.vue';
import McpServerDetailDrawer from '../features/mcp/McpServerDetailDrawer.vue';
import McpServerFormDialog, { type McpWizardMode } from '../features/mcp/McpServerFormDialog.vue';
import McpUserCredentialDialog from '../features/mcp/McpUserCredentialDialog.vue';
import { MCP_PRESETS, MCP_PRESET_CATEGORIES, type McpPresetCategory } from '../features/mcp/presets';
import { canManageExtensions } from '../features/extensions/permissions';
import { useMcpServersPage } from '../features/mcp/useMcpServersPage';
import { useMcpGuide } from '../features/mcp/useMcpGuide';
import { parseJSON } from '../features/mcp/utils';
import type { McpServerMetadata, McpServerRow } from '../features/mcp/types';
import { useNavStore } from '../stores/nav';
import { resolvePageState } from './pageState';

const { t } = useI18n();
const { mcpGuideVisible, dismissMcpGuide } = useMcpGuide();
const grantDialogOpen = ref(false);
const hubConnectOpen = ref(false);
const activeView = ref<'servers' | 'hub'>('servers');

const wizardMode = ref<McpWizardMode>('presets');
const wizardPresetId = ref('');
const wizardQuickInput = ref('');
const emptyCategory = ref<McpPresetCategory>('all');
const emptyQuickInput = ref('');

const {
  search,
  transportFilter,
  statusFilter,
  filtersActive,
  resetFilters,
  loading,
  error,
  forbidden,
  testingId,
  togglingId,
  editorOpen,
  editingRow,
  detailOpen,
  detailServer,
  detailTab,
  credDialogOpen,
  credServer,
  credUserId,
  credUserLabel,
  enabledCount,
  filteredRows,
  usageEnabledAgents,
  usageTotalAgents,
  usageSummary,
  usageSummaryText,
  showUnusedWarning,
  total,
  totalServerCount,
  runtimes,
  existingKeys,
  page,
  pageSize,
  pageMax,
  pagedRows,
  loadRows,
  openCreate,
  openEdit,
  openDetail,
  closeDetail,
  openCredentials,
  testRow,
  toggleEnabled,
  confirmDelete,
  healthTone,
  healthTooltip,
} = useMcpServersPage();

function openWizard(mode: McpWizardMode) {
  wizardMode.value = mode;
  wizardPresetId.value = '';
  wizardQuickInput.value = '';
  openCreate();
}

function openPreset(presetId: string) {
  wizardMode.value = 'presets';
  wizardPresetId.value = presetId;
  wizardQuickInput.value = '';
  openCreate();
}

function openQuickInput() {
  const val = emptyQuickInput.value.trim();
  if (!val) return;
  wizardMode.value = 'manual';
  wizardPresetId.value = '';
  wizardQuickInput.value = val;
  emptyQuickInput.value = '';
  openCreate();
}

const featuredPresets = computed(() => {
  const list =
    emptyCategory.value === 'all' ? MCP_PRESETS : MCP_PRESETS.filter((p) => p.category === emptyCategory.value);
  return list.slice(0, 6);
});

const statusSegments = computed(() => [
  { value: 'all' as const, label: t('cap.common.all') },
  { value: 'enabled' as const, label: t('cap.mcp.stats.enabled') },
  { value: 'error' as const, label: t('cap.mcp.healthError') },
  { value: 'disabled' as const, label: t('cap.common.disabled') },
]);

const transportFilterOptions = [
  { label: 'Streamable HTTP', value: 'streamable' },
  { label: 'SSE', value: 'sse' },
  { label: 'stdio', value: 'stdio' },
];

const grantButtonLabel = computed(() =>
  usageEnabledAgents.value != null && usageTotalAgents.value != null
    ? `${t('cap.mcp.grant.manageBtn')} (${usageEnabledAgents.value}/${usageTotalAgents.value})`
    : t('cap.mcp.grant.manageBtn'),
);

async function handleServerSaved(_row: McpServerRow) {
  const wasCreate = !editingRow.value;
  await loadRows();
  if (wasCreate && usageEnabledAgents.value === 0) {
    grantDialogOpen.value = true;
  }
}

async function handleServerTested() {
  const wasCreate = !editingRow.value;
  await loadRows();
  if (wasCreate && usageEnabledAgents.value === 0) {
    grantDialogOpen.value = true;
  }
}

// 优先使用后端全量汇总统计（避免跨页漏算），缺省时回退到当前页。
const stats = computed(() => {
  const metas = pagedRows.value.map((row) => parseJSON<McpServerMetadata>(row.metadata_json, {}));
  const summary = usageSummary.value;
  const totalCount = summary?.total_server_count ?? total.value;
  const healthy = summary?.healthy_server_count ?? metas.filter((m) => m.health_status === 'ok').length;
  const broken = summary?.error_server_count ?? metas.filter((m) => m.health_status === 'error').length;
  const tools =
    summary?.total_tool_count ?? metas.reduce((n, m) => n + (typeof m.tool_count === 'number' ? m.tool_count : 0), 0);
  const denom = totalCount || pagedRows.value.length;
  const adoption =
    usageEnabledAgents.value == null || usageTotalAgents.value == null
      ? '—'
      : `${usageEnabledAgents.value} / ${usageTotalAgents.value}`;
  return [
    { key: 'total', label: t('cap.mcp.stats.total'), value: totalCount, clickable: true },
    { key: 'enabled', label: t('cap.mcp.stats.enabled'), value: enabledCount.value, clickable: true },
    {
      key: 'health',
      label: t('cap.mcp.stats.health'),
      value: `${healthy} / ${denom}`,
      tone: (broken > 0 ? 'alert' : denom > 0 && healthy === denom ? 'ok' : 'pending') as CapTone,
      clickable: broken > 0,
    },
    { key: 'tools', label: t('cap.mcp.stats.tools'), value: tools },
    {
      key: 'agents',
      label: t('cap.mcp.stats.agents'),
      value: adoption,
      hint: usageSummaryText.value,
      tone: (showUnusedWarning.value ? 'watch' : undefined) as CapTone | undefined,
      clickable: true,
    },
  ];
});

const activeStatKey = computed(() => {
  if (statusFilter.value === 'enabled') return 'enabled';
  if (statusFilter.value === 'error') return 'health';
  return '';
});

function onPickStat(key: string) {
  if (key === 'total') {
    statusFilter.value = 'all';
  } else if (key === 'enabled') {
    statusFilter.value = statusFilter.value === 'enabled' ? 'all' : 'enabled';
  } else if (key === 'health') {
    statusFilter.value = statusFilter.value === 'error' ? 'all' : 'error';
  } else if (key === 'agents') {
    grantDialogOpen.value = true;
  }
}

const pageState = computed(() =>
  resolvePageState({
    loading: loading.value,
    error: error.value,
    count: filteredRows.value.length,
    forbidden: forbidden.value,
  }),
);

const nav = useNavStore();
const showMcpHubPanel = computed(
  () =>
    canManageExtensions(nav.permissions, nav.loaded) &&
    pageState.value !== 'forbidden' &&
    pageState.value !== 'loading',
);
</script>

<style scoped lang="sass">
.mcp-view-bar
  display: flex
  flex-wrap: wrap
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-2)

.mcp-view-bar__count
  margin-left: 4px
  font-size: var(--nt-fs-micro)
  opacity: 0.8

.mcp-empty-grid
  display: grid
  grid-template-columns: minmax(0, 1.85fr) minmax(280px, 1fr)
  gap: var(--nt-space-4)
  align-items: start

@media (max-width: 960px)
  .mcp-empty-grid
    grid-template-columns: minmax(0, 1fr)

.mcp-empty-presets
  display: grid
  grid-template-columns: repeat(auto-fill, minmax(min(100%, 230px), 1fr))
  gap: var(--nt-space-3)

.mcp-preset-tile
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)
  padding: var(--nt-space-3)
  border-radius: var(--nt-radius-m)
  border: 1px solid var(--nt-border-1)
  background: var(--nt-tile-bg)
  color: inherit
  font: inherit
  text-align: left
  cursor: pointer
  transition: border-color var(--nt-transition), background-color var(--nt-transition), transform var(--nt-transition)

  &:hover
    border-color: var(--nt-accent-border)
    background: var(--nt-tile-hover)
    transform: translateY(-1px)

  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 2px

.mcp-preset-tile__head
  display: flex
  align-items: center
  gap: var(--nt-space-2)

.mcp-preset-tile__icon
  display: inline-flex
  flex: none
  align-items: center
  justify-content: center
  width: 32px
  height: 32px
  border-radius: var(--nt-radius-s)
  background: var(--nt-accent-soft)
  color: var(--nt-accent)

.mcp-preset-tile__name
  flex: 1
  min-width: 0
  color: var(--nt-text-0)
  font-size: var(--nt-fs-panel)
  font-weight: 600
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap

.mcp-preset-tile__desc
  margin: 0
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  line-height: 1.5
  display: -webkit-box
  -webkit-line-clamp: 2
  -webkit-box-orient: vertical
  overflow: hidden

.mcp-preset-tile__foot
  display: flex
  align-items: center
  justify-content: space-between
  margin-top: auto
  padding-top: var(--nt-space-2)
  border-top: 1px solid var(--nt-border-0)
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)

.mcp-preset-tile__cta
  color: var(--nt-accent)
  font-weight: 500

.mcp-runtime-strip
  display: flex
  flex-wrap: wrap
  align-items: center
  gap: var(--nt-space-2)
  padding-top: var(--nt-space-2)
  border-top: 1px solid var(--nt-border-0)

.mcp-runtime-strip__label
  color: var(--nt-text-3)
  font-size: var(--nt-fs-caption)

.mcp-runtime-pill
  display: inline-flex
  align-items: center
  gap: 6px
  padding: 2px var(--nt-space-2)
  border-radius: var(--nt-radius-pill)
  border: 1px solid var(--nt-border-1)
  background: var(--nt-data-inset)
  font-size: var(--nt-fs-micro)
  color: var(--nt-text-1)

.mcp-runtime-pill--miss
  color: var(--nt-text-3)

.mcp-empty-side
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)

.mcp-side-card
  align-items: stretch

.mcp-side-card__head
  display: flex
  align-items: flex-start
  gap: var(--nt-space-3)

.mcp-side-card__title
  margin: 0
  color: var(--nt-text-0)
  font-size: var(--nt-fs-panel)
  font-weight: 600

.mcp-side-card__desc
  margin: 4px 0 0
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  line-height: 1.5
</style>
