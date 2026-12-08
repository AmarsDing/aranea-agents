import { describe, it, expect, vi } from 'vitest';
import { mount } from '@vue/test-utils';
import { createI18n } from 'vue-i18n';
import TeamDetail from '../TeamDetail.vue';
import zhCN from '../../../i18n/locales/zh-CN';
import { uiShellZh } from '../../../i18n/locales/ui-shell';
import type { Agent } from '../../../features/agents/types';
import type { Team, TeamDefinition, TeamRun } from '../../../features/teams/types';

const i18n = createI18n({
  legacy: false,
  locale: 'zh-CN',
  messages: { 'zh-CN': { ...zhCN, shell: uiShellZh } },
});

const quasarStubs = {
  'q-btn': {
    props: ['label', 'disable', 'icon'],
    emits: ['click'],
    template:
      '<button type="button" :disabled="disable" v-bind="$attrs" @click="!disable && $emit(\'click\')">{{ label }}<slot /></button>',
  },
  'q-icon': { props: ['name'], template: '<i :data-icon="name" />' },
  'q-tooltip': { template: '<span class="q-tooltip-stub"><slot /></span>' },
};

function makeTeam(overrides: Partial<Team> = {}): Team {
  return {
    id: 'team-1',
    team_key: 'ccgs-team-polish',
    display_name: 'CCGS Polish',
    status: 'pending',
    is_default: false,
    definition_json: '{}',
    app_name: '',
    linked_graph_id: 'e1c0b7d9-08aa-4ac5-8d1b-0e27f91ac3ca',
    has_active_run: false,
    taxonomy_industry_id: 'dept-1',
    kind: 'ecosystem_preset',
    created_at: '2026-12-01T08:00:00Z',
    updated_at: '2026-12-06T09:58:38Z',
    deleted_at: '',
    ...overrides,
  };
}

function makeDefinition(overrides: Partial<TeamDefinition> = {}): TeamDefinition {
  return {
    version: 1,
    description: 'Profile, polish and validate a release-ready game build.',
    source: 'preset',
    linked_graph_id: 'e1c0b7d9-08aa-4ac5-8d1b-0e27f91ac3ca',
    mode: 'sequential',
    timeout_seconds: 600,
    max_concurrency: 2,
    members: [
      { agent_id: 'a1', role: 'worker', name: 'Performance profile', enabled: true, sort_order: 1 },
      { agent_id: 'a2', role: 'worker', name: 'Visual polish', enabled: true, sort_order: 2 },
    ],
    ...overrides,
  };
}

function makeLead(): Agent {
  return {
    id: 'lead-1',
    agent_key: 'dept-lead-core',
    display_name: '部门主管-核心工程部',
    status: 'active',
  } as Agent;
}

