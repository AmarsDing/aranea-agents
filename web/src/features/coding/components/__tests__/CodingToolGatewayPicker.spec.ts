// 编码工具「用什么」：官方订阅在最前；套餐显示余量与重置、按量 / 本地 / 路由组各说一句；网关没启动时禁用。
import { describe, it, expect, beforeEach, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { createI18n } from 'vue-i18n';
import CodingToolGatewayPicker from '../CodingToolGatewayPicker.vue';
import { uiCapabilityZh } from '../../../../i18n/locales/ui-capability';

const listGatewayChoices = vi.fn();
vi.mock('../../../fleet/api', () => ({
  listGatewayChoices: (...a: unknown[]) => listGatewayChoices(...a),
}));

const i18n = createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': { cap: uiCapabilityZh } } });
// 选择框用带 props 的桩，才读得到 options / disable（happy-dom 里装不了 Quasar 插件）
const QSelect = {
  name: 'QSelect',
  props: ['modelValue', 'options', 'disable', 'label', 'loading'],
  emits: ['update:modelValue'],
  template: '<div class="qs-stub" />',
};
const stubs = { QSelect, QItem: true, QItemSection: true, QItemLabel: true, AppHintTip: true };

type Opt = { value: string; label: string; caption?: string };

function selects(w: ReturnType<typeof mount>) {
  return w.findAllComponents({ name: 'QSelect' });
}

describe('CodingToolGatewayPicker', () => {
  beforeEach(() => listGatewayChoices.mockReset());

  it('lists official first, then plan / pay-as-you-go / local / group with one-line facts', async () => {
    listGatewayChoices.mockResolvedValue({
      ready: true,
      items: [
        { id: 'glm', kind: 'member', label: '智谱 · glm-4.6', authKind: 'coding_plan', plan: true, remainingPct: 63, resetAt: '', tokens5h: 12345, members: [], strategy: '' },
        { id: 'kimi', kind: 'member', label: 'Kimi · k2', authKind: 'coding_plan', plan: true, remainingPct: -1, resetAt: '', tokens5h: 0, members: [], strategy: '' },
        { id: 'ds', kind: 'member', label: 'DeepSeek · chat', authKind: 'api_key', plan: false, remainingPct: -1, resetAt: '', tokens5h: 0, members: [], strategy: '' },
        { id: 'qwen-local', kind: 'member', label: 'qwen', authKind: 'local_model', plan: false, remainingPct: -1, resetAt: '', tokens5h: 0, members: [], strategy: '' },
        { id: 'group/coding', kind: 'group', label: 'group/coding', authKind: '', plan: false, remainingPct: -1, resetAt: '', tokens5h: 0, members: ['glm', 'kimi'], strategy: 'smart' },
      ],
    });
    const w = mount(CodingToolGatewayPicker, {
      props: { tool: 'claude', target: '', small: '' },
      global: { plugins: [i18n], stubs },
    });
    await flushPromises();
    const opts = selects(w)[0].props('options') as Opt[];
    expect(opts.map((o) => o.value)).toEqual(['', 'glm', 'kimi', 'ds', 'qwen-local', 'group/coding']);
    expect(opts[0].label).toBe('官方订阅（默认）');
    expect(opts[1].caption).toBe('编码套餐 · 余量 63% · 近 5 小时 12.3k tokens');
    expect(opts[2].caption).toBe('编码套餐 · 额度未知');
    expect(opts[3].caption).toBe('按量计费');
    expect(opts[4].caption).toBe('本地模型');
    expect(opts[5].caption).toBe('路由组 · 2 个成员 · smart');
    // 只有 Claude Code 选了网关项才出轻量模型
    expect(selects(w)).toHaveLength(1);
  });

  it('shows the small-model select for Claude Code once a gateway target is picked, and clears it on official', async () => {
    listGatewayChoices.mockResolvedValue({ ready: true, items: [] });
    const w = mount(CodingToolGatewayPicker, {
      props: { tool: 'claude', target: 'glm', small: 'glm-air', 'onUpdate:target': () => undefined },
      global: { plugins: [i18n], stubs },
    });
    await flushPromises();
    expect(selects(w)).toHaveLength(2);
    // 当前设置已不在网关里也要能看见
    const opts = selects(w)[0].props('options') as Opt[];
    expect(opts.at(-1)).toMatchObject({ value: 'glm', caption: '网关里已经没有它了' });
    selects(w)[0].vm.$emit('update:modelValue', '');
    expect(w.emitted('update:target')?.at(-1)).toEqual(['']);
    expect(w.emitted('update:small')?.at(-1)).toEqual(['']);
  });

  it('disables the picker when the gateway is not running', async () => {
    listGatewayChoices.mockResolvedValue({ ready: false, items: [] });
    const w = mount(CodingToolGatewayPicker, {
      props: { tool: 'codex', target: '', small: '' },
      global: { plugins: [i18n], stubs },
    });
    await flushPromises();
    expect(selects(w)[0].props('disable')).toBe(true);
    expect(w.text()).toContain('网关没启动');
  });
});
