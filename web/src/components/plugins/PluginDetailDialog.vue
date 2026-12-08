<template>
  <AppDialog
    :model-value="open"
    size="md"
    card-class="plugin-detail-drawer"
    :title="target?.name || ''"
    :subtitle="target?.key || ''"
    @update:model-value="$emit('update:open', $event)"
  >
    <template v-if="target" #header-prefix>
      <span class="plugin-detail-drawer__icon" aria-hidden="true">
        <q-icon :name="pluginIcon(target)" size="20px" />
      </span>
    </template>

    <template v-if="target" #header-actions>
      <q-btn
        flat
        dense
        round
        size="sm"
        class="td-head-btn"
        :icon="copiedKey ? 'check' : 'content_copy'"
        :aria-label="t('cap.plugins.detail.copyKey')"
        @click="copyKey"
      >
        <q-tooltip>{{ copiedKey ? t('cap.plugins.detail.keyCopied') : t('cap.plugins.detail.copyKey') }}</q-tooltip>
      </q-btn>
      <q-btn
        flat
        dense
        round
        size="sm"
        class="td-head-btn"
        icon="tune"
        :disable="!target.permissions?.can_edit_config"
        :aria-label="t('plugins.actionEditConfig')"
        @click="$emit('editConfig')"
      >
        <q-tooltip>{{ t('plugins.actionEditConfig') }}</q-tooltip>
      </q-btn>
      <q-btn
        v-if="target.permissions?.can_view"
        flat
        dense
        round
        size="sm"
        class="td-head-btn"
        icon="history"
        :to="pluginRunsTo(target)"
        :aria-label="t('plugins.actionViewRuns')"
      >
        <q-tooltip>{{ t('plugins.actionViewRuns') }}</q-tooltip>
      </q-btn>
      <div class="plugin-detail-drawer__toggle">
        <q-toggle
          dense
          color="primary"
          :model-value="target.enabled"
          :disable="!target.permissions?.can_toggle || toggling"
          :aria-label="target.enabled ? t('cap.common.batchDisable') : t('cap.common.batchEnable')"
          @update:model-value="$emit('toggleEnabled', Boolean($event))"
        >
          <q-tooltip>{{ target.enabled ? t('cap.common.enabled') : t('cap.common.disabled') }}</q-tooltip>
        </q-toggle>
      </div>
    </template>

    <template v-if="target" #subheader>
      <!-- 语义状态胶囊条 -->
      <div class="plugin-detail-drawer__meta">
        <span class="td-pill" :class="statusPillClass">
          <i class="cap-dot" :class="`cap-dot--${statusInfo.tone}`" aria-hidden="true" />
          {{ statusInfo.label }}
        </span>
        <span class="td-pill" :class="target.category === SECURITY_CATEGORY ? 'td-pill--warn' : 'td-pill--accent'">
          {{ pluginCategoryLabel(target.category, t) }}
        </span>
        <span class="td-pill" :class="riskPillClass"> {{ t('cap.common.risk') }} · {{ riskText }} </span>
        <span class="td-pill td-pill--neutral">
          <q-icon :name="isGlobalScope ? 'public' : 'smart_toy'" size="13px" aria-hidden="true" />
          {{ resolvedScopeText }}
        </span>
        <span class="td-pill td-pill--neutral cap-mono"> #{{ target.sort_order }} </span>
        <button
          v-if="target.description || overlapText"
          type="button"
          class="app-hint-btn"
          aria-label="查看插件功能与边界说明"
        >
          <q-icon name="error_outline" size="15px" aria-hidden="true" />
          <q-tooltip anchor="bottom middle" self="top middle" :offset="[0, 6]" max-width="340px">
            <div v-if="target.description">{{ target.description }}</div>
            <div v-if="overlapText" class="q-mt-xs">
              <strong>{{ t('cap.plugins.overlapHintTitle') }}：</strong>{{ overlapText }}
            </div>
          </q-tooltip>
        </button>
      </div>

      <!-- 三标签导航：概览 / 配置 / 运行记录 -->
      <q-tabs
        v-model="activeTab"
        dense
        align="left"
        active-color="primary"
        indicator-color="primary"
        no-caps
        class="app-registry-detail-tabs plugin-detail-drawer__tabs"
      >
        <q-tab name="overview" :label="t('cap.plugins.detail.tabOverview')" />
        <q-tab name="config" :label="configTabLabel" />
        <q-tab name="runs" :label="runsTabLabel" />
      </q-tabs>
    </template>

    <div v-if="target" class="plugin-detail-drawer__panels">
      <q-tab-panels v-model="activeTab" class="bg-transparent" animated>
        <!-- ==================== 1. 概览 ==================== -->
        <q-tab-panel name="overview" class="q-pa-none td-panel-stack">
          <!-- 安全类未启用提醒（附带快捷开启） -->
          <div v-if="securityGapText && !target.enabled" class="cap-note plugin-detail-banner" role="note">
            <q-icon name="gpp_maybe" size="16px" aria-hidden="true" />
            <span class="cap-note__body">{{ securityGapText }}</span>
            <q-btn
              v-if="target.permissions?.can_toggle"
              unelevated
              dense
              no-caps
              size="sm"
              color="primary"
              class="plugin-detail-banner__btn"
              :label="t('cap.plugins.securityAlert.enableOne')"
              :loading="toggling"
              @click="$emit('toggleEnabled', true)"
            />
          </div>

          <!-- 4 列单行核心指标条（杜绝孤儿行） -->
          <div class="td-metrics">
            <div class="td-metrics__cell">
              <div class="td-metrics__value cap-mono">{{ formatCount(target.invoke_count) }}</div>
              <div class="td-metrics__label">{{ t('pluginsPage.detail.metricInvokeCount') }}</div>
              <div class="td-metrics__sub">{{ lastStatusLabel(target, t) }}</div>
            </div>
            <div class="td-metrics__cell">
              <div class="td-metrics__value cap-mono" :class="blockErrorClass">
                {{ target.block_count }} / {{ target.error_count }}
              </div>
              <div class="td-metrics__label">{{ t('pluginsPage.detail.metricBlockError') }}</div>
              <div class="td-metrics__sub">{{ t('cap.plugins.detail.blockErrorSub') }}</div>
            </div>
            <div class="td-metrics__cell">
              <div class="td-metrics__value cap-mono">#{{ target.sort_order }}</div>
              <div class="td-metrics__label">{{ t('pluginsPage.detail.metricSort') }}</div>
              <div class="td-metrics__sub">{{ t('cap.plugins.detail.sortHint') }}</div>
            </div>
            <div class="td-metrics__cell">
              <div class="td-metrics__value cap-mono plugin-detail-metric-time">
                {{ target.last_invoked_at ? formatDate(target.last_invoked_at) : '—' }}
              </div>
              <div class="td-metrics__label">{{ t('pluginsPage.detail.metricLastInvoke') }}</div>
              <div class="td-metrics__sub">
                {{ target.last_invoked_at ? t('cap.plugins.detail.lastInvokeSub') : t('pluginsPage.statusNotInvoked') }}
              </div>
            </div>
          </div>

          <!-- 生命周期挂点管线 -->
          <section class="td-section">
            <div class="td-section__head">
              <div class="plugin-detail-config-head">
                <h3 class="td-section__title">{{ t('cap.plugins.detail.lifecycleTitle') }}</h3>
                <span class="td-pill td-pill--neutral cap-mono">{{ activeHookCount }}/{{ LIFECYCLE_STAGES.length }}</span>
                <button type="button" class="app-hint-btn" aria-label="查看生命周期挂点说明">
                  <q-icon name="error_outline" size="15px" aria-hidden="true" />
                  <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="320px">
                    {{
                      t('cap.plugins.detail.lifecycleHint', {
                        active: activeHookCount,
                        total: LIFECYCLE_STAGES.length,
                      })
                    }}
                  </q-tooltip>
                </button>
              </div>
            </div>
            <div class="plugin-lifecycle">
              <div
                v-for="stage in lifecycleItems"
                :key="stage.key"
                class="plugin-lifecycle__stage"
                :class="{ 'plugin-lifecycle__stage--active': stage.active }"
              >
                <span class="plugin-lifecycle__dot" aria-hidden="true" />
                <div class="plugin-lifecycle__copy">
                  <span class="plugin-lifecycle__label">{{ stage.label }}</span>
                  <span class="plugin-lifecycle__code cap-mono">{{ stage.key }}</span>
                </div>
              </div>
            </div>
          </section>

          <!-- 生效范围与执行顺序（直达控件，无需展开折叠） -->
          <section class="td-section">
            <div class="td-section__head">
              <div class="plugin-detail-config-head">
                <h3 class="td-section__title">{{ t('cap.plugins.scopeAndOrder') }}</h3>
                <button type="button" class="app-hint-btn" aria-label="查看作用域与执行顺序说明">
                  <q-icon name="error_outline" size="15px" aria-hidden="true" />
                  <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="320px">
                    {{ t('cap.plugins.detail.scopeOrderHint') }}
                  </q-tooltip>
                </button>
              </div>
            </div>

            <div class="plugin-control-card">
              <!-- 执行顺序 -->
              <div class="plugin-control-card__row">
                <div class="plugin-control-card__info">
                  <div class="plugin-detail-config-head">
                    <span class="plugin-control-card__label">{{ t('pluginsPage.detail.metricSort') }}</span>
                    <strong class="cap-mono">#{{ target.sort_order }}</strong>
                    <button type="button" class="app-hint-btn" aria-label="查看排序说明">
                      <q-icon name="error_outline" size="14px" aria-hidden="true" />
                      <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="260px">
                        {{ t('cap.plugins.detail.sortHint') }}
                      </q-tooltip>
                    </button>
                  </div>
                </div>
                <div v-if="target.permissions?.can_edit_config" class="plugin-control-card__actions">
                  <q-btn
                    flat
                    dense
                    round
                    size="sm"
                    icon="arrow_upward"
                    :aria-label="t('pluginsPage.detail.moveUp')"
                    :loading="bumpingSort"
                    :disable="target.sort_order <= 0"
                    @click="$emit('bumpSort', -10)"
                  >
                    <q-tooltip>{{ t('pluginsPage.detail.moveUp') }}</q-tooltip>
                  </q-btn>
                  <q-btn
                    flat
                    dense
                    round
                    size="sm"
                    icon="arrow_downward"
                    :aria-label="t('pluginsPage.detail.moveDown')"
                    :loading="bumpingSort"
                    @click="$emit('bumpSort', 10)"
                  >
                    <q-tooltip>{{ t('pluginsPage.detail.moveDown') }}</q-tooltip>
                  </q-btn>
                </div>
              </div>

              <!-- 作用域绑定 -->
              <div class="plugin-control-card__row plugin-control-card__row--column">
                <div class="plugin-control-card__top">
                  <div class="plugin-control-card__info">
                    <span class="plugin-control-card__label">{{ t('pluginsPage.detail.agentBinding') }}</span>
                    <span class="plugin-control-card__meta">{{ resolvedScopeText }}</span>
                  </div>
                  <div class="cap-seg" role="group" :aria-label="t('pluginsPage.detail.agentBinding')">
                    <button
                      type="button"
                      :disabled="!target.permissions?.can_edit_config"
                      :aria-pressed="scopeMode === 'global'"
                      @click="$emit('update:scopeMode', 'global')"
                    >
                      {{ t('pluginsPage.detail.scopeGlobal') }}
                    </button>
                    <button
                      type="button"
                      :disabled="!target.permissions?.can_edit_config"
                      :aria-pressed="scopeMode === 'agent'"
                      @click="$emit('update:scopeMode', 'agent')"
                    >
                      {{ t('pluginsPage.detail.scopeAgent') }}
                    </button>
                  </div>
                </div>

                <div class="plugin-control-card__scope-edit">
                  <q-select
                    v-if="scopeMode === 'agent'"
                    :model-value="scopeAgentId"
                    :options="filteredAgentOptions"
                    dense
                    outlined
                    emit-value
                    map-options
                    use-input
                    hide-selected
                    fill-input
                    input-debounce="0"
                    class="plugin-control-card__agent-select"
                    :label="t('pluginsPage.detail.selectAgent')"
                    :disable="!target.permissions?.can_edit_config"
                    @filter="filterAgentOptions"
                    @update:model-value="$emit('update:scopeAgentId', String($event ?? ''))"
                  />
                  <q-btn
                    v-if="target.permissions?.can_edit_config"
                    unelevated
                    dense
                    no-caps
                    color="primary"
                    icon="save"
                    :label="t('pluginsPage.detail.saveScope')"
                    :loading="savingScope"
                    :disable="!scopeDirty || (scopeMode === 'agent' && !scopeAgentId.trim())"
                    @click="$emit('saveScope')"
                  />
                </div>
              </div>
            </div>
          </section>

          <!-- 基础元信息 KV 表 -->
          <section class="td-section">
            <div class="td-section__head">
              <h3 class="td-section__title">{{ t('cap.plugins.detail.metaTitle') }}</h3>
            </div>
            <div class="td-table-wrap">
              <table class="td-table td-table--kv">
                <tbody>
                  <tr>
                    <th>{{ t('cap.plugins.detail.metaKey') }}</th>
                    <td class="cap-mono">{{ target.key }}</td>
                    <th>{{ t('pluginsPage.detail.metricCategory') }}</th>
                    <td>
                      {{ pluginCategoryLabel(target.category, t) }}
                      <span class="plugin-detail-sub-code cap-mono">({{ target.category }})</span>
                    </td>
                  </tr>
                  <tr>
                    <th>{{ t('pluginsPage.detail.metricRisk') }}</th>
                    <td>
                      <span class="td-pill" :class="riskPillClass">{{ riskText }}</span>
                    </td>
                    <th>{{ t('pluginsPage.detail.metricLastStatus') }}</th>
                    <td>
                      <span class="td-pill" :class="lastStatusPillClass">{{ lastStatusLabel(target, t) }}</span>
                    </td>
                  </tr>
                  <tr>
                    <th>{{ t('cap.plugins.detail.metaCreated') }}</th>
                    <td class="cap-mono">{{ target.created_at ? formatDate(target.created_at) : '—' }}</td>
                    <th>{{ t('cap.plugins.detail.metaUpdated') }}</th>
                    <td class="cap-mono">{{ target.updated_at ? formatDate(target.updated_at) : '—' }}</td>
                  </tr>
                </tbody>
              </table>
            </div>
          </section>
        </q-tab-panel>

        <!-- ==================== 2. 配置 ==================== -->
        <q-tab-panel name="config" class="q-pa-none td-panel-stack">
          <div class="td-section__head">
            <div class="plugin-detail-config-head">
              <h3 class="td-section__title">{{ t('cap.plugins.detail.configTitle') }}</h3>
              <span class="td-pill" :class="modifiedConfigCount > 0 ? 'td-pill--accent' : 'td-pill--neutral'">
                {{
                  modifiedConfigCount > 0
                    ? t('cap.plugins.detail.configModifiedCount', { count: modifiedConfigCount })
                    : t('cap.plugins.detail.configAllDefault')
                }}
              </span>
              <button type="button" class="app-hint-btn" aria-label="查看生效参数说明">
                <q-icon name="error_outline" size="15px" aria-hidden="true" />
                <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="320px">
                  {{ t('cap.plugins.detail.configHint') }}
                </q-tooltip>
              </button>
            </div>
            <div class="td-section__actions">
              <div class="cap-seg" role="group" :aria-label="t('cap.plugins.detail.configViewMode')">
                <button type="button" :aria-pressed="configViewMode === 'table'" @click="configViewMode = 'table'">
                  {{ t('cap.plugins.detail.viewTable') }}
                </button>
                <button type="button" :aria-pressed="configViewMode === 'raw'" @click="configViewMode = 'raw'">
                  JSON
                </button>
              </div>
              <q-btn
                v-if="target.permissions?.can_edit_config"
                unelevated
                dense
                round
                size="sm"
                color="primary"
                icon="tune"
                :aria-label="t('plugins.actionEditConfig')"
                @click="$emit('editConfig')"
              >
                <q-tooltip>{{ t('plugins.actionEditConfig') }}</q-tooltip>
              </q-btn>
            </div>
          </div>

          <!-- 结构化参数表 -->
          <template v-if="configViewMode === 'table'">
            <div v-if="configRows.length" class="td-table-wrap">
              <table class="td-table plugin-config-table">
                <thead>
                  <tr>
                    <th class="plugin-config-table__col-name">{{ t('cap.plugins.detail.configColParam') }}</th>
                    <th class="plugin-config-table__col-val">{{ t('cap.plugins.detail.configColValue') }}</th>
                    <th>{{ t('cap.plugins.detail.defaultPrefix') }}</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="row in configRows" :key="row.key">
                    <td class="plugin-config-table__col-name">
                      <div class="plugin-config-table__title-row">
                        <span class="plugin-config-table__title">{{ row.title }}</span>
                        <span v-if="row.isModified" class="td-pill td-pill--accent">
                          {{ t('cap.plugins.detail.configModified') }}
                        </span>
                        <button
                          v-if="row.description"
                          type="button"
                          class="app-hint-btn"
                          :aria-label="`${row.title}说明`"
                        >
                          <q-icon name="error_outline" size="14px" aria-hidden="true" />
                          <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="300px">
                            {{ row.description }}
                          </q-tooltip>
                        </button>
                      </div>
                      <div class="plugin-config-table__key cap-mono">{{ row.key }}</div>
                    </td>
                    <td class="plugin-config-table__col-val">
                      <span
                        v-if="typeof row.value === 'boolean'"
                        class="td-pill"
                        :class="row.value ? 'td-pill--ok' : 'td-pill--off'"
                      >
                        {{ row.value ? t('cap.plugins.detail.boolOn') : t('cap.plugins.detail.boolOff') }}
                      </span>
                      <div v-else-if="Array.isArray(row.value)" class="plugin-config-table__chips">
                        <template v-if="row.value.length">
                          <span v-for="(item, idx) in row.value.slice(0, 4)" :key="idx" class="cap-tag cap-mono">
                            {{ formatArrayItem(item) }}
                          </span>
                          <span v-if="row.value.length > 4" class="cap-tag cap-mono">
                            +{{ row.value.length - 4 }}
                          </span>
                        </template>
                        <span v-else class="plugin-config-table__empty">{{ t('cap.plugins.detail.emptyList') }}</span>
                      </div>
                      <span v-else class="cap-mono plugin-config-table__scalar">
                        {{ formatScalarValue(row.value) }}
                      </span>
                    </td>
                    <td>
                      <div class="plugin-config-table__default">
                        <span class="cap-mono">{{ formatDefaultValue(row.defaultValue) }}</span>
                      </div>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
            <div v-else class="plugin-detail-empty">
              {{ t('pluginsPage.detail.noConfig') }}
            </div>
          </template>

          <!-- 原始 JSON 视图（三合一，带格式化/复制工具栏） -->
          <template v-else>
            <div class="plugin-raw-bar">
              <div class="cap-seg" role="group" :aria-label="t('cap.plugins.detail.rawJsonSource')">
                <button type="button" :aria-pressed="rawJsonTab === 'current'" @click="rawJsonTab = 'current'">
                  {{ t('pluginsPage.detail.configJson') }}
                </button>
                <button type="button" :aria-pressed="rawJsonTab === 'default'" @click="rawJsonTab = 'default'">
                  {{ t('pluginsPage.detail.defaultConfig') }}
                </button>
                <button type="button" :aria-pressed="rawJsonTab === 'schema'" @click="rawJsonTab = 'schema'">
                  {{ t('pluginsPage.detail.configSchema') }}
                </button>
              </div>
            </div>
            <JsonCodeViewer :text="activeRawJson" :show-toolbar="true" scroll-height="360px" />
          </template>
        </q-tab-panel>

        <!-- ==================== 3. 运行记录 ==================== -->
        <q-tab-panel name="runs" class="q-pa-none td-panel-stack">
          <div class="td-section__head">
            <div class="plugin-detail-config-head">
              <h3 class="td-section__title">{{ t('cap.plugins.detail.runsTitle') }}</h3>
              <button type="button" class="app-hint-btn" aria-label="查看运行记录说明">
                <q-icon name="error_outline" size="15px" aria-hidden="true" />
                <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="320px">
                  {{ t('cap.plugins.detail.runsHint') }}
                </q-tooltip>
              </button>
            </div>
            <div class="td-section__actions">
              <q-btn
                flat
                dense
                round
                size="sm"
                icon="refresh"
                :loading="runsLoading"
                :aria-label="t('cap.common.refresh')"
                @click="$emit('loadRuns')"
              >
                <q-tooltip>{{ t('cap.common.refresh') }}</q-tooltip>
              </q-btn>
              <q-btn
                flat
                dense
                round
                size="sm"
                icon="open_in_new"
                :aria-label="t('cap.plugins.detail.viewAllRuns')"
                :to="pluginRunsTo(target)"
              >
                <q-tooltip>{{ t('cap.plugins.detail.viewAllRuns') }}</q-tooltip>
              </q-btn>
            </div>
          </div>

          <AppStatePanel v-if="runsLoading && !recentRuns.length" variant="loading" :rows="4" />
          <AppStatePanel
            v-else-if="runsError"
            variant="error"
            dense
            :title="runsError"
            :action-label="t('pluginsPage.retry')"
            action-icon="refresh"
            @action="$emit('loadRuns')"
          />
          <div v-else-if="!recentRuns.length" class="plugin-detail-empty">
            <q-icon name="history" size="24px" aria-hidden="true" />
            <span>{{ t('cap.plugins.detail.runsEmpty') }}</span>
          </div>
          <div v-else class="td-table-wrap">
            <table class="td-table plugin-runs-mini">
              <thead>
                <tr>
                  <th>{{ t('pluginsPage.runs.colTime') }}</th>
                  <th>{{ t('pluginsPage.runs.colCallbackPoint') }}</th>
                  <th>{{ t('pluginsPage.runs.colStatus') }}</th>
                  <th class="plugin-runs-mini__col-num">{{ t('pluginsPage.runs.colDuration') }}</th>
                  <th>{{ t('pluginsPage.runs.colAgent') }}</th>
                </tr>
              </thead>
              <tbody>
                <template v-for="run in recentRuns" :key="run.id">
                  <tr
                    class="plugin-runs-mini__row"
                    :class="{ 'plugin-runs-mini__row--expanded': expandedRunId === run.id }"
                    @click="toggleRunRow(run.id)"
                  >
                    <td class="cap-mono plugin-runs-mini__time">{{ formatDate(run.created_at) }}</td>
                    <td>
                      <span class="cap-tag cap-tag--pending" :title="run.callback_point">
                        {{ callbackPointLabel(run.callback_point, t) }}
                      </span>
                    </td>
                    <td>
                      <span class="td-pill" :class="runStatusPillClass(run.status)">
                        <i class="cap-dot" :class="runStatusDotClass(run.status)" aria-hidden="true" />
                        {{ runStatusLabel(run.status) }}
                      </span>
                    </td>
                    <td class="cap-mono plugin-runs-mini__col-num">{{ run.duration_ms }} ms</td>
                    <td class="plugin-runs-mini__agent" :title="run.agent_id">
                      {{ run.agent_id ? agentNameById(run.agent_id) : '—' }}
                    </td>
                  </tr>
                  <tr v-if="expandedRunId === run.id" class="plugin-runs-mini__detail-row">
                    <td colspan="5">
                      <JsonCodeViewer
                        :text="prettyJSON(run.detail_json, '{}')"
                        :show-toolbar="true"
                        scroll-height="180px"
                      />
                    </td>
                  </tr>
                </template>
              </tbody>
            </table>
          </div>
        </q-tab-panel>
      </q-tab-panels>
    </div>
  </AppDialog>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import type { Plugin, PluginRun } from '../../features/plugins/types';
