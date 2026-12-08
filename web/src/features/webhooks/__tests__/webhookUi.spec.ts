import { describe, expect, it } from 'vitest';
import {
  computeWebhookDiff,
  generateSigningSecret,
  inspectWebhookUrl,
  isValidWebhookUrl,
  parseWebhookEvents,
} from '../webhookUi';
import type { WebhookRow } from '../types';

const SAMPLE_ROW: WebhookRow = {
  id: 'wh-1',
  name: '值班群告警',
  url: 'https://hooks.example.com/aranea',
  event_types_json: '["run.failed","run.completed"]',
  secret: '••••••••',
  headers: { Authorization: 'Bearer token' },
  enabled: true,
  created_at: '2026-12-01T08:00:00Z',
  updated_at: '2026-12-01T09:00:00Z',
};

describe('webhookUi helpers', () => {
  it('parses valid event arrays and ignores malformed JSON', () => {
    expect(parseWebhookEvents('["run.failed","graph.task.status"]')).toEqual(['run.failed', 'graph.task.status']);
    expect(parseWebhookEvents('not-json')).toEqual([]);
    expect(parseWebhookEvents('')).toEqual([]);
  });

  it('validates HTTP/HTTPS URLs and flags private/localhost targets', () => {
    expect(inspectWebhookUrl('https://hooks.example.com/cb')).toEqual({
      valid: true,
      protocol: 'https',
      host: 'hooks.example.com',
      isPrivate: false,
    });
    expect(inspectWebhookUrl('http://127.0.0.1:8080/hook')).toEqual({
      valid: true,
      protocol: 'http',
      host: '127.0.0.1:8080',
      isPrivate: true,
    });
    expect(inspectWebhookUrl('http://localhost:3000/test').isPrivate).toBe(true);
    expect(inspectWebhookUrl('https://192.168.1.20/hook').isPrivate).toBe(true);
    expect(isValidWebhookUrl('ftp://example.com')).toBe(false);
    expect(isValidWebhookUrl('not-a-url')).toBe(false);
  });

  it('generates whsec_ prefixed 48-hex signing secrets', () => {
    const s1 = generateSigningSecret();
    const s2 = generateSigningSecret();
    expect(s1).toMatch(/^whsec_[0-9a-f]{48}$/);
    expect(s2).toMatch(/^whsec_[0-9a-f]{48}$/);
    expect(s1).not.toBe(s2);
  });

  it('computes clean edit diff for fields, headers, events, and secret changes', () => {
    const unchanged = computeWebhookDiff(SAMPLE_ROW, {
      name: SAMPLE_ROW.name,
      url: SAMPLE_ROW.url,
      secret: '',
      enabled: true,
      eventTypes: ['run.completed', 'run.failed'],
      headers: [{ key: 'Authorization', value: 'Bearer token' }],
    });
    expect(unchanged.dirty).toBe(false);
    expect(unchanged.changedFields).toEqual([]);

    const changed = computeWebhookDiff(SAMPLE_ROW, {
      name: '值班群告警 v2',
      url: SAMPLE_ROW.url,
      secret: 'whsec_newsecret',
      enabled: false,
      eventTypes: ['run.failed'],
      headers: [{ key: 'Authorization', value: 'Bearer token' }],
    });
    expect(changed.dirty).toBe(true);
    expect(changed.willChangeSecret).toBe(true);
    expect(changed.changedFields).toEqual(['name', 'enabled', 'events']);
  });
});
