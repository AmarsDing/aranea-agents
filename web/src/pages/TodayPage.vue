<template>
  <!--
    工作台 · 今日：一屏三列。
      顶部四张摘要卡：待我处理 / 今天到期 / 进行中 / 今天完成（AI · 我 · 花费）
      左列：动态任务舱（待我处理 + 检视台）
      中列：项目面板（研发项目 + 业务公司）+ 我的任务（弹框新建 + 优化卡片）
      右列：一周日程（周条 + 农历 + 当日日程）+ 进行中（交办中 + 我在做）
  -->
  <q-page
    class="app-standard-page today-page"
    :class="{
      'today-page--onboarding': onboarding.visible.value,
      'today-page--mission-focus': missionFocus,
    }"
    @contextmenu="onPageContextMenu"
  >
    <p
      class="today-live"
      :class="{ 'today-live--on': feedback.text }"
      :role="feedback.error ? 'alert' : 'status'"
      aria-live="polite"
    >
      {{ feedback.text }}
      <router-link v-if="feedback.link" class="today-link" :to="feedback.link">{{
        t('today.command.openSession')
      }}</router-link>
    </p>

    <TodayOnboardingCard
      v-if="onboarding.visible.value"
      :steps="onboarding.steps.value"
      :dismissed="onboarding.dismissed.value"
      @dismiss="onboarding.dismiss()"
      @action="onOnboardingAction"
    />

    <div class="today-sum">
      <router-link
        v-for="card in summary"
        :key="card.key"
        class="today-sum__card"
        :to="card.to"
        @contextmenu.prevent.stop="openSummaryContextMenu($event, card)"
      >
        <span class="today-sum__icon"><q-icon :name="card.icon" size="20px" aria-hidden="true" /></span>
        <span class="today-sum__top">
          {{ card.label }}
          <strong class="today-sum__num today-mono" :class="{ 'today-sum__num--warn': card.warn }">{{
            card.value
          }}</strong>
        </span>
        <span class="today-sum__sub">{{ card.sub }}</span>
      </router-link>
    </div>

    <div class="today-grid">
      <TodayMissionPanel
        ref="missionEl"
        class="today-panel"
        :missions="liveMission.missions.value"
        :inbox-rows="inbox.rows.value"
        :inbox-total="inbox.total.value"
        :loaded="inbox.loaded.value"
        :failed="inbox.failed.value"
        :degraded="inbox.degraded.value"
        :busy-ids="inbox.busyIds.value"
        :task-busy-ids="side.taskBusy.value"
        :ws-connected="liveMission.wsConnected.value"
        :paused="liveMission.streamPaused.value"
        :demo-mode="liveMission.demoMode.value"
        :focus-mode="missionFocus"
        :pulse-tick="liveMission.pulseTick.value"
        :loading-trace-key="liveMission.traceLoadingKey.value"
        :steer-busy="steerBusy"
        @decide="onDecide"
        @batch="onBatch"
        @accept-delegated="onAccept"
        @inspect="onMissionInspect"
        @steer="onMissionSteer"
        @toggle-pause="onToggleMissionPause"
        @toggle-demo="onToggleMissionDemo"
        @toggle-focus="onToggleMissionFocus"
        @retry-sim="onRetryMissionSim"
        @retry-mission="onRetryMission"
        @stop-mission="onStopMission"
        @reassign-mission="onReassignMission"
        @open-chat="onOpenMissionChat"
        @open-detail="onOpenMissionDetail"
        @confirm-gate="onConfirmMissionGate"
        @item-contextmenu="openMissionContextMenu"
      />
      <div class="today-side">
        <TodayProjects
          class="today-panel"
          :projects="projStore.projects.value"
          :status="projStore.status.value"
          @open="openProjectDetail"
          @create="openCreateProject"
          @refresh="projStore.load()"
          @item-contextmenu="openProjectContextMenu"
        />
        <TodayTasks
          class="today-panel"
          part="tasks"
          v-bind="taskProps"
          @create="openCreateTask()"
          @open="openTask"
          @complete="onComplete"
          @move="onMove"
          @dispatch="onDispatch"
          @undo="onUndo"
          @dismiss-note="side.dismissNote($event.id)"
          @item-contextmenu="openTaskContextMenu"
          @panel-contextmenu="openTasksPanelContextMenu"
        />
      </div>
      <div class="today-side">
        <TodayWeekSchedule
          ref="weekEl"
          class="today-panel"
          :now="now"
          @day-contextmenu="openWeekDayContextMenu"
          @event-contextmenu="openWeekEventContextMenu"
          @say="say"
        />
        <TodayTasks
          class="today-panel"
          part="delegated"
          v-bind="taskProps"
          @open="openTask"
          @complete="onComplete"
          @move="onMove"
          @dispatch="onDispatch"
          @accept="onAccept"
          @item-contextmenu="openTaskContextMenu"
        />
      </div>
    </div>

    <TaskCreateDialog
      :open="createTaskOpen"
      :initial-prefix="createTaskPrefix"
      :initial-project-id="createTaskProjectId"
      @close="createTaskOpen = false"
      @created="onTaskCreated"
    />

    <TaskDetailDrawer
      :open="Boolean(detailTask)"
      :task="detailTask"
      :run="detailRun"
      :now="now"
      @close="detailId = ''"
      @changed="onTaskChangedInDrawer"
      @updated="lastDetail = $event"
      @say="say"
    />

    <CodingTaskDetailDrawer
      :open="Boolean(codingDetailId)"
      :task-id="codingDetailId"
      :run="codingDetailRun"
      @close="codingDetailId = ''"
      @changed="onTaskChangedInDrawer"
      @say="say"
    />

    <ProjectFormDialog
      :open="projectFormOpen"
      :project="editingProject"
      :companies="projStore.companies.value"
      :coding-dirs="projStore.codingDirs.value"
      :owner-options="projStore.ownerOptions.value"
      @close="projectFormOpen = false"
      @submit-create="onProjectSubmitCreate"
      @submit-update="onProjectSubmitUpdate"
    />

    <ProjectDetailDrawer
      :open="Boolean(detailProject)"
      :project="detailProject"
      :linked-tasks="detailProjectTasks"
      :busy="Boolean(detailProject && projStore.busyIds.value.has(detailProject.id))"
      @close="detailProjectId = ''"
      @edit="openEditProject"
      @set-stage="onProjectSetStage"
      @set-health="onProjectSetHealth"
      @save-risk-note="onProjectSaveRiskNote"
      @extend7d="onProjectExtend7d"
      @add-milestone="onProjectAddMilestone"
      @toggle-milestone="onProjectToggleMilestone"
      @remove-milestone="onProjectRemoveMilestone"
      @create-task="openCreateTaskForProject"
      @open-task="onOpenTaskFromProject"
      @delete="onProjectDelete"
      @say="say"
    />

    <AppContextMenu
      :visible="ctxMenu.visible"
      :x="ctxMenu.x"
      :y="ctxMenu.y"
      :title="ctxMenuTitle"
      :meta="ctxMenuMeta"
      :items="ctxMenuItems"
      @select="onContextMenuAction"
      @close="closeContextMenu"
    />
  </q-page>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue';
