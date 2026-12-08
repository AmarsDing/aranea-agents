import { describe, expect, it, vi } from 'vitest';
import { ChatReconnectController, deliverySeqFromEventId } from '../chatReconnect';
import type { V2WsEnvelope } from '../v2Types';

const sid = 'sess-1';
const event = (seq: number): V2WsEnvelope => ({
  type: 'v2_event',
  kind: 'step.streaming',
  session_id: sid,
  event_id: `v2:${sid}:${seq}:step.streaming:step-1`,
  payload: { StepID: 'step-1', DeltaField: 'text', DeltaChunk: '', DeltaSeq: seq },
} as V2WsEnvelope);
const barrier = (newestSeq: number, overrides: Partial<import('../../../realtime/ws-transport').ReplayCompletePayload> = {}) => ({
  session_id: sid, newest_seq: newestSeq, truncated: false, cursor_found: true, snapshot_required: false, ...overrides,
});
const payloadSeq = (env: V2WsEnvelope) =>
  env.kind === 'step.streaming' && 'DeltaSeq' in env.payload ? env.payload.DeltaSeq : undefined;

describe('ChatReconnectController', () => {
  it('parses only matching durable delivery cursors', () => {
    expect(deliverySeqFromEventId('v2:sess-1:42:task.completed:t1', sid)).toBe(42);
    expect(deliverySeqFromEventId('v2:other:42:task.completed:t1', sid)).toBeUndefined();
    expect(deliverySeqFromEventId('env-42', sid)).toBeUndefined();
  });

  it('advances only after apply and rejects duplicate or decreasing events', () => {
    const applied: number[] = [];
    const advance = vi.fn();
    const controller = new ChatReconnectController(sid, (env) => applied.push(payloadSeq(env)!), advance);
    controller.start(`v2:${sid}:1:task.completed:t1`);
    controller.complete(barrier(1), controller.generation);
    controller.receive(event(2));
    controller.receive(event(2));
    controller.receive(event(1));
    expect(applied).toEqual([2]);
    expect(advance).toHaveBeenCalledTimes(1);
  });

  it('applies sparse monotonic deliverySeq without triggering reconciling and fences stale generations', () => {
    const applied: number[] = [];
    const states: string[] = [];
    const advance = vi.fn();
    const controller = new ChatReconnectController(
      sid,
      (env) => applied.push(payloadSeq(env)!),
      advance,
      (state) => states.push(state),
    );
    const stale = controller.start(`v2:${sid}:1:task.completed:t1`);
    controller.receive(event(3));
    expect(controller.complete(barrier(3), stale)).toBe(false);
    expect(controller.state).toBe('ready');

    controller.receive(event(5));
    controller.receive(event(5)); // duplicate
    controller.receive(event(4)); // older than lastSeq
    controller.receive(event(10));
    expect(controller.state).toBe('ready');
    expect(applied).toEqual([3, 5, 10]);
    expect(advance).toHaveBeenCalledTimes(3);
    expect(states).not.toContain('reconciling');

    // Fence stale reconciliation generation
    const gen2 = controller.start(`v2:${sid}:10:task.completed:t1`);
    expect(controller.complete(barrier(10, { snapshot_required: true }), gen2)).toBe(true);
    expect(controller.state).toBe('reconciling');
    const gen3 = controller.start();
    expect(controller.reconciled(gen2)).toBe(false);
    expect(controller.generation).toBe(gen3);
  });

  it('drops replay covered by snapshot and applies only newer buffered live events', () => {
    const applied: number[] = [];
    const controller = new ChatReconnectController(sid, (env) => applied.push(payloadSeq(env)!), vi.fn());
    controller.start(`v2:${sid}:1:task.completed:t1`);
    controller.receive(event(2));
    controller.receive(event(4));
    expect(controller.complete(barrier(3, { newest_event_id: `v2:${sid}:3:task.completed:t1`, snapshot_required: true }), controller.generation)).toBe(true);
    expect(controller.state).toBe('reconciling');
    controller.reconciled(controller.generation);
    expect(applied).toEqual([4]);
  });

  it('does not advance cursor when apply throws', () => {
    const advance = vi.fn();
    const controller = new ChatReconnectController(sid, () => { throw new Error('apply failed'); }, advance);
    controller.start();
    controller.complete(barrier(0), controller.generation);
    controller.receive(event(1));
    expect(controller.state).toBe('reconciling');
    expect(advance).not.toHaveBeenCalled();
  });

  it('delivers non-durable events without event_id directly without mutating cursor or sequence gating', () => {
    const applied: string[] = [];
    const advance = vi.fn();
    const controller = new ChatReconnectController(
      sid,
      (env) => applied.push(`${env.kind}:${env.event_id ?? 'live'}`),
      advance,
    );
    controller.start(`v2:${sid}:1:task.completed:t1`);
    // Ephemeral event received during replay (e.g. skill.catalog on connect)
    const liveCatalog = {
      type: 'v2_event',
      kind: 'skill.catalog',
      session_id: sid,
      payload: { skills: [] },
    } as unknown as V2WsEnvelope;
    controller.receive(liveCatalog);
    expect(controller.complete(barrier(1, { snapshot_required: true }), controller.generation)).toBe(true);
    controller.reconciled(controller.generation);
    // Live step.streaming without event_id arrives in ready state
    const liveDelta = {
      type: 'v2_event',
      kind: 'step.streaming',
      session_id: sid,
      payload: { StepID: 'step-1', DeltaField: 'text', DeltaChunk: 'hi', DeltaSeq: 1 },
    } as unknown as V2WsEnvelope;
    controller.receive(liveDelta);
    // Next durable event seq=2 still applies cleanly
    controller.receive(event(2));
    expect(applied).toEqual([
      'skill.catalog:live',
      'step.streaming:live',
      `step.streaming:v2:${sid}:2:step.streaming:step-1`,
    ]);
    expect(advance).toHaveBeenCalledTimes(1);
  });

  it('handles replay_complete snapshot_required followed by sparse durable sequences without reconcile loop', () => {
    const applied: number[] = [];
    const states: string[] = [];
    const advance = vi.fn();
    const controller = new ChatReconnectController(
      sid,
      (env) => applied.push(payloadSeq(env)!),
      advance,
      (state) => states.push(state),
    );
    // onConnected fallback with newest_seq: 0, snapshot_required: true
    controller.start();
    expect(controller.complete(barrier(0, { snapshot_required: true }), controller.generation)).toBe(true);
    expect(controller.state).toBe('reconciling');
    expect(controller.reconciled(controller.generation)).toBe(true);
    expect(controller.state).toBe('ready');

    // Sparse durable events (17 -> 20 -> 25) apply cleanly without triggering reconciling
    controller.receive(event(17));
    controller.receive(event(20));
    controller.receive(event(25));
    expect(controller.state).toBe('ready');
    expect(applied).toEqual([17, 20, 25]);
    expect(advance).toHaveBeenCalledTimes(3);
    expect(states.filter((s) => s === 'reconciling')).toHaveLength(1);
  });

  it('triggers reconciling again when buffer overflows during replaying or reconciling', () => {
    const applied: number[] = [];
    const states: string[] = [];
    const controller = new ChatReconnectController(
      sid,
      (env) => applied.push(payloadSeq(env)!),
      vi.fn(),
      (state) => states.push(state),
    );

    // Overflow during replaying -> complete() requests snapshot even if server did not
    const gen1 = controller.start();
    for (let i = 1; i <= 2049; i++) {
      controller.receive(event(i));
    }
    expect(controller.complete(barrier(2049), gen1)).toBe(true);
    expect(controller.state).toBe('reconciling');

    // Overflow again while reconciling -> reconciled() re-triggers reconciling instead of going ready
    for (let i = 2050; i <= 2050 + 2048; i++) {
      controller.receive(event(i));
    }
    expect(controller.reconciled(gen1)).toBe(true);
    expect(controller.state).toBe('reconciling');
    expect(states.filter((s) => s === 'reconciling')).toHaveLength(2);

    // Subsequent reconciliation without overflow transitions to ready
    expect(controller.reconciled(gen1)).toBe(true);
    expect(controller.state).toBe('ready');
    expect(applied).toEqual([]);
  });

  it('applies delayed outbox compensation critical events without regressing cursor', () => {
    const appliedKinds: string[] = [];
    const advance = vi.fn();
    const controller = new ChatReconnectController(
      sid,
      (env) => appliedKinds.push(`${env.kind}:${env.event_id}`),
      advance,
    );
    controller.start(`v2:${sid}:1:task.completed:t0`);
    controller.complete(barrier(1), controller.generation);

    // Live seq=5 arrives first
    controller.receive(event(5));
    expect(advance).toHaveBeenCalledTimes(1);

    // Delayed outbox sweeper compensation for missed critical event seq=4 arrives late
    const compensation = {
      type: 'v2_event',
      kind: 'task.completed',
      session_id: sid,
      event_id: `v2:${sid}:4:task.completed:t1`,
      payload: { Task: { ID: 't1', SessionID: sid, Status: 'completed' } },
    } as unknown as V2WsEnvelope;
    controller.receive(compensation);
    // Duplicate of same compensation seq=4 must still be ignored
    controller.receive(compensation);
    // Delayed streaming delta seq=3 must still be rejected
    controller.receive(event(3));

    expect(appliedKinds).toEqual([
      `step.streaming:v2:${sid}:5:step.streaming:step-1`,
      `task.completed:v2:${sid}:4:task.completed:t1`,
    ]);
    // Cursor must not regress or re-advance on out-of-order compensation
    expect(advance).toHaveBeenCalledTimes(1);
  });

  it('parses session IDs containing colons and persists newest_event_id cursor on snapshot', () => {
    const colonSid = 'tg:bot:12345';
    expect(deliverySeqFromEventId(`v2:${colonSid}:99:task.completed:t1`, colonSid)).toBe(99);
    expect(deliverySeqFromEventId(`v2:${colonSid}:99:task.completed:entity:with:colons`, colonSid)).toBe(99);
    expect(deliverySeqFromEventId('v2:sess-1:42:task.completed:entity:with:colons')).toBe(42);

    const advance = vi.fn();
    const controller = new ChatReconnectController(colonSid, vi.fn(), advance);
    const gen = controller.start(`v2:${colonSid}:10:task.completed:t0`);
    expect(
      controller.complete(
        {
          session_id: colonSid,
          newest_seq: 50,
          newest_event_id: `v2:${colonSid}:50:task.completed:t5`,
          truncated: false,
          cursor_found: false,
          snapshot_required: true,
        },
        gen,
      ),
    ).toBe(true);
    // Cursor must not be persisted before REST reconciliation succeeds.
    expect(advance).not.toHaveBeenCalled();
    expect(controller.reconciled(gen)).toBe(true);
    expect(advance).toHaveBeenCalledTimes(1);
    expect(advance.mock.calls[0][0].event_id).toBe(`v2:${colonSid}:50:task.completed:t5`);
  });

  it('preserves replayed durable system.notice frames across forced snapshot reconciliation', () => {
    const appliedKinds: string[] = [];
    const advance = vi.fn();
    const controller = new ChatReconnectController(
      sid,
      (env) => appliedKinds.push(`${env.kind}:${env.event_id}`),
      advance,
    );
    const gen = controller.start(`v2:${sid}:10:task.completed:t0`);
    const sendFailedNotice = {
      type: 'v2_event',
      kind: 'system.notice',
      session_id: sid,
      event_id: `v2:${sid}:12:system.notice:send_failed`,
      payload: { NoticeType: 'send_failed', Message: 'boom', Meta: { request_id: 'pending-user-1' } },
    } as unknown as V2WsEnvelope;
    controller.receive(sendFailedNotice);
    controller.receive(event(13));
    expect(
      controller.complete(
        barrier(12, { newest_event_id: `v2:${sid}:12:system.notice:send_failed`, snapshot_required: true }),
        gen,
      ),
    ).toBe(true);
    expect(appliedKinds).toEqual([]);
    expect(advance).not.toHaveBeenCalled();
    expect(controller.reconciled(gen)).toBe(true);
    expect(appliedKinds).toEqual([
      `system.notice:v2:${sid}:12:system.notice:send_failed`,
      `step.streaming:v2:${sid}:13:step.streaming:step-1`,
    ]);
    expect(advance).toHaveBeenCalledTimes(2);
  });
});
