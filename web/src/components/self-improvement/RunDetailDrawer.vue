<template>
  <teleport to="body">
    <transition name="drawer-backdrop">
      <div v-if="open" class="si-run-drawer-backdrop" @click="emit('update:open', false)" />
    </transition>
  </teleport>
  <q-drawer
    :model-value="open"
    :width="drawerWidth"
    :breakpoint="0"
    side="right"
    overlay
    bordered
    class="si-run-drawer"
    @update:model-value="emit('update:open', $event)"
  >
    <div class="si-run-drawer__head">
      <div class="si-run-drawer__head-info">
        <div class="si-run-drawer__title op-num ellipsis" :title="run?.id">{{ run?.id || '—' }}</div>
        <div class="si-run-drawer__subtitle op-num ellipsis">
          {{ run?.suggestionId || '—' }}
        </div>
      </div>
      <div class="si-run-drawer__head-actions">
        <q-btn
          v-if="run"
          flat
          dense
          round
          icon="refresh"
          class="app-registry-icon-btn"
          :loading="loading"
          :aria-label="t('selfImprovementPage.actionRefreshDetail')"
          @click="emit('refresh')"
        >
          <q-tooltip>{{ t('selfImprovementPage.actionRefreshDetail') }}</q-tooltip>
        </q-btn>
        <q-btn
          flat
          dense
          round
          icon="close"
          class="app-registry-icon-btn"
          :aria-label="t('selfImprovementPage.drawerClose')"
          @click="emit('update:open', false)"
        >
          <q-tooltip>{{ t('selfImprovementPage.drawerClose') }}</q-tooltip>
        </q-btn>
      </div>
    </div>

    <div v-if="run" class="si-run-drawer__meta">
      <q-chip dense square :color="siStatusColor(run.status)" text-color="white">
        {{ siStatusLabel(t, run.status) }}
      </q-chip>
      <q-chip dense square :color="siRiskColor(run.riskLevel)" text-color="white">
        {{ siRiskLabel(t, run.riskLevel) }}
      </q-chip>
      <q-chip dense square outline :color="siTriggerColor(run.triggerSource)">
        {{ siTriggerLabel(t, run.triggerSource) }}
      </q-chip>
      <q-chip dense square outline>{{ siKindLabel(t, run.patchKind) }}</q-chip>
    </div>

    <q-tabs
      v-model="tab"
      dense
      class="app-registry-detail-tabs"
      active-color="primary"
      indicator-color="primary"
      align="left"
      no-caps
    >
      <q-tab name="overview" :label="t('selfImprovementPage.tabOverview')" />
      <q-tab name="diagnosis" :label="t('selfImprovementPage.tabDiagnosis')" />
      <q-tab name="gates" :label="t('selfImprovementPage.tabGates')" />
      <q-tab name="diff" :label="t('selfImprovementPage.tabDiff')" />
    </q-tabs>

    <div class="si-run-drawer__body">
      <q-inner-loading :showing="loading" />

      <q-tab-panels v-model="tab" class="app-registry-detail-panels bg-transparent">
        <!-- 概览：七环进度 + 落地语义 + 元信息 + 治理决策 -->
        <q-tab-panel name="overview" class="q-pa-md">
          <template v-if="run">
            <ol class="si-lifecycle" aria-label="lifecycle">
              <li
                v-for="(step, idx) in lifecycleSteps"
                :key="step.key"
                class="si-lifecycle__step"
                :class="`si-lifecycle__step--${step.state}`"
              >
                <span class="si-lifecycle__dot op-num">{{ idx + 1 }}</span>
                <span class="si-lifecycle__label">{{ step.label }}</span>
              </li>
            </ol>

            <div v-if="landingHint" class="si-landing-hint q-mb-md">
              <q-icon :name="siIsCodeBranchKind(run.patchKind) ? 'call_split' : 'restore_page'" size="16px" />
              <span>{{ landingHint }}</span>
            </div>

            <div class="si-run-kv">
              <div class="si-run-kv__item">
                <div class="si-run-kv__label">{{ t('selfImprovementPage.fieldBaseRef') }}</div>
                <div class="si-run-kv__value op-num">{{ run.baseRef || '—' }}</div>
              </div>
              <div class="si-run-kv__item">
                <div class="si-run-kv__label">{{ t('selfImprovementPage.fieldBranch') }}</div>
                <div class="si-run-kv__value op-num ellipsis" :title="run.branch">{{ run.branch || '—' }}</div>
              </div>
              <div class="si-run-kv__item">
                <div class="si-run-kv__label">{{ t('selfImprovementPage.fieldAttempts') }}</div>
                <div class="si-run-kv__value op-num">{{ run.attempts }}</div>
              </div>
              <div class="si-run-kv__item">
                <div class="si-run-kv__label">{{ t('selfImprovementPage.fieldDiff') }}</div>
                <div class="si-run-kv__value op-num">
                  {{
                    t('selfImprovementPage.diffSummary', {
                      files: run.diffStats.files,
                      additions: run.diffStats.additions,
                      deletions: run.diffStats.deletions,
                    })
                  }}
                </div>
              </div>
              <div class="si-run-kv__item">
                <div class="si-run-kv__label">{{ t('selfImprovementPage.fieldAppliedCommit') }}</div>
                <div class="si-run-kv__value op-num">{{ run.appliedCommit || '—' }}</div>
              </div>
              <div class="si-run-kv__item">
                <div class="si-run-kv__label">{{ t('selfImprovementPage.fieldApprovedBy') }}</div>
                <div class="si-run-kv__value">{{ run.approvedBy || '—' }}</div>
              </div>
              <div class="si-run-kv__item">
                <div class="si-run-kv__label">{{ t('selfImprovementPage.fieldObserveUntil') }}</div>
                <div class="si-run-kv__value op-num">{{ formatSITime(run.observeUntil) }}</div>
              </div>
              <div class="si-run-kv__item">
                <div class="si-run-kv__label">{{ t('selfImprovementPage.fieldCreated') }}</div>
                <div class="si-run-kv__value op-num">{{ formatSITime(run.createdAt) }}</div>
              </div>
              <div v-if="run.closedReason" class="si-run-kv__item si-run-kv__item--wide">
                <div class="si-run-kv__label">{{ t('selfImprovementPage.fieldClosedReason') }}</div>
                <div class="si-run-kv__value">{{ run.closedReason }}</div>
              </div>
            </div>

            <div class="overview-section-title q-mt-lg q-mb-sm">{{ t('selfImprovementPage.govTitle') }}</div>
            <template v-if="run.governance">
              <div class="row items-center q-gutter-sm q-mb-sm">
                <q-chip dense square :color="siRiskColor(run.governance.riskLevel)" text-color="white">
                  {{ siRiskLabel(t, run.governance.riskLevel) }}
                </q-chip>
                <q-chip dense square outline>{{ siChannelLabel(t, run.governance.channel) }}</q-chip>
              </div>
              <div class="row q-gutter-xs">
                <q-chip v-for="rule in run.governance.ruleHits" :key="rule" dense outline>
                  {{ siRuleHitLabel(t, rule) }}
                  <q-tooltip v-if="siRuleHitHint(t, rule)" max-width="320px">
                    {{ siRuleHitHint(t, rule) }}
                  </q-tooltip>
                </q-chip>
              </div>
            </template>
            <div v-else class="overview-section-caption">{{ t('selfImprovementPage.govEmpty') }}</div>
          </template>
        </q-tab-panel>

        <!-- 诊断：AI 分诊结论 + 问题点与解决方案 + 现场日志证据包 + Critic 审查 -->
        <q-tab-panel name="diagnosis" class="q-pa-md">
          <template v-if="run">
            <div class="overview-section-title q-mb-sm">{{ t('selfImprovementPage.diagTitle') }}</div>
            <template v-if="run.diagnosis">
              <div
                v-if="run.diagnosis.rootCauseCategory || run.diagnosis.recommendedAction"
                class="row items-center q-gutter-sm q-mb-sm"
              >
                <q-chip
                  v-if="run.diagnosis.rootCauseCategory"
                  dense
                  square
                  :color="siTriageCategoryColor(run.diagnosis.rootCauseCategory)"
                  text-color="white"
                >
                  {{ siTriageCategoryLabel(t, run.diagnosis.rootCauseCategory) }}
                </q-chip>
                <q-chip v-if="run.diagnosis.recommendedAction" dense square outline>
                  {{ siRecommendedActionLabel(t, run.diagnosis.recommendedAction) }}
                </q-chip>
              </div>
              <div class="si-run-block">
                <div class="si-run-kv__label">{{ t('selfImprovementPage.diagRootCause') }}</div>
                <div class="si-run-block__text">{{ run.diagnosis.rootCause || '—' }}</div>
              </div>
              <div v-if="run.diagnosis.problemPoints?.length" class="si-run-block">
                <div class="si-run-kv__label">{{ t('selfImprovementPage.diagProblemPoints') }}</div>
                <ul class="si-run-concerns">
                  <li v-for="(pt, i) in run.diagnosis.problemPoints" :key="i">{{ pt }}</li>
                </ul>
              </div>
              <div v-if="run.diagnosis.solutionSteps?.length" class="si-run-block">
                <div class="si-run-kv__label">{{ t('selfImprovementPage.diagSolutionSteps') }}</div>
                <ol class="si-run-concerns">
                  <li v-for="(st, i) in run.diagnosis.solutionSteps" :key="i">{{ st }}</li>
                </ol>
              </div>
              <div class="si-run-block">
                <div class="si-run-kv__label">{{ t('selfImprovementPage.diagFixStrategy') }}</div>
                <div class="si-run-block__text">{{ run.diagnosis.fixStrategy || '—' }}</div>
              </div>
              <div class="si-run-block">
                <div class="si-run-kv__label">{{ t('selfImprovementPage.diagImpact') }}</div>
                <div class="si-run-block__text">{{ siImpactLabel(t, run.diagnosis.impactScope) }}</div>
              </div>
              <div class="si-run-block">
                <div class="si-run-kv__label">{{ t('selfImprovementPage.diagConfidence') }}</div>
                <div class="si-run-block__text op-num">{{ Math.round(run.diagnosis.confidence * 100) }}%</div>
              </div>
              <div v-if="run.diagnosis.affectedFiles.length" class="si-run-block">
                <div class="si-run-kv__label">{{ t('selfImprovementPage.diagFiles') }}</div>
                <div class="si-run-files">
                  <code v-for="f in run.diagnosis.affectedFiles" :key="f" class="si-run-file">{{ f }}</code>
                </div>
              </div>
            </template>
            <div v-else class="overview-section-caption">{{ t('selfImprovementPage.diagEmpty') }}</div>

            <!-- 脱敏问题现场日志证据包（Evidence Bundle） -->
            <template v-if="run.evidenceBundle">
              <div class="overview-section-title q-mt-lg q-mb-sm">{{ t('selfImprovementPage.evidenceTitle') }}</div>
              <div class="si-evidence-card">
                <div class="si-evidence-card__meta op-num">
                  <span>{{ run.evidenceBundle.fingerprint }}</span>
                  <span
                    >· {{ t('selfImprovementPage.evidenceOccurrences', { n: run.evidenceBundle.occurrences }) }}</span
                  >
                  <span v-if="run.evidenceBundle.top_frame">· {{ run.evidenceBundle.top_frame }}</span>
                </div>
                <div
                  v-for="(sample, idx) in run.evidenceBundle.sample_traces ?? []"
                  :key="sample.trace_id || idx"
                  class="si-evidence-sample"
                >
                  <div class="si-evidence-sample__head op-num">
                    <span>Trace: {{ sample.trace_id || '—' }}</span>
                    <span v-if="sample.agent_key">· {{ sample.agent_key }}</span>
                  </div>
                  <div class="si-evidence-sample__msg">{{ sample.error_message }}</div>
                  <pre v-if="sample.stack_excerpt" class="si-run-gate-output">{{ sample.stack_excerpt }}</pre>
                </div>
              </div>
            </template>

            <div class="overview-section-title q-mt-lg q-mb-sm">{{ t('selfImprovementPage.criticTitle') }}</div>
            <template v-if="run.criticReport">
              <div class="row items-center q-gutter-sm q-mb-sm">
                <q-chip dense square :color="run.criticReport.isSafe ? 'positive' : 'negative'" text-color="white">
                  {{
                    run.criticReport.isSafe
                      ? t('selfImprovementPage.criticSafe')
                      : t('selfImprovementPage.criticUnsafe')
                  }}
                </q-chip>
                <q-chip dense square outline :color="siRiskColor(run.criticReport.riskLevel)">
                  {{ siRiskLabel(t, run.criticReport.riskLevel) }}
                </q-chip>
              </div>
              <div v-if="run.criticReport.concerns.length" class="si-run-block">
                <div class="si-run-kv__label">{{ t('selfImprovementPage.criticConcerns') }}</div>
                <ul class="si-run-concerns">
                  <li v-for="(c, i) in run.criticReport.concerns" :key="i">{{ c }}</li>
                </ul>
              </div>
              <div v-if="run.criticReport.suggestion" class="si-run-block">
                <div class="si-run-kv__label">{{ t('selfImprovementPage.criticSuggestion') }}</div>
                <div class="si-run-block__text">{{ run.criticReport.suggestion }}</div>
              </div>
            </template>
            <div v-else class="overview-section-caption">{{ t('selfImprovementPage.criticEmpty') }}</div>
          </template>
        </q-tab-panel>

        <!-- 验证：沙盒 Gate 结果 -->
        <q-tab-panel name="gates" class="q-pa-md">
          <template v-if="run">
            <div v-if="!run.verificationReport.length" class="overview-section-caption">
              {{ t('selfImprovementPage.gatesEmpty') }}
            </div>
            <q-list v-else separator>
              <q-item v-for="gate in run.verificationReport" :key="gate.gate">
                <q-item-section avatar>
                  <q-icon
                    :name="siGateIcon(gate.passed, gate.skipped)"
                    :color="siGateColor(gate.passed, gate.skipped)"
                    size="sm"
                  />
                </q-item-section>
                <q-item-section>
                  <q-item-label>{{ siGateLabel(t, gate.gate) }}</q-item-label>
                  <q-item-label v-if="gate.skipped" caption>
                    {{ t('selfImprovementPage.gateSkipped') }}
                  </q-item-label>
                  <template v-if="gate.output">
                    <div
                      class="si-run-gate-output"
                      :class="{ 'si-run-gate-output--clamped': !expandedGates[gate.gate] }"
                    >
                      {{ gate.output }}
                    </div>
                    <div class="si-run-gate-toggle">
                      <q-btn
                        flat
                        dense
                        no-caps
                        size="xs"
                        color="primary"
                        :icon="expandedGates[gate.gate] ? 'expand_less' : 'expand_more'"
                        :label="expandedGates[gate.gate] ? t('ops.si.collapseLog') : t('ops.si.expandLog')"
                        @click="toggleGateOutput(gate.gate)"
                      />
                    </div>
                  </template>
                </q-item-section>
                <q-item-section side>
                  <q-item-label v-if="!gate.skipped" caption class="op-num">{{ gate.durationMs }}ms</q-item-label>
                </q-item-section>
              </q-item>
            </q-list>
          </template>
        </q-tab-panel>

        <!-- Diff -->
        <q-tab-panel name="diff" class="q-pa-none">
          <div v-if="!run?.diff" class="overview-section-caption q-pa-md">
            {{ t('selfImprovementPage.diffEmpty') }}
          </div>
          <template v-else>
            <div class="si-run-diff-bar">
              <span class="op-num si-run-diff-bar__stats">
                <span>{{ t('selfImprovementPage.diffFilesCount', { files: run.diffStats.files }) }}</span>
                <span class="si-diff-add">+{{ run.diffStats.additions }}</span>
                <span class="si-diff-del">-{{ run.diffStats.deletions }}</span>
              </span>
              <q-btn
                flat
                dense
                no-caps
                size="sm"
                icon="content_copy"
                color="primary"
                :label="t('selfImprovementPage.copyDiff')"
                @click="emit('copy-diff', run.diff)"
              />
            </div>
            <pre class="si-run-diff"><code
              v-for="(line, i) in diffLines"
              :key="i"
              class="si-run-diff__line"
              :class="line.kind"
            >{{ line.text }}
