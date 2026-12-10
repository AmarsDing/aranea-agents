/**
 * 分层拓扑的绘制（Canvas 2D）。
 *
 * 为什么不用 three.js：这张图是三张平面、几百到两千个点、几千条线和一批文字标签，
 * 按需重画（不是每帧）即可。2D 画布的文字清晰、虚线和椭圆现成、没有 WebGL 不可用的分支，
 * 而且位置由布局算出来，不需要物理引擎。投影在 projection.ts 里自己算。
 *
 * 画的顺序（立体）：实体层 → 提及连线 → 文档层 → 归属连线 → 主题层 → 检索路径 → 标签。
 * 俯视时主题是底图，先画。
 *
 * 省时间的几条做法：
 * - 同一种样式的线、点、圆攒进一条路径，一次描完；不再每条线、每个点各描一次。
 * - 相机的三角函数一帧只算一次（makeProjector），投影结果写进复用的数组，不逐点产生对象。
 * - 对象键（d:… / e:… / c:…）和文档标签建模时就拼好，绘制时不拼字符串。
 * - 画布外的点和线不画；标签的文字宽度量过一次就记住。
 * - fast（转视角、缩放途中且上一帧偏慢时）先不画极淡的全量连线、网格和次要标签，停下来再补全。
 */
import { neighborKeys, nodeRef, type TopoModel } from './layout';
import { LAYER_LEVEL, layerY, makeProjector, planeSquash, type TopoCamera, type LayerName } from './projection';
import type { DocHealth, NodeKey } from './types';

export type TopoColorMode = 'type' | 'health' | 'heat';

export type TopoTrace = {
  /** 命中的文档，按名次。 */
  hits: { docId: string; score: number }[];
  /** 命中文档共同提到的实体。 */
  entityIds: number[];
  /** 连线的起点（画布内坐标）；没有时不画连线，只标名次。 */
  origin: { x: number; y: number } | null;
};

export type TopoViewState = {
  cam: TopoCamera;
  layers: Record<LayerName, boolean>;
  rel: { explicit: boolean; mention: boolean; semantic: boolean };
  color: TopoColorMode;
  /** 图例里被点掉的组：类型着色时是 doc_type，健康着色时是健康档。 */
  hidden: ReadonlySet<string>;
  labels: boolean;
  sel: NodeKey | null;
  hover: NodeKey | null;
  trace: TopoTrace | null;
  /** 交互途中的省略画法：不画极淡的全量连线、网格和次要标签。 */
  fast?: boolean;
};

export type TopoPalette = {
  /** 文档类型的色位（已知类型占固定位，其余按名字散列）。 */
  types: string[];
  other: string;
  ent: string;
  topic: string;
  plane: string;
  link: string;
  trace: string;
  accent: string;
  warn: string;
  danger: string;
  info: string;
  text0: string;
  text1: string;
  text3: string;
  bg: string;
  heat0: string;
  font: string;
  mono: string;
};

export type TopoTitles = {
  topic: string;
  doc: string;
  ent: string;
  /** 直接放在当前目录这一级的文件所在的簇叫什么。 */
  self: string;
  /** 库根目录的簇叫什么。 */
  root: string;
};

export type Hit = { k: NodeKey; x: number; y: number; r: number; ry?: number };

const KNOWN_TYPES = ['design', 'plan', 'review', 'research', 'guide', 'note', 'reference'];
const TAU = Math.PI * 2;
const LOG60 = Math.log(60);

/** 文档类型 → 色位下标；空类型返回 -1（用 other 色）。 */
export function typeSlot(docType: string, slots: number): number {
  const t = (docType || '').trim().toLowerCase();
  if (!t || slots <= 0) return -1;
  const known = KNOWN_TYPES.indexOf(t);
  if (known >= 0) return known % slots;
  let h = 0;
  for (let i = 0; i < t.length; i += 1) h = (h * 31 + t.charCodeAt(i)) | 0;
  return Math.abs(h) % slots;
}

export function typeColor(pal: TopoPalette, docType: string): string {
  const i = typeSlot(docType, pal.types.length);
  return i < 0 ? pal.other : pal.types[i];
}

export function healthColor(pal: TopoPalette, h: DocHealth): string {
  if (h === 'error') return pal.danger;
  if (h === 'big') return pal.warn;
  if (h === 'nolink') return pal.text3;
  return pal.info;
}

/** 文档在当前着色下属于图例的哪一组。 */
export function docGroup(color: TopoColorMode, d: { doc_type: string; health: DocHealth }): string {
  if (color === 'type') return (d.doc_type || '').trim();
  if (color === 'health') return d.health;
  return '';
}

/** 当前要点亮哪些对象：悬停优先于选中；都没有但在回放检索路径时，点亮命中和经过的实体。 */
export function focusOf(
  model: TopoModel,
  view: Pick<TopoViewState, 'sel' | 'hover' | 'trace'>,
): { f: NodeKey | null; set: Set<string> } | null {
  const f = view.hover || view.sel;
  if (f) return { f, set: neighborKeys(model, f) };
  if (view.trace) {
    const set = new Set<string>();
    view.trace.hits.forEach((h) => set.add(`d:${h.docId}`));
    view.trace.entityIds.forEach((id) => set.add(`e:${id}`));
    return { f: null, set };
  }
  return null;
}

type Label = {
  t: string;
  x: number;
  y: number;
  pri: number;
  col: string;
  bold?: boolean;
  mono?: boolean;
  left?: boolean;
};

