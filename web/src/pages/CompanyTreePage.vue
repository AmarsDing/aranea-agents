<template>
  <q-page
    class="app-standard-page kb-page kb-command-page"
    @keydown.esc="onEscape"
    @contextmenu="onCanvasContextMenu"
  >
    <div class="kb-command-layout">
      <div class="kb-board-main">
        <BoardCommandSummary
          v-model:perspective="perspective"
          :board="board"
          :tree-ready="status === 'ok'"
          :updated-at="status === 'ok' ? updatedAt : undefined"
          :projects="projectRows"
          :project-status="projects.status.value"
          :dept-workloads="deptWorkloads"
          :risk-value="riskCountLabel"
          :now="now"
          :quota="quota"
          :telemetry="telemetry.data.value"
          :refreshing="refreshing"
          @refresh="refresh"
          @assign="openAssign()"
          @risks="openRisks"
          @projects="(stage, event, health) => openProjects(stage, event, '', health)"
        />

        <div class="kb-stage">
          <section class="kb-canvas kb-glass" :aria-label="t('company.overview.organization')">
            <p v-if="status === 'error'" class="kb-note kb-note--danger" role="alert">{{ t('company.loadFailed') }}</p>
            <p v-else-if="status === 'loading'" class="kb-note" role="status">{{ t('company.loading') }}</p>
            <template v-else>
              <p v-if="treeStale" class="kb-note kb-note--danger" role="alert">
                {{ t('company.overview.previousTree') }}
              </p>
              <CompanyTree
                :perspective="perspective"
                :personal-todo-count="openPersonalTasks.length"
                :board="board"
                :now="now"
                :selected="previewItem?.node ?? selected"
                :folded="folded"
                :opened="opened"
                :active-queue="previewLane"
                :projects-by-company="companyProjects"
                :projects-capped="(projectRows?.length ?? 0) >= BOARD_PROJECT_LIMIT"
                :queue-counts="queueCounts"
                :partial="partial"
                @projects="(id, event) => openProjects('', event, id)"
                @select="onSelect"
                @queue="togglePreview"
                @toggle-company="folded = flip(folded, $event)"
                @toggle-dept="opened = flip(opened, $event)"
                @context="onNodeContext"
              />
            </template>
          </section>

          <!-- 拓扑画布右侧悬浮竖向磨砂玻璃胶囊工具栏（复刻邮件阅读器 .ml-read__dock 圆润通透毛玻璃与左侧悬停提示） -->
          <aside class="kb-canvas-dock" role="toolbar" :aria-label="t('company.command.title')">
            <button
              type="button"
              class="kb-dock-btn kb-dock-btn--primary"
              :aria-label="t('company.command.quickAssign')"
              @click="openAssign()"
            >
              <BoardIcon name="send" :size="18" />
              <q-tooltip anchor="center left" self="center right" :offset="[10, 0]">{{
                t('company.command.quickAssign')
              }}</q-tooltip>
            </button>

            <button
              type="button"
              class="kb-dock-btn"
              :disabled="!expandableDeptIds.length && folded.size === 0"
              :aria-label="t('company.command.ctx.expandAllDepts')"
              @click="expandAllNodes"
            >
              <BoardIcon name="unfold_more" :size="18" />
              <q-tooltip anchor="center left" self="center right" :offset="[10, 0]">{{
                t('company.command.ctx.expandAllDepts')
              }}</q-tooltip>
            </button>

            <button
              type="button"
              class="kb-dock-btn"
              :disabled="opened.size === 0"
              :aria-label="t('company.command.ctx.collapseAllDepts')"
              @click="opened = new Set()"
            >
              <BoardIcon name="unfold_less" :size="18" />
              <q-tooltip anchor="center left" self="center right" :offset="[10, 0]">{{
                t('company.command.ctx.collapseAllDepts')
              }}</q-tooltip>
            </button>

            <div class="kb-dock-sep" role="separator" />

            <button
              type="button"
              class="kb-dock-btn"
              :aria-label="t('company.overview.openProjects')"
              @click="openProjects('', $event)"
            >
              <BoardIcon name="folder_open" :size="18" />
              <q-tooltip anchor="center left" self="center right" :offset="[10, 0]">{{
                t('company.overview.openProjects')
              }}</q-tooltip>
            </button>

            <button
              type="button"
              class="kb-dock-btn"
              :class="riskCount > 0 ? 'kb-dock-btn--warn' : ''"
              :aria-label="t('company.overview.openRisks')"
              @click="openRisks"
            >
              <BoardIcon name="warning_amber" :size="18" />
              <q-tooltip anchor="center left" self="center right" :offset="[10, 0]">{{
                t('company.overview.openRisks')
              }}</q-tooltip>
            </button>

            <button
              type="button"
              class="kb-dock-btn"
              :disabled="refreshing"
              :aria-label="t('company.overview.refresh')"
              @click="refresh"
            >
              <BoardIcon name="refresh" :size="18" :spin="refreshing" />
              <q-tooltip anchor="center left" self="center right" :offset="[10, 0]">{{
                t('company.overview.refresh')
              }}</q-tooltip>
            </button>
          </aside>
        </div>
      </div>

      <div class="kb-board-side">
        <BoardAttention
          v-if="status === 'ok' && previewLane"
          class="kb-glass"
          :lane="previewLane"
          :items="queueItems[previewLane]"
          :active="previewItem"
          :coding-id="codingId"
          :task="attentionTask"
          :task-state="attentionTaskState"
          :detail-tab="attentionLocation.tab"
          :diff-target="attentionDiffTarget"
          :partial="treeStale || partial.includes('inbox') || partial.includes('delegated')"
          :deciding="decidingAttention"
          @close="closePreview"
          @back="backToQueue"
          @pick="pickPreview"
          @retry="attentionRefresh++"
          @tab="setPreviewTab"
          @decide="onDecideAttention"
        />
        <BoardInspector
          v-else-if="status === 'ok' && selected"
          :board="board"
          :selected="selected"
          :now="now"
          :signals="signals"
          :projects-by-company="companyProjects"
          :partial="partial"
          @close="close"
          @select="onSelect"
        />
        <BoardOverview
          v-show="status !== 'ok' || (!selected && !previewLane)"
          :perspective="perspective"
          :board="board"
          :tree-status="status"
          :partial="partial"
          :now="now"
          :waiting-count="queueCounts.waiting"
          :review-count="queueCounts.review"
          :personal-todo-total="openPersonalTasks.length"
          :personal-actions="personalActions"
          :stuck="queueItems.stuck"
          :risk-value="riskCountLabel"
          :projects="projectRows ?? []"
          :dept-workloads="deptWorkloads"
          :signals="signals"
          :telemetry="telemetry.data.value"
          :telemetry-status="telemetry.status.value"
          @risks="openRisks"
          @queue="togglePreview"
          @item="openAttentionItem"
          @select-node="focusTreeNode"
          @assign-followup="onAssignFollowup"
        />
      </div>
    </div>

    <BoardProjects
      v-model="projectsOpen"
      :companies="board.companies"
      :projects="projectRows"
      :project-status="projects.status.value"
      :month="now"
      :initial-stage="projectStage"
      :initial-company="projectCompany"
      :initial-health="projectHealth"
      @close="restoreProjectFocus"
    />

    <BoardRisks
      v-model="riskOpen"
      :stuck="status === 'ok' ? queueCounts.stuck : undefined"
      :queue-partial="treeStale || partial.includes('delegated')"
      :projects="riskProjects"
      :project-status="projects.status.value"
      :signals="signals"
      @close="restoreRiskFocus"
      @queue="openRiskQueue"
      @select-node="focusTreeNode"
    />

    <!-- 自定义业务右键菜单（AGENTS.md §6 #18：拦截原生右键，按公司/部门/Agent/画布定制快捷操作） -->
    <AppContextMenu
      :visible="ctxMenu.visible"
      :x="ctxMenu.x"
      :y="ctxMenu.y"
      :title="ctxMenu.title"
      :meta="ctxMenu.meta"
      :items="ctxMenu.items"
      @select="onCtxSelect"
      @close="ctxMenu.visible = false"
    />
  </q-page>
