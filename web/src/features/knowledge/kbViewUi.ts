/**
 * 知识库页四个视图共用的纯函数（2026-12-08 界面重设计）：视图枚举、文案键、文档表的取行 / 筛选 / 排序。
 * 不依赖组件和接口，可单测。
 */
import { docStatusTone as sidebarStatusTone } from './useSidebarSelection';
import type { DocStat } from './topology/types';
import type { KnowledgeDocument, VaultTreeNode } from './types';

// ───────── 视图 ─────────

export type KbView = 'docs' | 'graph' | 'hit' | 'gov';
export const KB_VIEWS: readonly KbView[] = ['docs', 'graph', 'hit', 'gov'];

export function parseKbView(v: unknown): KbView {
  return typeof v === 'string' && (KB_VIEWS as readonly string[]).includes(v) ? (v as KbView) : 'docs';
}

export type GovSection = 'lint' | 'review' | 'merge' | 'ingest' | 'guide' | 'compile' | 'source' | 'model';
export const GOV_SECTIONS: readonly { key: GovSection; icon: string; adminOnly?: boolean }[] = [
  { key: 'lint', icon: 'health_and_safety' },
  { key: 'review', icon: 'rate_review' },
  { key: 'merge', icon: 'merge_type' },
  { key: 'ingest', icon: 'filter_alt' },
  { key: 'guide', icon: 'menu_book' },
  { key: 'compile', icon: 'auto_stories' },
  { key: 'source', icon: 'sync' },
  { key: 'model', icon: 'memory', adminOnly: true },
];

export function parseGovSection(v: unknown): GovSection {
  return typeof v === 'string' && GOV_SECTIONS.some((s) => s.key === v) ? (v as GovSection) : 'lint';
}

// ───────── 文案键与色调 ─────────

export const docTypeLabelKey = (t: string) => `kbView.docType.${(t || 'other').trim().toLowerCase() || 'other'}`;
export const entityTypeLabelKey = (t: string) => `kbView.entityType.${(t || 'other').trim().toLowerCase() || 'other'}`;
export const statusLabelKey = (s: string) => `kbView.docs.status.${s || 'unknown'}`;

export type StatusTone = 'ok' | 'busy' | 'wait' | 'err';

/** 文档状态 → 状态点色调；未知状态按「等待」显示，不隐藏。 */
export function docStatusTone(status: string): StatusTone {
  const tone = sidebarStatusTone(status);
  if (tone === 'none') return status === 'pending_vision' ? 'busy' : 'wait';
  return tone;
}

/** ISO 时间 → 表格里的短日期：今年的显示 MM-DD，往年的显示 YYYY-MM-DD；非法输入返回「—」。 */
export function shortDate(iso: string, now = new Date()): string {
  const ms = Date.parse(String(iso || ''));
  if (!Number.isFinite(ms)) return '—';
  const d = new Date(ms);
  const mm = String(d.getMonth() + 1).padStart(2, '0');
  const dd = String(d.getDate()).padStart(2, '0');
  return d.getFullYear() === now.getFullYear() ? `${mm}-${dd}` : `${d.getFullYear()}-${mm}-${dd}`;
}

// ───────── 文档表 ─────────

export type DocRow = {
  id: string;
  /** 文件名（rel_path 末段；非 vault 文档用 source）。 */
  name: string;
  relPath: string;
  /** 相对当前目录的子目录（当前目录下直属文件为空串）。 */
  subDir: string;
  docType: string;
  status: string;
  errorMessage: string;
  chunks: number;
  size: number;
  updatedAt: string;
  visibility: string;
  /** 入链 / 出链 / 实体数；后端没给时为 null（表里显示「—」）。 */
  inLinks: number | null;
  outLinks: number | null;
  entities: number | null;
  doc: KnowledgeDocument;
};

export function normalizePrefix(prefix: string): string {
  const p = (prefix || '').replace(/\\/g, '/').replace(/^\/+|\/+$/g, '');
  return p ? `${p}/` : '';
}

/** 取当前目录（含子目录）下的文档行。prefix 空 = 整库。 */
export function buildDocRows(
  documents: readonly KnowledgeDocument[],
  prefix: string,
  stats: Record<string, DocStat> | null,
): DocRow[] {
  const pre = normalizePrefix(prefix);
  const rows: DocRow[] = [];
  for (const d of documents) {
    const rel = d.rel_path || '';
    if (pre && !rel.startsWith(pre)) continue;
    const base = rel || d.source || d.id;
    const slash = base.lastIndexOf('/');
    const name = slash >= 0 ? base.slice(slash + 1) : base;
    const dir = slash >= 0 ? base.slice(0, slash) : '';
    const st = stats ? stats[d.id] : undefined;
    rows.push({
      id: d.id,
      name,
      relPath: rel,
      subDir: dir.length > pre.length - 1 ? dir.slice(pre.length) : '',
      docType: (d.doc_type || '').trim(),
      status: d.status,
      errorMessage: d.error_message || '',
      chunks: Number(d.chunk_count) || 0,
      size: Number(d.size_bytes) || 0,
      updatedAt: d.updated_at || '',
      visibility: d.visibility || 'collection',
      inLinks: stats ? (st?.in ?? 0) : null,
      outLinks: stats ? (st?.out ?? 0) : null,
      entities: stats ? (st?.entities ?? 0) : null,
      doc: d,
    });
  }
  return rows;
}

export type DocFilter = { q: string; type: string | null; onlyFailed: boolean };

