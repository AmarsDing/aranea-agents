<template>
  <!--
    Harness › 运行与治理 › 自我改进：平台自身的补丁闭环。
    无子页签：操作全部收敛至单行内联工具栏（AGENTS.md §6 第 19 条）。
  -->
  <q-page class="app-standard-page app-registry-page op-page self-improvement-page">
    <!-- 探测未完成前显示骨架，防止未启用安装闪出已启用界面 -->
    <AppStatePanel v-if="!statusChecked" variant="loading" :rows="5" />

    <!-- 功能未启用：一目了然的业务价值 + 七环工作流 + 非对称双栏（5 路信号与安全护栏 / 启动自检与一键复制配置） -->
    <div v-else-if="featureDisabled" data-state="empty" class="si-disabled-layout">
      <section class="op-panel si-hero-card" :aria-label="t('selfImprovementPage.disabledTitle')">
        <div class="si-hero-card__top">
          <span class="si-hero-card__icon" aria-hidden="true">
            <q-icon name="precision_manufacturing" size="22px" />
          </span>
          <div class="si-hero-card__text">
            <div class="si-hero-card__title-row">
              <h2 class="si-hero-card__title">{{ t('selfImprovementPage.disabledTitle') }}</h2>
              <button type="button" class="app-hint-btn" :aria-label="t('selfImprovementPage.scopeDistinctionHint')">
                <q-icon name="error_outline" size="16px" aria-hidden="true" />
                <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="360px">
                  {{ t('selfImprovementPage.scopeDistinctionHint') }}
                </q-tooltip>
              </button>
              <span class="op-tag op-tag--alert si-hero-card__badge">
                {{ t('selfImprovementPage.disabledStatusBadge') }}
              </span>
            </div>
            <p class="si-hero-card__desc">{{ t('selfImprovementPage.disabledDesc') }}</p>
          </div>
        </div>

        <p v-if="errorMessage" class="op-note op-note--danger q-mb-none" role="alert">{{ errorMessage }}</p>

        <div class="si-flow-block">
          <div class="si-flow-block__label">{{ t('selfImprovementPage.disabledFlowTitle') }}</div>
          <ol class="si-flow-strip">
            <li v-for="(step, idx) in flowSteps" :key="step.key" class="si-flow-step">
              <div class="si-flow-step__head">
                <span class="si-flow-step__num op-num">{{ idx + 1 }}</span>
                <q-icon :name="step.icon" size="16px" class="si-flow-step__icon" aria-hidden="true" />
              </div>
              <div class="si-flow-step__title">{{ step.title }}</div>
              <div class="si-flow-step__desc">{{ step.desc }}</div>
            </li>
          </ol>
        </div>
      </section>

      <div class="si-onboard-grid">
        <!-- 左栏：能自动发现什么问题 + 为什么安全不会改崩 -->
        <section class="op-panel si-onboard-panel">
          <div class="op-panel__head">
            <h3 class="op-panel__title">
              <span>{{ t('selfImprovementPage.disabledSignalsTitle') }}</span>
              <button type="button" class="app-hint-btn" :aria-label="t('selfImprovementPage.disabledSignalsTitle')">
                <q-icon name="error_outline" size="15px" aria-hidden="true" />
                <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="320px">
                  {{ t('selfImprovementPage.disabledSignalsHint') }}
                </q-tooltip>
              </button>
            </h3>
          </div>

          <ul class="si-signal-grid">
            <li v-for="sig in signalCards" :key="sig.key" class="si-signal-tile">
              <span class="si-signal-tile__icon" aria-hidden="true">
                <q-icon :name="sig.icon" size="16px" />
              </span>
              <div class="si-signal-tile__body">
                <div class="si-signal-tile__title">{{ sig.title }}</div>
                <div class="si-signal-tile__desc">{{ sig.desc }}</div>
              </div>
            </li>
          </ul>

          <div class="si-subhead">{{ t('selfImprovementPage.disabledGuardTitle') }}</div>
          <ul class="si-guard-list">
            <li v-for="item in guardrails" :key="item.key" class="si-guard-item">
              <q-icon name="verified_user" size="16px" class="si-guard-item__icon" aria-hidden="true" />
              <span>{{ item.text }}</span>
            </li>
          </ul>
        </section>

        <!-- 右栏：启动前自检 + 一键复制配置 + 重新检测 -->
        <section class="op-panel si-onboard-panel">
          <div class="op-panel__head">
            <h3 class="op-panel__title">{{ t('selfImprovementPage.disabledPrereqTitle') }}</h3>
            <span class="op-panel__meta op-num">{{ prereqReadyCount }} / {{ prereqs.length }}</span>
          </div>

          <ul class="op-list" :aria-label="t('ops.si.prereq')">
            <li v-for="c in prereqs" :key="c.key" class="op-row">
              <span class="op-dot" :class="c.ok ? 'op-dot--ok' : 'op-dot--alert'" aria-hidden="true" />
              <span class="op-row__main">
                <span class="op-row__title">{{ c.label }}</span>
                <span class="op-row__sub op-num" :title="c.detail">{{ c.detail }}</span>
              </span>
              <span class="op-tag" :class="c.ok ? 'op-tag--ok' : 'op-tag--alert'">
                {{ c.ok ? t('ops.si.ready') : t('ops.si.missing') }}
              </span>
            </li>
          </ul>

          <div class="si-config-box">
            <div class="si-config-box__head">
              <span class="si-config-box__caption">{{ t('selfImprovementPage.disabledConfigTitle') }}</span>
              <q-btn
                flat
                dense
                no-caps
                size="sm"
                color="primary"
                icon="content_copy"
                class="si-toolbar-btn"
                :label="t('selfImprovementPage.copyConfig')"
                @click="copyConfigSnippet"
              />
            </div>
            <pre class="si-disabled-config">{{ t('selfImprovementPage.disabledConfigSnippet') }}</pre>
          </div>

          <div class="si-onboard-actions">
            <q-btn
              outline
              no-caps
              color="primary"
              icon="refresh"
              class="si-toolbar-btn"
              :label="t('selfImprovementPage.disabledRecheck')"
              :loading="loading"
              @click="recheckAction"
            />
          </div>
        </section>
      </div>
    </div>

    <template v-else>
      <OutcomeStatsPanel :stats="outcomeStats" :failed="statsFailed" class="q-mb-md" />

      <AppPageToolbar>
        <q-select
          v-model="status"
          class="app-page-toolbar__field"
          dense
          outlined
          clearable
          emit-value
          map-options
          :label="t('selfImprovementPage.filterStatus')"
          :options="statusOptions"
        />
        <q-select
          v-model="riskLevel"
          class="app-page-toolbar__field"
          dense
          outlined
          clearable
          emit-value
          map-options
          :label="t('selfImprovementPage.filterRisk')"
          :options="riskOptions"
        />
        <q-select
          v-model="triggerSource"
          class="app-page-toolbar__field"
          dense
          outlined
          clearable
          emit-value
          map-options
          :label="t('selfImprovementPage.filterTrigger')"
          :options="triggerOptions"
        />
        <template #actions>
          <button v-if="prereqIssueCount > 0" type="button" class="op-alert-pill" @click="prereqDialogOpen = true">
            <q-icon name="warning_amber" size="15px" aria-hidden="true" />
            <span>{{ t('ops.si.prereqAlertBadge', { n: prereqIssueCount }) }}</span>
          </button>
          <q-btn
            outline
            dense
            no-caps
            color="primary"
            icon="troubleshoot"
            class="si-toolbar-btn"
            :label="t('selfImprovementPage.triggerTraceBtn')"
            @click="openTriggerDialog()"
          />
          <q-btn
            outline
            dense
            no-caps
            color="primary"
            icon="tune"
            class="si-toolbar-btn"
            :label="t('selfImprovementPage.rules.action')"
            :loading="rulesLoading"
            @click="openRulesDialog"
          />
          <q-btn
            flat
            round
            dense
            icon="help_outline"
            class="si-toolbar-btn"
            :aria-label="t('selfImprovementPage.guideBtn')"
            @click="guideDialogOpen = true"
          >
            <q-tooltip>{{ t('selfImprovementPage.guideBtn') }}</q-tooltip>
          </q-btn>
          <q-btn
            flat
            round
            dense
            icon="restart_alt"
            class="si-toolbar-btn"
            :aria-label="t('selfImprovementPage.reset')"
            @click="resetFilters"
          >
            <q-tooltip>{{ t('selfImprovementPage.reset') }}</q-tooltip>
          </q-btn>
          <q-btn
            flat
            round
            dense
            icon="refresh"
            class="si-toolbar-btn"
            :aria-label="t('selfImprovementPage.refresh')"
            :loading="loading"
            @click="loadRows"
          >
            <q-tooltip>{{ t('selfImprovementPage.refresh') }}</q-tooltip>
          </q-btn>
        </template>
      </AppPageToolbar>

      <!-- 五态：已有数据但刷新失败 → 局部失败横幅，列表照常渲染 -->
      <AppStatePanel
        v-if="errorMessage && rows.length > 0"
        variant="partial"
        dense
        class="q-mb-md"
        :description="errorMessage"
        :action-label="errorRetryable ? t('selfImprovementPage.retry') : ''"
        action-icon="refresh"
        @action="loadRows"
      />

      <!-- 五态：加载失败且无数据 → 403 走无重试的 forbidden，其余为可重试 error；不与空态并存 -->
      <AppStatePanel
        v-else-if="errorMessage && errorKind === 'forbidden'"
        variant="forbidden"
        class="q-mb-md"
        :description="errorMessage"
      />
      <AppStatePanel
        v-else-if="errorMessage"
        variant="error"
        class="q-mb-md"
        :description="errorMessage"
        :action-label="errorRetryable ? t('selfImprovementPage.retry') : ''"
        action-icon="refresh"
        @action="loadRows"
      />

      <!-- 五态：首屏加载无数据 → 骨架面板 -->
      <AppStatePanel v-if="loading && !errorMessage && rows.length === 0" variant="loading" :rows="5" />

      <!-- 五态：成功但无数据 → 空态 -->
      <AppStatePanel
        v-else-if="!loading && !errorMessage && rows.length === 0"
        variant="empty"
        :title="t('selfImprovementPage.emptyTitle')"
        :description="emptyDescription"
        icon="precision_manufacturing"
      />

      <template v-else-if="rows.length > 0">
        <AppRegistryTable
          :rows="rows"
          :columns="columns"
          row-key="id"
          :loading="loading"
          column-persist-key="self-improvement-runs"
        >
          <template #body-cell-id="props">
            <q-td :props="props">
              <div class="si-run-cell">
                <button
                  type="button"
                  class="si-run-id-btn app-registry-cell-primary op-num ellipsis"
                  :title="props.row.id"
                  @click="openDetail(props.row)"
                >
                  {{ props.row.id }}
                </button>
                <span v-if="siRunSummary(props.row)" class="si-run-cell__sub ellipsis" :title="siRunSummary(props.row)">
                  {{ siRunSummary(props.row) }}
                </span>
              </div>
            </q-td>
          </template>

          <template #body-cell-status="props">
            <q-td :props="props">
              <q-chip dense square :color="siStatusColor(props.row.status)" text-color="white">
                {{ siStatusLabel(t, props.row.status) }}
              </q-chip>
            </q-td>
          </template>

          <template #body-cell-riskLevel="props">
            <q-td :props="props">
              <q-chip dense square :color="siRiskColor(props.row.riskLevel)" text-color="white">
                {{ siRiskLabel(t, props.row.riskLevel) }}
              </q-chip>
            </q-td>
          </template>

          <template #body-cell-triggerSource="props">
            <q-td :props="props">
              <q-chip dense square outline :color="siTriggerColor(props.row.triggerSource)">
                {{ siTriggerLabel(t, props.row.triggerSource) }}
              </q-chip>
            </q-td>
          </template>

          <template #body-cell-patchKind="props">
            <q-td :props="props">
              <span class="app-registry-cell-sub">{{ siKindLabel(t, props.row.patchKind) }}</span>
            </q-td>
          </template>

          <template #body-cell-diffStats="props">
            <q-td :props="props">
              <span class="si-diff-cell op-num">
                <span class="app-registry-cell-sub">
                  {{ t('selfImprovementPage.diffFilesCount', { files: props.row.diffStats.files }) }}
                </span>
                <span class="si-diff-cell__add">+{{ props.row.diffStats.additions }}</span>
                <span class="si-diff-cell__del">-{{ props.row.diffStats.deletions }}</span>
              </span>
            </q-td>
          </template>

          <template #body-cell-createdAt="props">
            <q-td :props="props">
              <span class="app-registry-cell-sub op-num">{{ formatSITime(props.row.createdAt) }}</span>
            </q-td>
          </template>

          <template #body-cell-actions="props">
            <q-td :props="props">
              <div class="app-registry-cell-actions">
                <q-btn
                  flat
                  dense
                  round
                  icon="visibility"
                  color="primary"
                  :aria-label="t('selfImprovementPage.actionView')"
                  @click="openDetail(props.row)"
                >
                  <q-tooltip>{{ t('selfImprovementPage.actionView') }}</q-tooltip>
                </q-btn>
                <q-btn
                  v-if="canProceedToPatch(props.row.status)"
                  flat
                  dense
                  round
                  icon="build_circle"
                  color="primary"
                  :aria-label="t('selfImprovementPage.actionProceedPatch')"
                  :loading="actionRunning === 'proceed_patch' && actionRunId === props.row.id"
                  :disable="Boolean(actionRunning)"
                  @click="proceedToPatchAction(props.row)"
                >
                  <q-tooltip>{{ t('selfImprovementPage.actionProceedPatch') }}</q-tooltip>
                </q-btn>
                <q-btn
                  v-if="canConfirmDeployed(props.row.status)"
                  flat
                  dense
                  round
                  icon="rocket_launch"
                  color="positive"
                  :aria-label="t('selfImprovementPage.actionConfirmDeployed')"
                  :loading="actionRunning === 'confirm_deployed' && actionRunId === props.row.id"
                  :disable="Boolean(actionRunning)"
                  @click="confirmDeployedAction(props.row)"
                >
                  <q-tooltip>{{ t('selfImprovementPage.actionConfirmDeployed') }}</q-tooltip>
                </q-btn>
                <template v-if="canApprove(props.row.status)">
                  <q-btn
                    flat
                    dense
                    round
                    icon="check"
                    color="positive"
                    :aria-label="t('selfImprovementPage.actionApprove')"
                    :loading="actionRunning === 'approve' && actionRunId === props.row.id"
                    :disable="Boolean(actionRunning)"
                    @click="approveRunAction(props.row)"
                  >
                    <q-tooltip>{{ t('selfImprovementPage.actionApprove') }}</q-tooltip>
                  </q-btn>
                  <q-btn
                    flat
                    dense
                    round
                    icon="close"
                    color="negative"
                    :aria-label="t('selfImprovementPage.actionReject')"
                    :loading="actionRunning === 'reject' && actionRunId === props.row.id"
                    :disable="Boolean(actionRunning)"
                    @click="rejectRunAction(props.row)"
                  >
                    <q-tooltip>{{ t('selfImprovementPage.actionReject') }}</q-tooltip>
                  </q-btn>
                </template>
                <q-btn
                  v-if="canRollback(props.row.status)"
                  flat
                  dense
                  round
                  icon="undo"
                  color="warning"
                  :aria-label="t('selfImprovementPage.actionRollback')"
                  :loading="actionRunning === 'rollback' && actionRunId === props.row.id"
                  :disable="Boolean(actionRunning)"
                  @click="rollbackRunAction(props.row)"
                >
                  <q-tooltip>{{ t('selfImprovementPage.actionRollback') }}</q-tooltip>
                </q-btn>
                <q-btn
                  v-if="canClose(props.row.status)"
                  flat
                  dense
                  round
                  icon="task_alt"
                  color="primary"
                  :aria-label="t('selfImprovementPage.actionClose')"
                  :loading="actionRunning === 'close' && actionRunId === props.row.id"
                  :disable="Boolean(actionRunning)"
                  @click="closeRunAction(props.row)"
                >
                  <q-tooltip>{{ t('selfImprovementPage.actionClose') }}</q-tooltip>
                </q-btn>
              </div>
            </q-td>
          </template>
        </AppRegistryTable>

        <AppRegistryPagination
          v-model:page="page"
          v-model:page-size="pageSize"
          :page-max="pageMax"
          :total="total"
          :loading="loading"
          :label="t('selfImprovementPage.paginationLabel')"
        />
      </template>
    </template>

    <!-- 已启用态：前置条件告警弹窗 -->
    <AppDialog
      v-model="prereqDialogOpen"
      size="sm"
      position="standard"
      icon="warning_amber"
      :title="t('ops.si.prereqDialogTitle')"
    >
      <p class="op-note">{{ t('selfImprovementPage.prereqTitle') }}</p>
      <ul class="op-list" :aria-label="t('ops.si.prereq')">
        <li v-for="c in prereqs" :key="c.key" class="op-row">
          <span class="op-dot" :class="c.ok ? 'op-dot--ok' : 'op-dot--alert'" aria-hidden="true" />
          <span class="op-row__main">
            <span class="op-row__title">{{ c.label }}</span>
            <span class="op-row__sub op-num">{{ c.detail }}</span>
          </span>
          <span class="op-tag" :class="c.ok ? 'op-tag--ok' : 'op-tag--alert'">
            {{ c.ok ? t('ops.si.ready') : t('ops.si.missing') }}
          </span>
        </li>
      </ul>
      <template #actions>
        <q-btn flat no-caps :label="t('ops.common.close')" @click="prereqDialogOpen = false" />
      </template>
    </AppDialog>

    <!-- 已启用态：工作原理与安全边界速查弹窗 -->
    <AppDialog
      v-model="guideDialogOpen"
      size="md"
      position="standard"
      icon="precision_manufacturing"
      :title="t('selfImprovementPage.guideDialogTitle')"
    >
      <p class="op-note q-mt-none">{{ t('selfImprovementPage.scopeDistinctionHint') }}</p>
      <ol class="si-flow-strip si-flow-strip--compact">
        <li v-for="(step, idx) in flowSteps" :key="step.key" class="si-flow-step">
          <div class="si-flow-step__head">
            <span class="si-flow-step__num op-num">{{ idx + 1 }}</span>
            <q-icon :name="step.icon" size="15px" class="si-flow-step__icon" aria-hidden="true" />
          </div>
          <div class="si-flow-step__title">{{ step.title }}</div>
          <div class="si-flow-step__desc">{{ step.desc }}</div>
        </li>
      </ol>
      <div class="si-subhead">{{ t('selfImprovementPage.disabledGuardTitle') }}</div>
      <ul class="si-guard-list">
        <li v-for="item in guardrails" :key="item.key" class="si-guard-item">
          <q-icon name="verified_user" size="16px" class="si-guard-item__icon" aria-hidden="true" />
          <span>{{ item.text }}</span>
        </li>
      </ul>
      <template #actions>
        <q-btn flat no-caps :label="t('ops.common.close')" @click="guideDialogOpen = false" />
      </template>
    </AppDialog>

    <!-- 手动按 Trace 提交 AI 诊断弹窗 -->
    <AppDialog
      v-model="triggerDialogOpen"
      size="sm"
      position="standard"
      icon="troubleshoot"
      :title="t('selfImprovementPage.triggerTraceTitle')"
      :loading="triggerSubmitting"
    >
      <div class="op-form-field">
        <label class="op-form-field__label" for="si-trigger-trace-id">
          <span>{{ t('selfImprovementPage.triggerTraceIdLabel') }}</span>
        </label>
        <q-input
          id="si-trigger-trace-id"
          v-model="triggerTraceId"
          dense
          outlined
          :placeholder="t('selfImprovementPage.triggerTraceIdPlaceholder')"
        />
      </div>
      <div class="op-form-field q-mt-sm">
        <label class="op-form-field__label" for="si-trigger-step-id">
          <span>{{ t('selfImprovementPage.triggerStepIdLabel') }}</span>
        </label>
        <q-input
          id="si-trigger-step-id"
          v-model="triggerStepId"
          dense
          outlined
          :placeholder="t('selfImprovementPage.triggerStepIdPlaceholder')"
        />
      </div>
      <div class="q-mt-sm">
        <q-toggle v-model="triggerDiagnoseOnly" dense :label="t('selfImprovementPage.triggerDiagnoseOnlyLabel')" />
      </div>
      <template #actions>
        <q-btn flat no-caps :label="t('selfImprovementPage.rules.cancel')" @click="triggerDialogOpen = false" />
        <q-btn
          unelevated
          no-caps
          color="primary"
          :label="t('selfImprovementPage.triggerTraceSubmit')"
          :disable="!triggerTraceId.trim()"
          :loading="triggerSubmitting"
          @click="submitTriggerFromTrace"
        />
      </template>
    </AppDialog>

    <RunDetailDrawer
      :open="drawerOpen"
      :run="detail"
      :loading="detailLoading"
      :action-running="actionRunning"
      @update:open="drawerOpen = $event"
      @approve="approveRunAction"
      @reject="rejectRunAction"
      @rollback="rollbackRunAction"
      @close="closeRunAction"
      @control="controlRunAction"
      @confirm-deployed="confirmDeployedAction"
      @proceed-patch="proceedToPatchAction"
      @refresh="refreshDetail"
      @copy-diff="copyText($event)"
    />

    <RiskRulesDialog
      v-model="rulesDialogOpen"
      :configured="configuredRules"
      :effective="effectiveRules"
      :saving="rulesSaving"
      @submit="saveRiskRulesAction"
    />
  </q-page>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import AppDialog from '../components/common/AppDialog.vue';