</template>

<script setup lang="ts">
import { computed, nextTick, reactive, ref, watch } from 'vue';
import { useQuasar } from 'quasar';
import { useI18n } from 'vue-i18n';
import { useRoute, useRouter } from 'vue-router';
import AppContextMenu, { type AppContextMenuItem } from '../components/common/AppContextMenu.vue';
import { decideInboxItem, isConflictError } from '../features/approval/api';
import { getCodingTask, type CodingTask } from '../features/coding/api';
import { openAssign } from '../features/conversations/assign';
import { createAgentBridgeService } from '../services';
import BoardInspector from '../components/company/BoardInspector.vue';
import BoardAttention from '../components/company/BoardAttention.vue';
import type { AttentionItem, AttentionTaskState, Lane } from '../components/company/BoardAttention.vue';
import BoardCommandSummary from '../components/company/BoardCommandSummary.vue';
import BoardIcon from '../components/company/BoardIcon.vue';
import BoardProjects from '../components/company/BoardProjects.vue';
import BoardOverview from '../components/company/BoardOverview.vue';
import BoardRisks from '../components/company/BoardRisks.vue';
import CompanyTree, { type TreeContextEvent } from '../components/company/CompanyTree.vue';
import { shouldAllowNativeContextMenu } from '../composables/useContextMenuGuard';
import { attentionQuery, readAttentionLocation, type AttentionTab } from '../features/company/attentionLocation';
import {
  buildEnterpriseSignals,
  buildPersonalActions,
  computeProjectVariance,
  groupCompanyProjects,
  summarizeDepartmentWorkloads,
  type CommandPerspective,
} from '../features/company/commandFacts';
import { BOARD_PROJECT_LIMIT, useCompanyTree } from '../features/company/useCompanyTree';
import type { OfficeProjectHealth, OfficeProjectStage } from '../features/office/types';
import { evaluateProjectView } from '../features/projects/model';
import { isForbiddenApiError, parseKratosApiError } from '../utils/kratosError';

