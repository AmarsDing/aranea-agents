<template>
  <div class="kbv-panel kb-tabs">
    <!-- 标签条：第一个固定是「文档列表」，后面是打开的文档 -->
    <div class="kb-tabs__bar" role="tablist">
      <div
        class="kb-tabs__tab kb-tabs__tab--pin"
        :class="{ 'kb-tabs__tab--active': showList }"
        role="tab"
        :tabindex="showList ? 0 : -1"
        :aria-selected="showList"
        data-test="tab-list"
        @click="$emit('activate-list')"
        @keydown.enter.self.prevent="$emit('activate-list')"
        @keydown.space.self.prevent="$emit('activate-list')"
      >
        <q-icon name="table_rows" size="14px" />
        <span class="kb-tabs__tab-title">{{ t('kbView.docs.listTab') }}</span>
      </div>
      <div
        v-for="(tab, i) in tabs"
        :key="tab.docId"
        class="kb-tabs__tab"
        :class="{
          'kb-tabs__tab--active': !showList && tab.docId === activeTabId,
          'kb-tabs__tab--dirty': tab.dirty,
          'kb-tabs__tab--dragging': i === dragIndex,
          'kb-tabs__tab--drop-target': i === dropIndex && i !== dragIndex,
        }"
        role="tab"
        :tabindex="!showList && tab.docId === activeTabId ? 0 : -1"
        :aria-selected="!showList && tab.docId === activeTabId"
        draggable="true"
        @click="$emit('activate', tab.docId)"
        @keydown.enter.self.prevent="$emit('activate', tab.docId)"
        @keydown.space.self.prevent="$emit('activate', tab.docId)"
        @mousedown.middle.prevent="onCloseClick(tab.docId)"
        @dragstart="onDragStart(i, $event)"
        @dragover.prevent="onDragOver(i)"
        @drop.prevent="onDrop(i)"
        @dragend="onDragEnd"
      >
        <q-icon name="description" size="14px" />
        <span class="kb-tabs__tab-title ellipsis" :title="tab.relPath">{{ tab.title }}</span>
        <span v-if="tab.dirty" class="kb-tabs__dirty-dot" />
        <q-icon
          v-if="tab.conflict"
          name="warning_amber"
          size="14px"
          class="kb-tabs__conflict"
          :title="t('knowledgePage.workbench.conflictHint')"
        />
        <q-btn
          flat
          dense
          round
          size="xs"
          icon="close"
          class="kb-tabs__close"
          :aria-label="t('kbView.docs.closeTab')"
          @click.stop="onCloseClick(tab.docId)"
        />
      </div>
    </div>

    <div class="kb-tabs__body">
      <!-- 文档列表（父组件经插槽放 DocTable） -->
      <div v-show="showList" class="kb-tabs__list">
        <slot name="list" />
      </div>

      <template v-if="!showList && activeTab">
        <!-- 文档头：名字、路径、阅读 / 编辑 / 分段、保存 -->
        <div class="kb-tabs__head">
          <q-icon name="description" size="16px" class="kb-tabs__head-icon" />
          <h3 class="kb-tabs__head-title ellipsis">{{ activeTab.title }}</h3>
          <span class="kb-tabs__head-path kbv-num ellipsis">{{ dirOfPath(activeTab.relPath) }}</span>
          <div class="kbv-seg" role="tablist" :aria-label="t('kbView.docs.modeAria')">
            <button
              type="button"
              role="tab"
              :aria-selected="docMode === 'read'"
              :class="{ 'kbv-seg__on': docMode === 'read' }"
              data-test="doc-mode-read"
              @click="setDocMode('read')"
            >
              <q-icon name="visibility" size="14px" />{{ t('kbView.docs.modeRead') }}
            </button>
            <button
              v-if="activeTab.editable"
              type="button"
              role="tab"
              :aria-selected="docMode === 'edit'"
              :class="{ 'kbv-seg__on': docMode === 'edit' }"
              data-test="doc-mode-edit"
              @click="setDocMode('edit')"
            >
              <q-icon name="edit" size="14px" />{{ t('kbView.docs.modeEdit') }}
              <q-tooltip>Ctrl+E</q-tooltip>
            </button>
            <button
              type="button"
              role="tab"
              :aria-selected="docMode === 'chunk'"
              :class="{ 'kbv-seg__on': docMode === 'chunk' }"
              data-test="doc-mode-chunk"
              @click="setDocMode('chunk')"
            >
              <q-icon name="view_agenda" size="14px" />{{ t('kbView.docs.modeChunk') }}
            </button>
          </div>
          <q-btn
            v-if="activeTab.editable"
            flat
            dense
            round
            size="sm"
            icon="save"
            :loading="activeTab.saving"
            :disable="!activeTab.dirty"
            :aria-label="t('knowledgePage.workbench.save')"
            @click="onSaveClick(activeTab.docId)"
          >
            <q-tooltip>{{ t('knowledgePage.workbench.save') }} · Ctrl+S</q-tooltip>
          </q-btn>
          <q-btn
            flat
            dense
            round
            size="sm"
            icon="layers"
            :aria-label="t('kbView.docs.ctx.locate')"
            @click="$emit('locate', activeTab.docId)"
          >
            <q-tooltip>{{ t('kbView.docs.ctx.locate') }}</q-tooltip>
          </q-btn>
        </div>

        <div v-if="!activeTab.editable" class="kb-tabs__conflict-banner">
          <q-icon name="lock_outline" size="16px" />
          <span>{{ t('knowledgeWorkflow.originalReadOnly') }}</span>
        </div>
        <div v-if="activeTab.conflict" class="kb-tabs__conflict-banner" role="alert">
          <q-icon name="warning_amber" size="16px" />
          <span>{{ t('knowledgePage.workbench.conflictHint') }}</span>
          <q-btn
            flat
            dense
            no-caps
            :label="t('knowledgeWorkflow.reloadStored')"
            :disable="activeTab.saving"
            @click="$emit('reload', activeTab.docId)"
          />
        </div>

        <!-- 分段对照：左原文、右每一段入库的内容 -->
        <div v-if="docMode === 'chunk'" class="kb-tabs__split">
          <NotePreview
            ref="previewRef"
            :key="`${activeTab.docId}:chunk`"
            class="kb-tabs__split-src"
            :content="activeTab.content"
            :candidates="candidates"
            @open-doc="(target: string, heading?: string) => $emit('open-doc', target, heading)"
            @create-doc="(target: string) => $emit('create-doc', target)"
          />
          <ChunkInspectorView class="kb-tabs__split-chunks" :doc-id="activeTab.docId" />
        </div>
        <NoteEditor
          v-else-if="activeTab.mode === 'edit'"
          ref="editorRef"
          :key="`${activeTab.docId}:edit`"
          :content="activeTab.content"
          :document-id="activeTab.docId"
          :candidates="candidates"
          :get-headings="getHeadings"
          :link-recency-rank="linkRecencyRank"
          @update-content="(c: string, id?: string) => $emit('update-content', id || activeTab!.docId, c)"
          @save="$emit('save', activeTab!.docId)"
          @open-doc="(target: string, heading?: string) => $emit('open-doc', target, heading)"
          @create-doc="(target: string) => $emit('create-doc', target)"
          @pick-link="(target: string) => $emit('pick-link', target)"
        />
        <NotePreview
          v-else
          ref="previewRef"
          :key="`${activeTab.docId}:preview`"
          :content="activeTab.content"
          :candidates="candidates"
          @open-doc="(target: string, heading?: string) => $emit('open-doc', target, heading)"
          @create-doc="(target: string) => $emit('create-doc', target)"
        />
      </template>
    </div>
  </div>
