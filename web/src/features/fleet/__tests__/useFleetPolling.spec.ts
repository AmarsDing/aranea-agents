import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

// C4（2026-12-08）：运行台轮询——页面隐藏时暂停、无终端时降到 30 秒、引用计数语义不变。

const api = vi.hoisted(() => ({
  listPresets: vi.fn(),
  listProjects: vi.fn(),
  listWorkspaces: vi.fn(),
  listTerminals: vi.fn(),
  listEvents: vi.fn(),
  getUsage: vi.fn(),
  markEventsRead: vi.fn(),
  createTerminal: vi.fn(),
  errText: (e: unknown) => String(e),
}));

vi.mock('../api', () => api);
vi.mock('quasar', () => ({ Notify: { create: vi.fn() } }));
vi.mock('../../../i18n', () => ({ i18n: { global: { t: (k: string) => k } } }));

const terminal = { id: 't1', workspaceId: 'ws-1', status: 'working', agent: 'claude' };

let hidden = false;

async function loadFleet() {
  vi.resetModules();
  const mod = await import('../useFleet');
  return { fleet: mod.useFleet(), intervals: mod.FLEET_POLL_INTERVALS };
}

/** 推进时间并让每次 refresh 的 promise 落地。 */
async function advance(ms: number) {
  await vi.advanceTimersByTimeAsync(ms);
}

function setHidden(value: boolean) {
  hidden = value;
  document.dispatchEvent(new Event('visibilitychange'));
}

beforeEach(() => {
  vi.useFakeTimers();
  hidden = false;
  Object.defineProperty(document, 'hidden', { configurable: true, get: () => hidden });
  api.listPresets.mockResolvedValue([]);
  api.listProjects.mockResolvedValue([]);
  api.listWorkspaces.mockResolvedValue([]);
  api.listTerminals.mockResolvedValue([terminal]);
  api.listEvents.mockResolvedValue({ items: [], unread: 0 });
  api.getUsage.mockResolvedValue([]);
  localStorage.clear();
});

afterEach(() => {
  vi.useRealTimers();
  vi.clearAllMocks();
});

describe('useFleet polling (C4)', () => {
  it('polls terminals fast while terminals exist', async () => {
    const { fleet } = await loadFleet();
    fleet.startPolling();
    await advance(0);
    api.listTerminals.mockClear();

    await advance(10_000);
    expect(api.listTerminals).toHaveBeenCalledTimes(5);
    fleet.stopPolling();
  });

  it('pauses every timer while the page is hidden and refreshes immediately on visible', async () => {
    const { fleet } = await loadFleet();
    fleet.startPolling();
    await advance(0);

    setHidden(true);
    api.listTerminals.mockClear();
    api.listEvents.mockClear();
    api.listWorkspaces.mockClear();
    api.getUsage.mockClear();
    await advance(120_000);
    expect(api.listTerminals).not.toHaveBeenCalled();
    expect(api.listEvents).not.toHaveBeenCalled();
    expect(api.listWorkspaces).not.toHaveBeenCalled();
    expect(api.getUsage).not.toHaveBeenCalled();

    setHidden(false);
    await advance(0);
    expect(api.listTerminals).toHaveBeenCalledTimes(1);
    expect(api.listEvents).toHaveBeenCalledTimes(1);
    expect(api.listWorkspaces).toHaveBeenCalledTimes(1);

    await advance(2_000);
    expect(api.listTerminals).toHaveBeenCalledTimes(2);
    fleet.stopPolling();
  });

  it('does not start timers when polling begins on a hidden page', async () => {
    hidden = true;
    const { fleet } = await loadFleet();
    fleet.startPolling();
    await advance(0);
    api.listTerminals.mockClear();
    await advance(60_000);
    expect(api.listTerminals).not.toHaveBeenCalled();
    fleet.stopPolling();
  });

  it('backs off to 30s with no terminals and returns to fast polling once one appears', async () => {
    api.listTerminals.mockResolvedValue([]);
    const { fleet, intervals } = await loadFleet();
    fleet.startPolling();
    await advance(0);
    api.listTerminals.mockClear();
    api.listEvents.mockClear();
    api.listWorkspaces.mockClear();

    await advance(intervals.idle - 1);
    expect(api.listTerminals).not.toHaveBeenCalled();
    expect(api.listEvents).not.toHaveBeenCalled();
    expect(api.listWorkspaces).not.toHaveBeenCalled();
    await advance(1);
    expect(api.listTerminals).toHaveBeenCalledTimes(1);
    expect(api.listEvents).toHaveBeenCalledTimes(1);
    expect(api.listWorkspaces).toHaveBeenCalledTimes(1);

    // 一个终端出现（例如 30 秒那次轮询拿到了，或本页新建）→ 立刻回到 2 秒档
    api.listTerminals.mockResolvedValue([terminal]);
    await advance(intervals.idle);
    expect(fleet.state.terminals).toHaveLength(1);
    api.listTerminals.mockClear();
    await advance(intervals.terminals * 3);
    expect(api.listTerminals).toHaveBeenCalledTimes(3);
    fleet.stopPolling();
  });

  it('keeps reference-counting: timers stop only after the last user leaves', async () => {
    const { fleet } = await loadFleet();
    fleet.startPolling();
    fleet.startPolling();
    await advance(0);
    expect(api.listProjects).toHaveBeenCalledTimes(1); // 第二个使用者不重复 refreshAll

    fleet.stopPolling();
    api.listTerminals.mockClear();
    await advance(4_000);
    expect(api.listTerminals).toHaveBeenCalledTimes(2);

    fleet.stopPolling();
    api.listTerminals.mockClear();
    await advance(60_000);
    expect(api.listTerminals).not.toHaveBeenCalled();

    // 停止后可见性变化也不再触发刷新
    setHidden(true);
    setHidden(false);
    await advance(0);
    expect(api.listTerminals).not.toHaveBeenCalled();
  });
});
