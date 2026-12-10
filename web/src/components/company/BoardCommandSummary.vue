<template>
  <div class="kb-command-summary">
    <!-- 单行磨砂玻璃胶囊指挥栏（AGENTS.md §6 #19/#20：操作同排右对齐不折行，说明收敛为 18px 感叹号 Tooltip） -->
    <header class="kb-toolbar ui-glass ui-glass--pill">
      <div class="kb-toolbar__brand">
        <span class="ui-medallion ui-medallion--lg ui-tone--accent kb-toolbar__orb" aria-hidden="true">
          <img src="/assets/board-command-core.png" alt="" width="22" height="22" />
        </span>
        <h1 class="kb-toolbar__title">{{ t('company.command.title') }}</h1>
        <AppHintTip :text="t('company.command.titleHint')" />
      </div>

      <div
        class="kb-lens-track ui-seg"
        role="radiogroup"
        :aria-label="t('company.command.perspectiveLabel')"
      >
        <button
          v-for="lens in COMMAND_PERSPECTIVES"
          :key="lens.id"
          type="button"
          role="radio"
          class="kb-lens-pill"
          :class="[`ui-tone--${lens.tone}`, { 'ui-seg__btn--active': perspective === lens.id }]"
          :aria-checked="perspective === lens.id"
          @click="emit('update:perspective', lens.id)"
        >
          <AppIcon :name="lens.icon" :size="15" />
          <span>{{ t(`company.command.perspectives.${lens.id}`) }}</span>
          <q-tooltip :delay="350">{{ t(`company.command.perspectiveHints.${lens.id}`) }}</q-tooltip>
        </button>
      </div>

      <div class="kb-toolbar__actions">
        <button
          type="button"
          class="ui-pill-btn"
          :class="hasRisks ? 'ui-pill-btn--warn' : ''"
          :aria-label="t('company.overview.openRisks')"
          @click="emit('risks', $event)"
        >
          <AppIcon name="warning_amber" :size="15" />
          <span>{{ t('company.command.quickRisks') }}</span>
          <b class="kb-mono">{{ riskValue }}</b>
        </button>

        <button
          type="button"
          class="ui-pill-btn"
          :aria-label="t('company.overview.openProjects')"
          @click="emit('projects', '', $event)"
        >
          <AppIcon name="folder_open" :size="15" />
          <span>{{ t('company.command.quickProjects') }}</span>
          <b class="kb-mono">{{ projectValue(rows.length) }}</b>
        </button>

        <button
          type="button"
          class="ui-pill-btn ui-pill-btn--primary"
          @click="emit('assign')"
        >
          <AppIcon name="send" :size="15" />
          <span>{{ t('company.command.quickAssign') }}</span>
        </button>

        <button
          type="button"
          class="ui-orb-btn ui-orb-btn--sm"
          :disabled="refreshing"
          :aria-label="t('company.overview.refresh')"
          @click="emit('refresh')"
        >
          <AppIcon name="refresh" :size="16" :spin="refreshing" />
          <q-tooltip>{{
            updatedAt ? t('company.overview.updated', { at: updatedAt }) : t('company.overview.refresh')
          }}</q-tooltip>
        </button>
      </div>
    </header>

    <p v-if="projectStatus === 'error'" class="kb-command-error" role="alert">
      {{ t(projects ? 'company.overview.previousProjects' : 'company.overview.projectUnavailable') }}
    </p>

    <!-- 五维经营与 AI 核心指标矩阵（每面板标题栏 34px 水平齐平，圆润徽章图标座，--nt-text-0 主指标 ≤ 1 组） -->
    <div class="kb-bento">
      <!-- 1. 老板视角：经营、成本与预算 -->
      <AppGlassPanel
        :title="t('company.command.execCard')"
        heading-id="kb-exec-heading"
        icon="account_balance"
        tone="accent"
        :hint="t('company.command.execHint')"
        :focused="perspective === 'executive'"
        class="kb-bento__card"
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
        <div class="kb-metric-hero">
          <strong class="kb-command-primary kb-mono">{{ monthSpendLabel }}</strong>
          <span class="kb-metric-sub kb-mono">{{
            quota ? t('company.command.budgetCap', { cap: money(quota.total_cap_micro_usd) }) : t('company.command.budgetUnset')
          }}</span>
        </div>
        <div class="ui-meter" aria-hidden="true">
          <i :style="{ width: `${quota ? quotaRatio : spendActivityRatio}%` }" />
        </div>
        <div class="kb-metric-foot">
          <span>
            {{ t('company.command.todaySpend') }}
            <b class="kb-mono">{{ todaySpendLabel }}</b>
          </span>
          <span class="kb-mono" :class="healthyCompanyCount < board.companies.length ? 'kb-text--warn' : ''">
            {{
              treeReady
                ? t('company.command.healthyCompanies', { ok: healthyCompanyCount, total: board.companies.length })
                : '—'
            }}
          </span>
        </div>
      </AppGlassPanel>

      <!-- 2. 项目负责人视角：项目健康度与排期偏差 -->
      <AppGlassPanel
        :title="t('company.command.health')"
        heading-id="kb-health-heading"
        icon="donut_large"
        tone="success"
        :hint="t('company.command.healthHint')"
        :focused="perspective === 'project'"
        class="kb-bento__card"
      >
        <template #actions>
          <button
            v-if="blockedCount > 0"
            type="button"
            class="ui-pill ui-pill--xs ui-pill--warn kb-mono"
            @click="emit('update:perspective', 'project')"
          >
            {{ t('company.command.laggingProjects', { n: blockedCount }) }}
          </button>
        </template>
        <div class="kb-command-health">
          <div class="kb-command-donut" :style="healthStyle">
            <div class="kb-command-donut__center">
              <strong class="kb-mono">{{ activePool.length ? percent(health.onTrack / activePool.length) : '—' }}</strong>
              <small>{{ t('company.command.healthyShare') }}</small>
            </div>
          </div>
          <div class="kb-command-legend">
            <button
              v-for="entry in healthEntries"
              :key="entry.key"
              type="button"
              :class="`kb-tone--${entry.tone}`"
              @click="emit('projects', '', $event, entry.key)"
            >
              <i aria-hidden="true" />
              <span>{{ t(`projects.health.${entry.key}`) }}</span>
              <b class="kb-mono">{{ projects ? entry.value : '—' }}</b>
            </button>
          </div>
        </div>
      </AppGlassPanel>

      <!-- 3. 项目产出与交付趋势（立项/结项 + 任务与里程碑达成） -->
      <AppGlassPanel
        :title="t('company.command.taskProgress')"
        heading-id="kb-progress-heading"
        icon="trending_up"
        tone="run"
        :hint="t('company.command.outputHint')"
        :focused="perspective === 'executive' || perspective === 'project'"
        class="kb-bento__card"
      >
        <template #actions>
          <span class="kb-mini-meta kb-mono">
            {{ t('company.command.created') }} {{ projects ? number(trend.createdTotal) : '—' }} ·
            {{ t('company.command.completed') }} {{ projects ? number(trend.doneTotal) : '—' }}
          </span>
        </template>
        <div class="kb-output-split">
          <div class="kb-output-main">
            <strong class="kb-command-primary kb-mono">{{ taskTotal ? percent(taskDone / taskTotal) : '—' }}</strong>
            <div class="ui-meter" aria-hidden="true">
              <i :style="{ width: taskTotal ? percent(taskDone / taskTotal) : '0%' }" />
            </div>
          </div>
          <div
            v-if="projects"
            class="kb-command-trend"
            role="img"
            :aria-label="t('company.command.trendDescription', { created: trend.createdTotal, done: trend.doneTotal })"
          >
            <OverviewSparkline :points="trend.created" :scale-max="trend.max" smooth />
            <OverviewSparkline :points="trend.done" :scale-max="trend.max" smooth />
            <q-tooltip>{{ t('company.command.trendWindow') }}</q-tooltip>
          </div>
        </div>
        <div class="kb-metric-foot">
          <span>
            {{ t('company.command.tasksCompleted') }}
            <b class="kb-mono">{{ projects ? `${number(taskDone)}/${number(taskTotal)}` : '—' }}</b>
          </span>
          <span>
            {{ t('company.command.milestonesCompleted') }}
            <b class="kb-mono">{{ projects ? `${number(milestoneDone)}/${number(milestoneTotal)}` : '—' }}</b>
          </span>
        </div>
      </AppGlassPanel>

      <!-- 4. 管理者视角：组织工作负载与人员效率 -->
      <AppGlassPanel
        :title="t('company.command.resources')"
        heading-id="kb-resource-heading"
        icon="groups"
        tone="run"
        :hint="t('company.command.resourcesHint')"
        :focused="perspective === 'manager'"
        class="kb-bento__card"
      >
        <template #actions>
          <button
            type="button"
            class="ui-orb-btn ui-orb-btn--xs"
            :class="{ 'ui-orb-btn--on': perspective === 'manager' }"
            :aria-label="t('company.command.managerView')"
            @click="emit('update:perspective', 'manager')"
          >
            <AppIcon name="tune" :size="14" />
            <q-tooltip>{{ t('company.command.managerView') }}</q-tooltip>
          </button>
        </template>
        <div class="kb-metric-hero">
          <strong class="kb-command-primary kb-mono">
            {{ treeReady && board.me.agentCount ? percent(board.me.activeToday / board.me.agentCount) : '—' }}
          </strong>
          <span class="kb-metric-sub kb-mono">
            {{ treeReady ? `${number(board.me.activeToday)} / ${number(board.me.agentCount)}` : '—' }}
          </span>
        </div>
        <div class="ui-meter" aria-hidden="true">
          <i
            :style="{
              width: treeReady && board.me.agentCount ? percent(board.me.activeToday / board.me.agentCount) : '0%',
            }"
          />
        </div>
        <div class="kb-metric-foot">
          <span>
            {{ t('company.command.inFlightWork') }}
            <b class="kb-mono">{{ treeReady ? number(inFlightTotal) : '—' }}</b>
          </span>
          <span :class="constrainedDeptCount > 0 ? 'kb-text--warn' : ''">
            {{ t('company.command.hotDepts') }}
            <b class="kb-mono">{{ treeReady ? number(constrainedDeptCount) : '—' }}</b>
          </span>
        </div>
      </AppGlassPanel>

      <!-- 5. AI 系统视角：Token 消耗与执行质量 -->
      <AppGlassPanel
        :title="t('company.command.aiCard')"
        heading-id="kb-ai-heading"
        icon="auto_awesome"
        tone="ai"
        :hint="t('company.command.aiHint')"
        :focused="perspective === 'ai'"
        class="kb-bento__card"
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
        <div class="kb-metric-hero">
          <strong class="kb-command-primary kb-mono">{{ todayTokensLabel }}</strong>
          <span class="kb-metric-sub kb-mono">
            {{ t('company.command.monthTokens') }} {{ monthTokensLabel }}
          </span>
        </div>
        <div class="ui-meter" aria-hidden="true">
          <i class="ui-meter__fill--ai" :style="{ width: `${successRatePct}%` }" />
        </div>
        <div class="kb-metric-foot">
          <span>
            {{ t('company.overview.modelSuccess') }}
            <b class="kb-mono">{{ successRateLabel }}</b>
          </span>
          <span>
            {{ t('company.overview.latency') }}
            <b class="kb-mono">{{ latencyLabel }}</b>
          </span>
        </div>
      </AppGlassPanel>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import AppGlassPanel from '../common/AppGlassPanel.vue';
