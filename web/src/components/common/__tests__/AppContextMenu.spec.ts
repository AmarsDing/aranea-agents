import { describe, expect, it } from 'vitest';
import { mount } from '@vue/test-utils';
import AppContextMenu from '../AppContextMenu.vue';

describe('AppContextMenu', () => {
  const stubs = {
    Teleport: true,
    'q-icon': { template: '<i />' },
  };

  it('renders menu items and emits select then close on click', async () => {
    const wrapper = mount(AppContextMenu, {
      props: {
        visible: true,
        x: 120,
        y: 80,
        title: '测试任务',
        meta: '待办',
        items: [
          { key: 'open', label: '查看详情', icon: 'visibility' },
          { key: 'delete', label: '删除', icon: 'delete_outline', danger: true, dividerBefore: true },
        ],
      },
      global: { stubs },
    });

    const buttons = wrapper.findAll('button[role="menuitem"]');
    expect(buttons).toHaveLength(2);
    expect(wrapper.find('.app-ctx-menu__title').text()).toBe('测试任务');

    await buttons[0]!.trigger('click');
    expect(wrapper.emitted('select')?.[0]).toEqual(['open']);
    expect(wrapper.emitted('close')).toHaveLength(1);
  });

  it('closes on Escape and ignores clicks on disabled items', async () => {
    const wrapper = mount(AppContextMenu, {
      props: {
        visible: true,
        x: 40,
        y: 40,
        items: [{ key: 'busy', label: '忙碌中', disabled: true }],
      },
      global: { stubs },
    });

    await wrapper.find('button[role="menuitem"]').trigger('click');
    expect(wrapper.emitted('select')).toBeUndefined();

    await wrapper.find('[role="menu"]').trigger('keydown.esc');
    expect(wrapper.emitted('close')).toHaveLength(1);
  });
});
