<!--
  聊天图片放大预览与类微信轻量标注弹窗：
  - 支持滚轮/按钮缩放与适应窗口；
  - 支持画笔（自由线条）、直线、箭头、方框标注，以及颜色、线宽、撤销（Ctrl+Z）、清空；
  - 支持导出下载；若从输入框附件打开（editable=true），点击「保存标注」直接合图覆盖原附件发给 AI。
-->
<template>
  <q-dialog
    :model-value="open"
    maximized
    transition-show="fade"
    transition-hide="fade"
    @update:model-value="onDialogToggle"
  >
    <div
      class="img-annotator"
      role="dialog"
      aria-modal="true"
      :aria-label="title || t('chat.imageAnnotate.title', '图片预览与标注')"
      @keydown="onKeydown"
    >
      <!-- 顶部工具条 -->
      <header class="img-annotator__head">
        <div class="img-annotator__meta">
          <q-icon name="image" size="16px" class="img-annotator__meta-ic" aria-hidden="true" />
          <span class="img-annotator__name ellipsis" :title="title">{{ title || 'image.png' }}</span>
          <span v-if="naturalW && naturalH" class="img-annotator__dim text-mono">
            {{ naturalW }} × {{ naturalH }}
          </span>
        </div>

        <div class="img-annotator__zoom">
          <button
            type="button"
            class="img-annotator__icon-btn"
            :aria-label="t('chat.imageAnnotate.zoomOut', '缩小')"
            @click="adjustZoom(-0.2)"
          >
            <q-icon name="remove" size="16px" aria-hidden="true" />
            <q-tooltip>{{ t('chat.imageAnnotate.zoomOut', '缩小') }}</q-tooltip>
          </button>
          <button
            type="button"
            class="img-annotator__zoom-val text-mono"
            :aria-label="t('chat.imageAnnotate.zoomReset', '重置为适应窗口')"
            @click="resetZoom"
          >
            {{ Math.round(zoom * 100) }}%
            <q-tooltip>{{ t('chat.imageAnnotate.zoomReset', '适应窗口') }}</q-tooltip>
          </button>
          <button
            type="button"
            class="img-annotator__icon-btn"
            :aria-label="t('chat.imageAnnotate.zoomIn', '放大')"
            @click="adjustZoom(0.2)"
          >
            <q-icon name="add" size="16px" aria-hidden="true" />
            <q-tooltip>{{ t('chat.imageAnnotate.zoomIn', '放大') }}</q-tooltip>
          </button>
        </div>

        <div class="img-annotator__head-right">
          <button
            type="button"
            class="img-annotator__icon-btn"
            :aria-label="t('chat.imageAnnotate.close', '关闭 (Esc)')"
            @click="close"
          >
            <q-icon name="close" size="18px" aria-hidden="true" />
            <q-tooltip>{{ t('chat.imageAnnotate.close', '关闭 (Esc)') }}</q-tooltip>
          </button>
        </div>
      </header>

      <!-- 中间画布舞台 -->
      <div ref="stageRef" class="img-annotator__stage" @wheel.prevent="onWheel" @click.self="onBackdropClick">
        <div v-if="loading" class="img-annotator__state">
          <q-spinner-dots size="32px" color="accent" />
          <span>{{ t('chat.imageAnnotate.loading', '正在加载图片…') }}</span>
        </div>
        <div v-else-if="loadError" class="img-annotator__state img-annotator__state--err">
          <q-icon name="broken_image" size="32px" aria-hidden="true" />
          <span>{{ loadError }}</span>
        </div>
        <div v-else-if="resolvedSrc" class="img-annotator__board" :style="boardStyle">
          <img
            ref="imgRef"
            :src="resolvedSrc"
            :alt="title || 'image'"
            class="img-annotator__img"
            draggable="false"
            @load="onImageLoad"
            @error="onImageError"
          />
          <canvas
            ref="canvasRef"
            class="img-annotator__canvas"
            :class="`img-annotator__canvas--${activeTool}`"
            @pointerdown="onPointerDown"
            @pointermove="onPointerMove"
            @pointerup="onPointerUp"
            @pointercancel="onPointerUp"
          />
        </div>
      </div>

      <!-- 底部类微信悬浮标注工具栏 -->
      <footer class="img-annotator__dock">
        <div class="img-annotator__toolbar">
          <!-- 绘制工具：画笔 / 直线 / 箭头 / 方框 -->
          <div class="img-annotator__group" role="radiogroup" :aria-label="t('chat.imageAnnotate.tools', '标注工具')">
            <button
              v-for="tool in TOOL_ITEMS"
              :key="tool.id"
              type="button"
              role="radio"
              class="img-annotator__tool"
              :class="{ 'img-annotator__tool--on': activeTool === tool.id }"
              :aria-checked="activeTool === tool.id"
              :aria-label="t(tool.labelKey, tool.fallback)"
              @click="activeTool = tool.id"
            >
              <q-icon :name="tool.icon" size="16px" aria-hidden="true" />
              <q-tooltip>{{ t(tool.labelKey, tool.fallback) }}</q-tooltip>
            </button>
          </div>

          <span class="img-annotator__sep" aria-hidden="true" />

          <!-- 颜色选择 -->
          <div class="img-annotator__group" role="radiogroup" :aria-label="t('chat.imageAnnotate.colors', '画笔颜色')">
            <button
              v-for="color in ANNOTATION_COLORS"
              :key="color.id"
              type="button"
              role="radio"
              class="img-annotator__swatch"
              :class="{ 'img-annotator__swatch--on': activeColor === color.hex }"
              :aria-checked="activeColor === color.hex"
              :aria-label="t(color.labelKey, color.fallback)"
              @click="activeColor = color.hex"
            >
              <span class="img-annotator__swatch-dot" :style="{ backgroundColor: color.hex }" />
              <q-tooltip>{{ t(color.labelKey, color.fallback) }}</q-tooltip>
            </button>
          </div>

          <span class="img-annotator__sep" aria-hidden="true" />

          <!-- 线宽档位 -->
          <div class="img-annotator__group" role="radiogroup" :aria-label="t('chat.imageAnnotate.widths', '线条粗细')">
            <button
              v-for="w in ANNOTATION_WIDTHS"
              :key="w.id"
              type="button"
              role="radio"
              class="img-annotator__width"
              :class="{ 'img-annotator__width--on': activeWidthId === w.id }"
              :aria-checked="activeWidthId === w.id"
              :aria-label="t(w.labelKey, w.fallback)"
              @click="activeWidthId = w.id"
            >
              <span class="img-annotator__width-dot" :style="{ width: `${w.dotPx}px`, height: `${w.dotPx}px` }" />
              <q-tooltip>{{ t(w.labelKey, w.fallback) }}</q-tooltip>
            </button>
          </div>

          <span class="img-annotator__sep" aria-hidden="true" />

          <!-- 撤销 / 清空 -->
          <div class="img-annotator__group">
            <button
              type="button"
              class="img-annotator__tool"
              :disabled="!shapes.length"
              :aria-label="t('chat.imageAnnotate.undo', '撤销 (Ctrl+Z)')"
              @click="undo"
            >
              <q-icon name="undo" size="16px" aria-hidden="true" />
              <q-tooltip>{{ t('chat.imageAnnotate.undo', '撤销 (Ctrl+Z)') }}</q-tooltip>
            </button>
            <button
              type="button"
              class="img-annotator__tool"
              :disabled="!shapes.length"
              :aria-label="t('chat.imageAnnotate.clear', '清空标注')"
              @click="clearShapes"
            >
              <q-icon name="delete_sweep" size="16px" aria-hidden="true" />
              <q-tooltip>{{ t('chat.imageAnnotate.clear', '清空标注') }}</q-tooltip>
            </button>
          </div>

          <span class="img-annotator__sep" aria-hidden="true" />

          <!-- 下载 / 保存替换 -->
          <div class="img-annotator__group">
            <button
              type="button"
              class="img-annotator__tool"
              :disabled="!naturalW || busy"
              :aria-label="t('chat.imageAnnotate.download', '下载图片')"
              @click="downloadAnnotated"
            >
              <q-icon name="download" size="16px" aria-hidden="true" />
              <q-tooltip>{{ t('chat.imageAnnotate.download', '下载图片') }}</q-tooltip>
            </button>
            <button
              v-if="editable"
              type="button"
              class="img-annotator__save"
              :disabled="!naturalW || !shapes.length || busy"
              @click="saveAnnotated"
            >
              <q-icon name="check" size="15px" aria-hidden="true" />
              <span>{{
                busy ? t('chat.imageAnnotate.saving', '保存中…') : t('chat.imageAnnotate.save', '保存标注')
              }}</span>
            </button>
          </div>
        </div>
      </footer>
    </div>
  </q-dialog>
