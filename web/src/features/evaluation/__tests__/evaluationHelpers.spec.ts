import { beforeEach, describe, expect, it, vi } from 'vitest';
import { defineComponent, nextTick } from 'vue';
import { mount } from '@vue/test-utils';
import { escapeCsvCell } from '../exportRunResults';
import { parseUploadCasesText } from '../parseUploadCases';

const notify = vi.fn();
const loadGateConfig = vi.fn();
const saveGateConfig = vi.fn();

vi.mock('quasar', () => ({
  useQuasar: () => ({ notify }),
}));

vi.mock('vue-i18n', () => ({
  useI18n: () => ({ t: (k: string) => k }),
}));

vi.mock('../../../stores/evaluation', () => ({
  useEvaluationStore: () => ({
    loadGateConfig,
    saveGateConfig,
  }),
}));

import { useEvaluationGate } from '../useEvaluationGate';

async function flush() {
  await Promise.resolve();
  await Promise.resolve();
  await nextTick();
}

describe('escapeCsvCell formula injection neutralization', () => {
  it('prefixes dangerous spreadsheet formula characters with a single quote', () => {
    expect(escapeCsvCell('=CMD()')).toBe("'=CMD()");
    expect(escapeCsvCell('+1+1')).toBe("'+1+1");
    expect(escapeCsvCell('-2+3')).toBe("'-2+3");
    expect(escapeCsvCell('@SUM(A1)')).toBe("'@SUM(A1)");
    expect(escapeCsvCell('\t=1+1')).toBe(`'\t=1+1`);
  });

  it('quotes cells containing commas, quotes, or newlines without altering safe text', () => {
    expect(escapeCsvCell('hello world')).toBe('hello world');
    expect(escapeCsvCell('a,b')).toBe('"a,b"');
    expect(escapeCsvCell('=a,"b"')).toBe('"\'=a,""b"""');
  });
});

describe('parseUploadCasesText', () => {
  it('parses valid JSON array', () => {
    const res = parseUploadCasesText('[{"input":"hi","expected_output":"hello"}]');
    expect(res.error).toBe('');
    expect(res.items).toHaveLength(1);
    expect(JSON.parse(res.normalizedJson)).toEqual([{ input: 'hi', expected_output: 'hello' }]);
  });

  it('parses valid JSONL and normalizes to a JSON array string', () => {
    const res = parseUploadCasesText('{"input":"a"}\n\n{"input":"b","expected_output":"c"}');
    expect(res.error).toBe('');
    expect(res.items).toHaveLength(2);
    expect(JSON.parse(res.normalizedJson)).toEqual([{ input: 'a' }, { input: 'b', expected_output: 'c' }]);
  });

  it('reports syntax errors and rejects non-object entries', () => {
    expect(parseUploadCasesText('[1, 2]').error).toBeTruthy();
    expect(parseUploadCasesText('{"input":"a"}\nnot-json').error).toContain('Line 2');
  });
});

describe('useEvaluationGate agent switching reload', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('reloads gate config when switching target agent while dialog is open', async () => {
    loadGateConfig.mockImplementation(async (agentId: string) => {
      if (agentId === 'agent-2') {
        return {
          enabled: true,
          agent_id: 'agent-2',
          dataset_id: 'ds-2',
          metric: 'llm_as_judge',
          min_score: 0.85,
          max_drop: 0.05,
          mode: 'blocking',
          updated_at: '',
        };
      }
      return {
        enabled: false,
        agent_id: 'agent-1',
        dataset_id: 'ds-1',
        metric: 'exact_match',
        min_score: 0.7,
        max_drop: 0.1,
        mode: 'advisory',
        updated_at: '',
      };
    });

    let gate!: ReturnType<typeof useEvaluationGate>;
    const Comp = defineComponent({
      setup() {
        gate = useEvaluationGate();
        return () => null;
      },
    });
    const wrapper = mount(Comp);

    await gate.openGate();
    await flush();
    expect(loadGateConfig).toHaveBeenCalledTimes(1);
    expect(gate.gateForm.value.agent_id).toBe('agent-1');
    expect(gate.gateForm.value.dataset_id).toBe('ds-1');

    // Switch target agent → must reload that agent's gate config
    gate.gateForm.value.agent_id = 'agent-2';
    await flush();
    expect(loadGateConfig).toHaveBeenCalledWith('agent-2');
    expect(gate.gateForm.value.enabled).toBe(true);
    expect(gate.gateForm.value.dataset_id).toBe('ds-2');
    expect(gate.gateForm.value.min_score).toBe(0.85);
    expect(gate.gateForm.value.mode).toBe('blocking');

    wrapper.unmount();
  });
});
