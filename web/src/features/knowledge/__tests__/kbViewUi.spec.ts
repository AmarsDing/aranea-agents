// 知识库页的纯函数：视图解析、文档表取行 / 筛选 / 排序、目录篇数、命中路径。
import { describe, expect, it } from 'vitest';
import {
  buildDocRows,
  directNeighborhood,
  dirDocCounts,
  docIcon,
  docStatusTone,
  docTypeCounts,
  filterDocRows,
  normalizePrefix,
  parseGovSection,
  parseKbView,
  rowToTreeNode,
  shortDate,
  sortDocRows,
} from '../kbViewUi';
import { rankSharedEntities, uniqueHitDocs } from '../hitTrace';
import type { KnowledgeDocument } from '../types';

function doc(id: string, rel: string, extra: Partial<KnowledgeDocument> = {}): KnowledgeDocument {
  return {
    id,
    collection_id: 'v1',
    source: rel.slice(rel.lastIndexOf('/') + 1) || id,
    rel_path: rel,
    status: 'indexed',
    chunk_count: 1,
    size_bytes: 100,
    doc_type: 'design',
    updated_at: '2026-12-01T00:00:00Z',
    tags: [],
    summary: '',
    ...extra,
  } as KnowledgeDocument;
}

const docs = [
  doc('a', 'p/design/a.md', { chunk_count: 5, updated_at: '2026-12-03T00:00:00Z' }),
  doc('b', 'p/design/sub/b.md', { chunk_count: 2, doc_type: 'plan' }),
  doc('c', 'p/plan/c.html', { status: 'error', error_message: 'x', doc_type: '' }),
  doc('d', '', { source: 'upload.pdf' }),
];

describe('视图解析', () => {
  it('不认识的值回到默认视图', () => {
    expect(parseKbView('graph')).toBe('graph');
    expect(parseKbView('nope')).toBe('docs');
    expect(parseKbView(undefined)).toBe('docs');
    expect(parseGovSection('merge')).toBe('merge');
    expect(parseGovSection(['x'])).toBe('lint');
  });
});

describe('文档表', () => {
  it('前缀归一：去首尾斜杠再补尾斜杠，空就是整库', () => {
    expect(normalizePrefix('/p/design/')).toBe('p/design/');
    expect(normalizePrefix('p\\design')).toBe('p/design/');
    expect(normalizePrefix('')).toBe('');
  });

  it('取当前目录含子目录的文档；目录边界不误中', () => {
    const rows = buildDocRows(docs, 'p/design', null);
    expect(rows.map((r) => r.id)).toEqual(['a', 'b']);
    expect(rows[0].subDir).toBe('');
    expect(rows[1].subDir).toBe('sub');
    // "p/des" 不是 "p/design" 的上级目录
    expect(buildDocRows(docs, 'p/des', null)).toEqual([]);
  });

  it('整库：没有路径的上传文档也在，名字用 source', () => {
    const rows = buildDocRows(docs, '', null);
    expect(rows).toHaveLength(4);
    const up = rows.find((r) => r.id === 'd');
    expect(up?.name).toBe('upload.pdf');
    expect(rows.find((r) => r.id === 'a')?.subDir).toBe('p/design');
  });

  it('后端给了统计就填数字（没出现的文档是 0），没给就是 null', () => {
    const withStats = buildDocRows(docs, '', { a: { in: 3, out: 1, entities: 9 } });
    expect(withStats.find((r) => r.id === 'a')).toMatchObject({ inLinks: 3, outLinks: 1, entities: 9 });
    expect(withStats.find((r) => r.id === 'b')).toMatchObject({ inLinks: 0, outLinks: 0, entities: 0 });
    expect(buildDocRows(docs, '', null)[0].inLinks).toBeNull();
  });

  it('筛选：关键字、类型、只看失败可以叠加', () => {
    const rows = buildDocRows(docs, '', null);
    expect(filterDocRows(rows, { q: 'SUB', type: null, onlyFailed: false }).map((r) => r.id)).toEqual(['b']);
    expect(filterDocRows(rows, { q: '', type: 'plan', onlyFailed: false }).map((r) => r.id)).toEqual(['b']);
    expect(filterDocRows(rows, { q: '', type: '', onlyFailed: false }).map((r) => r.id)).toEqual(['c']);
    expect(filterDocRows(rows, { q: '', type: null, onlyFailed: true }).map((r) => r.id)).toEqual(['c']);
    expect(filterDocRows(rows, { q: 'a.md', type: null, onlyFailed: true })).toEqual([]);
  });

  it('排序稳定：同值按路径', () => {
    const rows = buildDocRows(docs, '', { a: { in: 1, out: 0, entities: 0 } });
    expect(sortDocRows(rows, { key: 'chunks', dir: -1 })[0].id).toBe('a');
    expect(sortDocRows(rows, { key: 'links', dir: -1 })[0].id).toBe('a');
    expect(sortDocRows(rows, { key: 'name', dir: 1 }).map((r) => r.name)).toEqual([
      'a.md',
      'b.md',
      'c.html',
      'upload.pdf',
    ]);
    const byUpdated = sortDocRows(rows, { key: 'updated', dir: -1 });
    expect(byUpdated[0].id).toBe('a');
    // 其余三篇更新时间相同：按路径排，结果确定
    expect(byUpdated.slice(1).map((r) => r.id)).toEqual(['d', 'b', 'c']);
  });

  it('类型计数：多的在前，没类型的排最后', () => {
    const rows = buildDocRows(docs, '', null);
    expect(docTypeCounts(rows)).toEqual([
      { type: 'design', count: 2 },
      { type: 'plan', count: 1 },
      { type: '', count: 1 },
    ]);
  });

  it('目录篇数含子目录；库根是全部', () => {
    const m = dirDocCounts(docs);
    expect(m.get('')).toBe(4);
    expect(m.get('p/')).toBe(3);
    expect(m.get('p/design/')).toBe(2);
    expect(m.get('p/design/sub/')).toBe(1);
    expect(m.get('p/plan/')).toBe(1);
  });

  it('行 → 既有文件操作要的节点形状', () => {
    const [row] = buildDocRows(docs, 'p/plan', null);
    expect(rowToTreeNode(row)).toMatchObject({
      kind: 'file',
      doc_id: 'c',
      path: 'p/plan/c.html',
      name: 'c.html',
      status: 'error',
    });
  });

  it('状态色调、短日期、图标', () => {
    expect(docStatusTone('indexed')).toBe('ok');
    expect(docStatusTone('error')).toBe('err');
    expect(docStatusTone('pending_vision')).toBe('busy');
    expect(docStatusTone('whatever')).toBe('wait');
    const now = new Date('2026-12-08T10:00:00');
    expect(shortDate('2026-12-03T08:00:00', now)).toBe('12-03');
    expect(shortDate('2025-01-09T08:00:00', now)).toBe('2025-01-09');
    expect(shortDate('', now)).toBe('—');
    expect(docIcon('a.MD')).toBe('description');
    expect(docIcon('a.png')).toBe('image');
    expect(docIcon('a.html')).toBe('code');
  });
});

