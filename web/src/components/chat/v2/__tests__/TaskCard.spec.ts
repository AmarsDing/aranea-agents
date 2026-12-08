// web/src/components/chat/v2/__tests__/TaskCard.spec.ts
// 设计：docs/superpowers/specs/2026-07-23-chat-history-lazy-load-design.md §4.4
import { describe, it, expect, beforeEach } from 'vitest';
import { setActivePinia, createPinia } from 'pinia';
import { mount } from '@vue/test-utils';
import TaskCard from '../TaskCard.vue';
import { useChatActivityStore } from '../../../../stores/chat/activityV2Store';
import type { Task } from '../../../../features/chat/v2Types';

function mkTask(over: Partial<Task> = {}): Task {
  return {
    ID: 't-1',
    SessionID: 'sess-1',
    UserMessage: '帮我写一份季度总结',
    Status: 'completed',
    Seq: 1,
    Version: 1,
    CreatedAt: '2026-07-23T10:00:00Z',
    UpdatedAt: '2026-07-23T10:01:30Z',
    CompletedAt: '2026-07-23T10:01:30Z',
    ...over,
  };
}

describe('TaskCard lazy hydration states', () => {
  beforeEach(() => setActivePinia(createPinia()));

  it('collapsed (!hydrated): renders user panel + header badge/duration, zero execution DOM', () => {
    const wrapper = mount(TaskCard, { props: { task: mkTask(), hydrated: false } });
    // 用户指令面板原样
    expect(wrapper.find('.task-user-panel__text').text()).toBe('帮我写一份季度总结');
    // 2026-07-25：状态徽章 + 耗时移至用户面板头部（原 meta-bar 移除）
    expect(wrapper.find('.task-user-panel__badge').exists()).toBe(true);
    expect(wrapper.find('.task-user-panel__duration').text()).toContain('1m30s');
    expect(wrapper.find('.task-meta-bar').exists()).toBe(false);
    // 零执行过程 DOM
    expect(wrapper.find('.turn-list').exists()).toBe(false);
    expect(wrapper.find('.task-card__collapse-btn').exists()).toBe(false);
  });

  it('collapsed card click emits hydrate', async () => {
    const wrapper = mount(TaskCard, { props: { task: mkTask(), hydrated: false } });
    await wrapper.find('.task-card').trigger('click');
    expect(wrapper.emitted('hydrate')?.length).toBe(1);
    expect(wrapper.emitted('hydrate')?.[0]).toEqual([mkTask()]);
  });

  it('action buttons do not bubble to card click (no hydrate on copy/regenerate)', async () => {
    const wrapper = mount(TaskCard, { props: { task: mkTask(), hydrated: false } });
    await wrapper.find('.task-user-panel__action-btn').trigger('click');
    expect(wrapper.emitted('hydrate')).toBeUndefined();
  });

  it('loading state renders shimmer skeleton (header badge stays in user panel)', () => {
    const wrapper = mount(TaskCard, {
      props: { task: mkTask(), hydrated: false, hydrationState: 'loading' },
    });
    expect(wrapper.find('.task-card__skeleton').exists()).toBe(true);
    expect(wrapper.findAll('.task-card__skeleton-bar').length).toBe(3);
    expect(wrapper.find('.task-meta-bar').exists()).toBe(false);
  });

  it('error state meta-bar shows retry hint and re-emits hydrate on click', async () => {
    const wrapper = mount(TaskCard, {
      props: { task: mkTask(), hydrated: false, hydrationState: 'error' },
    });
    expect(wrapper.find('.task-meta-bar--error').exists()).toBe(true);
    await wrapper.find('.task-card').trigger('click');
    expect(wrapper.emitted('hydrate')?.length).toBe(1);
  });

  it('hydrated + !collapsed: full render + collapse button emits toggle-collapse', async () => {
    const store = useChatActivityStore();
    store.upsertTask(mkTask());
    const wrapper = mount(TaskCard, { props: { task: mkTask(), hydrated: true, collapsed: false } });
    expect(wrapper.find('.task-meta-bar').exists()).toBe(false);
    const btn = wrapper.find('.task-card__collapse-btn');
    expect(btn.exists()).toBe(true);
    await btn.trigger('click');
    expect(wrapper.emitted('toggle-collapse')?.length).toBe(1);
  });

  it('hydrated + collapsed: header badge again (no meta-bar), click emits toggle-collapse (no refetch)', async () => {
    const wrapper = mount(TaskCard, { props: { task: mkTask(), hydrated: true, collapsed: true } });
    // 2026-07-25：徽章+耗时在头部，不再有独立 meta-bar
    expect(wrapper.find('.task-meta-bar').exists()).toBe(false);
    expect(wrapper.find('.task-user-panel__badge').exists()).toBe(true);
    expect(wrapper.find('.task-user-panel__duration').text()).toContain('1m30s');
    await wrapper.find('.task-card').trigger('click');
    expect(wrapper.emitted('toggle-collapse')?.length).toBe(1);
    expect(wrapper.emitted('hydrate')).toBeUndefined();
  });
});

