// 大段粘贴自动转成 .txt 附件（走已有的 paste-file 上传口），短文本与 Ctrl+Shift+V 照常贴进输入框。
import { afterEach, describe, expect, it, vi } from 'vitest';
import { mount, type VueWrapper } from '@vue/test-utils';
import { defineComponent } from 'vue';
import { createI18n } from 'vue-i18n';
import ChatComposer from '../ChatComposer.vue';

const notify = vi.fn();
vi.mock('quasar', async (orig) => ({
  ...(await orig<typeof import('quasar')>()),
  Notify: { create: (o: unknown) => notify(o) },
}));

const mounted: VueWrapper[] = [];
const box = { template: '<div><slot /><slot name="action" /></div>' };
const input = defineComponent({
  props: { modelValue: { type: String, default: '' } },
  template: '<textarea :value="modelValue" />',
});
afterEach(() => {
  for (const w of mounted.splice(0)) w.unmount();
  notify.mockReset();
});

function setup(overrides: Record<string, unknown> = {}) {
  const w = mount(ChatComposer, {
    props: {
      modelValue: '',
      attachments: [],
      dialogMode: 'auto',
      modelProvider: 'model',
      modeOptions: [],
      providerOptions: [{ label: 'Model A', value: 'model' }],
      contextRatio: 0,
      isDark: false,
      fileSupported: true, // Boolean 属性不传会被当成 false
      ...overrides,
    },
    global: {
      plugins: [
        createI18n({ legacy: false, locale: 'en', missingWarn: false, fallbackWarn: false, messages: { en: {} } }),
      ],
      stubs: {
        ChatSkillPicker: true,
        ChatEnqueueMessage: true,
        ChatImageAnnotatorDialog: true,
        QInput: input,
        QBtn: box,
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

function paste(w: VueWrapper, text: string) {
  const ev = new Event('paste', { bubbles: true, cancelable: true }) as ClipboardEvent;
  Object.defineProperty(ev, 'clipboardData', {
    value: { items: [{ kind: 'string' }], getData: (t: string) => (t === 'text/plain' ? text : '') },
  });
  w.find('textarea').element.dispatchEvent(ev);
  return ev;
}

describe('ChatComposer large paste', () => {
  it('turns a long paste into a text attachment', async () => {
    const w = setup();
    const log = 'panic: boom\n' + 'at frame\n'.repeat(800);
    const ev = paste(w, log);
    expect(ev.defaultPrevented).toBe(true);
    const files = w.emitted('paste-file');
    expect(files).toHaveLength(1);
    const file = files![0]![0] as File;
    expect(file.name).toBe('pasted-context-1.txt');
    expect(file.type).toBe('text/plain');
    expect(await file.text()).toBe(log);
    expect(notify).toHaveBeenCalledTimes(1);
  });

  it('leaves short pastes in the box', () => {
    const w = setup();
    const ev = paste(w, 'just a line');
    expect(ev.defaultPrevented).toBe(false);
    expect(w.emitted('paste-file')).toBeUndefined();
  });

  it('keeps a long paste inline after Ctrl+Shift+V', async () => {
    const w = setup();
    await w.find('textarea').trigger('keydown', { key: 'V', ctrlKey: true, shiftKey: true });
    const ev = paste(w, 'x'.repeat(10000));
    expect(ev.defaultPrevented).toBe(false);
    expect(w.emitted('paste-file')).toBeUndefined();
  });

  it('does not convert when the model takes no files or no text files', () => {
    const noFiles = setup({ fileSupported: false });
    expect(paste(noFiles, 'x'.repeat(10000)).defaultPrevented).toBe(false);
    const imagesOnly = setup({ fileAccept: 'image/*' });
    expect(paste(imagesOnly, 'x'.repeat(10000)).defaultPrevented).toBe(false);
  });
});
