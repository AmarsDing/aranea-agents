<template>
  <div class="kb-command-summary">
    <div class="kb-command-top">
      <header class="kb-command-brand">
        <img class="kb-command-orb" src="/assets/board-command-core.png" alt="" width="64" height="64" />
        <div>
          <h1>{{ t('company.command.title') }}</h1>
          <nav class="kb-brand-shortcuts" :aria-label="t('company.command.shortcuts')">
            <button type="button" @click="emit('projects', '', $event)">{{ t('company.command.projectLink') }}</button>
            <button type="button" @click="emit('organization')">{{ t('company.command.orgLink') }}</button>
            <button type="button" @click="emit('waiting', $event)">{{ t('company.command.todoLink') }}</button>
            <router-link :to="{ name: 'ecommerce-loop' }">{{ t('company.command.businessLink') }}</router-link>
          </nav>
        </div>
        <q-btn
          flat
          round
          dense
          icon="refresh"
          :loading="refreshing"
          :aria-label="t('company.overview.refresh')"
          @click="emit('refresh')"
        >
          <q-tooltip>{{
            updatedAt ? t('company.overview.updated', { at: updatedAt }) : t('company.overview.refresh')
          }}</q-tooltip>
        </q-btn>
      </header>

      <div class="kb-command-kpis kb-board-glass" :aria-label="t('company.command.projectMetrics')">
        <button
          v-for="metric in kpis"
          :key="metric.id"
          type="button"
          :class="`kb-command-kpi kb-tone--${metric.tone}`"
          @click="metric.id === 'risks' ? emit('risks', $event) : emit('projects', metric.stage, $event)"
        >
          <span class="kb-command-icon"><q-icon :name="metric.icon" size="20px" /></span>
          <span class="kb-command-kpi__copy">
            <span>{{ t(`company.command.${metric.id}`) }}</span>
            <strong class="kb-mono">{{ metric.value }}</strong>
          </span>
        </button>
      </div>

      <router-link
        class="kb-command-quota kb-board-glass"
        :to="{ name: 'usage-events' }"
        :title="quota ? t('company.overview.monthlyQuota') : t('usageTelemetry.budgetNone')"
      >
        <span class="kb-command-quota__title"
          ><q-icon name="layers" size="20px" />{{ t('company.command.quota') }}</span
        >
        <strong class="kb-mono">{{ quota ? money(quota.total_spent_micro_usd) : '—' }}</strong>
        <span v-if="quota" class="kb-mono"> / {{ money(quota.total_cap_micro_usd) }}</span>
        <div class="kb-command-track" aria-hidden="true"><i :style="{ width: `${quotaRatio}%` }" /></div>
      </router-link>
    </div>

    <p v-if="projectStatus === 'error'" class="kb-command-error" role="alert">
      {{ t(projects ? 'company.overview.previousProjects' : 'company.overview.projectUnavailable') }}
    </p>
    <div class="kb-command-analysis">
      <section class="kb-command-card kb-board-glass" aria-labelledby="kb-health-heading">
        <h2 id="kb-health-heading">{{ t('company.command.health') }}</h2>
        <div class="kb-command-health">
          <div class="kb-command-donut" :style="healthStyle">
            <div class="kb-command-donut__center">
              <strong class="kb-mono">{{ health.total ? percent(health.onTrack / health.total) : '—' }}</strong
              ><small>{{ t('company.command.healthyShare') }}</small>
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
              <i aria-hidden="true" /><span>{{ t(`projects.health.${entry.key}`) }}</span>
              <b class="kb-mono">{{ projects ? entry.value : '—' }}</b>
              <small v-if="health.total" class="kb-mono">{{ percent(entry.value / health.total) }}</small>
            </button>
          </div>
        </div>
      </section>
      <section class="kb-command-card kb-board-glass" aria-labelledby="kb-progress-heading">
        <h2 id="kb-progress-heading">{{ t('company.command.taskProgress') }}</h2>
        <strong class="kb-command-primary kb-mono">{{ taskTotal ? percent(taskDone / taskTotal) : '—' }}</strong>
        <div class="kb-command-track" aria-hidden="true">
          <i :style="{ width: taskTotal ? percent(taskDone / taskTotal) : '0%' }" />
        </div>
        <span class="kb-command-caption">{{ t('company.command.tasksCompleted') }}</span>
        <span class="kb-command-caption kb-mono">{{
          projects ? `${number(taskDone)} / ${number(taskTotal)}` : '—'
        }}</span>
      </section>
      <section class="kb-command-card kb-board-glass" aria-labelledby="kb-trend-heading">
        <h2 id="kb-trend-heading">{{ t('company.command.deliveryTrend') }}</h2>
        <div class="kb-command-trend__legend">
          <span
            >{{ t('company.command.created') }}
            <b class="kb-mono">{{ projects ? number(trend.createdTotal) : '—' }}</b></span
          >
          <span
            >{{ t('company.command.completed') }}
            <b class="kb-mono">{{ projects ? number(trend.doneTotal) : '—' }}</b></span
          >
          <small class="kb-trend-bucket">{{ t('company.command.bucketLabel') }}</small>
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
        <p v-else class="kb-command-caption">
          {{ t(projectStatus === 'loading' ? 'company.overview.reading' : 'company.overview.missing') }}
        </p>
      </section>
      <section class="kb-command-card kb-board-glass" aria-labelledby="kb-resource-heading">
        <h2 id="kb-resource-heading">{{ t('company.command.resources') }}</h2>
        <dl class="kb-command-resources">
          <div>
            <dt><q-icon name="groups" size="20px" />{{ t('company.command.assigned') }}</dt>
            <dd class="kb-mono">{{ treeReady ? number(board.me.agentCount) : '—' }}</dd>
          </div>
          <div>
            <dt><q-icon name="bolt" size="20px" />{{ t('company.command.activeRate') }}</dt>
            <dd class="kb-mono">
              {{ treeReady && board.me.agentCount ? percent(board.me.activeToday / board.me.agentCount) : '—' }}
            </dd>
          </div>
        </dl>
        <div class="kb-command-track kb-command-track--resource" aria-hidden="true">
          <i
            :style="{
              width: treeReady && board.me.agentCount ? percent(board.me.activeToday / board.me.agentCount) : '0%',
            }"
          />
        </div>
      </section>
      <section class="kb-command-card kb-command-value kb-board-glass" aria-labelledby="kb-value-heading">
        <h2 id="kb-value-heading">{{ t('company.command.commercial') }}</h2>
        <component :is="commercialPath ? 'router-link' : 'div'" class="kb-commercial-main" :to="commercialPath">
          <q-icon name="insights" size="24px" />
          <strong class="kb-command-primary kb-mono">{{ commercial ? number(commercial.value) : '—' }}</strong>
          <q-icon v-if="commercialPath" name="chevron_right" size="16px" />
        </component>
        <span class="kb-command-caption">{{
          t(
            commercial?.id === 'review_approved_today'
              ? 'company.overview.approvedToday'
              : 'company.overview.openOpportunities',
          )
        }}</span>
      </section>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import OverviewSparkline from '../overview/OverviewSparkline.vue';