import { CALLBACK_POINT_VALUES, callbackPointLabel } from '../../features/callback/constants';
import { formatDate } from '../../shared/format';
import AppDialog from '../common/AppDialog.vue';
import AppStatePanel from '../common/AppStatePanel.vue';
import JsonCodeViewer from '../common/JsonCodeViewer.vue';
import { formatCount, riskTone } from '../capability/capTypes';
import {
  SECURITY_CATEGORY,
  parsePluginConfigRows,
  pluginCategoryLabel,
  pluginIcon,
  pluginOverlapKey,
  pluginScopeText,
  pluginSecurityGapKey,
  pluginStatus,
} from './pluginCapCard';
import { lastStatusLabel, lastStatusTone, pluginRunsTo, prettyJSON } from './pluginUi';

const LIFECYCLE_STAGES = [
  'before_agent',
  'before_model',
  'after_model',
  'before_tool',
  'after_tool',
  'on_event',
  'after_agent',
] as const;

const props = withDefaults(
  defineProps<{
    open: boolean;
    target: Plugin | null;
    scopeMode: 'global' | 'agent';
    scopeAgentId: string;
    agentOptions: { label: string; value: string }[];
    toggling?: boolean;
    savingScope: boolean;
    bumpingSort: boolean;
    recentRuns?: PluginRun[];
    runsLoading?: boolean;
    runsError?: string;
  }>(),
  {
    toggling: false,
    recentRuns: () => [],
    runsLoading: false,
    runsError: '',
  },
);

