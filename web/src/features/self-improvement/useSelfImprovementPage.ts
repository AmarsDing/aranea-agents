import { computed, onMounted, ref, watch } from 'vue';
import { useRoute } from 'vue-router';
import { useQuasar } from 'quasar';
import { useI18n } from 'vue-i18n';
import { storeToRefs } from 'pinia';
import { useSelfImprovementStore } from '../../stores/selfImprovement';
import { confirm } from '../../composables/useAppConfirm';
import { prompt } from '../../composables/useAppPrompt';
import type { SIControlCommand, SIRiskRules, SIRun, SIRunFilter } from './types';
import {
  canApprove,
  canClose,
  canConfirmDeployed,
  canControl,
  canProceedToPatch,
  canReject,
  canRollback,
  resolveSIErrorMessage,
  siIsCodeBranchKind,
} from '../../components/self-improvement/selfImprovementUi';

const EMPTY_RULES: SIRiskRules = { lowMaxLines: 0, mediumMaxLines: 0, corePathGlobs: [], dailyAutoQuota: 0 };

// Page orchestration for the self-improvement console (73-self-iteration-v3
// design §八): filters + pagination + detail drawer + governance actions.
// All network access goes through the store; this composable only owns UI
// state (filter refs, drawer open flag, action dialogs).

