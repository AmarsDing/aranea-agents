export type QuotaPaceVerdict = 'unknown' | 'on_track' | 'fast' | 'underused' | 'exhausted';

export interface QuotaPaceView {
  verdict: QuotaPaceVerdict;
  elapsedPercent: number;
  projectedEndPercent: number;
  deltaFromLinear: number;
  /** Semantic blueprint token name — never raw hex literals. */
  toneToken: '--nt-text-2' | '--nt-accent' | '--nt-warn' | '--nt-danger' | '--nt-success';
}

export function computeQuotaPace(
  usedPercent: number,
  windowMs: number,
  resetsAtMs: number,
  nowMs = Date.now(),
): QuotaPaceView {
  if (
    !Number.isFinite(usedPercent) ||
    !Number.isFinite(windowMs) ||
    !Number.isFinite(resetsAtMs) ||
    !Number.isFinite(nowMs) ||
    windowMs <= 0 ||
    resetsAtMs <= 0
  ) {
    return {
      verdict: 'unknown',
      elapsedPercent: 0,
      projectedEndPercent: 0,
      deltaFromLinear: 0,
      toneToken: '--nt-text-2',
    };
  }
  const used = Math.max(0, usedPercent);
  const rawRemaining = resetsAtMs - nowMs;
  const remaining = Math.max(0, rawRemaining);
  const elapsed = Math.min(windowMs, Math.max(0, windowMs - remaining));
  const elapsedRatio = Math.min(1, elapsed / windowMs);
  const elapsedPercent = Math.round(elapsedRatio * 1000) / 10;
  const deltaFromLinear = Math.round((used - elapsedPercent) * 10) / 10;

  if (used >= 100) {
    return {
      verdict: 'exhausted',
      elapsedPercent,
      projectedEndPercent: Math.round(used * 10) / 10,
      deltaFromLinear,
      toneToken: '--nt-danger',
    };
  }
  if (rawRemaining <= 0) {
    const verdict: QuotaPaceVerdict = used <= 75 ? 'underused' : 'on_track';
    return {
      verdict,
      elapsedPercent: 100,
      projectedEndPercent: Math.round(used * 10) / 10,
      deltaFromLinear: Math.round((used - 100) * 10) / 10,
      toneToken: verdict === 'underused' ? '--nt-success' : '--nt-accent',
    };
  }
  if (elapsedRatio < 0.1) {
    return {
      verdict: 'on_track',
      elapsedPercent,
      projectedEndPercent: Math.round(used * 10) / 10,
      deltaFromLinear,
      toneToken: '--nt-accent',
    };
  }
  const projected = used / elapsedRatio;
  const projectedEndPercent = Math.round(projected * 10) / 10;
  if (projected > 110) {
    return {
      verdict: 'fast',
      elapsedPercent,
      projectedEndPercent,
      deltaFromLinear,
      toneToken: '--nt-warn',
    };
  }
  if (1 - elapsedRatio < 0.25 && projected <= 75) {
    return {
      verdict: 'underused',
      elapsedPercent,
      projectedEndPercent,
      deltaFromLinear,
      toneToken: '--nt-success',
    };
  }
  return {
    verdict: 'on_track',
    elapsedPercent,
    projectedEndPercent,
    deltaFromLinear,
    toneToken: '--nt-accent',
  };
}
