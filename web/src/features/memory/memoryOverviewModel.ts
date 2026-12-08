/**
 * 记忆页的数据整理：用量汇总、按类型分组、搁置改写按目标归组、最近变化合流、改写差异高亮。
 * 全是纯函数（不碰接口、不碰 i18n），单测在 __tests__/memoryOverviewModel.spec.ts。
 */
import type { MemoryActivityItem, MemoryFact, MemoryFactPendingItem, MemoryWriteLogEntry } from './types';
import { KIND_ORDER, isCanaryFact, kindKey, type MemoryKindKey } from './memoryLabels';

export type MemoryUsageSummary = {
  facts: number;
  recalled: number;
  injected: number;
  cited: number;
  usedFacts: number;
  unusedFacts: number;
};

/** 三段计数求和（排除探活数据）。「用到过」= 被注入过至少一次。 */
export function summarizeUsage(facts: readonly MemoryFact[]): MemoryUsageSummary {
  const real = facts.filter((f) => !isCanaryFact(f));
  let recalled = 0;
  let injected = 0;
  let cited = 0;
  let usedFacts = 0;
  for (const f of real) {
    recalled += Number(f.recalled_count) || 0;
    injected += Number(f.injected_count) || 0;
    cited += Number(f.cited_count) || 0;
    if ((Number(f.injected_count) || 0) > 0) usedFacts += 1;
  }
  return { facts: real.length, recalled, injected, cited, usedFacts, unusedFacts: real.length - usedFacts };
}

export type MemoryKindGroup = { key: MemoryKindKey; items: MemoryFact[] };

/** 按界面类型分组：组按 KIND_ORDER 排，组内按用到次数、再按更新时间倒序。 */
export function groupFactsByKind(facts: readonly MemoryFact[]): MemoryKindGroup[] {
  const map = new Map<MemoryKindKey, MemoryFact[]>();
  for (const f of facts) {
    if (isCanaryFact(f)) continue;
    const key = kindKey(f.fact_kind);
    const list = map.get(key) ?? [];
    list.push(f);
    map.set(key, list);
  }
  const groups: MemoryKindGroup[] = [];
  for (const key of KIND_ORDER) {
    const items = map.get(key);
    if (!items?.length) continue;
    items.sort(
      (a, b) =>
        (Number(b.injected_count) || 0) - (Number(a.injected_count) || 0) ||
        String(b.updated_at ?? '').localeCompare(String(a.updated_at ?? '')),
    );
    groups.push({ key, items });
  }
  return groups;
}

export type PendingGroup = {
  /** 被改的那条记忆；CONTESTED 新增没有目标时用 `new:<id>` */
  targetId: string;
  /** 现在记着的（取最近一个提议里的 prior_body） */
  prior: string;
  items: MemoryFactPendingItem[];
  earliest: number;
  latest: number;
};

/** 搁置的改写按被改的那条记忆归组：提议多的组在前，同样多时新的在前；组内按时间倒序。 */
export function groupPendings(items: readonly MemoryFactPendingItem[]): PendingGroup[] {
  const map = new Map<string, PendingGroup>();
  for (const p of items) {
    const targetId = p.fact_key?.trim() ? p.fact_key.trim() : `new:${p.id}`;
    const g = map.get(targetId) ?? { targetId, prior: '', items: [], earliest: Infinity, latest: 0 };
    g.items.push(p);
    g.earliest = Math.min(g.earliest, p.created_at || 0);
    g.latest = Math.max(g.latest, p.created_at || 0);
    map.set(targetId, g);
  }
  const groups = [...map.values()];
  for (const g of groups) {
    g.items.sort((a, b) => (b.created_at || 0) - (a.created_at || 0));
    g.prior = g.items.find((p) => p.prior_body?.trim())?.prior_body ?? '';
    if (!Number.isFinite(g.earliest)) g.earliest = 0;
  }
  return groups.sort((a, b) => b.items.length - a.items.length || b.latest - a.latest);
}

export type MemoryChangeKind = 'remember' | 'merge' | 'hold' | 'skip' | 'inject' | 'episode' | 'entity';

export type MemoryChangeItem = {
  /** 毫秒时间戳 */
  ts: number;
  kind: MemoryChangeKind;
  text: string;
  /** 补充说明的原文（旧值、原因等），界面再决定怎么包装 */
  detail?: string;
  /** 搁置原因的原值（reasonKey 用） */
  reason?: string;
};

const ACTIVITY_KIND: Record<string, MemoryChangeKind> = {
  fact_extracted: 'remember',
  fact_injected: 'inject',
  episode_recorded: 'episode',
  entity_created: 'entity',
};

