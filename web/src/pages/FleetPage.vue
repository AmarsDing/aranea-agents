<template>
  <q-page class="fleet-page" :style-fn="pageStyle">
    <div class="fleet-shell">
      <FleetSidebar
        id="fleet-workspaces"
        :class="{ 'fleet-side--narrow-open': showNarrowWorkspaces, 'fleet-side--collapsed': sideCollapsed }"
      />
      <main class="fleet-main">
        <!-- 视图切换放在内容区顶部一行：左栏只留「项目 → worktree」树，不再上下挤两套导航 -->
        <nav class="fleet-tabs" :aria-label="$t('fleet.page.views')">
          <q-btn
            class="fleet-tabs__side-toggle"
            flat
            dense
            no-caps
            :icon="sideCollapsed ? 'left_panel_open' : 'view_sidebar'"
            :label="$t('fleet.workspaceFiles.workspaceList')"
            :title="$t('shell.fleet.toggleSidebar')"
            :aria-label="$t('shell.fleet.toggleSidebar')"
            :aria-expanded="isSidebarExpanded"
            aria-controls="fleet-workspaces"
            @click="toggleSidebar"
          />
          <button
            v-for="v in viewTabs"
            :key="v.view"
            type="button"
            class="fleet-tabs__item"
            :class="{ 'is-active': state.view === v.view }"
            :aria-current="state.view === v.view ? 'page' : undefined"
            @click="state.view = v.view"
          >
            <q-icon :name="v.icon" size="16px" />
            <span>{{ v.label }}</span>
            <span v-if="v.badge" class="fleet-tabs__badge mono" :class="{ 'is-warn': v.warn }">{{ v.badge }}</span>
          </button>
        </nav>
        <div v-if="(attentionReturn || codingReturn) && !reviewWorkspace" class="fleet-review-return">
          <q-btn
            v-if="attentionReturn"
            flat
            no-caps
            icon="arrow_back"
            :to="attentionReturn"
            :label="$t('company.attention.returnToBoard')"
            replace
          />
          <q-btn
            v-if="codingReturn"
            flat
            no-caps
            icon="fact_check"
            :to="codingReturn"
            :label="$t('codingWorkflow.review.openTask')"
          />
        </div>
        <template v-if="state.view === 'workspace'">
          <div v-if="state.error" class="fleet-main__empty" role="alert">
            <q-icon name="cloud_off" size="32px" />
            <p>{{ state.error }}</p>
            <q-btn outline no-caps color="primary" :label="$t('common.retry')" @click="refreshAll" />
          </div>
          <div v-else-if="requestedWorkspace && !targetWorkspace" class="fleet-main__empty" role="status">
            <template v-if="state.loaded">
              <p>{{ $t('fleet.workspaceFiles.unavailableWorkspace') }}</p>
              <q-btn
                outline
                no-caps
                :to="{ name: 'fleet' }"
                replace
                :label="$t('fleet.workspaceFiles.workspaceList')"
              />
            </template>
            <q-spinner v-else />
          </div>
          <template v-else-if="ws">
            <header class="fleet-wsbar">
              <div class="fleet-wsbar__title">
                <h1>{{ ws.name }}</h1>
                <span class="fleet-wsbar__branch mono">
                  <q-icon name="call_split" size="14px" /> {{ ws.branch }}
                  <template v-if="ws.kind !== 'primary'"> ← {{ ws.baseRef }}</template>
                </span>
                <button
                  type="button"
                  class="fleet-wsbar__path mono"
                  :title="$t('fleet.page.copyNamedPath', { path: ws.path })"
                  @click="copyPath(ws.path)"
                >
                  {{ ws.path }}
                </button>
              </div>
              <div v-if="ws.status === 'ready'" class="fleet-wsbar__actions">
                <q-btn
                  v-if="reviewWorkspace && attentionReturn"
                  dense
                  flat
                  no-caps
                  icon="arrow_back"
                  replace
                  :to="attentionReturn"
                  :label="$t('company.attention.returnToBoard')"
                />
                <template v-if="!reviewWorkspace">
                  <q-btn
                    v-if="taskSourceURL"
                    dense
                    flat
                    no-caps
                    icon="open_in_new"
                    :label="$t('fleet.workspace.openSource')"
                    :href="taskSourceURL"
                    target="_blank"
                    rel="noopener noreferrer"
                  />
                  <q-btn
                    v-if="ws.kind === 'worktree' && !ws.archived"
                    dense
                    flat
                    no-caps
                    icon="folder_open"
                    :label="$t('fleet.workspaceFiles.title')"
                    @click="openPanel('files')"
                  />
                  <q-btn
                    v-if="ws.kind === 'worktree' && !ws.archived"
                    dense
                    flat
                    no-caps
                    icon="preview"
                    :label="$t('fleet.workspacePreview.title')"
                    @click="openPanel('preview')"
                  />
                  <q-btn dense flat no-caps no-wrap icon="difference" label="Diff" @click="openPanel('diff')" />
                  <q-btn
                    dense
                    flat
                    no-caps
                    no-wrap
                    icon="account_tree"
                    :label="$t('fleet.terminal.sourceControl')"
                    @click="openPanel('scm')"
                  />
                </template>
                <q-btn-dropdown
                  dense
                  no-caps
                  :flat="reviewWorkspace"
                  :unelevated="!reviewWorkspace"
                  :color="reviewWorkspace ? undefined : 'primary'"
                  :icon="reviewWorkspace ? 'tune' : 'smart_toy'"
                  :label="$t(reviewWorkspace ? 'codingWorkflow.review.workspaceTools' : 'fleet.terminal.openAgent')"
                  :aria-label="
                    $t(reviewWorkspace ? 'codingWorkflow.review.workspaceTools' : 'fleet.terminal.openAgent')
                  "
                >
                  <q-list :dense="!reviewWorkspace">
                    <template v-if="reviewWorkspace">
                      <q-item
                        v-if="taskSourceURL"
                        v-close-popup
                        clickable
                        tag="a"
                        :href="taskSourceURL"
                        target="_blank"
                        rel="noopener noreferrer"
                      >
                        <q-item-section>{{ $t('fleet.workspace.openSource') }}</q-item-section>
                      </q-item>
                      <template v-if="ws.kind === 'worktree' && !ws.archived">
                        <q-item v-close-popup clickable @click="openPanel('files')"
                          ><q-item-section>{{ $t('fleet.workspaceFiles.title') }}</q-item-section></q-item
                        >
                        <q-item v-close-popup clickable @click="openPanel('preview')"
                          ><q-item-section>{{ $t('fleet.workspacePreview.title') }}</q-item-section></q-item
                        >
                      </template>
                      <q-item v-close-popup clickable @click="openPanel('diff')"
                        ><q-item-section>Diff</q-item-section></q-item
                      >
                      <q-item v-close-popup clickable @click="openPanel('scm')"
                        ><q-item-section>{{ $t('fleet.terminal.sourceControl') }}</q-item-section></q-item
                      >
                      <q-separator />
                      <q-item-label header>{{ $t('fleet.terminal.openAgent') }}</q-item-label>
                    </template>
                    <q-item
                      v-for="a in availableAgents"
                      :key="a.id"
                      v-close-popup
                      clickable
                      @click="newTerminal(ws.id, a.id)"
                    >
                      <q-item-section>{{ a.label }}</q-item-section>
                    </q-item>
                    <q-item v-close-popup clickable @click="newTerminal(ws.id, 'shell')"
                      ><q-item-section>{{ $t('fleet.terminal.shell') }}</q-item-section></q-item
                    >
                    <q-item v-if="availableAgents.length === 0" disable
                      ><q-item-section>{{ $t('fleet.page.noTools') }}</q-item-section></q-item
                    >
                  </q-list>
                </q-btn-dropdown>
              </div>
            </header>
            <div v-if="ws.status === 'creating'" class="fleet-main__empty" role="status" aria-live="polite">
              <q-spinner size="28px" />
              <p>{{ $t('fleet.page.creatingWorktree', { branch: ws.branch, base: ws.baseRef }) }}</p>
            </div>
            <div v-else-if="ws.status === 'failed'" class="fleet-main__empty" role="alert">
              <q-icon name="error" size="32px" />
              <p>{{ $t('fleet.page.createFailed', { message: ws.error }) }}</p>
            </div>
            <div v-else-if="layout" class="fleet-panes">
              <FleetPaneNode
                :node="layout.root"
                :layout="layout"
                :workspace-id="ws.id"
                :review-target="reviewWorkspace ? codingReturn : undefined"
              />
            </div>
          </template>
          <div v-else-if="state.loaded" class="fleet-main__empty">
            <q-icon name="account_tree" size="40px" />
            <p>{{ $t('fleet.page.empty') }}</p>
            <p class="fleet-main__muted">{{ $t('fleet.page.addRepository') }}</p>
          </div>
        </template>
        <FleetFeed v-else-if="state.view === 'feed'" />
        <FleetBoard v-else-if="state.view === 'board'" />
        <FleetRuns v-else-if="state.view === 'runs'" />
        <FleetAutomations v-else-if="state.view === 'automations'" />
        <FleetCheckpointsPacePanel v-else-if="state.view === 'checkpoints'" />
      </main>
    </div>
    <FleetStatusBar />
    <FleetCreateDialog />
    <FleetJumpPalette />
  </q-page>
