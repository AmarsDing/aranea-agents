<template>
  <!-- 资料右栏：文件名、位置、操作、预览（PDF / 图片原样，Markdown 渲染并可就地编辑，其余看抽出的文字）、AI 摘要、信息。10-资料.md §3.2 -->
  <aside
    class="lb-panel lb-pv"
    :class="{ 'lb-pv--full': full }"
    :aria-label="t('library.preview.aria')"
    :aria-modal="full ? 'true' : undefined"
    :role="full ? 'dialog' : undefined"
  >
    <AppStatePanel
      v-if="!node"
      class="lb-pv__pick"
      variant="empty"
      icon="description"
      dense
      :title="t('library.preview.pick')"
      :description="t('library.preview.pickDesc')"
    />
    <template v-else>
      <!-- 标题栏：一行——文件名与完整路径在左，操作全是小图标（悬停看说明）在右 -->
      <header class="lb-pv__head">
        <span class="lb-fi" :class="`lb-fi--${kind}`" aria-hidden="true">{{ KIND_LABEL[kind] }}</span>
        <div class="lb-pv__title">
          <b :title="node.name">{{ node.name }}</b>
          <span class="lb-pv__path lb-mono" :title="fullPath">{{ fullPath }}</span>
        </div>
        <div class="lb-pv__acts" role="toolbar" :aria-label="t('library.preview.toolbar')">
          <span v-if="editing && dirty" class="lb-pv__dirty" role="status">{{ t('library.preview.unsaved') }}</span>
          <q-btn
            v-for="a in actions"
            :key="a.key"
            flat
            dense
            round
            size="sm"
            :icon="a.icon"
            :color="a.color"
            :loading="a.loading"
            :disable="a.disable"
            :aria-label="a.label"
            :aria-pressed="a.pressed"
            @click="a.run"
          >
            <q-tooltip>{{ a.label }}</q-tooltip>
          </q-btn>
          <q-btn flat dense round size="sm" icon="info_outline" :aria-label="t('library.preview.info')">
            <q-tooltip>{{ t('library.preview.info') }}</q-tooltip>
            <q-menu anchor="bottom right" self="top right" class="lb-pv-info-menu">
              <div class="lb-pv__info">
                <template v-if="node.summary">
                  <!-- 摘要：配了大模型时是模型写的，没配时退化成标题，所以不标「AI」 -->
                  <div class="lb-sect">{{ t('library.preview.summary') }}</div>
                  <p class="lb-pv__ai">{{ node.summary }}</p>
                </template>
                <div class="lb-sect">{{ t('library.preview.info') }}</div>
                <dl class="lb-kv">
                  <dt>{{ t('library.preview.size') }}</dt>
                  <dd class="lb-mono">{{ fileSize(node.size_bytes) }}</dd>
                  <dt>{{ t('library.preview.modified') }}</dt>
                  <dd class="lb-mono">{{ fullTime(node.updated_at) || '—' }}</dd>
                  <dt>{{ t('library.preview.type') }}</dt>
                  <dd>{{ KIND_LABEL[kind] }}</dd>
                  <dt>{{ t('library.preview.status') }}</dt>
                  <dd>{{ statusLabel }}</dd>
                  <template v-if="node.tags.length">
                    <dt>{{ t('library.preview.tags') }}</dt>
                    <dd class="lb-tags">
                      <span v-for="tag in node.tags" :key="tag" class="lb-chip">{{ tag }}</span>
                    </dd>
                  </template>
                  <dt>{{ t('library.preview.library') }}</dt>
                  <dd>{{ library?.name }}</dd>
                  <dt>{{ t('library.preview.location') }}</dt>
                  <dd class="lb-mono lb-kv__path">{{ fullPath }}</dd>
                </dl>
              </div>
            </q-menu>
          </q-btn>
          <q-btn flat dense round size="sm" icon="more_horiz" :aria-label="t('library.preview.more')">
            <q-tooltip>{{ t('library.preview.more') }}</q-tooltip>
            <q-menu anchor="bottom right" self="top right">
              <q-list dense>
                <q-item v-if="movable" v-close-popup clickable @click="emit('rename')">
                  <q-item-section avatar><q-icon name="drive_file_rename_outline" size="18px" /></q-item-section>
                  <q-item-section>{{ t('library.preview.rename') }}</q-item-section>
                </q-item>
                <q-item v-if="movable" v-close-popup clickable @click="emit('move')">
                  <q-item-section avatar><q-icon name="drive_file_move" size="18px" /></q-item-section>
                  <q-item-section>{{ t('library.preview.move') }}</q-item-section>
                </q-item>
                <q-item v-if="movable" v-close-popup clickable @click="emit('history')">
                  <q-item-section avatar><q-icon name="history" size="18px" /></q-item-section>
                  <q-item-section>{{ t('library.preview.history') }}</q-item-section>
                </q-item>
                <q-item v-close-popup clickable @click="emit('visibility')">
                  <q-item-section avatar><q-icon name="visibility" size="18px" /></q-item-section>
                  <q-item-section>{{ t('library.preview.visibility') }}</q-item-section>
                </q-item>
                <q-item v-close-popup clickable class="lb-danger" @click="emit('remove')">
                  <q-item-section avatar><q-icon name="delete_outline" size="18px" /></q-item-section>
                  <q-item-section>{{ t('library.preview.remove') }}</q-item-section>
                </q-item>
              </q-list>
            </q-menu>
          </q-btn>
        </div>
      </header>

      <div class="lb-pv__body" :class="{ 'lb-pv__body--fill': fills, 'lb-pv__body--edit': editing }">
        <q-linear-progress v-if="loading" indeterminate size="2px" color="primary" />
        <p v-else-if="loadError" class="lb-hint lb-pv__msg" role="alert">{{ loadError }}</p>
        <template v-else>
          <!-- 可视化编辑区：Markdown 带格式化工具栏 + 分屏实时预览；纯文本直接编辑 -->
          <div v-if="editing" class="lb-ed">
            <div v-if="mode === 'markdown'" class="lb-ed__bar" role="toolbar" :aria-label="t('library.editor.toolbar')">
              <div class="lb-ed__grp">
                <button
                  v-for="btn in FORMAT_BTNS"
                  :key="btn.action"
                  type="button"
                  class="lb-ed__btn"
                  :title="t(`library.editor.${btn.action}`)"
                  :aria-label="t(`library.editor.${btn.action}`)"
                  @mousedown.prevent
                  @click="onFormat(btn.action)"
                >
                  <q-icon v-if="btn.icon" :name="btn.icon" size="16px" aria-hidden="true" />
                  <span v-else class="lb-ed__txt">{{ btn.text }}</span>
                </button>
              </div>
              <span class="lb-sp" />
              <span class="lb-ed__stat lb-mono">{{ t('library.editor.stats', draftStats) }}</span>
              <button
                type="button"
                class="lb-ed__mode"
                :class="{ 'lb-ed__mode--on': splitPreview }"
                :aria-pressed="splitPreview"
                @click="splitPreview = !splitPreview"
              >
                <q-icon name="vertical_split" size="15px" aria-hidden="true" />
                <span>{{ t('library.editor.split') }}</span>
              </button>
            </div>
            <div class="lb-ed__panes" :class="{ 'lb-ed__panes--split': splitPreview && mode === 'markdown' }">
              <NoteEditor
                ref="editorRef"
                class="lb-pv__editor lb-pv__doc"
                :content="draft"
                :document-id="node.doc_id"
                @update-content="onDraft"
                @save="save"
              />
              <div v-if="splitPreview && mode === 'markdown'" ref="previewPaneRef" class="lb-ed__preview">
                <NotePreview class="lb-pv__md lb-pv__doc" :content="draft" />
              </div>
            </div>
          </div>

          <div v-else-if="mode === 'markdown'" class="lb-pv__mdwrap">
            <!-- 目录：点标题滚到对应位置 -->
            <nav v-if="showToc && headings.length" class="lb-pv__toc" :aria-label="t('library.preview.toc')">
              <button
                v-for="(h, i) in headings"
                :key="i"
                type="button"
                class="lb-pv__toc-it"
                :style="{ paddingLeft: `${(h.level - 1) * 12 + 8}px` }"
                @click="scrollToHeading(i)"
              >
                {{ h.text }}
              </button>
            </nav>
            <NotePreview
              ref="mdRef"
              class="lb-pv__md lb-pv__doc"
              :content="content?.raw_content || content?.content_text || ''"
            />
          </div>

          <!-- Excel：多工作表标签页切换 + 表内搜索筛选 -->
          <div v-else-if="excelSheets.length" class="lb-office lb-pv__doc lb-pv__doc--wide">
            <div class="lb-xlsx__bar">
              <div class="lb-xlsx__tabs" role="tablist">
                <button
                  v-for="(s, idx) in excelSheets"
                  :key="s.name + idx"
                  type="button"
                  role="tab"
                  class="lb-xlsx__tab"
                  :class="{ 'lb-xlsx__tab--on': idx === activeSheet }"
                  :aria-selected="idx === activeSheet"
                  @click="activeSheet = idx"
                >
                  {{ s.name }}
                </button>
              </div>
              <q-input
                v-model="sheetQuery"
                dense
                outlined
                clearable
                class="lb-xlsx__search"
                :placeholder="t('library.preview.sheetFilter')"
                @update:model-value="sheetQuery = String($event ?? '')"
              >
                <template #prepend><q-icon name="search" size="16px" /></template>
              </q-input>
              <span class="lb-hint lb-mono">{{
                t('library.preview.sheetStats', { rows: filteredSheetRows.length, cols: currentSheet?.colCount ?? 0 })
              }}</span>
            </div>
            <div class="lb-xlsx__scroll">
              <table v-if="currentSheet" class="ofc-table ofc-sheet">
                <thead>
                  <tr>
                    <th />
                    <th v-for="ci in currentSheet.colCount" :key="ci">{{ colLabel(ci - 1) }}</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="row in filteredSheetRows" :key="row.rowNum">
                    <th>{{ row.rowNum }}</th>
                    <td v-for="(cell, ci) in row.cells" :key="ci">{{ cell }}</td>
                  </tr>
                </tbody>
              </table>
              <p v-if="currentSheet && !filteredSheetRows.length" class="lb-hint lb-pv__msg">
                {{ t('library.preview.sheetEmpty') }}
              </p>
            </div>
          </div>

          <!-- Word / PPT：浏览器里解开文件按原结构出（标题、表格、每页幻灯片），只含转义过的文字 -->
          <!-- eslint-disable-next-line vue/no-v-html -->
          <div v-else-if="officeHtml" class="lb-office lb-pv__doc lb-pv__doc--wide" v-html="officeHtml" />

          <iframe v-else-if="mode === 'pdf' && assetUrl" class="lb-pv__frame" :src="assetUrl" :title="node.name" />
          <img
            v-else-if="mode === 'image' && assetUrl"
            class="lb-pv__img"
            :class="{ 'lb-pv__img--full': zoomed }"
            :src="assetUrl"
            :alt="node.name"
            :title="zoomed ? t('library.preview.zoomFit') : t('library.preview.zoomFull')"
            @click="zoomed = !zoomed"
          />
          <video v-else-if="mode === 'media' && assetUrl && isVideo" class="lb-pv__video" :src="assetUrl" controls />
          <audio v-else-if="mode === 'media' && assetUrl" :src="assetUrl" controls />
          <template v-else-if="mode === 'text'">
            <p v-if="node.status === 'error'" class="lb-hint lb-pv__msg" role="alert">
              {{ t('library.preview.errorText', { reason: node.error_message || node.status }) }}
            </p>
            <div v-else-if="content?.raw_content || content?.content_text" class="lb-pv__doc">
              <p v-if="!canEdit" class="lb-hint">{{ t('library.preview.textNote') }}</p>
              <div class="lb-pv__text">{{ content?.raw_content || content?.content_text }}</div>
            </div>
            <p v-else class="lb-hint lb-pv__msg">{{ t('library.preview.noText') }}</p>
          </template>
        </template>
      </div>
    </template>
  </aside>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { copyToClipboard, useQuasar } from 'quasar';
