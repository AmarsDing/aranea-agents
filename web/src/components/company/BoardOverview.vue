<template>
  <aside class="kb-overview" :aria-label="t('company.overview.summary')">
    <section class="kb-overview__panel kb-board-glass" :aria-labelledby="`${headingId}-you`">
      <header class="kb-overview__head kb-tone--accent">
        <h2 :id="`${headingId}-you`"><q-icon name="person" size="20px" />{{ t('company.command.userView') }}</h2>
        <q-btn flat round dense icon="open_in_new" :to="{ name: 'workbench' }" :aria-label="t('menu.cockpit')">
          <q-tooltip>{{ t('menu.cockpit') }}</q-tooltip>
        </q-btn>
      </header>
      <button type="button" class="kb-overview__line" @click="emit('queue', 'waiting', $event)">
        <span>{{ t('company.loop.waiting') }}</span
        ><strong class="kb-mono">{{ queueValue('waiting') }}</strong>
      </button>
      <button type="button" class="kb-overview__line" @click="emit('queue', 'review', $event)">
        <span>{{ t('company.loop.review') }}</span
        ><strong class="kb-mono">{{ queueValue('review') }}</strong>
      </button>
      <div class="kb-personal-next">
        <button
          v-for="item in personalItems"
          :key="item.id"
          type="button"
          class="kb-inbox-pick"
          :data-todo="item.id"
          @click="emit('item', 'waiting', item.id, $event)"
        >
          <q-icon :name="item.hot ? 'priority_high' : 'pending_actions'" size="16px" />
          <span
            ><strong>{{ item.title }}</strong
            ><small
              >{{ item.agent || item.department
              }}<template v-if="item.at"> · {{ shortTime(item.at, now) }}</template></small
            ></span
          >
          <q-icon name="chevron_right" size="16px" />
        </button>
        <p v-if="treeStatus === 'ok' && !personalItems.length" class="kb-overview__state">
          {{ t('company.attention.empty') }}
        </p>
      </div>
    </section>

    <section class="kb-overview__panel kb-board-glass" :aria-labelledby="`${headingId}-business`">
      <header class="kb-overview__head kb-tone--run">
        <h2 :id="`${headingId}-business`">
          <q-icon name="layers" size="20px" />{{ t('company.command.businessView') }}
        </h2>
        <q-btn
          flat
          round
          dense
          icon="open_in_new"
          :to="{ name: 'ecommerce-loop' }"
          :aria-label="t('company.overview.openBusiness')"
        >
          <q-tooltip>{{ t('company.overview.openBusiness') }}</q-tooltip>
        </q-btn>
      </header>
      <p v-if="businessStatus === 'error'" class="kb-overview__state kb-overview__state--error" role="alert">
        {{ t(business ? 'company.overview.previousBusiness' : 'company.overview.businessUnavailable') }}
      </p>
      <component
        :is="metric.to ? 'router-link' : 'div'"
        v-for="metric in businessMetrics"
        :key="metric.label"
        :to="metric.to"
        class="kb-overview__line"
        :title="metric.value === '—' ? t('company.overview.missing') : undefined"
      >
        <span>{{ metric.label }}</span
        ><span v-if="metric.percent !== undefined" class="kb-business-meter" aria-hidden="true"
          ><i :style="{ width: metric.percent + '%' }" /></span
        ><strong class="kb-mono">{{ metric.value }}</strong>
      </component>
    </section>

    <section class="kb-overview__panel kb-board-glass" :aria-labelledby="`${headingId}-risk`">
      <header class="kb-overview__head kb-tone--warn">
        <h2 :id="`${headingId}-risk`">
          <q-icon name="warning_amber" size="20px" />{{ t('company.command.riskView') }}
        </h2>
        <q-btn
          flat
          dense
          class="kb-overview__risk-count"
          :label="String(riskValue)"
          :aria-label="t('company.overview.openRisks')"
          @click="emit('risks', $event)"
        >
          <q-tooltip>{{ t('company.overview.openRisks') }}</q-tooltip>
        </q-btn>
      </header>
      <div v-if="riskItems.length" class="kb-overview__risk-list">
        <component
          :is="item.to ? 'router-link' : item.taskId || item.signal ? 'button' : 'div'"
          v-for="item in riskItems"
          :key="item.id"
          :to="item.to"
          :type="item.to ? undefined : 'button'"
          class="kb-overview__line kb-overview__risk-row"
          @click="
            item.signal
              ? emit('signal', item.signal, $event)
              : item.taskId && emit('item', 'stuck', item.taskId, $event)
          "
        >
          <q-icon name="circle" size="8px" :class="`kb-tone--${item.tone}`" />
          <span :title="item.title">{{ item.title }}</span>
          <span :class="`kb-tone--${item.tone}`">{{ item.status }}</span>
          <q-icon v-if="item.to || item.taskId || item.signal" name="chevron_right" size="16px" />
        </component>
      </div>
      <p v-else class="kb-overview__state" role="status">
        {{ t(riskValue === 0 ? 'company.command.noRisks' : 'company.overview.missing') }}
      </p>
    </section>

    <section class="kb-overview__panel kb-board-glass" :aria-labelledby="`${headingId}-ai`">
      <header class="kb-overview__head kb-tone--ai">
        <h2 :id="`${headingId}-ai`"><q-icon name="auto_awesome" size="20px" />{{ t('company.command.aiView') }}</h2>
        <q-btn
          flat
          round
          dense
          icon="open_in_new"
          :to="{ name: 'usage-events' }"
          :aria-label="t('company.overview.openUsage')"
        >
          <q-tooltip>{{ t('company.overview.openUsage') }}</q-tooltip>
        </q-btn>
      </header>
      <p v-if="telemetryStatus === 'error'" class="kb-overview__state kb-overview__state--error" role="alert">
        {{ t(telemetry ? 'company.overview.previousUsage' : 'company.overview.usageUnavailable') }}
      </p>
      <dl class="kb-overview__ai-metrics">
        <div
          v-for="metric in aiMetrics.slice(0, 2)"
          :key="metric.label"
          :title="metric.note || (metric.value === '—' ? t('company.overview.missing') : undefined)"
        >
          <dt>{{ metric.label }}</dt>
          <dd class="kb-mono">{{ metric.value }}</dd>
        </div>
      </dl>
      <router-link
        v-for="tip in recommendations"
        :key="tip.tab"
        class="kb-overview__recommendation"
        :to="{ name: 'usage-events', query: { tab: tip.tab, range: 'today' } }"
      >
        <q-icon name="lightbulb_outline" size="16px" /><span>{{ tip.label }}</span
        ><q-icon name="chevron_right" size="16px" />
      </router-link>
      <details class="kb-ai-detail">
        <summary>{{ t('company.command.aiDetail') }}</summary>
        <dl class="kb-overview__ai-metrics">
          <div v-for="metric in aiMetrics.slice(2)" :key="metric.label" :title="metric.note">
            <dt>{{ metric.label }}</dt>
            <dd class="kb-mono">{{ metric.value }}</dd>
          </div>
        </dl>
      </details>
    </section>
  </aside>