</template>

<script setup lang="ts">
import { i18n as workflowI18n } from '../i18n';
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { useRoute } from 'vue-router';
import { copyToClipboard, Notify } from 'quasar';
import { attentionQuery, readAttentionLocation } from '../features/company/attentionLocation';
import { useFleet, type FleetView } from '../features/fleet/useFleet';
import FleetSidebar from '../features/fleet/components/FleetSidebar.vue';
import FleetPaneNode from '../features/fleet/components/FleetPaneNode.vue';
import FleetFeed from '../features/fleet/components/FleetFeed.vue';
import FleetBoard from '../features/fleet/components/FleetBoard.vue';
import FleetRuns from '../features/fleet/components/FleetRuns.vue';
import FleetAutomations from '../features/fleet/components/FleetAutomations.vue';
import FleetCheckpointsPacePanel from '../features/fleet/components/FleetCheckpointsPacePanel.vue';
import FleetStatusBar from '../features/fleet/components/FleetStatusBar.vue';
import FleetCreateDialog from '../features/fleet/components/FleetCreateDialog.vue';
import FleetJumpPalette from '../features/fleet/components/FleetJumpPalette.vue';

const {
  state,
  currentWorkspace: ws,
  availableAgents,
  layoutFor,
  openPanel,
  newTerminal,
  refreshAll,
  startPolling,
  stopPolling,
  selectWorkspace,
} = useFleet();

