// 输入框「交给谁」：默认交给精灵（原来的模型 / 权限 / 发送不变）；选了编码工具后模型 / 权限换成工具自己的，
// 多出项目，回车与发送改成直接派单；没选项目不能发。
import { afterEach, describe, expect, it, vi } from 'vitest';
import { mount, type VueWrapper } from '@vue/test-utils';
import { defineComponent } from 'vue';
import { createI18n } from 'vue-i18n';
import ChatComposer from '../ChatComposer.vue';
import type { ComposerTarget } from '../../../features/chat/composerTarget';

const mounted: VueWrapper[] = [];
const box = { template: '<div><slot /><slot name="action" /></div>' };
const input = defineComponent({
  props: { modelValue: { type: String, default: '' } },
  template: '<textarea :value="modelValue" />',
});
afterEach(() => {
  for (const w of mounted.splice(0)) w.unmount();
});

const codex: ComposerTarget = {
  kind: 'tool',
  agentKey: 'codex',
  name: 'Codex',
  presetId: 'codex',
  project: 'aranea-agents',
  workspaceMode: '',
  permission: 'auto_edit',
  permissionModes: ['manual', 'auto_edit', 'full'],
  model: 'gpt-6-luna',
  effort: 'medium',
};

function setup(overrides: Record<string, unknown> = {}) {
  const w = mount(ChatComposer, {
    props: {
      modelValue: '把登录页改成两栏',
      attachments: [],
      dialogMode: 'auto',
      modelProvider: 'model',
      modeOptions: [],
      providerOptions: [{ label: 'Model A', value: 'model' }],
      permissionMode: 'ask',
      contextRatio: 0,
      isDark: false,
      fileSupported: true,
      ...overrides,
    },
    global: {
      plugins: [
        createI18n({ legacy: false, locale: 'en', missingWarn: false, fallbackWarn: false, messages: { en: {} } }),
      ],
      stubs: {
        ChatSkillPicker: { name: 'ChatSkillPicker', template: '<i class="stub-skill-picker" />' },
        ChatEnqueueMessage: true,
        ChatImageAnnotatorDialog: true,
        ChatComposerTarget: { name: 'ChatComposerTarget', props: ['target'], template: '<i class="stub-target" />' },
        ChatComposerToolPills: {
          name: 'ChatComposerToolPills',
          props: ['target'],
          template: '<i class="stub-pills" />',
        },
        QInput: input,
        QBtn: {
          template:
            '<button class="q-btn" @pointerdown="$emit(\'pointerdown\', $event)" @click="$emit(\'click\', $event)"><slot /></button>',
          emits: ['pointerdown', 'click'],
        },
        QCardSection: box,
        QBanner: box,
        QIcon: box,
        QTooltip: box,
        QChip: box,
        QCircularProgress: box,
        QMenu: box,
        QList: box,
        QItem: box,
        QItemLabel: box,
        QItemSection: box,
      },
    },
  });
  mounted.push(w);
  return w;
}

const enter = (w: VueWrapper) => w.find('textarea').trigger('keydown', { key: 'Enter' });

describe('ChatComposer dispatch target', () => {
  it('keeps the old composer when no target is passed', async () => {
    const w = setup();
    expect(w.find('.stub-target').exists()).toBe(false);
    expect(w.find('.composer-model-btn').exists()).toBe(true);
    await enter(w);
    expect(w.emitted('send')).toHaveLength(1);
  });

  it('with the spirit picked: shows the picker and still sends to the spirit', async () => {
    const w = setup({ dispatchTarget: { kind: 'spirit' } });
    expect(w.find('.stub-target').exists()).toBe(true);
    expect(w.find('.stub-pills').exists()).toBe(false);
    expect(w.find('.composer-perm-btn').exists()).toBe(true);
    await enter(w);
    expect(w.emitted('send')).toHaveLength(1);
    expect(w.emitted('dispatch')).toBeUndefined();
  });

  it('with a coding tool: swaps in the tool pills and dispatches instead of sending', async () => {
    const w = setup({ dispatchTarget: codex, isRunnerActive: true });
    expect(w.find('.stub-pills').exists()).toBe(true);
    // 精灵的模型 / 权限胶囊收起来
    expect(w.find('.composer-perm-btn').exists()).toBe(false);
    expect(w.findAll('.composer-model-btn')).toHaveLength(0);
    await enter(w);
    expect(w.emitted('dispatch')).toHaveLength(1);
    expect(w.emitted('send')).toBeUndefined();
    // 精灵正在回复也能直接派（不是排队追问）
    await w.find('.composer-send').trigger('click');
    expect(w.emitted('dispatch')).toHaveLength(2);
  });

  it('cannot dispatch to a coding tool without a project, or while a dispatch is in flight', async () => {
    const noProject = setup({ dispatchTarget: { ...codex, project: '' } });
    await enter(noProject);
    expect(noProject.emitted('dispatch')).toBeUndefined();
    const busy = setup({ dispatchTarget: codex, dispatchBusy: true });
    await enter(busy);
    expect(busy.emitted('dispatch')).toBeUndefined();
  });

  it('with a colleague: no spirit pills, dispatches on Enter', async () => {
    const w = setup({ dispatchTarget: { kind: 'agent', id: 'a1', key: 'fe', name: '前端工程师' } });
    expect(w.find('.stub-pills').exists()).toBe(false);
    expect(w.find('.composer-perm-btn').exists()).toBe(false);
    await enter(w);
    expect(w.emitted('dispatch')).toHaveLength(1);
  });

  it('renders skill picker right after the + add button and before target picker', () => {
    const w = setup({
      dispatchTarget: { kind: 'spirit' },
      skillCatalog: [{ slug: 'mail-summary', name: '邮件摘要', description: '', tags: [] }],
    });
    const toolsHtml = w.find('.composer-toolbar__left').html();
    const addIdx = toolsHtml.indexOf('class="q-btn composer-tool"');
    const skillIdx = toolsHtml.indexOf('stub-skill-picker');
    const targetIdx = toolsHtml.indexOf('stub-target');
    expect(addIdx).toBeGreaterThanOrEqual(0);
    expect(skillIdx).toBeGreaterThan(addIdx);
    expect(targetIdx).toBeGreaterThan(skillIdx);
  });

  it('supports press-and-hold on voice button (starts on pointerdown, stops on pointerup without double-toggling on click)', async () => {
    vi.useFakeTimers();
    try {
      const w = setup();
      const voiceBtn = w.find('[data-test="composer-voice-btn"]');
      expect(voiceBtn.exists()).toBe(true);

      await voiceBtn.trigger('pointerdown', { button: 0 });
      expect(w.emitted('voice')).toHaveLength(1);

      // 父级响应第一次 voice 事件进入 dictating=true
      await w.setProps({ dictating: true });
      vi.advanceTimersByTime(450);

      window.dispatchEvent(new Event('pointerup'));
      await voiceBtn.trigger('click');

      // 松开时触发第二次 voice 停止并填入，紧随其后的合成 click 被抑制不重开第三次
      expect(w.emitted('voice')).toHaveLength(2);
    } finally {
      vi.useRealTimers();
    }
  });
});
