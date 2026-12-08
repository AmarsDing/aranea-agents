<template>
  <q-page class="knowledge-page-wb column no-wrap">
    <q-banner v-if="unavailable" rounded class="app-banner-warning q-ma-sm flex-none">
      知识库服务不可用：{{ unavailable }}。请确认 Postgres / pgvector 已配置。
    </q-banner>
    <q-banner v-if="workbench.draftError.value" dense class="app-banner-warning q-ma-sm">{{
      t('knowledgeWorkflow.draftFailed')
    }}</q-banner>

    <!-- 五态：加载失败优先于空态——error 分支只渲染错误面板，绝不出现「暂无」 -->
    <AppStatePanel v-if="pageState === 'loading'" class="q-ma-sm flex-none" variant="loading" :rows="5" />
    <AppStatePanel
      v-else-if="pageState === 'error'"
      class="q-ma-sm flex-none"
      variant="error"
      :title="error"
      :action-label="t('shell.common.retry')"
      action-icon="refresh"
      @action="loadCollections"
    />
    <AppStatePanel v-else-if="pageState === 'forbidden'" class="q-ma-sm flex-none" variant="forbidden" />
    <AppStatePanel
      v-else-if="pageState === 'empty'"
      class="q-ma-sm flex-none"
      variant="empty"
      icon="menu_book"
      :title="t('knowledgePage.noLibraryTitle')"
      :description="t('knowledgePage.noLibraryDesc')"
      :action-label="t('knowledgePage.noLibraryAction')"
      action-icon="add"
      :secondary-label="t('knowledgePage.noLibraryArtifacts')"
      @action="openCreateCollection"
      @secondary="router.push('/artifacts')"
    />

    <template v-else>
      <AppStatePanel
        v-if="pageState === 'partial'"
        class="q-ma-sm flex-none"
        variant="partial"
        dense
        :description="error"
        :action-label="t('shell.common.retry')"
        action-icon="refresh"
        @action="loadCollections"
      />

      <!-- SP2-8：深空液态玻璃工作台（薄壳页面唯一的常驻主体） -->
      <KnowledgeWorkbench
        ref="workbenchRef"
        class="knowledge-page-wb__main"
        :workbench="workbench"
        :collections="collections"
        :documents="documents"
        :viewer-id="String(auth.user?.id || '')"
        :is-admin="auth.isPlatformAdmin"
        :current-vault-id="selectedId"
        :nodes="explorerRootNodes"
        :selected-key="explorerSelectedKey"
        :expanded-keys="explorerExpandedKeys"
        :tree-loading="explorerTreeLoading"
        :tree-error="explorerTreeError"
        :load-error="error"
        :drag-file="explorerDragFile"
        :files="explorerFiles"
        :current-prefix="explorerPrefix"
        :panels-refresh-nonce="panelsRefreshNonce"
        :documents-truncated="documentsTruncated"
        :issue-count="lintIssueCount"
        @switch-vault="onSwitchVault"
        @select-node="selectExplorerTreeNode"
        @update:expanded-keys="(v: string[]) => (explorerExpandedKeys = v)"
        @lazy-load="onExplorerLazyLoad"
        @node-action="onTreeNodeAction"
        @create-vault="openCreateCollection"
        @drop-node="onExplorerDropNode"
        @retry="refreshExplorerTree"
        @refresh-tree="refreshExplorerTree"
        @open-graph="onOpenGraph"
        @open-settings="settingsOpen = true"
        @upload="openFileUpload"
        @open-hit-test="hitTestOpen = true"
        @open-lint="lintOpen = true"
        @ask-vault="onAskCurrentVault"
        @promote-active="openPromoteDialog"
        @ingest-text="ingestOpen = true"
        @file-action="onFileAction"
        @file-drag-start="explorerDragStart"
        @file-drag-end="explorerDragEnd"
        @drop-current-dir="onDropCurrentDir"
      >
        <!-- 上传队列收纳进左栏底部（SP2-8 插槽） -->
        <template #left-footer>
          <knowledge-upload-queue
            v-if="uploadTasks.length"
            :tasks="uploadTasks"
            @clear-finished="clearFinishedUploadTasks"
            @remove-task="removeUploadTask"
            @retry-task="retryUploadTask"
          />
        </template>
      </KnowledgeWorkbench>
    </template>

    <!-- G5 图谱全屏覆盖（SP2-8）：顶栏 / ⌘K / 局部图谱「展开全屏」进入，ESC 或关闭按钮退出 -->
    <knowledge-graph-3-d
      v-if="graphFullscreen"
      v-model:fullscreen="graphFullscreen"
      :collections="collections"
      :collection-id="graphCollectionId"
      :link-types="graphLinkTypes"
      :path-prefix="graphPathPrefix"
      :nodes="graphRenderNodes"
      :edges="graphRenderEdges"
      :legend-nodes="graphViewGraph.nodes"
      :hidden-groups="graphHiddenGroups"
      :total-nodes="graphAllNodes.length"
      :total-edges="graphAllEdges.length"
      :hidden-isolated="graphHiddenIsolated"
      :loading="graphLoading"
      :error="graphError"
      :generation="graphGeneration"
      :show-isolated="graphShowIsolated"
      :node-query="graphNodeQuery"
      :node-list="graphNodeList"
      :selected-node-id="graphSelectedNodeId"
      :selected-node="graphSelectedNode"
      :focus-signal="graphFocusSignal"
      :scope-nodes="graphScopeNodes"
      :auto-rotate="graphAutoRotate"
      :show-labels="graphShowLabels"
      :neighborhood-hops="graphNeighborhoodHops"
      :neighborhood-root-name="graphNeighborhoodRootName"
      :merge-suggestions="graphMergeSuggestions"
      :merging="graphMerging"
      :last-merge-result="graphLastMergeResult"
      @select-collection="graph.selectCollection"
      @toggle-link-type="graph.toggleLinkType"
      @set-path-prefix="graph.setPathPrefix"
      @update:show-isolated="(v: boolean) => (graphShowIsolated = v)"
      @update:node-query="(v: string) => (graphNodeQuery = v)"
      @select-node="graph.selectNode"
      @focus-node="graph.focusNode"
      @open-in-explorer="onGraphOpenInWorkbench"
      @scope-lazy-load="graph.onScopeLazyLoad"
      @update:auto-rotate="(v: boolean) => (graphAutoRotate = v)"
      @update:show-labels="(v: boolean) => (graphShowLabels = v)"
      @focus-neighborhood="onGraphFocusNeighborhood"
      @reset-global-view="graph.resetGlobalView"
      @merge-entities="(p: { keeperId: number; mergeeId: number }) => graph.mergeEntities(p.keeperId, p.mergeeId)"
      @reembed-node="(docId: string) => confirmReembed([docId])"
      @toggle-group="onGraphToggleGroup"
      @focus-group="onGraphFocusGroup"
    />

    <!-- 设置浮层（SP3）：Embedder 配置，全站标准玻璃对话框 -->
    <AppDialog v-model="settingsOpen" size="sm" :title="t('knowledgePage.tabSettings')">
      <knowledge-embedder-panel :config="embedderConfig" :saving="embedderSaving" @save="saveEmbedderConfig" />
      <!-- G-38 W8：外部源同步连接器（明线设置区先例——禁命令面板暗线） -->
      <knowledge-connectors-panel class="q-mt-lg" />
    </AppDialog>

    <!-- G-19 hit-test：检索排查面板（同 query 的 dense/sparse/RRF 三策略对比；不落 access_log） -->
    <AppDialog v-model="hitTestOpen" size="md" :title="hitTestTitle">
      <knowledge-hit-test-panel v-if="selectedId" :collection-id="selectedId" />
    </AppDialog>

    <knowledge-create-dialog
      v-model:open="createOpen"
      v-model:name="createForm.name"
      v-model:root-path="createForm.root_path"
      v-model:vault-backend="createForm.vault_backend"
      v-model:description="createForm.description"
      v-model:embedding-model="createForm.embedding_model"
      :loading="createLoading"
      @submit="submitCreateCollection"
    />
    <KnowledgeSharingDialog
      v-model:open="sharing.open.value"
      v-model:visibility="sharing.visibility.value"
      v-model:shared-with="sharing.sharedWith.value"
      :title="sharing.title.value"
      :options="sharing.options.value"
      :loading="sharing.loading.value"
      :saving="sharing.saving.value"
      :error="sharing.error.value"
      @save="sharing.save"
    />
    <knowledge-ingest-dialog
      v-model:open="ingestOpen"
      v-model:source="ingestForm.source"
      v-model:mime-type="ingestForm.mime_type"
      v-model:text="ingestForm.text"
      v-model:chunk-strategy="ingestForm.chunk_strategy"
      v-model:chunk-size="ingestForm.chunk_size"
      v-model:chunk-overlap="ingestForm.chunk_overlap"
      :loading="ingestLoading"
      @submit="submitIngest"
    />
    <knowledge-move-dialog
      v-model:open="moveOpen"
      v-model:target-id="moveTargetId"
      :doc-source="movingDoc?.source ?? ''"
      :options="moveTargetOptions"
      :loading="moveLoading"
      @submit="submitMove"
    />
    <!-- SP1-G/I-3 晋升到团队库：目标库选择 → 结果反馈（新建块数 + 级联提示） -->
    <knowledge-promote-dialog
      v-model:open="promoteOpen"
      v-model:target-id="promoteTargetId"
      :doc-name="promoteDocName"
      :options="promoteOptions"
      :loading="promoteLoading"
      :result="promoteResult"
      @submit="submitPromote"
    />
    <!-- G3-F1 拖拽移动同名冲突（V12.5）：覆盖 / 保留两份 / 取消 -->
    <knowledge-move-conflict-dialog
      v-model:open="moveConflictOpen"
      :file-name="explorerPendingMove?.name ?? ''"
      :target-label="moveConflictTargetLabel"
      :loading="moveConflictLoading"
      @resolve="onMoveConflictResolve"
    />
    <!-- E2/D6/E4/D1 知识库体检、告警清单、收录规则试算清理与规约弹框 -->
    <knowledge-lint-dialog
      v-model:open="lintOpen"
      :collection-id="selectedId"
      @open-doc="onOpenDocFromLint"
      @refreshed="refreshExplorerTree"
      @switch-vault="onSwitchVaultFromLint"
    />
    <!-- G1 树 hover「上传文件到此」：隐藏文件输入，pendingUploadTarget 置位时触发 -->
    <input ref="uploadFileInput" type="file" multiple class="hidden" @change="onUploadInputChange" />
    <!-- U0-3：OS 文件拖入本页时的全页提示遮罩（纯视觉；drop 数据走下方 window 监听） -->
    <upload-drop-overlay />
  </q-page>