import AppPageToolbar from '../components/layout/AppPageToolbar.vue';
import AppStatePanel from '../components/common/AppStatePanel.vue';
import AppRegistryTable from '../components/layout/AppRegistryTable.vue';
import AppRegistryPagination from '../components/layout/AppRegistryPagination.vue';
import OutcomeStatsPanel from '../components/self-improvement/OutcomeStatsPanel.vue';
import RiskRulesDialog from '../components/self-improvement/RiskRulesDialog.vue';
import RunDetailDrawer from '../components/self-improvement/RunDetailDrawer.vue';
import {
  canApprove,
  canClose,
  canConfirmDeployed,
  canProceedToPatch,
  canRollback,
  createSIRunColumns,
  formatSITime,
  siKindLabel,
  siRiskColor,
  siRiskLabel,
  siRunSummary,
  siStatusColor,
  siStatusLabel,
  siTriggerColor,
  siTriggerLabel,
} from '../components/self-improvement/selfImprovementUi';
import { useSelfImprovementPage } from '../features/self-improvement/useSelfImprovementPage';

const { t } = useI18n();

const {
  status,
  riskLevel,
  triggerSource,
  page,
  pageSize,
  rows,
  total,
  loading,
  errorMessage,
  errorKind,
  errorRetryable,
  pageMax,
  statusOptions,
  riskOptions,
  triggerOptions,
  loadRows,
  resetFilters,
  featureDisabled,
  statusChecked,
  statusInfo,
  prereqLlmMissing,
  prereqRepoInvalid,
  recheckAction,
  outcomeStats,
  statsFailed,
  drawerOpen,
  detail,
  detailLoading,
  openDetail,
  refreshDetail,
  copyText,
  actionRunning,
  actionRunId,
  approveRunAction,
  rejectRunAction,
  rollbackRunAction,
  closeRunAction,
  controlRunAction,
  confirmDeployedAction,
  proceedToPatchAction,
  triggerDialogOpen,
  triggerTraceId,
  triggerStepId,
  triggerDiagnoseOnly,
  triggerSubmitting,
  openTriggerDialog,
  submitTriggerFromTrace,
  rulesDialogOpen,
  rulesSaving,
  rulesLoading,
  configuredRules,
  effectiveRules,
  openRulesDialog,
  saveRiskRulesAction,
} = useSelfImprovementPage();