import AppStatePanel from '../../../components/common/AppStatePanel.vue';
import { confirm } from '../../../composables/useAppConfirm';
import NoteEditor, { type NoteFormatAction } from '../../../components/knowledge/workbench/NoteEditor.vue';
import NotePreview from '../../../components/knowledge/workbench/NotePreview.vue';
import {
  fetchDocumentAsset,
  getDocumentContent,
  openDocumentLocally,
  updateDocumentContent,
} from '../../knowledge/api';
import type { KnowledgeCollection, KnowledgeDocumentContent, VaultTreeNode } from '../../knowledge/types';
import { fileSize, fullTime } from '../../mail/model';
import { parseKratosApiError } from '../../../utils/kratosError';
import { fileKind, isLocalLibrary, KIND_LABEL, localPathOf, mdHeadings, previewMode } from '../model';
import { colLabel, officeKindOf, officeToHtml, officeToSheets, type OfficeSheet } from '../office';

const props = defineProps<{
  node: VaultTreeNode | null;
  library: KnowledgeCollection | null;
  /** 后端开了本机动作（FEATURES_LOCAL_REVEAL_ENABLED） */
  localEnabled: boolean;
  /** 已收藏 */
  favorite: boolean;
  /** 正在将只读文档转为可编辑 Markdown */
  converting?: boolean;
}>();

