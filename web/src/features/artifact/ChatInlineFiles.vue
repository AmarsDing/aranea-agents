<!-- Container: inline file cards & image thumbnails in chat for both user-provided materials and AI-produced deliverables. -->
<template>
  <div v-if="files.length" class="chat-inline-files" :class="`chat-inline-files--${variant}`">
    <div v-if="title" class="chat-inline-files__head">
      <q-icon :name="variant === 'output' ? 'auto_awesome' : 'attach_file'" size="13px" aria-hidden="true" />
      <span>{{ title }}</span>
      <span class="chat-inline-files__count text-mono">{{ files.length }}</span>
    </div>

    <!-- 图片类资料：直接呈现缩略图，点击进入放大与涂鸦标注面板 -->
    <div v-if="imageFiles.length" class="chat-inline-files__gallery">
      <div v-for="file in imageFiles" :key="file.id" class="chat-img-card">
        <button
          :ref="(el) => bindThumb(el, file)"
          type="button"
          class="chat-img-card__thumb-btn"
          :data-thumb-id="file.id"
          :aria-label="`${t('chat.imageAnnotate.openHint', '点击放大并标注')}: ${file.name}`"
          @click.stop="onPreview(file)"
        >
          <img v-if="thumbOf(file)" :src="thumbOf(file)" :alt="file.name" class="chat-img-card__img" loading="lazy" />
          <span v-else class="chat-img-card__fallback">
            <q-icon name="image" size="22px" aria-hidden="true" />
          </span>
          <span class="chat-img-card__zoom-pill" aria-hidden="true">
            <q-icon name="zoom_in" size="14px" />
          </span>
          <q-tooltip>{{ file.name }} · {{ t('chat.imageAnnotate.openHint', '点击放大并标注') }}</q-tooltip>
        </button>
        <div class="chat-img-card__bar">
          <span class="chat-img-card__name ellipsis" :title="file.name">{{ file.name }}</span>
          <q-btn
            flat
            dense
            round
            class="chat-file-card__btn"
            :loading="downloadingIds.has(file.id)"
            :disable="downloadingIds.has(file.id)"
            :aria-label="t('artifact.preview.download')"
            @click.stop="onDownload(file.id)"
          >
            <q-icon name="download" size="13px" aria-hidden="true" />
            <q-tooltip>{{ t('artifact.preview.download') }}</q-tooltip>
          </q-btn>
        </div>
      </div>
    </div>

    <!-- 文档/其他非图片资料：紧凑卡片，支持预览与下载 -->
    <div v-if="docFiles.length" class="chat-inline-files__list">
      <div v-for="file in docFiles" :key="file.id" class="chat-file-card">
        <button
          type="button"
          class="chat-file-card__main"
          :aria-label="`${t('cc.files.open')}: ${file.name}`"
          @click.stop="onPreview(file)"
        >
          <span class="chat-file-card__ico">
            <q-icon :name="iconOf(file.mimeType, file.name)" size="16px" aria-hidden="true" />
          </span>
          <span class="chat-file-card__info">
            <span class="chat-file-card__name ellipsis" :title="file.name">{{ file.name }}</span>
            <span v-if="file.size" class="chat-file-card__meta text-mono">{{ formatAttachmentBytes(file.size) }}</span>
          </span>
        </button>
        <div class="chat-file-card__acts">
          <q-btn
            flat
            dense
            round
            class="chat-file-card__btn"
            :aria-label="t('cc.files.open')"
            @click.stop="onPreview(file)"
          >
            <q-icon name="visibility" size="14px" aria-hidden="true" />
            <q-tooltip>{{ t('cc.files.open') }}</q-tooltip>
          </q-btn>
          <q-btn
            flat
            dense
            round
            class="chat-file-card__btn"
            :loading="downloadingIds.has(file.id)"
            :disable="downloadingIds.has(file.id)"
            :aria-label="t('artifact.preview.download')"
            @click.stop="onDownload(file.id)"
          >
            <q-icon name="download" size="14px" aria-hidden="true" />
            <q-tooltip>{{ t('artifact.preview.download') }}</q-tooltip>
          </q-btn>
        </div>
      </div>
    </div>

    <ChatImageAnnotatorDialog
      :open="Boolean(annotatingRef)"
      :src="annotatingRef ? thumbOf(annotatingRef) : ''"
      :artifact-id="annotatingRef?.id || ''"
      :title="annotatingRef?.name || 'image.png'"
      @update:open="(v: boolean) => !v && (annotatingRef = null)"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref, type ComponentPublicInstance } from 'vue';
import { useI18n } from 'vue-i18n';
import { useQuasar } from 'quasar';
import { useArtifactStore } from '../../stores/artifact';
import ChatImageAnnotatorDialog from '../../components/chat/ChatImageAnnotatorDialog.vue';
import { formatAttachmentBytes } from '../chat/messageAttachments';
import { isImageFileRef } from '../chat/imageAnnotator';
import type { InlineFileRef } from '../chat/taskFileRefs';

const props = defineProps<{
  files: InlineFileRef[];
  variant: 'input' | 'output';
  title?: string;
}>();

