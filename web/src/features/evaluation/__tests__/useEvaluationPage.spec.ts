import { beforeEach, describe, expect, it, vi } from 'vitest';
import { defineComponent, nextTick, ref } from 'vue';
import { mount } from '@vue/test-utils';
import type { EvalDataset, EvalRun } from '../types';

const notify = vi.fn();
const loadAgentOptions = vi.fn();
const loadDatasets = vi.fn();
const addDataset = vi.fn();
const loadRuns = vi.fn();
const startRun = vi.fn();
const startExperiment = vi.fn();
const loadAgentTrend = vi.fn();
const loadJudgeDivergence = vi.fn();
const loadFailureGroups = vi.fn();
const loadPreferences = vi.fn();
const saveCase = vi.fn();
const importCases = vi.fn();
const submitPreference = vi.fn();
const promptMock = vi.fn().mockResolvedValue(null);

const datasetsRef = ref<EvalDataset[]>([]);
const runsRef = ref<EvalRun[]>([]);
const runsTotalRef = ref(0);
const loadingRef = ref(false);
const agentOptionsRef = ref<{ label: string; value: string }[]>([{ label: 'Alpha', value: 'agent-1' }]);

vi.mock('quasar', () => ({
  useQuasar: () => ({ notify }),
}));

vi.mock('vue-i18n', async (importOriginal) => ({
  ...(await importOriginal<typeof import('vue-i18n')>()),
  useI18n: () => ({ t: (k: string) => k }),
}));

vi.mock('../../../composables/useAppConfirm', () => ({
  confirm: vi.fn().mockResolvedValue(true),
}));

vi.mock('../../../composables/useAppPrompt', () => ({
  prompt: (...args: unknown[]) => promptMock(...args),
}));

vi.mock('../useEvaluationGate', () => ({
  useEvaluationGate: () => ({
    gateOpen: ref(false),
    gateLoading: ref(false),
    gateSaving: ref(false),
    gateForm: ref({}),
    openGate: vi.fn(),
    saveGate: vi.fn(),
  }),
}));

vi.mock('../../monitor/useMonitorRunNavigation', () => ({
  useMonitorRunNavigation: () => ({ openMonitorTab: vi.fn() }),
}));

vi.mock('../../../stores/evaluation', () => ({
  useEvaluationStore: () => ({
    datasets: datasetsRef,
    runs: runsRef,
    runsTotal: runsTotalRef,
    loading: loadingRef,
    agentOptions: agentOptionsRef,
    loadAgentOptions,
    loadDatasets,
    addDataset,
    loadRuns,
    startRun,
    startExperiment,
    loadAgentTrend,
    loadJudgeDivergence,
    loadFailureGroups,
    loadPreferences,
    saveCase,
    importCases,
    submitPreference,
  }),
}));

import { useEvaluationPage } from '../useEvaluationPage';

function mountComposable() {
  let exposed!: ReturnType<typeof useEvaluationPage>;
  const Comp = defineComponent({
    setup() {
      exposed = useEvaluationPage();
      return () => null;
    },
  });
  const wrapper = mount(Comp);
  return { wrapper, exposed };
}

async function flushPromises() {
  await Promise.resolve();
  await Promise.resolve();
  await nextTick();
}