const emit = defineEmits<{
  move: [];
  remove: [];
  /** 保存成功：上层刷新列表 */
  saved: [];
  /** 有没保存的修改：上层切换文件前要确认 */
  dirty: [value: boolean];
  favorite: [];
  rename: [];
  history: [];
  visibility: [];
  copyLink: [];
  convertMd: [];
}>();

const { t } = useI18n();
const $q = useQuasar();

const content = ref<KnowledgeDocumentContent | null>(null);
const assetUrl = ref('');
const loading = ref(false);
const loadError = ref('');
const editing = ref(false);
const draft = ref('');
const baseHash = ref('');
const saving = ref(false);
const opening = ref(false);
const downloading = ref(false);

const kind = computed(() => fileKind(props.node?.name ?? ''));
const mode = computed(() => previewMode(kind.value));
const isVideo = computed(() => /\.(mp4|mov|mkv|webm|avi)$/i.test(props.node?.name ?? ''));
const local = computed(() => !!props.library && isLocalLibrary(props.library));
const localPath = computed(() =>
  local.value && props.node ? localPathOf(props.library!.root_path, props.node.path) : '',
);
const canOpenLocal = computed(() => local.value && props.localEnabled);
const movable = computed(() => local.value);
const isEditableTextFile = computed(() => {
  if (!props.node) return false;
  return kind.value === 'md' || kind.value === 'txt' || /\.(csv|tsv)$/i.test(props.node.name);
});
const baseContent = computed(() => content.value?.raw_content || content.value?.content_text || '');
const canEdit = computed(
  () =>
    isEditableTextFile.value &&
    !officeHtml.value &&
    !excelSheets.value.length &&
    content.value !== null,
);
const canConvertEdit = computed(
  () => !isEditableTextFile.value && local.value && ['doc', 'xls', 'ppt', 'pdf'].includes(kind.value),
);
function onClickEdit() {
  if (canEdit.value) {
    startEdit();
  } else if (canConvertEdit.value) {
    emit('convertMd');
  }
}
const dirty = computed(() => editing.value && draft.value !== baseContent.value);
const statusLabel = computed(() => {
  const s = props.node?.status ?? '';
  return ['indexed', 'pending', 'indexing', 'error'].includes(s) ? t(`library.status.${s}`) : s || '—';
});

