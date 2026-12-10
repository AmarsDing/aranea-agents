<template>
  <!--
    Harness › 运行与治理 › 用量统计（CC Switch 业务交互融合 + 蓝图视觉规范）：
    单行页头工具栏 → 单行全局联动筛选条 → 四格可切换 KPI + 可展开明细 + 53 周交互热力图 → 多维页签表（请求日志 / 供应商 / 模型 / Agent / 失败诊断）→ 深度详情抽屉。
  -->
  <q-page class="app-standard-page op-page app-registry-page">
    <header class="op-toolbar">
      <div class="op-toolbar__left">
        <q-icon name="bar_chart" size="18px" class="usage-title-icon" aria-hidden="true" />
        <h1 class="op-toolbar__title">{{ t('ops.usage.title') }}</h1>
        <button type="button" class="app-hint-btn" :aria-label="t('ops.usage.title')">
          <q-icon name="error_outline" size="16px" aria-hidden="true" />
          <q-tooltip anchor="bottom middle" self="top middle" :offset="[0, 8]" max-width="400px">
            {{ t('ops.usage.hint') }}
          </q-tooltip>
        </button>
      </div>
      <div class="op-toolbar__right">
        <button
          v-if="unpricedEvents.length > 0"
          type="button"
          class="op-alert-pill"
          @click="noPricingDialogOpen = true"
        >
          <q-icon name="warning_amber" size="15px" aria-hidden="true" />
          <span>{{ t('ops.usage.noPricingBadge', { n: unpricedEvents.length }) }}</span>
        </button>
        <button
          v-if="failures.total.value > 0"
          type="button"
          class="op-alert-pill op-alert-pill--danger"
          @click="jumpToFailures"
        >
          <q-icon name="error_outline" size="15px" aria-hidden="true" />
          <span>{{ t('ops.usage.filterBar.failedBadge', { n: formatCount(failures.total.value) }) }}</span>
        </button>
        <q-btn
          outline
          dense
          no-caps
          icon="sync"
          :label="syncLabel"
          :loading="summaryLoading || heatmapLoading"
          @click="reloadAll({ refreshHeatmap: true })"
        />
        <q-btn
          outline
          dense
          no-caps
          icon="download"
          :label="t('ops.common.exportCsv')"
          :loading="exporting"
          @click="onExportCsv"
        />
        <q-btn flat round dense icon="more_vert" :aria-label="t('ops.common.more')">
          <q-menu anchor="bottom right" self="top right">
            <q-list dense>
              <q-item v-close-popup clickable :disable="purging" @click="onPurgeConfirm">
                <q-item-section avatar><q-icon name="delete_outline" /></q-item-section>
                <q-item-section>{{ t('ops.usage.purge') }}</q-item-section>
              </q-item>
            </q-list>
          </q-menu>
        </q-btn>
      </div>
    </header>

    <AppStatePanel v-if="isForbidden" variant="forbidden" />

    <template v-else>
      <!-- CC Switch–inspired Global Filter Bar (single row, drives Hero + Heatmap + Breakdown Tabs) -->
      <div class="usage-filter-bar" role="region" :aria-label="t('ops.usage.filterBar.timeRange')">
        <!-- Time range selector -->
        <q-btn-dropdown
          outline
          dense
          no-caps
          icon="calendar_today"
          class="usage-filter-btn"
          :label="activeRangeLabel"
          :aria-label="t('ops.usage.filterBar.timeRange')"
        >
          <q-list dense>
            <q-item
              v-for="opt in rangeOptions"
              :key="opt.value"
              v-close-popup
              clickable
              :active="!hasCustomDates && filters.range === opt.value"
              @click="selectPresetRange(opt.value)"
            >
              <q-item-section>{{ opt.label }}</q-item-section>
            </q-item>
          </q-list>
        </q-btn-dropdown>

        <!-- Quick call-source pill strip (maps aranea-agents usage_kind) -->
        <div class="usage-source-pills" role="group" :aria-label="t('usageEventsPage.source')">
          <button
            v-for="pill in sourcePills"
            :key="pill.value || 'all'"
            type="button"
            class="usage-source-pill"
            :class="{ 'is-active': (filters.usage_kind || '') === pill.value }"
            :aria-pressed="(filters.usage_kind || '') === pill.value"
            @click="onSourcePillClick(pill.value)"
          >
            <q-icon v-if="pill.icon" :name="pill.icon" size="14px" aria-hidden="true" />
            <span>{{ pill.label }}</span>
          </button>
        </div>

        <!-- Provider / Model / Agent / More Filters popover button -->
        <q-btn outline dense no-caps icon="tune" class="usage-filter-btn" :label="advancedFilterLabel">
          <q-badge v-if="activeAdvancedCount > 0" color="primary" floating rounded class="usage-filter-badge">
            {{ activeAdvancedCount }}
          </q-badge>
          <q-menu anchor="bottom left" self="top left" :offset="[0, 6]">
            <div class="usage-filter-menu">
              <div class="usage-filter-menu__grid">
                <q-select
                  v-for="f in filterFields"
                  :key="f.key"
                  v-model="filters[f.key]"
                  dense
                  outlined
                  clearable
                  emit-value
                  map-options
                  :label="f.label"
                  :options="f.options"
                  @update:model-value="
                    f.key === 'provider_code' ? onProviderChange() : reloadAll({ refreshHeatmap: true })
                  "
                />
              </div>
              <div class="usage-filter-menu__actions">
                <q-btn
                  v-close-popup
                  flat
                  dense
                  no-caps
                  icon="restart_alt"
                  :label="t('usageEventsPage.reset')"
                  @click="resetFilters"
                />
              </div>
            </div>
          </q-menu>
        </q-btn>

        <!-- Active filter chips for instant visibility & one-click removal -->
        <div v-if="activeFilterChips.length > 0" class="usage-active-chips">
          <span v-for="chip in activeFilterChips" :key="chip.key" class="usage-active-chip">
            <span>{{ chip.label }}</span>
            <button
              type="button"
              class="usage-active-chip__clear"
              :aria-label="t('ops.common.reset')"
              @click="clearSingleFilter(chip.key)"
            >
              <q-icon name="close" size="12px" aria-hidden="true" />
            </button>
          </span>
          <q-btn flat dense no-caps size="sm" icon="restart_alt" :label="t('ops.common.reset')" @click="resetFilters" />
        </div>
      </div>

      <p v-if="summaryError" class="op-note op-note--danger" role="alert">
        {{ t('ops.common.loadFailed', { msg: summaryError }) }}
      </p>

      <!-- Unified Hero KPI Tabs + Expandable Token Breakdown + 53-Week Interactive Heatmap -->
      <UsageHeroHeatmapCard
        :range-summary="summary?.range"
        :today-summary="summary?.today"
        :heatmap-points="heatmapPoints"
        :trend-points="summary?.trends ?? []"
        :trend-granularity="trendGranularity"
        :hourly-points="selectedDayHourly"
        :hourly-loading="selectedDayHourlyLoading"
        :selected-start-date="filters.start_date"
        :selected-end-date="filters.end_date"
        :active-range-start="activeRangeBounds.start"
        :active-range-end="activeRangeBounds.end"
        :loading="summaryLoading"
        @select-dates="onHeatmapSelectDates"
        @clear-dates="clearHeatmapDates"
      />

      <!-- Unified Multi-Dimensional Breakdown & Request Logs Tabs -->
      <div ref="breakdownRef">
        <UsageBreakdownTabs
          v-model:active-tab="activeTab"
          :logs-count="eventsTotal"
          :models="modelsBreakdown"
          :providers="providersBreakdown"
          :agents="agentsBreakdown"
          :failures-count="failures.total.value"
          :agent-name-map="agentName"
          :active-provider="filters.provider_code"
          :active-model="filters.model_api_id"
          :active-agent-id="filters.agent_id"
          @filter-model="onToggleModelFilter"
          @filter-provider="onToggleProviderFilter"
          @filter-agent="onToggleAgentFilter"
        >
          <template #logs>
            <!-- 五态：已有数据但刷新失败 → 局部失败横幅，表格照常渲染 -->
            <AppStatePanel
              v-if="error && events.length > 0"
              variant="partial"
              dense
              class="q-mb-md"
              :description="error"
              :action-label="t('usageEventsPage.retry')"
              action-icon="refresh"
              @action="load"
            />

            <!-- 五态：加载失败且无数据 → 只渲染可重试错误面板，不与空态并存。 -->
            <AppStatePanel
              v-else-if="error"
              variant="error"
              class="q-mb-md"
              :description="error"
              :action-label="t('usageEventsPage.retry')"
              action-icon="refresh"
              @action="load"
            />

            <!-- 五态：首屏加载无数据 → 骨架面板 -->
            <AppStatePanel v-if="loading && events.length === 0 && !error" variant="loading" :rows="5" />

            <!-- 五态：成功但无数据 → 空态 -->
            <AppStatePanel
              v-else-if="!loading && !error && events.length === 0"
              variant="empty"
              :title="t('usageEventsPage.empty')"
              :description="t('usageEventsPage.emptyHint')"
              icon="insights"
            />

            <template v-else-if="events.length > 0">
              <AppRegistryTable
                :rows="events"
                :columns="columns"
                :shell="false"
                view="table"
                filter=""
                row-key="id"
                :loading="loading"
                hide-pagination
                :pagination="{ rowsPerPage: 0 }"
                @row-click="onEventRowClick"
              >
                <template #body-cell-model_api_id="props">
                  <q-td :props="props">
                    <span class="app-registry-cell-primary ellipsis">{{ props.row.model_api_id }}</span>
                  </q-td>
                </template>
                <template #body-cell-agent_id="props">
                  <q-td :props="props">
                    <template v-if="props.row.agent_id">
                      <router-link
                        class="op-link app-registry-cell-primary ellipsis usage-cell-link"
                        :to="`/agents/${encodeURIComponent(props.row.agent_id)}/settings`"
                        @click.stop
                      >
                        {{ props.row.agent_name || props.row.agent_key || props.row.agent_id }}
                      </router-link>
                      <div v-if="props.row.agent_name" class="app-registry-cell-sub ellipsis text-mono">
                        {{ props.row.agent_id }}
                      </div>
                    </template>
                    <span v-else class="app-registry-cell-primary">{{ t('ops.common.none') }}</span>
                  </q-td>
                </template>
                <template #body-cell-session_id="props">
                  <q-td :props="props">
                    <AppRegistryHoverTip v-if="props.row.session_id" :text="props.row.session_id" :indicator="false">
                      <router-link
                        class="op-link app-registry-cell-primary ellipsis usage-cell-link"
                        :to="`/sessions/${encodeURIComponent(props.row.session_id)}`"
                        @click.stop
                      >
                        {{ props.row.session_title || shortenId(props.row.session_id) }}
                      </router-link>
                    </AppRegistryHoverTip>
                    <span v-else class="app-registry-cell-primary">{{ t('ops.common.none') }}</span>
                  </q-td>
                </template>
                <template #body-cell-status="props">
                  <q-td :props="props">
                    <AppStatusChip :status="props.row.status" :tooltip="props.row.error_message" />
                  </q-td>
                </template>
                <template #body-cell-total_cost_micro_usd="props">
                  <q-td :props="props">
                    <span class="op-num">{{ formatMoney(props.row.total_cost_micro_usd) }}</span>
                  </q-td>
                </template>
                <template #body-cell-latency_ms="props">
                  <q-td :props="props">
                    <span class="op-num" :title="`${props.row.latency_ms}ms`">{{
                      formatLatency(props.row.latency_ms)
                    }}</span>
                  </q-td>
                </template>
              </AppRegistryTable>

              <AppRegistryPagination
                :page="page"
                :page-size="pageSize"
                :page-max="pageMax"
                :total="eventsTotal"
                :loading="loading"
                :label="t('usageEventsPage.paginationLabel')"
                @update:page="onPage"
                @update:page-size="onPageSize"
              />
            </template>
          </template>

          <template #failures>
            <p v-if="failures.error.value" class="op-note op-note--danger" role="alert">
              {{ t('ops.common.loadFailed', { msg: failures.error.value }) }}
            </p>
            <p v-else-if="!failures.reasons.value.length && !failures.loading.value" class="op-empty">
              {{ t('ops.failures.none') }}
            </p>
            <ul v-else class="op-list">
              <li v-for="r in failures.reasons.value" :key="r.key" class="op-row op-fail">
                <span class="op-dot op-dot--alert" aria-hidden="true" />
                <span class="op-row__main">
                  <span class="op-row__title">{{ r.cause ? t(`ops.failures.cause.${r.cause}`) : r.message }}</span>
                  <span v-if="r.cause" class="op-row__sub" :title="r.message">{{ r.message }}</span>
                  <span class="op-fail__agents">
                    <template v-if="r.fix === 'agent'">
                      <router-link v-for="a in r.agents" :key="a.id" class="op-link" :to="`/agents/${a.id}/settings`">
                        {{ t('ops.failures.fixAgent', { name: a.name }) }}
                      </router-link>
                    </template>
                    <router-link v-else-if="r.fix === 'credentials'" class="op-link" to="/credentials">
                      {{ t('ops.failures.fixCredentials') }}
                    </router-link>
                    <span v-if="r.fix !== 'agent' && r.agents.length" class="op-row__sub">
                      {{ r.agents.map((a) => a.name).join(t('ops.common.separator')) }}
                    </span>
                  </span>
                </span>
                <span class="op-tag op-tag--alert op-num">{{ t('ops.failures.times', { n: r.count }) }}</span>
                <span class="op-row__time op-num">{{ relativeTime(t, r.lastAt) }}</span>
              </li>
            </ul>
          </template>
        </UsageBreakdownTabs>
      </div>
    </template>

    <!-- 未定价模型告警清单弹窗 -->
    <AppDialog
      v-model="noPricingDialogOpen"
      :title="t('ops.usage.noPricingTitle')"
      icon="warning_amber"
      size="sm"
      position="standard"
    >
      <p class="op-note">{{ t('ops.usage.noPricingDesc') }}</p>
      <ul class="op-list">
        <li v-for="item in unpricedModels" :key="item.key" class="op-row">
          <span class="op-row__main">
            <span class="op-row__title op-num">{{ item.label }}</span>
          </span>
          <span class="op-tag op-tag--watch op-num">{{ formatCount(item.count) }}</span>
        </li>
      </ul>
      <template #actions>
        <q-btn flat no-caps :label="t('ops.common.close')" @click="noPricingDialogOpen = false" />
        <q-btn
          color="primary"
          unelevated
          no-caps
          icon="tune"
          :label="t('ops.usage.goModels')"
          to="/models"
          @click="noPricingDialogOpen = false"
        />
      </template>
    </AppDialog>

    <!-- 深度事件详情抽屉 -->
    <AppDialog
      v-model="eventDrawerOpen"
      :title="t('ops.usage.eventDrawer.title')"
      :subtitle="selectedEvent ? `${selectedEvent.provider_code} / ${selectedEvent.model_api_id}` : ''"
      icon="receipt_long"
      size="md"
      position="right"
    >
      <div v-if="selectedEvent" class="usage-drawer">
        <section class="usage-drawer__section">
          <h3 class="usage-drawer__heading">{{ t('ops.usage.eventDrawer.basic') }}</h3>
          <dl class="op-kv-grid usage-drawer__dl">
            <div class="op-kv-grid__item">
              <dt class="op-kv-grid__label">{{ t('ops.usage.eventDrawer.occurredAt') }}</dt>
              <dd class="op-kv-grid__val op-num">{{ selectedEvent.occurred_at || t('ops.common.none') }}</dd>
            </div>
            <div class="op-kv-grid__item">
              <dt class="op-kv-grid__label">{{ t('ops.usage.eventDrawer.providerModel') }}</dt>
              <dd
                class="op-kv-grid__val op-num"
                :title="`${selectedEvent.provider_code} / ${selectedEvent.model_api_id}`"
              >
                {{ selectedEvent.provider_code || t('ops.common.none') }} /
                {{ selectedEvent.model_api_id || t('ops.common.none') }}
              </dd>
            </div>
            <div class="op-kv-grid__item">
              <dt class="op-kv-grid__label">{{ t('ops.usage.eventDrawer.usageKind') }}</dt>
              <dd class="op-kv-grid__val">{{ usageKindLabel(selectedEvent.usage_kind ?? '') }}</dd>
            </div>
            <div class="op-kv-grid__item">
              <dt class="op-kv-grid__label">{{ t('ops.usage.eventDrawer.effort') }}</dt>
              <dd class="op-kv-grid__val op-num">{{ selectedEvent.effort || t('ops.common.none') }}</dd>
            </div>
            <div class="op-kv-grid__item">
              <dt class="op-kv-grid__label">{{ t('usageEventsPage.status') }}</dt>
              <dd class="op-kv-grid__val">
                <AppStatusChip :status="selectedEvent.status" :tooltip="selectedEvent.error_message" />
              </dd>
            </div>
            <div class="op-kv-grid__item">
              <dt class="op-kv-grid__label">{{ t('ops.usage.eventDrawer.agent') }}</dt>
              <dd class="op-kv-grid__val">
                <router-link
                  v-if="selectedEvent.agent_id"
                  class="op-link"
                  :to="`/agents/${encodeURIComponent(selectedEvent.agent_id)}/settings`"
                  @click="eventDrawerOpen = false"
                >
                  {{ selectedEvent.agent_name || selectedEvent.agent_key || selectedEvent.agent_id }}
                </router-link>
                <span v-else>{{ t('ops.common.none') }}</span>
              </dd>
            </div>
            <div class="op-kv-grid__item">
              <dt class="op-kv-grid__label">{{ t('ops.usage.eventDrawer.session') }}</dt>
              <dd class="op-kv-grid__val">
                <router-link
                  v-if="selectedEvent.session_id"
                  class="op-link"
                  :to="`/sessions/${encodeURIComponent(selectedEvent.session_id)}`"
                  @click="eventDrawerOpen = false"
                >
                  {{ selectedEvent.session_title || selectedEvent.session_id }}
                </router-link>
                <span v-else>{{ t('ops.common.none') }}</span>
              </dd>
            </div>
            <div class="op-kv-grid__item">
              <dt class="op-kv-grid__label">{{ t('ops.usage.eventDrawer.requestId') }}</dt>
              <dd class="op-kv-grid__val usage-drawer__copy-row">
                <span class="op-num ellipsis" :title="selectedEvent.request_id || ''">
                  {{ selectedEvent.request_id || t('ops.common.none') }}
                </span>
                <q-btn
                  v-if="selectedEvent.request_id"
                  flat
                  dense
                  round
                  size="xs"
                  icon="content_copy"
                  :aria-label="t('ops.common.copy')"
                  @click="copyText(selectedEvent.request_id)"
                />
              </dd>
            </div>
            <div class="op-kv-grid__item">
              <dt class="op-kv-grid__label">{{ t('ops.usage.eventDrawer.messageId') }}</dt>
              <dd class="op-kv-grid__val usage-drawer__copy-row">
                <span class="op-num ellipsis" :title="selectedEvent.message_id || ''">
                  {{ selectedEvent.message_id || t('ops.common.none') }}
                </span>
                <q-btn
                  v-if="selectedEvent.message_id"
                  flat
                  dense
                  round
                  size="xs"
                  icon="content_copy"
                  :aria-label="t('ops.common.copy')"
                  @click="copyText(selectedEvent.message_id)"
                />
              </dd>
            </div>
          </dl>
        </section>

        <section class="usage-drawer__section">
          <h3 class="usage-drawer__heading">{{ t('ops.usage.eventDrawer.tokens') }}</h3>
          <dl class="op-kv-grid usage-drawer__dl">
            <div class="op-kv-grid__item">
              <dt class="op-kv-grid__label">{{ t('ops.usage.eventDrawer.inputTokens') }}</dt>
              <dd class="op-kv-grid__val op-num">{{ formatCount(selectedEvent.input_tokens) }}</dd>
            </div>
            <div class="op-kv-grid__item">
              <dt class="op-kv-grid__label">{{ t('ops.usage.eventDrawer.outputTokens') }}</dt>
              <dd class="op-kv-grid__val op-num">{{ formatCount(selectedEvent.output_tokens) }}</dd>
            </div>
            <div class="op-kv-grid__item">
              <dt class="op-kv-grid__label">{{ t('ops.usage.eventDrawer.cachedTokens') }}</dt>
              <dd class="op-kv-grid__val op-num">
                {{
                  selectedEvent.cached_input_tokens != null
                    ? formatCount(selectedEvent.cached_input_tokens)
                    : t('ops.common.none')
                }}
              </dd>
            </div>
            <div class="op-kv-grid__item">
              <dt class="op-kv-grid__label">{{ t('ops.usage.eventDrawer.cacheWriteTokens') }}</dt>
              <dd class="op-kv-grid__val op-num">
                {{
                  selectedEvent.cache_write_tokens != null
                    ? formatCount(selectedEvent.cache_write_tokens)
                    : t('ops.common.none')
                }}
              </dd>
            </div>
            <div class="op-kv-grid__item">
              <dt class="op-kv-grid__label">{{ t('ops.usage.eventDrawer.cacheHitRate') }}</dt>
              <dd class="op-kv-grid__val op-num">
                {{
                  selectedEvent.input_tokens > 0
                    ? formatRatePct((selectedEvent.cached_input_tokens ?? 0) / selectedEvent.input_tokens)
                    : t('ops.common.none')
                }}
              </dd>
            </div>
            <div class="op-kv-grid__item">
              <dt class="op-kv-grid__label">{{ t('ops.usage.eventDrawer.reasoningTokens') }}</dt>
              <dd class="op-kv-grid__val op-num">
                {{
                  selectedEvent.reasoning_tokens != null
                    ? formatCount(selectedEvent.reasoning_tokens)
                    : t('ops.common.none')
                }}
              </dd>
            </div>
            <div class="op-kv-grid__item">
              <dt class="op-kv-grid__label">{{ t('ops.usage.eventDrawer.embeddingTokens') }}</dt>
              <dd class="op-kv-grid__val op-num">
                {{
                  selectedEvent.embedding_tokens != null
                    ? formatCount(selectedEvent.embedding_tokens)
                    : t('ops.common.none')
                }}
              </dd>
            </div>
            <div class="op-kv-grid__item">
              <dt class="op-kv-grid__label">{{ t('ops.usage.eventDrawer.totalTokens') }}</dt>
              <dd class="op-kv-grid__val op-num">{{ formatCount(selectedEvent.total_tokens) }}</dd>
            </div>
          </dl>
        </section>

        <section class="usage-drawer__section">
          <h3 class="usage-drawer__heading">{{ t('ops.usage.eventDrawer.cost') }}</h3>
          <dl class="op-kv-grid usage-drawer__dl">
            <div class="op-kv-grid__item">
              <dt class="op-kv-grid__label">{{ t('ops.usage.eventDrawer.totalCost') }}</dt>
              <dd class="op-kv-grid__val op-num">{{ formatMoney(selectedEvent.total_cost_micro_usd) }}</dd>
            </div>
            <div class="op-kv-grid__item">
              <dt class="op-kv-grid__label">{{ t('ops.usage.eventDrawer.costStatus') }}</dt>
              <dd class="op-kv-grid__val">
                <span v-if="selectedEvent.cost_status === 'no_pricing'" class="op-tag op-tag--watch">
                  {{ selectedEvent.cost_status }}
                </span>
                <span v-else class="op-num">{{ selectedEvent.cost_status || t('ops.common.none') }}</span>
              </dd>
            </div>
            <div v-if="(selectedEvent.input_cost_micro_usd ?? 0) > 0" class="op-kv-grid__item">
              <dt class="op-kv-grid__label">{{ t('ops.usage.eventDrawer.inputCost') }}</dt>
              <dd class="op-kv-grid__val op-num">{{ formatMoney(selectedEvent.input_cost_micro_usd) }}</dd>
            </div>
            <div v-if="(selectedEvent.output_cost_micro_usd ?? 0) > 0" class="op-kv-grid__item">
              <dt class="op-kv-grid__label">{{ t('ops.usage.eventDrawer.outputCost') }}</dt>
              <dd class="op-kv-grid__val op-num">{{ formatMoney(selectedEvent.output_cost_micro_usd) }}</dd>
            </div>
            <div v-if="(selectedEvent.cached_input_cost_micro_usd ?? 0) > 0" class="op-kv-grid__item">
              <dt class="op-kv-grid__label">{{ t('ops.usage.eventDrawer.cacheReadCost') }}</dt>
              <dd class="op-kv-grid__val op-num">{{ formatMoney(selectedEvent.cached_input_cost_micro_usd) }}</dd>
            </div>
            <div v-if="(selectedEvent.cache_write_cost_micro_usd ?? 0) > 0" class="op-kv-grid__item">
              <dt class="op-kv-grid__label">{{ t('ops.usage.eventDrawer.cacheWriteCost') }}</dt>
              <dd class="op-kv-grid__val op-num">{{ formatMoney(selectedEvent.cache_write_cost_micro_usd) }}</dd>
            </div>
          </dl>
        </section>

        <section class="usage-drawer__section">
          <h3 class="usage-drawer__heading">{{ t('ops.usage.eventDrawer.timing') }}</h3>
          <dl class="op-kv-grid usage-drawer__dl">
            <div class="op-kv-grid__item">
              <dt class="op-kv-grid__label">{{ t('ops.usage.eventDrawer.latency') }}</dt>
              <dd class="op-kv-grid__val op-num">{{ formatLatency(selectedEvent.latency_ms) }}</dd>
            </div>
            <div class="op-kv-grid__item">
              <dt class="op-kv-grid__label">{{ t('ops.usage.eventDrawer.ttft') }}</dt>
              <dd class="op-kv-grid__val op-num">
                {{
                  selectedEvent.time_to_first_token_ms != null
                    ? formatLatency(selectedEvent.time_to_first_token_ms)
                    : t('ops.common.none')
                }}
              </dd>
            </div>
            <div class="op-kv-grid__item">
              <dt class="op-kv-grid__label">{{ t('ops.usage.eventDrawer.tps') }}</dt>
              <dd class="op-kv-grid__val op-num">
                {{
                  selectedEvent.tokens_per_second > 0
                    ? `${selectedEvent.tokens_per_second.toFixed(1)} tok/s`
                    : t('ops.common.none')
                }}
              </dd>
            </div>
            <div class="op-kv-grid__item">
              <dt class="op-kv-grid__label">{{ t('ops.usage.eventDrawer.retries') }}</dt>
              <dd class="op-kv-grid__val op-num">
                {{ selectedEvent.retry_count != null ? String(selectedEvent.retry_count) : t('ops.common.none') }}
              </dd>
            </div>
          </dl>
        </section>

        <section v-if="selectedEvent.error_code || selectedEvent.error_message" class="usage-drawer__section">
          <div class="usage-drawer__section-head">
            <h3 class="usage-drawer__heading usage-drawer__heading--danger">{{ t('ops.usage.eventDrawer.error') }}</h3>
            <q-btn
              v-if="selectedEvent.error_message"
              flat
              dense
              no-caps
              size="sm"
              icon="content_copy"
              :label="t('ops.common.copy')"
              @click="copyText(selectedEvent.error_message)"
            />
          </div>
          <p v-if="selectedEvent.error_code" class="op-note op-note--danger op-num">
            {{ t('ops.usage.eventDrawer.errorCode') }}: {{ selectedEvent.error_code }}
          </p>
          <pre v-if="selectedEvent.error_message" class="op-code-block">{{ selectedEvent.error_message }}</pre>
        </section>

        <section v-if="formattedMetadata" class="usage-drawer__section">
          <div class="usage-drawer__section-head">
            <h3 class="usage-drawer__heading">{{ t('ops.usage.eventDrawer.metadata') }}</h3>
            <q-btn
              flat
              dense
              no-caps
              size="sm"
              icon="content_copy"
              :label="t('ops.common.copy')"
              @click="copyText(formattedMetadata)"
            />
          </div>
          <pre class="op-code-block">{{ formattedMetadata }}</pre>
        </section>
      </div>

      <template #actions>
        <q-btn
          v-if="selectedEvent?.agent_id"
          outline
          dense
          no-caps
          icon="smart_toy"
          :label="t('ops.usage.eventDrawer.openAgent')"
          :to="`/agents/${encodeURIComponent(selectedEvent.agent_id)}/settings`"
          @click="eventDrawerOpen = false"
        />
        <q-btn
          v-if="selectedEvent?.session_id"
          outline
          dense
          no-caps
          icon="forum"
          :label="t('ops.usage.eventDrawer.openSession')"
          :to="`/sessions/${encodeURIComponent(selectedEvent.session_id)}`"
          @click="eventDrawerOpen = false"
        />
        <q-btn flat dense no-caps :label="t('ops.common.close')" @click="eventDrawerOpen = false" />
      </template>
    </AppDialog>
  </q-page>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue';