import { Notify } from 'quasar';
import { useRouter } from 'vue-router';
import { useI18n } from 'vue-i18n';
import ProjectDetailDrawer from '../components/today/ProjectDetailDrawer.vue';
import TodayMissionPanel from '../components/today/TodayMissionPanel.vue';
import TodayOnboardingCard from '../components/today/TodayOnboardingCard.vue';
import TodayProjects from '../components/today/TodayProjects.vue';
import TodayTasks, { type TodayTaskContextTarget } from '../components/today/TodayTasks.vue';
import TodayWeekSchedule from '../components/today/TodayWeekSchedule.vue';
import TaskCreateDialog from '../components/tasks/TaskCreateDialog.vue';
import AppContextMenu, { type AppContextMenuItem } from '../components/common/AppContextMenu.vue';
import { shouldAllowNativeContextMenu } from '../composables/useContextMenuGuard';
import CodingTaskDetailDrawer from '../features/tasks/components/CodingTaskDetailDrawer.vue';
import TaskDetailDrawer from '../features/tasks/components/TaskDetailDrawer.vue';
import { openAssign } from '../features/conversations/assign';
import type { InboxAction, InboxItemRow } from '../features/approval/api';
import type { CreateOfficeProjectInput, UpdateOfficeProjectPatch } from '../features/office/api';
import type {
  OfficeEventRow,
  OfficeProjectHealth,
  OfficeProjectMilestoneRow,
  OfficeProjectRow,
  OfficeProjectStage,
  OfficeTaskRow,
} from '../features/office/types';
import ProjectFormDialog from '../features/projects/components/ProjectFormDialog.vue';
import { filterTasksForProject } from '../features/projects/model';
import { useProjects } from '../features/projects/useProjects';
import type { BoardColumn } from '../features/tasks/board';
import { useTaskDispatch } from '../features/tasks/useTaskDispatch';
import type { Recipient } from '../features/today/command';
import type { MissionAgentNode, MissionItem } from '../features/today/liveMission';
import { batchableLowRisk, clock, dayBounds, inboxHeadline, type DelegatedRow } from '../features/today/logic';
import { COMMAND_DONE_EVENT, type CommandDoneDetail } from '../features/today/useCommandRunner';
import { useInbox } from '../features/today/useInbox';
import { useLiveMission } from '../features/today/useLiveMission';
import { useTodayOnboarding, type OnboardingStep } from '../features/today/useTodayOnboarding';
import { useTodaySide } from '../features/today/useTodaySide';
import { formatUsdCompact } from '../features/usage/moneyFormat';
import { parseKratosApiError } from '../utils/kratosError';

const { t } = useI18n();
const router = useRouter();
const inbox = useInbox();
const side = useTodaySide();
const liveMission = useLiveMission({
  inboxRows: inbox.rows,
  delegatedRows: side.delegated,
  refreshUpstream: () => Promise.all([inbox.refresh(), side.loadDelegated()]),
  t: (key: string) => t(key),
});
const { dispatch } = useTaskDispatch();
const hasLocalActivity = computed(
  () => side.tasks.value.length > 0 || side.delegated.value.length > 0 || side.aiTasks.value.length > 0,
);
const onboarding = useTodayOnboarding(hasLocalActivity);

function onOnboardingAction(step: OnboardingStep) {
  if (step.actionKind === 'delegate') {
    openAssign({});
    return;
  }
  if (step.to) void router.push(step.to);
}

const missionEl = ref<{ focusList: () => void; selectInboxId: (id: string) => void } | null>(null);
const weekEl = ref<{
  openQuickAdd: (dateKey: string) => void;
  refresh: () => Promise<void>;
  toggleDone: (ev: OfficeEventRow) => Promise<void>;
} | null>(null);

const missionFocus = ref(false);
const steerBusy = ref(false);
const createTaskOpen = ref(false);
const createTaskPrefix = ref('');
const createTaskProjectId = ref('');
const projectFormOpen = ref(false);
const editingProject = ref<OfficeProjectRow | null>(null);
const detailProjectId = ref('');
const fetchedProjectTasks = ref<OfficeTaskRow[]>([]);
const feedback = reactive({ text: '', error: false, link: '' });
const lastDone = ref<OfficeTaskRow | null>(null);
const allActiveOfficeTasks = computed(() => [...side.tasks.value, ...side.aiTasks.value]);

