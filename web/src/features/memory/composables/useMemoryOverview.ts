// 记忆页「概览」与「待你决定」共用的数据：层级全景、生效事实（画像与用量）、搁置的改写。
// 三份数据各自加载、各自报错，一份失败不拖累其他（重设计方案 §4.10）。
import { computed, ref, watch, type Ref } from 'vue';
import { getMemoryLayerOverview, listMemoryFactPendings, listMemoryFacts } from '../api';
import type { MemoryFact, MemoryFactPendingItem, MemoryLayerOverview } from '../types';
import { isCanaryFact } from '../memoryLabels';

/** 画像和用量按 Agent 的全部生效事实算；单个 Agent 超过这个数时只取最近的这么多条。 */
export const OVERVIEW_FACT_LIMIT = 200;

type BlockError = { overview: string; facts: string; pendings: string };

function errText(e: unknown): string {
  return e instanceof Error ? e.message : String(e);
}

export function useMemoryOverview(agentId: Ref<string | null>) {
  const overview = ref<MemoryLayerOverview | null>(null);
  const activeFacts = ref<MemoryFact[]>([]);
  const activeTotal = ref(0);
  const pendings = ref<MemoryFactPendingItem[]>([]);
  const loading = ref(false);
  const errors = ref<BlockError>({ overview: '', facts: '', pendings: '' });
  let seq = 0;

  async function load() {
    const aid = agentId.value;
    const mine = ++seq;
    if (!aid) {
      overview.value = null;
      activeFacts.value = [];
      activeTotal.value = 0;
      pendings.value = [];
      return;
    }
    loading.value = true;
    const [ov, facts, pend] = await Promise.allSettled([
      getMemoryLayerOverview(aid),
      listMemoryFacts({ agent_id: aid, status: 'active', limit: OVERVIEW_FACT_LIMIT, offset: 0 }),
      listMemoryFactPendings(aid, 'pending', 200),
    ]);
    if (mine !== seq) return;
    const next: BlockError = { overview: '', facts: '', pendings: '' };
    if (ov.status === 'fulfilled') overview.value = ov.value;
    else {
      overview.value = null;
      next.overview = errText(ov.reason);
    }
    if (facts.status === 'fulfilled') {
      activeFacts.value = facts.value.items.filter((f) => !isCanaryFact(f));
      activeTotal.value = facts.value.filtered_count ?? facts.value.total;
    } else {
      activeFacts.value = [];
      activeTotal.value = 0;
      next.facts = errText(facts.reason);
    }
    if (pend.status === 'fulfilled') pendings.value = pend.value;
    else {
      pendings.value = [];
      next.pendings = errText(pend.reason);
    }
    errors.value = next;
    loading.value = false;
  }

  watch(agentId, () => void load());

  const pendingCount = computed(() => pendings.value.length);
  const factById = computed(() => new Map(activeFacts.value.map((f) => [f.id, f])));

  return { overview, activeFacts, activeTotal, pendings, pendingCount, factById, loading, errors, load };
}
