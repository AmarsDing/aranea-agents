// 记忆页（/memory）的页面级状态：看谁的记忆、当前视图、各视图的数据。
// 2026-12-07 重设计：五个视图（概览 / 记忆库 / 待你决定 / 回想 / 运行），见 docs/aranea-agents/design/2026-12-07-记忆页重设计方案.md。
import { computed, onMounted, reactive, ref, watch, type InjectionKey } from 'vue';
import { useI18n } from 'vue-i18n';
import { useQuasar } from 'quasar';
import { confirm } from '../../composables/useAppConfirm';
import type { FactReviewAction, MemoryFact } from './types';
import type { NewMemoryInput } from './composables/useMemoryLibrary';
import { useRoute } from 'vue-router';
import type { Agent } from '../agents/types';
import type { Session } from '../session/types';
import { useAgentsCatalogStore } from '../../stores/agents/catalog';
import { useAuthStore } from '../../stores/auth';
import { useSessionStore } from '../../stores/session';
import { useMemoryStore } from '../../stores/memory';
import { resolveMemoryCenterTab, type MemoryCenterTab, type MemoryLibraryDisplay } from './memoryCenterTabs';
import { parseMemoryCenterDeepLink } from './memoryCenterDeepLink';
import { useMemoryCenterSessionMemory } from './useMemoryCenterSessionMemory';
import { useMemoryCenterTrust } from './useMemoryCenterTrust';
import { useMemoryOverview } from './composables/useMemoryOverview';
import { useMemoryLibrary } from './composables/useMemoryLibrary';
import { isForbiddenApiError } from '../../utils/kratosError';
import { getMemoryFootprint } from './api';
import { EMPTY_FOOTPRINT, pickDefaultAgent, type MemoryFootprint } from './memoryFootprint';