function openCreateTask(prefix = '', projectId = '') {
  createTaskPrefix.value = prefix;
  createTaskProjectId.value = projectId;
  createTaskOpen.value = true;
}

function openCreateTaskForProject(project: OfficeProjectRow) {
  openCreateTask('', project.id);
}

function onOpenTaskFromProject(task: OfficeTaskRow) {
  detailProjectId.value = '';
  openTask(task);
}

const nowIso = ref(new Date().toISOString());
const now = computed(() => new Date(nowIso.value));
const projStore = useProjects(() => now.value);

const detailProject = computed<OfficeProjectRow | null>(
  () => projStore.projects.value.find((p) => p.id === detailProjectId.value) ?? null,
);

const detailProjectTasks = computed<OfficeTaskRow[]>(() => {
  if (!detailProject.value) return [];
  if (fetchedProjectTasks.value.length > 0) return fetchedProjectTasks.value;
  return filterTasksForProject(detailProject.value, allActiveOfficeTasks.value);
});

watch(detailProjectId, async (pid) => {
  if (!pid) {
    fetchedProjectTasks.value = [];
    return;
  }
  fetchedProjectTasks.value = await projStore.fetchLinkedTasks(pid);
});

function openProjectDetail(project: OfficeProjectRow) {
  detailProjectId.value = project.id;
}

function openCreateProject() {
  editingProject.value = null;
  projectFormOpen.value = true;
}

function openEditProject(project: OfficeProjectRow) {
  editingProject.value = project;
  projectFormOpen.value = true;
}

async function onProjectSubmitCreate(input: CreateOfficeProjectInput, done: (err?: unknown) => void) {
  try {
    const created = await projStore.create(input);
    done();
    say(t('projects.createdToast', { name: created.name }));
  } catch (err) {
    done(err);
  }
}

async function onProjectSubmitUpdate(id: string, patch: UpdateOfficeProjectPatch, done: (err?: unknown) => void) {
  try {
    const updated = await projStore.update(id, patch);
    done();
    say(t('projects.updatedToast', { name: updated.name }));
  } catch (err) {
    done(err);
  }
}

async function onProjectSetStage(proj: OfficeProjectRow, stage: OfficeProjectStage) {
  try {
    await projStore.setStage(proj.id, { stage });
    say(t('projects.stageChangedToast', { name: proj.name, stage: t(`projects.stage.${stage}`) }));
  } catch (err) {
    say(parseKratosApiError(err).message || t('today.projects.failed'), true);
  }
}

async function onProjectSetHealth(proj: OfficeProjectRow, health: OfficeProjectHealth) {
  try {
    await projStore.setStage(proj.id, { health });
    say(t('projects.healthChangedToast', { name: proj.name, health: t(`projects.health.${health}`) }));
  } catch (err) {
    say(parseKratosApiError(err).message || t('today.projects.failed'), true);
  }
}

async function onProjectSaveRiskNote(proj: OfficeProjectRow, riskNote: string) {
  try {
    await projStore.setStage(proj.id, { risk_note: riskNote });
    say(t('projects.updatedToast', { name: proj.name }));
  } catch (err) {
    say(parseKratosApiError(err).message || t('today.projects.failed'), true);
  }
}

async function onProjectExtend7d(proj: OfficeProjectRow) {
  try {
    const base = proj.target_date ? new Date(proj.target_date) : new Date();
    const anchor = base.getTime() < Date.now() ? new Date() : base;
    anchor.setDate(anchor.getDate() + 7);
    anchor.setHours(18, 0, 0, 0);
    await projStore.setStage(proj.id, { target_date: anchor.toISOString(), health: 'on_track' });
    say(t('projects.extendedToast', { name: proj.name }));
  } catch (err) {
    say(parseKratosApiError(err).message || t('today.projects.failed'), true);
  }
}

async function onProjectAddMilestone(proj: OfficeProjectRow, title: string, targetIso: string) {
  try {
    await projStore.addMilestone(proj.id, title, targetIso);
  } catch (err) {
    say(parseKratosApiError(err).message || t('today.projects.failed'), true);
  }
}

async function onProjectToggleMilestone(proj: OfficeProjectRow, ms: OfficeProjectMilestoneRow, done: boolean) {
  try {
    await projStore.toggleMilestone(proj.id, ms, done);
  } catch (err) {
    say(parseKratosApiError(err).message || t('today.projects.failed'), true);
  }
}

async function onProjectRemoveMilestone(proj: OfficeProjectRow, milestoneId: string) {
  try {
    await projStore.removeMilestone(proj.id, milestoneId);
  } catch (err) {
    say(parseKratosApiError(err).message || t('today.projects.failed'), true);
  }
}

async function onProjectDelete(proj: OfficeProjectRow) {
  try {
    await projStore.remove(proj.id);
    if (detailProjectId.value === proj.id) detailProjectId.value = '';
    say(t('projects.deletedToast', { name: proj.name }));
  } catch (err) {
    say(parseKratosApiError(err).message || t('today.projects.failed'), true);
  }
}

function onTaskChangedInDrawer() {
  void side.refresh();
  void projStore.load();
}

let clockTimer: ReturnType<typeof setInterval> | null = null;
onMounted(() => {
  void projStore.load();
  clockTimer = setInterval(() => (nowIso.value = new Date().toISOString()), 60_000);
  window.addEventListener(COMMAND_DONE_EVENT, onCommandDone);
});
onUnmounted(() => {
  if (clockTimer) clearInterval(clockTimer);
  window.removeEventListener(COMMAND_DONE_EVENT, onCommandDone);
});
const headline = computed(() => inboxHeadline(inbox.rows.value, inbox.total.value, now.value));