const prereqDialogOpen = ref(false);
const guideDialogOpen = ref(false);
const prereqIssueCount = computed(() => (prereqLlmMissing.value ? 1 : 0) + (prereqRepoInvalid.value ? 1 : 0));

const columns = computed(() => createSIRunColumns(t));

/** 闭环真正能跑的三个前提，逐项核对（未启用时也能读到状态） */
const prereqs = computed(() => {
  const s = statusInfo.value;
  return [
    {
      key: 'switch',
      label: t('ops.si.switch'),
      detail: 'self_improvement.enabled',
      ok: s?.enabled === true,
    },
    {
      key: 'llm',
      label: t('ops.si.llm'),
      detail: s?.refineLlmConfigured ? `${s.refineLlmProvider} / ${s.refineLlmModel}` : t('ops.si.llmMissing'),
      ok: s?.refineLlmConfigured === true,
    },
    {
      key: 'repo',
      label: t('ops.si.repo'),
      detail: s?.repoRoot || t('ops.si.repoCwd'),
      ok: s?.repoRootValid === true,
    },
  ];
});

const prereqReadyCount = computed(() => prereqs.value.filter((c) => c.ok).length);

/** 七步闭环可视节点：一眼看懂平台自我改进怎么跑 */
const flowSteps = computed(() => [
  {
    key: 'observe',
    icon: 'radar',
    title: t('selfImprovementPage.flow.observeTitle'),
    desc: t('selfImprovementPage.flow.observeDesc'),
  },
  {
    key: 'diagnose',
    icon: 'troubleshoot',
    title: t('selfImprovementPage.flow.diagnoseTitle'),
    desc: t('selfImprovementPage.flow.diagnoseDesc'),
  },
  {
    key: 'patch',
    icon: 'build_circle',
    title: t('selfImprovementPage.flow.patchTitle'),
    desc: t('selfImprovementPage.flow.patchDesc'),
  },
  {
    key: 'verify',
    icon: 'fact_check',
    title: t('selfImprovementPage.flow.verifyTitle'),
    desc: t('selfImprovementPage.flow.verifyDesc'),
  },
  {
    key: 'govern',
    icon: 'gavel',
    title: t('selfImprovementPage.flow.governTitle'),
    desc: t('selfImprovementPage.flow.governDesc'),
  },
  {
    key: 'apply',
    icon: 'call_split',
    title: t('selfImprovementPage.flow.applyTitle'),
    desc: t('selfImprovementPage.flow.applyDesc'),
  },
  {
    key: 'learn',
    icon: 'insights',
    title: t('selfImprovementPage.flow.learnTitle'),
    desc: t('selfImprovementPage.flow.learnDesc'),
  },
]);

