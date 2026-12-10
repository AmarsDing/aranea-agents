// 分层拓扑的纯函数：簇键、降级拼装、布局、投影、拾取与点亮规则。
import { describe, expect, it } from 'vitest';
import { topologyFromGraph, isRouteMissing } from '../api';
import { buildTopoModel, neighborKeys, nodeRef, nodeWorldPos } from '../layout';
import {
  clampPitch,
  defaultCamera,
  fitCamera,
  LAYER_GAP,
  LAYER_GAP_MIN,
  layerGapFor,
  layerY,
  makeProjector,
  planeSquash,
  project,
  zoomAt,
  PITCH_MAX,
} from '../projection';
import {
  docGroup,
  focusOf,
  paintTopology,
  pickHit,
  pickHitFull,
  typeSlot,
  radialNeighbors,
  nodeLabel,
  type Hit,
  type TopoPalette,
  type TopoViewState,
} from '../draw';
import {
  clusterDepthOf,
  clusterKeyOfPath,
  clusterProject,
  clusterSub,
  scopeCrumbs,
  docHealth,
  parseNodeKey,
  type CollectionTopology,
  docBaseName,
  docLabel,
} from '../types';

function topo(): CollectionTopology {
  const d = (id: string, rel: string, extra: Record<string, unknown> = {}) => ({
    doc_id: id,
    name: rel.slice(rel.lastIndexOf('/') + 1),
    rel_path: rel,
    doc_type: 'design',
    status: 'indexed',
    cluster: clusterKeyOfPath(rel),
    chunk_count: 3,
    size_bytes: 10,
    updated_at: '',
    in: 0,
    out: 0,
    entities: 0,
    ...extra,
  });
  return {
    clusters: [
      { key: 'a/design', doc_count: 40, loaded: 3 },
      { key: 'a/plan', doc_count: 9, loaded: 1 },
      { key: 'b/design', doc_count: 4, loaded: 1 },
    ],
    docs: [
      d('d1', 'a/design/hub.md', { in: 2, out: 1 }),
      d('d2', 'a/design/x.md', { out: 1 }),
      d('d3', 'a/design/big.md', { chunk_count: 900 }),
      d('d4', 'a/plan/p.md', { out: 1, doc_type: 'plan' }),
      d('d5', 'b/design/bad.html', { status: 'error' }),
    ],
    entities: [
      { id: 7, name: 'NATS', type: 'tech', doc_count: 5 },
      { id: 8, name: 'Go', type: 'tech', doc_count: 3 },
    ],
    links: [
      { source: 'd2', target: 'd1', type: 'explicit' },
      { source: 'd4', target: 'd1', type: 'explicit' },
      { source: 'd1', target: 'd4', type: 'explicit' },
      { source: 'd2', target: 'd3', type: 'semantic' },
      { source: 'd1', target: 'gone', type: 'explicit' },
    ],
    mentions: [
      { doc_id: 'd1', entity_id: 7, mentions: 4 },
      { doc_id: 'd2', entity_id: 7, mentions: 1 },
      { doc_id: 'd4', entity_id: 8, mentions: 2 },
    ],
    totals: { docs: 53, entities: 2, mentions: 3, explicit: 3, co_occur: 90, semantic: 1, isolated: 1, no_explicit: 2 },
    cluster_depth: 2,
  };
}

describe('簇键与节点键', () => {
  it('rel_path 的前两段目录是簇键，和后端同规', () => {
    expect(clusterKeyOfPath('readme.md')).toBe('');
    expect(clusterKeyOfPath('notes/a.md')).toBe('notes');
    expect(clusterKeyOfPath('p/design/sub/a.md')).toBe('p/design');
    expect(clusterKeyOfPath('\\p\\design\\a.md')).toBe('p/design');
    expect(clusterProject('p/design')).toBe('p');
    expect(clusterSub('p/design')).toBe('design');
    expect(clusterSub('notes')).toBe('');
  });

  it('节点键：d / e / c 三种，其余无效', () => {
    expect(parseNodeKey('d:abc')).toEqual({ kind: 'd', id: 'abc' });
    expect(parseNodeKey('c:')).toEqual({ kind: 'c', id: '' });
    expect(parseNodeKey('x:1')).toBeNull();
    expect(parseNodeKey('')).toBeNull();
  });

  it('健康档：失败优先，其次分段过多，再是没有显式链接', () => {
    expect(docHealth({ status: 'error', chunk_count: 999, in: 3, out: 0 })).toBe('error');
    expect(docHealth({ status: 'indexed', chunk_count: 301, in: 0, out: 0 })).toBe('big');
    expect(docHealth({ status: 'indexed', chunk_count: 3, in: 0, out: 0 })).toBe('nolink');
    expect(docHealth({ status: 'indexed', chunk_count: 3, in: 1, out: 0 })).toBe('ok');
  });
});

