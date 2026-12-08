<template>
  <q-page class="app-standard-page app-registry-page">
    <Teleport defer to="#app-tab-actions">
      <q-btn
        v-if="returnToAttention"
        flat
        dense
        no-caps
        icon="arrow_back"
        :to="returnToAttention"
        :label="t('company.attention.returnToBoard')"
      />
      <q-btn
        outline
        dense
        no-caps
        color="primary"
        icon="refresh"
        :label="t('common.refresh')"
        :loading="loading"
        @click="loadTasks(true)"
      />
      <q-btn
        outline
        dense
        no-caps
        color="primary"
        icon="settings"
        :label="t('codingWorkflow.page.manage')"
        @click="router.push('/settings/coding-tools')"
      />
    </Teleport>

    <q-banner v-if="agents.length === 0 && !loading && !error" rounded class="app-banner-info q-mb-md">
      <template #avatar><q-icon name="terminal" color="primary" /></template>
      {{ t('codingWorkflow.page.noTools') }}
      <template #action>
        <q-btn
          flat
          color="primary"
          :label="t('codingWorkflow.page.addTool')"
          @click="router.push('/settings/coding-tools')"
        />
      </template>
    </q-banner>

    <!-- 顶部发起条 -->
    <q-card flat class="app-registry-panel q-mb-md">
      <q-card-section>
        <div class="row q-col-gutter-sm items-center">
          <q-select
            v-model="dispatchProject"
            class="col-12 col-md-3"
            dense
            outlined
            emit-value
            map-options
            :label="t('cc.compose.project')"
            :options="projectOptions"
          >
            <template #prepend><q-icon name="folder_open" /></template>
          </q-select>
          <q-input
            v-model="dispatchPrompt"
            class="col-12 col-md"
            dense
            outlined
            :label="t('codingWorkflow.page.taskDescription')"
            :placeholder="t('codingWorkflow.page.taskPlaceholder')"
            @keyup.enter="dispatch"
          />
          <q-select
            v-model="dispatchAgentKey"
            class="col-12 col-md-2"
            dense
            outlined
            emit-value
            map-options
            :label="t('chat.toolConfirmTool')"
            :options="agentOptions"
          />
          <q-btn
            class="col-12 col-md-auto"
            color="primary"
            rounded
            unelevated
            icon="send"
            :label="t('codingWorkflow.page.dispatch')"
            :loading="dispatching"
            :disable="!dispatchProject || !dispatchPrompt.trim()"
            @click="dispatch"
          />
        </div>
        <q-expansion-item
          dense
          dense-toggle
          expand-separator
          :label="t('toolsPage.editor.navAdvanced')"
          header-class="text-grey-7 q-pl-none"
          class="q-mt-xs"
        >
          <div class="text-caption text-grey-7 q-pb-sm">
            {{ t('codingWorkflow.page.defaultAutonomy', { level: autonomyLabel(selectedAgent?.defaultAutonomy) }) }}
            {{ t('codingWorkflow.page.autonomyHint') }}
          </div>
        </q-expansion-item>
      </q-card-section>
    </q-card>

    <AppStatePanel
      v-if="pageState === 'error'"
      class="q-mb-md"
      variant="error"
      :description="error"
      :action-label="t('common.retry')"
      action-icon="refresh"
      @action="loadTasks()"
    />
    <AppStatePanel v-else-if="pageState === 'forbidden'" class="q-mb-md" variant="forbidden" />
    <AppStatePanel v-else-if="pageState === 'loading'" variant="loading" :rows="4" />
    <AppStatePanel
      v-else-if="pageState === 'empty'"
      variant="empty"
      :title="t('codingWorkflow.page.noTasks')"
      :description="t('codingWorkflow.page.createFirst')"
      icon="task_alt"
    />

    <template v-else>
      <AppStatePanel
        v-if="pageState === 'partial'"
        class="q-mb-md"
        variant="partial"
        dense
        :description="error"
        :action-label="t('common.retry')"
        action-icon="refresh"
        @action="loadTasks()"
      />

      <div class="row items-center justify-between q-mb-sm">
        <q-tabs v-model="viewMode" dense no-caps class="text-grey-8">
          <q-tab name="grouped" :label="t('codingWorkflow.page.groupByTool')" />
          <q-tab name="all" :label="t('uiSystem.operations.all')" />
        </q-tabs>
        <div class="row items-center q-gutter-sm">
          <q-checkbox
            dense
            data-test="select-all"
            :aria-label="t('shell.bulkBar.selectAllPage')"
            :model-value="codingPageAllSelected"
            @update:model-value="toggleAllCodingTasks"
          />
          <span class="text-caption text-grey-6">{{ t('codingWorkflow.page.total', { count: tasks.length }) }}</span>
        </div>
      </div>

      <div class="coding-workspace" :class="{ 'coding-workspace--inspecting': inspectorOpen }">
        <div class="coding-workspace__main">
          <!-- 按工具分组泳道 -->
          <template v-if="viewMode === 'grouped'">
            <section v-for="lane in lanes" :key="lane.key" class="q-mb-md">
              <div class="row items-center q-gutter-sm q-mb-xs">
                <q-avatar size="28px" color="primary" text-color="white" class="text-weight-bold">
                  <img
                    v-if="lane.agent?.iconUrl"
                    :src="lane.agent.iconUrl"
                    :alt="lane.agent.displayName || lane.agent.agentKey"
                  />
                  <template v-else>{{ agentInitial(lane.agent) }}</template>
                </q-avatar>
                <span class="text-weight-bold">{{ lane.agent?.displayName || lane.key }}</span>
                <q-badge color="grey-4" text-color="grey-9" :label="String(lane.tasks.length)" />
              </div>
              <div v-if="lane.tasks.length === 0" class="text-caption text-grey-6 q-pl-lg q-pb-sm">
                {{ t('chat.execution.noTasks') }}
              </div>
              <CodingTaskCard
                v-for="task in lane.tasks"
                :key="task.id"
                :task="task"
                :agent="lane.agent"
                :expanded="expandedIds.has(task.id ?? '')"
                :now="now"
                selectable
                :selected="isCodingTaskSelected(task.id || '')"
                @inspect="inspectTask"
                @toggle="toggleExpanded"
                @toggle-select="toggleCodingTaskSelected"
                @updated="onTaskUpdated"
                @redo="onRedo"
              />
            </section>
          </template>

          <!-- 全部 -->
          <template v-else>
            <CodingTaskCard
              v-for="task in sortedTasks"
              :key="task.id"
              :task="task"
              :agent="agentByKey(task.agentKey)"
              :expanded="expandedIds.has(task.id ?? '')"
              :now="now"
              selectable
              :selected="isCodingTaskSelected(task.id || '')"
              @inspect="inspectTask"
              @toggle="toggleExpanded"
              @toggle-select="toggleCodingTaskSelected"
              @updated="onTaskUpdated"
              @redo="onRedo"
            />
          </template>
        </div>
        <AppRegistryInspector
          v-model="inspectorOpen"
          :title="inspectedTask?.prompt?.split('\n')[0] || t('shell.registry.inspect')"
          :eyebrow="inspectedTask ? `TASK / ${inspectedTask.id || '—'}` : undefined"
        >
          <div v-if="inspectedTask" class="registry-inspector-stack">
            <dl class="coding-inspector-outcome" aria-live="polite">
              <div>
                <dt>{{ t('codingWorkflow.review.executionResult') }}</dt>
                <dd>{{ statusLabel(inspectedTask.status) }}</dd>
              </div>
              <div v-if="inspectedReview">
                <dt>{{ t('codingWorkflow.review.acceptanceResult') }}</dt>
                <dd :data-result="inspectedReview.result">{{ inspectedReview.label }}</dd>
              </div>
            </dl>
            <q-btn
              v-if="inspectedTask.id && (inspectedReview?.result === 'pending' || inspectedReview?.result === 'rework')"
              class="coding-inspector-review-action"
              outline
              no-caps
              icon="fact_check"
              :label="t('codingWorkflow.review.locateActions')"
              @click="locateReviewActions(inspectedTask.id)"
            />
            <CodingDraftPullRequest :key="inspectedTask.id" :task="inspectedTask" />
            <dl class="registry-facts">
              <div>
                <dt>{{ t('shell.registry.identifier') }}</dt>
                <dd class="mono">{{ inspectedTask.id || '—' }}</dd>
              </div>
              <div>
                <dt>{{ t('shell.registry.tool') }}</dt>
                <dd>{{ agentByKey(inspectedTask.agentKey)?.displayName || inspectedTask.agentKey || '—' }}</dd>
              </div>
              <div>
                <dt>{{ t('shell.registry.project') }}</dt>
                <dd>{{ inspectedTask.projectName || '—' }}</dd>
              </div>
              <div>
                <dt>{{ t('shell.registry.createdAt') }}</dt>
                <dd class="mono">{{ formatDateTime(inspectedTask.createdAt) }}</dd>
              </div>
            </dl>
            <section class="registry-inspector-section">
              <h3>{{ t('shell.registry.description') }}</h3>
              <p class="registry-inspector-description registry-inspector-preline">{{ inspectedTask.prompt || '—' }}</p>
            </section>
            <section v-if="inspectedTask.lastExcerpt" class="registry-inspector-section">
              <h3>{{ t('shell.registry.latestStep') }}</h3>
              <p class="registry-inspector-description">{{ inspectedTask.lastExcerpt }}</p>
            </section>
            <section v-if="inspectedTask.summary || inspectedTask.error" class="registry-inspector-section">
              <h3>{{ t('shell.registry.summary') }}</h3>
              <p class="registry-inspector-description">{{ inspectedTask.summary || inspectedTask.error }}</p>
            </section>
            <CodingResumeSession
              :key="`resume-${inspectedTask.id}`"
              :task="inspectedTask"
              @resumed="onSessionResumed"
            />
          </div>
        </AppRegistryInspector>
      </div>

      <BulkActionBar
        v-if="codingSelectedCount > 0"
        :count="codingSelectedCount"
        :total="tasks.length"
        :actions="codingBulkActions"
        :busy="codingBulkBusy"
        :error="codingBulkError"
        @run="runCodingBulk"
        @clear="clearCodingSelection"
      />
    </template>

    <!-- 候选项目选择 -->
    <AppDialog
      v-model="candidatesOpen"
      persistent
      size="sm"
      :title="t('codingWorkflow.page.multipleProjects')"
      :subtitle="t('codingWorkflow.page.selectProject')"
    >
      <q-list separator>
        <q-item v-for="c in candidates" :key="c.id" v-ripple clickable @click="pickCandidate(c)">
          <q-item-section avatar><q-icon name="folder_open" color="amber-8" /></q-item-section>
          <q-item-section>
            <q-item-label class="text-weight-medium">{{ c.name }}</q-item-label>
            <q-item-label caption class="text-grey-7">{{ c.path }}</q-item-label>
          </q-item-section>
          <q-item-section side><q-icon name="chevron_right" /></q-item-section>
        </q-item>
      </q-list>
    </AppDialog>
  </q-page>
