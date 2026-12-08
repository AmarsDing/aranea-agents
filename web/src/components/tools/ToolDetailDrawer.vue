<template>
  <teleport to="body">
    <transition name="drawer-backdrop">
      <div v-if="open" class="tool-detail-backdrop" @click="$emit('close')" @wheel.prevent @touchmove.prevent />
    </transition>
  </teleport>
  <q-drawer
    :model-value="open"
    :width="680"
    :breakpoint="0"
    side="right"
    overlay
    bordered
    class="tool-detail-drawer"
    @update:model-value="onDrawerUpdate"
  >
    <div v-if="tool" class="tool-detail-drawer__shell" @wheel="onDrawerWheel">
      <!-- 抽屉头 -->
      <div class="tool-detail-drawer__head">
        <div class="tool-detail-drawer__head-info">
          <div class="tool-detail-drawer__title">{{ tool.display_name || tool.key }}</div>
          <div class="tool-detail-drawer__subtitle-row">
            <span class="tool-detail-drawer__subtitle cap-mono">{{ tool.key }}</span>
            <q-btn
              flat
              dense
              round
              size="xs"
              icon="content_copy"
              class="td-copy-btn"
              :aria-label="t('cap.tools.detail.copyKey')"
              @click="copyToolKey"
            >
              <q-tooltip>{{ t('cap.tools.detail.copyKey') }}</q-tooltip>
            </q-btn>
          </div>
        </div>
        <div class="tool-detail-drawer__head-actions">
          <q-btn
            flat
            dense
            round
            icon="edit"
            class="td-head-btn"
            :aria-label="t('toolsPage.detail.edit')"
            @click="onEdit"
          >
            <q-tooltip>{{ t('toolsPage.detail.edit') }}</q-tooltip>
          </q-btn>
          <q-btn
            flat
            dense
            round
            icon="delete"
            class="td-head-btn td-head-btn--danger"
            :disable="tool.readonly"
            :aria-label="tool.readonly ? t('toolsPage.detail.readonlyNoRemove') : t('toolsPage.detail.remove')"
            @click="$emit('remove-tool', tool)"
          >
            <q-tooltip>{{
              tool.readonly ? t('toolsPage.detail.readonlyNoRemove') : t('toolsPage.detail.remove')
            }}</q-tooltip>
          </q-btn>
          <q-btn
            flat
            dense
            round
            icon="close"
            class="td-head-btn"
            :aria-label="t('toolsPage.detail.close')"
            @click="$emit('close')"
          >
            <q-tooltip>{{ t('toolsPage.detail.close') }}</q-tooltip>
          </q-btn>
        </div>
      </div>

      <!-- 状态胶囊条 -->
      <div class="tool-detail-drawer__meta">
        <span class="td-pill" :class="tool.enabled ? 'td-pill--ok' : 'td-pill--off'">
          <i class="cap-dot" :class="tool.enabled ? 'cap-dot--ok' : 'cap-dot--off'" aria-hidden="true" />
          {{ tool.enabled ? t('toolsPage.detail.enabled') : t('toolsPage.detail.disabled') }}
        </span>
        <span class="td-pill" :class="`td-pill--${riskTone(tool.risk_level)}`">
          {{ t('cap.common.risk') }} · {{ riskLabel(tool.risk_level) }}
        </span>
        <span v-if="tool.requires_confirmation" class="td-pill td-pill--warn">
          {{ policyChip.requires_confirmation.label }}
          <q-tooltip>{{ policyChip.requires_confirmation.tooltip }}</q-tooltip>
        </span>
        <span v-if="tool.supports_streaming" class="td-pill td-pill--neutral">
          {{ policyChip.supports_streaming.label }}
          <q-tooltip>{{ policyChip.supports_streaming.tooltip }}</q-tooltip>
        </span>
        <span v-if="tool.supports_concurrency" class="td-pill td-pill--neutral">
          {{ policyChip.supports_concurrency.label }}
          <q-tooltip>{{ policyChip.supports_concurrency.tooltip }}</q-tooltip>
        </span>
        <span
          v-if="tool.runtime_status && tool.runtime_status !== 'disabled'"
          class="td-pill"
          :class="runtimePillClass(tool.runtime_status)"
        >
          {{ runtimeStatusLabel(tool.runtime_status) }}
        </span>
      </div>

      <q-tabs
        :model-value="activeTab"
        dense
        class="app-registry-detail-tabs td-tabs"
        active-color="primary"
        indicator-color="primary"
        align="left"
        no-caps
        @update:model-value="$emit('update:activeTab', $event)"
      >
        <q-tab name="overview" :label="t('toolsPage.detail.tabOverview')" />
        <q-tab name="config" :label="t('toolsPage.detail.tabConfig')" />
        <q-tab name="agents" :label="agentTabLabel" />
        <q-tab name="policy" :label="t('cap.tools.policy.tab')" />
      </q-tabs>

      <div class="tool-detail-drawer__body">
        <q-tab-panels
          :model-value="activeTab"
          class="app-registry-detail-panels bg-transparent"
          @update:model-value="onActiveTabChange"
        >
          <!-- ==================== 1. 概览 ==================== -->
          <q-tab-panel name="overview" class="q-pa-none td-panel-stack">
            <p class="td-desc">{{ tool.description || t('toolsPage.detail.noDescription') }}</p>

            <!-- 4 列单行指标条（消除 5 卡孤儿行） -->
            <div class="td-metrics">
              <div class="td-metrics__cell">
                <div class="td-metrics__value cap-mono">{{ tool.invoke_count }}</div>
                <div class="td-metrics__label">{{ t('toolsPage.detail.metricTotal') }}</div>
                <div class="td-metrics__sub cap-mono">
                  {{
                    t('cap.tools.detail.metricCallsSub', {
                      ok: tool.success_count,
                      fail: tool.failure_count,
                    })
                  }}
                </div>
              </div>
              <div class="td-metrics__cell">
                <div class="td-metrics__value cap-mono" :class="successRateClass">{{ successRate }}</div>
                <div class="td-metrics__label">{{ t('toolsPage.detail.metricSuccessRate') }}</div>
                <div class="td-metrics__sub cap-mono">
                  {{ t('cap.tools.detail.metric24hSub', { calls: tool.invoke_count_24h }) }}
                </div>
              </div>
              <div class="td-metrics__cell">
                <div class="td-metrics__value cap-mono" :class="`text-${toolArgsFirstPassRateColor(tool)}`">
                  {{ formatToolArgsFirstPassRate(tool) }}
                </div>
                <div class="td-metrics__label">{{ t('toolsPage.argsQuality.firstPassLabel') }}</div>
                <q-tooltip>
                  {{
                    t('toolsPage.argsQuality.firstPassTip', {
                      repaired: tool.repaired_count,
                      invalid: tool.invalid_count,
                      invoke: tool.invoke_count,
                    })
                  }}
                </q-tooltip>
              </div>
              <div class="td-metrics__cell">
                <div class="td-metrics__value cap-mono">{{ latencyDisplay }}</div>
                <div class="td-metrics__label">{{ t('cap.tools.detail.latencyLabel') }}</div>
              </div>
            </div>

            <!-- 基础信息表 -->
            <section class="td-section">
              <div class="td-section__head">
                <h3 class="td-section__title">{{ t('cap.tools.detail.basicInfo') }}</h3>
              </div>
              <div class="td-table-wrap">
                <table class="td-table td-table--kv">
                  <tbody>
                    <tr>
                      <th>{{ t('toolsPage.detail.labelKey').replace(/[:：]\s*$/, '') }}</th>
                      <td class="cap-mono">{{ tool.key }}</td>
                      <th>{{ t('toolsPage.detail.labelCategory').replace(/[:：]\s*$/, '') }}</th>
                      <td class="cap-mono">{{ tool.category || '—' }}</td>
                    </tr>
                    <tr>
                      <th>{{ t('toolsPage.detail.labelSource').replace(/[:：]\s*$/, '') }}</th>
                      <td class="cap-mono">{{ tool.source || '—' }}</td>
                      <th>{{ t('toolsPage.detail.labelRisk').replace(/[:：]\s*$/, '') }}</th>
                      <td>
                        <span class="td-pill" :class="`td-pill--${riskTone(tool.risk_level)}`">
                          {{ riskLabel(tool.risk_level) }}
                        </span>
                      </td>
                    </tr>
                    <tr>
                      <th>{{ t('cap.tools.confirmMode') }}</th>
                      <td>
                        {{ tool.requires_confirmation ? t('cap.tools.confirmAsk') : t('cap.tools.confirmDirect') }}
                      </td>
                      <th>{{ t('cap.tools.detail.capabilityFlags') }}</th>
                      <td>{{ capabilitySummary }}</td>
                    </tr>
                  </tbody>
                </table>
              </div>
            </section>

            <!-- 参数 Schema（表格化） -->
            <section class="td-section">
              <tool-schema-table
                :schema-json="tool.parameters_schema_json || '{}'"
                :title="t('toolsPage.detail.paramsSchema')"
                :hint="t('toolsPage.detail.paramsSchemaHint')"
                :empty-text="t('cap.tools.detail.schemaNoFields')"
                show-raw-switch
              />
              <q-expansion-item v-if="hasResultSchema" dense-toggle :default-opened="false" class="td-collapse q-mt-xs">
                <template #header>
                  <div class="td-collapse__head">
                    <span class="td-section__title">{{ t('toolsPage.detail.resultSchema') }}</span>
                  </div>
                </template>
                <div class="td-collapse__body">
                  <tool-schema-table :schema-json="tool.result_schema_json || '{}'" show-raw-switch />
                </div>
              </q-expansion-item>
            </section>

            <!-- 在线测试（表格/控件化输入，无默认 JSON 编辑） -->
            <section v-if="tool.source !== 'mcp'" class="td-section td-test-box">
              <div class="td-section__head">
                <div class="td-section__title-group">
                  <h3 class="td-section__title">{{ t('toolsPage.detail.testTitle') }}</h3>
                  <p class="td-section__hint">{{ t('toolsPage.detail.testSubtitle') }}</p>
                </div>
                <div class="td-section__actions">
                  <q-input
                    :model-value="testTimeoutSec"
                    dense
                    outlined
                    type="number"
                    class="td-timeout-input cap-mono"
                    :label="t('toolsPage.detail.testTimeoutLabel')"
                    :min="1"
                    :max="120"
                    @update:model-value="$emit('update:testTimeoutSec', Number($event) || 30)"
                  />
                  <q-btn
                    no-caps
                    unelevated
                    dense
                    color="primary"
                    icon="play_arrow"
                    :label="t('toolsPage.detail.testRun')"
                    :loading="testRunning"
                    @click="$emit('run-test')"
                  />
                </div>
              </div>

              <tool-schema-form
                v-if="hasParamSchema"
                :schema-json="tool.parameters_schema_json"
                :model-value="testArgsJson"
                @update:model-value="$emit('update:testArgsJson', $event)"
              />
              <tool-key-value-table
                v-else
                :model-value="testArgsJson"
                :key-header="t('cap.tools.detail.kvColParam')"
                :add-label="t('cap.tools.detail.kvAddParam')"
                :empty-text="t('cap.tools.detail.kvEmptyTest')"
                @update:model-value="$emit('update:testArgsJson', $event)"
              />

              <!-- 测试结果（Blueprint 语义色，表格化呈现对象返回） -->
              <div
                v-if="testResult"
                class="td-test-result"
                :class="testResult.status === 'success' ? 'td-test-result--ok' : 'td-test-result--err'"
                role="status"
              >
                <div class="td-test-result__head">
                  <q-icon
                    :name="testResult.status === 'success' ? 'check_circle' : 'error_outline'"
                    size="16px"
                    aria-hidden="true"
                  />
                  <span class="td-test-result__title">{{ t('cap.tools.detail.testResultSummary') }}</span>
                  <span class="td-test-result__meta cap-mono">
                    {{ testResult.status }} · {{ testResult.duration_ms }}ms
                  </span>
                </div>
                <p v-if="testResult.error_message" class="td-test-result__msg">{{ testResult.error_message }}</p>
                <div v-else-if="testResultRows.length" class="td-table-wrap q-mt-xs">
                  <table class="td-table">
                    <thead>
                      <tr>
                        <th>{{ t('cap.tools.detail.testResultColField') }}</th>
                        <th>{{ t('cap.tools.detail.testResultColValue') }}</th>
                      </tr>
                    </thead>
                    <tbody>
                      <tr v-for="row in testResultRows" :key="row.key">
                        <td class="cap-mono">{{ row.key }}</td>
                        <td class="cap-mono td-cell-wrap">{{ row.value }}</td>
                      </tr>
                    </tbody>
                  </table>
                </div>
                <pre v-else-if="testResult.result_preview" class="td-test-result__pre cap-mono">{{
                  testResult.result_preview
                }}</pre>
                <div v-else class="td-empty-line">{{ t('cap.tools.detail.testResultEmpty') }}</div>
              </div>
            </section>

            <!-- 最近调用记录（表格化） -->
            <section class="td-section">
              <div class="td-section__head">
                <h3 class="td-section__title">{{ t('toolsPage.detail.recentRuns') }}</h3>
                <router-link :to="{ name: 'tool-runs', query: { tool_key: tool.key } }" class="td-text-link">
                  {{ t('toolsPage.detail.viewAllRuns') }}
                  <q-icon name="arrow_forward" size="14px" aria-hidden="true" />
                </router-link>
              </div>
              <div v-if="runsLoading" class="td-loading-box"><q-spinner-dots size="24px" /></div>
              <div v-else-if="recentRuns.length" class="td-table-wrap">
                <table class="td-table">
                  <thead>
                    <tr>
                      <th>{{ t('cap.tools.detail.runsColAgent') }}</th>
                      <th>{{ t('cap.tools.detail.runsColTime') }}</th>
                      <th>{{ t('cap.tools.detail.runsColDuration') }}</th>
                      <th class="td-col-status">{{ t('cap.tools.detail.runsColStatus') }}</th>
                    </tr>
                  </thead>
                  <tbody>
                    <tr v-for="r in recentRuns.slice(0, 6)" :key="r.id">
                      <td>
                        <div class="td-cell-main">
                          {{ r.agent_display_name || r.agent_id || t('cap.tools.detail.runsManualTest') }}
                        </div>
                      </td>
                      <td class="cap-mono td-cell-muted">{{ formatInvocationWhen(r.started_at) }}</td>
                      <td class="cap-mono td-cell-muted">{{ formatInvocationDuration(r.duration_ms) }}</td>
                      <td class="td-col-status">
                        <AppStatusChip :status="r.status" />
                      </td>
                    </tr>
                  </tbody>
                </table>
              </div>
              <div v-else class="td-empty-line">{{ t('toolsPage.detail.noRuns') }}</div>
            </section>
          </q-tab-panel>

          <!-- ==================== 2. 配置 ==================== -->
          <q-tab-panel name="config" class="q-pa-none">
            <tool-detail-config-panel
              :tool="tool"
              :config-json="configJson"
              :saving="configSaving"
              @update:config-json="$emit('update:configJson', $event)"
              @update:config-schema-json="$emit('update:configSchemaJson', $event)"
              @save="$emit('save-config')"
            />
          </q-tab-panel>

          <!-- ==================== 3. Agent ==================== -->
          <q-tab-panel name="agents" class="q-pa-none td-panel-stack">
            <div v-if="agentBindingLoading" class="td-loading-box">
              <q-spinner-dots size="24px" />
              <span class="td-cell-sub">{{ t('toolsPage.agentBinding.loading') }}</span>
            </div>
            <p v-else-if="agentBindingError" class="cap-note cap-note--alert" role="alert">
              <q-icon name="error_outline" size="16px" aria-hidden="true" />
              <span class="cap-note__body">{{ t('toolsPage.agentBinding.loadFailed') }}</span>
              <q-btn
                flat
                dense
                no-caps
                size="sm"
                color="primary"
                :label="t('toolsPage.agentBinding.retry')"
                @click="$emit('retry-agent-bindings')"
              />
            </p>
            <template v-else>
              <!-- 汇总 KPI 条 -->
              <div v-if="agentBindingSummary" class="td-metrics">
                <div class="td-metrics__cell">
                  <div
                    class="td-metrics__value cap-mono"
                    :class="agentBindingSummary.allowed > 0 ? 'text-positive' : ''"
                  >
                    {{ agentBindingSummary.allowed }}
                  </div>
                  <div class="td-metrics__label">{{ t('cap.tools.detail.agentSummaryAllowed') }}</div>
                </div>
                <div class="td-metrics__cell">
                  <div class="td-metrics__value cap-mono">{{ agentBindingSummary.denied }}</div>
                  <div class="td-metrics__label">{{ t('cap.tools.detail.agentSummaryDenied') }}</div>
                </div>
                <div class="td-metrics__cell">
                  <div class="td-metrics__value cap-mono">{{ agentBindingSummary.tools_disabled_agents }}</div>
                  <div class="td-metrics__label">{{ t('cap.tools.detail.agentSummaryDisabled') }}</div>
                </div>
                <div class="td-metrics__cell">
                  <div class="td-metrics__value cap-mono">{{ overrides.length }}</div>
                  <div class="td-metrics__label">{{ t('cap.tools.detail.agentSummaryOverrides') }}</div>
                </div>
              </div>

              <!-- 统一 Agent 权限表（带搜索与分段筛选，替代 3 个重复表格） -->
              <section class="td-section">
                <div class="td-section__head">
                  <h3 class="td-section__title">{{ t('cap.tools.agentsCanUse') }}</h3>
                  <router-link :to="{ name: 'agents' }" class="td-text-link">
                    {{ t('toolsPage.agentBinding.configHintLink') }}
                    <q-icon name="arrow_forward" size="14px" aria-hidden="true" />
                  </router-link>
                </div>

                <div class="td-agent-filter">
                  <q-input
                    v-model="agentSearch"
                    dense
                    outlined
                    clearable
                    class="td-agent-filter__search"
                    :placeholder="t('cap.tools.detail.agentSearchPlaceholder')"
                  >
                    <template #prepend><q-icon name="search" size="16px" /></template>
                  </q-input>
                  <div class="cap-seg" role="group">
                    <button
                      v-for="seg in agentFilterSegments"
                      :key="seg.value"
                      type="button"
                      :aria-pressed="agentFilter === seg.value"
                      @click="agentFilter = seg.value"
                    >
                      {{ seg.label }}
                    </button>
                  </div>
                </div>

                <div v-if="visibleAgentRows.length" class="td-table-wrap">
                  <table class="td-table">
                    <thead>
                      <tr>
                        <th>{{ t('toolsPage.agentBinding.colAgent') }}</th>
                        <th>{{ t('toolsPage.agentBinding.colProfile') }}</th>
                        <th>{{ t('toolsPage.agentBinding.colState') }}</th>
                        <th>{{ t('toolsPage.agentBinding.colReason') }}</th>
                        <th class="td-col-act">{{ t('cap.tools.detail.agentColAction') }}</th>
                      </tr>
                    </thead>
                    <tbody>
                      <tr v-for="row in visibleAgentRows" :key="row.agent_id">
                        <td>
                          <div class="td-cell-main">{{ row.agent_name }}</div>
                          <div class="td-cell-sub cap-mono">{{ row.agent_key }}</div>
                        </td>
                        <td>
                          <span class="td-type-pill">{{ toolProfileLabel(row.profile) }}</span>
                        </td>
                        <td>
                          <span
                            class="td-status-badge"
                            :class="row.effective_state === 'allowed' ? 'td-status-badge--ok' : 'td-status-badge--off'"
                          >
                            <i
                              class="cap-dot"
                              :class="row.effective_state === 'allowed' ? 'cap-dot--ok' : 'cap-dot--off'"
                              aria-hidden="true"
                            />
                            {{
                              row.effective_state === 'allowed'
                                ? t('toolsPage.agentBinding.stateAllowed')
                                : t('toolsPage.agentBinding.stateDenied')
                            }}
                          </span>
                          <span v-if="row.override_mode" class="td-pill td-pill--accent q-ml-xs">
                            {{ overrideModeLabel(row.override_mode) }}
                          </span>
                        </td>
                        <td class="td-cell-muted">{{ bindingReasonLabel(row.reason) }}</td>
                        <td class="td-col-act">
                          <q-btn
                            flat
                            dense
                            round
                            size="sm"
                            icon="tune"
                            :aria-label="t('cap.tools.detail.agentQuickOverride')"
                            @click="openAgentQuickOverride(row.agent_id)"
                          >
                            <q-tooltip>{{ t('cap.tools.detail.agentQuickOverride') }}</q-tooltip>
                          </q-btn>
                        </td>
                      </tr>
                    </tbody>
                  </table>
                </div>
                <div v-else class="td-empty-line">
                  {{
                    agentBindingSummary?.rows.length
                      ? t('cap.tools.detail.agentFilterEmpty')
                      : t('toolsPage.agentBinding.emptyAgents')
                  }}
                </div>

                <div v-if="remainingAgentCount > 0" class="td-show-more">
                  <q-btn
                    flat
                    dense
                    no-caps
                    size="sm"
                    color="primary"
                    :label="t('cap.tools.detail.agentShowMore', { n: remainingAgentCount })"
                    @click="agentShowAll = true"
                  />
                </div>
              </section>

              <!-- Agent 单独覆写表格 -->
              <section class="td-section">
                <div class="td-section__head">
                  <h3 class="td-section__title">{{ t('toolsPage.agentBinding.overridesTitle') }}</h3>
                  <q-btn
                    flat
                    dense
                    no-caps
                    size="sm"
                    color="primary"
                    icon="add"
                    :label="t('toolsPage.overrideMode.add')"
                    @click="$emit('edit-override', null)"
                  />
                </div>

                <div v-if="overridesLoading" class="td-loading-box"><q-spinner-dots size="22px" /></div>
                <div v-else-if="overrides.length" class="td-table-wrap">
                  <table class="td-table">
                    <thead>
                      <tr>
                        <th>{{ t('cap.tools.detail.overrideColAgent') }}</th>
                        <th>{{ t('cap.tools.detail.overrideColMode') }}</th>
                        <th>{{ t('cap.tools.detail.overrideColConfirm') }}</th>
                        <th>{{ t('cap.tools.detail.overrideColConfig') }}</th>
                        <th class="td-col-act">{{ t('cap.tools.detail.overrideColActions') }}</th>
                      </tr>
                    </thead>
                    <tbody>
                      <tr v-for="o in overrides" :key="o.id">
                        <td>
                          <div class="td-cell-main">{{ agentNameById(o.agent_id) }}</div>
                        </td>
                        <td>
                          <span class="td-status-badge" :class="overrideBadgeClass(o.mode)">
                            <i class="cap-dot" :class="overrideDotClass(o.mode)" aria-hidden="true" />
                            {{ modeLabel(o.mode) }}
                          </span>
                        </td>
                        <td class="td-cell-muted">
                          {{
                            o.requires_confirmation
                              ? t('cap.tools.detail.overrideConfirmYes')
                              : t('cap.tools.detail.overrideConfirmInherit')
                          }}
                        </td>
                        <td class="cap-mono td-cell-muted">{{ summarizeOverrideConfig(o.config_override_json) }}</td>
                        <td class="td-col-act">
                          <div class="td-row-actions">
                            <q-btn
                              flat
                              dense
                              round
                              size="sm"
                              icon="edit"
                              :aria-label="t('toolsPage.agentBinding.editOverride')"
                              @click="$emit('edit-override', o)"
                            >
                              <q-tooltip>{{ t('toolsPage.agentBinding.editOverride') }}</q-tooltip>
                            </q-btn>
                            <q-btn
                              flat
                              dense
                              round
                              size="sm"
                              icon="delete"
                              color="negative"
                              :aria-label="t('toolsPage.agentBinding.deleteOverride')"
                              @click="$emit('delete-override', o)"
                            >
                              <q-tooltip>{{ t('toolsPage.agentBinding.deleteOverride') }}</q-tooltip>
                            </q-btn>
                          </div>
                        </td>
                      </tr>
                    </tbody>
                  </table>
                </div>
                <div v-else class="td-empty-line">{{ t('toolsPage.agentBinding.noOverrides') }}</div>
              </section>
            </template>
          </q-tab-panel>

          <!-- ==================== 4. 生效规则 ==================== -->
          <q-tab-panel name="policy" class="q-pa-none td-panel-stack">
            <div v-if="policyLoading" class="td-loading-box"><q-spinner-dots size="24px" /></div>
            <template v-else-if="policyView">
              <!-- 最终判定结论卡 -->
              <div class="td-verdict" :class="`td-verdict--${policyView.final.tone}`" role="status">
                <q-icon :name="verdictIcon(policyView.final.tone)" size="20px" aria-hidden="true" />
                <div class="td-verdict__body">
                  <div class="td-verdict__label">{{ t('cap.tools.policy.final') }}{{ policyView.final.label }}</div>
                  <div class="td-verdict__sub">{{ t('cap.tools.policy.order') }}</div>
                </div>
                <span class="td-pill td-pill--neutral">
                  {{ t('cap.tools.detail.policyLayerCount', { n: policyView.layers.length }) }}
                </span>
              </div>

              <!-- 7 层校验链表格 -->
              <div class="td-table-wrap">
                <table class="td-table">
                  <thead>
                    <tr>
                      <th class="td-policy-col-no">{{ t('cap.tools.detail.policyColOrder') }}</th>
                      <th>{{ t('cap.tools.detail.policyColLayer') }}</th>
                      <th class="td-policy-col-status">{{ t('cap.tools.detail.policyColStatus') }}</th>
                      <th>{{ t('cap.tools.detail.policyColDetail') }}</th>
                    </tr>
                  </thead>
                  <tbody>
                    <tr v-for="(layer, i) in policyView.layers" :key="layer.key">
                      <td class="td-policy-col-no cap-mono">{{ String(i + 1).padStart(2, '0') }}</td>
                      <td>
                        <div class="td-cell-main">{{ layer.label }}</div>
                      </td>
                      <td class="td-policy-col-status">
                        <span class="td-status-badge" :class="policyBadgeClass(layer.tone)">
                          <i class="cap-dot" :class="`cap-dot--${layer.tone}`" aria-hidden="true" />
                          {{ policyStatusLabel(layer.tone) }}
                        </span>
                      </td>
                      <td>
                        <div class="td-policy-detail">
                          <span>{{ layer.verdict }}</span>
                          <q-btn
                            v-if="layer.key === 'agents'"
                            flat
                            dense
                            no-caps
                            size="xs"
                            color="primary"
                            :label="t('cap.tools.detail.policyGoAgents')"
                            @click="$emit('update:activeTab', 'agents')"
                          />
                          <q-btn
                            v-else-if="layer.key === 'permission' || layer.key === 'guard'"
                            flat
                            dense
                            no-caps
                            size="xs"
                            color="primary"
                            :label="t('cap.tools.detail.policyGoPlugins')"
                            :to="{ name: 'plugins' }"
                          />
                        </div>
                      </td>
                    </tr>
                  </tbody>
                </table>
              </div>
            </template>
          </q-tab-panel>
        </q-tab-panels>
      </div>
    </div>

    <tool-override-editor-dialog
      :open="overrideEditorOpen"
      :form="overrideForm"
      :editing="Boolean(editingOverride)"
      :saving="overrideSaving"
      :agent-options="agentOptions"
      :agents-loading="agentsLoading"
      :config-schema-json="tool?.config_schema_json"
      @update:open="$emit('update:overrideEditorOpen', $event)"
      @update:form="$emit('update:overrideForm', $event)"
      @save="$emit('save-override')"
    />
  </q-drawer>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useQuasar } from 'quasar';