describe('后端没有拓扑接口时的降级', () => {
  const nodes = [
    { doc_id: 'd1', name: 'hub.md', rel_path: 'a/design/hub.md', doc_type: 'design', degree: 0 },
    { doc_id: 'd2', name: 'x.md', rel_path: 'a/design/x.md', doc_type: 'design', degree: 0 },
    { doc_id: 'd3', name: 'y.md', rel_path: 'a/design/y.md', doc_type: 'design', degree: 0 },
    { doc_id: 'd4', name: 'p.md', rel_path: 'b/plan/p.md', doc_type: 'plan', degree: 0 },
  ];
  const edges = [
    { source: 'd2', target: 'd1', type: 'explicit' },
    { source: 'd4', target: 'd1', type: 'explicit' },
    { source: 'd2', target: 'd3', type: 'entity' },
  ];

  it('只认 404 / 405 / 501 是「没有这个路由」', () => {
    expect(isRouteMissing({ response: { status: 404 } })).toBe(true);
    expect(isRouteMissing({ response: { status: 501 } })).toBe(true);
    expect(isRouteMissing({ response: { status: 500 } })).toBe(false);
    expect(isRouteMissing(new Error('boom'))).toBe(false);
  });

  it('拼出主题和文档两层：实体共现不算连线，不知道的总数标 -1', () => {
    const t = topologyFromGraph(nodes, edges);
    expect(t.degraded).toBe(true);
    expect(t.entities).toEqual([]);
    expect(t.links).toHaveLength(2);
    expect(t.totals.docs).toBe(4);
    expect(t.totals.explicit).toBe(2);
    expect(t.totals.co_occur).toBe(-1);
    expect(t.totals.entities).toBe(-1);
    expect(t.totals.no_explicit).toBe(1); // d3
    const d1 = t.docs.find((d) => d.doc_id === 'd1');
    expect(d1?.in).toBe(2);
    expect(t.clusters.map((c) => c.key)).toEqual(['a/design', 'b/plan']);
  });

  it('每簇取前几篇；指定的文档连同显式邻居必须在', () => {
    const t = topologyFromGraph(nodes, edges, { docsPerCluster: 1 });
    expect(t.docs.map((d) => d.doc_id).sort()).toEqual(['d1', 'd4']);
    const t2 = topologyFromGraph(nodes, edges, { docsPerCluster: 1, include: ['d2'] });
    expect(t2.docs.map((d) => d.doc_id)).toContain('d2');
  });

  it('限定目录范围', () => {
    const t = topologyFromGraph(nodes, edges, { pathPrefix: 'a/design' });
    expect(t.totals.docs).toBe(3);
    expect(t.clusters).toHaveLength(1);
  });
});