</template>

<script setup lang="ts">
import { i18n as workflowI18n } from '../i18n';
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { useQuasar } from 'quasar';
import { useRoute, useRouter } from 'vue-router';
import { useI18n } from 'vue-i18n';
import AppDialog from '../components/common/AppDialog.vue';
import AppStatePanel from '../components/common/AppStatePanel.vue';
import BulkActionBar from '../components/common/BulkActionBar.vue';
import AppRegistryInspector from '../components/layout/AppRegistryInspector.vue';
import CodingTaskCard from '../features/coding/CodingTaskCard.vue';
import CodingDraftPullRequest from '../features/coding/CodingDraftPullRequest.vue';
import CodingResumeSession from '../features/coding/CodingResumeSession.vue';
import { attentionQuery, readAttentionLocation } from '../features/company/attentionLocation';
import { resolvePageState } from './pageState';
import {
  agentInitial,
  autonomyLabel,
  dispatchCodingTask,
  getCodingTask,
  formatDateTime,
  isActiveStatus,
  listCodingAgents,
  listCodingProjects,
  listCodingTasks,
  parseTime,
  statusLabel,
} from '../features/coding/api';
import type { CodingAgent, CodingTask, ProjectCandidate } from '../features/coding/api';
import { useCodingTasksBulk } from '../features/coding/useCodingTasksBulk';
import { isForbiddenApiError } from '../utils/kratosError';
import { randomUUID } from '../utils/uuid';

