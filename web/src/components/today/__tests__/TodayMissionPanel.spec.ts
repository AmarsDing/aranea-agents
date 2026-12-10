import { mount } from '@vue/test-utils';
import { createI18n } from 'vue-i18n';
import { describe, expect, it, vi } from 'vitest';
import zh from '../../../i18n/locales/zh-CN';
import TodayMissionPanel from '../TodayMissionPanel.vue';
import {
  applyMissionTraces,
  buildBaseMissionList,
  buildMissionList,
  codingEventsToTrace,
  humanizeAgentKey,
  v2StepToToolSpan,
  type AgentDirectoryEntry,
  type AgentTraceSnapshot,
  type MissionTraceApplyCache,
} from '../../../features/today/liveMission';
import type { InboxItemRow } from '../../../features/approval/api';
import { classifyDelegated } from '../../../features/today/logic';

vi.mock('vue-router', () => ({
  useRouter: () => ({ push: vi.fn() }),
}));

const i18n = createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': zh } });

const stubs = {
  'q-btn': {
    props: ['label', 'disable', 'loading'],
    emits: ['click'],
    template: '<button type="button" :disabled="disable" @click="$emit(\'click\')">{{ label }}<slot /></button>',
  },
  'q-icon': {
    props: ['name'],
    template: '<i :data-icon="name" />',
  },
  'q-tooltip': {
    template: '<span class="q-tooltip-stub"><slot /></span>',
  },
  'q-menu': {
    template: '<div class="q-menu-stub"><slot /></div>',
  },
  AgentAvatarQ: {
    props: ['icon', 'alt', 'size'],
    template: '<span class="avatar-stub" :data-alt="alt">{{ icon || "🤖" }}</span>',
  },
  'q-input': true,
  'q-spinner-dots': { template: '<span class="spinner-stub" />' },
  'router-link': { template: '<a><slot /></a>' },
};

const sampleInboxRow: InboxItemRow = {
  id: 'gm_report:run-1',
  source: 'gm_report',
  kind: 'decide',
  title: '总经理汇报 · 数字内容与媒体传播公司',
  summary: '要看一眼：社媒排期失败 1 个',
  risk_level: 'medium',
  requester: '总经理',
  agent_key: '__company_lead_digital_content_media__',
  created_at: '2026-12-06T07:20:00Z',
  due_at: '',
  actions: ['ack'],
  reject_requires_note: false,
  link: '/ceo/company',
  context_json: JSON.stringify({
    company_id: 'co-media',
    reasons: ['选题雷达完成 3 篇简报', '小红书接口 HTTP 429 失败 1 个'],
    writer: 'model',
  }),
};

