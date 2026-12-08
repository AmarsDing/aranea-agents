import { describe, it, expect } from 'vitest';
import type { TeamRunEvent } from '../../teams/types';
import type { PlatformResource, MonitorTrace } from '../types';
import {
  buildMonitorEventsQuery,
  categoryForEventType,
  severityForPersistedStatus,
  severityForWsEvent,
  wsEventToView,
  persistedEventToView,
} from '../eventView';
import { isRunLifecycleEventType } from '../tracesQuery';

/** 测试用 t()：回显 key 与插值参数，断言与语言解耦。 */
const t = (key: string, ...args: unknown[]) => (args.length ? `${key}${JSON.stringify(args)}` : key);

function makeWsEvent(partial: Partial<TeamRunEvent>): TeamRunEvent {
  return { type: 'runtime.event', team_id: '', run_id: '', ...partial };
}

function makeRow(partial: Partial<PlatformResource>): PlatformResource {
  return {
    id: 'row-1',
    resource: 'monitor-events',
    key: '',
    name: '',
    description: '',
    status: '',
    enabled: true,
    sort_order: 0,
    parent_id: '',
    level: '',
    agent_id: '',
    agent_key: '',
    display_name: '',
    config_json: '{}',
    metadata_json: '{}',
    created_at: '2026-07-29T10:00:00Z',
    updated_at: '2026-07-29T10:00:00Z',
    deleted_at: '',
    ...partial,
  } as PlatformResource;
}

describe('categoryForEventType', () => {
  it('runner.completion 归入 system（需求 §3.2）', () => {
    expect(categoryForEventType('runner.completion')).toBe('system');
    expect(categoryForEventType('runner_completion')).toBe('system');
  });
  it('team_run / run.* 归入 task', () => {
    expect(categoryForEventType('team_run_started')).toBe('task');
    expect(categoryForEventType('team_run_failed')).toBe('task');
  });
  it('chat/message 归入 message', () => {
    expect(categoryForEventType('chat.user_feedback')).toBe('message');
    expect(categoryForEventType('message.received')).toBe('message');
  });
  it('alert/skill/system 归入 system', () => {
    expect(categoryForEventType('alert.fired')).toBe('system');
    expect(categoryForEventType('skill.filesystem.rejected')).toBe('system');
    expect(categoryForEventType('usage.budget_alert')).toBe('system');
  });
  it('tool/agent/intent_pass 映射', () => {
    expect(categoryForEventType('tool.invoke')).toBe('tool');
    expect(categoryForEventType('agent.started')).toBe('agent');
    expect(categoryForEventType('intent_pass')).toBe('agent');
    expect(categoryForEventType('team_step_started')).toBe('tool');
  });
});

describe('severityForPersistedStatus', () => {
  it('status 映射 severity', () => {
    expect(severityForPersistedStatus('warn')).toBe('warn');
    expect(severityForPersistedStatus('warning')).toBe('warn');
    expect(severityForPersistedStatus('error')).toBe('critical');
    expect(severityForPersistedStatus('critical')).toBe('critical');
    expect(severityForPersistedStatus('ok')).toBe('success');
    expect(severityForPersistedStatus('info')).toBe('info');
    expect(severityForPersistedStatus('')).toBe('info');
  });
});

describe('severityForWsEvent', () => {
  it('failed/error 为 warn', () => {
    expect(severityForWsEvent('team_run_failed')).toBe('warn');
    expect(severityForWsEvent('team_step_finished', { failed: true })).toBe('warn');
  });
  it('finished/completed 为 success', () => {
    expect(severityForWsEvent('team_run_finished')).toBe('success');
    expect(severityForWsEvent('team_step_finished')).toBe('success');
  });
  it('其余为 info', () => {
    expect(severityForWsEvent('team_run_started')).toBe('info');
    expect(severityForWsEvent('intent_pass')).toBe('info');
  });

  // D4-5：cancelled 不含 failed/error 子串，severity 恒为 info（不得染红/橙）。
  it('team_run_cancelled 非 warn（==info）', () => {
    expect(severityForWsEvent('team_run_cancelled')).toBe('info');
    expect(severityForWsEvent('team_run_cancelled')).not.toBe('warn');
  });
});

