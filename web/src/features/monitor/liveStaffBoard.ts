/**
 * 实时运转 › 在岗员工统一面板纯函数层：
 * - 将花名册（allAgents）、运行中/近期 trace、编码终端与 WS 实时状态归并到每个员工的 5 种明确状态
 *   （waiting 等待 / active 正在活动 / failed 失败 / done 完成 / idle 待工）；
 * - 按容器实际像素宽高与员工数量，精确求解三层级（lg 最大 / md 中 / sm 小）零滚动网格参数，
 *   保证员工栏绝不出现滚动条。
 */
import type { Terminal } from '../fleet/api';
import type { AgentLiveState, RosterAgent } from '../workbench/types';
import type { MonitorTraceRow } from './types';

export type StaffLiveStatus = 'waiting' | 'active' | 'failed' | 'done' | 'idle';
export type StaffTone = 'watch' | 'run' | 'alert' | 'ok' | 'off';
export type StaffDensityTier = 'lg' | 'md' | 'sm';
export type StaffDensityPreference = 'auto' | StaffDensityTier;

export type StaffAgentItem = {
  key: string;
  agentId: string;
  name: string;
  icon: string;
  deptId: string;
  deptName: string;
  positionName: string;
  status: StaffLiveStatus;
  tone: StaffTone;
  runningTraces: MonitorTraceRow[];
  recentTraces: MonitorTraceRow[];
  terminals: Terminal[];
  liveState: AgentLiveState | null;
  waitingConfirm: boolean;
  /** 最近活跃或结束的 ISO 时间戳（排序与展示用，无记录时为空串） */
  lastActivityAt: string;
};

export type StaffBoardData = {
  items: StaffAgentItem[];
  counts: Record<StaffLiveStatus, number>;
  unmatchedRunning: MonitorTraceRow[];
  unmatchedRecent: MonitorTraceRow[];
  unmatchedTerminals: Terminal[];
};

export type BoardLayoutResult = {
  tier: StaffDensityTier;
  fitsLg: boolean;
  fitsMd: boolean;
  cols: number;
  rows: number;
  cellWidth: number;
  rowHeight: number;
  gap: number;
  dotSize: number;
};

const STATUS_TONE: Record<StaffLiveStatus, StaffTone> = {
  waiting: 'watch',
  active: 'run',
  failed: 'alert',
  done: 'ok',
  idle: 'off',
};

const STATUS_PRIORITY: Record<StaffLiveStatus, number> = {
  waiting: 0,
  active: 1,
  failed: 2,
  done: 3,
  idle: 4,
};

const FAILED_TRACE_STATUS = new Set(['error', 'failed', 'timeout']);

export function staffToneOf(status: StaffLiveStatus): StaffTone {
  return STATUS_TONE[status];
}

function parseTimestamp(iso: string): number {
  if (!iso) return 0;
  const ts = Date.parse(iso);
  return Number.isFinite(ts) ? ts : 0;
}

function pickLatestIso(...candidates: Array<string | undefined>): string {
  let best = '';
  let bestTs = 0;
  for (const raw of candidates) {
    if (!raw) continue;
    const ts = parseTimestamp(raw);
    if (ts >= bestTs) {
      bestTs = ts;
      best = raw;
    }
  }
  return best;
}