</template>

<script setup lang="ts">
import { computed, useId } from 'vue';
import { businessMetric, businessDrill, isBoardFollowup } from '../../features/company/commandFacts';
import { useI18n } from 'vue-i18n';
import type { CompanySnapshot, OpsAnomaly } from '../../features/ceoboard/types';
import {
  isIncompleteLane,
  money,
  normalizeBoardSignalPath,
  shortTime,
  type Board,
  type PartialSource,
} from '../../features/company/tree';
import type { TreeStatus } from '../../features/company/useCompanyTree';
import type { OfficeProjectRow } from '../../features/office/types';
import { formatLatencyMs } from '../../features/usage/moneyFormat';
import type { ModelUsageOverview } from '../../features/usage/types';
import type { AttentionItem, Lane } from './BoardAttention.vue';

const props = defineProps<{
  board: Board;
  treeStatus: TreeStatus;
  partial: readonly PartialSource[];
  now: Date;
  waiting: readonly AttentionItem[];
  reviewCount: number;
  stuck: readonly AttentionItem[];
  riskValue: string | number;
  business?: CompanySnapshot;
  businessStatus: TreeStatus;
  riskProjects: readonly OfficeProjectRow[];
  telemetry?: ModelUsageOverview;
  telemetryStatus: TreeStatus;
}>();
const emit = defineEmits<{
  signal: [value: OpsAnomaly, event: Event];
  risks: [event: Event];
  queue: [lane: Lane, event: Event];
  item: [lane: Lane, id: string, event: Event];
}>();
const { t, te, locale } = useI18n();
const headingId = useId();
const countWithCoverage = (count: number, partial: boolean) => (partial ? (count ? `${count}+` : '—') : count);
function queueValue(lane: 'waiting' | 'review') {
  if (props.treeStatus !== 'ok') return '—';
  return countWithCoverage(
    lane === 'waiting' ? props.waiting.length : props.reviewCount,
    isIncompleteLane(lane, props.partial),
  );
}
const personalItems = computed(() => props.waiting.slice(0, 2));
function signalText(signal: OpsAnomaly) {
  const key = `ceoboard.ops.anomalies.${signal.code}`;
  return te(key) ? t(key, signal.params ?? {}) : signal.text;
}
const riskItems = computed(() => {
  const stuck = props.stuck.map((item) => ({
    signal: undefined,
    taskId: item.id,
    id: `stuck:${item.id}`,
    title: item.title,
    tone: 'danger',
    status: t('company.loop.stuck'),
    to: undefined,
  }));
  const projects = props.riskProjects.map((project) => ({
    taskId: undefined,
    signal: undefined,
    id: `project:${project.id}`,
    title: project.name,
    tone: project.effective_health === 'delayed' ? 'danger' : 'warn',
    status: t(`projects.health.${project.effective_health}`),
    to: { name: 'projects', query: { project: project.id } },
  }));
  const signals = (props.business?.anomalies ?? []).map((signal) => ({
    taskId: undefined,
    signal: isBoardFollowup(signal) ? signal : undefined,
    id: `signal:${signal.id}`,
    title: signalText(signal),
    tone: signal.level === 'red' ? 'danger' : 'warn',
    status: t(`company.level.${signal.level === 'red' ? 'red' : 'yellow'}`),
    to: !isBoardFollowup(signal) && signal.drill?.path ? normalizeBoardSignalPath(signal.drill.path) : undefined,
  }));
  return [...stuck, ...projects, ...signals]
    .sort((a, b) => Number(b.tone === 'danger') - Number(a.tone === 'danger'))
    .slice(0, 3);
});