describe('wsEventToView', () => {
  it('team_run_started 人话化标题，不再显示原始 type', () => {
    const view = wsEventToView(
      t,
      makeWsEvent({
        type: 'team_run_started',
        session_id: 'sess-1234567890',
        run: { id: 'run-1', status: 'running', created_at: '2026-07-29T10:00:00Z', updated_at: '' } as never,
      }),
      0,
    );
    expect(view.title).toBe('monitorPage.events.title.teamRunStarted');
    expect(view.title).not.toContain('team_run_started');
    expect(view.severity).toBe('info');
    expect(view.category).toBe('task');
    expect(view.sessionId).toBe('sess-1234567890');
  });

  it('team_run_failed 摘要含错误信息', () => {
    const view = wsEventToView(
      t,
      makeWsEvent({
        type: 'team_run_failed',
        run: { id: 'run-2', status: 'failed', error_message: 'LLM timeout', created_at: '', updated_at: '' } as never,
      }),
      1,
    );
    expect(view.title).toBe('monitorPage.events.title.teamRunFailed');
    expect(view.subtitle).toBe('LLM timeout');
    expect(view.severity).toBe('warn');
  });

  it('team_step_started 标题含 Agent 名', () => {
    const view = wsEventToView(
      t,
      makeWsEvent({
        type: 'team_step_started',
        step: {
          id: 'step-1',
          agent_name: '小红',
          status: 'running',
          created_at: '2026-07-29T10:00:01Z',
        } as never,
      }),
      2,
    );
    expect(view.title).toContain('小红');
    expect(view.actor).toBe('小红');
  });

  it('team_step_finished 失败时 severity=warn', () => {
    const view = wsEventToView(
      t,
      makeWsEvent({
        type: 'team_step_finished',
        step: { id: 'step-2', agent_name: '小明', status: 'failed', error_message: 'boom', created_at: '' } as never,
      }),
      3,
    );
    expect(view.severity).toBe('warn');
    expect(view.subtitle).toBe('boom');
  });

  it('id 使用 seq 而非数组长度（稳定）', () => {
    const a = wsEventToView(t, makeWsEvent({ type: 'team_run_started', run: { id: 'r' } as never }), 7);
    expect(a.id).toContain('-7');
  });

  it('未知类型回退：标题为 type，无占位废文案', () => {
    const view = wsEventToView(t, makeWsEvent({ type: 'custom.event' }), 0);
    expect(view.title).toBe('custom.event');
    expect(view.subtitle).toBe('');
  });

  // D4-5：取消终态渲染为 cancelled 标题（不再渲染为失败），Error 为空摘要不取错误；
  // severity 保持 info（取消行不落入失败语义的 warn 分级——后续调色定级交 D9/D10）。
  it('team_run_cancelled 产出 cancelled 标题且不取 error 摘要', () => {
    const view = wsEventToView(
      t,
      makeWsEvent({
        type: 'team_run_cancelled',
        run: { id: 'run-c', status: 'cancelled', error_message: '', created_at: '', updated_at: '' } as never,
      }),
      4,
    );
    expect(view.title).toBe('monitorPage.events.title.teamRunCancelled');
    expect(view.title).not.toBe('monitorPage.events.title.teamRunFailed');
    expect(view.subtitle).toBe('');
    expect(view.severity).toBe('info');
    expect(view.category).toBe('task');
  });

  // D4-5：取消事件到达时 Runs 列表防抖刷新必须落定终态（契约性 wiring）。
  it('isRunLifecycleEventType 命中 team_run_cancelled', () => {
    expect(isRunLifecycleEventType('team_run_cancelled')).toBe(true);
  });
});

