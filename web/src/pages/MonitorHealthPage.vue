<template>
  <!--
    Harness › 运行与治理 › 健康与告警（2026-11-19 拆出，2026-12-07 深化交互并将告警规则配置迁至「系统设置 › 告警规则」）。
    版式：单行工具栏（待处理弹框钮 + 告警规则设置入口 + 立即自检 + 刷新）→ 可点四格状态 →
    2×2 平衡仪表盘（自检 | 运行指标，告警监控 | 运行时自愈）；点击行打开深度检视弹框。
  -->
  <q-page class="app-standard-page op-page">
    <header class="op-toolbar">
      <div class="op-toolbar__left">
        <h1 class="op-toolbar__title">{{ t('ops.health.title') }}</h1>
        <button type="button" class="app-hint-btn" :aria-label="t('ops.health.title')">
          <q-icon name="error_outline" size="16px" aria-hidden="true" />
          <q-tooltip anchor="bottom middle" self="top middle" :offset="[0, 8]" max-width="400px">
            {{ t('ops.health.hint') }}
          </q-tooltip>
        </button>
        <span v-if="lastSyncedText" class="health-sync-pill op-num">
          <span class="op-dot op-dot--ok" aria-hidden="true" />
          {{ lastSyncedText }}
        </span>
      </div>

      <div class="op-toolbar__right">
        <button
          v-if="todos.length > 0"
          type="button"
          class="op-alert-pill"
          :class="{ 'op-alert-pill--danger': hasDangerTodo }"
          @click="todoDialogOpen = true"
        >
          <q-icon name="warning_amber" size="15px" aria-hidden="true" />
          <span>{{ t('ops.health.todo.badge', { n: todos.length }) }}</span>
        </button>

        <q-btn
          v-if="canManageAlertRules"
          outline
          dense
          no-caps
          icon="tune"
          class="health-rules-btn"
          :label="rulesButtonLabel"
          :to="{ path: '/settings', query: { tab: 'alerts' } }"
        >
          <q-tooltip>{{ t('ops.health.manageRulesTip') }}</q-tooltip>
        </q-btn>

        <q-btn
          unelevated
          dense
          no-caps
          color="primary"
          class="app-accent-btn"
          icon="play_arrow"
          :label="t('ops.health.runCheck')"
          :loading="selfCheckTriggering"
          @click="onTriggerSelfCheck"
        />

        <q-btn
          flat
          round
          dense
          icon="refresh"
          :loading="refreshing"
          :aria-label="t('ops.common.refresh')"
          @click="refreshAll"
        >
          <q-tooltip>{{ t('ops.common.refresh') }}</q-tooltip>
        </q-btn>
      </div>
    </header>

    <!-- 四格可交互状态条 -->
    <div class="op-kpis" role="list">
      <button
        v-for="k in kpis"
        :key="k.key"
        type="button"
        class="op-kpi"
        :class="`op-kpi--${k.tone}`"
        role="listitem"
        @click="onKpiClick(k.key)"
      >
        <span class="op-kpi__label">{{ k.label }}</span>
        <span class="op-kpi__value op-num">{{ k.value }}</span>
        <span class="op-kpi__sub">{{ k.sub }}</span>
      </button>
    </div>

    <!-- 2×2 平衡仪表盘 -->
    <div class="op-grid op-grid--health">
      <!-- 面板 1：系统自检（含近期历史快速回看） -->
      <section ref="selfCheckSectionRef" class="op-panel" :aria-label="t('ops.health.selfCheck.title')">
        <header class="op-panel__head">
          <h2 class="op-panel__title">{{ t('ops.health.selfCheck.title') }}</h2>
          <span v-if="activeReport" class="op-tag" :class="`op-tag--${checkTone(activeReport.overall_status)}`">
            {{ checkLabel(activeReport.overall_status) }}
          </span>
          <span v-if="isViewingHistory" class="op-tag op-tag--watch">
            {{ t('ops.health.selfCheck.historyBadge') }}
          </span>
          <span v-if="activeReport" class="op-panel__meta op-num">
            {{
              t('ops.health.selfCheck.at', {
                time: relativeTime(t, activeReport.finished_at),
                ms: activeReport.duration_ms,
              })
            }}
          </span>
        </header>

        <!-- 近期自检历史条（点击圆点可回看历史自检报告） -->
        <div v-if="selfCheckReports.length > 1" class="health-history-strip">
          <span class="health-history-strip__label">{{ t('ops.health.selfCheck.historyLabel') }}</span>
          <div class="health-history-strip__dots" role="tablist" :aria-label="t('ops.health.selfCheck.historyLabel')">
            <button
              v-for="(rep, idx) in selfCheckReports"
              :key="rep.id || idx"
              type="button"
              role="tab"
              class="health-history-dot"
              :class="[
                `health-history-dot--${checkTone(rep.overall_status)}`,
                { 'is-selected': activeReport?.id === rep.id },
              ]"
              :aria-selected="activeReport?.id === rep.id"
              :aria-label="`${formatDate(rep.finished_at)} · ${checkLabel(rep.overall_status)}`"
              @click="selectedReportId = idx === 0 ? '' : rep.id"
            >
              <q-tooltip>
                {{ formatDate(rep.finished_at) }} · {{ checkLabel(rep.overall_status) }} ({{ rep.duration_ms }} ms)
              </q-tooltip>
            </button>
          </div>
          <button v-if="isViewingHistory" type="button" class="health-text-btn" @click="selectedReportId = ''">
            {{ t('ops.health.selfCheck.backLatest') }}
          </button>
        </div>

        <p v-if="selfCheckError" class="op-note op-note--danger" role="alert">
          {{ t('ops.common.loadFailed', { msg: selfCheckError }) }}
        </p>
        <p v-if="!activeReport && !selfCheckLoading" class="op-empty">{{ t('ops.health.selfCheck.empty') }}</p>
        <ul v-else class="op-list">
          <li v-for="c in displayedChecks" :key="c.check_id">
            <button type="button" class="op-row" @click="openSelfCheckDetail(c)">
              <span class="op-dot" :class="`op-dot--${checkTone(c.status)}`" aria-hidden="true" />
              <span class="op-row__main">
                <span class="op-row__title">{{ checkerLabel(c.checker) }}</span>
                <span class="op-row__sub">{{ c.message }}</span>
              </span>
              <span class="op-tag" :class="`op-tag--${checkTone(c.status)}`">{{ checkLabel(c.status) }}</span>
            </button>
          </li>
        </ul>
        <template v-if="activeReport?.repair_actions.length">
          <h3 class="op-panel__sub">{{ t('ops.health.selfCheck.repairs') }}</h3>
          <ul class="op-list">
            <li v-for="(a, i) in activeReport.repair_actions" :key="i" class="op-row">
              <span class="op-dot" :class="a.success ? 'op-dot--ok' : 'op-dot--alert'" aria-hidden="true" />
              <span class="op-row__main">
                <span class="op-row__title">{{ a.action }}</span>
                <span class="op-row__sub">{{ a.message }}</span>
              </span>
            </li>
          </ul>
        </template>
      </section>

      <!-- 面板 2：运行指标矩阵（窗口选中同步驱动下方延迟分位条 + KPI） -->
      <MetricsMatrix
        class="op-panel op-matrix"
        :slices="matrixSlices"
        :active-window="activeWindow"
        @select-window="activeWindow = $event"
        @retry="reloadMatrixOne"
        @drill="onMatrixDrill"
      >
        <template #footer>
          <div v-if="selectedWindowMetrics" class="health-latency-strip">
            <span class="health-latency-strip__win">
              {{ windowLabel(activeWindow) }}
            </span>
            <div class="health-latency-strip__items op-num">
              <span class="health-latency-kv">
                <em>{{ t('monitorPage.runner.avgLatency') }}</em>
                <strong>{{ formatDuration(selectedWindowMetrics.avg_duration_ms) }}</strong>
              </span>
              <span class="health-latency-kv">
                <em>{{ t('monitorPage.runner.p50Latency') }}</em>
                <strong>{{ formatDuration(selectedWindowMetrics.p50_duration_ms) }}</strong>
              </span>
              <span class="health-latency-kv">
                <em>{{ t('monitorPage.runner.p95Latency') }}</em>
                <strong>{{ formatDuration(selectedWindowMetrics.p95_duration_ms) }}</strong>
              </span>
              <span class="health-latency-kv">
                <em>{{ t('monitorPage.runner.p99Latency') }}</em>
                <strong>{{ formatDuration(selectedWindowMetrics.p99_duration_ms) }}</strong>
              </span>
            </div>
          </div>
        </template>
      </MetricsMatrix>

      <!-- 面板 3：告警监控（实时触发态规则 + 最近告警事件归并） -->
      <section ref="alertsSectionRef" class="op-panel" :aria-label="t('ops.health.alerts.title')">
        <header class="op-panel__head">
          <h2 class="op-panel__title">
            {{ t('ops.health.alerts.title') }}<span class="op-panel__count op-num">{{ alertsTotal }}</span>
          </h2>

          <div class="health-panel-head-right">
            <div class="health-mini-seg" role="tablist" :aria-label="t('ops.health.alerts.filterAria')">
              <button
                v-for="f in alertFilters"
                :key="f.key"
                type="button"
                role="tab"
                class="health-mini-seg__btn"
                :class="{ 'is-active': alertFilter === f.key }"
                :aria-selected="alertFilter === f.key"
                @click="alertFilter = f.key"
              >
                {{ f.label }}
              </button>
            </div>

            <router-link
              v-if="canManageAlertRules"
              class="op-link health-panel-link"
              :to="{ path: '/settings', query: { tab: 'alerts' } }"
            >
              {{ t('ops.health.manageRules') }}
            </router-link>
          </div>
        </header>

        <!-- 实时规则监控态摘要条 -->
        <div v-if="!alertRulesLoading" class="health-rules-watch" :class="{ 'is-firing': firingRules.length > 0 }">
          <div class="health-rules-watch__head">
            <span
              class="op-dot"
              :class="firingRules.length > 0 ? 'op-dot--alert' : enabledRulesCount > 0 ? 'op-dot--ok' : 'op-dot--off'"
              aria-hidden="true"
            />
            <span class="health-rules-watch__text">
              {{
                firingRules.length > 0
                  ? t('ops.health.rulesWatch.firing', { n: firingRules.length, enabled: enabledRulesCount })
                  : enabledRulesCount > 0
                    ? t('ops.health.rulesWatch.allOk', { enabled: enabledRulesCount })
                    : t('ops.health.rulesWatch.none')
              }}
            </span>
          </div>

          <ul v-if="firingRules.length > 0" class="health-firing-list">
            <li v-for="fr in firingRules" :key="fr.rule.id || fr.rule.name" class="health-firing-item">
              <span class="health-firing-item__name">{{ fr.displayName }}</span>
              <span class="health-firing-item__val op-num">{{ fr.valueSummary }}</span>
              <router-link v-if="fr.link" :to="fr.link.to" class="op-link">{{ fr.link.label }}</router-link>
            </li>
          </ul>
        </div>

        <p v-if="alertsError" class="op-note op-note--danger" role="alert">
          {{ t('ops.common.loadFailed', { msg: alertsError }) }}
        </p>
        <p v-if="!alerts.length && !alertsLoading" class="op-empty">{{ t('ops.health.alerts.empty') }}</p>
        <p v-else-if="!filteredAlertGroups.length" class="op-empty">{{ t('ops.health.alerts.emptyFiltered') }}</p>
        <ul v-else class="op-list health-scroll-list">
          <li v-for="g in filteredAlertGroups" :key="g.key">
            <button type="button" class="op-row" @click="openAlertDetail(g)">
              <span
                class="op-dot"
                :class="g.activeFiring ? (g.critical ? 'op-dot--alert' : 'op-dot--watch') : 'op-dot--ok'"
                aria-hidden="true"
              />
              <span class="op-row__main">
                <span class="op-row__title">{{ g.name }}</span>
                <span class="op-row__sub">{{ g.detail }}</span>
              </span>
              <span
                class="op-tag"
                :class="g.activeFiring ? (g.critical ? 'op-tag--alert' : 'op-tag--watch') : 'op-tag--ok'"
              >
                {{ g.activeFiring ? t('ops.health.alerts.stateFiring') : t('ops.health.alerts.stateRecovered') }}
              </span>
              <span class="op-tag op-num" :class="g.critical ? 'op-tag--alert' : 'op-tag--watch'">
                {{ t('ops.health.alerts.times', { n: g.count }) }}
              </span>
              <span class="op-row__time op-num">{{ relativeTime(t, g.at) }}</span>
            </button>
          </li>
        </ul>
      </section>

      <!-- 面板 4：运行时自愈（含状态筛选 + 高频失败规则筛选芯片） -->
      <section ref="healSectionRef" class="op-panel" :aria-label="t('ops.health.heal.title')">
        <header class="op-panel__head">
          <h2 class="op-panel__title">
            {{ t('ops.health.heal.title') }}
            <button type="button" class="app-hint-btn" :aria-label="t('ops.health.heal.title')">
              <q-icon name="error_outline" size="16px" aria-hidden="true" />
              <q-tooltip anchor="bottom middle" self="top middle" :offset="[0, 8]" max-width="360px">
                {{ t('ops.health.heal.hint') }}
              </q-tooltip>
            </button>
            <span v-if="heal?.total" class="op-panel__count op-num">{{ heal.total }}</span>
          </h2>
          <div v-if="healRecords.length > 0" class="health-panel-head-right">
            <div class="health-mini-seg" role="tablist" :aria-label="t('ops.health.heal.filterAria')">
              <button
                v-for="f in healFilters"
                :key="f.key"
                type="button"
                role="tab"
                class="health-mini-seg__btn"
                :class="{ 'is-active': healFilter === f.key }"
                :aria-selected="healFilter === f.key"
                @click="healFilter = f.key"
              >
                {{ f.label }}
              </button>
            </div>
          </div>
        </header>

        <p v-if="healError" class="op-note op-note--danger" role="alert">
          {{ t('ops.common.loadFailed', { msg: healError }) }}
        </p>
        <p v-if="!heal?.total && !healRecords.length" class="op-empty">{{ t('ops.health.heal.empty') }}</p>
        <template v-else>
          <template v-if="heal?.top_fail_rules.length">
            <div class="health-sub-row">
              <h3 class="op-panel__sub health-sub-row__title">{{ t('ops.health.heal.topFail') }}</h3>
              <button v-if="selectedHealRuleId" type="button" class="health-text-btn" @click="selectedHealRuleId = ''">
                {{ t('ops.common.reset') }}
              </button>
            </div>
            <ul class="op-chips">
              <li v-for="r in heal.top_fail_rules" :key="r.rule_id">
                <button
                  type="button"
                  class="op-tag op-tag--watch health-chip-btn"
                  :class="{ 'is-active': selectedHealRuleId === r.rule_id }"
                  :title="r.rule_id"
                  @click="selectedHealRuleId = selectedHealRuleId === r.rule_id ? '' : r.rule_id"
                >
                  {{ healRuleText(r.rule_id) }} <span class="op-num">×{{ r.count }}</span>
                </button>
              </li>
            </ul>
            <h3 class="op-panel__sub">{{ t('ops.health.heal.records') }}</h3>
          </template>

          <p v-if="!filteredHealRecords.length" class="op-empty">{{ t('ops.health.heal.emptyFiltered') }}</p>
          <ul v-else class="op-list health-scroll-list">
            <li v-for="r in filteredHealRecords" :key="r.id">
              <button type="button" class="op-row" @click="openHealDetail(r)">
                <span class="op-dot" :class="`op-dot--${healTone(r.status)}`" aria-hidden="true" />
                <span class="op-row__main">
                  <span class="op-row__title" :title="healTitle(r)">{{ healTitle(r) }}</span>
                  <span class="op-row__sub" :title="healSummary(r)">{{ healSummary(r) }}</span>
                </span>
                <span class="op-tag" :class="`op-tag--${healTone(r.status)}`">{{ healStatusLabel(r.status) }}</span>
                <span class="op-row__time op-num">{{ relativeTime(t, r.created_at) }}</span>
              </button>
            </li>
          </ul>
        </template>
      </section>
    </div>

    <!-- 待处理问题清单弹框（取代主列表上方常驻大块提示） -->
    <AppDialog v-model="todoDialogOpen" :title="t('ops.health.todo.title')" icon="warning_amber" size="md">
      <template #header-actions>
        <button type="button" class="app-hint-btn" :aria-label="t('ops.health.todo.title')">
          <q-icon name="error_outline" size="16px" aria-hidden="true" />
          <q-tooltip anchor="bottom middle" self="top middle" :offset="[0, 8]" max-width="360px">
            {{ t('ops.health.todo.hint') }}
          </q-tooltip>
        </button>
      </template>
      <p v-if="!todos.length" class="op-empty">{{ t('ops.health.todo.none') }}</p>
      <ul v-else class="op-list">
        <li v-for="item in todos" :key="item.key">
          <router-link v-if="item.to" :to="item.to" class="op-row" @click="todoDialogOpen = false">
            <span class="op-dot" :class="`op-dot--${item.tone}`" aria-hidden="true" />
            <span class="op-row__main">
              <span class="op-row__title">{{ item.title }}</span>
              <span class="op-row__sub" :title="item.sub">{{ item.sub }}</span>
            </span>
            <span v-if="item.action" class="op-link">{{ item.action }}</span>
          </router-link>
          <button v-else-if="item.check" type="button" class="op-row" @click="inspectCheckFromTodo(item.check)">
            <span class="op-dot" :class="`op-dot--${item.tone}`" aria-hidden="true" />
            <span class="op-row__main">
              <span class="op-row__title">{{ item.title }}</span>
              <span class="op-row__sub" :title="item.sub">{{ item.sub }}</span>
            </span>
            <span class="op-link">{{ t('ops.common.detail') }}</span>
          </button>
          <div v-else class="op-row">
            <span class="op-dot" :class="`op-dot--${item.tone}`" aria-hidden="true" />
            <span class="op-row__main">
              <span class="op-row__title">{{ item.title }}</span>
              <span class="op-row__sub" :title="item.sub">{{ item.sub }}</span>
            </span>
          </div>
        </li>
      </ul>
      <template #actions>
        <q-btn flat dense no-caps :label="t('ops.common.close')" @click="todoDialogOpen = false" />
      </template>
    </AppDialog>

    <!-- 深度检视 1：自检项详情 -->
    <AppDialog
      v-model="selfCheckDialogOpen"
      :title="t('ops.health.selfCheckDetail.title')"
      :subtitle="selectedCheck ? checkerLabel(selectedCheck.checker) : ''"
      icon="health_and_safety"
      size="md"
    >
      <div v-if="selectedCheck" class="health-detail-body">
        <div class="op-kv-grid">
          <div class="op-kv-grid__item">
            <span class="op-kv-grid__label">{{ t('ops.health.selfCheck.title') }}</span>
            <span class="op-kv-grid__val op-num">{{ selectedCheck.checker }}</span>
          </div>
          <div class="op-kv-grid__item">
            <span class="op-kv-grid__label">{{ t('ops.health.selfCheckDetail.status') }}</span>
            <span class="op-kv-grid__val">
              <span class="op-tag" :class="`op-tag--${checkTone(selectedCheck.status)}`">
                {{ checkLabel(selectedCheck.status) }}
              </span>
            </span>
          </div>
          <div class="op-kv-grid__item">
            <span class="op-kv-grid__label">
              {{
                selectedCheckProbeMs !== null
                  ? t('ops.health.selfCheckDetail.probeLatency')
                  : t('ops.health.selfCheckDetail.reportDuration')
              }}
            </span>
            <span class="op-kv-grid__val op-num">
              {{
                selectedCheckProbeMs !== null
                  ? `${selectedCheckProbeMs} ms`
                  : activeReport
                    ? `${activeReport.duration_ms} ms`
                    : t('ops.common.none')
              }}
            </span>
          </div>
          <div class="op-kv-grid__item">
            <span class="op-kv-grid__label">{{ t('ops.health.selfCheckDetail.checkedAt') }}</span>
            <span class="op-kv-grid__val op-num">{{ formatDate(selectedCheck.checked_at) }}</span>
          </div>
        </div>

        <div class="health-detail-section">
          <div class="health-detail-section__head">
            <span class="health-detail-section__title">{{ t('ops.health.selfCheckDetail.message') }}</span>
          </div>
          <p class="health-detail-summary">{{ selectedCheck.message || t('ops.common.none') }}</p>
        </div>

        <div class="health-detail-section">
          <div class="health-detail-section__head">
            <span class="health-detail-section__title">{{ t('ops.health.selfCheckDetail.details') }}</span>
            <q-btn
              v-if="selectedCheckDetailsText"
              flat
              dense
              no-caps
              size="sm"
              icon="content_copy"
              :label="t('ops.common.copy')"
              @click="copyText(selectedCheckDetailsText)"
            />
          </div>
          <pre v-if="selectedCheckDetailsText" class="op-code-block">{{ selectedCheckDetailsText }}</pre>
          <p v-else class="op-empty">{{ t('ops.health.selfCheckDetail.noDetails') }}</p>
        </div>
      </div>
      <template #actions>
        <q-btn flat dense no-caps :label="t('ops.common.close')" @click="selfCheckDialogOpen = false" />
      </template>
    </AppDialog>

    <!-- 深度检视 2：告警详情 -->
    <AppDialog
      v-model="alertDialogOpen"
      :title="t('ops.health.alertDetail.title')"
      :subtitle="selectedAlert?.name ?? ''"
      icon="notifications_active"
      size="md"
    >
      <div v-if="selectedAlert" class="health-detail-body">
        <div class="op-kv-grid">
          <div class="op-kv-grid__item">
            <span class="op-kv-grid__label">{{ t('ops.health.alertDetail.rule') }}</span>
            <span class="op-kv-grid__val" :title="selectedAlert.ruleName">{{ selectedAlert.ruleName }}</span>
          </div>
          <div class="op-kv-grid__item">
            <span class="op-kv-grid__label">{{ t('ops.health.selfCheckDetail.status') }}</span>
            <span class="op-kv-grid__val">
              <span
                class="op-tag"
                :class="
                  selectedAlert.activeFiring
                    ? selectedAlert.critical
                      ? 'op-tag--alert'
                      : 'op-tag--watch'
                    : 'op-tag--ok'
                "
              >
                {{
                  selectedAlert.activeFiring
                    ? t('ops.health.alerts.stateFiring')
                    : t('ops.health.alerts.stateRecovered')
                }}
              </span>
            </span>
          </div>
          <div class="op-kv-grid__item">
            <span class="op-kv-grid__label">{{ t('ops.health.alertDetail.metric') }}</span>
            <span class="op-kv-grid__val op-num" :title="selectedAlert.metricKey">
              {{ selectedAlert.metricKey || t('ops.common.none') }}
            </span>
          </div>
          <div class="op-kv-grid__item">
            <span class="op-kv-grid__label">{{ t('ops.health.alertDetail.currentValue') }}</span>
            <span class="op-kv-grid__val op-num">{{ selectedAlert.currentValueText }}</span>
          </div>
          <div class="op-kv-grid__item">
            <span class="op-kv-grid__label">{{ t('ops.health.alertDetail.threshold') }}</span>
            <span class="op-kv-grid__val op-num">{{ selectedAlert.thresholdText }}</span>
          </div>
          <div class="op-kv-grid__item">
            <span class="op-kv-grid__label">{{ t('ops.health.alertDetail.count') }}</span>
            <span class="op-kv-grid__val op-num">{{ t('ops.health.alerts.times', { n: selectedAlert.count }) }}</span>
          </div>
          <div class="op-kv-grid__item">
            <span class="op-kv-grid__label">{{ t('ops.health.alertDetail.lastTime') }}</span>
            <span class="op-kv-grid__val op-num">{{ formatDate(selectedAlert.at) }}</span>
          </div>
          <div v-if="selectedAlert.recoveredAt" class="op-kv-grid__item">
            <span class="op-kv-grid__label">{{ t('ops.health.alertDetail.recoveredAt') }}</span>
            <span class="op-kv-grid__val op-num">{{ formatDate(selectedAlert.recoveredAt) }}</span>
          </div>
        </div>

        <div class="health-detail-section">
          <div class="health-detail-section__head">
            <span class="health-detail-section__title">{{ t('ops.health.alertDetail.payload') }}</span>
            <q-btn
              flat
              dense
              no-caps
              size="sm"
              icon="content_copy"
              :label="t('ops.common.copy')"
              @click="copyText(selectedAlertPayloadText)"
            />
          </div>
          <pre class="op-code-block">{{ selectedAlertPayloadText }}</pre>
        </div>
      </div>
      <template #actions>
        <q-btn
          v-if="canManageAlertRules"
          outline
          dense
          no-caps
          color="primary"
          icon="tune"
          :label="t('ops.health.manageRules')"
          :to="{ path: '/settings', query: { tab: 'alerts' } }"
          @click="alertDialogOpen = false"
        />
        <q-btn
          v-if="selectedAlert?.link"
          unelevated
          dense
          no-caps
          color="primary"
          class="app-accent-btn"
          icon="open_in_new"
          :label="selectedAlert.link.label"
          :to="selectedAlert.link.to"
          @click="alertDialogOpen = false"
        />
        <q-btn flat dense no-caps :label="t('ops.common.close')" @click="alertDialogOpen = false" />
      </template>
    </AppDialog>

    <!-- 深度检视 3：自愈记录详情（全字段中英文本地化） -->
    <AppDialog
      v-model="healDialogOpen"
      :title="t('ops.health.heal.detailTitle')"
      :subtitle="selectedHeal ? healTitle(selectedHeal) : ''"
      icon="healing"
      size="md"
    >
      <div v-if="selectedHeal" class="health-detail-body">
        <div class="op-kv-grid">
          <div class="op-kv-grid__item">
            <span class="op-kv-grid__label">{{ t('ops.health.selfCheckDetail.status') }}</span>
            <span class="op-kv-grid__val">
              <span class="op-tag" :class="`op-tag--${healTone(selectedHeal.status)}`">
                {{ healStatusLabel(selectedHeal.status) }}
              </span>
            </span>
          </div>
          <div class="op-kv-grid__item">
            <span class="op-kv-grid__label">{{ t('ops.health.alertDetail.rule') }}</span>
            <span class="op-kv-grid__val" :title="selectedHeal.rule_id">
              {{ healRuleText(selectedHeal.rule_id) }}
            </span>
          </div>
          <div class="op-kv-grid__item">
            <span class="op-kv-grid__label">{{ t('ops.health.heal.fields.ruleId') }}</span>
            <span class="op-kv-grid__val op-num" :title="selectedHeal.rule_id">
              {{ selectedHeal.rule_id || t('ops.common.none') }}
            </span>
          </div>
          <div class="op-kv-grid__item">
            <span class="op-kv-grid__label">{{ t('ops.health.heal.fields.trigger') }}</span>
            <span class="op-kv-grid__val" :title="selectedHeal.trigger_type">
              {{ healTriggerText(selectedHeal.trigger_type) }}
            </span>
          </div>
          <div class="op-kv-grid__item">
            <span class="op-kv-grid__label">{{ t('ops.health.heal.fields.action') }}</span>
            <span class="op-kv-grid__val" :title="selectedHeal.fix_action_type">
              {{ healActionText(selectedHeal.fix_action_type) }}
            </span>
          </div>
          <div v-if="selectedHeal.confidence != null" class="op-kv-grid__item">
            <span class="op-kv-grid__label">{{ t('ops.health.heal.fields.confidence') }}</span>
            <span class="op-kv-grid__val op-num">{{ formatPercent(selectedHeal.confidence) }}</span>
          </div>
          <div v-if="selectedHeal.runtime_heal_attempts != null" class="op-kv-grid__item">
            <span class="op-kv-grid__label">{{ t('ops.health.heal.fields.attempts') }}</span>
            <span class="op-kv-grid__val op-num">{{ selectedHeal.runtime_heal_attempts }}</span>
          </div>
          <div class="op-kv-grid__item">
            <span class="op-kv-grid__label">{{ t('ops.health.heal.fields.sessionId') }}</span>
            <span class="op-kv-grid__val op-num" :title="selectedHeal.session_id">
              {{ selectedHeal.session_id || t('ops.common.none') }}
            </span>
          </div>
          <div class="op-kv-grid__item">
            <span class="op-kv-grid__label">{{ t('ops.health.heal.fields.traceId') }}</span>
            <span class="op-kv-grid__val op-num" :title="selectedHeal.trace_id">
              {{ selectedHeal.trace_id || t('ops.common.none') }}
            </span>
          </div>
          <div class="op-kv-grid__item">
            <span class="op-kv-grid__label">{{ t('ops.health.heal.fields.createdAt') }}</span>
            <span class="op-kv-grid__val op-num">{{ formatDate(selectedHeal.created_at) }}</span>
          </div>
        </div>

        <div v-if="selectedHealActionDesc" class="health-detail-section">
          <div class="health-detail-section__head">
            <span class="health-detail-section__title">{{ t('ops.health.heal.fields.actionEffect') }}</span>
          </div>
          <p class="health-detail-summary">{{ selectedHealActionDesc }}</p>
        </div>

        <div class="health-detail-section">
          <div class="health-detail-section__head">
            <span class="health-detail-section__title">{{ t('ops.health.selfCheckDetail.message') }}</span>
            <q-btn
              v-if="selectedHeal.reason"
              flat
              dense
              no-caps
              size="sm"
              icon="content_copy"
              :label="t('ops.common.copy')"
              @click="copyText(selectedHeal.reason)"
            />
          </div>
          <p class="health-detail-summary">{{ healSummary(selectedHeal) }}</p>
          <pre
            v-if="selectedHeal.reason && selectedHeal.reason.trim() !== healSummary(selectedHeal)"
            class="op-code-block"
          >
            {{ selectedHeal.reason }}
          </pre>
        </div>
      </div>
      <template #actions>
        <q-btn
          v-if="selectedHeal?.trace_id"
          unelevated
          dense
          no-caps
          color="primary"
          class="app-accent-btn"
          icon="timeline"
          :label="t('ops.health.heal.openTrace')"
          :to="{ path: '/monitor/logs', query: { tab: 'traces', trace: selectedHeal.trace_id } }"
          @click="healDialogOpen = false"
        />
        <q-btn flat dense no-caps :label="t('ops.common.close')" @click="healDialogOpen = false" />
      </template>
    </AppDialog>
  </q-page>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import { useRouter } from 'vue-router';
