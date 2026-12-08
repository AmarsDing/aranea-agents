// 任务卡片内容的时间线（对话页检查报告 §7.5 第二步，2026-12-08）
//
// 一个任务（一条用户消息）下面有几类内容：各轮执行、不属于任何一轮的追问卡和提示、
// 计划板、成员卡。此前 TaskCard 用固定位置拼（前置追问 → 轮次 → 计划板 → 成员卡 →
// 后续轮次 → 提示 → 后置追问），你回答追问后同一任务里追加的新一轮会排到追问卡
// 上面。这里把它们按发生时间合成一列。
import { orderTimeMs } from '../../../stores/chat/activityOrder';
import type { MemberSession, PlanBoard, Step, Turn } from '../../../features/chat/v2Types';

export type TaskTimelineItem =
  | { kind: 'turn'; key: string; turn: Turn }
  | { kind: 'plan'; key: string; planBoard: PlanBoard }
  | { kind: 'member'; key: string; memberSession: MemberSession }
  | { kind: 'notice'; key: string; step: Step }
  | { kind: 'clarify'; key: string; step: Step; replyContext: string };

export interface TaskTimelineInput {
  turns: Turn[];
  planBoards: PlanBoard[];
  memberSessions: MemberSession[];
  noticeSteps: Step[];
  clarifySteps: Step[];
  /** 某一轮里最后一段回复的正文，用作其后追问卡的建议选项来源 */
  turnReplyText: (turnId: string) => string;
}

/** 同一毫秒内的先后：执行前追问 → 轮次 → 计划板 → 成员卡 → 提示 → 回复后追问 */
const RANK = { clarifyPre: 0, turn: 1, plan: 2, member: 3, notice: 4, clarifyPost: 5 } as const;

type Entry =
  | { at: number; rank: number; seq: number; id: string; kind: 'turn'; turn: Turn }
  | { at: number; rank: number; seq: number; id: string; kind: 'plan'; planBoard: PlanBoard }
  | { at: number; rank: number; seq: number; id: string; kind: 'member'; memberSession: MemberSession }
  | { at: number; rank: number; seq: number; id: string; kind: 'notice'; step: Step }
  | { at: number; rank: number; seq: number; id: string; kind: 'clarify'; step: Step };

function compareEntries(a: Entry, b: Entry): number {
  if (a.at !== b.at) return a.at < b.at ? -1 : 1;
  if (a.rank !== b.rank) return a.rank - b.rank;
  if (a.seq !== b.seq) return a.seq - b.seq;
  if (a.id === b.id) return 0;
  return a.id < b.id ? -1 : 1;
}

/**
 * 没有有效开始时间的项（还没开始的成员会话等）排到卡片末尾，不能顶到最前；
 * 只有执行前追问在缺时间时仍放最前（orderTimeMs 的 -∞），与它本来的位置一致。
 */
function atOrEnd(raw?: string | null): number {
  const ms = orderTimeMs(raw);
  return Number.isFinite(ms) ? ms : Number.POSITIVE_INFINITY;
}

const seqOf = (x: { Seq?: number }) => (typeof x.Seq === 'number' && x.Seq > 0 ? x.Seq : 0);

/** 回复后追问的步骤 ID 以 -clarify-post 结尾（chat_clarify_postturn.go） */
const isPostTurnClarify = (step: Step) => step.ID.endsWith('-clarify-post');

export function lastReplyText(steps: Step[]): string {
  for (let i = steps.length - 1; i >= 0; i--) {
    const st = steps[i];
    if (st && st.Kind === 'reply' && st.Content?.trim()) return st.Content;
  }
  return '';
}

export function buildTaskTimeline(input: TaskTimelineInput): TaskTimelineItem[] {
  const entries: Entry[] = [
    ...input.turns.map(
      (turn): Entry => ({
        at: atOrEnd(turn.StartedAt),
        rank: RANK.turn,
        seq: seqOf(turn),
        id: turn.ID,
        kind: 'turn',
        turn,
      }),
    ),
    ...input.planBoards.map(
      (planBoard): Entry => ({
        at: atOrEnd(planBoard.StartedAt),
        rank: RANK.plan,
        seq: seqOf(planBoard),
        id: planBoard.ID,
        kind: 'plan',
        planBoard,
      }),
    ),
    ...input.memberSessions.map(
      (memberSession): Entry => ({
        at: atOrEnd(memberSession.StartedAt),
        rank: RANK.member,
        seq: seqOf(memberSession),
        id: memberSession.ID,
        kind: 'member',
        memberSession,
      }),
    ),
    ...input.noticeSteps.map(
      (step): Entry => ({
        at: atOrEnd(step.StartedAt),
        rank: RANK.notice,
        seq: seqOf(step),
        id: step.ID,
        kind: 'notice',
        step,
      }),
    ),
    ...input.clarifySteps.map(
      (step): Entry => ({
        at: isPostTurnClarify(step) ? atOrEnd(step.StartedAt) : orderTimeMs(step.StartedAt),
        rank: isPostTurnClarify(step) ? RANK.clarifyPost : RANK.clarifyPre,
        seq: seqOf(step),
        id: step.ID,
        kind: 'clarify',
        step,
      }),
    ),
  ].sort(compareEntries);

  const out: TaskTimelineItem[] = [];
  let lastReply = '';
  for (const e of entries) {
    if (e.kind === 'turn') {
      // 每轮单独一项、以轮次编号作 key：后到的成员卡 / 提示插进来时，已有轮次不会被重新挂载
      out.push({ kind: 'turn', key: `turn:${e.turn.ID}`, turn: e.turn });
      const reply = input.turnReplyText(e.turn.ID);
      if (reply) lastReply = reply;
    } else if (e.kind === 'plan') {
      out.push({ kind: 'plan', key: `plan:${e.planBoard.ID}`, planBoard: e.planBoard });
    } else if (e.kind === 'member') {
      out.push({ kind: 'member', key: `member:${e.memberSession.ID}`, memberSession: e.memberSession });
    } else if (e.kind === 'notice') {
      out.push({ kind: 'notice', key: `notice:${e.step.ID}`, step: e.step });
    } else {
      out.push({ kind: 'clarify', key: `clarify:${e.step.ID}`, step: e.step, replyContext: lastReply });
    }
  }
  return out;
}
