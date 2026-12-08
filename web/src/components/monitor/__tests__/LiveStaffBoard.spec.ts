import { describe, expect, it, afterEach } from 'vitest';
import { mount } from '@vue/test-utils';
import { createI18n } from 'vue-i18n';
import LiveStaffBoard from '../LiveStaffBoard.vue';
import { uiOpsZh } from '../../../i18n/locales/ui-ops';
import type { StaffAgentItem, StaffLiveStatus } from '../../../features/monitor/liveStaffBoard';

function makeStaff(index: number, status: StaffLiveStatus = 'idle'): StaffAgentItem {
  const toneMap = {
    waiting: 'watch',
    active: 'run',
    failed: 'alert',
    done: 'ok',
    idle: 'off',
  } as const;
  return {
    key: `agent-${index}`,
    agentId: `id-${index}`,
    name: `员工-${index}`,
    icon: '',
    deptId: 'd1',
    deptName: '核心工程部',
    positionName: '研发',
    status,
    tone: toneMap[status],
    runningTraces: [],
    recentTraces: [],
    terminals: [],
    liveState: null,
    waitingConfirm: status === 'waiting',
    lastActivityAt: '',
  };
}

function mountBoard(items: StaffAgentItem[]) {
  const counts: Record<StaffLiveStatus, number> = {
    waiting: 0,
    active: 0,
    failed: 0,
    done: 0,
    idle: 0,
  };
  for (const item of items) counts[item.status] += 1;

  const i18n = createI18n({
    legacy: false,
    locale: 'zh-CN',
    messages: { 'zh-CN': { ops: uiOpsZh } },
  });

  return mount(LiveStaffBoard, {
    attachTo: document.body,
    props: {
      items,
      counts,
      loaded: true,
      nowMs: Date.now(),
    },
    global: {
      plugins: [i18n],
      stubs: {
        AgentAvatarQ: { template: '<span class="stub-avatar" />' },
        'router-link': { template: '<a><slot /></a>' },
        'q-icon': { template: '<i />' },
        'q-skeleton': { template: '<div />' },
      },
    },
  });
}

afterEach(() => {
  document.body.innerHTML = '';
});

describe('LiveStaffBoard', () => {
  it('renders lg tier by default for small counts and emits select on click', async () => {
    const items = [makeStaff(1, 'active'), makeStaff(2, 'done'), makeStaff(3, 'failed')];
    const wrapper = mountBoard(items);

    expect(wrapper.find('.live-staff__grid--lg').exists()).toBe(true);
    expect(wrapper.findAll('.live-staff-tile--lg')).toHaveLength(3);
    expect(wrapper.findAll('.stub-avatar')).toHaveLength(3);

    await wrapper.findAll('.live-staff-tile')[0]!.trigger('click');
    expect(wrapper.emitted('select')?.[0]?.[0]).toMatchObject({ key: 'agent-1', status: 'active' });
    wrapper.unmount();
  });

  it('switches to sm dot matrix for high counts and shows agent name tooltip on hover', async () => {
    const items = Array.from({ length: 140 }, (_, idx) =>
      makeStaff(idx + 1, idx === 0 ? 'waiting' : idx === 1 ? 'active' : 'idle'),
    );
    const wrapper = mountBoard(items);

    expect(wrapper.find('.live-staff__grid--sm').exists()).toBe(true);
    const tiles = wrapper.findAll('.live-staff-tile--sm');
    expect(tiles).toHaveLength(140);
    // sm tier shows status dots only (no inline name text inside tile)
    expect(tiles[0]!.text().trim()).toBe('');

    await tiles[0]!.trigger('mouseenter');
    const tooltip = document.body.querySelector('.live-staff-tooltip');
    expect(tooltip).not.toBeNull();
    expect(tooltip?.textContent).toContain('员工-1');
    expect(tooltip?.textContent).toContain('等待');
    wrapper.unmount();
  });

  it('filters visible staff by clicking status legend buttons', async () => {
    const items = [makeStaff(1, 'active'), makeStaff(2, 'done'), makeStaff(3, 'idle')];
    const wrapper = mountBoard(items);

    const activeFilterBtn = wrapper.findAll('.live-staff__filter')[0]!;
    await activeFilterBtn.trigger('click');
    expect(wrapper.findAll('.live-staff-tile')).toHaveLength(1);

    // Click again to reset
    await activeFilterBtn.trigger('click');
    expect(wrapper.findAll('.live-staff-tile')).toHaveLength(3);
    wrapper.unmount();
  });
});
