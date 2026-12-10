import { flushPromises, mount } from '@vue/test-utils';
import { createI18n } from 'vue-i18n';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import zh from '../../../i18n/locales/zh-CN';
import { resetDispatchCatalogCache } from '../../../features/tasks/useDispatchCatalog';
import TaskAssigneePopover from '../TaskAssigneePopover.vue';

const listAgentsMock = vi.fn();
const listTeamsMock = vi.fn();
const loadDispatchDataMock = vi.fn();
const fetchOrgGraphMock = vi.fn();
const listGraphsMock = vi.fn();

vi.mock('../../../features/agents/api', () => ({
  listAgents: (...args: unknown[]) => listAgentsMock(...args),
}));

vi.mock('../../../features/teams/api', () => ({
  listTeams: (...args: unknown[]) => listTeamsMock(...args),
}));

vi.mock('../../../features/graph/api', () => ({
  listGraphs: (...args: unknown[]) => listGraphsMock(...args),
}));

vi.mock('../../../features/chat/composerTarget', () => ({
  lastProject: () => 'aranea-agents',
  loadDispatchData: (...args: unknown[]) => loadDispatchDataMock(...args),
}));

vi.mock('../../../features/ceoboard/company', () => ({
  fetchOrgGraph: (...args: unknown[]) => fetchOrgGraphMock(...args),
}));

vi.mock('../../../features/tasks/useTaskDispatch', () => ({
  useTaskDispatch: () => ({
    recipients: { value: [] },
    recipientsStatus: { value: 'ok' },
    ensureRecipients: () => Promise.resolve(),
  }),
}));

const i18n = createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': zh } });

    const stubs = {
  'q-icon': { props: ['name'], template: '<i :data-icon="name" />' },
  'q-tooltip': { template: '<span class="stub-tip"><slot /></span>' },
  AgentAvatarQ: { props: ['icon', 'alt'], template: '<span class="avatar-stub">{{ alt }}</span>' },
};

