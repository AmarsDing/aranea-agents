/**
 * 分层拓扑的布局：把一次拓扑查询的结果排成三层平面上的坐标。纯函数，同样的输入得到同样的位置。
 *
 * - 主题层：一个圆是一个目录簇，半径按篇数；同一项目的簇排成一块（簇多时分两列），项目块按行排。
 * - 文档层：文档落在所属簇的圆内（叶序螺旋，链接多的靠中心）。
 * - 实体层：实体落在提到它的文档的重心下方，再互相推开一点避免重叠。
 *
 * 不跑物理模拟——位置由数据决定，刷新、换着色都不会跳。
 */
import { layerGapFor } from './projection';
import {
  clusterProject,
  clusterSub,
  docHealth,
  docLabel,
  type CollectionTopology,
  type DocHealth,
  type TopoDoc,
  type TopoEntity,
} from './types';

export type LCluster = {
  k: number;
  key: string;
  project: string;
  sub: string;
  n: number;
  loaded: number;
  r: number;
  x: number;
  z: number;
  docs: number[];
};

export type LDoc = TopoDoc & {
  i: number;
  x: number;
  z: number;
  r: number;
  c: number;
  health: DocHealth;
  /** 图上显示的名字（去扩展名；README 这类带上所在目录）。建模时算好，绘制时直接用。 */
  label: string;
};

export type LEntity = TopoEntity & { j: number; x: number; z: number; r: number };

export type LBlock = {
  project: string;
  total: number;
  x: number;
  z: number;
  /** 块标题：名字 + 篇数。 */ label: string;
};

export type TopoModel = {
  /** 分簇深度（全库 2，下钻每级加 1）：决定簇标题怎么拆成「块名 + 簇名」。 */
  depth: number;
  clusters: LCluster[];
  docs: LDoc[];
  ents: LEntity[];
  blocks: LBlock[];
  /** 平面的宽和深（世界单位）。 */
  pw: number;
  pd: number;
  /** 相邻两层的垂直间距：跟着平面大小走，小范围时层挨得近一些。 */
  gap: number;
  /** 显式链接：out[i] = i 引用了谁；inn[i] = 谁引用了 i。 */
  out: number[][];
  inn: number[][];
  explicit: [number, number][];
  semantic: [number, number][];
  /** 提及：docEnts[i] = 文档 i 提到的实体；entDocs[j] = 提到实体 j 的文档。 */
  docEnts: { j: number; m: number }[][];
  entDocs: number[][];
  docIndex: Map<string, number>;
  entIndex: Map<number, number>;
  clusterIndex: Map<string, number>;
  /** 画布上的对象键（d:… / e:… / c:…），和 docs / ents / clusters 同序。建模时拼好，绘制时不再逐帧拼字符串。 */
  dkeys: string[];
  ekeys: string[];
  ckeys: string[];
};

export type NodeRef = { kind: 'd' | 'e' | 'c'; i: number };

/** 对象键 → 它在模型里的种类和下标；不在模型里返回 null。 */
export function nodeRef(model: TopoModel, key: string | null | undefined): NodeRef | null {
  if (!key || key[1] !== ':') return null;
  const id = key.slice(2);
  if (key[0] === 'd') {
    const i = model.docIndex.get(id);
    return i == null ? null : { kind: 'd', i };
  }
  if (key[0] === 'e') {
    const i = model.entIndex.get(Number(id));
    return i == null ? null : { kind: 'e', i };
  }
  if (key[0] === 'c') {
    const i = model.clusterIndex.get(id);
    return i == null ? null : { kind: 'c', i };
  }
  return null;
}

/** 对象在哪一层的什么位置（世界坐标）。镜头跟随定位时用。 */
export function nodeWorldPos(
  model: TopoModel,
  key: string | null | undefined,
): { x: number; z: number; layer: 'topic' | 'doc' | 'ent' } | null {
  const ref = nodeRef(model, key);
  if (!ref) return null;
  if (ref.kind === 'd') return { x: model.docs[ref.i].x, z: model.docs[ref.i].z, layer: 'doc' };
  if (ref.kind === 'e') return { x: model.ents[ref.i].x, z: model.ents[ref.i].z, layer: 'ent' };
  return { x: model.clusters[ref.i].x, z: model.clusters[ref.i].z, layer: 'topic' };
}