</code></pre>
          </template>
        </q-tab-panel>
      </q-tab-panels>
    </div>

    <!-- 治理操作（按状态机可用性渲染） -->
    <div v-if="run && hasActions" class="si-run-drawer__actions">
      <!-- 在途介入指令（ControlRun）：流水线在阶段边界异步消费 -->
      <template v-if="canControl(run.status)">
        <q-btn
          outline
          no-caps
          color="primary"
          icon="pause"
          :label="t('selfImprovementPage.controlPause')"
          :loading="actionRunning === 'control:pause'"
          :disable="Boolean(actionRunning)"
          @click="emit('control', run, 'pause')"
        />
        <q-btn
          outline
          no-caps
          color="warning"
          icon="skip_next"
          :label="t('selfImprovementPage.controlSkipRetry')"
          :loading="actionRunning === 'control:skip_retry'"
          :disable="Boolean(actionRunning)"
          @click="emit('control', run, 'skip_retry')"
        />
        <q-btn
          outline
          no-caps
          color="negative"
          icon="stop_circle"
          :label="t('selfImprovementPage.controlRollback')"
          :loading="actionRunning === 'control:rollback'"
          :disable="Boolean(actionRunning)"
          @click="emit('control', run, 'rollback')"
        />
      </template>
      <q-btn
        v-if="canProceedToPatch(run.status)"
        color="primary"
        unelevated
        no-caps
        icon="build_circle"
        :label="t('selfImprovementPage.actionProceedPatch')"
        :loading="actionRunning === 'proceed_patch'"
        :disable="Boolean(actionRunning)"
        @click="emit('proceed-patch', run)"
      />
      <q-btn
        v-if="canConfirmDeployed(run.status)"
        color="positive"
        unelevated
        no-caps
        icon="rocket_launch"
        :label="t('selfImprovementPage.actionConfirmDeployed')"
        :loading="actionRunning === 'confirm_deployed'"
        :disable="Boolean(actionRunning)"
        @click="emit('confirm-deployed', run)"
      />
      <q-btn
        v-if="canApprove(run.status)"
        color="positive"
        unelevated
        no-caps
        icon="check"
        :label="t('selfImprovementPage.actionApprove')"
        :loading="actionRunning === 'approve'"
        :disable="Boolean(actionRunning)"
        @click="emit('approve', run)"
      />
      <q-btn
        v-if="canReject(run.status)"
        color="negative"
        outline
        no-caps
        icon="close"
        :label="t('selfImprovementPage.actionReject')"
        :loading="actionRunning === 'reject'"
        :disable="Boolean(actionRunning)"
        @click="emit('reject', run)"
      />
      <q-btn
        v-if="canRollback(run.status)"
        color="warning"
        outline
        no-caps
        icon="undo"
        :label="t('selfImprovementPage.actionRollback')"
        :loading="actionRunning === 'rollback'"
        :disable="Boolean(actionRunning)"
        @click="emit('rollback', run)"
      />
      <q-btn
        v-if="canClose(run.status)"
        color="primary"
        unelevated
        no-caps
        icon="task_alt"
        :label="t('selfImprovementPage.actionClose')"
        :loading="actionRunning === 'close'"
        :disable="Boolean(actionRunning)"
        @click="emit('close', run)"
      />
    </div>
  </q-drawer>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import type { SIControlCommand, SIRunDetail } from '../../features/self-improvement/types';
