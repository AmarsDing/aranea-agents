import { beforeEach, describe, expect, it, vi } from 'vitest';
import { createPinia, setActivePinia } from 'pinia';
import { searchSessions, listSessionChatMessages } from '../../features/session/api';
import { useChatSessionStore } from '../chat/sessionStore';
import { useChatMessageStore } from '../chat/messageStore';
import type { Session } from '../../features/session/types';

// C3（2026-12-08）：打开一段对话时同一会话的列表 / 消息请求在途合并。

vi.mock('../../features/session/api', () => ({
  searchSessions: vi.fn(),
  listTeamSessions: vi.fn().mockResolvedValue([]),
  listSessionChatMessages: vi.fn(),
  listSessionChatMessagesAfterRevision: vi.fn(),
  createSession: vi.fn(),
  deleteSession: vi.fn(),
  getSession: vi.fn(),
  updateSessionTitle: vi.fn(),
  clearAgentSessions: vi.fn(),
  compactSession: vi.fn(),
  pinSession: vi.fn(),
  unpinSession: vi.fn(),
}));
vi.mock('../sessionMutationBus', () => ({
  emitSessionMutation: vi.fn(),
  onSessionMutation: vi.fn().mockReturnValue(() => {}),
}));
vi.mock('../../features/session/sessionSort', () => ({ sortSessionsForDisplay: <T>(rows: T[]) => rows }));
vi.mock('../../features/chat/activityToolCall', () => ({ clearToolEventCache: vi.fn() }));
vi.mock('../../features/chat/mergeSessionMessages', () => ({
  mergeSessionMessages: <T>(server: T[]) => server,
  mergeIncrementalSessionMessages: <T>(items: T[]) => items,
}));

function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((yes) => {
    resolve = yes;
  });
  return { promise, resolve };
}

const row = (id: string, agent = 'agent-1') => ({ id, agent_id: agent, metadata_json: '' }) as unknown as Session;

beforeEach(() => {
  setActivePinia(createPinia());
  vi.mocked(searchSessions).mockReset();
  vi.mocked(listSessionChatMessages).mockReset();
});

describe('chat session list in-flight dedupe', () => {
  it('shares one first-page request between concurrent loads of the same agent', async () => {
    const pending = deferred<{ items: Session[]; total: number; limit: number; offset: number }>();
    vi.mocked(searchSessions).mockReturnValueOnce(pending.promise);
    const store = useChatSessionStore();
    const a = store.loadAgentSessions('agent-1');
    const b = store.loadAgentSessions('agent-1');
    expect(searchSessions).toHaveBeenCalledTimes(1);
    pending.resolve({ items: [row('s1')], total: 1, limit: 20, offset: 0 });
    await Promise.all([a, b]);
    expect(store.sessions.map((s) => s.id)).toEqual(['s1']);
    expect(store.selectedSession?.id).toBe('s1');
  });

  it('does not merge loads for different agents or refresh-only reloads', async () => {
    vi.mocked(searchSessions).mockResolvedValue({ items: [], total: 0, limit: 20, offset: 0 });
    const store = useChatSessionStore();
    await Promise.all([store.loadAgentSessions('agent-1'), store.loadAgentSessions('agent-1', { refreshOnly: true })]);
    expect(searchSessions).toHaveBeenCalledTimes(2);
  });

  it('adoptAgentWithoutList clears another agent list without any request', async () => {
    vi.mocked(searchSessions).mockResolvedValueOnce({ items: [row('old', 'agent-1')], total: 1, limit: 20, offset: 0 });
    const store = useChatSessionStore();
    await store.loadAgentSessions('agent-1');
    vi.mocked(searchSessions).mockClear();

    store.adoptAgentWithoutList('agent-2');
    expect(store.sessions).toEqual([]);
    expect(store.sessionsTotal).toBe(0);
    expect(searchSessions).not.toHaveBeenCalled();

    // 同一 agent 再次采纳保留已有内容
    store.sessions = [row('s9', 'agent-2')];
    store.adoptAgentWithoutList('agent-2');
    expect(store.sessions.map((s) => s.id)).toEqual(['s9']);
  });
});

describe('chat message in-flight dedupe', () => {
  it('shares one full-history request per session while in flight', async () => {
    const pending = deferred<{ items: never[]; currentRevision: number }>();
    vi.mocked(listSessionChatMessages).mockResolvedValue({ items: [], currentRevision: 1 });
    vi.mocked(listSessionChatMessages).mockReturnValueOnce(pending.promise as never);
    const store = useChatMessageStore();
    const a = store.loadMessages({ sessionId: 'S1', replace: true });
    const b = store.loadMessages({ sessionId: 'S1' });
    const other = store.loadMessages({ sessionId: 'S2' });
    expect(listSessionChatMessages).toHaveBeenCalledTimes(2); // S1 一次 + S2 一次
    pending.resolve({ items: [], currentRevision: 7 });
    await Promise.all([a, b, other]);
    expect(store.sessionRevisionBySession.S1).toBe(7);

    await store.loadMessages({ sessionId: 'S1' });
    expect(listSessionChatMessages).toHaveBeenCalledTimes(3); // 落地后重新请求
  });
});
