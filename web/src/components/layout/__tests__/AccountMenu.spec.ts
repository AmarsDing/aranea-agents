import { afterEach, describe, expect, it } from 'vitest';
import { mount, type VueWrapper } from '@vue/test-utils';
import { createI18n } from 'vue-i18n';
import AccountMenu from '../AccountMenu.vue';
import { uiShellZh } from '../../../i18n/locales/ui-shell';
import zh from '../../../i18n/locales/zh-CN';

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
});

function mountMenu(overrides: Record<string, unknown> = {}) {
  const wrapper = mount(AccountMenu, {
    props: {
      displayLabel: 'admin',
      avatarLetter: 'A',
      subtitle: 'admin@example.com',
      roleBadge: 'owner',
      themeMode: 'dark' as const,
      locale: 'zh-CN',
      localeOptions: [
        { label: '中文', value: 'zh-CN' as const },
        { label: 'English', value: 'en-US' as const },
      ],
      proMode: true,
      compactDensity: false,
      colorvisionSafe: false,
      reducedMotion: false,
      ecoVisual: true,
      ...overrides,
    },
    global: {
      plugins: [i18n],
      directives: { 'close-popup': {} },
      stubs: {
        'q-icon': { template: '<i class="q-icon-stub" />' },
        'q-tooltip': { template: '<span class="q-tooltip-stub"><slot /></span>' },
      },
    },
  });
  wrappers.push(wrapper);
  return wrapper;
}

describe('AccountMenu', () => {
  it('renders Pro mode label without parenthetical explanation and puts tip in hint tooltip', () => {
    const wrapper = mountMenu();
    const labels = wrapper.findAll('.app-acct__toggle-label').map((el) => el.text());
    expect(labels[0]).toBe('专业模式');
    expect(labels[0]).not.toContain('（');
    expect(labels[0]).not.toContain('(');

    const hintBtn = wrapper.find('.app-hint-btn');
    expect(hintBtn.exists()).toBe(true);
    expect(hintBtn.text()).toContain('展开全部工程控制台、先看过程、显示花费');
  });

  it('does not toggle Pro mode when clicking the hint button', async () => {
    const wrapper = mountMenu();
    await wrapper.find('.app-hint-btn').trigger('click');
    expect(wrapper.emitted('toggle-pro')).toBeUndefined();
  });

  it('emits theme and locale changes from segmented controls', async () => {
    const wrapper = mountMenu();
    const radios = wrapper.findAll('[role="radio"]');
    expect(radios).toHaveLength(5);

    const lightBtn = radios.find((el) => el.text().includes('白昼'));
    expect(lightBtn).toBeDefined();
    await lightBtn!.trigger('click');
    expect(wrapper.emitted('set-theme')).toEqual([['light']]);

    const enBtn = radios.find((el) => el.text().includes('English'));
    expect(enBtn).toBeDefined();
    await enBtn!.trigger('click');
    expect(wrapper.emitted('set-locale')).toEqual([['en-US']]);
  });

  it('emits preference switches and quick/footer actions', async () => {
    const wrapper = mountMenu();
    const switches = wrapper.findAll('[role="switch"]');
    expect(switches).toHaveLength(5);
    expect(switches[0]!.attributes('aria-checked')).toBe('true');
    expect(switches[1]!.attributes('aria-checked')).toBe('false');
    expect(switches[4]!.attributes('aria-checked')).toBe('true');

    await switches[0]!.trigger('click');
    await switches[1]!.trigger('click');
    await switches[2]!.trigger('click');
    await switches[3]!.trigger('click');
    await switches[4]!.trigger('click');
    expect(wrapper.emitted('toggle-pro')).toHaveLength(1);
    expect(wrapper.emitted('toggle-density')).toHaveLength(1);
    expect(wrapper.emitted('toggle-colorvision')).toHaveLength(1);
    expect(wrapper.emitted('toggle-motion')).toHaveLength(1);
    expect(wrapper.emitted('toggle-eco')).toHaveLength(1);

    const actions = wrapper.findAll('.app-acct__action');
    expect(actions).toHaveLength(4);
    const kbds = wrapper.findAll('.app-acct__kbd').map((el) => el.text());
    expect(kbds).toEqual(['Ctrl K', '?']);

    await actions[0]!.trigger('click');
    await actions[1]!.trigger('click');
    await actions[2]!.trigger('click');
    await actions[3]!.trigger('click');
    expect(wrapper.emitted('open-palette')).toHaveLength(1);
    expect(wrapper.emitted('open-pairing')).toHaveLength(1);
    expect(wrapper.emitted('open-shortcuts')).toHaveLength(1);
    expect(wrapper.emitted('logout')).toHaveLength(1);
  });
});
