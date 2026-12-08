import { describe, expect, it } from 'vitest';
import type { MemoryFact, MemoryFactPendingItem } from '../types';
import { buildChangeFeed, diffAgainst, groupFactsByKind, groupPendings, summarizeUsage } from '../memoryOverviewModel';
import { kindKey, ownerKey, reasonKey, sourceKey, statusKey, verdictKey } from '../memoryLabels';

function fact(p: Partial<MemoryFact>): MemoryFact {
  return {
    id: 'f',
    statement: '',
    fact_kind: 'fact',
    source_kind: 'auto_memory',
    recalled_count: 0,
    injected_count: 0,
    cited_count: 0,
    updated_at: '',
    ...p,
  } as MemoryFact;
}

function pending(p: Partial<MemoryFactPendingItem>): MemoryFactPendingItem {
  return {
    id: 'p',
    agent_id: 'a',
    fact_key: '',
    verdict: 'UPDATE',
    proposed_body: '',
    prior_body: '',
    adjudicator_reason: '',
    status: 'pending',
    approver: '',
    created_at: 0,
    decided_at: 0,
    ...p,
  };
}

describe('summarizeUsage', () => {
  it('sums the three counters and leaves canary rows out', () => {
    const s = summarizeUsage([
      fact({ recalled_count: 82, injected_count: 14 }),
      fact({ recalled_count: 3, injected_count: 0, cited_count: 0 }),
      fact({ source_kind: 'memory_canary', recalled_count: 999, injected_count: 999 }),
    ]);
    expect(s).toEqual({ facts: 2, recalled: 85, injected: 14, cited: 0, usedFacts: 1, unusedFacts: 1 });
  });
});

describe('groupFactsByKind', () => {
  it('orders groups by the profile order and items by use', () => {
    const groups = groupFactsByKind([
      fact({ id: 'p1', fact_kind: 'preference', injected_count: 1 }),
      fact({ id: 'i1', fact_kind: 'user_identity' }),
      fact({ id: 'p2', fact_kind: 'preference', injected_count: 9 }),
      fact({ id: 'c', fact_kind: 'fact', source_kind: 'memory_canary' }),
    ]);
    expect(groups.map((g) => g.key)).toEqual(['identity', 'preference']);
    expect(groups[1].items.map((f) => f.id)).toEqual(['p2', 'p1']);
  });
});

describe('groupPendings', () => {
  it('groups rewrites by their target fact, biggest group first', () => {
    const groups = groupPendings([
      pending({ id: '1', fact_key: 'A', prior_body: 'old A', created_at: 10 }),
      pending({ id: '2', fact_key: 'B', created_at: 30 }),
      pending({ id: '3', fact_key: 'A', created_at: 20 }),
      pending({ id: '4', fact_key: '', verdict: 'CONTESTED', created_at: 5 }),
    ]);
    expect(groups.map((g) => g.targetId)).toEqual(['A', 'B', 'new:4']);
    expect(groups[0]).toMatchObject({ prior: 'old A', earliest: 10, latest: 20 });
    expect(groups[0].items.map((p) => p.id)).toEqual(['3', '1']);
  });
});

describe('buildChangeFeed', () => {
  it('merges activity and pending rewrites newest first and skips decided ones', () => {
    const feed = buildChangeFeed(
      [
        { ts: '2026-12-08T02:50:00Z', kind: 'fact_extracted', layer_from: 'L2', layer_to: 'L3', summary: 'saved' },
        { ts: '2026-12-08T02:00:00Z', kind: 'unknown', layer_from: '', layer_to: '', summary: 'x' },
      ],
      [
        pending({ id: '1', proposed_body: 'new', prior_body: 'old', created_at: Date.parse('2026-12-08T02:17:00Z') / 1000 }),
        pending({ id: '2', status: 'approved', created_at: Date.parse('2026-12-08T03:00:00Z') / 1000 }),
      ],
    );
    expect(feed.map((c) => c.kind)).toEqual(['remember', 'hold']);
    expect(feed[1]).toMatchObject({ text: 'new', detail: 'old' });
  });
});

describe('diffAgainst', () => {
  it('marks only the changed words in a same-language rewrite', () => {
    const pieces = diffAgainst(
      'The user is the General Manager of a medical company.',
      'The user is the General Manager of a game studio.',
    );
    const changed = pieces.filter((p) => p.changed).map((p) => p.text.trim());
    expect(changed.join(' ')).toBe('game studio');
  });

  it('marks changed characters in Chinese text', () => {
    const changed = diffAgainst('用户是医疗公司的总经理', '用户是游戏开发公司的总经理')
      .filter((p) => p.changed)
      .map((p) => p.text)
      .join('');
    expect(changed).toBe('游戏开发');
  });

  it('treats everything as new when there is no current value', () => {
    expect(diffAgainst('', 'brand new')).toEqual([{ text: 'brand new', changed: true }]);
  });
});

describe('memory labels', () => {
  it('maps backend enums onto plain-language keys', () => {
    expect(kindKey('user_identity')).toBe('identity');
    expect(kindKey('rule')).toBe('constraint');
    expect(kindKey('weird')).toBe('other');
    expect(ownerKey('user')).toBe('shared');
    expect(sourceKey('trpc_memory')).toBe('assistant');
    expect(sourceKey('memory_canary')).toBe('canary');
    expect(statusKey('superseded')).toBe('superseded');
    expect(statusKey('')).toBe('active');
    expect(verdictKey('DELETE')).toBe('delete');
    expect(verdictKey('CONTESTED')).toBe('contested');
    expect(reasonKey('slot_supersede')).toBe('slot');
    expect(reasonKey('adjudicated_update')).toBe('adjudicated');
  });
});