const emit = defineEmits<{
  'update:open': [value: boolean];
  'update:scopeMode': [value: 'global' | 'agent'];
  'update:scopeAgentId': [value: string];
  toggleEnabled: [next: boolean];
  editConfig: [];
  bumpSort: [delta: number];
  saveScope: [];
  loadRuns: [];
}>();

const { t } = useI18n();

const activeTab = ref<'overview' | 'config' | 'runs'>('overview');
const configViewMode = ref<'table' | 'raw'>('table');
const rawJsonTab = ref<'current' | 'default' | 'schema'>('current');
const expandedRunId = ref('');
const runsLoadedForKey = ref('');
const copiedKey = ref(false);
let copyTimer: ReturnType<typeof setTimeout> | null = null;

// 指定 Agent 下拉：数量多（20+）时支持输入过滤（label/value 双向匹配）
const filteredAgentOptions = ref(props.agentOptions);

function filterAgentOptions(val: string, update: (fn: () => void) => void) {
  update(() => {
    const needle = val.toLowerCase();
    filteredAgentOptions.value = props.agentOptions.filter(
      (o) => o.label.toLowerCase().includes(needle) || o.value.toLowerCase().includes(needle),
    );
  });
}

watch(
  () => props.agentOptions,
  (opts) => {
    filteredAgentOptions.value = opts;
  },
);