function roundRect(ctx: CanvasRenderingContext2D, x: number, y: number, w: number, h: number, r: number) {
  ctx.beginPath();
  const c = ctx as CanvasRenderingContext2D & {
    roundRect?: (x: number, y: number, w: number, h: number, r: number) => void;
  };
  if (typeof c.roundRect === 'function') c.roundRect(x, y, w, h, r);
  else ctx.rect(x, y, w, h);
}

// 文字宽度：同一种字体下同一段文字只量一次。标签每帧都要定位，量字是其中最贵的一步。
const widthCache = new Map<string, number>();
const WIDTH_CACHE_MAX = 4000;

/** 量一段文字的宽度（带缓存）。调用前 ctx.font 必须已经设成 font。 */
function textWidth(ctx: CanvasRenderingContext2D, font: string, t: string): number {
  const key = `${font}\n${t}`;
  let w = widthCache.get(key);
  if (w === undefined) {
    if (widthCache.size >= WIDTH_CACHE_MAX) widthCache.clear();
    w = ctx.measureText(t).width;
    widthCache.set(key, w);
  }
  return w;
}

const LABEL_ALWAYS_MIN = 5000; // 平面标题、项目名：不让位
const LABEL_FOCUS_MIN = 900; // 当前对象：不让位
const LABEL_FOCUS_MAX = 1000;
/** 让位的标签最多放这么多个，再多画面也读不过来。 */
const LABEL_SOFT_MAX = 240;

/** 画标签：按优先级放，互相重叠的让位，贴边的收回画布内。 */
export function paintLabels(
  ctx: CanvasRenderingContext2D,
  vw: number,
  vh: number,
  labels: Label[],
  pal: TopoPalette,
  showAll: boolean,
) {
  ctx.globalAlpha = 1;
  ctx.textBaseline = 'middle';
  ctx.textAlign = 'left';
  const placed: { x: number; y: number; w: number; h: number }[] = [];
  const h = 17;
  let font = '';
  let soft = 0;
  labels.sort((a, b) => b.pri - a.pri);
  for (const l of labels) {
    if (!showAll && l.pri < LABEL_FOCUS_MIN) continue;
    if (l.x < -40 || l.x > vw + 40 || l.y < -20 || l.y > vh + 20) continue;
    const keep = l.pri >= LABEL_ALWAYS_MIN || (l.pri >= LABEL_FOCUS_MIN && l.pri <= LABEL_FOCUS_MAX);
    if (!keep && soft >= LABEL_SOFT_MAX) continue;
    const f = `${l.bold ? 600 : 400} ${l.bold ? 12 : 11.5}px ${l.mono ? pal.mono : pal.font}`;
    if (f !== font) {
      ctx.font = f;
      font = f;
    }
    const t = l.t.length > 26 ? `${l.t.slice(0, 25)}…` : l.t;
    const w = textWidth(ctx, f, t) + 10;
    const x = Math.max(4, Math.min(vw - w - 4, l.left ? l.x : l.x - w / 2));
    const y0 = Math.max(4, Math.min(vh - h - 4, l.y - h / 2));
    const blocked = (ty: number) => {
      for (const p of placed) if (x < p.x + p.w && x + w > p.x && ty < p.y + p.h && ty + h > p.y) return true;
      return false;
    };
    let y = y0;
    if (blocked(y0)) {
      if (!keep) continue;
      // 不让位的标签（项目名、当前对象）互相压住时上下挪一两行，挪不开才叠着画。
      const step = h + 2;
      const free = [-step, step, -2 * step, 2 * step]
        .map((dy) => Math.max(4, Math.min(vh - h - 4, y0 + dy)))
        .find((ty) => !blocked(ty));
      if (free != null) y = free;
    }
    if (!keep) soft += 1;
    placed.push({ x, y, w, h });
    ctx.globalAlpha = 0.8;
    ctx.fillStyle = pal.bg;
    roundRect(ctx, x, y, w, h, 6);
    ctx.fill();
    ctx.globalAlpha = 1;
    ctx.fillStyle = l.col;
    ctx.fillText(t, x + 5, y + h / 2 + 0.5);
  }
}

// —— 复用的临时数组（按最大的一次留着，不逐帧申请）。
let sD: Float32Array = new Float32Array(0); // 文档：屏幕 x、y、缩放
let sE: Float32Array = new Float32Array(0); // 实体
let sC: Float32Array = new Float32Array(0); // 主题簇（主题层上的位置）
let sR: Float32Array = new Float32Array(0); // 文档在屏幕上的半径
let fD: Uint8Array = new Uint8Array(0); // 文档的状态位
let fE: Uint8Array = new Uint8Array(0);
let fC: Uint8Array = new Uint8Array(0);

/** 状态位：没被图例隐藏 / 在焦点里（点亮）/ 落在画布内。 */
const VIS = 1;
const ON = 2;
const IN = 4;

const f32 = (buf: Float32Array, n: number): Float32Array =>
  buf.length >= n ? buf : new Float32Array(n + (n >> 1) + 16);
const u8 = (buf: Uint8Array, n: number): Uint8Array => (buf.length >= n ? buf : new Uint8Array(n + (n >> 1) + 16));

type DotBatch = { stroke: boolean; col: string; alpha: number; idx: number[] };

