<template>
  <q-page class="app-standard-page cap-page plugins-page">
    <CapStats :stats="stats" :label="t('cap.common.statsLabel')" :active="activeStat" @pick="onPickStat" />

    <div class="cap-bar" role="search">
      <q-input
        v-model="search"
        class="cap-bar__search"
        dense
        outlined
        clearable
        debounce="250"
        :placeholder="t('cap.plugins.searchPlaceholder')"
        :aria-label="t('cap.plugins.searchPlaceholder')"
      >
        <template #prepend><q-icon name="search" size="18px" /></template>
      </q-input>
      <div class="cap-seg" role="group" :aria-label="t('cap.common.statusFilter')">
        <button
          v-for="opt in statusSegments"
          :key="String(opt.value)"
          type="button"
          :aria-pressed="enabled === opt.value"
          @click="enabled = opt.value"
        >
          {{ opt.label }}
        </button>
      </div>
      <q-select
        v-model="category"
        dense
        outlined
        clearable
        emit-value
        map-options
        options-dense
        :label="t('cap.plugins.category')"
        :options="localizedCategoryOptions"
      />
      <q-select
        v-model="callbackPoint"
        dense
        outlined
        clearable
        emit-value
        map-options
        options-dense
        :label="t('cap.plugins.hookPoint')"
        :options="callbackPointOptions"
      />
      <q-btn
        v-if="filtersActive"
        flat
        dense
        round
        icon="filter_alt_off"
        :aria-label="t('cap.common.reset')"
        @click="resetFilters"
      >
        <q-tooltip>{{ t('cap.common.reset') }}</q-tooltip>
      </q-btn>
      <span class="cap-bar__spacer" />
      <div class="cap-bar__actions">
        <q-btn
          v-if="securityOffPlugins.length"
          flat
          dense
          no-caps
          class="cap-bar__issue-btn"
          icon="gpp_maybe"
          :label="t('cap.plugins.securityAlert.btnLabel', { count: securityOffPlugins.length })"
          :aria-label="t('cap.plugins.securityAlert.btnTooltip', { count: securityOffPlugins.length })"
          @click="securityAlertOpen = true"
        >
          <q-tooltip>{{ t('cap.plugins.securityAlert.btnTooltip', { count: securityOffPlugins.length }) }}</q-tooltip>
        </q-btn>
        <q-btn
          flat
          dense
          round
          icon="refresh"
          :aria-label="t('cap.common.refresh')"
          :loading="loading"
          @click="() => loadRows()"
        >
          <q-tooltip>{{ t('cap.common.refresh') }}</q-tooltip>
        </q-btn>
      </div>
    </div>

    <AppStatePanel v-if="pageState === 'loading'" variant="loading" :rows="5" />
    <AppStatePanel
      v-else-if="pageState === 'error'"
      variant="error"
      :title="error"
      :action-label="t('pluginsPage.retry')"
      action-icon="refresh"
      @action="() => loadRows()"
    />
    <AppStatePanel v-else-if="pageState === 'forbidden'" variant="forbidden" />
    <AppStatePanel
      v-else-if="pageState === 'empty'"
      variant="empty"
      icon="extension"
      :title="t('cap.plugins.emptyTitle')"
      :action-label="filtersActive ? t('cap.common.reset') : ''"
      action-icon="filter_alt_off"
      @action="resetFilters"
    />

    <template v-else>
      <AppStatePanel
        v-if="pageState === 'partial'"
        variant="partial"
        dense
        :description="error"
        :action-label="t('pluginsPage.retry')"
        action-icon="refresh"
        @action="() => loadRows()"
      />
      <PluginsTable
        shell
        :rows="rows"
        :loading="loading"
        :toggling-id="togglingId"
        :active-id="detailOpen ? detailTarget?.id : ''"
        :agent-options="agentOptions"
        @toggle-enabled="toggleEnabled"
        @view-detail="openDetail"
        @edit-config="openConfig"
      />

      <AppRegistryPagination
        v-model:page="page"
        v-model:page-size="pageSize"
        :page-max="pageMax"
        :total="total"
        :loading="loading"
        :label="t('pluginsPage.paginationLabel')"
      />
    </template>

    <!-- 安全类插件未启用告警弹框（收敛原首屏大段横幅，支持逐项/一键开启） -->
    <AppDialog
      v-model="securityAlertOpen"
      position="standard"
      size="md"
      icon="gpp_maybe"
      :title="t('cap.plugins.securityAlert.dialogTitle')"
      :subtitle="t('cap.plugins.securityAlert.dialogSubtitle', { count: securityOffPlugins.length })"
    >
      <div class="plugin-alert-dialog">
        <ul v-if="securityOffPlugins.length" class="plugin-alert-list" role="list">
          <li v-for="item in securityOffPlugins" :key="item.id" class="plugin-alert-list__item">
            <span class="plugin-alert-list__icon" :class="`cap-tone--${riskTone(item.risk_level)}`" aria-hidden="true">
              <q-icon name="shield" size="18px" />
            </span>
            <div class="plugin-alert-list__body">
              <div class="plugin-alert-list__head">
                <span class="plugin-alert-list__name">{{ item.name }}</span>
                <span class="plugin-alert-list__key cap-mono">{{ item.key }}</span>
                <span class="cap-tag" :class="`cap-tag--${riskTone(item.risk_level)}`">
                  {{ t('cap.common.risk') }} · {{ riskText(item.risk_level) }}
                </span>
              </div>
              <p class="plugin-alert-list__gap">{{ securityGapText(item) }}</p>
            </div>
            <div class="plugin-alert-list__actions">
              <q-btn
                flat
                dense
                round
                size="sm"
                icon="open_in_new"
                :aria-label="t('plugins.actionViewDetail')"
                :disable="!item.permissions?.can_view"
                @click="inspectFromAlert(item)"
              >
                <q-tooltip>{{ t('plugins.actionViewDetail') }}</q-tooltip>
              </q-btn>
              <q-btn
                unelevated
                dense
                no-caps
                size="sm"
                color="primary"
                icon="power_settings_new"
                :label="t('cap.plugins.securityAlert.enableOne')"
                :loading="togglingId === item.id"
                :disable="!item.permissions?.can_toggle || enablingSecurityBatch"
                @click="toggleEnabled(item, true)"
              />
            </div>
          </li>
        </ul>

        <p class="cap-note cap-note--info" role="note">
          <q-icon name="info_outline" size="16px" aria-hidden="true" />
          <span class="cap-note__body">{{ t('cap.plugins.securityOffBase') }}</span>
        </p>
      </div>

      <template #actions>
        <q-btn flat no-caps :label="t('shell.common.close')" @click="securityAlertOpen = false" />
        <q-btn
          v-if="toggleableSecurityOff.length > 1"
          unelevated
          no-caps
          color="primary"
          icon="verified_user"
          :label="t('cap.plugins.securityAlert.enableAll', { count: toggleableSecurityOff.length })"
          :loading="enablingSecurityBatch"
          @click="enableSecurityBatch(toggleableSecurityOff)"
        />
      </template>
    </AppDialog>

    <PluginDetailDialog
      v-model:open="detailOpen"
      v-model:scope-mode="scopeMode"
      v-model:scope-agent-id="scopeAgentId"
      :target="detailTarget"
      :agent-options="agentOptions"
      :toggling="Boolean(detailTarget && togglingId === detailTarget.id)"
      :saving-scope="savingScope"
      :bumping-sort="bumpingSort"
      :recent-runs="recentRuns"
      :runs-loading="runsLoading"
      :runs-error="runsError"
      @toggle-enabled="(next) => detailTarget && toggleEnabled(detailTarget, next)"
      @edit-config="() => detailTarget && openConfig(detailTarget)"
      @bump-sort="(delta) => detailTarget && bumpSort(detailTarget, delta)"
      @save-scope="saveScope"
      @load-runs="() => detailTarget && loadRecentRuns(detailTarget.key)"
    />

    <PluginConfigDialog
      v-model:open="configOpen"
      v-model:config-text="configText"
      v-model:mode="configMode"
      :target="configTarget"
      :config-error="configError"
      :saving="savingConfig"
      @save="saveConfig"
      @validation-error="onSchemaValidationError"
    />
  </q-page>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import AppDialog from '../components/common/AppDialog.vue';
