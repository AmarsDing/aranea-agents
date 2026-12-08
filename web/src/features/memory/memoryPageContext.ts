import { inject } from 'vue';
import { MEMORY_PAGE_KEY, type MemoryPageContext } from './useMemoryCenterPage';

/** 记忆页各视图取页面状态（由 MemoryCenterPage provide）。 */
export function useMemoryPageContext(): MemoryPageContext {
  const ctx = inject(MEMORY_PAGE_KEY);
  if (!ctx) throw new Error('useMemoryPageContext() must be used inside MemoryCenterPage');
  return ctx;
}