import { useRoute } from 'vue-router';
import { useQuasar } from 'quasar';
import { useI18n } from 'vue-i18n';
import AppDialog from '../components/common/AppDialog.vue';
import AppStatePanel from '../components/common/AppStatePanel.vue';
import AppRegistryTable from '../components/layout/AppRegistryTable.vue';
import AppRegistryHoverTip from '../components/layout/AppRegistryHoverTip.vue';
import AppRegistryPagination from '../components/layout/AppRegistryPagination.vue';
import AppStatusChip from '../components/common/AppStatusChip.vue';
import UsageHeroHeatmapCard from '../components/usage/UsageHeroHeatmapCard.vue';
import UsageBreakdownTabs, { type UsageDetailTab } from '../components/usage/UsageBreakdownTabs.vue';
import { useUsageEventsPage } from '../features/usage/useUsageEventsPage';
import { formatCount } from '../features/usage/moneyFormat';
import { formatRatePct } from '../features/usage/usageAnalytics';
import { relativeTime } from '../features/monitor/eventView';
import type { ModelTokenUsageEvent, ModelUsageQuery } from '../features/usage/types';
import { type RegistryTableColumn } from '../features/ui/registryTableColumns';
import { buildUsageEventTableColumns, usageKindLabel } from '../features/usage/usageTableUi';