</template>

<script setup lang="ts">
// SP2-8：薄壳页面——持有 composable（页面级状态）+ 装配 KnowledgeWorkbench / 全屏图谱 / 设置浮层 / 既有对话框。
// 旧 Tab 管理后台（浏览/图谱/设置三页签）已退役，职责分别由工作台、全屏覆盖图谱、设置浮层吸收。
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { useQuasar } from 'quasar';
import { useI18n } from 'vue-i18n';
import AppDialog from '../components/common/AppDialog.vue';
import AppStatePanel from '../components/common/AppStatePanel.vue';
import KnowledgeEmbedderPanel from '../components/knowledge/KnowledgeEmbedderPanel.vue';
import KnowledgeConnectorsPanel from '../features/knowledge/KnowledgeConnectorsPanel.vue';
import KnowledgeHitTestPanel from '../components/knowledge/KnowledgeHitTestPanel.vue';
import KnowledgeWorkbench from '../components/knowledge/workbench/KnowledgeWorkbench.vue';
import KnowledgeGraph3D from '../components/knowledge/KnowledgeGraph3D.vue';
import KnowledgeCreateDialog from '../components/knowledge/KnowledgeCreateDialog.vue';
import KnowledgeIngestDialog from '../components/knowledge/KnowledgeIngestDialog.vue';
import KnowledgeUploadQueue from '../components/knowledge/KnowledgeUploadQueue.vue';
import KnowledgeMoveDialog from '../components/knowledge/KnowledgeMoveDialog.vue';
import KnowledgeMoveConflictDialog from '../components/knowledge/KnowledgeMoveConflictDialog.vue';
import KnowledgePromoteDialog from '../components/knowledge/KnowledgePromoteDialog.vue';
import KnowledgeLintDialog from '../components/knowledge/KnowledgeLintDialog.vue';
import UploadDropOverlay from '../components/knowledge/UploadDropOverlay.vue';
import { useKnowledgePage } from '../features/knowledge/useKnowledgePage';
import { useKnowledgeDraftGuard } from '../features/knowledge/useKnowledgeDraftGuard';
import { useAuthStore } from '../stores/auth';
import { getBackendOrigin } from '../config/runtime';
import { useKnowledgeSharing } from '../features/knowledge/useKnowledgeSharing';
import KnowledgeSharingDialog from '../components/knowledge/KnowledgeSharingDialog.vue';
import { collectDropFiles, isOsFileDrag } from '../features/knowledge/dragFiles';
import { filterGraphByGroups } from '../features/knowledge/graph3d/model';
import { useKnowledgeGraph } from '../features/knowledge/useKnowledgeGraph';
import { useKnowledgeGraphDeltaWs } from '../features/knowledge/useKnowledgeGraphDeltaWs';
import { createKnowledgeWorkbench } from '../features/knowledge/useKnowledgeWorkbench';
import type { MoveDropResult, VaultQTreeNode } from '../features/knowledge/useVaultExplorer';
import type { KnowledgeDocument, VaultTreeNode } from '../features/knowledge/types';
import { resolvePageState } from './pageState';

