import { reactive } from 'vue';
import { flushPromises, mount } from '@vue/test-utils';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import FleetBoard from '../components/FleetBoard.vue';
import FleetDiffView from '../components/FleetDiffView.vue';
import type { DiffResult, Terminal } from '../api';

const fleetMocks = vi.hoisted(() => ({
  sendInput: vi.fn(),
  getDiff: vi.fn(),
  listNotes: vi.fn(),
  openPanel: vi.fn(),
  focusTerminal: vi.fn(),
  refreshTerminals: vi.fn(async () => undefined),
}));

const mockState = reactive({
  presets: [{ id: 'claude', label: 'Claude Code', available: true, approveKey: 'y\r', rejectKey: 'n\r' }],
  projects: [{ id: 'p1', name: 'aranea', path: '/repo', defaultBranch: 'main', isGit: true }],
  workspaces: [
    {
      id: 'ws-1',
      projectId: 'p1',
      name: 'feat-shell',
      branch: 'feat/shell',
      baseRef: 'main',
      path: '/repo/wt',
      kind: 'worktree',
      status: 'ready',
    },
  ],
  terminals: [] as Terminal[],
});

vi.mock('../api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../api')>()),
  sendInput: fleetMocks.sendInput,
  getDiff: fleetMocks.getDiff,
  listNotes: fleetMocks.listNotes,
}));

vi.mock('../useFleet', () => ({
  ago: () => '1m',
  useFleet: () => ({
    state: mockState,
    availableAgents: [{ id: 'claude', label: 'Claude Code' }],
    agentLabel: (id: string) => (id === 'claude' ? 'Claude Code' : id),
    focusTerminal: fleetMocks.focusTerminal,
    openPanel: fleetMocks.openPanel,
    refreshTerminals: fleetMocks.refreshTerminals,
  }),
}));

vi.mock('vue-router', () => ({
  useRoute: () => ({ query: { codingTask: 'ct-88' } }),
  useRouter: () => ({
    resolve: () => ({ href: '/fleet?ws=ws-1&view=diff' }),
  }),
}));

const globalConfig = {
  directives: {
    'close-popup': () => undefined,
  },
  mocks: {
    $t: (key: string, params?: Record<string, unknown>) =>
      params && 'n' in params ? `${key}(${String(params.n)})` : key,
  },
  stubs: {
    StatusGlyph: true,
    'q-input': true,
    'q-select': true,
    'q-toggle': true,
    'q-space': true,
    'q-icon': true,
    'q-btn-dropdown': true,
    'q-list': true,
    'q-item': true,
    'q-item-section': true,
    'q-item-label': true,
    'q-separator': true,
    'q-checkbox': {
      props: ['modelValue', 'ariaLabel'],
      emits: ['update:modelValue'],
      template:
        '<input type="checkbox" :aria-label="ariaLabel" :checked="modelValue" @change="$emit(\'update:modelValue\', !modelValue)" />',
    },
    'q-btn': {
      props: ['label', 'to'],
      emits: ['click'],
      template:
        '<button type="button" :data-to="to ? JSON.stringify(to) : \'\'" @click="$emit(\'click\')">{{ label }}</button>',
    },
  },
};

