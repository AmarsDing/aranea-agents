import { describe, it, expect } from 'vitest';
import type { MonitorEvent } from '../../../realtime/monitorEvent';
import {
  buildFlowDiagnosticJsonl,
  flowLogExportEntryFromLine,
  flowLogMatchesTrace,
  monitorLogLineFromFlowEvent,
  traceCorrelationFromTraceRow,
} from '../flow';
import type { MonitorLogLine, MonitorTrace } from '../types';

describe('monitorLogLineFromFlowEvent', () => {
  it('maps flow_log MonitorEvent to MonitorLogLine', () => {
    const ev: MonitorEvent = {
      id: 'env-1',
      type: 'flow_log',
      timestamp: '2026-05-20T12:00:00.000Z',
      session_id: 'sess-1',
      source: 'flow',
      message: '调用语言模型 — 模型已返回（120ms）',
      metadata: {
        schema_version: 'flow_log/v1',
        flow_id: 'fl_abc',
        trace_id: 'tr_123',
        run_id: 'run_456',
        step_id: 'chat.llm.invoke',
        flow_phase: 'done',
        severity: 'ok',
        title: '调用语言模型',
        message: '模型已返回（120ms）',
      },
    };
    const line = monitorLogLineFromFlowEvent(ev);
    expect(line).not.toBeNull();
    expect(line?.kind).toBe('flow');
    expect(line?.severity).toBe('ok');
    expect(line?.title).toBe('调用语言模型');
    expect(line?.trace_id).toBe('tr_123');
    expect(line?.run_id).toBe('run_456');
    expect(line?.level).toBe('INFO');
  });

  it('falls back to metadata message without duplicating title (title rendered separately)', () => {
    const ev: MonitorEvent = {
      id: 'env-2',
      type: 'flow_log',
      timestamp: '2026-05-20T12:00:00.000Z',
      session_id: 'sess-1',
      source: 'flow',
      message: '',
      metadata: {
        schema_version: 'flow_log/v1',
        flow_id: 'fl_dup',
        step_id: 'chat.llm.invoke',
        flow_phase: 'done',
        severity: 'ok',
        title: '调用语言模型',
        message: '模型已返回（120ms）',
      },
    };
    const line = monitorLogLineFromFlowEvent(ev);
    // 展示层 title 与 message 分两列渲染，message 不得再拼接 title（否则同一文本出现两次）。
    expect(line?.title).toBe('调用语言模型');
    expect(line?.message).toBe('模型已返回（120ms）');
  });
});

describe('flowLogMatchesTrace', () => {
  const flowLine: MonitorLogLine = {
    id: 'fl_1',
    time: '2026-05-20T12:00:00Z',
    level: 'INFO',
    message: 'ok',
    source: 'agent',
    created_at: '2026-05-20T12:00:00Z',
    kind: 'flow',
    trace_id: 'tr_a',
    run_id: 'run_b',
    session_id: 'sess_c',
  };

  it('matches when trace and run align', () => {
    expect(flowLogMatchesTrace(flowLine, { traceId: 'tr_a', runId: 'run_b' })).toBe(true);
  });

  it('rejects mismatched trace_id', () => {
    expect(flowLogMatchesTrace(flowLine, { traceId: 'tr_other' })).toBe(false);
  });

  it('ignores non-flow lines', () => {
    expect(flowLogMatchesTrace({ ...flowLine, kind: 'process' }, { traceId: 'tr_a' })).toBe(false);
  });

  it('rejects flow lines with all-empty correlation ids', () => {
    expect(
      flowLogMatchesTrace(
        { ...flowLine, trace_id: '', run_id: '', session_id: '' },
        { traceId: 'tr_a', runId: 'run_b', sessionId: 'sess_c' },
      ),
    ).toBe(false);
  });

  it('rejects when correlation target opts are all empty', () => {
    expect(flowLogMatchesTrace(flowLine, {})).toBe(false);
  });

  it('matches when trace_id aligns even if line run_id is missing', () => {
    expect(flowLogMatchesTrace({ ...flowLine, run_id: '' }, { traceId: 'tr_a', runId: 'run_b' })).toBe(true);
  });
});

describe('traceCorrelationFromTraceRow', () => {
  it('reads trace_id from metadata_json', () => {
    const row = {
      id: 'trace-1',
      resource: 'monitor-traces',
      key: '',
      name: '',
      description: '',
      status: '',
      enabled: true,
      sort_order: 0,
      parent_id: '',
      level: '',
      agent_id: '',
      provider: '',
      model: '',
      config_json: '{}',
      metadata_json: JSON.stringify({ trace_id: 'tr_meta', run_id: 'run-1', session_id: 'sess-9', spans: [] }),
      created_at: '',
      updated_at: '',
      deleted_at: '',
    } as MonitorTrace;
    expect(traceCorrelationFromTraceRow(row)).toEqual({
      traceId: 'tr_meta',
      runId: 'run-1',
      sessionId: 'sess-9',
    });
  });
});

describe('buildFlowDiagnosticJsonl', () => {
  it('emits bundle header and entries', () => {
    const line = flowLogExportEntryFromLine({
      id: 'fl_x',
      time: '2026-05-20T12:00:01Z',
      level: 'ERROR',
      message: '失败',
      source: 'chat',
      created_at: '2026-05-20T12:00:01Z',
      kind: 'flow',
      severity: 'error',
      title: '对话失败',
      trace_id: 'tr_exp',
      step_id: 'chat.turn.timeout',
    });
    const jsonl = buildFlowDiagnosticJsonl('tr_exp', [
      {
        id: 'fl_x',
        time: '2026-05-20T12:00:01Z',
        level: 'ERROR',
        message: '失败',
        source: 'chat',
        created_at: '2026-05-20T12:00:01Z',
        kind: 'flow',
        severity: 'error',
        title: '对话失败',
        trace_id: 'tr_exp',
        step_id: 'chat.turn.timeout',
      },
    ]);
    const lines = jsonl.trim().split('\n');
    expect(lines).toHaveLength(2);
    const header = JSON.parse(lines[0]) as { type: string; entry_count: number };
    expect(header.type).toBe('flow_diagnostic_bundle');
    expect(header.entry_count).toBe(1);
    expect(JSON.parse(lines[1])).toEqual(line);
  });

  it('preserves actual domain and phase from flow events in exported entries', () => {
    const ev: MonitorEvent = {
      id: 'env-3',
      type: 'flow_log',
      timestamp: '2026-05-20T12:00:05.000Z',
      session_id: 'sess-2',
      source: 'flow',
      message: 'step done',
      metadata: {
        flow_id: 'fl_dom',
        trace_id: 'tr_dom',
        run_id: 'run_dom',
        domain: 'team',
        step_id: 'team.member.run',
        flow_phase: 'done',
        severity: 'ok',
        title: '成员执行',
      },
    };
    const line = monitorLogLineFromFlowEvent(ev);
    expect(line).not.toBeNull();
    const exported = flowLogExportEntryFromLine(line!);
    expect(exported.correlation.domain).toBe('team');
    expect(exported.step).toEqual({ id: 'team.member.run', phase: 'done' });
  });
});