import {
  canApprove,
  canClose,
  canConfirmDeployed,
  canControl,
  canProceedToPatch,
  canReject,
  canRollback,
  formatSITime,
  siChannelLabel,
  siGateColor,
  siGateIcon,
  siGateLabel,
  siImpactLabel,
  siIsCodeBranchKind,
  siKindLabel,
  siLifecycleSteps,
  siRecommendedActionLabel,
  siRiskColor,
  siRiskLabel,
  siRuleHitHint,
  siRuleHitLabel,
  siStatusColor,
  siStatusLabel,
  siTriageCategoryColor,
  siTriageCategoryLabel,
  siTriggerColor,
  siTriggerLabel,
} from './selfImprovementUi';

// RunDetailDrawer（73-self-iteration-v3 design §八）：run 详情抽屉 —
// 概览/诊断/验证/Diff 四 Tab + 治理操作（approve/reject/rollback/close）。
// 纯展示组件：数据经 props 注入，操作经 emits 上抛给 Page composable。

const props = defineProps<{
  open: boolean;
  run: SIRunDetail | null;
  loading: boolean;
  actionRunning: string;
}>();

const emit = defineEmits<{
  'update:open': [value: boolean];
  approve: [run: SIRunDetail];
  reject: [run: SIRunDetail];
  rollback: [run: SIRunDetail];
  close: [run: SIRunDetail];
  control: [run: SIRunDetail, command: SIControlCommand];
  'confirm-deployed': [run: SIRunDetail];
  'proceed-patch': [run: SIRunDetail];
  refresh: [];
  'copy-diff': [diff: string];
}>();

