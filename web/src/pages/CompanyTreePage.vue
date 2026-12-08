<template>
  <!--
    看板 › 总览：一张图管全部公司（我 → 公司 → 部门 → Agent），画布占满整页。
    点节点在右侧看详情；公司可收起部门、部门可展开 Agent，收放状态记在本机。
    数据只用已有的：组织、名册、收件箱、交办与执行态、定时任务、今日用量、经营信号；每 60 秒和切回页面时刷新。
  -->
  <q-page
    class="app-standard-page kb-page kb-preview-page"
    :class="{ 'kb-page--insp': selected || previewLane }"
    @keydown.esc="previewLane && closePreview()"
  >
    <Teleport defer to="#app-tab-actions">
      <q-btn
        flat
        dense
        round
        icon="unfold_less"
        :title="t('company.foldAll')"
        :aria-label="t('company.foldAll')"
        @click="foldAll"
      />
      <q-btn
        flat
        dense
        round
        icon="unfold_more"
        :title="t('company.unfoldAll')"
        :aria-label="t('company.unfoldAll')"
        @click="unfoldAll"
      />
    </Teleport>

    <p v-if="status === 'error'" class="kb-note kb-note--danger" role="alert">{{ t('company.loadFailed') }}</p>
    <p v-else-if="status === 'loading'" class="kb-note" role="status">{{ t('company.loading') }}</p>
    <template v-else>
      <div class="kb-preview-layout" :class="{ 'kb-preview-layout--focus': previewLane }">
        <div class="kb-canvas">
          <CompanyTree
            :board="board"
            :now="now"
            :selected="previewItem?.node ?? selected"
            :folded="folded"
            :opened="opened"
            :active-queue="previewLane"
            :queue-counts="queueCounts"
            @select="onSelect"
            @queue="togglePreview"
            @toggle-company="folded = flip(folded, $event)"
            @toggle-dept="opened = flip(opened, $event)"
          />
        </div>
        <BoardAttention
          v-if="previewLane"
          :lane="previewLane"
          :items="queueItems[previewLane]"
          :active="previewItem"
          :coding-id="codingId"
          :task="attentionTask"
          :task-state="attentionTaskState"
          :detail-tab="attentionLocation.tab"
          :diff-target="attentionDiffTarget"
          :partial="partial.length > 0"
          :deciding="decidingAttention"
          @close="closePreview"
          @back="backToQueue"
          @pick="pickPreview"
          @retry="attentionRefresh++"
          @tab="setPreviewTab"
          @decide="onDecideAttention"
        />
        <BoardInspector
          v-else-if="selected"
          :board="board"
          :selected="selected"
          :now="now"
          :signals="signals"
          :partial="partial"
          @close="close"
          @select="onSelect"
        />
      </div>
    </template>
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
import CompanyTree from '../components/company/CompanyTree.vue';
import { attentionQuery, readAttentionLocation, type AttentionTab } from '../features/company/attentionLocation';
import { useCompanyTree } from '../features/company/useCompanyTree';
import { isForbiddenApiError, parseKratosApiError } from '../utils/kratosError';

const FOLD_KEY = 'aranea:board:fold:v1';

const $q = useQuasar();
const { t } = useI18n();
const router = useRouter();
const route = useRoute();
const { status, partial, nowIso, board, signals, refresh } = useCompanyTree();
const now = computed(() => new Date(nowIso.value));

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

function togglePreview(lane: Lane) {
  if (previewLane.value === lane) {
    closePreview();
    return;
  }
  previewTrigger = document.activeElement as HTMLElement | null;
  void navigatePreview(lane);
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
  decidingAttention.value = true;
  try {
    if (codingId.value) {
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

function foldAll() {
  opened.value = new Set();
  folded.value = new Set(board.value.companies.map((c) => c.id));
}

function unfoldAll() {
  folded.value = new Set();
  opened.value = new Set(board.value.companies.flatMap((c) => c.depts.map((d) => d.id)));
}

watch([folded, opened], () => {
  try {
    localStorage.setItem(FOLD_KEY, JSON.stringify({ folded: [...folded.value], opened: [...opened.value] }));
  } catch {
    // 存不了不影响收放
  }
});
</script>

<style scoped lang="sass">
.kb-preview-page
  :deep(.kb-preview-root)
    cursor: default
  :deep(.kb-preview-identity)
    display: flex
    flex: 1 1 auto
    align-items: center
    gap: var(--nt-space-3)
    min-width: 0
    padding: 0
    background: none
    border: 0
    color: inherit
    text-align: left
    cursor: pointer
  :deep(.kb-preview-root-loop)
    overflow: visible
  :deep(.kb-preview-cell)
    position: relative
    height: auto
    min-height: 52px
    border: 1px solid transparent
    color: var(--nt-text-1)
    text-align: left
    font: inherit
    cursor: pointer
    &:first-child
      border-start-start-radius: var(--nt-radius-m)
      border-end-start-radius: var(--nt-radius-m)
    &:last-child
      border-start-end-radius: var(--nt-radius-m)
      border-end-end-radius: var(--nt-radius-m)
    &:focus-visible
      z-index: 1
    &:hover
      border-color: var(--nt-border-2)
      background: var(--nt-data-raised)
    &[aria-pressed='true']
      border-color: var(--nt-accent-border)
      background: var(--nt-bg-2)
      .kb-preview-cell-arrow
        color: var(--nt-accent)
    b
      color: var(--nt-accent)
      font-size: var(--nt-fs-title)
      font-weight: 600
    &.kb-loop__cell--waiting b
      color: var(--nt-warn)
    &.kb-loop__cell--running b
      color: var(--nt-run)
    &.kb-loop__cell--stuck b
      color: var(--nt-danger)
  :deep(.kb-preview-identity:focus-visible), :deep(.kb-preview-cell:focus-visible)
    outline: var(--focus-ring)
    outline-offset: 4px
  :deep(.kb-preview-cell-label)
    font-size: var(--nt-fs-micro)
  :deep(.kb-preview-cell-arrow)
    position: absolute
    right: var(--nt-space-1)
    top: var(--nt-space-1)
    color: var(--nt-text-3)

.kb-preview-layout
  display: flex
  flex: 1 1 auto
  min-width: 0
  min-height: 0
  gap: var(--nt-space-4)
  .kb-canvas
    min-height: 0

@media (min-width: 1100px)
  .kb-preview-layout--focus
    :deep(.kb-preview-insp)
      width: min(360px, 34vw)
    :deep(.kb-cols)
      grid-template-columns: repeat(var(--kb-cols), minmax(188px, 1fr))
      column-gap: var(--nt-space-3)
    :deep(.kb-node.kb-co__body)
      padding-inline: var(--nt-space-2)
    :deep(.kb-co__body > .kb-row:first-child .kb-state)
      display: none
    :deep(.kb-co__body .kb-loop__cell)
      padding-inline: var(--nt-space-1)

@media (max-width: 799px)
  .kb-preview-page
    height: auto
  .kb-preview-layout
    flex-direction: column
  .kb-preview-layout--focus .kb-preview-insp
    order: -1
</style>