/** 6 路自动监测信号源（含运行日志现场聚类与编排轨迹 MAST 标注） */
const signalCards = computed(() => [
  {
    key: 'flow_error_cluster',
    icon: 'receipt_long',
    title: t('selfImprovementPage.trigger.flow_error_cluster'),
    desc: t('selfImprovementPage.signalCards.flowErrorDesc'),
  },
  {
    key: 'error_cluster',
    icon: 'bug_report',
    title: t('selfImprovementPage.trigger.error_cluster'),
    desc: t('selfImprovementPage.signalCards.errorClusterDesc'),
  },
  {
    key: 'perf_bottleneck',
    icon: 'speed',
    title: t('selfImprovementPage.trigger.perf_bottleneck'),
    desc: t('selfImprovementPage.signalCards.perfBottleneckDesc'),
  },
  {
    key: 'eval_regression',
    icon: 'trending_down',
    title: t('selfImprovementPage.trigger.eval_regression'),
    desc: t('selfImprovementPage.signalCards.evalRegressionDesc'),
  },
  {
    key: 'orchestration_trace',
    icon: 'account_tree',
    title: t('selfImprovementPage.trigger.orchestration_trace'),
    desc: t('selfImprovementPage.signalCards.orchestrationTraceDesc'),
  },
  {
    key: 'test_failure',
    icon: 'science',
    title: t('selfImprovementPage.trigger.test_failure'),
    desc: t('selfImprovementPage.signalCards.testFailureDesc'),
  },
]);