import AppHintTip from '../common/AppHintTip.vue';
import AppIcon from '../common/AppIcon.vue';
import OverviewSparkline from '../overview/OverviewSparkline.vue';
import {
  COMMAND_PERSPECTIVES,
  type CommandPerspective,
  type DeptWorkloadSummary,
  type ProjectVarianceRow,
} from '../../features/company/commandFacts';
import type { Board } from '../../features/company/tree';
import { money } from '../../features/company/tree';
import { BOARD_PROJECT_LIMIT, type TreeStatus } from '../../features/company/useCompanyTree';
import type { OfficeProjectHealth, OfficeProjectStage } from '../../features/office/types';
import { formatCompactCount, formatLatencyMs } from '../../features/usage/moneyFormat';
import type { ModelUsageOverview, UsageQuotaDashboard } from '../../features/usage/types';

const props = defineProps<{
  perspective: CommandPerspective;
  board: Board;
  treeReady: boolean;
  updatedAt?: string;
  projects?: readonly ProjectVarianceRow[];
  projectStatus: TreeStatus;
  deptWorkloads: readonly DeptWorkloadSummary[];
  riskValue: string | number;
  now: Date;
  quota?: UsageQuotaDashboard;
  telemetry?: ModelUsageOverview;
  refreshing: boolean;
}>();

