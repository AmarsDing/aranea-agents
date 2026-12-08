<template>
  <div class="fleet-board">
    <header class="fleet-board__bar">
      <q-input
        v-model="q"
        dense
        outlined
        clearable
        class="fleet-board__search"
        :aria-label="$t('fleet.board.search')"
        :placeholder="$t('fleet.board.search')"
      />
      <q-select
        v-model="project"
        class="fleet-board__filter"
        outlined
        dense
        clearable
        emit-value
        map-options
        :label="$t('fleet.board.projectFilter')"
        :options="projectOptions"
      />
      <q-select
        v-model="workspace"
        class="fleet-board__filter"
        outlined
        dense
        clearable
        emit-value
        map-options
        :label="$t('fleet.board.workspaceFilter')"
        :options="workspaceOptions"
      />
      <q-toggle v-model="showIdle" dense :label="$t('fleet.board.showIdle')" />
    </header>
    <p v-if="filtersActive" class="fleet-board__result" role="status">
      {{ $t('fleet.board.filteredCount', { count: visibleCount }) }}
    </p>
    <div class="fleet-board__cols">
      <section v-for="col in columns" :key="col.key" class="fleet-board__col" :aria-label="col.label">
        <h3>
          <q-checkbox
            v-if="col.key === 'needs' && col.items.length > 0"
            dense
            :model-value="allNeedsSelected"
            :indeterminate="someNeedsSelected && !allNeedsSelected"
            :aria-label="$t('shell.fleet.selectAllNeeds')"
            @update:model-value="toggleSelectAllNeeds"
          />
          <StatusGlyph :status="col.glyph" />
          {{ col.label }}
          <span class="fleet-board__count">{{ col.items.length }}</span>
        </h3>
        <div
          v-if="col.key === 'needs' && selectedNeeds.length > 0"
          class="fleet-board__batch"
          role="toolbar"
          :aria-label="$t('shell.bulkBar.ariaLabel')"
        >
          <q-btn
            dense
            unelevated
            no-caps
            size="sm"
            color="primary"
            :loading="batchBusy === 'approve'"
            :disable="Boolean(batchBusy)"
            :label="$t('shell.fleet.batchApprove', { n: selectedNeeds.length })"
            @click="batchAnswer(true)"
          />
          <q-btn
            dense
            outline
            no-caps
            size="sm"
            color="negative"
            :loading="batchBusy === 'reject'"
            :disable="Boolean(batchBusy)"
            :label="$t('shell.fleet.batchReject', { n: selectedNeeds.length })"
            @click="batchAnswer(false)"
          />
        </div>
        <div v-for="t in col.items" :key="t.id" class="fleet-card-wrap">
          <button type="button" class="fleet-card" :class="`is-${col.key}`" @click="focusTerminal(t.id)">
            <div class="fleet-card__head">
              <StatusGlyph :status="t.status" />
              <span class="fleet-card__title">{{ t.title || agentLabel(t.agent) }}</span>
            </div>
            <pre v-if="t.preview" class="fleet-card__preview">{{ t.preview }}</pre>
            <div class="fleet-card__foot mono">
              <span>{{ projectOf(t.workspaceId) }} / {{ wsName(t.workspaceId) }}</span>
              <span>{{
                $t('fleet.board.runDetails', {
                  agent: agentLabel(t.agent),
                  mode: modeLabel(t.mode),
                  started: ago(t.startedAt),
                })
              }}</span>
            </div>
          </button>
          <!-- 等你：直接在看板上作答（支持单条与多选批量批准 / 拒绝） -->
          <div v-if="t.status === 'needs_input'" class="fleet-card__actions">
            <q-checkbox
              dense
              :model-value="selectedSet.has(t.id)"
              :disable="Boolean(batchBusy) || busy === t.id"
              :aria-label="$t('shell.bulkBar.selectRow', { name: t.title || agentLabel(t.agent) })"
              @update:model-value="toggleSelectNeed(t.id)"
            />
            <q-btn
              dense
              unelevated
              no-caps
              color="primary"
              :label="$t('workbench.you.approve')"
              :loading="busy === t.id"
              :disable="Boolean(batchBusy)"
              :aria-label="$t('fleet.board.approveNamed', { name: t.title || agentLabel(t.agent) })"
              @click="answer(t, true)"
            />
            <q-btn
              dense
              outline
              no-caps
              :label="$t('workbench.you.reject')"
              :disable="busy === t.id || Boolean(batchBusy)"
              :aria-label="$t('fleet.board.rejectNamed', { name: t.title || agentLabel(t.agent) })"
              @click="answer(t, false)"
            />
            <span class="fleet-card__hint">{{ keyHint(t.agent) }}{{ $t('fleet.board.openTerminalHint') }}</span>
          </div>
        </div>
        <div v-if="col.items.length === 0" class="fleet-board__empty">{{ $t('ops.common.none') }}</div>
      </section>
    </div>
  </div>