import { useI18n } from 'vue-i18n';
import { toolPolicyChipCopy } from '../../features/tools/toolEditorCopy';
import type { ToolAgentBindingSummary } from '../../features/tools/toolAgentBindingSummary';
import type { Tool, ToolAgentOverride, ToolInvocation, ToolTestResult } from '../../features/tools/types';
import type { ToolOverrideForm } from '../../stores/tools/toolDetail';
import type { CapTone } from '../capability/capTypes';
import {
  riskLabel,
  runtimeStatusLabel,
  toolProfileLabel,
  bindingReasonLabel,
  overrideModeLabel,
  overrideModeShortLabel,
  formatToolArgsFirstPassRate,
  toolArgsFirstPassRateColor,
  formatInvocationWhen,
  formatInvocationDuration,
  formatToolSuccessRate,
  toolSuccessRateColor,
} from './toolUi';
import AppStatusChip from '../common/AppStatusChip.vue';
import ToolDetailConfigPanel from './ToolDetailConfigPanel.vue';
import ToolOverrideEditorDialog from './ToolOverrideEditorDialog.vue';
import ToolSchemaTable from './ToolSchemaTable.vue';
import ToolSchemaForm from './ToolSchemaForm.vue';
import ToolKeyValueTable from './ToolKeyValueTable.vue';
import { toolPolicyLayers, type ToolPolicyInput } from './toolPolicyLayers';