describe('TaskAssigneePopover · 图4风格编码工具直派与部门悬停级联选人', () => {
  beforeEach(() => {
    resetDispatchCatalogCache();
    document.body.innerHTML = '';

    listAgentsMock.mockResolvedValue([
      { id: 'ag-spirit', agent_key: '__spirit__', display_name: '精灵助手', icon: '✨', status: 'active' },
      { id: 'ag-ceo', agent_key: 'ceo_game', display_name: '总经理-游戏开发公司', icon: '👑', status: 'active' },
      { id: 'ag-lead', agent_key: 'lead_art', display_name: '部门主管-美术技术部', icon: '🎨', status: 'active' },
      { id: 'ag-ta', agent_key: 'tech_artist', display_name: 'Technical Artist', icon: '🖌️', status: 'active' },
      { id: 'ag-mem', agent_key: 'mem_butler', display_name: '记忆管家', icon: '🧠', status: 'active' },
    ]);

    listTeamsMock.mockResolvedValue([
      { id: 'tm-1', team_key: 'red_team', display_name: '安全巡检组', status: 'active' },
    ]);

    listGraphsMock.mockResolvedValue({
      items: [
        {
          id: 'approval',
          name: '审批流',
          description: '包含人工审批节点的标准流程',
          isTemplate: false,
          teamId: '',
          stateFields: [{ name: 'input', type: 'string', required: false }],
          nodes: [{ id: 'n1' }, { id: 'n2' }],
          interruptBefore: ['n2'],
        },
      ],
      nextPageToken: '',
    });

    loadDispatchDataMock.mockResolvedValue({
      recommendedAgentKey: 'claude_code',
      projects: [{ id: 'p-1', name: 'aranea-agents', path: 'E:/teamwork/aranea-agents' }],
      agents: [
        {
          agentKey: 'claude_code',
          displayName: 'Claude Code',
          presetId: 'claude',
          enabled: true,
          readiness: 'ready',
          activeTasks: 0,
        },
        {
          agentKey: 'codex',
          displayName: 'Codex (ChatGPT)',
          presetId: 'codex',
          enabled: true,
          readiness: 'ready',
          activeTasks: 0,
        },
      ],
    });

    fetchOrgGraphMock.mockResolvedValue({
      me: { waiting: 0, running: 0, stuck: 0, review: 0, costMicro: 0 },
      companies: [
        {
          id: 'co-game',
          name: '游戏开发公司',
          domain: 'game',
          ceo: { id: 'ag-ceo', key: 'ceo_game', name: '总经理-游戏开发公司', position: '总经理' },
          depts: [
            {
              name: '美术技术部',
              lead: { id: 'ag-lead', key: 'lead_art', name: '部门主管-美术技术部', position: '部门负责人' },
              agents: [
                { id: 'ag-ta', key: 'tech_artist', name: 'Technical Artist', position: '技术美术' },
              ],
            },
          ],
        },
      ],
    });
  });

  it('支持选择精灵、编码工具（Claude Code / Codex）、公司总经理，且鼠标移到部门行可展开选部门主管或具体个人', async () => {
    const wrapper = mount(TaskAssigneePopover, {
      props: { selectedKey: 'agent:ag-spirit', project: 'aranea-agents', autofocus: false },
      global: { plugins: [i18n], stubs },
      attachTo: document.body,
    });
    await flushPromises();

    // 1. 顶部精灵主卡与编码工具区
    expect(wrapper.find('[data-test="tap-spirit"]').exists()).toBe(true);
    const tools = wrapper.findAll('[data-test="tap-tool"]');
    expect(tools).toHaveLength(2);
    expect(tools[0]!.text()).toContain('Claude Code');
    expect(tools[0]!.text()).toContain('推荐');

    // 点击编码工具发出 kind = 'tool' 的 Recipient（携带当前项目）
    await tools[0]!.trigger('click');
    expect(wrapper.emitted('pick')?.[0]).toEqual([
      expect.objectContaining({ kind: 'tool', key: 'claude_code', name: 'Claude Code', project: 'aranea-agents' }),
    ]);

    // 2. 鼠标悬停在「美术技术部」上，body 级联弹出该部门子面板，同时展示「部门主管」和「Technical Artist」
    const deptRow = wrapper.get('[data-test="tap-dept"]');
    expect(deptRow.text()).toContain('美术技术部');
    await deptRow.trigger('mouseenter');

    const flyout = document.body.querySelector('[data-test="tap-dept-flyout"]');
    expect(flyout).not.toBeNull();
    expect(flyout?.textContent).toContain('部门主管-美术技术部');
    expect(flyout?.textContent).toContain('Technical Artist');

    // 3. 在级联面板中既可以选部门主管，也可以具体点选某个成员（Technical Artist）
    const memberBtn = document.body.querySelector<HTMLButtonElement>('[data-test="tap-dept-member"]');
    expect(memberBtn).not.toBeNull();
    memberBtn?.click();
    expect(wrapper.emitted('pick')?.[1]).toEqual([
      expect.objectContaining({ kind: 'agent', id: 'ag-ta', name: 'Technical Artist' }),
    ]);

    // 4. 支持「交给团队去做」与「按照流程去做」
    const teamCard = wrapper.get('[data-test="tap-team"]');
    expect(teamCard.text()).toContain('安全巡检组');
    await teamCard.trigger('click');
    expect(wrapper.emitted('pick')?.[2]).toEqual([
      expect.objectContaining({ kind: 'team', id: 'tm-1', name: '安全巡检组' }),
    ]);

    const flowCard = wrapper.get('[data-test="tap-flow"]');
    expect(flowCard.text()).toContain('审批流');
    await flowCard.trigger('click');
    expect(wrapper.emitted('pick')?.[3]).toEqual([
      expect.objectContaining({ kind: 'flow', id: 'approval', name: '审批流' }),
    ]);

    wrapper.unmount();
  });
});