watch(dirty, (v) => emit('dirty', v));

/** 标题栏里显示、可复制的完整位置：本机资料库是磁盘路径，团队资料库是「资料库 / 相对路径」。 */
const fullPath = computed(() => {
  if (!props.node) return '';
  if (localPath.value) return localPath.value;
  return [props.library?.name ?? '', props.node.path.replace(/^\/+/, '')].filter(Boolean).join(' / ');
});

/** PDF / 图片 / 音视频铺满预览区，不留内边距。 */
const fills = computed(() => !editing.value && ['pdf', 'image', 'media'].includes(mode.value));

// 全屏：预览（含编辑）盖住整个窗口；Esc 退出（弹窗、菜单开着时 Esc 先关它们）
const full = ref(false);
watch(
  () => props.node,
  (n) => {
    if (!n) full.value = false;
  },
);
function onKey(e: KeyboardEvent) {
  if (e.key !== 'Escape' || !full.value || document.querySelector('.q-dialog, .q-menu')) return;
  full.value = false;
}
onMounted(() => window.addEventListener('keydown', onKey));
onBeforeUnmount(() => window.removeEventListener('keydown', onKey));

type PreviewAction = {
  key: string;
  icon: string;
  label: string;
  run: () => void;
  color?: string;
  loading?: boolean;
  disable?: boolean;
  pressed?: boolean;
};