const $q = useQuasar();
const { t } = useI18n();

const {
  events,
  eventsTotal,
  page,
  pageSize,
  pageMax,
  onPage,
  onPageSize,
  loading,
  error,
  forbidden,
  exporting,
  filters,
  rangeOptions,
  statusOptions,
  usageKindOptions,
  effortOptions,
  providerOptions,
  modelOptions,
  agentOptions,
  teamOptions,
  loadFilterOptions,
  onProviderFilterChange,
  purging,
  load,
  reloadAll,
  selectHeatmapDates,
  clearHeatmapDates,
  selectPresetRange,
  summary,
  summaryError,
  summaryForbidden,
  summaryLoading,
  modelsBreakdown,
  providersBreakdown,
  agentsBreakdown,
  heatmapPoints,
  heatmapLoading,
  selectedDayHourly,
  selectedDayHourlyLoading,
  activeRangeBounds,
  lastSyncedAt,
  failures,
  exportCsv,
  onPurgeConfirm,
  resetFilters,
  formatMoney,
  formatLatency,
} = useUsageEventsPage();

const route = useRoute();
const activeTab = ref<UsageDetailTab>('models');
function readBoardLink() {
  if (route.query.tab !== 'models' && route.query.tab !== 'failures') return;
  activeTab.value = route.query.tab;
  if (route.query.range === 'today') {
    filters.value.range = 'today';
    filters.value.start_date = undefined;
    filters.value.end_date = undefined;
  }
}
readBoardLink();
watch(
  () => [route.query.tab, route.query.range],
  () => {
    readBoardLink();
    reloadAll({ refreshHeatmap: false });
  },
);
const breakdownRef = ref<HTMLElement | null>(null);
watch(
  [breakdownRef, () => route.query.tab],
  ([element, tab]) => {
    if (element && (tab === 'failures' || tab === 'models')) element.scrollIntoView({ block: 'start' });
  },
  { flush: 'post' },
);