const guardrails = computed(() => [
  { key: 'sandbox', text: t('selfImprovementPage.guardrails.sandbox') },
  { key: 'quotaZero', text: t('selfImprovementPage.guardrails.quotaZero') },
  { key: 'branchOnly', text: t('selfImprovementPage.guardrails.branchOnly') },
  { key: 'protected', text: t('selfImprovementPage.guardrails.protected') },
]);

const emptyDescription = computed(
  () => `${t('selfImprovementPage.emptyHint')} ${t('selfImprovementPage.emptySignalHint')}`,
);

function copyConfigSnippet() {
  void copyText(t('selfImprovementPage.disabledConfigSnippet'));
}
</script>

<style scoped lang="sass">
.si-disabled-layout
  display: flex
  flex-direction: column
  gap: var(--nt-space-4)

.si-hero-card
  display: flex
  flex-direction: column
  gap: var(--nt-space-4)

.si-hero-card__top
  display: flex
  align-items: flex-start
  gap: var(--nt-space-3)

.si-hero-card__icon
  display: grid
  flex: none
  place-items: center
  width: 40px
  height: 40px
  border: 1px solid var(--nt-accent-border)
  border-radius: var(--nt-radius-m)
  background: var(--nt-accent-soft)
  color: var(--nt-accent)

