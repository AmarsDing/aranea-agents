<template>
  <!--
    工作台 · 今日 · 项目面板（规范化重构版）：
      1. 仅展示真正的立项项目（OfficeProject），彻底剥离误作项目的「业务公司」与「本地文档目录」
      2. 五阶段生命周期（规划中 / 进行中 / 待验收 / 已暂停 / 已完成）+ 独立健康度三态（正常 / 有风险 / 已延期）双维度徽章
      3. 顶栏 32-40px 单行内联阶段快筛（已延期带语义计数）+ 新建按钮 + 查看全部（直达 /projects）
      4. 底部 3px 进度条 + 等宽进度百分比与排期剩余/逾期天数（tabular-nums）
  -->
  <section class="today-projects">
    <header class="today-panel__head">
      <h2 class="today-panel__title">
        {{ t('projects.title') }}
        <span class="today-panel__count">{{ activeTotal }}</span>
      </h2>
      <span class="today-panel__acts">
        <div class="today-projects__tabs" role="tablist">
          <button
            v-for="tab in tabs"
            :key="tab.key"
            type="button"
            role="tab"
            class="today-projects__tab"
            :class="[
              { 'today-projects__tab--on': filter === tab.key },
              tab.danger && tab.count > 0 ? 'today-projects__tab--danger' : '',
            ]"
            :aria-selected="filter === tab.key"
            @click="filter = tab.key"
          >
            {{ tab.label }}
            <span v-if="tab.count > 0" class="today-projects__tab-num today-mono">{{ tab.count }}</span>
          </button>
        </div>
        <q-btn flat dense round size="sm" icon="add" :aria-label="t('projects.newProject')" @click="emit('create')">
          <q-tooltip>{{ t('projects.newProject') }}</q-tooltip>
        </q-btn>
        <router-link class="today-link" to="/projects">
          {{ t('today.delegated.viewAll') }}
        </router-link>
      </span>
    </header>

    <div v-if="status === 'error'" class="today-projects__err" role="alert">
      <p class="today-note today-note--danger">{{ t('today.projects.failed') }}</p>
      <button type="button" class="today-link" @click="emit('refresh')">{{ t('today.refresh') }}</button>
    </div>
    <div v-else-if="status === 'ok' && filtered.length === 0" class="today-projects__empty">
      <p class="today-empty">
        {{ projects.length === 0 ? t('projects.emptyAll') : t('projects.emptyFiltered') }}
      </p>
      <button v-if="projects.length === 0" type="button" class="today-link" @click="emit('create')">
        + {{ t('projects.newProject') }}
      </button>
    </div>
    <ul v-else class="today-projects__list">
      <li v-for="proj in filtered" :key="proj.id" @contextmenu.prevent.stop="emit('itemContextmenu', $event, proj)">
        <button type="button" class="today-proj today-proj--card" @click="emit('open', proj)">
          <span class="today-proj__row">
            <span class="today-proj__dot" :class="`today-proj__dot--${dotTone(proj)}`" aria-hidden="true" />
            <span class="today-proj__main">
              <span class="today-proj__top">
                <span v-if="proj.code" class="proj-code today-mono">{{ proj.code }}</span>
                <span class="today-proj__name">{{ proj.name }}</span>
                <span class="today-tag today-proj__kind">{{ t(`projects.stage.${proj.stage}`) }}</span>
                <span class="proj-health-pill" :class="`proj-health-pill--${proj.effective_health}`">
                  {{
                    proj.effective_health === 'delayed' && proj.overdue_days > 0
                      ? t('projects.overdueBadge', { n: proj.overdue_days })
                      : t(`projects.health.${proj.effective_health}`)
                  }}
                </span>
              </span>
              <span class="today-proj__sub">{{ buildSubtitle(proj) }}</span>
            </span>
            <span class="today-proj__badges">
              <strong class="today-proj__pct today-mono">{{ proj.effective_progress_pct }}%</strong>
            </span>
          </span>
          <span class="proj-bar proj-bar--thin" aria-hidden="true">
            <span
              class="proj-bar__fill"
              :class="`proj-bar__fill--${dotTone(proj)}`"
              :style="{ width: `${proj.effective_progress_pct}%` }"
            />
          </span>
        </button>
      </li>
    </ul>
  </section>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import type { OfficeProjectRow } from '../../features/office/types';
