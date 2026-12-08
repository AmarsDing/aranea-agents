import { beforeEach, describe, expect, it, vi } from 'vitest';
import { effectScope } from 'vue';
import { flushPromises } from '@vue/test-utils';
import { useChatStreamManager, type StreamManagerDeps } from '../useChatStreamManager';
import { CHAT_DRAFT_KEY, CHAT_DRAFT_RESET } from '../../chatDraftPersistence';

// C10（2026-12-08）：server_shutdown 只提示「服务重启中，正在重连」，
// 不清草稿、不登出、不跳登录页；重连后走既有的 REST 对齐。

const fixtures = vi.hoisted(() => ({
  streams: [] as {
    sid: string;
    callbacks: Record<string, (...args: unknown[]) => void>;
    connected: { value: boolean };
    connect: ReturnType<typeof vi.fn>;
  }[],
  auth: { user: { id: 1, username: 'admin' } as unknown, sessionChecked: true },
  push: vi.fn(),
  replace: vi.fn(),
  notify: vi.fn(),
  showNotice: vi.fn(),
  dismissNotice: vi.fn(),
}));

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }));
vi.mock('quasar', () => ({ useQuasar: () => ({ notify: fixtures.notify }) }));
vi.mock('vue-router', () => ({ useRouter: () => ({ push: fixtures.push, replace: fixtures.replace }) }));
vi.mock('../../../../stores/auth', () => ({ useAuthStore: () => fixtures.auth }));
vi.mock('../../../heartbeat/serverRestartNotice', () => ({
  showServerRestartingNotice: fixtures.showNotice,
  dismissServerRestartingNotice: fixtures.dismissNotice,
}));
vi.mock('../../useEnvelopeStream', () => {
  const create = (sid: string, callbacks: Record<string, (...args: unknown[]) => void>) => {
    const stream = {
      sid,
      callbacks,
      connected: { value: false },
      connect: vi.fn(),
      disconnect: vi.fn(),
      cancel: vi.fn(),
      transport: { value: { send: vi.fn() } },
    };
    fixtures.streams.push(stream);
    return stream;
  };
  return { createChatStream: create, createTeamStream: create };
});

function setup() {
  const runtime = { setWsConnected: vi.fn() };
  const hydrate = vi.fn().mockResolvedValue(undefined);
  const scope = effectScope();
  const api = scope.run(() =>
    useChatStreamManager({
      runtimeStore: runtime,
      refreshRunStatus: vi.fn().mockResolvedValue(undefined),
      onReconnectHydrate: hydrate,
      visibleSessionId: () => 'A',
    } as unknown as StreamManagerDeps),
  )!;
  return {
    api,
    hydrate,
    stop: () => {
      api.disconnectAll();
      scope.stop();
    },
  };
}

beforeEach(() => {
  fixtures.streams.length = 0;
  fixtures.auth.user = { id: 1, username: 'admin' };
  fixtures.auth.sessionChecked = true;
  fixtures.push.mockClear();
  fixtures.replace.mockClear();
  fixtures.notify.mockClear();
  fixtures.showNotice.mockClear();
  fixtures.dismissNotice.mockClear();
  sessionStorage.clear();
});

describe.each(['chat', 'team'] as const)('server_shutdown on %s stream', (kind) => {
  it('keeps drafts and the logged-in user, shows a reconnect notice, and re-syncs after reconnect', async () => {
    const drafts = JSON.stringify({ A: { text: '写了一半的话', revision: 3, updatedAt: 1 } });
    sessionStorage.setItem(CHAT_DRAFT_KEY, drafts);
    const resetListener = vi.fn();
    window.addEventListener(CHAT_DRAFT_RESET, resetListener);

    const c = setup();
    if (kind === 'chat') c.api.ensureChatStream('A');
    else c.api.ensureTeamStream('A');
    const stream = fixtures.streams[0]!;

    stream.callbacks.onServerShutdown('server_shutting_down');
    // 后端随后关闭连接
    stream.callbacks.onDisconnected();

    expect(sessionStorage.getItem(CHAT_DRAFT_KEY)).toBe(drafts);
    expect(resetListener).not.toHaveBeenCalled();
    expect(fixtures.auth.user).toEqual({ id: 1, username: 'admin' });
    expect(fixtures.push).not.toHaveBeenCalled();
    expect(fixtures.replace).not.toHaveBeenCalled();
    expect(fixtures.showNotice).toHaveBeenCalledTimes(1);

    // transport 自动重连成功 → 收起提示 + REST 对齐
    stream.connected.value = true;
    stream.callbacks.onConnected();
    await flushPromises();
    expect(fixtures.dismissNotice).toHaveBeenCalled();
    expect(c.hydrate).toHaveBeenCalledWith('A');
    expect(c.api.wsReplaying.value).toBe(false);

    window.removeEventListener(CHAT_DRAFT_RESET, resetListener);
    c.stop();
  });
});