const FOLD_KEY = 'aranea:board:fold:v1';

const $q = useQuasar();
const { t, locale } = useI18n();
const router = useRouter();
const route = useRoute();

const perspective = ref<CommandPerspective>('all');

const { status, partial, nowIso, board, refresh, refreshing, treeStale, projects, personalTasks, telemetry } =
  useCompanyTree();
const now = computed(() => new Date(nowIso.value));
const updatedAt = computed(() =>
  new Intl.DateTimeFormat(locale.value, { dateStyle: 'short', timeStyle: 'short' }).format(now.value),
);

const riskOpen = ref(false);
let riskTrigger: HTMLElement | null = null;
let projectTrigger: HTMLElement | null = null;
const projectsOpen = ref(false);
const projectStage = ref<OfficeProjectStage | ''>('');
const projectCompany = ref('');
const projectHealth = ref<OfficeProjectHealth | ''>('');

const quota = computed(() => {
  const data = telemetry.data.value?.quota_dashboard;
  return data && data.total_cap_micro_usd > 0 ? data : undefined;
});

const projectRows = computed(() =>
  projects.data.value?.map((project) => computeProjectVariance(evaluateProjectView(project, now.value), now.value)),
);
const companyProjects = computed(() => groupCompanyProjects(projectRows.value));
const deptWorkloads = computed(() => summarizeDepartmentWorkloads(board.value));

const openPersonalTasks = computed(() =>
  (personalTasks.data.value ?? []).filter((task) => task.status !== 'done' && !task.assignee_kind),
);

const riskProjects = computed(() =>
  (projectRows.value ?? []).filter(
    (project) => project.stage !== 'completed' && (project.effective_health !== 'on_track' || project.is_blocked),
  ),
);

const signals = computed(() =>
  buildEnterpriseSignals({
    board: board.value,
    projects: projectRows.value ?? [],
    telemetry: telemetry.data.value,
    labels: {
      projectDelayed: (name, days) =>
        days > 0
          ? t('company.command.signals.projectDelayed', { name, days })
          : t('company.command.signals.projectDelayedNoDays', { name }),
      projectAtRisk: (name, dev) =>
        t('company.command.signals.projectAtRisk', {
          name,
          dev: dev !== null && dev < 0 ? `（${t('company.command.deviationLag', { n: Math.abs(dev) })}）` : '',
        }),
      agentFailed: (company, dept, count) =>
        t('company.command.signals.agentFailed', { company, dept, count }),
      budgetHigh: (pct) => t('company.command.signals.budgetHigh', { pct }),
      modelFailures: (count) => t('company.command.signals.modelFailures', { count }),
      gmAttention: (company, text) => t('company.command.signals.gmAttention', { company, text }),
    },
  }),
);

const riskCount = computed(() => queueCounts.value.stuck + signals.value.length);
const riskCountLabel = computed(() => {
  const incomplete =
    status.value !== 'ok' ||
    treeStale.value ||
    partial.value.includes('delegated') ||
    projects.status.value !== 'ok' ||
    (projects.data.value?.length ?? 0) >= BOARD_PROJECT_LIMIT;
  return incomplete ? (riskCount.value ? `${riskCount.value}+` : '—') : riskCount.value;
});