import { daysUntilTarget, formatShortDate } from '../../features/projects/model';
import type { BlockStatus } from '../../features/today/useTodaySide';

type TodayProjTab = 'all' | 'active' | 'delayed' | 'planningReview';

const props = withDefaults(
  defineProps<{
    projects: OfficeProjectRow[];
    status: BlockStatus;
  }>(),
  {},
);

const emit = defineEmits<{
  open: [project: OfficeProjectRow];
  create: [];
  refresh: [];
  itemContextmenu: [event: MouseEvent, project: OfficeProjectRow];
}>();

const { t } = useI18n();
const filter = ref<TodayProjTab>('all');

/** 今日页聚焦未完结项目（已完成项目默认收在 /projects 台账页，除非当前无任何未完结项目） */
const visiblePool = computed(() => {
  const uncompleted = props.projects.filter((p) => p.stage !== 'completed');
  return uncompleted.length > 0 ? uncompleted : props.projects;
});

const activeTotal = computed(() => visiblePool.value.length);

const delayedCount = computed(() => visiblePool.value.filter((p) => p.effective_health === 'delayed').length);

const tabs = computed(() => [
  { key: 'all' as const, label: t('projects.todayTabs.all'), count: 0, danger: false },
  {
    key: 'active' as const,
    label: t('projects.todayTabs.active'),
    count: visiblePool.value.filter((p) => p.stage === 'active').length,
    danger: false,
  },
  {
    key: 'delayed' as const,
    label: t('projects.todayTabs.delayed'),
    count: delayedCount.value,
    danger: true,
  },
  {
    key: 'planningReview' as const,
    label: t('projects.todayTabs.planningReview'),
    count: visiblePool.value.filter((p) => p.stage === 'planning' || p.stage === 'review').length,
    danger: false,
  },
]);

const filtered = computed(() => {
  const pool = visiblePool.value;
  if (filter.value === 'active') return pool.filter((p) => p.stage === 'active');
  if (filter.value === 'delayed') return pool.filter((p) => p.effective_health === 'delayed');
  if (filter.value === 'planningReview') return pool.filter((p) => p.stage === 'planning' || p.stage === 'review');
  return pool;
});

function dotTone(proj: OfficeProjectRow): 'delayed' | 'at_risk' | 'completed' | 'paused' | 'review' | 'active' {
  if (proj.stage === 'completed') return 'completed';
  if (proj.stage === 'paused') return 'paused';
  if (proj.effective_health === 'delayed') return 'delayed';
  if (proj.effective_health === 'at_risk') return 'at_risk';
  if (proj.stage === 'review') return 'review';
  return 'active';
}

function buildSubtitle(proj: OfficeProjectRow): string {
  const parts: string[] = [];
  parts.push(proj.company_name || t('projects.form.companyDirect'));
  if (proj.target_date) {
    const dateTxt = formatShortDate(proj.target_date);
    const left = daysUntilTarget(proj.target_date);
    if (proj.stage !== 'completed' && left !== null) {
      if (left === 0) parts.push(`${dateTxt} (${t('projects.dueToday')})`);
      else if (left > 0) parts.push(`${dateTxt} (${t('projects.daysLeft', { n: left })})`);
      else parts.push(dateTxt);
    } else {
      parts.push(dateTxt);
    }
  }
  if (proj.milestone_total > 0) {
    parts.push(t('projects.milestoneProgress', { done: proj.milestone_done, total: proj.milestone_total }));
  } else if (proj.task_total > 0) {
    parts.push(t('projects.taskProgress', { done: proj.task_done, total: proj.task_total }));
  }
  if (proj.effective_health !== 'on_track' && proj.risk_note) {
    parts.push(proj.risk_note);
  }
  return parts.join(' · ');
}
</script>
