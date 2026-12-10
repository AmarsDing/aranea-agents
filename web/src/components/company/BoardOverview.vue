<template>
  <aside class="kb-overview" :aria-label="t('company.overview.summary')">
    <!-- 1. 普通用户视角：我的待办、待拍板审批、优先级与截止日期 -->
    <AppGlassPanel
      :title="t('company.command.userView')"
      :heading-id="`${headingId}-you`"
      icon="assignment_ind"
      tone="accent"
      :focused="perspective === 'personal'"
      class="kb-overview__panel"
    >
      <template #actions>
        <router-link
          class="ui-orb-btn ui-orb-btn--xs"
          :to="{ name: 'workbench' }"
          :aria-label="t('menu.cockpit')"
        >
          <AppIcon name="open_in_new" :size="14" />
          <q-tooltip>{{ t('menu.cockpit') }}</q-tooltip>
        </router-link>
      </template>

      <div class="kb-personal-counters">
        <button type="button" class="kb-counter-pill ui-tile ui-tile--interactive" @click="emit('queue', 'waiting', $event)">
          <span>{{ t('company.loop.waiting') }}</span>
          <strong class="kb-mono kb-text--warn">{{ queueValue('waiting') }}</strong>
        </button>
        <button type="button" class="kb-counter-pill ui-tile ui-tile--interactive" @click="emit('queue', 'review', $event)">
          <span>{{ t('company.loop.review') }}</span>
          <strong class="kb-mono kb-text--accent">{{ queueValue('review') }}</strong>
        </button>
        <router-link class="kb-counter-pill ui-tile ui-tile--interactive" :to="{ name: 'tasks' }">
          <span>{{ t('company.command.personalTodoCount') }}</span>
          <strong class="kb-mono">{{ personalTodoTotal }}</strong>
        </router-link>
      </div>

      <div class="kb-personal-next">
        <component
          :is="item.to ? 'router-link' : 'button'"
          v-for="item in topPersonalActions"
          :key="item.id"
          :to="item.to"
          :type="item.to ? undefined : 'button'"
          class="kb-inbox-pick ui-tile ui-tile--interactive"
          :data-todo="item.rawId"
          @click="!item.to && item.lane && emit('item', item.lane, item.rawId, $event)"
        >
          <span class="kb-prio-tag" :class="`kb-prio-tag--${item.priority}`">
            {{
              item.overdue
                ? t('company.command.overdueTag')
                : item.priority === 'urgent'
                  ? t('company.command.priorityUrgent')
                  : item.priority === 'high'
                    ? t('company.command.priorityHigh')
                    : t('company.command.priorityNormal')
            }}
          </span>
          <span class="kb-inbox-pick__main">
            <strong :title="item.title">{{ item.title }}</strong>
            <small>
              {{ formatPersonalSub(item) }}
              <template v-if="item.dueAt"> · <span class="kb-mono">{{ shortTime(item.dueAt, now) }}</span></template>
            </small>
          </span>
          <q-icon name="chevron_right" size="16px" />
        </component>
        <p v-if="treeStatus === 'ok' && !topPersonalActions.length" class="kb-overview__state">
          {{ t('company.attention.empty') }}
        </p>
      </div>
    </AppGlassPanel>

    <!-- 2. 项目负责人 & 管理者双模面板：排期偏差阻塞 ↔ 部门工作负载 -->
    <AppGlassPanel
      :title="opsTab === 'project' ? t('company.command.projectView') : t('company.command.managerView')"
      :heading-id="`${headingId}-ops`"
      :icon="opsTab === 'project' ? 'view_timeline' : 'groups'"
      :tone="opsTab === 'project' ? 'success' : 'run'"
      :focused="perspective === 'project' || perspective === 'manager'"
      class="kb-overview__panel"
    >
      <template #actions>
        <div class="ui-seg ui-seg--sm" role="tablist">
          <button
            type="button"
            role="tab"
            :aria-selected="opsTab === 'project'"
            :class="{ 'is-active': opsTab === 'project' }"
            @click="opsTab = 'project'"
          >
            {{ t('company.command.quickProjects') }}
          </button>
          <button
            type="button"
            role="tab"
            :aria-selected="opsTab === 'manager'"
            :class="{ 'is-active': opsTab === 'manager' }"
            @click="opsTab = 'manager'"
          >
            {{ t('company.fact.depts') }}
          </button>
        </div>
      </template>

      <template v-if="opsTab === 'project'">
        <div v-if="focusProjects.length" class="kb-ops-list">
          <router-link
            v-for="project in focusProjects"
            :key="project.id"
            class="kb-ops-row ui-tile ui-tile--interactive"
            :to="{ name: 'projects', query: { project: project.id } }"
          >
            <span class="kb-ops-row__main">
              <strong :title="project.name">{{ project.name }}</strong>
              <small>
                {{ project.company_name || t('company.overview.unassignedCompany') }} ·
                <span class="kb-mono">{{ project.effective_progress_pct }}%</span>
                <template v-if="project.milestone_total > 0">
                  · {{ t('company.command.milestonesCompleted') }}
                  <span class="kb-mono">{{ project.milestone_done }}/{{ project.milestone_total }}</span>
                </template>
              </small>
            </span>
            <span class="kb-var-badge kb-mono" :class="`kb-var-badge--${varianceTone(project)}`">
              {{ varianceText(project) }}
            </span>
          </router-link>
        </div>
        <p v-else class="kb-overview__state">{{ t('company.command.noBlockedProjects') }}</p>
      </template>

      <template v-else>
        <div v-if="topDepartments.length" class="kb-ops-list">
          <button
            v-for="dept in topDepartments"
            :key="`${dept.companyId}:${dept.deptId}`"
            type="button"
            class="kb-ops-row ui-tile ui-tile--interactive"
            @click="emit('selectNode', `dept:${dept.companyId}:${dept.deptId}`)"
          >
            <span class="kb-ops-row__main">
              <strong :title="`${dept.companyName} · ${dept.deptName}`">{{ dept.deptName }}</strong>
              <small>
                {{ dept.companyName }} ·
                {{ t('company.command.deptLoadMeta', { work: dept.inFlight, wait: dept.waiting }) }}
              </small>
            </span>
            <span class="kb-ops-row__right">
              <span class="kb-var-badge" :class="`kb-var-badge--${deptLoadTone(dept.loadLevel)}`">
                {{ t(`company.command.dept${capitalize(dept.loadLevel)}`) }}
              </span>
              <small class="kb-mono">{{ dept.activeToday }}/{{ dept.agentCount }}</small>
            </span>
          </button>
        </div>
        <p v-else class="kb-overview__state">{{ t('company.command.noDepts') }}</p>
      </template>
    </AppGlassPanel>

    <!-- 3. 风险预警中心（真实项目风险 + 卡住交办 + 失败 Agent + 预算/调用异常） -->
    <AppGlassPanel
      :title="t('company.command.riskView')"
      :heading-id="`${headingId}-risk`"
      icon="warning_amber"
      tone="warn"
      class="kb-overview__panel"
    >
      <template #actions>
        <button
          type="button"
          class="ui-pill ui-pill--xs ui-pill--danger kb-mono"
          :aria-label="t('company.overview.openRisks')"
          @click="emit('risks', $event)"
        >
          {{ riskValue }}
        </button>
      </template>

      <div v-if="riskItems.length" class="kb-overview__risk-list">
        <component
          :is="item.to ? 'router-link' : 'button'"
          v-for="item in riskItems"
          :key="item.id"
          :to="item.to"
          :type="item.to ? undefined : 'button'"
          class="kb-overview__line kb-overview__risk-row"
          :class="`kb-tone--${item.tone}`"
          @click="onRiskRowClick(item, $event)"
        >
          <q-icon name="circle" size="8px" :class="`kb-tone--${item.tone}`" />
          <span :title="item.title">{{ item.title }}</span>
          <q-icon name="chevron_right" size="16px" />
        </component>
      </div>
      <p v-else class="kb-overview__state" role="status">
        {{ t('company.command.noRisks') }}
      </p>
    </AppGlassPanel>

    <!-- 4. AI 系统视角：智能遥测与诊断分析建议 -->
    <AppGlassPanel
      :title="t('company.command.aiView')"
      :heading-id="`${headingId}-ai`"
      icon="auto_awesome"
      tone="ai"
      :focused="perspective === 'ai'"
      class="kb-overview__panel"
    >
      <template #actions>
        <router-link
          class="ui-orb-btn ui-orb-btn--xs"
          :to="{ name: 'usage-events' }"
          :aria-label="t('company.overview.openUsage')"
        >
          <AppIcon name="open_in_new" :size="14" />
          <q-tooltip>{{ t('company.overview.openUsage') }}</q-tooltip>
        </router-link>
      </template>

      <p v-if="telemetryStatus === 'error'" class="kb-overview__state kb-overview__state--error" role="alert">
        {{ t(telemetry ? 'company.overview.previousUsage' : 'company.overview.usageUnavailable') }}
      </p>

      <dl class="kb-overview__ai-metrics">
        <div
          v-for="metric in aiMetrics.slice(0, 4)"
          :key="metric.label"
          :title="metric.note || (metric.value === '—' ? t('company.overview.missing') : undefined)"
        >
          <dt>{{ metric.label }}</dt>
          <dd class="kb-mono">{{ metric.value }}</dd>
        </div>
      </dl>

      <div v-if="tokenTrendPoints.length > 1" class="kb-ai-spark" aria-hidden="true">
        <OverviewSparkline :points="tokenTrendPoints" :scale-max="tokenTrendMax" smooth />
      </div>

      <div class="kb-ai-insights">
        <component
          :is="tip.to ? 'router-link' : 'button'"
          v-for="tip in aiInsights"
          :key="tip.id"
          :to="tip.to"
          :type="tip.to ? undefined : 'button'"
          class="kb-overview__recommendation"
          :class="`kb-tone--${tip.tone}`"
          @click="onInsightClick(tip, $event)"
        >
          <q-icon :name="tip.icon" size="16px" />
          <span>{{ tip.title }}</span>
          <q-icon v-if="tip.to || tip.lane || tip.nodeSelector" name="chevron_right" size="16px" />
        </component>
      </div>

      <details class="kb-ai-detail">
        <summary>{{ t('company.command.aiDetail') }}</summary>
        <dl class="kb-overview__ai-metrics">
          <div v-for="metric in aiMetrics.slice(4)" :key="metric.label" :title="metric.note">
            <dt>{{ metric.label }}</dt>
            <dd class="kb-mono">{{ metric.value }}</dd>
          </div>
        </dl>
      </details>
    </AppGlassPanel>
  </aside>
