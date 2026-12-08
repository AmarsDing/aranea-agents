import { describe, expect, it } from 'vitest';
import { compareBySeq, compareByStart, compareTasks, orderTimeMs } from '../activityOrder';

// 真实数据：会话「你好」（7d3aa472…）的任务表前十条（2026-12-08 只读查询）。
// 第 8 条在后端重启后命中澄清门，从 1 重新发号拿到 seq=2——按序号排会被排到
// 12-06 的两条消息之间（报告 §7.3 O1）。
const REAL_TASKS = [
  { ID: 'pending-user-e1b6449c', Seq: 2, CreatedAt: '2026-12-06T15:13:16.162Z', msg: '你好' },
  { ID: 'pending-user-aa2d1cff', Seq: 21, CreatedAt: '2026-12-06T15:13:34.343Z', msg: '今天有什么安排' },
  { ID: 'pending-user-5261e8ad', Seq: 93, CreatedAt: '2026-12-07T13:49:36.714Z', msg: '你好' },
  { ID: 'pending-user-90b0ef4d', Seq: 129, CreatedAt: '2026-12-07T13:49:51.052Z', msg: '你是谁' },
  { ID: 'pending-user-52765431', Seq: 183, CreatedAt: '2026-12-07T13:49:58.303Z', msg: '你是哪个大模型' },
  { ID: 'pending-user-4cbb6078', Seq: 273, CreatedAt: '2026-12-07T13:50:15.924Z', msg: '你能为我干什么' },
  { ID: 'pending-user-f089522a', Seq: 418, CreatedAt: '2026-12-07T14:19:19.819Z', msg: '除了以上问题还能做什么' },
  { ID: '272e0c6c-4968-4943-a3f', Seq: 2, CreatedAt: '2026-12-07T15:50:05.901Z', msg: '帮我写一首诗歌' },
  { ID: 'pending-user-16cfb108', Seq: 896, CreatedAt: '2026-12-07T16:43:48.917Z', msg: '你帮我看看图片中的内容都什么' },
  { ID: 'pending-user-92844e70', Seq: 1534, CreatedAt: '2026-12-07T17:00:03.843Z', msg: '帮我看看这副图片' },
];

function shuffled<T>(xs: T[], seed: number): T[] {
  const out = [...xs];
  let s = seed;
  for (let i = out.length - 1; i > 0; i--) {
    s = (s * 1103515245 + 12345) % 2147483648;
    const j = s % (i + 1);
    [out[i], out[j]] = [out[j]!, out[i]!];
  }
  return out;
}

describe('compareTasks（任务按创建时间）', () => {
  it('重启后从 1 重新发号的任务按创建时间回到原位', () => {
    const msgs = [...REAL_TASKS].sort(compareTasks).map((t) => t.msg);
    expect(msgs).toEqual(REAL_TASKS.map((t) => t.msg));
    expect(msgs.indexOf('帮我写一首诗歌')).toBe(7);
  });

  it('输入顺序打乱 100 次，结果都一样', () => {
    const expected = REAL_TASKS.map((t) => t.ID);
    for (let seed = 1; seed <= 100; seed++) {
      expect(
        shuffled(REAL_TASKS, seed)
          .sort(compareTasks)
          .map((t) => t.ID),
      ).toEqual(expected);
    }
  });

  it('创建时间无效（Go 零值 / 缺失）的排在最前，彼此按编号——空失败任务不能被当成最新一条', () => {
    const rows = [
      { ID: 'b', Seq: 0, CreatedAt: '0001-01-01T00:00:00Z' },
      { ID: 'x', Seq: 5, CreatedAt: '2026-12-07T10:00:00Z' },
      { ID: 'a', Seq: 0, CreatedAt: '' },
    ];
    expect([...rows].sort(compareTasks).map((t) => t.ID)).toEqual(['a', 'b', 'x']);
  });

  it('会话里有零时间的空失败任务时，最后一条仍是真正最新的任务', () => {
    const ghost = { ID: 'ghost', Seq: 0, CreatedAt: '0001-01-01T00:00:00Z' };
    const sorted = [...REAL_TASKS, ghost].sort(compareTasks);
    expect(sorted[0]?.ID).toBe('ghost');
    expect(sorted[sorted.length - 1]?.ID).toBe('pending-user-92844e70');
  });

  it('同一毫秒创建的按序号分先后', () => {
    const at = '2026-12-07T10:00:00.000Z';
    const rows = [
      { ID: 'b', Seq: 9, CreatedAt: at },
      { ID: 'a', Seq: 3, CreatedAt: at },
    ];
    expect([...rows].sort(compareTasks).map((t) => t.ID)).toEqual(['a', 'b']);
  });
});

describe('compareByStart（轮次、任务下零散步骤按开始时间）', () => {
  it('开始时间为主，序号不参与跨时间比较', () => {
    const rows = [
      { ID: 't2', Seq: 1, StartedAt: '2026-12-07T15:51:00Z' },
      { ID: 't1', Seq: 25, StartedAt: '2026-12-07T15:50:00Z' },
    ];
    expect([...rows].sort(compareByStart).map((t) => t.ID)).toEqual(['t1', 't2']);
  });
});

describe('compareBySeq（一轮内步骤等按序号，结果稳定）', () => {
  it('有序号的在前按序号，没序号的在后按时间', () => {
    const rows = [
      { ID: 'n2', Seq: 0, StartedAt: '2026-01-01T00:00:40Z' },
      { ID: 's2', Seq: 2, StartedAt: '2026-01-01T00:00:10Z' },
      { ID: 'n1', Seq: 0, StartedAt: '2026-01-01T00:00:20Z' },
      { ID: 's1', Seq: 1, StartedAt: '2026-01-01T00:00:30Z' },
    ];
    expect([...rows].sort(compareBySeq).map((t) => t.ID)).toEqual(['s1', 's2', 'n1', 'n2']);
  });

  it('旧比较函数会成环的三项（有序号 / 没序号混排），任何输入顺序结果都一样', () => {
    const A = { ID: 'A', Seq: 1, StartedAt: '2026-01-01T00:00:30Z' };
    const B = { ID: 'B', Seq: 0, StartedAt: '2026-01-01T00:00:20Z' };
    const C = { ID: 'C', Seq: 2, StartedAt: '2026-01-01T00:00:10Z' };
    const results = new Set(
      [
        [A, B, C],
        [A, C, B],
        [B, A, C],
        [B, C, A],
        [C, A, B],
        [C, B, A],
      ].map((xs) =>
        [...xs]
          .sort(compareBySeq)
          .map((x) => x.ID)
          .join(''),
      ),
    );
    expect([...results]).toEqual(['ACB']);
  });
});

describe('orderTimeMs', () => {
  it('2000 年以前视为无效（排最前）', () => {
    expect(orderTimeMs('0001-01-01T00:00:00Z')).toBe(Number.NEGATIVE_INFINITY);
    expect(orderTimeMs(null)).toBe(Number.NEGATIVE_INFINITY);
    expect(orderTimeMs('2026-12-07T10:00:00Z')).toBe(Date.parse('2026-12-07T10:00:00Z'));
  });
});