const emit = defineEmits<{
  'update:perspective': [value: CommandPerspective];
  refresh: [];
  assign: [];
  risks: [event: MouseEvent];
  projects: [stage: OfficeProjectStage | '', event: MouseEvent, health?: OfficeProjectHealth];
}>();

const { t, locale } = useI18n();
const number = (value: number) => new Intl.NumberFormat(locale.value).format(value);
const percent = (value: number) => `${Math.round(value * 100)}%`;
const projectValue = (n: number) =>
  props.projects ? `${number(n)}${props.projects.length >= BOARD_PROJECT_LIMIT ? '+' : ''}` : '—';

const hasRisks = computed(() => {
  if (typeof props.riskValue === 'number') return props.riskValue > 0;
  return props.riskValue !== '0' && props.riskValue !== '—';
});

const rows = computed(() => props.projects ?? []);
const activePool = computed(() => rows.value.filter((row) => row.stage !== 'completed'));
const completed = computed(() => rows.value.filter((row) => row.stage === 'completed' && Date.parse(row.completed_at)));
const blockedCount = computed(() => activePool.value.filter((row) => row.is_blocked).length);

const healthyCompanyCount = computed(() => props.board.companies.filter((c) => c.state !== 'attention').length);
const inFlightTotal = computed(
  () => props.board.me.loop.running + props.board.me.loop.review + props.board.me.loop.stuck,
);
const constrainedDeptCount = computed(
  () => props.deptWorkloads.filter((d) => d.loadLevel === 'blocked' || d.loadLevel === 'busy').length,
);