function onEscape(event: KeyboardEvent) {
  if (event.defaultPrevented) return;
  if (ctxMenu.visible) {
    ctxMenu.visible = false;
    return;
  }
  if (previewLane.value) void closePreview();
  else if (selected.value) close();
}

function openRisks(event: Event) {
  riskTrigger = (event.currentTarget as HTMLElement | null) ?? null;
  riskOpen.value = true;
}

function openProjects(
  stage: OfficeProjectStage | '',
  event: MouseEvent,
  company = '',
  health: OfficeProjectHealth | '' = '',
) {
  projectCompany.value = company;
  projectHealth.value = health;
  projectTrigger = (event.currentTarget as HTMLElement | null) ?? null;
  projectStage.value = stage;
  projectsOpen.value = true;
}

function restoreRiskFocus() {
  riskTrigger?.focus();
}

function restoreProjectFocus() {
  projectTrigger?.focus();
}

function onAssignFollowup(seedTitle: string) {
  openAssign({ to: 'spirit', prompt: seedTitle });
}

/** '' = 右侧检视关着；me / co:<id> / dept:<coId>:<deptId> / agent:<coId>:<deptId>:<agentId> */
const selected = ref('');
let trigger: HTMLElement | null = null;

function focusTreeNode(selector: string) {
  if (previewLane.value) void navigatePreview(null);
  const parts = selector.split(':');
  const coId = parts[1];
  const deptId = parts[2];
  if (coId && folded.value.has(coId)) folded.value = flip(folded.value, coId);
  if (deptId && parts[0] === 'agent' && !opened.value.has(deptId)) {
    opened.value = flip(opened.value, deptId);
  }
  selected.value = selector;
}

const attentionLocation = computed(() => readAttentionLocation(route.query));
const previewLane = computed(() => {
  const { lane, item } = attentionLocation.value;
  if (!lane || !item || queueItems.value[lane].some((entry) => entry.id === item)) return lane;
  return (
    (Object.keys(queueItems.value) as Lane[]).find((key) => queueItems.value[key].some((entry) => entry.id === item)) ??
    lane
  );
});
const previewItem = computed(() => {
  const lane = previewLane.value;
  const { item } = attentionLocation.value;
  return lane ? (queueItems.value[lane].find((entry) => entry.id === item) ?? null) : null;
});
const codingId = computed(() => {
  const path = previewItem.value?.route;
  if (!path?.startsWith('/') || path.startsWith('//') || path.includes('\\')) return '';
  const resolved = router.resolve(path);
  return (resolved.name === 'tasks' || resolved.name === 'coding-tasks') && typeof resolved.query.focus === 'string'
    ? resolved.query.focus
    : '';
});
const attentionTask = ref<CodingTask>();
const attentionDiffTarget = computed(() => {
  if (!attentionTask.value?.worktreeId || !previewItem.value) return undefined;
  return {
    name: 'fleet',
    query: {
      ws: attentionTask.value.worktreeId,
      view: 'diff',
      codingTask: codingId.value || undefined,
      ...attentionQuery(previewLane.value, previewItem.value.id, 'evidence'),
    },
  };
});
const attentionTaskState = ref<AttentionTaskState>('idle');
const attentionRefresh = ref(0);
const decidingAttention = ref(false);
let previewTrigger: HTMLElement | null = null;

