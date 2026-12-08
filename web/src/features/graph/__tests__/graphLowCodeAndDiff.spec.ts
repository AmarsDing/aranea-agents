import { describe, expect, it, vi, beforeEach } from 'vitest';
import { nextTick, ref } from 'vue';
import { mount } from '@vue/test-utils';
import { setActivePinia, createPinia } from 'pinia';
import { createI18n } from 'vue-i18n';
import { uiDomainsZh } from '../../../i18n/locales/ui-domains';
import { computeUpstreamNodes } from '../useGraphEditorPage';
import {
  computeStateDiff,
  getCachedPrevStateSnapshot,
  resolvePreviousCheckpoint,
  useGraphTimeTravel,
} from '../runtime/useGraphTimeTravel';
import GraphVariablePicker from '../../../components/graph/GraphVariablePicker.vue';
import type { CheckpointInfo, ConditionalEdgeDef, EdgeDef, NodeDef } from '../types';

const testI18n = createI18n({
  legacy: false,
  locale: 'zh-CN',
  messages: { 'zh-CN': { domains: uiDomainsZh } },
});

const graphStoreMock = vi.hoisted(() => ({
  fetchCheckpoints: vi.fn(),
  fetchStateSnapshot: vi.fn(),
  editStateSnapshot: vi.fn(),
  timeTravelExecution: vi.fn(),
}));
vi.mock('../../../stores/graph', () => ({
  useGraphStore: () => graphStoreMock,
}));

function makeNode(id: string, type: NodeDef['type'] = 'agent'): NodeDef {
  return {
    id,
    funcRef: '',
    interruptBefore: false,
    interruptAfter: false,
    type,
    description: id,
    instruction: '',
    modelName: '',
    toolNames: [],
    agentName: '',
    destinations: [],
    requiredRole: '',
    assignmentMode: '',
    assignmentStrategy: '',
    reviewerAgent: '',
    reviewRules: '',
    timeoutSeconds: 0,
    heartbeatIntervalSeconds: 0,
    enableLeaseExtension: false,
    retryMaxAttempts: 0,
    failureAction: '',
    fallbackAgent: '',
    inputMapperJson: '',
    outputMapperJson: '',
    isolatedMessages: false,
    inputFromLastResponse: false,
    cacheEnabled: false,
    cacheTtlSeconds: 0,
  };
}

describe('computeUpstreamNodes', () => {
  it('returns only reachable upstream predecessors across edges and conditionalEdges, excluding self and downstream', () => {
    const nodes = [
      makeNode('start'),
      makeNode('router', 'router'),
      makeNode('branchA'),
      makeNode('branchB'),
      makeNode('join', 'join'),
    ];
    const edges: EdgeDef[] = [
      { from: 'start', to: 'router', kind: 'normal' },
      { from: 'branchA', to: 'join', kind: 'normal' },
      { from: 'branchB', to: 'join', kind: 'normal' },
    ];
    const conditionalEdges: ConditionalEdgeDef[] = [
      { from: 'router', condFuncRef: 'state.route:verdict', pathMap: { a: 'branchA', b: 'branchB' } },
    ];

    expect(computeUpstreamNodes(nodes, edges, conditionalEdges, 'start').map((n) => n.id)).toEqual([]);
    expect(computeUpstreamNodes(nodes, edges, conditionalEdges, 'branchA').map((n) => n.id)).toEqual([
      'start',
      'router',
    ]);
    expect(computeUpstreamNodes(nodes, edges, conditionalEdges, 'join').map((n) => n.id)).toEqual([
      'start',
      'router',
      'branchA',
      'branchB',
    ]);
  });

  it('handles conditional review loops safely without including target node itself', () => {
    const nodes = [makeNode('draft'), makeNode('critic'), makeNode('done')];
    const edges: EdgeDef[] = [{ from: 'draft', to: 'critic', kind: 'normal' }];
    const conditionalEdges: ConditionalEdgeDef[] = [
      { from: 'critic', condFuncRef: 'state.route:verdict', pathMap: { retry: 'draft', pass: 'done' } },
    ];

    expect(computeUpstreamNodes(nodes, edges, conditionalEdges, 'critic').map((n) => n.id)).toEqual(['draft']);
    expect(computeUpstreamNodes(nodes, edges, conditionalEdges, 'draft').map((n) => n.id)).toEqual(['critic']);
  });
});