const SIDE_COLLAPSED_KEY = 'fleet:sideCollapsed';
function readSideCollapsed(): boolean {
  try {
    return window.localStorage.getItem(SIDE_COLLAPSED_KEY) === '1';
  } catch {
    return false;
  }
}

const needsYou = computed(() => state.terminals.filter((t) => t.status === 'needs_input').length);
const showNarrowWorkspaces = ref(false);
const sideCollapsed = ref(readSideCollapsed());
watch(sideCollapsed, (collapsed) => {
  try {
    window.localStorage.setItem(SIDE_COLLAPSED_KEY, collapsed ? '1' : '0');
  } catch {
    /* ignore storage errors */
  }
});
watch(
  () => state.currentWs,
  () => {
    showNarrowWorkspaces.value = false;
  },
);

function isNarrowViewport(): boolean {
  return Boolean(typeof window !== 'undefined' && window.matchMedia?.('(max-width: 799px)').matches);
}

const isSidebarExpanded = computed(() => (isNarrowViewport() ? showNarrowWorkspaces.value : !sideCollapsed.value));

function toggleSidebar() {
  if (isNarrowViewport()) {
    showNarrowWorkspaces.value = !showNarrowWorkspaces.value;
  } else {
    sideCollapsed.value = !sideCollapsed.value;
  }
}
const runningRuns = computed(
  () =>
    state.terminals.filter((t) => t.role === 'coordinator' && t.status !== 'exited' && t.status !== 'failed').length,
);
const taskSourceURL = computed(() => {
  const value = ws.value?.linkedIssue;
  return value && /^https:\/\/github\.com\/[\w.-]+\/[\w.-]+\/(issues|pull)\/[1-9]\d*$/.test(value) ? value : undefined;
});
const viewTabs = computed<{ view: FleetView; icon: string; label: string; badge?: number; warn?: boolean }[]>(() => [
  {
    view: 'workspace',
    icon: 'terminal',
    label: ws.value
      ? workflowI18n.global.t('fleet.page.workspaceNamed', { name: ws.value.name })
      : workflowI18n.global.t('fleet.page.workspace'),
  },
  { view: 'feed', icon: 'notifications', label: workflowI18n.global.t('fleet.page.activity'), badge: state.unread },
  {
    view: 'board',
    icon: 'view_kanban',
    label: workflowI18n.global.t('fleet.page.agentBoard'),
    badge: needsYou.value,
    warn: needsYou.value > 0,
  },
  // 叫「协调任务」而不是「编排」：外层领域已经叫编排，同名会以为是一回事
  { view: 'runs', icon: 'account_tree', label: workflowI18n.global.t('fleet.page.runs'), badge: runningRuns.value },
  { view: 'automations', icon: 'schedule', label: workflowI18n.global.t('fleet.sidebar.automations') },
  { view: 'checkpoints', icon: 'flag', label: workflowI18n.global.t('cap.extensionsHub.fleetCheckpointsTab') },
]);

