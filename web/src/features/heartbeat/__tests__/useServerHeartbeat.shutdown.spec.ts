import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

// C10（2026-12-08）：心跳通道收到 server_shutdown 后不再一律登出。
// 等后端恢复 → 校验会话：仍有效则保留登录态与草稿；只有 401 才跳登录页。

const fx = vi.hoisted(() => ({
  auth: { user: { id: 1 } as unknown, sessionChecked: true },
  replace: vi.fn(),
  notify: vi.fn(),
  dismiss: vi.fn(),
  getCurrentAdmin: vi.fn(),
  sockets: [] as Array<{
    onopen: (() => void) | null;
    onmessage: ((ev: { data: string }) => void) | null;
    onclose: (() => void) | null;
    onerror: (() => void) | null;
    readyState: number;
    send: ReturnType<typeof vi.fn>;
    close: ReturnType<typeof vi.fn>;
  }>,
}));

vi.mock('quasar', () => ({
  Notify: {
    create: (opts: unknown) => {
      fx.notify(opts);
      return fx.dismiss;
    },
  },
}));
vi.mock('../../../i18n', () => ({ i18n: { global: { t: (k: string) => k } } }));
vi.mock('../api', () => ({ buildHealthWsUrl: () => 'ws://localhost/v1/ws?session_id=health' }));
vi.mock('../../admin/api', () => ({ getCurrentAdmin: fx.getCurrentAdmin }));
vi.mock('../../../stores/auth', () => ({ useAuthStore: () => fx.auth }));
vi.mock('../../../router', () => ({
  default: { currentRoute: { value: { path: '/conversations', fullPath: '/conversations' } }, replace: fx.replace },
}));
vi.mock('../../../config/runtime', () => ({
  getBackendOrigin: () => '',
  isWsSameOriginAsPage: () => true,
  isLocalHttpOrigin: () => true,
  readAccessTokenCookie: () => '',
}));

class MockWS {
  static OPEN = 1;
  static CONNECTING = 0;
  onopen: (() => void) | null = null;
  onmessage: ((ev: { data: string }) => void) | null = null;
  onclose: (() => void) | null = null;
  onerror: (() => void) | null = null;
  readyState = 0;
  send = vi.fn();
  close = vi.fn(() => {
    this.readyState = 3;
  });
  constructor() {
    fx.sockets.push(this);
  }
}

async function startHeartbeat() {
  vi.resetModules();
  const mod = await import('../useServerHeartbeat');
  const hb = mod.useServerHeartbeat({ initialConnectTimeout: 60_000 });
  const ws = fx.sockets[fx.sockets.length - 1]!;
  ws.readyState = 1;
  ws.onopen?.();
  return { hb, ws };
}

function sendShutdown(ws: MockWS | (typeof fx.sockets)[number]) {
  ws.onmessage?.({
    data: JSON.stringify({ direction: 'server_to_client', channel: 'system', type: 'server_shutdown' }),
  });
  ws.readyState = 3;
  ws.onclose?.();
}

const flush = async () => {
  for (let i = 0; i < 10; i++) await Promise.resolve();
};

beforeEach(() => {
  fx.sockets.length = 0;
  fx.auth.user = { id: 1 };
  fx.auth.sessionChecked = true;
  fx.replace.mockClear();
  fx.notify.mockClear();
  fx.dismiss.mockClear();
  fx.getCurrentAdmin.mockReset();
  vi.stubGlobal('WebSocket', MockWS);
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok: true }));
  sessionStorage.clear();
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('useServerHeartbeat on server_shutdown (C10)', () => {
  it('keeps the user and drafts when the session is still valid after restart', async () => {
    sessionStorage.setItem('aranea.chat.drafts.v1', '{"A":{"text":"draft"}}');
    fx.getCurrentAdmin.mockResolvedValue({ id: 1, username: 'admin' });
    const { hb, ws } = await startHeartbeat();

    sendShutdown(ws);
    await flush();

    expect(fx.notify).toHaveBeenCalledWith(expect.objectContaining({ message: 'heartbeat.serverRestartingReconnect' }));
    expect(fx.getCurrentAdmin).toHaveBeenCalled();
    expect(fx.auth.user).toEqual({ id: 1 });
    expect(fx.replace).not.toHaveBeenCalled();
    expect(sessionStorage.getItem('aranea.chat.drafts.v1')).toBe('{"A":{"text":"draft"}}');
    hb.disconnect();
  });

  it('does not log out when the session check fails for a non-auth reason', async () => {
    fx.getCurrentAdmin.mockRejectedValue(Object.assign(new Error('boom'), { response: { status: 503 } }));
    const { hb, ws } = await startHeartbeat();

    sendShutdown(ws);
    await flush();

    expect(fx.auth.user).toEqual({ id: 1 });
    expect(fx.replace).not.toHaveBeenCalled();
    hb.disconnect();
  });

  it('redirects to login only when the session check returns 401', async () => {
    fx.getCurrentAdmin.mockRejectedValue(Object.assign(new Error('unauthorized'), { response: { status: 401 } }));
    const { hb, ws } = await startHeartbeat();

    sendShutdown(ws);
    await flush();

    expect(fx.auth.user).toBeNull();
    await vi.waitFor(() => expect(fx.replace).toHaveBeenCalledWith(expect.objectContaining({ path: '/login' })));
    hb.disconnect();
  });
});