export function useSelfImprovementPage() {
  const store = useSelfImprovementStore();
  const {
    runs,
    total,
    loading,
    detail,
    detailLoading,
    outcomeStats,
    statsLoading,
    riskRules,
    rulesLoading,
    featureDisabled,
    statusChecked,
    statusInfo,
    statsFailed,
    errorKind,
  } = storeToRefs(store);
  const $q = useQuasar();
  const { t } = useI18n();
  const route = useRoute();

  const status = ref('');
  const riskLevel = ref('');
  const triggerSource = ref('');
  const page = ref(1);
  const pageSize = ref(20);

  const error = computed(() => store.error ?? '');
  // 错误码人性化（P5.5）：按 store 分类映射 i18n 文案，unknown 回退原始 message。
  const errorMessage = computed(() => {
    switch (errorKind.value) {
      case 'forbidden':
        return t('selfImprovementPage.errorForbidden');
      case 'legacy':
        return t('selfImprovementPage.errorLegacy');
      case 'unavailable':
        return t('selfImprovementPage.errorUnavailable');
      default:
        return error.value;
    }
  });
  // 重试只对暂时性故障有意义；forbidden/legacy 需改权限或升级后端。
  const errorRetryable = computed(
    () => errorKind.value === '' || errorKind.value === 'unavailable' || errorKind.value === 'unknown',
  );
  // 前置条件自检（P5.5）：enabled 但 Refine LLM 未配置或沙盒 repo_root 无效时给出警告。
  const prereqLlmMissing = computed(() => statusInfo.value?.enabled === true && !statusInfo.value.refineLlmConfigured);
  const prereqRepoInvalid = computed(() => statusInfo.value?.enabled === true && !statusInfo.value.repoRootValid);
  const pageMax = computed(() => Math.max(1, Math.ceil(total.value / pageSize.value)));

  const drawerOpen = ref(false);
  const actionRunning = ref('');
  const actionRunId = ref('');

  const statusOptions = computed(() => [
    { label: t('selfImprovementPage.filterAll'), value: '' },
    { label: t('selfImprovementPage.status.awaiting_patch'), value: 'awaiting_patch' },
    { label: t('selfImprovementPage.status.awaiting_governance'), value: 'awaiting_governance' },
    { label: t('selfImprovementPage.status.branch_ready'), value: 'branch_ready' },
    { label: t('selfImprovementPage.status.observing'), value: 'observing' },
    { label: t('selfImprovementPage.status.applied'), value: 'applied' },
    { label: t('selfImprovementPage.status.applying'), value: 'applying' },
    { label: t('selfImprovementPage.status.detected'), value: 'detected' },
    { label: t('selfImprovementPage.status.diagnosing'), value: 'diagnosing' },
    { label: t('selfImprovementPage.status.patching'), value: 'patching' },
    { label: t('selfImprovementPage.status.verifying'), value: 'verifying' },
    { label: t('selfImprovementPage.status.closed'), value: 'closed' },
    { label: t('selfImprovementPage.status.rolled_back'), value: 'rolled_back' },
    { label: t('selfImprovementPage.status.verify_failed'), value: 'verify_failed' },
    { label: t('selfImprovementPage.status.rejected'), value: 'rejected' },
    { label: t('selfImprovementPage.status.failed'), value: 'failed' },
  ]);

  const riskOptions = computed(() => [
    { label: t('selfImprovementPage.filterAll'), value: '' },
    { label: t('selfImprovementPage.risk.low'), value: 'low' },
    { label: t('selfImprovementPage.risk.medium'), value: 'medium' },
    { label: t('selfImprovementPage.risk.high'), value: 'high' },
  ]);

  const triggerOptions = computed(() => [
    { label: t('selfImprovementPage.filterAll'), value: '' },
    { label: t('selfImprovementPage.trigger.flow_error_cluster'), value: 'flow_error_cluster' },
    { label: t('selfImprovementPage.trigger.manual_trace'), value: 'manual_trace' },
    { label: t('selfImprovementPage.trigger.error_cluster'), value: 'error_cluster' },
    { label: t('selfImprovementPage.trigger.perf_bottleneck'), value: 'perf_bottleneck' },
    { label: t('selfImprovementPage.trigger.eval_regression'), value: 'eval_regression' },
    { label: t('selfImprovementPage.trigger.orchestration_trace'), value: 'orchestration_trace' },
    { label: t('selfImprovementPage.trigger.test_failure'), value: 'test_failure' },
  ]);

  function currentFilter(): SIRunFilter {
    return {
      status: status.value || undefined,
      riskLevel: riskLevel.value || undefined,
      triggerSource: triggerSource.value || undefined,
      page: page.value,
      pageSize: pageSize.value,
    };
  }

  async function loadRows() {
    await store.loadRuns(currentFilter());
  }

  /** 「重新检测」（disabled 空态）：重新探测 GetStatus，已启用则加载数据。 */
  async function recheckAction() {
    await store.recheck(currentFilter());
  }

  function resetFilters() {
    status.value = '';
    riskLevel.value = '';
    triggerSource.value = '';
    page.value = 1;
  }

  // Merged watcher: one fetch per user gesture. Filter or pageSize changes reset
  // the page first; the page reset re-triggers this same watcher and performs the load.
  watch([status, riskLevel, triggerSource, page, pageSize], (next, prev) => {
    const resetPage = next[0] !== prev[0] || next[1] !== prev[1] || next[2] !== prev[2] || next[4] !== prev[4];
    if (resetPage && page.value !== 1) {
      page.value = 1;
      return;
    }
    void loadRows();
  });

  function openDetail(row: SIRun) {
    drawerOpen.value = true;
    void store.loadRun(row.id);
  }

  async function refreshDetail() {
    if (!detail.value?.id) return;
    await store.loadRun(detail.value.id);
  }

  async function copyText(text: string, message?: string) {
    if (!text) return;
    try {
      await navigator.clipboard.writeText(text);
      $q.notify({ type: 'positive', message: message || t('selfImprovementPage.copied') });
    } catch {
      $q.notify({ type: 'warning', message: t('selfImprovementPage.copyFailed') });
    }
  }

  function notifyError(e: unknown) {
    $q.notify({
      type: 'negative',
      message: resolveSIErrorMessage(e),
    });
  }

  async function runAction(key: string, runId: string, fn: () => Promise<void>, done: () => Promise<void>) {
    if (actionRunning.value) return;
    actionRunning.value = key;
    actionRunId.value = runId;
    try {
      await fn();
      $q.notify({ type: 'positive', message: t('selfImprovementPage.actionDone') });
      await done();
    } catch (e) {
      notifyError(e);
    } finally {
      actionRunning.value = '';
      actionRunId.value = '';
    }
  }

  async function refreshAfterAction(id: string) {
    await loadRows();
    if (drawerOpen.value) {
      await store.loadRun(id);
    }
    void store.loadOutcomeStats();
  }

  function approveRunAction(run: SIRun) {
    if (!canApprove(run.status)) return;
    const confirmKey = siIsCodeBranchKind(run.patchKind)
      ? 'selfImprovementPage.approveConfirmBranch'
      : 'selfImprovementPage.approveConfirmTree';
    void (async () => {
      const reason = await prompt({
        title: t('selfImprovementPage.approveTitle'),
        message: t(confirmKey, { id: run.id, branch: run.branch || `self-improve/${run.id}` }),
        label: t('selfImprovementPage.reasonOptional'),
      });
      if (reason === null) return;
      await runAction(
        'approve',
        run.id,
        () => store.approve(run.id, reason || undefined),
        () => refreshAfterAction(run.id),
      );
    })();
  }

  function rejectRunAction(run: SIRun) {
    if (!canReject(run.status)) return;
    void (async () => {
      const reason = await prompt({
        title: t('selfImprovementPage.rejectTitle'),
        message: t('selfImprovementPage.rejectConfirm', { id: run.id }),
        label: t('selfImprovementPage.reasonRequired'),
        type: 'textarea',
        required: true,
      });
      if (reason === null) return;
      await runAction(
        'reject',
        run.id,
        () => store.reject(run.id, reason),
        () => refreshAfterAction(run.id),
      );
    })();
  }

  function rollbackRunAction(run: SIRun) {
    if (!canRollback(run.status)) return;
    const confirmKey = siIsCodeBranchKind(run.patchKind)
      ? 'selfImprovementPage.rollbackConfirmBranch'
      : 'selfImprovementPage.rollbackConfirmTree';
    void (async () => {
      const reason = await prompt({
        title: t('selfImprovementPage.rollbackTitle'),
        message: t(confirmKey, { id: run.id, branch: run.branch || `self-improve/${run.id}` }),
        label: t('selfImprovementPage.reasonOptional'),
      });
      if (reason === null) return;
      await runAction(
        'rollback',
        run.id,
        () => store.rollback(run.id, reason || undefined),
        () => refreshAfterAction(run.id),
      );
    })();
  }

  async function closeRunAction(run: SIRun) {
    if (!canClose(run.status)) return;
    const ok = await confirm({
      title: t('selfImprovementPage.closeTitle'),
      message: t('selfImprovementPage.closeConfirm', { id: run.id }),
      tone: 'danger',
    });
    if (!ok) return;
    await runAction(
      'close',
      run.id,
      () => store.close(run.id),
      () => refreshAfterAction(run.id),
    );
  }

  function confirmDeployedAction(run: SIRun) {
    if (!canConfirmDeployed(run.status)) return;
    void (async () => {
      const reason = await prompt({
        title: t('selfImprovementPage.confirmDeployedTitle'),
        message: t('selfImprovementPage.confirmDeployedConfirm', {
          id: run.id,
          branch: run.branch || `self-improve/${run.id}`,
        }),
        label: t('selfImprovementPage.reasonOptional'),
      });
      if (reason === null) return;
      await runAction(
        'confirm_deployed',
        run.id,
        () => store.confirmDeployed(run.id, reason || undefined),
        () => refreshAfterAction(run.id),
      );
    })();
  }

  async function proceedToPatchAction(run: SIRun) {
    if (!canProceedToPatch(run.status)) return;
    const ok = await confirm({
      title: t('selfImprovementPage.proceedPatchTitle'),
      message: t('selfImprovementPage.proceedPatchConfirm', { id: run.id }),
    });
    if (!ok) return;
    await runAction(
      'proceed_patch',
      run.id,
      () => store.proceedToPatch(run.id),
      () => refreshAfterAction(run.id),
    );
  }

  // TriggerFromTrace dialog state (also pre-filled via ?traceId=... from logs page)
  const triggerDialogOpen = ref(false);
  const triggerTraceId = ref('');
  const triggerStepId = ref('');
  const triggerDiagnoseOnly = ref(true);
  const triggerSubmitting = ref(false);

  function openTriggerDialog(traceId = '', stepId = '') {
    triggerTraceId.value = traceId;
    triggerStepId.value = stepId;
    triggerDiagnoseOnly.value = true;
    triggerDialogOpen.value = true;
  }

  async function submitTriggerFromTrace() {
    const tid = triggerTraceId.value.trim();
    if (!tid || triggerSubmitting.value) return;
    triggerSubmitting.value = true;
    try {
      const created = await store.triggerFromTrace(
        tid,
        triggerStepId.value.trim() || undefined,
        triggerDiagnoseOnly.value,
      );
      triggerDialogOpen.value = false;
      $q.notify({ type: 'positive', message: t('selfImprovementPage.triggerTraceSuccess') });
      await loadRows();
      drawerOpen.value = true;
      await store.loadRun(created.id);
    } catch (e) {
      notifyError(e);
    } finally {
      triggerSubmitting.value = false;
    }
  }

  // 用户介入指令（R2/S1）：异步消费、不同步改状态，故不复用 runAction 的
  // 「操作已提交」提示与即时刷新——指令在阶段边界生效，状态变化由后续刷新/
  // 轮询呈现。冲突（状态已滑出可控制区间）按普通错误提示。
  const CONTROL_I18N: Record<SIControlCommand, { title: string; confirm: string }> = {
    pause: { title: 'controlPauseTitle', confirm: 'controlPauseConfirm' },
    skip_retry: { title: 'controlSkipRetryTitle', confirm: 'controlSkipRetryConfirm' },
    rollback: { title: 'controlRollbackTitle', confirm: 'controlRollbackConfirm' },
  };

  async function controlRunAction(run: SIRun, command: SIControlCommand) {
    if (!canControl(run.status) || actionRunning.value) return;
    const keys = CONTROL_I18N[command];
    const ok = await confirm({
      title: t(`selfImprovementPage.${keys.title}`),
      message: t(`selfImprovementPage.${keys.confirm}`, { id: run.id }),
      tone: 'danger',
    });
    if (!ok || actionRunning.value) return;
    actionRunning.value = `control:${command}`;
    actionRunId.value = run.id;
    void store
      .control(run.id, command)
      .then(() => {
        $q.notify({ type: 'positive', message: t('selfImprovementPage.controlSent') });
      })
      .catch(notifyError)
      .finally(() => {
        actionRunning.value = '';
        actionRunId.value = '';
      });
  }

  // Risk-rules dialog: configured view is editable, effective view read-only.
  const rulesDialogOpen = ref(false);
  const rulesSaving = ref(false);
  const configuredRules = computed(() => riskRules.value?.configured ?? EMPTY_RULES);
  const effectiveRules = computed(() => riskRules.value?.effective ?? EMPTY_RULES);

  async function openRulesDialog() {
    await store.loadRiskRules();
    // 加载失败（503 未启用 → featureDisabled 空态；其他错误 → 错误横幅）时不打开
    // 对话框，避免 configured/effective 回退 EMPTY_RULES 展示假零值。
    if (featureDisabled.value || error.value) return;
    rulesDialogOpen.value = true;
  }

  async function saveRiskRulesAction(rules: SIRiskRules) {
    if (rulesSaving.value) return;
    rulesSaving.value = true;
    try {
      await store.saveRiskRules(rules);
      $q.notify({ type: 'positive', message: t('selfImprovementPage.rules.saved') });
      rulesDialogOpen.value = false;
    } catch (e) {
      notifyError(e);
    } finally {
      rulesSaving.value = false;
    }
  }

  onMounted(async () => {
    // 先探测 GetStatus 再决定是否拉业务列表，避免 disabled 安装闪出已启用框架或发无意义 503；
    // 旧后端（无 /status 路由）探测失败时仍继续调业务请求以落入 legacy 错误态。
    const probed = await store.loadStatus();
    if (probed && featureDisabled.value) return;
    void loadRows();
    void store.loadOutcomeStats();
    const qTrace = typeof route.query.traceId === 'string' ? route.query.traceId.trim() : '';
    const qStep = typeof route.query.stepId === 'string' ? route.query.stepId.trim() : '';
    if (qTrace) {
      openTriggerDialog(qTrace, qStep);
    }
  });

  return {
    // list
    status,
    riskLevel,
    triggerSource,
    page,
    pageSize,
    rows: runs,
    total,
    loading,
    error,
    errorMessage,
    errorKind,
    errorRetryable,
    pageMax,
    statusOptions,
    riskOptions,
    triggerOptions,
    loadRows,
    resetFilters,
    // feature availability / preflight (P5.5)
    featureDisabled,
    statusChecked,
    statusInfo,
    prereqLlmMissing,
    prereqRepoInvalid,
    recheckAction,
    // stats
    outcomeStats,
    statsLoading,
    statsFailed,
    // detail drawer
    drawerOpen,
    detail,
    detailLoading,
    openDetail,
    refreshDetail,
    copyText,
    // actions
    actionRunning,
    actionRunId,
    approveRunAction,
    rejectRunAction,
    rollbackRunAction,
    closeRunAction,
    controlRunAction,
    confirmDeployedAction,
    proceedToPatchAction,
    // manual trace trigger
    triggerDialogOpen,
    triggerTraceId,
    triggerStepId,
    triggerDiagnoseOnly,
    triggerSubmitting,
    openTriggerDialog,
    submitTriggerFromTrace,
    // risk rules
    rulesDialogOpen,
    rulesSaving,
    rulesLoading,
    configuredRules,
    effectiveRules,
    openRulesDialog,
    saveRiskRulesAction,
  };
}