const {
  collections,
  selectedId,
  documents,
  documentsTruncated,
  docsLoading,
  loading,
  DOCUMENTS_PAGE_LIMIT,
  error,
  forbidden,
  unavailable,
  removedDocId,
  createOpen,
  createLoading,
  ingestOpen,
  ingestLoading,
  createForm,
  ingestForm,
  embedderConfig,
  embedderSaving,
  saveEmbedderConfig,
  loadCollections,
  loadDocument,
  loadMoreDocuments,
  loadEmbedderConfig,
  openCreateCollection,
  submitCreateCollection,
  submitIngest,
  confirmDeleteDocument,
  confirmReembed,
  downloadDocument,
  setDocumentVisibility,
  uploadTasks,
  removeUploadTask,
  clearFinishedUploadTasks,
  retryUploadTask,
  pendingUploadTarget,
  onUploadFilesPicked,
  onTreeNodeAction,
  friendlyError,
  moveOpen,
  moveLoading,
  movingDoc,
  moveTargetId,
  moveTargetOptions,
  openMoveDialog,
  submitMove,
  promoteOpen,
  promoteLoading,
  promoteTargetId,
  promoteResult,
  promoteDocName,
  promoteOptions,
  openPromoteDialog,
  submitPromote,
  applyGraphDelta,
  explorer,
} = useKnowledgePage();

