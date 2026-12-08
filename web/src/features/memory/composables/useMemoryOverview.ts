// 记忆页「概览」与「待你决定」共用的数据：层级全景（含合计）、生效事实、搁置的改写、画像与场景、写入流水。
// 几份数据各自加载、各自报错，一份失败不拖累其他（重设计方案 §4.10）。
import { computed, ref, watch, type Ref } from 'vue';
import {
  decideMemoryFactPending,
  getMemoryLayerOverview,
  getMemoryProfile,
  listMemoryFactPendings,
  listMemoryFacts,
  listMemoryWriteLog,
} from '../api';
import type {
  MemoryFact,
  MemoryFactDecision,
  MemoryFactPendingItem,
  MemoryLayerOverview,
  MemoryProfile,
  MemoryWriteLogEntry,
} from '../types';
import { isCanaryFact } from '../memoryLabels';

/** 画像和用量按 Agent 的全部生效事实算；单个 Agent 超过这个数时只取最近的这么多条。 */
export const OVERVIEW_FACT_LIMIT = 200;

type BlockError = { overview: string; facts: string; pendings: string; profile: string; writeLog: string };
const NO_ERRORS: BlockError = { overview: '', facts: '', pendings: '', profile: '', writeLog: '' };
const EMPTY_PROFILE: MemoryProfile = { cards: [], scenes: [] };

function errText(e: unknown): string {
  return e instanceof Error ? e.message : String(e);
}

export function useMemoryOverview(agentId: Ref<string | null>) {
  const overview = ref<MemoryLayerOverview | null>(null);
  const activeFacts = ref<MemoryFact[]>([]);
  const activeTotal = ref(0);
  const pendings = ref<MemoryFactPendingItem[]>([]);
  const profile = ref<MemoryProfile>(EMPTY_PROFILE);
  const writeLog = ref<MemoryWriteLogEntry[]>([]);
  const loading = ref(false);
  const errors = ref<BlockError>({ ...NO_ERRORS });
  /** 正在决定的搁置条目 id */
  const deciding = ref<string[]>([]);
  let seq = 0;

  async function load() {
    const aid = agentId.value;
    const mine = ++seq;
    if (!aid) {
      overview.value = null;
      activeFacts.value = [];
      activeTotal.value = 0;
      pendings.value = [];
      profile.value = EMPTY_PROFILE;
      writeLog.value = [];
      return;
    }
    loading.value = true;
    const [ov, facts, pend, prof, log] = await Promise.allSettled([
      getMemoryLayerOverview(aid),
      listMemoryFacts({ agent_id: aid, status: 'active', limit: OVERVIEW_FACT_LIMIT, offset: 0 }),
      listMemoryFactPendings(aid, 'pending', 200),
      getMemoryProfile(aid),
      listMemoryWriteLog(aid, 80),
    ]);
    if (mine !== seq) return;
    const next: BlockError = { ...NO_ERRORS };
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
    // 画像与流水是 P2 新接口：旧后端没有时静默退回（界面按类型汇总、只显示动态）
    if (prof.status === 'fulfilled') profile.value = prof.value;
    else {
      profile.value = EMPTY_PROFILE;
      next.profile = errText(prof.reason);
    }
    if (log.status === 'fulfilled') writeLog.value = log.value;
    else {
      writeLog.value = [];
      next.writeLog = errText(log.reason);
    }
    errors.value = next;
    loading.value = false;
  }

  watch(agentId, () => void load());

  /**
   * 决定一条搁置的改写。返回后端结果；applied=false 说明已在别处决定过。
   * 不在这里重新加载，由调用方在一组决定完后统一刷新。
   */
  async function decide(id: string, decision: MemoryFactDecision, comment = '') {
    deciding.value = [...deciding.value, id];
    try {
      const res = await decideMemoryFactPending(id, decision, comment);
      // 决定过的就从待决定列表里拿掉
      pendings.value = pendings.value.filter((p) => p.id !== id);
      return res;
    } finally {
      deciding.value = deciding.value.filter((x) => x !== id);
    }
  }

  const pendingCount = computed(() => pendings.value.length);
  const factById = computed(() => new Map(activeFacts.value.map((f) => [f.id, f])));
  const totals = computed(() => overview.value?.totals ?? null);

  return {
    overview,
    activeFacts,
    activeTotal,
    pendings,
    pendingCount,
    profile,
    writeLog,
    totals,
    factById,
    loading,
    errors,
    deciding,
    load,
    decide,
  };
}