type SummaryCard = {
  key: string;
  to: string;
  icon: string;
  label: string;
  value: string;
  warn: boolean;
  sub: string;
};

// 四张摘要卡：待我处理 / 今天到期 / 进行中 / 今天完成
const summary = computed<SummaryCard[]>(() => {
  const { total, dueToday, highRisk } = headline.value;
  const end = dayBounds(now.value).end.getTime();
  const nextDue = inbox.rows.value
    .filter((row) => row.due_at && new Date(row.due_at).getTime() < end)
    .sort((a, b) => new Date(a.due_at).getTime() - new Date(b.due_at).getTime())[0];
  const counts = side.delegatedCounts.value;
  const done = side.doneToday.value;
  const doneReady = done.status === 'ok';
  const doneCost = done.costReady && done.costMicroUsd > 0 ? formatUsdCompact(done.costMicroUsd) : '';
  return [
    {
      key: 'inbox',
      to: '/approvals',
      icon: 'inbox',
      label: t('today.inbox.title'),
      value: inbox.loaded.value ? String(total) : '—',
      warn: total > 0,
      sub: total === 0 ? t('today.summary.inboxNone') : t('today.summary.inboxSub', { high: highRisk }),
    },
    {
      key: 'due',
      to: '/schedule',
      icon: 'schedule',
      label: t('today.summary.due'),
      value: inbox.loaded.value ? String(dueToday) : '—',
      warn: dueToday > 0,
      sub: nextDue
        ? t('today.summary.dueSub', { time: clock(nextDue.due_at), title: nextDue.title || nextDue.summary })
        : t('today.summary.dueNone'),
    },
    {
      key: 'delegated',
      to: '/tasks',
      icon: 'sync',
      label: t('today.delegated.title'),
      value:
        side.delegatedStatus.value === 'ok'
          ? String(side.delegated.value.length + side.tasks.value.filter((task) => task.status === 'doing').length)
          : '—',
      warn: counts.stuck + counts.review > 0,
      sub: t('today.summary.delegatedSub', { stuck: counts.stuck, review: counts.review }),
    },
    {
      key: 'doneToday',
      to: '/tasks',
      icon: 'check_circle_outline',
      label: t('today.summary.doneToday'),
      value: doneReady ? String(done.total) : '—',
      warn: false,
      sub: !doneReady
        ? t('today.summary.doneLoading')
        : doneCost
          ? t('today.summary.doneSubCost', { ai: done.ai, me: done.me, cost: doneCost })
          : t('today.summary.doneSub', { ai: done.ai, me: done.me }),
    },
  ];
});

// 两块任务列表共用的入参
const taskProps = computed(() => ({
  tasks: side.tasks.value,
  tasksStatus: side.tasksStatus.value,
  taskBusy: side.taskBusy.value,
  lastDone: lastDone.value,
  notes: side.notes.value,
  delegated: side.delegated.value,
  aiTasks: side.aiTasks.value,
  delegatedStatus: side.delegatedStatus.value,
  now: now.value,
}));

// ——— 任务详情抽屉 ———
const detailId = ref('');
const codingDetailId = ref('');
const lastDetail = ref<OfficeTaskRow | null>(null);
const detailTask = computed(() => {
  const hit = [...side.tasks.value, ...side.aiTasks.value].find((task) => task.id === detailId.value);
  return hit ?? (lastDetail.value?.id === detailId.value ? lastDetail.value : null);
});
watch(detailTask, (task) => {
  if (task) lastDetail.value = task;
});
const detailRun = computed(
  () => side.delegated.value.find((row) => row.officeTaskId && row.officeTaskId === detailId.value) ?? null,
);
const codingDetailRun = computed(
  () =>
    side.delegated.value.find(
      (row) => !row.officeTaskId && (row.codingTaskId === codingDetailId.value || row.id === codingDetailId.value),
    ) ?? null,
);
function openTask(task: OfficeTaskRow | null) {
  if (task) {
    codingDetailId.value = '';
    detailId.value = task.id;
  }
}

function onTaskCreated(payload: { task: OfficeTaskRow; dispatched: boolean; link?: string; warning?: string }) {
  if (payload.warning) {
    say(t('taskBoard.dispatch.failed', { message: payload.warning }), true, payload.link || '');
  } else if (payload.dispatched) {
    say(t('taskBoard.dispatch.ok', { name: payload.task.assignee_name || 'AI' }), false, payload.link || '');
  } else {
    say(t('taskBoard.createDialog.created', { title: payload.task.title }));
  }
  void side.refresh();
  void projStore.load();
}

async function onMove(task: OfficeTaskRow, to: BoardColumn) {
  const status = to === 'doing' ? 'doing' : to === 'done' ? 'done' : 'open';
  const error = await side.setTaskStatus(task.id, status);
  if (error) say(t('today.tasks.saveFailed', { message: error }), true);
  else if (status === 'done') {
    lastDone.value = task;
    void side.loadDoneToday();
  }
}

async function onDispatch(task: OfficeTaskRow, recipient: Recipient) {
  say(t('taskBoard.dispatch.sending', { name: recipient.name }));
  const outcome = await dispatch(task, recipient);
  if (outcome.ok)
    say(
      outcome.task ? t('taskBoard.dispatch.ok', { name: recipient.name }) : t('taskBoard.dispatch.notRecorded'),
      !outcome.task,
      outcome.link,
    );
  else say(t('taskBoard.dispatch.failed', { message: outcome.message }), true, outcome.link);
  await side.refresh();
}

