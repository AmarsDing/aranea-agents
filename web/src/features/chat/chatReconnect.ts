import type { V2WsEnvelope } from './v2Types';
import type { ReplayCompletePayload } from '../../realtime/ws-transport';

export type ReconnectState = 'connecting' | 'replaying' | 'reconciling' | 'ready';

export function deliverySeqFromEventId(eventId: string | undefined, sessionId?: string): number | undefined {
  const id = String(eventId ?? '').trim();
  if (!id) return undefined;
  if (sessionId) {
    const prefix = `v2:${sessionId}:`;
    if (!id.startsWith(prefix)) return undefined;
    const rest = id.slice(prefix.length);
    const match = /^(\d+):[^:]*:/.exec(rest);
    if (!match) return undefined;
    const seq = Number(match[1]);
    return Number.isSafeInteger(seq) && seq > 0 ? seq : undefined;
  }
  const match = /^v2:(.+?):(\d+):[^:]*:.*$/.exec(id);
  if (!match) return undefined;
  const seq = Number(match[2]);
  return Number.isSafeInteger(seq) && seq > 0 ? seq : undefined;
}

export class ChatReconnectController {
  state: ReconnectState = 'connecting';
  generation = 0;
  private lastSeq = 0;
  private compensationFloorSeq = 0;
  private seenSeqs = new Set<number>();
  private buffered: V2WsEnvelope[] = [];
  private snapshotNeeded = false;
  private pendingSnapshotCursor: string | null = null;
  private pendingSnapshotNotices: V2WsEnvelope[] = [];

  constructor(
    private readonly sessionId: string,
    private readonly apply: (envelope: V2WsEnvelope) => void,
    private readonly advance: (envelope: V2WsEnvelope) => void,
    private readonly onState?: (state: ReconnectState) => void,
  ) {}

  start(cursor?: string): number {
    this.generation += 1;
    this.lastSeq = deliverySeqFromEventId(cursor, this.sessionId) ?? 0;
    this.compensationFloorSeq = this.lastSeq;
    this.seenSeqs.clear();
    this.buffered = [];
    this.snapshotNeeded = false;
    this.pendingSnapshotCursor = null;
    this.pendingSnapshotNotices = [];
    this.setState('replaying');
    return this.generation;
  }

  invalidate(): void {
    this.generation += 1;
    this.buffered = [];
    this.seenSeqs.clear();
    this.pendingSnapshotCursor = null;
    this.pendingSnapshotNotices = [];
    this.setState('connecting');
  }

  receive(envelope: V2WsEnvelope): void {
    if (envelope.session_id && envelope.session_id !== this.sessionId) return;
    if (this.state === 'ready') {
      this.applyEnvelope(envelope);
      return;
    }
    if (this.state === 'replaying' || this.state === 'reconciling') {
      if (this.buffered.length >= 2048) {
        this.snapshotNeeded = true;
        return;
      }
      this.buffered.push(envelope);
    }
  }

  complete(payload: ReplayCompletePayload, generation: number): boolean {
    if (generation !== this.generation || this.state !== 'replaying') return false;
    if (payload.session_id !== this.sessionId) return false;
    if (!Number.isSafeInteger(payload.newest_seq) || Number(payload.newest_seq) < 0) return false;
    if (typeof payload.snapshot_required !== 'boolean' || typeof payload.truncated !== 'boolean' || typeof payload.cursor_found !== 'boolean') return false;
    const newestSeq = Number(payload.newest_seq);
    if (payload.snapshot_required || payload.truncated || payload.cursor_found === false || this.snapshotNeeded) {
      const prevLastSeq = this.lastSeq;
      this.lastSeq = Math.max(this.lastSeq, newestSeq);
      this.compensationFloorSeq = this.lastSeq;
      this.seenSeqs.clear();
      this.pendingSnapshotCursor = null;
      if (payload.newest_event_id) {
        const newestIdSeq = deliverySeqFromEventId(payload.newest_event_id, this.sessionId);
        if (newestIdSeq !== undefined && newestIdSeq > prevLastSeq) {
          // Defer persisting the snapshot cursor until reconciled() confirms
          // REST hydration succeeded, so a failed hydrate + page reload still
          // replays from the prior durable cursor.
          this.pendingSnapshotCursor = payload.newest_event_id;
        }
      }
      // Preserve replayed durable system.notice frames (e.g. send_failed,
      // session_status_changed, orchestration_completed, team_summary) covered
      // by the snapshot window: REST snapshots do not carry non-entity notices,
      // so dropping them here would permanently lose critical notifications.
      const noticeBySeq = new Map<number, V2WsEnvelope>();
      for (const envelope of this.buffered) {
        if (envelope.kind !== 'system.notice') continue;
        const eventId = String(envelope.event_id ?? '').trim();
        if (!eventId) continue;
        const seq = deliverySeqFromEventId(eventId, this.sessionId);
        if (seq !== undefined && seq > prevLastSeq && seq <= this.lastSeq && !noticeBySeq.has(seq)) {
          noticeBySeq.set(seq, envelope);
        }
      }
      this.pendingSnapshotNotices = Array.from(noticeBySeq.entries())
        .sort((a, b) => a[0] - b[0])
        .map(([, env]) => env);
      this.buffered = this.buffered.filter((envelope) => {
        const eventId = String(envelope.event_id ?? '').trim();
        if (!eventId) return true;
        const seq = deliverySeqFromEventId(eventId, this.sessionId);
        return seq !== undefined && seq > this.lastSeq;
      });
      this.snapshotNeeded = false;
      this.setState('reconciling');
      return true;
    }
    this.setState('ready');
    this.drain();
    return false;
  }