const actions = computed<PreviewAction[]>(() => {
  const out: PreviewAction[] = [];
  if (editing.value) {
    out.push(
      {
        key: 'save',
        icon: 'save',
        label: t('library.preview.saveKey'),
        loading: saving.value,
        disable: !dirty.value,
        run: () => void save(),
      },
      { key: 'stop', icon: 'edit_off', label: t('library.preview.stopEdit'), run: () => void stopEdit() },
    );
  } else if (canEdit.value || canConvertEdit.value) {
    out.push({
      key: 'edit',
      icon: 'edit',
      label: canEdit.value ? t('library.preview.editHere') : t('library.preview.convertMd'),
      loading: !!props.converting,
      disable: loading.value || !!props.converting,
      run: onClickEdit,
    });
  }
  if (canOpenLocal.value)
    out.push({
      key: 'local',
      icon: 'open_in_new',
      label: t('library.preview.openLocal'),
      loading: opening.value,
      run: () => void openLocal(),
    });
  out.push(
    {
      key: 'download',
      icon: 'download',
      label: t('library.preview.download'),
      loading: downloading.value,
      run: () => void download(),
    },
    { key: 'copy', icon: 'content_copy', label: t('library.preview.copyPath'), run: () => void copyPath() },
    { key: 'link', icon: 'link', label: t('library.preview.copyLink'), run: () => emit('copyLink') },
    {
      key: 'fav',
      icon: props.favorite ? 'star' : 'star_border',
      color: props.favorite ? 'warning' : undefined,
      label: props.favorite ? t('library.preview.unfavorite') : t('library.preview.favorite'),
      pressed: props.favorite,
      run: () => emit('favorite'),
    },
  );
  if (mode.value === 'markdown' && !editing.value && headings.value.length)
    out.push({
      key: 'toc',
      icon: 'toc',
      label: t('library.preview.toc'),
      pressed: showToc.value,
      color: showToc.value ? 'primary' : undefined,
      run: () => (showToc.value = !showToc.value),
    });
  out.push({
    key: 'full',
    icon: full.value ? 'fullscreen_exit' : 'fullscreen',
    label: full.value ? t('library.preview.exitFull') : t('library.preview.full'),
    pressed: full.value,
    run: () => (full.value = !full.value),
  });
  return out;
});

async function copyPath() {
  try {
    await copyToClipboard(fullPath.value);
    $q.notify({ type: 'positive', message: t('library.preview.copied') });
  } catch {
    $q.notify({ type: 'negative', message: t('library.preview.copyFailed') });
  }
}

function revokeAsset() {
  if (assetUrl.value) URL.revokeObjectURL(assetUrl.value);
  assetUrl.value = '';
}

// ---------- 目录 / Office / 图片缩放 ----------

const showToc = ref(true);
const headings = computed(() => mdHeadings(content.value?.raw_content || content.value?.content_text || ''));
const mdRef = ref<{ $el?: HTMLElement } | null>(null);

/** 第 i 个标题 = 渲染结果里第 i 个 h1–h6。 */
function scrollToHeading(i: number) {
  const el = mdRef.value?.$el?.querySelectorAll('h1, h2, h3, h4, h5, h6')[i];
  el?.scrollIntoView({ behavior: 'smooth', block: 'start' });
}

