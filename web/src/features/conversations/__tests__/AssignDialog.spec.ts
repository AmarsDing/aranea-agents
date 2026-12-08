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

vi.mock('../../fleet/useFleet', () => ({
  useFleet: () => ({
    state: { presets: [], workspaces: [] },
    refreshAll: vi.fn(async () => undefined),
  }),
}));

const CcComposerStub = defineComponent({
  name: 'CcComposer',
  emits: ['sent', 'close'],
  template: '<div class="cc-composer-stub" />',
});

describe('AssignDialog', () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    window.localStorage.clear();
    pushMock.mockReset();
  });

  it('navigates straight to streaming chat session when dispatching to Spirit / Agent / Team', async () => {
    const wrapper = mount(AssignDialog, {
      global: {
        stubs: {
          'q-dialog': { props: ['modelValue'], template: '<div v-if="modelValue"><slot /></div>' },
          CcComposer: CcComposerStub,
        },
      },
    });

    openAssign({ text: '帮我写一份架构评审' });
    await flushPromises();

    const composer = wrapper.findComponent(CcComposerStub);
    expect(composer.exists()).toBe(true);
    composer.vm.$emit('sent', {
      anchorId: 'anchor-1',
      sessionId: 'sess-spirit-42',
      executor: 'agent:__spirit__',
    });
    await flushPromises();

    expect(pushMock).toHaveBeenCalledWith({
      name: 'chat',
      query: { session: 'sess-spirit-42' },
    });
    wrapper.unmount();
  });
});