describe('布局', () => {
  it('同样的输入得到同样的位置；文档落在所属簇的圆内', () => {
    const a = buildTopoModel(topo());
    const b = buildTopoModel(topo());
    expect(a.docs.map((d) => [d.x, d.z])).toEqual(b.docs.map((d) => [d.x, d.z]));
    for (const d of a.docs) {
      const c = a.clusters[d.c];
      expect(Math.hypot(d.x - c.x, d.z - c.z)).toBeLessThanOrEqual(c.r);
    }
  });

  it('同一项目的簇排在一起，簇之间不重叠', () => {
    const m = buildTopoModel(topo());
    for (let i = 0; i < m.clusters.length; i += 1) {
      for (let j = i + 1; j < m.clusters.length; j += 1) {
        const A = m.clusters[i];
        const B = m.clusters[j];
        expect(Math.hypot(A.x - B.x, A.z - B.z)).toBeGreaterThanOrEqual(A.r + B.r);
      }
    }
    expect(m.blocks.map((b) => b.project)).toEqual(['a', 'b']);
    expect(m.blocks[0].total).toBe(49);
  });

  it('关系索引：悬空链接丢掉，显式和语义分开，提及双向可查', () => {
    const m = buildTopoModel(topo());
    expect(m.explicit).toHaveLength(3);
    expect(m.semantic).toHaveLength(1);
    const d1 = m.docIndex.get('d1') as number;
    expect(m.inn[d1].length).toBe(2);
    expect(m.out[d1].length).toBe(1);
    const nats = m.entIndex.get(7) as number;
    expect(m.entDocs[nats].length).toBe(2);
    expect(m.docs[m.docIndex.get('d3') as number].health).toBe('big');
    expect(m.docs[m.docIndex.get('d5') as number].health).toBe('error');
  });

  it('实体落在平面内，彼此不压在一起', () => {
    const m = buildTopoModel(topo());
    for (const e of m.ents) {
      expect(Math.abs(e.x)).toBeLessThanOrEqual(m.pw / 2);
      expect(Math.abs(e.z)).toBeLessThanOrEqual(m.pd / 2);
    }
    const [a, b] = m.ents;
    expect(Math.hypot(a.x - b.x, a.z - b.z)).toBeGreaterThan(20);
  });

  it('选中时点亮谁：文档 → 引用它的、它引用的、它提到的实体、所属主题', () => {
    const m = buildTopoModel(topo());
    expect([...neighborKeys(m, 'd:d1')].sort()).toEqual(['c:a/design', 'd:d1', 'd:d2', 'd:d4', 'e:7'].sort());
    expect([...neighborKeys(m, 'e:7')].sort()).toEqual(['d:d1', 'd:d2', 'e:7']);
    expect(neighborKeys(m, 'c:a/design').has('d:d3')).toBe(true);
    expect([...neighborKeys(m, 'd:nope')]).toEqual(['d:nope']);
  });
});

describe('投影', () => {
  const cam = defaultCamera();

  it('远处的点在屏幕上更高、更小；高层的点更高、更大', () => {
    const near = project(cam, 800, 600, 0, 0, 200);
    const far = project(cam, 800, 600, 0, 0, -200);
    expect(far.y).toBeLessThan(near.y);
    expect(far.s).toBeLessThan(near.s);
    const upper = project(cam, 800, 600, 0, layerY(1), 0);
    const base = project(cam, 800, 600, 0, layerY(0), 0);
    expect(upper.y).toBeLessThan(base.y);
    expect(upper.s).toBeGreaterThan(base.s);
    expect(layerY(1) - layerY(0)).toBe(LAYER_GAP);
  });

  it('俯视：三层重合成一张平面图，没有透视', () => {
    const top = { ...cam, flat: 1 };
    const a = project(top, 800, 600, 120, layerY(1), -80);
    const b = project(top, 800, 600, 120, layerY(-1), -80);
    expect(a.x).toBeCloseTo(b.x, 6);
    expect(a.y).toBeCloseTo(b.y, 6);
    expect(a.s).toBeCloseTo(b.s, 6);
    expect(planeSquash(top)).toBeCloseTo(1, 6);
    expect(planeSquash(cam)).toBeLessThan(1);
  });

  it('适应视图：可见的层落进画布并避开上下留白', () => {
    const insets = { top: 58, bottom: 16, side: 28 };
    const layers = { topic: true, doc: true, ent: true };
    const fitted = fitCamera({ pw: 800, pd: 600 }, cam, 900, 700, layers, insets);
    const corners: { x: number; y: number }[] = [];
    for (const lv of [1, 0, -1]) {
      for (const [a, b] of [
        [-1, -1],
        [1, -1],
        [1, 1],
        [-1, 1],
      ]) {
        corners.push(project(fitted, 900, 700, a * 400, layerY(lv), b * 300));
      }
    }
    expect(Math.min(...corners.map((p) => p.x))).toBeGreaterThanOrEqual(insets.side - 1);
    expect(Math.max(...corners.map((p) => p.x))).toBeLessThanOrEqual(900 - insets.side + 1);
    expect(Math.min(...corners.map((p) => p.y))).toBeGreaterThanOrEqual(insets.top - 1);
    expect(Math.max(...corners.map((p) => p.y))).toBeLessThanOrEqual(700 - insets.bottom + 1);
    // 画布还没有尺寸时不算，原样返回一个复位的相机。
    expect(fitCamera({ pw: 800, pd: 600 }, cam, 0, 0, layers, insets).zoom).toBe(1);
  });

  it('以鼠标为中心缩放：鼠标下的点不动；俯角有上下限', () => {
    const before = project(cam, 800, 600, 100, 0, 50);
    const zoomed = zoomAt(cam, 800, 600, before.x, before.y, 1.5);
    const after = project(zoomed, 800, 600, 100, 0, 50);
    expect(after.x).toBeCloseTo(before.x, 4);
    expect(after.y).toBeCloseTo(before.y, 4);
    expect(clampPitch(9)).toBe(PITCH_MAX);
  });
});

