import { computed, reactive, ref, watch, type Ref } from 'vue';
import type { CheckpointInfo } from '../types';
import { useGraphStore } from '../../../stores/graph';

export type StateDiffKind = 'added' | 'removed' | 'changed';

export type StateDiffEntry = {
  key: string;
  kind: StateDiffKind;
  oldValue?: string;
  newValue?: string;
};

function serializeDiffValue(val: unknown): string {
  if (val === undefined) return 'undefined';
  try {
    return JSON.stringify(val);
  } catch {
    return String(val);
  }
}

export function computeStateDiff(
  prev: Record<string, unknown> | null | undefined,
  curr: Record<string, unknown> | null | undefined,
): StateDiffEntry[] {
  if (!curr) return [];
  const base = prev ?? {};
  const keys = [...new Set([...Object.keys(base), ...Object.keys(curr)])].sort();
  const out: StateDiffEntry[] = [];
  for (const key of keys) {
    const inPrev = Object.prototype.hasOwnProperty.call(base, key);
    const inCurr = Object.prototype.hasOwnProperty.call(curr, key);
    if (!inPrev && inCurr) {
      out.push({ key, kind: 'added', newValue: serializeDiffValue(curr[key]) });
    } else if (inPrev && !inCurr) {
      out.push({ key, kind: 'removed', oldValue: serializeDiffValue(base[key]) });
    } else {
      const oldStr = serializeDiffValue(base[key]);
      const newStr = serializeDiffValue(curr[key]);
      if (oldStr !== newStr) {
        out.push({ key, kind: 'changed', oldValue: oldStr, newValue: newStr });
      }
    }
  }
  return out;
}

const MAX_PREV_SNAPSHOT_CACHE = 50;
const prevSnapshotByCheckpoint = reactive(new Map<string, Record<string, unknown> | null>());

function setCachedPrevStateSnapshot(checkpointId: string, snapshot: Record<string, unknown> | null) {
  if (prevSnapshotByCheckpoint.has(checkpointId)) {
    prevSnapshotByCheckpoint.delete(checkpointId);
  }
  prevSnapshotByCheckpoint.set(checkpointId, snapshot);
  while (prevSnapshotByCheckpoint.size > MAX_PREV_SNAPSHOT_CACHE) {
    const oldestKey = prevSnapshotByCheckpoint.keys().next().value;
    if (oldestKey === undefined) break;
    prevSnapshotByCheckpoint.delete(oldestKey);
  }
}

export function getCachedPrevStateSnapshot(checkpointId: string): Record<string, unknown> | null | undefined {
  return prevSnapshotByCheckpoint.get(checkpointId);
}

export function resolvePreviousCheckpoint(
  checkpoints: readonly CheckpointInfo[],
  current: CheckpointInfo,
): CheckpointInfo | null {
  if (current.parentCheckpointId) {
    const byParent = checkpoints.find((c) => c.checkpointId === current.parentCheckpointId);
    if (byParent) return byParent;
  }
  const predecessors = checkpoints
    .filter((c) => c.checkpointId !== current.checkpointId && c.step < current.step)
    .sort((a, b) => b.step - a.step);
  return predecessors[0] ?? null;
}