const { t } = useI18n();

const tab = ref('overview');
const expandedGates = ref<Record<string, boolean>>({});
const viewportWidth = ref(typeof window !== 'undefined' ? window.innerWidth : 1280);
const drawerWidth = computed(() => Math.min(720, Math.max(320, viewportWidth.value)));

function handleResize() {
  viewportWidth.value = window.innerWidth;
}

function handleKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape' && props.open && !props.actionRunning) {
    emit('update:open', false);
  }
}

onMounted(() => {
  if (typeof window !== 'undefined') {
    window.addEventListener('resize', handleResize, { passive: true });
    window.addEventListener('keydown', handleKeydown);
  }
});

onBeforeUnmount(() => {
  if (typeof window !== 'undefined') {
    window.removeEventListener('resize', handleResize);
    window.removeEventListener('keydown', handleKeydown);
  }
});

watch(
  () => props.run?.id,
  () => {
    tab.value = 'overview';
    expandedGates.value = {};
  },
);

function toggleGateOutput(gate: string) {
  expandedGates.value = {
    ...expandedGates.value,
    [gate]: !expandedGates.value[gate],
  };
}

const hasActions = computed(() => {
  const s = props.run?.status ?? '';
  return (
    canApprove(s) ||
    canReject(s) ||
    canRollback(s) ||
    canClose(s) ||
    canControl(s) ||
    canConfirmDeployed(s) ||
    canProceedToPatch(s)
  );
});

