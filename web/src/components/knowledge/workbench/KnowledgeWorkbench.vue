<template>
  <div class="kb-workbench">
    <div class="kb-workbench__frame">
      <WorkbenchTopBar
        :collections="collections"
        :current-vault-id="currentVaultId"
        :view="view"
        :issue-count="issueCount"
        @switch-vault="$emit('switch-vault', $event)"
        @update:view="setView"
        @create-vault="$emit('create-vault')"
        @open-quick-switcher="openQuickSwitcher"
        @open-command-palette="openCommandPalette"
        @open-search="openSearch"
        @upload="$emit('upload')"
        @ask-vault="$emit('ask-vault')"
        @new-note="createNote"
        @ingest-text="$emit('ingest-text')"
        @toggle-right-drawer="rightDrawerOpen = !rightDrawerOpen"
      />

      <!-- ① 文档：左目录、中间文档表 / 文档内容、右侧检视（打开文档时才有） -->
      <div v-show="view === 'docs'" class="kb-workbench__docs" :class="{ 'kb-workbench__docs--insp': !!inspectorTab }">
        <WorkbenchSidebar
          class="kb-workbench__left"
          :nodes="nodes"
          :selected-key="selectedKey"
          :expanded-keys="expandedKeys"
          :loading="treeLoading"
          :error="treeError"
          :load-error="loadError"
          :drag-file="dragFile"
          :current-vault-id="currentVaultId"
          :collections="collections"
          :dir-counts="dirCounts"
          @select-node="onSelectTreeNode"
          @update:expanded-keys="$emit('update:expanded-keys', $event)"
          @lazy-load="$emit('lazy-load', $event)"
          @node-action="(a, n) => $emit('node-action', a, n)"
          @create-vault="$emit('create-vault')"
          @drop-node="$emit('drop-node', $event)"
          @retry="$emit('retry')"
        >
          <template #footer>
            <slot name="left-footer" />
          </template>
        </WorkbenchSidebar>

        <WorkbenchTabs
          ref="tabsRef"
          class="kb-workbench__center"
          :tabs="workbench.tabs.value"
          :active-tab-id="workbench.activeTabId.value"
          :list-active="listActive"
          :candidates="candidates"
          :get-headings="getHeadingsFor"
          :link-recency-rank="linkRecencyRank"
          @activate="onActivateTab"
          @activate-list="listActive = true"
          @close="workbench.closeTab"
          @reorder="workbench.reorderTabs"
          @save="saveDoc"
          @reload="confirmReload"
          @toggle-mode="workbench.toggleMode"
          @update-content="workbench.updateContent"
          @open-doc="openDocByName"
          @create-doc="createDocByName"
          @pick-link="onPickLink"
          @locate="(docId: string) => openGraphView(docId)"
        >
          <template #list>
            <DocTable
              :documents="vaultDocs"
              :current-vault-id="currentVaultId"
              :current-prefix="currentPrefix"
              :collections="collections"
              :stats="docStats ?? null"
              :active-doc-id="workbench.activeTabId.value"
              :drag-file="dragFile"
              :viewer-id="viewerId"
              :is-admin="isAdmin"
              :loading="docsLoading"
              :load-error="loadError"
              :truncated="documentsTruncated"
              @open-file="openFile"
              @file-action="(a, n) => $emit('file-action', a, n)"
              @file-drag-start="$emit('file-drag-start', $event)"
              @file-drag-end="$emit('file-drag-end')"
              @drop-current-dir="$emit('drop-current-dir')"
              @select-prefix="onSelectPrefix"
              @new-note="createNote"
              @new-folder="createFolder"
              @refresh="$emit('refresh-docs')"
              @load-more="$emit('load-more')"
              @upload="$emit('upload')"
              @locate="(docId: string) => openGraphView(docId)"
              @open-chunks="openChunks"
            />
          </template>
        </WorkbenchTabs>

        <WorkbenchSidePanels
          class="kb-workbench__right"
          :active-tab="inspectorTab"
          :collection-id="contextVaultId"
          :refresh-nonce="panelsRefreshNonce"
          :summary="activeDocument?.summary"
          :tags="activeDocument?.tags"
          :doc-type="activeDocument?.doc_type"
          @open-doc-id="openDocById"
          @open-doc-at="openDocAtAnchor"
          @expand-graph="(docId: string) => openGraphView(docId)"
          @jump-outline="jumpOutline"
          @apply-autolink="onApplyAutolinkFromPanel"
        />
      </div>

      <!-- ② 图谱：第一次进来才挂载，之后切走只是隐藏（保留选中和视角） -->
      <KnowledgeGraphView
        v-if="graphVisited"
        v-show="view === 'graph'"
        ref="graphRef"
        class="kb-workbench__view"
        :collection-id="currentVaultId"
        :documents="vaultDocs"
        @open-doc="onGraphOpenDoc"
        @open-dir="onGraphOpenDir"
        @go-gov="(s: string) => setView('gov', { gov: s })"
        @go-hit="setView('hit')"
        @ask="$emit('ask-vault')"
        @reembed="(docId: string) => $emit('reembed', docId)"
      />

      <!-- ③ 检索测试 -->
      <KnowledgeHitTestView
        v-if="hitVisited"
        v-show="view === 'hit'"
        class="kb-workbench__view"
        :collection-id="currentVaultId"
        :documents="vaultDocs"
        @open-doc="onHitOpenDoc"
        @open-chunks="onHitOpenChunks"
        @trace="onHitTrace"
      />

      <!-- ④ 治理 -->
      <KnowledgeGovernanceView
        v-if="govVisited"
        v-show="view === 'gov'"
        class="kb-workbench__view"
        :collection-id="currentVaultId"
        :section="govSection"
        :active="view === 'gov'"
        :is-admin="isAdmin"
        :chunk-count="currentVault?.chunk_count"
        @update:section="(s: GovSection) => (govSection = s)"
        @open-doc="onGovOpenDoc"
        @switch-vault="(id: string) => $emit('switch-vault', id)"
        @refreshed="onGovRefreshed"
        @review="
          (kind: 'governance' | 'writeback') =>
            runCommand(kind === 'governance' ? 'review-governance' : 'review-writeback')
        "
      >
        <template #model>
          <slot name="gov-model" />
        </template>
      </KnowledgeGovernanceView>
    </div>

    <!-- 窄屏：右侧检视改成侧滑抽屉 -->
    <q-dialog v-model="rightDrawerOpen" position="right" full-height>
      <div class="kb-workbench__right-drawer">
        <WorkbenchSidePanels
          :active-tab="inspectorTab"
          :collection-id="contextVaultId"
          :refresh-nonce="panelsRefreshNonce"
          :summary="activeDocument?.summary"
          :tags="activeDocument?.tags"
          :doc-type="activeDocument?.doc_type"
          @open-doc-id="openDocById"
          @open-doc-at="openDocAtAnchor"
          @expand-graph="(docId: string) => openGraphView(docId)"
          @jump-outline="jumpOutline"
          @apply-autolink="onApplyAutolinkFromPanel"
        />
        <div v-if="!inspectorTab" class="kbv-empty">{{ t('kbView.inspector.empty') }}</div>
      </div>
    </q-dialog>

    <!-- Ctrl+O 快速切换 / Ctrl+K 命令面板 -->
    <QuickSwitcher
      :open="quickSwitcherOpen"
      :documents="vaultDocs"
      :tabs="workbench.tabs.value"
      :vault-name="currentVaultName"
      :truncated="documentsTruncated"
      @update:open="quickSwitcherOpen = $event"
      @open="(d: KnowledgeDocument) => openDocument(d)"
    />
    <CommandPalette
      :open="commandPaletteOpen"
      :commands="commandItems"
      :collections="collections"
      :current-vault-id="currentVaultId"
      :mru="commandMru"
      @update:open="commandPaletteOpen = $event"
      @run="runCommand"
      @switch-vault="(id: string) => $emit('switch-vault', id)"
    />

    <!-- Ctrl+Shift+F 全库搜索；没搜到时引导去检索测试 -->
    <SearchPanel
      :open="searchOpen"
      :query="searchQuery"
      :items="searchItems"
      :loading="searchLoading"
      :error="searchError"
      :semantic-lexical-only="currentVaultLexicalOnly"
      @update:open="searchOpen = $event"
      @update:query="searchQuery = $event"
      @pick="onSearchPickAndShow"
      @open-hit-test="setView('hit')"
    />

    <WritebackReviewDialog
      v-model:open="pendingOpen"
      :items="pendingItems"
      :home-name="pendingHome.name"
      :home-is-current="!pendingHome.redirected"
      :loading="pendingApplying"
      @submit="onApplyPending"
      @switch-home="onSwitchPendingHome"
    />

    <GovernanceReviewDialog
      v-model:open="govOpen"
      :items="govItems"
      :home-name="govHome.name"
      :home-is-current="!govHome.redirected"
      :loading-id="govLoadingId"
      :total="govTotal"
      :page="govPage"
      :page-size="govPageSize"
      :curating="govCurating"
      @resolve="onResolveGovernance"
      @switch-home="onSwitchGovHome"
      @page="onGovPageChange"
      @curate="onCurateGovernance"
    />

    <!-- 有未保存修改时关标签：先问 -->
    <AppDialog
      :model-value="!!confirmCloseTab"
      :title="t('knowledgePage.workbench.closeConfirmTitle')"
      size="sm"
      :loading="confirmSaving"
      @update:model-value="onCancelClose"
    >
      <div class="kb-workbench__confirm-hint">
        {{ t('knowledgePage.workbench.closeConfirmHint', { title: confirmCloseTab?.title ?? '' }) }}
      </div>
      <template #actions>
        <q-btn flat no-caps :label="t('common.cancel')" @click="onCancelClose" />
        <q-btn
          flat
          no-caps
          color="negative"
          :label="t('knowledgePage.workbench.closeConfirmDiscard')"
          @click="onDiscardClose"
        />
        <q-btn
          unelevated
          no-caps
          color="primary"
          :label="t('knowledgePage.workbench.closeConfirmSave')"
          :loading="confirmSaving"
          @click="onSaveAndClose"
        />
      </template>
    </AppDialog>
  </div>