const { t } = (() => {
  try {
    return useI18n();
  } catch {
    return { t: (key: string, fallback?: string) => fallback ?? key };
  }
})();

const $q = (() => {
  try {
    return useQuasar();
  } catch {
    return null;
  }
})();

const store = (() => {
  try {
    return useArtifactStore();
  } catch {
    return null;
  }
})();

const downloadingIds = reactive(new Set<string>());
const annotatingRef = ref<InlineFileRef | null>(null);
const loadedThumbs = reactive(new Map<string, string>());
const loadingThumbs = new Set<string>();

const imageFiles = computed(() =>
  props.files.filter((file) => isImageFileRef({ name: file.name, mimeType: file.mimeType })),
);
const docFiles = computed(() =>
  props.files.filter((file) => !isImageFileRef({ name: file.name, mimeType: file.mimeType })),
);

function thumbOf(file: InlineFileRef): string {
  return file.previewUrl || loadedThumbs.get(file.id) || '';
}

// C3（2026-12-08）：预览接口返回的是整张原图的 base64（实测单张可达数 MB）。
// 以前组件一挂载就把所有图片全拉回来，打开一段对话就有数 MB 流量；
// 现在只在缩略图进入视口（含 200px 预读边距）时才取。
const THUMB_ROOT_MARGIN = '200px 0px';
const thumbEls = new Map<string, Element>();
let thumbObserver: IntersectionObserver | null = null;

function needsThumb(file: InlineFileRef): boolean {
  return Boolean(
    store &&
    file.id &&
    !file.id.startsWith('pending-') &&
    !file.previewUrl &&
    !loadedThumbs.has(file.id) &&
    !loadingThumbs.has(file.id),
  );
}

function loadThumb(file: InlineFileRef) {
  if (!store || !needsThumb(file)) return;
  loadingThumbs.add(file.id);
  void store
    .loadPreview(file.id)
    .then((res) => {
      if (res?.data_base64) {
        const mime = res.meta?.mime_type || file.mimeType || 'image/png';
        loadedThumbs.set(file.id, `data:${mime};base64,${res.data_base64}`);
      }
    })
    .catch(() => undefined)
    .finally(() => {
      loadingThumbs.delete(file.id);
    });
}

function ensureThumbObserver(): IntersectionObserver | null {
  if (thumbObserver) return thumbObserver;
  if (typeof IntersectionObserver === 'undefined') return null;
  thumbObserver = new IntersectionObserver(
    (entries) => {
      for (const entry of entries) {
        if (!entry.isIntersecting) continue;
        const id = (entry.target as HTMLElement).dataset.thumbId ?? '';
        thumbObserver?.unobserve(entry.target);
        thumbEls.delete(id);
        const file = imageFiles.value.find((item) => item.id === id);
        if (file) loadThumb(file);
      }
    },
    { rootMargin: THUMB_ROOT_MARGIN },
  );
  return thumbObserver;
}

function bindThumb(el: Element | ComponentPublicInstance | null, file: InlineFileRef) {
  const prev = thumbEls.get(file.id);
  if (!(el instanceof Element)) {
    if (prev) thumbObserver?.unobserve(prev);
    thumbEls.delete(file.id);
    return;
  }
  if (prev === el || !needsThumb(file)) return;
  const observer = ensureThumbObserver();
  if (!observer) {
    // 不支持 IntersectionObserver 的环境退回直接加载。
    loadThumb(file);
    return;
  }
  if (prev) observer.unobserve(prev);
  thumbEls.set(file.id, el);
  observer.observe(el);
}

onBeforeUnmount(() => {
  thumbObserver?.disconnect();
  thumbObserver = null;
  thumbEls.clear();
});

function iconOf(mime?: string, name?: string): string {
  const m = (mime || '').toLowerCase();
  const ext = (name || '').split('.').pop()?.toLowerCase() ?? '';
  if (m.startsWith('image/') || ['png', 'jpg', 'jpeg', 'gif', 'webp', 'svg'].includes(ext)) return 'image';
  if (m.startsWith('audio/') || ['mp3', 'wav', 'm4a', 'ogg'].includes(ext)) return 'audiotrack';
  if (m.startsWith('video/') || ['mp4', 'webm', 'mov'].includes(ext)) return 'movie';
  if (m === 'application/pdf' || ext === 'pdf') return 'picture_as_pdf';
  if (['xls', 'xlsx', 'csv'].includes(ext)) return 'table_chart';
  if (['ppt', 'pptx'].includes(ext)) return 'slideshow';
  if (['zip', 'tar', 'gz', '7z', 'rar'].includes(ext)) return 'folder_zip';
  if (
    m.startsWith('text/') ||
    m.includes('json') ||
    m.includes('xml') ||
    ['md', 'txt', 'json', 'yaml', 'yml', 'ts', 'js', 'py', 'go', 'html', 'css', 'sql'].includes(ext)
  ) {
    return 'article';
  }
  return 'description';
}

function onPreview(file: InlineFileRef) {
  if (isImageFileRef({ name: file.name, mimeType: file.mimeType })) {
    annotatingRef.value = file;
    return;
  }
  store?.openArtifactPreview(file.id);
}

