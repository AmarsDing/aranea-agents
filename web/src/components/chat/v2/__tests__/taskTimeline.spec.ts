import { describe, expect, it } from 'vitest';
import type { MemberSession, PlanBoard, Step, Turn } from '../../../../features/chat/v2Types';
import { buildTaskTimeline, lastReplyText } from '../taskTimeline';

const turn = (id: string, startedAt: string, seq = 0) => ({ ID: id, StartedAt: startedAt, Seq: seq }) as Turn;
const step = (id: string, kind: string, startedAt: string, content = '') =>
  ({ ID: id, Kind: kind, StartedAt: startedAt, Seq: 0, Content: content }) as unknown as Step;

const keys = (items: ReturnType<typeof buildTaskTimeline>) => items.map((it) => it.key);

describe('buildTaskTimeline', () => {
  // 真实形态：任务 896「你帮我看看图片中的内容都什么」——第一轮 16:43:48，
  // 回复后追问 16:44:11，你回答后第二轮 16:49:29（报告 §7.3 O2）。
  it('回答追问后的新一轮排在追问卡下面', () => {
    const items = buildTaskTimeline({
      turns: [turn('turn-8', '2026-12-07T16:43:48Z', 8), turn('turn-9', '2026-12-07T16:49:29Z', 9)],
      planBoards: [],
      memberSessions: [],
      noticeSteps: [],
      clarifySteps: [step('task-896-clarify-post', 'clarify', '2026-12-07T16:44:11Z')],
      turnReplyText: (id) => (id === 'turn-8' ? '第一轮的回复' : '第二轮的回复'),
    });
    expect(keys(items)).toEqual(['turn:turn-8', 'clarify:task-896-clarify-post', 'turn:turn-9']);
    const clarify = items[1];
    expect(clarify?.kind === 'clarify' && clarify.replyContext).toBe('第一轮的回复');
  });

  it('执行前的追问在最前，每轮单独一项', () => {
    const items = buildTaskTimeline({
      turns: [turn('t1', '2026-12-08T06:51:00Z'), turn('t2', '2026-12-08T06:52:00Z')],
      planBoards: [],
      memberSessions: [],
      noticeSteps: [],
      clarifySteps: [step('task-x-clarify', 'clarify', '2026-12-08T06:50:48Z')],
      turnReplyText: () => '',
    });
    expect(keys(items)).toEqual(['clarify:task-x-clarify', 'turn:t1', 'turn:t2']);
    const clarify = items[0];
    expect(clarify?.kind === 'clarify' && clarify.replyContext).toBe('');
  });

  it('计划板、成员卡、提示按发生时间插在轮次之间', () => {
    const items = buildTaskTimeline({
      turns: [turn('plan-turn', '2026-12-08T01:00:00Z'), turn('synth-turn', '2026-12-08T01:30:00Z')],
      planBoards: [{ ID: 'pb', StartedAt: '2026-12-08T01:01:00Z', Seq: 0 } as PlanBoard],
      memberSessions: [{ ID: 'ms', StartedAt: '2026-12-08T01:05:00Z', Seq: 0 } as MemberSession],
      noticeSteps: [step('done-notice', 'notice', '2026-12-08T01:40:00Z')],
      clarifySteps: [],
      turnReplyText: () => '',
    });
    expect(keys(items)).toEqual(['turn:plan-turn', 'plan:pb', 'member:ms', 'turn:synth-turn', 'notice:done-notice']);
  });

  it('还没开始的成员卡（无开始时间）排在末尾，不顶到第一轮上面', () => {
    const items = buildTaskTimeline({
      turns: [turn('t1', '2026-12-08T05:00:00Z')],
      planBoards: [{ ID: 'pb', StartedAt: '2026-12-08T05:01:00Z', Seq: 0 } as PlanBoard],
      memberSessions: [{ ID: 'ms-queued', StartedAt: '', Seq: 0 } as MemberSession],
      noticeSteps: [],
      clarifySteps: [step('x-clarify', 'clarify', '')],
      turnReplyText: () => '',
    });
    expect(keys(items)).toEqual(['clarify:x-clarify', 'turn:t1', 'plan:pb', 'member:ms-queued']);
  });

  it('同一毫秒：执行前追问 → 轮次 → 回复后追问', () => {
    const at = '2026-12-08T02:00:00.000Z';
    const items = buildTaskTimeline({
      turns: [turn('t', at)],
      planBoards: [],
      memberSessions: [],
      noticeSteps: [],
      clarifySteps: [step('x-clarify-post', 'clarify', at), step('x-clarify', 'clarify', at)],
      turnReplyText: () => 'r',
    });
    expect(keys(items)).toEqual(['clarify:x-clarify', 'turn:t', 'clarify:x-clarify-post']);
  });

  it('输入顺序不影响结果', () => {
    const input = {
      turns: [turn('b', '2026-12-08T03:02:00Z'), turn('a', '2026-12-08T03:00:00Z')],
      planBoards: [],
      memberSessions: [],
      noticeSteps: [],
      clarifySteps: [step('c-clarify-post', 'clarify', '2026-12-08T03:01:00Z')],
      turnReplyText: () => '',
    };
    const forward = keys(buildTaskTimeline(input));
    const reversed = keys(
      buildTaskTimeline({ ...input, turns: [...input.turns].reverse(), clarifySteps: [...input.clarifySteps] }),
    );
    expect(forward).toEqual(['turn:a', 'clarify:c-clarify-post', 'turn:b']);
    expect(reversed).toEqual(forward);
  });
});

describe('lastReplyText', () => {
  it('取最后一段非空回复', () => {
    expect(lastReplyText([step('1', 'reply', '', '早的'), step('2', 'action', ''), step('3', 'reply', '', '  ')])).toBe(
      '早的',
    );
  });
});