</template>

<script setup lang="ts">
import { i18n as workflowI18n } from '../../../i18n';
import { computed, ref, watch } from 'vue';
import { Notify } from 'quasar';
import * as api from '../api';
import type { Terminal } from '../api';
import { ago, useFleet } from '../useFleet';
import StatusGlyph from './StatusGlyph.vue';

const { state, focusTerminal, agentLabel, refreshTerminals } = useFleet();
const q = ref('');
const project = ref<string | null>(null);
const workspace = ref<string | null>(null);
const busy = ref('');
const batchBusy = ref<'approve' | 'reject' | ''>('');
const selectedIds = ref<string[]>([]);

const MODE_LABEL_KEYS: Record<string, string> = {
  manual: 'fleet.tools.accessManual',
  auto_edit: 'fleet.tools.accessAutoEdit',
  full: 'cap.coding.modes.full',
};
const modeLabel = (mode: string) => workflowI18n.global.t(MODE_LABEL_KEYS[mode] ?? 'fleet.tools.accessManual');
const ENTER = '\r';
const ESC = '\u001b';
const keyName = (k: string) => (k === ENTER ? workflowI18n.global.t('fleet.board.enterKey') : k === ESC ? 'Esc' : k);
function keys(agent: string) {
  const p = state.presets.find((x) => x.id === agent);
  return { approve: p?.approveKey || ENTER, reject: p?.rejectKey || ESC };
}
const keyHint = (agent: string) =>
  workflowI18n.global.t('fleet.board.decisionKeys', {
    approve: keyName(keys(agent).approve),
    reject: keyName(keys(agent).reject),
  });

async function answer(t: Terminal, approve: boolean) {
  busy.value = t.id;
  try {
    const k = keys(t.agent);
    await api.sendInput(t.id, approve ? k.approve : k.reject, false, true);
    selectedIds.value = selectedIds.value.filter((id) => id !== t.id);
    await refreshTerminals();
  } catch (err) {
    Notify?.create?.({
      type: 'negative',
      message: workflowI18n.global.t('shell.fleet.answerFailed', { reason: api.errText(err) }),
    });
  } finally {
    busy.value = '';
  }
}
const showIdle = ref(false);

const projectsById = computed(() => new Map(state.projects.map((p) => [p.id, p])));
const workspacesById = computed(() => new Map(state.workspaces.map((w) => [w.id, w])));
const projectOptions = computed(() => state.projects.map((p) => ({ label: p.name, value: p.id })));
const workspaceOptions = computed(() =>
  state.workspaces
    .filter((w) => !project.value || w.projectId === project.value)
    .map((w) => ({ label: w.name, value: w.id })),
);
watch(workspaceOptions, (options) => {
  if (workspace.value && !options.some((option) => option.value === workspace.value)) workspace.value = null;
});
watch(projectOptions, (options) => {
  if (project.value && !options.some((option) => option.value === project.value)) project.value = null;
});

const wsName = (id: string) => workspacesById.value.get(id)?.name ?? '';
const projectOf = (id: string) => {
  const pid = workspacesById.value.get(id)?.projectId;
  return pid ? (projectsById.value.get(pid)?.name ?? '') : '';
};