const LAST_PROJECT_KEY = 'coding-tasks:last-project';

const $q = useQuasar();
const route = useRoute();
const router = useRouter();
const returnToAttention = computed(() => {
  const { lane, item, tab } = readAttentionLocation(route.query);
  return lane ? { name: 'ceo-company', query: attentionQuery(lane, item, tab) } : undefined;
});
const { t } = useI18n();

const loading = ref(false);
const error = ref('');
/** 403 / PERMISSION_DENIED：页面渲染 forbidden 态，不提供重试。 */
const forbidden = ref(false);
const agents = ref<CodingAgent[]>([]);
const tasks = ref<CodingTask[]>([]);
const viewMode = ref<'grouped' | 'all'>('grouped');
const expandedIds = ref<Set<string>>(new Set());
const now = ref(Date.now());

const dispatchProject = ref('');
const dispatchPrompt = ref('');
const dispatchAgentKey = ref('');
const dispatching = ref(false);

/** 五态判定：错误优先于空态，有数据时失败降级为 partial 横幅。 */
const pageState = computed(() =>
  resolvePageState({
    loading: loading.value,
    error: error.value,
    count: tasks.value.length,
    forbidden: forbidden.value,
  }),
);

const candidatesOpen = ref(false);
const candidates = ref<ProjectCandidate[]>([]);
const inspectorOpen = ref(false);
const inspectedTask = ref<CodingTask | null>(null);
const inspectedReview = computed(() => {
  const task = inspectedTask.value;
  if (!task) return undefined;
  const { reviewStatus, evidenceId, reviewedEvidenceId } = task;
  if (
    reviewStatus === 'rework' ||
    (reviewStatus === 'approved' && evidenceId && reviewedEvidenceId && evidenceId !== reviewedEvidenceId)
  ) {
    return { result: 'rework', label: t('codingWorkflow.review.approveAgain') };
  }
  switch (reviewStatus) {
    case 'approved':
      return { result: 'approved', label: t('codingWorkflow.card.approved') };
    case 'rejected':
      return { result: 'rejected', label: t('codingWorkflow.card.returned') };
    case 'archived':
      return { result: 'archived', label: t('codingWorkflow.card.archived') };
    default:
      return task.status === 'done' ? { result: 'pending', label: t('company.loop.review') } : undefined;
  }
});

