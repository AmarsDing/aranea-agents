import { computed, nextTick, onMounted, onUnmounted, reactive, ref, watch } from 'vue';
import { useQuasar } from 'quasar';
import { onBeforeRouteLeave, useRoute, useRouter } from 'vue-router';
import { useI18n } from 'vue-i18n';
import type {
  CheckpointInfo,
  ConditionalEdgeDef,
  EdgeDef,
  GraphDefinition,
  GraphExecution,
  NodeDef,
  ValidationError,
  ValidationIssue,
  ValidationWarning,
} from './types';
import { applyAutoLayout } from './editor/graphLayout';
import { useGraphStore } from '../../stores/graph';
import { useToolsStore } from '../../stores/tools';
import { useTeamsStore } from '../../stores/teams';
import { listAgents } from '../agents/api';
import { listPlatformResources } from '../platform/api';
import { useGraphEditorAssets } from './useGraphEditorAssets';
import { useGraphExecute } from './useGraphExecute';
import { useGraphRunStream } from './runtime/useGraphRunStream';
import { useGraphTimeTravel } from './runtime/useGraphTimeTravel';
import { useGraphUndoRedo } from './useGraphUndoRedo';
import { useGraphLocalValidation } from './useGraphLocalValidation';
import { buildValidationIssues } from './validationIssues';
import { useGraphValidationDock } from './useGraphValidationDock';
import { confirm } from '../../composables/useAppConfirm';

export type GraphSelectOption = {
  label: string;
  value: string;
};

/**
 * 基于有向边与条件边反向遍历，计算目标节点的真实上游可达前驱节点集合（严格不含自身与纯下游节点）。
 */
export function computeUpstreamNodes(
  nodes: readonly NodeDef[],
  edges: readonly EdgeDef[],
  conditionalEdges: readonly ConditionalEdgeDef[],
  targetNodeId: string,
): NodeDef[] {
  if (!targetNodeId) return [];
  const incoming = new Map<string, Set<string>>();
  const addLink = (from: string, to: string) => {
    if (!from || !to) return;
    let set = incoming.get(to);
    if (!set) {
      set = new Set<string>();
      incoming.set(to, set);
    }
    set.add(from);
  };

  for (const edge of edges ?? []) {
    addLink(edge.from, edge.to);
  }
  for (const ce of conditionalEdges ?? []) {
    for (const target of Object.values(ce.pathMap ?? {})) {
      addLink(ce.from, target);
    }
  }

  const upstreamIds = new Set<string>();
  const visited = new Set<string>([targetNodeId]);
  const queue: string[] = [...(incoming.get(targetNodeId) ?? [])];

  while (queue.length > 0) {
    const current = queue.shift()!;
    if (visited.has(current)) continue;
    visited.add(current);
    upstreamIds.add(current);
    for (const prev of incoming.get(current) ?? []) {
      if (!visited.has(prev)) {
        queue.push(prev);
      }
    }
  }

  return nodes.filter((node) => node.id !== targetNodeId && upstreamIds.has(node.id));
}

