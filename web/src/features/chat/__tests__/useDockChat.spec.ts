import { defineComponent, ref } from 'vue';
import { mount } from '@vue/test-utils';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { Recipient } from '../../today/command';
import { useDockChat } from '../useDockChat';

const mocks = vi.hoisted(() => ({
  createSession: vi.fn(),
  deleteSession: vi.fn(),
  listSessions: vi.fn(),
  listTeamSessions: vi.fn(),
  listSessionChatMessages: vi.fn(),
  sendMessage: vi.fn(),
  stopGeneration: vi.fn(),
  retrySession: vi.fn(),
  connect: vi.fn(),
  disconnect: vi.fn(),
}));

vi.mock('../../session/api', () => ({
  createSession: mocks.createSession,
  deleteSession: mocks.deleteSession,
  listSessions: mocks.listSessions,
  listTeamSessions: mocks.listTeamSessions,
  listSessionChatMessages: mocks.listSessionChatMessages,
}));

vi.mock('../api', () => ({
  sendMessage: mocks.sendMessage,
  stopGeneration: mocks.stopGeneration,
  retrySession: mocks.retrySession,
}));

vi.mock('../useEnvelopeStream', () => ({
  createChatStream: () => ({
    connected: ref(true),
    connect: mocks.connect,
    disconnect: mocks.disconnect,
  }),
  createTeamStream: () => ({
    connected: ref(true),
    connect: mocks.connect,
    disconnect: mocks.disconnect,
  }),
}));

describe('useDockChat sendChat concurrency guard', () => {
  beforeEach(() => {
    window.localStorage.clear();
    vi.clearAllMocks();
  });

  it('drops duplicate concurrent sendChat calls before ensureRecipients resolves so only one session is created', async () => {
    let resolveRecipients!: () => void;
    const ensureRecipients = vi.fn(
      () =>
        new Promise<void>((resolve) => {
          resolveRecipients = resolve;
        }),
    );
    const recipients = ref<Recipient[]>([{ kind: 'agent', id: 'agent-1', key: '__spirit__', name: 'Spirit' }]);

    mocks.createSession.mockResolvedValue({ id: 'sess-1', title: 'Hello' });
    mocks.sendMessage.mockResolvedValue({ status: 'accepted' });

    let chat!: ReturnType<typeof useDockChat>;
    const Host = defineComponent({
      setup() {
        chat = useDockChat({
          recipients,
          ensureRecipients,
          fallbackErrorText: () => 'failed',
          noAgentText: () => 'no-agent',
        });
        return () => null;
      },
    });
    const wrapper = mount(Host);

    const p1 = chat.sendChat('Hello world', []);
    const p2 = chat.sendChat('Hello world', []);
    resolveRecipients();

    const [r1, r2] = await Promise.all([p1, p2]);
    expect(r1).toBe(true);
    expect(r2).toBe(false);
    expect(mocks.createSession).toHaveBeenCalledTimes(1);
    expect(mocks.sendMessage).toHaveBeenCalledTimes(1);
    wrapper.unmount();
  });
});