let taskPollTimer: ReturnType<typeof setInterval> | null = null;
let clockTimer: ReturnType<typeof setInterval> | null = null;

const projectList = ref<Awaited<ReturnType<typeof listCodingProjects>>>([]);

const projectOptions = computed(() => {
  const last = dispatchProject.value;
  const items = [...projectList.value];
  // 最近使用的项目排在最前。
  items.sort((a, b) => (a.name === last ? -1 : b.name === last ? 1 : 0));
  return items.map((p) => ({ label: `${p.name}（${p.path}）`, value: p.name ?? '' }));
});

const agentOptions = computed(() => [
  { label: workflowI18n.global.t('codingWorkflow.page.auto'), value: '' },
  ...agents.value
    .filter((a) => a.enabled)
    .map((a) => ({ label: a.displayName || a.agentKey || '', value: a.agentKey ?? '' })),
]);

const selectedAgent = computed(() => agents.value.find((a) => a.agentKey === dispatchAgentKey.value));

const sortedTasks = computed(() => [...tasks.value].sort((a, b) => parseTime(b.createdAt) - parseTime(a.createdAt)));

const lanes = computed(() => {
  const result: { key: string; agent: CodingAgent | undefined; tasks: CodingTask[] }[] = [];
  for (const agent of agents.value.filter((a) => a.enabled)) {
    result.push({
      key: agent.agentKey ?? '',
      agent,
      tasks: sortedTasks.value.filter((t) => t.agentKey === agent.agentKey),
    });
  }
  // 兜底：任务里出现但不在启用工具列表中的 agentKey 也成组，避免任务被隐藏。
  const known = new Set(result.map((l) => l.key));
  const orphans = sortedTasks.value.filter((t) => !known.has(t.agentKey ?? ''));
  if (orphans.length > 0) {
    const byKey = new Map<string, CodingTask[]>();
    for (const t of orphans) {
      const k = t.agentKey ?? '';
      if (!byKey.has(k)) byKey.set(k, []);
      byKey.get(k)?.push(t);
    }
    for (const [key, list] of byKey) {
      result.push({ key, agent: agentByKey(key), tasks: list });
    }
  }
  return result;
});

function agentByKey(key: string | undefined): CodingAgent | undefined {
  return agents.value.find((a) => a.agentKey === key);
}

const {
  count: codingSelectedCount,
  pageAllSelected: codingPageAllSelected,
  busy: codingBulkBusy,
  error: codingBulkError,
  actions: codingBulkActions,
  isSelected: isCodingTaskSelected,
  toggleRow: toggleCodingTaskSelected,
  toggleAll: toggleAllCodingTasks,
  clear: clearCodingSelection,
  run: runCodingBulk,
} = useCodingTasksBulk(sortedTasks, loadTasks);

