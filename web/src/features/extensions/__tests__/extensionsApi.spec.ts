import { describe, expect, it, vi } from 'vitest';
import {
  fetchExtensionsOverview,
  issueGatewayVirtualKey,
  recommendDiscussionFormat,
  verifyChannelLockdown,
} from '../api';
import { formatMicroUsdAsUsd, usdToMicroUsd } from '../formatUsd';
import { kratosApi } from '../../../services/axiosHandler';

describe('extensions api client', () => {
  it('calls /v1/extensions/* endpoints with typed payloads', async () => {
    const getSpy = vi.spyOn(kratosApi, 'get').mockResolvedValueOnce({
      data: {
        workspace_id: 'ws-1',
        gateway: { active: true, models: ['ds-v4'], recent_requests: 3, total_cost_micro: 1200, redacted_hits: 2 },
        mcphub: { active: true, tool_count: 3, on_demand_threshold: 10 },
        fleet_phase3: {
          checkpoints: [],
          hibernation_idle: '30m0s',
          resumable_agents: ['claude', 'codex'],
          savings_summary: { job_count: 1, small_spend_micro_usd: 10, total_saved_micro_usd: 500 },
        },
        duty_engine: {
          max_daily_claims: 10,
          max_questions_per_cycle: 3,
          max_rework_cycles: 3,
          max_pr_handbacks: 3,
          observation_days: 30,
          reconcile_minutes: 5,
          lockdown_agents: ['claude', 'codex', 'pi'],
        },
      },
    } as never);

    const ov = await fetchExtensionsOverview();
    expect(getSpy).toHaveBeenCalledWith('/v1/extensions/overview');
    expect(ov.gateway.models).toEqual(['ds-v4']);

    const postSpy = vi
      .spyOn(kratosApi, 'post')
      .mockResolvedValueOnce({
        data: {
          id: 'k1',
          token: 'arn-gw-123',
          workspace_id: 'ws-1',
          budget_micro_usd: 1000,
          expires_at: '',
          fleet_env: [],
        },
      } as never)
      .mockResolvedValueOnce({
        data: { format: 'review', reason: 'draft', anonymous_aliases: { m1: 'A' } },
      } as never)
      .mockResolvedValueOnce({
        data: {
          agent: 'claude',
          capabilities: { supported: true, images: true },
          sanitized_output: '[redacted]',
          redacted: true,
        },
      } as never);

    const key = await issueGatewayVirtualKey({ agent_key: 'claude', budget_micro_usd: 1000, ttl_minutes: 60 });
    expect(key.token).toBe('arn-gw-123');

    const disc = await recommendDiscussionFormat('Draft RFC');
    expect(disc.format).toBe('review');

    const lock = await verifyChannelLockdown({ agent: 'claude', platform: 'feishu', sample_text: 'sk-test' });
    expect(lock.redacted).toBe(true);
    expect(postSpy).toHaveBeenCalledTimes(3);
  });

  it('formats micro-USD values as human-friendly USD strings and converts dollars back', () => {
    expect(formatMicroUsdAsUsd(0)).toBe('$0.00');
    expect(formatMicroUsdAsUsd(500_000)).toBe('$0.50');
    expect(formatMicroUsdAsUsd(1200)).toBe('$0.0012');
    expect(usdToMicroUsd(0.5)).toBe(500_000);
    expect(usdToMicroUsd(2.25)).toBe(2_250_000);
    expect(usdToMicroUsd(-1)).toBe(0);
  });
});
