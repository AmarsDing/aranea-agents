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

      <!-- 工作台：一条工具栏 + 文档 / 图谱 / 检索测试 / 治理四个视图（2026-12-08 界面重设计） -->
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
        :current-prefix="explorerPrefix"
        :panels-refresh-nonce="panelsRefreshNonce"
        :documents-truncated="documentsTruncated"
        :docs-loading="docsLoading"
        :issue-count="lintIssueCount"
        :doc-stats="docStats"
        :initial-view="initialView"
        :initial-gov="initialGov"
        @switch-vault="onSwitchVault"
        @select-node="selectExplorerTreeNode"
        @update:expanded-keys="(v: string[]) => (explorerExpandedKeys = v)"
        @lazy-load="onExplorerLazyLoad"
        @node-action="onTreeNodeAction"
        @create-vault="openCreateCollection"
        @drop-node="onExplorerDropNode"
        @retry="refreshExplorerTree"
        @refresh-tree="refreshExplorerTree"
        @refresh-docs="onRefreshDocs"
        @load-more="loadMoreDocuments"
        @upload="openFileUpload"
        @ask-vault="onAskCurrentVault"
        @promote-active="openPromoteDialog"
        @ingest-text="ingestOpen = true"
        @file-action="onFileAction"
        @file-drag-start="explorerDragStart"
        @file-drag-end="explorerDragEnd"
        @drop-current-dir="onDropCurrentDir"
        @reembed="(docId: string) => confirmReembed([docId])"
        @view-change="onViewChange"
      >
        <!-- 上传队列收在左栏底部 -->
        <template #left-footer>
          <knowledge-upload-queue
            v-if="uploadTasks.length"
            :tasks="uploadTasks"
            @clear-finished="clearFinishedUploadTasks"
            @remove-task="removeUploadTask"
            @retry-task="retryUploadTask"
          />
        </template>
        <!-- 治理 › 检索模型（平台管理员） -->
        <template #gov-model>
          <knowledge-embedder-panel :config="embedderConfig" :saving="embedderSaving" @save="saveEmbedderConfig" />
        </template>
      </KnowledgeWorkbench>
    </template>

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
    <!-- G1 树 hover「上传文件到此」：隐藏文件输入，pendingUploadTarget 置位时触发 -->
    <input ref="uploadFileInput" type="file" multiple class="hidden" @change="onUploadInputChange" />
    <!-- U0-3：OS 文件拖入本页时的全页提示遮罩（纯视觉；drop 数据走下方 window 监听） -->
    <upload-drop-overlay />
  </q-page>
</template>

<script setup lang="ts">
// 薄壳页面：持有页面级状态（库、文档、目录树、上传、各对话框），装配 KnowledgeWorkbench。
// 2026-12-08 界面重设计后，图谱、检索测试、治理都是工作台里的视图，不再是全屏层和弹框。
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { useQuasar } from 'quasar';
import { useI18n } from 'vue-i18n';
import AppStatePanel from '../components/common/AppStatePanel.vue';
import KnowledgeEmbedderPanel from '../components/knowledge/KnowledgeEmbedderPanel.vue';
import KnowledgeWorkbench from '../components/knowledge/workbench/KnowledgeWorkbench.vue';
import KnowledgeCreateDialog from '../components/knowledge/KnowledgeCreateDialog.vue';
import KnowledgeIngestDialog from '../components/knowledge/KnowledgeIngestDialog.vue';
import KnowledgeUploadQueue from '../components/knowledge/KnowledgeUploadQueue.vue';
import KnowledgeMoveDialog from '../components/knowledge/KnowledgeMoveDialog.vue';
import KnowledgeMoveConflictDialog from '../components/knowledge/KnowledgeMoveConflictDialog.vue';
import KnowledgePromoteDialog from '../components/knowledge/KnowledgePromoteDialog.vue';
import UploadDropOverlay from '../components/knowledge/UploadDropOverlay.vue';
import { useKnowledgePage } from '../features/knowledge/useKnowledgePage';
import { useKnowledgeDraftGuard } from '../features/knowledge/useKnowledgeDraftGuard';
import { useAuthStore } from '../stores/auth';
import { getBackendOrigin } from '../config/runtime';
import { useKnowledgeSharing } from '../features/knowledge/useKnowledgeSharing';
import KnowledgeSharingDialog from '../components/knowledge/KnowledgeSharingDialog.vue';
import { collectDropFiles, isOsFileDrag } from '../features/knowledge/dragFiles';
import { getCollectionDocStats } from '../features/knowledge/topology/api';
import type { DocStat } from '../features/knowledge/topology/types';
import type { GovSection, KbView } from '../features/knowledge/kbViewUi';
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
  loadDocuments,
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