function onMissionInspect(mission: MissionItem, agent: MissionAgentNode | null) {
  void liveMission.inspectNode(mission, agent);
}

function onToggleMissionPause() {
  liveMission.streamPaused.value = !liveMission.streamPaused.value;
}

function onToggleMissionDemo() {
  liveMission.toggleDemoMode();
}

function onToggleMissionFocus() {
  missionFocus.value = !missionFocus.value;
}

function onRetryMissionSim(missionId: string) {
  liveMission.retrySimNode(missionId);
}

async function onConfirmMissionGate(mission: MissionItem, agent: MissionAgentNode, decision: 'approve' | 'deny') {
  const res = await liveMission.confirmGateDecision(mission, agent, decision);
  if (res.message) say(res.message, !res.ok);
}

async function onMissionSteer(
  mission: MissionItem,
  agent: MissionAgentNode,
  text: string,
  done?: (ok: boolean) => void,
) {
  if (steerBusy.value) return;
  steerBusy.value = true;
  try {
    const res = await liveMission.steerAgent(mission, agent, text);
    done?.(res.ok);
    if (res.ok) {
      say(t('today.mission.steerSent', { name: agent.displayName }));
    } else if (res.message) {
      say(res.message, true);
      Notify.create({ type: 'negative', message: res.message });
    }
  } finally {
    steerBusy.value = false;
  }
}

async function onRetryMission(mission: MissionItem, agent: MissionAgentNode | null) {
  if (steerBusy.value) return;
  steerBusy.value = true;
  try {
    const res = await liveMission.retryMission(mission, agent);
    if (res.ok) {
      const msg = res.message || t('today.mission.retryDispatched');
      say(msg);
      Notify.create({ type: 'positive', message: msg });
    } else if (res.message) {
      say(res.message, true);
      Notify.create({ type: 'negative', message: res.message });
    }
  } finally {
    steerBusy.value = false;
  }
}

async function onStopMission(mission: MissionItem, agent: MissionAgentNode | null) {
  const target = agent ?? mission.agents[0] ?? null;
  const res = await liveMission.stopMission(mission, agent);
  if (res.ok) {
    const msg = t('today.mission.stopSent', { name: target?.displayName || mission.title });
    say(msg);
    Notify.create({ type: 'info', message: msg });
  } else if (res.message) {
    say(res.message, true);
    Notify.create({ type: 'negative', message: res.message });
  }
}

function onReassignMission(mission: MissionItem, agent: MissionAgentNode | null) {
  const target = agent ?? mission.agents[0] ?? null;
  openAssign({
    text: mission.title,
    to: target?.role === 'coding_worker' ? 'tool' : undefined,
  });
}

async function onOpenMissionChat(mission: MissionItem, agent: MissionAgentNode | null) {
  const res = await liveMission.resolveConversationRoute(mission, agent);
  if (res.ok && res.to) {
    void router.push(res.to);
  } else if (res.message) {
    say(res.message, true);
    Notify.create({ type: 'negative', message: res.message });
  }
}

function onOpenMissionDetail(mission: MissionItem) {
  const officeId = mission.delegatedRow?.officeTaskId || '';
  if (officeId) {
    codingDetailId.value = '';
    detailId.value = officeId;
    return;
  }
  const codingId =
    mission.delegatedRow?.codingTaskId ||
    mission.agents.find((a) => a.codingTaskId)?.codingTaskId ||
    '';
  if (codingId) {
    detailId.value = '';
    codingDetailId.value = codingId;
    return;
  }
  if (mission.link) {
    void router.push(mission.link);
  }
}

let sayTimer: ReturnType<typeof setTimeout> | undefined;
onUnmounted(() => clearTimeout(sayTimer));
function say(text: string, error = false, link = '') {
  feedback.text = text;
  feedback.error = error;
  feedback.link = link;
  clearTimeout(sayTimer);
  sayTimer = setTimeout(() => (feedback.text = ''), error ? 10_000 : 5_000);
}

function onCommandDone(event: Event) {
  const detail = (event as CustomEvent<CommandDoneDetail>).detail;
  if (detail) side.ingest(detail.intent, detail.task);
}

async function onAccept(row: DelegatedRow) {
  const error = row.officeTaskId
    ? await side.acceptDelegated(row.officeTaskId)
    : row.codingTaskId
      ? await liveMission.dismissCodingDelegated(row.codingTaskId)
      : '';
  if (error) say(t('today.tasks.saveFailed', { message: error }), true);
  else {
    say(t(row.state === 'review' ? 'today.delegated.accepted' : 'today.delegated.dropped', { title: row.title }));
    void side.loadDoneToday();
  }
}

async function onDecide(row: InboxItemRow, action: InboxAction, note: string) {
  const outcome = await inbox.decide(row, action, note);
  if (outcome.ok) {
    say(t(`today.result.${action}`, { title: row.title || row.summary }));
    missionEl.value?.focusList();
  } else if (outcome.gone) {
    say(t('today.result.gone'));
  } else if (outcome.message) {
    say(t('today.result.failed', { message: outcome.message }), true);
  }
}

async function onBatch(source: string) {
  const targets = batchableLowRisk(inbox.rows.value, source);
  let ok = 0;
  for (const row of targets) {
    const outcome = await inbox.decide(row, 'approve');
    if (outcome.ok) ok += 1;
  }
  say(t('today.result.batch', { ok, fail: targets.length - ok }), ok < targets.length);
  missionEl.value?.focusList();
}

