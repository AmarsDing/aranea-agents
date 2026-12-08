import { i18n as workflowI18n } from '../../i18n';
import type { MemoryFact } from './types';

export type MemoryDomainFilter = 'all' | 'text' | 'code' | 'multimodal';
export type MemoryDomain = 'text' | 'code' | 'multimodal';
export type MemoryModality = 'text' | 'code' | 'image' | 'audio' | 'video' | 'document' | 'mixed';

export type CodeExperienceMeta = {
  repo?: string;
  branch?: string;
  commit_sha?: string;
  version_range?: string;
  task_type?: string;
  coding_task_id?: string;
  file_paths?: string[];
  symbols?: string[];
  error_signature?: string;
  root_cause?: string;
  verification_status?: string;
  verification_cmd?: string;
};

export type MediaAttachmentMeta = {
  artifact_id?: string;
  type?: string;
  mime?: string;
  sha256?: string;
  bytes?: number;
  index?: number;
  caption_model?: string;
  caption_version?: number;
};

export type FactMetadataEnvelope = {
  schema_version?: number;
  modality?: MemoryModality;
  domain?: MemoryDomain;
  embedder_epoch?: string;
  trust_tier?: string;
  origin_channel?: string;
  lifecycle?: string;
  code?: CodeExperienceMeta;
  media?: MediaAttachmentMeta[];
};

const CODE_KINDS = new Set([
  'code_fix',
  'code_feature',
  'code_pitfall',
  'code_architecture',
  'case_fix',
  'case_feature',
]);

const MULTIMODAL_KINDS = new Set(['visual_observation', 'visual_entity', 'media_transcript']);

export function parseFactMetadataEnvelope(raw?: string | null): FactMetadataEnvelope {
  if (!raw || !raw.trim() || raw.trim() === '{}') {
    return {};
  }
  try {
    const parsed = JSON.parse(raw) as FactMetadataEnvelope;
    return parsed && typeof parsed === 'object' ? parsed : {};
  } catch {
    return {};
  }
}

export function resolveFactDomain(fact: Pick<MemoryFact, 'fact_kind' | 'metadata_json'>): MemoryDomain {
  const env = parseFactMetadataEnvelope(fact.metadata_json);
  if (env.domain === 'code' || env.domain === 'multimodal' || env.domain === 'text') {
    return env.domain;
  }
  const kind = (fact.fact_kind || '').trim().toLowerCase();
  if (CODE_KINDS.has(kind) || env.code) {
    return 'code';
  }
  if (MULTIMODAL_KINDS.has(kind) || (Array.isArray(env.media) && env.media.length > 0)) {
    return 'multimodal';
  }
  return 'text';
}

export function resolveFactModality(fact: Pick<MemoryFact, 'fact_kind' | 'metadata_json'>): MemoryModality {
  const env = parseFactMetadataEnvelope(fact.metadata_json);
  if (env.modality) {
    return env.modality;
  }
  const domain = resolveFactDomain(fact);
  if (domain === 'code') return 'code';
  if (domain === 'multimodal') {
    const firstType = env.media?.[0]?.type;
    if (firstType === 'audio' || firstType === 'video' || firstType === 'document' || firstType === 'image') {
      return firstType;
    }
    return fact.fact_kind === 'media_transcript' ? 'mixed' : 'image';
  }
  return 'text';
}

export function filterFactsByDomain(rows: MemoryFact[], filter: MemoryDomainFilter): MemoryFact[] {
  if (filter === 'all') {
    return rows;
  }
  return rows.filter((row) => resolveFactDomain(row) === filter);
}

export function domainBadgeMeta(domain: MemoryDomain): { label: string; icon: string; color: string } {
  switch (domain) {
    case 'code':
      return { label: workflowI18n.global.t('memMetadata.coding'), icon: 'code', color: 'info' };
    case 'multimodal':
      return { label: workflowI18n.global.t('memMetadata.multimodal'), icon: 'perm_media', color: 'secondary' };
    default:
      return { label: workflowI18n.global.t('memMetadata.text'), icon: 'article', color: 'blue-grey' };
  }
}

export function formatMediaBytes(bytes?: number): string {
  const n = Number(bytes) || 0;
  if (n <= 0) return '—';
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KiB`;
  return `${(n / (1024 * 1024)).toFixed(2)} MiB`;
}
