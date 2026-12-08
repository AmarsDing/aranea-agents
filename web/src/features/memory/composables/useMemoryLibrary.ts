// 记忆库：按状态 / 类型 / 归属 / 关键词筛选，服务端分页「再加载」，选中一条在右侧看详情并就地改正、确认、忘掉。
// 不走 memory store 的 facts（那份数据别的面板也在用），列表状态留在这里。
import { computed, ref, watch, type Ref } from 'vue';
import { listMemoryDuplicates, listMemoryFacts, mergeMemoryFacts, reviewMemoryFact, upsertMemoryFact } from '../api';
import type { FactReviewAction, MemoryDuplicateGroup, MemoryFact } from '../types';
import { isCanaryFact } from '../memoryLabels';

export const LIBRARY_PAGE_SIZE = 50;

/** 记忆库状态分段：已忘掉 = archived（「忘掉」操作写入的状态）。 */
export const LIBRARY_STATUSES = ['active', 'superseded', 'archived', 'deleted'] as const;
export type LibraryStatus = (typeof LIBRARY_STATUSES)[number];

/** 类型筛选用后端原值（一次只能筛一个）。 */
export const LIBRARY_KINDS = [
  'user_identity',
  'profile',
  'goal',
  'decision',
  'constraint',
  'preference',
  'relationship',
  'note',
  'fact',
] as const;

/** 归属筛选用后端作用域原值。 */
export const LIBRARY_OWNERS = ['user', 'agent', 'workspace', 'session'] as const;

export type NewMemoryInput = {
  statement: string;
  factKind: string;
  /** agent = 只给当前 Agent；shared = 我的所有 Agent（user 作用域）；workspace = 整个工作区 */
  owner: 'agent' | 'shared' | 'workspace';
};

