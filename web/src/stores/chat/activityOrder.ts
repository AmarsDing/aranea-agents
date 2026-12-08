// 对话区实体的排序口径（2026-12-08，对话页检查报告 §7.5 第一步）
//
//   任务（一条用户消息）看创建时间；轮次、任务下的零散步骤看开始时间；
//   一轮内的步骤和团队 / 计划 / 流程实体看序号。
//
// 为什么任务和轮次不能按序号排：序号（Seq）是后端进程内计数器发的号，重启后要
// 靠恢复水位才能接着发，漏一次就从 1 重新发号（真实例子：12-07 15:50 的消息
// seq=2，被排到 12-06 两条消息之间）。任务和轮次天然跨重启，只有创建 / 开始时间
// 是服务端写入、不随重启变化的。一轮内的步骤在同一进程里连续发号，序号可信，而
// 计划步骤的开始时间会在派发时被改写（2026-08-06 看板乱序），所以这些仍以序号为主。
//
// 所有比较函数都满足全序（可传递）：旧的 compareBySeqThenTime 在「有序号 / 没序号」
// 混排时会成环，同一组数据输入顺序不同就排出不同结果。

/** 早于 2000-01-01 的时间（含 Go 零值 0001-01-01）视为无效 */
const MIN_VALID_MS = Date.UTC(2000, 0, 1);

/**
 * 解析时间；无效返回 -∞，排在最前。不能排最后：库里有创建时间为零值的空失败任务
 * （报告 §7.3 O4），排最后会被当成「最新一条」，让真正最新任务的追问卡被判为已跳过。
 */
export function orderTimeMs(raw?: string | null): number {
  if (!raw) return Number.NEGATIVE_INFINITY;
  const ms = Date.parse(raw);
  return Number.isFinite(ms) && ms >= MIN_VALID_MS ? ms : Number.NEGATIVE_INFINITY;
}

function cmpNum(a: number, b: number): number {
  if (a === b) return 0;
  return a < b ? -1 : 1;
}

function cmpId(a: string, b: string): number {
  if (a === b) return 0;
  return a < b ? -1 : 1;
}

const seqOf = (x: { Seq?: number }) => (typeof x.Seq === 'number' && x.Seq > 0 ? x.Seq : 0);

/** 任务：创建时间 → 序号（同一毫秒内分先后）→ 编号 */
export function compareTasks(
  a: { ID: string; Seq?: number; CreatedAt?: string | null },
  b: { ID: string; Seq?: number; CreatedAt?: string | null },
): number {
  return cmpNum(orderTimeMs(a.CreatedAt), orderTimeMs(b.CreatedAt)) || cmpNum(seqOf(a), seqOf(b)) || cmpId(a.ID, b.ID);
}

/** 轮次、任务下的零散步骤：开始时间（缺失时用创建时间）→ 序号 → 编号 */
export function compareByStart(
  a: { ID: string; Seq?: number; StartedAt?: string | null; CreatedAt?: string | null },
  b: { ID: string; Seq?: number; StartedAt?: string | null; CreatedAt?: string | null },
): number {
  return (
    cmpNum(orderTimeMs(a.StartedAt || a.CreatedAt), orderTimeMs(b.StartedAt || b.CreatedAt)) ||
    cmpNum(seqOf(a), seqOf(b)) ||
    cmpId(a.ID, b.ID)
  );
}

/**
 * 一轮内的步骤、计划步骤、团队 / 流程实体：有序号的在前按序号；没序号的（旧数据、
 * 直发的系统提示）排在后面，彼此按时间；最后按编号定序。
 */
export function compareBySeq(
  a: { ID: string; Seq?: number; StartedAt?: string | null; CreatedAt?: string | null },
  b: { ID: string; Seq?: number; StartedAt?: string | null; CreatedAt?: string | null },
): number {
  const sa = seqOf(a);
  const sb = seqOf(b);
  if (sa > 0 !== sb > 0) return sa > 0 ? -1 : 1;
  return (
    cmpNum(sa, sb) ||
    cmpNum(orderTimeMs(a.StartedAt || a.CreatedAt), orderTimeMs(b.StartedAt || b.CreatedAt)) ||
    cmpId(a.ID, b.ID)
  );
}
