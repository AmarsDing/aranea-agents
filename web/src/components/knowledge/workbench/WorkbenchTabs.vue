<template>
  <div class="kb-tabs">
    <!-- 标签页条 -->
    <div v-if="tabs.length" class="kb-tabs__bar">
      <div
        v-for="(tab, i) in tabs"
        :key="tab.docId"
        class="kb-tabs__tab"
        :class="{
          'kb-tabs__tab--active': tab.docId === activeTabId,
          'kb-tabs__tab--dirty': tab.dirty,
          'kb-tabs__tab--dragging': i === dragIndex,
          'kb-tabs__tab--drop-target': i === dropIndex && i !== dragIndex,
        }"
        role="tab"
        :tabindex="tab.docId === activeTabId ? 0 : -1"
        :aria-selected="tab.docId === activeTabId"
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
        <span class="kb-tabs__tab-title ellipsis" :title="tab.relPath">{{ tab.title }}</span>
        <span v-if="tab.dirty" class="kb-tabs__dirty-dot" />
        <q-icon
          v-if="tab.conflict"
          name="warning_amber"
          size="14px"
          class="kb-tabs__conflict"
          :title="t('knowledgePage.workbench.conflictHint')"
        />
        <q-btn flat dense round size="xs" icon="close" class="kb-tabs__close" @click.stop="onCloseClick(tab.docId)" />
      </div>

      <div class="kb-tabs__bar-spacer" />

      <!-- 活动 tab 工具 -->
      <template v-if="activeTab">
        <q-btn
          flat
          dense
          no-caps
          size="sm"
          icon="view_agenda"
          :label="chunkViewDocId === activeTab.docId ? '正文' : '分段'"
          class="kb-tabs__tool"
          @click="toggleChunkView(activeTab.docId)"
        >
          <q-tooltip>切换文档索引分段检查器（字数、向量状态、引用次数）</q-tooltip>
        </q-btn>
        <q-btn
          v-if="activeTab.editable"
          flat
          dense
          no-caps
          size="sm"
          :icon="activeTab.mode === 'edit' ? 'visibility' : 'edit'"
          :label="
            activeTab.mode === 'edit' ? t('knowledgePage.workbench.tabPreview') : t('knowledgePage.workbench.tabEdit')
          "
          class="kb-tabs__tool"
          @click="$emit('toggle-mode', activeTab.docId)"
        >
          <q-tooltip>Ctrl+E</q-tooltip>
        </q-btn>
        <q-btn
          v-if="activeTab.editable"
          flat
          dense
          no-caps
          size="sm"
          icon="save"
          :label="t('knowledgePage.workbench.save')"
          :loading="activeTab.saving"
          :disable="!activeTab.dirty"
          class="kb-tabs__tool"
          @click="onSaveClick(activeTab.docId)"
        >
          <q-tooltip>Ctrl+S</q-tooltip>
        </q-btn>
      </template>
    </div>

    <!-- 内容区 -->
    <div class="kb-tabs__body">
      <template v-if="activeTab">
        <div v-if="!activeTab.editable" class="kb-tabs__conflict-banner">
          <q-icon name="lock_outline" size="16px" />
          <span>{{ t('knowledgeWorkflow.originalReadOnly') }}</span>
        </div>
        <div v-if="activeTab.conflict" class="kb-tabs__conflict-banner">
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
        <ChunkInspectorView v-if="chunkViewDocId === activeTab.docId" :doc-id="activeTab.docId" />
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

      <!-- 空态（SP3）：标准空态 + 近期文档平铺列表 + 主 CTA -->
      <div v-else class="kb-tabs__empty">
        <q-icon name="auto_stories" size="48px" class="kb-tabs__empty-icon" />
        <div class="kb-tabs__empty-title">{{ t('knowledgePage.workbench.emptyTitle') }}</div>
        <div class="kb-tabs__empty-hint">{{ t('knowledgePage.workbench.emptyHint') }}</div>
        <div v-if="recentDocs?.length" class="kb-tabs__recent">
          <div class="kb-tabs__recent-title">{{ t('knowledgePage.workbench.emptyRecent') }}</div>
          <button
            v-for="d in recentDocs"
            :key="d.id"
            type="button"
            class="kb-tabs__recent-item"
            @click="$emit('open-doc-id', d.id)"
          >
            <q-icon name="description" size="16px" class="kb-tabs__recent-icon" />
            <span class="kb-tabs__recent-name ellipsis">{{ baseNameOf(d) }}</span>
            <span class="kb-tabs__recent-path ellipsis">{{ dirOf(d) }}</span>
          </button>
        </div>
        <p class="text-caption">{{ t('knowledgeWorkflow.importHint') }}</p>
        <q-btn
          unelevated
          no-caps
          color="primary"
          icon="upload_file"
          :label="t('knowledgeWorkflow.upload')"
          @click="$emit('upload')"
        />
        <q-btn
          flat
          no-caps
          color="primary"
          icon="add"
          class="kb-tabs__empty-cta"
          :label="t('knowledgePage.workbench.commands.new-note')"
          @click="$emit('create-note')"
        />
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
// SP2 §SP2-1 中栏：笔记标签页条 + 编辑/预览内容区（编辑器本体 SP2-4 接入 CM6）。
import { computed, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import NoteEditor from './NoteEditor.vue';
import NotePreview from './NotePreview.vue';
import ChunkInspectorView from './ChunkInspectorView.vue';
import type { WorkbenchTab } from '../../../features/knowledge/useKnowledgeWorkbench';
import type { KnowledgeDocument } from '../../../features/knowledge/types';

const props = defineProps<{
  tabs: WorkbenchTab[];
  activeTabId: string;
  /** wikilink 补全/存在性判定候选（当前库文档 relPath） */
  candidates: string[];
  /** 空态近期文档列表（SP3） */
  recentDocs?: KnowledgeDocument[];
  /** P2-5：`[[target#` 标题补全数据源 */
  getHeadings?: (target: string) => string[];
  /** B4 #8：空查询 [[ 补全的最近引用名次（归一化名 → 名次，0=最近） */
  linkRecencyRank?: ReadonlyMap<string, number>;
}>();

const emit = defineEmits<{
  upload: [];
  activate: [docId: string];
  close: [docId: string];
  save: [docId: string];
  reload: [docId: string];
  'toggle-mode': [docId: string];
  'update-content': [docId: string, content: string];
  'open-doc': [target: string, heading?: string];
  'create-doc': [target: string];
  'open-doc-id': [docId: string];
  reorder: [from: number, to: number];
  /** B4 #8：wikilink 补全落链（原始候选 relPath，供上报 recency） */
  'pick-link': [target: string];
  /** V3：空态主 CTA「新建笔记」（父级弹新建对话框） */
  'create-note': [];
}>();

const { t } = useI18n();

const activeTab = computed(() => props.tabs.find((x) => x.docId === props.activeTabId) ?? null);
const chunkViewDocId = ref<string | null>(null);
function toggleChunkView(docId: string) {
  chunkViewDocId.value = chunkViewDocId.value === docId ? null : docId;
}

/** 空态近期文档：取 relPath 末段名。 */
function baseNameOf(d: KnowledgeDocument): string {
  const rel = d.rel_path || d.source;
  const i = rel.lastIndexOf('/');
  return i >= 0 ? rel.slice(i + 1) : rel;
}

/** 空态近期文档：所在目录（根目录为空串）。 */
function dirOf(d: KnowledgeDocument): string {
  const rel = d.rel_path || d.source;
  const i = rel.lastIndexOf('/');
  return i >= 0 ? rel.slice(0, i) : '';
}

// ---------- 标签页拖拽重排（P1-4，原生 HTML5 DnD，零依赖） ----------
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

/** 右栏大纲跳转透传（SP2-5）：编辑/预览两模式各自实现 scrollToOffset。 */
const editorRef = ref<InstanceType<typeof NoteEditor> | null>(null);
const previewRef = ref<InstanceType<typeof NotePreview> | null>(null);

function scrollToOffset(offset: number) {
  if (activeTab.value?.mode === 'preview') previewRef.value?.scrollToOffset(offset);
  else editorRef.value?.scrollToOffset(offset);
}

/** G-17 引用锚定：按 offset 精确块级定位 + 闪烁（preview/editor 各自实现，均含 flash）。 */
function scrollToOffsetExact(offset: number) {
  if (activeTab.value?.mode === 'preview') previewRef.value?.scrollToOffsetExact(offset);
  else editorRef.value?.scrollToOffsetExact(offset);
}

/** 二轮复核 F9：被动定位——锚点失效兜底只滚到文档头，编辑态 tab 不得被抢焦点/
 *  落 caret（preview 模式 scrollToOffset 本就无焦点副作用，契约已对齐）。 */
function scrollToOffsetPassive(offset: number) {
  if (activeTab.value?.mode === 'preview') previewRef.value?.scrollToOffset(offset);
  else editorRef.value?.scrollToOffsetPassive(offset);
}

/** C6：保存前 flush 编辑器挂起的防抖写回（工具栏/命令面板保存路径不走编辑器内 Mod-s）；
 *  预览模式无写回（NotePreview.flushPendingContent 为 no-op 契约对齐）。 */
function flushPendingContent() {
  if (activeTab.value?.mode === 'preview') previewRef.value?.flushPendingContent();
  else editorRef.value?.flushPendingContent();
}

function onCloseClick(docId: string) {
  flushPendingContent();
  emit('close', docId);
}

/** 工具栏保存按钮：先 flush 再上报 save，保证父级 tab.content 为最新。 */
function onSaveClick(docId: string) {
  flushPendingContent();
  emit('save', docId);
}

defineExpose({ scrollToOffset, scrollToOffsetPassive, scrollToOffsetExact, flushPendingContent });
</script>

<style lang="sass" scoped>
.kb-tabs
  display: flex
  flex-direction: column
  min-height: 0
  height: 100%
  // SP3：编辑区扁平纯净——纯色底 + 发丝边框，零玻璃零模糊
  background: var(--kb-bg-deep)
  border: 1px solid var(--kb-line-hairline)
  border-radius: 8px

  &__bar
    display: flex
    align-items: center
    gap: calc(var(--nt-space-1) / 2)
    padding: var(--nt-space-1) var(--nt-space-2)
    border-bottom: 1px solid var(--kb-glass-border)
    overflow-x: auto
    flex: none

    &::-webkit-scrollbar
      height: 4px

  &__bar-spacer
    flex: 1

  &__tab
    display: flex
    align-items: center
    gap: var(--nt-space-2)
    max-width: 200px
    padding: var(--nt-space-1) var(--nt-space-2) var(--nt-space-1) var(--nt-space-3)
    border-radius: var(--nt-radius-m)
    color: var(--kb-text-dim)
    font-size: var(--nt-fs-body)
    cursor: pointer
    user-select: none
    flex: none
    transition: background 0.15s ease, color 0.15s ease

    &:hover
      background: var(--kb-glass-highlight)

    &--active
      background: color-mix(in srgb, var(--color-accent) 12%, transparent)
      color: var(--kb-text-primary)
      box-shadow: inset 0 -2px 0 var(--kb-accent-cyan)

    &--dragging
      opacity: 0.45

    &--drop-target
      box-shadow: inset 2px 0 0 var(--kb-accent-cyan)

  &__tab-title
    min-width: 0

  &__dirty-dot
    flex: none
    width: 6px
    height: 6px
    border-radius: 50%
    background: var(--kb-accent-cyan)

  &__conflict
    flex: none
    color: var(--kb-warn)

  &__close
    flex: none
    opacity: 0
    transition: opacity 0.15s ease
    color: var(--kb-text-dim)

  &__tab:hover &__close,
  &__tab--active &__close
    opacity: 1

  &__tool
    color: var(--kb-text-dim)
    flex: none

    &:hover
      color: var(--kb-accent-cyan)

  &__body
    flex: 1
    min-height: 0
    display: flex
    flex-direction: column

  &__conflict-banner
    display: flex
    align-items: center
    gap: var(--nt-space-2)
    padding: var(--nt-space-2) var(--nt-space-4)
    font-size: var(--nt-fs-caption)
    color: var(--kb-warn)
    background: color-mix(in srgb, var(--color-warning) 8%, transparent)
    border-bottom: 1px solid color-mix(in srgb, var(--color-warning) 20%, transparent)
    flex: none

  &__empty
    flex: 1
    display: flex
    flex-direction: column
    align-items: center
    justify-content: center
    gap: var(--nt-space-2)
    color: var(--kb-text-dim)

  &__empty-icon
    color: var(--kb-accent-cyan)
    opacity: 0.6

  &__empty-title
    font-size: var(--nt-fs-title)
    color: var(--kb-text-primary)

  &__empty-hint
    font-size: var(--nt-fs-caption)

  &__empty-cta
    margin-top: var(--nt-space-3)

  &__recent
    display: flex
    flex-direction: column
    gap: calc(var(--nt-space-1) / 2)
    width: min(320px, 80%)
    margin-top: var(--nt-space-3)

  &__recent-title
    font-size: var(--nt-fs-micro)
    letter-spacing: 0.06em
    text-transform: uppercase
    color: var(--kb-text-faint)
    padding: 0 var(--nt-space-2) var(--nt-space-1)

  &__recent-item
    display: flex
    align-items: center
    gap: var(--nt-space-2)
    padding: var(--nt-space-1) var(--nt-space-2)
    border: 0
    border-radius: 8px
    background: transparent
    color: var(--kb-text-primary)
    font-size: var(--nt-fs-panel)
    text-align: left
    cursor: pointer
    transition: background 0.15s ease

    &:hover
      background: var(--kb-bg-hover)

  &__recent-icon
    flex: none
    color: var(--kb-text-dim)

  &__recent-name
    flex: 1
    min-width: 0

  &__recent-path
    flex: none
    max-width: 40%
    font-size: var(--nt-fs-micro)
    color: var(--kb-text-faint)
</style>