async function onComplete(task: OfficeTaskRow) {
  const error = await side.completeTask(task.id);
  if (error) say(t('today.tasks.saveFailed', { message: error }), true);
  else lastDone.value = task;
}

async function onUndo(task: OfficeTaskRow) {
  lastDone.value = null;
  await side.reopenTask(task.id);
  void side.loadDoneToday();
}

async function setTaskDuePreset(task: OfficeTaskRow, offsetDays: number) {
  const d = new Date();
  d.setDate(d.getDate() + offsetDays);
  d.setHours(18, 0, 0, 0);
  const err = await side.patchTask(task.id, { dueAt: d.toISOString() });
  if (err) say(t('today.tasks.saveFailed', { message: err }), true);
  else say(t('workbenchCtx.dueUpdated'));
}

async function onDeleteTask(task: OfficeTaskRow) {
  const err = await side.removeTask(task.id);
  if (err) say(t('today.tasks.saveFailed', { message: err }), true);
  else say(t('workbenchCtx.taskDeleted', { title: task.title }));
}

function refreshAllPanels() {
  void Promise.all([inbox.refresh(), side.refresh(), projStore.load(), weekEl.value?.refresh()]);
  say(t('workbenchCtx.refreshed'));
}

// ——— 全局自定义右键菜单 ———
type TodayCtxTarget =
  | TodayTaskContextTarget
  | { kind: 'summary'; card: SummaryCard }
  | { kind: 'mission'; mission: MissionItem }
  | { kind: 'project'; project: OfficeProjectRow }
  | { kind: 'weekDay'; dateKey: string }
  | { kind: 'weekEvent'; event: OfficeEventRow }
  | { kind: 'tasksPanel' };

const ctxMenu = ref<{ visible: boolean; x: number; y: number; target: TodayCtxTarget | null }>({
  visible: false,
  x: 0,
  y: 0,
  target: null,
});

function closeContextMenu() {
  ctxMenu.value.visible = false;
}

function onPageContextMenu(event: MouseEvent) {
  if (shouldAllowNativeContextMenu(event)) return;
  event.preventDefault();
  closeContextMenu();
}

function openSummaryContextMenu(event: MouseEvent, card: SummaryCard) {
  ctxMenu.value = { visible: true, x: event.clientX, y: event.clientY, target: { kind: 'summary', card } };
}

function openMissionContextMenu(event: MouseEvent, mission: MissionItem) {
  ctxMenu.value = { visible: true, x: event.clientX, y: event.clientY, target: { kind: 'mission', mission } };
}

function openProjectContextMenu(event: MouseEvent, project: OfficeProjectRow) {
  ctxMenu.value = { visible: true, x: event.clientX, y: event.clientY, target: { kind: 'project', project } };
}

function openWeekDayContextMenu(event: MouseEvent, dateKey: string) {
  ctxMenu.value = { visible: true, x: event.clientX, y: event.clientY, target: { kind: 'weekDay', dateKey } };
}

function openWeekEventContextMenu(event: MouseEvent, item: OfficeEventRow) {
  ctxMenu.value = { visible: true, x: event.clientX, y: event.clientY, target: { kind: 'weekEvent', event: item } };
}

function openTasksPanelContextMenu(event: MouseEvent) {
  ctxMenu.value = { visible: true, x: event.clientX, y: event.clientY, target: { kind: 'tasksPanel' } };
}

function openTaskContextMenu(event: MouseEvent, target: TodayTaskContextTarget) {
  ctxMenu.value = { visible: true, x: event.clientX, y: event.clientY, target };
}

const ctxMenuTitle = computed(() => {
  const tgt = ctxMenu.value.target;
  if (!tgt) return '';
  if (tgt.kind === 'summary') return tgt.card.label;
  if (tgt.kind === 'mission') return tgt.mission.title;
  if (tgt.kind === 'project') return tgt.project.name;
  if (tgt.kind === 'weekDay') return tgt.dateKey;
  if (tgt.kind === 'weekEvent') return tgt.event.title;
  if (tgt.kind === 'tasksPanel') return t('today.tasks.title');
  if (tgt.kind === 'task') return tgt.task.title;
  if (tgt.kind === 'run') return tgt.run.title;
  return tgt.note.title;
});

const ctxMenuMeta = computed(() => {
  const tgt = ctxMenu.value.target;
  if (!tgt) return '';
  if (tgt.kind === 'summary') return tgt.card.value;
  if (tgt.kind === 'project') return t(`projects.stage.${tgt.project.stage}`);
  if (tgt.kind === 'weekEvent') return tgt.event.all_day ? t('today.weekSchedule.allDay') : clock(tgt.event.start_at);
  if (tgt.kind === 'run') return t(`today.delegated.state.${tgt.run.state}`);
  return '';
});