describe('GraphVariablePicker cursor insertion', () => {
  it('inserts variable at recorded nativeEl caret position instead of always appending at the end', async () => {
    const wrapper = mount(GraphVariablePicker, {
      props: {
        modelValue: 'Hello world!',
        label: 'Instruction',
        nodes: [makeNode('step1')],
        stateFields: [{ name: 'topic', type: 'string', reducer: 'cover', required: false, disableDeepCopy: false }],
        'onUpdate:modelValue': (val: string) => {
          void wrapper.setProps({ modelValue: val });
        },
      },
      global: {
        plugins: [testI18n],
        stubs: {
          'q-input': {
            props: ['modelValue', 'label'],
            emits: ['update:modelValue', 'blur', 'keyup', 'click'],
            template: `
              <div class="q-input-stub">
                <textarea
                  ref="nativeEl"
                  :value="modelValue"
                  @click="$emit('click', $event)"
                  @keyup="$emit('keyup', $event)"
                  @blur="$emit('blur', $event)"
                  @input="$emit('update:modelValue', $event.target.value)"
                />
                <slot name="append" />
              </div>
            `,
            data() {
              return {};
            },
            mounted() {
              (this as unknown as { nativeEl: HTMLTextAreaElement }).nativeEl = this.$el.querySelector('textarea');
            },
          },
          'q-btn': {
            emits: ['click', 'mousedown'],
            template:
              '<button type="button" @mousedown="$emit(\'mousedown\', $event)" @click="$emit(\'click\', $event)"><slot /></button>',
          },
          'q-menu': { props: ['modelValue'], template: '<div><slot /></div>' },
          'q-list': { template: '<div><slot /></div>' },
          'q-item': { emits: ['click'], template: '<div class="picker-item" @click="$emit(\'click\')"><slot /></div>' },
          'q-item-section': { template: '<div><slot /></div>' },
          'q-item-label': { template: '<div><slot /></div>' },
          'q-badge': { props: ['label'], template: '<span>{{ label }}</span>' },
          'q-separator': { template: '<hr />' },
          'q-tooltip': { template: '<span><slot /></span>' },
        },
      },
    });

    const textarea = wrapper.find('textarea').element as HTMLTextAreaElement;
    textarea.focus();
    // Place cursor right after "Hello " (index 6)
    textarea.setSelectionRange(6, 6);
    await wrapper.find('textarea').trigger('click');
    await wrapper.find('textarea').trigger('blur');

    const nodeItem = wrapper.find('[data-test="graph-var-node-item"]');
    expect(wrapper.find('[data-test="graph-var-picker-btn"]').find('[data-test="graph-var-node-item"]').exists()).toBe(
      true,
    );
    await nodeItem.trigger('click');
    await nextTick();
    await nextTick();

    const emitted = wrapper.emitted('update:modelValue');
    expect(emitted?.[0]).toEqual(['Hello {{step1.output}}world!']);
    const expectedCaret = 'Hello {{step1.output}}'.length;
    expect(textarea.selectionStart).toBe(expectedCaret);
  });
});