const route = useRoute();
const attentionReturn = computed(() => {
  const { lane, item, tab } = readAttentionLocation(route.query);
  return lane && item && route.query.view === 'diff'
    ? { name: 'ceo-company', query: attentionQuery(lane, item, tab) }
    : undefined;
});
const codingReturn = computed(() => {
  const task = route.query.codingTask;
  if (typeof task !== 'string' || !task || route.query.view !== 'diff') return undefined;
  const { lane, item, tab } = readAttentionLocation(route.query);
  return { name: 'tasks', query: { focus: task, review: '1', ...attentionQuery(lane, item, tab) } };
});
const requestedWorkspace = computed(() => (typeof route.query.ws === 'string' ? route.query.ws : ''));
const targetWorkspace = computed(() => state.workspaces.find((w) => w.id === requestedWorkspace.value));
const reviewWorkspace = computed(() =>
  Boolean(
    state.view === 'workspace' &&
    !state.error &&
    targetWorkspace.value?.status === 'ready' &&
    state.currentWs === targetWorkspace.value.id &&
    (attentionReturn.value || codingReturn.value),
  ),
);
let routedWorkspace = '';
let routedDiff = '';

function applyRouteQuery() {
  const view = route.query.view;
  const target = targetWorkspace.value;
  if (!requestedWorkspace.value) {
    if (viewTabs.value.some((entry) => entry.view === view)) state.view = view as FleetView;
    return;
  }
  if (!target) return;
  if (routedWorkspace !== target.id) {
    routedWorkspace = target.id;
    selectWorkspace(target.id);
  }
  if (view === 'diff' && target.status === 'ready' && routedDiff !== target.id && state.currentWs === target.id) {
    routedDiff = target.id;
    openPanel('diff', target.id);
  }
}

watch(
  [requestedWorkspace, () => route.query.view],
  () => {
    routedWorkspace = '';
    routedDiff = '';
    if (requestedWorkspace.value) state.view = 'workspace';
    applyRouteQuery();
  },
  { immediate: true },
);
watch(() => targetWorkspace.value?.status, applyRouteQuery);

// 布局在 watcher 里按需创建（computed 里不做写操作）。
watch(
  () => (ws.value && ws.value.status === 'ready' ? ws.value.id : ''),
  (id) => {
    if (id) layoutFor(id);
  },
  { immediate: true },
);
const layout = computed(() => (ws.value ? (state.layouts[ws.value.id] ?? null) : null));

const pageStyle = (offset: number) => ({ height: offset ? `calc(100vh - ${offset}px)` : '100vh' });

function copyPath(p: string) {
  void copyToClipboard(p).then(() =>
    Notify.create({ message: workflowI18n.global.t('fleet.page.copyPathSuccess'), timeout: 1200 }),
  );
}

// Ctrl+J 打开跳转面板。不用 Orca 的 Ctrl+Shift+J：浏览器里那是开发者工具控制台。
function onKey(e: KeyboardEvent) {
  if (e.ctrlKey && !e.shiftKey && !e.altKey && (e.key === 'j' || e.key === 'J')) {
    e.preventDefault();
    state.jumpOpen = !state.jumpOpen;
  }
}

onMounted(() => {
  startPolling();
  // 捕获阶段监听：Quasar 按钮加载中会拦掉冒泡的键盘事件，焦点停在上面时快捷键会失灵。
  window.addEventListener('keydown', onKey, true);
});
onBeforeUnmount(() => {
  stopPolling();
  window.removeEventListener('keydown', onKey, true);
});
</script>

<style scoped lang="sass">
.fleet-review-return
  display: flex
  flex-wrap: wrap
  padding-inline: var(--nt-space-3)
  .q-btn
    min-height: calc(var(--nt-space-8) + var(--nt-space-3))