import { useQuasar } from 'quasar';
import { storeToRefs } from 'pinia';
import AppDialog from '../components/common/AppDialog.vue';
import MetricsMatrix from '../components/monitor/MetricsMatrix.vue';
import { useMonitorHealth } from '../features/monitor/useMonitorHealth';
import { useRunnerMetricsMatrix } from '../features/monitor/useRunnerMetricsMatrix';
import { useFailureReasons } from '../features/usage/useFailureReasons';
import { relativeTime } from '../features/monitor/eventView';
import {
  formatHealSummary,
  formatHealTitle,
  healActionDesc,
  healActionLabel,
  healRuleLabel,
  healTriggerLabel,
} from '../features/monitor/healView';
import {
  alertRuleStateOf,
  compactJSON,
  formatDate,
  formatMetricValue,
  formatPercent,
  metricI18nKey,
  parseJSON,
} from '../features/monitor/utils';
import { useMonitorStore } from '../stores/monitor';
import { useNavStore } from '../stores/nav';
import type { MatrixMetricKey } from '../features/monitor/metricsMatrix';
import type { HealRecord, MonitorAlertRule, PlatformResource, SelfCheckResult } from '../features/monitor/types';
import type { FailureReason } from '../features/usage/useFailureReasons';

const { t, te } = useI18n();
const router = useRouter();
const $q = useQuasar();
const navStore = useNavStore();
const monitorStore = useMonitorStore();
const { alertRules, alertRulesLoading, alertMetrics } = storeToRefs(monitorStore);

