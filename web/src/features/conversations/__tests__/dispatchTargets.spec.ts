import { describe, expect, it } from 'vitest';
import { quotaText, readinessText, targetCaption } from '../dispatchTargets';

const t = (key: string) => `[${key}]`;

describe('dispatchTargets', () => {
  it('maps readiness, falling back to unknown', () => {
    expect(readinessText({ readiness: 'ready' }, t)).toBe('[cc.dispatch.ready.ready]');
    expect(readinessText({ readiness: 'need_login' }, t)).toBe('[cc.dispatch.ready.need_login]');
    expect(readinessText({ readiness: '' }, t)).toBe('[cc.dispatch.ready.unknown]');
    expect(readinessText({ readiness: undefined }, t)).toBe('[cc.dispatch.ready.unknown]');
  });

  it('describes quota only when it is verifiable', () => {
    expect(quotaText({ quota: 'on_track', quotaUsedPct: 29.6, quotaWindow: '5h' }, t)).toBe(
      '[cc.dispatch.quota.on_track] 5h 30%',
    );
    expect(quotaText({ quota: 'exhausted', quotaUsedPct: -1, quotaWindow: '' }, t)).toBe(
      '[cc.dispatch.quota.exhausted]',
    );
    expect(quotaText({ quota: 'unknown', quotaUsedPct: -1, quotaWindow: '' }, t)).toBe('');
  });

  it('joins readiness, quota and the busy flag', () => {
    const caption = targetCaption(
      {
        agentKey: 'codex',
        readiness: 'ready',
        quota: 'fast',
        quotaUsedPct: 80,
        quotaWindow: '7d',
        activeTasks: 2,
      } as never,
      t,
    );
    expect(caption).toBe('[cc.dispatch.ready.ready] · [cc.dispatch.quota.fast] 7d 80% · [cc.bridge.next.busy]');
  });
});