import AppStatePanel from '../components/common/AppStatePanel.vue';
import CapStats from '../components/capability/CapStats.vue';
import { formatCount, riskTone, type CapTone } from '../components/capability/capTypes';
import PluginConfigDialog from '../components/plugins/PluginConfigDialog.vue';
import PluginDetailDialog from '../components/plugins/PluginDetailDialog.vue';
import PluginsTable from '../components/plugins/PluginsTable.vue';
import { SECURITY_CATEGORY, pluginCategoryLabel, pluginSecurityGapKey } from '../components/plugins/pluginCapCard';
import AppRegistryPagination from '../components/layout/AppRegistryPagination.vue';
import { usePluginsPage } from '../features/plugins/usePluginsPage';
import type { Plugin } from '../features/plugins/types';
import { resolvePageState } from './pageState';

const { t } = useI18n();

const {
  rows,
  total,
  page,
  pageSize,
  pageMax,
  search,
  category,
  enabled,
  callbackPoint,
  loading,
  error,
  forbidden,
  togglingId,
  detailOpen,
  detailTarget,
  scopeMode,
  scopeAgentId,
  agentOptions,
  savingScope,
  bumpingSort,
  recentRuns,
  runsLoading,
  runsError,
  enablingSecurityBatch,
  configOpen,
  configTarget,
  configText,
  configMode,
  savingConfig,
  configError,
  categoryOptions,
  callbackPointOptions,
  loadRows,
  loadRecentRuns,
  resetFilters,
  toggleEnabled,
  enableSecurityBatch,
  openDetail,
  openConfig,
  saveConfig,
  bumpSort,
  saveScope,
  onSchemaValidationError,
} = usePluginsPage();

