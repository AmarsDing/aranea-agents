import { describe, expect, it, vi } from 'vitest';
import { defineComponent, nextTick, ref } from 'vue';
import { mount } from '@vue/test-utils';
import type { HookRuleConfig } from '../types';
import { useCallbackEditor } from '../../../components/hooks/useCallbackEditor';

vi.mock('vue-i18n', () => ({
  useI18n: () => ({ t: (k: string) => k }),
}));

function mountEditor(initial: HookRuleConfig) {
  const model = ref<HookRuleConfig>(initial);
  const validEvents: boolean[] = [];
  let exposed!: ReturnType<typeof useCallbackEditor>;

  const Comp = defineComponent({
    setup() {
      exposed = useCallbackEditor(
        {
          get modelValue() {
            return model.value;
          },
        },
        (event: string, value: unknown) => {
          if (event === 'update:modelValue') {
            model.value = value as HookRuleConfig;
          } else if (event === 'update:valid') {
            validEvents.push(value as boolean);
          }
        },
      );
      return () => null;
    },
  });

  const wrapper = mount(Comp);
  return { wrapper, model, exposed, validEvents };
}

describe('useCallbackEditor critical bug fixes', () => {
  it('Bug 1: requires non-empty webhook_url when action.type === notify', async () => {
    const { exposed, wrapper } = mountEditor({
      callback_point: 'before_tool',
      condition: {},
      action: { type: 'notify', webhook_url: '' },
    });

    expect(exposed.valid.value).toBe(false);

    exposed.localRule.value.action.webhook_url = 'https://hooks.example.com/ok';
    exposed.onWebhookUrlChange('https://hooks.example.com/ok');
    await nextTick();
    expect(exposed.valid.value).toBe(true);
    wrapper.unmount();
  });

  it('Bug 2: clears stale webhookUrlError when switching hooks via modelValue', async () => {
    const { exposed, model, wrapper } = mountEditor({
      callback_point: 'before_tool',
      condition: {},
      action: { type: 'notify', webhook_url: 'http://insecure.example.com' },
    });

    expect(exposed.webhookUrlError.value).toBe('hooksPage.callbackEditor.webhookUrlMustBeHttps');
    expect(exposed.valid.value).toBe(false);

    // Switch to another hook (log action)
    model.value = {
      callback_point: 'after_tool',
      condition: {},
      action: { type: 'log', log_level: 'info' },
    };
    await nextTick();

    expect(exposed.webhookUrlError.value).toBe('');
    expect(exposed.valid.value).toBe(true);
    wrapper.unmount();
  });

  it('Bug 3: does not reformat modifyPatchText on user own typing echo (prevents cursor jump)', async () => {
    const { exposed, wrapper } = mountEditor({
      callback_point: 'before_tool',
      condition: {},
      action: { type: 'modify', modify_patch: {} },
    });

    // Simulate user typing compact JSON without pretty-print newlines
    const rawTyped = '{"a":1}';
    exposed.modifyPatchText.value = rawTyped;
    exposed.onModifyPatchInput(rawTyped);
    await nextTick();

    expect(exposed.modifyPatchError.value).toBe('');
    expect(exposed.modifyPatchText.value).toBe(rawTyped);
    wrapper.unmount();
  });

  it('Bug 4: validates notify_max_retries (0..10) and notify_timeout_sec (0..60) bounds', async () => {
    const { exposed, wrapper } = mountEditor({
      callback_point: 'before_tool',
      condition: {},
      action: {
        type: 'notify',
        webhook_url: 'https://hooks.example.com/ok',
        notify_max_retries: 3,
        notify_timeout_sec: 8,
      },
    });

    expect(exposed.valid.value).toBe(true);

    // Out-of-range retries
    exposed.localRule.value.action.notify_max_retries = 11;
    await nextTick();
    expect(exposed.notifyRetriesInvalid.value).toBe(true);
    expect(exposed.valid.value).toBe(false);

    exposed.localRule.value.action.notify_max_retries = 0;
    await nextTick();
    expect(exposed.notifyRetriesInvalid.value).toBe(false);
    expect(exposed.valid.value).toBe(true);

    // Out-of-range timeout
    exposed.localRule.value.action.notify_timeout_sec = 61;
    await nextTick();
    expect(exposed.notifyTimeoutInvalid.value).toBe(true);
    expect(exposed.valid.value).toBe(false);

    exposed.localRule.value.action.notify_timeout_sec = -1;
    await nextTick();
    expect(exposed.notifyTimeoutInvalid.value).toBe(true);
    expect(exposed.valid.value).toBe(false);

    exposed.localRule.value.action.notify_timeout_sec = 60;
    await nextTick();
    expect(exposed.notifyTimeoutInvalid.value).toBe(false);
    expect(exposed.valid.value).toBe(true);
    wrapper.unmount();
  });
});
