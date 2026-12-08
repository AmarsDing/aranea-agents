/**
 * 记忆页的数据整理：用量汇总、按类型分组、搁置改写按目标归组、最近变化合流、改写差异高亮。
 * 全是纯函数（不碰接口、不碰 i18n），单测在 __tests__/memoryOverviewModel.spec.ts。
 */
import type { MemoryActivityItem, MemoryFact, MemoryFactPendingItem } from './types';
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

/** 最近变化：全景动态 + 搁置的改写，按时间倒序合成一条流。 */
export function buildChangeFeed(
  activity: readonly MemoryActivityItem[],
  pendings: readonly MemoryFactPendingItem[],
  limit = 40,
): MemoryChangeItem[] {
  const out: MemoryChangeItem[] = [];
  for (const a of activity) {
    const kind = ACTIVITY_KIND[a.kind];
    const ts = Date.parse(a.ts);
    if (!kind || Number.isNaN(ts)) continue;
    out.push({ ts, kind, text: a.summary });
  }
  for (const p of pendings) {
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