  reconciled(generation: number): boolean {
    if (generation !== this.generation || this.state !== 'reconciling') return false;
    if (this.snapshotNeeded) {
      this.snapshotNeeded = false;
      this.buffered = [];
      this.setState('reconciling');
      return true;
    }
    const cursorToPersist = this.pendingSnapshotCursor;
    this.pendingSnapshotCursor = null;
    if (cursorToPersist) {
      this.advance({
        type: 'v2_event',
        kind: 'system.notice',
        session_id: this.sessionId,
        event_id: cursorToPersist,
        payload: {},
      } as unknown as V2WsEnvelope);
    }
    const snapshotNotices = this.pendingSnapshotNotices;
    this.pendingSnapshotNotices = [];
    this.setState('ready');
    this.deliverSnapshotNotices(snapshotNotices);
    this.drain();
    return true;
  }

  private setState(state: ReconnectState): void {
    this.state = state;
    this.onState?.(state);
  }

  private deliverSnapshotNotices(notices: V2WsEnvelope[]): void {
    for (const notice of notices) {
      if (this.state !== 'ready') return;
      try {
        this.apply(notice);
      } catch {
        // Ignore individual notice handler failure so buffered live events still drain.
      }
    }
  }

  private drain(): void {
    const buffered = this.buffered;
    this.buffered = [];
    for (const envelope of buffered) {
      if (this.state !== 'ready') return;
      this.applyEnvelope(envelope);
    }
  }

  private applyEnvelope(envelope: V2WsEnvelope): void {
    const eventId = String(envelope.event_id ?? '').trim();
    if (!eventId) {
      // Non-durable live event (e.g. step.streaming, task.created, turn.started,
      // step.created, step.updated, system.run_status, system.heartbeat, skill.catalog):
      // forward directly without sequence-gating or mutating lastSeq.
      try {
        this.apply(envelope);
      } catch {
        // Non-durable live event errors do not invalidate durable sequence tracking.
      }
      return;
    }
    const seq = deliverySeqFromEventId(eventId, this.sessionId);
    if (seq === undefined) return;
    const isOutboxCompensation =
      seq < this.lastSeq &&
      seq > this.compensationFloorSeq &&
      !this.seenSeqs.has(seq) &&
      envelope.kind !== 'step.streaming';
    if (seq <= this.lastSeq && !isOutboxCompensation) return;
    try {
      this.apply(envelope);
    } catch {
      this.snapshotNeeded = false;
      this.setState('reconciling');
      return;
    }
    this.recordSeenSeq(seq);
    if (seq > this.lastSeq) {
      this.lastSeq = seq;
      this.advance(envelope);
    }
  }

  private recordSeenSeq(seq: number): void {
    this.seenSeqs.add(seq);
    if (this.seenSeqs.size > 4096) {
      const oldest = this.seenSeqs.values().next().value;
      if (oldest !== undefined) {
        this.seenSeqs.delete(oldest);
        if (oldest > this.compensationFloorSeq) {
          this.compensationFloorSeq = oldest;
        }
      }
    }
  }
}
