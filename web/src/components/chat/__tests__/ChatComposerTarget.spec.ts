import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils';
import { defineComponent } from 'vue';
import { createI18n } from 'vue-i18n';
import zh from '../../../i18n/locales/zh-CN';
import ChatComposerTarget from '../ChatComposerTarget.vue';
import { SPIRIT_TARGET, resetDispatchDataCache, type ComposerTarget } from '../../../features/chat/composerTarget';
import { SPIRIT_AGENT_KEY } from '../../../features/spirit/types';
import { resetDispatchCatalogCache } from '../../../features/tasks/useDispatchCatalog';

const listDispatchTargets = vi.fn();
const listAgents = vi.fn();
const listTeams = vi.fn();
const fetchOrgGraph = vi.fn();
const listGraphs = vi.fn();

vi.mock('../../../features/coding/api', () => ({
  listDispatchTargets: (...args: unknown[]) => listDispatchTargets(...args),
}));
vi.mock('../../../features/agents/api', () => ({
  listAgents: (...args: unknown[]) => listAgents(...args),
}));
vi.mock('../../../features/teams/api', () => ({
  listTeams: (...args: unknown[]) => listTeams(...args),
}));
vi.mock('../../../features/ceoboard/company', () => ({
  fetchOrgGraph: (...args: unknown[]) => fetchOrgGraph(...args),
}));
vi.mock('../../../features/graph/api', () => ({
  listGraphs: (...args: unknown[]) => listGraphs(...args),
}));
vi.mock('../../../features/tasks/useTaskDispatch', () => ({
  useTaskDispatch: () => ({
    recipients: { value: [] },
    recipientsStatus: { value: 'ok' },
    ensureRecipients: () => Promise.resolve(),
  }),
}));

const QMenuStub = defineComponent({
  name: 'QMenu',
  props: { modelValue: { type: Boolean, default: false } },
  emits: ['update:modelValue', 'before-show', 'hide'],
  methods: {
    updatePosition() {},
    hide() {},
  },
  template: '<div class="stub-menu"><slot /></div>',
});

const mounted: VueWrapper[] = [];

beforeEach(() => {
  localStorage.clear();
  document.body.innerHTML = '';
  resetDispatchDataCache();
  resetDispatchCatalogCache();
  listDispatchTargets.mockReset();
  listAgents.mockReset();
  listTeams.mockReset();
  fetchOrgGraph.mockReset();
  listGraphs.mockReset();
});

afterEach(() => {
  for (const w of mounted.splice(0)) w.unmount();
});

function mountTarget(target: ComposerTarget = SPIRIT_TARGET) {
  const i18n = createI18n({
    legacy: false,
    locale: 'zh-CN',
    messages: { 'zh-CN': zh },
  });
  const w = mount(ChatComposerTarget, {
    props: { target },
    attachTo: document.body,
    global: {
      plugins: [i18n],
      stubs: {
        QMenu: QMenuStub,
        QIcon: { props: ['name'], template: '<i class="stub-icon" :data-icon="name" />' },
        QTooltip: { template: '<div class="stub-tooltip"><slot /></div>' },
        AgentAvatarQ: {
          name: 'AgentAvatarQ',
          props: ['icon', 'alt', 'size'],
          template: '<span class="stub-agent-avatar" :data-icon="icon" :data-alt="alt" />',
        },
        AppHintTip: { props: ['text'], template: '<span class="stub-hint">{{ text }}</span>' },
      },
    },
  });
  mounted.push(w);
  return w;
}

