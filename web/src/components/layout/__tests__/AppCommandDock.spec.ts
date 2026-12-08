import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils';
import { nextTick, ref } from 'vue';
import { createI18n } from 'vue-i18n';
import AppCommandDock from '../AppCommandDock.vue';
import { OPEN_DOCK_EVENT } from '../../../features/tasks/quickAdd';
import type { V2WsEnvelope } from '../../../features/chat/v2Types';

const mocks = vi.hoisted(() => ({
  quickAdd: vi.fn(),
  notify: vi.fn(),
  push: vi.fn(),
  createSession: vi.fn(),
  deleteSession: vi.fn(),
  listSessions: vi.fn(),
  listTeamSessions: vi.fn(),
  listSessionChatMessages: vi.fn(),
  sendMessage: vi.fn(),
  stopGeneration: vi.fn(),
  retrySession: vi.fn(),
  uploadArtifact: vi.fn(),
  streamConnect: vi.fn(),
  streamDisconnect: vi.fn(),
  onV2Event: null as ((env: V2WsEnvelope) => void) | null,
}));

vi.mock('../../../features/tasks/quickAdd', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../../features/tasks/quickAdd')>()),
  quickAdd: mocks.quickAdd,
}));

vi.mock('../../../features/tasks/useTaskDispatch', () => ({
  useTaskDispatch: () => ({
    recipients: ref([
      { kind: 'agent', id: 's1', key: '__spirit__', name: '精灵助手' },
      { kind: 'agent', id: 'a1', key: 'writer', name: '写手' },
    ]),
    ensureRecipients: vi.fn(async () => undefined),
    dispatch: vi.fn(),
  }),
}));

vi.mock('../../../features/session/api', () => ({
  createSession: mocks.createSession,
  deleteSession: mocks.deleteSession,
  listSessions: mocks.listSessions,
  listTeamSessions: mocks.listTeamSessions,
  listSessionChatMessages: mocks.listSessionChatMessages,
}));

vi.mock('../../../features/chat/api', () => ({
  sendMessage: mocks.sendMessage,
  stopGeneration: mocks.stopGeneration,
  retrySession: mocks.retrySession,
}));

vi.mock('../../../features/artifact/api', () => ({
  uploadArtifact: mocks.uploadArtifact,
}));

vi.mock('../../../features/chat/useEnvelopeStream', () => ({
  createChatStream: (_sid: string, opts?: { onV2Event?: (env: V2WsEnvelope) => void }) => {
    mocks.onV2Event = opts?.onV2Event ?? null;
    return {
      connected: ref(true),
      connect: mocks.streamConnect,
      disconnect: mocks.streamDisconnect,
    };
  },
  createTeamStream: (_sid: string, opts?: { onV2Event?: (env: V2WsEnvelope) => void }) => {
    mocks.onV2Event = opts?.onV2Event ?? null;
    return {
      connected: ref(true),
      connect: mocks.streamConnect,
      disconnect: mocks.streamDisconnect,
    };
  },
}));

vi.mock('quasar', async (importOriginal) => ({
  ...(await importOriginal<typeof import('quasar')>()),
  useQuasar: () => ({ notify: mocks.notify }),
}));

vi.mock('vue-router', () => ({ useRouter: () => ({ push: mocks.push }) }));

const wrappers: VueWrapper[] = [];
const i18n = createI18n({ legacy: false, locale: 'zh-CN', missingWarn: false, fallbackWarn: false });

function setup() {
  const wrapper = mount(AppCommandDock, {
    attachTo: document.body,
    global: {
      plugins: [i18n],
      directives: {
        'close-popup': {},
      },
      stubs: {
        QIcon: true,
        QTooltip: true,
        QMenu: { template: '<div class="q-menu-stub"><slot /></div>' },
        QList: { template: '<div><slot /></div>' },
        QItem: { template: '<div @click="$emit(\'click\')"><slot /></div>' },
        QItemSection: { template: '<div><slot /></div>' },
        QItemLabel: { template: '<span><slot /></span>' },
        Transition: { template: '<slot />' },
      },
    },
  });
  wrappers.push(wrapper);
  return wrapper;
}