const officeHtml = ref('');
const excelSheets = ref<OfficeSheet[]>([]);
const activeSheet = ref(0);
const sheetQuery = ref('');
const currentSheet = computed(() => excelSheets.value[activeSheet.value] ?? null);
const filteredSheetRows = computed(() => {
  const s = currentSheet.value;
  if (!s) return [];
  const k = sheetQuery.value.trim().toLowerCase();
  if (!k) return s.rows;
  return s.rows.filter((row) => row.cells.some((c) => c.toLowerCase().includes(k)));
});
const zoomed = ref(false);

// ---------- 可视化编辑器工具栏 + 分屏双向滚动同步 ----------
const editorRef = ref<InstanceType<typeof NoteEditor> | null>(null);
const previewPaneRef = ref<HTMLElement | null>(null);
const splitPreview = ref(true);

let detachScrollSync: (() => void) | null = null;

function teardownScrollSync() {
  detachScrollSync?.();
  detachScrollSync = null;
}

function setupScrollSync() {
  teardownScrollSync();
  if (!editing.value || !splitPreview.value || mode.value !== 'markdown') return;
  const edEl = editorRef.value?.getScrollElement() ?? null;
  const pvEl = previewPaneRef.value;
  if (!edEl || !pvEl) return;

  let activeSide: 'ed' | 'pv' | null = null;
  let releaseTimer: ReturnType<typeof setTimeout> | undefined;
  let rafId = 0;

  const getAnchors = (): Array<{ line: number; top: number }> => {
    const pvRect = pvEl.getBoundingClientRect();
    const list: Array<{ line: number; top: number }> = [];
    for (const node of Array.from(pvEl.querySelectorAll<HTMLElement>('[data-line]'))) {
      const ln = Number(node.dataset.line);
      if (!Number.isFinite(ln) || ln <= 0) continue;
      const top = node.getBoundingClientRect().top - pvRect.top + pvEl.scrollTop;
      list.push({ line: ln, top });
    }
    return list;
  };

  const lockSide = (side: 'ed' | 'pv') => {
    if (activeSide && activeSide !== side) return false;
    activeSide = side;
    if (releaseTimer) clearTimeout(releaseTimer);
    releaseTimer = setTimeout(() => {
      activeSide = null;
    }, 100);
    return true;
  };

  const onEdScroll = () => {
    if (!lockSide('ed')) return;
    if (rafId) cancelAnimationFrame(rafId);
    rafId = requestAnimationFrame(() => {
      const edMax = edEl.scrollHeight - edEl.clientHeight;
      const pvMax = pvEl.scrollHeight - pvEl.clientHeight;
      if (edMax <= 0 || pvMax <= 0) return;
      if (edEl.scrollTop <= 1) {
        pvEl.scrollTop = 0;
        return;
      }
      if (edEl.scrollTop >= edMax - 1) {
        pvEl.scrollTop = pvMax;
        return;
      }
      const topLine = editorRef.value?.getTopVisibleLine() ?? 1;
      const anchors = getAnchors();
      if (!anchors.length) {
        pvEl.scrollTop = Math.round((edEl.scrollTop / edMax) * pvMax);
        return;
      }
      let prev = { line: 1, top: 0 };
      let next: { line: number; top: number } | null = null;
      for (const a of anchors) {
        if (a.line <= topLine) prev = a;
        else {
          next = a;
          break;
        }
      }
      if (!next) {
        const totalLines = Math.max(prev.line + 1, draft.value.split('\n').length);
        const span = Math.max(1, totalLines - prev.line);
        const frac = Math.min(1, Math.max(0, (topLine - prev.line) / span));
        pvEl.scrollTop = Math.round(prev.top + frac * Math.max(0, pvMax - prev.top));
        return;
      }
      const span = Math.max(1, next.line - prev.line);
      const frac = Math.min(1, Math.max(0, (topLine - prev.line) / span));
      pvEl.scrollTop = Math.round(prev.top + frac * Math.max(0, next.top - prev.top));
    });
  };

  const onPvScroll = () => {
    if (!lockSide('pv')) return;
    if (rafId) cancelAnimationFrame(rafId);
    rafId = requestAnimationFrame(() => {
      const edMax = edEl.scrollHeight - edEl.clientHeight;
      const pvMax = pvEl.scrollHeight - pvEl.clientHeight;
      if (edMax <= 0 || pvMax <= 0) return;
      if (pvEl.scrollTop <= 1) {
        edEl.scrollTop = 0;
        return;
      }
      if (pvEl.scrollTop >= pvMax - 1) {
        edEl.scrollTop = edMax;
        return;
      }
      const curTop = pvEl.scrollTop;
      const anchors = getAnchors();
      if (!anchors.length) {
        edEl.scrollTop = Math.round((curTop / pvMax) * edMax);
        return;
      }
      let prev = { line: 1, top: 0 };
      let next: { line: number; top: number } | null = null;
      for (const a of anchors) {
        if (a.top <= curTop) prev = a;
        else {
          next = a;
          break;
        }
      }
      if (!next) {
        const totalLines = Math.max(prev.line + 1, draft.value.split('\n').length);
        const span = Math.max(1, pvMax - prev.top);
        const frac = Math.min(1, Math.max(0, (curTop - prev.top) / span));
        editorRef.value?.scrollToLine(prev.line + frac * Math.max(0, totalLines - prev.line));
        return;
      }
      const span = Math.max(1, next.top - prev.top);
      const frac = Math.min(1, Math.max(0, (curTop - prev.top) / span));
      editorRef.value?.scrollToLine(prev.line + frac * Math.max(0, next.line - prev.line));
    });
  };

  edEl.addEventListener('scroll', onEdScroll, { passive: true });
  pvEl.addEventListener('scroll', onPvScroll, { passive: true });

  detachScrollSync = () => {
    edEl.removeEventListener('scroll', onEdScroll);
    pvEl.removeEventListener('scroll', onPvScroll);
    if (releaseTimer) clearTimeout(releaseTimer);
    if (rafId) cancelAnimationFrame(rafId);
  };
}

