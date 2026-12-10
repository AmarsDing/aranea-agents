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
  dispatchCodingTask: vi.fn(),
  getCodingTask: vi.fn(),
  listCodingTaskEvents: vi.fn(),
  cancelCodingTask: vi.fn(),
  resumeCodingSession: vi.fn(),
  listDispatchTargets: vi.fn(),
  patchSessionMetadata: vi.fn(),
  executeGraph: vi.fn(),
  getGraphExecution: vi.fn(),
  cancelGraphExecution: vi.fn(),
}));

vi.mock('../../session/api', () => ({
  createSession: mocks.createSession,
  deleteSession: mocks.deleteSession,
  listSessions: mocks.listSessions,
  listTeamSessions: mocks.listTeamSessions,
  listSessionChatMessages: mocks.listSessionChatMessages,
  patchSessionMetadata: mocks.patchSessionMetadata,
}));

vi.mock('../../graph/api', () => ({
  executeGraph: mocks.executeGraph,
  getGraphExecution: mocks.getGraphExecution,
  cancelGraphExecution: mocks.cancelGraphExecution,
}));

vi.mock('../api', () => ({
  sendMessage: mocks.sendMessage,
  stopGeneration: mocks.stopGeneration,
  retrySession: mocks.retrySession,
}));

vi.mock('../../coding/api', () => ({
  dispatchCodingTask: mocks.dispatchCodingTask,
  getCodingTask: mocks.getCodingTask,
  listCodingTaskEvents: mocks.listCodingTaskEvents,
  cancelCodingTask: mocks.cancelCodingTask,
  resumeCodingSession: mocks.resumeCodingSession,
  listDispatchTargets: mocks.listDispatchTargets,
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

  it('supports selecting a coding tool target in dock chat and dispatching via coding bridge API', async () => {
    vi.useFakeTimers();
    try {
      const recipients = ref<Recipient[]>([{ kind: 'agent', id: 'sp-1', key: '__spirit__', name: '精灵助手' }]);
      mocks.createSession.mockResolvedValue({ id: 'anchor-1', title: '检查登录鉴权' });
      mocks.dispatchCodingTask.mockResolvedValue({ task: { id: 'ct-1', status: 'running' } });
      mocks.listCodingTaskEvents.mockResolvedValue([
        { seq: 1, kind: 'assistant_message', text: '已完成登录鉴权巡检并修复边界判断。' },
      ]);
      mocks.getCodingTask.mockResolvedValue({ id: 'ct-1', status: 'done', summary: '巡检完成' });

      let chat!: ReturnType<typeof useDockChat>;
      const Host = defineComponent({
        setup() {
          chat = useDockChat({
            recipients,
            ensureRecipients: async () => undefined,
            fallbackErrorText: () => 'failed',
            noAgentText: () => 'no-agent',
          });
          return () => null;
        },
      });
      const wrapper = mount(Host);

      await chat.selectTarget({
        kind: 'tool',
        id: 'claude_code',
        key: 'claude_code',
        name: 'Claude Code',
        project: 'aranea-agents',
      });
      expect(chat.currentTarget.value).toMatchObject({ kind: 'tool', key: 'claude_code', project: 'aranea-agents' });

      const ok = await chat.sendChat('检查登录鉴权', []);
      expect(ok).toBe(true);
      expect(mocks.dispatchCodingTask).toHaveBeenCalledWith(
        expect.objectContaining({
          sessionId: 'anchor-1',
          agentKey: 'claude_code',
          projectQuery: 'aranea-agents',
        }),
      );

      await vi.advanceTimersByTimeAsync(800);
      expect(chat.streaming.value).toBe(false);
      expect(chat.messages.value[1]?.content).toContain('已完成登录鉴权巡检');
      wrapper.unmount();
    } finally {
      vi.useRealTimers();
    }
  });

  it('supports selecting a Flow target in dock chat and executing deterministic Graph workflow', async () => {
    vi.useFakeTimers();
    try {
      const recipients = ref<Recipient[]>([{ kind: 'agent', id: 'sp-1', key: '__spirit__', name: '精灵助手' }]);
      mocks.createSession.mockResolvedValue({ id: 'anchor-flow-1', title: '发布审批' });
      mocks.patchSessionMetadata.mockResolvedValue({});
      mocks.executeGraph.mockResolvedValue({ executionId: 'gexec-1', status: 'running' });
      mocks.getGraphExecution.mockResolvedValue({
        executionId: 'gexec-1',
        graphId: 'approval',
        sessionId: 'anchor-flow-1',
        status: 'completed',
        currentState: { review_result: '审批已通过，准予按计划上线。' },
        steps: [{ nodeId: 'draft', stepIndex: 0, status: 'completed', inputState: {}, outputState: {}, error: '', timestamp: '' }],
        interruptNode: '',
        errorMessage: '',
        currentNode: 'finish',
        lineageId: '',
        startedAt: '',
        finishedAt: '',
      });

      let chat!: ReturnType<typeof useDockChat>;
      const Host = defineComponent({
        setup() {
          chat = useDockChat({
            recipients,
            ensureRecipients: async () => undefined,
            fallbackErrorText: () => 'failed',
            noAgentText: () => 'no-agent',
          });
          return () => null;
        },
      });
      const wrapper = mount(Host);

      await chat.selectTarget({
        kind: 'flow',
        id: 'approval',
        key: 'approval',
        name: '审批流',
        flowInputKeys: ['user_input', 'input'],
      });
      const ok = await chat.sendChat('提交双十二大促发布审批', []);
      expect(ok).toBe(true);
      expect(mocks.executeGraph).toHaveBeenCalledWith(
        'approval',
        'anchor-flow-1',
        expect.objectContaining({
          user_input: '提交双十二大促发布审批',
          input: '提交双十二大促发布审批',
        }),
      );

      await vi.advanceTimersByTimeAsync(800);
      expect(chat.streaming.value).toBe(false);
      expect(chat.messages.value[1]?.content).toContain('审批已通过');
      wrapper.unmount();
    } finally {
      vi.useRealTimers();
    }
  });
});