.si-hero-card__text
  flex: 1
  min-width: 0

.si-hero-card__title-row
  display: flex
  flex-wrap: wrap
  align-items: center
  gap: var(--nt-space-2)

.si-hero-card__title
  margin: 0
  color: var(--nt-text-0)
  font-size: var(--nt-fs-title)
  font-weight: 600
  line-height: 1.35

.si-hero-card__badge
  margin-left: auto

.si-hero-card__desc
  max-width: 72ch
  margin: var(--nt-space-1) 0 0
  color: var(--nt-text-2)
  font-size: var(--nt-fs-body)
  line-height: 1.55

.si-flow-block
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)

.si-flow-block__label
  color: var(--nt-text-3)
  font-size: var(--nt-fs-caption)
  font-weight: 600

.si-flow-strip
  display: grid
  grid-template-columns: repeat(7, minmax(0, 1fr))
  gap: var(--nt-space-2)
  margin: 0
  padding: 0
  list-style: none

  @media (max-width: 1199px)
    grid-template-columns: repeat(4, minmax(0, 1fr))

  @media (max-width: 639px)
    grid-template-columns: repeat(2, minmax(0, 1fr))

.si-flow-strip--compact
  grid-template-columns: repeat(4, minmax(0, 1fr))

  @media (max-width: 639px)
    grid-template-columns: repeat(2, minmax(0, 1fr))