const WRITE_KIND: Record<string, MemoryChangeKind> = {
  add: 'remember',
  merge: 'merge',
  pending: 'hold',
  drop: 'skip',
  noop: 'skip',
};

/**
 * 最近变化，按时间倒序合成一条流。
 * 有写入流水（P2 接口）时：记住 / 合并 / 搁置 / 没记都来自流水，再补上动态里的「用到」「情景」「实体」；
 * 没有流水（旧后端）时：动态 + 搁置的改写。
 */
export function buildChangeFeed(
  activity: readonly MemoryActivityItem[],
  pendings: readonly MemoryFactPendingItem[],
  limit = 40,
  writeLog: readonly MemoryWriteLogEntry[] = [],
): MemoryChangeItem[] {
  const out: MemoryChangeItem[] = [];
  const useLog = writeLog.length > 0;
  for (const a of activity) {
    const kind = ACTIVITY_KIND[a.kind];
    const ts = Date.parse(a.ts);
    if (!kind || Number.isNaN(ts)) continue;
    if (useLog && kind === 'remember') continue;
    out.push({ ts, kind, text: a.summary });
  }
  for (const w of writeLog) {
    const kind = WRITE_KIND[w.action];
    const ts = Date.parse(w.ts);
    if (!kind || Number.isNaN(ts)) continue;
    out.push({ ts, kind, text: w.statement, reason: w.action === 'noop' ? 'noop' : w.reason });
  }
  for (const p of useLog ? [] : pendings) {
    if (p.status && p.status !== 'pending') continue;
    out.push({
      ts: (p.created_at || 0) * 1000,
      kind: 'hold',
      text: p.proposed_body || '',
      detail: p.prior_body || '',
      reason: p.adjudicator_reason,
    });
  }
  return out.sort((a, b) => b.ts - a.ts).slice(0, limit);
}

export type DiffPiece = { text: string; changed: boolean };

/** 英文按词、中文按字切分，空白单独成段。 */
function tokenize(text: string): string[] {
  return text.match(/[A-Za-z0-9_'’-]+|\s+|[^\sA-Za-z0-9_'’-]/gu) ?? [];
}

/**
 * 标出提议相对现值改了哪些地方（最长公共子序列）。只标新文本里新增或改动的片段，
 * 用于「想改成」那一行的高亮。文本很长时（> 400 个切片）不做比较，整段当作改动。
 */
export function diffAgainst(prior: string, proposed: string): DiffPiece[] {
  const a = tokenize(prior.toLowerCase());
  const bRaw = tokenize(proposed);
  const b = bRaw.map((t) => t.toLowerCase());
  if (!prior.trim()) return proposed ? [{ text: proposed, changed: true }] : [];
  if (a.length * b.length > 160000) return [{ text: proposed, changed: true }];
  const dp: number[][] = Array.from({ length: a.length + 1 }, () => new Array<number>(b.length + 1).fill(0));
  for (let i = a.length - 1; i >= 0; i -= 1) {
    for (let j = b.length - 1; j >= 0; j -= 1) {
      dp[i][j] = a[i] === b[j] ? dp[i + 1][j + 1] + 1 : Math.max(dp[i + 1][j], dp[i][j + 1]);
    }
  }
  const keep = new Array<boolean>(b.length).fill(false);
  let i = 0;
  let j = 0;
  while (i < a.length && j < b.length) {
    if (a[i] === b[j]) {
      keep[j] = true;
      i += 1;
      j += 1;
    } else if (dp[i + 1][j] >= dp[i][j + 1]) {
      i += 1;
    } else {
      j += 1;
    }
  }
  const pieces: DiffPiece[] = [];
  bRaw.forEach((tok, idx) => {
    // 空白跟着前一段走，避免高亮被空格切碎
    const changed = /^\s+$/.test(tok) ? (pieces.at(-1)?.changed ?? false) : !keep[idx];
    const last = pieces.at(-1);
    if (last && last.changed === changed) last.text += tok;
    else pieces.push({ text: tok, changed });
  });
  return pieces;
}

// ——— 回想视图 ———

export const CONTEXT_SEGMENTS = ['system', 'memory', 'history', 'summary', 'tools', 'task', 'input', 'other'] as const;
export type ContextSegmentKey = (typeof CONTEXT_SEGMENTS)[number];
export type ContextSegment = { key: ContextSegmentKey; tokens: number; pct: number; facts: number; messages: number };