const canManageAlertRules = computed(() => navStore.isPathVisible('/settings'));

const activeWindow = ref(60);
const selectedReportId = ref('');
const alertFilter = ref<'all' | 'firing' | 'critical'>('all');
const healFilter = ref<'all' | 'failed' | 'healed'>('all');
const selectedHealRuleId = ref('');

const selfCheckSectionRef = ref<HTMLElement | null>(null);
const alertsSectionRef = ref<HTMLElement | null>(null);
const healSectionRef = ref<HTMLElement | null>(null);

const { slices: matrixSlices, reloadOne: reloadMatrixOne, reloadAll: reloadMatrixAll } = useRunnerMetricsMatrix();

// 近 7 天失败的模型调用按原因归并：内置 Agent 模型丢失这类配置问题会持续失败，放进「需要处理」
const failures = useFailureReasons();
const FAILURE_RANGE = '7d';

async function loadRuleSnapshot() {
  await Promise.all([
    monitorStore.loadAlertRules().catch(() => undefined),
    monitorStore.loadAlertMetrics().catch(() => undefined),
  ]);
}

onMounted(() => {
  void failures.load({ range: FAILURE_RANGE });
  void loadRuleSnapshot();
});

const {
  selfCheckReports,
  latest,
  checks,
  failedChecks,
  selfCheckLoading,
  selfCheckTriggering,
  selfCheckError,
  triggerSelfCheck,
  alerts,
  alertsTotal,
  alerts24h,
  alerts24hTruncated,
  alertsLoading,
  alertsError,
  heal,
  healRecords,
  healError,
  refreshing,
  lastSyncedAt,
  refresh,
} = useMonitorHealth({
  onAutoRefresh: () => {
    void failures.load({ range: FAILURE_RANGE });
    void reloadMatrixAll();
    void loadRuleSnapshot();
  },
});