// 工作台消费的 explorer 子集（树状态 + 拖拽；旧详情区/双区搜索已随 SP2-8 退役）。
const {
  currentPrefix: explorerPrefix,
  rootNodes: explorerRootNodes,
  expandedKeys: explorerExpandedKeys,
  selectedKey: explorerSelectedKey,
  currentFiles: explorerFiles,
  treeLoading: explorerTreeLoading,
  treeError: explorerTreeError,
  onLazyLoad: onExplorerLazyLoad,
  selectTreeNode: selectExplorerTreeNode,
  refreshTree: refreshExplorerTree,
  dragFile: explorerDragFile,
  pendingMove: explorerPendingMove,
} = explorer;

const $q = useQuasar();
const { t } = useI18n();

// 五态契约：错误优先于空态（error 与 empty 互斥，见 pages/pageState.ts）。
const pageState = computed(() =>
  resolvePageState({
    loading: loading.value,
    error: error.value,
    count: collections.value.length,
    forbidden: forbidden.value,
  }),
);

// ---------- SP2-8：工作台状态机（tabs/脏标记/CAS 保存） ----------

const auth = useAuthStore();
const sharing = useKnowledgeSharing();

// E2/D6/E6：知识库体检弹框、告警计数、就当前库提问入口
const lintOpen = ref(false);
const lintIssueCount = computed(() => {
  const cur = collections.value.find((c) => c.id === selectedId.value);
  let n = 0;
  if (cur && (cur.sync_state === 'unreachable' || cur.sync_state === 'error')) n += 1;
  if (documentsTruncated.value) n += 1;
  n += documents.value.filter((d) => d.status === 'error' || d.status === 'pending_vision').length;
  return n;
});

function onAskCurrentVault() {
  void router.push({ path: '/chat', query: selectedId.value ? { kb: selectedId.value } : undefined });
}

