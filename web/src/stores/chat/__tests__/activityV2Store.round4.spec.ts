import { describe, it, expect, beforeEach, vi } from 'vitest';
import { setActivePinia, createPinia } from 'pinia';
import type { Step, Task, MemberSession, GraphStage, GraphNode } from '../../../features/chat/v2Types';

const listStepsV2Mock = vi.fn();
const listTasksV2Mock = vi.fn();

vi.mock('../../../features/session/v2Api', () => ({
  listTasksV2: (...args: unknown[]) => listTasksV2Mock(...args),
  listTurnsV2: vi.fn().mockResolvedValue([]),
  listStepsV2: (...args: unknown[]) => listStepsV2Mock(...args),
  listTeamStagesV2: vi.fn().mockResolvedValue([]),
  listTeamRunsV2: vi.fn().mockResolvedValue([]),
  listMemberSessionsV2: vi.fn().mockResolvedValue([]),
  listOrphanMemberSessionsV2: vi.fn().mockResolvedValue([]),
  listPlanBoardsV2: vi.fn().mockResolvedValue([]),
  listPlanStepsV2: vi.fn().mockResolvedValue([]),
  listGraphStagesV2: vi.fn().mockResolvedValue([]),
  listGraphNodesV2: vi.fn().mockResolvedValue([]),
}));

import { useChatActivityStore } from '../activityV2Store';

function mkStep(over: Partial<Step> = {}): Step {
  return {
    ID: 'step-1',
    TurnID: 'turn-1',
    TaskID: 'task-1',
    SessionID: 'sess-1',
    SpiritSessionID: 'sess-1',
    Kind: 'reply',
    AuthorAgentKey: 'agent-1',
    Seq: 1,
    Version: 1,
    Content: '',
    Reasoning: '',
    ToolName: '',
    ToolCallID: '',
    ToolArgs: null,
    ToolResult: null,
    ToolDurationMs: 0,
    ToolErrorCode: '',
    Status: 'running',
    IsFinal: false,
    StartedAt: '2026-12-05T00:00:00Z',
    CompletedAt: null,
    ...over,
  };
}

function mkTask(over: Partial<Task> = {}): Task {
  return {
    ID: 'task-1',
    SessionID: 'sess-1',
    UserMessage: 'hello',
    Status: 'running',
    Seq: 1,
    Version: 1,
    CreatedAt: '2026-12-05T00:00:00Z',
    UpdatedAt: '2026-12-05T00:00:00Z',
    CompletedAt: null,
    ...over,
  };
}

function mkMemberSession(over: Partial<MemberSession> = {}): MemberSession {
  return {
    ID: 'ms-1',
    TeamRunID: 'tr-1',
    TeamStageID: 'ts-1',
    TaskID: 'task-1',
    SessionID: 'member-sess-1',
    SpiritSessionID: 'sess-1',
    AgentKey: 'member-a',
    AgentName: 'Member A',
    AvatarURL: '',
    Status: 'running',
    Seq: 1,
    Version: 1,
    StartedAt: '2026-12-05T00:00:00Z',
    FinishedAt: null,
    Error: '',
    ...over,
  };
}

function mkGraphStage(over: Partial<GraphStage> = {}): GraphStage {
  return {
    ID: 'gs-1',
    TaskID: 'task-1',
    TurnID: 'turn-1',
    SessionID: 'sess-1',
    PlanBoardID: 'pb-1',
    Nodes: [],
    Status: 'running',
    StartedAt: '2026-12-05T00:00:00Z',
    CompletedAt: null,
    Seq: 1,
    Version: 1,
    ...over,
  };
}

function mkGraphNode(over: Partial<GraphNode> = {}): GraphNode {
  return {
    ID: 'gn-1',
    GraphStageID: 'gs-1',
    Label: 'Node 1',
    DagNodeID: 'n1',
    TeamStageID: '',
    Status: 'running',
    DependsOn: [],
    ...over,
  };
}

describe('activityV2Store round-4 safeguards', () => {
  let store: ReturnType<typeof useChatActivityStore>;

  beforeEach(() => {
    setActivePinia(createPinia());
    store = useChatActivityStore();
    listStepsV2Mock.mockReset();
    listTasksV2Mock.mockReset();
  });

  it('preserves streamed Content and Reasoning on same-version non-terminal upsertStep with empty text', () => {
    store.upsertStep(mkStep({ ID: 's1', Version: 2, Status: 'running', Content: '', Reasoning: '' }));
    store.appendStepDelta('s1', 'reasoning', 'thinking...', 1);
    store.appendStepDelta('s1', 'content', 'partial answer', 2);

    // Same-version metadata-only running update arrives with empty Content/Reasoning.
    store.upsertStep(
      mkStep({
        ID: 's1',
        Version: 2,
        Status: 'running',
        Content: '',
        Reasoning: '',
        NoticeType: 'streaming_checkpoint',
      }),
    );

    const step = store.steps.get('s1');
    expect(step?.Content).toBe('partial answer');
    expect(step?.Reasoning).toBe('thinking...');
    expect(step?.NoticeType).toBe('streaming_checkpoint');
  });

  it('drops stale ensureMemberStepsLoaded response after clearSession', async () => {
    let resolveSteps!: (v: Step[]) => void;
    let resolveTasks!: (v: Task[]) => void;
    listStepsV2Mock.mockImplementationOnce(
      () =>
        new Promise<Step[]>((resolve) => {
          resolveSteps = resolve;
        }),
    );
    listTasksV2Mock.mockImplementationOnce(
      () =>
        new Promise<Task[]>((resolve) => {
          resolveTasks = resolve;
        }),
    );

    store.upsertMemberSession(mkMemberSession({ SessionID: 'member-sess-1', SpiritSessionID: 'sess-1' }));
    const loadPromise = store.ensureMemberStepsLoaded(['member-sess-1']);

    // Switching away clears sess-1 before the lazy fetch resolves.
    store.clearSession('sess-1');

    resolveSteps([mkStep({ ID: 'stale-step', SessionID: 'member-sess-1', SpiritSessionID: 'sess-1', Content: 'stale' })]);
    resolveTasks([mkTask({ ID: 'stale-task', SessionID: 'member-sess-1' })]);
    await loadPromise;

    expect(store.steps.has('stale-step')).toBe(false);
    expect(store.tasks.has('stale-task')).toBe(false);
  });

  it('clearSession removes session graphStages/graphNodes and resets member step cache without touching other sessions', () => {
    store.upsertTask(mkTask({ ID: 't-a', SessionID: 'sess-a' }));
    store.upsertTask(mkTask({ ID: 't-b', SessionID: 'sess-b' }));
    store.upsertGraphStage(mkGraphStage({ ID: 'gs-a', TaskID: 't-a', SessionID: 'sess-a' }));
    store.upsertGraphNode(mkGraphNode({ ID: 'gn-a', GraphStageID: 'gs-a' }));
    store.upsertGraphStage(mkGraphStage({ ID: 'gs-b', TaskID: 't-b', SessionID: 'sess-b' }));

    store.clearSession('sess-a');

    expect(store.tasks.has('t-a')).toBe(false);
    expect(store.graphStages.has('gs-a')).toBe(false);
    expect(store.graphNodes.has('gn-a')).toBe(false);
    expect(store.tasks.has('t-b')).toBe(true);
    expect(store.graphStages.has('gs-b')).toBe(true);
  });
});