// 视图切换（按工具分组 / 全部）会改变可见任务集合，必须清空选择，避免误操作不可见任务。
watch(viewMode, () => clearCodingSelection());

function inspectTask(task: CodingTask) {
  inspectedTask.value = task;
  inspectorOpen.value = true;
  const id = task.id;
  if (id && (task.worktreeId || task.reviewedEvidenceId)) {
    void refreshInspectedTask(id);
  }
}

async function locateReviewActions(id: string) {
  expandedIds.value = new Set([...expandedIds.value, id]);
  inspectorOpen.value = false;
  await nextTick();
  await nextTick();
  const actions = document.getElementById(`coding-review-actions-${id}`);
  actions?.focus({ preventScroll: true });
  actions?.scrollIntoView({ block: 'center' });
}

let inspectionRequest = 0;
async function refreshInspectedTask(id: string) {
  const request = ++inspectionRequest;
  try {
    const latest = await getCodingTask(id, { skipErrorNotify: true });
    if (request === inspectionRequest && inspectorOpen.value && inspectedTask.value?.id === id)
      inspectedTask.value = latest;
  } catch {
    // The selected record remains available if its live checkout cannot be read.
  }
}

async function onTaskUpdated() {
  const id = inspectorOpen.value ? inspectedTask.value?.id : undefined;
  await Promise.all([loadTasks(), id ? refreshInspectedTask(id) : undefined]);
}

function onSessionResumed(task: CodingTask) {
  if (inspectedTask.value?.id === task.id) inspectedTask.value = task;
  void loadTasks();
}

const hasActiveTasks = computed(() => tasks.value.some((t) => isActiveStatus(t.status)));

async function loadTasks(manual = false) {
  loading.value = true;
  error.value = '';
  forbidden.value = false;
  try {
    tasks.value = await listCodingTasks(100);
    if (manual)
      $q.notify({
        type: 'positive',
        message: workflowI18n.global.t('codingWorkflow.page.refreshed', { count: tasks.value.length }),
        timeout: 2000,
      });
  } catch (err) {
    error.value = err instanceof Error ? err.message : workflowI18n.global.t('codingWorkflow.page.loadFailed');
    forbidden.value = isForbiddenApiError(err);
  } finally {
    loading.value = false;
  }
  syncTaskPolling();
}

async function loadMeta() {
  try {
    const [a, p] = await Promise.all([listCodingAgents(), listCodingProjects()]);
    agents.value = a;
    projectList.value = p;
    const last = localStorage.getItem(LAST_PROJECT_KEY) ?? '';
    if (!dispatchProject.value) {
      dispatchProject.value = p.find((x) => x.name === last)?.name ?? p[0]?.name ?? '';
    }
  } catch (err) {
    error.value =
      err instanceof Error ? err.message : workflowI18n.global.t('codingWorkflow.page.loadToolsAndProjectsFailed');
  }
}

function syncTaskPolling() {
  if (shouldPoll() && !taskPollTimer) {
    taskPollTimer = setInterval(() => {
      if (document.hidden) return;
      if (!hasActiveTasks.value) {
        stopTaskPolling();
        return;
      }
      void loadTasks();
    }, 3000);
  } else if (!shouldPoll() && taskPollTimer) {
    stopTaskPolling();
  }
}

function shouldPoll(): boolean {
  return hasActiveTasks.value && !document.hidden;
}

function stopTaskPolling() {
  if (taskPollTimer) {
    clearInterval(taskPollTimer);
    taskPollTimer = null;
  }
}

function onVisibility() {
  if (document.hidden) {
    stopTaskPolling();
  } else {
    syncTaskPolling();
    if (hasActiveTasks.value) void loadTasks();
  }
}

let pendingDispatch: { signature: string; id: string } | undefined;