describe('拾取与点亮', () => {
  it('类型色位：已知类型固定，空类型没有色位，未知类型稳定散列', () => {
    expect(typeSlot('design', 7)).toBe(0);
    expect(typeSlot('Plan', 7)).toBe(1);
    expect(typeSlot('', 7)).toBe(-1);
    expect(typeSlot('whatever', 7)).toBe(typeSlot('whatever', 7));
  });

  it('文档和实体优先于主题的大圆', () => {
    const hits: Hit[] = [
      { k: 'c:a/design', x: 100, y: 100, r: 60 },
      { k: 'd:d1', x: 110, y: 100, r: 8 },
    ];
    expect(pickHit(hits, 112, 101)).toBe('d:d1');
    expect(pickHit(hits, 140, 100)).toBe('c:a/design');
    expect(pickHit(hits, 400, 400)).toBeNull();
  });

  it('悬停优先于选中；都没有但在回放检索时点亮命中和经过的实体', () => {
    const m = buildTopoModel(topo());
    expect(focusOf(m, { sel: 'd:d4', hover: 'e:7', trace: null })?.f).toBe('e:7');
    expect(focusOf(m, { sel: null, hover: null, trace: null })).toBeNull();
    const f = focusOf(m, {
      sel: null,
      hover: null,
      trace: { hits: [{ docId: 'd2', score: 1 }], entityIds: [8], origin: null },
    });
    expect(f?.f).toBeNull();
    expect([...(f?.set ?? [])].sort()).toEqual(['d:d2', 'e:8']);
  });

  it('图例分组跟着着色走', () => {
    expect(docGroup('type', { doc_type: ' plan ', health: 'ok' })).toBe('plan');
    expect(docGroup('health', { doc_type: 'plan', health: 'big' })).toBe('big');
    expect(docGroup('heat', { doc_type: 'plan', health: 'big' })).toBe('');
  });

  it('关系网的邻居按关系开关过滤；标签去掉扩展名', () => {
    const m = buildTopoModel(topo());
    const all = radialNeighbors(m, 'd:d1', { explicit: true, mention: true }).map((n) => n.k);
    expect(all.sort()).toEqual(['d:d2', 'd:d4', 'e:7']);
    expect(radialNeighbors(m, 'd:d1', { explicit: false, mention: true }).map((n) => n.k)).toEqual(['e:7']);
    expect(radialNeighbors(m, 'e:7', { explicit: true, mention: false })).toEqual([]);
    expect(nodeLabel(m, 'd:d1')).toBe('hub');
    expect(nodeLabel(m, 'e:8')).toBe('Go');
  });
});

describe('文档显示名', () => {
  it('只取路径最后一段；没有相对路径时退回 source', () => {
    expect(docBaseName('aranea-agents/design/37-knowledge.design.md')).toBe('37-knowledge.design.md');
    expect(docBaseName('', 'x/y/a.md')).toBe('a.md');
    expect(docBaseName('note.md')).toBe('note.md');
    expect(docBaseName('', '')).toBe('');
  });

  it('图上的标签去扩展名；README 这类到处都有的名字带上所在目录', () => {
    expect(docLabel({ name: 'x', rel_path: 'aranea-agents/design/37-knowledge.design.md' })).toBe(
      '37-knowledge.design',
    );
    expect(docLabel({ name: 'REVIEW.md', rel_path: 'HotCraftFlow/design/systems/review/REVIEW.md' })).toBe(
      'review/REVIEW',
    );
    expect(docLabel({ name: 'index.html', rel_path: 'index.html' })).toBe('index');
  });

  it('旧接口给的整条路径也收成文件名', () => {
    const t = topologyFromGraph(
      [{ doc_id: 'a', name: 'p/design/a.md', rel_path: 'p/design/a.md', doc_type: 'design', cluster: '' }] as never,
      [],
    );
    expect(t.docs[0].name).toBe('a.md');
  });
});

