import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { createI18n } from 'vue-i18n';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import ForceResetPasswordPage from '../ForceResetPasswordPage.vue';
import { useAuthStore } from '../../stores/auth';

const mocks = vi.hoisted(() => ({
  changeAdminPassword: vi.fn(),
  replace: vi.fn(),
  push: vi.fn(),
}));

vi.mock('../../features/admin/api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../features/admin/api')>()),
  changeAdminPassword: mocks.changeAdminPassword,
}));

vi.mock('vue-router', () => ({
  useRouter: () => ({
    replace: mocks.replace,
    push: mocks.push,
  }),
}));

const i18n = createI18n({ legacy: false, locale: 'zh-CN', missingWarn: false, fallbackWarn: false });

function mountPage() {
  return mount(ForceResetPasswordPage, {
    global: {
      plugins: [i18n],
      stubs: {
        'q-layout': { template: '<div><slot /></div>' },
        'q-page-container': { template: '<div><slot /></div>' },
        'q-page': { template: '<div><slot /></div>' },
        'q-card': { template: '<div><slot /></div>' },
        'q-card-section': { template: '<div><slot /></div>' },
        'q-card-actions': { template: '<div><slot /></div>' },
        'q-separator': true,
        'q-banner': { template: '<div role="alert"><slot /></div>' },
        'q-input': {
          props: ['modelValue', 'label'],
          emits: ['update:modelValue'],
          template:
            '<input :aria-label="label" :value="modelValue" @input="$emit(\'update:modelValue\', $event.target.value)" />',
        },
        'q-btn': {
          props: ['label'],
          emits: ['click'],
          template: '<button type="button" @click="$emit(\'click\')">{{ label }}</button>',
        },
      },
    },
  });
}

describe('ForceResetPasswordPage', () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    vi.clearAllMocks();
  });

  it('snapshots admin identity, silently logs in with new password, and navigates straight to /workbench', async () => {
    const auth = useAuthStore();
    auth.user = { id: 1, name: 'admin', email: 'admin@example.com', access: 'admin', avatar: '', forceReset: true };
    const loginSpy = vi.spyOn(auth, 'login').mockResolvedValue();
    const logoutSpy = vi.spyOn(auth, 'logout').mockResolvedValue();
    mocks.changeAdminPassword.mockResolvedValue({});

    const wrapper = mountPage();
    const inputs = wrapper.findAll('input');
    await inputs[0]!.setValue('OldPass123!');
    await inputs[1]!.setValue('NewPass456!');
    await inputs[2]!.setValue('NewPass456!');

    const submitBtn = wrapper.findAll('button')[0]!;
    await submitBtn.trigger('click');
    await flushPromises();

    expect(mocks.changeAdminPassword).toHaveBeenCalledWith('OldPass123!', 'NewPass456!');
    expect(loginSpy).toHaveBeenCalledWith('username', 'admin', 'NewPass456!', { silent: true });
    expect(logoutSpy).not.toHaveBeenCalled();
    expect(mocks.replace).toHaveBeenCalledWith('/workbench');
  });

  it('falls back silently from username to email without triggering logout when username login rejects', async () => {
    const auth = useAuthStore();
    auth.user = {
      id: 2,
      name: 'Display Name',
      email: 'ops@example.com',
      access: 'admin',
      avatar: '',
      forceReset: true,
    };
    const loginSpy = vi
      .spyOn(auth, 'login')
      .mockRejectedValueOnce(new Error('username mismatch'))
      .mockResolvedValueOnce();
    const logoutSpy = vi.spyOn(auth, 'logout').mockResolvedValue();
    mocks.changeAdminPassword.mockResolvedValue({});

    const wrapper = mountPage();
    const inputs = wrapper.findAll('input');
    await inputs[0]!.setValue('OldPass123!');
    await inputs[1]!.setValue('NewPass456!');
    await inputs[2]!.setValue('NewPass456!');

    await wrapper.findAll('button')[0]!.trigger('click');
    await flushPromises();

    expect(loginSpy).toHaveBeenNthCalledWith(1, 'username', 'Display Name', 'NewPass456!', { silent: true });
    expect(loginSpy).toHaveBeenNthCalledWith(2, 'email', 'ops@example.com', 'NewPass456!', { silent: true });
    expect(logoutSpy).not.toHaveBeenCalled();
    expect(mocks.replace).toHaveBeenCalledWith('/workbench');
  });

  it('falls back to logout and /login when silent relogin fails', async () => {
    const auth = useAuthStore();
    auth.user = { id: 1, name: 'admin', email: '', access: 'admin', avatar: '', forceReset: true };
    vi.spyOn(auth, 'login').mockRejectedValue(new Error('relogin blocked'));
    const logoutSpy = vi.spyOn(auth, 'logout').mockResolvedValue();
    mocks.changeAdminPassword.mockResolvedValue({});

    const wrapper = mountPage();
    const inputs = wrapper.findAll('input');
    await inputs[0]!.setValue('OldPass123!');
    await inputs[1]!.setValue('NewPass456!');
    await inputs[2]!.setValue('NewPass456!');

    await wrapper.findAll('button')[0]!.trigger('click');
    await flushPromises();

    expect(logoutSpy).toHaveBeenCalledTimes(1);
    expect(mocks.replace).toHaveBeenCalledWith('/login');
  });
});