export function useMemoryLibrary(opts: { agentId: Ref<string | null>; onChanged?: () => void }) {
  const status = ref<LibraryStatus>('active');
  const kind = ref('');
  const owner = ref('');
  const keyword = ref('');
  const rows = ref<MemoryFact[]>([]);
  const total = ref(0);
  const activeCount = ref<number | null>(null);
  const archivedCount = ref<number | null>(null);
  const loading = ref(false);
  const loadingMore = ref(false);
  const error = ref('');
  const selectedId = ref<string | null>(null);
  const acting = ref(false);
  /** 疑似重复的分组（P3）；semantic=false 时只按完全相同的说法 */
  const duplicates = ref<MemoryDuplicateGroup[]>([]);
  const duplicatesSemantic = ref(true);
  let seq = 0;
  let dupSeq = 0;

  /** 每条记忆所在的重复组下标 */
  const duplicateGroupOf = computed(() => {
    const m = new Map<string, number>();
    duplicates.value.forEach((g, i) => g.fact_ids.forEach((id) => m.set(id, i)));
    return m;
  });

  async function loadDuplicates() {
    const mine = ++dupSeq;
    const aid = opts.agentId.value;
    if (!aid) {
      duplicates.value = [];
      return;
    }
    try {
      const res = await listMemoryDuplicates(aid);
      if (mine !== dupSeq) return;
      duplicates.value = res.groups;
      duplicatesSemantic.value = res.semantic;
    } catch {
      // 旧后端没有这个接口：不显示重复提示
      if (mine === dupSeq) duplicates.value = [];
    }
  }

  /** 合成一条：保留 keepId，其余标为被它替换。返回合并的条数。 */
  async function merge(keepId: string, mergeIds: string[]): Promise<number> {
    acting.value = true;
    try {
      const n = await mergeMemoryFacts(keepId, mergeIds);
      opts.onChanged?.();
      await Promise.all([load(), loadDuplicates()]);
      selectedId.value = keepId;
      return n;
    } finally {
      acting.value = false;
    }
  }

  const selected = computed(() => rows.value.find((r) => r.id === selectedId.value) ?? null);
  const hasMore = computed(() => rows.value.length < total.value);

  function query(offset: number) {
    return {
      agent_id: opts.agentId.value || undefined,
      status: status.value,
      kind: kind.value || undefined,
      scope_type: owner.value || undefined,
      keyword: keyword.value.trim() || undefined,
      limit: LIBRARY_PAGE_SIZE,
      offset,
    };
  }

  async function load() {
    const mine = ++seq;
    if (!opts.agentId.value) {
      rows.value = [];
      total.value = 0;
      return;
    }
    loading.value = true;
    error.value = '';
    try {
      const res = await listMemoryFacts(query(0));
      if (mine !== seq) return;
      rows.value = res.items.filter((f) => !isCanaryFact(f));
      total.value = res.filtered_count ?? res.total;
      activeCount.value = res.active_count ?? null;
      archivedCount.value = res.archived_count ?? null;
      if (!rows.value.some((r) => r.id === selectedId.value)) selectedId.value = rows.value[0]?.id ?? null;
    } catch (e) {
      if (mine !== seq) return;
      rows.value = [];
      total.value = 0;
      error.value = e instanceof Error ? e.message : String(e);
    } finally {
      if (mine === seq) loading.value = false;
    }
  }

  async function loadMore() {
    if (loadingMore.value || !hasMore.value) return;
    const mine = seq;
    loadingMore.value = true;
    try {
      const res = await listMemoryFacts(query(rows.value.length));
      if (mine !== seq) return;
      const seen = new Set(rows.value.map((r) => r.id));
      rows.value = rows.value.concat(res.items.filter((f) => !isCanaryFact(f) && !seen.has(f.id)));
      total.value = res.filtered_count ?? res.total;
    } catch (e) {
      error.value = e instanceof Error ? e.message : String(e);
    } finally {
      loadingMore.value = false;
    }
  }

  watch([status, kind, owner, opts.agentId], () => void load());
  watch(opts.agentId, () => void loadDuplicates(), { immediate: true });
  let keywordTimer: ReturnType<typeof setTimeout> | undefined;
  watch(keyword, () => {
    clearTimeout(keywordTimer);
    keywordTimer = setTimeout(() => void load(), 300);
  });

  function select(id: string | null) {
    selectedId.value = id;
  }

  function step(delta: 1 | -1) {
    const idx = rows.value.findIndex((r) => r.id === selectedId.value);
    const next = rows.value[Math.max(0, Math.min(rows.value.length - 1, idx + delta))];
    if (next) selectedId.value = next.id;
  }

  function replaceRow(updated: MemoryFact) {
    const stillVisible = updated.status === status.value || (status.value === 'active' && !updated.status);
    if (!stillVisible) {
      const idx = rows.value.findIndex((r) => r.id === updated.id);
      rows.value = rows.value.filter((r) => r.id !== updated.id);
      total.value = Math.max(0, total.value - 1);
      if (selectedId.value === updated.id)
        selectedId.value = rows.value[Math.min(idx, rows.value.length - 1)]?.id ?? null;
      return;
    }
    rows.value = rows.value.map((r) => (r.id === updated.id ? updated : r));
  }

  /** 确认 / 降低可信度 / 忘掉。返回更新后的记忆，失败抛错由界面提示。 */
  async function review(factId: string, action: Exclude<FactReviewAction, 'refine'>): Promise<MemoryFact> {
    acting.value = true;
    try {
      const updated = await reviewMemoryFact({ fact_id: factId, action });
      replaceRow(updated);
      opts.onChanged?.();
      return updated;
    } finally {
      acting.value = false;
    }
  }

  /** 改正：只改内容，类型和标签沿用原来的。 */
  async function refine(fact: MemoryFact, statement: string): Promise<MemoryFact> {
    acting.value = true;
    try {
      const updated = await reviewMemoryFact({
        fact_id: fact.id,
        action: 'refine',
        statement,
        details_markdown: fact.details_markdown === fact.statement ? statement : fact.details_markdown,
        fact_kind: fact.fact_kind,
        tags_json: fact.tags_json,
      });
      replaceRow(updated);
      opts.onChanged?.();
      return updated;
    } finally {
      acting.value = false;
    }
  }

  async function create(input: NewMemoryInput): Promise<MemoryFact> {
    const aid = opts.agentId.value || undefined;
    const scopeType = input.owner === 'shared' ? 'user' : input.owner === 'workspace' ? 'workspace' : 'agent';
    acting.value = true;
    try {
      const created = await upsertMemoryFact({
        scopeType,
        // user / workspace 留空：后端按当前登录人和工作区补上
        scopeId: scopeType === 'agent' ? aid : undefined,
        agentId: aid,
        statement: input.statement,
        detailsMarkdown: input.statement,
        factKind: input.factKind,
        tagsJson: '[]',
        confidence: 0.9,
        importance: 0.7,
        sourceKind: 'manual',
        status: 'active',
      });
      opts.onChanged?.();
      await load();
      selectedId.value = created.id || selectedId.value;
      return created;
    } finally {
      acting.value = false;
    }
  }

  return {
    status,
    kind,
    owner,
    keyword,
    rows,
    total,
    activeCount,
    archivedCount,
    loading,
    loadingMore,
    error,
    hasMore,
    selectedId,
    selected,
    acting,
    load,
    loadMore,
    select,
    step,
    review,
    refine,
    create,
    duplicates,
    duplicatesSemantic,
    duplicateGroupOf,
    loadDuplicates,
    merge,
  };
}