const props = defineProps<{
  open: boolean;
  tool: Tool | null;
  activeTab: string;
  overrides: ToolAgentOverride[];
  overridesLoading: boolean;
  recentRuns: ToolInvocation[];
  runsLoading: boolean;
  testArgsJson: string;
  testTimeoutSec: number;
  testRunning: boolean;
  testResult: ToolTestResult | null;
  configJson: string;
  configSaving: boolean;
  overrideEditorOpen: boolean;
  editingOverride: ToolAgentOverride | null;
  overrideSaving: boolean;
  overrideForm: ToolOverrideForm;
  agentBindingSummary: ToolAgentBindingSummary | null;
  agentBindingLoading: boolean;
  agentBindingError: boolean;
  agentOptions: { label: string; value: string }[];
  agentsLoading: boolean;
  policy?: ToolPolicyInput | null;
  policyLoading?: boolean;
}>();

const emit = defineEmits<{
  'update:activeTab': [value: string];
  'update:testArgsJson': [value: string];
  'update:testTimeoutSec': [value: number];
  'run-test': [];
  'update:configJson': [value: string];
  'update:configSchemaJson': [value: string];
  'save-config': [];
  'edit-override': [row: ToolAgentOverride | null, presetAgentId?: string];
  'delete-override': [row: ToolAgentOverride];
  'update:overrideEditorOpen': [value: boolean];
  'update:overrideForm': [value: ToolOverrideForm];
  'save-override': [];
  'retry-agent-bindings': [];
  'edit-tool': [tool: Tool];
  'remove-tool': [tool: Tool];
  close: [];
}>();

