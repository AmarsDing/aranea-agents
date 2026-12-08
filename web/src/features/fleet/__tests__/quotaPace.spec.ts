import { describe, expect, it } from 'vitest';
import { computeQuotaPace } from '../quotaPace';

describe('quotaPace', () => {
  const week = 7 * 24 * 3600 * 1000;
  const now = Date.UTC(2026, 11, 6, 12, 0, 0);

  it('flags fast consumption with --nt-warn, underused with --nt-success, and preserves real elapsedPercent on exhausted', () => {
    const fast = computeQuotaPace(80, week, now + week / 2, now);
    expect(fast.verdict).toBe('fast');
    expect(fast.elapsedPercent).toBe(50);
    expect(fast.toneToken).toBe('--nt-warn');

    const under = computeQuotaPace(40, week, now + week / 5, now);
    expect(under.verdict).toBe('underused');
    expect(under.toneToken).toBe('--nt-success');

    const exh = computeQuotaPace(100, week, now + week / 2, now);
    expect(exh.verdict).toBe('exhausted');
    expect(exh.elapsedPercent).toBe(50);
    expect(exh.toneToken).toBe('--nt-danger');

    expect(computeQuotaPace(Number.NaN, week, now + week, now).verdict).toBe('unknown');
  });
});
