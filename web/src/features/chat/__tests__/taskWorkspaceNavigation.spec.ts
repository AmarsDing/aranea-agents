import { describe, expect, it, vi } from 'vitest';
import { createMemoryHistory, createRouter, type LocationQuery, type RouteRecordRaw } from 'vue-router';
import {
  chatBreakpointTarget,
  parseWorkspaceLocation,
  safeWorkspaceReturn,
  sessionNavigationQuery,
  workspaceLocationQuery,
} from '../taskWorkspaceNavigation';

const mockScreen = vi.hoisted(() => ({ lt: { sm: false } }));
vi.mock('quasar', () => ({ Screen: mockScreen }));

import { routes } from '../../../router/routes';

describe('workspace location contracts', () => {
  it('preserves first version zero and only serializes target IDs', () => {
    const target = {
      sessionId: 'S',
      taskId: 'T',
      stepId: 'step',
      panel: 'artifacts' as const,
      artifactId: 'file',
      version: 0,
    };
    expect(parseWorkspaceLocation(workspaceLocationQuery(target) as Record<string, string>)).toEqual(target);
  });
  const invalidQueries: LocationQuery[] = [
    { session: ['A', 'B'] },
    { session: 'A', step: 'step' },
    { session: 'A', version: '1' },
    { session: 'A', artifact: 'file', version: '-1' },
    { session: 'A', artifact: 'file', version: '9007199254740992' },
    { session: 'A', panel: ['chat'] },
    { session: 'A', task: '<script>' },
    { session: 'A', agent: ['a', 'b'] },
    { session: 'A', agent: 'a', team: 'b' },
  ];
  it.each(invalidQueries)('rejects malformed or ambiguous targets: %j', (query) => {
    expect(() => parseWorkspaceLocation(query)).toThrow();
  });
  it('does not carry an old task or file into a different session', () => {
    const query = { session: 'A', task: 'T', step: 'step', artifact: 'file', version: '0', panel: 'chat' };
    expect(sessionNavigationQuery(query, 'A', { agent: 'agent' })).toMatchObject(query);
    expect(sessionNavigationQuery(query, 'B', { team: 'team' })).toEqual({ session: 'B', team: 'team' });
  });
  it('does not trap narrow screens out of desktop workbench pages and returns wide screens to /workbench', () => {
    const query = { session: 'S', task: 'T', step: 'step', panel: 'chat' };
    // Narrow screens stay on responsive desktop workbench/app routes
    for (const desktopPath of [
      '/workbench',
      '/tasks',
      '/mail',
      '/schedule',
      '/knowledge',
      '/ceo/company',
      '/approvals',
      '/chat',
    ]) {
      expect(chatBreakpointTarget(desktopPath, query, true)).toBeNull();
    }
    // Root and legacy task-workspace still map cleanly for narrow mobile entry
    expect(chatBreakpointTarget('/', {}, true)).toEqual({ path: '/mobile/sessions' });
    expect(chatBreakpointTarget('/task-workspace', query, true)).toEqual({ path: '/mobile/task-workspace', query });
    // Wide screens returning from /mobile/* land on desktop /chat or /workbench
    expect(chatBreakpointTarget('/mobile/task-workspace', query, false)).toEqual({ path: '/chat', query });
    expect(chatBreakpointTarget('/mobile/chat', query, false)).toEqual({ path: '/chat', query });
    expect(chatBreakpointTarget('/mobile/sessions', {}, false)).toEqual({ path: '/workbench' });
    expect(chatBreakpointTarget('/mobile/tasks', {}, false)).toEqual({ path: '/workbench' });
    expect(chatBreakpointTarget('/mobile/me', {}, false)).toEqual({ path: '/workbench' });
    expect(chatBreakpointTarget('/task-workspace', query, false)).toBeNull();
  });
  it('allows only local chat returns and drops unrelated data', () => {
    expect(safeWorkspaceReturn('/task-workspace?session=S&artifact=file&version=0&secret=discard')).toBe(
      '/task-workspace?session=S&artifact=file&version=0',
    );
    for (const value of [
      'https://example.com',
      '//example.com',
      '/task-workspace/../admin',
      '/login',
      '/chat?session=A&session=B',
      '/chat?step=x',
    ])
      expect(safeWorkspaceReturn(value)).toBeNull();
  });
  it('allows overview returns with only task filters and server pagination', () => {
    expect(
      safeWorkspaceReturn(
        '/overview?status=waiting&keyword=release&limit=20&offset=20&sort_by=updated_at&sort_order=desc&secret=discard',
      ),
    ).toBe('/overview?status=waiting&keyword=release&limit=20&offset=20&sort_by=updated_at&sort_order=desc');
    expect(safeWorkspaceReturn('/overview?session=other&offset=-1')).toBeNull();
  });
});

const DummyView = { template: '<div />' };
function withStubbedComponents(records: readonly RouteRecordRaw[]): RouteRecordRaw[] {
  return records.map((record) => ({
    ...record,
    ...(record.component ? { component: DummyView } : {}),
    ...(record.children ? { children: withStubbedComponents(record.children) } : {}),
  })) as RouteRecordRaw[];
}

describe('real Vue Router breakpoint redirects', () => {
  it('routes / and /task-workspace?session=s1 to mobile on narrow screens and desktop on wide screens', async () => {
    const router = createRouter({
      history: createMemoryHistory(),
      routes: withStubbedComponents(routes),
    });

    // Narrow screen (Screen.lt.sm === true)
    mockScreen.lt.sm = true;
    await router.push('/');
    await router.isReady();
    expect(router.currentRoute.value.path).toBe('/mobile/sessions');

    await router.push('/task-workspace?session=s1');
    expect(router.currentRoute.value.path).toBe('/mobile/task-workspace');
    expect(router.currentRoute.value.query).toEqual({ session: 's1' });

    // Wide screen (Screen.lt.sm === false)
    mockScreen.lt.sm = false;
    await router.push('/');
    expect(router.currentRoute.value.path).toBe('/workbench');

    await router.push('/task-workspace?session=s1');
    expect(router.currentRoute.value.path).toBe('/chat');
    expect(router.currentRoute.value.query).toEqual({ session: 's1' });
  });
});