</template>

<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { useArtifactStore } from '../../stores/artifact';
import {
  ANNOTATION_COLORS,
  ANNOTATION_WIDTHS,
  annotatedFilename,
  drawAnnotationShape,
  exportAnnotatedPngBlob,
  scaleStrokeWidth,
  type AnnotatePoint,
  type AnnotateTool,
  type AnnotationShape,
} from '../../features/chat/imageAnnotator';

const TOOL_ITEMS: ReadonlyArray<{ id: AnnotateTool; icon: string; labelKey: string; fallback: string }> = [
  { id: 'pen', icon: 'edit', labelKey: 'chat.imageAnnotate.pen', fallback: '画笔线条' },
  { id: 'line', icon: 'show_chart', labelKey: 'chat.imageAnnotate.line', fallback: '直线' },
  { id: 'arrow', icon: 'north_east', labelKey: 'chat.imageAnnotate.arrow', fallback: '箭头' },
  { id: 'rect', icon: 'crop_square', labelKey: 'chat.imageAnnotate.rect', fallback: '方框' },
];

const props = withDefaults(
  defineProps<{
    open: boolean;
    src?: string;
    artifactId?: string;
    title?: string;
    editable?: boolean;
  }>(),
  {
    src: '',
    artifactId: '',
    title: 'image.png',
    editable: false,
  },
);