/** 画分层拓扑，返回可点的对象（供拾取）。 */
export function paintTopology(
  ctx: CanvasRenderingContext2D,
  vw: number,
  vh: number,
  model: TopoModel,
  view: TopoViewState,
  pal: TopoPalette,
  titles: TopoTitles,
): Hit[] {
  const hits: Hit[] = [];
  const labels: Label[] = [];
  const { cam } = view;
  const top = cam.flat > 0.5;
  const fast = !!view.fast;
  const pr = makeProjector(cam, vw, vh);
  const squash = planeSquash(cam);
  const { docs, ents, clusters, dkeys, ekeys, ckeys } = model;
  const nD = docs.length;
  const nE = ents.length;
  const nC = clusters.length;
  const yDoc = layerY(LAYER_LEVEL.doc, model.gap);
  const yEnt = layerY(LAYER_LEVEL.ent, model.gap);
  const yTopic = layerY(LAYER_LEVEL.topic, model.gap);

  // —— 焦点：悬停或选中的对象和它的邻居。
  const F = focusOf(model, view);
  const fRef = F && F.f ? nodeRef(model, F.f) : null;
  const fDoc = fRef && fRef.kind === 'd' ? fRef.i : -1;
  const fEnt = fRef && fRef.kind === 'e' ? fRef.i : -1;
  const selRef = nodeRef(model, view.sel);
  const hovRef = nodeRef(model, view.hover);
  const isCur = (kind: 'd' | 'e' | 'c', i: number) =>
    (selRef !== null && selRef.kind === kind && selRef.i === i) ||
    (hovRef !== null && hovRef.kind === kind && hovRef.i === i);

  // —— 一遍算好每个对象的屏幕位置和状态位。
  sD = f32(sD, nD * 3);
  sE = f32(sE, nE * 3);
  sC = f32(sC, nC * 3);
  sR = f32(sR, nD);
  fD = u8(fD, nD);
  fE = u8(fE, nE);
  fC = u8(fC, nC);
  const hideAny = view.hidden.size > 0;
  for (let i = 0; i < nD; i += 1) {
    const d = docs[i];
    let fl = 0;
    if (!hideAny || !view.hidden.has(docGroup(view.color, d))) fl |= VIS;
    if (!F || F.set.has(dkeys[i])) fl |= ON;
    const o = i * 3;
    pr.into(sD, o, d.x, yDoc, d.z);
    const r = Math.max(2.2, d.r * sD[o + 2]);
    sR[i] = r;
    const x = sD[o];
    const y = sD[o + 1];
    if (x > -r - 8 && x < vw + r + 8 && y > -r - 8 && y < vh + r + 8) fl |= IN;
    fD[i] = fl;
  }
  for (let j = 0; j < nE; j += 1) {
    const e = ents[j];
    let fl = 0;
    if (!hideAny) fl |= VIS;
    else {
      const ds = model.entDocs[j];
      if (!ds.length) fl |= VIS;
      else for (let q = 0; q < ds.length; q += 1) if (fD[ds[q]] & VIS) fl |= VIS;
    }
    if (!F || F.set.has(ekeys[j])) fl |= ON;
    pr.into(sE, j * 3, e.x, yEnt, e.z);
    fE[j] = fl;
  }
  for (let c = 0; c < nC; c += 1) {
    pr.into(sC, c * 3, clusters[c].x, yTopic, clusters[c].z);
    fC[c] = !F || F.set.has(ckeys[c]) ? ON : 0;
  }
  const dOn = (i: number) => (fD[i] & ON) !== 0;
  const eOn = (j: number) => (fE[j] & ON) !== 0;
  /** 这条文档 ↔ 文档的线要不要点亮。 */
  const hotDD = (s: number, t: number) =>
    F !== null && (F.f ? (s === fDoc && dOn(t)) || (t === fDoc && dOn(s)) : dOn(s) && dOn(t));
  /** 这条文档 ↔ 实体的线要不要点亮。 */
  const hotDE = (i: number, j: number) =>
    F !== null && (F.f ? (i === fDoc && eOn(j)) || (j === fEnt && dOn(i)) : dOn(i) && eOn(j));
  /** 两个端点都在画布同一侧之外：这条线看不见。 */
  const segOut = (ax: number, ay: number, bx: number, by: number) =>
    (ax < 0 && bx < 0) || (ax > vw && bx > vw) || (ay < 0 && by < 0) || (ay > vh && by > vh);

  const plane = (name: LayerName, title: string) => {
    const y = layerY(LAYER_LEVEL[name], model.gap);
    const hw = model.pw / 2;
    const hd = model.pd / 2;
    const c = [pr.point(-hw, y, -hd), pr.point(hw, y, -hd), pr.point(hw, y, hd), pr.point(-hw, y, hd)];
    ctx.beginPath();
    ctx.moveTo(c[0].x, c[0].y);
    for (let i = 1; i < 4; i += 1) ctx.lineTo(c[i].x, c[i].y);
    ctx.closePath();
    ctx.globalAlpha = top ? 0.025 : 0.07;
    ctx.fillStyle = pal.plane;
    ctx.fill();
    ctx.globalAlpha = top ? 0.2 : 0.38;
    ctx.strokeStyle = pal.plane;
    ctx.lineWidth = 1;
    ctx.stroke();
    if (!fast && (!top || name === 'doc')) {
      // 网格：整张平面的线攒成一条路径。
      ctx.globalAlpha = 0.06;
      ctx.beginPath();
      for (let x = -hw + 90; x < hw; x += 90) {
        const a = pr.point(x, y, -hd);
        const b = pr.point(x, y, hd);
        ctx.moveTo(a.x, a.y);
        ctx.lineTo(b.x, b.y);
      }
      for (let z = -hd + 90; z < hd; z += 90) {
        const a = pr.point(-hw, y, z);
        const b = pr.point(hw, y, z);
        ctx.moveTo(a.x, a.y);
        ctx.lineTo(b.x, b.y);
      }
      ctx.stroke();
    }
    ctx.globalAlpha = 1;
    if (!top) {
      const left = c.reduce((a, b) => (b.x < a.x ? b : a));
      labels.push({ t: title, x: left.x + 4, y: left.y + 16, pri: 9999, col: pal.text1, bold: true, left: true });
    }
  };

  const diamond = (x: number, y: number, r: number) => {
    ctx.moveTo(x, y - r);
    ctx.lineTo(x + r, y);
    ctx.lineTo(x, y + r);
    ctx.lineTo(x - r, y);
    ctx.closePath();
  };

  const drawEnt = () => {
    if (!view.layers.ent || !nE) return;
    plane('ent', titles.ent);
    ctx.fillStyle = pal.ent;
    // 暗的一批、亮的一批。
    for (let pass = 0; pass < 2; pass += 1) {
      let any = false;
      ctx.beginPath();
      for (let j = 0; j < nE; j += 1) {
        const fl = fE[j];
        if (!(fl & VIS) || ((fl & ON) !== 0) !== (pass === 1)) continue;
        const x = sE[j * 3];
        const y = sE[j * 3 + 1];
        const r = ents[j].r * sE[j * 3 + 2];
        if (x < -r || x > vw + r || y < -r || y > vh + r) continue;
        diamond(x, y, r);
        any = true;
      }
      if (any) {
        ctx.globalAlpha = pass ? 0.95 : 0.14;
        ctx.fill();
      }
    }
    for (let j = 0; j < nE; j += 1) {
      const fl = fE[j];
      if (!(fl & VIS)) continue;
      const x = sE[j * 3];
      const y = sE[j * 3 + 1];
      const e = ents[j];
      const r = e.r * sE[j * 3 + 2];
      if (x < -r - 8 || x > vw + r + 8 || y < -r - 8 || y > vh + r + 8) continue;
      const cur = isCur('e', j);
      if (cur) {
        ctx.globalAlpha = 1;
        ctx.strokeStyle = pal.text0;
        ctx.lineWidth = 1.5;
        ctx.beginPath();
        diamond(x, y, r);
        ctx.stroke();
      }
      hits.push({ k: ekeys[j], x, y, r: Math.max(7, r + 3) });
      const pri = cur ? 900 : F && fl & ON ? 600 + e.doc_count : F ? -1 : top ? e.doc_count * 3 - 12 : e.doc_count * 6;
      if (pri >= 0) labels.push({ t: e.name, x, y: y + r + 9, pri, col: pal.ent });
    }
  };

  const drawMention = () => {
    if (!(view.layers.ent && view.layers.doc && view.rel.mention)) return;
    // 没有焦点时这层是全量的极淡连线，转视角途中先不画。
    if (!F && fast) return;
    let any = false;
    ctx.beginPath();
    for (let i = 0; i < nD; i += 1) {
      if (!(fD[i] & VIS)) continue;
      const list = model.docEnts[i];
      if (!list.length) continue;
      const ax = sD[i * 3];
      const ay = sD[i * 3 + 1];
      for (let q = 0; q < list.length; q += 1) {
        const j = list[q].j;
        if (!(fE[j] & VIS)) continue;
        if (F && !hotDE(i, j)) continue; // 有焦点时只留相关的
        const bx = sE[j * 3];
        const by = sE[j * 3 + 1];
        if (segOut(ax, ay, bx, by)) continue;
        ctx.moveTo(ax, ay);
        ctx.lineTo(bx, by);
        any = true;
      }
    }
    if (!any) return;
    if (F) {
      ctx.globalAlpha = 0.85;
      ctx.strokeStyle = view.trace && !F.f ? pal.trace : pal.ent;
      ctx.lineWidth = 1.4;
    } else {
      ctx.globalAlpha = 0.05;
      ctx.strokeStyle = pal.ent;
      ctx.lineWidth = 1;
    }
    ctx.stroke();
  };

  /** 文档之间的线：不相关的攒成一批淡线，相关的攒成一批亮线，选中时再加箭头。 */
  const edges = (list: [number, number][], col: string, base: number) => {
    let any = false;
    if (!(F && fast)) {
      ctx.beginPath();
      for (let q = 0; q < list.length; q += 1) {
        const s = list[q][0];
        const t = list[q][1];
        if (!(fD[s] & fD[t] & VIS)) continue;
        if (F && hotDD(s, t)) continue;
        const ax = sD[s * 3];
        const ay = sD[s * 3 + 1];
        const bx = sD[t * 3];
        const by = sD[t * 3 + 1];
        if (segOut(ax, ay, bx, by)) continue;
        ctx.moveTo(ax, ay);
        ctx.lineTo(bx, by);
        any = true;
      }
      if (any) {
        ctx.globalAlpha = F ? 0.04 : base;
        ctx.strokeStyle = col;
        ctx.lineWidth = 0.9;
        ctx.stroke();
      }
    }
    if (!F) return;
    const heads: number[] = [];
    any = false;
    ctx.beginPath();
    for (let q = 0; q < list.length; q += 1) {
      const s = list[q][0];
      const t = list[q][1];
      if (!(fD[s] & fD[t] & VIS) || !hotDD(s, t)) continue;
      ctx.moveTo(sD[s * 3], sD[s * 3 + 1]);
      ctx.lineTo(sD[t * 3], sD[t * 3 + 1]);
      any = true;
      if (F.f) heads.push(s, t);
    }
    if (!any) return;
    ctx.globalAlpha = 0.95;
    ctx.strokeStyle = pal.accent;
    ctx.lineWidth = 1.6;
    ctx.stroke();
    if (!heads.length) return;
    // 选中时给连线加箭头：方向就是「谁引用了谁」。
    ctx.fillStyle = pal.accent;
    ctx.beginPath();
    for (let q = 0; q < heads.length; q += 2) {
      const s = heads[q];
      const t = heads[q + 1];
      const bx = sD[t * 3];
      const by = sD[t * 3 + 1];
      const ang = Math.atan2(by - sD[s * 3 + 1], bx - sD[s * 3]);
      const rr = sR[t] + 3;
      const hx = bx - Math.cos(ang) * rr;
      const hy = by - Math.sin(ang) * rr;
      ctx.moveTo(hx, hy);
      ctx.lineTo(hx - Math.cos(ang - 0.4) * 7, hy - Math.sin(ang - 0.4) * 7);
      ctx.lineTo(hx - Math.cos(ang + 0.4) * 7, hy - Math.sin(ang + 0.4) * 7);
      ctx.closePath();
    }
    ctx.fill();
  };

  const drawDoc = () => {
    if (!view.layers.doc) return;
    plane('doc', titles.doc);
    if (!(top && view.layers.topic)) {
      // 簇在文档层上的虚线轮廓：和焦点无关的一批更淡。
      ctx.strokeStyle = pal.plane;
      ctx.lineWidth = 1;
      ctx.setLineDash([3, 4]);
      for (let pass = 0; pass < 2; pass += 1) {
        let any = false;
        ctx.beginPath();
        for (let c = 0; c < nC; c += 1) {
          const dim = !!(F && F.f) && !(fC[c] & ON);
          if (dim !== (pass === 0)) continue;
          const p = pr.point(clusters[c].x, yDoc, clusters[c].z);
          const rx = clusters[c].r * p.s;
          const ry = rx * squash;
          if (p.x < -rx || p.x > vw + rx || p.y < -ry || p.y > vh + ry) continue;
          ctx.moveTo(p.x + rx, p.y);
          ctx.ellipse(p.x, p.y, rx, ry, 0, 0, TAU);
          any = true;
        }
        if (any) {
          ctx.globalAlpha = pass ? 0.2 : 0.08;
          ctx.stroke();
        }
      }
      ctx.setLineDash([]);
    }
    if (view.rel.explicit) edges(model.explicit, pal.link, 0.2);
    if (view.rel.semantic) {
      ctx.setLineDash([2, 3]);
      edges(model.semantic, pal.trace, 0.5);
      ctx.setLineDash([]);
    }

    // 文档的点：同一种颜色和透明度的攒成一批。「被引」着色要先铺底色再叠强调色，所以分两组。
    const base = new Map<string, DotBatch>();
    const over = new Map<string, DotBatch>();
    const rings = new Map<string, number[]>();
    const add = (m: Map<string, DotBatch>, key: string, stroke: boolean, col: string, alpha: number, i: number) => {
      let b = m.get(key);
      if (!b) {
        b = { stroke, col, alpha, idx: [] };
        m.set(key, b);
      }
      b.idx.push(i);
    };
    const need = VIS | IN;
    for (let i = 0; i < nD; i += 1) {
      const fl = fD[i];
      if ((fl & need) !== need) continue;
      const d = docs[i];
      const on = (fl & ON) !== 0;
      if (view.color === 'heat') {
        add(base, on ? 'h1' : 'h0', false, pal.heat0, on ? 1 : 0.14, i);
        const q = Math.round((on ? 1 : 0.14) * Math.min(1, Math.log(1 + d.in) / LOG60) * 10);
        if (q > 0) add(over, `a${q}`, false, pal.accent, q / 10, i);
        continue;
      }
      const hl = d.health;
      const health = view.color === 'health';
      const col = health ? healthColor(pal, hl) : typeColor(pal, d.doc_type);
      if (health && hl === 'nolink') {
        add(over, on ? 's1' : 's0', true, col, on ? 0.8 : 0.14, i);
      } else {
        const alpha = on ? (health && hl === 'ok' ? 0.5 : 0.95) : 0.14;
        add(over, `f${col}${alpha}`, false, col, alpha, i);
      }
      if (on && health && (hl === 'error' || hl === 'big')) {
        const list = rings.get(col);
        if (list) list.push(i);
        else rings.set(col, [i]);
      }
    }
    const dots = (b: DotBatch) => {
      ctx.beginPath();
      for (let q = 0; q < b.idx.length; q += 1) {
        const i = b.idx[q];
        const x = sD[i * 3];
        const y = sD[i * 3 + 1];
        const r = sR[i];
        ctx.moveTo(x + r, y);
        ctx.arc(x, y, r, 0, TAU);
      }
      ctx.globalAlpha = b.alpha;
      if (b.stroke) {
        ctx.strokeStyle = b.col;
        ctx.lineWidth = 1.2;
        ctx.stroke();
      } else {
        ctx.fillStyle = b.col;
        ctx.fill();
      }
    };
    base.forEach(dots);
    over.forEach(dots);
    rings.forEach((list, col) => {
      // 健康着色下有问题的文档外面再套一圈。
      ctx.beginPath();
      for (let q = 0; q < list.length; q += 1) {
        const i = list[q];
        const x = sD[i * 3];
        const y = sD[i * 3 + 1];
        const r = sR[i] + 4;
        ctx.moveTo(x + r, y);
        ctx.arc(x, y, r, 0, TAU);
      }
      ctx.globalAlpha = 0.4;
      ctx.strokeStyle = col;
      ctx.lineWidth = 1;
      ctx.stroke();
    });
    for (const ref of [selRef, hovRef]) {
      if (!ref || ref.kind !== 'd' || (fD[ref.i] & need) !== need) continue;
      ctx.globalAlpha = 1;
      ctx.strokeStyle = pal.text0;
      ctx.lineWidth = 1.5;
      ctx.beginPath();
      ctx.arc(sD[ref.i * 3], sD[ref.i * 3 + 1], sR[ref.i] + 2.5, 0, TAU);
      ctx.stroke();
    }
    const health = view.color === 'health';
    for (let i = 0; i < nD; i += 1) {
      const fl = fD[i];
      if ((fl & need) !== need) continue;
      const d = docs[i];
      const x = sD[i * 3];
      const y = sD[i * 3 + 1];
      const r = sR[i];
      hits.push({ k: dkeys[i], x, y, r: Math.max(7, r + 3) });
      const cur = isCur('d', i);
      const deg = d.in + d.out;
      const bad = health && (d.health === 'error' || d.health === 'big');
      const pri = cur
        ? 1000
        : F && fl & ON
          ? 500 + deg
          : F
            ? -1
            : bad
              ? 400 + d.chunk_count / 100
              : deg >= 9 && !health
                ? deg * 4
                : -1;
      if (pri >= 0) {
        labels.push({ t: d.label, x, y: y - r - 9, pri, col: bad ? healthColor(pal, d.health) : pal.text0 });
      }
    }
  };

  const drawMember = () => {
    if (!(view.layers.topic && view.layers.doc && fRef) || top) return;
    ctx.strokeStyle = pal.topic;
    ctx.lineWidth = 1;
    if (fRef.kind === 'c') {
      const c = fRef.i;
      const cx = sC[c * 3];
      const cy = sC[c * 3 + 1];
      let any = false;
      ctx.beginPath();
      for (const i of clusters[c].docs) {
        if (!(fD[i] & VIS)) continue;
        ctx.moveTo(cx, cy);
        ctx.lineTo(sD[i * 3], sD[i * 3 + 1]);
        any = true;
      }
      if (any) {
        ctx.globalAlpha = 0.28;
        ctx.stroke();
      }
    } else if (fRef.kind === 'd') {
      const i = fRef.i;
      if (fD[i] & VIS) {
        const c = docs[i].c;
        ctx.globalAlpha = 0.7;
        ctx.setLineDash([4, 3]);
        ctx.beginPath();
        ctx.moveTo(sC[c * 3], sC[c * 3 + 1]);
        ctx.lineTo(sD[i * 3], sD[i * 3 + 1]);
        ctx.stroke();
        ctx.setLineDash([]);
      }
    }
    ctx.globalAlpha = 1;
  };

  const drawTopic = () => {
    if (!view.layers.topic) return;
    plane('topic', titles.topic);
    for (const b of model.blocks) {
      if (!b.project) continue;
      const p = pr.point(b.x, yTopic, b.z);
      labels.push({ t: b.label, x: p.x, y: p.y - (top ? 4 : 0), pri: 5000, col: pal.text0, bold: true });
    }
    const kx = top ? 1 : 0.74;
    ctx.fillStyle = pal.topic;
    ctx.strokeStyle = pal.topic;
    ctx.lineWidth = 1;
    // 暗的一批、亮的一批：同一条路径先填后描。
    for (let pass = 0; pass < 2; pass += 1) {
      let any = false;
      ctx.beginPath();
      for (let c = 0; c < nC; c += 1) {
        if (((fC[c] & ON) !== 0) !== (pass === 1)) continue;
        const x = sC[c * 3];
        const y = sC[c * 3 + 1];
        const rx = clusters[c].r * sC[c * 3 + 2] * kx;
        const ry = rx * squash;
        if (x < -rx || x > vw + rx || y < -ry || y > vh + ry) continue;
        ctx.moveTo(x + rx, y);
        ctx.ellipse(x, y, rx, ry, 0, 0, TAU);
        any = true;
      }
      if (!any) continue;
      ctx.globalAlpha = (pass ? 1 : 0.3) * (top ? 0.1 : 0.3);
      ctx.fill();
      ctx.globalAlpha = pass ? (top ? 0.5 : 0.9) : 0.2;
      ctx.stroke();
    }
    for (let c = 0; c < nC; c += 1) {
      const cl = clusters[c];
      const x = sC[c * 3];
      const y = sC[c * 3 + 1];
      const rx = cl.r * sC[c * 3 + 2] * kx;
      const ry = rx * squash;
      if (x < -rx - 8 || x > vw + rx + 8 || y < -ry - 8 || y > vh + ry + 8) continue;
      const cur = isCur('c', c);
      if (cur) {
        ctx.globalAlpha = fC[c] & ON ? (top ? 0.5 : 0.9) : 0.2;
        ctx.strokeStyle = pal.text0;
        ctx.lineWidth = 1.6;
        ctx.beginPath();
        ctx.ellipse(x, y, rx, ry, 0, 0, TAU);
        ctx.stroke();
      }
      hits.push({ k: ckeys[c], x, y, r: Math.max(10, rx * 0.86), ry: Math.max(8, ry * 0.86) });
      if (cl.n >= 8 || cur || nC <= 12) {
        const name = cl.sub || (cl.key ? titles.self : titles.root);
        labels.push({
          t: `${name} ${cl.n}`,
          x,
          y: top ? y - ry + 10 : y,
          pri: 2000 + cl.n,
          col: pal.text1,
          mono: true,
        });
      }
    }
  };

  (top ? [drawTopic, drawEnt, drawMention, drawDoc] : [drawEnt, drawMention, drawDoc, drawMember, drawTopic]).forEach(
    (f) => f(),
  );

  // —— 检索路径：从问题连到命中的文档，标名次。
  if (view.trace) {
    const o = view.trace.origin;
    view.trace.hits.forEach((h, r) => {
      const i = model.docIndex.get(h.docId);
      if (i == null || !(fD[i] & VIS)) return;
      const px = sD[i * 3];
      const py = sD[i * 3 + 1];
      if (o) {
        ctx.globalAlpha = Math.max(0.25, 0.85 - r * 0.08);
        ctx.strokeStyle = pal.trace;
        ctx.lineWidth = r < 3 ? 1.6 : 1;
        ctx.beginPath();
        ctx.moveTo(o.x, o.y);
        ctx.bezierCurveTo(o.x, o.y + (py - o.y) * 0.55, px, py - (py - o.y) * 0.45, px, py);
        ctx.stroke();
      }
      ctx.globalAlpha = 1;
      ctx.fillStyle = pal.bg;
      ctx.beginPath();
      ctx.arc(px - 14, py + 3, 8, 0, TAU);
      ctx.fill();
      ctx.strokeStyle = pal.trace;
      ctx.lineWidth = 1.2;
      ctx.stroke();
      ctx.fillStyle = pal.trace;
      ctx.font = `600 10px ${pal.mono}`;
      ctx.textAlign = 'center';
      ctx.textBaseline = 'middle';
      ctx.fillText(String(r + 1), px - 14, py + 3.5);
    });
  }

  paintLabels(ctx, vw, vh, labels, pal, view.labels && !fast);
  ctx.globalAlpha = 1;
  return hits;
}

