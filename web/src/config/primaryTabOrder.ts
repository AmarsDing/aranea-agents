export const PRIMARY_TAB_ORDER_KEY_PREFIX = 'aranea.nav.primaryOrder.v1:';

export function readPrimaryTabOrder(domainKey: string): string[] {
  if (!domainKey || typeof localStorage === 'undefined') return [];
  try {
    const raw = localStorage.getItem(`${PRIMARY_TAB_ORDER_KEY_PREFIX}${domainKey}`);
    if (!raw) return [];
    const parsed: unknown = JSON.parse(raw);
    if (!Array.isArray(parsed)) return [];
    return parsed.filter((v): v is string => typeof v === 'string' && v.length > 0);
  } catch {
    return [];
  }
}

export function writePrimaryTabOrder(domainKey: string, paths: readonly string[]): void {
  if (!domainKey || typeof localStorage === 'undefined') return;
  try {
    localStorage.setItem(`${PRIMARY_TAB_ORDER_KEY_PREFIX}${domainKey}`, JSON.stringify([...paths]));
  } catch {
    // ignore storage quota errors
  }
}

/**
 * 按用户保存的页签顺序排列当前领域的一级菜单：
 * - 已保存且当前可见的页签严格按用户拖拽后的顺序展示；
 * - 后续版本新增但尚未出现在保存记录中的页签，按其默认相对位置插入（绝不丢失入口）。
 */
export function applyPrimaryTabOrder<T extends { to: string }>(
  primaries: readonly T[],
  savedOrder: readonly string[],
): T[] {
  if (savedOrder.length === 0 || primaries.length <= 1) return [...primaries];
  const byTo = new Map(primaries.map((p) => [p.to, p]));
  const placed = new Set<string>();
  const result: T[] = [];

  for (const path of savedOrder) {
    const item = byTo.get(path);
    if (item && !placed.has(path)) {
      result.push(item);
      placed.add(path);
    }
  }

  // 未在 savedOrder 中的新入口：插在默认前驱之后（前驱不在则放开头）
  for (let i = 0; i < primaries.length; i++) {
    const item = primaries[i];
    if (placed.has(item.to)) continue;
    let insertAt = result.length;
    if (i === 0) {
      insertAt = 0;
    } else {
      for (let prev = i - 1; prev >= 0; prev--) {
        const prevIdx = result.findIndex((r) => r.to === primaries[prev].to);
        if (prevIdx >= 0) {
          insertAt = prevIdx + 1;
          break;
        }
      }
    }
    result.splice(insertAt, 0, item);
    placed.add(item.to);
  }

  return result;
}

export function reorderPathList(paths: readonly string[], fromPath: string, toIndex: number): string[] {
  const curIdx = paths.indexOf(fromPath);
  if (curIdx === -1) return [...paths];
  const clamped = Math.max(0, Math.min(paths.length - 1, toIndex));
  if (curIdx === clamped) return [...paths];
  const next = [...paths];
  const [moved] = next.splice(curIdx, 1);
  next.splice(clamped, 0, moved);
  return next;
}