const emit = defineEmits<{
  'update:open': [value: boolean];
  save: [file: File];
}>();

const { t } = (() => {
  try {
    return useI18n();
  } catch {
    return { t: (_key: string, fallback?: string) => fallback ?? _key };
  }
})();

const artifactStore = (() => {
  try {
    return useArtifactStore();
  } catch {
    return null;
  }
})();

const stageRef = ref<HTMLElement | null>(null);
const imgRef = ref<HTMLImageElement | null>(null);
const canvasRef = ref<HTMLCanvasElement | null>(null);

const resolvedSrc = ref('');
const loading = ref(false);
const loadError = ref('');
const busy = ref(false);

const naturalW = ref(0);
const naturalH = ref(0);
const fitScale = ref(1);
const zoom = ref(1);

const activeTool = ref<AnnotateTool>('rect');
const activeColor = ref<string>(ANNOTATION_COLORS[0].hex);
const activeWidthId = ref<'sm' | 'md' | 'lg'>('md');
const shapes = ref<AnnotationShape[]>([]);
const draftShape = ref<AnnotationShape | null>(null);
let drawingPointerId: number | null = null;
let loadGen = 0;

const activeWidthBase = computed(() => ANNOTATION_WIDTHS.find((w) => w.id === activeWidthId.value)?.base ?? 6);

const displayW = computed(() => Math.max(1, Math.round(naturalW.value * fitScale.value * zoom.value)));
const displayH = computed(() => Math.max(1, Math.round(naturalH.value * fitScale.value * zoom.value)));

const boardStyle = computed(() =>
  naturalW.value && naturalH.value ? { width: `${displayW.value}px`, height: `${displayH.value}px` } : {},
);

watch(
  () => [props.open, props.src, props.artifactId] as const,
  async ([isOpen, src, artifactId]) => {
    const gen = ++loadGen;
    shapes.value = [];
    draftShape.value = null;
    drawingPointerId = null;
    naturalW.value = 0;
    naturalH.value = 0;
    zoom.value = 1;
    fitScale.value = 1;
    loadError.value = '';
    if (!isOpen) {
      resolvedSrc.value = '';
      loading.value = false;
      return;
    }
    if (src) {
      resolvedSrc.value = src;
      loading.value = false;
      return;
    }
    if (artifactId && artifactStore) {
      loading.value = true;
      resolvedSrc.value = '';
      try {
        const preview = await artifactStore.loadPreview(artifactId);
        if (gen !== loadGen) return;
        if (preview.data_base64) {
          resolvedSrc.value = `data:${preview.meta.mime_type || 'image/png'};base64,${preview.data_base64}`;
        } else {
          loadError.value = t('artifact.preview.loadFailed', '图片加载失败');
        }
      } catch {
        if (gen !== loadGen) return;
        loadError.value = t('artifact.preview.loadFailed', '图片加载失败');
      } finally {
        if (gen === loadGen) loading.value = false;
      }
      return;
    }
    loadError.value = t('artifact.preview.loadFailed', '图片加载失败');
  },
  { immediate: true },
);