const $q = useQuasar();
const { t } = useI18n();

const policyChip = computed(() => toolPolicyChipCopy());
const policyView = computed(() => (props.tool && props.policy ? toolPolicyLayers(props.tool, props.policy, t) : null));

const AGENT_PAGE_CAP = 20;
type AgentFilterKey = 'all' | 'allowed' | 'denied' | 'disabled' | 'overridden';
const agentSearch = ref('');
const agentFilter = ref<AgentFilterKey>('all');
const agentShowAll = ref(false);

watch(
  () => props.tool?.id,
  () => {
    agentSearch.value = '';
    agentFilter.value = 'all';
    agentShowAll.value = false;
  },
);

watch([agentSearch, agentFilter], () => {
  agentShowAll.value = false;
});

function copyToolKey() {
  const key = props.tool?.key;
  if (!key || !navigator.clipboard?.writeText) return;
  void navigator.clipboard
    .writeText(key)
    .then(() => $q.notify({ type: 'positive', message: t('cap.tools.detail.keyCopied'), timeout: 1400 }))
    .catch(() => {});
}

function riskTone(level?: string): string {
  if (level === 'critical' || level === 'high') return 'danger';
  if (level === 'medium') return 'warn';
  return 'ok';
}

function runtimePillClass(status?: string): string {
  if (status === 'needs_config') return 'td-pill--warn';
  if (status === 'registered_only') return 'td-pill--off';
  return 'td-pill--ok';
}

