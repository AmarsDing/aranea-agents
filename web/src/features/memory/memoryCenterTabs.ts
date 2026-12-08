/**
 * 记忆页的五个视图（2026-12-07 重设计，见 docs/aranea-agents/design/2026-12-07-记忆页重设计方案.md §4.2）。
 * 旧的七个页签名仍可出现在地址和「需要关注」跳转里，这里统一映射到新视图。`ops` 只给平台管理员。
 */
export const MEMORY_CENTER_TABS = ['overview', 'library', 'inbox', 'recall', 'ops'] as const;

export type MemoryCenterTab = (typeof MEMORY_CENTER_TABS)[number];

/** 记忆库的三种显示方式。 */
export type MemoryLibraryDisplay = 'list' | 'timeline' | 'graph';

const LEGACY_TABS: Record<string, MemoryCenterTab> = {
  panorama: 'overview',
  graph: 'library',
  browse: 'library',
  notes: 'library',
  governance: 'inbox',
  pending: 'inbox',
};

/** 把地址里或跳转里的页签名（新旧都行）映射到可见视图；非管理员不能停在「运行」。 */
export function resolveMemoryCenterTab(raw: string, isAdmin: boolean): MemoryCenterTab {
  const trimmed = raw.trim();
  const tab = LEGACY_TABS[trimmed] ?? trimmed;
  if (tab === 'ops') {
    return isAdmin ? 'ops' : 'inbox';
  }
  if ((MEMORY_CENTER_TABS as readonly string[]).includes(tab)) {
    return tab as MemoryCenterTab;
  }
  return 'overview';
}

/** 旧页签带来的记忆库预设：图谱页签 → 图谱显示；笔记页签 → 只看笔记。 */
export function legacyLibraryPreset(raw: string): { display?: MemoryLibraryDisplay; kind?: string } {
  const tab = raw.trim();
  if (tab === 'graph') return { display: 'graph' };
  if (tab === 'notes') return { kind: 'note' };
  return {};
}