function computeFitScale() {
  const stage = stageRef.value;
  if (!stage || !naturalW.value || !naturalH.value) return;
  const maxW = Math.max(240, stage.clientWidth - 48);
  const maxH = Math.max(200, stage.clientHeight - 48);
  fitScale.value = Math.min(1, maxW / naturalW.value, maxH / naturalH.value);
}

async function onImageLoad() {
  const img = imgRef.value;
  if (!img) return;
  naturalW.value = img.naturalWidth || img.width || 1;
  naturalH.value = img.naturalHeight || img.height || 1;
  await nextTick();
  computeFitScale();
  syncCanvasSizeAndRedraw();
}

function onImageError() {
  loadError.value = t('artifact.preview.loadFailed', '图片加载失败');
}

function syncCanvasSizeAndRedraw() {
  const canvas = canvasRef.value;
  if (!canvas || !naturalW.value || !naturalH.value) return;
  canvas.width = naturalW.value;
  canvas.height = naturalH.value;
  redraw();
}

function redraw() {
  const canvas = canvasRef.value;
  if (!canvas) return;
  const ctx = canvas.getContext('2d');
  if (!ctx) return;
  ctx.clearRect(0, 0, canvas.width, canvas.height);
  for (const s of shapes.value) {
    drawAnnotationShape(ctx, s);
  }
  if (draftShape.value) {
    drawAnnotationShape(ctx, draftShape.value);
  }
}

function pointerToImageCoords(e: PointerEvent): AnnotatePoint | null {
  const canvas = canvasRef.value;
  if (!canvas || !naturalW.value || !naturalH.value) return null;
  const rect = canvas.getBoundingClientRect();
  if (rect.width <= 0 || rect.height <= 0) return null;
  const x = Math.max(0, Math.min(naturalW.value, ((e.clientX - rect.left) / rect.width) * naturalW.value));
  const y = Math.max(0, Math.min(naturalH.value, ((e.clientY - rect.top) / rect.height) * naturalH.value));
  return { x, y };
}

function onPointerDown(e: PointerEvent) {
  if (e.button !== 0) return;
  const pt = pointerToImageCoords(e);
  if (!pt) return;
  drawingPointerId = e.pointerId;
  canvasRef.value?.setPointerCapture(e.pointerId);
  const width = scaleStrokeWidth(activeWidthBase.value, naturalW.value, naturalH.value);
  const color = activeColor.value;
  if (activeTool.value === 'pen') {
    draftShape.value = { kind: 'pen', color, width, points: [pt] };
  } else {
    draftShape.value = { kind: activeTool.value, color, width, x1: pt.x, y1: pt.y, x2: pt.x, y2: pt.y };
  }
  redraw();
}

function onPointerMove(e: PointerEvent) {
  if (drawingPointerId !== e.pointerId || !draftShape.value) return;
  const pt = pointerToImageCoords(e);
  if (!pt) return;
  if (draftShape.value.kind === 'pen') {
    draftShape.value.points.push(pt);
  } else {
    draftShape.value.x2 = pt.x;
    draftShape.value.y2 = pt.y;
  }
  redraw();
}

function onPointerUp(e: PointerEvent) {
  if (drawingPointerId !== e.pointerId) return;
  drawingPointerId = null;
  if (canvasRef.value?.hasPointerCapture(e.pointerId)) {
    canvasRef.value.releasePointerCapture(e.pointerId);
  }
  const finished = draftShape.value;
  draftShape.value = null;
  if (finished) {
    const valid =
      finished.kind === 'pen'
        ? finished.points.length >= 1
        : Math.hypot(finished.x2 - finished.x1, finished.y2 - finished.y1) >= 2;
    if (valid) {
      shapes.value = [...shapes.value, finished];
    }
  }
  redraw();
}

