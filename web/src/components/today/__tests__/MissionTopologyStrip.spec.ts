import { mount } from '@vue/test-utils';
import { createI18n } from 'vue-i18n';
import { describe, expect, it } from 'vitest';
import zh from '../../../i18n/locales/zh-CN';
import type { MissionAgentNode, MissionItem } from '../../../features/today/liveMission';
import MissionTopologyStrip from '../MissionTopologyStrip.vue';

const i18n = createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': zh } });

function makeAgent(
  id: string,
  displayName: string,
  status: MissionAgentNode['status'],
  role: MissionAgentNode['role'] = 'dept_lead',
): MissionAgentNode {
  return {
    id,
    agentId: id,
    sessionId: '',
    codingTaskId: '',
    rawKey: id,
    displayName,
    deptName: '',
    avatarIcon: '',
    toolLogoSrc: '',
    role,
    model: 'gemini-2.5-pro',
    status,
    tokensPerSec: status === 'running' ? 42 : null,
    activity: '',
    progressPct: 50,
    callsToday: null,
    costMicroUsd: null,
    contextRatio: null,
    contextUsedTokens: null,
    contextMaxTokens: null,
    reasoning: '',
    streamLines: [],
    tools: [],
    messages: [],
  };
}

function makeMission(agents: MissionAgentNode[], status: MissionItem['status'] = 'watch'): MissionItem {
  return {
    id: 'm-1',
    origin: 'inbox',
    title: '总经理汇报 · 媒体矩阵协同',
    summary: '',
    errorCode: '',
    diagnosisKind: 'gm_briefing',
    lineName: '',
    status,
    riskLevel: 'medium',
    source: 'gm_report',
    kind: 'decide',
    requester: '总经理',
    createdAt: '2026-12-07T06:00:00Z',
    dueAt: '',
    activeSince: '',
    link: '',
    sessionLink: '',
    inboxRow: null,
    delegatedRow: null,
    reasons: [],
    writerMode: 'model',
    note: '',
    agents,
  };
}

describe('MissionTopologyStrip · 拟态玻璃卡片拓扑流程图', () => {
  it('多 Agent 模式下渲染无角标的玻璃卡片与圆点状态灯，选中子 Agent 时点亮顶底折射光丝与双向光缆', async () => {
    const mission = makeMission([
      makeAgent('gm', '总经理', 'ok', 'lead'),
      makeAgent('d1', '部门主管-创意设计', 'idle'),
      makeAgent('d2', '部门主管-品牌策略', 'running'),
      makeAgent('d3', '部门主管-内容研发', 'idle'),
      makeAgent('d4', '部门主管-媒体投放', 'idle'),
    ]);

    const wrapper = mount(MissionTopologyStrip, {
      props: {
        mission,
        selectionKind: 'agent',
        selectedAgentId: 'd4',
        paused: false,
      },
      global: { plugins: [i18n] },
    });

    // 无任何四角角标
    expect(wrapper.findAll('.tm-topo__corner')).toHaveLength(0);
    expect(wrapper.findAll('.tm-topo__reticle')).toHaveLength(0);

    const cards = wrapper.findAll('button.tm-topo__card');
    expect(cards).toHaveLength(6);
    expect(wrapper.findAll('.tm-topo__dot')).toHaveLength(6);

    const selectedCards = wrapper.findAll('.tm-topo__card--selected');
    expect(selectedCards).toHaveLength(1);
    expect(selectedCards[0]!.text()).toContain('部门主管-媒体投放');
    expect(selectedCards[0]!.attributes('aria-pressed')).toBe('true');

    // 选中卡片具备顶缘晶面光丝
    expect(selectedCards[0]!.find('.tm-topo__prism').exists()).toBe(true);

    // 选中卡片关联的左右光缆均被点亮且带流光脉冲
    expect(wrapper.findAll('.tm-topo__wire-glow.tm-topo__wire--selected')).toHaveLength(2);
    expect(wrapper.findAll('.tm-topo__wire-pulse.tm-topo__wire--selected')).toHaveLength(2);

    // 点击卡片正确派发事件
    await cards[1]!.trigger('click');
    expect(wrapper.emitted('selectAgent')?.[0]).toEqual(['d1']);

    await cards[5]!.trigger('click');
    expect(wrapper.emitted('selectTask')).toHaveLength(1);
  });

  it('暂停态隐藏流光脉冲，单 Agent 模式渲染三张舒展玻璃卡片链路', () => {
    const mission = makeMission([makeAgent('ag-1', '研发主控 Agent', 'running')], 'running');

    const wrapper = mount(MissionTopologyStrip, {
      props: {
        mission,
        selectionKind: 'task',
        selectedAgentId: 'ag-1',
        paused: true,
      },
      global: { plugins: [i18n] },
    });

    expect(wrapper.find('.tm-topo__grid--single').exists()).toBe(true);
    expect(wrapper.findAll('button.tm-topo__card')).toHaveLength(3);
    expect(wrapper.findAll('.tm-topo__dot')).toHaveLength(3);
    expect(wrapper.find('.tm-topo__card--gate.tm-topo__card--selected').exists()).toBe(true);
    expect(wrapper.findAll('.tm-topo__wire-pulse')).toHaveLength(0);
  });

  it('无主脑对等并行编码工具（Claude Code + Codex）按双路并联拓扑绘制，不误画为上下级串联', () => {
    const mission: MissionItem = {
      ...makeMission(
        [
          makeAgent('cc', 'Claude Code', 'running', 'coding_worker'),
          makeAgent('cx', 'Codex', 'watch', 'coding_worker'),
        ],
        'running',
      ),
      origin: 'delegated',
      source: 'coding_task',
    };

    const wrapper = mount(MissionTopologyStrip, {
      props: {
        mission,
        selectionKind: 'task',
        selectedAgentId: 'cc',
        paused: false,
      },
      global: { plugins: [i18n] },
    });

    // 中段并列渲染 2 张对等 worker 卡片（Claude Code 与 Codex 并联），左右各 1 张锚点卡，共 4 张
    const workerCards = wrapper.findAll('.tm-topo__col--workers button.tm-topo__card--worker');
    expect(workerCards).toHaveLength(2);
    expect(workerCards[0]!.text()).toContain('Claude Code');
    expect(workerCards[1]!.text()).toContain('Codex');
    // 汇总门自动感知 Codex 待拍板状态
    expect(wrapper.find('.tm-topo__card--gate.tm-topo__card--watch').exists()).toBe(true);
  });
});
