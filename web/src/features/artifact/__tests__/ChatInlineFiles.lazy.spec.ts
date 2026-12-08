import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import ChatInlineFiles from '../ChatInlineFiles.vue';
import type { InlineFileRef } from '../../chat/taskFileRefs';

// C3（2026-12-08）：图片缩略图的预览接口返回整张原图 base64，必须进入视口才取。

const fx = vi.hoisted(() => ({
  loadPreview: vi.fn(),
  observers: [] as Array<{
    cb: (entries: Array<Partial<IntersectionObserverEntry>>) => void;
    observed: Set<Element>;
    disconnect: ReturnType<typeof vi.fn>;
  }>,
}));

vi.mock('../../../stores/artifact', () => ({
  useArtifactStore: () => ({ loadPreview: fx.loadPreview, openArtifactPreview: vi.fn(), download: vi.fn() }),
}));
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (k: string, fallback?: string) => fallback ?? k }) }));
vi.mock('quasar', () => ({ useQuasar: () => ({ notify: vi.fn() }) }));

class MockIntersectionObserver {
  observed = new Set<Element>();
  disconnect = vi.fn();
  constructor(public cb: (entries: Array<Partial<IntersectionObserverEntry>>) => void) {
    fx.observers.push(this);
  }
  observe(el: Element) {
    this.observed.add(el);
  }
  unobserve(el: Element) {
    this.observed.delete(el);
  }
}

const files: InlineFileRef[] = [
  { id: 'img-1', name: 'a.png', mimeType: 'image/png', role: 'output' },
  { id: 'img-2', name: 'b.jpg', mimeType: 'image/jpeg', role: 'output' },
  { id: 'doc-1', name: 'c.pdf', mimeType: 'application/pdf', role: 'output' },
];

function mountFiles() {
  return mount(ChatInlineFiles, {
    props: { files, variant: 'output' },
    global: {
      stubs: { 'q-icon': true, 'q-tooltip': true, 'q-btn': true, ChatImageAnnotatorDialog: true },
    },
  });
}

function reveal(el: Element) {
  const observer = fx.observers[0]!;
  observer.cb([{ target: el, isIntersecting: true } as Partial<IntersectionObserverEntry>]);
}

beforeEach(() => {
  fx.observers.length = 0;
  fx.loadPreview.mockReset();
  fx.loadPreview.mockResolvedValue({ meta: { mime_type: 'image/png' }, data_base64: 'QUJD' });
  vi.stubGlobal('IntersectionObserver', MockIntersectionObserver);
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('ChatInlineFiles lazy image previews (C3)', () => {
  it('does not fetch any preview until a thumbnail scrolls into view', async () => {
    const wrapper = mountFiles();
    await flushPromises();

    expect(fx.loadPreview).not.toHaveBeenCalled();
    expect(fx.observers).toHaveLength(1);
    expect(fx.observers[0]!.observed.size).toBe(2); // 只观察图片，不观察文档

    const first = wrapper.find('[data-thumb-id="img-1"]').element;
    reveal(first);
    await flushPromises();

    expect(fx.loadPreview).toHaveBeenCalledTimes(1);
    expect(fx.loadPreview).toHaveBeenCalledWith('img-1');
    expect(wrapper.find('[data-thumb-id="img-1"] img').attributes('src')).toBe('data:image/png;base64,QUJD');
    expect(fx.observers[0]!.observed.has(first)).toBe(false);

    // 再次进入视口不会重复拉取
    reveal(first);
    await flushPromises();
    expect(fx.loadPreview).toHaveBeenCalledTimes(1);
    wrapper.unmount();
  });

  it('disconnects the observer on unmount', async () => {
    const wrapper = mountFiles();
    await flushPromises();
    const observer = fx.observers[0]!;
    wrapper.unmount();
    expect(observer.disconnect).toHaveBeenCalled();
    expect(fx.loadPreview).not.toHaveBeenCalled();
  });
});