export function useGraphTimeTravel(executionId: Ref<string>) {
  const graphStore = useGraphStore();
  const checkpoints = ref<CheckpointInfo[]>([]);
  const checkpointsLoading = ref(false);
  const selectedCheckpoint = ref<CheckpointInfo | null>(null);
  const stateSnapshot = ref<Record<string, unknown> | null>(null);
  const prevStateSnapshot = ref<Record<string, unknown> | null>(null);
  const statePatchJson = ref('');
  const snapshotLoading = ref(false);
  const editLoading = ref(false);
  const timeTravelLoading = ref(false);
  const stepIndexInput = ref(0);

  const stateDiff = computed<StateDiffEntry[]>(() => computeStateDiff(prevStateSnapshot.value, stateSnapshot.value));

  let selectSeq = 0;
  const cachedCheckpointIds = new Set<string>();

  watch(executionId, () => {
    selectSeq += 1;
    for (const cp of checkpoints.value) {
      prevSnapshotByCheckpoint.delete(cp.checkpointId);
    }
    for (const key of cachedCheckpointIds) {
      prevSnapshotByCheckpoint.delete(key);
    }
    cachedCheckpointIds.clear();
    checkpoints.value = [];
    selectedCheckpoint.value = null;
    stateSnapshot.value = null;
    prevStateSnapshot.value = null;
    statePatchJson.value = '';
    stepIndexInput.value = 0;
    snapshotLoading.value = false;
    timeTravelLoading.value = false;
  });

  async function loadCheckpoints() {
    const execId = executionId.value;
    if (!execId) return;
    checkpointsLoading.value = true;
    try {
      const list = await graphStore.fetchCheckpoints(execId);
      if (executionId.value === execId) {
        checkpoints.value = list;
      }
    } finally {
      if (executionId.value === execId) {
        checkpointsLoading.value = false;
      }
    }
  }

  async function selectCheckpoint(checkpoint: CheckpointInfo) {
    const execId = executionId.value;
    if (!execId) return;
    const seq = ++selectSeq;
    timeTravelLoading.value = false;
    selectedCheckpoint.value = checkpoint;
    stepIndexInput.value = checkpoint.step;
    snapshotLoading.value = true;
    try {
      const prevCp = resolvePreviousCheckpoint(checkpoints.value, checkpoint);
      const [currSnap, prevSnap] = await Promise.all([
        graphStore.fetchStateSnapshot(execId, checkpoint.checkpointId, checkpoint.namespace),
        prevCp
          ? graphStore.fetchStateSnapshot(execId, prevCp.checkpointId, prevCp.namespace).catch(() => null)
          : Promise.resolve(null),
      ]);
      if (seq !== selectSeq) return;
      stateSnapshot.value = currSnap;
      prevStateSnapshot.value = prevCp ? prevSnap : null;
      setCachedPrevStateSnapshot(checkpoint.checkpointId, prevStateSnapshot.value);
      cachedCheckpointIds.add(checkpoint.checkpointId);
      statePatchJson.value = JSON.stringify(stateSnapshot.value, null, 2);
    } finally {
      if (seq === selectSeq) {
        snapshotLoading.value = false;
      }
    }
  }

  async function applyEditState(): Promise<{ newCheckpointId: string; lineageId: string } | null> {
    if (!executionId.value || !selectedCheckpoint.value) return null;
    editLoading.value = true;
    try {
      let patch: Record<string, unknown>;
      try {
        patch = JSON.parse(statePatchJson.value) as Record<string, unknown>;
      } catch {
        throw new Error('状态 JSON 格式无效，请检查编辑内容');
      }
      return await graphStore.editStateSnapshot(
        executionId.value,
        selectedCheckpoint.value.checkpointId,
        selectedCheckpoint.value.namespace,
        patch,
      );
    } finally {
      editLoading.value = false;
    }
  }

  async function travelToStep(stepIndex: number) {
    const execId = executionId.value;
    if (!execId) return null;
    const seq = ++selectSeq;
    snapshotLoading.value = false;
    timeTravelLoading.value = true;
    try {
      const result = await graphStore.timeTravelExecution(execId, stepIndex);
      if (seq !== selectSeq) return null;
      stateSnapshot.value = result.stateSnapshot;
      const matched = checkpoints.value.find((c) => c.step === stepIndex) ?? null;
      if (matched) {
        selectedCheckpoint.value = matched;
        const prevCp = resolvePreviousCheckpoint(checkpoints.value, matched);
        const prevSnap = prevCp
          ? await graphStore.fetchStateSnapshot(execId, prevCp.checkpointId, prevCp.namespace).catch(() => null)
          : null;
        if (seq !== selectSeq) return null;
        prevStateSnapshot.value = prevSnap;
        setCachedPrevStateSnapshot(matched.checkpointId, prevStateSnapshot.value);
        cachedCheckpointIds.add(matched.checkpointId);
      } else {
        prevStateSnapshot.value = null;
      }
      statePatchJson.value = JSON.stringify(result.stateSnapshot, null, 2);
      return result;
    } finally {
      if (seq === selectSeq) {
        timeTravelLoading.value = false;
      }
    }
  }

  return {
    checkpoints,
    checkpointsLoading,
    selectedCheckpoint,
    stateSnapshot,
    prevStateSnapshot,
    stateDiff,
    statePatchJson,
    snapshotLoading,
    editLoading,
    timeTravelLoading,
    stepIndexInput,
    loadCheckpoints,
    selectCheckpoint,
    applyEditState,
    travelToStep,
  };
}