const isForbidden = computed(() => forbidden.value || summaryForbidden.value);
const hasCustomDates = computed(() => Boolean(filters.value.start_date && filters.value.end_date));
const trendGranularity = computed<'hour' | 'day'>(() =>
  filters.value.range === 'today' || (hasCustomDates.value && filters.value.start_date === filters.value.end_date)
    ? 'hour'
    : 'day',
);

const activeRangeLabel = computed(() => {
  if (hasCustomDates.value) {
    if (filters.value.start_date === filters.value.end_date) {
      return filters.value.start_date!;
    }
    return `${filters.value.start_date!.slice(5)} ~ ${filters.value.end_date!.slice(5)}`;
  }
  const found = rangeOptions.value.find((o) => o.value === filters.value.range);
  return found?.label ?? t('ops.usage.range.7d');
});

const syncLabel = computed(() => {
  if (!lastSyncedAt.value) return t('ops.common.refresh');
  const diffSec = Math.floor((Date.now() - lastSyncedAt.value.getTime()) / 1000);
  if (diffSec < 60) return t('ops.usage.filterBar.syncedJustNow');
  const pad = (n: number) => String(n).padStart(2, '0');
  const hhmm = `${pad(lastSyncedAt.value.getHours())}:${pad(lastSyncedAt.value.getMinutes())}`;
  return t('ops.usage.filterBar.syncedAt', { time: hhmm });
});