const BLOCK_GAP = 34;
const ROW_GAP = 46;
const ROW_MAX_WIDTH = 720;
const ENTITY_MIN_DIST = 54;

/** 确定性伪随机：给抖动用，避免两个实体初始位置完全重合而推不开。 */
export function hash01(n: number): number {
  let x = Math.imul(n + 1, 2654435761) >>> 0;
  x ^= x >>> 15;
  x = Math.imul(x, 2246822519) >>> 0;
  x ^= x >>> 13;
  return (x >>> 0) / 4294967296;
}

export function clusterRadius(docCount: number): number {
  return 16 + Math.sqrt(Math.max(0, docCount)) * 3.3;
}

export function docRadius(d: Pick<TopoDoc, 'in' | 'out'>): number {
  return 2.6 + Math.sqrt(d.in + d.out) * 0.85;
}

export function entityRadius(docCount: number): number {
  return 4 + Math.sqrt(Math.max(0, docCount)) * 1.5;
}

export function buildTopoModel(topo: CollectionTopology): TopoModel {
  const depth = topo.cluster_depth >= 2 ? topo.cluster_depth : 2;
  const clusters: LCluster[] = topo.clusters.map((c, k) => ({
    k,
    key: c.key,
    project: clusterProject(c.key, depth),
    sub: clusterSub(c.key, depth),
    n: c.doc_count,
    loaded: c.loaded,
    r: clusterRadius(c.doc_count),
    x: 0,
    z: 0,
    docs: [],
  }));
  const clusterIndex = new Map(clusters.map((c) => [c.key, c.k]));

  const docs: LDoc[] = [];
  const docIndex = new Map<string, number>();
  for (const d of topo.docs) {
    let c = clusterIndex.get(d.cluster);
    if (c == null) {
      // 防御：文档指向了簇列表里没有的键，补一个只含已载入文档的簇。
      c = clusters.length;
      clusters.push({
        k: c,
        key: d.cluster,
        project: clusterProject(d.cluster, depth),
        sub: clusterSub(d.cluster, depth),
        n: 0,
        loaded: 0,
        r: 0,
        x: 0,
        z: 0,
        docs: [],
      });
      clusterIndex.set(d.cluster, c);
    }
    const i = docs.length;
    docIndex.set(d.doc_id, i);
    clusters[c].docs.push(i);
    docs.push({ ...d, i, x: 0, z: 0, r: docRadius(d), c, health: docHealth(d), label: docLabel(d) });
  }
  for (const c of clusters) {
    if (c.n < c.docs.length) c.n = c.docs.length;
    if (!c.r || c.n !== topo.clusters[c.k]?.doc_count) c.r = clusterRadius(c.n);
  }

  // —— 主题层：项目块内最多两列，块按行排。
  const projects: string[] = [];
  const byProject = new Map<string, LCluster[]>();
  for (const c of clusters) {
    const list = byProject.get(c.project);
    if (list) list.push(c);
    else {
      byProject.set(c.project, [c]);
      projects.push(c.project);
    }
  }
  const totalOf = (p: string) => (byProject.get(p) ?? []).reduce((s, c) => s + c.n, 0);
  projects.sort((a, b) => totalOf(b) - totalOf(a) || a.localeCompare(b));

  type Block = {
    project: string;
    total: number;
    w: number;
    h: number;
    cs: LCluster[];
    ox: number;
    lx: number[];
    lz: number[];
  };
  const blocksRaw: Block[] = projects.map((project) => {
    const cs = [...(byProject.get(project) ?? [])].sort((a, b) => b.n - a.n || a.key.localeCompare(b.key));
    const two = cs.length > 3;
    const hs = [0, 0];
    const ws = [0, 0];
    const col: number[] = [];
    const lz: number[] = [];
    cs.forEach((c, idx) => {
      const k = two && hs[1] < hs[0] ? 1 : 0;
      col[idx] = k;
      lz[idx] = hs[k] + c.r;
      hs[k] += c.r * 2 + 12;
      ws[k] = Math.max(ws[k], c.r * 2);
    });
    const w = ws[0] + (two && ws[1] ? ws[1] + 10 : 0);
    const h = Math.max(hs[0], hs[1]) - 12;
    const lx = cs.map((_, idx) => (col[idx] === 0 ? ws[0] / 2 : ws[0] + 10 + ws[1] / 2));
    cs.forEach((_, idx) => {
      lz[idx] += (h - (hs[col[idx]] - 12)) / 2;
    });
    return { project, total: totalOf(project), w, h, cs, ox: 0, lx, lz };
  });
  const rows: Block[][] = [[]];
  let rx = 0;
  for (const b of blocksRaw) {
    if (rx > 0 && rx + b.w > ROW_MAX_WIDTH) {
      rows.push([]);
      rx = 0;
    }
    b.ox = rx;
    rx += b.w + BLOCK_GAP;
    rows[rows.length - 1].push(b);
  }
  const rowW = rows.map((r) => r.reduce((t, b) => t + b.w + BLOCK_GAP, -BLOCK_GAP));
  const rowH = rows.map((r) => (r.length ? Math.max(...r.map((b) => b.h)) : 0));
  const W = Math.max(60, ...rowW);
  const H = Math.max(
    60,
    rowH.reduce((t, h) => t + h + ROW_GAP, -ROW_GAP),
  );
  const blocks: LBlock[] = [];
  let oz = 0;
  rows.forEach((row, ri) => {
    for (const b of row) {
      const bx = b.ox + (W - rowW[ri]) / 2 - W / 2;
      const bz = oz + (rowH[ri] - b.h) / 2 - H / 2;
      b.cs.forEach((c, idx) => {
        c.x = bx + b.lx[idx];
        c.z = bz + b.lz[idx];
      });
      blocks.push({
        project: b.project,
        total: b.total,
        x: bx + b.w / 2,
        z: bz - 14,
        label: `${b.project}  ${b.total.toLocaleString('en-US')}`,
      });
    }
    oz += rowH[ri] + ROW_GAP;
  });

  // —— 文档层：簇内叶序螺旋，链接多的靠中心。
  for (const c of clusters) {
    const list = [...c.docs].sort((a, b) => docs[b].in + docs[b].out - (docs[a].in + docs[a].out) || a - b);
    const n = list.length;
    list.forEach((di, rank) => {
      const rr = c.r * 0.84 * Math.sqrt((rank + 0.5) / n);
      const a = rank * 2.39996 + c.k;
      docs[di].x = c.x + Math.cos(a) * rr;
      docs[di].z = c.z + Math.sin(a) * rr;
    });
  }

  // —— 关系索引。
  const out: number[][] = docs.map(() => []);
  const inn: number[][] = docs.map(() => []);
  const explicit: [number, number][] = [];
  const semantic: [number, number][] = [];
  for (const l of topo.links) {
    const s = docIndex.get(l.source);
    const t = docIndex.get(l.target);
    if (s == null || t == null || s === t) continue;
    if (l.type === 'explicit') {
      explicit.push([s, t]);
      if (!out[s].includes(t)) out[s].push(t);
      if (!inn[t].includes(s)) inn[t].push(s);
    } else if (l.type === 'semantic') {
      semantic.push([s, t]);
    }
  }

  // —— 实体层：落在提到它的文档的重心下方，再互相推开。
  const ents: LEntity[] = topo.entities.map((e, j) => ({ ...e, j, x: 0, z: 0, r: entityRadius(e.doc_count) }));
  const entIndex = new Map(ents.map((e) => [e.id, e.j]));
  const docEnts: { j: number; m: number }[][] = docs.map(() => []);
  const entDocs: number[][] = ents.map(() => []);
  for (const m of topo.mentions) {
    const i = docIndex.get(m.doc_id);
    const j = entIndex.get(m.entity_id);
    if (i == null || j == null) continue;
    docEnts[i].push({ j, m: m.mentions });
    entDocs[j].push(i);
  }
  const pw = W + 90;
  const pd = H + 110;
  const anchors = ents.map((e) => {
    const ds = entDocs[e.j];
    if (!ds.length) {
      // 没有连到已载入文档的实体：沿平面近边排开，不压在别人身上。
      const t = (e.j + 0.5) / Math.max(1, ents.length);
      return { x: (t - 0.5) * (pw - 80), z: pd / 2 - 40 };
    }
    return {
      x: ds.reduce((s, i) => s + docs[i].x, 0) / ds.length,
      z: ds.reduce((s, i) => s + docs[i].z, 0) / ds.length,
    };
  });
  ents.forEach((e) => {
    e.x = anchors[e.j].x + (hash01(e.j) - 0.5) * 30;
    e.z = anchors[e.j].z + (hash01(e.j + 99) - 0.5) * 30;
  });
  const clampX = (v: number) => Math.max(-pw / 2 + 30, Math.min(pw / 2 - 30, v));
  const clampZ = (v: number) => Math.max(-pd / 2 + 30, Math.min(pd / 2 - 30, v));
  for (let it = 0; it < 120; it += 1) {
    for (let a = 0; a < ents.length; a += 1) {
      for (let b = a + 1; b < ents.length; b += 1) {
        const A = ents[a];
        const B = ents[b];
        const dx = B.x - A.x;
        const dz = B.z - A.z;
        const d = Math.hypot(dx, dz) || 1;
        if (d < ENTITY_MIN_DIST) {
          const f = (ENTITY_MIN_DIST - d) / 2;
          const ux = dx / d;
          const uz = dz / d;
          A.x -= ux * f;
          A.z -= uz * f;
          B.x += ux * f;
          B.z += uz * f;
        }
      }
    }
    for (const e of ents) {
      e.x = clampX(e.x + (anchors[e.j].x - e.x) * 0.06);
      e.z = clampZ(e.z + (anchors[e.j].z - e.z) * 0.06);
    }
  }

  return {
    depth,
    clusters,
    docs,
    ents,
    blocks,
    pw,
    pd,
    gap: layerGapFor(pw, pd),
    out,
    inn,
    explicit,
    semantic,
    docEnts,
    entDocs,
    docIndex,
    entIndex,
    clusterIndex,
    dkeys: docs.map((d) => `d:${d.doc_id}`),
    ekeys: ents.map((e) => `e:${e.id}`),
    ckeys: clusters.map((c) => `c:${c.key}`),
  };
}

/** 一个对象的直接邻居（含自己）：选中时点亮谁。 */
export function neighborKeys(model: TopoModel, key: string): Set<string> {
  const set = new Set<string>([key]);
  const kind = key[0];
  const id = key.slice(2);
  if (kind === 'd') {
    const i = model.docIndex.get(id);
    if (i == null) return set;
    model.out[i].forEach((t) => set.add(`d:${model.docs[t].doc_id}`));
    model.inn[i].forEach((s) => set.add(`d:${model.docs[s].doc_id}`));
    model.docEnts[i].forEach((x) => set.add(`e:${model.ents[x.j].id}`));
    set.add(`c:${model.clusters[model.docs[i].c].key}`);
  } else if (kind === 'e') {
    const j = model.entIndex.get(Number(id));
    if (j == null) return set;
    model.entDocs[j].forEach((i) => set.add(`d:${model.docs[i].doc_id}`));
  } else if (kind === 'c') {
    const c = model.clusterIndex.get(id);
    if (c == null) return set;
    model.clusters[c].docs.forEach((i) => set.add(`d:${model.docs[i].doc_id}`));
  }
  return set;
}