function onOpenDocFromLint(docId: string) {
  lintOpen.value = false;
  const doc = documents.value.find((d) => d.id === docId);
  if (doc) {
    void workbench.openDoc(doc);
  }
}
const draftStorage = (() => {
  try {
    return window.localStorage;
  } catch {
    return undefined;
  }
})();
// 每账户、每服务端独立草稿；恢复时再次从服务端验证资料权限。
const workbench = createKnowledgeWorkbench(
  undefined,
  auth.user && draftStorage
    ? {
        storage: draftStorage,
        key: `knowledge-drafts:${getBackendOrigin() || window.location.origin}:${auth.user.id}`,
      }
    : undefined,
);
const route = useRoute();
const router = useRouter();
const workbenchRef = ref<InstanceType<typeof KnowledgeWorkbench> | null>(null);
useKnowledgeDraftGuard(workbench, () => workbenchRef.value?.flushPendingContent());

watch(
  () => route.query.doc,
  async (id) => {
    if (typeof id !== 'string' || !id.trim()) return;
    try {
      const doc = await loadDocument(id);
      selectedId.value = doc.collection_id;
      const line = !route.query.evidence_kind && typeof route.query.line === 'string' ? route.query.line : '';
      if (line) {
        // G-17 引用锚定：带 line 锚参数时走精确块级定位 + 闪烁（workbenchRef 暴露）。
        await workbenchRef.value?.openDocAtCitation(doc, line);
      } else {
        await workbench.openDoc(doc);
      }
    } catch (err) {
      $q.notify({ type: 'negative', message: friendlyError(err) || t('knowledgeWorkflow.openFailed') });
    }
  },
  // flush:'post' 关键：页面无 keep-alive，chat→knowledge 深链每次重建页面；
  // pre 时机的 immediate 回调先于模板 ref 赋值执行，workbenchRef 必为 null，
  // 首击/硬刷新深链会静默丢失。post 使首次回调推迟到挂载（ref 已就位）后。
  { immediate: true, flush: 'post' },
);

// FR-SP2-2：文档删除广播 → 关闭对应 tab（无确认，数据已删）。
watch(removedDocId, (id) => {
  if (id) workbench.onDocRemoved(id);
});

/** 体检弹框「打开编译库」：切到编译结果所在的团队库并关闭弹框。 */
async function onSwitchVaultFromLint(id: string) {
  lintOpen.value = false;
  // 编译库可能是本次任务刚建的：先刷新库列表再切换。
  await loadCollections();
  onSwitchVault(id);
}

function onSwitchVault(id: string) {
  if (id && id !== selectedId.value) selectedId.value = id;
}

/** 文件行菜单/详情操作需要完整 KnowledgeDocument；列表未覆盖时按节点合成。 */
function resolveWorkbenchDoc(node: VaultTreeNode): KnowledgeDocument {
  const found = documents.value.find((d) => d.id === node.doc_id);
  if (found) return found;
  return {
    id: node.doc_id,
    source: node.name,
    rel_path: node.path,
    collection_id: selectedId.value,
  } as KnowledgeDocument;
}

/** 侧栏文件行操作（移动跨库 / 下载原文 / 重嵌入 / 删除），复用既有对话框与逻辑。 */
function onFileAction(action: string, node: VaultTreeNode) {
  const doc = resolveWorkbenchDoc(node);
  if (action === 'move') openMoveDialog(doc);
  else if (action === 'download') void downloadDocument(doc);
  else if (action === 'reembed') confirmReembed([node.doc_id]);
  else if (action === 'delete') confirmDeleteDocument(doc);
  else if (action === 'private' || action === 'collection') void setDocumentVisibility(doc, action);
  else if (action === 'sharing') void sharing.show(doc.id);
}

// ---------- G5 深空知识图谱（全屏覆盖模式） ----------

const graph = useKnowledgeGraph({ collections, friendlyError });