const lastSyncedText = computed(() => {
  if (!lastSyncedAt.value) return '';
  const d = new Date(lastSyncedAt.value);
  if (Number.isNaN(d.getTime())) return '';
  return t('ops.health.syncedAt', { time: d.toLocaleTimeString([], { hour12: false }) });
});

// 支持点击历史圆点回看最近 8 次自检报告
const activeReport = computed(() => {
  if (!selectedReportId.value) return latest.value;
  return selfCheckReports.value.find((r) => r.id === selectedReportId.value) ?? latest.value;
});
const isViewingHistory = computed(() =>
  Boolean(selectedReportId.value && activeReport.value && latest.value && activeReport.value.id !== latest.value.id),
);
const displayedChecks = computed(() => {
  if (!isViewingHistory.value) return checks.value;
  const rows = activeReport.value?.check_results ?? [];
  const rank = (s: string) => (s === 'failed' ? 0 : s === 'warning' ? 1 : 2);
  return [...rows].sort((a, b) => rank(a.status) - rank(b.status));
});

async function onTriggerSelfCheck() {
  selectedReportId.value = '';
  const report = await triggerSelfCheck();
  if (report) {
    $q.notify({
      type: report.overall_status === 'passed' ? 'positive' : 'warning',
      message: t('ops.health.selfCheck.triggered', { status: checkLabel(report.overall_status) }),
      timeout: 2200,
    });
  }
}