const successRate = computed(() => (props.tool ? formatToolSuccessRate(props.tool) : '—'));
const successRateClass = computed(() => (props.tool ? `text-${toolSuccessRateColor(props.tool)}` : ''));

const latencyDisplay = computed(() => {
  const avg = props.tool?.avg_duration_ms;
  const p95 = props.tool?.p95_duration_ms;
  if ((avg == null || avg <= 0) && (!p95 || p95 <= 0)) return '—';
  const fmt = (ms?: number | null) => (ms == null || ms <= 0 ? '—' : formatInvocationDuration(ms));
  return `${fmt(avg)} / ${fmt(p95)}`;
});

const capabilitySummary = computed(() => {
  const flags: string[] = [];
  if (props.tool?.supports_streaming) flags.push(policyChip.value.supports_streaming.label);
  if (props.tool?.supports_concurrency) flags.push(policyChip.value.supports_concurrency.label);
  if (props.tool?.readonly) flags.push(t('cap.tools.tagReadonly'));
  return flags.length ? flags.join(' · ') : t('cap.tools.detail.capabilityNone');
});

const hasParamSchema = computed(() => {
  try {
    const parsed = JSON.parse(props.tool?.parameters_schema_json || '{}') as { properties?: Record<string, unknown> };
    return Boolean(parsed.properties && Object.keys(parsed.properties).length > 0);
  } catch {
    return false;
  }
});