.si-flow-step
  display: flex
  flex-direction: column
  gap: var(--nt-space-1)
  min-width: 0
  padding: var(--nt-space-3)
  background: var(--nt-tile-bg, var(--nt-data-raised))
  border: 1px solid var(--nt-border-0)
  border-radius: var(--nt-radius-m)

.si-flow-step__head
  display: flex
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-1)

.si-flow-step__num
  display: grid
  place-items: center
  width: 20px
  height: 20px
  border-radius: var(--nt-radius-pill)
  border: 1px solid var(--nt-accent-border)
  background: var(--nt-accent-soft)
  color: var(--nt-accent)
  font-size: var(--nt-fs-micro)
  font-weight: 600

.si-flow-step__icon
  color: var(--nt-text-3)

.si-flow-step__title
  color: var(--nt-text-0)
  font-size: var(--nt-fs-body)
  font-weight: 600
  line-height: 1.35

.si-flow-step__desc
  color: var(--nt-text-3)
  font-size: var(--nt-fs-caption)
  line-height: 1.4

.si-onboard-grid
  display: grid
  grid-template-columns: minmax(0, 1.35fr) minmax(0, 1fr)
  gap: var(--nt-space-4)
  align-items: start

  @media (max-width: 1099px)
    grid-template-columns: minmax(0, 1fr)