/** 告警该去哪看：失败率类 → 失败的运行；死信 → 今日收件箱；缓存命中 → 用量成本；技能/记忆 → 对应资产页 */
function alertLink(metricKey: string): { to: string; label: string } | null {
  if (metricKey.startsWith('runner.'))
    return { to: '/monitor/logs?status=error', label: t('ops.health.alerts.goRuns') };
  if (metricKey.startsWith('sequencer.')) return { to: '/workbench', label: t('ops.health.alerts.goInbox') };
  if (metricKey.startsWith('llm.')) return { to: '/usage/events', label: t('ops.health.alerts.goUsage') };
  if (metricKey.startsWith('skill.')) return { to: '/skills', label: t('ops.health.alerts.goSkills') };
  if (metricKey.startsWith('memory.')) return { to: '/memory', label: t('ops.health.alerts.goMemory') };
  return null;
}

type Tone = 'ok' | 'watch' | 'alert' | 'off';

function checkTone(status: string): Tone {
  if (status === 'passed') return 'ok';
  if (status === 'warning') return 'watch';
  return 'alert';
}
function checkLabel(status: string) {
  return t(`ops.status.${checkTone(status)}`);
}
function checkerLabel(name: string) {
  const key = `ops.health.selfCheck.checker.${name}`;
  return te(key) ? t(key) : name;
}

function windowLabel(minutes: number): string {
  const known: Record<number, string> = {
    15: 'monitorPage.runner.windowOption.m15',
    60: 'monitorPage.runner.windowOption.h1',
    360: 'monitorPage.runner.windowOption.h6',
    1440: 'monitorPage.runner.windowOption.h24',
  };
  const key = known[minutes];
  return key ? t(key) : `${minutes}m`;
}