const lifecycleSteps = computed(() => siLifecycleSteps(t, props.run?.status ?? '', props.run?.closedReason ?? ''));

const landingHint = computed(() => {
  const r = props.run;
  if (!r || !r.patchKind) return '';
  if (
    r.status !== 'awaiting_governance' &&
    r.status !== 'applied' &&
    r.status !== 'branch_ready' &&
    r.status !== 'observing'
  ) {
    return '';
  }
  return siIsCodeBranchKind(r.patchKind)
    ? t('selfImprovementPage.landingHintBranch')
    : t('selfImprovementPage.landingHintTree');
});

type DiffLine = { text: string; kind: string };

const diffLines = computed<DiffLine[]>(() => {
  const diff = props.run?.diff ?? '';
  if (!diff) return [];
  return diff.split('\n').map((text) => {
    let kind = 'si-run-diff__line--ctx';
    if (text.startsWith('+++') || text.startsWith('---')) kind = 'si-run-diff__line--meta';
    else if (text.startsWith('@@')) kind = 'si-run-diff__line--hunk';
    else if (text.startsWith('diff ') || text.startsWith('index ')) kind = 'si-run-diff__line--meta';
    else if (text.startsWith('+')) kind = 'si-run-diff__line--add';
    else if (text.startsWith('-')) kind = 'si-run-diff__line--del';
    return { text, kind };
  });
});
</script>

