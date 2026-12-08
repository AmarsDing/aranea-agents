import { beforeEach, describe, expect, it, vi } from 'vitest';
import { defineComponent, nextTick, ref } from 'vue';
import { mount } from '@vue/test-utils';

const loadHooks = vi.fn();
const addHook = vi.fn();
const saveHook = vi.fn();
const removeHook = vi.fn();
const confirmMock = vi.fn();
const notifyMock = vi.fn();

const storeHooks = ref<unknown[]>([]);
const storeTotal = ref(0);
const storeLoading = ref(false);

vi.mock('vue-i18n', async (importOriginal) => ({
  ...(await importOriginal<typeof import('vue-i18n')>()),
  useI18n: () => ({ t: (k: string) => k }),
}));

vi.mock('quasar', () => ({
  useQuasar: () => ({ notify: notifyMock }),
}));

vi.mock('../../../composables/useAppConfirm', () => ({
  confirm: (...args: unknown[]) => confirmMock(...args),
}));

vi.mock('../../../stores/hooks', () => ({
  useHooksStore: () => ({
    hooks: storeHooks,
    total: storeTotal,
    loading: storeLoading,
    loadHooks,
    addHook,
    saveHook,
    removeHook,
  }),
}));

import { useHooksPage } from '../useHooksPage';

function mountComposable() {
  let exposed!: ReturnType<typeof useHooksPage>;
  const Comp = defineComponent({
    setup() {
      exposed = useHooksPage();
      return () => null;
    },
  });
  const wrapper = mount(Comp);
  return { wrapper, exposed };
}

describe('useHooksPage state guards', () => {
  beforeEach(() => {
    storeHooks.value = [];
    storeTotal.value = 0;
    storeLoading.value = false;
    loadHooks.mockReset().mockResolvedValue([]);
    addHook.mockReset().mockResolvedValue({ id: 'h-new' });
    saveHook.mockReset().mockResolvedValue({ id: 'h1' });
    removeHook.mockReset().mockResolvedValue(undefined);
    confirmMock.mockReset().mockResolvedValue(true);
    notifyMock.mockReset();
  });

  it('ignores stale out-of-order rejection via monotonic reqSeq', async () => {
    const { exposed, wrapper } = mountComposable();
    await nextTick();
    loadHooks.mockClear();

    let rejectFirst!: (err: Error) => void;
    loadHooks.mockImplementationOnce(
      () =>
        new Promise((_resolve, reject) => {
          rejectFirst = reject;
        }),
    );
    loadHooks.mockResolvedValueOnce([]);

    const p1 = exposed.loadRows();
    const p2 = exposed.loadRows();
    await p2;
    rejectFirst(new Error('stale error'));
    await p1;

    expect(exposed.error.value).toBe('');
    wrapper.unmount();
  });

  it('clamps page on delete without double-fetching', async () => {
    storeTotal.value = 21;
    const { exposed, wrapper } = mountComposable();
    await nextTick();
    exposed.page.value = 2;
    await nextTick();
    loadHooks.mockClear();

    removeHook.mockImplementationOnce(async () => {
      storeTotal.value = 20;
    });

    await exposed.confirmDelete({
      id: 'h21',
      key: 'k21',
      name: 'Hook 21',
      description: '',
      status: 'active',
      enabled: true,
      sort_order: 0,
      config_json: '{}',
      metadata_json: '{}',
      created_at: '',
      updated_at: '',
    });
    await nextTick();

    expect(exposed.page.value).toBe(1);
    expect(loadHooks).toHaveBeenCalledTimes(1);
    expect(loadHooks).toHaveBeenCalledWith(expect.objectContaining({ page: 1 }));
    wrapper.unmount();
  });

  it('passes optimistic=false to addHook before reloading from server', async () => {
    const { exposed, wrapper } = mountComposable();
    await nextTick();
    loadHooks.mockClear();

    exposed.openCreate();
    exposed.form.key = 'audit.log';
    exposed.form.name = 'Audit';
    exposed.formValid.value = true;

    await exposed.saveHook();
    expect(addHook).toHaveBeenCalledWith(expect.objectContaining({ key: 'audit.log' }), { optimistic: false });
    expect(loadHooks).toHaveBeenCalledTimes(1);
    wrapper.unmount();
  });
});