</template>

<script setup lang="ts">
import { computed, ref, useId, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import type { RouteLocationRaw } from 'vue-router';
import AppGlassPanel from '../common/AppGlassPanel.vue';
import AppIcon from '../common/AppIcon.vue';
import OverviewSparkline from '../overview/OverviewSparkline.vue';
import type {
  AiDiagnosticInsight,
  CommandPerspective,
  CommandSignal,
  DeptWorkloadSummary,
  PersonalActionRow,
  ProjectVarianceRow,
} from '../../features/company/commandFacts';
import { isIncompleteLane, money, shortTime, type Board, type PartialSource } from '../../features/company/tree';
import type { TreeStatus } from '../../features/company/useCompanyTree';
import { formatCompactCount, formatLatencyMs } from '../../features/usage/moneyFormat';
import type { ModelUsageOverview } from '../../features/usage/types';
import type { AttentionItem, Lane } from './BoardAttention.vue';

const props = defineProps<{
  perspective: CommandPerspective;
  board: Board;
  treeStatus: TreeStatus;
  partial: readonly PartialSource[];
  now: Date;
  waitingCount: number;
  reviewCount: number;
  personalTodoTotal: number;
  personalActions: readonly PersonalActionRow[];
  stuck: readonly AttentionItem[];
  riskValue: string | number;
  projects: readonly ProjectVarianceRow[];
  deptWorkloads: readonly DeptWorkloadSummary[];
  signals: readonly CommandSignal[];
  telemetry?: ModelUsageOverview;
  telemetryStatus: TreeStatus;
}>();

const emit = defineEmits<{
  risks: [event: Event];
  queue: [lane: Lane, event: Event];
  item: [lane: Lane, id: string, event: Event];
  selectNode: [selector: string];
  assignFollowup: [seedTitle: string];
}>();

const { t, locale } = useI18n();
const headingId = useId();
const opsTab = ref<'project' | 'manager'>('project');

watch(
  () => props.perspective,
  (next) => {
    if (next === 'manager') opsTab.value = 'manager';
    else if (next === 'project') opsTab.value = 'project';
  },
  { immediate: true },
);

const countWithCoverage = (count: number, partial: boolean) => (partial ? (count ? `${count}+` : '—') : count);
function queueValue(lane: 'waiting' | 'review') {
  if (props.treeStatus !== 'ok') return '—';
  return countWithCoverage(
    lane === 'waiting' ? props.waitingCount : props.reviewCount,
    isIncompleteLane(lane, props.partial),
  );
}

const topPersonalActions = computed(() =>
  props.personalActions.slice(0, props.perspective === 'personal' ? 5 : 3),
);

function formatPersonalSub(item: PersonalActionRow): string {
  if (item.kind === 'todo') {
    return t(item.subtitle === 'doing' ? 'company.command.todoDoing' : 'company.command.todoOpen');
  }
  return item.subtitle;
}

const focusProjects = computed(() => {
  const active = props.projects.filter((p) => p.stage !== 'completed');
  return [...active]
    .sort((a, b) => {
      if (a.is_blocked !== b.is_blocked) return a.is_blocked ? -1 : 1;
      return (a.deviation_pct ?? 999) - (b.deviation_pct ?? 999);
    })
    .slice(0, 4);
});

function varianceTone(p: ProjectVarianceRow): 'danger' | 'warn' | 'success' {
  if (p.effective_health === 'delayed' || p.overdue_days > 0) return 'danger';
  if (p.effective_health === 'at_risk' || (p.deviation_pct !== null && p.deviation_pct <= -15)) return 'warn';
  return 'success';
}

function varianceText(p: ProjectVarianceRow): string {
  if (p.overdue_days > 0) return t('company.command.overdueDays', { n: p.overdue_days });
  if (p.deviation_pct !== null && p.deviation_pct < 0) {
    return t('company.command.deviationLag', { n: Math.abs(p.deviation_pct) });
  }
  if (p.deviation_pct !== null && p.deviation_pct > 5) {
    return t('company.command.deviationAhead', { n: p.deviation_pct });
  }
  return t(`projects.health.${p.effective_health}`);
}

const topDepartments = computed(() => props.deptWorkloads.slice(0, 4));
function deptLoadTone(level: DeptWorkloadSummary['loadLevel']): 'danger' | 'warn' | 'success' | 'muted' {
  if (level === 'blocked') return 'danger';
  if (level === 'busy') return 'warn';
  if (level === 'normal') return 'success';
  return 'muted';
}
const capitalize = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

type RiskRow = {
  id: string;
  title: string;
  tone: 'danger' | 'warn';
  taskId?: string;
  nodeSelector?: string;
  to?: RouteLocationRaw;
};

const riskItems = computed<RiskRow[]>(() => {
  const stuckRows: RiskRow[] = props.stuck.map((item) => ({
    id: `stuck:${item.id}`,
    title: item.title,
    tone: 'danger',
    taskId: item.id,
  }));
  const sigRows: RiskRow[] = props.signals.map((sig) => ({
    id: sig.id,
    title: sig.title,
    tone: sig.level === 'red' ? 'danger' : 'warn',
    nodeSelector: sig.nodeSelector,
    to: sig.to,
  }));
  return [...stuckRows, ...sigRows]
    .sort((a, b) => Number(b.tone === 'danger') - Number(a.tone === 'danger'))
    .slice(0, 3);
});

function onRiskRowClick(item: RiskRow, event: Event) {
  if (item.to) return;
  if (item.taskId) emit('item', 'stuck', item.taskId, event);
  else if (item.nodeSelector) emit('selectNode', item.nodeSelector);
}

const tokenTrendPoints = computed(() => (props.telemetry?.trends ?? []).map((pt) => pt.total_tokens));
const tokenTrendMax = computed(() => Math.max(1, ...tokenTrendPoints.value));

const aiMetrics = computed(() => {
  const usage = props.telemetry?.today;
  const month = props.telemetry?.month;
  const active =
    props.treeStatus === 'ok'
      ? `${formatCompactCount(props.board.me.activeToday)}/${formatCompactCount(props.board.me.agentCount)}`
      : '—';
  const percent = new Intl.NumberFormat(locale.value, { style: 'percent', maximumFractionDigits: 1 });
  return [
    { label: t('company.overview.tokens'), value: usage ? formatCompactCount(usage.total_tokens) : '—' },
    { label: t('company.overview.spend'), value: usage ? money(usage.total_cost_micro_usd) : '—' },
    {
      label: t('company.overview.modelSuccess'),
      value: usage?.call_count ? percent.format(usage.success_rate) : '—',
      note: usage && !usage.call_count ? t('company.overview.noCalls') : undefined,
    },
    {
      label: t('company.overview.latency'),
      value: usage?.call_count && usage.avg_latency_ms > 0 ? formatLatencyMs(usage.avg_latency_ms) : '—',
    },
    { label: t('company.overview.agentActivity'), value: active, note: t('company.activeLabel') },
    { label: t('company.overview.modelCalls'), value: usage ? formatCompactCount(usage.call_count) : '—' },
    { label: t('company.command.monthTokens'), value: month ? formatCompactCount(month.total_tokens) : '—' },
    {
      label: t('company.command.cacheHit'),
      value: usage?.call_count && usage.cache_hit_rate != null ? percent.format(usage.cache_hit_rate) : '—',
    },
  ];
});

const aiInsights = computed<AiDiagnosticInsight[]>(() => {
  const tips: AiDiagnosticInsight[] = [];
  const failedCalls = props.telemetry?.today.failed_count ?? 0;
  const flaggedModels = props.telemetry?.inefficient_models?.length ?? 0;
  const stuckCount = props.stuck.length;
  const blockedProjects = props.projects.filter((p) => p.is_blocked).length;
  const failedAgents = props.board.companies.reduce((n, co) => n + co.failed, 0);
  const unreadGm = props.board.companies.filter((co) => co.gm?.lastReport && !co.gm.lastReport.acked);

  if (failedCalls > 0) {
    tips.push({
      id: 'call-fail',
      tone: 'danger',
      icon: 'error_outline',
      title: t('company.overview.reviewFailures', { n: failedCalls }),
      to: { name: 'usage-events', query: { status: 'failed', range: 'today' } },
    });
  }
  if (stuckCount > 0) {
    tips.push({
      id: 'stuck-work',
      tone: 'danger',
      icon: 'pause_circle_outline',
      title: t('company.command.aiInsights.stuckWork', { n: stuckCount }),
      lane: 'stuck',
    });
  }
  if (failedAgents > 0) {
    const firstCo = props.board.companies.find((c) => c.failed > 0);
    tips.push({
      id: 'failed-agents',
      tone: 'warn',
      icon: 'smart_toy',
      title: t('company.command.aiInsights.failedAgents', { n: failedAgents }),
      nodeSelector: firstCo ? `co:${firstCo.id}` : undefined,
    });
  }
  if (flaggedModels > 0) {
    tips.push({
      id: 'inefficient-models',
      tone: 'warn',
      icon: 'speed',
      title: t('company.overview.reviewModels', { n: flaggedModels }),
      to: { name: 'usage-events', query: { tab: 'models', range: 'today' } },
    });
  }
  if (blockedProjects > 0) {
    tips.push({
      id: 'blocked-projects',
      tone: 'ai',
      icon: 'lightbulb_outline',
      title: t('company.command.aiInsights.delayedProjects', { n: blockedProjects }),
    });
  }
  if (unreadGm.length > 0) {
    tips.push({
      id: 'unread-gm',
      tone: 'accent',
      icon: 'radar',
      title: t('company.command.aiInsights.unreadGm', { n: unreadGm.length }),
      nodeSelector: `co:${unreadGm[0]!.id}`,
    });
  }
  if (!tips.length) {
    tips.push({
      id: 'all-healthy',
      tone: 'success',
      icon: 'verified',
      title: t('company.command.aiInsights.healthy'),
    });
  }
  return tips.slice(0, 3);
});

function onInsightClick(tip: AiDiagnosticInsight, event: Event) {
  if (tip.to) return;
  if (tip.lane) emit('queue', tip.lane, event);
  else if (tip.nodeSelector) emit('selectNode', tip.nodeSelector);
  else if (tip.id === 'blocked-projects') emit('assignFollowup', tip.title);
}
</script>