export function useMemoryCenterPage() {
  const { t } = useI18n();
  const $q = useQuasar();
  const route = useRoute();
  const agentsCatalog = useAgentsCatalogStore();
  const authStore = useAuthStore();
  const sessionStore = useSessionStore();
  const memoryStore = useMemoryStore();
  const isPlatformAdmin = computed(() => authStore.isPlatformAdmin);

  const tab = ref<MemoryCenterTab>('overview');
  const libraryDisplay = ref<MemoryLibraryDisplay>('list');
  const agents = ref<Agent[]>([]);
  const sessions = ref<Session[]>([]);
  const selectedAgentId = ref<string | null>(null);
  const selectedSessionId = ref<string | null>(null);
  const loadingAgents = ref(false);
  const loadingSessions = ref(false);
  const error = ref('');
  /** 403 / PERMISSION_DENIED：页面渲染 forbidden 态，不提供重试。 */
  const forbidden = ref(false);
  const pendingSessionId = ref<string | null>(null);
  const pendingAgentKey = ref<string | null>(null);
  const pendingFactId = ref<string | null>(null);

  const overview = reactive(useMemoryOverview(selectedAgentId));
  const library = reactive(
    useMemoryLibrary({
      agentId: selectedAgentId,
      // 记忆库里的改动会影响画像、用量和待决定数
      onChanged: () => void overview.load(),
    }),
  );
  const sessionMemory = reactive(useMemoryCenterSessionMemory({ selectedSessionId }));
  const trust = reactive(
    useMemoryCenterTrust({
      selectedAgentId,
      agents,
      loadFacts: async () => {
        await Promise.all([library.load(), overview.load()]);
      },
    }),
  );

  const workerStatus = computed(() => memoryStore.workerStatus);
  const loadingWorkerStatus = computed(() => memoryStore.loadingWorkerStatus);

  const agentOptions = computed(() =>
    agents.value.map((agent) => ({ label: agent.display_name || agent.agent_key, value: agent.id })),
  );
  const selectedAgentName = computed(
    () => agentOptions.value.find((o) => o.value === selectedAgentId.value)?.label ?? '',
  );

  /** 「待你决定」的总数：搁置的改写 + 冲突 + 敏感信息 + 连带改动 + 自我调整提案。 */
  const inboxCount = computed(
    () =>
      overview.pendingCount +
      trust.conflictFacts.length +
      trust.piiFacts.length +
      trust.cascadeProposals.length +
      trust.evolutionProposals.length,
  );

  function applyRouteDeepLink() {
    const link = parseMemoryCenterDeepLink(route.query as Record<string, unknown>, isPlatformAdmin.value);
    tab.value = link.tab;
    if (link.display) libraryDisplay.value = link.display;
    if (link.kind) library.kind = link.kind;
    if (link.agentId) selectedAgentId.value = link.agentId;
    if (link.agentKey) pendingAgentKey.value = link.agentKey;
    if (link.sessionId) pendingSessionId.value = link.sessionId;
    if (link.factId) pendingFactId.value = link.factId;
    if (link.keyword) library.keyword = link.keyword;
    if (link.clearFactStatus) library.status = 'active';
  }

  onMounted(() => {
    applyRouteDeepLink();
    void loadAll();
  });

  // 带 factId 的链接：列表加载到它时选中
  watch(
    () => library.rows,
    (rows) => {
      if (!pendingFactId.value) return;
      if (rows.some((r) => r.id === pendingFactId.value)) {
        library.select(pendingFactId.value);
        pendingFactId.value = null;
      }
    },
  );

  watch(selectedAgentId, async () => {
    if (!pendingSessionId.value) selectedSessionId.value = null;
    try {
      await Promise.all([loadSessions(), loadTrust()]);
    } catch (err) {
      error.value = err instanceof Error ? err.message : t('memory.error.loadFailed');
    }
  });

  watch(isPlatformAdmin, (admin) => {
    if (!admin && tab.value === 'ops') {
      tab.value = 'inbox';
      return;
    }
    const tabQ = typeof route.query.tab === 'string' ? route.query.tab.trim() : '';
    if (admin && tabQ === 'ops') tab.value = 'ops';
  });

  function selectMemoryTab(target: string) {
    tab.value = resolveMemoryCenterTab(target, isPlatformAdmin.value);
  }

  async function loadTrust() {
    await Promise.all([trust.loadEvolution(), trust.loadCascade(), trust.loadPIIFacts(), trust.loadConflictingFacts()]);
  }

  async function loadAll() {
    error.value = '';
    forbidden.value = false;
    try {
      const prevAgentId = selectedAgentId.value;
      await loadAgents();
      // 换了 Agent 的话，watch(selectedAgentId) 会接着加载；没换就在这里刷新
      if (selectedAgentId.value === prevAgentId) {
        await Promise.all([loadSessions(), loadTrust(), overview.load(), library.load()]);
      }
    } catch (err) {
      error.value = err instanceof Error ? err.message : t('memory.error.loadFailed');
      forbidden.value = isForbiddenApiError(err);
    }
  }

  /** 平台视角：哪些 Agent 有记忆（只有管理员拿得到，拿不到就是空表） */
  const footprint = ref<MemoryFootprint>(EMPTY_FOOTPRINT);

  async function loadAgents() {
    loadingAgents.value = true;
    try {
      const [list, fp] = await Promise.all([
        agentsCatalog.fetchAgents({ limit: 500 }), // shortcut: 后端上限 500；Agent 超过 500 个时改成服务端搜索
        getMemoryFootprint().catch(() => EMPTY_FOOTPRINT),
      ]);
      agents.value = list;
      footprint.value = fp;
      if (pendingAgentKey.value) {
        const matched = agents.value.find((agent) => agent.agent_key === pendingAgentKey.value);
        if (matched) selectedAgentId.value = matched.id;
        pendingAgentKey.value = null;
      }
      // 默认选记忆最多的 Agent；列表第一个往往什么都没有
      if (!selectedAgentId.value) {
        selectedAgentId.value = pickDefaultAgent(
          agents.value.map((a) => a.id),
          footprint.value,
        );
      }
    } finally {
      loadingAgents.value = false;
    }
  }

  async function loadSessions() {
    loadingSessions.value = true;
    try {
      await sessionStore.loadSessions({ agent_id: selectedAgentId.value || undefined, limit: 30 });
      sessions.value = sessionStore.sessions;
      if (pendingSessionId.value) {
        const found = sessions.value.some((session) => session.id === pendingSessionId.value);
        if (found) selectedSessionId.value = pendingSessionId.value;
        pendingSessionId.value = null;
      }
      if (!selectedSessionId.value && sessions.value.length) {
        selectedSessionId.value = sessions.value[0].id;
      }
    } finally {
      loadingSessions.value = false;
    }
  }

  // ——— 跨视图的动作：跳转、改正、忘掉、新建 ———
  /** 待你决定里当前选中的一项：rewrite:<目标记忆 id> 或 conflict / pii / cascade / evolution */
  const inboxSelection = ref('');
  const editDialog = reactive({
    open: false,
    mode: 'refine' as 'refine' | 'create',
    fact: null as MemoryFact | null,
    /** 改正存好后要接着做的事（如待你决定里「自己写一条替换」要作废这一组提议） */
    onSaved: null as null | (() => Promise<void> | void),
  });

  function goTo(target: string) {
    if (target === 'library-timeline' || target === 'library-graph') {
      libraryDisplay.value = target === 'library-timeline' ? 'timeline' : 'graph';
      tab.value = 'library';
      return;
    }
    if (target === 'library') libraryDisplay.value = 'list';
    selectMemoryTab(target);
  }

  /** 在记忆库列表里打开一条记忆；它不在当前筛选里时清掉筛选再找。 */
  async function openFact(id: string) {
    libraryDisplay.value = 'list';
    tab.value = 'library';
    if (library.rows.some((r) => r.id === id)) {
      library.select(id);
      return;
    }
    pendingFactId.value = id;
    library.kind = '';
    library.owner = '';
    library.keyword = '';
    library.status = 'active';
    await library.load();
  }

  function openKind(kind: string) {
    libraryDisplay.value = 'list';
    tab.value = 'library';
    library.status = 'active';
    library.kind = kind;
  }

  function openPending(targetId: string) {
    inboxSelection.value = `rewrite:${targetId}`;
    tab.value = 'inbox';
  }

  function notifyFail(e: unknown) {
    $q.notify({
      type: 'negative',
      message: t('memoryPage.detail.failed', { msg: e instanceof Error ? e.message : String(e) }),
    });
  }

  async function review(fact: MemoryFact, action: Exclude<FactReviewAction, 'refine'>) {
    try {
      await library.review(fact.id, action);
      $q.notify({ type: 'positive', message: t(`memoryPage.detail.done.${action}`), timeout: 1500 });
    } catch (e) {
      notifyFail(e);
    }
  }

  async function forget(fact: MemoryFact) {
    const ok = await confirm({
      title: t('memoryPage.detail.forgetTitle'),
      message: `「${fact.statement}」

${t('memoryPage.detail.forgetMessage')}`,
      tone: 'danger',
      confirmLabel: t('memoryPage.detail.forget'),
      icon: 'delete_outline',
    });
    if (ok) await review(fact, 'archive');
  }

  function openRefine(fact: MemoryFact, onSaved?: () => Promise<void> | void) {
    editDialog.fact = fact;
    editDialog.mode = 'refine';
    editDialog.onSaved = onSaved ?? null;
    editDialog.open = true;
  }

  function openCreate() {
    editDialog.fact = null;
    editDialog.onSaved = null;
    editDialog.mode = 'create';
    editDialog.open = true;
  }

  async function submitRefine(statement: string) {
    if (!editDialog.fact) return;
    try {
      await library.refine(editDialog.fact, statement);
      editDialog.open = false;
      $q.notify({ type: 'positive', message: t('memoryPage.detail.done.refine'), timeout: 1500 });
      const after = editDialog.onSaved;
      editDialog.onSaved = null;
      if (after) await after();
    } catch (e) {
      notifyFail(e);
    }
  }

  async function submitCreate(input: NewMemoryInput) {
    try {
      await library.create(input);
      editDialog.open = false;
      $q.notify({ type: 'positive', message: t('memoryPage.create.done'), timeout: 1500 });
    } catch (e) {
      notifyFail(e);
    }
  }

  async function loadWorkerStatus() {
    await memoryStore.loadWorkerStatus();
  }

  async function handleDeadLetterReplay(id: number) {
    await memoryStore.replayDeadLetter(id);
  }

  async function handleDeadLetterAbandon(id: number) {
    await memoryStore.abandonDeadLetter(id);
  }

  return {
    tab,
    libraryDisplay,
    isPlatformAdmin,
    selectMemoryTab,
    agents,
    agentOptions,
    selectedAgentId,
    selectedAgentName,
    footprint,
    sessions,
    selectedSessionId,
    loadingAgents,
    loadingSessions,
    error,
    forbidden,
    overview,
    library,
    sessionMemory,
    trust,
    inboxCount,
    workerStatus,
    loadingWorkerStatus,
    inboxSelection,
    editDialog,
    goTo,
    openFact,
    openKind,
    openPending,
    review,
    forget,
    openRefine,
    openCreate,
    submitRefine,
    submitCreate,
    loadAll,
    loadWorkerStatus,
    handleDeadLetterReplay,
    handleDeadLetterAbandon,
  };
}

/** 页面把整份状态 reactive 之后 provide 给各视图（视图里直接读写，不经 props）。 */
export type MemoryPageContext = ReturnType<typeof createMemoryPageContext>;
export const MEMORY_PAGE_KEY: InjectionKey<MemoryPageContext> = Symbol('memoryPage');

export function createMemoryPageContext() {
  return reactive(useMemoryCenterPage());
}