const sourcePills = computed(() => [
  { value: '', label: t('ops.usage.sourcePills.all'), icon: '' },
  { value: 'chat_turn', label: t('ops.usage.sourcePills.chat_turn'), icon: 'chat_bubble_outline' },
  { value: 'team_member', label: t('ops.usage.sourcePills.team_member'), icon: 'groups' },
  { value: 'aux_subagent', label: t('ops.usage.sourcePills.aux_subagent'), icon: 'account_tree' },
  { value: 'aux_memory_extract', label: t('ops.usage.sourcePills.aux_memory_extract'), icon: 'psychology' },
  { value: 'aux_embedding', label: t('ops.usage.sourcePills.aux_embedding'), icon: 'hub' },
]);

function onSourcePillClick(kind: string) {
  filters.value.usage_kind = kind || undefined;
  reloadAll({ refreshHeatmap: true });
}

type FilterKey = keyof Pick<
  ModelUsageQuery,
  'provider_code' | 'model_api_id' | 'agent_id' | 'team_id' | 'usage_kind' | 'effort' | 'status'
>;

const filterFields = computed<
  Array<{ key: FilterKey; label: string; options: Array<{ label: string; value: string }> }>
>(() => [
  { key: 'provider_code', label: t('usageEventsPage.provider'), options: providerOptions.value },
  { key: 'model_api_id', label: t('usageEventsPage.model'), options: modelOptions.value },
  { key: 'agent_id', label: t('usageEventsPage.agent'), options: agentOptions.value },
  { key: 'team_id', label: t('usageEventsPage.team'), options: teamOptions.value },
  { key: 'usage_kind', label: t('usageEventsPage.source'), options: usageKindOptions.value },
  { key: 'effort', label: t('usageEventsPage.effortLabel'), options: effortOptions.value },
  { key: 'status', label: t('usageEventsPage.status'), options: statusOptions.value },
]);