// 工具栏「治理」上的告警数、就当前库提问入口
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
  // 知识库里打开文档默认是阅读；要改再切到编辑。
  { defaultMode: 'preview' },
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

/** 切库。目标库可能是刚建的（比如知识编译的产出库），列表里还没有时先刷新库列表。 */
async function onSwitchVault(id: string) {
  if (!id || id === selectedId.value) return;
  if (!collections.value.some((c) => c.id === id)) await loadCollections();
  selectedId.value = id;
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

// ---------- 文档表上的入链 / 出链 / 实体数 ----------

/** null = 后端没有这个接口（表里显示「—」）；{} = 有接口但都是 0。 */
const docStats = ref<Record<string, DocStat> | null>(null);
let docStatsSeq = 0;

async function loadDocStats() {
  const id = selectedId.value;
  const mine = ++docStatsSeq;
  if (!id) {
    docStats.value = null;
    return;
  }
  try {
    const res = await getCollectionDocStats(id);
    if (mine === docStatsSeq) docStats.value = res;
  } catch (e) {
    // 这三列是辅助信息，失败不挡文档表。
    console.warn('[knowledge] load doc stats failed', e);
    if (mine === docStatsSeq) docStats.value = null;
  }
}

watch(selectedId, () => void loadDocStats(), { immediate: true });

// ---------- 超过一页的库：剩下的页自动接着载 ----------
// 文档表的篇数、目录计数、类型筛选都按「已载入的文档」算，只载第一页的话这些数都偏小。
// 上限一万篇，再多就留给表尾的「加载更多」。
const AUTO_LOAD_DOC_CAP = 10000;
let autoLoadKey = '';
watch([documentsTruncated, docsLoading, selectedId], ([more, busy, id]) => {
  const n = documents.value.length;
  if (!more || busy || !id || n === 0 || n >= AUTO_LOAD_DOC_CAP) return;
  // 同一个位置只接一次：上一页没载到新的（出错了）就停，不反复重试。
  const key = `${id}:${n}`;
  if (key === autoLoadKey) return;
  autoLoadKey = key;
  void loadMoreDocuments();
});

function onRefreshDocs() {
  autoLoadKey = '';
  void loadDocuments();
  void loadCollections();
  void loadDocStats();
}

// ---------- 视图 ↔ 地址参数 ----------

const initialView = typeof route.query.view === 'string' ? route.query.view : '';
const initialGov = typeof route.query.gov === 'string' ? route.query.gov : '';

/** 视图变了就写回地址（replace，不进历史），刷新或分享链接能回到同一个视图。 */
function onViewChange(view: KbView, gov: GovSection) {
  const query: Record<string, string> = {};
  for (const [k, v] of Object.entries(route.query)) {
    if (k !== 'view' && k !== 'gov' && typeof v === 'string') query[k] = v;
  }
  if (view !== 'docs') query.view = view;
  if (view === 'gov' && gov !== 'lint') query.gov = gov;
  void router.replace({ path: route.path, query }).catch(() => undefined);
}

// ---------- SP1-I（I-4）：knowledge.graph.delta WS 增量 ----------

/** 图谱增量到达时 +1：右栏五面板据此重拉反链/出链/悬空链/局部图谱（缓存已失效）。 */
const panelsRefreshNonce = ref(0);

useKnowledgeGraphDeltaWs((delta) => {
  const affected = applyGraphDelta(delta);
  panelsRefreshNonce.value++;
  // 链接变了：文档表上的入链 / 出链跟着重拉（图谱视图不自动重排，避免看着看着图跳了）。
  if (selectedId.value && affected.collectionIds.includes(selectedId.value)) void loadDocStats();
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
}
</style>
