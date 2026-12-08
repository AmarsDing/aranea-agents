import { beforeEach, describe, expect, it, vi } from 'vitest';
import { ref } from 'vue';
import { createChatFocusCoordinator } from '../../chatFocusCoordinator';
import { useChatEntityNav, type EntityNavDeps } from '../useChatEntityNav';
import type { Agent } from '../../../agents/types';
import type { Session } from '../../../session/types';

// C3（2026-12-08）：嵌入式对话（会话中心详情）定位到指定会话时不再拉 agent 的侧栏会话列表，
// 也不再为同一个会话重复请求详情。

const fx = vi.hoisted(() => ({
  router: {
    currentRoute: {
      value: { name: 'conversations', query: { session: 'S1', agent: 'agent-2' } } as Record<string, unknown>,
    },
    replace: vi.fn(),
    push: vi.fn(),
  },
  fetchSession: vi.fn(),
  hydrate: vi.fn(),
}));
vi.mock('vue-router', () => ({ useRouter: () => fx.router }));
vi.mock('quasar', () => ({ useQuasar: () => ({ notify: vi.fn() }) }));
vi.mock('../../../../stores/session', () => ({ useSessionStore: () => ({ fetchSession: fx.fetchSession }) }));
vi.mock('../../../../stores/teams', () => ({ useTeamsStore: () => ({}) }));
vi.mock('../../../../stores/platform', () => ({ usePlatformStore: () => ({}) }));
vi.mock('../../agentPlannerSettings', () => ({ hydrateAgentSettings: async (agent: Agent) => agent }));
vi.mock('../../channelFocusLoad', () => ({ hydrateSessionForChannelFocus: fx.hydrate }));

const agentA = { id: 'agent-1', agent_key: 'spirit' } as Agent;
const agentB = { id: 'agent-2', agent_key: 'specialist' } as Agent;
const target = { id: 'S1', agent_id: 'agent-2' } as Session;

function makeDeps(skip: boolean) {
  const sessionStore = {
    entityKind: 'agent',
    sessions: [] as Session[],
    selectedSession: null as Session | null,
    findSessionById: vi.fn(() => undefined),
    loadAgentSessions: vi.fn(async () => undefined),
    adoptAgentWithoutList: vi.fn(),
    resetForAgentSwitch: vi.fn(),
  };
  const deps = {
    appStore: { selectedAgent: agentA, agents: [agentA, agentB], upsertAgent: vi.fn() },
    sessionStore,
    messageStore: { getMessages: () => [], loadMessages: vi.fn(), setMessages: vi.fn() },
    streamManager: { ensureChatStream: vi.fn(), disconnectTeamStream: vi.fn() },
    focusCoordinator: createChatFocusCoordinator(),
    displayAgents: ref([agentA, agentB]),
    displayTeams: ref([]),
    dialogMode: ref('auto'),
    selectedProviderModel: ref(undefined),
    makeSessionTitle: (text: string) => text,
    t: (key: string) => key,
    skipSessionList: () => skip,
  } as unknown as EntityNavDeps;
  return { deps, sessionStore };
}

beforeEach(() => {
  vi.clearAllMocks();
  fx.router.currentRoute.value = { name: 'conversations', query: { session: 'S1', agent: 'agent-2' } };
  fx.fetchSession.mockResolvedValue(target);
});

describe('embedded chat focus (C3)', () => {
  it('skips the agent session list and fetches the session detail only once', async () => {
    const { deps, sessionStore } = makeDeps(true);
    await useChatEntityNav(deps).focusSessionById('S1', 'agent-2');

    expect(sessionStore.loadAgentSessions).not.toHaveBeenCalled();
    expect(sessionStore.adoptAgentWithoutList).toHaveBeenCalledWith('agent-2');
    expect(fx.fetchSession).toHaveBeenCalledTimes(1);
    expect(sessionStore.selectedSession?.id).toBe('S1');
    expect(fx.hydrate).toHaveBeenCalledTimes(1);
  });

  it('still loads the session list for the full chat page', async () => {
    const { deps, sessionStore } = makeDeps(false);
    await useChatEntityNav(deps).focusSessionById('S1', 'agent-2');

    expect(sessionStore.loadAgentSessions).toHaveBeenCalledWith('agent-2');
    expect(sessionStore.adoptAgentWithoutList).not.toHaveBeenCalled();
    expect(fx.fetchSession).toHaveBeenCalledTimes(1);
    expect(sessionStore.selectedSession?.id).toBe('S1');
  });
});
