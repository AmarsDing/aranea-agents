import { describe, expect, it, vi, beforeEach } from 'vitest';
import { setActivePinia, createPinia } from 'pinia';
import { ref } from 'vue';
import {
  definitionToJSON,
  definitionTopologyOverwriteKey,
  parseDefinition,
  resetDefinition,
  validateTeamDefinition,
} from '../../../components/teams/teamUtils';
import { buildGraphFromDefinition } from '../graphUtils';
import { useTeamsStore } from '../../../stores/teams';
import { useTeamsBulk } from '../useTeamsBulk';
import type { Team, TeamDefinition } from '../types';

const bulkApi = vi.hoisted(() => ({
  retryTeam: vi.fn(),
  archiveTeam: vi.fn(),
  deleteTeam: vi.fn(),
  listTeams: vi.fn(async () => []),
  listTeamsPaged: vi.fn(async () => ({ items: [], total: 0 })),
  getTeam: vi.fn(),
  createTeam: vi.fn(),
  updateTeam: vi.fn(),
  duplicateTeam: vi.fn(),
  listTeamRuns: vi.fn(async () => []),
  listTeamRunSteps: vi.fn(async () => []),
  getTeamRun: vi.fn(),
  getTeamRunSummary: vi.fn(),
  runTeamTest: vi.fn(),
  subscribeTeamRunEventsWs: vi.fn(),
  findActiveTeamRun: vi.fn(),
}));

vi.mock('../api', () => bulkApi);

function makeTeam(id: string, overrides: Partial<Team> = {}): Team {
  return {
    id,
    team_key: id,
    display_name: `Team ${id}`,
    status: 'pending',
    is_default: false,
    definition_json: '{}',
    app_name: id,
    linked_graph_id: '',
    has_active_run: false,
    taxonomy_industry_id: '',
    readonly: false,
    created_at: '',
    updated_at: '',
    deleted_at: '',
    ...overrides,
  };
}