.si-onboard-panel
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)

.si-signal-grid
  display: grid
  grid-template-columns: repeat(2, minmax(0, 1fr))
  gap: var(--nt-space-2)
  margin: 0
  padding: 0
  list-style: none

  @media (max-width: 639px)
    grid-template-columns: minmax(0, 1fr)

.si-signal-tile
  display: flex
  align-items: flex-start
  gap: var(--nt-space-2)
  min-width: 0
  padding: var(--nt-space-3)
  background: var(--nt-tile-bg, var(--nt-data-raised))
  border: 1px solid var(--nt-border-0)
  border-radius: var(--nt-radius-m)

.si-signal-tile__icon
  display: grid
  flex: none
  place-items: center
  width: 24px
  height: 24px
  border-radius: var(--nt-radius-s)
  background: var(--nt-accent-soft)
  color: var(--nt-accent)

.si-signal-tile__body
  flex: 1
  min-width: 0

.si-signal-tile__title
  color: var(--nt-text-1)
  font-size: var(--nt-fs-body)
  font-weight: 500
  line-height: 1.35

.si-signal-tile__desc
  margin-top: 2px
  color: var(--nt-text-3)
  font-size: var(--nt-fs-caption)
  line-height: 1.45

.si-subhead
  margin-top: var(--nt-space-2)
  padding-top: var(--nt-space-3)
  border-top: 1px solid var(--nt-border-0)
  color: var(--nt-text-1)
  font-size: var(--nt-fs-panel)
  font-weight: 600
  line-height: 1.35

.si-guard-list
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)
  margin: 0
  padding: 0
  list-style: none

.si-guard-item
  display: flex
  align-items: flex-start
  gap: var(--nt-space-2)
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  line-height: 1.5

.si-guard-item__icon
  flex: none
  margin-top: 2px
  color: var(--nt-success)

.si-config-box
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)
  margin-top: var(--nt-space-1)

.si-config-box__head
  display: flex
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-2)

.si-config-box__caption
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)

.si-disabled-config
  margin: 0
  padding: var(--nt-space-3) var(--nt-space-4)
  border: 1px solid var(--nt-border-1)
  border-radius: var(--nt-radius-m)
  background: var(--nt-data-inset)
  color: var(--nt-text-1)
  font-family: var(--nt-font-mono)
  font-size: var(--nt-fs-caption)
  line-height: 1.6
  text-align: left
  white-space: pre-wrap
  word-break: break-all

.si-onboard-actions
  display: flex
  align-items: center
  gap: var(--nt-space-2)

.si-toolbar-btn
  white-space: nowrap
  flex-shrink: 0

.si-run-cell
  display: flex
  flex-direction: column
  gap: 2px
  min-width: 0

.si-run-cell__sub
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)
  line-height: 1.3

.si-run-id-btn
  display: inline-block
  max-width: 100%
  padding: 0
  border: 0
  background: transparent
  color: var(--nt-text-0)
  font-size: inherit
  text-align: left
  cursor: pointer

  &:hover
    color: var(--nt-accent)
    text-decoration: underline

  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 2px
    border-radius: var(--nt-radius-s)

.si-diff-cell
  display: inline-flex
  align-items: center
  gap: var(--nt-space-2)
  white-space: nowrap

.si-diff-cell__add
  color: var(--nt-success)
  font-weight: 600

.si-diff-cell__del
  color: var(--nt-danger)
  font-weight: 600
</style>