const {
  collectionId: graphCollectionId,
  linkTypes: graphLinkTypes,
  pathPrefix: graphPathPrefix,
  nodes: graphAllNodes,
  edges: graphAllEdges,
  loading: graphLoading,
  error: graphError,
  generation: graphGeneration,
  showIsolated: graphShowIsolated,
  viewGraph: graphViewGraph,
  neighborhoodHops: graphNeighborhoodHops,
  neighborhoodRootId: graphNeighborhoodRootId,
  nodeQuery: graphNodeQuery,
  nodeList: graphNodeList,
  selectedNodeId: graphSelectedNodeId,
  selectedNode: graphSelectedNode,
  focusSignal: graphFocusSignal,
  scopeNodes: graphScopeNodes,
  mergeSuggestions: graphMergeSuggestions,
  merging: graphMerging,
  lastMergeResult: graphLastMergeResult,
} = graph;

// ---------- M5：doc_type 组隐藏（图例点击切换，localStorage 持久化） ----------

/** 读取持久化的隐藏组（隐私模式/脏数据退化为空）。 */
function readGraphHiddenGroups(): string[] {
  try {
    const raw = localStorage.getItem('kg3d-hidden-groups');
    const v: unknown = raw ? JSON.parse(raw) : [];
    return Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string') : [];
  } catch {
    return [];
  }
}

const graphHiddenGroups = ref<string[]>(readGraphHiddenGroups());

watch(graphHiddenGroups, (v) => {
  try {
    localStorage.setItem('kg3d-hidden-groups', JSON.stringify(v));
  } catch {
    /* 隐私模式忽略 */
  }
});

/** 图例点击：切换 doc_type 组隐藏。 */
function onGraphToggleGroup(docType: string) {
  const i = graphHiddenGroups.value.indexOf(docType);
  if (i >= 0) graphHiddenGroups.value.splice(i, 1);
  else graphHiddenGroups.value.push(docType);
}

/** 缺口4：点击超点 → 组聚焦（过滤节点列表只显示该组 + 相机飞组）。
 *  通过图例的 toggle-group 机制实现：隐藏所有其他组，只保留目标组可见。 */
function onGraphFocusGroup(groupName: string) {
  // 如果当前只显示该组（其他全隐藏），则恢复全显（再点一次取消聚焦）
  const allGroups = new Set(graphViewGraph.value.nodes.map((n) => n.doc_type || ''));
  const others = [...allGroups].filter((g) => g !== groupName);
  const isFocused =
    graphHiddenGroups.value.length === others.length && others.every((g) => graphHiddenGroups.value.includes(g));
  if (isFocused) {
    // 取消聚焦：恢复全显
    graphHiddenGroups.value = [];
  } else {
    // 聚焦：隐藏其他组
    graphHiddenGroups.value = others;
  }
}

// 渲染视图派生（viewGraph = 孤立裁剪 + 邻域裁剪；computed 解构后模板自动解包）。
// M5 过滤管线：viewGraph → filterGraphByGroups（doc_type 组隐藏 + 边级联排除）。
const graphFiltered = computed(() => {
  const view = graphViewGraph.value;
  if (!graphHiddenGroups.value.length) return view;
  const out = filterGraphByGroups(
    view.nodes.map((n) => ({ docId: n.doc_id, name: n.name, relPath: n.rel_path, docType: n.doc_type })),
    view.edges,
    new Set(graphHiddenGroups.value),
  );
  const keptIds = new Set(out.nodes.map((n) => n.docId));
  return {
    nodes: view.nodes.filter((n) => keptIds.has(n.doc_id)),
    edges: out.edges,
    hiddenIsolated: view.hiddenIsolated,
  };
});
const graphRenderNodes = computed(() => graphFiltered.value.nodes);
const graphRenderEdges = computed(() => graphFiltered.value.edges);
const graphHiddenIsolated = computed(() => graphFiltered.value.hiddenIsolated);

// G5-E HUD 开关（纯 UI 状态，页面持有）。
const graphAutoRotate = ref(false);
const graphShowLabels = ref(true);

/** 局部图谱根节点名（统计行提示；根已被删时回退 id）。 */
const graphNeighborhoodRootName = computed(() => {
  const id = graphNeighborhoodRootId.value;
  return graphAllNodes.value.find((n) => n.doc_id === id)?.name ?? id;
});

/** 聚焦邻域：邻域模式下根锁定（改跳数不换根），否则以当前选中为根。 */
function onGraphFocusNeighborhood(hops: number) {
  const root =
    graphNeighborhoodHops.value > 0 && graphNeighborhoodRootId.value
      ? graphNeighborhoodRootId.value
      : graphSelectedNodeId.value;
  if (root) graph.focusNeighborhood(root, hops);
}

