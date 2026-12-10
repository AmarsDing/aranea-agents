/**
 * 检索测试 → 图谱的命中路径（纯函数）。
 *
 * 「带出的实体」的口径：命中的几篇文档里，至少两篇都提到的实体，或者名字直接出现在问题里的实体。
 * 这是事后从命中结果算出来的，用来解释这几篇为什么相关；它不是检索链路内部图扩展的原始轨迹。
 */
import type { DocEntityRef } from './topology/types';

export type SharedEntity = {
  id: number;
  name: string;
  type: string;
  /** 命中文档里有几篇提到它。 */
  docs: number;
  /** 名字出现在问题里。 */
  inQuery: boolean;
};

/** 命中分段 → 去重后的命中文档（保持名次，分数取该文档最高的一段）。 */
export function uniqueHitDocs(
  chunks: readonly { doc_id: string; score: number }[],
): { docId: string; score: number }[] {
  const out: { docId: string; score: number }[] = [];
  const at = new Map<string, number>();
  for (const c of chunks) {
    if (!c.doc_id) continue;
    const i = at.get(c.doc_id);
    const score = Number(c.score) || 0;
    if (i == null) {
      at.set(c.doc_id, out.length);
      out.push({ docId: c.doc_id, score });
    } else if (score > out[i].score) {
      out[i].score = score;
    }
  }
  return out;
}

export function rankSharedEntities(byDoc: Record<string, DocEntityRef[]>, query: string, limit = 10): SharedEntity[] {
  const q = query.trim().toLowerCase();
  const m = new Map<number, SharedEntity>();
  for (const list of Object.values(byDoc)) {
    const seen = new Set<number>();
    for (const e of list ?? []) {
      if (seen.has(e.id)) continue;
      seen.add(e.id);
      const cur = m.get(e.id);
      if (cur) cur.docs += 1;
      else {
        const name = (e.name || '').trim();
        // 单个字符的实体名在问题里几乎总能撞上，不算「出现在问题里」。
        const inQuery = name.length >= 2 && q.includes(name.toLowerCase());
        m.set(e.id, { id: e.id, name, type: e.type || '', docs: 1, inQuery });
      }
    }
  }
  return [...m.values()]
    .filter((e) => e.docs >= 2 || e.inQuery)
    .sort((a, b) => Number(b.inQuery) - Number(a.inQuery) || b.docs - a.docs || a.name.localeCompare(b.name))
    .slice(0, Math.max(0, limit));
}