const agents = computed(() => {
  const s = q.value?.trim().toLowerCase() ?? '';
  return state.terminals
    .filter((t) => t.agent !== 'shell')
    .filter((t) => !project.value || workspacesById.value.get(t.workspaceId)?.projectId === project.value)
    .filter((t) => !workspace.value || t.workspaceId === workspace.value)
    .filter(
      (t) =>
        !s ||
        `${wsName(t.workspaceId)} ${projectOf(t.workspaceId)} ${agentLabel(t.agent)} ${t.title}`
          .toLowerCase()
          .includes(s),
    );
});

const by = (pred: (t: Terminal) => boolean) =>
  agents.value.filter(pred).sort((a, b) => (a.statusChangedAt < b.statusChangedAt ? 1 : -1));

const columns = computed(() => {
  const cols = [
    {
      key: 'needs',
      label: workflowI18n.global.t('fleet.board.needsYou'),
      glyph: 'needs_input',
      items: by((t) => t.status === 'needs_input'),
    },
    {
      key: 'working',
      label: workflowI18n.global.t('fleet.board.working'),
      glyph: 'working',
      items: by((t) => t.status === 'working' || t.status === 'starting'),
    },
    {
      key: 'done',
      label: workflowI18n.global.t('fleet.board.finished'),
      glyph: 'done',
      items: by((t) => t.status === 'done' || t.status === 'exited'),
    },
  ];
  const failed = by((t) => t.status === 'failed');
  if (failed.length)
    cols.push({ key: 'failed', label: workflowI18n.global.t('fleet.board.failed'), glyph: 'failed', items: failed });
  if (showIdle.value)
    cols.push({
      key: 'idle',
      label: workflowI18n.global.t('fleet.board.idle'),
      glyph: 'idle',
      items: by((t) => t.status === 'idle'),
    });
  return cols;
});
const filtersActive = computed(() => Boolean(q.value?.trim() || project.value || workspace.value));
const visibleCount = computed(() => columns.value.reduce((count, column) => count + column.items.length, 0));

const needsItems = computed(() => columns.value.find((col) => col.key === 'needs')?.items ?? []);
watch(needsItems, (items) => {
  const valid = new Set(items.map((item) => item.id));
  if (selectedIds.value.some((id) => !valid.has(id))) {
    selectedIds.value = selectedIds.value.filter((id) => valid.has(id));
  }
});
const selectedSet = computed(() => new Set(selectedIds.value));
const selectedNeeds = computed(() => needsItems.value.filter((item) => selectedSet.value.has(item.id)));
const allNeedsSelected = computed(
  () => needsItems.value.length > 0 && selectedNeeds.value.length === needsItems.value.length,
);
const someNeedsSelected = computed(() => selectedNeeds.value.length > 0);

function toggleSelectNeed(id: string) {
  if (selectedSet.value.has(id)) {
    selectedIds.value = selectedIds.value.filter((existing) => existing !== id);
  } else {
    selectedIds.value = [...selectedIds.value, id];
  }
}

function toggleSelectAllNeeds() {
  if (allNeedsSelected.value) {
    selectedIds.value = [];
  } else {
    selectedIds.value = needsItems.value.map((item) => item.id);
  }
}

async function batchAnswer(approve: boolean) {
  const targets = [...selectedNeeds.value];
  if (!targets.length || batchBusy.value) return;
  batchBusy.value = approve ? 'approve' : 'reject';
  try {
    const settled = await Promise.allSettled(
      targets.map((t) => {
        const k = keys(t.agent);
        return api.sendInput(t.id, approve ? k.approve : k.reject, false, true);
      }),
    );
    const doneIds = new Set(targets.filter((_, index) => settled[index]?.status === 'fulfilled').map((t) => t.id));
    const okCount = doneIds.size;
    const failedCount = targets.length - okCount;
    selectedIds.value = selectedIds.value.filter((id) => !doneIds.has(id));
    await refreshTerminals();
    if (failedCount === 0) {
      Notify?.create?.({
        type: 'positive',
        message: workflowI18n.global.t(approve ? 'shell.fleet.batchApproveDone' : 'shell.fleet.batchRejectDone', {
          ok: okCount,
        }),
      });
    } else if (okCount > 0) {
      Notify?.create?.({
        type: 'warning',
        message: workflowI18n.global.t('shell.fleet.batchPartial', { ok: okCount, failed: failedCount }),
      });
    } else {
      Notify?.create?.({
        type: 'negative',
        message: workflowI18n.global.t('shell.fleet.batchFailed', { failed: failedCount }),
      });
    }
  } finally {
    batchBusy.value = '';
  }
}
</script>