</template>

<script setup lang="ts">
// 文档视图中栏（2026-12-08 界面重设计）：标签条 + 文档列表 / 文档内容。
// 「文档列表」是固定的第一个标签，所以这一栏永远有内容，不再有空态。
// 文档头的三个模式：阅读 / 编辑对应状态机里的 preview / edit；分段是本组件的局部状态，和原文左右并排。
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import NoteEditor from './NoteEditor.vue';
import NotePreview from './NotePreview.vue';
import ChunkInspectorView from './ChunkInspectorView.vue';
import type { WorkbenchTab } from '../../../features/knowledge/useKnowledgeWorkbench';

const props = defineProps<{
  tabs: WorkbenchTab[];
  activeTabId: string;
  /** 当前显示的是文档列表（而不是某个文档标签）。 */
  listActive: boolean;
  /** wikilink 补全 / 存在性判定候选（当前库文档 relPath） */
  candidates: string[];
  /** `[[target#` 标题补全数据源 */
  getHeadings?: (target: string) => string[];
  /** 空查询 [[ 补全的最近引用名次（归一化名 → 名次，0 = 最近） */
  linkRecencyRank?: ReadonlyMap<string, number>;
}>();

const emit = defineEmits<{
  activate: [docId: string];
  'activate-list': [];
  close: [docId: string];
  save: [docId: string];
  reload: [docId: string];
  'toggle-mode': [docId: string];
  'update-content': [docId: string, content: string];
  'open-doc': [target: string, heading?: string];
  'create-doc': [target: string];
  reorder: [from: number, to: number];
  /** wikilink 补全落链（原始候选 relPath，供上报 recency） */
  'pick-link': [target: string];
  /** 在图谱里定位当前文档 */
  locate: [docId: string];
}>();

