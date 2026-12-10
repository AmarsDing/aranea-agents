/**
 * 知识库分层拓扑的数据形状（2026-12-08 界面重设计）。
 * 与后端 GET /v1/knowledge/collections/{id}/topology 的 JSON 一一对应（snake_case 直通）。
 */

/** 目录簇：rel_path 的前两段目录。 */
export type TopoCluster = {
  /** 形如 "项目/类型"；只有一级目录时取一级；根目录文件为空串。 */
  key: string;
  doc_count: number;
  loaded: number;
};

export type TopoDoc = {
  doc_id: string;
  name: string;
  rel_path: string;
  doc_type: string;
  status: string;
  error_message?: string;
  cluster: string;
  chunk_count: number;
  size_bytes: number;
  updated_at: string;
  /** 被多少篇文档显式链接。 */
  in: number;
  /** 显式链接了多少篇文档。 */
  out: number;
  entities: number;
};

export type TopoEntity = {
  id: number;
  name: string;
  type: string;
  doc_count: number;
};

export type TopoLink = {
  source: string;
  target: string;
  /** explicit | semantic */
  type: string;
};

export type TopoMention = {
  doc_id: string;
  entity_id: number;
  mentions: number;
};

export type TopoTotals = {
  docs: number;
  entities: number;
  mentions: number;
  explicit: number;
  co_occur: number;
  semantic: number;
  isolated: number;
  no_explicit: number;
};

export type CollectionTopology = {
  clusters: TopoCluster[];
  docs: TopoDoc[];
  entities: TopoEntity[];
  links: TopoLink[];
  mentions: TopoMention[];
  totals: TopoTotals;
  /** 这次按目录的前几段分的簇：全库是 2，目录范围每深一级加 1（逐级下钻）。 */
  cluster_depth: number;
  /** 后端还没有拓扑接口时，用旧图谱接口在前端拼出主题和文档两层；此时没有实体层，部分总数未知（-1）。 */
  degraded?: boolean;
};

export type TopologyQuery = {
  pathPrefix?: string;
  docsPerCluster?: number;
  entityLimit?: number;
  expand?: string[];
  include?: string[];
};

/** 文档表上的三个数字。 */
export type DocStat = { in: number; out: number; entities: number };

export type DocEntityRef = { id: number; name: string; type: string; mentions: number };

/** 画布上一个对象的键：d:<文档 id> / e:<实体 id> / c:<簇键>。 */
export type NodeKey = string;

export const docKey = (id: string): NodeKey => `d:${id}`;
export const entKey = (id: number): NodeKey => `e:${id}`;
export const clusterKey = (key: string): NodeKey => `c:${key}`;

export function parseNodeKey(k: NodeKey): { kind: 'd' | 'e' | 'c'; id: string } | null {
  if (!k || k[1] !== ':') return null;
  const kind = k[0];
  if (kind !== 'd' && kind !== 'e' && kind !== 'c') return null;
  return { kind, id: k.slice(2) };
}

export type DocHealth = 'ok' | 'nolink' | 'big' | 'error';

/** 分段数超过这个值算「分段过多」（体检里的 oversize 同一口径的前端近似）。 */
export const BIG_CHUNK_THRESHOLD = 300;

export function docHealth(d: Pick<TopoDoc, 'status' | 'chunk_count' | 'in' | 'out'>): DocHealth {
  if (d.status === 'error') return 'error';
  if (d.chunk_count > BIG_CHUNK_THRESHOLD) return 'big';
  if (d.in + d.out === 0) return 'nolink';
  return 'ok';
}

/** 目录范围对应的分簇深度，和后端 topologyClusterDepth 同规：全库和一级目录是 2，再往下每级加 1。 */
export function clusterDepthOf(prefix: string): number {
  const segs = (prefix || '').split('/').filter(Boolean).length;
  return Math.max(2, segs + 1);
}

/**
 * 簇所属的块（同一块的簇排在一起，共用一个标题）：簇键的前 depth-1 段。
 * 全库视图（depth 2）就是第一段（项目）；下钻到 a/b 后（depth 3）是 a/b 本身。根目录为空串。
 */
export function clusterProject(key: string, depth = 2): string {
  const segs = key.split('/').filter(Boolean);
  return segs.slice(0, Math.max(1, depth - 1)).join('/');
}

/** 簇在块内的名字：簇键里块之后的那一段；簇键就是块本身时（文件直接放在这一级）返回空串。 */
export function clusterSub(key: string, depth = 2): string {
  const segs = key.split('/').filter(Boolean);
  return segs.slice(Math.max(1, depth - 1)).join('/');
}

/** 目录范围的面包屑：每一级的名字和它对应的范围前缀。 */
export function scopeCrumbs(prefix: string): { name: string; prefix: string }[] {
  const segs = (prefix || '').split('/').filter(Boolean);
  return segs.map((name, i) => ({ name, prefix: segs.slice(0, i + 1).join('/') }));
}

/** 与后端 topologyDocName 同规：路径的最后一段。目录同步的库里 source 就是整条相对路径，不能直接当名字。 */
export function docBaseName(relPath: string, fallback = ''): string {
  const clean = (s: string) =>
    (s || '')
      .trim()
      .replace(/\\/g, '/')
      .replace(/^\/+|\/+$/g, '');
  const p = clean(relPath) || clean(fallback);
  return p.slice(p.lastIndexOf('/') + 1);
}

const GENERIC_STEMS = new Set(['readme', 'index', 'review', 'changelog', 'agents', 'skill', 'todo', 'notes']);

/**
 * 图上的文档标签：去掉扩展名的文件名。
 * README / index / REVIEW 这类到处都有的名字单看分不清是哪一篇，前面带上所在目录。
 */
export function docLabel(d: { name: string; rel_path: string }): string {
  const base = docBaseName(d.rel_path, d.name);
  const stem = base.replace(/\.(md|markdown|html?|txt)$/i, '');
  if (!GENERIC_STEMS.has(stem.toLowerCase())) return stem;
  const segs = (d.rel_path || '').replace(/\\/g, '/').split('/').filter(Boolean);
  return segs.length >= 2 ? `${segs[segs.length - 2]}/${stem}` : stem;
}

/** 与后端 topologyClusterKeyAt 同规：rel_path 的前 depth 段目录（文件名不算）；目录层数不够时用所在目录。 */
export function clusterKeyOfPath(relPath: string, depth = 2): string {
  const p = (relPath || '')
    .trim()
    .replace(/\\/g, '/')
    .replace(/^\/+|\/+$/g, '');
  if (!p || depth <= 0) return '';
  const dirs = p.split('/').slice(0, -1);
  return dirs.slice(0, depth).join('/');
}