import type { CompanySnapshot } from '../../features/ceoboard/types';
import { businessMetric, businessDrill } from '../../features/company/commandFacts';
import type { Board } from '../../features/company/tree';
import { money } from '../../features/company/tree';
import { BOARD_PROJECT_LIMIT, type TreeStatus } from '../../features/company/useCompanyTree';
import type { OfficeProjectHealth, OfficeProjectRow, OfficeProjectStage } from '../../features/office/types';
import type { UsageQuotaDashboard } from '../../features/usage/types';

const props = defineProps<{
  business?: CompanySnapshot;
  board: Board;
  treeReady: boolean;
  updatedAt?: string;
  projects?: readonly OfficeProjectRow[];
  projectStatus: TreeStatus;
  riskValue: string | number;
  now: Date;
  quota?: UsageQuotaDashboard;
  refreshing: boolean;
}>();
const emit = defineEmits<{
  refresh: [];
  organization: [];
  waiting: [event: MouseEvent];
  risks: [event: MouseEvent];
  projects: [stage: OfficeProjectStage | '', event: MouseEvent, health?: OfficeProjectHealth];
}>();
const { t, locale } = useI18n();
const commercial = computed(
  () => businessMetric(props.business, 'opportunity_open') ?? businessMetric(props.business, 'review_approved_today'),
);
const commercialPath = computed(() => businessDrill(commercial.value?.drill?.path));
const number = (value: number) => new Intl.NumberFormat(locale.value).format(value);
const percent = (value: number) => `${Math.round(value * 100)}%`;
const projectValue = (n: number) =>
  props.projects ? `${number(n)}${props.projects.length >= BOARD_PROJECT_LIMIT ? '+' : ''}` : '—';
const rows = computed(() => props.projects ?? []);
const completed = computed(() => rows.value.filter((row) => row.stage === 'completed' && Date.parse(row.completed_at)));
const monthComplete = computed(
  () =>
    completed.value.filter((row) => {
      const at = new Date(row.completed_at);
      return at.getFullYear() === props.now.getFullYear() && at.getMonth() === props.now.getMonth();
    }).length,
);
const kpis = computed(() => [
  { id: 'total', icon: 'folder', tone: 'accent', stage: '' as const, value: projectValue(rows.value.length) },
  {
    id: 'active',
    icon: 'play_circle',
    tone: 'run',
    stage: 'active' as const,
    value: projectValue(rows.value.filter((row) => row.stage === 'active').length),
  },
  { id: 'risks', icon: 'warning_amber', tone: 'danger', stage: '' as const, value: props.riskValue },
  {
    id: 'closedMonth',
    icon: 'check_circle',
    tone: 'success',
    stage: 'completed' as const,
    value: projectValue(monthComplete.value),
  },
]);
const health = computed(() => ({
  total: rows.value.length,
  onTrack: rows.value.filter((row) => row.effective_health === 'on_track').length,
  atRisk: rows.value.filter((row) => row.effective_health === 'at_risk').length,
  delayed: rows.value.filter((row) => row.effective_health === 'delayed').length,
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
  const { onTrack, atRisk, total } = health.value;
  if (!total) return undefined;
  return { '--kb-healthy': percent(onTrack / total), '--kb-concern': percent((onTrack + atRisk) / total) };
});
const taskTotal = computed(() => rows.value.reduce((sum, row) => sum + row.task_total, 0));
const taskDone = computed(() => rows.value.reduce((sum, row) => sum + row.task_done, 0));
const quotaRatio = computed(() =>
  props.quota?.total_cap_micro_usd
    ? Math.min(100, Math.max(0, (100 * props.quota.total_spent_micro_usd) / props.quota.total_cap_micro_usd))
    : 0,
);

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
