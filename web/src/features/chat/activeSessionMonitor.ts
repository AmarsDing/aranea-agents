export type MonitoredSessionState = 'running' | 'awaiting_approval' | 'subagent' | 'idle' | 'done' | 'failed';

export interface MonitoredSessionItem {
  id: string;
  title: string;
  state: MonitoredSessionState;
  agentLabel?: string;
  checkpointNote?: string;
  updatedAt: number;
}

export interface ActiveMonitorGroup {
  visible: boolean;
  awaitingApprovalCount: number;
  runningCount: number;
  items: MonitoredSessionItem[];
}

function safeTimestamp(ts: number): number {
  return Number.isFinite(ts) ? ts : 0;
}

/**
 * Projects sidebar sessions into a compact "In Progress" monitor group pinned at
 * the top when active, auto-hiding when idle. Deduplicates by ID, guards NaN
 * timestamps, and uses deterministic ID tie-breaking.
 */
export function buildActiveSessionMonitor(sessions: readonly MonitoredSessionItem[]): ActiveMonitorGroup {
  const byId = new Map<string, MonitoredSessionItem>();
  for (const s of sessions) {
    const prev = byId.get(s.id);
    if (!prev || safeTimestamp(s.updatedAt) >= safeTimestamp(prev.updatedAt)) {
      byId.set(s.id, s);
    }
  }
  const active = Array.from(byId.values()).filter(
    (s) => s.state === 'awaiting_approval' || s.state === 'running' || s.state === 'subagent',
  );
  const priority: Record<MonitoredSessionState, number> = {
    awaiting_approval: 0,
    running: 1,
    subagent: 2,
    failed: 3,
    done: 4,
    idle: 5,
  };
  active.sort((a, b) => {
    const diff = priority[a.state] - priority[b.state];
    if (diff !== 0) return diff;
    const timeDiff = safeTimestamp(b.updatedAt) - safeTimestamp(a.updatedAt);
    if (timeDiff !== 0) return timeDiff;
    return a.id.localeCompare(b.id);
  });
  const awaitingApprovalCount = active.filter((s) => s.state === 'awaiting_approval').length;
  return {
    visible: active.length > 0,
    awaitingApprovalCount,
    runningCount: active.length - awaitingApprovalCount,
    items: active,
  };
}