describe('FleetBoard batch approval & rejection', () => {
  beforeEach(() => {
    window.localStorage.clear();
    vi.clearAllMocks();
    mockState.terminals = [
      {
        id: 'term-1',
        workspaceId: 'ws-1',
        agent: 'claude',
        title: 'Refactor Nav',
        status: 'needs_input',
        fullAccess: false,
        pid: 101,
        startedAt: '2026-12-06T09:00:00Z',
        exitCode: 0,
        lastActivityAt: '2026-12-06T09:01:00Z',
        statusChangedAt: '2026-12-06T09:01:00Z',
        preview: 'Allow Bash(npm test)? [y/n]',
        runId: '',
        taskId: 'ct-88',
        role: 'worker',
        mode: 'manual',
      },
      {
        id: 'term-2',
        workspaceId: 'ws-1',
        agent: 'claude',
        title: 'Fix Theme',
        status: 'needs_input',
        fullAccess: false,
        pid: 102,
        startedAt: '2026-12-06T09:00:00Z',
        exitCode: 0,
        lastActivityAt: '2026-12-06T09:02:00Z',
        statusChangedAt: '2026-12-06T09:02:00Z',
        preview: 'Allow Edit(_skin-blueprint.sass)? [y/n]',
        runId: '',
        taskId: 'ct-89',
        role: 'worker',
        mode: 'manual',
      },
    ];
  });

  it('supports selecting all waiting terminals and batch approving / rejecting them', async () => {
    fleetMocks.sendInput.mockResolvedValue({});
    const wrapper = mount(FleetBoard, { global: globalConfig });

    // Select all checkbox in needs_input header
    const selectAll = wrapper.find('input[type="checkbox"]');
    await selectAll.trigger('change');

    const batchBar = wrapper.find('.fleet-board__batch');
    expect(batchBar.exists()).toBe(true);
    expect(batchBar.text()).toContain('shell.fleet.batchApprove(2)');
    expect(batchBar.text()).toContain('shell.fleet.batchReject(2)');

    // Trigger batch approve
    await batchBar.findAll('button')[0]!.trigger('click');
    await flushPromises();

    expect(fleetMocks.sendInput).toHaveBeenCalledTimes(2);
    expect(fleetMocks.sendInput).toHaveBeenCalledWith('term-2', 'y\r', false, true);
    expect(fleetMocks.sendInput).toHaveBeenCalledWith('term-1', 'y\r', false, true);
    expect(fleetMocks.refreshTerminals).toHaveBeenCalled();
  });
});

describe('FleetDiffView split view & inline shortcuts', () => {
  beforeEach(() => {
    window.localStorage.clear();
    vi.clearAllMocks();
    const sampleDiff: DiffResult = {
      baseRef: 'main',
      mergeBase: 'abcdef123456',
      additions: 2,
      deletions: 1,
      evidenceId: 'ev-1',
      files: [
        {
          path: 'src/boot/theme.ts',
          oldPath: '',
          status: 'modified',
          additions: 2,
          deletions: 1,
          binary: false,
          truncated: false,
          hunks: [
            {
              header: '@@ -18,3 +18,4 @@',
              lines: [
                { kind: 'ctx', oldNo: 18, newNo: 18, text: 'const saved = localStorage.getItem("theme");' },
                { kind: 'del', oldNo: 19, newNo: 0, text: 'Dark.set(true);' },
                {
                  kind: 'add',
                  oldNo: 0,
                  newNo: 19,
                  text: 'const prefersLight = matchMedia("(prefers-color-scheme: light)").matches;',
                },
                { kind: 'add', oldNo: 0, newNo: 20, text: 'Dark.set(!prefersLight);' },
              ],
            },
          ],
        },
      ],
    };
    fleetMocks.getDiff.mockResolvedValue(sampleDiff);
    fleetMocks.listNotes.mockResolvedValue({ items: [], progress: undefined });
  });

  it('switches between Unified and Split side-by-side diff modes and triggers SCM / review shortcuts', async () => {
    const wrapper = mount(FleetDiffView, {
      props: { workspaceId: 'ws-1', active: true },
      global: globalConfig,
    });
    await flushPromises();

    expect(wrapper.find('.fleet-diff__table--split').exists()).toBe(false);

    const modeBtns = wrapper.findAll('.fleet-diff__mode-btn');
    expect(modeBtns).toHaveLength(2);
    await modeBtns[1]!.trigger('click');

    expect(window.localStorage.getItem('fleet:diffMode')).toBe('split');
    expect(wrapper.find('.fleet-diff__table--split').exists()).toBe(true);
    const splitRows = wrapper.findAll('.fleet-diff__split-row');
    // 1 ctx row + max(1 del, 2 add) = 3 paired rows
    expect(splitRows).toHaveLength(3);

    // Trigger inline SCM shortcut
    const scmBtn = wrapper.findAll('button').find((b) => b.text() === 'shell.fleet.openScm');
    expect(scmBtn).toBeTruthy();
    await scmBtn!.trigger('click');
    expect(fleetMocks.openPanel).toHaveBeenCalledWith('scm', 'ws-1');

    // Verify inline coding review drawer route points to linked coding task
    const reviewBtn = wrapper.findAll('button').find((b) => b.text() === 'shell.fleet.openReviewDrawer');
    expect(reviewBtn?.attributes('data-to')).toContain('ct-88');
  });
});
