import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { mount, type VueWrapper } from '@vue/test-utils';
import { ref } from 'vue';
import { createI18n } from 'vue-i18n';
import GlobalCommandPalette from '../GlobalCommandPalette.vue';
import { flatNavLeaves } from '../../../config/navView';
import { uiShellZh } from '../../../i18n/locales/ui-shell';
import zh from '../../../i18n/locales/zh-CN';

const mocks = vi.hoisted(() => ({ push: vi.fn(), notify: vi.fn(), loadRecipients: vi.fn(async () => undefined) }));

vi.mock('vue-router', () => ({ useRouter: () => ({ push: mocks.push }) }));
vi.mock('quasar', async (importOriginal) => ({
  ...(await importOriginal<typeof import('quasar')>()),
  useQuasar: () => ({ notify: mocks.notify }),
}));
vi.mock('../../../features/today/useDelegation', () => ({
  useRecipients: () => ({
    recipients: ref([]),
    load: mocks.loadRecipients,
  }),
}));

const i18n = createI18n({
  legacy: false,
  locale: 'zh-CN',
  missingWarn: false,
  fallbackWarn: false,
  messages: {
    'zh-CN': {
      ...zh,
      shell: uiShellZh,
    },
  },
});

const wrappers: VueWrapper[] = [];

function mountPalette(isPathVisible?: (path: string) => boolean, proMode?: boolean) {
  const wrapper = mount(GlobalCommandPalette, {
    props: {
      modelValue: true,
      ...(isPathVisible ? { isPathVisible } : {}),
      ...(proMode !== undefined ? { proMode } : {}),
    },
    global: {
      plugins: [i18n],
      stubs: {
        'q-dialog': { template: '<div><slot /></div>' },
        'q-card': { template: '<div><slot /></div>' },
        'q-input': {
          props: ['modelValue'],
          emits: ['update:modelValue'],
          template: '<input :value="modelValue" @input="$emit(\'update:modelValue\', $event.target.value)" />',
        },
        'q-separator': true,
        'q-list': { template: '<ul><slot /></ul>' },
        'q-item-label': { template: '<span><slot /></span>' },
        'q-item': {
          template: '<li class="palette-row" @click="$emit(\'click\')"><slot /></li>',
        },
        'q-item-section': { template: '<span><slot /></span>' },
        'q-icon': true,
        'router-link': { template: '<a><slot /></a>' },
      },
    },
  });
  wrappers.push(wrapper);
  return wrapper;
}

beforeEach(() => {
  window.localStorage.clear();
  vi.clearAllMocks();
});

afterEach(() => {
  wrappers.splice(0).forEach((w) => w.unmount());
});

describe('GlobalCommandPalette', () => {
  it('filters pages and derived children using isPathVisible so unauthorized routes never appear', () => {
    const allowed = new Set(['/workbench', '/chat', '/tools']);
    const wrapper = mountPalette((path) => allowed.has(path), true);
    const paths = wrapper.findAll('.app-command__path').map((el) => el.text());

    expect(paths).toContain('/workbench');
    expect(paths).toContain('/tasks'); // derived from /workbench
    expect(paths).toContain('/chat');
    expect(paths).toContain('/tools');
    expect(paths).toContain('/tools/runs'); // derived from /tools
    expect(paths).not.toContain('/settings');
    expect(paths).not.toContain('/credentials');
    expect(paths).not.toContain('/monitor/logs');
    expect(paths).not.toContain('/monitor/health'); // derived from /monitor/logs
  });

  it('does not silently truncate visible pages at 40 entries', () => {
    const wrapper = mountPalette(() => true, true);
    const paths = wrapper.findAll('.app-command__path').map((el) => el.text());
    expect(paths.length).toBe(flatNavLeaves().length);
  });

  it('respects standard mode by default and tags pro-only pages with i18n proBadge when searching', async () => {
    const wrapper = mountPalette(() => true);
    const defaultPaths = wrapper.findAll('.app-command__path').map((el) => el.text());
    expect(defaultPaths.length).toBeLessThan(flatNavLeaves().length);

    await wrapper.find('input').setValue('/tools');
    const badges = wrapper.findAll('.app-command__badge').map((el) => el.text());
    expect(badges).toContain(uiShellZh.command.proBadge);
  });

  it('ignores recent paths that are no longer visible for the current role', () => {
    window.localStorage.setItem('nav:recent', JSON.stringify(['/credentials', '/chat']));
    const wrapper = mountPalette((path) => path === '/chat');
    const rows = wrapper.findAll('.palette-row');
    expect(rows).toHaveLength(1);
    expect(rows[0].find('.app-command__badge').text()).toBe(uiShellZh.command.recent);
    expect(wrapper.text()).not.toContain('/credentials');
  });
});
