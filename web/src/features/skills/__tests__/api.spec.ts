/**
 * skills api.ts 映射测试（R-1 回归：getSkillHealth 曾漏映射
 * routed_count_7d/loaded_count_7d/routed_count_30d/loaded_count_30d——
 * proto 字段 13-16 已返回，mapper 漏抄导致运行时 undefined，
 * SkillHealthCard「路由命中率」恒显示 "-"）。
 */
import { describe, expect, it, vi, beforeEach } from 'vitest';

const { mockGetSkillHealth, mockKratosGet, mockKratosPost } = vi.hoisted(() => ({
  mockGetSkillHealth: vi.fn(),
  mockKratosGet: vi.fn(),
  mockKratosPost: vi.fn(),
}));
vi.mock('../../../services', () => ({
  createSkillService: () => ({ GetSkillHealth: mockGetSkillHealth }),
  createSkillIntelligenceService: () => ({}),
  createSkillEvolutionSuggestionService: () => ({}),
  kratosApi: { get: mockKratosGet, post: mockKratosPost },
}));

import { applySkillImport, getSkillHealth, getSkillImportJob, refineSkillConflictGroup } from '../api';

describe('getSkillHealth', () => {
  beforeEach(() => {
    mockGetSkillHealth.mockReset();
  });

  it('映射全部 7d/30d 统计字段，含路由命中分子/分母（snake_case）', async () => {
    mockGetSkillHealth.mockResolvedValue({
      skill_id: 's1',
      total_invocations_7d: 10,
      success_count_7d: 8,
      success_rate_7d: 0.8,
      p95_duration_ms_7d: 120,
      total_invocations_30d: 40,
      success_count_30d: 30,
      success_rate_30d: 0.75,
      p95_duration_ms_30d: 150,
      route_hit_rate_7d: 0.5,
      route_hit_rate_30d: 0.4,
      routed_count_7d: 5,
      loaded_count_7d: 3,
      routed_count_30d: 16,
      loaded_count_30d: 12,
      daily_metrics: [],
    });
    const out = await getSkillHealth('s1');
    expect(mockGetSkillHealth).toHaveBeenCalledTimes(1);
    expect(mockGetSkillHealth).toHaveBeenCalledWith({ skillId: 's1' });
    expect(out).toMatchObject({
      skill_id: 's1',
      route_hit_rate_7d: 0.5,
      route_hit_rate_30d: 0.4,
      routed_count_7d: 5,
      loaded_count_7d: 3,
      routed_count_30d: 16,
      loaded_count_30d: 12,
    });
  });

  it('兼容 camelCase 响应键', async () => {
    mockGetSkillHealth.mockResolvedValue({
      skillId: 's2',
      routeHitRate7d: 0.6,
      routedCount7d: 7,
      loadedCount7d: 4,
      routedCount30d: 20,
      loadedCount30d: 9,
    });
    const out = await getSkillHealth('s2');
    expect(out).toMatchObject({
      skill_id: 's2',
      route_hit_rate_7d: 0.6,
      routed_count_7d: 7,
      loaded_count_7d: 4,
      routed_count_30d: 20,
      loaded_count_30d: 9,
    });
  });

  it('路由统计字段缺失时兜底 0（不为 undefined）', async () => {
    mockGetSkillHealth.mockResolvedValue({ skill_id: 's3' });
    const out = await getSkillHealth('s3');
    expect(out.routed_count_7d).toBe(0);
    expect(out.loaded_count_7d).toBe(0);
    expect(out.routed_count_30d).toBe(0);
    expect(out.loaded_count_30d).toBe(0);
    expect(out.daily_metrics).toEqual([]);
  });
});

describe('skill import camelCase → snake_case mapping', () => {
  beforeEach(() => {
    mockKratosGet.mockReset();
    mockKratosPost.mockReset();
  });

  it('maps camelCase GetSkillImportJob response and defaults omitted arrays', async () => {
    mockKratosGet.mockResolvedValue({
      data: {
        jobId: 'job-1',
        status: 'completed',
        validationStatus: 'pass',
        storageRoot: '/root/.config/Aranea/skills',
        candidates: [
          {
            candidateId: 'cand-1',
            name: 'Demo',
            slug: 'demo',
            description: 'desc',
            bodyPreview: '# Demo',
            targetDir: '/root/.config/Aranea/skills/demo',
            validationStatus: 'pass',
            statusIcon: 'check_circle',
          },
        ],
        conflictGroups: [
          {
            groupId: 'grp-1',
            highestSimilarityScore: 0.86,
            metrics: {
              similarityScore: 0.86,
              nameSimilarity: 0.9,
              descriptionSimilarity: 0.8,
              bodySimilarity: 0.7,
              triggerSimilarity: 0.5,
              toolSimilarity: 0.4,
              conflictRisk: 'high',
              recommendation: 'suggest_refine',
              confidence: 0.92,
            },
            reason: 'similar',
            candidateIds: ['cand-1'],
            existingSkills: [{ id: 'sk-1', name: 'Old', slug: 'old', version: '1.0.0', bodyPreview: '...' }],
            canRefine: true,
          },
        ],
      },
    });
    const job = await getSkillImportJob('job-1');
    expect(job.job_id).toBe('job-1');
    expect(job.validation_status).toBe('pass');
    expect(job.storage_root).toBe('/root/.config/Aranea/skills');
    expect(job.candidates[0]).toMatchObject({
      candidate_id: 'cand-1',
      validation_status: 'pass',
      warnings: [],
      blocks: [],
    });
    expect(job.conflict_groups[0]).toMatchObject({
      group_id: 'grp-1',
      highest_similarity_score: 0.86,
      can_refine: true,
      evidence: [],
      candidate_ids: ['cand-1'],
    });
    expect(job.conflict_groups[0]?.metrics.conflict_risk).toBe('high');
  });

  it('maps camelCase Refine and Apply responses', async () => {
    mockKratosPost.mockResolvedValueOnce({
      data: {
        mergedName: 'Merged',
        mergedDescription: 'Merged desc',
        mergedBody: '# Merged',
        mergedTags: [{ name: 'ops', source: 'user' }],
        sourceCandidateIds: ['cand-1'],
        sourceExistingSkillIds: ['sk-1'],
      },
    });
    const refined = await refineSkillConflictGroup('job-1', 'grp-1', {});
    expect(refined).toMatchObject({
      merged_name: 'Merged',
      merged_body: '# Merged',
      source_candidate_ids: ['cand-1'],
      source_existing_skill_ids: ['sk-1'],
    });

    mockKratosPost.mockResolvedValueOnce({
      data: {
        createdSkillIds: ['sk-new'],
        skippedCandidateIds: [],
        message: 'ok',
      },
    });
    const applied = await applySkillImport('job-1', [{ candidate_id: 'cand-1', action: 'import_passed' }]);
    expect(applied).toEqual({
      created_skill_ids: ['sk-new'],
      skipped_candidate_ids: [],
      message: 'ok',
    });
  });
});