</template>

<script setup lang="ts">
// 知识库工作台根（2026-12-08 界面重设计）：一条工具栏 + 四个视图（文档 / 图谱 / 检索测试 / 治理）。
// 数据流纪律不变：命令编排（命令面板、搜索、新建、写回、治理）收口于 useWorkbenchCommands；
// 本组件做视图切换、布局、跨视图跳转，以及脏关闭确认。
import { computed, nextTick, onBeforeUnmount, onMounted, ref, toRef, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { useQuasar } from 'quasar';
import { confirm } from '../../../composables/useAppConfirm';
import AppDialog from '../../common/AppDialog.vue';
import WorkbenchTopBar from './WorkbenchTopBar.vue';
import WorkbenchSidebar from './WorkbenchSidebar.vue';
import WorkbenchTabs from './WorkbenchTabs.vue';
import WorkbenchSidePanels from './WorkbenchSidePanels.vue';
import DocTable from './DocTable.vue';
import QuickSwitcher from './QuickSwitcher.vue';
import CommandPalette from './CommandPalette.vue';
import SearchPanel from './SearchPanel.vue';
import WritebackReviewDialog from '../WritebackReviewDialog.vue';
import GovernanceReviewDialog from '../GovernanceReviewDialog.vue';
import KnowledgeGraphView from '../graph/KnowledgeGraphView.vue';
import KnowledgeHitTestView from '../hit/KnowledgeHitTestView.vue';
import KnowledgeGovernanceView from '../governance/KnowledgeGovernanceView.vue';
import { useWorkbenchCommands } from '../../../features/knowledge/useWorkbenchCommands';
import { normalizeTargetName } from '../../../features/knowledge/wikilink';
import { parseOutline } from '../../../features/knowledge/outline';
import { findBacklinkOffset } from '../../../features/knowledge/backlinkAnchor';
import { findCitationOffset } from '../../../features/knowledge/citationAnchor';
import { dirNodeKey, vaultNodeKey } from '../../../features/knowledge/vaultTreeUi';
import {
  dirDocCounts,
  normalizePrefix,
  parseGovSection,
  parseKbView,
  type GovSection,
  type KbView,
} from '../../../features/knowledge/kbViewUi';
import type { TraceState } from '../../../features/knowledge/topology/useKnowledgeTopology';
import type { DocStat } from '../../../features/knowledge/topology/types';
import type { KnowledgeWorkbench as Workbench } from '../../../features/knowledge/useKnowledgeWorkbench';
import type { DragFileRef } from '../../../features/knowledge/vaultTreeUi';
import type { VaultLazyLoadPayload, VaultQTreeNode } from '../../../features/knowledge/useVaultExplorer';
import type { KnowledgeCollection, KnowledgeDocument, VaultTreeNode } from '../../../features/knowledge/types';

const props = defineProps<{
  workbench: Workbench;
  collections: KnowledgeCollection[];
  /** 当前库的文档列表（文档表、快速切换、图谱搜索都用它）。 */
  documents: KnowledgeDocument[];
  viewerId?: string;
  isAdmin?: boolean;
  currentVaultId: string;
  nodes: VaultQTreeNode[];
  selectedKey: string | null;
  expandedKeys: string[];
  treeLoading: boolean;
  treeError: string;
  dragFile: DragFileRef | null;
  /** 当前目录 prefix（文档表的范围；新建文档的落点）。 */
  currentPrefix: string;
  /** 图谱增量刷新信号（+1 → 右侧检视重拉，缓存已被页面失效）。 */
  panelsRefreshNonce?: number;
  /** 文档列表被分页截断（库里还有没载入的）。 */
  documentsTruncated?: boolean;
  docsLoading?: boolean;
  /** 页面级加载失败（库列表等）：出错时不显示空态。 */
  loadError?: string;
  /** 体检告警数，显示在工具栏「治理」上。 */
  issueCount?: number;
  /** 文档表上的入链 / 出链 / 实体数；null = 后端没给。 */
  docStats?: Record<string, DocStat> | null;
  /** 进页面时先显示哪个视图（来自地址参数）。 */
  initialView?: string;
  initialGov?: string;
}>();

const emit = defineEmits<{
  'switch-vault': [id: string];
  'select-node': [key: string];
  'update:expanded-keys': [keys: string[]];
  'lazy-load': [payload: VaultLazyLoadPayload];
  'node-action': [action: string, node: VaultQTreeNode];
  'create-vault': [];
  'drop-node': [node: VaultQTreeNode];
  retry: [];
  'refresh-tree': [];
  /** 重拉当前库的文档列表。 */
  'refresh-docs': [];
  'load-more': [];
  upload: [];
  /** 就当前库在全局对话里提问。 */
  'ask-vault': [];
  /** 命令面板「晋升到团队库」。 */
  'promote-active': [docId: string];
  /** 粘贴文本入库。 */
  'ingest-text': [];
  /** 文件行操作（移动 / 下载 / 重嵌入 / 删除 / 可见范围）与拖拽，透传页面既有逻辑。 */
  'file-action': [action: string, node: VaultTreeNode];
  'file-drag-start': [node: VaultTreeNode];
  'file-drag-end': [];
  'drop-current-dir': [];
  /** 图谱右键「重新向量化」。 */
  reembed: [docId: string];
  /** 视图变了（页面据此同步地址参数）。 */
  'view-change': [view: KbView, gov: GovSection];
}>();

const { t } = useI18n();
const $q = useQuasar();

// ───────── 视图 ─────────
const view = ref<KbView>(parseKbView(props.initialView));
const govSection = ref<GovSection>(parseGovSection(props.initialGov));
const graphVisited = ref(view.value === 'graph');
const hitVisited = ref(view.value === 'hit');
const govVisited = ref(view.value === 'gov');
const graphRef = ref<InstanceType<typeof KnowledgeGraphView> | null>(null);

function setView(v: KbView, opts?: { gov?: string }) {
  if (opts?.gov) govSection.value = parseGovSection(opts.gov);
  if (v === 'graph') graphVisited.value = true;
  if (v === 'hit') hitVisited.value = true;
  if (v === 'gov') govVisited.value = true;
  view.value = v;
}
watch([view, govSection], () => emit('view-change', view.value, govSection.value));

/** 打开图谱；带文档 id 时定位到它。 */
async function openGraphView(focusDocId?: string) {
  setView('graph');
  if (!focusDocId) return;
  await nextTick(); // 第一次进图谱：等组件挂载
  await graphRef.value?.locate(`d:${focusDocId}`);
}

// ───────── 文档视图：列表 / 文档标签 ─────────
/** 中栏当前显示的是文档列表（而不是某个文档标签）。 */
const listActive = ref(true);

const tabsRef = ref<InstanceType<typeof WorkbenchTabs> | null>(null);

function onActivateTab(docId: string) {
  props.workbench.activateTab(docId);
  listActive.value = false;
}

// 打开文档（任何入口）：切到那个标签。全部关掉后回到列表。
watch(
  () => props.workbench.activeTabId.value,
  (id, prev) => {
    if (id && id !== prev) listActive.value = false;
    if (!id) listActive.value = true;
  },
);

/** 右侧检视跟着「正在看的文档」走；在看列表时不显示。 */
const inspectorTab = computed(() => (listActive.value ? null : props.workbench.activeTab.value));

function onSelectTreeNode(key: string) {
  listActive.value = true;
  emit('select-node', key);
}

/** 文档表路径上点上级目录：等同于在树上选它。 */
function onSelectPrefix(prefix: string) {
  listActive.value = true;
  const pre = normalizePrefix(prefix);
  emit('select-node', pre ? dirNodeKey(props.currentVaultId, pre) : vaultNodeKey(props.currentVaultId));
}

/** C6：外部保存入口——先 flush 编辑器防抖写回再 CAS 保存（冲突提示由 commands 层统一发）。 */
async function flushAndSave(docId: string): Promise<boolean> {
  tabsRef.value?.flushPendingContent();
  return props.workbench.saveTab(docId);
}

async function confirmReload(docId: string) {
  const ok = await confirm({
    title: t('knowledgeWorkflow.reloadStored'),
    message: t('knowledgeWorkflow.reloadStoredConfirm'),
    tone: 'danger',
  });
  if (!ok) return;
  tabsRef.value?.flushPendingContent();
  try {
    if (!(await props.workbench.reloadTab(docId))) {
      $q.notify({ type: 'warning', message: t('knowledgeWorkflow.savePending') });
    }
  } catch (error) {
    $q.notify({
      type: 'negative',
      message: error instanceof Error ? error.message : t('knowledgeWorkflow.saveFailed'),
    });
  }
}

const {
  linkRecencyRank,
  onPickLink,
  quickSwitcherOpen,
  commandPaletteOpen,
  openQuickSwitcher,
  openCommandPalette,
  searchOpen,
  searchQuery,
  searchItems,
  searchLoading,
  searchError,
  contextVaultId,
  contextDocuments,
  openSearch,
  onSearchPick,
  openDocumentById,
  commandMru,
  commandItems,
  runCommand,
  createNote,
  createFolder,
  createDocByName,
  saveDoc,
  onApplyAutolinkFromPanel,
  pendingOpen,
  pendingItems,
  pendingHome,
  pendingApplying,
  onApplyPending,
  onSwitchPendingHome,
  govOpen,
  govItems,
  govHome,
  govLoadingId,
  govTotal,
  govPage,
  govPageSize,
  govCurating,
  onResolveGovernance,
  onSwitchGovHome,
  onGovPageChange,
  onCurateGovernance,
  onGlobalKeydown,
} = useWorkbenchCommands({
  workbench: props.workbench,
  currentVaultId: toRef(props, 'currentVaultId'),
  currentPrefix: toRef(props, 'currentPrefix'),
  documents: toRef(props, 'documents'),
  collections: toRef(props, 'collections'),
  events: {
    refreshTree: () => emit('refresh-tree'),
    createVault: () => emit('create-vault'),
    flushEditor: () => tabsRef.value?.flushPendingContent(),
    switchVault: (id) => emit('switch-vault', id),
    openGraph: (focusDocId) => void openGraphView(focusDocId),
    promoteActive: (docId) => emit('promote-active', docId),
    ingestText: () => emit('ingest-text'),
    saveDoc: flushAndSave,
  },
});

/** wikilink 候选：当前库全部文档 relPath（补全 + 存在性判定同口径）。 */
const candidates = computed(() => contextDocuments.value.map((d) => d.rel_path || d.source));

/** 当前库文档（文档表 / 快速切换 / 图谱搜索的数据源）。 */
const vaultDocs = computed(() => props.documents.filter((d) => d.collection_id === props.currentVaultId));

/** 目录树每一行右侧的篇数。 */
const dirCounts = computed(() => dirDocCounts(vaultDocs.value));

const currentVault = computed(() => props.collections.find((c) => c.id === props.currentVaultId) ?? null);
const currentVaultName = computed(() => currentVault.value?.name ?? props.currentVaultId);

/** 当前库没绑向量模型时，搜索面板提示可以启用语义检索。 */
const currentVaultLexicalOnly = computed(() => !!currentVault.value && !currentVault.value.dim);

const activeDocument = computed(
  () => contextDocuments.value.find((d) => d.id === props.workbench.activeTabId.value) ?? null,
);

// ───────── 全局快捷键注册（处理器在 commands 层） ─────────
onMounted(() => window.addEventListener('keydown', onGlobalKeydown, { capture: true }));
onBeforeUnmount(() => window.removeEventListener('keydown', onGlobalKeydown, { capture: true }));

/** 打开文档并回到文档视图（从别的视图跳过来时）。 */
async function openDocument(doc: KnowledgeDocument) {
  setView('docs');
  await props.workbench.openDoc(doc);
  listActive.value = false;
}

function openFile(node: VaultTreeNode) {
  if (!node.doc_id) return;
  setView('docs');
  listActive.value = false;
  void openDocumentById(node.doc_id);
}

/** 文档表右键「检查分段」：打开文档并切到分段对照。 */
async function openChunks(node: VaultTreeNode) {
  if (!node.doc_id) return;
  setView('docs');
  const doc = await openDocumentById(node.doc_id);
  if (!doc) return;
  listActive.value = false;
  await nextTick();
  tabsRef.value?.showChunks(node.doc_id);
}

/** wikilink 跳链：按名归一化匹配当前库文档后 openDoc；带 #heading 时打开后滚动定位。 */
async function openDocByName(target: string, heading?: string) {
  const want = normalizeTargetName(target);
  const doc = contextDocuments.value.find(
    (d) => d.collection_id === contextVaultId.value && normalizeTargetName(d.rel_path || d.source) === want,
  );
  if (!doc) return;
  await props.workbench.openDoc(doc);
  if (!heading) return;
  await nextTick(); // 等 NoteEditor 按新 activeTab 挂载
  const content = props.workbench.activeTab.value?.content ?? '';
  const wantHeading = heading.trim().toLowerCase();
  const hit = parseOutline(content).find((h) => h.text.trim().toLowerCase() === wantHeading);
  if (hit) tabsRef.value?.scrollToOffset(hit.offset);
}

/** `[[target#` 标题补全数据源：已打开 tab 的大纲标题（未打开文档不拉取，保持补全零网络）。 */
function getHeadingsFor(target: string): string[] {
  const want = normalizeTargetName(target);
  const tab = props.workbench.tabs.value.find(
    (tb) => tb.collectionId === contextVaultId.value && normalizeTargetName(tb.relPath) === want,
  );
  return tab ? parseOutline(tab.content).map((h) => h.text) : [];
}

/** 右侧检视跳链：按 docId 直接打开。 */
function openDocById(docId: string) {
  void openDocumentById(docId);
}

/** 反链「点回引用现场」：打开来源文档后按 context / rawTarget 计算锚点并滚动定位。 */
async function openDocAtAnchor(docId: string, context: string, rawTarget: string) {
  const doc = await openDocumentById(docId);
  if (!doc) return;
  await nextTick();
  const content = props.workbench.activeTab.value?.content ?? '';
  const offset = findBacklinkOffset(content, context, rawTarget);
  if (offset >= 0) tabsRef.value?.scrollToOffset(offset);
}

/** 引用锚定：打开文档后把 line（分段开头的一行）换算成锚点，精确滚动 + 闪烁。 */
async function openDocAtCitation(doc: KnowledgeDocument, line: string) {
  setView('docs');
  await props.workbench.openDoc(doc);
  listActive.value = false;
  await nextTick();
  const content = props.workbench.activeTab.value?.content ?? '';
  const offset = findCitationOffset(content, line);
  if (offset >= 0) {
    tabsRef.value?.scrollToOffsetExact(offset);
  } else {
    // 锚点失效时落文档头；引用点击是读意图，编辑态不能动选区 / 抢焦点。
    tabsRef.value?.scrollToOffsetPassive(0);
  }
}

function jumpOutline(offset: number) {
  tabsRef.value?.scrollToOffset(offset);
}

function onSearchPickAndShow(...args: Parameters<typeof onSearchPick>) {
  setView('docs');
  return onSearchPick(...args);
}

// ───────── 跨视图跳转 ─────────
function docOrStub(docId: string, relPath = ''): KnowledgeDocument {
  return (
    props.documents.find((d) => d.id === docId) ??
    ({
      id: docId,
      source: relPath || docId,
      rel_path: relPath,
      collection_id: props.currentVaultId,
      mime_type: '',
    } as KnowledgeDocument)
  );
}

function onGraphOpenDoc(payload: { docId: string; relPath: string }) {
  void openDocument(docOrStub(payload.docId, payload.relPath));
}

/** 图谱里的目录簇 →「看文档列表」：切到文档视图并选中那个目录。 */
function onGraphOpenDir(prefix: string) {
  setView('docs');
  onSelectPrefix(prefix);
}

function onHitOpenDoc(payload: { docId: string; line: string }) {
  const doc = docOrStub(payload.docId);
  if (payload.line) void openDocAtCitation(doc, payload.line);
  else void openDocument(doc);
}

function onHitOpenChunks(docId: string) {
  const doc = docOrStub(docId);
  void openChunks({ doc_id: doc.id, name: doc.source, path: doc.rel_path } as VaultTreeNode);
}

async function onHitTrace(trace: TraceState) {
  setView('graph');
  await nextTick();
  await graphRef.value?.playTrace(trace);
}

function onGovOpenDoc(docId: string) {
  void openDocument(docOrStub(docId));
}

/** 治理里改了库内容（清理、合并、批量处置）：文档列表、目录树、图谱都重拉。 */
function onGovRefreshed() {
  emit('refresh-tree');
  emit('refresh-docs');
  void graphRef.value?.reload();
}

defineExpose({
  openDocAtCitation,
  openDocument,
  setView,
  openGraphView,
  flushPendingContent: () => tabsRef.value?.flushPendingContent(),
});

// ───────── 脏关闭确认 & 窄屏右栏抽屉 ─────────
const rightDrawerOpen = ref(false);
const confirmSaving = ref(false);
const confirmCloseTab = computed(() => {
  const id = props.workbench.confirmCloseId.value;
  return props.workbench.tabs.value.find((x) => x.docId === id) ?? null;
});

function onCancelClose() {
  props.workbench.dismissCloseConfirm();
}

function onDiscardClose() {
  const id = props.workbench.confirmCloseId.value;
  if (id) props.workbench.closeTab(id, { discard: true });
}

async function onSaveAndClose() {
  const id = props.workbench.confirmCloseId.value;
  if (!id) return;
  confirmSaving.value = true;
  try {
    const ok = await flushAndSave(id);
    if (ok) {
      props.workbench.closeTab(id, { discard: true });
    } else {
      // CAS 冲突：保留 tab 让用户决策（内容 / 冲突标记已由状态机刷新）
      props.workbench.dismissCloseConfirm();
    }
  } finally {
    confirmSaving.value = false;
  }
}
</script>

<style lang="sass" scoped>
.kb-workbench
  position: relative
  height: 100%
  min-height: 0
  overflow: hidden
  background: var(--gradient-page)
  color: var(--nt-text-1)

  &__frame
    position: relative
    display: flex
    flex-direction: column
    gap: var(--nt-space-2)
    height: 100%
    min-height: 0
    // 底部让出全局对话框的位置，内容不被它盖住
    padding: var(--nt-space-2) var(--nt-space-3) max(var(--nt-space-3), var(--app-dock-space, 0px))

  &__docs
    flex: 1
    min-height: 0
    display: grid
    grid-template-columns: 264px minmax(0, 1fr)
    gap: var(--nt-space-2)

    &--insp
      grid-template-columns: 264px minmax(0, 1fr) 300px

  &__view
    flex: 1
    min-height: 0

  &__left,
  &__center,
  &__right
    min-height: 0
    min-width: 0

  &__confirm-hint
    font-size: var(--nt-fs-panel)
    color: var(--nt-text-1)
    margin-bottom: var(--nt-space-4)

  &__right-drawer
    width: min(340px, 88vw)
    height: 100%
    background: var(--nt-bg-1)
    border-left: 1px solid var(--nt-border-0)
    padding: var(--nt-space-2)
    overflow-y: auto

@media (max-width: 1100px)
  .kb-workbench__docs--insp
    grid-template-columns: 240px minmax(0, 1fr)

  .kb-workbench__docs
    grid-template-columns: 240px minmax(0, 1fr)

  .kb-workbench__right
    display: none

@media (max-width: 760px)
  .kb-workbench__docs,
  .kb-workbench__docs--insp
    grid-template-columns: minmax(0, 1fr)

  .kb-workbench__left
    display: none
</style>