function formatDuration(ms?: number): string {
  if (ms == null || !Number.isFinite(ms) || ms <= 0) return t('ops.common.none');
  return ms >= 1000 ? `${(ms / 1000).toFixed(1)}s` : `${Math.round(ms)}ms`;
}

function healTone(status: string): Tone {
  if (status === 'observed_healed' || status === 'applied' || status === 'success') return 'ok';
  if (status === 'skipped_no_rule') return 'off';
  if (status.startsWith('skipped_')) return 'watch';
  if (status === 'observed_failed' || status === 'failed' || status === 'alert_fired') return 'alert';
  return 'off';
}

function healStatusLabel(status: string): string {
  const key = `ops.health.heal.status.${status}`;
  return te(key) ? t(key) : t('ops.health.heal.status.unknown');
}

function healRuleText(ruleId?: string): string {
  return healRuleLabel(t, te, ruleId);
}

function healTriggerText(triggerType?: string): string {
  return healTriggerLabel(t, te, triggerType);
}

function healActionText(actionType?: string): string {
  return healActionLabel(t, te, actionType);
}

function healTitle(r: HealRecord): string {
  return formatHealTitle(t, te, r);
}

function healSummary(r: HealRecord): string {
  return formatHealSummary(t, te, r);
}

const selectedHealActionDesc = computed(() =>
  selectedHeal.value ? healActionDesc(t, te, selectedHeal.value.fix_action_type) : '',
);

// ——— 实时规则监控态 ———
const rulesById = computed(() => new Map(alertRules.value.map((r) => [r.id, r])));
const metricsByKey = computed(() => new Map(alertMetrics.value.map((m) => [m.key, m])));

const enabledRulesCount = computed(() => alertRules.value.filter((r) => r.enabled).length);

const firingRules = computed(() => {
  const out: Array<{
    rule: MonitorAlertRule;
    displayName: string;
    valueSummary: string;
    link: { to: string; label: string } | null;
  }> = [];
  for (const rule of alertRules.value) {
    const metric = metricsByKey.value.get(rule.metric_key);
    if (alertRuleStateOf(rule, metric) !== 'firing') continue;
    const nameKey = metricI18nKey(rule.metric_key, 'name');
    out.push({
      rule,
      displayName: te(nameKey) ? t(nameKey) : rule.name,
      valueSummary: t('ops.health.alerts.value', {
        value: formatMetricValue(metric?.unit ?? '', metric?.current_value),
        threshold: formatMetricValue(metric?.unit ?? '', rule.threshold),
      }),
      link: alertLink(rule.metric_key),
    });
  }
  return out;
});

const rulesButtonLabel = computed(() => {
  if (firingRules.value.length > 0) {
    return t('ops.health.rulesBtnFiring', { n: firingRules.value.length });
  }
  if (alertRules.value.length > 0) {
    return t('ops.health.rulesBtnCount', { n: alertRules.value.length });
  }
  return t('ops.health.rulesTitle');
});

function alertName(a: PlatformResource, meta: Record<string, unknown>) {
  const metric = String(meta.metric_key ?? '');
  const key = metric ? metricI18nKey(metric, 'name') : '';
  return key && te(key) ? t(key) : a.name;
}

/** 数值按指标单位显示（比率显示成百分比），单位取告警指标目录 */
function alertDetail(a: PlatformResource, meta: Record<string, unknown>) {
  if (meta.value === undefined) return a.description;
  const unit = metricsByKey.value.get(String(meta.metric_key ?? ''))?.unit ?? '';
  const text = t('ops.health.alerts.value', {
    value: formatMetricValue(unit, Number(meta.value)),
    threshold: formatMetricValue(unit, Number(meta.threshold)),
  });
  return meta.reminder ? `${text} · ${t('ops.health.alerts.reminder')}` : text;
}

type AlertGroup = {
  key: string;
  name: string;
  ruleName: string;
  metricKey: string;
  currentValueText: string;
  thresholdText: string;
  detail: string;
  count: number;
  at: string;
  critical: boolean;
  activeFiring: boolean;
  recoveredAt: string;
  link: { to: string; label: string } | null;
  latestEvent: PlatformResource;
  latestMeta: Record<string, unknown>;
};

/** 同一条规则反复触发只占一行：次数 + 最近一次 + 关联当前规则实时状态（列表已按时间倒序） */
const alertGroups = computed<AlertGroup[]>(() => {
  const groups = new Map<string, AlertGroup>();
  for (const a of alerts.value) {
    const meta = parseJSON(a.metadata_json);
    const ruleId = String(meta.rule_id ?? '');
    const key = ruleId || a.name;
    const g = groups.get(key);
    if (g) {
      g.count += 1;
      g.critical ||= a.status === 'critical';
    } else {
      const metricKey = String(meta.metric_key ?? '');
      const metric = metricsByKey.value.get(metricKey);
      const unit = metric?.unit ?? '';
      const matchedRule = ruleId ? rulesById.value.get(ruleId) : undefined;
      const activeFiring = matchedRule ? alertRuleStateOf(matchedRule, metric) === 'firing' : false;
      groups.set(key, {
        key,
        name: alertName(a, meta),
        ruleName: String(meta.rule_name ?? matchedRule?.name ?? a.name ?? key),
        metricKey,
        currentValueText: meta.value !== undefined ? formatMetricValue(unit, Number(meta.value)) : t('ops.common.none'),
        thresholdText:
          meta.threshold !== undefined ? formatMetricValue(unit, Number(meta.threshold)) : t('ops.common.none'),
        detail: alertDetail(a, meta),
        count: 1,
        at: a.created_at,
        critical: a.status === 'critical',
        activeFiring,
        recoveredAt: matchedRule?.recovered_at ?? '',
        link: alertLink(metricKey),
        latestEvent: a,
        latestMeta: meta,
      });
    }
  }
  return [...groups.values()];
});

const alertFilters = computed(() => [
  { key: 'all' as const, label: t('ops.common.all') },
  { key: 'firing' as const, label: t('ops.health.alerts.stateFiring') },
  { key: 'critical' as const, label: t('monitorPage.alerts.severity.critical') },
]);

const filteredAlertGroups = computed(() => {
  if (alertFilter.value === 'firing') return alertGroups.value.filter((g) => g.activeFiring);
  if (alertFilter.value === 'critical') return alertGroups.value.filter((g) => g.critical);
  return alertGroups.value;
});

const healFilters = computed(() => [
  { key: 'all' as const, label: t('ops.common.all') },
  { key: 'failed' as const, label: t('ops.health.heal.filterFailed') },
  { key: 'healed' as const, label: t('ops.health.heal.filterHealed') },
]);

const filteredHealRecords = computed(() => {
  return healRecords.value.filter((r) => {
    if (selectedHealRuleId.value && r.rule_id !== selectedHealRuleId.value) return false;
    if (healFilter.value === 'failed') return healTone(r.status) === 'alert';
    if (healFilter.value === 'healed') return healTone(r.status) === 'ok';
    return true;
  });
});

// ——— 深度检视弹框状态 ———
const todoDialogOpen = ref(false);
const selfCheckDialogOpen = ref(false);
const selectedCheck = ref<SelfCheckResult | null>(null);
const alertDialogOpen = ref(false);
const selectedAlert = ref<AlertGroup | null>(null);
const healDialogOpen = ref(false);
const selectedHeal = ref<HealRecord | null>(null);

