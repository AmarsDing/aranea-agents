// 精灵派编码任务的确认卡：显示交给谁 / 为什么 / 项目 / 在哪做 / 权限，每项可改；批准前把改选（或系统挑的工具）记到后端。
import { describe, it, expect, beforeEach, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { setActivePinia, createPinia } from 'pinia';
import { createI18n } from 'vue-i18n';
import ConfirmBlock from '../ConfirmBlock.vue';
import zhCN from '../../../i18n/locales/zh-CN';
import type { Step } from '../../../features/chat/v2Types';

const previewDispatch = vi.fn();
const setDispatchChoice = vi.fn();
vi.mock('../../../features/coding/api', () => ({
  previewDispatch: (...a: unknown[]) => previewDispatch(...a),
  setDispatchChoice: (...a: unknown[]) => setDispatchChoice(...a),
}));

// Quasar 组件按项目惯例用桩（happy-dom 里装不了 Quasar 插件）
const quasarStubs = { QSelect: true, QItem: true, QItemSection: true, QItemLabel: true, QIcon: true, QTooltip: true };

const i18n = createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': zhCN } });

const step = (args: Record<string, unknown>): Step =>
  ({
    ID: 'step-1',
    TurnID: '',
    TaskID: 'tk1',
    SessionID: 'sess-1',
    SpiritSessionID: 'sess-1',
    Kind: 'confirm',
    AuthorAgentKey: '__spirit__',
    Seq: 1,
    Version: 1,
    Content: '工具 coding_dispatch_task 需要确认后执行',
    Reasoning: '',
    ToolName: 'coding_dispatch_task',
    ToolCallID: 'call-9',
    ToolArgs: args,
    ToolResult: null,
    ToolDurationMs: 0,
    ToolErrorCode: '',
    Status: 'tool_blocked',
    IsFinal: false,
    StartedAt: new Date().toISOString(),
    CompletedAt: null,
  }) as Step;

const codex = {
  agentKey: 'codex',
  displayName: 'Codex',
  enabled: true,
  readiness: 'ready',
  permissionMode: 'manual',
  permissionModes: ['manual', 'full'],
};
const preview = {
  agent: codex,
  reason: '选了 Codex：已登录，能直接干活',
  autoRouted: true,
  project: { name: 'aranea' },
  workspaceMode: 'isolated_worktree',
  problem: '',
  agents: [codex, { agentKey: 'claude_code', displayName: 'Claude Code', enabled: true, readiness: 'need_login' }],
  projects: [{ name: 'aranea' }, { name: 'web' }],
};

function mountCard(args: Record<string, unknown>, toolName = 'coding_dispatch_task') {
  return mount(ConfirmBlock, {
    global: { plugins: [i18n], stubs: quasarStubs },
    props: { step: { ...step(args), ToolName: toolName } as Step },
  });
}

type SetupState = Record<string, unknown>;
const cardState = (w: ReturnType<typeof mountCard>) =>
  (w.findComponent({ name: 'CodingDispatchConfirm' }).vm as unknown as { $: { setupState: SetupState } }).$.setupState;

describe('ConfirmBlock · coding dispatch', () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    previewDispatch.mockReset().mockResolvedValue(preview);
    setDispatchChoice.mockReset().mockResolvedValue(undefined);
  });

  it('shows who, why, project, where and permission instead of raw JSON', async () => {
    const w = mountCard({ project_name: 'aranea', task: '修样式' });
    await flushPromises();
    expect(previewDispatch).toHaveBeenCalledWith('', 'aranea');
    const text = w.text();
    expect(text).toContain('选了 Codex：已登录，能直接干活');
    expect(text).toContain('系统挑选');
    expect(text).toContain('在哪做');
    expect(text).toContain('权限');
    expect(w.findAll('.cdc__select')).toHaveLength(4);
    expect(w.find('.confirm-block__args').exists()).toBe(false);
    expect(w.find('.cdc__warn').exists()).toBe(false);
  });

  it('pins the system pick (tool and its default permission) before approving', async () => {
    const w = mountCard({ project_name: 'aranea', task: '修样式' });
    await flushPromises();
    await w.find('.confirm-block__btn--approve').trigger('click');
    await flushPromises();
    expect(setDispatchChoice).toHaveBeenCalledWith('sess-1', 'call-9', {
      agentKey: 'codex',
      project: '',
      workspaceMode: '',
      permission: 'manual',
    });
    expect(w.emitted('confirm')?.[0]?.[0]).toMatchObject({ sessionId: 'sess-1', reply: expect.anything() });
  });

  it('sends the chosen workspace mode and permission, and states their consequences', async () => {
    const w = mountCard({ agent_key: 'codex', project_name: 'aranea', task: '修样式' });
    await flushPromises();
    const state = cardState(w);
    state.workspaceMode = 'project_dir';
    state.permission = 'full';
    await flushPromises();
    expect(w.text()).toContain('直接改主检出');
    expect(w.text()).toContain('完全放权');
    await w.find('.confirm-block__btn--approve').trigger('click');
    await flushPromises();
    expect(setDispatchChoice).toHaveBeenCalledWith('sess-1', 'call-9', {
      agentKey: '',
      project: '',
      workspaceMode: 'project_dir',
      permission: 'full',
    });
  });

  it('records nothing when the tool was named and nothing changed', async () => {
    const w = mountCard({ agent_key: 'codex', project_name: 'aranea', task: '修样式' });
    await flushPromises();
    await w.find('.confirm-block__btn--approve').trigger('click');
    await flushPromises();
    expect(setDispatchChoice).not.toHaveBeenCalled();
    expect(w.emitted('confirm')).toHaveLength(1);
  });

  it('does not record a choice when the user denies', async () => {
    const w = mountCard({ agent_key: 'codex', project_name: 'aranea', task: '修样式' });
    await flushPromises();
    await w.find('.confirm-block__btn--reject').trigger('click');
    await flushPromises();
    expect(setDispatchChoice).not.toHaveBeenCalled();
    expect(w.emitted('confirm')).toHaveLength(1);
  });

  it('blocks approval and shows the error when the choice cannot be saved', async () => {
    setDispatchChoice.mockRejectedValue(new Error('boom'));
    const w = mountCard({ project_name: 'aranea', task: '修样式' });
    await flushPromises();
    await w.find('.confirm-block__btn--approve').trigger('click');
    await flushPromises();
    expect(w.emitted('confirm')).toBeUndefined();
    expect(w.find('.confirm-block__error').text()).toContain('改选没记上');
  });

  it('leaves other tools on the generic card', async () => {
    const w = mountCard({ a: 1 }, 'shell_exec');
    await flushPromises();
    expect(previewDispatch).not.toHaveBeenCalled();
    expect(w.find('.confirm-block__args').exists()).toBe(true);
  });
});