function undo() {
  if (!shapes.value.length) return;
  shapes.value = shapes.value.slice(0, -1);
  redraw();
}

function clearShapes() {
  shapes.value = [];
  draftShape.value = null;
  redraw();
}

function adjustZoom(delta: number) {
  zoom.value = Math.max(0.25, Math.min(4, Math.round((zoom.value + delta) * 100) / 100));
}

function resetZoom() {
  computeFitScale();
  zoom.value = 1;
}

function onWheel(e: WheelEvent) {
  adjustZoom(e.deltaY < 0 ? 0.15 : -0.15);
}

function onKeydown(e: KeyboardEvent) {
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'z') {
    e.preventDefault();
    undo();
  } else if (e.key === 'Escape') {
    close();
  }
}

function onBackdropClick() {
  // 只有未绘制任何标注时点击空白背板才关闭，防止绘制中误触丢失标注
  if (shapes.value.length === 0) close();
}

function onDialogToggle(val: boolean) {
  emit('update:open', val);
}

function close() {
  emit('update:open', false);
}

async function downloadAnnotated() {
  const img = imgRef.value;
  if (!img || busy.value) return;
  busy.value = true;
  try {
    const blob = await exportAnnotatedPngBlob(img, shapes.value);
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = annotatedFilename(props.title);
    document.body.appendChild(a);
    a.click();
    document.body.removeChild(a);
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  } finally {
    busy.value = false;
  }
}

async function saveAnnotated() {
  const img = imgRef.value;
  if (!img || busy.value || !shapes.value.length) return;
  busy.value = true;
  try {
    const blob = await exportAnnotatedPngBlob(img, shapes.value);
    const file = new File([blob], annotatedFilename(props.title), { type: 'image/png' });
    emit('save', file);
    emit('update:open', false);
  } finally {
    busy.value = false;
  }
}
</script>

<style scoped lang="sass">
.img-annotator
  display: flex
  flex-direction: column
  width: 100%
  height: 100%
  background: color-mix(in srgb, var(--nt-bg-0) 92%, transparent)
  backdrop-filter: blur(14px)
  color: var(--nt-text-1)
  outline: none

.img-annotator__head
  display: flex
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-3)
  height: 44px
  padding: 0 var(--nt-space-4)
  border-bottom: 1px solid var(--nt-border-0)
  background: var(--nt-bg-1)
  flex: none

.img-annotator__meta
  display: flex
  align-items: center
  gap: var(--nt-space-2)
  min-width: 0
  flex: 1

.img-annotator__meta-ic
  color: var(--nt-accent)
  flex: none

.img-annotator__name
  color: var(--nt-text-0)
  font-size: var(--nt-fs-panel)
  font-weight: 500
  max-width: 340px

.img-annotator__dim
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)
  flex: none

.img-annotator__zoom
  display: inline-flex
  align-items: center
  gap: 2px
  padding: 2px 4px
  border-radius: var(--nt-radius-pill)
  border: 1px solid var(--nt-border-0)
  background: var(--nt-tile-bg)

.img-annotator__zoom-val
  min-width: 48px
  height: 24px
  padding: 0 6px
  border: 0
  border-radius: var(--nt-radius-pill)
  background: transparent
  color: var(--nt-text-1)
  font-size: var(--nt-fs-micro)
  cursor: pointer

  &:hover
    background: var(--nt-tile-hover)
    color: var(--nt-text-0)

.img-annotator__head-right
  display: flex
  align-items: center
  justify-content: flex-end
  flex: 1

.img-annotator__icon-btn
  display: inline-flex
  align-items: center
  justify-content: center
  width: 28px
  height: 28px
  border: 0
  border-radius: var(--nt-radius-pill)
  background: transparent
  color: var(--nt-text-2)
  cursor: pointer
  transition: background-color var(--nt-transition), color var(--nt-transition)

  &:hover
    background: var(--nt-tile-hover)
    color: var(--nt-text-0)