const { t } = useI18n();

const activeTab = computed(() => props.tabs.find((x) => x.docId === props.activeTabId) ?? null);
/** 没有打开的文档时一定显示列表。 */
const showList = computed(() => props.listActive || !activeTab.value);

function dirOfPath(rel: string): string {
  const i = rel.lastIndexOf('/');
  return i >= 0 ? rel.slice(0, i) : '';
}

// ---------- 阅读 / 编辑 / 分段 ----------
const chunkViewDocId = ref<string | null>(null);
type DocMode = 'read' | 'edit' | 'chunk';
const docMode = computed<DocMode>(() => {
  const tab = activeTab.value;
  if (!tab) return 'read';
  if (chunkViewDocId.value === tab.docId) return 'chunk';
  return tab.mode === 'edit' ? 'edit' : 'read';
});

function setDocMode(mode: DocMode) {
  const tab = activeTab.value;
  if (!tab || mode === docMode.value) return;
  if (mode === 'chunk') {
    flushPendingContent();
    chunkViewDocId.value = tab.docId;
    return;
  }
  chunkViewDocId.value = null;
  const want = mode === 'edit' ? 'edit' : 'preview';
  if (tab.mode !== want) emit('toggle-mode', tab.docId);
}

// Ctrl+E 等外部切换模式时退出分段对照，不然看起来没反应。
watch(
  () => activeTab.value?.mode,
  (mode, prev) => {
    if (prev && mode !== prev) chunkViewDocId.value = null;
  },
);

/** 打开某篇文档的分段对照（文档表右键「检查分段」）。 */
function showChunks(docId: string) {
  chunkViewDocId.value = docId;
}

// ---------- 标签页拖拽重排（原生 HTML5 DnD，零依赖） ----------
const dragIndex = ref(-1);
const dropIndex = ref(-1);

function onDragStart(i: number, e: DragEvent) {
  dragIndex.value = i;
  e.dataTransfer?.setData('text/plain', String(i)); // Firefox 要求 setData 才触发拖拽
  if (e.dataTransfer) e.dataTransfer.effectAllowed = 'move';
}

function onDragOver(i: number) {
  dropIndex.value = i;
}

function onDrop(i: number) {
  const from = dragIndex.value;
  onDragEnd();
  if (from >= 0 && from !== i) emit('reorder', from, i);
}

function onDragEnd() {
  dragIndex.value = -1;
  dropIndex.value = -1;
}

/** 右栏大纲跳转透传：编辑 / 预览两模式各自实现 scrollToOffset。 */
const editorRef = ref<InstanceType<typeof NoteEditor> | null>(null);
const previewRef = ref<InstanceType<typeof NotePreview> | null>(null);

/** 当前内容区是不是预览组件在渲染（阅读和分段对照都是）。 */
function usingPreview(): boolean {
  return docMode.value !== 'edit';
}

function scrollToOffset(offset: number) {
  if (usingPreview()) previewRef.value?.scrollToOffset(offset);
  else editorRef.value?.scrollToOffset(offset);
}

/** 引用锚定：按 offset 精确块级定位 + 闪烁。 */
function scrollToOffsetExact(offset: number) {
  if (usingPreview()) previewRef.value?.scrollToOffsetExact(offset);
  else editorRef.value?.scrollToOffsetExact(offset);
}

/** 被动定位——锚点失效兜底只滚到文档头，编辑态不抢焦点。 */
function scrollToOffsetPassive(offset: number) {
  if (usingPreview()) previewRef.value?.scrollToOffset(offset);
  else editorRef.value?.scrollToOffsetPassive(offset);
}

