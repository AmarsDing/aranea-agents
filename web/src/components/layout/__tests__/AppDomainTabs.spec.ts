import { afterEach, describe, expect, it, vi } from 'vitest';
import { mount, type VueWrapper } from '@vue/test-utils';
import { createI18n } from 'vue-i18n';
import AppDomainTabs from '../AppDomainTabs.vue';
import AppShortcutHelpDialog from '../AppShortcutHelpDialog.vue';
import { buildNavDomains, findDomainTrail } from '../../../config/navDomains';
import { uiShellZh } from '../../../i18n/locales/ui-shell';
import zh from '../../../i18n/locales/zh-CN';

const pushMock = vi.hoisted(() => vi.fn());
vi.mock('vue-router', () => ({ useRouter: () => ({ push: pushMock }) }));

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

afterEach(() => {
  wrappers.splice(0).forEach((w) => w.unmount());
  pushMock.mockReset();
  localStorage.clear();
  vi.useRealTimers();
});

describe('AppDomainTabs Alt+1..9 shortcuts & long-press drag reorder', () => {
  it('places Projects right after Schedule by default and switches Workbench tabs with Alt+1..9', () => {
    const domains = buildNavDomains(() => true);
    const trail = findDomainTrail('/workbench', domains);
    const wrapper = mount(AppDomainTabs, {
      props: { trail },
      global: { plugins: [i18n], stubs: { 'router-link': { template: '<a><slot /></a>' }, 'q-tooltip': true } },
    });
    wrappers.push(wrapper);

    const paths = wrapper.findAll('li[data-tab-path]').map((el) => el.attributes('data-tab-path'));
    expect(paths).toEqual(['/workbench', '/tasks', '/chat', '/schedule', '/projects', '/mail', '/knowledge']);

    window.dispatchEvent(new KeyboardEvent('keydown', { key: '2', altKey: true }));
    expect(pushMock).toHaveBeenCalledWith('/tasks');

    window.dispatchEvent(new KeyboardEvent('keydown', { key: '5', altKey: true }));
    expect(pushMock).toHaveBeenCalledWith('/projects');
  });

  it('reorders primary tabs on mouse long-press drag and remembers custom order across remounts', async () => {
    vi.useFakeTimers();
    const domains = buildNavDomains(() => true);
    const trail = findDomainTrail('/workbench', domains);
    const wrapper = mount(AppDomainTabs, {
      props: { trail },
      global: { plugins: [i18n], stubs: { 'router-link': { template: '<a><slot /></a>' }, 'q-tooltip': true } },
    });
    wrappers.push(wrapper);

    // 长按「项目」（默认第 5 个，index 4），拖动到第 2 位（index 1）
    const projItem = wrapper.find('li[data-tab-path="/projects"]');
    await projItem.trigger('mousedown', { button: 0, clientX: 360, clientY: 20 });
    vi.advanceTimersByTime(220);
    await wrapper.vm.$nextTick();

    const secondItem = wrapper.findAll('li[data-tab-path]')[1];
    await secondItem.trigger('mouseenter');
    window.dispatchEvent(new MouseEvent('mouseup'));
    await wrapper.vm.$nextTick();

    const reordered = wrapper.findAll('li[data-tab-path]').map((el) => el.attributes('data-tab-path'));
    expect(reordered).toEqual(['/workbench', '/projects', '/tasks', '/chat', '/schedule', '/mail', '/knowledge']);

    // Alt+2 同步跟随拖动后的新位置切到 /projects
    window.dispatchEvent(new KeyboardEvent('keydown', { key: '2', altKey: true }));
    expect(pushMock).toHaveBeenCalledWith('/projects');

    // 卸载重新挂载，验证下次打开按记住的顺序展示
    wrapper.unmount();
    const remounted = mount(AppDomainTabs, {
      props: { trail },
      global: { plugins: [i18n], stubs: { 'router-link': { template: '<a><slot /></a>' }, 'q-tooltip': true } },
    });
    wrappers.push(remounted);
    expect(remounted.findAll('li[data-tab-path]').map((el) => el.attributes('data-tab-path'))).toEqual([
      '/workbench',
      '/projects',
      '/tasks',
      '/chat',
      '/schedule',
      '/mail',
      '/knowledge',
    ]);
  });

  it('switches visible domain items inside AI Base (Harness) with Alt+1..9', () => {
    const domains = buildNavDomains(() => true);
    const harnessDomains = domains.filter((d) => d.module === 'harness');
    const trail = findDomainTrail('/agents', domains);
    const wrapper = mount(AppDomainTabs, {
      props: { trail, harnessDomains },
      global: { plugins: [i18n], stubs: { 'router-link': { template: '<a><slot /></a>' }, 'q-tooltip': true } },
    });
    wrappers.push(wrapper);

    window.dispatchEvent(new KeyboardEvent('keydown', { key: '3', altKey: true }));
    expect(pushMock).toHaveBeenCalledWith('/team');
  });

  it('jumps between Harness domains when current domain has a single page', () => {
    const domains = buildNavDomains(() => true);
    const harnessDomains = domains.filter((d) => d.module === 'harness');
    const trail = findDomainTrail('/overview', domains);
    const wrapper = mount(AppDomainTabs, {
      props: { trail, harnessDomains },
      global: { plugins: [i18n], stubs: { 'router-link': { template: '<a><slot /></a>' }, 'q-tooltip': true } },
    });
    wrappers.push(wrapper);

    window.dispatchEvent(new KeyboardEvent('keydown', { key: '2', altKey: true }));
    expect(pushMock).toHaveBeenCalledWith('/agents');
  });

  it('ignores Alt+1..9 inside editable inputs, xterm terminals, or when a dialog is open', () => {
    const domains = buildNavDomains(() => true);
    const trail = findDomainTrail('/workbench', domains);
    const wrapper = mount(AppDomainTabs, {
      props: { trail },
      global: { plugins: [i18n], stubs: { 'router-link': { template: '<a><slot /></a>' }, 'q-tooltip': true } },
    });
    wrappers.push(wrapper);

    const input = document.createElement('input');
    document.body.appendChild(input);
    input.dispatchEvent(new KeyboardEvent('keydown', { key: '2', altKey: true, bubbles: true }));
    expect(pushMock).not.toHaveBeenCalled();
    input.remove();

    const term = document.createElement('div');
    term.className = 'xterm';
    const inner = document.createElement('div');
    term.appendChild(inner);
    document.body.appendChild(term);
    inner.dispatchEvent(new KeyboardEvent('keydown', { key: '2', altKey: true, bubbles: true }));
    expect(pushMock).not.toHaveBeenCalled();
    term.remove();

    const dlg = document.createElement('div');
    dlg.className = 'q-dialog';
    document.body.appendChild(dlg);
    window.dispatchEvent(new KeyboardEvent('keydown', { key: '2', altKey: true }));
    expect(pushMock).not.toHaveBeenCalled();
    dlg.remove();
  });

  it('renders clear labels and tooltips for Tools subtabs', () => {
    const domains = buildNavDomains(() => true);
    const trail = findDomainTrail('/tools', domains);
    const wrapper = mount(AppDomainTabs, {
      props: { trail },
      global: {
        plugins: [i18n],
        stubs: {
          'router-link': { template: '<a><slot /></a>' },
          'q-tooltip': { template: '<span class="stub-tip"><slot /></span>' },
        },
      },
    });
    wrappers.push(wrapper);

    const subtabs = wrapper.findAll('.app-domain-tabs__subtab');
    expect(subtabs).toHaveLength(3);
    expect(subtabs[0].text()).toContain('工具目录');
    expect(subtabs[1].text()).toContain('调用记录');
    expect(subtabs[2].text()).toContain('审计留痕');
    expect(wrapper.findAll('.stub-tip')).toHaveLength(3);
  });
});

describe('AppShortcutHelpDialog', () => {
  it('renders all 6 shortcut categories cleanly with accurate Schedule keys', () => {
    const wrapper = mount(AppShortcutHelpDialog, {
      props: { modelValue: true },
      global: {
        plugins: [i18n],
        stubs: {
          'q-dialog': { template: '<div><slot /></div>' },
          'q-card': { template: '<div><slot /></div>' },
          'q-btn': { template: '<button @click="$emit(\'click\')" />' },
          'q-icon': true,
        },
      },
    });
    wrappers.push(wrapper);

    expect(wrapper.findAll('.app-shortcuts__group')).toHaveLength(6);
    expect(wrapper.text()).toContain('Ctrl');
    expect(wrapper.text()).toContain('Alt');
    expect(wrapper.text()).toContain('PageUp');
    expect(wrapper.text()).toContain('PageDown');
  });
});