const monthSpendLabel = computed(() => {
  if (props.quota) return money(props.quota.total_spent_micro_usd);
  if (props.telemetry) return money(props.telemetry.month.total_cost_micro_usd);
  return '—';
});
const todaySpendLabel = computed(() => {
  if (props.telemetry) return money(props.telemetry.today.total_cost_micro_usd);
  return props.treeReady ? money(props.board.me.costMicro) : '—';
});
const quotaRatio = computed(() =>
  props.quota?.total_cap_micro_usd
    ? Math.min(100, Math.max(0, (100 * props.quota.total_spent_micro_usd) / props.quota.total_cap_micro_usd))
    : 0,
);
const spendActivityRatio = computed(() => {
  const monthCost = props.telemetry?.month.total_cost_micro_usd ?? 0;
  const todayCost = props.telemetry?.today.total_cost_micro_usd ?? 0;
  if (monthCost <= 0) return 0;
  return Math.min(100, Math.max(8, Math.round((todayCost / monthCost) * 100)));
});

const health = computed(() => ({
  onTrack: activePool.value.filter((row) => row.effective_health === 'on_track').length,
  atRisk: activePool.value.filter((row) => row.effective_health === 'at_risk').length,
  delayed: activePool.value.filter((row) => row.effective_health === 'delayed').length,
}));
const healthEntries = computed(
  () =>
    [
      { key: 'on_track', tone: 'success', value: health.value.onTrack },
      { key: 'at_risk', tone: 'warn', value: health.value.atRisk },
      { key: 'delayed', tone: 'danger', value: health.value.delayed },
    ] as const,
);
const healthStyle = computed(() => {
  const total = activePool.value.length;
  if (!total) return undefined;
  return {
    '--kb-healthy': percent(health.value.onTrack / total),
    '--kb-concern': percent((health.value.onTrack + health.value.atRisk) / total),
  };
});

const taskTotal = computed(() => rows.value.reduce((sum, row) => sum + row.task_total, 0));
const taskDone = computed(() => rows.value.reduce((sum, row) => sum + row.task_done, 0));
const milestoneTotal = computed(() => rows.value.reduce((sum, row) => sum + row.milestone_total, 0));
const milestoneDone = computed(() => rows.value.reduce((sum, row) => sum + row.milestone_done, 0));

const todayTokensLabel = computed(() => {
  if (props.telemetry) return formatCompactCount(props.telemetry.today.total_tokens);
  return props.treeReady ? formatCompactCount(props.board.me.tokens) : '—';
});
const monthTokensLabel = computed(() =>
  props.telemetry ? formatCompactCount(props.telemetry.month.total_tokens) : '—',
);
const successRatePct = computed(() => {
  const calls = props.telemetry?.today.call_count ?? 0;
  if (!calls) return 0;
  return Math.min(100, Math.max(0, Math.round((props.telemetry?.today.success_rate ?? 0) * 100)));
});
const successRateLabel = computed(() => {
  const usage = props.telemetry?.today;
  if (!usage || !usage.call_count) return '—';
  return `${(usage.success_rate * 100).toFixed(1)}%`;
});
const latencyLabel = computed(() => {
  const usage = props.telemetry?.today;
  return usage?.call_count && usage.avg_latency_ms > 0 ? formatLatencyMs(usage.avg_latency_ms) : '—';
});

const trend = computed(() => {
  const dayKey = (date: Date) => `${date.getFullYear()}-${date.getMonth() + 1}-${date.getDate()}`;
  const days = Array.from({ length: 30 }, (_, index) =>
    dayKey(new Date(props.now.getFullYear(), props.now.getMonth(), props.now.getDate() - 29 + index)),
  );
  const counts = (dates: string[]) => {
    const byDay = new Map<string, number>();
    for (const iso of dates) {
      if (!Number.isFinite(Date.parse(iso))) continue;
      const key = dayKey(new Date(iso));
      byDay.set(key, (byDay.get(key) ?? 0) + 1);
    }
    return Array.from({ length: 6 }, (_, i) =>
      days.slice(i * 5, i * 5 + 5).reduce((n, day) => n + (byDay.get(day) ?? 0), 0),
    );
  };
  const created = counts(rows.value.map((row) => row.created_at));
  const done = counts(completed.value.map((row) => row.completed_at));
  const total = (series: number[]) => series.reduce((sum, value) => sum + value, 0);
  return { created, done, max: Math.max(1, ...created, ...done), createdTotal: total(created), doneTotal: total(done) };
});
</script>
