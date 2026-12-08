import {
  legacyLibraryPreset,
  resolveMemoryCenterTab,
  type MemoryCenterTab,
  type MemoryLibraryDisplay,
} from './memoryCenterTabs';

export type MemoryCenterDeepLink = {
  tab: MemoryCenterTab;
  /** 记忆库的显示方式（只在跳到记忆库时有意义） */
  display: MemoryLibraryDisplay | '';
  /** 记忆库的类型筛选预设（旧「笔记」页签 → note） */
  kind: string;
  agentId: string | null;
  agentKey: string | null;
  sessionId: string | null;
  factId: string | null;
  keyword: string;
  clearFactStatus: boolean;
};

function queryString(query: Record<string, unknown>, key: string): string {
  const value = query[key];
  return typeof value === 'string' ? value.trim() : '';
}

/**
 * 解析 `/memory` 的地址参数。旧链接的层级参数照旧可用：
 * L0/L1（本轮上下文、任务记忆）→ 回想；L2 → 记忆库时间线；L3 → 记忆库列表；L4 → 记忆库图谱。
 * factId / q 优先于页签，直接进记忆库。
 */
export function parseMemoryCenterDeepLink(
  query: Record<string, unknown>,
  isPlatformAdmin: boolean,
): MemoryCenterDeepLink {
  const tabQ = queryString(query, 'tab');
  let tab: MemoryCenterTab = tabQ ? resolveMemoryCenterTab(tabQ, isPlatformAdmin) : 'overview';
  const preset = legacyLibraryPreset(tabQ);
  let display: MemoryCenterDeepLink['display'] = preset.display ?? '';
  const kind = preset.kind ?? '';

  const viewQ = queryString(query, 'view');
  if (viewQ === 'list' || viewQ === 'timeline' || viewQ === 'graph') display = viewQ;

  const layerQ = queryString(query, 'layer').toUpperCase();
  if (layerQ === 'L0' || layerQ === 'L1') {
    tab = 'recall';
  } else if (layerQ === 'L2') {
    tab = 'library';
    display = 'timeline';
  } else if (layerQ === 'L3') {
    tab = 'library';
    display = display || 'list';
  } else if (layerQ === 'L4') {
    tab = 'library';
    display = 'graph';
  }

  const factId = queryString(query, 'factId');
  const keywordQ = queryString(query, 'q');
  let keyword = '';
  let clearFactStatus = false;
  if (factId) {
    keyword = factId;
    clearFactStatus = true;
    tab = 'library';
    display = 'list';
  } else if (keywordQ) {
    keyword = keywordQ;
    tab = 'library';
    display = 'list';
  }

  return {
    tab,
    display,
    kind,
    agentId: queryString(query, 'agentId') || null,
    agentKey: queryString(query, 'agentKey') || null,
    sessionId: queryString(query, 'sessionId') || null,
    factId: factId || null,
    keyword,
    clearFactStatus,
  };
}