watch(
  () => [props.open, props.target?.id] as const,
  ([isOpen, nextId], prev) => {
    const prevId = prev?.[1];
    if (isOpen && nextId !== prevId) {
      activeTab.value = 'overview';
      configViewMode.value = 'table';
      rawJsonTab.value = 'current';
      expandedRunId.value = '';
      runsLoadedForKey.value = '';
    }
  },
);

watch(activeTab, (tab) => {
  if (tab === 'runs' && props.target && runsLoadedForKey.value !== props.target.key) {
    runsLoadedForKey.value = props.target.key;
    emit('loadRuns');
  }
});

onBeforeUnmount(() => {
  if (copyTimer) clearTimeout(copyTimer);
});

function copyKey() {
  const key = props.target?.key;
  if (!key || !navigator.clipboard?.writeText) return;
  void navigator.clipboard
    .writeText(key)
    .then(() => {
      copiedKey.value = true;
      if (copyTimer) clearTimeout(copyTimer);
      copyTimer = setTimeout(() => {
        copiedKey.value = false;
      }, 1500);
    })
    .catch(() => {});
}

function agentNameById(id: string): string {
  return props.agentOptions.find((o) => o.value === id)?.label ?? id;
}

const statusInfo = computed(() => (props.target ? pluginStatus(props.target, t) : { tone: 'off' as const, label: '' }));