describe('Team frontend audit fixes', () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    vi.clearAllMocks();
  });

  it('resetDefinition removes arbitrary extra keys to prevent cross-team contamination', () => {
    const def = {
      ...parseDefinition(
        makeTeam('t1', {
          definition_json: JSON.stringify({
            mode: 'sequential',
            source: 'custom',
            enable_checkpoint: false,
            shared_project_workspace: true,
            custom_extra_key: 'leak-me',
          }),
        }),
      ),
    } as TeamDefinition & Record<string, unknown>;

    resetDefinition(def);
    expect(def.source).toBeUndefined();
    expect(def.enable_checkpoint).toBe(true);
    expect((def as Record<string, unknown>).shared_project_workspace).toBeUndefined();
    expect((def as Record<string, unknown>).custom_extra_key).toBeUndefined();
  });

  it('parseDefinition does not fabricate critic_loop when absent', () => {
    const def = parseDefinition(
      makeTeam('t-custom', {
        definition_json: JSON.stringify({
          mode: 'sequential',
          source: 'custom',
          members: [{ agent_id: 'a1', role: 'worker', name: 'W1', enabled: true, sort_order: 1 }],
        }),
      }),
    );
    expect(def.critic_loop).toBeUndefined();
  });

  it('definitionToJSON explicitly persists enable_checkpoint default true and explicit false', () => {
    const def = parseDefinition(makeTeam('t1', { definition_json: JSON.stringify({ mode: 'sequential', members: [] }) }));
    const parsedDefault = JSON.parse(definitionToJSON(def)) as { enable_checkpoint?: boolean };
    expect(parsedDefault.enable_checkpoint).toBe(true);

    def.enable_checkpoint = false;
    const parsedFalse = JSON.parse(definitionToJSON(def)) as { enable_checkpoint?: boolean };
    expect(parsedFalse.enable_checkpoint).toBe(false);
  });

  it('definitionTopologyOverwriteKey changes when task_prompt, failure_policy, or critic_loop changes', () => {
    const base: TeamDefinition = {
      version: 2,
      description: '',
      mode: 'sequential',
      max_concurrency: 2,
      timeout_seconds: 600,
      loop_max_iterations: 0,
      members: [{ agent_id: 'a1', role: 'worker', name: 'W1', task_prompt: 'v1', enabled: true, sort_order: 1 }],
    };
    const k0 = definitionTopologyOverwriteKey(base);
    const kPrompt = definitionTopologyOverwriteKey({
      ...base,
      members: [{ ...base.members[0], task_prompt: 'v2' }],
    });
    const kPolicy = definitionTopologyOverwriteKey({
      ...base,
      failure_policy: { default: 'skip' },
    });
    const kCritic = definitionTopologyOverwriteKey({
      ...base,
      critic_loop: { max_iterations: 4, score_threshold: 0.9 },
    });
    expect(kPrompt).not.toBe(k0);
    expect(kPolicy).not.toBe(k0);
    expect(kCritic).not.toBe(k0);
  });

  it('validateTeamDefinition still checks preset role/mode when preview graph is populated', () => {
    const def = parseDefinition(
      makeTeam('t-preset-bad', {
        definition_json: JSON.stringify({
          mode: 'critic_loop',
          members: [{ agent_id: 'a1', role: 'worker', name: 'W1', enabled: true, sort_order: 1 }],
        }),
      }),
    );
    // parseDefinition populates preview graph (layout='critic_loop'), validation must NOT skip it.
    expect(def.graph?.nodes?.length).toBeGreaterThan(0);
    expect(validateTeamDefinition(def)).not.toBeNull();
  });

  it('buildGraphFromDefinition emits no dangling join edges for single-member parallel and deduplicates member IDs', () => {
    const singleParallel = buildGraphFromDefinition({
      version: 2,
      description: '',
      mode: 'parallel',
      max_concurrency: 2,
      timeout_seconds: 600,
      loop_max_iterations: 0,
      members: [{ agent_id: 'a1', role: 'worker', name: 'W1', enabled: true, sort_order: 10 }],
    });
    expect(singleParallel.nodes.some((n) => n.id === 'join')).toBe(false);
    expect(singleParallel.edges.some((e) => e.source === 'join' || e.target === 'join')).toBe(false);

    const dupSort = buildGraphFromDefinition({
      version: 2,
      description: '',
      mode: 'sequential',
      max_concurrency: 2,
      timeout_seconds: 600,
      loop_max_iterations: 0,
      members: [
        { agent_id: 'a1', role: 'worker', name: 'W1', enabled: true, sort_order: 10 },
        { agent_id: 'a2', role: 'worker', name: 'W2', enabled: true, sort_order: 10 },
      ],
    });
    const nodeIds = dupSort.nodes.map((n) => n.id);
    expect(new Set(nodeIds).size).toBe(nodeIds.length);
  });

  it('useTeamsBulk runs only eligible rows and keeps only failed IDs on partial failure', async () => {
    const rows = ref<Team[]>([
      makeTeam('t-arch', { status: 'archived' }),
      makeTeam('t-done', { status: 'completed' }),
      makeTeam('t-pf', { status: 'partial_failure' }),
      makeTeam('t-def', { status: 'pending', is_default: true }),
    ]);
    const bulk = useTeamsBulk(rows, async () => {});
    bulk.toggleAll(true);

    // Archive must skip already-archived, partial_failure? Wait: completed + partial_failure are archivable, archived is NOT.
    await bulk.run('archive');
    expect(bulkApi.archiveTeam.mock.calls.map((c) => c[0])).toEqual(['t-done', 't-pf']);

    // Retry must include partial_failure and skip non-retryable.
    bulk.toggleAll(true);
    await bulk.run('retry');
    expect(bulkApi.retryTeam.mock.calls.map((c) => c[0])).toEqual(['t-pf']);

    // Delete must skip default team and retain only failed ID on partial failure.
    bulkApi.deleteTeam
      .mockResolvedValueOnce(undefined)
      .mockRejectedValueOnce(new Error('cannot delete'))
      .mockResolvedValueOnce(undefined);
    bulk.toggleAll(true);
    await bulk.run('delete');
    expect(bulkApi.deleteTeam.mock.calls.map((c) => c[0])).toEqual(['t-arch', 't-done', 't-pf']);
    expect([...bulk.selectedIds.value]).toEqual(['t-done']);
  });

  it('useTeamsStore.upsertRun merges non-empty fields instead of wiping metrics', () => {
    const store = useTeamsStore();
    store.upsertRun({
      id: 'run-1',
      team_id: 't1',
      session_id: 's1',
      message_id: 'm1',
      mode: 'parallel',
      status: 'running',
      input_preview: 'hello world',
      output_preview: 'partial',
      token_in: 120,
      token_out: 45,
      cost_micro_usd: 500,
      duration_ms: 1200,
      error_message: '',
      topology_json: '{}',
      graph_execution_id: 'g1',
      trace_id: 'tr1',
      started_at: '2026-01-01T00:00:00Z',
      finished_at: '',
      created_at: '2026-01-01T00:00:00Z',
      updated_at: '2026-01-01T00:00:00Z',
    });
    // Sparse WS update with zeroed metrics & empty previews
    store.upsertRun({
      id: 'run-1',
      team_id: 't1',
      session_id: 's1',
      message_id: '',
      mode: '',
      status: 'success',
      input_preview: '',
      output_preview: '',
      token_in: 0,
      token_out: 0,
      cost_micro_usd: 0,
      duration_ms: 0,
      error_message: '',
      topology_json: '',
      graph_execution_id: '',
      trace_id: '',
      started_at: '',
      finished_at: '2026-01-01T00:01:00Z',
      created_at: '',
      updated_at: '2026-01-01T00:01:00Z',
    });
    const run = store.runs[0];
    expect(run.status).toBe('success');
    expect(run.mode).toBe('parallel');
    expect(run.input_preview).toBe('hello world');
    expect(run.token_in).toBe(120);
    expect(run.duration_ms).toBe(1200);
    expect(run.finished_at).toBe('2026-01-01T00:01:00Z');
  });
});