async function openDock(wrapper: VueWrapper) {
  await wrapper.find('.app-dock__tab').trigger('click');
  await flushPromises();
}

beforeEach(() => {
  window.localStorage.clear();
  vi.clearAllMocks();
  mocks.onV2Event = null;
  mocks.listSessions.mockResolvedValue([]);
  mocks.listTeamSessions.mockResolvedValue([]);
  mocks.listSessionChatMessages.mockResolvedValue({ items: [], currentRevision: 0 });
  mocks.deleteSession.mockResolvedValue(undefined);
});

afterEach(() => {
  wrappers.splice(0).forEach((wrapper) => wrapper.unmount());
  document.body.innerHTML = '';
});

describe('AppCommandDock', () => {
  it('starts as the bottom tab, has no redundant collapse circle in input bar, and lights up the plane button when ready', async () => {
    const wrapper = setup();
    expect(wrapper.find('.app-dock__panel').exists()).toBe(false);
    expect(document.documentElement.style.getPropertyValue('--app-dock-space')).toBe('40px');

    await openDock(wrapper);
    expect(wrapper.find('.app-dock__panel').exists()).toBe(true);
    expect(wrapper.find('.app-dock__history-toggle').exists()).toBe(false);
    expect(wrapper.find('.app-dock__assign .app-dock__handover-svg').exists()).toBe(true);
    expect(document.activeElement).toBe(wrapper.find('input[type="text"]').element);

    const sendBtn = wrapper.find('.app-dock__send');
    expect(sendBtn.find('.app-dock__plane').exists()).toBe(true);
    expect(sendBtn.classes()).not.toContain('app-dock__send--ready');
    expect((sendBtn.element as HTMLButtonElement).disabled).toBe(true);

    await wrapper.find('input[type="text"]').setValue('你好');
    expect(sendBtn.classes()).toContain('app-dock__send--ready');
    expect((sendBtn.element as HTMLButtonElement).disabled).toBe(false);
  });

  it('chats directly with AI, streams replies, converts discussion to task, and handles progressive Escape', async () => {
    mocks.createSession.mockResolvedValue({ id: 'sess-chat-1', title: 'Q4重点分析' });
    mocks.sendMessage.mockResolvedValue({ messageId: 'm1', turnId: 't1', status: 'accepted' });

    const wrapper = setup();
    await openDock(wrapper);

    await wrapper.find('input[type="text"]').setValue('帮我分析一下Q4重点');
    await wrapper.find('form').trigger('submit');
    await flushPromises();

    expect(mocks.createSession).toHaveBeenCalledWith(expect.objectContaining({ owner_type: 'agent', agent_id: 's1' }));
    expect(mocks.sendMessage).toHaveBeenCalledWith(
      expect.objectContaining({
        session_id: 'sess-chat-1',
        agent_key: '__spirit__',
        content: '帮我分析一下Q4重点',
      }),
    );
    expect(wrapper.find('.app-dock__chat').exists()).toBe(true);
    expect(wrapper.find('.app-dock__history-toggle').exists()).toBe(false);
    expect(wrapper.find('.app-dock__send--stop').exists()).toBe(true);

    mocks.onV2Event?.({
      type: 'v2_event',
      kind: 'step.created',
      payload: {
        Step: {
          ID: 'step-1',
          TurnID: 't1',
          TaskID: 'tk1',
          SessionID: 'sess-chat-1',
          SpiritSessionID: 'sess-chat-1',
          Kind: 'reply',
          AuthorAgentKey: '__spirit__',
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
          IsFinal: true,
          StartedAt: '',
          CompletedAt: null,
        },
      },
    });
    mocks.onV2Event?.({
      type: 'v2_event',
      kind: 'step.streaming',
      payload: {
        StepID: 'step-1',
        DeltaField: 'content',
        DeltaChunk: '建议优先推进**高毛利新品**与复购闭环。',
      },
    });
    mocks.onV2Event?.({
      type: 'v2_event',
      kind: 'turn.completed',
      payload: {
        TurnID: 't1',
        Turn: {
          ID: 't1',
          TaskID: 'tk1',
          SessionID: 'sess-chat-1',
          SpiritSessionID: 'sess-chat-1',
          ParentTurnID: '',
          AgentKey: '__spirit__',
          TeamID: '',
          TeamStageID: '',
          Seq: 1,
          Version: 2,
          Status: 'completed',
          StartedAt: '',
          CompletedAt: '',
        },
      },
    });
    await nextTick();

    expect(wrapper.find('.app-dock__ai-md').text()).toContain('建议优先推进高毛利新品与复购闭环。');
    expect(wrapper.find('.app-dock__send--stop').exists()).toBe(false);

    // 顶栏小按钮一键「转为任务」
    const seenAssign: unknown[] = [];
    const onAssign = (e: Event) => seenAssign.push((e as CustomEvent).detail);
    window.addEventListener('aranea:open-assign', onAssign);
    await wrapper.find('[data-test="dock-chat-to-task"]').trigger('click');
    window.removeEventListener('aranea:open-assign', onAssign);

    expect(seenAssign).toHaveLength(1);
    expect(seenAssign[0]).toEqual(
      expect.objectContaining({
        prefer: 'agent:s1',
        text: expect.stringContaining('帮我分析一下Q4重点'),
      }),
    );

    // 点右上角横线「—」：收起为单行精简胶囊对话框，聚焦输入框也不会弹回大窗；点左侧「对话」可重新展开
    await wrapper.find('[data-test="dock-chat-minimize"]').trigger('click');
    await nextTick();
    expect(wrapper.find('.app-dock__chat').exists()).toBe(false);
    expect(wrapper.find('.app-dock__panel').classes()).not.toContain('app-dock__panel--card');
    await wrapper.find('input[type="text"]').trigger('focus');
    await flushPromises();
    expect(wrapper.find('.app-dock__chat').exists()).toBe(false);

    await wrapper.find('.app-dock__mode-btn').trigger('click');
    await nextTick();
    expect(wrapper.find('.app-dock__chat').exists()).toBe(true);

    // 渐进式 Escape：第一次仅收起上方对话舱，第二次才收起整个底部栏
    await wrapper.find('input[type="text"]').trigger('keydown', { key: 'Escape' });
    await nextTick();
    expect(wrapper.find('.app-dock__chat').exists()).toBe(false);
    expect(wrapper.find('.app-dock__panel').exists()).toBe(true);

    await wrapper.find('input[type="text"]').trigger('keydown', { key: 'Escape' });
    await nextTick();
    expect(wrapper.find('.app-dock__panel').exists()).toBe(false);
  });

  it('restores previous chat history on reopen and supports compact new chat & delete chat buttons', async () => {
    mocks.listSessions.mockResolvedValue([
      {
        id: 'sess-prev',
        title: '今日日程与邮件梳理',
        deleted_at: '',
        metadata_json: '',
        last_message_at: '2026-12-06T10:00:00Z',
      },
    ]);
    mocks.listSessionChatMessages.mockResolvedValue({
      items: [
        {
          id: 'm-u1',
          role: 'user',
          content_markdown: '今天有什么安排？',
          status: 'completed',
          error_message: '',
          created_at: '2026-12-06T10:00:00Z',
        },
        {
          id: 'm-a1',
          role: 'assistant',
          content_markdown: '今天上午 10:00 有产品周会，2 封待回邮件。',
          status: 'completed',
          error_message: '',
          created_at: '2026-12-06T10:00:02Z',
        },
      ],
      currentRevision: 1,
    });

    const wrapper = setup();
    await openDock(wrapper);
    // 点左侧「对话」展开对话舱，验证自动从服务端恢复上次对话
    await wrapper.find('.app-dock__mode-btn').trigger('click');
    await flushPromises();

    expect(mocks.listSessions).toHaveBeenCalledWith('s1', 15);
    expect(mocks.listSessionChatMessages).toHaveBeenCalledWith('sess-prev', 60);
    expect(wrapper.find('.app-dock__chat').exists()).toBe(true);
    expect(wrapper.find('.app-dock__ai-md').text()).toContain('今天上午 10:00 有产品周会');

    // 点「新建对话」小按钮：清空当前视窗进入空白态，但保留历史下拉入口
    await wrapper.find('[data-test="dock-chat-new"]').trigger('click');
    await nextTick();
    expect(wrapper.find('.app-dock__chat-empty').exists()).toBe(true);
    expect(wrapper.find('.app-dock__hist-btn').exists()).toBe(true);

    // 从历史列表切回刚才那段对话，再点「删除对话」小按钮
    await wrapper.find('.app-dock__hist-menu .q-item-stub, .app-dock__hist-menu div[clickable]').exists();
    // 直接触发切换后删除当前会话
    mocks.listSessionChatMessages.mockClear();
    await wrapper.find('.app-dock__hist-btn').trigger('click');
    // 模拟重进会话后再删
    window.localStorage.setItem('aranea.dock.sessions', JSON.stringify({ 'agent:s1': 'sess-prev' }));
    wrapper.unmount();
    wrappers.length = 0;

    const remounted = setup();
    await flushPromises();
    expect(remounted.find('.app-dock__ai-md').text()).toContain('今天上午 10:00 有产品周会');

    await remounted.find('[data-test="dock-chat-delete"]').trigger('click');
    await flushPromises();
    expect(mocks.deleteSession).toHaveBeenCalledWith('sess-prev');
    expect(remounted.find('.app-dock__chat-empty').exists()).toBe(true);
  });

  it('task mode (and OPEN_DOCK_EVENT) puts text and files into My tasks, then stays open and clears', async () => {
    mocks.quickAdd.mockResolvedValue({
      ok: true,
      kind: 'task',
      task: null,
      recipient: null,
      link: '',
      failedFiles: [],
    });
    const wrapper = setup();
    window.dispatchEvent(new CustomEvent(OPEN_DOCK_EVENT));
    await nextTick();

    expect(wrapper.find('.app-dock__panel').exists()).toBe(true);
    expect(wrapper.find('.app-dock__collapse').exists()).toBe(true);

    await wrapper.find('input[type="text"]').setValue('  写周报  ');
    await wrapper.find('form').trigger('submit');
    await flushPromises();
    expect(mocks.quickAdd).toHaveBeenCalledWith('写周报', [], expect.anything());
    expect(mocks.notify).toHaveBeenCalled();
    expect(wrapper.find('.app-dock__panel').exists()).toBe(true);
    expect((wrapper.find('input[type="text"]').element as HTMLInputElement).value).toBe('');

    const file = new File(['x'], '数据.csv', { type: 'text/csv' });
    const picker = wrapper.find('input[type="file"]');
    Object.defineProperty(picker.element, 'files', { value: [file], configurable: true });
    await picker.trigger('change');
    expect(wrapper.findAll('.app-dock__file')).toHaveLength(1);
    await wrapper.find('input[type="text"]').setValue('整理一下');
    await wrapper.find('form').trigger('submit');
    await flushPromises();
    expect(mocks.quickAdd).toHaveBeenLastCalledWith('整理一下', [file], expect.anything());
    expect(wrapper.findAll('.app-dock__file')).toHaveLength(0);
  });

  it('expand hands the typed text and files to the assign panel and clears the bar', async () => {
    const seen: unknown[] = [];
    const onOpen = (e: Event) => seen.push((e as CustomEvent).detail);
    window.addEventListener('aranea:open-assign', onOpen);
    const wrapper = setup();
    await openDock(wrapper);
    const file = new File(['x'], '数据.csv', { type: 'text/csv' });
    const picker = wrapper.find('input[type="file"]');
    Object.defineProperty(picker.element, 'files', { value: [file], configurable: true });
    await picker.trigger('change');
    await wrapper.find('input[type="text"]').setValue(' 核对账单 ');
    await wrapper.find('.app-dock__assign').trigger('click');
    window.removeEventListener('aranea:open-assign', onOpen);

    expect(seen[0]).toEqual({ text: '核对账单', files: [file] });
    expect(mocks.quickAdd).not.toHaveBeenCalled();
    expect((wrapper.find('input[type="text"]').element as HTMLInputElement).value).toBe('');
    expect(wrapper.findAll('.app-dock__file')).toHaveLength(0);
  });

  it('floats over the page: the reserved bottom space stays the tab height when open', async () => {
    const wrapper = setup();
    await openDock(wrapper);
    expect(document.documentElement.style.getPropertyValue('--app-dock-space')).toBe('40px');
  });

  it('only collapses when asked; clicking away keeps it open', async () => {
    const wrapper = setup();
    await openDock(wrapper);
    await wrapper.find('.app-dock__panel').trigger('focusout', { relatedTarget: null });
    expect(wrapper.find('.app-dock__panel').exists()).toBe(true);

    await wrapper.find('input[type="text"]').trigger('keydown', { key: 'Escape' });
    await nextTick();
    await nextTick();
    expect(wrapper.find('.app-dock__panel').exists()).toBe(false);
    expect(document.activeElement).toBe(wrapper.find('.app-dock__tab').element);
  });

  it('remembers being open across remounts (page switches)', async () => {
    const first = setup();
    await openDock(first);
    first.unmount();
    wrappers.length = 0;
    const second = setup();
    await nextTick();
    expect(second.find('.app-dock__panel').exists()).toBe(true);
  });

  it('toggles frosted-glass opacity state classes across unselected, selected, and conversing states', async () => {
    mocks.createSession.mockResolvedValue({ id: 'sess-frost-1', title: '磨砂态测试' });
    mocks.sendMessage.mockResolvedValue({ messageId: 'm-f1', turnId: 't-f1', status: 'accepted' });

    const wrapper = setup();
    await openDock(wrapper);
    const panel = wrapper.find('.app-dock__panel');

    // 打开后聚焦输入框 → 选中态（透明状态减弱）
    await panel.trigger('focusin');
    expect(panel.classes()).toContain('app-dock__panel--active');
    expect(panel.classes()).not.toContain('app-dock__panel--conversing');

    // 焦点在面板内部元素间切换仍保持选中态
    await panel.trigger('focusout', { relatedTarget: wrapper.find('.app-dock__mode-btn').element });
    expect(panel.classes()).toContain('app-dock__panel--active');

    // 失焦到面板外部且无输入/流式回复 → 回到未选中半透明态
    await panel.trigger('focusout', { relatedTarget: null });
    expect(panel.classes()).not.toContain('app-dock__panel--active');
    expect(panel.classes()).not.toContain('app-dock__panel--conversing');

    // 输入草稿 → 进入会话态
    await wrapper.find('input[type="text"]').setValue('正在准备提问');
    expect(panel.classes()).toContain('app-dock__panel--active');
    expect(panel.classes()).toContain('app-dock__panel--conversing');

    // 发出会话后流式回复期间即使失焦到外部仍维持低透明会话态
    await wrapper.find('form').trigger('submit');
    await flushPromises();
    await panel.trigger('focusout', { relatedTarget: null });
    expect(panel.classes()).toContain('app-dock__panel--active');
    expect(panel.classes()).toContain('app-dock__panel--conversing');

    // 回复结束且未选中 → 自动回到未选中半透明态
    mocks.onV2Event?.({
      type: 'v2_event',
      kind: 'turn.completed',
      payload: {
        TurnID: 't-f1',
        Turn: {
          ID: 't-f1',
          TaskID: 'tk-f1',
          SessionID: 'sess-frost-1',
          SpiritSessionID: 'sess-frost-1',
          ParentTurnID: '',
          AgentKey: '__spirit__',
          TeamID: '',
          TeamStageID: '',
          Seq: 1,
          Version: 2,
          Status: 'completed',
          StartedAt: '',
          CompletedAt: '',
        },
      },
    });
    await nextTick();
    expect(panel.classes()).not.toContain('app-dock__panel--conversing');
    expect(panel.classes()).not.toContain('app-dock__panel--active');
  });

  it('clears the reserved bottom space on unmount', () => {
    setup().unmount();
    wrappers.length = 0;
    expect(document.documentElement.style.getPropertyValue('--app-dock-space')).toBe('');
  });
});