describe('computeStateDiff & useGraphTimeTravel', () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    vi.clearAllMocks();
  });

  it('computes added (+), removed (-), and changed (old -> new) keys deterministically', () => {
    const prev = { count: 1, legacy: 'drop-me', same: true };
    const curr = { count: 2, addedKey: 'fresh', same: true };
    expect(computeStateDiff(prev, curr)).toEqual([
      { key: 'addedKey', kind: 'added', newValue: '"fresh"' },
      { key: 'count', kind: 'changed', oldValue: '1', newValue: '2' },
      { key: 'legacy', kind: 'removed', oldValue: '"drop-me"' },
    ]);
  });

  it('fetches adjacent previous checkpoint snapshot and populates stateDiff when selecting a checkpoint', async () => {
    const cp0: CheckpointInfo = {
      lineageId: 'lin-1',
      namespace: 'default',
      checkpointId: 'cp-0',
      parentCheckpointId: '',
      source: 'entry',
      step: 0,
      timestamp: '2026-12-06T10:00:00Z',
    };
    const cp1: CheckpointInfo = {
      lineageId: 'lin-1',
      namespace: 'default',
      checkpointId: 'cp-1',
      parentCheckpointId: 'cp-0',
      source: 'planner',
      step: 1,
      timestamp: '2026-12-06T10:00:05Z',
    };

    graphStoreMock.fetchCheckpoints.mockResolvedValue([cp0, cp1]);
    graphStoreMock.fetchStateSnapshot.mockImplementation(async (_execId: string, cpId: string) => {
      if (cpId === 'cp-0') return { plan: '', step: 0 };
      return { plan: 'build-api', step: 1, verdict: 'ready' };
    });

    expect(resolvePreviousCheckpoint([cp0, cp1], cp1)?.checkpointId).toBe('cp-0');
    expect(resolvePreviousCheckpoint([cp0, cp1], cp0)).toBeNull();

    const execId = ref('exec-1');
    const tt = useGraphTimeTravel(execId);
    await tt.loadCheckpoints();
    await tt.selectCheckpoint(cp1);

    expect(tt.prevStateSnapshot.value).toEqual({ plan: '', step: 0 });
    expect(tt.stateSnapshot.value).toEqual({ plan: 'build-api', step: 1, verdict: 'ready' });
    expect(tt.stateDiff.value).toEqual([
      { key: 'plan', kind: 'changed', oldValue: '""', newValue: '"build-api"' },
      { key: 'step', kind: 'changed', oldValue: '0', newValue: '1' },
      { key: 'verdict', kind: 'added', newValue: '"ready"' },
    ]);
  });

  it('resets state and clears cached snapshots when executionId changes', async () => {
    const cp0: CheckpointInfo = {
      lineageId: 'lin-1',
      namespace: 'default',
      checkpointId: 'cp-reset-0',
      parentCheckpointId: '',
      source: 'entry',
      step: 0,
      timestamp: '2026-12-06T10:00:00Z',
    };
    const cp1: CheckpointInfo = {
      lineageId: 'lin-1',
      namespace: 'default',
      checkpointId: 'cp-reset-1',
      parentCheckpointId: 'cp-reset-0',
      source: 'worker',
      step: 1,
      timestamp: '2026-12-06T10:00:05Z',
    };
    graphStoreMock.fetchCheckpoints.mockResolvedValue([cp0, cp1]);
    graphStoreMock.fetchStateSnapshot.mockImplementation(async (_execId: string, cpId: string) => {
      if (cpId === 'cp-reset-0') return { a: 1 };
      return { a: 2 };
    });

    const execId = ref('exec-A');
    const tt = useGraphTimeTravel(execId);
    await tt.loadCheckpoints();
    await tt.selectCheckpoint(cp1);
    expect(tt.stateSnapshot.value).toEqual({ a: 2 });
    expect(getCachedPrevStateSnapshot('cp-reset-1')).toEqual({ a: 1 });

    execId.value = 'exec-B';
    await nextTick();

    expect(tt.checkpoints.value).toEqual([]);
    expect(tt.selectedCheckpoint.value).toBeNull();
    expect(tt.stateSnapshot.value).toBeNull();
    expect(tt.prevStateSnapshot.value).toBeNull();
    expect(tt.statePatchJson.value).toBe('');
    expect(tt.stepIndexInput.value).toBe(0);
    expect(getCachedPrevStateSnapshot('cp-reset-1')).toBeUndefined();
  });

  it('guards against out-of-order selectCheckpoint responses', async () => {
    const cp1: CheckpointInfo = {
      lineageId: 'lin-1',
      namespace: 'default',
      checkpointId: 'cp-slow',
      parentCheckpointId: '',
      source: 'slow',
      step: 1,
      timestamp: '2026-12-06T10:00:01Z',
    };
    const cp2: CheckpointInfo = {
      lineageId: 'lin-1',
      namespace: 'default',
      checkpointId: 'cp-fast',
      parentCheckpointId: '',
      source: 'fast',
      step: 1,
      timestamp: '2026-12-06T10:00:02Z',
    };

    let resolveSlow!: (v: Record<string, unknown>) => void;
    const slowPromise = new Promise<Record<string, unknown>>((resolve) => {
      resolveSlow = resolve;
    });

    graphStoreMock.fetchCheckpoints.mockResolvedValue([cp1, cp2]);
    graphStoreMock.fetchStateSnapshot.mockImplementation((_execId: string, cpId: string) => {
      if (cpId === 'cp-slow') return slowPromise;
      return Promise.resolve({ winner: 'fast' });
    });

    const execId = ref('exec-race');
    const tt = useGraphTimeTravel(execId);
    await tt.loadCheckpoints();

    const p1 = tt.selectCheckpoint(cp1);
    const p2 = tt.selectCheckpoint(cp2);
    await p2;
    expect(tt.stateSnapshot.value).toEqual({ winner: 'fast' });

    resolveSlow({ stale: 'slow' });
    await p1;
    expect(tt.stateSnapshot.value).toEqual({ winner: 'fast' });
    expect(tt.selectedCheckpoint.value?.checkpointId).toBe('cp-fast');
  });
});