export function buildStaffBoardData(input: {
  agents: readonly RosterAgent[];
  agentIdByKey: Readonly<Record<string, string>>;
  running: readonly MonitorTraceRow[];
  recent: readonly MonitorTraceRow[];
  busyTerminals: readonly Terminal[];
  liveAgents: ReadonlyMap<string, AgentLiveState>;
  waitingAgents: ReadonlySet<string>;
}): StaffBoardData {
  const keySet = new Set<string>();
  const keyById = new Map<string, string>();
  const keyByName = new Map<string, string>();

  for (const a of input.agents) {
    keySet.add(a.key);
    const id = input.agentIdByKey[a.key];
    if (id) keyById.set(id, a.key);
    if (a.name && !keyByName.has(a.name)) keyByName.set(a.name, a.key);
  }

  function resolveTraceAgentKey(r: MonitorTraceRow): string {
    if (r.agent_id) {
      const fromId = keyById.get(r.agent_id);
      if (fromId) return fromId;
      if (keySet.has(r.agent_id)) return r.agent_id;
    }
    if (r.agent_name) {
      if (keySet.has(r.agent_name)) return r.agent_name;
      const fromName = keyByName.get(r.agent_name);
      if (fromName) return fromName;
    }
    return '';
  }

  function resolveTerminalAgentKey(x: Terminal): string {
    const raw = (x.agent ?? '').trim();
    if (!raw) return '';
    if (keySet.has(raw)) return raw;
    const fromId = keyById.get(raw);
    if (fromId) return fromId;
    const fromName = keyByName.get(raw);
    if (fromName) return fromName;
    return '';
  }

  const runningByKey = new Map<string, MonitorTraceRow[]>();
  const unmatchedRunning: MonitorTraceRow[] = [];
  for (const r of input.running) {
    const k = resolveTraceAgentKey(r);
    if (!k) {
      unmatchedRunning.push(r);
      continue;
    }
    const list = runningByKey.get(k) ?? [];
    list.push(r);
    runningByKey.set(k, list);
  }

  const recentByKey = new Map<string, MonitorTraceRow[]>();
  const unmatchedRecent: MonitorTraceRow[] = [];
  for (const r of input.recent) {
    const k = resolveTraceAgentKey(r);
    if (!k) {
      unmatchedRecent.push(r);
      continue;
    }
    const list = recentByKey.get(k) ?? [];
    list.push(r);
    recentByKey.set(k, list);
  }

  const terminalsByKey = new Map<string, Terminal[]>();
  const unmatchedTerminals: Terminal[] = [];
  for (const term of input.busyTerminals) {
    const k = resolveTerminalAgentKey(term);
    if (!k) {
      unmatchedTerminals.push(term);
      continue;
    }
    const list = terminalsByKey.get(k) ?? [];
    list.push(term);
    terminalsByKey.set(k, list);
  }

  const counts: Record<StaffLiveStatus, number> = {
    waiting: 0,
    active: 0,
    failed: 0,
    done: 0,
    idle: 0,
  };

  const items: StaffAgentItem[] = input.agents.map((a) => {
    const runningTraces = runningByKey.get(a.key) ?? [];
    const recentTraces = [...(recentByKey.get(a.key) ?? [])].sort(
      (x, y) => parseTimestamp(y.updated_at || y.created_at) - parseTimestamp(x.updated_at || x.created_at),
    );
    const terminals = terminalsByKey.get(a.key) ?? [];
    const liveState = input.liveAgents.get(a.key) ?? null;
    const waitingConfirm = input.waitingAgents.has(a.key) || liveState?.statusKind === 'waiting';
    const hasNeedsInputTerminal = terminals.some((x) => x.status === 'needs_input');
    const hasBusyTerminal = terminals.some((x) => x.status === 'starting' || x.status === 'working');
    const isLiveWorking = liveState?.statusKind === 'working' || liveState?.statusKind === 'thinking';
    const isLiveError = liveState?.statusKind === 'error';
    const latestRecent = recentTraces[0] ?? null;

    let status: StaffLiveStatus = 'idle';
    if (waitingConfirm || hasNeedsInputTerminal) {
      status = 'waiting';
    } else if (runningTraces.length > 0 || isLiveWorking || hasBusyTerminal) {
      status = 'active';
    } else if (isLiveError || (latestRecent && FAILED_TRACE_STATUS.has(latestRecent.status))) {
      status = 'failed';
    } else if (latestRecent && latestRecent.status === 'ok') {
      status = 'done';
    }

    counts[status] += 1;

    const lastActivityAt = pickLatestIso(
      runningTraces[0]?.updated_at || runningTraces[0]?.created_at,
      liveState?.lastEventAt,
      latestRecent?.updated_at || latestRecent?.created_at,
    );

    return {
      key: a.key,
      agentId: input.agentIdByKey[a.key] ?? '',
      name: a.name,
      icon: a.icon,
      deptId: a.deptId,
      deptName: a.deptName,
      positionName: a.positionName,
      status,
      tone: STATUS_TONE[status],
      runningTraces,
      recentTraces,
      terminals,
      liveState,
      waitingConfirm: waitingConfirm || hasNeedsInputTerminal,
      lastActivityAt,
    };
  });

  items.sort((a, b) => {
    const pDiff = STATUS_PRIORITY[a.status] - STATUS_PRIORITY[b.status];
    if (pDiff !== 0) return pDiff;
    const tDiff = parseTimestamp(b.lastActivityAt) - parseTimestamp(a.lastActivityAt);
    if (tDiff !== 0) return tDiff;
    return a.name.localeCompare(b.name, 'zh-CN');
  });

  return {
    items,
    counts,
    unmatchedRunning,
    unmatchedRecent,
    unmatchedTerminals,
  };
}

// ——— 三层级无滚动网格布局求解 ———
// lg（最大）：32px 头像 + 名称 + 状态 + 摘要
const LG_MIN_W = 160;
const LG_MIN_H = 60;
const LG_MAX_H = 76;
const LG_GAP = 8;

// md（中）：20px 头像 + 名称 + 状态点
const MD_MIN_W = 112;
const MD_MIN_H = 36;
const MD_MAX_H = 44;
const MD_GAP = 4;