describe('persistedEventToView', () => {
  const traces: MonitorTrace[] = [];

  it('skill.filesystem.rejected：人话标题 + actor 承载 Skill 名 + 摘要用 description', () => {
    const view = persistedEventToView(
      t,
      makeRow({
        id: 'r1',
        key: 'skill.filesystem.rejected',
        name: 'e2e-tag-test',
        description: 'directory name mismatch',
        status: 'warn',
      }),
      traces,
    );
    expect(view.severity).toBe('warn');
    expect(view.title).toBe('monitorPage.events.title.skillRejected');
    expect(view.title).not.toContain('skill.filesystem');
    expect(view.actor).toBe('e2e-tag-test');
    expect(view.subtitle).toBe('directory name mismatch');
    expect(view.category).toBe('system');
  });

  it('alert.fired：人话标题，规则名进 actor', () => {
    const view = persistedEventToView(
      t,
      makeRow({ key: 'alert.fired', name: '错误率超阈', status: 'warn', description: 'error_rate 0.12 > 0.1' }),
      traces,
    );
    expect(view.title).toBe('monitorPage.events.title.alertFired');
    expect(view.actor).toBe('错误率超阈');
    expect(view.subtitle).toBe('error_rate 0.12 > 0.1');
    expect(view.severity).toBe('warn');
  });

  it('alert.recovered：status=recovered 归 success', () => {
    const view = persistedEventToView(t, makeRow({ key: 'alert.recovered', name: 'r', status: 'recovered' }), traces);
    expect(view.title).toBe('monitorPage.events.title.alertRecovered');
    expect(view.severity).toBe('success');
  });

  it('usage.budget_alert / chat.user_feedback 人话标题', () => {
    const budget = persistedEventToView(t, makeRow({ key: 'usage.budget_alert', status: 'warn' }), traces);
    expect(budget.title).toBe('monitorPage.events.title.budgetAlert');
    const feedback = persistedEventToView(t, makeRow({ key: 'chat.user_feedback', status: 'info' }), traces);
    expect(feedback.title).toBe('monitorPage.events.title.userFeedback');
    expect(feedback.category).toBe('message');
  });

  it('未知类型回退行 name，无 name 兜底原始 type', () => {
    const named = persistedEventToView(t, makeRow({ key: 'custom.type', name: '人工命名' }), traces);
    expect(named.title).toBe('人工命名');
    const anon = persistedEventToView(t, makeRow({ key: 'custom.type', name: '' }), traces);
    expect(anon.title).toBe('custom.type');
  });

  it('timeAgo 相对时间已填充（i18n key 回显）', () => {
    const view = persistedEventToView(
      t,
      makeRow({ key: 'alert.fired', name: 'r', created_at: new Date(Date.now() - 5 * 60000).toISOString() }),
      traces,
    );
    expect(view.timeAgo).toContain('monitorPage.events.relTime.minutes');
  });

  it('runner.completion error：人话标题 + warn', () => {
    const view = persistedEventToView(
      t,
      makeRow({
        key: 'runner.completion',
        status: 'error',
        metadata_json: JSON.stringify({ status: 'error', session_id: 'sess-1', duration_ms: 1200 }),
      }),
      traces,
    );
    expect(view.title).toBe('monitorPage.events.title.chatFailed');
    expect(view.severity).toBe('warn');
  });

  it('无 description 时不回退 JSON.stringify', () => {
    const view = persistedEventToView(
      t,
      makeRow({ key: 'skill.filesystem.imported', name: 'xlsx', status: 'info', config_json: '{"a":1}' }),
      traces,
    );
    expect(view.subtitle).not.toContain('{');
  });
});

describe('buildMonitorEventsQuery', () => {
  it('maps valid severities to status and ignores all / unknown / prototype keys', () => {
    expect(buildMonitorEventsQuery({ type: 'all', severity: 'critical', page: 1, pageSize: 15 }).status).toBe('error');
    expect(buildMonitorEventsQuery({ type: 'all', severity: ' WARN ', page: 1, pageSize: 15 }).status).toBe('warn');
    expect(buildMonitorEventsQuery({ type: 'all', severity: 'all', page: 1, pageSize: 15 }).status).toBeUndefined();
    expect(
      buildMonitorEventsQuery({ type: 'all', severity: 'toString', page: 1, pageSize: 15 }).status,
    ).toBeUndefined();
  });

  it('passes trimmed keyword and omits blank keyword', () => {
    expect(buildMonitorEventsQuery({ type: 'all', severity: 'all', keyword: '  Runner  ', page: 1, pageSize: 15 }).keyword).toBe(
      'Runner',
    );
    expect(buildMonitorEventsQuery({ type: 'all', severity: 'all', keyword: '   ', page: 1, pageSize: 15 }).keyword).toBeUndefined();
  });
});