export function filterDocRows(rows: readonly DocRow[], f: DocFilter): DocRow[] {
  const q = f.q.trim().toLowerCase();
  return rows.filter((r) => {
    if (f.onlyFailed && r.status !== 'error') return false;
    if (f.type != null && r.docType !== f.type) return false;
    if (q && !r.name.toLowerCase().includes(q) && !r.relPath.toLowerCase().includes(q)) return false;
    return true;
  });
}

export type DocSortKey = 'name' | 'chunks' | 'links' | 'entities' | 'size' | 'updated';
export type DocSort = { key: DocSortKey; dir: 1 | -1 };

export function sortDocRows(rows: readonly DocRow[], sort: DocSort): DocRow[] {
  const val = (r: DocRow): number | string => {
    switch (sort.key) {
      case 'name':
        return r.name.toLowerCase();
      case 'chunks':
        return r.chunks;
      case 'links':
        return (r.inLinks ?? 0) + (r.outLinks ?? 0);
      case 'entities':
        return r.entities ?? 0;
      case 'size':
        return r.size;
      default:
        return r.updatedAt;
    }
  };
  return [...rows].sort((a, b) => {
    const x = val(a);
    const y = val(b);
    const c = x < y ? -1 : x > y ? 1 : 0;
    // 同值时按路径稳定排序，翻页和重排都不跳。
    return c !== 0 ? c * sort.dir : a.relPath.localeCompare(b.relPath) || a.id.localeCompare(b.id);
  });
}

/** 每种类型有多少篇，多的在前；空类型排最后。 */
export function docTypeCounts(rows: readonly DocRow[]): { type: string; count: number }[] {
  const m = new Map<string, number>();
  for (const r of rows) m.set(r.docType, (m.get(r.docType) ?? 0) + 1);
  return [...m.entries()]
    .map(([type, count]) => ({ type, count }))
    .sort(
      (a, b) => (a.type === '' ? 1 : 0) - (b.type === '' ? 1 : 0) || b.count - a.count || a.type.localeCompare(b.type),
    );
}

/**
 * 每个目录（含子目录）下有多少篇文档：键是带尾斜杠的目录前缀，库根为空串。
 * 目录树用它在每一行右侧显示篇数。
 */
export function dirDocCounts(documents: readonly KnowledgeDocument[]): Map<string, number> {
  const m = new Map<string, number>();
  for (const d of documents) {
    m.set('', (m.get('') ?? 0) + 1);
    const rel = (d.rel_path || '').replace(/\\/g, '/');
    let idx = rel.indexOf('/');
    while (idx >= 0) {
      const key = rel.slice(0, idx + 1);
      m.set(key, (m.get(key) ?? 0) + 1);
      idx = rel.indexOf('/', idx + 1);
    }
  }
  return m;
}

/** 文档行 → 既有文件操作（移动 / 下载 / 删除 / 批量）要的 VaultTreeNode 形状。 */
export function rowToTreeNode(r: DocRow): VaultTreeNode {
  return {
    name: r.name,
    path: r.relPath || r.name,
    kind: 'file',
    doc_id: r.id,
    summary: r.doc.summary || '',
    tags: r.doc.tags || [],
    doc_type: r.docType,
    status: r.status,
    size_bytes: r.size,
    updated_at: r.updatedAt,
    error_message: r.errorMessage,
  };
}

/** 文件名 → 图标。 */
export function docIcon(name: string): string {
  const p = name.toLowerCase();
  if (/\.(md|markdown)$/.test(p)) return 'description';
  if (/\.(png|jpe?g|gif|webp|svg)$/.test(p)) return 'image';
  if (/\.(mp3|wav|ogg|m4a)$/.test(p)) return 'audiotrack';
  if (/\.(mp4|webm|mov)$/.test(p)) return 'movie';
  if (/\.pdf$/.test(p)) return 'picture_as_pdf';
  if (/\.html?$/.test(p)) return 'code';
  return 'insert_drive_file';
}

// ───────── 文档检视：局部关系 ─────────

/**
 * 局部关系图只画显式链接和语义近邻，不画实体共现。
 * 后端的邻域接口按全部连线做 BFS；一篇文档常有上百条实体共现，直接画就是一团毛线。
 * 这里去掉实体共现的边，再从根出发按跳数重新走一遍，丢掉只靠共现才连得上的节点。
 */
export function directNeighborhood<
  N extends { doc_id: string },
  E extends { source: string; target: string; type: string },
>(nodes: readonly N[], edges: readonly E[], rootId: string, hops: number): { nodes: N[]; edges: E[] } {
  const kept = edges.filter((e) => e.type !== 'entity' && e.source !== e.target);
  const adj = new Map<string, string[]>();
  const link = (a: string, b: string) => {
    const list = adj.get(a);
    if (list) list.push(b);
    else adj.set(a, [b]);
  };
  for (const e of kept) {
    link(e.source, e.target);
    link(e.target, e.source);
  }
  const seen = new Set<string>([rootId]);
  let frontier = [rootId];
  for (let h = 0; h < Math.max(1, hops) && frontier.length; h += 1) {
    const next: string[] = [];
    for (const id of frontier) {
      for (const nb of adj.get(id) ?? []) {
        if (!seen.has(nb)) {
          seen.add(nb);
          next.push(nb);
        }
      }
    }
    frontier = next;
  }
  return {
    nodes: nodes.filter((n) => seen.has(n.doc_id)),
    edges: kept.filter((e) => seen.has(e.source) && seen.has(e.target)),
  };
}