async function dispatch() {
  if (dispatching.value || !dispatchProject.value || !dispatchPrompt.value.trim()) return;
  const signature = JSON.stringify([dispatchAgentKey.value, dispatchProject.value, dispatchPrompt.value.trim()]);
  if (pendingDispatch?.signature !== signature) pendingDispatch = { signature, id: randomUUID() };
  dispatching.value = true;
  try {
    const res = await dispatchCodingTask({
      requestId: pendingDispatch.id,
      agentKey: dispatchAgentKey.value,
      projectQuery: dispatchProject.value,
      prompt: dispatchPrompt.value.trim(),
    });
    if (res.task?.id) {
      pendingDispatch = undefined;
      localStorage.setItem(LAST_PROJECT_KEY, dispatchProject.value);
      const failed = res.task.status === 'failed' || res.task.status === 'cancelled';
      $q.notify({
        type: failed ? 'warning' : 'positive',
        message: failed
          ? res.task.error || t('company.attention.dispatchStopped')
          : workflowI18n.global.t('codingWorkflow.page.dispatched'),
      });
      const id = res.task.id;
      if (!failed) dispatchPrompt.value = '';
      await loadTasks();
      expandedIds.value = new Set([...expandedIds.value, id]);
    } else if ((res.candidates ?? []).length > 0) {
      candidates.value = res.candidates ?? [];
      candidatesOpen.value = true;
    } else {
      $q.notify({ type: 'warning', message: workflowI18n.global.t('codingWorkflow.page.noDispatchedTask') });
    }
  } catch (err) {
    $q.notify({
      type: 'negative',
      message: err instanceof Error ? err.message : workflowI18n.global.t('codingWorkflow.page.dispatchFailed'),
    });
  } finally {
    dispatching.value = false;
  }
}

async function pickCandidate(c: ProjectCandidate) {
  candidatesOpen.value = false;
  if (!c.name) return;
  dispatchProject.value = c.name;
  await dispatch();
}

function toggleExpanded(id: string | undefined) {
  if (!id) return;
  const next = new Set(expandedIds.value);
  if (next.has(id)) next.delete(id);
  else next.add(id);
  expandedIds.value = next;
}

function onRedo(task: CodingTask) {
  dispatchPrompt.value = workflowI18n.global
    .t('codingWorkflow.page.retryPrompt', { prompt: task.prompt ?? '', feedback: task.reviewComment ?? '' })
    .trim();
  if (task.projectName) dispatchProject.value = task.projectName;
  if (task.agentKey) dispatchAgentKey.value = task.agentKey;
  $q.notify({ type: 'info', message: workflowI18n.global.t('codingWorkflow.page.redoReady') });
}

let focusRequest = 0;
async function focusTask() {
  const request = ++focusRequest;
  const id = typeof route.query.focus === 'string' ? route.query.focus : '';
  if (!id) return;
  const inList = tasks.value.find((task) => task.id === id);
  const inspect = route.query.review === '1';
  if (inList) {
    expandedIds.value = new Set([...expandedIds.value, id]);
    if (inspect) inspectTask(inList);
    return;
  }
  try {
    const task = await getCodingTask(id);
    if (request !== focusRequest) return;
    viewMode.value = 'all';
    tasks.value = [task, ...tasks.value.filter((item) => item.id !== id)];
    expandedIds.value = new Set([...expandedIds.value, id]);
    if (inspect) inspectTask(task);
  } catch {
    if (request === focusRequest) $q.notify({ type: 'warning', message: t('company.attention.loadFailed') });
  }
}
watch(
  () => [route.query.focus, route.query.review],
  () => void focusTask(),
);

onMounted(async () => {
  await loadMeta();
  await loadTasks();
  await focusTask();
  clockTimer = setInterval(() => {
    now.value = Date.now();
  }, 1000);
  document.addEventListener('visibilitychange', onVisibility);
});

onBeforeUnmount(() => {
  stopTaskPolling();
  if (clockTimer) clearInterval(clockTimer);
  document.removeEventListener('visibilitychange', onVisibility);
});
</script>

<style scoped lang="sass">
.coding-inspector-outcome
  display: flex
  flex-wrap: wrap
  gap: var(--nt-space-3)
  margin: 0
  padding: var(--nt-space-3)
  background: var(--nt-data-bg)
  border: 1px solid var(--nt-border-1)
  border-radius: var(--nt-radius-l)
  > div
    flex: 1 1 10ch
    min-width: 0
    overflow-wrap: anywhere
  dt
    color: var(--nt-text-2)
    font-size: var(--nt-fs-caption)
  dd
    margin: var(--nt-space-1) 0 0
    color: var(--nt-text-1)
    font-weight: 600
    &[data-result='approved']
      color: var(--nt-success)
    &[data-result='rework'], &[data-result='rejected']
      color: var(--nt-warn)
.coding-inspector-review-action
  align-self: start
  min-height: calc(var(--nt-space-8) + var(--nt-space-3))
</style>