.fleet-page
  display: flex
  flex-direction: column
  min-height: 0
  overflow: hidden
  background: var(--nt-bg-0)
.mono
  font-family: var(--nt-font-mono)
  font-variant-numeric: tabular-nums
.fleet-shell
  display: flex
  flex: 1
  min-height: 0
.fleet-main
  display: flex
  flex: 1
  flex-direction: column
  min-width: 0
  min-height: 0
.fleet-tabs
  display: flex
  flex: none
  align-items: stretch
  gap: var(--nt-space-1)
  min-height: 40px
  padding: 0 var(--nt-space-3)
  overflow-x: auto
  border-bottom: 1px solid var(--nt-border-1)
  background: var(--nt-bg-1)
.fleet-tabs__item
  display: inline-flex
  align-items: center
  gap: var(--nt-space-1)
  max-width: 280px
  padding: 0 var(--nt-space-3)
  border: 0
  border-bottom: 2px solid transparent
  background: transparent
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  white-space: nowrap
  cursor: pointer
  span:not(.fleet-tabs__badge)
    overflow: hidden
    text-overflow: ellipsis
  &:hover
    color: var(--nt-text-0)
  &.is-active
    border-bottom-color: var(--nt-accent)
    color: var(--nt-accent)
  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: -2px
.fleet-tabs__side-toggle
  display: inline-flex
  flex: none
  align-self: center
.fleet-tabs__badge
  min-width: 18px
  padding: 0 var(--nt-space-1)
  border-radius: var(--nt-radius-pill)
  background: var(--nt-bg-3)
  color: var(--nt-text-1)
  font-size: var(--nt-fs-micro)
  text-align: center
  &.is-warn
    background: var(--nt-warn)
    color: var(--nt-ink-inverse)
.fleet-wsbar
  display: flex
  flex-wrap: wrap
  align-items: center
  gap: var(--nt-space-2)
  min-height: 48px
  padding: 0 var(--nt-space-3)
  border-bottom: 1px solid var(--nt-border-1)
  background: var(--nt-bg-1)
.fleet-wsbar__title
  display: flex
  flex: 1 0 18ch
  align-items: baseline
  gap: var(--nt-space-3)
  min-width: 0
  h1
    flex: 0 1 auto
    min-width: 6ch
    max-width: 55%
    margin: 0
    overflow: hidden
    color: var(--nt-text-0)
    font-size: var(--nt-fs-panel)
    font-weight: 600
    line-height: 1.3
    text-overflow: ellipsis
    white-space: nowrap
.fleet-wsbar__actions
  display: flex
  flex-wrap: wrap
  gap: var(--nt-space-1)
.fleet-wsbar__branch
  display: inline-flex
  align-items: center
  gap: calc(var(--nt-space-1) / 2)
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  white-space: nowrap
.fleet-wsbar__path
  flex: 1 100 0
  min-width: 0
  overflow: hidden
  text-align: left
  border: 0
  background: transparent
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)
  text-overflow: ellipsis
  white-space: nowrap
  cursor: copy
  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 4px
.fleet-panes
  display: flex
  flex: 1
  min-height: 0
.fleet-main__empty
  display: flex
  flex: 1
  flex-direction: column
  align-items: center
  justify-content: center
  gap: var(--nt-space-2)
  padding: var(--nt-space-6)
  color: var(--nt-text-2)
  text-align: center
.fleet-main__muted
  color: var(--nt-text-3)
  font-size: var(--nt-fs-caption)
@media (min-width: 800px)
  .fleet-shell :deep(.fleet-side--collapsed)
    display: none

@media (max-width: 799px)
  .fleet-wsbar__title
    flex-basis: 100%
  .fleet-shell
    flex-direction: column
  .fleet-shell :deep(.fleet-side)
    display: none
    width: 100%
    min-width: 0
    max-height: 40%
    min-height: 0
  .fleet-shell :deep(.fleet-side--narrow-open)
    display: flex
  .fleet-tabs__side-toggle
    display: inline-flex
    flex: none
@media (max-width: 559px)
  .fleet-wsbar__title
    flex-wrap: wrap
  .fleet-wsbar__branch
    min-width: 0
    overflow-wrap: anywhere
    white-space: normal
  .fleet-wsbar__actions .q-btn,
  .fleet-tabs__side-toggle
    min-height: calc(var(--nt-space-8) + var(--nt-space-3))
</style>