const hasResultSchema = computed(() => {
  try {
    const parsed = JSON.parse(props.tool?.result_schema_json || '{}') as { properties?: Record<string, unknown> };
    return Boolean(parsed.properties && Object.keys(parsed.properties).length > 0);
  } catch {
    return false;
  }
});

const testResultRows = computed(() => {
  const preview = props.testResult?.result_preview;
  if (!preview) return [];
  try {
    const parsed = JSON.parse(preview);
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) return [];
    return Object.entries(parsed as Record<string, unknown>).map(([key, val]) => ({
      key,
      value: typeof val === 'object' && val !== null ? JSON.stringify(val) : String(val ?? '—'),
    }));
  } catch {
    return [];
  }
});

const agentFilterSegments = computed<Array<{ value: AgentFilterKey; label: string }>>(() => [
  { value: 'all', label: t('cap.tools.detail.agentFilterAll') },
  { value: 'allowed', label: t('cap.tools.detail.agentFilterAllowed') },
  { value: 'denied', label: t('cap.tools.detail.agentFilterDenied') },
  { value: 'disabled', label: t('cap.tools.detail.agentFilterDisabled') },
  { value: 'overridden', label: t('cap.tools.detail.agentFilterOverridden') },
]);

const filteredAgentRows = computed(() => {
  const rows = props.agentBindingSummary?.rows ?? [];
  const kw = agentSearch.value.trim().toLowerCase();
  const filtered = rows.filter((r) => {
    if (agentFilter.value === 'allowed' && r.effective_state !== 'allowed') return false;
    if (agentFilter.value === 'denied' && (!r.tools_enabled || r.effective_state === 'allowed')) return false;
    if (agentFilter.value === 'disabled' && r.tools_enabled) return false;
    if (agentFilter.value === 'overridden' && !r.override_mode) return false;
    if (kw && !r.agent_name.toLowerCase().includes(kw) && !r.agent_key.toLowerCase().includes(kw)) return false;
    return true;
  });
  // 可用与有覆写排在前面
  return [...filtered].sort((a, b) => {
    const score = (x: typeof a) =>
      (x.effective_state === 'allowed' ? 4 : 0) + (x.override_mode ? 2 : 0) + (x.tools_enabled ? 1 : 0);
    return score(b) - score(a);
  });
});