describe('TaskCard generating card visibility', () => {
  beforeEach(() => setActivePinia(createPinia()));

  it('shows waiting bar before first token, hides once reply text streams in latest turn', () => {
    const store = useChatActivityStore();
    const task = mkTask({ Status: 'running', CompletedAt: null });
    store.upsertTask(task);
    store.upsertTurn({
      ID: 'turn-1',
      TaskID: task.ID,
      SessionID: task.SessionID,
      Seq: 1,
      Status: 'running',
      Version: 1,
      StartedAt: '2026-07-23T10:00:01Z',
      CompletedAt: null,
    });
    const wrapper = mount(TaskCard, { props: { task, hydrated: true, collapsed: false } });
    expect(wrapper.find('.task-generating-card').exists()).toBe(true);

    store.upsertStep({
      ID: 'step-reply-1',
      TurnID: 'turn-1',
      TaskID: task.ID,
      SessionID: task.SessionID,
      SpiritSessionID: task.SessionID,
      Kind: 'reply',
      AuthorAgentKey: 'spirit',
      Seq: 1,
      Version: 1,
      Content: '正在为你输出文字内容…',
      Reasoning: '',
      ToolName: '',
      ToolCallID: '',
      ToolArgs: null,
      ToolResult: null,
      ToolDurationMs: 0,
      ToolErrorCode: '',
      Status: 'running',
      IsFinal: false,
      StartedAt: '2026-07-23T10:00:02Z',
      CompletedAt: null,
    });
    const wrapper2 = mount(TaskCard, { props: { task, hydrated: true, collapsed: false } });
    expect(wrapper2.find('.task-generating-card').exists()).toBe(false);
  });

  it('ignores read_file but shows generating bar for silent generate_image and multi-turn Turn 2 wait', () => {
    const store = useChatActivityStore();
    const task = mkTask({ Status: 'running', CompletedAt: null });
    store.upsertTask(task);
    store.upsertTurn({
      ID: 'turn-1',
      TaskID: task.ID,
      SessionID: task.SessionID,
      Seq: 1,
      Status: 'completed',
      Version: 2,
      StartedAt: '2026-07-23T10:00:01Z',
      CompletedAt: '2026-07-23T10:00:03Z',
    });
    store.upsertStep({
      ID: 'step-reply-1',
      TurnID: 'turn-1',
      TaskID: task.ID,
      SessionID: task.SessionID,
      SpiritSessionID: task.SessionID,
      Kind: 'reply',
      AuthorAgentKey: 'spirit',
      Seq: 1,
      Version: 2,
      Content: '第一轮已完成说明',
      Reasoning: '',
      ToolName: '',
      ToolCallID: '',
      ToolArgs: null,
      ToolResult: null,
      ToolDurationMs: 0,
      ToolErrorCode: '',
      Status: 'completed',
      IsFinal: true,
      StartedAt: '2026-07-23T10:00:02Z',
      CompletedAt: '2026-07-23T10:00:03Z',
    });
    // read_file 不应触发“正在生成产物文档”
    store.upsertStep({
      ID: 'step-read-1',
      TurnID: 'turn-1',
      TaskID: task.ID,
      SessionID: task.SessionID,
      SpiritSessionID: task.SessionID,
      Kind: 'action',
      AuthorAgentKey: 'spirit',
      Seq: 2,
      Version: 1,
      Content: '',
      Reasoning: '',
      ToolName: 'read_file',
      ToolCallID: 'call-1',
      ToolArgs: null,
      ToolResult: null,
      ToolDurationMs: 0,
      ToolErrorCode: '',
      Status: 'running',
      IsFinal: false,
      StartedAt: '2026-07-23T10:00:03Z',
      CompletedAt: null,
    });
    expect(
      mount(TaskCard, { props: { task, hydrated: true, collapsed: false } })
        .find('.task-generating-card')
        .exists(),
    ).toBe(false);

    // generate_image 属于静默媒体工具，即便已有回复也应展示进度条
    store.upsertStep({
      ID: 'step-img-1',
      TurnID: 'turn-1',
      TaskID: task.ID,
      SessionID: task.SessionID,
      SpiritSessionID: task.SessionID,
      Kind: 'action',
      AuthorAgentKey: 'spirit',
      Seq: 3,
      Version: 1,
      Content: '',
      Reasoning: '',
      ToolName: 'generate_image',
      ToolCallID: 'call-2',
      ToolArgs: null,
      ToolResult: null,
      ToolDurationMs: 0,
      ToolErrorCode: '',
      Status: 'running',
      IsFinal: false,
      StartedAt: '2026-07-23T10:00:04Z',
      CompletedAt: null,
    });
    expect(
      mount(TaskCard, { props: { task, hydrated: true, collapsed: false } })
        .find('.task-generating-card')
        .exists(),
    ).toBe(true);

    // 完结图片工具并开启 Turn 2（尚无 Turn 2 回复）→ Turn 2 首字等待应展示等待条
    store.upsertStep({
      ID: 'step-img-1',
      TurnID: 'turn-1',
      TaskID: task.ID,
      SessionID: task.SessionID,
      SpiritSessionID: task.SessionID,
      Kind: 'action',
      AuthorAgentKey: 'spirit',
      Seq: 3,
      Version: 2,
      Content: '',
      Reasoning: '',
      ToolName: 'generate_image',
      ToolCallID: 'call-2',
      ToolArgs: null,
      ToolResult: null,
      ToolDurationMs: 100,
      ToolErrorCode: '',
      Status: 'completed',
      IsFinal: false,
      StartedAt: '2026-07-23T10:00:04Z',
      CompletedAt: '2026-07-23T10:00:05Z',
    });
    store.upsertTurn({
      ID: 'turn-2',
      TaskID: task.ID,
      SessionID: task.SessionID,
      Seq: 2,
      Status: 'running',
      Version: 1,
      StartedAt: '2026-07-23T10:00:06Z',
      CompletedAt: null,
    });
    expect(
      mount(TaskCard, { props: { task, hydrated: true, collapsed: false } })
        .find('.task-generating-card')
        .exists(),
    ).toBe(true);
  });
});