async function onDownload(id: string) {
  if (!store || downloadingIds.has(id)) return;
  downloadingIds.add(id);
  try {
    await store.download({ id });
  } catch {
    $q?.notify({ type: 'negative', message: t('uiSystem.operations.downloadFailed') });
  } finally {
    downloadingIds.delete(id);
  }
}
</script>

<style scoped lang="sass">
.chat-inline-files
  display: flex
  flex-direction: column
  gap: 6px

.chat-inline-files--input
  align-items: flex-end
  max-width: 85%
  margin-top: 4px

  .chat-inline-files__list,
  .chat-inline-files__gallery
    justify-content: flex-end

.chat-inline-files--output
  margin: var(--nt-space-2) 0 var(--nt-space-1)

.chat-inline-files__head
  display: inline-flex
  align-items: center
  gap: 5px
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)
  font-weight: 500

.chat-inline-files__count
  padding: 0 5px
  border-radius: var(--nt-radius-pill)
  background: var(--nt-tile-bg)
  border: 1px solid var(--nt-border-0)
  color: var(--nt-text-2)
  font-size: 11px

.chat-inline-files__gallery
  display: flex
  flex-wrap: wrap
  gap: 8px

.chat-img-card
  display: flex
  flex-direction: column
  width: 176px
  border-radius: var(--nt-radius-m)
  border: 1px solid var(--nt-border-1)
  background: var(--nt-tile-bg)
  overflow: hidden
  transition: border-color var(--nt-transition), box-shadow var(--nt-transition)

  &:hover
    border-color: var(--nt-accent-border)
    box-shadow: var(--nt-glow-soft)

    .chat-img-card__zoom-pill
      opacity: 1

.chat-img-card__thumb-btn
  position: relative
  display: grid
  place-items: center
  width: 100%
  height: 112px
  padding: 0
  border: 0
  background: var(--nt-bg-2)
  cursor: zoom-in
  overflow: hidden

.chat-img-card__img
  width: 100%
  height: 100%
  object-fit: cover
  display: block

.chat-img-card__fallback
  display: grid
  place-items: center
  color: var(--nt-text-3)

.chat-img-card__zoom-pill
  position: absolute
  right: 6px
  bottom: 6px
  display: inline-flex
  align-items: center
  justify-content: center
  width: 24px
  height: 24px
  border-radius: var(--nt-radius-pill)
  background: color-mix(in srgb, var(--nt-bg-0) 76%, transparent)
  border: 1px solid var(--nt-border-1)
  color: var(--nt-text-0)
  opacity: 0
  transition: opacity var(--nt-transition)

.chat-img-card__bar
  display: flex
  align-items: center
  justify-content: space-between
  gap: 4px
  height: 26px
  padding: 0 4px 0 8px
  border-top: 1px solid var(--nt-border-0)

.chat-img-card__name
  color: var(--nt-text-1)
  font-size: var(--nt-fs-micro)
  min-width: 0

.chat-inline-files__list
  display: flex
  flex-wrap: wrap
  gap: 8px

.chat-file-card
  display: inline-flex
  align-items: center
  gap: 4px
  max-width: 300px
  min-width: 172px
  padding: 4px 6px 4px 8px
  border-radius: var(--nt-radius-m)
  border: 1px solid var(--nt-border-1)
  background: var(--nt-tile-bg)
  transition: border-color var(--nt-transition), background-color var(--nt-transition)

  &:hover
    border-color: var(--nt-accent-border)
    background: var(--nt-tile-hover)

.chat-inline-files--output .chat-file-card
  border-color: var(--nt-accent-border)
  background: var(--nt-accent-soft)

  &:hover
    background: var(--nt-tile-hover)

.chat-file-card__main
  display: flex
  align-items: center
  gap: 8px
  flex: 1
  min-width: 0
  padding: 2px 0
  border: 0
  background: transparent
  color: inherit
  text-align: left
  cursor: pointer

  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 2px
    border-radius: var(--nt-radius-s)

.chat-file-card__ico
  display: grid
  place-items: center
  flex: none
  width: 26px
  height: 26px
  border-radius: var(--nt-radius-s)
  background: var(--nt-bg-2)
  color: var(--nt-accent)

.chat-file-card__info
  display: flex
  flex-direction: column
  min-width: 0
  gap: 1px

.chat-file-card__name
  color: var(--nt-text-0)
  font-size: var(--nt-fs-caption)
  font-weight: 500
  line-height: 1.3

.chat-file-card__meta
  color: var(--nt-text-3)
  font-size: 11px
  line-height: 1.2

.chat-file-card__acts
  display: inline-flex
  align-items: center
  gap: 2px
  flex: none

.chat-file-card__btn
  width: 24px
  height: 24px
  min-width: 24px
  min-height: 24px
  padding: 0
  color: var(--nt-text-2)

  &:hover
    color: var(--nt-accent)
    background: var(--nt-bg-2)

.text-mono
  font-family: var(--nt-font-mono)
  font-variant-numeric: tabular-nums
</style>
