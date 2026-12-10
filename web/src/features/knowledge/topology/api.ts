/**
 * 分层拓扑的三个只读接口（custom JSON 路由，和体检 / 目录那批同一做法）。
 * 后端还没升级时（404 / 405 / 501）拓扑降级：用旧图谱接口在前端拼出主题和文档两层。
 */
import { kratosApi } from '../../../services/axiosHandler';
import { listCollectionGraph } from '../api';
import type { CollectionGraphEdge, CollectionGraphNode } from '../types';
import {
  clusterDepthOf,
  clusterKeyOfPath,
  docBaseName,
  type CollectionTopology,
  type DocEntityRef,
  type DocStat,
  type TopoCluster,
  type TopoDoc,
  type TopoLink,
  type TopologyQuery,
} from './types';

const DEFAULT_DOCS_PER_CLUSTER = 12;
const EXPAND_LIMIT = 800;

function statusOf(err: unknown): number {
  const e = err as { response?: { status?: number }; status?: number } | null;
  return Number(e?.response?.status ?? e?.status ?? 0);
}

/** 这个错误是不是「后端没有这个路由」。 */
export function isRouteMissing(err: unknown): boolean {
  const s = statusOf(err);
  return s === 404 || s === 405 || s === 501;
}

function normalizeTopology(raw: Partial<CollectionTopology> | null | undefined): CollectionTopology {
  const t = raw ?? {};
  return {
    clusters: Array.isArray(t.clusters) ? t.clusters : [],
    // name 一律收成文件名：旧后端和降级路径给的是整条相对路径。
    docs: Array.isArray(t.docs) ? t.docs.map((d) => ({ ...d, name: docBaseName(d.rel_path, d.name) })) : [],
    entities: Array.isArray(t.entities) ? t.entities : [],
    links: Array.isArray(t.links) ? t.links : [],
    mentions: Array.isArray(t.mentions) ? t.mentions : [],
    totals: {
      docs: 0,
      entities: 0,
      mentions: 0,
      explicit: 0,
      co_occur: 0,
      semantic: 0,
      isolated: 0,
      no_explicit: 0,
      ...(t.totals ?? {}),
    },
    // 没带这个字段的是还不会逐级分簇的后端，它总是按前两段分。
    cluster_depth: Number(t.cluster_depth) >= 2 ? Number(t.cluster_depth) : 2,
  };
}

/**
 * 旧图谱接口的结果 → 两层拓扑。选取规则和后端 pickTopologyDocs 一致：
 * 每簇按显式链接数取前几篇，展开的簇取全部，指定文档连同显式邻居必须在。
 */
