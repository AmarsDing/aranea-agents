/**
 * 记忆页的用词映射：把后端枚举（fact_kind / scope_type / source_kind / status / verdict / 搁置原因）
 * 换成界面上的大白话键（文案在 i18n `memoryPage.*`），对照表见重设计方案 §4.8。纯函数，单测在 __tests__/memoryLabels.spec.ts。
 */
import type { MemoryFact } from './types';

/** 界面上的记忆类型（按画像里的出场顺序排）。 */
export const KIND_ORDER = [
  'identity',
  'profile',
  'goal',
  'decision',
  'constraint',
  'preference',
  'relationship',
  'note',
  'fact',
  'other',
] as const;
export type MemoryKindKey = (typeof KIND_ORDER)[number];

const KIND_ALIASES: Record<string, MemoryKindKey> = {
  user_identity: 'identity',
  identity: 'identity',
  profile: 'profile',
  goal: 'goal',
  decision: 'decision',
  constraint: 'constraint',
  rule: 'constraint',
  preference: 'preference',
  relationship: 'relationship',
  note: 'note',
  fact: 'fact',
};

export function kindKey(kind?: string): MemoryKindKey {
  return KIND_ALIASES[(kind ?? '').trim().toLowerCase()] ?? (kind ? 'other' : 'fact');
}

/** 类型的小色点：取 --nt-line-1..6，同一类型永远同一个颜色。 */
export function kindTone(key: MemoryKindKey): number {
  const tones: Partial<Record<MemoryKindKey, number>> = {
    identity: 1,
    profile: 1,
    preference: 2,
    goal: 5,
    decision: 3,
    constraint: 4,
    relationship: 6,
    note: 6,
  };
  return tones[key] ?? 0;
}

/** 归属：user 作用域 = 关于你、各 Agent 共用。 */
export type MemoryOwnerKey = 'shared' | 'agent' | 'workspace' | 'session' | 'team' | 'global' | 'other';
export function ownerKey(scopeType?: string): MemoryOwnerKey {
  switch ((scopeType ?? '').trim()) {
    case 'user':
      return 'shared';
    case 'agent':
      return 'agent';
    case 'workspace':
      return 'workspace';
    case 'session':
      return 'session';
    case 'team':
      return 'team';
    case 'global':
      return 'global';
    default:
      return 'other';
  }
}

export type MemorySourceKey = 'auto' | 'assistant' | 'episode' | 'live' | 'manual' | 'canary' | 'other';
export function sourceKey(sourceKind?: string): MemorySourceKey {
  switch ((sourceKind ?? '').trim()) {
    case 'auto_memory':
      return 'auto';
    case 'trpc_memory':
      return 'assistant';
    case 'episode':
      return 'episode';
    case 'immediate_extraction':
      return 'live';
    case 'manual':
    case 'user':
      return 'manual';
    case 'memory_canary':
      return 'canary';
    default:
      return 'other';
  }
}

export type MemoryStatusKey =
  | 'active'
  | 'superseded'
  | 'archived'
  | 'deleted'
  | 'disputed'
  | 'deprecated'
  | 'redacted'
  | 'other';
const KNOWN_STATUSES: readonly string[] = [
  'active',
  'superseded',
  'archived',
  'deleted',
  'disputed',
  'deprecated',
  'redacted',
];
export function statusKey(status?: string): MemoryStatusKey {
  const s = (status ?? 'active').trim() || 'active';
  return KNOWN_STATUSES.includes(s) ? (s as MemoryStatusKey) : 'other';
}

/** 搁置改写的裁决：想改成 / 想删掉 / 拿不准。 */
export type PendingVerdictKey = 'update' | 'delete' | 'contested';
export function verdictKey(verdict?: string): PendingVerdictKey {
  const v = (verdict ?? '').trim().toUpperCase();
  if (v === 'DELETE') return 'delete';
  if (v === 'UPDATE') return 'update';
  return 'contested';
}

/** 搁置原因：同一属性出现新值 / 裁决认为应更新；没登记的原因原样显示。 */
export function reasonKey(reason?: string): 'slot' | 'adjudicated' | 'other' {
  const r = (reason ?? '').trim();
  if (r === 'slot_supersede') return 'slot';
  if (r === 'adjudicated_update' || r === 'adjudicated_delete' || r === 'adjudicated') return 'adjudicated';
  return 'other';
}

/** 探活写入的数据：一律不计入、不展示。 */
export function isCanaryFact(fact: Pick<MemoryFact, 'source_kind'>): boolean {
  return (fact.source_kind ?? '').trim() === 'memory_canary';
}
