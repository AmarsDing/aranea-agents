<template>
  <div
    class="kbv-doctable"
    :class="{ 'kbv-doctable--drop': dropHover }"
    @dragover="onListDragOver"
    @dragleave="dropHover = false"
    @drop="onListDrop"
  >
    <!-- 当前范围：路径 + 数量 -->
    <div class="kbv-scope">
      <nav class="kbv-scope__path" :aria-label="t('kbView.docs.pathAria')">
        <template v-for="(c, i) in crumbs" :key="c.prefix">
          <q-icon v-if="i > 0" name="chevron_right" size="14px" class="kbv-scope__sep" />
          <b v-if="i === crumbs.length - 1" class="ellipsis">{{ c.label }}</b>
          <button v-else type="button" class="kbv-scope__crumb ellipsis" @click="$emit('select-prefix', c.prefix)">
            {{ c.label }}
          </button>
        </template>
      </nav>
      <div class="kbv-scope__st">
        <span
          ><b class="kbv-num">{{ allRows.length.toLocaleString('en-US') }}{{ truncated ? '+' : '' }}</b
          >{{ t('kbView.docs.unitDocs') }}</span
        >
        <span
          ><b class="kbv-num">{{ chunkSum.toLocaleString('en-US') }}</b
          >{{ t('kbView.docs.unitChunks') }}</span
        >
        <span v-if="failedCount" class="kbv-scope__fail"
          ><b class="kbv-num">{{ failedCount }}</b
          >{{ t('kbView.docs.unitFailed') }}</span
        >
      </div>
    </div>

    <!-- 筛选和操作同一行；勾选后这一行换成批量操作 -->
    <div class="kbv-tool">
      <BulkActionsBar
        v-if="selectionCount > 0"
        class="kbv-tool__bulk"
        :count="selectionCount"
        :has-semantic="hasSemantic"
        :move-options="bulk.moveOptions.value"
        @move="onBulkMove"
        @delete="onBulkDelete"
        @reembed="onBulkReembed"
        @clear="selection.clear()"
      />
      <template v-else>
        <q-input
          v-model="q"
          dense
          outlined
          clearable
          class="kbv-tool__find"
          :placeholder="t('kbView.docs.filter')"
          :aria-label="t('kbView.docs.filter')"
        >
          <template #prepend><q-icon name="search" size="16px" /></template>
        </q-input>
        <div class="kbv-tool__chips">
          <button type="button" class="kbv-chip" :class="{ 'kbv-chip--on': type === null }" @click="type = null">
            {{ t('kbView.docs.typeAll') }}
          </button>
          <button
            v-for="tc in typeCounts"
            :key="tc.type || '_'"
            type="button"
            class="kbv-chip"
            :class="{ 'kbv-chip--on': type === tc.type }"
            @click="type = type === tc.type ? null : tc.type"
          >
            <span class="kbv-dot" :style="{ background: typeColorVar(tc.type) }" />{{ typeLabel(tc.type) }}
            <span class="kbv-num">{{ tc.count }}</span>
          </button>
          <button
            v-if="failedCount"
            type="button"
            class="kbv-chip"
            :class="{ 'kbv-chip--on': onlyFailed }"
            data-test="filter-failed"
            @click="onlyFailed = !onlyFailed"
          >
            <span class="kbv-dot kbv-dot--err" />{{ t('kbView.docs.onlyFailed') }}
          </button>
        </div>
      </template>
      <span class="kbv-tool__sp" />
      <q-btn
        flat
        dense
        round
        size="sm"
        icon="note_add"
        :aria-label="t('kbView.docs.newNote')"
        @click="$emit('new-note')"
      >
        <q-tooltip>{{ t('kbView.docs.newNote') }}</q-tooltip>
      </q-btn>
      <q-btn
        flat
        dense
        round
        size="sm"
        icon="create_new_folder"
        :aria-label="t('kbView.docs.newFolder')"
        @click="$emit('new-folder')"
      >
        <q-tooltip>{{ t('kbView.docs.newFolder') }}</q-tooltip>
      </q-btn>
      <q-btn
        flat
        dense
        round
        size="sm"
        icon="refresh"
        :loading="loading"
        :aria-label="t('kbView.common.refresh')"
        @click="$emit('refresh')"
      >
        <q-tooltip>{{ t('kbView.common.refresh') }}</q-tooltip>
      </q-btn>
    </div>

    <div ref="scrollEl" class="kbv-tblwrap" @scroll.passive="onScroll">
      <table v-if="shown.length" class="kbv-tbl" data-test="doc-table">
        <thead>
          <tr>
            <th class="kbv-tbl__check">
              <button
                type="button"
                class="kbv-cb"
                :class="{ 'kbv-cb--on': allSelected }"
                role="checkbox"
                :aria-checked="allSelected"
                :aria-label="t('kbView.docs.selectAll')"
                @click="toggleAll"
              >
                <q-icon name="check" size="12px" />
              </button>
            </th>
            <th
              v-for="col in COLS"
              :key="col.key"
              :class="[col.cls, { 'kbv-tbl__sort': !!col.sort }]"
              :aria-sort="ariaSort(col.sort)"
            >
              <button v-if="col.sort" type="button" class="kbv-tbl__th" @click="onSort(col.sort)">
                {{ t(`kbView.docs.col.${col.key}`) }}
                <q-icon
                  v-if="sort.key === col.sort"
                  :name="sort.dir > 0 ? 'arrow_upward' : 'arrow_downward'"
                  size="12px"
                />
              </button>
              <template v-else>{{ t(`kbView.docs.col.${col.key}`) }}</template>
              <q-tooltip v-if="col.tip">{{ t(col.tip) }}</q-tooltip>
            </th>
            <th class="kbv-tbl__menu" />
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="r in shown"
            :key="r.id"
            class="kbv-tbl__row"
            :class="{ 'kbv-tbl__row--sel': selection.isSelected(r.id), 'kbv-tbl__row--active': r.id === activeDocId }"
            draggable="true"
            tabindex="0"
            :data-doc="r.id"
            @click="onRowClick(r, $event)"
            @keydown.enter.self="$emit('open-file', rowToTreeNode(r))"
            @contextmenu.prevent="openCtx(r, $event)"
            @dragstart="onDragStart(r, $event)"
            @dragend="$emit('file-drag-end')"
          >
            <td class="kbv-tbl__check">
              <button
                type="button"
                class="kbv-cb"
                :class="{ 'kbv-cb--on': selection.isSelected(r.id) }"
                role="checkbox"
                :aria-checked="selection.isSelected(r.id)"
                :aria-label="t('kbView.docs.selectRow', { name: r.name })"
                data-test="file-check"
                @click.stop="selection.toggle(r.id)"
              >
                <q-icon name="check" size="12px" />
              </button>
            </td>
            <td class="kbv-tbl__name">
              <div class="kbv-tbl__namewrap">
                <q-icon :name="docIcon(r.name)" size="16px" />
                <span class="kbv-tbl__n ellipsis" :title="r.relPath || r.name">{{ r.name }}</span>
                <span v-if="r.subDir" class="kbv-tbl__d ellipsis">{{ r.subDir }}</span>
                <q-icon
                  v-if="r.visibility !== 'collection'"
                  :name="r.visibility === 'private' ? 'lock' : 'smart_toy'"
                  size="13px"
                >
                  <q-tooltip>{{ t(`knowledgeWorkflow.${r.visibility}`) }}</q-tooltip>
                </q-icon>
              </div>
            </td>
            <td class="kbv-tbl__type">
              <span v-if="r.docType" class="kbv-ty"
                ><span class="kbv-dot" :style="{ background: typeColorVar(r.docType) }" />{{
                  typeLabel(r.docType)
                }}</span
              >
              <span v-else class="kbv-muted">—</span>
            </td>
            <td class="kbv-tbl__status">
              <span class="kbv-ty">
                <span class="kbv-dot" :class="`kbv-dot--${docStatusTone(r.status)}`" />{{ statusLabel(r.status) }}
                <q-tooltip v-if="r.status === 'error' && r.errorMessage">{{ r.errorMessage }}</q-tooltip>
              </span>
            </td>
            <td class="kbv-tbl__r kbv-num">{{ r.chunks.toLocaleString('en-US') }}</td>
            <td class="kbv-tbl__r kbv-num">{{ r.inLinks == null ? '—' : `${r.inLinks} / ${r.outLinks}` }}</td>
            <td class="kbv-tbl__r kbv-num">{{ r.entities == null ? '—' : r.entities || '—' }}</td>
            <td class="kbv-tbl__r kbv-num">{{ formatKnowledgeDocSize(r.size) }}</td>
            <td class="kbv-tbl__r kbv-num">{{ shortDate(r.updatedAt) }}</td>
            <td class="kbv-tbl__menu">
              <q-btn
                flat
                dense
                round
                size="xs"
                icon="more_horiz"
                :aria-label="t('knowledgePage.workbench.fileMenuAria')"
                @click.stop="openCtx(r, $event)"
              />
            </td>
          </tr>
        </tbody>
      </table>
      <div v-if="shown.length" class="kbv-tblfoot">
        <span>{{ t('kbView.docs.shown', { a: shown.length, b: rows.length }) }}</span>
        <q-btn
          v-if="shown.length < rows.length"
          flat
          dense
          no-caps
          size="sm"
          :label="t('kbView.docs.showMore')"
          @click="limit += PAGE"
        />
        <template v-if="truncated">
          <span class="kbv-muted">{{ t('kbView.docs.truncated') }}</span>
          <q-btn
            flat
            dense
            no-caps
            size="sm"
            :label="t('kbView.docs.loadMore')"
            :loading="loading"
            @click="$emit('load-more')"
          />
        </template>
      </div>
      <div v-else-if="loading" class="kbv-empty" aria-live="polite">{{ t('kbView.common.loading') }}</div>
      <div v-else-if="!loadError" class="kbv-empty">
        <template v-if="allRows.length">{{ t('kbView.docs.emptyFiltered') }}</template>
        <template v-else>
          <div>{{ t('kbView.docs.empty') }}</div>
          <q-btn
            unelevated
            dense
            no-caps
            color="primary"
            icon="upload_file"
            class="q-mt-sm"
            :label="t('kbView.toolbar.import')"
            @click="$emit('upload')"
          />
        </template>
      </div>
    </div>

    <AppContextMenu
      :visible="ctx.visible"
      :x="ctx.x"
      :y="ctx.y"
      :items="ctxItems"
      :title="ctx.row?.name"
      @close="ctx.visible = false"
      @select="onCtxSelect"
    />
  </div>