const securityAlertOpen = ref(false);

const statusSegments = computed(() => [
  { value: null, label: t('cap.common.all') },
  { value: true, label: t('cap.common.enabled') },
  { value: false, label: t('cap.common.disabled') },
]);

const localizedCategoryOptions = computed(() =>
  categoryOptions.map((opt) => ({
    value: opt.value,
    label: pluginCategoryLabel(opt.value, t),
  })),
);

const filtersActive = computed(
  () => Boolean(search.value || category.value || callbackPoint.value) || enabled.value !== null,
);

// shortcut: 插件是内置的一组（目前 9 个），一页放得下，关键数按已读到的行算；内置插件超过一页时改由后端给汇总
const stats = computed(() => {
  const list = rows.value;
  const on = list.filter((p) => p.enabled).length;
  const security = list.filter((p) => p.category === SECURITY_CATEGORY);
  const securityOn = security.filter((p) => p.enabled).length;
  const runs = list.reduce((n, p) => n + (p.invoke_count || 0), 0);
  const bad = list.reduce((n, p) => n + (p.error_count || 0), 0);
  const blocked = list.reduce((n, p) => n + (p.block_count || 0), 0);
  return [
    {
      key: 'total',
      label: t(filtersActive.value ? 'cap.plugins.stats.matched' : 'cap.plugins.stats.total'),
      value: total.value,
    },
    { key: 'enabled', label: t('cap.plugins.stats.enabled'), value: `${on} / ${list.length}`, clickable: true },
    {
      key: 'security',
      label: t('cap.plugins.stats.security'),
      value: `${securityOn} / ${security.length}`,
      tone: (security.length && securityOn < security.length ? 'watch' : 'ok') as CapTone,
      clickable: true,
    },
    { key: 'runs', label: t('cap.plugins.stats.runs'), value: formatCount(runs) },
    {
      key: 'blocked',
      label: t('cap.plugins.stats.blockedError'),
      value: `${blocked} / ${bad}`,
      tone: (bad > 0 ? 'alert' : blocked > 0 ? 'watch' : undefined) as CapTone | undefined,
    },
  ];
});

const securityOffPlugins = computed(() => rows.value.filter((p) => p.category === SECURITY_CATEGORY && !p.enabled));

const toggleableSecurityOff = computed(() => securityOffPlugins.value.filter((p) => p.permissions?.can_toggle));

watch(
  () => securityOffPlugins.value.length,
  (count) => {
    if (count === 0 && securityAlertOpen.value) {
      securityAlertOpen.value = false;
    }
  },
);

function securityGapText(plugin: Plugin): string {
  const gapKey = pluginSecurityGapKey(plugin.key);
  return gapKey ? t(gapKey) : plugin.description || plugin.name;
}

function riskText(level?: string): string {
  const normalized = (level || 'low').toLowerCase();
  return t(`cap.common.risk${normalized.charAt(0).toUpperCase()}${normalized.slice(1)}`);
}

function inspectFromAlert(plugin: Plugin) {
  securityAlertOpen.value = false;
  openDetail(plugin);
}

const activeStat = computed(() => {
  if (enabled.value === true) return 'enabled';
  if (category.value === SECURITY_CATEGORY) return 'security';
  return '';
});

function onPickStat(key: string) {
  if (key === 'enabled') {
    enabled.value = enabled.value === true ? null : true;
    return;
  }
  if (key === 'security') {
    category.value = category.value === SECURITY_CATEGORY ? '' : SECURITY_CATEGORY;
  }
}

const pageState = computed(() =>
  resolvePageState({
    loading: loading.value,
    error: error.value,
    count: rows.value.length,
    forbidden: forbidden.value,
  }),
);
</script>
