import { describe, expect, it } from 'vitest';
import { formatMicroUsdAsUsd, usdToMicroUsd } from '../formatUsd';

describe('formatMicroUsdAsUsd', () => {
  it('formats zero, nullish, and NaN values as $0.00', () => {
    expect(formatMicroUsdAsUsd(0)).toBe('$0.00');
    expect(formatMicroUsdAsUsd(-0)).toBe('$0.00');
    expect(formatMicroUsdAsUsd(null)).toBe('$0.00');
    expect(formatMicroUsdAsUsd(undefined)).toBe('$0.00');
    expect(formatMicroUsdAsUsd(Number.NaN)).toBe('$0.00');
  });

  it('formats positive and negative sub-cent amounts with sign before $', () => {
    expect(formatMicroUsdAsUsd(5000)).toBe('$0.0050');
    expect(formatMicroUsdAsUsd(-5000)).toBe('-$0.0050');
    expect(formatMicroUsdAsUsd(-100)).toBe('-$0.0001');
  });

  it('formats positive and negative amounts >= $0.01 with two decimals and sign before $', () => {
    expect(formatMicroUsdAsUsd(10_000)).toBe('$0.01');
    expect(formatMicroUsdAsUsd(-10_000)).toBe('-$0.01');
    expect(formatMicroUsdAsUsd(1_250_000)).toBe('$1.25');
    expect(formatMicroUsdAsUsd(-1_250_000)).toBe('-$1.25');
  });
});

describe('usdToMicroUsd', () => {
  it('converts positive USD amounts to integer micro-USD and clamps non-positive values to 0', () => {
    expect(usdToMicroUsd(1.5)).toBe(1_500_000);
    expect(usdToMicroUsd(0.005)).toBe(5000);
    expect(usdToMicroUsd(0)).toBe(0);
    expect(usdToMicroUsd(-2)).toBe(0);
    expect(usdToMicroUsd(null)).toBe(0);
    expect(usdToMicroUsd(undefined)).toBe(0);
    expect(usdToMicroUsd(Number.NaN)).toBe(0);
  });
});