</template>

<script setup lang="ts">
// 文档表（2026-12-08 界面重设计）：当前目录（含子目录）下的文档，带状态、分段、链接、实体。
// 取代原来左栏下半 280px 宽的文件列表。行操作、批量、拖拽沿用既有出口（file-action / useBulkDocActions）。
import { computed, reactive, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import AppContextMenu, { type AppContextMenuItem } from '../../common/AppContextMenu.vue';
import BulkActionsBar from './BulkActionsBar.vue';
import { useBulkDocActions } from '../../../features/knowledge/useBulkDocActions';
import { useSidebarSelection } from '../../../features/knowledge/useSidebarSelection';
import { isValidDropTarget, type DragFileRef } from '../../../features/knowledge/vaultTreeUi';
import { canManageKnowledgeVisibility, formatKnowledgeDocSize } from '../../../features/knowledge/knowledgeUi';
import {
  buildDocRows,
  docIcon,
  docStatusTone,
  docTypeCounts,
  docTypeLabelKey,
  filterDocRows,
  normalizePrefix,
  rowToTreeNode,
  shortDate,
  sortDocRows,
  statusLabelKey,
  type DocRow,
  type DocSort,
  type DocSortKey,
} from '../../../features/knowledge/kbViewUi';
import { typeSlot } from '../../../features/knowledge/topology/draw';
import { TYPE_SLOT_TOKENS } from '../../../features/knowledge/topology/palette';
import type { DocStat } from '../../../features/knowledge/topology/types';
import type { KnowledgeCollection, KnowledgeDocument, VaultTreeNode } from '../../../features/knowledge/types';

const props = withDefaults(
  defineProps<{
    /** 当前库的全部文档（页面已一次载入，上限见 documentsTruncated）。 */
    documents: KnowledgeDocument[];
    currentVaultId: string;
    currentPrefix: string;
    collections: KnowledgeCollection[];
    /** 入链 / 出链 / 实体数；null = 后端没给。 */
    stats: Record<string, DocStat> | null;
    activeDocId?: string;
    dragFile?: DragFileRef | null;
    viewerId?: string;
    isAdmin?: boolean;
    loading?: boolean;
    loadError?: string;
    /** 库里还有文档没载入（超过一次载入上限）。 */
    truncated?: boolean;
  }>(),
  { activeDocId: '', dragFile: null, viewerId: '', isAdmin: false, loading: false, loadError: '', truncated: false },
);

const emit = defineEmits<{
  'open-file': [node: VaultTreeNode];
  'file-action': [action: string, node: VaultTreeNode];
  'file-drag-start': [node: VaultTreeNode];
  'file-drag-end': [];
  'drop-current-dir': [];
  'select-prefix': [prefix: string];
  'new-note': [];
  'new-folder': [];
  refresh: [];
  'load-more': [];
  upload: [];
  /** 在图谱里定位这篇文档。 */
  locate: [docId: string];
  /** 打开文档并切到分段对照。 */
  'open-chunks': [node: VaultTreeNode];
}>();

const { t, te } = useI18n();

const PAGE = 200;
const COLS: { key: string; cls?: string; sort?: DocSortKey; tip?: string }[] = [
  { key: 'name', cls: 'kbv-tbl__name', sort: 'name' },
  { key: 'type', cls: 'kbv-tbl__type' },
  { key: 'status', cls: 'kbv-tbl__status' },
  { key: 'chunks', cls: 'kbv-tbl__r', sort: 'chunks' },
  { key: 'links', cls: 'kbv-tbl__r', sort: 'links', tip: 'kbView.docs.linksTip' },
  { key: 'entities', cls: 'kbv-tbl__r', sort: 'entities' },
  { key: 'size', cls: 'kbv-tbl__r', sort: 'size' },
  { key: 'updated', cls: 'kbv-tbl__r', sort: 'updated' },
];

// ───────── 取行、筛选、排序 ─────────
const q = ref('');
const type = ref<string | null>(null);
const onlyFailed = ref(false);
const sort = ref<DocSort>({ key: 'updated', dir: -1 });
const limit = ref(PAGE);

const allRows = computed(() => buildDocRows(props.documents, props.currentPrefix, props.stats));
const typeCounts = computed(() => docTypeCounts(allRows.value).slice(0, 7));
const failedCount = computed(() => allRows.value.filter((r) => r.status === 'error').length);
const chunkSum = computed(() => allRows.value.reduce((s, r) => s + r.chunks, 0));
const rows = computed(() =>
  sortDocRows(
    filterDocRows(allRows.value, { q: q.value || '', type: type.value, onlyFailed: onlyFailed.value }),
    sort.value,
  ),
);
const shown = computed(() => rows.value.slice(0, limit.value));

// 换目录：筛选条件清掉，回到第一屏。
watch(
  () => `${props.currentVaultId}|${props.currentPrefix}`,
  () => {
    q.value = '';
    type.value = null;
    onlyFailed.value = false;
    limit.value = PAGE;
    if (scrollEl.value) scrollEl.value.scrollTop = 0;
  },
);
watch([q, type, onlyFailed, sort], () => {
  limit.value = PAGE;
});
watch(failedCount, (n) => {
  if (!n) onlyFailed.value = false;
});

function onSort(key: DocSortKey) {
  sort.value = { key, dir: sort.value.key === key ? (sort.value.dir > 0 ? -1 : 1) : key === 'name' ? 1 : -1 };
}
function ariaSort(key?: DocSortKey): 'ascending' | 'descending' | 'none' | undefined {
  if (!key) return undefined;
  if (sort.value.key !== key) return 'none';
  return sort.value.dir > 0 ? 'ascending' : 'descending';
}

const scrollEl = ref<HTMLElement | null>(null);
function onScroll() {
  const el = scrollEl.value;
  if (!el || shown.value.length >= rows.value.length) return;
  if (el.scrollTop + el.clientHeight > el.scrollHeight - 240) limit.value += PAGE;
}

// ───────── 路径 ─────────
const vaultName = computed(() => props.collections.find((c) => c.id === props.currentVaultId)?.name ?? '—');
const crumbs = computed(() => {
  const out = [{ label: vaultName.value, prefix: '' }];
  const segs = normalizePrefix(props.currentPrefix).split('/').filter(Boolean);
  let acc = '';
  for (const s of segs) {
    acc += `${s}/`;
    out.push({ label: s, prefix: acc });
  }
  return out;
});

// ───────── 文案与颜色 ─────────
function typeLabel(docType: string): string {
  if (!docType) return t('kbView.docType.other');
  const k = docTypeLabelKey(docType);
  return te(k) ? t(k) : docType;
}
function typeColorVar(docType: string): string {
  const i = typeSlot(docType, TYPE_SLOT_TOKENS.length);
  return i < 0 ? 'var(--nt-text-3)' : `var(${TYPE_SLOT_TOKENS[i]})`;
}
function statusLabel(status: string): string {
  const k = statusLabelKey(status);
  return te(k) ? t(k) : status || '—';
}

// ───────── 多选与批量 ─────────
const selection = useSidebarSelection(() => `${props.currentVaultId}|${props.currentPrefix}`);
const selectionCount = selection.count;
const allSelected = computed(() => shown.value.length > 0 && shown.value.every((r) => selection.isSelected(r.id)));

function toggleAll() {
  if (allSelected.value) selection.clear();
  else shown.value.forEach((r) => !selection.isSelected(r.id) && selection.toggle(r.id));
}

/** 行点击：Shift 范围选，Ctrl / Cmd 切换单选，否则打开文档。 */
function onRowClick(r: DocRow, ev: MouseEvent) {
  if (ev.shiftKey) {
    ev.preventDefault();
    selection.rangeTo(
      r.id,
      shown.value.map((x) => x.id),
    );
    return;
  }
  if (ev.ctrlKey || ev.metaKey) {
    ev.preventDefault();
    selection.toggle(r.id);
    return;
  }
  emit('open-file', rowToTreeNode(r));
}

const bulk = useBulkDocActions({ vaultId: () => props.currentVaultId, collections: () => props.collections });
const hasSemantic = computed(() =>
  Boolean(props.collections.find((c) => c.id === props.currentVaultId)?.embedding_model),
);

function selectedNodes(): VaultTreeNode[] {
  const ids = new Set(selection.selectedIds.value);
  return allRows.value.filter((r) => ids.has(r.id)).map(rowToTreeNode);
}
async function onBulkMove(targetId: string) {
  const out = await bulk.moveSelected(selectedNodes(), targetId);
  if (out) selection.retain(out.failedIds);
}
async function onBulkDelete() {
  const out = await bulk.deleteSelected(selectedNodes());
  if (out) selection.retain(out.failedIds);
}
function onBulkReembed() {
  bulk.reembedSelected(selectedNodes());
}

// ───────── 行右键菜单 ─────────
const ctx = reactive<{ visible: boolean; x: number; y: number; row: DocRow | null }>({
  visible: false,
  x: 0,
  y: 0,
  row: null,
});

function openCtx(r: DocRow, ev: Event) {
  const el = ev.currentTarget as HTMLElement | null;
  const rect = el?.getBoundingClientRect();
  const me = ev as MouseEvent;
  ctx.row = r;
  // 键盘或「更多」按钮触发时没有指针位置，贴着按钮放。
  ctx.x = me.clientX || (rect ? rect.left : 0);
  ctx.y = me.clientY || (rect ? rect.bottom : 0);
  ctx.visible = true;
}

const ctxItems = computed<AppContextMenuItem[]>(() => {
  const r = ctx.row;
  if (!r) return [];
  const canShare = canManageKnowledgeVisibility(r.doc, props.viewerId, props.isAdmin);
  return [
    { key: 'open', label: t('kbView.docs.ctx.open'), icon: 'visibility' },
    { key: 'locate', label: t('kbView.docs.ctx.locate'), icon: 'layers' },
    { key: 'chunks', label: t('kbView.docs.ctx.chunks'), icon: 'view_agenda' },
    { key: 'move', label: t('knowledgePage.workbench.fileMove'), icon: 'drive_file_move', dividerBefore: true },
    { key: 'download', label: t('knowledgePage.workbench.fileDownload'), icon: 'download' },
    { key: 'reembed', label: t('knowledgePage.reembedDocument'), icon: 'psychology', disabled: !hasSemantic.value },
    {
      key: 'private',
      label: t('knowledgePage.workbench.filePrivate'),
      icon: 'lock',
      disabled: !canShare,
      dividerBefore: true,
    },
    {
      key: 'collection',
      label: t('knowledgePage.workbench.fileCollectionVisible'),
      icon: 'folder_shared',
      disabled: !canShare,
    },
    { key: 'sharing', label: t('knowledgeWorkflow.sharing'), icon: 'manage_accounts', disabled: !canShare },
    {
      key: 'delete',
      label: t('knowledgePage.workbench.fileDelete'),
      icon: 'delete_outline',
      danger: true,
      dividerBefore: true,
    },
  ];
});

function onCtxSelect(key: string) {
  const r = ctx.row;
  ctx.visible = false;
  if (!r) return;
  const node = rowToTreeNode(r);
  if (key === 'open') emit('open-file', node);
  else if (key === 'locate') emit('locate', r.id);
  else if (key === 'chunks') emit('open-chunks', node);
  else emit('file-action', key, node);
}

// ───────── 拖拽：行拖到目录树；拖到表格空白处 = 移到当前目录 ─────────
const dropHover = ref(false);

function currentDirValid(): boolean {
  return isValidDropTarget(props.dragFile, { vaultId: props.currentVaultId, prefix: props.currentPrefix });
}
function onDragStart(r: DocRow, ev: DragEvent) {
  if (ev.dataTransfer) {
    ev.dataTransfer.effectAllowed = 'move';
    ev.dataTransfer.setData('text/plain', r.name); // Firefox 要 setData 才开始拖
  }
  emit('file-drag-start', rowToTreeNode(r));
}
function onListDragOver(ev: DragEvent) {
  if (!props.dragFile || !ev.dataTransfer) return;
  if (currentDirValid()) {
    ev.preventDefault();
    ev.dataTransfer.dropEffect = 'move';
    dropHover.value = true;
  } else {
    ev.dataTransfer.dropEffect = 'none';
    dropHover.value = false;
  }
}
function onListDrop(ev: DragEvent) {
  if (!props.dragFile) return;
  ev.preventDefault();
  dropHover.value = false;
  if (currentDirValid()) emit('drop-current-dir');
}
</script>