export function useGraphEditorPage() {
  const $q = useQuasar();
  const { t } = useI18n();
  const route = useRoute();
  const router = useRouter();
  const graphStore = useGraphStore();
  const toolsStore = useToolsStore();
  const teamsStore = useTeamsStore();
  const graphExecute = useGraphExecute(router);

  const isDark = computed(() => $q.dark.isActive);
  const isNew = computed(() => route.name === 'graph-editor-new');
  const graphId = computed(() => (route.params.id as string) ?? '');

  const saving = ref(false);
  const dirty = ref(false);
  const selectedNodeId = ref<string | null>(null);
  const availableTools = ref<string[]>([]);
  const availableModels = ref<GraphSelectOption[]>([]);
  const availableAgents = ref<GraphSelectOption[]>([]);
  const validationErrors = ref<ValidationError[]>([]);
  const validationWarnings = ref<ValidationWarning[]>([]);
  const validationValid = ref(true);

  const graphDef = reactive<GraphDefinition>({
    id: '',
    name: '',
    description: '',
    stateFields: [],
    nodes: [],
    edges: [],
    conditionalEdges: [],
    subgraphs: [],
    entryPoint: '',
    finishPoint: '',
    enableCheckpoint: true,
    executionEngine: 'bsp',
    interruptBefore: [],
    interruptAfter: [],
    metadata: {},
    version: 0,
    sortOrder: 0,
    createdAt: '',
    updatedAt: '',
  });

  const assets = useGraphEditorAssets(graphDef, () => isNew.value);
  const undoRedo = useGraphUndoRedo(graphDef, markDirty);
  const localValidation = useGraphLocalValidation(computed(() => graphDef));

  const selectedNode = computed<NodeDef | null>(() => {
    if (!selectedNodeId.value) return null;
    return graphDef.nodes.find((n) => n.id === selectedNodeId.value) ?? null;
  });

  const canSave = computed(() => Boolean(graphDef.name && graphDef.nodes.length > 0 && dirty.value));

  const mergedValidationErrors = computed<ValidationError[]>(() => {
    const serverKeys = new Set(validationErrors.value.map((e) => `${e.code}:${e.nodeId}:${e.field}`));
    const filtered = localValidation.localErrors.value.filter(
      (e) => !serverKeys.has(`${e.code}:${e.nodeId}:${e.field}`),
    );
    return [...validationErrors.value, ...filtered];
  });

  const mergedValidationWarnings = computed<ValidationWarning[]>(() => {
    const serverKeys = new Set(validationWarnings.value.map((w) => `${w.code}:${w.nodeId}:${w.field}`));
    const filtered = localValidation.localWarnings.value.filter(
      (w) => !serverKeys.has(`${w.code}:${w.nodeId}:${w.field}`),
    );
    return [...validationWarnings.value, ...filtered];
  });

  const mergedValidationValid = computed(() => validationValid.value && localValidation.localValid.value);

  // R2-7：统一校验问题（本地+服务端合并、去重、排序）→ 校验 dock + 节点错误态 + 聚光灯
  const validationIssues = computed<ValidationIssue[]>(() =>
    buildValidationIssues(mergedValidationErrors.value, mergedValidationWarnings.value, graphDef.nodes),
  );

  async function revalidateGraph() {
    if (!graphDef.id) return;
    await runValidation(graphDef.id);
  }

  const validationDock = useGraphValidationDock(validationIssues, { onRevalidate: revalidateGraph });

  async function loadToolOptions() {
    try {
      const result = await toolsStore.loadTools({ page_size: 200 });
      availableTools.value = (result.items ?? []).map((tool) => tool.key).filter(Boolean);
    } catch {
      availableTools.value = [];
    }
  }

  async function loadModelOptions() {
    try {
      const rows = await listPlatformResources('llm-provider-models');
      const seen = new Set<string>();
      const out: GraphSelectOption[] = [];
      for (const row of rows ?? []) {
        if (row.enabled === false) continue;
        const modelKey = (row.model || row.key || '').trim();
        if (!modelKey || seen.has(modelKey)) continue;
        seen.add(modelKey);
        const title = (row.name || modelKey).trim();
        out.push({
          label: row.provider ? `${title} (${row.provider})` : title,
          value: modelKey,
        });
      }
      availableModels.value = out;
    } catch {
      availableModels.value = [];
    }
  }

  async function loadAgentOptions() {
    try {
      const rows = await listAgents({ limit: 500 });
      const seen = new Set<string>();
      const out: GraphSelectOption[] = [];
      for (const agent of rows ?? []) {
        if (agent.deleted_at || agent.status === 'disabled') continue;
        const key = (agent.agent_key || '').trim();
        if (!key || seen.has(key)) continue;
        seen.add(key);
        out.push({
          label: agent.display_name ? `${agent.display_name} (${key})` : key,
          value: key,
        });
      }
      availableAgents.value = out;
    } catch {
      availableAgents.value = [];
    }
  }

  onMounted(async () => {
    void loadModelOptions();
    void loadAgentOptions();
    await loadToolOptions();
    if (!isNew.value && graphId.value) {
      await loadGraphDefinition(graphId.value);
    }
  });

  // F9: out-of-order guard — rapid graph switching must not let a slow
  // response for graph A overwrite the canvas already switched to graph B
  // (mirrors useGraphRunPage loadSeq).
  let loadSeq = 0;
  let skipNextGraphIdLoad = false;

  async function loadGraphDefinition(id: string) {
    const seq = ++loadSeq;
    try {
      const g = await graphStore.fetchGraph(id);
      if (seq !== loadSeq) return;
      Object.assign(graphDef, g);
      dirty.value = false;
      undoRedo.clear();
      if (graphDef.id) {
        await runValidation(graphDef.id);
      }
    } catch {
      if (seq !== loadSeq) return;
      $q.notify({ type: 'negative', message: '加载 Graph 失败' });
    }
  }

  async function runValidation(id: string) {
    const result = await graphStore.validateGraphDefinition(id);
    validationErrors.value = result.errors ?? [];
    validationWarnings.value = result.warnings ?? [];
    validationValid.value = result.valid;
    return result;
  }

  function onSelectNode(nodeId: string | null) {
    selectedNodeId.value = nodeId;
  }

  function onFocusPropertyPanel(nodeId: string, panelEl?: HTMLElement | null) {
    selectedNodeId.value = nodeId;
    nextTick(() => {
      const panel = panelEl ?? document.querySelector('.graph-property-panel');
      if (panel) {
        const firstInput = panel.querySelector('input, textarea, select') as HTMLElement | null;
        if (firstInput) {
          firstInput.focus();
        }
      }
    });
  }

  function markDirty() {
    dirty.value = true;
  }

  // ── M53 Phase 11 F4：team-owned 图保存确认 ──
  /** 物化资产的 owned 标记（镜像后端 GraphMetadataTeamOwnedKey）。 */
  const isTeamOwnedGraph = computed(() => graphDef.metadata?.team_owned === true);

  /** 属主 Team 展示名（编辑器保存确认用）；找不到时回退 teamId。 */
  async function ownerTeamLabel(): Promise<string> {
    const id = String(graphDef.teamId || '').trim();
    if (!id) return '';
    const team = await teamsStore.fetchTeam(id).catch(() => null);
    return team?.display_name || id;
  }

  async function confirmTeamOwnedSaveIfNeeded(): Promise<boolean> {
    if (!isTeamOwnedGraph.value) return true;
    const label = await ownerTeamLabel();
    return confirm({
      title: '保存 Team 拓扑',
      message: `此图属于 Team「${label}」，保存将把自定义拓扑同步为该 Team 的执行拓扑，并按图节点回写成员。继续？`,
      tone: 'danger',
    });
  }

  /**
   * 保存入口：team-owned 图先弹确认（保存会把自定义拓扑反向同步为 Team 的
   * source=custom 执行拓扑并按图节点回写成员），确认后走正常 save()。
   */
  function onSaveClick() {
    void confirmTeamOwnedSaveIfNeeded().then(async (ok) => {
      if (ok) await save();
    });
  }

  async function save(): Promise<boolean> {
    saving.value = true;
    try {
      let persisted: GraphDefinition;
      if (isNew.value || !graphDef.id) {
        persisted = await graphStore.addGraph(graphDef);
        Object.assign(graphDef, persisted);
        dirty.value = false;
        skipNextGraphIdLoad = true;
        await router.replace({ name: 'graph-editor', params: { id: persisted.id } });
      } else {
        persisted = await graphStore.editGraph(graphDef.id, graphDef);
        Object.assign(graphDef, persisted);
        dirty.value = false;
      }

      const validation = await runValidation(persisted.id);
      if (!validation.valid) {
        $q.notify({ type: 'warning', message: 'Graph 已保存，但校验未通过，请查看右侧面板' });
        return false;
      }
      $q.notify({ type: 'positive', message: 'Graph 已保存' });
      return true;
    } catch (err) {
      $q.notify({ type: 'negative', message: err instanceof Error ? err.message : '保存失败' });
      return false;
    } finally {
      saving.value = false;
    }
  }

  async function requestTemplates() {
    await graphStore.loadTemplates();
  }

  async function createFromTemplate(templateId: string) {
    const name = graphDef.name.trim() || `graph-${Date.now()}`;
    try {
      const created = await graphStore.instantiateTemplate(templateId, name, graphDef.description);
      Object.assign(graphDef, created);
      if (created.id) {
        await runValidation(created.id);
      }
      dirty.value = false;
      undoRedo.clear();
      $q.notify({ type: 'positive', message: '已从模板创建 Graph' });
      router.replace({ name: 'graph-editor', params: { id: created.id } });
    } catch (err) {
      $q.notify({ type: 'negative', message: err instanceof Error ? err.message : '模板创建失败' });
    }
  }

  // ── 画布右侧内联试运行抽屉 + 节点实时运行态高亮 ──
  const inlineRunOpen = ref(false);
  const inlineRunTab = ref<'overview' | 'checkpoints'>('overview');
  const inlineExecId = ref('');
  const inlineExecution = ref<GraphExecution | null>(null);
  const inlineGraphId = computed(() => graphDef.id || graphId.value);
  const inlineStream = useGraphRunStream(inlineGraphId, inlineExecId, inlineExecution);
  const inlineTimeTravel = useGraphTimeTravel(inlineExecId);

  watch(graphId, async (id, prev) => {
    if (id === prev) return;
    if (skipNextGraphIdLoad && id && id === graphDef.id) {
      skipNextGraphIdLoad = false;
      return;
    }
    inlineStream.disconnectStream();
    inlineRunOpen.value = false;
    inlineExecId.value = '';
    inlineExecution.value = null;
    if (isNew.value || !id) return;
    await loadGraphDefinition(id);
  });

  watch(
    () => inlineStream.liveSteps.value,
    (steps) => {
      if (!inlineExecution.value || steps.length === 0) return;
      inlineExecution.value = { ...inlineExecution.value, steps: [...steps] };
    },
    { deep: true },
  );

  watch(
    () => inlineStream.liveStatus.value,
    (status, prev) => {
      if (status !== prev && (status === 'completed' || status === 'failed' || status === 'interrupted')) {
        void refreshInlineRun();
      }
    },
  );

  async function refreshInlineRun() {
    if (!inlineExecId.value) return;
    try {
      const exec = await graphStore.fetchExecution(inlineExecId.value);
      inlineExecution.value = exec;
      await inlineTimeTravel.loadCheckpoints();
    } catch {
      // 轮询/刷新失败保留当前快照
    }
  }

  function closeInlineRun() {
    inlineRunOpen.value = false;
  }

  function reopenInlineRun() {
    if (inlineExecId.value) inlineRunOpen.value = true;
  }

  function openInRunMonitor() {
    const id = graphDef.id || graphId.value;
    if (!id || !inlineExecId.value) return;
    inlineStream.disconnectStream();
    void router.push({
      name: 'graph-run',
      params: { id, execId: inlineExecId.value },
    });
  }

  async function selectInlineCheckpoint(cp: CheckpointInfo) {
    await inlineTimeTravel.selectCheckpoint(cp);
  }

  async function runInlineTimeTravel() {
    await inlineTimeTravel.travelToStep(inlineTimeTravel.stepIndexInput.value);
  }

  async function applyInlineEditState() {
    try {
      const res = await inlineTimeTravel.applyEditState();
      if (res) {
        await inlineTimeTravel.loadCheckpoints();
      }
    } catch (err) {
      $q.notify({
        type: 'negative',
        message: err instanceof Error ? err.message : t('domains.graphEditor.invalidStateJson'),
      });
    }
  }

  async function openRunDialog() {
    if (isNew.value || dirty.value || !graphDef.id) {
      if (!graphDef.name.trim()) {
        $q.notify({ type: 'warning', message: t('domains.graphEditor.nameRequiredBeforeRun') });
        return;
      }
      if (graphDef.nodes.length === 0) {
        $q.notify({ type: 'warning', message: t('domains.graphEditor.nodesRequiredBeforeRun') });
        return;
      }
      if (!(await confirmTeamOwnedSaveIfNeeded())) return;
      const savedOk = await save();
      if (!savedOk || !graphDef.id) return;
    } else if (!mergedValidationValid.value) {
      $q.notify({ type: 'warning', message: t('graphs.validationRunBlocked') });
      return;
    }
    graphExecute.openRunDialog(graphDef.id);
  }

  async function executeRun() {
    if (!graphDef.id) return;
    let initialState: Record<string, unknown> | undefined;
    if (graphExecute.runInitialState.value.trim()) {
      try {
        initialState = JSON.parse(graphExecute.runInitialState.value) as Record<string, unknown>;
      } catch {
        $q.notify({ type: 'negative', message: t('domains.graphEditor.invalidInitialStateJson') });
        return;
      }
    }
    graphExecute.runLoading.value = true;
    try {
      const result = await graphStore.runGraph(graphDef.id, graphExecute.runSessionId.value, initialState);
      graphExecute.runDialogOpen.value = false;
      inlineExecId.value = result.executionId;
      inlineRunTab.value = 'overview';
      inlineRunOpen.value = true;
      $q.notify({
        type: 'positive',
        message: t('domains.graphEditor.inlineRunStarted', { id: result.executionId.slice(0, 8) }),
      });
      const exec = await graphStore.fetchExecution(result.executionId);
      inlineExecution.value = exec;
      inlineStream.connectStream(exec.steps ?? []);
      await inlineTimeTravel.loadCheckpoints();
    } catch (err) {
      $q.notify({
        type: 'negative',
        message: err instanceof Error ? err.message : t('domains.graphEditor.runFailed'),
      });
    } finally {
      graphExecute.runLoading.value = false;
    }
  }

  function autoLayout() {
    if (graphDef.nodes.length === 0) return;
    const moves = applyAutoLayout(graphDef);
    if (moves.length > 0) {
      if (undoRedo) {
        undoRedo.pushMoveNodes(moves);
      }
      markDirty();
    }
  }

  function goBack() {
    router.push({ name: 'graphs' });
  }

  async function openVersionDialog() {
    await assets.openVersionDialog();
  }

  async function rollbackVersion(version: number) {
    await assets.rollbackVersion(version, async () => {
      dirty.value = false;
      undoRedo.clear();
      if (graphDef.id) {
        await runValidation(graphDef.id);
      }
    });
  }

  async function onImportFile(event: Event) {
    await assets.onImportFile(event);
    dirty.value = false;
    undoRedo.clear();
  }

  function isEditableTarget(el: EventTarget | null): boolean {
    if (!el || !(el instanceof HTMLElement)) return false;
    const tag = el.tagName;
    if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return true;
    if (el.isContentEditable) return true;
    return false;
  }

  function onGlobalKeydown(e: KeyboardEvent) {
    if (isEditableTarget(e.target)) return;
    if ((e.ctrlKey || e.metaKey) && e.key === 's') {
      e.preventDefault();
      if (canSave.value && !saving.value) {
        onSaveClick();
      }
      return;
    }
    // 大小写不敏感：部分环境（IME/远程桌面/E2E）Ctrl+Shift+Z 派发小写 key='z'
    const key = e.key.toLowerCase();
    if ((e.ctrlKey || e.metaKey) && ((e.shiftKey && key === 'z') || key === 'y')) {
      e.preventDefault();
      undoRedo.redo();
      return;
    }
    if ((e.ctrlKey || e.metaKey) && !e.shiftKey && key === 'z') {
      e.preventDefault();
      undoRedo.undo();
      return;
    }
  }

  onMounted(() => {
    document.addEventListener('keydown', onGlobalKeydown);
  });

  onUnmounted(() => {
    document.removeEventListener('keydown', onGlobalKeydown);
    inlineStream.disconnectStream();
  });

  onBeforeRouteLeave(async (_to, _from, next) => {
    if (!dirty.value) {
      next();
      return;
    }
    const ok = await confirm({
      title: t('graphs.editorUnsavedTitle'),
      message: t('graphs.editorUnsavedMessage'),
      tone: 'danger',
    });
    if (ok) next();
    else next(false);
  });

  return {
    isDark,
    isNew,
    saving,
    dirty,
    runDialogOpen: graphExecute.runDialogOpen,
    runSessionId: graphExecute.runSessionId,
    runInitialState: graphExecute.runInitialState,
    runLoading: graphExecute.runLoading,
    selectedNodeId,
    availableTools,
    availableModels,
    availableAgents,
    validationErrors,
    validationWarnings,
    validationValid,
    mergedValidationErrors,
    mergedValidationWarnings,
    mergedValidationValid,
    validationIssues,
    validationDock,
    versionDialogOpen: assets.versionDialogOpen,
    versions: assets.versions,
    versionsLoading: assets.versionsLoading,
    rollingBackVersion: assets.rollingBackVersion,
    templateDialogOpen: assets.templateDialogOpen,
    templateName: assets.templateName,
    templateCategory: assets.templateCategory,
    templateSaving: assets.templateSaving,
    importInputRef: assets.importInputRef,
    templates: computed(() => graphStore.templates),
    templatesLoading: computed(() => graphStore.templatesLoading),
    graphDef,
    selectedNode,
    canSave,
    isTeamOwnedGraph,
    onSelectNode,
    onFocusPropertyPanel,
    markDirty,
    save,
    onSaveClick,
    requestTemplates,
    createFromTemplate,
    openRunDialog,
    executeRun,
    openVersionDialog,
    rollbackVersion,
    exportCurrentGraph: assets.exportCurrentGraph,
    triggerImport: assets.triggerImport,
    onImportFile,
    openTemplateDialog: assets.openTemplateDialog,
    saveTemplate: assets.saveTemplate,
    goBack,
    autoLayout,
    goToExecutions: () => router.push({ name: 'graph-executions', params: { id: graphDef.id || route.params.id } }),
    canUndo: undoRedo.canUndo,
    canRedo: undoRedo.canRedo,
    undo: undoRedo.undo,
    redo: undoRedo.redo,
    undoRedo,
    inlineRunOpen,
    inlineRunTab,
    inlineExecId,
    inlineExecution,
    inlineExecNodeStates: inlineStream.execNodeStates,
    inlineDisplayStatus: inlineStream.liveStatus,
    inlineLiveSteps: inlineStream.liveSteps,
    inlineStreamConnected: inlineStream.streamConnected,
    inlineTimeTravel,
    refreshInlineRun,
    closeInlineRun,
    reopenInlineRun,
    openInRunMonitor,
    selectInlineCheckpoint,
    runInlineTimeTravel,
    applyInlineEditState,
  };
}