const statusPillClass = computed(() => {
  const tone = statusInfo.value.tone;
  if (tone === 'ok') return 'td-pill--ok';
  if (tone === 'alert') return 'td-pill--danger';
  if (tone === 'watch') return 'td-pill--warn';
  return 'td-pill--off';
});

const riskPillClass = computed(() => {
  const tone = riskTone(props.target?.risk_level);
  if (tone === 'alert') return 'td-pill--danger';
  if (tone === 'watch') return 'td-pill--warn';
  return 'td-pill--ok';
});

const riskText = computed(() => {
  const level = (props.target?.risk_level || 'low').toLowerCase();
  return t(`cap.common.risk${level.charAt(0).toUpperCase()}${level.slice(1)}`);
});

const lastStatusPillClass = computed(() => {
  if (!props.target) return 'td-pill--neutral';
  const tone = lastStatusTone(props.target);
  if (tone === 'bad') return 'td-pill--danger';
  if (tone === 'warn') return 'td-pill--warn';
  if (tone === 'ok') return 'td-pill--ok';
  return 'td-pill--off';
});

const isGlobalScope = computed(() => {
  const scope = (props.target?.scope || '').trim().toLowerCase();
  return !scope || scope === 'global';
});

const resolvedScopeText = computed(() => (props.target ? pluginScopeText(props.target, t, agentNameById) : ''));