watch(
  [editing, splitPreview, () => props.node?.doc_id],
  () => {
    teardownScrollSync();
    if (editing.value && splitPreview.value && mode.value === 'markdown') {
      void nextTick(setupScrollSync);
    }
  },
  { flush: 'post' },
);
onBeforeUnmount(teardownScrollSync);
const FORMAT_BTNS: Array<{ action: NoteFormatAction; icon?: string; text?: string }> = [
  { action: 'h1', text: 'H1' },
  { action: 'h2', text: 'H2' },
  { action: 'h3', text: 'H3' },
  { action: 'bold', icon: 'format_bold' },
  { action: 'italic', icon: 'format_italic' },
  { action: 'strike', icon: 'strikethrough_s' },
  { action: 'code', icon: 'code' },
  { action: 'codeblock', icon: 'data_object' },
  { action: 'quote', icon: 'format_quote' },
  { action: 'ul', icon: 'format_list_bulleted' },
  { action: 'ol', icon: 'format_list_numbered' },
  { action: 'task', icon: 'checklist' },
  { action: 'table', icon: 'table_chart' },
  { action: 'link', icon: 'link' },
  { action: 'hr', icon: 'horizontal_rule' },
  { action: 'undo', icon: 'undo' },
  { action: 'redo', icon: 'redo' },
];
const draftStats = computed(() => {
  const txt = draft.value;
  const chars = txt.replace(/\s/g, '').length;
  const lines = txt ? txt.split('\n').length : 0;
  return { chars, lines };
});
function onFormat(action: NoteFormatAction) {
  editorRef.value?.applyFormat(action);
}

