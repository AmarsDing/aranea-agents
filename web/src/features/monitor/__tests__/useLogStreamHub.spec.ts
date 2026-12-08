import { beforeEach, describe, expect, it, vi } from 'vitest';
import { ref } from 'vue';
import type { UseMonitorStreamOptions } from '../../../realtime/useMonitorStream';
import { createMonitorStream } from '../../../realtime/useMonitorStream';
import { createMonitorLogHub } from '../useLogStreamHub';

vi.mock('../../../realtime/useMonitorStream', () => ({
  createMonitorStream: vi.fn(),
}));

describe('createMonitorLogHub process log gating', () => {
  let captured: UseMonitorStreamOptions;
  let enableLogSpy: ReturnType<typeof vi.fn>;
  let connectSpy: ReturnType<typeof vi.fn>;
  let disconnectSpy: ReturnType<typeof vi.fn>;

  beforeEach(() => {
    vi.clearAllMocks();
    enableLogSpy = vi.fn();
    connectSpy = vi.fn();
    disconnectSpy = vi.fn();
    vi.mocked(createMonitorStream).mockImplementation((opts) => {
      captured = opts;
      return {
        connected: ref(false),
        connect: connectSpy,
        disconnect: disconnectSpy,
        enableLog: enableLogSpy,
        subscribe: vi.fn(),
        unsubscribe: vi.fn(),
      };
    });
  });

  it('does not enable server process log stream while paused, and enables/disables on resume/pause', () => {
    const flowPaused = ref(false);
    const processPaused = ref(true);
    const hub = createMonitorLogHub({
      flowPaused,
      processPaused,
      setFlowPaused: (p) => (flowPaused.value = p),
      setProcessPaused: (p) => (processPaused.value = p),
    });

    hub.setProcessEnabled(true);
    hub.connect();
    captured.onConnected?.();

    // Even though processEnabled is true, processPaused is true -> must NOT call enableLog(true)
    expect(enableLogSpy).not.toHaveBeenCalledWith(true);

    // Resuming while connected & enabled -> calls enableLog(true)
    hub.setProcessPaused(false);
    expect(enableLogSpy).toHaveBeenCalledWith(true);

    // Pausing again -> calls enableLog(false)
    hub.setProcessPaused(true);
    expect(enableLogSpy).toHaveBeenLastCalledWith(false);
  });

  it('mergeFlowHistory deduplicates by id and keeps chronological order', () => {
    const flowPaused = ref(false);
    const processPaused = ref(true);
    const hub = createMonitorLogHub({
      flowPaused,
      processPaused,
      setFlowPaused: (p) => (flowPaused.value = p),
      setProcessPaused: (p) => (processPaused.value = p),
    });

    hub.mergeFlowHistory([
      { id: 'f2', time: '2026-12-07T02:00:00Z', level: 'INFO', message: 'second', source: 'flow', created_at: '2026-12-07T02:00:00Z' },
      { id: 'f1', time: '2026-12-07T01:00:00Z', level: 'INFO', message: 'first', source: 'flow', created_at: '2026-12-07T01:00:00Z' },
    ]);
    hub.mergeFlowHistory([
      { id: 'f1', time: '2026-12-07T01:00:00Z', level: 'INFO', message: 'first', source: 'flow', created_at: '2026-12-07T01:00:00Z' },
      { id: 'f3', time: '2026-12-07T03:00:00Z', level: 'WARN', message: 'third', source: 'flow', created_at: '2026-12-07T03:00:00Z' },
    ]);

    expect(hub.flowLines.value.map((l) => l.id)).toEqual(['f1', 'f2', 'f3']);
  });
});
