// web/src/features/evaluation/__tests__/useAddToEvalDataset.spec.ts
//
// P3-2：rubric 写入 metadata_json 的契约测试——适配层 ParseCaseMetadata 按
// `rubric` 键解析并映射为框架 EvalCase.Rubrics（llm_as_judge），前端必须保证
// 键名与扁平结构（source/task_id/session_id 与 rubric 同级）稳定。
import { describe, it, expect, vi, beforeEach } from 'vitest';
import type { useEvaluationStore } from '../../../stores/evaluation';

const notify = vi.fn();
vi.mock('quasar', () => ({
  useQuasar: () => ({ notify }),
}));
vi.mock('vue-i18n', () => ({
  useI18n: () => ({ t: (key: string) => key }),
}));

const evaluationStoreMock = vi.hoisted(() => ({
  loadDatasets: vi.fn(async () => ({ items: [{ id: 'ds-1', name: 'D', case_count: 1 }], total: 1 })),
  addDataset: vi.fn(async () => ({ id: 'ds-new' })),
  importCases: vi.fn<ReturnType<typeof useEvaluationStore>['importCases']>().mockResolvedValue(1),
}));
vi.mock('../../../stores/evaluation', () => ({ useEvaluationStore: () => evaluationStoreMock }));

import { useAddToEvalDataset } from '../useAddToEvalDataset';

function lastImportedCase(): Record<string, string> {
  const call = evaluationStoreMock.importCases.mock.calls.at(-1);
  expect(call).toBeTruthy();
  const arr = JSON.parse(String(call?.[1])) as Record<string, string>[];
  expect(arr).toHaveLength(1);
  return arr[0]!;
}

describe('useAddToEvalDataset', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('writes rubric into metadata_json alongside chat source meta', async () => {
    const c = useAddToEvalDataset();
    await c.openWith({ input: 'q', expected_output: 'a', source_task_id: 't1', source_session_id: 's1' });
    c.rubric.value = '回答必须包含引用来源';
    expect(await c.submit()).toBe(true);

    const caseObj = lastImportedCase();
    expect(caseObj.input).toBe('q');
    const meta = JSON.parse(caseObj.metadata_json ?? '{}') as Record<string, unknown>;
    expect(meta).toEqual({ source: 'chat', task_id: 't1', session_id: 's1', rubric: '回答必须包含引用来源' });
  });

  it('omits rubric key when rubric is blank', async () => {
    const c = useAddToEvalDataset();
    await c.openWith({ input: 'q', expected_output: 'a', source_task_id: 't1' });
    c.rubric.value = '   ';
    expect(await c.submit()).toBe(true);

    const meta = JSON.parse(lastImportedCase().metadata_json ?? '{}') as Record<string, unknown>;
    expect(meta).toEqual({ source: 'chat', task_id: 't1' });
    expect('rubric' in meta).toBe(false);
  });

  it('writes metadata_json with rubric only when no source meta', async () => {
    const c = useAddToEvalDataset();
    await c.openWith({ input: 'q', expected_output: '' });
    c.rubric.value = 'score by helpfulness';
    expect(await c.submit()).toBe(true);

    const meta = JSON.parse(lastImportedCase().metadata_json ?? '{}') as Record<string, unknown>;
    expect(meta).toEqual({ rubric: 'score by helpfulness' });
  });

  it('resets rubric on each openWith', async () => {
    const c = useAddToEvalDataset();
    await c.openWith({ input: 'q1', expected_output: '' });
    c.rubric.value = 'r1';
    await c.openWith({ input: 'q2', expected_output: '' });
    expect(c.rubric.value).toBe('');
  });

  it('blocks team tasks from becoming eval cases', async () => {
    const c = useAddToEvalDataset();
    await c.openWith({ input: 'q', expected_output: 'a', is_team: true });
    expect(c.open.value).toBe(false);
    expect(notify).toHaveBeenCalledWith({ type: 'warning', message: 'evaluationPage.addCaseTeamBlocked' });
    expect(evaluationStoreMock.loadDatasets).not.toHaveBeenCalled();
  });

  it('handles badcase from trace: clears expectedOutput, prefills rubric and Badcases dataset name, and records trace badcase metadata', async () => {
    evaluationStoreMock.loadDatasets.mockResolvedValueOnce({
      items: [{ id: 'ds-general', name: 'Golden QA', case_count: 5 }],
      total: 1,
    });
    const c = useAddToEvalDataset();
    await c.openWith({
      input: 'broken prompt',
      expected_output: 'hallucinated error output',
      source_trace_id: 'tr-901',
      badcase: true,
      default_rubric: 'Must not timeout on tool invocation',
    });

    expect(c.expectedOutput.value).toBe('');
    expect(c.rubric.value).toBe('Must not timeout on tool invocation');
    expect(c.mode.value).toBe('new');
    expect(c.newDatasetName.value).toBe('Badcases');

    expect(await c.submit()).toBe(true);
    expect(evaluationStoreMock.addDataset).toHaveBeenCalledWith({ name: 'Badcases' });

    const caseObj = lastImportedCase();
    expect(caseObj.input).toBe('broken prompt');
    expect(caseObj.expected_output).toBe('');
    const meta = JSON.parse(caseObj.metadata_json ?? '{}') as Record<string, unknown>;
    expect(meta).toEqual({
      source: 'trace',
      trace_id: 'tr-901',
      badcase: true,
      rubric: 'Must not timeout on tool invocation',
    });
  });

  it('auto-selects existing Badcases dataset when badcase is true and Badcases dataset already exists', async () => {
    evaluationStoreMock.loadDatasets.mockResolvedValueOnce({
      items: [
        { id: 'ds-1', name: 'General', case_count: 3 },
        { id: 'ds-bad', name: 'Online Badcases', case_count: 8 },
      ],
      total: 2,
    });
    const c = useAddToEvalDataset();
    await c.openWith({
      input: 'query',
      expected_output: 'bad answer',
      source_trace_id: 'tr-902',
      badcase: true,
    });

    expect(c.mode.value).toBe('existing');
    expect(c.datasetId.value).toBe('ds-bad');
    expect(c.expectedOutput.value).toBe('');
  });
});