const queueItems = computed(() => {
  const items: Record<Lane, AttentionItem[]> = { waiting: [], running: [], stuck: [], review: [] };
  const seen = new Set<string>();
  type Fields = Pick<AttentionItem, 'company' | 'department' | 'node'>;
  function ingest(
    data: { waitingItems: typeof board.value.me.waitingItems; workItems: typeof board.value.me.workItems },
    details: Fields,
  ) {
    for (const item of data.waitingItems ?? []) {
      if (seen.has('wait:' + item.id)) continue;
      seen.add('wait:' + item.id);
      const lane = item.kind === 'review' ? 'review' : 'waiting';
      items[lane].push({
        ...details,
        id: item.id,
        title: item.title,
        at: item.due_at,
        route: item.link || '/workbench',
        hot: item.risk_level === 'high',
        fromInbox: true,
        rejectRequiresNote: item.reject_requires_note,
        summary: item.summary,
        agent: item.agent_key,
        actions: item.actions,
      });
    }
    for (const item of data.workItems ?? []) {
      if (seen.has('work:' + item.id)) continue;
      seen.add('work:' + item.id);
      items[item.state].push({ ...details, id: item.id, title: item.title, at: item.at, route: item.to });
    }
  }
  for (const co of board.value.companies) {
    for (const dept of co.depts) {
      ingest(dept, { company: co.name, department: dept.name, node: `dept:${co.id}:${dept.id}` });
    }
    ingest(co, { company: co.name, department: t('company.attention.direct'), node: `co:${co.id}` });
  }
  ingest(board.value.me, {
    company: t('company.attention.unassigned'),
    department: t('company.attention.all'),
    node: 'me',
  });
  const codingFocusKey = (r: string) =>
    r.startsWith('/tasks?focus=')
      ? r.slice('/tasks?'.length)
      : r.startsWith('/coding-tasks?')
        ? r.slice('/coding-tasks?'.length)
        : '';
  return {
    waiting: items.waiting.sort(
      (a, b) => Number(!!b.hot) - Number(!!a.hot) || (a.at || 'z').localeCompare(b.at || 'z'),
    ),
    running: items.running.sort((a, b) => b.at.localeCompare(a.at)),
    stuck: items.stuck.sort((a, b) => a.at.localeCompare(b.at)),
    review: items.review
      .filter((item, index, all) => {
        const key = codingFocusKey(item.route);
        return !key || !all.slice(index + 1).some((other) => codingFocusKey(other.route) === key);
      })
      .sort((a, b) => a.at.localeCompare(b.at)),
  };
});

const queueCounts = computed(() => ({
  waiting: queueItems.value.waiting.length,
  running: queueItems.value.running.length,
  stuck: queueItems.value.stuck.length,
  review: queueItems.value.review.length,
}));

const personalActions = computed(() =>
  buildPersonalActions({
    waiting: queueItems.value.waiting,
    review: queueItems.value.review,
    personalTasks: openPersonalTasks.value,
    now: now.value,
  }),
);

watch(
  [codingId, attentionRefresh],
  async ([id], _, onCleanup) => {
    let current = true;
    onCleanup(() => {
      current = false;
    });
    attentionTask.value = undefined;
    attentionTaskState.value = id ? 'loading' : 'idle';
    if (!id) return;
    try {
      const row = await getCodingTask(id, { skipErrorNotify: true });
      if (current) {
        attentionTask.value = row;
        attentionTaskState.value = 'idle';
      }
    } catch (error) {
      if (!current) return;
      const { status, reason } = parseKratosApiError(error);
      attentionTaskState.value = isForbiddenApiError(error)
        ? 'forbidden'
        : status === 404 || reason === 'NOT_FOUND'
          ? 'unavailable'
          : 'error';
    }
  },
  { immediate: true },
);

function navigatePreview(lane: Lane | null, item = '', tab: AttentionTab = 'summary') {
  return router.replace({ name: 'ceo-company', query: { ...route.query, ...attentionQuery(lane, item, tab) } });
}

async function closePreview() {
  const back = previewTrigger;
  previewTrigger = null;
  await navigatePreview(null);
  await nextTick();
  if (back?.isConnected) back.focus();
}

function togglePreview(lane: Lane, event?: Event) {
  if (previewLane.value === lane) {
    void closePreview();
    return;
  }
  previewTrigger = (event?.currentTarget ?? document.activeElement) as HTMLElement | null;
  void navigatePreview(lane);
}

async function openAttentionItem(lane: Lane, id: string, event: Event) {
  previewTrigger = event.currentTarget as HTMLElement;
  await navigatePreview(lane, id);
  await nextTick();
  document.querySelector<HTMLElement>('[data-preview-back]')?.focus();
}

async function openRiskQueue() {
  previewTrigger = riskTrigger;
  await navigatePreview('stuck');
  await nextTick();
  document.querySelector<HTMLElement>('[data-queue-close]')?.focus();
}

async function pickPreview(item: AttentionItem) {
  await navigatePreview(previewLane.value, item.id);
  await nextTick();
  document.querySelector<HTMLElement>('[data-preview-back]')?.focus();
}