describe('TeamDetail', () => {
  it('renders unified status/kind pills, full-width primary CTA, and equal secondary grid', async () => {
    const wrapper = mount(TeamDetail, {
      props: {
        team: makeTeam({ has_active_run: true }),
        definition: makeDefinition(),
        agents: [],
        departmentLabel: '游戏开发公司 (CCGS Game Studio) / 核心工程部',
        lead: makeLead(),
        kindLabel: '预设模板',
        runs: [],
        runsLoading: false,
        runsError: '',
      },
      global: { plugins: [i18n], stubs: quasarStubs },
    });

    const badges = wrapper.find('.tm-detail__badges');
    expect(badges.text()).toContain('待执行');
    expect(badges.text()).toContain('预设模板');
    expect(badges.text()).toContain('运行观测台');

    await wrapper.find('.tm-pill--action').trigger('click');
    expect(wrapper.emitted('open-observatory')).toHaveLength(1);

    await wrapper.find('.tm-detail__cta-primary').trigger('click');
    expect(wrapper.emitted('run-test')).toHaveLength(1);

    const secButtons = wrapper.findAll('.tm-detail__cta-sec');
    expect(secButtons).toHaveLength(2);
    await secButtons[0]!.trigger('click');
    await secButtons[1]!.trigger('click');
    expect(wrapper.emitted('edit')).toHaveLength(1);
    expect(wrapper.emitted('orchestrate')).toHaveLength(1);
  });

  it('keeps raw internal graph UUID and duplicate team_key out of main business info card and inside collapsed tech details', () => {
    const wrapper = mount(TeamDetail, {
      props: {
        team: makeTeam(),
        definition: makeDefinition({ source: 'preset', enable_checkpoint: true }),
        agents: [],
        departmentLabel: '游戏开发公司 (CCGS Game Studio) / 核心工程部',
        lead: makeLead(),
        kindLabel: '预设模板',
        runs: [],
        runsLoading: false,
        runsError: '',
      },
      global: { plugins: [i18n], stubs: quasarStubs },
    });

    const infoCard = wrapper.find('.tm-info-card');
    expect(infoCard.text()).toContain('游戏开发公司 (CCGS Game Studio)');
    expect(infoCard.text()).toContain('核心工程部');
    expect(infoCard.text()).toContain('按成员自动编排');
    expect(infoCard.text()).toContain('超时 10 分钟');
    expect(infoCard.text()).toContain('断点续跑');
    // Main business info card must NOT display raw UUID or duplicate team_key
    expect(infoCard.text()).not.toContain('e1c0b7d9-08aa-4ac5-8d1b-0e27f91ac3ca');
    expect(infoCard.text()).not.toContain('ccgs-team-polish');

    // Technical details start collapsed and hold copyable key & shortened graph ID
    const fold = wrapper.find('details.tm-fold');
    expect(fold.attributes('open')).toBeUndefined();
    expect(fold.text()).toContain('ccgs-team-polish');
    expect(fold.text()).toContain('e1c0b7d9…1ac3ca');
  });

  it('shows human-readable graph name instead of UUID for linked_external teams', async () => {
    const wrapper = mount(TeamDetail, {
      props: {
        team: makeTeam(),
        definition: makeDefinition({ source: 'linked_external' }),
        agents: [],
        departmentLabel: '核心工程部',
        lead: null,
        kindLabel: '',
        linkedGraphName: '发布前质量流水线',
        runs: [],
        runsLoading: false,
        runsError: '',
      },
      global: { plugins: [i18n], stubs: quasarStubs },
    });

    const graphLink = wrapper.find('.tm-detail__inline-link');
    expect(graphLink.exists()).toBe(true);
    expect(graphLink.text()).toContain('发布前质量流水线');
    expect(wrapper.find('.tm-info-card').text()).not.toContain('e1c0b7d9-08aa-4ac5-8d1b-0e27f91ac3ca');

    await graphLink.trigger('click');
    expect(wrapper.emitted('orchestrate')).toHaveLength(1);
  });

  it('disables tryRun when no member is enabled and emits runs/open-run actions', async () => {
    const run: TeamRun = {
      id: 'run-42',
      team_id: 'team-1',
      session_id: 's1',
      message_id: 'm1',
      mode: 'sequential',
      status: 'completed',
      input_preview: 'Run smoke validation',
      output_preview: '',
      token_in: 0,
      token_out: 0,
      cost_micro_usd: 0,
      duration_ms: 0,
      error_message: '',
      topology_json: '',
      graph_execution_id: '',
      started_at: '2026-12-06T09:58:00Z',
      finished_at: '2026-12-06T09:59:00Z',
      created_at: '2026-12-06T09:58:00Z',
      updated_at: '2026-12-06T09:59:00Z',
    };

    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, 'clipboard', {
      value: { writeText },
      configurable: true,
    });

    const wrapper = mount(TeamDetail, {
      props: {
        team: makeTeam(),
        definition: makeDefinition({
          members: [{ agent_id: 'a1', role: 'worker', name: 'Disabled', enabled: false, sort_order: 1 }],
        }),
        agents: [],
        departmentLabel: '',
        lead: null,
        kindLabel: '',
        runs: [run],
        runsLoading: false,
        runsError: '',
      },
      global: { plugins: [i18n], stubs: quasarStubs },
    });

    const primaryBtn = wrapper.find('.tm-detail__cta-primary');
    expect((primaryBtn.element as HTMLButtonElement).disabled).toBe(true);

    await wrapper.find('.tm-detail__link').trigger('click');
    expect(wrapper.emitted('runs')).toHaveLength(1);

    await wrapper.find('.tm-run').trigger('click');
    expect(wrapper.emitted('open-run')).toEqual([['run-42']]);

    await wrapper.find('.tm-copy-val').trigger('click');
    expect(writeText).toHaveBeenCalledWith('ccgs-team-polish');
  });
});
