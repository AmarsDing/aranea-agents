import { afterEach, describe, expect, it, vi } from 'vitest';
import { ref } from 'vue';
import { mount, type VueWrapper } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { createI18n } from 'vue-i18n';
import ChatComposerTelemetry from '../ChatComposerTelemetry.vue';
import zhCN from '../../../i18n/locales/zh-CN';

vi.mock('../../../features/chat/useSessionModelTokens', () => ({
  useSessionModelTokens: () => ({
    data: ref(null),
    loading: ref(false),
    reload: vi.fn(),
  }),
}));

const mounted: VueWrapper[] = [];
afterEach(() => {
  for (const w of mounted.splice(0)) w.unmount();
});

function setup(overrides: Record<string, unknown> = {}) {
  setActivePinia(createPinia());
  const wrapper = mount(ChatComposerTelemetry, {
    props: {
      sessionId: 'sess-1',
      snapshot: {
        contextRatio: 0.25,
        contextUsedTokens: 64_000,
        contextWindow: 256_000,
        inputTokens: 85_800,
        outputTokens: 2_200,
        totalTokens: 88_000,
        totalCostMicroUsd: 12_000,
      },
      rows: [
        {
          id: 'ev-1',
          occurred_at: '2026-12-07T08:00:00Z',
          agent_id: 'a1',
          agent_key: 'spirit',
          session_id: 'sess-1',
          message_id: 'm1',
          provider_code: 'deepseek',
          provider_type: 'openai',
          provider_display_name: 'DeepSeek',
          model_api_id: 'deepseek-chat',
          model_display_name: 'DeepSeek',
          call_count: 1,
          input_tokens: 10_000,
          output_tokens: 400,
          cached_input_tokens: 6_000,
          total_tokens: 10_400,
          total_cost_micro_usd: 12_000,
          latency_ms: 4_000,
          time_to_first_token_ms: 1_200,
          tokens_per_second: 100,
          status: 'success',
          error_message: '',
          prompt_mode: 'default',
          max_output_tokens: 4096,
          context_window_k: 256,
          stream_enabled: true,
          metadata_json: JSON.stringify({ usage_source: 'streaming', observed_text_stream_ms: 3200 }),
        },
      ],
      ...overrides,
    },
    global: {
      plugins: [
        createI18n({
          legacy: false,
          locale: 'zh-CN',
          missingWarn: false,
          fallbackWarn: false,
          messages: { 'zh-CN': zhCN },
        }),
      ],
      stubs: {
        QIcon: { template: '<i />' },
        QTooltip: { template: '<span><slot /></span>' },
        QMenu: { template: '<div><slot /></div>' },
        QBtn: { props: { label: String }, template: '<button>{{ label }}</button>' },
        QSelect: { template: '<select />' },
        ModelTokenChart: true,
        UsageQuotaCards: true,
      },
    },
  });
  mounted.push(wrapper);
  return wrapper;
}

describe('ChatComposerTelemetry', () => {
  it('renders context ring, streaming speed, token counts, and cost from session telemetry', () => {
    const wrapper = setup();
    const text = wrapper.text();
    expect(text).toContain('25%');
    expect(text).toContain('64.0k / 256.0k');
    expect(text).toContain('125 tok/s');
    expect(text).toContain('↑85.8k ↓2.2k');
    expect(text).toContain('$0.01');
  });

  it('applies warning and danger ring tones at high context pressure', async () => {
    const wrapper = setup({
      snapshot: {
        contextRatio: 0.85,
        contextUsedTokens: 217_600,
        contextWindow: 256_000,
        inputTokens: 1000,
        outputTokens: 500,
        totalTokens: 1500,
        totalCostMicroUsd: 0,
      },
    });
    expect(wrapper.find('.pt-pill--danger').exists()).toBe(true);
  });
});