describe('命中路径', () => {
  it('命中分段去重成文档：保持名次，分数取最高的一段', () => {
    expect(
      uniqueHitDocs([
        { doc_id: 'x', score: 0.5 },
        { doc_id: 'y', score: 0.9 },
        { doc_id: 'x', score: 0.7 },
        { doc_id: '', score: 1 },
      ]),
    ).toEqual([
      { docId: 'x', score: 0.7 },
      { docId: 'y', score: 0.9 },
    ]);
  });

  it('共同实体：至少两篇提到，或名字出现在问题里；问题里出现的排前面', () => {
    const e = (id: number, name: string) => ({ id, name, type: 'tech', mentions: 1 });
    const byDoc = {
      x: [e(1, 'NATS'), e(2, 'Go'), e(3, 'pgvector')],
      y: [e(1, 'NATS'), e(4, 'Redis'), e(1, 'NATS')],
      z: [e(2, 'Go'), e(5, 'A')],
    };
    const out = rankSharedEntities(byDoc, 'pgvector 怎么配', 10);
    expect(out.map((x) => x.name)).toEqual(['pgvector', 'Go', 'NATS']);
    expect(out[0]).toMatchObject({ docs: 1, inQuery: true });
    expect(out.find((x) => x.name === 'NATS')?.docs).toBe(2); // 同一篇里重复出现只算一次
    // 单字符的实体名不算「出现在问题里」
    expect(rankSharedEntities({ x: [e(5, 'A')] }, 'A B C', 10)).toEqual([]);
    expect(rankSharedEntities(byDoc, '', 1)).toHaveLength(1);
  });
});

describe('局部关系', () => {
  const nodes = ['r', 'a', 'b', 'c', 'd'].map((id) => ({ doc_id: id }));
  const edges = [
    { source: 'r', target: 'a', type: 'explicit' },
    { source: 'a', target: 'b', type: 'semantic' },
    { source: 'r', target: 'c', type: 'entity' },
    { source: 'c', target: 'd', type: 'explicit' },
    { source: 'r', target: 'r', type: 'explicit' },
  ];

  it('不画实体共现；只靠共现才连得上的节点一起丢掉', () => {
    const g = directNeighborhood(nodes, edges, 'r', 2);
    expect(g.nodes.map((n) => n.doc_id)).toEqual(['r', 'a', 'b']);
    expect(g.edges.map((e) => e.source + '>' + e.target)).toEqual(['r>a', 'a>b']);
  });

  it('按跳数裁剪；没有任何直接关系时只剩自己', () => {
    expect(directNeighborhood(nodes, edges, 'r', 1).nodes.map((n) => n.doc_id)).toEqual(['r', 'a']);
    expect(directNeighborhood(nodes, [edges[2]], 'r', 3)).toEqual({ nodes: [{ doc_id: 'r' }], edges: [] });
  });
});