const scopeDirty = computed(() => {
  if (!props.target) return false;
  const savedScope = (props.target.scope || 'global').trim();
  const savedIsGlobal = !savedScope || savedScope.toLowerCase() === 'global';
  if (props.scopeMode === 'global') return !savedIsGlobal;
  return savedIsGlobal || props.scopeAgentId.trim() !== savedScope;
});

const overlapText = computed(() => {
  if (!props.target) return '';
  const key = pluginOverlapKey(props.target.key);
  return key ? t(key) : '';
});

const securityGapText = computed(() => {
  if (!props.target) return '';
  const key = pluginSecurityGapKey(props.target.key);
  return key ? t(key) : '';
});

const blockErrorClass = computed(() => {
  if (!props.target) return '';
  if (props.target.error_count > 0) return 'cap-tone--alert plugin-detail-tone-text';
  if (props.target.block_count > 0) return 'cap-tone--watch plugin-detail-tone-text';
  return '';
});

const activePointSet = computed(() => new Set(props.target?.callback_points ?? []));

const lifecycleItems = computed(() => {
  const known = new Set<string>(LIFECYCLE_STAGES);
  const extra = (props.target?.callback_points ?? []).filter((p) => !known.has(p));
  const stages = [...LIFECYCLE_STAGES, ...extra].filter(
    (p) => CALLBACK_POINT_VALUES.includes(p as (typeof CALLBACK_POINT_VALUES)[number]) || activePointSet.value.has(p),
  );
  return stages.map((key) => ({
    key,
    label: callbackPointLabel(key, t),
    active: activePointSet.value.has(key),
  }));
});