/** 保存前 flush 编辑器挂起的防抖写回；预览模式无写回。 */
function flushPendingContent() {
  if (usingPreview()) previewRef.value?.flushPendingContent();
  else editorRef.value?.flushPendingContent();
}

function onCloseClick(docId: string) {
  flushPendingContent();
  if (chunkViewDocId.value === docId) chunkViewDocId.value = null;
  emit('close', docId);
}

/** 保存按钮：先 flush 再上报 save，保证父级 tab.content 为最新。 */
function onSaveClick(docId: string) {
  flushPendingContent();
  emit('save', docId);
}

defineExpose({ scrollToOffset, scrollToOffsetPassive, scrollToOffsetExact, flushPendingContent, showChunks });
</script>

<style lang="sass" scoped>
.kb-tabs
  display: flex
  flex-direction: column
  min-height: 0
  height: 100%

  &__bar
    display: flex
    align-items: center
    gap: calc(var(--nt-space-1) / 2)
    height: 36px
    padding: 0 var(--nt-space-2)
    border-bottom: 1px solid var(--nt-border-0)
    overflow-x: auto
    flex: none

    &::-webkit-scrollbar
      height: 4px

  &__tab
    display: flex
    align-items: center
    gap: var(--nt-space-1)
    height: 28px
    max-width: 220px
    padding: 0 var(--nt-space-1) 0 var(--nt-space-2)
    border: 1px solid transparent
    border-radius: var(--nt-radius-s)
    color: var(--nt-text-2)
    font-size: var(--nt-fs-caption)
    cursor: pointer
    user-select: none
    flex: none
    transition: background-color var(--nt-transition), color var(--nt-transition)

    &:hover
      background: var(--nt-tile-hover)
      color: var(--nt-text-0)

    &--pin
      padding-right: var(--nt-space-2)

    &--active
      background: var(--nt-tab-active-bg)
      border-color: var(--nt-tab-active-border)
      color: var(--nt-text-0)

    &--dragging
      opacity: 0.45

    &--drop-target
      box-shadow: inset 2px 0 0 var(--nt-accent)

  &__tab-title
    min-width: 0

  &__dirty-dot
    flex: none
    width: 6px
    height: 6px
    border-radius: 50%
    background: var(--nt-accent)

  &__conflict
    flex: none
    color: var(--nt-warn)

  &__close
    flex: none
    color: var(--nt-text-3)

  &__body
    flex: 1
    min-height: 0
    display: flex
    flex-direction: column

  &__list
    flex: 1
    min-height: 0
    display: flex
    flex-direction: column

  &__head
    display: flex
    align-items: center
    gap: var(--nt-space-2)
    height: 40px
    padding: 0 var(--nt-space-2) 0 var(--nt-space-3)
    border-bottom: 1px solid var(--nt-border-0)
    flex: none

  &__head-icon
    flex: none
    color: var(--nt-text-3)

  &__head-title
    flex: 0 1 auto
    max-width: 56%
    margin: 0
    color: var(--nt-text-0)
    font-size: var(--nt-fs-panel)
    font-weight: 600
    line-height: 1.35

  &__head-path
    flex: 1 1 0
    min-width: 0
    color: var(--nt-text-3)
    font-size: var(--nt-fs-micro)

  &__conflict-banner
    display: flex
    align-items: center
    gap: var(--nt-space-2)
    padding: var(--nt-space-2) var(--nt-space-4)
    font-size: var(--nt-fs-caption)
    color: var(--nt-warn)
    background: color-mix(in srgb, var(--nt-warn) 8%, transparent)
    border-bottom: 1px solid color-mix(in srgb, var(--nt-warn) 20%, transparent)
    flex: none

  &__split
    flex: 1
    min-height: 0
    display: grid
    grid-template-columns: minmax(0, 1fr) minmax(280px, 36%)

  &__split-src
    min-width: 0
    min-height: 0
    border-right: 1px solid var(--nt-border-0)

  &__split-chunks
    min-width: 0
    min-height: 0
    overflow: auto

@media (max-width: 900px)
  .kb-tabs__split
    grid-template-columns: minmax(0, 1fr)

  .kb-tabs__split-src
    display: none

  .kb-tabs__head-path
    display: none
</style>