describe('逐级下钻', () => {
  it('分簇深度跟着目录范围走，和后端同规', () => {
    expect(clusterDepthOf('')).toBe(2);
    expect(clusterDepthOf('a')).toBe(2);
    expect(clusterDepthOf('a/b')).toBe(3);
    expect(clusterDepthOf('/a/b/c/')).toBe(4);
    expect(clusterKeyOfPath('a/b/c/d.md', 3)).toBe('a/b/c');
    expect(clusterKeyOfPath('a/b/d.md', 3)).toBe('a/b');
    expect(clusterKeyOfPath('a/b/c/d.md', 9)).toBe('a/b/c');
    expect(clusterKeyOfPath('d.md', 3)).toBe('');
  });

  it('簇标题按深度拆成块名和簇名；簇键就是块本身时簇名为空', () => {
    expect(clusterProject('a/design')).toBe('a');
    expect(clusterSub('a/design')).toBe('design');
    expect(clusterProject('a')).toBe('a');
    expect(clusterSub('a')).toBe('');
    expect(clusterProject('a/design/ui', 3)).toBe('a/design');
    expect(clusterSub('a/design/ui', 3)).toBe('ui');
    expect(clusterProject('a/design', 3)).toBe('a/design');
    expect(clusterSub('a/design', 3)).toBe('');
  });

  it('面包屑：每一级的名字和对应的范围', () => {
    expect(scopeCrumbs('')).toEqual([]);
    expect(scopeCrumbs('a/design/ui')).toEqual([
      { name: 'a', prefix: 'a' },
      { name: 'design', prefix: 'a/design' },
      { name: 'ui', prefix: 'a/design/ui' },
    ]);
  });

  it('下钻后的模型：子目录各成一簇，同属一个块', () => {
    const t = topo();
    t.cluster_depth = 3;
    t.clusters = [
      { key: 'a/design/ui', doc_count: 20, loaded: 1 },
      { key: 'a/design/api', doc_count: 6, loaded: 1 },
      { key: 'a/design', doc_count: 3, loaded: 1 },
    ];
    t.docs = t.docs.slice(0, 3);
    t.docs[0].cluster = 'a/design/ui';
    t.docs[1].cluster = 'a/design/api';
    t.docs[2].cluster = 'a/design';
    const m = buildTopoModel(t);
    expect(m.depth).toBe(3);
    expect(m.blocks.map((b) => b.project)).toEqual(['a/design']);
    expect(m.blocks[0].label).toBe('a/design  29');
    expect(m.clusters.map((c) => c.sub)).toEqual(['ui', 'api', '']);
  });

  it('旧接口降级时也按下一级目录分簇', () => {
    const n = (id: string, rel: string) => ({ doc_id: id, name: rel, rel_path: rel, doc_type: '', cluster: '' });
    const t = topologyFromGraph(
      [
        n('1', 'p/design/ui/a.md'),
        n('2', 'p/design/api/b.md'),
        n('3', 'p/design/c.md'),
        n('4', 'p/plan/d.md'),
      ] as never,
      [],
      { pathPrefix: 'p/design' },
    );
    expect(t.cluster_depth).toBe(3);
    expect(t.clusters.map((c) => c.key).sort()).toEqual(['p/design', 'p/design/api', 'p/design/ui']);
  });
});

describe('模型上的对象定位', () => {
  it('对象键 → 种类和下标；不在模型里返回 null', () => {
    const m = buildTopoModel(topo());
    expect(nodeRef(m, 'd:d4')).toEqual({ kind: 'd', i: 3 });
    expect(nodeRef(m, 'e:8')).toEqual({ kind: 'e', i: 1 });
    expect(nodeRef(m, 'c:a/plan')).toEqual({ kind: 'c', i: 1 });
    expect(nodeRef(m, 'd:nope')).toBeNull();
    expect(nodeRef(m, null)).toBeNull();
    expect(m.dkeys[3]).toBe('d:d4');
    expect(m.ekeys).toEqual(['e:7', 'e:8']);
    expect(m.docs[0].label).toBe('hub');
  });

  it('世界坐标：文档在文档层、实体在实体层、簇在主题层', () => {
    const m = buildTopoModel(topo());
    expect(nodeWorldPos(m, 'd:d1')).toEqual({ x: m.docs[0].x, z: m.docs[0].z, layer: 'doc' });
    expect(nodeWorldPos(m, 'e:7')?.layer).toBe('ent');
    expect(nodeWorldPos(m, 'c:b/design')?.layer).toBe('topic');
    expect(nodeWorldPos(m, 'x:1')).toBeNull();
  });
});

