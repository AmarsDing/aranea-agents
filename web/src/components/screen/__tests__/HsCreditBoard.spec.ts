import { describe, expect, it, vi } from 'vitest';
import { mount } from '@vue/test-utils';
import HsCreditBoard from '../HsCreditBoard.vue';
import type { HsCreditRow } from '../hsTypes';

vi.mock('vue-i18n', () => ({
  useI18n: () => ({
    t: (k: string, named?: Record<string, unknown>) => (named ? `${k}:${JSON.stringify(named)}` : k),
  }),
}));

const global = {
  stubs: {
    'q-icon': true,
    'q-tooltip': true,
  },
};

function makeRow(partial: Partial<HsCreditRow> & { key: string; title: string }): HsCreditRow {
  return {
    sub: '',
    value: '—',
    used: null,
    tone: 'neutral',
    windows: [],
    editable: false,
    missing: false,
    spark: [],
    stale: false,
    ...partial,
  };
}

describe('HsCreditBoard', () => {
  it('groups auto and manual providers, renders budget spotlight, and suppresses phantom sparklines on missing rows', async () => {
    const rows: HsCreditRow[] = [
      makeRow({
        key: 'budget',
        title: 'Budget',
        sub: '2 budgets',
        value: '$75.00 / $100.00',
        used: 0.75,
        tone: 'warn',
      }),
      makeRow({
        key: 'deepseek',
        title: 'DeepSeek',
        sub: '20 CNY used · of 100 CNY',
        value: '¥80.0',
        used: 0.2,
        tone: 'ok',
        spark: [100, 80],
      }),
      makeRow({
        key: 'codex',
        title: 'Codex',
        sub: '0 used in 7 days · No Codex CLI session found (check ~/.codex)',
        value: '—',
        missing: true,
        spark: [0, 0],
      }),
      makeRow({
        key: 'qoder',
        title: 'Qoder',
        platform: 'qoder',
        editable: true,
        missing: true,
        value: 'Not entered',
      }),
      makeRow({
        key: 'cursor',
        title: 'Cursor',
        platform: 'cursor',
        editable: true,
        missing: false,
        stale: true,
        value: '320 credits',
        used: 0.36,
        tone: 'ok',
      }),
    ];

    const w = mount(HsCreditBoard, {
      props: { rows, loading: false, unavailable: false },
      global,
    });

    // Header summary counts 2 ready out of 4 platform rows (budget excluded from platform count)
    expect(w.find('.hs-credit__summary').text()).toContain('"ready":2,"total":4');
    // Budget spotlight card rendered separately at top
    expect(w.find('.hs-credit__budget').exists()).toBe(true);
    expect(w.find('.hs-credit__pct-pill').text()).toBe('75%');

    // Two groups: auto (2) and manual (2)
    const groups = w.findAll('.hs-credit__group');
    expect(groups).toHaveLength(2);
    expect(groups[0].find('.hs-credit__group-count').text()).toBe('1/2');
    expect(groups[1].find('.hs-credit__group-count').text()).toBe('1/2');

    // Codex is missing with [0, 0] spark: must NOT render meters/sparkline, and strips leading zero segment + parenthetical
    const cards = w.findAll('.hs-credit__card');
    expect(cards).toHaveLength(4);
    expect(cards[0].find('.hs-credit__meters').exists()).toBe(true);
    expect(cards[0].find('.hs-credit__spark').exists()).toBe(true);
    expect(cards[1].find('.hs-credit__meters').exists()).toBe(false);
    expect(cards[1].find('.hs-credit__status-pill').text()).toBe('harnessScreen.credits.unlinked');
    expect(cards[1].find('.hs-credit__sub').text()).toBe('No Codex CLI session found');

    // Unregistered manual card triggers edit when clicking register button or card
    await cards[2].find('.hs-credit__register-btn').trigger('click');
    expect(w.emitted('edit')?.[0]).toEqual(['qoder']);

    // Stale active manual card renders stale badge and edit orb button
    expect(cards[3].find('.hs-credit__tag--warn').exists()).toBe(true);
    await cards[3].find('.hs-credit__edit').trigger('click');
    expect(w.emitted('edit')?.[1]).toEqual(['cursor']);
  });
});