/** 拾取：点落在谁身上，返回整条记录（含屏幕位置）。文档和实体优先于主题的大圆。 */
export function pickHitFull(hits: Hit[], x: number, y: number): Hit | null {
  let best: Hit | null = null;
  let bd = Infinity;
  for (let q = 0; q < hits.length; q += 1) {
    const h = hits[q];
    const dx = x - h.x;
    const dy = (y - h.y) * (h.ry ? h.r / h.ry : 1);
    const d = Math.hypot(dx, dy);
    if (d > h.r) continue;
    const score = d + (h.k[0] === 'c' ? 40 : 0);
    if (score < bd) {
      bd = score;
      best = h;
    }
  }
  return best;
}

/** 拾取：点落在谁身上。 */
export function pickHit(hits: Hit[], x: number, y: number): NodeKey | null {
  return pickHitFull(hits, x, y)?.k ?? null;
}

// ───────────────────────── 关系网：同心环 ─────────────────────────

export type RadialOptions = {
  hops: number;
  /** 哪些关系参与展开。 */
  rel: { explicit: boolean; mention: boolean };
  color: TopoColorMode;
  hover: NodeKey | null;
  cam: Pick<TopoCamera, 'zoom' | 'panX' | 'panY'>;
  insets: { top: number; bottom: number };
};

