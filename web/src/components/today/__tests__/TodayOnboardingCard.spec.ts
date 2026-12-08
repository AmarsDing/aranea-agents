import { flushPromises, mount } from '@vue/test-utils';
import { createI18n } from 'vue-i18n';
import { describe, expect, it, vi } from 'vitest';
import zh from '../../../i18n/locales/zh-CN';
import { uiShellZh } from '../../../i18n/locales/ui-shell';
import TodayOnboardingCard from '../TodayOnboardingCard.vue';
import * as onboardingMod from '../../../features/today/useTodayOnboarding';
import type { OnboardingStep } from '../../../features/today/useTodayOnboarding';

const i18n = createI18n({
  legacy: false,
  locale: 'zh-CN',
  missingWarn: false,
  fallbackWarn: false,
  messages: { 'zh-CN': { ...zh, shell: uiShellZh } },
});

const stubs = {
  'q-icon': true,
  'q-btn': {
    props: ['label', 'type'],
    emits: ['click'],
    template: '<button :type="type || \'button\'" @click="$emit(\'click\')">{{ label }}</button>',
  },
};

function makeSteps(doneFlags: [boolean, boolean, boolean, boolean]): OnboardingStep[] {
  return [
    {
      key: 'model',
      icon: 'model_training',
      done: doneFlags[0],
      to: '/models',
      actionKind: 'route',
      titleKey: 'today.onboarding.steps.model.title',
      descKey: 'today.onboarding.steps.model.desc',
      ctaKey: 'today.onboarding.steps.model.cta',
    },
    {
      key: 'agents',
      icon: 'groups',
      done: doneFlags[1],
      to: '/agents',
      actionKind: 'route',
      titleKey: 'today.onboarding.steps.agents.title',
      descKey: 'today.onboarding.steps.agents.desc',
      ctaKey: 'today.onboarding.steps.agents.cta',
    },
    {
      key: 'connect',
      icon: 'code',
      done: doneFlags[2],
      optional: true,
      to: '/settings/coding-tools',
      actionKind: 'route',
      titleKey: 'today.onboarding.steps.connect.title',
      descKey: 'today.onboarding.steps.connect.desc',
      ctaKey: 'today.onboarding.steps.connect.cta',
    },
    {
      key: 'firstTask',
      icon: 'assignment_ind',
      done: doneFlags[3],
      actionKind: 'delegate',
      titleKey: 'today.onboarding.steps.firstTask.title',
      descKey: 'today.onboarding.steps.firstTask.desc',
      ctaKey: 'today.onboarding.steps.firstTask.cta',
    },
  ];
}

describe('TodayOnboardingCard', () => {
  it('renders 4 checklist steps with live progress count and emits action on CTA click', async () => {
    const steps = makeSteps([true, false, false, false]);
    const wrapper = mount(TodayOnboardingCard, {
      props: { steps, dismissed: false },
      global: { plugins: [i18n], stubs },
    });

    expect(wrapper.find('.today-onboarding').exists()).toBe(true);
    expect(wrapper.find('.today-onboarding__progress').text()).toBe('1 / 4');
    expect(wrapper.findAll('.today-onboarding__step')).toHaveLength(4);
    expect(wrapper.findAll('.today-onboarding__step--done')).toHaveLength(1);
    expect(wrapper.findAll('.today-onboarding__step--next')).toHaveLength(1);

    const ctaButtons = wrapper.findAll('.today-onboarding__cta');
    expect(ctaButtons).toHaveLength(3);
    await ctaButtons[0].trigger('click');
    expect(wrapper.emitted('action')?.[0]).toEqual([steps[1]]);
  });

  it('emits dismiss when clicking dismiss button', async () => {
    const wrapper = mount(TodayOnboardingCard, {
      props: { steps: makeSteps([false, false, false, false]), dismissed: false },
      global: { plugins: [i18n], stubs },
    });

    await wrapper.find('.today-onboarding__dismiss').trigger('click');
    expect(wrapper.emitted('dismiss')).toHaveLength(1);
  });

  it('auto-hides once all 4 steps are complete or dismissed', () => {
    const allDone = mount(TodayOnboardingCard, {
      props: { steps: makeSteps([true, true, true, true]), dismissed: false },
      global: { plugins: [i18n], stubs },
    });
    expect(allDone.find('.today-onboarding').exists()).toBe(false);

    const dismissed = mount(TodayOnboardingCard, {
      props: { steps: makeSteps([true, false, false, false]), dismissed: true },
      global: { plugins: [i18n], stubs },
    });
    expect(dismissed.find('.today-onboarding').exists()).toBe(false);

    const optionalOnlyPending = mount(TodayOnboardingCard, {
      props: { steps: makeSteps([true, true, false, true]), dismissed: false },
      global: { plugins: [i18n], stubs },
    });
    expect(optionalOnlyPending.find('.today-onboarding').exists()).toBe(false);
  });

  it('expands 3-field quick model setup form on Step 1, auto-fills presets, and submits cleanly', async () => {
    const spy = vi
      .spyOn(onboardingMod, 'quickSetupOnboardingModel')
      .mockResolvedValue({ provider: 'deepseek', model: 'deepseek-chat' });

    const wrapper = mount(TodayOnboardingCard, {
      props: { steps: makeSteps([false, true, false, false]), dismissed: false },
      global: { plugins: [i18n], stubs },
    });

    expect(wrapper.find('.today-onboarding__opt-badge').text()).toBe('可选推荐');
    expect(wrapper.find('.today-onboarding__quick').exists()).toBe(true);

    // Missing API Key on DeepSeek shows validation alert
    await wrapper.find('.today-onboarding__quick').trigger('submit');
    expect(wrapper.find('.today-onboarding__quick-error').text()).toContain('API Key');
    expect(spy).not.toHaveBeenCalled();

    // Fill API key and submit
    const inputs = wrapper.findAll('.today-onboarding__quick input');
    await inputs[0]!.setValue('sk-deepseek-demo');
    await wrapper.find('.today-onboarding__quick').trigger('submit');
    await flushPromises();

    expect(spy).toHaveBeenCalledWith({
      presetId: 'deepseek',
      apiKey: 'sk-deepseek-demo',
      modelId: 'deepseek-chat',
    });
    expect(wrapper.emitted('configured')?.[0]).toEqual([{ provider: 'deepseek', model: 'deepseek-chat' }]);

    // Switching to Ollama disables API key requirement and fills local model
    await wrapper.find('.today-onboarding__quick select').setValue('ollama');
    expect((inputs[1]!.element as HTMLInputElement).value).toBe('qwen2.5:7b');
    spy.mockRestore();
  });
});
