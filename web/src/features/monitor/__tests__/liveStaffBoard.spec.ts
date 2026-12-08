import { describe, expect, it } from 'vitest';
import { buildStaffBoardData, computeBoardLayout } from '../liveStaffBoard';
import type { MonitorTraceRow } from '../types';
import type { Terminal } from '../../fleet/api';
import type { AgentLiveState, RosterAgent } from '../../workbench/types';

function makeAgent(key: string, name: string, deptName = '研发部'): RosterAgent {
  return {
    key,
    name,
    icon: '',
    positionId: '',
    positionName: '',
    deptId: 'd1',
    deptName,
    bizLine: '',
  };
}

function makeTrace(partial: Partial<MonitorTraceRow>): MonitorTraceRow {
  return {
    id: partial.id ?? 't1',
    resource: 'trace',
    key: partial.key ?? 'k1',
    name: partial.name ?? 'chat',
    description: partial.description ?? '',
    status: partial.status ?? 'ok',
    enabled: true,
    sort_order: 0,
    parent_id: '',
    level: '',
    agent_id: partial.agent_id ?? '',
    provider: '',
    model: partial.model ?? 'deepseek-flash',
    config_json: '',
    metadata_json: '',
    created_at: partial.created_at ?? '2026-12-07T07:00:00Z',
    updated_at: partial.updated_at ?? '2026-12-07T07:05:00Z',
    deleted_at: '',
    agent_name: partial.agent_name ?? '',
    team_name: partial.team_name ?? '',
    session_id: '',
    run_id: '',
    domain: partial.domain ?? 'chat',
    total_tokens: partial.total_tokens ?? 1000,
  };
}

describe('buildStaffBoardData', () => {
  it('classifies all five states with strict priority and sorts urgent states first', () => {
    const agents = [
      makeAgent('a-idle', '待工专员'),
      makeAgent('a-done', '完成专员'),
      makeAgent('a-fail', '失败专员'),
      makeAgent('a-active', '活跃专员'),
      makeAgent('a-wait', '等待专员'),
    ];
    const liveAgents = new Map<string, AgentLiveState>([
      [
        'a-wait',
        {
          agentKey: 'a-wait',
          statusKind: 'waiting',
          statusWord: 'confirm',
          lastToolName: 'deploy',
          lastDurationMs: 0,
          lastErrorCode: '',
          lastEventAt: '2026-12-07T07:20:00Z',
          recentTools: [],
          lastThinking: '',
        },
      ],
    ]);

    const res = buildStaffBoardData({
      agents,
      agentIdByKey: {
        'a-active': 'id-active',
        'a-done': 'id-done',
        'a-fail': 'id-fail',
        'a-wait': 'id-wait',
        'a-idle': 'id-idle',
      },
      running: [
        makeTrace({ id: 'r1', agent_id: 'id-active', status: 'running', updated_at: '2026-12-07T07:19:00Z' }),
        // waiting takes precedence over running
        makeTrace({ id: 'r2', agent_id: 'id-wait', status: 'running', updated_at: '2026-12-07T07:20:00Z' }),
        // unmatched team run
        makeTrace({ id: 'r3', team_name: '定时汇报团队', status: 'running' }),
      ],
      recent: [
        makeTrace({ id: 'f1', agent_id: 'id-fail', status: 'error', updated_at: '2026-12-07T07:15:00Z' }),
        makeTrace({ id: 'd1', agent_name: '完成专员', status: 'ok', updated_at: '2026-12-07T07:10:00Z' }),
      ],
      busyTerminals: [
        {
          id: 'term-1',
          agent: 'unknown-cli',
          title: 'Build',
          status: 'working',
        } as Terminal,
      ],
      liveAgents,
      waitingAgents: new Set(['a-wait']),
    });

    expect(res.items.map((x) => `${x.key}:${x.status}`)).toEqual([
      'a-wait:waiting',
      'a-active:active',
      'a-fail:failed',
      'a-done:done',
      'a-idle:idle',
    ]);
    expect(res.counts).toEqual({ waiting: 1, active: 1, failed: 1, done: 1, idle: 1 });
    expect(res.unmatchedRunning).toHaveLength(1);
    expect(res.unmatchedTerminals).toHaveLength(1);
  });

  it('promotes agent with needs_input terminal to waiting', () => {
    const res = buildStaffBoardData({
      agents: [makeAgent('coder', '编码助手')],
      agentIdByKey: {},
      running: [],
      recent: [],
      busyTerminals: [{ id: 't1', agent: 'coder', title: 'Fix', status: 'needs_input' } as Terminal],
      liveAgents: new Map(),
      waitingAgents: new Set(),
    });
    expect(res.items[0]?.status).toBe('waiting');
    expect(res.items[0]?.waitingConfirm).toBe(true);
  });
});

describe('computeBoardLayout', () => {
  it('selects lg for moderate counts and fits without vertical overflow', () => {
    const layout = computeBoardLayout(780, 560, 24, 'auto');
    expect(layout.tier).toBe('lg');
    expect(layout.fitsLg).toBe(true);
    const usedRows = Math.ceil(24 / layout.cols);
    const totalH = usedRows * layout.rowHeight + (usedRows - 1) * layout.gap;
    expect(totalH).toBeLessThanOrEqual(560);
  });

  it('steps down to md when lg cannot fit without scrollbar', () => {
    const layout = computeBoardLayout(780, 560, 55, 'auto');
    expect(layout.tier).toBe('md');
    expect(layout.fitsLg).toBe(false);
    expect(layout.fitsMd).toBe(true);
    const usedRows = Math.ceil(55 / layout.cols);
    const totalH = usedRows * layout.rowHeight + (usedRows - 1) * layout.gap;
    expect(totalH).toBeLessThanOrEqual(560);
  });

  it('steps down to sm dot matrix for large counts and never overflows even at 1200 agents', () => {
    for (const count of [120, 400, 1200]) {
      const layout = computeBoardLayout(780, 560, count, 'auto');
      expect(layout.tier).toBe('sm');
      expect(layout.cols * layout.rows).toBeGreaterThanOrEqual(count);
      const usedRows = Math.ceil(count / layout.cols);
      const totalH = usedRows * layout.rowHeight + (usedRows - 1) * layout.gap;
      expect(totalH).toBeLessThanOrEqual(560);
    }
  });

  it('respects manual preference when it fits and clamps when it would overflow', () => {
    expect(computeBoardLayout(780, 560, 20, 'sm').tier).toBe('sm');
    expect(computeBoardLayout(780, 560, 20, 'md').tier).toBe('md');
    // 200 agents cannot fit lg or md, so manual 'lg' clamps to 'sm' to preserve zero-scroll invariant
    expect(computeBoardLayout(780, 560, 200, 'lg').tier).toBe('sm');
  });
});