function prettyRawJson(raw?: string): string {
  const trimmed = (raw ?? '').trim();
  if (!trimmed || trimmed === '{}') return '';
  try {
    const parsed = JSON.parse(trimmed) as unknown;
    if (parsed && typeof parsed === 'object' && !Array.isArray(parsed) && Object.keys(parsed).length === 0) return '';
    return compactJSON(parsed);
  } catch {
    return trimmed;
  }
}

const selectedCheckDetailsText = computed(() => prettyRawJson(selectedCheck.value?.details_json));

/** 提取单检查项自身探针耗时（ping_ms / write_test_ms），避免与整轮自检总耗时混淆。 */
const selectedCheckProbeMs = computed<number | null>(() => {
  const raw = selectedCheck.value?.details_json;
  if (!raw) return null;
  const parsed = parseJSON(raw);
  const candidate = parsed.ping_ms ?? parsed.write_test_ms ?? parsed.duration_ms;
  if (candidate == null) return null;
  const num = Number(candidate);
  return Number.isFinite(num) ? num : null;
});

const selectedAlertPayloadText = computed(() => {
  const g = selectedAlert.value;
  if (!g) return '';
  return compactJSON({
    id: g.latestEvent.id,
    name: g.latestEvent.name,
    status: g.latestEvent.status,
    description: g.latestEvent.description,
    created_at: g.latestEvent.created_at,
    metadata: g.latestMeta,
  });
});

function openSelfCheckDetail(c: SelfCheckResult) {
  selectedCheck.value = c;
  selfCheckDialogOpen.value = true;
}

function inspectCheckFromTodo(c: SelfCheckResult) {
  todoDialogOpen.value = false;
  openSelfCheckDetail(c);
}

function openAlertDetail(g: AlertGroup) {
  selectedAlert.value = g;
  alertDialogOpen.value = true;
}

function openHealDetail(r: HealRecord) {
  selectedHeal.value = r;
  healDialogOpen.value = true;
}

async function copyText(text: string) {
  if (!text) return;
  try {
    await navigator.clipboard.writeText(text);
    $q.notify({ type: 'positive', message: t('ops.common.copied'), timeout: 1500 });
  } catch {
    /* ignore clipboard failure in restricted contexts */
  }
}

/** 当前选中窗口的 Runner 指标（与 MetricsMatrix 的窗口列头双向联动） */
const selectedWindowMetrics = computed(
  () => matrixSlices.value.find((s) => s.windowMinutes === activeWindow.value)?.metrics ?? null,
);

type Todo = {
  key: string;
  tone: Tone;
  title: string;
  sub: string;
  to?: string;
  action?: string;
  check?: SelfCheckResult;
};

// 只涉及一个 Agent 时直达它的设置；涉及多个时去用量成本的「失败原因」，那里每个 Agent 一个修复链接
function failureLink(r: FailureReason): string {
  if (r.fix === 'agent' && r.agents.length === 1) return `/agents/${r.agents[0].id}/settings`;
  if (r.fix === 'credentials') return '/credentials';
  return '/usage/events';
}

function failureAction(r: FailureReason): string {
  if (r.fix === 'agent' && r.agents.length === 1) return t('ops.health.todo.fixAgent');
  if (r.fix === 'credentials') return t('ops.failures.fixCredentials');
  return t('ops.health.todo.viewUsage');
}

/** 需要处理：自检失败项、正在触发的告警、失败最多的几类原因；每条说清是什么、去哪处理 */
const todos = computed<Todo[]>(() => {
  const out: Todo[] = [];
  for (const c of checks.value) {
    if (c.status === 'passed') continue;
    out.push({
      key: `check:${c.checker}`,
      tone: checkTone(c.status),
      title: t('ops.health.todo.check', { name: checkerLabel(c.checker) }),
      sub: c.message,
      check: c,
    });
  }
  for (const fr of firingRules.value) {
    out.push({
      key: `alert:${fr.rule.id}`,
      tone: fr.rule.severity === 'critical' ? 'alert' : 'watch',
      title: t('ops.health.todo.alert', { name: fr.displayName }),
      sub: fr.valueSummary,
      to: fr.link?.to,
      action: fr.link?.label,
    });
  }
  const sep = t('ops.common.separator');
  for (const r of failures.reasons.value.slice(0, 3)) {
    out.push({
      key: `fail:${r.key}`,
      tone: 'alert',
      title: t('ops.health.todo.failure', {
        n: r.count,
        cause: r.cause ? t(`ops.failures.cause.${r.cause}`) : r.message,
      }),
      sub: r.agents.map((a) => a.name).join(sep) || r.message,
      to: failureLink(r),
      action: failureAction(r),
    });
  }
  return out;
});

const hasDangerTodo = computed(() => todos.value.some((item) => item.tone === 'alert'));

const kpis = computed(() => {
  const total = latest.value?.check_results.length ?? 0;
  const healTotal = heal.value?.total ?? 0;
  const winMetrics = selectedWindowMetrics.value;
  const errorRate = winMetrics?.error_rate ?? 0;
  const alerts24hLabel = alerts24hTruncated.value ? `${alerts24h.value}+` : String(alerts24h.value);
  const firingCount = firingRules.value.length;

  return [
    {
      key: 'selfCheck',
      label: t('ops.health.kpi.selfCheck'),
      value: latest.value ? checkLabel(latest.value.overall_status) : t('ops.common.none'),
      sub: latest.value
        ? t('ops.health.kpi.selfCheckSub', { failed: failedChecks.value, total })
        : t('ops.health.kpi.selfCheckNone'),
      tone: (latest.value ? checkTone(latest.value.overall_status) : 'off') as Tone,
    },
    {
      key: 'alerts',
      label: t('ops.health.kpi.alerts'),
      value: alerts24hLabel,
      sub:
        firingCount > 0
          ? t('ops.health.kpi.alertsSubFiring', { firing: firingCount, total: alertsTotal.value })
          : t('ops.health.kpi.alertsSub', { total: alertsTotal.value }),
      tone: (firingCount > 0 ? 'alert' : alerts24h.value > 0 ? 'watch' : 'ok') as Tone,
    },
    {
      key: 'errorRate',
      label: t('ops.health.kpi.errorRateWindow', { window: windowLabel(activeWindow.value) }),
      value: winMetrics ? formatPercent(errorRate) : t('ops.common.none'),
      sub: winMetrics
        ? t('ops.health.kpi.errorRateSubP95', {
            runs: winMetrics.total_runs ?? 0,
            p95: formatDuration(winMetrics.p95_duration_ms),
          })
        : t('ops.health.kpi.errorRateSub', { runs: 0 }),
      tone: (!winMetrics ? 'off' : errorRate >= 0.25 ? 'alert' : errorRate > 0 ? 'watch' : 'ok') as Tone,
    },
    {
      key: 'heal',
      label: t('ops.health.kpi.heal'),
      value: String(healTotal),
      sub: healTotal
        ? t('ops.health.kpi.healSub', { rate: formatPercent(heal.value?.success_rate) })
        : t('ops.health.kpi.healNone'),
      tone: (healTotal ? 'ok' : 'off') as Tone,
    },
  ];
});

function onKpiClick(key: string) {
  if (key === 'selfCheck') {
    const firstIssue = checks.value.find((c) => c.status !== 'passed');
    if (firstIssue) {
      openSelfCheckDetail(firstIssue);
      return;
    }
    selfCheckSectionRef.value?.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
    return;
  }
  if (key === 'alerts') {
    if (firingRules.value.length > 0) alertFilter.value = 'firing';
    alertsSectionRef.value?.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
    return;
  }
  if (key === 'errorRate') {
    void router.push({
      path: '/monitor/logs',
      query: { tab: 'traces', window: String(activeWindow.value), status: 'error' },
    });
    return;
  }
  if (key === 'heal') {
    healSectionRef.value?.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
  }
}