<style scoped lang="sass">
.si-run-drawer
  display: flex
  flex-direction: column

.si-run-drawer__head
  display: flex
  align-items: center
  justify-content: space-between
  padding: var(--nt-space-4) var(--nt-space-4) var(--nt-space-2)

.si-run-drawer__head-info
  min-width: 0

.si-run-drawer__head-actions
  display: inline-flex
  align-items: center
  gap: var(--nt-space-1)
  flex-shrink: 0

.si-lifecycle
  display: grid
  grid-template-columns: repeat(7, minmax(0, 1fr))
  gap: var(--nt-space-1)
  margin: 0 0 var(--nt-space-4)
  padding: var(--nt-space-2)
  list-style: none
  background: var(--nt-tile-bg, var(--nt-data-raised))
  border: 1px solid var(--nt-border-0)
  border-radius: var(--nt-radius-m)

  @media (max-width: 520px)
    grid-template-columns: repeat(4, minmax(0, 1fr))

.si-lifecycle__step
  display: flex
  flex-direction: column
  align-items: center
  gap: var(--nt-space-1)
  min-width: 0
  text-align: center

.si-lifecycle__dot
  display: grid
  place-items: center
  width: 20px
  height: 20px
  border-radius: var(--nt-radius-pill)
  border: 1px solid var(--nt-border-1)
  background: var(--nt-data-inset)
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)