async function backToQueue() {
  const id = previewItem.value?.id;
  await navigatePreview(previewLane.value);
  await nextTick();
  const rows = document.querySelectorAll<HTMLButtonElement>('[data-preview-item]');
  (
    Array.from(rows).find((row) => row.dataset.previewItem === id) ??
    document.querySelector<HTMLElement>('[data-queue-close]')
  )?.focus();
}

function setPreviewTab(tab: AttentionTab) {
  if (previewItem.value) void navigatePreview(previewLane.value, previewItem.value.id, tab);
}

async function onDecideAttention({ action, note }: { action: 'approve' | 'reject'; note: string }) {
  const item = previewItem.value;
  if (!item || decidingAttention.value) return;
  if (item.fromInbox && !item.actions?.includes(action)) return;
  decidingAttention.value = true;
  try {
    if (!item.fromInbox && codingId.value) {
      await createAgentBridgeService().ReviewTask({
        id: codingId.value,
        action,
        comment: note.trim() || undefined,
        evidenceId: attentionTask.value?.evidenceId || undefined,
      });
    } else {
      await decideInboxItem(item.id, action, note.trim());
    }
    $q.notify({
      type: 'positive',
      message: t(action === 'approve' ? 'domains.boardLoop.approvedToast' : 'domains.boardLoop.rejectedToast'),
    });
    await refresh();
    if (previewLane.value && !queueItems.value[previewLane.value].some((entry) => entry.id === item.id)) {
      await navigatePreview(previewLane.value);
    }
  } catch (error) {
    if (isConflictError(error)) {
      $q.notify({ type: 'info', message: t('domains.boardLoop.alreadyHandledToast') });
      await refresh();
      if (previewLane.value) await navigatePreview(previewLane.value);
    } else {
      $q.notify({
        type: 'negative',
        message: parseKratosApiError(error).message || t('domains.boardLoop.decideFailedToast'),
      });
    }
  } finally {
    decidingAttention.value = false;
  }
}

function revealPreview(item: AttentionItem) {
  const [, companyId] = item.node.split(':');
  if (companyId && folded.value.has(companyId)) folded.value = flip(folded.value, companyId);
  if (!window.matchMedia('(min-width: 800px)').matches) return;
  void nextTick(() =>
    document
      .querySelector('.kb-dept__body[aria-pressed="true"]')
      ?.scrollIntoView({ block: 'nearest', inline: 'nearest' }),
  );
}

function onSelect(id: string) {
  if (previewLane.value) void navigatePreview(null);
  if (!selected.value) trigger = document.activeElement as HTMLElement | null;
  if (selected.value === id) close();
  else selected.value = id;
}

function close() {
  selected.value = '';
  const back = trigger;
  trigger = null;
  void nextTick(() => back?.isConnected && back.focus());
}

