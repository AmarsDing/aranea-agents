import { beforeEach, describe, expect, it, vi } from 'vitest';
import { defineComponent, nextTick, reactive, ref } from 'vue';
import { mount } from '@vue/test-utils';

const loadDeliveries = vi.fn();
const routeState = reactive<{ query: Record<string, string | undefined> }>({ query: {} });

vi.mock('vue-i18n', async (importOriginal) => ({
  ...(await importOriginal<typeof import('vue-i18n')>()),
  useI18n: () => ({ t: (k: string) => k }),
}));

vi.mock('vue-router', () => ({
  useRoute: () => routeState,
}));

vi.mock('../../../stores/hooks', () => ({
  useHooksStore: () => ({
    deliveries: ref([]),
    deliveriesTotal: ref(0),
    deliveriesLoading: ref(false),
    loadDeliveries,
  }),
}));

import { useHookDeliveriesPage } from '../useHookDeliveriesPage';

function mountComposable() {
  let exposed!: ReturnType<typeof useHookDeliveriesPage>;
  const Comp = defineComponent({
    setup() {
      exposed = useHookDeliveriesPage();
      return () => null;
    },
  });
  const wrapper = mount(Comp);
  return { wrapper, exposed };
}

describe('useHookDeliveriesPage', () => {
  beforeEach(() => {
    routeState.query = {};
    loadDeliveries.mockReset();
    loadDeliveries.mockResolvedValue(undefined);
  });

  it('handles null values from Quasar clearable inputs without throwing', async () => {
    const { exposed, wrapper } = mountComposable();
    await nextTick();
    loadDeliveries.mockClear();

    // Simulate Quasar clearable setting models to null
    exposed.hookKey.value = null as unknown as string;
    exposed.status.value = null as unknown as string;
    exposed.from.value = null as unknown as string;
    exposed.to.value = null as unknown as string;

    await exposed.loadRows();
    expect(loadDeliveries).toHaveBeenCalledTimes(1);
    expect(loadDeliveries).toHaveBeenCalledWith({
      hook_key: undefined,
      status: undefined,
      from: undefined,
      to: undefined,
      page: 1,
      page_size: 20,
    });
    wrapper.unmount();
  });

  it('does not double-fetch when filtering or resetting from page > 1', async () => {
    const { exposed, wrapper } = mountComposable();
    await nextTick();

    exposed.page.value = 3;
    await nextTick();
    loadDeliveries.mockClear();

    exposed.hookKey.value = 'hk1';
    exposed.onFilterChange();
    await nextTick();
    expect(exposed.page.value).toBe(1);
    expect(loadDeliveries).toHaveBeenCalledTimes(1);

    exposed.page.value = 2;
    await nextTick();
    loadDeliveries.mockClear();

    exposed.resetFilters();
    await nextTick();
    expect(exposed.page.value).toBe(1);
    expect(loadDeliveries).toHaveBeenCalledTimes(1);
    wrapper.unmount();
  });

  it('reloads when route.query.hook_key changes in place', async () => {
    const { exposed, wrapper } = mountComposable();
    await nextTick();
    loadDeliveries.mockClear();

    routeState.query = { hook_key: 'notify.on_error' };
    await nextTick();

    expect(exposed.hookKey.value).toBe('notify.on_error');
    expect(loadDeliveries).toHaveBeenCalledTimes(1);
    expect(loadDeliveries).toHaveBeenCalledWith(expect.objectContaining({ hook_key: 'notify.on_error', page: 1 }));
    wrapper.unmount();
  });

  it('rejects from > to time range and skips API request', async () => {
    const { exposed, wrapper } = mountComposable();
    await nextTick();
    loadDeliveries.mockClear();

    exposed.from.value = '2026-12-07T12:00';
    exposed.to.value = '2026-12-07T10:00';
    await nextTick();

    expect(exposed.timeRangeInvalid.value).toBe(true);
    exposed.onFilterChange();
    await exposed.loadRows();
    expect(loadDeliveries).not.toHaveBeenCalled();

    // Once valid, resumes loading
    exposed.to.value = '2026-12-07T14:00';
    await nextTick();
    expect(exposed.timeRangeInvalid.value).toBe(false);
    await exposed.loadRows();
    expect(loadDeliveries).toHaveBeenCalledTimes(1);
    wrapper.unmount();
  });

  it('openDetail populates detailRow and pretty-prints payload_json', async () => {
    const { exposed, wrapper } = mountComposable();
    await nextTick();

    exposed.openDetail({
      id: 'd1',
      hook_key: 'notify.err',
      hook_id: 'h1',
      webhook_url: 'https://hooks.example.com/a',
      payload_json: '{"a":1,"nested":{"b":true}}',
      status: 'failed',
      attempt_count: 3,
      max_attempts: 3,
      last_error: '502 bad gateway',
      idempotency_key: 'idem-1',
      created_at: '2026-12-07T08:00:00Z',
      updated_at: '2026-12-07T08:01:00Z',
    });

    expect(exposed.detailOpen.value).toBe(true);
    expect(exposed.detailRow.value?.id).toBe('d1');
    expect(exposed.detailText.value).toBe('{\n  "a": 1,\n  "nested": {\n    "b": true\n  }\n}');
    expect(exposed.detailError.value).toBe('502 bad gateway');
    wrapper.unmount();
  });
});