describe('工作台 · 实时动态任务与多 Agent 检视面板', () => {
  it('绝不暴露内部 Agent ID/双下划线键，并剥离与父任务重复的公司名', () => {
    const map = new Map<string, AgentDirectoryEntry>();
    const fallback = humanizeAgentKey('__company_lead_digital_content_media__', map);
    expect(fallback.name).toBe('GM');
    expect(fallback.name).not.toContain('__');

    // 即使目录中 display_name 为空或误填内部键，也绝不直出裸 ID
    map.set('__company_lead_digital_content_media__', {
      id: 'ag-raw',
      key: '__company_lead_digital_content_media__',
      name: '__company_lead_digital_content_media__',
      icon: '🎬',
      model: 'gemini-2.5-pro',
      contextWindow: 128000,
    });
    const safeNamed = humanizeAgentKey('__company_lead_digital_content_media__', map, '数字内容与媒体传播公司');
    expect(safeNamed.name).toBe('GM');

    // 正常带重复公司尾缀的名称会自动清洗精简
    map.set('__company_lead_digital_content_media__', {
      id: 'ag-1',
      key: '__company_lead_digital_content_media__',
      name: '传媒总经理 Agent - 数字内容与媒体传播公司',
      icon: '🎬',
      model: 'gemini-2.5-pro',
      contextWindow: 128000,
    });
    const named = humanizeAgentKey('__company_lead_digital_content_media__', map, '数字内容与媒体传播公司');
    expect(named.name).toBe('传媒总经理 Agent');
  });

  it('左栏按任务卡片 + Agent 头像展示，支持「任务 → Agent → 真实工具」三级下钻与底部纯图标动作栏', async () => {
    const agentByKey = new Map<string, AgentDirectoryEntry>([
      [
        '__company_lead_digital_content_media__',
        {
          id: 'ag-gm',
          key: '__company_lead_digital_content_media__',
          name: '传媒总经理 Agent',
          icon: '🎬',
          model: 'gemini-2.5-pro',
          contextWindow: 128000,
        },
      ],
    ]);
    const traces = new Map<string, AgentTraceSnapshot>([
      [
        'agent:ag-gm',
        {
          contextRatio: 0.42,
          contextUsedTokens: 54000,
          contextMaxTokens: 128000,
          tools: [
            {
              id: 'span-publish',
              name: 'mcp:social.publish_note',
              kind: 'mcp',
              status: 'alert',
              durationMs: 820,
              occurredAt: '2026-12-06T07:19:40Z',
              inputJson: '{"channel":"xiaohongshu"}',
              outputText: 'HTTP 429 rate limited',
              tags: ['mcp'],
            },
          ],
        },
      ],
    ]);

    const missions = buildMissionList({
      inboxRows: [sampleInboxRow],
      delegatedRows: [
        {
          id: 'ct-1',
          title: '补齐网关鉴权竞态单测',
          agentKey: 'claude_code',
          state: 'running',
          at: new Date().toISOString(),
          to: '/tasks?focus=ct-1',
          officeTaskId: '',
          detail: 'go test -race ./internal/server/middleware/...',
          sessionId: 'sess-1',
        },
      ],
      codingTasks: [],
      orgBoard: null,
      agentByKey,
      agentById: new Map(),
      traces,
    });

    const wrapper = mount(TodayMissionPanel, {
      props: {
        missions,
        inboxRows: [sampleInboxRow],
        inboxTotal: 1,
        loaded: true,
        failed: false,
        degraded: [],
        busyIds: new Set<string>(),
        taskBusyIds: new Set<string>(),
        wsConnected: true,
        paused: false,
        demoMode: false,
        focusMode: false,
        pulseTick: 1,
        loadingTraceKey: '',
        steerBusy: false,
      },
      global: { plugins: [i18n], stubs, directives: { 'close-popup': {} } },
    });

    // 1. 左栏按任务组织，绝不出现裸 Agent ID，也不伪造 check_1
    expect(wrapper.text()).toContain('补齐网关鉴权竞态单测');
    expect(wrapper.text()).toContain('总经理汇报 · 数字内容与媒体传播公司');
    expect(wrapper.text()).not.toContain('__company_lead_digital_content_media__');
    expect(wrapper.text()).not.toContain('check_1');

    // 2. 点击第二个任务，右栏始终展示实时拓扑 Graph 图、执行链路、当前问题、处理方式与 Agent 态势
    await wrapper.get('[data-mission-node="task:inbox:gm_report:run-1"]').trigger('click');
    expect(wrapper.find('.tm-topo').exists()).toBe(true);
    expect(wrapper.text()).toContain('执行链路');
    expect(wrapper.text()).toContain('当前问题');
    expect(wrapper.text()).toContain('处理方式');
    expect(wrapper.text()).toContain('要看一眼：社媒排期失败 1 个');
    expect(wrapper.text()).toContain('选题雷达完成 3 篇简报');
    expect(wrapper.text()).toContain('42%');
    expect(wrapper.text()).toContain('gemini-2.5-pro');

    // 2b. 常驻中间对话栏支持直接输入并向当前 Agent 发送实时指令
    const chatInput = wrapper.get('.tm-chat-bar__input');
    await chatInput.setValue('请重点核查小红书限流重试状态');
    await wrapper.get('.tm-chat-bar').trigger('submit.prevent');
    expect(wrapper.emitted('steer')?.[0]?.[2]).toBe('请重点核查小红书限流重试状态');

    // 3. 点击任务卡片下的 Agent 头像，右栏切换到该 Agent 的名称与真实工具流
    const gmAgentId = missions[1]!.agents[0]!.id;
    await wrapper.get(`[data-mission-node="agent:inbox:gm_report:run-1:${gmAgentId}"]`).trigger('click');
    expect(wrapper.text()).toContain('传媒总经理 Agent');
    expect(wrapper.text()).toContain('mcp:social.publish_note');

    // 4. 点击真实工具节点，右栏切换到工具入参 JSON 与输出回执视图
    await wrapper.get(`[data-mission-node="tool:inbox:gm_report:run-1:${gmAgentId}:span-publish"]`).trigger('click');
    expect(wrapper.text()).toContain('IN · 调用入参 / 上下文 JSON');
    expect(wrapper.text()).toContain('HTTP 429 rate limited');

    // 5. 右下角纯图标「核销」按钮通过 aria-label 可达，点击触发 decide 事件
    await wrapper.get('button[aria-label="核销"]').trigger('click');
    expect(wrapper.emitted('decide')?.[0]).toEqual([sampleInboxRow, 'ack', '']);

    // 6. 切换「运行中」筛选，只保留正在运行的任务
    await wrapper.get('[data-mission-filter="running"]').trigger('click');
    expect(wrapper.findAll('.tm-group')).toHaveLength(1);
    expect(wrapper.text()).toContain('Claude Code');
  });

  it('性能优化：trace 增量更新通过结构共享复用未变化任务引用，左侧卡片零内联 q-tooltip 实例', async () => {
    const rowA: InboxItemRow = { ...sampleInboxRow, id: 'gm_report:run-a', title: '任务 A', agent_key: 'ag_a' };
    const rowB: InboxItemRow = { ...sampleInboxRow, id: 'gm_report:run-b', title: '任务 B', agent_key: 'ag_b' };
    const agentByKey = new Map<string, AgentDirectoryEntry>([
      [
        'ag_a',
        { id: 'id-a', key: 'ag_a', name: '负责人 A', icon: 'smart_toy', model: 'gpt-4.1-mini', contextWindow: 128000 },
      ],
      [
        'ag_b',
        { id: 'id-b', key: 'ag_b', name: '负责人 B', icon: 'smart_toy', model: 'gpt-4.1-mini', contextWindow: 128000 },
      ],
    ]);

    const base = buildBaseMissionList({
      inboxRows: [rowA, rowB],
      delegatedRows: [],
      codingTasks: [],
      orgBoard: null,
      agentByKey,
      agentById: new Map(),
    });
    const cache: MissionTraceApplyCache = new Map();
    const first = applyMissionTraces(base, new Map(), cache);

    // 仅更新任务 A 的 trace：任务 A 生成新引用并带上工具，任务 B 100% 复用原对象引用
    const nextTraces = new Map<string, AgentTraceSnapshot>([
      [
        'agent:id-a',
        {
          activity: '检查限流日志',
          tools: [
            {
              id: 't-1',
              name: 'mcp:log.tail',
              kind: 'mcp',
              status: 'ok',
              durationMs: 120,
              occurredAt: '2026-12-07T01:00:00Z',
              inputJson: '{}',
              outputText: 'ok',
              tags: [],
            },
          ],
        },
      ],
    ]);
    const second = applyMissionTraces(base, nextTraces, cache);

    expect(second[0]).not.toBe(first[0]);
    expect(second[0]!.agents[0]!.tools).toHaveLength(1);
    expect(second[1]).toBe(first[1]);

    // 左侧列表卡片内不再为每个头像挂载 q-tooltip 组件，改用容器事件委托
    const wrapper = mount(TodayMissionPanel, {
      props: {
        missions: second,
        inboxRows: [rowA, rowB],
        inboxTotal: 2,
        loaded: true,
        failed: false,
        degraded: [],
        busyIds: new Set<string>(),
        taskBusyIds: new Set<string>(),
        wsConnected: true,
        paused: false,
        demoMode: false,
        focusMode: false,
        pulseTick: 0,
        loadingTraceKey: '',
        steerBusy: false,
      },
      global: { plugins: [i18n], stubs, directives: { 'close-popup': {} } },
    });

    expect(wrapper.findAll('.tm-tree-scroll .q-tooltip-stub')).toHaveLength(0);
    // 点击整张卡片任意非标题区（如卡片容器本身或头像栏空白区）均可直接切换任务
    const allCards = wrapper.findAll('.tm-group');
    await allCards[1]!.find('.tm-avatar-bar').trigger('click');
    expect(wrapper.get('.tm-stage__title').text()).toBe('任务 B');
    await allCards[0]!.trigger('click');
    expect(wrapper.get('.tm-stage__title').text()).toBe('任务 A');
  });

  it('真实流能力：支持 WS v2 Step 转工具节点、实时 tok/s 透传及同项目并行编码 Agent 自动聚合', async () => {
    const span = v2StepToToolSpan({
      ID: 'st-1',
      TurnID: 'turn-1',
      TaskID: 'task-1',
      SessionID: 'sess-live',
      SpiritSessionID: 'sess-live',
      Kind: 'action',
      AuthorAgentKey: 'spirit',
      Seq: 2,
      Version: 1,
      Content: '',
      Reasoning: '',
      ToolName: 'mcp:mail.send',
      ToolCallID: 'call-1',
      ToolArgs: { to: ['dingsheng@example.com'] },
      ToolResult: { ok: true },
      ToolDurationMs: 430,
      ToolErrorCode: '',
      Status: 'completed',
      IsFinal: false,
      StartedAt: '2026-12-09T08:00:00Z',
      CompletedAt: '2026-12-09T08:00:01Z',
    });
    expect(span).not.toBeNull();
    expect(span?.kind).toBe('mcp');
    expect(span?.status).toBe('ok');
    expect(span?.durationMs).toBe(430);

    const codingSnap = codingEventsToTrace(
      { id: 'ct-a', status: 'running', summary: 'race test' } as never,
      [
        { id: 'ev-1', seq: 1, kind: 'tool_call', title: 'acp:edit_file("auth_test.go")', text: 'patched', createdAt: '2026-12-09T08:00:00.000Z' },
        { id: 'ev-2', seq: 2, kind: 'perm_request', title: 'permission_gate("make api")', text: 'awaiting approval', createdAt: '2026-12-09T08:00:00.430Z' },
      ] as never,
    );
    expect(codingSnap.tools?.[0]?.durationMs).toBe(430);
    expect(codingSnap.tools?.[1]?.kind).toBe('gate');
    expect(codingSnap.tools?.[1]?.status).toBe('watch');

    // 同一父会话派出的并行 Claude Code + Codex 聚合为一张多 Agent 协同卡片并透传实时 tok/s（仅同项目但互不相干的线程不再合并）
    const missions = buildMissionList({
      inboxRows: [],
      delegatedRows: [
        {
          id: 'ct-cc',
          title: '网关鉴权回归巡检与单测补齐',
          agentKey: 'claude_code',
          state: 'running',
          at: '2026-12-09T08:39:00Z',
          to: '/tasks?focus=ct-cc',
          officeTaskId: '',
          sessionId: 'sess-parallel',
          detail: 'go test -race',
        },
        {
          id: 'ct-cx',
          title: '补齐权限登记表生成校验',
          agentKey: 'codex',
          state: 'stuck',
          waiting: true,
          at: '2026-12-09T08:39:10Z',
          to: '/tasks?focus=ct-cx',
          officeTaskId: '',
          sessionId: 'sess-parallel',
          detail: 'permission_gate: make api',
        },
      ],
      codingTasks: [
        { id: 'ct-cc', agentKey: 'claude_code', projectName: 'aranea-agents', status: 'running', worktreeBranch: 'wt/auth' } as never,
        { id: 'ct-cx', agentKey: 'codex', projectName: 'aranea-agents', status: 'awaiting_approval', worktreeBranch: 'wt/api' } as never,
      ],
      orgBoard: null,
      agentByKey: new Map(),
      agentById: new Map(),
      traces: new Map<string, AgentTraceSnapshot>([
        ['coding:ct-cc', { status: 'running', tokensPerSec: 55, tools: codingSnap.tools }],
      ]),
    });

    expect(missions).toHaveLength(1);
    expect(missions[0]!.agents.map((a) => a.displayName)).toEqual(['Claude Code', 'Codex']);
    expect(missions[0]!.agents[0]!.tokensPerSec).toBe(55);

    // 挂载面板检验第 2 个任务：左卡同时透出 Codex 的 permission_gate 待拍板，右栏提供「✓ 批准执行 · Codex」按钮并触发 confirmGate
    missions[0]!.agents[0]!.costMicroUsd = 126_000;
    missions[0]!.agents[1]!.costMicroUsd = 31_000;
    missions[0]!.agents[1]!.pendingApprovalId = 'perm-make-api';
    missions[0]!.agents[1]!.tools = [codingSnap.tools![1]!];

    const wrapper = mount(TodayMissionPanel, {
      props: {
        missions,
        inboxRows: [],
        inboxTotal: 0,
        loaded: true,
        failed: false,
        degraded: [],
        busyIds: new Set<string>(),
        taskBusyIds: new Set<string>(),
        wsConnected: true,
        paused: false,
        demoMode: false,
        focusMode: false,
        pulseTick: 1,
        loadingTraceKey: '',
        steerBusy: false,
      },
      global: { plugins: [i18n], stubs, directives: { 'close-popup': {} } },
    });

    // 左卡仅汇总遥测（Tokens、花费 $0.157 与实时状态），不再在左侧平铺具体工具过程；具体过程收敛在右侧聊天框折叠轨迹中
    expect(wrapper.find('.tm-group .tm-tool-list').exists()).toBe(false);
    expect(wrapper.find('.tm-group').text()).toContain('$0.157');
    // Codex 挂起权限门：整卡状态按统一优先级显示「待拍板」（高于运行中），文字与颜色同源
    expect(wrapper.find('.tm-group').text()).toContain('待拍板');
    await wrapper.get('[data-test="tm-chat-proc-toggle"]').trigger('click');
    expect(wrapper.find('.tm-chat-proc').text()).toContain('permission_gate("make api")');
    const approveBtn = wrapper.get('[data-test="tm-approve-gate"]');
    expect(approveBtn.text()).toContain('Codex');
    await approveBtn.trigger('click');
    expect(wrapper.emitted('confirmGate')?.[0]?.[2]).toBe('approve');
  });

  it('清洗 cli_* 编码工具裸键名，支持失败任务一键重跑/换人重派/跳转对话/原位详情，且内嵌对话与草稿跨任务不丢失', async () => {
    const map = new Map<string, AgentDirectoryEntry>();
    expect(humanizeAgentKey('cli_doubao', map).name).toBe('豆包 CLI');
    expect(humanizeAgentKey('cli_antigravity', map).name).toBe('Antigravity');
    expect(humanizeAgentKey('cli_deepseek', map).name).toBe('DeepSeek Harness');

    const traces = new Map<string, AgentTraceSnapshot>([
      [
        'coding:ct-fail',
        codingEventsToTrace(
          {
            id: 'ct-fail',
            agentKey: 'cli_doubao',
            projectName: '大荒志文档',
            prompt: '查看一下今天的邮件',
            status: 'failed',
            error: 'spawn failed: host CLI unavailable in container',
          } as never,
          [],
        ),
      ],
      [
        'mission-agent:del:ct-fail:del:ct-fail:ag:0',
        {
          messages: [
            {
              id: 'u-1',
              role: 'user',
              speaker: 'Me',
              content: '现在已切到宿主机模式，重新跑一下',
              createdAt: '2026-12-10T08:00:00Z',
            },
          ],
        },
      ],
    ]);

    const missions = buildMissionList({
      inboxRows: [sampleInboxRow],
      delegatedRows: [
        {
          id: 'ct-fail',
          title: '查看一下今天的邮件',
          agentKey: 'cli_doubao',
          codingTaskId: 'ct-fail',
          state: 'stuck',
          at: '2026-12-10T04:13:00Z',
          to: '/tasks?focus=ct-fail',
          officeTaskId: '',
          detail: 'spawn failed',
        },
      ],
      codingTasks: [
        {
          id: 'ct-fail',
          agentKey: 'cli_doubao',
          projectName: '大荒志文档',
          prompt: '查看一下今天的邮件',
          status: 'failed',
          error: 'spawn failed: host CLI unavailable in container',
        } as never,
      ],
      orgBoard: null,
      agentByKey: map,
      agentById: new Map(),
      traces,
    });

    expect(missions).toHaveLength(2);
    expect(missions[0]!.agents[0]!.displayName).toBe('豆包 CLI');
    // 绝不把项目目录名「大荒志文档」伪造为工具调用节点，且合并保留 coding trace 与局部追加对话消息
    expect(missions[0]!.agents[0]!.tools[0]?.name).not.toBe('大荒志文档');
    expect(missions[0]!.agents[0]!.messages.some((m) => m.content.includes('重新跑一下'))).toBe(true);

    const wrapper = mount(TodayMissionPanel, {
      props: {
        missions,
        inboxRows: [sampleInboxRow],
        inboxTotal: 1,
        loaded: true,
        failed: false,
        degraded: [],
        busyIds: new Set<string>(),
        taskBusyIds: new Set<string>(),
        wsConnected: true,
        paused: false,
        demoMode: false,
        focusMode: false,
        pulseTick: 1,
        loadingTraceKey: '',
        steerBusy: false,
      },
      global: {
        plugins: [i18n],
        stubs: { ...stubs, 'q-spinner-dots': { template: '<span class="spinner-stub" />' } },
        directives: { 'close-popup': {} },
      },
    });

    expect(wrapper.text()).toContain('豆包 CLI');
    expect(wrapper.text()).not.toContain('cli_doubao');
    expect(wrapper.text()).toContain('现在已切到宿主机模式，重新跑一下');

    // 草稿跨任务保留
    const input = wrapper.get('.tm-chat-bar__input');
    await input.setValue('给豆包的未发草稿');
    await wrapper.get('[data-mission-node="task:inbox:gm_report:run-1"]').trigger('click');
    expect((wrapper.get('.tm-chat-bar__input').element as HTMLInputElement).value).toBe('');
    await wrapper.get('[data-mission-node="task:del:ct-fail"]').trigger('click');
    expect((wrapper.get('.tm-chat-bar__input').element as HTMLInputElement).value).toBe('给豆包的未发草稿');

    // 点击「对话 ↗」「重新执行」「换人重派」「打开详情」均发射对应语义事件
    await wrapper.get('[data-test="tm-open-chat"]').trigger('click');
    expect(wrapper.emitted('openChat')).toHaveLength(1);

    await wrapper.get('[data-test="tm-retry-mission"]').trigger('click');
    expect(wrapper.emitted('retryMission')).toHaveLength(1);

    await wrapper.get('[data-test="tm-reassign-mission"]').trigger('click');
    expect(wrapper.emitted('reassignMission')).toHaveLength(1);

    await wrapper.get('[data-test="tm-open-detail"]').trigger('click');
    expect(wrapper.emitted('openDetail')).toHaveLength(1);
  });

  it('已完成交办任务显示绿色「已完成」而非「待拍板」，接力「继续」保留原任务标题，运行中提供一键「停止」按钮', async () => {
    const completedRows = classifyDelegated(
      [
        {
          id: 'ct-done',
          agentKey: 'cli_doubao',
          projectName: '工作区文档',
          prompt:
            '这是接着上一轮的编码任务继续做。\n\n## 上一轮的要求\n查看一下今天的邮件\n\n## 上一轮的结果\n失败\n\n## 这次要做的\n继续',
          status: 'done',
          summary: '已通过 `fleetctl mail-list --today` 查到今日 3 封未读邮件。',
          createdAt: new Date().toISOString(),
          completedAt: new Date().toISOString(),
        },
        {
          id: 'ct-run',
          agentKey: 'cli_deepseek',
          projectName: '工作区文档',
          prompt: '排查构建耗时',
          status: 'running',
          createdAt: new Date().toISOString(),
          lastActiveAt: new Date().toISOString(),
        },
      ],
      new Date(),
    );
    const doneDelegated = completedRows.find((r) => r.id === 'ct-done')!;
    expect(doneDelegated.title).toBe('查看一下今天的邮件');

    const traces = new Map<string, AgentTraceSnapshot>([
      [
        'coding:ct-done',
        codingEventsToTrace(
          {
            id: 'ct-done',
            agentKey: 'cli_doubao',
            prompt:
              '这是接着上一轮的编码任务继续做。\n\n## 上一轮的要求\n查看一下今天的邮件\n\n## 这次要做的\n继续',
            status: 'done',
            summary: '已通过 **fleetctl mail-list** 查到今日邮件。',
          } as never,
          [
            { id: 'e1', seq: 1, kind: 'tool_call', title: '继续处理任务中', text: '' } as never,
            { id: 'e2', seq: 2, kind: 'tool_call', title: 'tool_call_update', text: '' } as never,
          ],
        ),
      ],
    ]);

    const missions = buildMissionList({
      inboxRows: [],
      delegatedRows: completedRows,
      codingTasks: [
        {
          id: 'ct-done',
          agentKey: 'cli_doubao',
          prompt: '查看一下今天的邮件',
          status: 'done',
          summary: '已通过 **fleetctl mail-list** 查到今日邮件。',
        } as never,
        {
          id: 'ct-run',
          agentKey: 'cli_deepseek',
          prompt: '排查构建耗时',
          status: 'running',
        } as never,
      ],
      orgBoard: null,
      agentByKey: new Map(),
      agentById: new Map(),
      traces,
    });

    const doneMission = missions.find((m) => m.id === 'del:ct-done')!;
    expect(doneMission.status).toBe('ok');
    expect(doneMission.agents[0]!.status).toBe('ok');
    expect(doneMission.agents[0]!.activity).not.toContain('继续处理任务中');

    const wrapper = mount(TodayMissionPanel, {
      props: {
        missions,
        inboxRows: [],
        inboxTotal: 0,
        loaded: true,
        failed: false,
        degraded: [],
        busyIds: new Set<string>(),
        taskBusyIds: new Set<string>(),
        wsConnected: true,
        paused: false,
        demoMode: false,
        focusMode: false,
        pulseTick: 1,
        loadingTraceKey: '',
        steerBusy: false,
      },
      global: { plugins: [i18n], stubs, directives: { 'close-popup': {} } },
    });

    // 已清理三处冗余说明文案
    expect(wrapper.find('.tm-diag__guide').exists()).toBe(false);
    expect(wrapper.find('.tm-sec-head__sub').exists()).toBe(false);
    expect(wrapper.text()).not.toContain('执行明细 ▸');

    // 切换到运行中任务，验证「停止」按钮可见并能发射 stopMission
    await wrapper.get('[data-mission-node="task:del:ct-run"]').trigger('click');
    await wrapper.get('[data-test="tm-stop-mission"]').trigger('click');
    expect(wrapper.emitted('stopMission')).toHaveLength(1);
  });

  it('同一对话线程的多轮追问只占一张卡：继续/追问生成的新编码任务归并到原卡，且不再重复出现「任务验收」卡', () => {
    const t0 = '2026-12-10T09:13:00Z';
    const t1 = '2026-12-10T09:20:00Z';
    const t2 = '2026-12-10T09:32:00Z';
    const rows = classifyDelegated(
      [
        { id: 'ct-a', agentKey: 'cli_doubao', prompt: '查看一下今天的邮件', status: 'failed', createdAt: t0, completedAt: t0 },
        {
          id: 'ct-b',
          agentKey: 'cli_doubao',
          prompt: '继续',
          status: 'done',
          createdAt: t1,
          completedAt: t1,
          continuedFromTaskId: 'ct-a',
        },
        {
          id: 'ct-c',
          agentKey: 'cli_doubao',
          prompt: '汇报当前执行进度、已完成步骤与卡点',
          status: 'done',
          createdAt: t2,
          completedAt: t2,
          continuedFromTaskId: 'ct-b',
        },
      ],
      new Date('2026-12-10T10:00:00Z'),
    );
    expect(rows).toHaveLength(1);
    expect(rows[0]).toMatchObject({ id: 'ct-a', codingTaskId: 'ct-c', title: '查看一下今天的邮件', state: 'review' });
    expect(rows[0]!.threadTaskIds).toEqual(['ct-a', 'ct-b', 'ct-c']);

    const reviewRow = (id: string): InboxItemRow => ({
      ...sampleInboxRow,
      id: `task_review:${id}`,
      source: 'task_review',
      title: '继续',
    });
    const missions = buildMissionList({
      inboxRows: [reviewRow('ct-b'), reviewRow('ct-c'), sampleInboxRow],
      delegatedRows: rows,
      codingTasks: [],
      orgBoard: null,
      agentByKey: new Map(),
      agentById: new Map(),
      traces: new Map(),
    });
    expect(missions.map((m) => m.id)).toEqual(['del:ct-a', 'inbox:gm_report:run-1']);
    expect(missions[0]!.agents[0]!.codingTaskId).toBe('ct-c');
  });
});