describe('ChatComposerTarget · 五维公共级联面板（精灵 / 组织部门 / 团队 / 标准流程 / 编码工具）', () => {
  it('renders category tabs, Spirit, org hover flyout, Teams with mode & member count, Flows excluding templates/team-companion graphs, and Coding Tools', async () => {
    listDispatchTargets.mockResolvedValue({
      recommendedAgentKey: 'cli_claude',
      projects: [{ name: 'aranea-agents' }],
      agents: [
        {
          agentKey: 'cli_claude',
          displayName: 'Claude Code',
          presetId: 'claude',
          enabled: true,
          readiness: 'ready',
          quota: 'on_track',
          quotaUsedPct: 30,
          quotaWindow: '5h',
          activeTasks: 0,
          permissionModes: ['manual', 'auto_edit'],
        },
        {
          agentKey: 'cli_gemini',
          displayName: 'Gemini CLI',
          presetId: 'gemini',
          enabled: true,
          readiness: 'need_login',
          activeTasks: 0,
        },
        {
          agentKey: 'cli_codex',
          displayName: 'Codex (ChatGPT)',
          presetId: 'codex',
          enabled: true,
          readiness: 'ready',
          activeTasks: 2,
        },
      ],
    });
    listAgents.mockResolvedValue([
      {
        id: 'sp-1',
        agent_key: SPIRIT_AGENT_KEY,
        display_name: '精灵',
        icon: '🧚',
        agent_description: '全局调度与自动分派',
      },
      {
        id: 'ag-lead',
        agent_key: 'lead_art',
        display_name: '部门主管-美术技术部',
        icon: 'avatar-lead',
      },
      {
        id: 'ag-member',
        agent_key: 'tech_artist',
        display_name: 'Technical Artist',
        icon: 'avatar-ta',
      },
      {
        id: 'ag-1',
        agent_key: 'frontend_specialist',
        display_name: '前端架构师',
        icon: 'avatar-fe',
        agent_description: '负责 Vue 3 / Quasar 组件架构、响应式排版与性能优化',
      },
    ]);
    listTeams.mockResolvedValue([
      {
        id: 'tm-1',
        team_key: 'code_review_team',
        display_name: '代码评审团队',
        definition_json: JSON.stringify({
          description: '多视角安全、架构与测试覆盖联合评审',
          mode: 'parallel',
          members: [{ agent_id: 'a1', enabled: true }, { agent_id: 'a2', enabled: true }, { agent_id: 'a3', enabled: true }],
        }),
      },
    ]);
    listGraphs.mockResolvedValue({
      items: [
        {
          id: 'approval',
          name: '审批流',
          description: '包含人工审批节点的流程，适用于需要人工确认的业务场景',
          isTemplate: false,
          teamId: '',
          stateFields: [{ name: 'input', type: 'string', required: false }],
          nodes: [{ id: 'n1' }, { id: 'n2' }, { id: 'n3' }],
          interruptBefore: ['n2'],
        },
        {
          id: 'tpl_only',
          name: '内容流水线模板',
          isTemplate: true,
          teamId: '',
          stateFields: [],
          nodes: [],
        },
        {
          id: 'internal_team_graph',
          name: 'CCGS UI 内部拓扑',
          isTemplate: false,
          teamId: 'tm-1',
          stateFields: [],
          nodes: [],
        },
      ],
      nextPageToken: '',
    });
    fetchOrgGraph.mockResolvedValue({
      companies: [
        {
          id: 'co-1',
          name: '游戏开发公司',
          depts: [
            {
              name: '美术技术部',
              lead: { id: 'ag-lead', key: 'lead_art', name: '部门主管-美术技术部', position: '部门负责人' },
              agents: [{ id: 'ag-member', key: 'tech_artist', name: 'Technical Artist', position: '技术美术' }],
            },
          ],
        },
      ],
    });

    const w = mountTarget();
    w.findComponent(QMenuStub).vm.$emit('before-show');
    await flushPromises();

    // 1. 顶部五维分类胶囊按指定顺序排列：全部 -> 工具 -> 团队 -> 流程 -> 部门/人员
    const tabEls = w.findAll('[role="tab"]');
    expect(tabEls.map((el) => el.attributes('data-test'))).toEqual([
      'tap-tab-all',
      'tap-tab-tool',
      'tap-tab-team',
      'tap-tab-flow',
      'tap-tab-org',
    ]);
    expect(w.get('[data-test="tap-tab-tool"]').text()).toContain('工具');
    expect(w.get('[data-test="tap-tab-tool"]').text()).not.toContain('编码工具');
    expect(w.get('[data-test="tap-tab-org"]').text()).toContain('部门/人员');

    // 主列表分区顺序：1. 精灵 -> 2. 工具 -> 3. 团队 -> 4. 流程 -> 5. 部门/人员
    const secTitles = w.findAll('.tap-sec__title').map((el) => el.text());
    expect(secTitles[0]).toContain('工具');
    expect(secTitles[1]).toContain('团队');
    expect(secTitles[2]).toContain('流程');
    expect(secTitles[3]).toContain('部门/人员');

    // 2. 团队专区：展示拓扑模式（并行协作）+ 成员人数（3 人）+ 悬停能力概述，点击发出 team target
    const teamCards = w.findAll('[data-test="tap-team"]');
    expect(teamCards).toHaveLength(1);
    expect(teamCards[0]!.text()).toContain('代码评审团队');
    expect(teamCards[0]!.text()).toContain('并行协作');
    expect(teamCards[0]!.text()).toContain('3 人');
    expect(teamCards[0]!.find('.stub-tooltip').text()).toContain('多视角安全、架构与测试覆盖联合评审');
    await teamCards[0]!.trigger('click');
    expect(w.emitted('update:target')?.[0]?.[0]).toEqual({
      kind: 'team',
      id: 'tm-1',
      key: 'code_review_team',
      name: '代码评审团队',
    });

    // 3. 标准流程专区：自动过滤模板图与 Team 底层伴生图，仅展示正式业务流程「审批流」，带「含审批」与「3 步」
    const flowCards = w.findAll('[data-test="tap-flow"]');
    expect(flowCards).toHaveLength(1);
    expect(flowCards[0]!.text()).toContain('审批流');
    expect(flowCards[0]!.text()).toContain('含审批');
    expect(flowCards[0]!.text()).toContain('3 步');
    await flowCards[0]!.trigger('click');
    expect(w.emitted('update:target')?.[1]?.[0]).toMatchObject({
      kind: 'flow',
      graphId: 'approval',
      name: '审批流',
      inputKeys: ['user_input', 'input'],
    });

    // 4. 编码工具卡片与忙碌禁用保护
    const toolCards = w.findAll('[data-test="tap-tool"]');
    expect(toolCards).toHaveLength(3);
    await toolCards[2]!.trigger('click'); // busy Codex
    expect(w.emitted('update:target')).toHaveLength(2);

    await toolCards[0]!.trigger('click');
    expect(w.emitted('update:target')?.[2]?.[0]).toMatchObject({
      kind: 'tool',
      agentKey: 'cli_claude',
      name: 'Claude Code',
      project: 'aranea-agents',
    });

    // 5. 部门悬停级联选具体成员
    await w.get('[data-test="tap-dept"]').trigger('mouseenter');
    const memberBtn = document.body.querySelector<HTMLButtonElement>('[data-test="tap-dept-member"]');
    expect(memberBtn).not.toBeNull();
    memberBtn?.click();
    expect(w.emitted('update:target')?.[3]?.[0]).toEqual({
      kind: 'agent',
      id: 'ag-member',
      key: 'tech_artist',
      name: 'Technical Artist',
    });

    // 6. 独立同事卡片
    const peerCards = w.findAll('[data-test="tap-peer"]');
    expect(peerCards).toHaveLength(1);
    expect(peerCards[0]!.text()).toContain('前端架构师');
  });
});