const RADIAL_HOP1_MAX = 40;
const RADIAL_HOP2_PER_PARENT = 4;

/** 一个对象的邻居（文档 ↔ 文档按显式链接，文档 ↔ 实体按提及）。 */
export function radialNeighbors(
  model: TopoModel,
  key: NodeKey,
  rel: { explicit: boolean; mention: boolean },
): { k: NodeKey; rel: 'out' | 'in' | 'men' }[] {
  const kind = key[0];
  const id = key.slice(2);
  const res: { k: NodeKey; rel: 'out' | 'in' | 'men' }[] = [];
  if (kind === 'd') {
    const i = model.docIndex.get(id);
    if (i == null) return res;
    if (rel.explicit) {
      model.out[i].forEach((t) => res.push({ k: `d:${model.docs[t].doc_id}`, rel: 'out' }));
      model.inn[i].forEach((s) => res.push({ k: `d:${model.docs[s].doc_id}`, rel: 'in' }));
    }
    if (rel.mention) model.docEnts[i].forEach((x) => res.push({ k: `e:${model.ents[x.j].id}`, rel: 'men' }));
  } else if (kind === 'e' && rel.mention) {
    const j = model.entIndex.get(Number(id));
    if (j != null) model.entDocs[j].forEach((i) => res.push({ k: `d:${model.docs[i].doc_id}`, rel: 'men' }));
  }
  const seen = new Set<string>();
  return res.filter((n) => (seen.has(n.k) ? false : (seen.add(n.k), true)));
}