export function topologyFromGraph(
  nodes: CollectionGraphNode[],
  edges: CollectionGraphEdge[],
  q: TopologyQuery = {},
): CollectionTopology {
  const prefix = (q.pathPrefix || '').replace(/^\/+|\/+$/g, '');
  const scoped = prefix ? nodes.filter((n) => n.rel_path.startsWith(`${prefix}/`)) : nodes;
  const depth = clusterDepthOf(prefix);
  const byId = new Map<string, TopoDoc>();
  for (const n of scoped) {
    byId.set(n.doc_id, {
      doc_id: n.doc_id,
      name: docBaseName(n.rel_path, n.name),
      rel_path: n.rel_path,
      doc_type: n.doc_type,
      status: 'indexed',
      cluster: clusterKeyOfPath(n.rel_path, depth),
      chunk_count: 0,
      size_bytes: 0,
      updated_at: '',
      in: 0,
      out: 0,
      entities: 0,
    });
  }
  const links: TopoLink[] = [];
  for (const e of edges) {
    if (e.type !== 'explicit' && e.type !== 'semantic') continue;
    const s = byId.get(e.source);
    const t = byId.get(e.target);
    if (!s || !t || s === t) continue;
    links.push({ source: e.source, target: e.target, type: e.type });
    if (e.type === 'explicit') {
      s.out += 1;
      t.in += 1;
    }
  }
  const per = Math.max(1, q.docsPerCluster || DEFAULT_DOCS_PER_CLUSTER);
  const expand = new Set((q.expand ?? []).map((k) => k.replace(/^\/+|\/+$/g, '')));
  const groups = new Map<string, TopoDoc[]>();
  for (const d of byId.values()) {
    const list = groups.get(d.cluster);
    if (list) list.push(d);
    else groups.set(d.cluster, [d]);
  }
  const want = new Set<string>();
  for (const [key, list] of groups) {
    list.sort((a, b) => b.in + b.out - (a.in + a.out) || a.rel_path.localeCompare(b.rel_path));
    const n = expand.has(key) ? EXPAND_LIMIT : per;
    list.slice(0, n).forEach((d) => want.add(d.doc_id));
  }
  const include = new Set((q.include ?? []).filter((id) => byId.has(id)));
  include.forEach((id) => want.add(id));
  if (include.size) {
    for (const l of links) {
      if (l.type !== 'explicit') continue;
      if (include.has(l.source)) want.add(l.target);
      if (include.has(l.target)) want.add(l.source);
    }
  }
  const clusters: TopoCluster[] = [];
  const docs: TopoDoc[] = [];
  let noExplicit = 0;
  for (const key of [...groups.keys()].sort()) {
    const list = groups.get(key) ?? [];
    let loaded = 0;
    for (const d of list) {
      if (d.in + d.out === 0) noExplicit += 1;
      if (want.has(d.doc_id)) {
        docs.push(d);
        loaded += 1;
      }
    }
    clusters.push({ key, doc_count: list.length, loaded });
  }
  const picked = new Set(docs.map((d) => d.doc_id));
  return {
    clusters,
    docs,
    entities: [],
    links: links.filter((l) => picked.has(l.source) && picked.has(l.target)),
    mentions: [],
    totals: {
      docs: byId.size,
      entities: -1,
      mentions: -1,
      explicit: links.filter((l) => l.type === 'explicit').length,
      co_occur: -1,
      semantic: links.filter((l) => l.type === 'semantic').length,
      isolated: -1,
      no_explicit: noExplicit,
    },
    cluster_depth: depth,
    degraded: true,
  };
}

export async function getCollectionTopology(collectionId: string, q: TopologyQuery = {}): Promise<CollectionTopology> {
  const params = new URLSearchParams();
  if (q.pathPrefix) params.set('path_prefix', q.pathPrefix);
  if (q.docsPerCluster) params.set('docs_per_cluster', String(q.docsPerCluster));
  if (q.entityLimit) params.set('entity_limit', String(q.entityLimit));
  (q.expand ?? []).forEach((k) => params.append('expand', k));
  (q.include ?? []).forEach((k) => params.append('include', k));
  const qs = params.toString();
  try {
    const res = await kratosApi.get<CollectionTopology>(
      `/v1/knowledge/collections/${encodeURIComponent(collectionId)}/topology${qs ? `?${qs}` : ''}`,
    );
    return normalizeTopology(res.data);
  } catch (err) {
    if (!isRouteMissing(err)) throw err;
    console.warn('[knowledge-topology] 后端没有拓扑接口，降级为两层');
    const g = await listCollectionGraph(collectionId, ['explicit', 'semantic'], '');
    return topologyFromGraph(g.nodes, g.edges, q);
  }
}

/** 库内每篇文档的入链、出链、实体数；后端没有这个接口时返回 null（表格里这三列显示「—」）。 */
export async function getCollectionDocStats(collectionId: string): Promise<Record<string, DocStat> | null> {
  try {
    const res = await kratosApi.get<{ stats?: Record<string, DocStat> }>(
      `/v1/knowledge/collections/${encodeURIComponent(collectionId)}/doc-stats`,
    );
    return res.data?.stats ?? {};
  } catch (err) {
    if (isRouteMissing(err)) return null;
    throw err;
  }
}

/** 给定文档各自提到的实体；后端没有这个接口时返回空表。 */
export async function listDocEntities(
  collectionId: string,
  docIds: string[],
  perDoc = 8,
): Promise<Record<string, DocEntityRef[]>> {
  if (!docIds.length) return {};
  try {
    const res = await kratosApi.post<{ entities?: Record<string, DocEntityRef[]> }>(
      `/v1/knowledge/collections/${encodeURIComponent(collectionId)}/doc-entities`,
      { doc_ids: docIds, per_doc: perDoc },
    );
    return res.data?.entities ?? {};
  } catch (err) {
    if (isRouteMissing(err)) return {};
    throw err;
  }
}