/** 矩阵下钻：去「追踪与日志」看那一段时间的运行，失败类指标只看失败的。 */
function onMatrixDrill(payload: { windowMinutes: number; metric: MatrixMetricKey }) {
  const failed = payload.metric === 'error_rate' || payload.metric === 'error_runs';
  void router.push({
    path: '/monitor/logs',
    query: {
      tab: 'traces',
      window: String(payload.windowMinutes),
      ...(failed ? { status: 'error' } : {}),
    },
  });
}

function refreshAll() {
  void refresh();
  void failures.load({ range: FAILURE_RANGE });
  void reloadMatrixAll();
  void loadRuleSnapshot();
}
</script>

<style scoped lang="sass">
.health-sync-pill
  display: inline-flex
  align-items: center
  gap: var(--nt-space-1)
  padding: 2px var(--nt-space-2)
  border: 1px solid var(--nt-border-0)
  border-radius: var(--nt-radius-pill)
  background: var(--nt-tile-bg, var(--nt-data-raised))
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)
  white-space: nowrap

.health-rules-btn
  border-color: var(--nt-border-1)
  color: var(--nt-text-1)
  white-space: nowrap

  &:hover
    border-color: var(--nt-accent-border)
    color: var(--nt-accent)

.health-history-strip
  display: flex
  align-items: center
  gap: var(--nt-space-2)
  margin: 0 0 var(--nt-space-3)
  padding: var(--nt-space-1) var(--nt-space-3)
  border: 1px solid var(--nt-border-0)
  border-radius: var(--nt-radius-m)
  background: var(--nt-data-inset)

  &__label
    color: var(--nt-text-3)
    font-size: var(--nt-fs-micro)
    white-space: nowrap

  &__dots
    display: inline-flex
    align-items: center
    gap: 6px
    flex: 1 1 auto

.health-history-dot
  width: 10px
  height: 10px
  padding: 0
  border: 1px solid transparent
  border-radius: var(--nt-radius-pill)
  cursor: pointer
  transition: transform var(--nt-transition), box-shadow var(--nt-transition)

  &--ok
    background: var(--nt-success)

  &--watch
    background: var(--nt-warn)

  &--alert
    background: var(--nt-danger)

  &--off
    background: var(--nt-text-3)

  &:hover
    transform: scale(1.25)

  &.is-selected
    box-shadow: 0 0 0 2px var(--nt-bg-1), 0 0 0 4px var(--nt-accent)

  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 2px

.health-text-btn
  padding: 0
  border: 0
  background: transparent
  color: var(--nt-accent)
  font: inherit
  font-size: var(--nt-fs-micro)
  cursor: pointer
  white-space: nowrap

  &:hover
    text-decoration: underline

.health-latency-strip
  display: flex
  align-items: center
  justify-content: space-between
  flex-wrap: wrap
  gap: var(--nt-space-2) var(--nt-space-3)
  margin-top: auto
  padding: var(--nt-space-2) var(--nt-space-3)
  border: 1px solid var(--nt-border-0)
  border-radius: var(--nt-radius-m)
  background: var(--nt-data-inset)

  &__win
    padding: 1px var(--nt-space-2)
    border: 1px solid var(--nt-accent-border)
    border-radius: var(--nt-radius-pill)
    background: var(--nt-accent-soft)
    color: var(--nt-accent)
    font-size: var(--nt-fs-micro)
    font-weight: 600
    white-space: nowrap

  &__items
    display: inline-flex
    flex-wrap: wrap
    align-items: center
    gap: var(--nt-space-3)

.health-latency-kv
  display: inline-flex
  align-items: baseline
  gap: var(--nt-space-1)
  font-size: var(--nt-fs-caption)

  em
    font-style: normal
    color: var(--nt-text-3)
    font-size: var(--nt-fs-micro)

  strong
    color: var(--nt-text-1)
    font-weight: 600

.health-panel-head-right
  display: inline-flex
  align-items: center
  gap: var(--nt-space-2)
  margin-left: auto
  flex-shrink: 0

.health-panel-link
  white-space: nowrap

.health-mini-seg
  display: inline-flex
  align-items: center
  gap: 2px
  padding: 2px
  border: 1px solid var(--nt-border-0)
  border-radius: var(--nt-radius-s)
  background: var(--nt-data-inset)

  &__btn
    padding: 2px var(--nt-space-2)
    border: 0
    border-radius: var(--nt-radius-s)
    background: transparent
    color: var(--nt-text-3)
    font: inherit
    font-size: var(--nt-fs-micro)
    cursor: pointer
    white-space: nowrap
    transition: background var(--nt-transition), color var(--nt-transition)

    &:hover
      color: var(--nt-text-1)

    &.is-active
      background: var(--nt-accent-soft)
      color: var(--nt-accent)
      font-weight: 600

.health-rules-watch
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)
  margin: 0 0 var(--nt-space-3)
  padding: var(--nt-space-2) var(--nt-space-3)
  border: 1px solid var(--nt-border-0)
  border-radius: var(--nt-radius-m)
  background: var(--nt-data-inset)

  &.is-firing
    border-color: color-mix(in srgb, var(--nt-danger) 38%, transparent)
    background: color-mix(in srgb, var(--nt-danger) 8%, var(--nt-data-inset))

  &__head
    display: flex
    align-items: center
    gap: var(--nt-space-2)

  &__text
    color: var(--nt-text-2)
    font-size: var(--nt-fs-caption)

.health-firing-list
  display: flex
  flex-direction: column
  gap: var(--nt-space-1)
  margin: 0
  padding: var(--nt-space-1) 0 0
  border-top: 1px solid var(--nt-border-0)
  list-style: none

.health-firing-item
  display: flex
  align-items: center
  gap: var(--nt-space-2)
  font-size: var(--nt-fs-caption)

  &__name
    flex: 1 1 auto
    min-width: 0
    overflow: hidden
    color: var(--nt-text-0)
    font-weight: 500
    text-overflow: ellipsis
    white-space: nowrap

  &__val
    flex: none
    color: var(--nt-danger)
    font-size: var(--nt-fs-micro)

.health-scroll-list
  flex: 1 1 auto
  min-height: 0
  max-height: 360px
  overflow-y: auto

.health-sub-row
  display: flex
  align-items: center
  justify-content: space-between
  margin: var(--nt-space-3) 0 var(--nt-space-2)

  &__title
    margin: 0

.health-chip-btn
  cursor: pointer
  font: inherit

  &.is-active
    background: var(--nt-accent-soft)
    border-color: var(--nt-accent-border)
    color: var(--nt-accent)

.health-detail-body
  display: flex
  flex-direction: column
  gap: var(--nt-space-4)

.health-detail-section
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)

  &__head
    display: flex
    align-items: center
    justify-content: space-between
    gap: var(--nt-space-2)

  &__title
    color: var(--nt-text-2)
    font-size: var(--nt-fs-caption)
    font-weight: 600

.health-detail-summary
  margin: 0
  padding: var(--nt-space-3)
  border: 1px solid var(--nt-border-0)
  border-radius: var(--nt-radius-m)
  background: var(--nt-tile-bg, var(--nt-data-raised))
  color: var(--nt-text-1)
  font-size: var(--nt-fs-body)
  line-height: 1.5
  word-break: break-word
</style>