const activeAdvancedCount = computed(() => {
  const f = filters.value;
  return [f.provider_code, f.model_api_id, f.agent_id, f.team_id, f.effort, f.status].filter(Boolean).length;
});

const advancedFilterLabel = computed(() => {
  const parts: string[] = [];
  if (filters.value.provider_code) parts.push(filters.value.provider_code);
  if (filters.value.model_api_id) parts.push(filters.value.model_api_id);
  if (parts.length > 0) return parts.join(' / ');
  return t('ops.usage.filterBar.providerModel');
});

const agentName = computed(() => new Map(agentOptions.value.map((o) => [o.value, o.label])));

const activeFilterChips = computed(() => {
  const chips: Array<{ key: FilterKey | 'dates'; label: string }> = [];
  const f = filters.value;
  if (f.start_date && f.end_date) {
    chips.push({
      key: 'dates',
      label: f.start_date === f.end_date ? f.start_date : `${f.start_date} ~ ${f.end_date}`,
    });
  }
  if (f.provider_code)
    chips.push({ key: 'provider_code', label: `${t('usageEventsPage.provider')}: ${f.provider_code}` });
  if (f.model_api_id) chips.push({ key: 'model_api_id', label: `${t('usageEventsPage.model')}: ${f.model_api_id}` });
  if (f.agent_id) {
    chips.push({
      key: 'agent_id',
      label: `${t('usageEventsPage.agent')}: ${agentName.value.get(f.agent_id) || f.agent_id}`,
    });
  }
  if (f.team_id) chips.push({ key: 'team_id', label: `${t('usageEventsPage.team')}: ${f.team_id}` });
  if (f.effort) chips.push({ key: 'effort', label: `${t('usageEventsPage.effortLabel')}: ${f.effort}` });
  if (f.status) chips.push({ key: 'status', label: `${t('usageEventsPage.status')}: ${f.status}` });
  return chips;
});

