import { flushPromises, mount } from '@vue/test-utils';
import { createI18n } from 'vue-i18n';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import zh from '../../../i18n/locales/zh-CN';
import { uiShellZh } from '../../../i18n/locales/ui-shell';
import AppCommandDock from '../AppCommandDock.vue';

const createOfficeTaskMock = vi.fn();
const dispatchMock = vi.fn();

vi.mock('quasar', () => ({
  useQuasar: () => ({ notify: vi.fn() }),
}));

vi.mock('vue-router', () => ({
  useRouter: () => ({ push: vi.fn() }),
}));

vi.mock('../../../features/office/api', () => ({
  createOfficeTask: (...args: unknown[]) => createOfficeTaskMock(...args),
  uploadTaskFile: vi.fn(),
  TASK_FILE_MAX_BYTES: 50 * 1024 * 1024,
  TASK_FILES_MAX: 20,
}));

vi.mock('../../../features/tasks/useTaskDispatch', () => ({
  useTaskDispatch: () => ({
    recipients: {
      value: [{ kind: 'agent', id: 'sp-1', key: '__spirit__', name: '精灵助手' }],
    },
    recipientsStatus: { value: 'ok' },
    ensureRecipients: async () => undefined,
    dispatch: (...args: unknown[]) => dispatchMock(...args),
  }),
}));

vi.mock('../../../features/tasks/useDispatchCatalog', () => ({
  useDispatchCatalog: () => ({
    catalog: {
      value: {
        spirit: {
          recipient: { kind: 'agent', id: 'sp-1', key: '__spirit__', name: '精灵助手' },
          position: '',
          overview: '',
          isLead: true,
        },
        tools: [
          {
            recipient: { kind: 'tool', id: 'claude', key: 'claude', name: 'Claude Code', project: 'aranea-agents' },
            raw: { agentKey: 'claude', displayName: 'Claude Code', enabled: true, readiness: 'ready' },
            logoSrc: '',
            recommended: true,
            busy: false,
            statusTone: 'ok',
            statusKey: 'ready',
          },
        ],
        projects: [{ id: 'p-1', name: 'aranea-agents' }],
        defaultProject: 'aranea-agents',
        companies: [],
        standaloneAgents: [],
        teams: [
          {
            recipient: { kind: 'team', id: 'tm-1', key: 'fault-team', name: '故障诊断团队' },
            position: '团队',
            overview: '多 Agent 联合排查线上故障',
            isLead: false,
            modeKey: 'parallel',
            memberCount: 3,
            hasActiveRun: false,
          },
        ],
        flows: [
          {
            recipient: {
              kind: 'flow',
              id: 'approval',
              key: 'approval',
              name: '审批流',
              flowInputKeys: ['user_input', 'input'],
              flowRequiredFields: [],
            },
            description: '包含人工审批节点的标准流程',
            stepCount: 4,
            hasApproval: true,
            requiredFields: [],
          },
        ],
      },
    },
    loading: { value: false },
    error: { value: '' },
    ensureCatalog: async () => null,
  }),
}));

const i18n = createI18n({
  legacy: false,
  locale: 'zh-CN',
  messages: { 'zh-CN': { ...zh, shell: uiShellZh } },
});

describe('AppCommandDock · 默认派任务、模式功能说明与统一交接面板', () => {
  beforeEach(() => {
    window.localStorage.clear();
    window.localStorage.setItem('aranea.dock.open', '1');
    createOfficeTaskMock.mockReset();
    dispatchMock.mockReset();
  });

  it('defaults to 派任务 mode, exposes tooltips on 对话/派任务, saves pending task without immediate execution unless handoff target is picked', async () => {
    createOfficeTaskMock.mockImplementation(async (title: string) => ({
      id: 't-new',
      title,
      body: '',
      source: 'manual',
      status: 'open',
      file_count: 0,
    }));
    dispatchMock.mockResolvedValue({ ok: true, link: '/chat?session=s1', task: { id: 't-new' } });

    const wrapper = mount(AppCommandDock, {
      global: {
        plugins: [i18n],
        stubs: {
          'q-icon': { props: ['name'], template: '<i :data-icon="name" />' },
          'q-tooltip': { template: '<span class="stub-tip"><slot /></span>' },
          'q-menu': { template: '<div class="stub-menu"><slot /></div>' },
          'q-list': { template: '<div><slot /></div>' },
          'q-item': { template: '<div><slot /></div>' },
          'q-item-section': { template: '<div><slot /></div>' },
          'q-item-label': { template: '<div><slot /></div>' },
          AgentAvatarQ: { template: '<span />' },
        },
      },
    });
    await flushPromises();

    // 1. 默认选中「派任务」，且两个模式按钮悬停提示符合要求
    const chatModeBtn = wrapper.get('[data-test="dock-mode-chat"]');
    const taskModeBtn = wrapper.get('[data-test="dock-mode-task"]');
    expect(taskModeBtn.classes()).toContain('app-dock__mode-btn--active');
    expect(chatModeBtn.classes()).not.toContain('app-dock__mode-btn--active');
    expect(chatModeBtn.text()).toContain('直接跟AI对话');
    expect(taskModeBtn.text()).toContain('安排任务不会立马执行');

    // 2. 未选交接对象时，即使输入「安排下周评审」也只记入待办，不立即触发 dispatch 执行
    const input = wrapper.get('form.app-dock__form input[type="text"]');
    await input.setValue('安排下周评审');
    await wrapper.get('form.app-dock__form').trigger('submit');
    await flushPromises();
    expect(createOfficeTaskMock).toHaveBeenCalledTimes(1);
    expect(dispatchMock).not.toHaveBeenCalled();

    // 3. 点击右侧交接按钮中的统一面板选择编码工具后，再次提交才会派发执行
    const handoffTool = wrapper.find('[data-test="dock-handoff-btn"] [data-test="tap-tool"]');
    expect(handoffTool.exists()).toBe(true);
    await handoffTool.trigger('click');
    expect(wrapper.get('[data-test="dock-handoff-btn"]').text()).toContain('Claude Code');

    await input.setValue('重构登录鉴权中间件');
    await wrapper.get('form.app-dock__form').trigger('submit');
    await flushPromises();
    expect(dispatchMock).toHaveBeenCalledTimes(1);
    expect(dispatchMock.mock.calls[0]?.[1]).toMatchObject({ kind: 'tool', key: 'claude' });

    // 4. 切换到对话模式并选中编码工具时，顶部项目选择使用公共主题组件 AppSelect（无原生 <select>）
    await chatModeBtn.trigger('click');
    await flushPromises();
    const chatTool = wrapper.find('.app-dock__agent-btn [data-test="tap-tool"]');
    await chatTool.trigger('click');
    await flushPromises();
    expect(wrapper.find('select').exists()).toBe(false);
    expect(wrapper.find('.app-dock__proj-select').exists()).toBe(true);
    expect(wrapper.get('.app-dock__proj-select').text()).toContain('aranea-agents');

    wrapper.unmount();
  });
});