const businessKeys = {
  opportunity_open: 'company.command.openOpps',
  supply_coverage: 'company.command.supplierCoverage',
  publish_waiting: 'company.overview.publishWaiting',
  conversion_rate: 'company.command.conversion',
} as const;
const businessMetrics = computed(() =>
  Object.entries(businessKeys).map(([id, key]) => {
    const metric = businessMetric(props.business, id);
    return {
      percent: metric?.unit === '%' ? Math.max(0, Math.min(100, metric.value)) : undefined,
      label: t(key),
      value: metric
        ? new Intl.NumberFormat(locale.value, { maximumFractionDigits: 1 }).format(metric.value) +
          (metric.unit === '%' ? '%' : '')
        : '—',
      to: businessDrill(metric?.drill?.path),
    };
  }),
);

const aiMetrics = computed(() => {
  const usage = props.telemetry?.today;
  const count = new Intl.NumberFormat(locale.value, { notation: 'compact', maximumFractionDigits: 1 });
  const active =
    props.treeStatus === 'ok'
      ? `${count.format(props.board.me.activeToday)}/${count.format(props.board.me.agentCount)}`
      : '—';
  const percent = new Intl.NumberFormat(locale.value, { style: 'percent', maximumFractionDigits: 1 });
  return [
    { label: t('company.overview.tokens'), value: usage ? count.format(usage.total_tokens) : '—' },
    { label: t('company.overview.spend'), value: usage ? money(usage.total_cost_micro_usd) : '—' },
    { label: t('company.overview.agentActivity'), value: active, note: t('company.activeLabel') },
    { label: t('company.overview.modelCalls'), value: usage ? count.format(usage.call_count) : '—' },
    {
      label: t('company.overview.modelSuccess'),
      value: usage?.call_count ? percent.format(usage.success_rate) : '—',
      note: usage && !usage.call_count ? t('company.overview.noCalls') : undefined,
    },
    {
      label: t('company.overview.latency'),
      value: usage?.call_count && usage.avg_latency_ms > 0 ? formatLatencyMs(usage.avg_latency_ms) : '—',
    },
  ];
});
const recommendations = computed(() => {
  if (props.telemetryStatus !== 'ok') return [];
  const tips = [];
  const failed = props.telemetry?.today.failed_count ?? 0;
  const flagged = props.telemetry?.inefficient_models?.length ?? 0;
  if (failed) tips.push({ tab: 'failures', label: t('company.overview.reviewFailures', { n: failed }) });
  if (flagged) tips.push({ tab: 'models', label: t('company.overview.reviewModels', { n: flagged }) });
  return tips;
});
</script>