// ——— 收放：公司收起部门、部门展开 Agent（本机持久化） ———
function loadFold(): { folded: string[]; opened: string[] } {
  try {
    const raw = JSON.parse(localStorage.getItem(FOLD_KEY) ?? '{}') as { folded?: unknown; opened?: unknown };
    const ids = (v: unknown) => (Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string') : []);
    return { folded: ids(raw.folded), opened: ids(raw.opened) };
  } catch {
    return { folded: [], opened: [] };
  }
}
const saved = loadFold();
const folded = ref(new Set(saved.folded));
const opened = ref(new Set(saved.opened));

watch(
  () => previewItem.value?.id,
  () => {
    if (previewItem.value) revealPreview(previewItem.value);
  },
  { immediate: true },
);

function flip(set: ReadonlySet<string>, id: string): Set<string> {
  const next = new Set(set);
  if (next.has(id)) next.delete(id);
  else next.add(id);
  return next;
}

watch([folded, opened], () => {
  try {
    localStorage.setItem(FOLD_KEY, JSON.stringify({ folded: [...folded.value], opened: [...opened.value] }));
  } catch {
    // 忽略存储限制
  }
});

// ——— 自定义业务右键菜单（AGENTS.md §6 #18） ———
const ctxMenu = reactive<{
  visible: boolean;
  x: number;
  y: number;
  title: string;
  meta: string;
  items: AppContextMenuItem[];
  target: Omit<TreeContextEvent, 'event'> | null;
}>({
  visible: false,
  x: 0,
  y: 0,
  title: '',
  meta: '',
  items: [],
  target: null,
});

const expandableDeptIds = computed(() =>
  board.value.companies.flatMap((c) => c.depts.filter((d) => d.agents.length > 0).map((d) => d.id)),
);

function expandAllNodes() {
  folded.value = new Set();
  opened.value = new Set(expandableDeptIds.value);
}

function onCanvasContextMenu(event: MouseEvent) {
  if (shouldAllowNativeContextMenu(event)) return;
  event.preventDefault();
  const allDeptIds = expandableDeptIds.value;
  ctxMenu.x = event.clientX;
  ctxMenu.y = event.clientY;
  ctxMenu.title = t('company.command.title');
  ctxMenu.meta = t('company.overview.companyCount', { n: board.value.companies.length });
  ctxMenu.target = null;
  ctxMenu.items = [
    { key: 'refresh', label: t('company.command.ctx.refreshBoard'), icon: 'refresh' },
    {
      key: 'expand-all',
      label: t('company.command.ctx.expandAllDepts'),
      icon: 'unfold_more',
      disabled: allDeptIds.length === 0,
    },
    {
      key: 'collapse-all',
      label: t('company.command.ctx.collapseAllDepts'),
      icon: 'unfold_less',
      disabled: opened.value.size === 0,
    },
    { key: 'projects', label: t('company.command.ctx.openAllProjects'), icon: 'folder_open', dividerBefore: true },
    { key: 'risks', label: t('company.command.ctx.openAllRisks'), icon: 'warning_amber' },
    { key: 'org', label: t('company.command.ctx.orgSettings'), icon: 'account_tree', dividerBefore: true },
  ];
  ctxMenu.visible = true;
}

function onNodeContext(payload: TreeContextEvent) {
  const { kind, companyId, deptId, agentId, event } = payload;
  ctxMenu.x = event.clientX;
  ctxMenu.y = event.clientY;
  ctxMenu.target = { kind, companyId, deptId, agentId };

  if (kind === 'co' && companyId) {
    const co = board.value.companies.find((c) => c.id === companyId);
    if (!co) return;
    const isFolded = folded.value.has(co.id);
    ctxMenu.title = co.name;
    ctxMenu.meta = `${co.activeToday}/${co.agentCount} Agent`;
    ctxMenu.items = [
      { key: 'inspect', label: t('company.command.ctx.inspect'), icon: 'visibility' },
      { key: 'co-projects', label: t('company.command.ctx.companyProjects'), icon: 'folder_open' },
      {
        key: 'toggle-co',
        label: t(isFolded ? 'company.command.ctx.unfoldCompany' : 'company.command.ctx.foldCompany'),
        icon: isFolded ? 'unfold_more' : 'unfold_less',
      },
      { key: 'assign-lead', label: t('company.command.ctx.assignLead'), icon: 'send', dividerBefore: true },
      ...(co.ceo ? [{ key: 'chat-lead', label: t('company.command.ctx.chatLead'), icon: 'forum' }] : []),
      { key: 'org', label: t('company.command.ctx.orgSettings'), icon: 'account_tree', dividerBefore: true },
    ];
    ctxMenu.visible = true;
    return;
  }

  if (kind === 'dept' && companyId && deptId) {
    const co = board.value.companies.find((c) => c.id === companyId);
    const dept = co?.depts.find((d) => d.id === deptId);
    if (!co || !dept) return;
    const isOpened = opened.value.has(dept.id);
    ctxMenu.title = dept.name;
    ctxMenu.meta = `${co.name} · ${dept.activeToday}/${dept.agentCount}`;
    ctxMenu.items = [
      { key: 'inspect', label: t('company.command.ctx.inspect'), icon: 'visibility' },
      ...(dept.agents.length
        ? [
            {
              key: 'toggle-dept',
              label: t(isOpened ? 'company.command.ctx.foldDept' : 'company.command.ctx.unfoldDept'),
              icon: isOpened ? 'unfold_less' : 'unfold_more',
            },
          ]
        : []),
      { key: 'assign-lead', label: t('company.command.ctx.assignLead'), icon: 'send', dividerBefore: true },
      ...(dept.lead ? [{ key: 'chat-lead', label: t('company.command.ctx.chatLead'), icon: 'forum' }] : []),
    ];
    ctxMenu.visible = true;
    return;
  }

  if (kind === 'agent' && companyId && deptId && agentId) {
    const co = board.value.companies.find((c) => c.id === companyId);
    const dept = co?.depts.find((d) => d.id === deptId);
    const ag = dept?.agents.find((a) => a.id === agentId);
    if (!co || !dept || !ag) return;
    ctxMenu.title = ag.name;
    ctxMenu.meta = `${co.name} · ${dept.name}`;
    ctxMenu.items = [
      { key: 'inspect', label: t('company.command.ctx.inspect'), icon: 'visibility' },
      { key: 'chat-agent', label: t('company.command.ctx.openChat'), icon: 'forum', dividerBefore: true },
      { key: 'assign-agent', label: t('company.command.ctx.assignAgent'), icon: 'send' },
      { key: 'agent-settings', label: t('company.command.ctx.agentSettings'), icon: 'tune', dividerBefore: true },
    ];
    ctxMenu.visible = true;
    return;
  }

  // kind === 'me'
  ctxMenu.title = t('company.overview.myDesk');
  ctxMenu.meta = t('company.overview.companyCount', { n: board.value.companies.length });
  ctxMenu.items = [
    { key: 'inspect', label: t('company.command.ctx.inspect'), icon: 'visibility' },
    { key: 'projects', label: t('company.command.ctx.openAllProjects'), icon: 'folder_open' },
    { key: 'risks', label: t('company.command.ctx.openAllRisks'), icon: 'warning_amber' },
    { key: 'refresh', label: t('company.command.ctx.refreshBoard'), icon: 'refresh', dividerBefore: true },
  ];
  ctxMenu.visible = true;
}

function onCtxSelect(key: string) {
  const target = ctxMenu.target;
  if (key === 'refresh') {
    void refresh();
    return;
  }
  if (key === 'expand-all') {
    folded.value = new Set();
    opened.value = new Set(
      board.value.companies.flatMap((c) => c.depts.filter((d) => d.agents.length > 0).map((d) => d.id)),
    );
    return;
  }
  if (key === 'collapse-all') {
    opened.value = new Set();
    return;
  }
  if (key === 'projects') {
    projectCompany.value = '';
    projectStage.value = '';
    projectHealth.value = '';
    projectsOpen.value = true;
    return;
  }
  if (key === 'risks') {
    riskOpen.value = true;
    return;
  }
  if (key === 'org') {
    void router.push('/settings/organization');
    return;
  }
  if (!target) return;

  if (key === 'inspect') {
    if (target.kind === 'co' && target.companyId) focusTreeNode(`co:${target.companyId}`);
    else if (target.kind === 'dept' && target.companyId && target.deptId)
      focusTreeNode(`dept:${target.companyId}:${target.deptId}`);
    else if (target.kind === 'agent' && target.companyId && target.deptId && target.agentId)
      focusTreeNode(`agent:${target.companyId}:${target.deptId}:${target.agentId}`);
    else focusTreeNode('me');
    return;
  }
  if (key === 'co-projects' && target.companyId) {
    projectCompany.value = target.companyId;
    projectStage.value = '';
    projectHealth.value = '';
    projectsOpen.value = true;
    return;
  }
  if (key === 'toggle-co' && target.companyId) {
    folded.value = flip(folded.value, target.companyId);
    return;
  }
  if (key === 'toggle-dept' && target.deptId) {
    opened.value = flip(opened.value, target.deptId);
    return;
  }
  if (key === 'assign-lead') {
    const co = board.value.companies.find((c) => c.id === target.companyId);
    const dept = target.deptId ? co?.depts.find((d) => d.id === target.deptId) : undefined;
    const leadId = dept ? dept.lead?.id : co?.ceo?.id;
    openAssign(leadId ? { to: 'agent', prefer: `agent:${leadId}` } : { to: 'spirit' });
    return;
  }
  if (key === 'chat-lead') {
    const co = board.value.companies.find((c) => c.id === target.companyId);
    const dept = target.deptId ? co?.depts.find((d) => d.id === target.deptId) : undefined;
    const leadId = dept ? dept.lead?.id : co?.ceo?.id;
    if (leadId) void router.push(`/chat?agent=${encodeURIComponent(leadId)}`);
    return;
  }
  if (key === 'chat-agent' && target.agentId) {
    void router.push(`/chat?agent=${encodeURIComponent(target.agentId)}`);
    return;
  }
  if (key === 'assign-agent' && target.agentId) {
    openAssign({ to: 'agent', prefer: `agent:${target.agentId}` });
    return;
  }
  if (key === 'agent-settings' && target.agentId) {
    void router.push(`/agents/${encodeURIComponent(target.agentId)}/settings`);
  }
}
</script>