.si-lifecycle__label
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)
  line-height: 1.25
  white-space: nowrap

.si-lifecycle__step--done
  .si-lifecycle__dot
    border-color: color-mix(in srgb, var(--nt-success) 50%, transparent)
    background: color-mix(in srgb, var(--nt-success) 14%, transparent)
    color: var(--nt-success)

  .si-lifecycle__label
    color: var(--nt-text-2)

.si-lifecycle__step--active
  .si-lifecycle__dot
    border-color: var(--nt-accent-border)
    background: var(--nt-accent-soft)
    color: var(--nt-accent)
    font-weight: 600

  .si-lifecycle__label
    color: var(--nt-accent)
    font-weight: 600

.si-lifecycle__step--error
  .si-lifecycle__dot
    border-color: color-mix(in srgb, var(--nt-danger) 55%, transparent)
    background: color-mix(in srgb, var(--nt-danger) 16%, transparent)
    color: var(--nt-danger)
    font-weight: 600

  .si-lifecycle__label
    color: var(--nt-danger)
    font-weight: 600

.si-landing-hint
  display: flex
  align-items: flex-start
  gap: var(--nt-space-2)
  padding: var(--nt-space-2) var(--nt-space-3)
  border-radius: var(--nt-radius-m)
  background: color-mix(in srgb, var(--nt-accent) 8%, transparent)
  border: 1px solid color-mix(in srgb, var(--nt-accent) 28%, transparent)
  color: var(--nt-text-1)
  font-size: var(--nt-fs-caption)
  line-height: 1.5

  .q-icon
    flex-shrink: 0
    margin-top: 2px
    color: var(--nt-accent)

.si-run-diff-bar
  display: flex
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-2)
  padding: var(--nt-space-2) var(--nt-space-4)
  border-bottom: 1px solid var(--nt-border-1)
  background: var(--nt-tile-bg, var(--nt-data-raised))

.si-run-diff-bar__stats
  display: inline-flex
  align-items: center
  gap: var(--nt-space-2)
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)

.si-diff-add
  color: var(--nt-success)
  font-weight: 600

.si-diff-del
  color: var(--nt-danger)
  font-weight: 600

.si-evidence-card
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)
  padding: var(--nt-space-3)
  border-radius: var(--nt-radius-m)
  background: var(--nt-tile-bg, var(--nt-data-raised))
  border: 1px solid var(--nt-border-0)