// ---------- SP2-8：图谱全屏覆盖 ----------

const graphFullscreen = ref(false);
/** 「展开全屏并定位」待聚焦节点：切库后 loadGraph 异步，待数据就绪再聚焦。 */
const pendingGraphFocusId = ref('');

/** 打开图谱全屏：集合对齐当前 vault；带 focusDocId 时数据就绪后聚焦该节点。 */
function onOpenGraph(focusDocId?: string) {
  if (selectedId.value && graphCollectionId.value !== selectedId.value) {
    graph.selectCollection(selectedId.value);
  }
  if (focusDocId) pendingGraphFocusId.value = focusDocId;
  graphFullscreen.value = true;
}

watch([graphFullscreen, graphGeneration], () => {
  const id = pendingGraphFocusId.value;
  if (!graphFullscreen.value || !id) return;
  if (graphAllNodes.value.some((n) => n.doc_id === id)) {
    graph.focusNode(id);
    pendingGraphFocusId.value = '';
  }
});

/** 图谱「在浏览中打开」→ 工作台打开该笔记（跨库时先切库），并退出全屏。 */
function onGraphOpenInWorkbench(payload: { docId: string; relPath: string }) {
  if (graphCollectionId.value && selectedId.value !== graphCollectionId.value) {
    selectedId.value = graphCollectionId.value;
  }
  const doc =
    documents.value.find((d) => d.id === payload.docId) ??
    ({
      id: payload.docId,
      source: payload.relPath,
      rel_path: payload.relPath,
      collection_id: graphCollectionId.value,
      mime_type: '',
    } as KnowledgeDocument);
  graphFullscreen.value = false;
  void workbench.openDoc(doc);
}

// ---------- SP2-8：设置浮层 ----------

const settingsOpen = ref(false);

// ---------- G-19：hit-test 检索排查浮层 ----------

const hitTestOpen = ref(false);
// 面板标题用组件内消息（全局 locale 文件归并行会话维护，不动）。
let hitTestTitleFn: (key: string) => string;
try {
  hitTestTitleFn = useI18n({
    useScope: 'local',
    inheritLocale: true,
    messages: {
      'zh-CN': { hitTestTitle: '检索排查（hit-test）' },
      'en-US': { hitTestTitle: 'Retrieval hit-test' },
    },
  }).t;
} catch {
  hitTestTitleFn = (key) => key;
}
const hitTestTitle = computed(() => hitTestTitleFn('hitTestTitle'));

// ---------- SP1-I（I-4）：knowledge.graph.delta WS 增量 ----------

/** 图谱增量到达时 +1：右栏五面板据此重拉反链/出链/悬空链/局部图谱（缓存已失效）。 */
const panelsRefreshNonce = ref(0);

useKnowledgeGraphDeltaWs((delta) => {
  const affected = applyGraphDelta(delta);
  panelsRefreshNonce.value++;
  if (graphCollectionId.value && affected.collectionIds.includes(graphCollectionId.value)) {
    void graph.loadGraph();
  }
});

// ---------- G3-F 拖拽移动（V12.5） ----------

function explorerDragStart(node: VaultTreeNode) {
  explorer.dragStartFile(node);
}

function explorerDragEnd() {
  explorer.dragEnd();
}

/** 目标目录展示名：末段目录名；库根 = 根目录。 */
function dropTargetLabel(prefix: string): string {
  const segs = prefix.split('/').filter(Boolean);
  return segs[segs.length - 1] ?? t('knowledgePage.vaultRoot');
}

/** drop 结果统一处理：moved 提示成功；conflict 弹策略选择（pendingMove 已由 composable 暂存）。 */
function handleDropResult(res: MoveDropResult, targetPrefix: string) {
  if (res === 'conflict') {
    moveConflictOpen.value = true;
  } else if (res === 'moved') {
    $q.notify({
      type: 'positive',
      message: t('knowledgePage.moveToDirSuccess', { dir: dropTargetLabel(targetPrefix) }),
    });
  }
}

async function onExplorerDropNode(node: VaultQTreeNode) {
  handleDropResult(await explorer.dropOnTarget({ vaultId: node.vaultId, prefix: node.prefix }), node.prefix);
}

