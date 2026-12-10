import { defineComponent } from 'vue';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import AssignDialog from '../components/AssignDialog.vue';
import { openAssign } from '../assign';

const pushMock = vi.hoisted(() => vi.fn());

vi.mock('vue-router', () => ({
  useRouter: () => ({ push: pushMock }),
}));

const TaskCreateDialogStub = defineComponent({
  name: 'TaskCreateDialog',
  props: ['open', 'initialPrefix', 'initialMode', 'initialTo', 'initialPrefer', 'initialFiles'],
  emits: ['created', 'close'],
  template: '<div v-if="open" class="task-create-dialog-stub" :data-mode="initialMode" :data-prefix="initialPrefix" />',
});

describe('AssignDialog', () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    window.localStorage.clear();
    pushMock.mockReset();
  });

  it('opens unified TaskCreateDialog and navigates straight to streaming chat session when dispatching to Spirit / Agent / Team', async () => {
    const wrapper = mount(AssignDialog, {
      global: {
        stubs: {
          TaskCreateDialog: TaskCreateDialogStub,
        },
      },
    });

    openAssign({ text: '帮我写一份架构评审', to: 'spirit' });
    await flushPromises();

    const dialog = wrapper.findComponent(TaskCreateDialogStub);
    expect(dialog.exists()).toBe(true);
    expect(dialog.attributes('data-mode')).toBe('ai');
    expect(dialog.attributes('data-prefix')).toBe('帮我写一份架构评审');

    dialog.vm.$emit('created', {
      task: { id: 't-1', title: '帮我写一份架构评审' },
      dispatched: true,
      link: '/chat?session=sess-spirit-42&agent=sp-1',
      recipient: { kind: 'agent', id: 'sp-1', key: '__spirit__', name: '精灵助手' },
    });
    await flushPromises();

    expect(pushMock).toHaveBeenCalledWith({
      name: 'chat',
      query: { session: 'sess-spirit-42' },
    });
    wrapper.unmount();
  });
});
