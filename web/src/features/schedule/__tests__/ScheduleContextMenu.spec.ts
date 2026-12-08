import { afterEach, describe, expect, it } from 'vitest';
import { mount } from '@vue/test-utils';
import { nextTick } from 'vue';
import { createI18n } from 'vue-i18n';
import zhCN from '../../../i18n/locales/zh-CN';
import ScheduleContextMenu, { type ScheduleContextTarget } from '../components/ScheduleContextMenu.vue';
import type { OfficeEventRow } from '../../office/types';

const i18n = createI18n({
  legacy: false,
  locale: 'zh-CN',
  messages: { 'zh-CN': zhCN },
});

function sampleEvent(overrides: Partial<OfficeEventRow> = {}): OfficeEventRow {
  return {
    id: 'ev_1',
    task_ref: '',
    task_title: '',
    title: '周例会',
    note: '',
    start_at: '2026-12-08T09:00:00.000Z',
    end_at: '2026-12-08T10:00:00.000Z',
    timezone: 'Asia/Shanghai',
    reminder_minutes: 15,
    source: 'manual',
    kind: 'plan',
    status: 'todo',
    all_day: false,
    outcome: '',
    location: '',
    url: 'https://meet.example.com/weekly',
    color: 'meeting',
    rrule: '',
    exdates: '',
    recurrence_day: '',
    series_id: '',
    ...overrides,
  };
}

function mountMenu(target: ScheduleContextTarget, mode: 'month' | 'week' | 'day' | 'agenda' = 'month') {
  return mount(ScheduleContextMenu, {
    attachTo: document.body,
    props: {
      visible: true,
      x: 120,
      y: 160,
      target,
      mode,
      todayKey: '2026-12-08',
    },
    global: {
      plugins: [i18n],
      stubs: {
        QIcon: { template: '<i />' },
      },
    },
  });
}

afterEach(() => {
  document.body.innerHTML = '';
});

describe('ScheduleContextMenu', () => {
  it('renders plan event actions and emits selected action + close', async () => {
    const ev = sampleEvent();
    const wrapper = mountMenu({ kind: 'event', event: ev });
    await nextTick();

    const menu = document.body.querySelector('.sch-ctx-menu');
    expect(menu).toBeTruthy();
    const items = Array.from(document.body.querySelectorAll<HTMLButtonElement>('[role="menuitem"]'));
    const labels = items.map((el) => el.textContent?.trim());

    expect(labels).toContain('编辑日程');
    expect(labels).toContain('开始进行');
    expect(labels).toContain('标记已完成');
    expect(labels).toContain('取消计划');
    expect(labels).toContain('顺延到明天');
    expect(labels).toContain('复制一份');
    expect(labels).toContain('复制标题');
    expect(labels).toContain('打开链接');
    expect(labels).toContain('删除');

    const doneBtn = items.find((el) => el.textContent?.trim() === '标记已完成');
    doneBtn?.click();
    await nextTick();

    expect(wrapper.emitted('close')).toHaveLength(1);
    expect(wrapper.emitted('select')?.[0]?.[0]).toBe('statusDone');
    wrapper.unmount();
  });

  it('hides status actions for work log events and hides openUrl when url is unsafe', async () => {
    const ev = sampleEvent({ kind: 'log', url: 'javascript:alert(1)' });
    const wrapper = mountMenu({ kind: 'event', event: ev });
    await nextTick();

    const labels = Array.from(document.body.querySelectorAll<HTMLButtonElement>('[role="menuitem"]')).map((el) =>
      el.textContent?.trim(),
    );
    expect(labels).not.toContain('开始进行');
    expect(labels).not.toContain('标记已完成');
    expect(labels).not.toContain('打开链接');
    expect(labels).toContain('编辑日程');
    expect(labels).toContain('删除');
    wrapper.unmount();
  });

  it('renders day cell menu actions and closes on Escape', async () => {
    const wrapper = mountMenu({ kind: 'day', day: '2026-12-10', time: '14:30' }, 'month');
    await nextTick();

    const labels = Array.from(document.body.querySelectorAll<HTMLButtonElement>('[role="menuitem"]')).map((el) =>
      el.textContent?.trim(),
    );
    expect(labels).toContain('在此新建计划');
    expect(labels).toContain('在此记录工作内容');
    expect(labels).toContain('切到日视图');
    expect(labels).toContain('切到周视图');
    expect(labels).toContain('回到今天');
    expect(labels).toContain('刷新');

    const menu = document.body.querySelector<HTMLElement>('.sch-ctx-menu');
    menu?.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    await nextTick();
    expect(wrapper.emitted('close')).toHaveLength(1);
    wrapper.unmount();
  });

  it('renders AI draft menu actions', async () => {
    const wrapper = mountMenu({
      kind: 'draft',
      day: '2026-12-08',
      draft: {
        key: 'inb_1#0',
        inboxId: 'inb_1',
        index: 0,
        total: 1,
        title: 'AI 建议评审',
        note: '自动排期',
        start_at: '2026-12-08T14:00:00.000Z',
        end_at: '2026-12-08T15:00:00.000Z',
        reminder_minutes: 15,
        reject_requires_note: true,
      },
    });
    await nextTick();

    const labels = Array.from(document.body.querySelectorAll<HTMLButtonElement>('[role="menuitem"]')).map((el) =>
      el.textContent?.trim(),
    );
    expect(labels).toEqual(['采纳建议', '不要这份建议', '查看所在日期']);
    wrapper.unmount();
  });
});