// sm（小）：纯状态点阵，按人数自动收缩离散档位，确保绝不出滚动条
const SM_STEPS: ReadonlyArray<{ cell: number; gap: number; dot: number }> = [
  { cell: 28, gap: 8, dot: 12 },
  { cell: 24, gap: 8, dot: 10 },
  { cell: 20, gap: 4, dot: 10 },
  { cell: 16, gap: 4, dot: 8 },
  { cell: 12, gap: 4, dot: 8 },
  { cell: 10, gap: 2, dot: 6 },
  { cell: 8, gap: 2, dot: 6 },
];

function capacityOf(width: number, height: number, minW: number, minH: number, gap: number) {
  const cols = Math.max(1, Math.floor((width + gap) / (minW + gap)));
  const rows = Math.max(1, Math.floor((height + gap) / (minH + gap)));
  return { cols, rows, capacity: cols * rows };
}

function fitRowHeight(height: number, count: number, cols: number, minH: number, maxH: number, gap: number): number {
  const usedRows = Math.max(1, Math.ceil(count / Math.max(1, cols)));
  const raw = Math.floor((height - gap * (usedRows - 1)) / usedRows);
  return Math.max(minH, Math.min(maxH, raw));
}

function solveSmallMatrix(width: number, height: number, count: number): BoardLayoutResult {
  const safeCount = Math.max(1, count);
  for (const step of SM_STEPS) {
    const cols = Math.max(1, Math.floor((width + step.gap) / (step.cell + step.gap)));
    const rows = Math.max(1, Math.floor((height + step.gap) / (step.cell + step.gap)));
    if (cols * rows >= safeCount) {
      return {
        tier: 'sm',
        fitsLg: false,
        fitsMd: false,
        cols,
        rows,
        cellWidth: step.cell,
        rowHeight: step.cell,
        gap: step.gap,
        dotSize: step.dot,
      };
    }
  }
  // 极端人数（数千级）兜底：按容器面积反算最小格尺寸，保证仍不溢出
  const gap = 2;
  const approxCell = Math.max(6, Math.floor(Math.sqrt((width * height) / safeCount)) - gap);
  let cell = approxCell;
  let cols = Math.max(1, Math.floor((width + gap) / (cell + gap)));
  let rows = Math.max(1, Math.floor((height + gap) / (cell + gap)));
  while (cols * rows < safeCount && cell > 4) {
    cell -= 1;
    cols = Math.max(1, Math.floor((width + gap) / (cell + gap)));
    rows = Math.max(1, Math.floor((height + gap) / (cell + gap)));
  }
  return {
    tier: 'sm',
    fitsLg: false,
    fitsMd: false,
    cols,
    rows,
    cellWidth: cell,
    rowHeight: cell,
    gap,
    dotSize: Math.max(4, cell - 2),
  };
}

export function computeBoardLayout(
  rawWidth: number,
  rawHeight: number,
  count: number,
  preference: StaffDensityPreference = 'auto',
): BoardLayoutResult {
  const width = Math.max(160, Math.floor(rawWidth));
  const height = Math.max(120, Math.floor(rawHeight));
  const safeCount = Math.max(0, count);

  const lgCap = capacityOf(width, height, LG_MIN_W, LG_MIN_H, LG_GAP);
  const mdCap = capacityOf(width, height, MD_MIN_W, MD_MIN_H, MD_GAP);

  const fitsLg = safeCount === 0 || lgCap.capacity >= safeCount;
  const fitsMd = safeCount === 0 || mdCap.capacity >= safeCount;

  let tier: StaffDensityTier;
  if (preference === 'sm') {
    tier = 'sm';
  } else if (preference === 'md') {
    tier = fitsMd ? 'md' : 'sm';
  } else if (preference === 'lg') {
    tier = fitsLg ? 'lg' : fitsMd ? 'md' : 'sm';
  } else {
    tier = fitsLg ? 'lg' : fitsMd ? 'md' : 'sm';
  }

  if (tier === 'lg') {
    const rowHeight = safeCount ? fitRowHeight(height, safeCount, lgCap.cols, LG_MIN_H, LG_MAX_H, LG_GAP) : LG_MAX_H;
    return {
      tier: 'lg',
      fitsLg,
      fitsMd,
      cols: lgCap.cols,
      rows: lgCap.rows,
      cellWidth: LG_MIN_W,
      rowHeight,
      gap: LG_GAP,
      dotSize: 8,
    };
  }

  if (tier === 'md') {
    const rowHeight = safeCount ? fitRowHeight(height, safeCount, mdCap.cols, MD_MIN_H, MD_MAX_H, MD_GAP) : MD_MAX_H;
    return {
      tier: 'md',
      fitsLg,
      fitsMd,
      cols: mdCap.cols,
      rows: mdCap.rows,
      cellWidth: MD_MIN_W,
      rowHeight,
      gap: MD_GAP,
      dotSize: 8,
    };
  }

  const sm = solveSmallMatrix(width, height, safeCount);
  return {
    ...sm,
    fitsLg,
    fitsMd,
  };
}