.si-evidence-card__meta
  display: flex
  flex-wrap: wrap
  gap: var(--nt-space-2)
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)

.si-evidence-sample
  padding-top: var(--nt-space-2)
  border-top: 1px solid var(--nt-border-0)

.si-evidence-sample__head
  color: var(--nt-accent)
  font-size: var(--nt-fs-micro)
  margin-bottom: 2px

.si-evidence-sample__msg
  color: var(--nt-text-1)
  font-size: var(--nt-fs-caption)
  line-height: 1.5
  word-break: break-word

.si-run-drawer__title
  font-weight: 600
  font-size: var(--nt-fs-title)
  color: var(--nt-text-0)

.si-run-drawer__subtitle
  font-size: var(--nt-fs-caption)
  color: var(--nt-text-3)

.si-run-drawer__meta
  display: flex
  flex-wrap: wrap
  gap: var(--nt-space-2)
  padding: 0 var(--nt-space-4) var(--nt-space-2)

.si-run-drawer__body
  flex: 1
  overflow-y: auto
  position: relative

.si-run-drawer__actions
  display: flex
  flex-wrap: wrap
  gap: var(--nt-space-3)
  padding: var(--nt-space-3) var(--nt-space-4)
  border-top: 1px solid var(--nt-glass-border)

.si-run-kv
  display: grid
  grid-template-columns: repeat(2, minmax(0, 1fr))
  gap: var(--nt-space-3) var(--nt-space-4)

.si-run-kv__item--wide
  grid-column: 1 / -1

.si-run-kv__label
  font-size: var(--nt-fs-micro)
  color: var(--nt-text-3)
  margin-bottom: calc(var(--nt-space-1) / 2)

.si-run-kv__value
  font-size: var(--nt-fs-body)
  color: var(--nt-text-1)
  word-break: break-all

.si-run-block
  margin-bottom: var(--nt-space-3)

.si-run-block__text
  font-size: var(--nt-fs-body)
  color: var(--nt-text-1)
  white-space: pre-wrap
  word-break: break-word

.si-run-files
  display: flex
  flex-direction: column
  gap: var(--nt-space-1)

.si-run-file
  font-family: var(--nt-font-mono)
  font-size: var(--nt-fs-caption)
  color: var(--nt-accent)
  word-break: break-all

.si-run-concerns
  margin: 0
  padding-left: var(--nt-space-4)
  font-size: var(--nt-fs-body)
  color: var(--nt-text-1)

.si-run-gate-output
  margin-top: var(--nt-space-1)
  padding: var(--nt-space-2)
  border-radius: var(--nt-radius-s)
  background: var(--nt-data-inset)
  border: 1px solid var(--nt-border-1)
  color: var(--nt-text-2)
  font-family: var(--nt-font-mono)
  font-size: var(--nt-fs-caption)
  line-height: 1.5
  white-space: pre-wrap
  word-break: break-word

.si-run-gate-output--clamped
  display: -webkit-box
  -webkit-line-clamp: 3
  -webkit-box-orient: vertical
  overflow: hidden

.si-run-gate-toggle
  margin-top: var(--nt-space-1)

.si-run-diff
  margin: 0
  padding: var(--nt-space-3) 0
  font-family: var(--nt-font-mono)
  font-size: var(--nt-fs-caption)
  line-height: 1.5
  overflow-x: auto

.si-run-diff__line
  display: block
  padding: 0 var(--nt-space-4)
  white-space: pre
  color: var(--nt-text-1)

.si-run-diff__line--add
  background: color-mix(in srgb, var(--nt-success) 14%, transparent)
  color: var(--nt-success)

.si-run-diff__line--del
  background: color-mix(in srgb, var(--nt-danger) 14%, transparent)
  color: var(--nt-danger)

.si-run-diff__line--hunk
  color: var(--nt-accent)
  font-weight: 600

.si-run-diff__line--meta
  color: var(--nt-text-3)
</style>
