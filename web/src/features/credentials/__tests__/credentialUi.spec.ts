import { describe, expect, it } from 'vitest';
import {
  computeCredentialDiff,
  credentialVerdictTone,
  formatFullCredentialTime,
  isSafeHttpUrl,
  normalizeSiteInput,
  parseBitwardenPreview,
  secretKindIcon,
} from '../credentialUi';
import { emptyCredentialForm, type CredentialRow } from '../types';

const SAMPLE_ROW: CredentialRow = {
  id: 'cred-1',
  workspace_id: 'ws-1',
  name: 'Gemini API Key',
  site: 'aistudio.google.com',
  url: 'https://aistudio.google.com/apikey',
  username: 'dev@example.com',
  secret_kind: 'token',
  sensitivity: 'normal',
  note: 'Auto injected for coding tools',
  created_at: '2026-11-21T10:42:00Z',
  updated_at: '2026-11-21T10:42:00Z',
};

describe('credentialUi helpers', () => {
  it('normalizes pasted URLs and hosts into lowercase hostnames', () => {
    expect(normalizeSiteInput('https://AIStudio.Google.com/apikey?tab=1')).toBe('aistudio.google.com');
    expect(normalizeSiteInput('  github.com/org/repo  ')).toBe('github.com');
    expect(normalizeSiteInput('   ')).toBe('');
  });

  it('validates safe http/https URLs only', () => {
    expect(isSafeHttpUrl('https://github.com/login')).toBe(true);
    expect(isSafeHttpUrl('http://localhost:8080/login')).toBe(true);
    expect(isSafeHttpUrl('javascript:alert(1)')).toBe(false);
    expect(isSafeHttpUrl('not-a-url')).toBe(false);
    expect(isSafeHttpUrl('')).toBe(false);
  });

  it('maps secret kinds and verdicts to consistent icons and tones', () => {
    expect(secretKindIcon('password')).toBe('password');
    expect(secretKindIcon('token')).toBe('vpn_key');
    expect(secretKindIcon('cookie')).toBe('cookie');

    expect(credentialVerdictTone('allowed')).toBe('ok');
    expect(credentialVerdictTone('failed')).toBe('watch');
    expect(credentialVerdictTone('denied_sensitivity')).toBe('alert');
  });

  it('computes edit diff and dirty state accurately', () => {
    const cleanForm = {
      name: SAMPLE_ROW.name,
      site: SAMPLE_ROW.site,
      url: SAMPLE_ROW.url,
      username: SAMPLE_ROW.username,
      secret_kind: SAMPLE_ROW.secret_kind,
      sensitivity: SAMPLE_ROW.sensitivity,
      note: SAMPLE_ROW.note,
      secret: '',
    };
    expect(computeCredentialDiff(SAMPLE_ROW, cleanForm)).toEqual({
      changedFields: [],
      willRotate: false,
      dirty: false,
    });

    const edited = computeCredentialDiff(SAMPLE_ROW, {
      ...cleanForm,
      name: 'Gemini Prod Key',
      sensitivity: 'high',
      secret: 'new-secret-value',
    });
    expect(edited.changedFields).toEqual(['name', 'sensitivity']);
    expect(edited.willRotate).toBe(true);
    expect(edited.dirty).toBe(true);

    const emptyCreate = computeCredentialDiff(null, emptyCredentialForm());
    expect(emptyCreate.dirty).toBe(false);
  });

  it('previews Bitwarden export JSON safely without touching secrets', () => {
    expect(parseBitwardenPreview('')).toEqual({ state: 'empty' });
    expect(parseBitwardenPreview('{bad json')).toEqual({ state: 'invalid' });
    expect(parseBitwardenPreview('{"foo": 1}')).toEqual({ state: 'invalid' });

    const preview = parseBitwardenPreview(
      JSON.stringify({
        items: [
          { type: 1, name: 'GitHub', login: { uris: [{ uri: 'https://github.com/login' }] } },
          { type: 2, name: 'Secure Note' },
          { type: 1, name: 'Google AI', login: { uris: [{ uri: 'https://aistudio.google.com/apikey' }] } },
        ],
      }),
    );
    expect(preview).toEqual({
      state: 'ready',
      totalItems: 3,
      loginCount: 2,
      sampleSites: ['github.com', 'aistudio.google.com'],
      extraSiteCount: 0,
    });
  });

  it('formats full timestamp or returns dash for empty input', () => {
    expect(formatFullCredentialTime('')).toBe('—');
    expect(formatFullCredentialTime(SAMPLE_ROW.created_at)).toMatch(/^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}$/);
  });
});