function clearSingleFilter(key: FilterKey | 'dates') {
  if (key === 'dates') {
    clearHeatmapDates();
    return;
  }
  filters.value[key] = undefined;
  if (key === 'provider_code') onProviderFilterChange();
  reloadAll({ refreshHeatmap: true });
}

function onHeatmapSelectDates(payload: { startDate: string; endDate: string }) {
  selectHeatmapDates(payload.startDate, payload.endDate);
}

function onToggleModelFilter(payload: { provider: string; model: string }) {
  const same =
    filters.value.model_api_id === payload.model &&
    (!payload.provider || filters.value.provider_code === payload.provider);
  if (same) {
    filters.value.model_api_id = undefined;
    filters.value.provider_code = undefined;
  } else {
    filters.value.provider_code = payload.provider || undefined;
    filters.value.model_api_id = payload.model || undefined;
  }
  reloadAll({ refreshHeatmap: true });
}

function onToggleProviderFilter(provider: string) {
  if (filters.value.provider_code === provider) {
    filters.value.provider_code = undefined;
  } else {
    filters.value.provider_code = provider === '—' ? undefined : provider;
  }
  onProviderFilterChange();
  reloadAll({ refreshHeatmap: true });
}

function onToggleAgentFilter(agentId: string) {
  filters.value.agent_id = filters.value.agent_id === agentId ? undefined : agentId;
  reloadAll({ refreshHeatmap: true });
}

function jumpToFailures() {
  activeTab.value = 'failures';
  breakdownRef.value?.scrollIntoView({ behavior: 'smooth', block: 'start' });
}

