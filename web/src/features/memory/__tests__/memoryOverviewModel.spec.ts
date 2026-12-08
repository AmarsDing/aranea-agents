import { describe, expect, it } from 'vitest';
import type { MemoryFact, MemoryFactPendingItem } from '../types';
import {
  buildChangeFeed,
  contextSegments,
  diffAgainst,
  groupFactsByKind,
  groupPendings,
  injectedFactIds,
  scoreParts,
  summarizeUsage,
  switchedLanguage,
} from '../memoryOverviewModel';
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
        pending({
          id: '1',
          proposed_body: 'new',
          prior_body: 'old',
          created_at: Date.parse('2026-12-08T02:17:00Z') / 1000,
        }),
        pending({ id: '2', status: 'approved', created_at: Date.parse('2026-12-08T03:00:00Z') / 1000 }),
      ],
    );
    expect(feed.map((c) => c.kind)).toEqual(['remember', 'hold']);
    expect(feed[1]).toMatchObject({ text: 'new', detail: 'old' });
  });
});

describe('buildChangeFeed with the write log', () => {
  it('takes saved / merged / held / skipped from the log and keeps used + episodes from activity', () => {
    const feed = buildChangeFeed(
      [
        { ts: '2026-12-08T03:00:00Z', kind: 'fact_extracted', layer_from: 'L2', layer_to: 'L3', summary: 'dup of log' },
        { ts: '2026-12-08T02:59:00Z', kind: 'fact_injected', layer_from: 'L3', layer_to: 'L0', summary: 'used' },
        { ts: '2026-12-08T02:58:00Z', kind: 'episode_recorded', layer_from: 'L0', layer_to: 'L2', summary: 'ep' },
      ],
      [pending({ id: 'p', created_at: Date.parse('2026-12-08T03:10:00Z') / 1000 })],
      40,
      [
        {
          ts: '2026-12-08T03:05:00Z',
          action: 'drop',
          reason: 'kind_whitelist',
          target_fact_id: '',
          fact_kind: 'fact',
          statement: '139 人',
          episode_id: '',
        },
        {
          ts: '2026-12-08T03:04:00Z',
          action: 'pending',
          reason: 'slot_supersede',
          target_fact_id: 'f1',
          fact_kind: 'profile',
          statement: '新身份',
          episode_id: '',
        },
        {
          ts: '2026-12-08T03:03:00Z',
          action: 'merge',
          reason: '',
          target_fact_id: 'f2',
          fact_kind: 'goal',
          statement: '合并',
          episode_id: '',
        },
        {
          ts: '2026-12-08T03:02:00Z',
          action: 'add',
          reason: '',
          target_fact_id: '',
          fact_kind: 'goal',
          statement: '记住',
          episode_id: '',
        },
        {
          ts: '2026-12-08T03:01:00Z',
          action: 'noop',
          reason: '',
          target_fact_id: '',
          fact_kind: 'goal',
          statement: '无变化',
          episode_id: '',
        },
      ],
    );
    expect(feed.map((c) => c.kind)).toEqual(['skip', 'hold', 'merge', 'remember', 'skip', 'inject', 'episode']);
    expect(feed[0].reason).toBe('kind_whitelist');
    expect(feed[4].reason).toBe('noop');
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

describe('contextSegments', () => {
  it('folds raw snapshot sections into display groups in a fixed order', () => {
    const segs = contextSegments(
      JSON.stringify({
        'user.input': { token_estimate: 1216, message_count: 3 },
        'memory.l2_l3': { token_estimate: 1533, fact_count: 12 },
        'system.skill': { token_estimate: 3824 },
        'system.runtime': { token_estimate: 176 },
        'tool.result': { token_estimate: 0 },
      }),
    );
    expect(segs.map((s) => s.key)).toEqual(['system', 'memory', 'input']);
    expect(segs[0].tokens).toBe(4000);
    expect(segs[1].facts).toBe(12);
    expect(Math.round(segs.reduce((n, s) => n + s.pct, 0))).toBe(100);
  });

  it('survives broken json', () => {
    expect(contextSegments('{oops')).toEqual([]);
  });
});

describe('scoreParts', () => {
  it('splits the total width by the share of each part', () => {
    const parts = scoreParts({ keyword: 0.3, vector: 0.3, importance: 0, recency: 0, cross_encoder: 0, total: 0.6 });
    expect(parts).toEqual([
      { key: 'keyword', pct: 30 },
      { key: 'vector', pct: 30 },
    ]);
  });

  it('returns nothing when there is no breakdown', () => {
    expect(scoreParts({ total: 0.5 })).toEqual([]);
  });
});

describe('switchedLanguage', () => {
  it('flags an English fact rewritten in Chinese', () => {
    expect(switchedLanguage('The user is the General Manager of a medical company.', '用户是医疗公司的总经理')).toBe(
      true,
    );
  });

  it('does not flag a same-language rewrite or text with a few English names', () => {
    expect(switchedLanguage('用户是医疗公司的总经理', '用户是游戏开发公司（CCGS Game Studio）的总经理')).toBe(false);
    expect(switchedLanguage('The user is a GM.', 'The user is a general manager.')).toBe(false);
  });
});

describe('injectedFactIds', () => {
  it('reads the injected fact ids a turn carried', () => {
    expect(injectedFactIds('{"phase":"observe_v1","injected_fact_ids":["f1","f2"]}')).toEqual(['f1', 'f2']);
  });

  it('returns nothing for old snapshots or broken json', () => {
    expect(injectedFactIds('{"phase":"observe_v1"}')).toEqual([]);
    expect(injectedFactIds('{bad')).toEqual([]);
    expect(injectedFactIds(undefined)).toEqual([]);
  });
});