const ctxMenuItems = computed<AppContextMenuItem[]>(() => {
  const tgt = ctxMenu.value.target;
  if (!tgt) return [];

  if (tgt.kind === 'summary') {
    return [
      { key: 'openSummary', label: t('workbenchCtx.openTargetPage'), icon: 'open_in_new' },
      { key: 'refreshAll', label: t('workbenchCtx.refresh'), icon: 'refresh', dividerBefore: true },
    ];
  }

  if (tgt.kind === 'mission') {
    const items: AppContextMenuItem[] = [
      { key: 'inspectMission', label: t('workbenchCtx.focusItem'), icon: 'center_focus_strong' },
    ];
    if (tgt.mission.inboxRow && tgt.mission.inboxRow.risk_level === 'low') {
      items.push({
        key: 'approveMission',
        label: t('today.action.approve'),
        icon: 'check_circle_outline',
        dividerBefore: true,
      });
    }
    if (tgt.mission.delegatedRow?.sessionId) {
      items.push({
        key: 'openMissionSession',
        label: t('workbenchCtx.openConversation'),
        icon: 'chat_bubble_outline',
        dividerBefore: true,
      });
    }
    items.push({ key: 'assignMission', label: t('workbenchCtx.assignToAi'), icon: 'send', dividerBefore: true });
    items.push({ key: 'copy', label: t('workbenchCtx.copyTitle'), icon: 'content_copy', dividerBefore: true });
    return items;
  }

  if (tgt.kind === 'project') {
    const p = tgt.project;
    const items: AppContextMenuItem[] = [
      { key: 'openProject', label: t('workbenchCtx.openDetail'), icon: 'visibility' },
      { key: 'editProject', label: t('common.edit'), icon: 'edit' },
      { key: 'newProjectTask', label: t('today.projects.createProjectTask'), icon: 'add_task', dividerBefore: true },
      { key: 'dispatchProject', label: t('projects.actions.dispatchAi'), icon: 'smart_toy' },
    ];
    if (p.stage !== 'active') {
      items.push({
        key: 'stage:active',
        label: t('projects.actions.startActive'),
        icon: 'play_arrow',
        dividerBefore: true,
      });
    } else {
      items.push({
        key: 'stage:review',
        label: t('projects.actions.submitReview'),
        icon: 'rate_review',
        dividerBefore: true,
      });
    }
    if (p.effective_health === 'delayed') {
      items.push({ key: 'extend7d', label: t('projects.actions.extend7d'), icon: 'update', dividerBefore: true });
    } else if (p.stage !== 'completed') {
      items.push({
        key: 'health:delayed',
        label: t('projects.actions.markDelayed'),
        icon: 'warning_amber',
        dividerBefore: true,
      });
    }
    items.push({
      key: 'openProjectPage',
      label: t('today.delegated.viewAll'),
      icon: 'open_in_new',
      dividerBefore: true,
    });
    if (p.repo_path) {
      items.push({ key: 'copyProjectInfo', label: t('workbenchCtx.copyPath'), icon: 'content_copy' });
    }
    return items;
  }

  if (tgt.kind === 'weekDay') {
    return [
      { key: 'addDayEvent', label: t('today.weekSchedule.addEvent'), icon: 'add' },
      { key: 'openDaySchedule', label: t('workbenchCtx.openSchedule'), icon: 'event', dividerBefore: true },
    ];
  }

  if (tgt.kind === 'weekEvent') {
    return [
      {
        key: 'toggleEventDone',
        label: tgt.event.status === 'done' ? t('workbenchCtx.reopenTask') : t('workbenchCtx.markDone'),
        icon: tgt.event.status === 'done' ? 'undo' : 'check_circle_outline',
      },
      { key: 'openEventSchedule', label: t('workbenchCtx.openSchedule'), icon: 'event', dividerBefore: true },
      { key: 'assignEvent', label: t('workbenchCtx.assignToAi'), icon: 'send' },
      { key: 'copy', label: t('workbenchCtx.copyTitle'), icon: 'content_copy', dividerBefore: true },
    ];
  }

  if (tgt.kind === 'tasksPanel') {
    return [
      { key: 'newTask', label: t('workbenchCtx.newTask'), icon: 'add_task' },
      { key: 'openTaskBoard', label: t('workbenchCtx.openTaskBoard'), icon: 'view_kanban', dividerBefore: true },
      { key: 'refreshAll', label: t('workbenchCtx.refresh'), icon: 'refresh' },
    ];
  }

  if (tgt.kind === 'task') {
    const busy = side.taskBusy.value.has(tgt.task.id);
    return [
      { key: 'openTask', label: t('workbenchCtx.openDetail'), icon: 'visibility' },
      tgt.task.status === 'doing'
        ? { key: 'moveTodo', label: t('workbenchCtx.backToTodo'), icon: 'undo', disabled: busy, dividerBefore: true }
        : {
            key: 'moveDoing',
            label: t('workbenchCtx.startTask'),
            icon: 'play_arrow',
            disabled: busy,
            dividerBefore: true,
          },
      { key: 'completeTask', label: t('workbenchCtx.markDone'), icon: 'check_circle_outline', disabled: busy },
      { key: 'dueToday', label: t('workbenchCtx.setDueToday'), icon: 'today', disabled: busy, dividerBefore: true },
      { key: 'dueTomorrow', label: t('workbenchCtx.setDueTomorrow'), icon: 'event', disabled: busy },
      { key: 'assignTask', label: t('workbenchCtx.assignToAi'), icon: 'send', dividerBefore: true },
      { key: 'copy', label: t('workbenchCtx.copyTitle'), icon: 'content_copy', dividerBefore: true },
      { key: 'deleteTask', label: t('workbenchCtx.deleteTask'), icon: 'delete_outline', danger: true, disabled: busy },
    ];
  }

  if (tgt.kind === 'run') {
    const busy = Boolean(tgt.run.officeTaskId && side.taskBusy.value.has(tgt.run.officeTaskId));
    const items: AppContextMenuItem[] = [{ key: 'openRun', label: t('workbenchCtx.openDetail'), icon: 'visibility' }];
    if (tgt.run.state === 'review' && tgt.run.officeTaskId) {
      items.push({
        key: 'acceptRun',
        label: t('workbenchCtx.acceptTask'),
        icon: 'check_circle_outline',
        disabled: busy,
        dividerBefore: true,
      });
    }
    if (tgt.run.sessionId) {
      items.push({
        key: 'openRunSession',
        label: t('workbenchCtx.openConversation'),
        icon: 'chat_bubble_outline',
        dividerBefore: true,
      });
    }
    items.push({ key: 'copy', label: t('workbenchCtx.copyTitle'), icon: 'content_copy', dividerBefore: true });
    return items;
  }

  return [
    { key: 'assignNote', label: t('workbenchCtx.assignToAi'), icon: 'send' },
    { key: 'copy', label: t('workbenchCtx.copyContent'), icon: 'content_copy', dividerBefore: true },
    { key: 'dismissNote', label: t('workbenchCtx.dismissNote'), icon: 'close', dividerBefore: true },
  ];
});