const noPricingDialogOpen = ref(false);
const unpricedEvents = computed(() => events.value.filter((ev) => ev.cost_status === 'no_pricing'));
const unpricedModels = computed(() => {
  const counts = new Map<string, number>();
  for (const ev of unpricedEvents.value) {
    const label = `${ev.provider_code || '—'} / ${ev.model_api_id || '—'}`;
    counts.set(label, (counts.get(label) ?? 0) + 1);
  }
  return Array.from(counts.entries())
    .map(([label, count]) => ({ key: label, label, count }))
    .sort((a, b) => b.count - a.count);
});

const selectedEvent = ref<ModelTokenUsageEvent | null>(null);
const eventDrawerOpen = computed({
  get: () => selectedEvent.value !== null,
  set: (v: boolean) => {
    if (!v) selectedEvent.value = null;
  },
});

function onEventRowClick(_evt: Event, row: ModelTokenUsageEvent) {
  selectedEvent.value = row;
}

const formattedMetadata = computed(() => {
  const raw = (selectedEvent.value?.metadata_json ?? '').trim();
  if (!raw || raw === '{}') return '';
  try {
    return JSON.stringify(JSON.parse(raw), null, 2);
  } catch {
    return raw;
  }
});

async function copyText(text: string) {
  try {
    await navigator.clipboard.writeText(text);
    $q.notify({ type: 'positive', message: t('ops.common.copied'), timeout: 1500 });
  } catch {
    // Clipboard unavailable in restricted contexts.
  }
}

const columns = computed(() => buildUsageEventTableColumns(t) satisfies RegistryTableColumn<ModelTokenUsageEvent>[]);

async function onExportCsv() {
  try {
    await exportCsv();
  } catch {
    // Domain composable owns export failure feedback.
  }
}

/** Provider 变化：级联清理失效的模型筛选后再查询 */
function onProviderChange() {
  onProviderFilterChange();
  reloadAll({ refreshHeatmap: true });
}

/** Session 无标题时截断显示 ID（完整 ID 见悬停 tooltip） */
function shortenId(id?: string) {
  const s = (id ?? '').trim();
  if (!s) return t('ops.common.none');
  return s.length <= 12 ? s : `${s.slice(0, 8)}…`;
}

onMounted(() => {
  void loadFilterOptions();
  reloadAll({ refreshHeatmap: true });
});
</script>

<style scoped lang="sass">
.usage-title-icon
  color: var(--nt-accent)

.usage-filter-bar
  display: flex
  flex-wrap: wrap
  align-items: center
  gap: var(--nt-space-2)

.usage-filter-btn
  flex: 0 0 auto
  max-width: 240px

.usage-filter-badge
  font-size: var(--nt-fs-micro)

.usage-source-pills
  display: inline-flex
  flex-wrap: wrap
  align-items: center
  gap: 2px
  padding: 2px
  border: 1px solid var(--nt-tab-track-border, var(--nt-border-1))
  border-radius: var(--nt-radius-s)
  background: var(--nt-tab-track-bg, var(--nt-tile-bg))

.usage-source-pill
  display: inline-flex
  align-items: center
  gap: 4px
  height: 26px
  padding: 0 var(--nt-space-2)
  border: 1px solid transparent
  border-radius: var(--nt-radius-s)
  background: transparent
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  white-space: nowrap
  cursor: pointer
  transition: background var(--nt-transition), color var(--nt-transition), border-color var(--nt-transition)

  &:hover
    color: var(--nt-text-0)

  &.is-active
    border-color: var(--nt-tab-active-border, var(--nt-accent-border))
    background: var(--nt-tab-active-bg, var(--nt-accent-soft))
    color: var(--nt-text-0)
    font-weight: 500

  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 2px

.usage-filter-menu
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)
  min-width: 340px
  max-width: 480px
  padding: var(--nt-space-3)

  &__grid
    display: grid
    grid-template-columns: repeat(2, minmax(0, 1fr))
    gap: var(--nt-space-2)

  &__actions
    display: flex
    justify-content: flex-end
    padding-top: var(--nt-space-1)
    border-top: 1px solid var(--nt-border-0)

.usage-active-chips
  display: inline-flex
  flex-wrap: wrap
  align-items: center
  gap: var(--nt-space-1)

.usage-active-chip
  display: inline-flex
  align-items: center
  gap: 4px
  height: 24px
  padding: 0 var(--nt-space-2)
  border: 1px solid var(--nt-accent-border)
  border-radius: var(--nt-radius-s)
  background: var(--nt-accent-soft)
  color: var(--nt-accent)
  font-size: var(--nt-fs-micro)
  white-space: nowrap

  &__clear
    display: inline-flex
    align-items: center
    justify-content: center
    width: 16px
    height: 16px
    padding: 0
    border: 0
    border-radius: var(--nt-radius-pill)
    background: transparent
    color: inherit
    cursor: pointer

    &:hover
      background: var(--nt-accent-hover)

.usage-cell-link
  display: inline-block
  max-width: 100%

.usage-drawer
  display: flex
  flex-direction: column
  gap: var(--nt-space-4)

  &__section
    display: flex
    flex-direction: column
    gap: var(--nt-space-2)

  &__section-head
    display: flex
    align-items: center
    justify-content: space-between
    gap: var(--nt-space-2)

  &__heading
    margin: 0
    color: var(--nt-text-1)
    font-size: var(--nt-fs-panel)
    font-weight: 600
    line-height: 1.35

    &--danger
      color: var(--nt-danger)

  &__dl
    margin: 0

    dd
      margin: 0

  &__copy-row
    display: inline-flex
    align-items: center
    gap: var(--nt-space-1)
    min-width: 0
</style>
