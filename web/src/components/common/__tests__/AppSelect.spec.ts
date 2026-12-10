import { mount } from '@vue/test-utils';
import { createI18n } from 'vue-i18n';
import { describe, expect, it } from 'vitest';
import AppSelect, { type AppSelectOption } from '../AppSelect.vue';

const i18n = createI18n({
  legacy: false,
  locale: 'zh-CN',
  messages: {
    'zh-CN': {
      common: {
        search: '搜索…',
        noData: '暂无可选项',
      },
    },
  },
});

const QIconStub = {
  template: '<i class="q-icon-stub" :data-name="name" />',
  props: ['name', 'size'],
};

const QMenuStub = {
  template: '<div v-if="modelValue" class="q-menu-stub"><slot /></div>',
  props: ['modelValue', 'anchor', 'self', 'offset', 'fit'],
};

const sampleOptions: AppSelectOption[] = [
  { value: '大荒志文档', label: '大荒志文档', caption: 'E:\\gamework\\Docs', icon: 'folder_open' },
  { value: '工作区文档', label: '工作区文档', caption: 'E:\\teamwork\\docs', icon: 'folder_open' },
  { value: 'disabled-proj', label: '只读归档', disabled: true },
];

describe('AppSelect', () => {
  it('renders selected option label without native select element and selects option from themed menu', async () => {
    const wrapper = mount(AppSelect, {
      props: {
        modelValue: '大荒志文档',
        options: sampleOptions,
        size: 'xs',
        icon: 'folder_open',
        ariaLabel: '编码项目',
      },
      global: {
        plugins: [i18n],
        stubs: {
          'q-icon': QIconStub,
          'q-menu': QMenuStub,
        },
      },
    });

    expect(wrapper.find('select').exists()).toBe(false);
    const trigger = wrapper.get('[data-test="app-select-trigger"]');
    expect(trigger.text()).toContain('大荒志文档');
    expect(trigger.attributes('title')).toBe('大荒志文档 · E:\\gamework\\Docs');

    await trigger.trigger('keydown', { key: 'ArrowDown' });
    const opts = wrapper.findAll('[role="option"]');
    expect(opts).toHaveLength(3);
    expect(opts[1]!.text()).toContain('工作区文档');
    expect(opts[1]!.text()).toContain('E:\\teamwork\\docs');

    await opts[1]!.trigger('click');
    expect(wrapper.emitted('update:modelValue')?.[0]).toEqual(['工作区文档']);
    expect(wrapper.emitted('change')?.[0]).toEqual(['工作区文档']);
  });

  it('filters options when searchable is enabled and supports Enter selection', async () => {
    const wrapper = mount(AppSelect, {
      props: {
        modelValue: '大荒志文档',
        options: sampleOptions,
        searchable: true,
        ariaLabel: '编码项目',
      },
      global: {
        plugins: [i18n],
        stubs: {
          'q-icon': QIconStub,
          'q-menu': QMenuStub,
        },
      },
    });

    await wrapper.get('[data-test="app-select-trigger"]').trigger('keydown', { key: 'ArrowDown' });
    const searchInput = wrapper.get('.app-select-pop__search-input');
    await searchInput.setValue('teamwork');

    const visible = wrapper.findAll('[role="option"]');
    expect(visible).toHaveLength(1);
    expect(visible[0]!.text()).toContain('工作区文档');

    await searchInput.trigger('keydown', { key: 'Enter' });
    expect(wrapper.emitted('update:modelValue')?.[0]).toEqual(['工作区文档']);
  });
});
