<template>
  <q-page class="app-standard-page kb-page kb-preview-page" @keydown.esc="onEscape" @contextmenu="onContextMenu">
    <div class="kb-preview-layout">
      <div class="kb-board-main">
        <BoardCommandSummary
          :board="board"
          :tree-ready="status === 'ok'"
          :updated-at="status === 'ok' ? updatedAt : undefined"
          :projects="projectRows"
          :project-status="projects.status.value"
          :risk-value="riskCountLabel"
          :now="now"
          :quota="quota"
          :business="business.data.value"
          :refreshing="refreshing"
          @refresh="refresh"
          @waiting="togglePreview('waiting', $event)"
          @organization="focusOrganization"
          @risks="openRisks"
          @projects="(stage, event, health) => openProjects(stage, event, '', health)"
        />
        <section class="kb-canvas kb-board-glass" :aria-label="t('company.overview.organization')">
          <p v-if="status === 'error'" class="kb-note kb-note--danger" role="alert">{{ t('company.loadFailed') }}</p>
          <p v-else-if="status === 'loading'" class="kb-note" role="status">{{ t('company.loading') }}</p>
          <template v-else>
            <p v-if="treeStale" class="kb-note kb-note--danger" role="alert">
              {{ t('company.overview.previousTree') }}
            </p>
            <CompanyTree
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
            />
          </template>
        </section>
      </div>
      <div class="kb-board-side">
        <BoardAttention
          v-if="status === 'ok' && previewLane"
          class="kb-board-glass"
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
          class="kb-board-glass"
          :board="board"
          :selected="selected"
          :now="now"
          :signals="signals"
          :partial="partial"
          @close="close"
          @select="onSelect"
        />
        <BoardOverview
          v-show="status !== 'ok' || (!selected && !previewLane)"
          :board="board"
          :tree-status="status"
          :business="business.data.value"
          :business-status="business.status.value"
          :partial="partial"
          :now="now"
          :waiting="queueItems.waiting"
          :review-count="queueCounts.review"
          :stuck="queueItems.stuck"
          :risk-value="riskCountLabel"
          :risk-projects="riskProjects"
          :telemetry="telemetry.data.value"
          :telemetry-status="telemetry.status.value"
          @risks="openRisks"
          @queue="togglePreview"
          @signal="showSignal"
          @item="openAttentionItem"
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
      :business-status="business.status.value"
      @close="restoreRiskFocus"
      @queue="openRiskQueue"
      @signal="showSignal"
    />
    <BoardRiskAction v-if="actionSignal" :signal="actionSignal" @close="closeSignal" />
  </q-page>
</template>

<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue';
import { useQuasar } from 'quasar';
import { useI18n } from 'vue-i18n';
import { useRoute, useRouter } from 'vue-router';
import { decideInboxItem, isConflictError } from '../features/approval/api';
import { getCodingTask, type CodingTask } from '../features/coding/api';
import { createAgentBridgeService } from '../services';
import BoardInspector from '../components/company/BoardInspector.vue';
import BoardAttention from '../components/company/BoardAttention.vue';
import type { AttentionItem, AttentionTaskState, Lane } from '../components/company/BoardAttention.vue';
import BoardCommandSummary from '../components/company/BoardCommandSummary.vue';
import BoardProjects from '../components/company/BoardProjects.vue';
import { groupCompanyProjects } from '../features/company/commandFacts';
import type { OfficeProjectHealth, OfficeProjectStage } from '../features/office/types';
import BoardOverview from '../components/company/BoardOverview.vue';
import BoardRiskAction from '../components/company/BoardRiskAction.vue';
import type { OpsAnomaly } from '../features/ceoboard/types';
import BoardRisks from '../components/company/BoardRisks.vue';
import CompanyTree from '../components/company/CompanyTree.vue';
import { shouldAllowNativeContextMenu } from '../composables/useContextMenuGuard';
import { attentionQuery, readAttentionLocation, type AttentionTab } from '../features/company/attentionLocation';
import { BOARD_PROJECT_LIMIT, useCompanyTree } from '../features/company/useCompanyTree';
import { evaluateProjectView } from '../features/projects/model';
import { isForbiddenApiError, parseKratosApiError } from '../utils/kratosError';

const FOLD_KEY = 'aranea:board:fold:v1';

const $q = useQuasar();
const { t, locale } = useI18n();
const router = useRouter();
const route = useRoute();
const { status, partial, nowIso, board, signals, refresh, refreshing, treeStale, business, projects, telemetry } =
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
  projects.data.value
    ?.filter((project) => project.company_id)
    .map((project) => evaluateProjectView(project, now.value)),
);
const companyProjects = computed(() => groupCompanyProjects(projectRows.value));
const riskProjects = computed(() =>
  (projectRows.value ?? []).filter(
    (project) => project.stage !== 'completed' && project.effective_health !== 'on_track',
  ),
);
const riskCount = computed(() => queueCounts.value.stuck + riskProjects.value.length + signals.value.length);
const riskCountLabel = computed(() => {
  const incomplete =
    status.value !== 'ok' ||
    treeStale.value ||
    partial.value.includes('delegated') ||
    business.status.value !== 'ok' ||
    projects.status.value !== 'ok' ||
    (projects.data.value?.length ?? 0) >= BOARD_PROJECT_LIMIT;
  return incomplete ? (riskCount.value ? `${riskCount.value}+` : '—') : riskCount.value;
});

function focusOrganization() {
  document.querySelector<HTMLElement>('.kb-preview-identity')?.focus();
}

function onContextMenu(event: MouseEvent) {
  if (!shouldAllowNativeContextMenu(event)) event.preventDefault();
}

function onEscape(event: KeyboardEvent) {
  if (event.defaultPrevented) return;
  if (previewLane.value) void closePreview();
  else if (selected.value) close();
}

const actionSignal = ref<OpsAnomaly>();
let signalTrigger: HTMLElement | null = null;
function showSignal(signal: OpsAnomaly, event?: Event) {
  signalTrigger = (event?.currentTarget as HTMLElement | null) ?? riskTrigger;
  actionSignal.value = signal;
}
function closeSignal() {
  actionSignal.value = undefined;
  void nextTick(() => signalTrigger?.focus());
}

function openRisks(event: Event) {
  riskTrigger = event.currentTarget as HTMLElement;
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
  projectTrigger = event.currentTarget as HTMLElement;
  projectStage.value = stage;
  projectsOpen.value = true;
}

function restoreRiskFocus() {
  riskTrigger?.focus();
}

function restoreProjectFocus() {
  projectTrigger?.focus();
}

/** '' = 右侧检视关着；me / co:<id> / dept:<coId>:<deptId> / agent:<coId>:<deptId>:<agentId> */
const selected = ref('');
let trigger: HTMLElement | null = null;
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
    closePreview();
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
  // 再点一次同一个节点就关上
  if (selected.value === id) close();
  else selected.value = id;
}

function close() {
  selected.value = '';
  const back = trigger;
  trigger = null;
  void nextTick(() => back?.isConnected && back.focus());
}

// ——— 收放：公司收起部门、部门展开 Agent（本机记住，读写失败不影响使用） ———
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
    // 存不了不影响收放
  }
});
</script>
