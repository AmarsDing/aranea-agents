<template>
  <canvas
    ref="cv"
    class="kbv-topo-canvas"
    :class="{ 'kbv-topo-canvas--grabbing': grabbing, 'kbv-topo-canvas--point': !!hover }"
    tabindex="0"
    role="img"
    :aria-label="label"
    @pointerdown="onDown"
    @pointermove="onMove"
    @pointerup="onUp"
    @pointercancel="onCancel"
    @pointerleave="onLeave"
    @dblclick="onDbl"
    @wheel.prevent="onWheel"
    @keydown="onKey"
    @contextmenu.prevent
  />
</template>

<script setup lang="ts">
// 图谱画布：只管画和交互，不取数。分层拓扑和关系网共用一块画布。
// 按需重画（数据、视图状态、相机变了才画），不是每帧都画。
import { onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { nodeWorldPos, type TopoModel } from '../../../features/knowledge/topology/layout';
import {
  paintRadial,
  paintTopology,
  pickHitFull,
  type Hit,
  type TopoColorMode,
  type TopoTitles,
  type TopoViewState,
} from '../../../features/knowledge/topology/draw';
import {
  clampPitch,
  defaultCamera,
  fitCamera,
  LAYER_LEVEL,
  layerY,
  project,
  zoomAt,
  ZOOM_MAX,
  ZOOM_MIN,
  type LayerName,
  type TopoCamera,
} from '../../../features/knowledge/topology/projection';
import { readTopoPalette } from '../../../features/knowledge/topology/palette';
import type { GraphMode, TraceState } from '../../../features/knowledge/topology/useKnowledgeTopology';
import { parseNodeKey, type NodeKey } from '../../../features/knowledge/topology/types';

const props = defineProps<{
  model: TopoModel | null;
  mode: GraphMode;
  layers: Record<LayerName, boolean>;
  rel: { explicit: boolean; mention: boolean; semantic: boolean };
  color: TopoColorMode;
  hidden: ReadonlySet<string>;
  labels: boolean;
  /** 俯视（不带透视的平面图）。 */
  flat: boolean;
  sel: NodeKey | null;
  center: NodeKey | null;
  hops: number;
  trace: TraceState | null;
  titles: TopoTitles;
  /** 读屏用的画布说明。 */
  label: string;
}>();

const emit = defineEmits<{
  select: [key: NodeKey | null];
  open: [docId: string];
  /** 双击一个目录簇：进入这个目录。 */
  drill: [clusterKey: string];
  context: [payload: { key: NodeKey; x: number; y: number }];
  /** 鼠标停在谁身上（x、y 是它在画布内的位置）；移开、拖动、镜头变了时是 null。 */
  hover: [payload: { key: NodeKey; x: number; y: number } | null];
  /** 关系网里一圈放不下的邻居数。 */
  truncated: [n: number];
}>();

/** 画布上方留给搜索框和工具条、下方留一点边。 */
const INSETS = { top: 58, bottom: 16, side: 28 };
/** 检索路径连线的起点：问题条的左下角（问题条固定在画布左上，见 KnowledgeGraphView）。 */
const TRACE_ORIGIN = { x: 32, y: 84 };
/** 高分屏上限：再高的像素比肉眼分不出来，要画的像素却按平方涨。 */
const DPR_MAX = 2;
/** 完整画一帧超过这个毫秒数，转视角、缩放途中就改用省略画法，停下来再补全。 */
const FAST_BUDGET_MS = 7;
/** 停手多久算交互结束。 */
const SETTLE_MS = 140;

const cv = ref<HTMLCanvasElement | null>(null);
const hover = ref<NodeKey | null>(null);
const grabbing = ref(false);

let cam: TopoCamera = { ...defaultCamera(), flat: props.flat ? 1 : 0 };
let hits: Hit[] = [];
let raf = 0;
let flatRaf = 0;
let panRaf = 0;
let ro: ResizeObserver | null = null;
let mo: MutationObserver | null = null;
let pal: ReturnType<typeof readTopoPalette> | null = null;
let vw = 0;
let vh = 0;
let disposed = false;

// —— 自适应降级：记住完整画一帧要多久，偏慢时交互途中用省略画法。
let fullMs = 0;
let interacting = false;
let lastFast = false;
let settleTimer = 0;
let lastTruncated = -1;
/** 悬停卡片当前是不是亮着、亮的是谁（镜头一动就先收起来，位置已经不对了）。 */
let cardShown = false;
let shownKey: NodeKey | null = null;

function schedule() {
  if (raf || disposed) return;
  raf = requestAnimationFrame(() => {
    raf = 0;
    paint();
  });
}

/** 镜头被用户动了：收起悬停卡片，记下「正在交互」，停手后补一帧完整的。 */
function touched() {
  hideCard();
  interacting = true;
  window.clearTimeout(settleTimer);
  settleTimer = window.setTimeout(() => {
    interacting = false;
    if (lastFast) schedule();
  }, SETTLE_MS);
}

function hideCard() {
  if (!cardShown) return;
  cardShown = false;
  shownKey = null;
  emit('hover', null);
}

/**
 * 性能探针：窗口上挂了 `__kbTopoPerf` 数组时，把每次绘制的耗时（毫秒）记进去。
 * 平时没有这个数组，只多一次属性读取。走查脚本靠它量每帧耗时。
 */
function paint() {
  const t0 = performance.now();
  const fast = paintNow();
  const dt = performance.now() - t0;
  // 只拿完整的一帧估算快慢；省略画法的耗时不算数。
  if (!fast) fullMs = fullMs ? fullMs * 0.7 + dt * 0.3 : dt;
  lastFast = fast;
  const probe = (window as unknown as { __kbTopoPerf?: number[] }).__kbTopoPerf;
  if (probe) probe.push(dt);
}

/** 画一帧，返回这一帧是不是用了省略画法。 */
function paintNow(): boolean {
  const el = cv.value;
  if (!el) return false;
  vw = el.clientWidth;
  vh = el.clientHeight;
  if (!vw || !vh) return false;
  const ctx = el.getContext('2d');
  if (!ctx) return false;
  const dpr = Math.min(DPR_MAX, window.devicePixelRatio || 1);
  const pw = Math.round(vw * dpr);
  const ph = Math.round(vh * dpr);
  if (el.width !== pw || el.height !== ph) {
    el.width = pw;
    el.height = ph;
  }
  ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
  ctx.clearRect(0, 0, vw, vh);
  hits = [];
  const m = props.model;
  if (!m) return false;
  if (!pal) pal = readTopoPalette(el);
  if (props.mode === 'net') {
    if (!props.center) return false;
    const res = paintRadial(
      ctx,
      vw,
      vh,
      m,
      props.center,
      { hops: props.hops, rel: props.rel, color: props.color, hover: hover.value, cam, insets: INSETS },
      pal,
    );
    hits = res.hits;
    if (res.truncated !== lastTruncated) {
      lastTruncated = res.truncated;
      emit('truncated', res.truncated);
    }
    return false;
  }
  const fast = interacting && fullMs > FAST_BUDGET_MS;
  const view: TopoViewState = {
    cam,
    layers: props.layers,
    rel: props.rel,
    color: props.color,
    hidden: props.hidden,
    labels: props.labels,
    sel: props.sel,
    hover: hover.value,
    trace: props.trace
      ? { hits: props.trace.hits, entityIds: props.trace.entityIds, origin: cam.flat > 0.5 ? null : TRACE_ORIGIN }
      : null,
    fast,
  };
  hits = paintTopology(ctx, vw, vh, m, view, pal, props.titles);
  return fast;
}

/** 适应视图：让可见的层正好落进画布。 */
function fit() {
  const el = cv.value;
  if (!el) return;
  cancelAnimationFrame(panRaf);
  vw = el.clientWidth;
  vh = el.clientHeight;
  if (props.mode === 'net' || !props.model) {
    cam = { ...cam, zoom: 1, panX: 0, panY: 0 };
  } else {
    cam = fitCamera(props.model, cam, vw, vh, props.layers, INSETS);
  }
  hideCard();
  schedule();
}

function reducedMotion(): boolean {
  return (
    (typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches) ||
    document.documentElement.dataset.motion === 'reduced'
  );
}

const ease = (u: number) => (u < 0.5 ? 2 * u * u : 1 - Math.pow(-2 * u + 2, 2) / 2);

function animateFlat(to: number) {
  cancelAnimationFrame(flatRaf);
  cancelAnimationFrame(panRaf);
  hideCard();
  if (reducedMotion()) {
    cam = { ...cam, flat: to };
    fit();
    return;
  }
  const from = cam.flat;
  const t0 = performance.now();
  const step = (t: number) => {
    if (disposed) return;
    const u = Math.min(1, (t - t0) / 420);
    cam = { ...cam, flat: from + (to - from) * ease(u) };
    if (props.model && cv.value)
      cam = fitCamera(props.model, cam, cv.value.clientWidth, cv.value.clientHeight, props.layers, INSETS);
    paint();
    if (u < 1) flatRaf = requestAnimationFrame(step);
  };
  flatRaf = requestAnimationFrame(step);
}

/**
 * 镜头跟随：把一个对象平移到画布中间。已经在中间一带就不动，免得每点一下画面都晃。
 * 从搜索、右侧列表、别的视图定位过来时用——那时对象可能在画布边上甚至外面。
 */
function focus(key: NodeKey) {
  const m = props.model;
  const el = cv.value;
  if (!m || !el || props.mode === 'net') return;
  const w = nodeWorldPos(m, key);
  if (!w) return;
  vw = el.clientWidth;
  vh = el.clientHeight;
  if (!vw || !vh) return;
  const p = project(cam, vw, vh, w.x, layerY(LAYER_LEVEL[w.layer], m.gap), w.z);
  const availH = vh - INSETS.top - INSETS.bottom;
  const mx = vw * 0.16;
  const my = availH * 0.16;
  if (p.x > mx && p.x < vw - mx && p.y > INSETS.top + my && p.y < vh - INSETS.bottom - my) return;
  const toX = cam.panX + (vw / 2 - p.x);
  const toY = cam.panY + (INSETS.top + availH / 2 - p.y);
  cancelAnimationFrame(panRaf);
  hideCard();
  if (reducedMotion()) {
    cam = { ...cam, panX: toX, panY: toY };
    schedule();
    return;
  }
  const fromX = cam.panX;
  const fromY = cam.panY;
  const t0 = performance.now();
  const step = (t: number) => {
    if (disposed) return;
    const e = ease(Math.min(1, (t - t0) / 280));
    cam = { ...cam, panX: fromX + (toX - fromX) * e, panY: fromY + (toY - fromY) * e };
    paint();
    if (e < 1) panRaf = requestAnimationFrame(step);
  };
  panRaf = requestAnimationFrame(step);
}

// ───────── 指针交互 ─────────
type Down = { x: number; y: number; button: number; shift: boolean; moved: boolean };
let down: Down | null = null;

function localXY(e: MouseEvent): [number, number] {
  const r = (cv.value as HTMLCanvasElement).getBoundingClientRect();
  return [e.clientX - r.left, e.clientY - r.top];
}

function onDown(e: PointerEvent) {
  cancelAnimationFrame(panRaf);
  down = { x: e.clientX, y: e.clientY, button: e.button, shift: e.shiftKey, moved: false };
  try {
    (e.target as HTMLElement).setPointerCapture?.(e.pointerId);
  } catch {
    /* 指针已经抬起或不是真实指针：抓不住就算了，拖动照常能用 */
  }
  grabbing.value = true;
}

function onMove(e: PointerEvent) {
  if (down) {
    const dx = e.clientX - down.x;
    const dy = e.clientY - down.y;
    if (!down.moved && Math.abs(dx) + Math.abs(dy) <= 3) return;
    down.moved = true;
    // 右键、Shift、关系网、俯视：拖动是平移；立体时左键拖动是转视角。
    if (down.button === 2 || down.shift || props.mode === 'net' || cam.flat > 0.5) {
      cam = { ...cam, panX: cam.panX + dx, panY: cam.panY + dy };
    } else {
      cam = { ...cam, yaw: cam.yaw + dx * 0.005, pitch: clampPitch(cam.pitch + dy * 0.004) };
    }
    down.x = e.clientX;
    down.y = e.clientY;
    touched();
    schedule();
    return;
  }
  const [x, y] = localXY(e);
  const h = pickHitFull(hits, x, y);
  const k = h ? h.k : null;
  if (k !== hover.value) {
    hover.value = k;
    schedule();
  }
  if (h && (!cardShown || k !== shownKey)) {
    cardShown = true;
    shownKey = h.k;
    emit('hover', { key: h.k, x: h.x, y: h.y });
  } else if (!h) hideCard();
}

function onUp(e: PointerEvent) {
  grabbing.value = false;
  const d = down;
  down = null;
  if (!d || d.moved) return;
  const [x, y] = localXY(e);
  const k = pickHitFull(hits, x, y)?.k ?? null;
  if (d.button === 2) {
    if (k) {
      hideCard();
      emit('context', { key: k, x: e.clientX, y: e.clientY });
    }
    return;
  }
  if (props.mode === 'net') {
    if (k) emit('select', k);
    return;
  }
  emit('select', k === props.sel ? null : k);
}

function onCancel() {
  grabbing.value = false;
  down = null;
}

function onLeave() {
  hideCard();
  if (hover.value) {
    hover.value = null;
    schedule();
  }
}

function onDbl(e: MouseEvent) {
  const [x, y] = localXY(e);
  const p = parseNodeKey(pickHitFull(hits, x, y)?.k ?? '');
  if (p?.kind === 'd') emit('open', p.id);
  else if (p?.kind === 'c') emit('drill', p.id);
}

function onWheel(e: WheelEvent) {
  cancelAnimationFrame(panRaf);
  const [x, y] = localXY(e);
  cam = zoomAt(cam, vw, vh, x, y, e.deltaY < 0 ? 1.1 : 1 / 1.1);
  touched();
  schedule();
}

function onKey(e: KeyboardEvent) {
  const z = (f: number) => {
    cam = { ...cam, zoom: Math.max(ZOOM_MIN, Math.min(ZOOM_MAX, cam.zoom * f)) };
  };
  switch (e.key) {
    case 'ArrowLeft':
      cam = { ...cam, yaw: cam.yaw - 0.08 };
      break;
    case 'ArrowRight':
      cam = { ...cam, yaw: cam.yaw + 0.08 };
      break;
    case 'ArrowUp':
      cam = { ...cam, pitch: clampPitch(cam.pitch + 0.06) };
      break;
    case 'ArrowDown':
      cam = { ...cam, pitch: clampPitch(cam.pitch - 0.06) };
      break;
    case '+':
    case '=':
      z(1.1);
      break;
    case '-':
      z(1 / 1.1);
      break;
    case '0':
      fit();
      break;
    case 'Enter': {
      const p = parseNodeKey(props.sel ?? '');
      if (p?.kind === 'd') emit('open', p.id);
      else if (p?.kind === 'c') emit('drill', p.id);
      break;
    }
    default:
      return;
  }
  e.preventDefault();
  cancelAnimationFrame(panRaf);
  touched();
  schedule();
}

// ───────── 生命周期与监听 ─────────
onMounted(() => {
  const el = cv.value;
  if (!el) return;
  ro = new ResizeObserver(() => fit());
  ro.observe(el);
  // 换主题、密度、画质档时重读令牌。只盯这几项：<html> 的 style 会被别处频繁改写（底部停靠栏的高度），不能跟着重画。
  mo = new MutationObserver(() => {
    pal = null;
    schedule();
  });
  mo.observe(document.documentElement, {
    attributes: true,
    attributeFilter: ['class', 'data-theme', 'data-skin', 'data-density', 'data-colorvision', 'data-visual-quality'],
  });
  mo.observe(document.body, { attributes: true, attributeFilter: ['class'] });
  fit();
});

onBeforeUnmount(() => {
  disposed = true;
  cancelAnimationFrame(raf);
  cancelAnimationFrame(flatRaf);
  cancelAnimationFrame(panRaf);
  window.clearTimeout(settleTimer);
  ro?.disconnect();
  mo?.disconnect();
});

// 数据换了、切视图、开关层：重新适应。其余状态变化只重画，不动用户调好的视角。
watch(
  () => [props.model, props.mode, props.layers.topic, props.layers.doc, props.layers.ent],
  () => {
    fullMs = 0; // 数据量变了，快慢重新估
    lastTruncated = -1;
    fit();
  },
);
watch(
  () => [
    props.rel.explicit,
    props.rel.mention,
    props.rel.semantic,
    props.color,
    props.hidden,
    props.labels,
    props.sel,
    props.center,
    props.hops,
    props.trace,
    props.titles,
  ],
  () => schedule(),
);
watch(
  () => props.flat,
  (v) => animateFlat(v ? 1 : 0),
);

defineExpose({ fit, focus });
</script>
