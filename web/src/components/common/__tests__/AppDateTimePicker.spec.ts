import { afterEach, describe, expect, it } from 'vitest';
import { mount, type VueWrapper } from '@vue/test-utils';
import { createI18n } from 'vue-i18n';
import AppDateTimePicker from '../AppDateTimePicker.vue';

const mounted: VueWrapper[] = [];
afterEach(() => {
  for (const w of mounted.splice(0)) w.unmount();
});

const box = { template: '<div><slot /></div>' };

function setup(props: Record<string, unknown> = {}) {
  const w = mount(AppDateTimePicker, {
    props: {
      modelValue: '',
      clearable: true,
      ...props,
    },
    global: {
      plugins: [
        createI18n({
          legacy: false,
          locale: 'zh-CN',
          missingWarn: false,
          fallbackWarn: false,
          messages: { 'zh-CN': {} },
        }),
      ],
      stubs: {
        QMenu: { template: '<div class="stub-q-menu"><slot /></div>' },
        QIcon: box,
      },
    },
  });
  mounted.push(w);
  return w;
}

describe('AppDateTimePicker', () => {
  it('formats ISO local datetime value cleanly and supports inline clear', async () => {
    const w = setup({ modelValue: '2026-12-09T18:30' });
    expect(w.find('[data-test="adtp-trigger"]').text()).toContain('2026-12-09 18:30');

    const clearBtn = w.find('[data-test="adtp-inline-clear"]');
    expect(clearBtn.exists()).toBe(true);
    await clearBtn.trigger('click');
    expect(w.emitted('update:modelValue')?.[0]).toEqual(['']);
  });

  it('applies 1-click preset immediately', async () => {
    const w = setup({ modelValue: '2026-12-09T09:00' });
    await w.find('[data-preset="today18"]').trigger('click');
    const emitted = w.emitted('update:modelValue')?.[0]?.[0] as string;
    expect(emitted).toMatch(/^\d{4}-\d{2}-\d{2}T18:00$/);
  });

  it('picks hour and minute and confirms exact YYYY-MM-DDTHH:mm', async () => {
    const w = setup({ modelValue: '2026-12-09T10:00' });
    await w.find('[data-hour="14"]').trigger('click');
    await w.find('[data-min="35"]').trigger('click');
    await w.find('[data-test="adtp-confirm"]').trigger('click');
    expect(w.emitted('update:modelValue')?.[0]).toEqual(['2026-12-09T14:35']);
  });
});