.img-annotator__stage
  flex: 1
  min-height: 0
  display: grid
  place-items: center
  overflow: auto
  padding: var(--nt-space-4)

.img-annotator__state
  display: flex
  flex-direction: column
  align-items: center
  gap: var(--nt-space-2)
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)

  &--err
    color: var(--nt-danger)

.img-annotator__board
  position: relative
  border-radius: var(--nt-radius-m)
  overflow: hidden
  box-shadow: var(--nt-shadow-depth), 0 0 0 1px var(--nt-border-1)
  user-select: none

.img-annotator__img
  display: block
  width: 100%
  height: 100%
  pointer-events: none

.img-annotator__canvas
  position: absolute
  inset: 0
  width: 100%
  height: 100%
  touch-action: none
  cursor: crosshair

.img-annotator__dock
  display: flex
  justify-content: center
  padding: var(--nt-space-2) var(--nt-space-4) var(--nt-space-3)
  flex: none

.img-annotator__toolbar
  display: inline-flex
  align-items: center
  flex-wrap: wrap
  gap: var(--nt-space-2)
  padding: 6px 10px
  border-radius: var(--nt-radius-l)
  border: 1px solid var(--nt-border-1)
  background: var(--nt-bg-2)
  box-shadow: var(--nt-shadow-depth)

.img-annotator__group
  display: inline-flex
  align-items: center
  gap: 4px

.img-annotator__sep
  width: 1px
  height: 18px
  background: var(--nt-border-1)

.img-annotator__tool
  display: inline-flex
  align-items: center
  justify-content: center
  width: 30px
  height: 30px
  border: 1px solid transparent
  border-radius: var(--nt-radius-m)
  background: transparent
  color: var(--nt-text-2)
  cursor: pointer
  transition: background-color var(--nt-transition), border-color var(--nt-transition), color var(--nt-transition)

  &:hover:not(:disabled)
    background: var(--nt-tile-hover)
    color: var(--nt-text-0)

  &:disabled
    opacity: 0.35
    cursor: not-allowed

  &--on
    background: var(--nt-accent-soft)
    border-color: var(--nt-accent-border)
    color: var(--nt-accent)

.img-annotator__swatch
  display: inline-flex
  align-items: center
  justify-content: center
  width: 24px
  height: 24px
  padding: 0
  border: 1px solid transparent
  border-radius: var(--nt-radius-pill)
  background: transparent
  cursor: pointer
  transition: transform var(--nt-transition), border-color var(--nt-transition)

  &:hover
    transform: scale(1.1)

  &--on
    border-color: var(--nt-text-0)
    background: var(--nt-tile-hover)

.img-annotator__swatch-dot
  width: 14px
  height: 14px
  border-radius: var(--nt-radius-pill)
  border: 1px solid color-mix(in srgb, var(--nt-bg-0) 45%, transparent)

.img-annotator__width
  display: inline-flex
  align-items: center
  justify-content: center
  width: 26px
  height: 26px
  padding: 0
  border: 1px solid transparent
  border-radius: var(--nt-radius-m)
  background: transparent
  color: var(--nt-text-2)
  cursor: pointer

  &:hover
    background: var(--nt-tile-hover)
    color: var(--nt-text-0)

  &--on
    background: var(--nt-accent-soft)
    border-color: var(--nt-accent-border)
    color: var(--nt-accent)

.img-annotator__width-dot
  border-radius: var(--nt-radius-pill)
  background: currentColor

.img-annotator__save
  display: inline-flex
  align-items: center
  gap: 5px
  height: 30px
  padding: 0 12px
  border: 1px solid var(--nt-accent-border)
  border-radius: var(--nt-radius-m)
  background: var(--nt-accent-soft)
  color: var(--nt-accent)
  font-size: var(--nt-fs-caption)
  font-weight: 600
  cursor: pointer
  transition: background-color var(--nt-transition), border-color var(--nt-transition)

  &:hover:not(:disabled)
    background: color-mix(in srgb, var(--nt-accent) 22%, transparent)
    border-color: var(--nt-accent)

  &:disabled
    opacity: 0.4
    cursor: not-allowed

.text-mono
  font-family: var(--nt-font-mono)
  font-variant-numeric: tabular-nums
</style>