describe('绘制', () => {
  const pal: TopoPalette = {
    types: ['#1', '#2', '#3', '#4', '#5', '#6', '#7', '#8'],
    other: '#o',
    ent: '#e',
    topic: '#t',
    plane: '#p',
    link: '#l',
    trace: '#r',
    accent: '#a',
    warn: '#w',
    danger: '#d',
    info: '#i',
    text0: '#0',
    text1: '#1t',
    text3: '#3t',
    bg: '#b',
    heat0: '#h',
    font: 'sans',
    mono: 'mono',
  };
  const titles = { topic: '主题', doc: '文档', ent: '实体', self: '本级文件', root: '根目录' };

  function mockCtx() {
    const calls: Record<string, number> = {};
    const count = (n: string) => () => {
      calls[n] = (calls[n] ?? 0) + 1;
    };
    const noop = () => undefined;
    const ctx = {
      beginPath: count('beginPath'),
      moveTo: count('moveTo'),
      lineTo: noop,
      closePath: noop,
      arc: count('arc'),
      ellipse: noop,
      rect: noop,
      roundRect: noop,
      bezierCurveTo: noop,
      fill: count('fill'),
      stroke: count('stroke'),
      fillText: count('fillText'),
      setLineDash: noop,
      measureText: (t: string) => ({ width: t.length * 6 }),
    };
    return { ctx: ctx as unknown as CanvasRenderingContext2D, calls };
  }

  /** 600 篇、6 个簇、900 条显式链接、30 个实体、1,800 条提及。 */
  function bigTopo(): CollectionTopology {
    const types = ['design', 'plan', 'review', 'guide'];
    const docs = Array.from({ length: 600 }, (_, i) => ({
      doc_id: `d${i}`,
      name: `n${i}.md`,
      rel_path: `p${i % 3}/k${i % 2}/n${i}.md`,
      doc_type: types[i % 4],
      status: 'indexed',
      cluster: `p${i % 3}/k${i % 2}`,
      chunk_count: 5,
      size_bytes: 1,
      updated_at: '',
      in: i % 7,
      out: 1,
      entities: 3,
    }));
    const clusters = [0, 1, 2].flatMap((p) => [0, 1].map((k) => ({ key: `p${p}/k${k}`, doc_count: 100, loaded: 100 })));
    const links = Array.from({ length: 900 }, (_, i) => ({
      source: `d${i % 600}`,
      target: `d${(i * 7 + 3) % 600}`,
      type: 'explicit',
    }));
    const entities = Array.from({ length: 30 }, (_, j) => ({ id: j + 1, name: `E${j}`, type: 'tech', doc_count: 60 }));
    const mentions = docs.flatMap((d, i) =>
      [0, 1, 2].map((q) => ({ doc_id: d.doc_id, entity_id: ((i + q * 11) % 30) + 1, mentions: 1 })),
    );
    return {
      clusters,
      docs,
      entities,
      links,
      mentions,
      totals: {
        docs: 600,
        entities: 30,
        mentions: 1800,
        explicit: 900,
        co_occur: 0,
        semantic: 0,
        isolated: 0,
        no_explicit: 0,
      },
      cluster_depth: 2,
    };
  }

  function view(over: Partial<TopoViewState> = {}): TopoViewState {
    return {
      cam: fitCamera(
        { pw: 900, pd: 700 },
        defaultCamera(),
        1200,
        800,
        { topic: true, doc: true, ent: true },
        { top: 58, bottom: 16, side: 28 },
      ),
      layers: { topic: true, doc: true, ent: true },
      rel: { explicit: true, mention: true, semantic: false },
      color: 'type',
      hidden: new Set(),
      labels: false,
      sel: null,
      hover: null,
      trace: null,
      ...over,
    };
  }

  it('同一种样式攒成一批：六百个点、两千多条线只用几十次描边和填充', () => {
    const m = buildTopoModel(bigTopo());
    const { ctx, calls } = mockCtx();
    const hits = paintTopology(ctx, 1200, 800, m, view(), pal, titles);
    expect(calls.arc).toBeGreaterThanOrEqual(600); // 每篇文档都画了
    // 逐个画要 600 次填充（点）+ 2,700 次描边（线）；分批以后是两位数。
    expect((calls.fill ?? 0) + (calls.stroke ?? 0)).toBeLessThan(60);
    expect(hits.filter((h) => h.k[0] === 'd')).toHaveLength(600);
    expect(hits.filter((h) => h.k[0] === 'e')).toHaveLength(30);
    expect(hits.filter((h) => h.k[0] === 'c')).toHaveLength(6);
  });

  it('省略画法少画全量提及线和网格，点和可点的对象一个不少', () => {
    const m = buildTopoModel(bigTopo());
    const full = mockCtx();
    paintTopology(full.ctx, 1200, 800, m, view(), pal, titles);
    const fast = mockCtx();
    const hits = paintTopology(fast.ctx, 1200, 800, m, view({ fast: true }), pal, titles);
    expect(fast.calls.stroke).toBeLessThan(full.calls.stroke);
    expect(fast.calls.moveTo).toBeLessThan(full.calls.moveTo - 1800); // 1,800 条提及线没画
    expect(fast.calls.arc).toBe(full.calls.arc);
    expect(hits).toHaveLength(636);
  });

  it('画布外的对象不画也不可点', () => {
    const m = buildTopoModel(bigTopo());
    const v = view();
    v.cam = { ...v.cam, panX: v.cam.panX + 5000 };
    const { ctx, calls } = mockCtx();
    const hits = paintTopology(ctx, 1200, 800, m, v, pal, titles);
    expect(calls.arc ?? 0).toBe(0);
    expect(hits).toHaveLength(0);
  });

  it('选中一篇：只点亮和它相关的连线，其余的点变暗但仍在', () => {
    const m = buildTopoModel(bigTopo());
    const { ctx, calls } = mockCtx();
    const hits = paintTopology(ctx, 1200, 800, m, view({ sel: 'd:d0' }), pal, titles);
    expect(hits.filter((h) => h.k[0] === 'd')).toHaveLength(600);
    expect((calls.fill ?? 0) + (calls.stroke ?? 0)).toBeLessThan(80);
  });

  it('一帧里的投影器和逐点投影结果一致', () => {
    const cam = { ...defaultCamera(), zoom: 1.3, panX: 12, panY: -7 };
    const pr = makeProjector(cam, 1000, 700);
    const out = new Float32Array(3);
    pr.into(out, 0, 120, 390, -80);
    const p = project(cam, 1000, 700, 120, 390, -80);
    expect(out[0]).toBeCloseTo(p.x, 2);
    expect(out[1]).toBeCloseTo(p.y, 2);
    expect(out[2]).toBeCloseTo(p.s, 4);
    expect(pr.point(120, 390, -80)).toEqual(p);
  });

  it('拾取返回整条记录，悬停卡片用它的位置', () => {
    const hits: Hit[] = [
      { k: 'c:a', x: 100, y: 100, r: 60, ry: 30 },
      { k: 'd:1', x: 110, y: 100, r: 8 },
    ];
    expect(pickHitFull(hits, 112, 101)).toEqual(hits[1]);
    expect(pickHitFull(hits, 150, 100)?.k).toBe('c:a');
    expect(pickHitFull(hits, 400, 400)).toBeNull();
    expect(pickHit(hits, 112, 101)).toBe('d:1');
  });
});

describe('层间距', () => {
  it('跟着平面大小走：全库用上限，小范围时层挨得近', () => {
    expect(layerGapFor(900, 700)).toBe(LAYER_GAP);
    expect(layerGapFor(300, 220)).toBe(LAYER_GAP_MIN);
    expect(layerGapFor(600, 400)).toBe(276);
    expect(layerY(1, 200)).toBe(200);
    expect(layerY(-1)).toBe(-LAYER_GAP);
    expect(buildTopoModel(topo()).gap).toBeGreaterThanOrEqual(LAYER_GAP_MIN);
  });
});