const visibleAgentRows = computed(() =>
  agentShowAll.value ? filteredAgentRows.value : filteredAgentRows.value.slice(0, AGENT_PAGE_CAP),
);

const remainingAgentCount = computed(() => Math.max(0, filteredAgentRows.value.length - visibleAgentRows.value.length));

function openAgentQuickOverride(agentId: string) {
  const existing = props.overrides.find((o) => o.agent_id === agentId) ?? null;
  emit('edit-override', existing, agentId);
}

function modeLabel(mode: string): string {
  return overrideModeShortLabel(mode);
}

function overrideBadgeClass(mode: string): string {
  if (mode === 'allow') return 'td-status-badge--ok';
  if (mode === 'deny') return 'td-status-badge--alert';
  return 'td-status-badge--off';
}

function overrideDotClass(mode: string): string {
  if (mode === 'allow') return 'cap-dot--ok';
  if (mode === 'deny') return 'cap-dot--alert';
  return 'cap-dot--off';
}

function summarizeOverrideConfig(raw?: string): string {
  try {
    const obj = JSON.parse(raw || '{}');
    if (obj && typeof obj === 'object' && !Array.isArray(obj)) {
      const count = Object.keys(obj).length;
      if (count > 0) return t('cap.tools.detail.overrideConfigCount', { n: count });
    }
  } catch {
    // ignore malformed json
  }
  return t('cap.tools.detail.overrideConfigDefault');
}