<style scoped lang="sass">
.fleet-board
  display: flex
  flex-direction: column
  height: 100%
  min-height: 0
  padding: var(--nt-space-4)
  gap: var(--nt-space-3)
.mono
  font-family: var(--nt-font-mono)
  font-variant-numeric: tabular-nums
.fleet-board__bar
  display: flex
  flex-wrap: wrap
  align-items: center
  gap: var(--nt-space-3)
  h2
    margin: 0
    font-size: var(--nt-fs-title)
    color: var(--nt-text-0)
.fleet-board__search
  flex: 1 1 14rem
.fleet-board__filter
  flex: 1 1 10rem
.fleet-board__result
  margin: 0
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
.fleet-board__cols
  display: grid
  grid-auto-flow: column
  grid-auto-columns: minmax(260px, 1fr)
  gap: var(--nt-space-3)
  flex: 1
  min-height: 0
  overflow-x: auto
.fleet-board__col
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)
  min-height: 0
  overflow-y: auto
  padding: var(--nt-space-2)
  border: 1px solid var(--nt-border-1)
  border-radius: var(--nt-radius-l)
  background: var(--nt-bg-1)
  h3
    display: flex
    align-items: center
    gap: var(--nt-space-2)
    margin: 0 0 var(--nt-space-1)
    font-size: var(--nt-fs-body)
    color: var(--nt-text-1)
.fleet-board__count
  margin-left: auto
  color: var(--nt-text-3)
  font-size: var(--nt-fs-caption)
.fleet-board__batch
  display: flex
  flex-wrap: wrap
  align-items: center
  gap: var(--nt-space-2)
  padding: var(--nt-space-2)
  border-radius: var(--nt-radius-m)
  background: var(--nt-tile-bg)
  border: 1px solid var(--nt-border-1)
.fleet-board__empty
  padding: var(--nt-space-4)
  color: var(--nt-text-3)
  font-size: var(--nt-fs-caption)
  text-align: center
.fleet-card-wrap
  display: flex
  flex-direction: column
  gap: var(--nt-space-1)
.fleet-card__actions
  display: flex
  flex-wrap: wrap
  align-items: center
  gap: var(--nt-space-2)
.fleet-card__hint
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)
.fleet-card
  display: flex
  flex-direction: column
  gap: var(--nt-space-1)
  padding: var(--nt-space-2) var(--nt-space-3)
  border: 1px solid var(--nt-border-1)
  border-radius: var(--nt-radius-m)
  background: var(--nt-bg-2)
  color: var(--nt-text-1)
  text-align: left
  cursor: pointer
  &:hover
    border-color: var(--nt-accent-border)
  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 2px
  &.is-needs
    border-color: var(--nt-warn)
    background: color-mix(in srgb, var(--nt-warn) 10%, var(--nt-bg-2))
  &.is-done
    background: color-mix(in srgb, var(--nt-success) 8%, var(--nt-bg-2))
  &.is-failed
    border-color: var(--nt-danger)
.fleet-card__head
  display: flex
  align-items: center
  gap: var(--nt-space-1)
  font-size: var(--nt-fs-body)
  color: var(--nt-text-0)
.fleet-card__title
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap
.fleet-card__preview
  max-height: 168px
  margin: 0
  padding: var(--nt-space-2)
  overflow-y: auto
  border-radius: var(--nt-radius-s)
  background: var(--nt-data-inset)
  color: var(--nt-text-1)
  font-family: var(--nt-font-mono)
  font-size: var(--nt-fs-caption)
  line-height: 1.45
  white-space: pre-wrap
.fleet-card__foot
  display: flex
  justify-content: space-between
  gap: var(--nt-space-2)
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)
</style>