export function nodeLabel(model: TopoModel, key: NodeKey): string {
  const kind = key[0];
  const id = key.slice(2);
  if (kind === 'd') {
    const i = model.docIndex.get(id);
    return i == null ? id : model.docs[i].label;
  }
  if (kind === 'e') {
    const j = model.entIndex.get(Number(id));
    return j == null ? id : model.ents[j].name;
  }
  return id || '/';
}

/** 以 center 为中心画 1–2 跳关系网（同心环，位置由数据决定）。返回可点的对象。 */
export function paintRadial(
  ctx: CanvasRenderingContext2D,
  vw: number,
  vh: number,
  model: TopoModel,
  center: NodeKey,
  opt: RadialOptions,
  pal: TopoPalette,
): { hits: Hit[]; truncated: number } {
  const hits: Hit[] = [];
  const base = Math.max(120, Math.min(vw, vh - opt.insets.top - opt.insets.bottom));
  const z = opt.cam.zoom;
  const R1 = base * 0.24 * z;
  const R2 = base * 0.43 * z;
  const xs = Math.max(1, Math.min(1.3, (vw / 2 - 40) / (base * 0.43)));
  const cx = vw / 2 + opt.cam.panX;
  const cy = (opt.insets.top + vh - opt.insets.bottom) / 2 + opt.cam.panY;

  type N = { x: number; y: number; hop: number; a: number };
  const nodes = new Map<string, N>([[center, { x: cx, y: cy, hop: 0, a: 0 }]]);
  const edges: [string, string, string][] = [];
  const all1 = radialNeighbors(model, center, opt.rel);
  const n1 = all1.slice(0, RADIAL_HOP1_MAX);
  n1.forEach((n, i) => {
    const a = -Math.PI / 2 + ((i + 0.5) / n1.length) * TAU;
    nodes.set(n.k, { x: cx + Math.cos(a) * R1 * xs, y: cy + Math.sin(a) * R1, hop: 1, a });
    edges.push([center, n.k, n.rel]);
  });
  if (opt.hops > 1) {
    n1.forEach((n) => {
      const p = nodes.get(n.k);
      if (!p) return;
      const ch = radialNeighbors(model, n.k, opt.rel)
        .filter((c) => !nodes.has(c.k))
        .slice(0, RADIAL_HOP2_PER_PARENT);
      ch.forEach((c, i) => {
        const a = p.a + (i - (ch.length - 1) / 2) * (TAU / n1.length / 4.6);
        nodes.set(c.k, { x: cx + Math.cos(a) * R2 * xs, y: cy + Math.sin(a) * R2, hop: 2, a });
        edges.push([n.k, c.k, c.rel]);
      });
    });
  }

  ctx.strokeStyle = pal.plane;
  ctx.lineWidth = 1;
  [R1, opt.hops > 1 ? R2 : 0].forEach((r) => {
    if (!r) return;
    ctx.globalAlpha = 0.12;
    ctx.setLineDash([3, 5]);
    ctx.beginPath();
    ctx.ellipse(cx, cy, r * xs, r, 0, 0, TAU);
    ctx.stroke();
    ctx.setLineDash([]);
  });
  edges.forEach(([a, b, rel]) => {
    const A = nodes.get(a);
    const B = nodes.get(b);
    if (!A || !B) return;
    ctx.globalAlpha = B.hop === 2 ? 0.22 : 0.55;
    ctx.strokeStyle = rel === 'men' ? pal.ent : pal.link;
    ctx.lineWidth = 1;
    ctx.beginPath();
    ctx.moveTo(A.x, A.y);
    ctx.lineTo(B.x, B.y);
    ctx.stroke();
  });

  const placed: { x: number; y: number; w: number }[] = [];
  ctx.textBaseline = 'middle';
  ctx.textAlign = 'left';
  [...nodes.entries()]
    .sort((a, b) => a[1].hop - b[1].hop)
    .forEach(([k, n]) => {
      const isEnt = k[0] === 'e';
      const r = n.hop === 0 ? 10 : n.hop === 1 ? 6 : 3.5;
      let fill = pal.accent;
      if (isEnt) fill = pal.ent;
      else if (n.hop > 0) {
        const i = model.docIndex.get(k.slice(2));
        const d = i == null ? null : model.docs[i];
        fill = !d
          ? pal.info
          : opt.color === 'health'
            ? healthColor(pal, d.health)
            : opt.color === 'heat'
              ? pal.info
              : typeColor(pal, d.doc_type);
      }
      ctx.globalAlpha = n.hop === 2 ? 0.7 : 1;
      ctx.fillStyle = fill;
      ctx.beginPath();
      if (isEnt) {
        ctx.moveTo(n.x, n.y - r);
        ctx.lineTo(n.x + r, n.y);
        ctx.lineTo(n.x, n.y + r);
        ctx.lineTo(n.x - r, n.y);
        ctx.closePath();
      } else ctx.arc(n.x, n.y, r, 0, TAU);
      ctx.fill();
      if (n.hop === 0 || k === opt.hover) {
        ctx.strokeStyle = pal.text0;
        ctx.lineWidth = 1.5;
        ctx.stroke();
      }
      hits.push({ k, x: n.x, y: n.y, r: r + 5 });
      if (n.hop === 2 && k !== opt.hover) return;
      const font = `${n.hop === 0 ? 600 : 400} 12px ${pal.font}`;
      ctx.font = font;
      let t = nodeLabel(model, k);
      if (t.length > 24) t = `${t.slice(0, 23)}…`;
      const tw = textWidth(ctx, font, t) + 10;
      const right = Math.cos(n.a) >= 0;
      const x = Math.max(4, Math.min(vw - tw - 4, n.hop === 0 ? n.x - tw / 2 : right ? n.x + r + 4 : n.x - r - 4 - tw));
      const y = (n.hop === 0 ? n.y - r - 12 : n.y) - 8;
      if (n.hop && placed.some((p) => x < p.x + p.w && x + tw > p.x && y < p.y + 17 && y + 17 > p.y)) return;
      placed.push({ x, y, w: tw });
      ctx.globalAlpha = 0.8;
      ctx.fillStyle = pal.bg;
      roundRect(ctx, x, y, tw, 17, 6);
      ctx.fill();
      ctx.globalAlpha = 1;
      ctx.fillStyle = isEnt ? pal.ent : pal.text0;
      ctx.fillText(t, x + 5, y + 9);
    });
  ctx.globalAlpha = 1;
  return { hits, truncated: Math.max(0, all1.length - n1.length) };
}