let loadSeq = 0;
let pendingEdit = false;
async function load() {
  const node = props.node;
  const seq = ++loadSeq;
  editing.value = false;
  content.value = null;
  loadError.value = '';
  officeHtml.value = '';
  excelSheets.value = [];
  activeSheet.value = 0;
  sheetQuery.value = '';
  zoomed.value = false;
  revokeAsset();
  if (!node?.doc_id) {
    pendingEdit = false;
    return;
  }
  loading.value = true;
  try {
    const office = officeKindOf(node.name);
    if (office === 'xlsx') {
      try {
        const { blob } = await fetchDocumentAsset(node.doc_id);
        const sheets = await officeToSheets(blob);
        if (seq === loadSeq && sheets.length) {
          excelSheets.value = sheets;
          return;
        }
      } catch {
        // 往下走抽出来的文字
      }
    } else if (office) {
      // 先按原结构出；文件坏了 / 加密了就退回看抽出来的文字
      try {
        const { blob } = await fetchDocumentAsset(node.doc_id);
        const html = await officeToHtml(office, blob);
        if (seq === loadSeq && html) {
          officeHtml.value = html;
          return;
        }
      } catch {
        // 往下走抽出来的文字
      }
    }
    if (mode.value === 'pdf' || mode.value === 'image' || mode.value === 'media') {
      const { blob } = await fetchDocumentAsset(node.doc_id);
      if (seq === loadSeq) assetUrl.value = URL.createObjectURL(blob);
    } else {
      const c = await getDocumentContent(node.doc_id);
      if (seq === loadSeq) {
        content.value = c;
        baseHash.value = c.base_hash;
      }
    }
  } catch {
    if (seq === loadSeq) loadError.value = t('library.preview.loadFailed');
  } finally {
    if (seq === loadSeq) {
      loading.value = false;
      if (pendingEdit) {
        pendingEdit = false;
        if (canEdit.value) startEdit();
      }
    }
  }
}

watch(() => props.node?.doc_id, load, { immediate: true });
onBeforeUnmount(revokeAsset);
defineExpose({ reload: load, startEdit });

function startEdit() {
  if (loading.value) {
    pendingEdit = true;
    return;
  }
  if (!canEdit.value) return;
  draft.value = baseContent.value;
  editing.value = true;
}

async function stopEdit() {
  if (dirty.value) {
    const ok = await confirm({
      title: t('library.preview.leaveTitle'),
      message: t('library.preview.leaveMsg'),
      tone: 'danger',
      confirmLabel: t('library.preview.leaveOk'),
    });
    if (!ok) return;
  }
  editing.value = false;
}

function onDraft(text: string) {
  draft.value = text;
}

async function save() {
  editorRef.value?.flushPendingContent();
  if (!props.node || !dirty.value || saving.value) return;
  saving.value = true;
  try {
    const res = await updateDocumentContent(props.node.doc_id, draft.value, baseHash.value);
    baseHash.value = res.base_hash || baseHash.value;
    content.value = {
      ...(content.value as KnowledgeDocumentContent),
      raw_content: draft.value,
      base_hash: baseHash.value,
    };
    $q.notify({
      type: res.conflict ? 'warning' : 'positive',
      message: t(res.conflict ? 'library.preview.savedConflict' : 'library.preview.saved'),
    });
    emit('saved');
  } catch (e) {
    $q.notify({ type: 'negative', message: parseKratosApiError(e).message });
  } finally {
    saving.value = false;
  }
}

async function download() {
  if (!props.node) return;
  downloading.value = true;
  try {
    const { blob, filename } = await fetchDocumentAsset(props.node.doc_id);
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = filename || props.node.name;
    a.click();
    setTimeout(() => URL.revokeObjectURL(url), 30_000);
  } catch {
    $q.notify({ type: 'negative', message: t('library.preview.loadFailed') });
  } finally {
    downloading.value = false;
  }
}

async function openLocal() {
  if (!props.node) return;
  opening.value = true;
  try {
    await openDocumentLocally(props.node.doc_id);
    $q.notify({ type: 'positive', message: t('library.preview.openedLocal') });
  } catch (e) {
    const { status } = parseKratosApiError(e);
    if (status === 400) {
      $q.notify({ type: 'info', message: t('library.preview.blockedType') });
      await download();
    } else if (status === 412 || status === 501 || status === 404) {
      $q.notify({ type: 'info', message: t('library.preview.fallbackDownload') });
      await download();
    } else {
      $q.notify({ type: 'negative', message: parseKratosApiError(e).message });
    }
  } finally {
    opening.value = false;
  }
}
</script>