describe('useEvaluationPage', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    datasetsRef.value = [{ id: 'ds-1', name: 'DS1', description: '', case_count: 2 } as EvalDataset];
    runsRef.value = [];
    runsTotalRef.value = 0;
    loadAgentOptions.mockResolvedValue(agentOptionsRef.value);
    loadDatasets.mockImplementation(async () => ({ items: datasetsRef.value, total: datasetsRef.value.length }));
    loadRuns.mockResolvedValue({ items: [], total: 0 });
    loadAgentTrend.mockResolvedValue([]);
    loadJudgeDivergence.mockResolvedValue({ annotated_total: 0, divergent_cases: [], threshold: 0.7 });
    loadFailureGroups.mockResolvedValue({ groups: [], total_failed: 0 });
    loadPreferences.mockResolvedValue([]);
    startRun.mockResolvedValue({ id: 'run-1' });
  });

  it('forwards tools override on single-variant submitRun and loads auxiliary panels on mount', async () => {
    const { exposed, wrapper } = mountComposable();
    await flushPromises();

    // Initial mount loads failure groups and preferences for auto-selected dataset
    expect(loadFailureGroups).toHaveBeenCalledWith('ds-1', expect.anything());
    expect(loadPreferences).toHaveBeenCalledWith('ds-1');

    exposed.runForm.value.agent_id = 'agent-1';
    exposed.runForm.value.model = 'gpt-4o';
    exposed.runForm.value.tools = 'none';
    await exposed.submitRun();

    expect(startRun).toHaveBeenCalledTimes(1);
    expect(startRun).toHaveBeenCalledWith(
      expect.objectContaining({
        dataset_id: 'ds-1',
        agent_id: 'agent-1',
        model: 'gpt-4o',
        tools: 'none',
      }),
    );
    wrapper.unmount();
  });

  it('switches to and loads the newly created dataset in submitCreate', async () => {
    const { exposed, wrapper } = mountComposable();
    await flushPromises();
    loadRuns.mockClear();
    loadFailureGroups.mockClear();

    const ds2 = { id: 'ds-2', name: 'DS2', description: '', case_count: 0 } as EvalDataset;
    addDataset.mockResolvedValueOnce(ds2);
    datasetsRef.value = [ds2, ...datasetsRef.value];

    exposed.createForm.value = { name: 'DS2', description: '' };
    await exposed.submitCreate();
    await flushPromises();

    expect(exposed.selectedDatasetId.value).toBe('ds-2');
    expect(loadRuns).toHaveBeenCalledWith(expect.objectContaining({ dataset_id: 'ds-2' }));
    expect(loadFailureGroups).toHaveBeenCalledWith('ds-2', expect.anything());
    wrapper.unmount();
  });

  it('preserves metadata_json in saveCase and clears comparisons on dataset switch', async () => {
    const { exposed, wrapper } = mountComposable();
    await flushPromises();

    saveCase.mockResolvedValueOnce({
      id: 'c1',
      dataset_id: 'ds-1',
      input: 'edited input',
      expected_output: 'edited expected',
      metadata_json: '{"rubric":"keep me"}',
    });
    exposed.cases.value = [
      { id: 'c1', dataset_id: 'ds-1', input: 'orig', expected_output: 'exp', metadata_json: '{"rubric":"keep me"}' },
    ];
    exposed.startEditCase(exposed.cases.value[0]!);
    exposed.caseEditInput.value = 'edited input';
    exposed.caseEditExpected.value = 'edited expected';
    await exposed.saveCase();

    expect(saveCase).toHaveBeenCalledWith({
      dataset_id: 'ds-1',
      id: 'c1',
      input: 'edited input',
      expected_output: 'edited expected',
      metadata_json: '{"rubric":"keep me"}',
    });

    exposed.comparisons.value = [
      { run_id: 'r1', dataset_id: 'ds-1' } as never,
      { run_id: 'r2', dataset_id: 'ds-1' } as never,
    ];
    exposed.selectDataset('ds-2');
    expect(exposed.comparisons.value).toEqual([]);
    wrapper.unmount();
  });

  it('resets pinned dataset_version when runOpen closes and allows voting baseline', async () => {
    const { exposed, wrapper } = mountComposable();
    await flushPromises();

    exposed.runPinnedVersion({ id: 'v1', dataset_id: 'ds-1', version: 3, hash: 'abc', case_count: 2, created_at: '' });
    await flushPromises();
    expect(exposed.runOpen.value).toBe(true);
    expect(exposed.runForm.value.dataset_version_id).toBe('v1');
    expect(exposed.runForm.value.dataset_version).toBe(3);

    exposed.runOpen.value = false;
    await flushPromises();
    expect(exposed.runForm.value.dataset_version_id).toBe('');
    expect(exposed.runForm.value.dataset_version).toBe(0);

    promptMock.mockResolvedValueOnce('baseline is cleaner');
    submitPreference.mockResolvedValueOnce({ id: 'pref-1' });
    exposed.comparisons.value = [
      { run_id: 'r-base', dataset_id: 'ds-1' } as never,
      { run_id: 'r-challenger', dataset_id: 'ds-1' } as never,
    ];
    exposed.submitPreferenceWinner(exposed.comparisons.value[0]!);
    await flushPromises();
    expect(submitPreference).toHaveBeenCalledWith({
      dataset_id: 'ds-1',
      run_id_a: 'r-base',
      run_id_b: 'r-challenger',
      winner_run_id: 'r-base',
      comment: 'baseline is cleaner',
    });

    importCases.mockResolvedValueOnce(2);
    exposed.uploadText.value = '{"input":"q1"}\n{"input":"q2"}';
    await exposed.submitUpload();
    expect(importCases).toHaveBeenCalledWith('ds-1', '[{"input":"q1"},{"input":"q2"}]');
    wrapper.unmount();
  });
});