const activeHookCount = computed(() => (props.target?.callback_points ?? []).length);

const configRows = computed(() =>
  props.target
    ? parsePluginConfigRows(props.target.config_schema_json, props.target.config_json, props.target.default_config_json)
    : [],
);

const modifiedConfigCount = computed(() => configRows.value.filter((r) => r.isModified).length);

const configTabLabel = computed(() => {
  const base = t('cap.plugins.detail.tabConfig');
  return configRows.value.length ? `${base} (${configRows.value.length})` : base;
});

const runsTabLabel = computed(() => {
  const base = t('cap.plugins.detail.tabRuns');
  const count = props.target?.invoke_count ?? 0;
  return count > 0 ? `${base} (${formatCount(count)})` : base;
});

const activeRawJson = computed(() => {
  if (!props.target) return '{}';
  if (rawJsonTab.value === 'default') {
    return prettyJSON(props.target.default_config_json, t('pluginsPage.detail.noDefaultConfig'));
  }
  if (rawJsonTab.value === 'schema') {
    return prettyJSON(props.target.config_schema_json, t('pluginsPage.detail.noSchema'));
  }
  return prettyJSON(props.target.config_json, t('pluginsPage.detail.noConfig'));
});

function formatArrayItem(item: unknown): string {
  if (item && typeof item === 'object') return JSON.stringify(item);
  return String(item ?? '');
}

