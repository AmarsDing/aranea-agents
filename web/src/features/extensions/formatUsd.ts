/** Format micro-USD integer values into human-friendly USD dollar strings. */
export function formatMicroUsdAsUsd(microUsd: number | null | undefined): string {
  const usd = (Number(microUsd) || 0) / 1_000_000;
  if (usd === 0) return '$0.00';
  const sign = usd < 0 ? '-' : '';
  const abs = Math.abs(usd);
  if (abs < 0.01) return `${sign}$${abs.toFixed(4)}`;
  return `${sign}$${abs.toFixed(2)}`;
}

/** Convert user-entered USD dollars into backend micro-USD integer. */
export function usdToMicroUsd(usd: number | null | undefined): number {
  const value = Number(usd);
  if (!Number.isFinite(value) || value <= 0) return 0;
  return Math.round(value * 1_000_000);
}
