<template>
  <!--
    工作台 · 项目（/projects）一级台账页（遵循 AGENTS.md §6 #1-#21 & 04-落地检查清单.md）：
      1. 顶部四张语义摘要卡（进行中 / 延期与风险 / 规划与待验收 / 已完成）
      2. 单行内联工具栏（#19）：左侧五阶段分段 + 三态健康度筛选 + 搜索 + 归属公司下拉；
         右侧紧凑风险告警按钮（点击弹框处置，绝不平铺大横幅）+ 卡片/台账视图切换 + 刷新 + 实色「新建项目」主按钮
      3. 双视图支持：Bento 项目卡片网格 + 等宽对齐台账表（tabular-nums）
      4. 右侧项目详情抽屉（?project=<id> 直达）+ 全局拦截原生右键菜单并定制业务右键菜单（#18）
  -->
  <q-page class="app-standard-page today-page proj-page" @contextmenu="onPageContextMenu">
    <p
      class="today-live"
      :class="{ 'today-live--on': feedback.text }"
      :role="feedback.error ? 'alert' : 'status'"
      aria-live="polite"
    >
      {{ feedback.text }}
      <router-link v-if="feedback.link" class="today-link" :to="feedback.link">
        {{ t('today.command.openSession') }}
      </router-link>
    </p>

    <!-- 1. 顶部四张摘要卡（点击可快速联动下方筛选） -->
    <div class="today-sum">
      <button
        v-for="card in summaryCards"
        :key="card.key"
        type="button"
        class="today-sum__card proj-sum-card"
        :class="{ 'proj-sum-card--active': card.active }"
        @click="card.onClick()"
      >
        <span class="today-sum__icon"><q-icon :name="card.icon" size="20px" aria-hidden="true" /></span>
        <span class="today-sum__top">
          {{ card.label }}
          <strong class="today-sum__num today-mono" :class="{ 'today-sum__num--warn': card.warn }">
            {{ card.value }}
          </strong>
        </span>
        <span class="today-sum__sub">{{ card.sub }}</span>
      </button>
    </div>

    <!-- 2. 主面板：单行工具栏 + 卡片/台账内容区 -->
    <section class="today-panel proj-board">
      <div class="proj-toolbar">
        <div class="proj-toolbar__left">
          <!-- 五阶段分段筛选 -->
          <div class="today-projects__tabs" role="tablist" :aria-label="t('projects.form.stage')">
            <button
              type="button"
              role="tab"
              class="today-projects__tab"
              :class="{ 'today-projects__tab--on': stageFilter === '' }"
              :aria-selected="stageFilter === ''"
              @click="stageFilter = ''"
            >
              {{ t('projects.todayTabs.all') }}
              <span class="today-projects__tab-num today-mono">{{ projStore.summary.value.total }}</span>
            </button>
            <button
              v-for="st in PROJECT_STAGES"
              :key="st"
              type="button"
              role="tab"
              class="today-projects__tab"
              :class="{ 'today-projects__tab--on': stageFilter === st }"
              :aria-selected="stageFilter === st"
              @click="stageFilter = st"
            >
              {{ t(`projects.stage.${st}`) }}
              <span v-if="projStore.summary.value[st] > 0" class="today-projects__tab-num today-mono">
                {{ projStore.summary.value[st] }}
              </span>
            </button>
          </div>

          <!-- 独立健康度下拉 -->
          <AppSelect
            size="sm"
            active-highlight
            class="proj-toolbar__app-select"
            :model-value="healthFilter"
            :options="healthSelectOptions"
            :aria-label="t('projects.form.health')"
            @update:model-value="(v) => (healthFilter = v as OfficeProjectHealth | '')"
          />

          <!-- 归属公司下拉 -->
          <AppSelect
            v-model="companyFilter"
            size="sm"
            active-highlight
            class="proj-toolbar__app-select"
            :options="companySelectOptions"
            :aria-label="t('projects.form.company')"
          />

          <!-- 搜索框 -->
          <div class="proj-toolbar__search">
            <q-icon name="search" size="16px" class="proj-toolbar__search-icon" aria-hidden="true" />
            <input
              v-model="keyword"
              type="search"
              class="proj-toolbar__search-input"
              :placeholder="t('projects.searchPlaceholder')"
            />
          </div>
        </div>

        <!-- 工具栏右侧内联操作（#19：单行不折行、告警收敛为按钮+弹框） -->
        <div class="proj-toolbar__right">
          <button
            v-if="projStore.delayedOrRiskProjects.value.length > 0"
            type="button"
            class="proj-alert-btn today-mono"
            :aria-label="t('projects.riskAlertTip')"
            @click="riskDialogOpen = true"
          >
            <q-icon name="warning_amber" size="16px" aria-hidden="true" />
            <span>{{ t('projects.riskAlertBtn', { n: projStore.delayedOrRiskProjects.value.length }) }}</span>
            <q-tooltip>{{ t('projects.riskAlertTip') }}</q-tooltip>
          </button>

          <div class="today-projects__tabs" role="group">
            <button
              type="button"
              class="today-projects__tab"
              :class="{ 'today-projects__tab--on': viewMode === 'cards' }"
              @click="viewMode = 'cards'"
            >
              {{ t('projects.viewCards') }}
            </button>
            <button
              type="button"
              class="today-projects__tab"
              :class="{ 'today-projects__tab--on': viewMode === 'table' }"
              @click="viewMode = 'table'"
            >
              {{ t('projects.viewTable') }}
            </button>
          </div>

          <q-btn flat dense round size="sm" icon="refresh" :aria-label="t('ops.common.refresh')" @click="onRefresh">
            <q-tooltip>{{ t('ops.common.refresh') }}</q-tooltip>
          </q-btn>

          <q-btn
            unelevated
            dense
            no-caps
            color="primary"
            text-color="dark"
            icon="add"
            class="proj-toolbar__new-btn"
            :label="t('projects.newProject')"
            @click="openCreateDialog"
          />
        </div>
      </div>

      <!-- 错误 / 空状态 -->
      <div v-if="projStore.status.value === 'error'" class="today-projects__err" role="alert">
        <p class="today-note today-note--danger">{{ t('today.projects.failed') }}</p>
        <button type="button" class="today-link" @click="onRefresh">{{ t('today.refresh') }}</button>
      </div>

      <div v-else-if="projStore.status.value === 'ok' && filteredProjects.length === 0" class="proj-empty-box">
        <p class="today-empty">
          {{ projStore.projects.value.length === 0 ? t('projects.emptyAll') : t('projects.emptyFiltered') }}
        </p>
        <q-btn
          v-if="projStore.projects.value.length === 0"
          unelevated
          dense
          no-caps
          color="primary"
          text-color="dark"
          icon="add"
          :label="t('projects.newProject')"
          @click="openCreateDialog"
        />
        <button v-else type="button" class="today-link" @click="resetFilters">
          {{ t('ops.common.reset') }}
        </button>
      </div>

      <!-- 视图 A：Bento 项目卡片网格 -->
      <div v-else-if="viewMode === 'cards'" class="proj-cards-grid">
        <article
          v-for="proj in filteredProjects"
          :key="proj.id"
          class="proj-bento"
          :class="`proj-bento--${cardTone(proj)}`"
          tabindex="0"
          role="button"
          @click="openProjectDetail(proj)"
          @keydown.enter.prevent="openProjectDetail(proj)"
          @contextmenu.prevent.stop="openProjectContextMenu($event, proj)"
        >
          <header class="proj-bento__head">
            <div class="proj-bento__title-row">
              <span class="today-proj__dot" :class="`today-proj__dot--${cardTone(proj)}`" aria-hidden="true" />
              <span v-if="proj.code" class="proj-code today-mono">{{ proj.code }}</span>
              <h3 class="proj-bento__name">{{ proj.name }}</h3>
            </div>
            <div class="proj-bento__badges">
              <span class="today-tag">{{ t(`projects.stage.${proj.stage}`) }}</span>
              <span class="proj-health-pill" :class="`proj-health-pill--${proj.effective_health}`">
                {{
                  proj.effective_health === 'delayed' && proj.overdue_days > 0
                    ? t('projects.overdueBadge', { n: proj.overdue_days })
                    : t(`projects.health.${proj.effective_health}`)
                }}
              </span>
            </div>
          </header>

          <p v-if="proj.effective_health !== 'on_track' && proj.risk_note" class="proj-bento__risk">
            <q-icon name="error_outline" size="14px" aria-hidden="true" />
            <span>{{ proj.risk_note }}</span>
          </p>
          <p v-else-if="proj.goal" class="proj-bento__goal">{{ proj.goal }}</p>

          <div class="proj-bento__progress">
            <div class="proj-bento__progress-top">
              <span class="proj-bento__meta">
                {{ t(`projects.category.${proj.category}`) }} · {{ t(`projects.priority.${proj.priority}`) }}
              </span>
              <strong class="today-mono">{{ proj.effective_progress_pct }}%</strong>
            </div>
            <span class="proj-bar">
              <span
                class="proj-bar__fill"
                :class="`proj-bar__fill--${cardTone(proj)}`"
                :style="{ width: `${proj.effective_progress_pct}%` }"
              />
            </span>
          </div>

          <footer class="proj-bento__foot today-mono">
            <span class="proj-bento__affil">
              {{ proj.company_name || t('projects.form.companyDirect') }} ·
              {{ proj.owner_name || t('projects.form.ownerMeShort') }}
            </span>
            <span class="proj-bento__stats">
              <span v-if="proj.milestone_total > 0">
                {{ t('projects.milestoneProgress', { done: proj.milestone_done, total: proj.milestone_total }) }}
              </span>
              <span v-if="proj.task_total > 0">
                {{ t('projects.taskProgress', { done: proj.task_done, total: proj.task_total }) }}
              </span>
              <span v-if="proj.target_date" :class="{ 'proj-text-danger': proj.overdue_days > 0 }">
                {{ formatShortDate(proj.target_date) }}
              </span>
            </span>
          </footer>
        </article>
      </div>

      <!-- 视图 B：紧凑等宽台账表 -->
      <div v-else class="proj-table-wrap">
        <table class="proj-table">
          <thead>
            <tr>
              <th>{{ t('projects.table.project') }}</th>
              <th>{{ t('projects.table.stage') }}</th>
              <th>{{ t('projects.table.health') }}</th>
              <th>{{ t('projects.table.affiliation') }}</th>
              <th class="proj-table__num">{{ t('projects.table.deliverables') }}</th>
              <th class="proj-table__num">{{ t('projects.table.targetDate') }}</th>
              <th class="proj-table__num">{{ t('projects.table.progress') }}</th>
              <th class="proj-table__num">{{ t('projects.table.actions') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="proj in filteredProjects"
              :key="proj.id"
              class="proj-table__row"
              @click="openProjectDetail(proj)"
              @contextmenu.prevent.stop="openProjectContextMenu($event, proj)"
            >
              <td>
                <div class="proj-table__title-cell">
                  <span class="today-proj__dot" :class="`today-proj__dot--${cardTone(proj)}`" aria-hidden="true" />
                  <span v-if="proj.code" class="proj-code today-mono">{{ proj.code }}</span>
                  <strong class="proj-table__name">{{ proj.name }}</strong>
                </div>
              </td>
              <td>
                <span class="today-tag">{{ t(`projects.stage.${proj.stage}`) }}</span>
              </td>
              <td>
                <span class="proj-health-pill" :class="`proj-health-pill--${proj.effective_health}`">
                  {{
                    proj.effective_health === 'delayed' && proj.overdue_days > 0
                      ? t('projects.overdueBadge', { n: proj.overdue_days })
                      : t(`projects.health.${proj.effective_health}`)
                  }}
                </span>
              </td>
              <td>
                <span class="proj-table__sub">
                  {{ proj.company_name || t('projects.form.companyDirect') }} ·
                  {{ proj.owner_name || t('projects.form.ownerMeShort') }}
                </span>
              </td>
              <td class="proj-table__num today-mono">
                {{ proj.milestone_done }}/{{ proj.milestone_total }} · {{ proj.task_done }}/{{ proj.task_total }}
              </td>
              <td class="proj-table__num today-mono" :class="{ 'proj-text-danger': proj.overdue_days > 0 }">
                {{ formatShortDate(proj.target_date) }}
              </td>
              <td class="proj-table__num today-mono">
                <div class="proj-table__pct-cell">
                  <span class="proj-bar proj-bar--table">
                    <span
                      class="proj-bar__fill"
                      :class="`proj-bar__fill--${cardTone(proj)}`"
                      :style="{ width: `${proj.effective_progress_pct}%` }"
                    />
                  </span>
                  <span>{{ proj.effective_progress_pct }}%</span>
                </div>
              </td>
              <td class="proj-table__num" @click.stop>
                <q-btn
                  flat
                  dense
                  round
                  size="xs"
                  icon="edit"
                  :aria-label="t('common.edit')"
                  @click="openEditDialog(proj)"
                >
                  <q-tooltip>{{ t('common.edit') }}</q-tooltip>
                </q-btn>
                <q-btn
                  flat
                  dense
                  round
                  size="xs"
                  icon="more_horiz"
                  :aria-label="t('ops.common.more')"
                  @click="onMoreBtnClick($event, proj)"
                />
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <!-- 新建 / 编辑项目弹框 -->
    <ProjectFormDialog
      :open="formOpen"
      :project="editingProject"
      :companies="projStore.companies.value"
      :coding-dirs="projStore.codingDirs.value"
      :owner-options="projStore.ownerOptions.value"
      @close="formOpen = false"
      @submit-create="onSubmitCreate"
      @submit-update="onSubmitUpdate"
    />

    <!-- 延期与风险集中处置弹框 -->
    <ProjectDelayAlertDialog
      :open="riskDialogOpen"
      :items="projStore.delayedOrRiskProjects.value"
      @close="riskDialogOpen = false"
      @inspect="openProjectDetail"
      @extend7d="onExtend7d"
    />

    <!-- 项目详情抽屉 -->
    <ProjectDetailDrawer
      :open="Boolean(detailProject)"
      :project="detailProject"
      :linked-tasks="detailLinkedTasks"
      :busy="Boolean(detailProject && projStore.busyIds.value.has(detailProject.id))"
      @close="closeProjectDetail"
      @edit="openEditDialog"
      @set-stage="onSetStage"
      @set-health="onSetHealth"
      @save-risk-note="onSaveRiskNote"
      @extend7d="onExtend7d"
      @add-milestone="onAddMilestone"
      @toggle-milestone="onToggleMilestone"
      @remove-milestone="onRemoveMilestone"
      @create-task="onOpenCreateTaskForProject"
      @open-task="onOpenLinkedTask"
      @delete="onDeleteProject"
      @say="say"
    />

    <!-- 新建项目任务居中弹框 -->
    <TaskCreateDialog
      :open="createTaskOpen"
      :initial-project-id="createTaskProjectId"
      @close="createTaskOpen = false"
      @created="onTaskCreated"
    />

    <!-- 任务详情抽屉 -->
    <TaskDetailDrawer
      :open="Boolean(inspectTask)"
      :task="inspectTask"
      :run="null"
      :now="now"
      @close="inspectTask = null"
      @changed="onLinkedTaskChanged"
      @updated="inspectTask = $event"
      @say="say"
    />

    <!-- 全局自定义右键菜单 -->
    <AppContextMenu
      :visible="ctxMenu.visible"
      :x="ctxMenu.x"
      :y="ctxMenu.y"
      :title="ctxMenu.project?.name || t('projects.title')"
      :meta="ctxMenu.project ? t(`projects.stage.${ctxMenu.project.stage}`) : ''"
      :items="ctxMenuItems"
      @select="onContextMenuAction"
      @close="ctxMenu.visible = false"
    />
  </q-page>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { useRoute, useRouter } from 'vue-router';
import AppContextMenu, { type AppContextMenuItem } from '../components/common/AppContextMenu.vue';
import AppSelect, { type AppSelectOption } from '../components/common/AppSelect.vue';
import TaskCreateDialog from '../components/tasks/TaskCreateDialog.vue';
import ProjectDetailDrawer from '../components/today/ProjectDetailDrawer.vue';
import { shouldAllowNativeContextMenu } from '../composables/useContextMenuGuard';
import { openAssign } from '../features/conversations/assign';
import type { CreateOfficeProjectInput, UpdateOfficeProjectPatch } from '../features/office/api';
import type {
  OfficeProjectHealth,
  OfficeProjectMilestoneRow,
  OfficeProjectRow,
  OfficeProjectStage,
  OfficeTaskRow,
} from '../features/office/types';
import ProjectDelayAlertDialog from '../features/projects/components/ProjectDelayAlertDialog.vue';
import ProjectFormDialog from '../features/projects/components/ProjectFormDialog.vue';
import { formatShortDate, PROJECT_HEALTHS, PROJECT_STAGES } from '../features/projects/model';
import { useProjects } from '../features/projects/useProjects';
import TaskDetailDrawer from '../features/tasks/components/TaskDetailDrawer.vue';
import { parseKratosApiError } from '../utils/kratosError';

const { t } = useI18n();
const route = useRoute();
const router = useRouter();

const nowIso = ref(new Date().toISOString());
const now = computed(() => new Date(nowIso.value));
let clockTimer: ReturnType<typeof setInterval> | null = null;

const projStore = useProjects(() => now.value);

const stageFilter = ref<OfficeProjectStage | ''>('');
const healthFilter = ref<OfficeProjectHealth | ''>('');
const companyFilter = ref('');
const healthSelectOptions = computed<AppSelectOption[]>(() => [
  { value: '', label: t('projects.allHealth') },
  ...PROJECT_HEALTHS.map((hl) => ({
    value: hl,
    label: t(`projects.health.${hl}`),
  })),
]);
const companySelectOptions = computed<AppSelectOption[]>(() => [
  { value: '', label: t('projects.allCompanies') },
  ...companyChoices.value.map((comp) => ({
    value: comp,
    label: comp,
  })),
]);
const keyword = ref('');
const viewMode = ref<'cards' | 'table'>('cards');

const formOpen = ref(false);
const editingProject = ref<OfficeProjectRow | null>(null);
const riskDialogOpen = ref(false);
const detailId = ref('');
const detailLinkedTasks = ref<OfficeTaskRow[]>([]);

const createTaskOpen = ref(false);
const createTaskProjectId = ref('');
const inspectTask = ref<OfficeTaskRow | null>(null);

const feedback = reactive({ text: '', error: false, link: '' });
let sayTimer: ReturnType<typeof setTimeout> | undefined;

function say(text: string, error = false, link = '') {
  feedback.text = text;
  feedback.error = error;
  feedback.link = link;
  clearTimeout(sayTimer);
  sayTimer = setTimeout(() => (feedback.text = ''), error ? 10_000 : 5_000);
}

const detailProject = computed<OfficeProjectRow | null>(
  () => projStore.projects.value.find((p) => p.id === detailId.value) ?? null,
);

watch(detailId, async (id) => {
  if (!id) {
    detailLinkedTasks.value = [];
    return;
  }
  detailLinkedTasks.value = await projStore.fetchLinkedTasks(id);
});

watch(
  () => route.query.project,
  (q) => {
    const pid = typeof q === 'string' ? q.trim() : '';
    if (pid) detailId.value = pid;
  },
  { immediate: true },
);

const companyChoices = computed(() => {
  const names = new Set<string>();
  for (const c of projStore.companies.value) {
    if (c.name) names.add(c.name);
  }
  for (const p of projStore.projects.value) {
    if (p.company_name) names.add(p.company_name);
  }
  return [...names];
});

const filteredProjects = computed(() => {
  const kw = keyword.value.trim().toLowerCase();
  return projStore.projects.value.filter((p) => {
    if (stageFilter.value && p.stage !== stageFilter.value) return false;
    if (healthFilter.value && p.effective_health !== healthFilter.value) return false;
    if (companyFilter.value && p.company_name !== companyFilter.value) return false;
    if (kw) {
      const hay = `${p.code} ${p.name} ${p.goal} ${p.risk_note} ${p.company_name} ${p.owner_name}`.toLowerCase();
      if (!hay.includes(kw)) return false;
    }
    return true;
  });
});

const summaryCards = computed(() => {
  const s = projStore.summary.value;
  const ready = projStore.status.value === 'ok';
  const riskTotal = s.delayed + s.atRisk;
  return [
    {
      key: 'active',
      icon: 'rocket_launch',
      label: t('projects.summary.active'),
      value: ready ? String(s.active) : '—',
      warn: false,
      active: stageFilter.value === 'active' && healthFilter.value === '',
      sub: t('projects.summary.activeSub', { total: s.total }),
      onClick: () => {
        stageFilter.value = stageFilter.value === 'active' ? '' : 'active';
        healthFilter.value = '';
      },
    },
    {
      key: 'risk',
      icon: 'warning_amber',
      label: t('projects.summary.riskDelayed'),
      value: ready ? String(s.delayed) : '—',
      warn: riskTotal > 0,
      active: healthFilter.value === 'delayed',
      sub:
        riskTotal > 0
          ? t('projects.summary.riskDelayedSub', { delayed: s.delayed, risk: s.atRisk })
          : t('projects.summary.riskNone'),
      onClick: () => {
        healthFilter.value = healthFilter.value === 'delayed' ? '' : 'delayed';
        stageFilter.value = '';
      },
    },
    {
      key: 'planningReview',
      icon: 'fact_check',
      label: t('projects.summary.planningReview'),
      value: ready ? String(s.planning + s.review) : '—',
      warn: s.review > 0,
      active: stageFilter.value === 'planning' || stageFilter.value === 'review',
      sub: t('projects.summary.planningReviewSub', { planning: s.planning, review: s.review }),
      onClick: () => {
        stageFilter.value = stageFilter.value === 'review' ? 'planning' : 'review';
        healthFilter.value = '';
      },
    },
    {
      key: 'completed',
      icon: 'task_alt',
      label: t('projects.summary.completed'),
      value: ready ? String(s.completed) : '—',
      warn: false,
      active: stageFilter.value === 'completed',
      sub: t('projects.summary.completedSub', { paused: s.paused }),
      onClick: () => {
        stageFilter.value = stageFilter.value === 'completed' ? '' : 'completed';
        healthFilter.value = '';
      },
    },
  ];
});

function cardTone(proj: OfficeProjectRow): 'delayed' | 'at_risk' | 'completed' | 'paused' | 'review' | 'active' {
  if (proj.stage === 'completed') return 'completed';
  if (proj.stage === 'paused') return 'paused';
  if (proj.effective_health === 'delayed') return 'delayed';
  if (proj.effective_health === 'at_risk') return 'at_risk';
  if (proj.stage === 'review') return 'review';
  return 'active';
}

function resetFilters() {
  stageFilter.value = '';
  healthFilter.value = '';
  companyFilter.value = '';
  keyword.value = '';
}

function onRefresh() {
  void projStore.load();
  if (detailId.value) {
    void projStore.fetchLinkedTasks(detailId.value).then((rows) => (detailLinkedTasks.value = rows));
  }
}

function openCreateDialog() {
  editingProject.value = null;
  formOpen.value = true;
}

function openEditDialog(proj: OfficeProjectRow) {
  editingProject.value = proj;
  formOpen.value = true;
}

function openProjectDetail(proj: OfficeProjectRow) {
  detailId.value = proj.id;
}

function closeProjectDetail() {
  detailId.value = '';
  if (route.query.project) {
    void router.replace({ query: { ...route.query, project: undefined } });
  }
}

async function onSubmitCreate(input: CreateOfficeProjectInput, done: (err?: unknown) => void) {
  try {
    const created = await projStore.create(input);
    done();
    say(t('projects.createdToast', { name: created.name }));
  } catch (err) {
    done(err);
  }
}

async function onSubmitUpdate(id: string, patch: UpdateOfficeProjectPatch, done: (err?: unknown) => void) {
  try {
    const updated = await projStore.update(id, patch);
    done();
    say(t('projects.updatedToast', { name: updated.name }));
  } catch (err) {
    done(err);
  }
}

async function onSetStage(proj: OfficeProjectRow, stage: OfficeProjectStage) {
  try {
    await projStore.setStage(proj.id, { stage });
    say(t('projects.stageChangedToast', { name: proj.name, stage: t(`projects.stage.${stage}`) }));
  } catch (err) {
    say(parseKratosApiError(err).message || t('today.projects.failed'), true);
  }
}

async function onSetHealth(proj: OfficeProjectRow, health: OfficeProjectHealth) {
  try {
    await projStore.setStage(proj.id, { health });
    say(t('projects.healthChangedToast', { name: proj.name, health: t(`projects.health.${health}`) }));
  } catch (err) {
    say(parseKratosApiError(err).message || t('today.projects.failed'), true);
  }
}

async function onSaveRiskNote(proj: OfficeProjectRow, riskNote: string) {
  try {
    await projStore.setStage(proj.id, { risk_note: riskNote });
    say(t('projects.updatedToast', { name: proj.name }));
  } catch (err) {
    say(parseKratosApiError(err).message || t('today.projects.failed'), true);
  }
}

async function onExtend7d(proj: OfficeProjectRow) {
  try {
    const base = proj.target_date ? new Date(proj.target_date) : new Date();
    const anchor = base.getTime() < Date.now() ? new Date() : base;
    anchor.setDate(anchor.getDate() + 7);
    anchor.setHours(18, 0, 0, 0);
    await projStore.setStage(proj.id, {
      target_date: anchor.toISOString(),
      health: 'on_track',
    });
    say(t('projects.extendedToast', { name: proj.name }));
  } catch (err) {
    say(parseKratosApiError(err).message || t('today.projects.failed'), true);
  }
}

async function onAddMilestone(proj: OfficeProjectRow, title: string, targetIso: string) {
  try {
    await projStore.addMilestone(proj.id, title, targetIso);
  } catch (err) {
    say(parseKratosApiError(err).message || t('today.projects.failed'), true);
  }
}

async function onToggleMilestone(proj: OfficeProjectRow, ms: OfficeProjectMilestoneRow, done: boolean) {
  try {
    await projStore.toggleMilestone(proj.id, ms, done);
  } catch (err) {
    say(parseKratosApiError(err).message || t('today.projects.failed'), true);
  }
}

async function onRemoveMilestone(proj: OfficeProjectRow, milestoneId: string) {
  try {
    await projStore.removeMilestone(proj.id, milestoneId);
  } catch (err) {
    say(parseKratosApiError(err).message || t('today.projects.failed'), true);
  }
}

async function onDeleteProject(proj: OfficeProjectRow) {
  try {
    await projStore.remove(proj.id);
    if (detailId.value === proj.id) closeProjectDetail();
    say(t('projects.deletedToast', { name: proj.name }));
  } catch (err) {
    say(parseKratosApiError(err).message || t('today.projects.failed'), true);
  }
}

function onOpenCreateTaskForProject(proj: OfficeProjectRow) {
  createTaskProjectId.value = proj.id;
  createTaskOpen.value = true;
}

async function onTaskCreated(payload: { task: OfficeTaskRow; dispatched: boolean; link?: string; warning?: string }) {
  if (payload.warning) {
    say(t('taskBoard.dispatch.failed', { message: payload.warning }), true, payload.link || '');
  } else if (payload.dispatched) {
    say(t('taskBoard.dispatch.ok', { name: payload.task.assignee_name || 'AI' }), false, payload.link || '');
  } else {
    say(t('taskBoard.createDialog.created', { title: payload.task.title }));
  }
  await projStore.load();
  if (detailId.value) {
    detailLinkedTasks.value = await projStore.fetchLinkedTasks(detailId.value);
  }
}

function onOpenLinkedTask(task: OfficeTaskRow) {
  inspectTask.value = task;
}

async function onLinkedTaskChanged() {
  await projStore.load();
  if (detailId.value) {
    detailLinkedTasks.value = await projStore.fetchLinkedTasks(detailId.value);
  }
}

// ——— 全局拦截原生右键菜单并定制业务菜单（#18） ———
const ctxMenu = ref<{ visible: boolean; x: number; y: number; project: OfficeProjectRow | null }>({
  visible: false,
  x: 0,
  y: 0,
  project: null,
});

function onPageContextMenu(event: MouseEvent) {
  if (shouldAllowNativeContextMenu(event)) return;
  event.preventDefault();
  ctxMenu.value = { visible: true, x: event.clientX, y: event.clientY, project: null };
}

function openProjectContextMenu(event: MouseEvent, proj: OfficeProjectRow) {
  ctxMenu.value = { visible: true, x: event.clientX, y: event.clientY, project: proj };
}

function onMoreBtnClick(event: Event, proj: OfficeProjectRow) {
  const el = event.currentTarget as HTMLElement | null;
  const rect = el?.getBoundingClientRect();
  const x = rect ? Math.round(rect.right) : 0;
  const y = rect ? Math.round(rect.bottom + 4) : 0;
  ctxMenu.value = { visible: true, x, y, project: proj };
}

const ctxMenuItems = computed<AppContextMenuItem[]>(() => {
  const p = ctxMenu.value.project;
  if (!p) {
    return [
      { key: 'newProject', label: t('projects.newProject'), icon: 'add' },
      { key: 'refresh', label: t('workbenchCtx.refresh'), icon: 'refresh', dividerBefore: true },
    ];
  }
  const items: AppContextMenuItem[] = [
    { key: 'openDetail', label: t('workbenchCtx.openDetail'), icon: 'visibility' },
    { key: 'editProject', label: t('common.edit'), icon: 'edit' },
    { key: 'newProjectTask', label: t('today.projects.createProjectTask'), icon: 'add_task', dividerBefore: true },
    { key: 'dispatchAi', label: t('projects.actions.dispatchAi'), icon: 'smart_toy' },
  ];
  if (p.stage !== 'active') {
    items.push({
      key: 'stage:active',
      label: t('projects.actions.startActive'),
      icon: 'play_arrow',
      dividerBefore: true,
    });
  }
  if (p.stage === 'active') {
    items.push({
      key: 'stage:review',
      label: t('projects.actions.submitReview'),
      icon: 'rate_review',
      dividerBefore: true,
    });
  }
  if (p.stage !== 'completed') {
    items.push({ key: 'stage:completed', label: t('projects.actions.markCompleted'), icon: 'task_alt' });
  }
  if (p.stage !== 'paused' && p.stage !== 'completed') {
    items.push({ key: 'stage:paused', label: t('projects.actions.pauseProject'), icon: 'pause_circle_outline' });
  }
  if (p.effective_health !== 'delayed' && p.stage !== 'completed') {
    items.push({
      key: 'health:delayed',
      label: t('projects.actions.markDelayed'),
      icon: 'warning_amber',
      dividerBefore: true,
    });
  } else if (p.effective_health === 'delayed') {
    items.push({ key: 'extend7d', label: t('projects.actions.extend7d'), icon: 'update', dividerBefore: true });
    items.push({ key: 'health:on_track', label: t('projects.actions.markOnTrack'), icon: 'check_circle_outline' });
  }
  if (p.repo_path) {
    items.push({ key: 'copyPath', label: t('workbenchCtx.copyPath'), icon: 'content_copy', dividerBefore: true });
  }
  items.push({
    key: 'deleteProject',
    label: t('projects.actions.deleteProject'),
    icon: 'delete_outline',
    danger: true,
    dividerBefore: true,
  });
  return items;
});

function onContextMenuAction(action: string) {
  const p = ctxMenu.value.project;
  if (action === 'newProject') {
    openCreateDialog();
    return;
  }
  if (action === 'refresh') {
    onRefresh();
    return;
  }
  if (!p) return;

  if (action === 'openDetail') openProjectDetail(p);
  else if (action === 'editProject') openEditDialog(p);
  else if (action === 'newProjectTask') onOpenCreateTaskForProject(p);
  else if (action === 'dispatchAi') {
    openAssign({
      to: p.owner_kind === 'agent' && p.owner_id ? 'agent' : undefined,
      prefer: p.owner_kind === 'agent' && p.owner_id ? `agent:${p.owner_id}` : undefined,
      text: `[${p.name}] `,
    });
  } else if (action.startsWith('stage:')) {
    void onSetStage(p, action.slice(6) as OfficeProjectStage);
  } else if (action.startsWith('health:')) {
    void onSetHealth(p, action.slice(7) as OfficeProjectHealth);
  } else if (action === 'extend7d') {
    void onExtend7d(p);
  } else if (action === 'copyPath' && p.repo_path) {
    void navigator.clipboard?.writeText(p.repo_path).then(() => say(t('workbenchCtx.copied')));
  } else if (action === 'deleteProject') {
    void onDeleteProject(p);
  }
}

onMounted(() => {
  void projStore.load();
  clockTimer = setInterval(() => (nowIso.value = new Date().toISOString()), 60_000);
});

onUnmounted(() => {
  if (clockTimer) clearInterval(clockTimer);
  clearTimeout(sayTimer);
});
</script>