/** 中栏空白处 drop = 移入当前目录（WorkbenchSidebar 的 drop-current-dir）。 */
async function onDropCurrentDir() {
  handleDropResult(
    await explorer.dropOnTarget({ vaultId: selectedId.value, prefix: explorerPrefix.value }),
    explorerPrefix.value,
  );
}

// G3-F1 冲突弹窗（V12.5）：覆盖（旧版入回收站）/ 保留两份（自动改名）/ 取消。
const moveConflictOpen = ref(false);
const moveConflictLoading = ref(false);

const moveConflictTargetLabel = computed(() => dropTargetLabel(explorerPendingMove.value?.targetPrefix ?? ''));

async function onMoveConflictResolve(policy: 'overwrite' | 'rename') {
  // resolve 成功后 composable 会清空 pendingMove，先取目标目录供成功提示。
  const targetPrefix = explorerPendingMove.value?.targetPrefix ?? '';
  moveConflictLoading.value = true;
  try {
    const res = await explorer.resolveMoveConflict(policy);
    if (res !== 'conflict') {
      moveConflictOpen.value = false;
      handleDropResult(res, targetPrefix);
    }
  } finally {
    moveConflictLoading.value = false;
  }
}

// 冲突弹窗关闭（取消/成功）：丢弃 composable 暂存的待决（成功时本已清空，幂等）。
watch(moveConflictOpen, (open) => {
  if (!open) explorer.dismissMoveConflict();
});

// G1 树 hover「上传文件到此」：pendingUploadTarget 置位 → 触发隐藏 input 选文件。
const uploadFileInput = ref<HTMLInputElement | null>(null);
watch(pendingUploadTarget, (target) => {
  if (target) uploadFileInput.value?.click();
});

function onUploadInputChange(e: Event) {
  const el = e.target as HTMLInputElement;
  const files = Array.from(el.files ?? []);
  el.value = '';
  if (files.length) void onUploadFilesPicked(files);
}

function openFileUpload() {
  pendingUploadTarget.value = selectedId.value
    ? { collectionId: selectedId.value, prefix: explorerPrefix.value }
    : null;
  // 已有目标通过 watcher 触发；无库也允许选文件，后端自动创建默认收件箱。
  if (!selectedId.value) uploadFileInput.value?.click();
}

// ---------- U0-3：OS 文件拖拽上传（window 级监听，与按钮上传同一入队入口 onUploadFilesPicked） ----------

function onOsDragOver(e: DragEvent) {
  // 树内移动/Tab 排序等内部拖拽 types 不含 Files，不干预其默认行为。
  if (!isOsFileDrag(e.dataTransfer)) return;
  e.preventDefault(); // 必须 preventDefault 才允许 drop 触发
}

function onOsDrop(e: DragEvent) {
  if (!isOsFileDrag(e.dataTransfer)) return;
  e.preventDefault(); // 防浏览器接管打开文件导致页面导航
  const { files, skippedDirs } = collectDropFiles(e.dataTransfer as DataTransfer);
  if (skippedDirs > 0) {
    $q.notify({ type: 'warning', message: t('knowledgePage.dropDirsSkipped', { n: skippedDirs }) });
  }
  if (files.length) void onUploadFilesPicked(files);
}

onMounted(() => {
  window.addEventListener('dragover', onOsDragOver);
  window.addEventListener('drop', onOsDrop);
});

onUnmounted(() => {
  // 页面无 keep-alive：卸载即摘除，离开本页后拖拽恢复浏览器默认行为。
  window.removeEventListener('dragover', onOsDragOver);
  window.removeEventListener('drop', onOsDrop);
});

onMounted(() => {
  void loadCollections();
  void loadEmbedderConfig();
  void workbench.restoreDrafts().then((count) => {
    if (count) $q.notify({ type: 'info', message: t('knowledgeWorkflow.draftsRestored', { n: count }) });
  });
});
</script>

<style lang="scss" scoped>
// SP2-8：沉浸工作台页——满高无滚动（内部栏自滚动），容器高度链见 app-global.sass
// `.app-page-container:has(.knowledge-page-wb)`（chat-page 同款模式）。
.knowledge-page-wb {
  &__main {
    flex: 1 1 0;
    min-height: 0;
  }

  &__settings {
    width: 640px;
    max-width: 92vw;
  }

  &__hit-test {
    width: 1080px;
    max-width: 94vw;
  }
}
</style>
