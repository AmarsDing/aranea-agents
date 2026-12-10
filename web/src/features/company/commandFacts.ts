import type { CompanySnapshot, OpsMetric } from '../ceoboard/types';
import type { OfficeProjectRow } from '../office/types';

export function businessMetric(snapshot: CompanySnapshot | undefined, id: string): OpsMetric | undefined {
  const rows = [...(snapshot?.kpis ?? []), ...(snapshot?.modules ?? []).flatMap((mod) => mod.metrics ?? [])];
  return rows.find((row) => row.id === id && !row.pending && Number.isFinite(row.value) && row.value >= 0);
}

/** The server can deliberately omit a drill for this workspace. Keep that fact read-only. */
export function businessDrill(path?: string): string | undefined {
  return path && /^\/(?!\/)/.test(path) && !path.includes('\\') ? path : undefined;
}

export function groupCompanyProjects(rows: readonly OfficeProjectRow[] | undefined) {
  if (!rows) return undefined;
  const result = new Map<string, OfficeProjectRow[]>();
  const rank = (p: OfficeProjectRow) =>
    p.stage === 'completed' ? 4 : p.effective_health === 'delayed' ? 0 : p.effective_health === 'at_risk' ? 1 : 2;
  const deadline = (p: OfficeProjectRow) => Date.parse(p.target_date) || Infinity;
  for (const row of rows) {
    if (!row.company_id) continue;
    const group = result.get(row.company_id) ?? [];
    group.push(row);
    result.set(row.company_id, group);
  }
  for (const group of result.values()) {
    group.sort((a, b) => rank(a) - rank(b) || deadline(a) - deadline(b) || a.name.localeCompare(b.name));
  }
  return result;
}

/** Packaging stalls and content inactivity have no scoped remediation screen in the legacy media UI. */
export const isBoardFollowup = (signal: { id: string }) =>
  signal.id === 'publish_stuck' || signal.id === 'content_stall';