function formatScalarValue(val: unknown): string {
  if (val === undefined || val === null || val === '') return '—';
  if (typeof val === 'object') return JSON.stringify(val);
  return String(val);
}

function formatDefaultValue(val: unknown): string {
  if (typeof val === 'boolean') return val ? t('cap.plugins.detail.boolOn') : t('cap.plugins.detail.boolOff');
  if (Array.isArray(val)) return val.length ? JSON.stringify(val) : '[]';
  if (val === undefined || val === null || val === '') return '—';
  if (typeof val === 'object') return JSON.stringify(val);
  return String(val);
}

function toggleRunRow(id: string) {
  expandedRunId.value = expandedRunId.value === id ? '' : id;
}

function runStatusPillClass(status: string): string {
  const s = (status || '').toLowerCase();
  if (s.includes('error') || s.includes('fail')) return 'td-pill--danger';
  if (s.includes('block') || s.includes('warn')) return 'td-pill--warn';
  if (s.includes('success') || s.includes('ok')) return 'td-pill--ok';
  return 'td-pill--neutral';
}

function runStatusDotClass(status: string): string {
  const s = (status || '').toLowerCase();
  if (s.includes('error') || s.includes('fail')) return 'cap-dot--alert';
  if (s.includes('block') || s.includes('warn')) return 'cap-dot--watch';
  if (s.includes('success') || s.includes('ok')) return 'cap-dot--ok';
  return 'cap-dot--off';
}

function runStatusLabel(status: string): string {
  const s = (status || '').toLowerCase();
  if (s === 'success') return t('pluginsPage.runs.statusSuccess');
  if (s === 'blocked') return t('pluginsPage.runs.statusBlocked');
  if (s === 'error') return t('pluginsPage.runs.statusError');
  return status || '—';
}
</script>