/** 上下文快照的分段键（system.skill、memory.l2_l3、user.input …）归到界面上的几类。 */
export function contextSegmentKey(raw: string): ContextSegmentKey {
  const k = raw.trim().toLowerCase();
  if (k.startsWith('system') || k.startsWith('identity') || k.startsWith('strategy')) return 'system';
  if (k.startsWith('memory') || /^l[234]\b/.test(k)) return 'memory';
  if (k.startsWith('user')) return 'input';
  if (k.startsWith('history') || k.startsWith('message') || k.startsWith('recent')) return 'history';
  if (k.startsWith('summary')) return 'summary';
  if (k.startsWith('tool')) return 'tools';
  if (k.startsWith('l1') || k.startsWith('task')) return 'task';
  return 'other';
}

/** 把快照的 segments_json 汇成固定顺序的几段（占比按 token 估算）。没有内容的段不返回。 */
export function contextSegments(segmentsJson: string | undefined | null): ContextSegment[] {
  let parsed: Record<string, { token_estimate?: number; message_count?: number; fact_count?: number }> = {};
  try {
    const v = JSON.parse(segmentsJson || '{}') as unknown;
    if (v && typeof v === 'object') parsed = v as typeof parsed;
  } catch {
    parsed = {};
  }
  const acc = new Map<ContextSegmentKey, ContextSegment>();
  for (const [raw, stats] of Object.entries(parsed)) {
    const key = contextSegmentKey(raw);
    const seg = acc.get(key) ?? { key, tokens: 0, pct: 0, facts: 0, messages: 0 };
    seg.tokens += Math.max(0, Number(stats?.token_estimate) || 0);
    seg.facts += Math.max(0, Number(stats?.fact_count) || 0);
    seg.messages += Math.max(0, Number(stats?.message_count) || 0);
    acc.set(key, seg);
  }
  const total = [...acc.values()].reduce((n, s) => n + s.tokens, 0);
  return CONTEXT_SEGMENTS.map((k) => acc.get(k))
    .filter((s): s is ContextSegment => !!s && s.tokens > 0)
    .map((s) => ({ ...s, pct: total > 0 ? (s.tokens / total) * 100 : 0 }));
}

export const SCORE_PARTS = ['keyword', 'vector', 'importance', 'recency', 'rerank', 'quality'] as const;
export type ScorePartKey = (typeof SCORE_PARTS)[number];

/**
 * 回想分数的构成：整条宽度 = 总分（0–1 截断），各段按分项占分项之和的比例分。
 * 返回每段占整条的百分比。
 */
export function scoreParts(scores: {
  keyword?: number;
  vector?: number;
  importance?: number;
  recency?: number;
  cross_encoder?: number;
  quality_score?: number;
  total?: number;
}): Array<{ key: ScorePartKey; pct: number }> {
  const raw: Record<ScorePartKey, number> = {
    keyword: Math.max(0, Number(scores.keyword) || 0),
    vector: Math.max(0, Number(scores.vector) || 0),
    importance: Math.max(0, Number(scores.importance) || 0),
    recency: Math.max(0, Number(scores.recency) || 0),
    rerank: Math.max(0, Number(scores.cross_encoder) || 0),
    quality: Math.max(0, Number(scores.quality_score) || 0),
  };
  const sum = SCORE_PARTS.reduce((n, k) => n + raw[k], 0);
  const width = Math.max(0, Math.min(1, Number(scores.total) || 0)) * 100;
  if (sum <= 0) return [];
  return SCORE_PARTS.filter((k) => raw[k] > 0).map((k) => ({ key: k, pct: (raw[k] / sum) * width }));
}

/** 文字主要用的是中文还是拉丁字母（数字和标点不算）。 */
export function dominantScript(text: string): 'cjk' | 'latin' | 'none' {
  const cjk = (text.match(/[\u3400-\u9fff]/g) ?? []).length;
  const latin = (text.match(/[A-Za-z]/g) ?? []).length;
  if (!cjk && !latin) return 'none';
  // 一个汉字的信息量大约顶三四个字母
  return cjk * 3 >= latin ? 'cjk' : 'latin';
}

/** 提议和现值是不是只换了语言（一个以中文为主、一个以英文为主）。 */
export function switchedLanguage(prior: string, proposed: string): boolean {
  const a = dominantScript(prior);
  const b = dominantScript(proposed);
  return a !== 'none' && b !== 'none' && a !== b;
}

/** 从 L0 快照的 metadata_json 取本轮注入的事实 id（P3 之前的快照没有这一项，返回空）。 */
export function injectedFactIds(metadataJson: string | undefined | null): string[] {
  try {
    const meta = JSON.parse(metadataJson || '{}') as { injected_fact_ids?: unknown };
    return Array.isArray(meta.injected_fact_ids) ? meta.injected_fact_ids.map(String).filter(Boolean) : [];
  } catch {
    return [];
  }
}
