import { describe, expect, it } from 'vitest';
import type { MemoryFact } from '../types';
import {
  filterFactsByDomain,
  formatMediaBytes,
  parseFactMetadataEnvelope,
  resolveFactDomain,
  resolveFactModality,
} from '../memoryModality';

function makeFact(overrides: Partial<MemoryFact>): MemoryFact {
  return {
    id: 'f-1',
    scope_type: 'user',
    scope_id: 'u-1',
    workspace_id: 'ws-1',
    user_id: 'u-1',
    team_id: '',
    agent_id: 'ag-1',
    statement: 'sample',
    details_markdown: '',
    fact_kind: 'preference',
    tags_json: '[]',
    confidence: 0.9,
    importance: 0.7,
    use_count: 0,
    hit_count: 0,
    recalled_count: 0,
    injected_count: 0,
    cited_count: 0,
    positive_feedback_count: 0,
    negative_feedback_count: 0,
    conflict_count: 0,
    source_kind: 'auto_memory',
    source_episode_id: '',
    source_session_id: '',
    source_message_id: '',
    version: 1,
    status: 'active',
    pii_flag: false,
    pii_types: [],
    quality_score: 0.8,
    created_at: '2026-11-30T00:00:00Z',
    updated_at: '2026-11-30T00:00:00Z',
    ...overrides,
  };
}

describe('memoryModality unified domain helpers', () => {
  it('classifies text, code, and multimodal facts from kind and metadata envelope', () => {
    const textFact = makeFact({ fact_kind: 'preference' });
    const codeFact = makeFact({
      id: 'f-code',
      fact_kind: 'code_fix',
      metadata_json: JSON.stringify({
        modality: 'code',
        domain: 'code',
        code: { repo: 'aranea-agents', verification_status: 'passed' },
      }),
    });
    const mediaFact = makeFact({
      id: 'f-media',
      fact_kind: 'visual_observation',
      metadata_json: JSON.stringify({
        modality: 'image',
        domain: 'multimodal',
        media: [{ artifact_id: 'art-1', type: 'image', mime: 'image/png', bytes: 2048 }],
      }),
    });

    expect(resolveFactDomain(textFact)).toBe('text');
    expect(resolveFactModality(textFact)).toBe('text');

    expect(resolveFactDomain(codeFact)).toBe('code');
    expect(resolveFactModality(codeFact)).toBe('code');

    expect(resolveFactDomain(mediaFact)).toBe('multimodal');
    expect(resolveFactModality(mediaFact)).toBe('image');

    const rows = [textFact, codeFact, mediaFact];
    expect(filterFactsByDomain(rows, 'all')).toHaveLength(3);
    expect(filterFactsByDomain(rows, 'code').map((r) => r.id)).toEqual(['f-code']);
    expect(filterFactsByDomain(rows, 'multimodal').map((r) => r.id)).toEqual(['f-media']);
    expect(filterFactsByDomain(rows, 'text').map((r) => r.id)).toEqual(['f-1']);
  });

  it('safely handles malformed metadata_json and formats byte sizes', () => {
    expect(parseFactMetadataEnvelope('{bad json')).toEqual({});
    expect(parseFactMetadataEnvelope('')).toEqual({});
    expect(formatMediaBytes(0)).toBe('—');
    expect(formatMediaBytes(2048)).toBe('2.0 KiB');
    expect(formatMediaBytes(2 * 1024 * 1024)).toBe('2.00 MiB');
  });
});