async function copyTodayText(text: string) {
  if (!text) return;
  try {
    await navigator.clipboard?.writeText(text);
    say(t('workbenchCtx.copied'));
  } catch {
    // ignore clipboard errors
  }
}

function onContextMenuAction(action: string) {
  const tgt = ctxMenu.value.target;
  if (!tgt) return;

  if (action === 'copy') {
    void copyTodayText(ctxMenuTitle.value);
    return;
  }
  if (action === 'refreshAll') {
    refreshAllPanels();
    return;
  }
  if (action === 'newTask') {
    openCreateTask();
    return;
  }
  if (action === 'openTaskBoard') {
    void router.push('/tasks');
    return;
  }

  if (tgt.kind === 'summary') {
    if (action === 'openSummary') void router.push(tgt.card.to);
    return;
  }

  if (tgt.kind === 'mission') {
    if (action === 'inspectMission') {
      if (tgt.mission.inboxRow) missionEl.value?.selectInboxId(tgt.mission.inboxRow.id);
      else onMissionInspect(tgt.mission, tgt.mission.agents[0] ?? null);
    } else if (action === 'approveMission' && tgt.mission.inboxRow) {
      void onDecide(tgt.mission.inboxRow, 'approve', '');
    } else if (action === 'openMissionSession' && tgt.mission.delegatedRow?.sessionId) {
      const dr = tgt.mission.delegatedRow;
      const owner = dr.assigneeKind === 'team' ? 'team' : 'agent';
      void router.push({
        path: '/chat',
        query: dr.assigneeId ? { session: dr.sessionId, [owner]: dr.assigneeId } : { session: dr.sessionId },
      });
    } else if (action === 'assignMission') {
      openAssign({ text: tgt.mission.title });
    }
    return;
  }

  if (tgt.kind === 'project') {
    const p = tgt.project;
    if (action === 'openProject') openProjectDetail(p);
    else if (action === 'editProject') openEditProject(p);
    else if (action === 'newProjectTask') openCreateTaskForProject(p);
    else if (action === 'dispatchProject') {
      openAssign({
        to: p.owner_kind === 'agent' && p.owner_id ? 'agent' : undefined,
        prefer: p.owner_kind === 'agent' && p.owner_id ? `agent:${p.owner_id}` : undefined,
        text: `[${p.name}] `,
      });
    } else if (action.startsWith('stage:')) {
      void onProjectSetStage(p, action.slice(6) as OfficeProjectStage);
    } else if (action.startsWith('health:')) {
      void onProjectSetHealth(p, action.slice(7) as OfficeProjectHealth);
    } else if (action === 'extend7d') {
      void onProjectExtend7d(p);
    } else if (action === 'openProjectPage') {
      void router.push('/projects');
    } else if (action === 'copyProjectInfo') {
      void copyTodayText(p.repo_path || p.name);
    }
    return;
  }

  if (tgt.kind === 'weekDay') {
    if (action === 'addDayEvent') weekEl.value?.openQuickAdd(tgt.dateKey);
    else if (action === 'openDaySchedule') void router.push({ path: '/schedule', query: { date: tgt.dateKey } });
    return;
  }

  if (tgt.kind === 'weekEvent') {
    if (action === 'toggleEventDone') void weekEl.value?.toggleDone(tgt.event);
    else if (action === 'openEventSchedule') void router.push({ path: '/schedule', query: { event: tgt.event.id } });
    else if (action === 'assignEvent') openAssign({ text: tgt.event.title });
    return;
  }

  if (tgt.kind === 'task') {
    if (action === 'openTask') openTask(tgt.task);
    else if (action === 'moveDoing') void onMove(tgt.task, 'doing');
    else if (action === 'moveTodo') void onMove(tgt.task, 'todo');
    else if (action === 'completeTask') void onComplete(tgt.task);
    else if (action === 'dueToday') void setTaskDuePreset(tgt.task, 0);
    else if (action === 'dueTomorrow') void setTaskDuePreset(tgt.task, 1);
    else if (action === 'assignTask') openAssign({ text: tgt.task.title });
    else if (action === 'deleteTask') void onDeleteTask(tgt.task);
    return;
  }

  if (tgt.kind === 'run') {
    if (action === 'openRun') {
      if (tgt.task) openTask(tgt.task);
      else if (tgt.run.codingTaskId || tgt.run.id) {
        detailId.value = '';
        codingDetailId.value = tgt.run.codingTaskId || tgt.run.id;
      }
    }
    else if (action === 'acceptRun') void onAccept(tgt.run);
    else if (action === 'openRunSession' && tgt.run.sessionId) {
      const owner = tgt.run.assigneeKind === 'team' ? 'team' : 'agent';
      void router.push({
        path: '/chat',
        query: tgt.run.assigneeId
          ? { session: tgt.run.sessionId, [owner]: tgt.run.assigneeId }
          : { session: tgt.run.sessionId },
      });
    }
    return;
  }

  if (tgt.kind === 'note') {
    if (action === 'assignNote') openAssign({ text: tgt.note.title });
    else if (action === 'dismissNote') void side.dismissNote(tgt.note.id);
  }
}
</script>