function agentNameById(id: string): string {
  const bindingRow = props.agentBindingSummary?.rows.find((r) => r.agent_id === id);
  if (bindingRow) return bindingRow.agent_name;
  const found = props.agentOptions.find((o) => o.value === id);
  return found ? found.label : id;
}

function verdictIcon(tone: CapTone): string {
  if (tone === 'ok') return 'check_circle';
  if (tone === 'alert') return 'block';
  return 'gavel';
}

function policyBadgeClass(tone: CapTone): string {
  if (tone === 'ok') return 'td-status-badge--ok';
  if (tone === 'alert') return 'td-status-badge--alert';
  if (tone === 'watch') return 'td-status-badge--warn';
  return 'td-status-badge--off';
}

function policyStatusLabel(tone: CapTone): string {
  if (tone === 'ok') return t('cap.tools.detail.policyStatusOk');
  if (tone === 'alert') return t('cap.tools.detail.policyStatusAlert');
  if (tone === 'watch') return t('cap.tools.detail.policyStatusWarn');
  if (tone === 'pending') return t('cap.tools.detail.policyStatusPending');
  return t('cap.tools.detail.policyStatusOff');
}

const agentTabLabel = computed(() => {
  const s = props.agentBindingSummary;
  if (!s || !s.total_agents) return 'Agent';
  return `Agent (${s.allowed}/${s.total_agents})`;
});

function onDrawerUpdate(val: boolean) {
  if (!val) emit('close');
}

function onActiveTabChange(val: string | number) {
  emit('update:activeTab', String(val));
}

function onEdit() {
  if (props.tool) emit('edit-tool', props.tool);
}

/** 拦截抽屉边界与非滚动区滚轮穿透，确保滚动仅作用于抽屉内部而不带动外层页面。 */
function onDrawerWheel(event: WheelEvent) {
  const shell = event.currentTarget as HTMLElement | null;
  if (!shell) return;
  const dy = event.deltaY;
  const dx = event.deltaX;
  if (dy === 0 && dx === 0) return;

  let el = event.target as HTMLElement | null;
  while (el && el !== shell) {
    const style = window.getComputedStyle(el);
    const canScrollY =
      dy !== 0 &&
      (style.overflowY === 'auto' || style.overflowY === 'scroll') &&
      el.scrollHeight > el.clientHeight + 1 &&
      ((dy < 0 && el.scrollTop > 0) || (dy > 0 && el.scrollTop + el.clientHeight < el.scrollHeight - 1));
    const canScrollX =
      dx !== 0 &&
      (style.overflowX === 'auto' || style.overflowX === 'scroll') &&
      el.scrollWidth > el.clientWidth + 1 &&
      ((dx < 0 && el.scrollLeft > 0) || (dx > 0 && el.scrollLeft + el.clientWidth < el.scrollWidth - 1));
    if (canScrollY || canScrollX) return;
    el = el.parentElement;
  }
  event.preventDefault();
}
</script>
