<template>
  <div class="fleet-diff">
    <header v-if="progress?.stage || pendingNotes.length || reviewTarget" class="fleet-diff__progress">
      <div class="fleet-diff__progress-text" role="status">
        <strong>{{
          $t(progress?.stage ? `codingWorkflow.review.stage.${progress.stage}` : 'company.attention.codeReview')
        }}</strong>
        <div v-if="progress?.agent || pendingNotes.length" class="fleet-diff__progress-meta">
          <span v-if="progress?.agent"
            ><q-icon name="smart_toy" aria-hidden="true" /> {{ agentLabel(progress.agent) }}</span
          >
          <span v-if="pendingNotes.length">{{
            $t('codingWorkflow.review.openNotes', { count: pendingNotes.length })
          }}</span>
        </div>
        <span v-if="progress?.stage === 'review' || (reviewTarget && canOpenReview)">{{
          $t('codingWorkflow.review.reviewHint')
        }}</span>
      </div>
      <div class="fleet-diff__progress-actions">
        <q-btn
          v-if="repairActive && repairTerminal"
          unelevated
          no-caps
          color="primary"
          icon="terminal"
          :label="$t('codingWorkflow.review.openSession')"
          @click="focusTerminal(repairTerminal.id)"
        />
        <q-btn-dropdown
          v-else-if="pendingNotes.length && !repairActive"
          unelevated
          no-caps
          color="primary"
          icon="send"
          :label="
            progress?.stage === 'interrupted'
              ? $t('codingWorkflow.review.retryRepair')
              : $t('fleet.diff.sendNotes', { count: pendingNotes.length })
          "
          :disable="loading || staleNotes.some((note) => !note.resolved)"
          :loading="sending"
        >
          <q-list>
            <q-item-label header>{{ $t('fleet.diff.sendToAgent') }}</q-item-label>
            <q-item v-for="t in agentTerminals" :key="t.id" v-close-popup clickable @click="send(t.id)">
              <q-item-section avatar><StatusGlyph :status="t.status" /></q-item-section>
              <q-item-section>{{ agentLabel(t.agent) }} · {{ t.title || t.id.slice(0, 6) }}</q-item-section>
            </q-item>
            <q-item v-if="agentTerminals.length === 0" disable>
              <q-item-section>{{ $t('fleet.diff.noRunningAgent') }}</q-item-section>
            </q-item>
            <q-separator />
            <q-item-label header>{{ $t('fleet.diff.orStartAgent') }}</q-item-label>
            <q-item v-for="a in availableAgents" :key="a.id" v-close-popup clickable @click="send('', a.id)">
              <q-item-section avatar><q-icon name="add" /></q-item-section>
              <q-item-section>{{ $t('fleet.diff.start') }} {{ a.label }}</q-item-section>
            </q-item>
          </q-list>
        </q-btn-dropdown>
        <q-btn
          v-if="reviewTarget"
          :flat="!canOpenReview"
          :unelevated="canOpenReview"
          no-caps
          :color="canOpenReview ? 'primary' : undefined"
          icon="fact_check"
          :to="reviewTarget"
          :label="$t('codingWorkflow.review.openTask')"
        />
      </div>
    </header>

    <div class="fleet-diff__bar">
      <span
        class="fleet-diff__base mono"
        :title="$t('fleet.diff.baseHint', { base: diff?.baseRef || '', mergeBase: short(diff?.mergeBase) })"
      >
        {{ $t('fleet.diff.compare') }} {{ diff?.baseRef || '…' }}
      </span>
      <span v-if="diff" class="fleet-diff__stat mono">
        <span class="is-add">+{{ diff.additions }}</span>
        <span class="is-del">−{{ diff.deletions }}</span>
        · {{ $t('fleet.diff.files', { count: diff.files.length }) }}
      </span>
      <q-space />
      <div class="fleet-diff__mode" role="group" :aria-label="$t('shell.fleet.diffViewAria')">
        <button
          type="button"
          class="fleet-diff__mode-btn"
          :class="{ 'is-active': diffMode === 'unified' }"
          :aria-pressed="diffMode === 'unified'"
          @click="setDiffMode('unified')"
        >
          {{ $t('shell.fleet.diffUnified') }}
        </button>
        <button
          type="button"
          class="fleet-diff__mode-btn"
          :class="{ 'is-active': diffMode === 'split' }"
          :aria-pressed="diffMode === 'split'"
          @click="setDiffMode('split')"
        >
          {{ $t('shell.fleet.diffSplit') }}
        </button>
      </div>
      <q-btn
        dense
        flat
        no-caps
        size="sm"
        :icon="wrap ? 'wrap_text' : 'notes'"
        :label="wrap ? $t('fleet.diff.wrap') : $t('fleet.diff.noWrap')"
        @click="wrap = !wrap"
      />
      <q-btn
        dense
        flat
        no-caps
        size="sm"
        icon="account_tree"
        :label="$t('shell.fleet.openScm')"
        @click="openPanel('scm', props.workspaceId)"
      />
      <q-btn
        dense
        flat
        no-caps
        size="sm"
        icon="fact_check"
        :to="effectiveReviewRoute"
        :label="$t('shell.fleet.openReviewDrawer')"
      />
      <q-btn
        dense
        flat
        no-caps
        size="sm"
        icon="refresh"
        :label="$t('common.refresh')"
        :loading="loading"
        @click="load"
      />
      <q-btn
        v-if="activeFile"
        dense
        flat
        no-caps
        size="sm"
        icon="link"
        :label="$t('fleet.diff.copyFileLink')"
        @click="copyLocation(activeFile)"
      />
    </div>

    <details v-if="staleNotes.length" class="fleet-diff__stale" open>
      <summary>{{ $t('fleet.diff.previousNotes', { count: staleNotes.length }) }}</summary>
      <p>{{ $t('fleet.diff.reanchorHint') }}</p>
      <article v-for="note in staleNotes" :key="note.id" class="fleet-diff__stale-note">
        <span class="mono">{{ note.path }} · {{ note.line }}</span>
        <p>{{ note.body }}</p>
        <q-btn
          outline
          no-caps
          :label="$t('fleet.diff.reanchor')"
          :disable="Boolean(changingNote) || loading"
          :loading="changingNote === note.id"
          @click="reanchor(note)"
        />
        <q-btn
          flat
          no-caps
          :label="$t(note.resolved ? 'fleet.diff.reopen' : 'fleet.diff.markResolved')"
          :disable="Boolean(changingNote) || loading"
          @click="toggleResolved(note)"
        />
      </article>
    </details>
    <p v-if="missingLocation" role="status" class="fleet-diff__location">{{ $t('fleet.diff.locationMissing') }}</p>

    <div v-if="error" class="fleet-diff__empty" role="alert">{{ error }}</div>
    <div v-else-if="diff && diff.files.length === 0" class="fleet-diff__empty">{{ $t('fleet.diff.empty') }}</div>

    <div v-else class="fleet-diff__body">
      <nav class="fleet-diff__files" :aria-label="$t('fleet.diff.changedFiles')">
        <button
          v-for="f in diff?.files ?? []"
          :key="f.path"
          type="button"
          class="fleet-diff__file"
          :class="{ 'is-active': f.path === activeFile }"
          :title="f.path"
          @click="scrollTo(f.path)"
        >
          <span class="fleet-diff__badge" :class="`is-${f.status}`">{{ statusLetter(f.status) }}</span>
          <span class="fleet-diff__fname">{{ baseName(f.path) }}</span>
          <span v-if="noteCount(f.path)" class="fleet-diff__ncount">{{ noteCount(f.path) }}</span>
          <span class="fleet-diff__fstat mono"
            ><span class="is-add">+{{ f.additions }}</span> <span class="is-del">−{{ f.deletions }}</span></span
          >
        </button>
      </nav>

      <div ref="scroller" class="fleet-diff__hunks">
        <section
          v-for="f in diff?.files ?? []"
          :key="f.path"
          :ref="(el) => setFileRef(f.path, el)"
          class="fleet-diff__section"
        >
          <h3 class="fleet-diff__fhead mono">
            <span class="fleet-diff__badge" :class="`is-${f.status}`">{{ statusLetter(f.status) }}</span>
            <span v-if="f.oldPath && f.oldPath !== f.path">{{ f.oldPath }} → </span>{{ f.path }}
          </h3>
          <div v-if="f.binary" class="fleet-diff__note-muted">{{ $t('fleet.diff.binary') }}</div>
          <div v-if="f.truncated" class="fleet-diff__note-muted">{{ $t('fleet.diff.truncated') }}</div>
          <table v-if="diffMode === 'unified'" class="fleet-diff__table mono" :class="{ 'is-wrap': wrap }">
            <tbody v-for="(h, hi) in f.hunks" :key="hi">
              <tr class="fleet-diff__hunkhead">
                <td colspan="4">{{ h.header }}</td>
              </tr>
              <template v-for="(l, li) in h.lines" :key="`${hi}-${li}`">
                <tr
                  class="fleet-diff__line"
                  :class="`is-${l.kind}`"
                  :data-diff-line="lineNo(l)"
                  :data-diff-side="sideOf(l)"
                  tabindex="-1"
                >
                  <td class="fleet-diff__no">{{ l.oldNo || '' }}</td>
                  <td class="fleet-diff__no">
                    <button
                      type="button"
                      class="fleet-diff__add"
                      :aria-label="$t('fleet.diff.commentLine', { line: lineNo(l) })"
                      @click="startNote(f.path, l)"
                    >
                      +
                    </button>
                    <span>{{ l.newNo || '' }}</span>
                  </td>
                  <td class="fleet-diff__sign">{{ l.kind === 'add' ? '+' : l.kind === 'del' ? '−' : '' }}</td>
                  <td class="fleet-diff__code">{{ l.text }}</td>
                </tr>
                <tr v-for="n in notesAt(f.path, l)" :key="n.id" class="fleet-diff__noterow">
                  <td colspan="4">
                    <div class="fleet-diff__notecard" :class="{ 'is-resolved': n.resolved }">
                      <div class="fleet-diff__notehead">
                        <span>{{ $t('fleet.diff.noteLine', { line: n.line }) }}</span>
                        <span v-if="n.sentAt" class="fleet-diff__sent">{{ $t('mailPage.view.sent') }}</span>
                        <span v-if="n.resolved" class="fleet-diff__sent">{{ $t('fleet.diff.resolved') }}</span>
                        <q-space />
                        <q-btn
                          dense
                          flat
                          round
                          size="xs"
                          icon="link"
                          :aria-label="$t('fleet.diff.copyLineLink')"
                          @click="copyLocation(f.path, lineNo(l), sideOf(l))"
                        />
                        <q-btn
                          dense
                          flat
                          round
                          size="xs"
                          icon="edit"
                          :aria-label="$t('fleet.diff.editComment')"
                          @click="editNote(n)"
                        />
                        <q-btn
                          dense
                          flat
                          round
                          size="xs"
                          :icon="n.resolved ? 'undo' : 'check'"
                          :aria-label="n.resolved ? $t('fleet.diff.reopen') : $t('fleet.diff.markResolved')"
                          @click="toggleResolved(n)"
                        />
                        <q-btn
                          v-if="!n.retainedForReview"
                          dense
                          flat
                          round
                          size="xs"
                          icon="delete"
                          :aria-label="$t('fleet.diff.deleteComment')"
                          @click="removeNote(n)"
                        />
                      </div>
                      <div class="fleet-diff__notebody">{{ n.body }}</div>
                    </div>
                  </td>
                </tr>
                <tr
                  v-if="draft && draft.path === f.path && draft.line === lineNo(l) && draft.side === sideOf(l)"
                  class="fleet-diff__noterow"
                >
                  <td colspan="4">
                    <div class="fleet-diff__notecard is-editing">
                      <q-input
                        v-model="draft.body"
                        autofocus
                        autogrow
                        dense
                        outlined
                        :placeholder="$t('fleet.diff.commentPlaceholder')"
                        @keydown.ctrl.enter.prevent="saveDraft"
                        @keydown.meta.enter.prevent="saveDraft"
                        @keydown.esc.prevent="draft = undefined"
                      />
                      <div class="fleet-diff__noteactions">
                        <q-btn dense flat no-caps size="sm" :label="$t('common.cancel')" @click="draft = undefined" />
                        <q-btn
                          dense
                          unelevated
                          no-caps
                          size="sm"
                          color="primary"
                          :label="$t('common.save')"
                          :disable="!draft.body.trim()"
                          @click="saveDraft"
                        />
                      </div>
                    </div>
                  </td>
                </tr>
              </template>
            </tbody>
          </table>

          <table v-else class="fleet-diff__table fleet-diff__table--split mono" :class="{ 'is-wrap': wrap }">
            <tbody v-for="(h, hi) in f.hunks" :key="hi">
              <tr class="fleet-diff__hunkhead">
                <td colspan="6">{{ h.header }}</td>
              </tr>
              <template v-for="(pair, pi) in pairSplitLines(h.lines)" :key="`${hi}-${pi}`">
                <tr class="fleet-diff__split-row">
                  <td
                    class="fleet-diff__no fleet-diff__split-cell"
                    :class="pair.left ? `is-${pair.left.kind}` : 'is-empty'"
                    :data-diff-line="pair.left?.kind === 'del' ? pair.left.oldNo : undefined"
                    :data-diff-side="pair.left?.kind === 'del' ? 'old' : undefined"
                    tabindex="-1"
                  >
                    <button
                      v-if="pair.left && pair.left.kind === 'del'"
                      type="button"
                      class="fleet-diff__add"
                      :aria-label="$t('fleet.diff.commentLine', { line: pair.left.oldNo })"
                      @click="startNote(f.path, pair.left)"
                    >
                      +
                    </button>
                    <span>{{ pair.left?.oldNo || '' }}</span>
                  </td>
                  <td
                    class="fleet-diff__sign fleet-diff__split-cell"
                    :class="pair.left ? `is-${pair.left.kind}` : 'is-empty'"
                  >
                    {{ pair.left?.kind === 'del' ? '−' : '' }}
                  </td>
                  <td
                    class="fleet-diff__code fleet-diff__split-code fleet-diff__split-code--left"
                    :class="pair.left ? `is-${pair.left.kind}` : 'is-empty'"
                  >
                    {{ pair.left ? pair.left.text : '' }}
                  </td>
                  <td
                    class="fleet-diff__no fleet-diff__split-cell"
                    :class="pair.right ? `is-${pair.right.kind}` : 'is-empty'"
                    :data-diff-line="pair.right ? pair.right.newNo : undefined"
                    :data-diff-side="pair.right ? 'new' : undefined"
                    tabindex="-1"
                  >
                    <button
                      v-if="pair.right"
                      type="button"
                      class="fleet-diff__add"
                      :aria-label="$t('fleet.diff.commentLine', { line: pair.right.newNo })"
                      @click="startNote(f.path, pair.right)"
                    >
                      +
                    </button>
                    <span>{{ pair.right?.newNo || '' }}</span>
                  </td>
                  <td
                    class="fleet-diff__sign fleet-diff__split-cell"
                    :class="pair.right ? `is-${pair.right.kind}` : 'is-empty'"
                  >
                    {{ pair.right?.kind === 'add' ? '+' : '' }}
                  </td>
                  <td
                    class="fleet-diff__code fleet-diff__split-code"
                    :class="pair.right ? `is-${pair.right.kind}` : 'is-empty'"
                  >
                    {{ pair.right ? pair.right.text : '' }}
                  </td>
                </tr>
                <tr v-for="n in notesForSplitPair(f.path, pair)" :key="n.id" class="fleet-diff__noterow">
                  <td colspan="6">
                    <div class="fleet-diff__notecard" :class="{ 'is-resolved': n.resolved }">
                      <div class="fleet-diff__notehead">
                        <span class="mono">{{ n.side === 'old' ? `-L${n.line}` : `+L${n.line}` }}</span>
                        <span>{{ $t('fleet.diff.noteLine', { line: n.line }) }}</span>
                        <span v-if="n.sentAt" class="fleet-diff__sent">{{ $t('mailPage.view.sent') }}</span>
                        <span v-if="n.resolved" class="fleet-diff__sent">{{ $t('fleet.diff.resolved') }}</span>
                        <q-space />
                        <q-btn
                          dense
                          flat
                          round
                          size="xs"
                          icon="link"
                          :aria-label="$t('fleet.diff.copyLineLink')"
                          @click="copyLocation(f.path, n.line, n.side)"
                        />
                        <q-btn
                          dense
                          flat
                          round
                          size="xs"
                          icon="edit"
                          :aria-label="$t('fleet.diff.editComment')"
                          @click="editNote(n)"
                        />
                        <q-btn
                          dense
                          flat
                          round
                          size="xs"
                          :icon="n.resolved ? 'undo' : 'check'"
                          :aria-label="n.resolved ? $t('fleet.diff.reopen') : $t('fleet.diff.markResolved')"
                          @click="toggleResolved(n)"
                        />
                        <q-btn
                          v-if="!n.retainedForReview"
                          dense
                          flat
                          round
                          size="xs"
                          icon="delete"
                          :aria-label="$t('fleet.diff.deleteComment')"
                          @click="removeNote(n)"
                        />
                      </div>
                      <div class="fleet-diff__notebody">{{ n.body }}</div>
                    </div>
                  </td>
                </tr>
                <tr v-if="isDraftOnSplitPair(f.path, pair) && draft" class="fleet-diff__noterow">
                  <td colspan="6">
                    <div class="fleet-diff__notecard is-editing">
                      <q-input
                        v-model="draft.body"
                        autofocus
                        autogrow
                        dense
                        outlined
                        :placeholder="$t('fleet.diff.commentPlaceholder')"
                        @keydown.ctrl.enter.prevent="saveDraft"
                        @keydown.meta.enter.prevent="saveDraft"
                        @keydown.esc.prevent="draft = undefined"
                      />
                      <div class="fleet-diff__noteactions">
                        <q-btn dense flat no-caps size="sm" :label="$t('common.cancel')" @click="draft = undefined" />
                        <q-btn
                          dense
                          unelevated
                          no-caps
                          size="sm"
                          color="primary"
                          :label="$t('common.save')"
                          :disable="!draft.body.trim()"
                          @click="saveDraft"
                        />
                      </div>
                    </div>
                  </td>
                </tr>
              </template>
            </tbody>
          </table>
        </section>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { i18n as workflowI18n } from '../../../i18n';

import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch, type ComponentPublicInstance } from 'vue';
import { useRoute, useRouter, type RouteLocationRaw } from 'vue-router';
import { copyToClipboard, Notify } from 'quasar';
import * as api from '../api';
import type { DiffLine, DiffResult, Note, ReviewProgress } from '../api';
import { useFleet } from '../useFleet';
import StatusGlyph from './StatusGlyph.vue';

const props = defineProps<{ workspaceId: string; active: boolean; reviewTarget?: RouteLocationRaw }>();
const { state, availableAgents, agentLabel, focusTerminal, openPanel, refreshTerminals } = useFleet();
const route = useRoute();
const router = useRouter();

type DiffViewMode = 'unified' | 'split';
type SplitPair = { left: DiffLine | null; right: DiffLine | null };
const DIFF_MODE_KEY = 'fleet:diffMode';

function readDiffMode(): DiffViewMode {
  try {
    return window.localStorage.getItem(DIFF_MODE_KEY) === 'split' ? 'split' : 'unified';
  } catch {
    return 'unified';
  }
}

const diffMode = ref<DiffViewMode>(readDiffMode());
function setDiffMode(mode: DiffViewMode) {
  diffMode.value = mode;
  try {
    window.localStorage.setItem(DIFF_MODE_KEY, mode);
  } catch {
    /* ignore storage errors */
  }
}

const linkedCodingTaskId = computed(() => {
  const queryTask = typeof route.query.codingTask === 'string' ? route.query.codingTask.trim() : '';
  if (queryTask) return queryTask;
  const wsTerminal = state.terminals.find((t) => t.workspaceId === props.workspaceId && t.taskId);
  return wsTerminal?.taskId ?? '';
});

const effectiveReviewRoute = computed<RouteLocationRaw>(() => {
  if (props.reviewTarget) return props.reviewTarget;
  return {
    name: 'tasks',
    query: linkedCodingTaskId.value ? { focus: linkedCodingTaskId.value, review: '1' } : { review: '1' },
  };
});

const diff = ref<DiffResult | null>(null);
const notes = ref<Note[]>([]);
const progress = ref<ReviewProgress>();
const sending = ref(false);
const loading = ref(false);
const error = ref('');
const wrap = ref(false);
const activeFile = ref('');
const missingLocation = ref(false);
const changingNote = ref('');
const scroller = ref<HTMLElement | null>(null);
const fileRefs = new Map<string, HTMLElement>();
const draft = ref<Pick<Note, 'path' | 'line' | 'side' | 'body' | 'lineText' | 'evidenceId'> & { id?: string }>();
let readVersion = 0;

const agentTerminals = computed(() =>
  state.terminals.filter(
    (t) =>
      t.workspaceId === props.workspaceId &&
      t.agent !== 'shell' &&
      !t.runId &&
      (t.status === 'idle' || t.status === 'done'),
  ),
);
const repairActive = computed(() => ['starting', 'repairing', 'waiting'].includes(progress.value?.stage ?? ''));
const repairTerminal = computed(() =>
  state.terminals.find((t) => t.id === progress.value?.terminalId && t.workspaceId === props.workspaceId),
);
const pendingNotes = computed(() => notes.value.filter((n) => !n.resolved));
const canOpenReview = computed(() =>
  Boolean(
    diff.value &&
    !error.value &&
    !pendingNotes.value.length &&
    (!progress.value?.stage || progress.value.stage === 'review'),
  ),
);
const staleNotes = computed(() => {
  const current = diff.value?.evidenceId;
  return current ? notes.value.filter((note) => current !== note.evidenceId) : [];
});
const staleIds = computed(() => new Set(staleNotes.value.map((note) => note.id)));

async function load() {
  const version = ++readVersion;
  loading.value = true;
  try {
    const [d, ns] = await Promise.all([api.getDiff(props.workspaceId), api.listNotes(props.workspaceId)]);
    if (version !== readVersion) return;
    diff.value = d;
    notes.value = ns.items;
    progress.value = ns.progress;
    error.value = '';
    if (!d.files.some((file) => file.path === activeFile.value)) activeFile.value = d.files[0]?.path ?? '';
  } catch (e) {
    if (version === readVersion) error.value = api.errText(e);
  } finally {
    if (version === readVersion) loading.value = false;
  }
}

const sideOf = (l: DiffLine) => (l.kind === 'del' ? 'old' : 'new');
const lineNo = (l: DiffLine) => (l.kind === 'del' ? l.oldNo : l.newNo);
const notesAt = (path: string, l: DiffLine) =>
  notes.value.filter(
    (n) => !staleIds.value.has(n.id) && n.path === path && n.line === lineNo(l) && n.side === sideOf(l),
  );

function pairSplitLines(lines: readonly DiffLine[]): SplitPair[] {
  const out: SplitPair[] = [];
  let i = 0;
  while (i < lines.length) {
    const cur = lines[i]!;
    if (cur.kind === 'ctx') {
      out.push({ left: cur, right: cur });
      i++;
      continue;
    }
    const dels: DiffLine[] = [];
    const adds: DiffLine[] = [];
    while (i < lines.length && lines[i]!.kind === 'del') {
      dels.push(lines[i]!);
      i++;
    }
    while (i < lines.length && lines[i]!.kind === 'add') {
      adds.push(lines[i]!);
      i++;
    }
    const maxLen = Math.max(dels.length, adds.length);
    for (let k = 0; k < maxLen; k++) {
      out.push({ left: dels[k] ?? null, right: adds[k] ?? null });
    }
  }
  return out;
}

function notesForSplitPair(path: string, pair: SplitPair): Note[] {
  const list: Note[] = [];
  if (pair.left && pair.left.kind === 'del') {
    list.push(...notesAt(path, pair.left));
  }
  if (pair.right) {
    list.push(...notesAt(path, pair.right));
  }
  return list;
}

function isDraftOnSplitPair(path: string, pair: SplitPair): boolean {
  const d = draft.value;
  if (!d || d.path !== path) return false;
  if (pair.left && pair.left.kind === 'del' && d.side === 'old' && d.line === pair.left.oldNo) return true;
  if (pair.right && d.side === 'new' && d.line === pair.right.newNo) return true;
  return false;
}
const noteCount = (path: string) => notes.value.filter((n) => n.path === path && !n.resolved).length;
const baseName = (p: string) => p.split('/').pop() || p;
const short = (sha?: string) => (sha ? sha.slice(0, 8) : '');
const statusLetter = (s: string) => ({ added: 'A', deleted: 'D', renamed: 'R', untracked: 'U' })[s] ?? 'M';

function setFileRef(path: string, el: Element | ComponentPublicInstance | null) {
  if (el instanceof HTMLElement) fileRefs.set(path, el);
  else if (el === null) fileRefs.delete(path);
}

function scrollTo(path: string) {
  activeFile.value = path;
  fileRefs.get(path)?.scrollIntoView({ block: 'start' });
}

function startNote(path: string, l: DiffLine) {
  draft.value = {
    path,
    line: lineNo(l),
    side: sideOf(l),
    body: '',
    lineText: l.text,
    evidenceId: diff.value?.evidenceId ?? '',
  };
}

function editNote(n: Note) {
  draft.value = {
    id: n.id,
    path: n.path,
    line: n.line,
    side: n.side,
    body: n.body,
    lineText: n.lineText,
    evidenceId: n.evidenceId,
  };
}

async function saveDraft() {
  const d = draft.value;
  if (!d || !d.body.trim()) return;
  const workspaceId = props.workspaceId;
  try {
    await api.upsertNote({ ...d, workspaceId, body: d.body.trim() });
    if (workspaceId !== props.workspaceId) return;
    if (draft.value === d) draft.value = undefined;
    await load();
  } catch (e) {
    Notify.create({ type: 'negative', message: api.errText(e) });
  }
}

async function toggleResolved(n: Note) {
  await updateReviewNote(n, () => api.upsertNote({ ...n, resolved: !n.resolved }));
}

async function reanchor(note: Note) {
  const evidenceId = diff.value?.evidenceId;
  if (!evidenceId) return;
  await updateReviewNote(note, async () => {
    const moved = await api.upsertNote({ ...note, evidenceId }, true);
    if (moved.workspaceId === props.workspaceId) activeFile.value = moved.path;
  });
}

async function updateReviewNote(note: Note, action: () => Promise<unknown>) {
  if (changingNote.value) return;
  changingNote.value = note.id;
  try {
    await action();
    if (note.workspaceId === props.workspaceId) await load();
  } catch (e) {
    Notify.create({ type: 'negative', message: api.errText(e) });
  } finally {
    changingNote.value = '';
  }
}

async function removeNote(n: Note) {
  try {
    await api.deleteNote(n.id);
    if (n.workspaceId === props.workspaceId) await load();
  } catch (e) {
    Notify.create({ type: 'negative', message: api.errText(e) });
  }
}

async function send(terminalId: string, agent = '') {
  if (sending.value) return;
  const workspaceId = props.workspaceId;
  const retry = progress.value?.stage === 'interrupted' ? progress.value.handoffId : '';
  sending.value = true;
  try {
    const res = await api.sendNotes(workspaceId, terminalId, agent, false, retry);
    if (workspaceId !== props.workspaceId) return;
    const review = await api.listNotes(workspaceId);
    if (workspaceId !== props.workspaceId) return;
    progress.value = review.progress;
    notes.value = review.items;
    const message = review.progress?.handoffId ? 'codingWorkflow.review.repairAccepted' : 'fleet.diff.sentNotes';
    Notify.create({ type: 'positive', message: workflowI18n.global.t(message, { count: res.sent }) });
    await refreshTerminals();
    if (workspaceId === props.workspaceId) focusTerminal(res.terminalId);
  } catch (e) {
    if (workspaceId === props.workspaceId) {
      Notify.create({ type: 'negative', message: api.errText(e) });
      await load();
    }
  } finally {
    sending.value = false;
  }
}

async function copyLocation(path: string, line?: number, side?: string) {
  try {
    const target = router.resolve({
      name: 'fleet',
      query: { ws: props.workspaceId, view: 'diff', file: path, line, side },
    });
    await copyToClipboard(new URL(target.href, window.location.href).href);
    Notify.create({ type: 'positive', message: workflowI18n.global.t('fleet.diff.linkCopied') });
  } catch (e) {
    Notify.create({ type: 'negative', message: api.errText(e) });
  }
}

watch(
  [diff, () => props.active, () => route.query],
  async ([shown, active, query]) => {
    missingLocation.value = false;
    const { ws, file, line, side, view } = query;
    if (!active || !shown || ws !== props.workspaceId || view !== 'diff' || typeof file !== 'string') return;
    await nextTick();
    if (shown !== diff.value || query !== route.query || !props.active) return;
    const section = fileRefs.get(file);
    if (!section) {
      missingLocation.value = true;
      return;
    }
    scrollTo(file);
    if (line === undefined) return;
    const number = typeof line === 'string' && /^\d+$/.test(line) ? Number(line) : 0;
    const revision = side === 'old' ? 'old' : 'new';
    const row = section.querySelector<HTMLElement>(`[data-diff-line="${number}"][data-diff-side="${revision}"]`);
    if (!row) {
      missingLocation.value = true;
      return;
    }
    row.scrollIntoView({ block: 'center' });
    row.focus({ preventScroll: true });
  },
  { flush: 'post' },
);

onMounted(load);
watch([() => props.active, () => progress.value?.handoffId], ([active, handoffId], _, onCleanup) => {
  if (!active || !handoffId) return;
  let live = true;
  let polling = false;
  const workspaceId = props.workspaceId;
  const progressTimer = setInterval(async () => {
    if (polling || loading.value || sending.value || document.hidden) return;
    polling = true;
    try {
      const review = await api.listNotes(workspaceId);
      if (live && workspaceId === props.workspaceId) progress.value = review.progress;
    } catch {
      // The last successful review response stays visible while a refresh can retry.
    } finally {
      polling = false;
    }
  }, 3000);
  onCleanup(() => {
    live = false;
    clearInterval(progressTimer);
  });
});
onBeforeUnmount(() => readVersion++);
watch(
  () => props.workspaceId,
  () => {
    diff.value = null;
    notes.value = [];
    progress.value = undefined;
    draft.value = undefined;
    activeFile.value = '';
    void load();
  },
);
watch(
  () => props.active,
  (a) => {
    if (a) void load();
  },
);
</script>

<style scoped lang="sass">
.fleet-diff__progress
  display: flex
  align-items: center
  flex-wrap: wrap
  justify-content: space-between
  gap: var(--nt-space-2) var(--nt-space-4)
  padding: var(--nt-space-3)
  background: var(--nt-bg-1)
  border-block-end: 1px solid var(--nt-border-1)
.fleet-diff__progress-text
  display: grid
  gap: var(--nt-space-1)
  min-width: 0
  color: var(--nt-text-2)
  overflow-wrap: anywhere
  font-size: var(--nt-fs-caption)
  strong
    color: var(--nt-text-1)
    font-size: var(--nt-fs-panel)
.fleet-diff__progress-meta,
.fleet-diff__progress-actions
  display: flex
  align-items: baseline
  flex-wrap: wrap
  gap: var(--nt-space-1) var(--nt-space-3)
  min-width: 0
.fleet-diff__progress-actions .q-btn
  min-height: calc(var(--nt-space-8) + var(--nt-space-3))
.fleet-diff__stale,
.fleet-diff__location
  margin: 0
  padding: var(--nt-space-2) var(--nt-space-3)
  color: var(--nt-text-1)
  border-block-end: 1px solid var(--nt-border-1)
.fleet-diff__stale
  max-height: 40%
  overflow: auto
  summary
    cursor: pointer
    color: var(--nt-warn)
.fleet-diff__stale-note
  padding-block: var(--nt-space-2)
  border-block-start: 1px solid var(--nt-border-1)
  overflow-wrap: anywhere
.fleet-diff__line:focus-visible,
.fleet-diff__split-cell:focus-visible
  outline: var(--focus-ring)
  outline-offset: -2px
.fleet-diff
  display: flex
  flex-direction: column
  height: 100%
  min-height: 0
  background: var(--nt-data-inset)
.fleet-diff__bar
  display: flex
  flex-wrap: wrap
  align-items: center
  gap: var(--nt-space-2)
  padding: var(--nt-space-1) var(--nt-space-3)
  border-bottom: 1px solid var(--nt-border-1)
  font-size: var(--nt-fs-caption)
  color: var(--nt-text-2)
  .q-btn,
  .fleet-diff__stat
    white-space: nowrap
  .fleet-diff__base
    min-width: 0
    overflow-wrap: anywhere
  @media (max-width: 799px)
    .q-space
      display: none
  @media (max-width: 559px)
    .q-btn
      min-height: calc(var(--nt-space-8) + var(--nt-space-3))
.fleet-diff__mode
  display: inline-flex
  align-items: center
  gap: calc(var(--nt-space-1) / 2)
  padding: calc(var(--nt-space-1) / 2)
  border: 1px solid var(--nt-border-1)
  border-radius: var(--nt-radius-m)
  background: var(--nt-bg-1)
.fleet-diff__mode-btn
  height: 24px
  padding: 0 var(--nt-space-2)
  border: 1px solid transparent
  border-radius: var(--nt-radius-s)
  background: transparent
  color: var(--nt-text-2)
  font: inherit
  font-size: var(--nt-fs-micro)
  cursor: pointer
  &:hover
    color: var(--nt-text-0)
  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 2px
  &.is-active
    border-color: var(--nt-accent-border)
    background: var(--nt-accent-soft)
    color: var(--nt-text-0)
.mono
  font-family: var(--nt-font-mono)
  font-variant-numeric: tabular-nums
.is-add
  color: var(--nt-success)
.is-del
  color: var(--nt-danger)
.fleet-diff__empty
  padding: var(--nt-space-6)
  color: var(--nt-text-2)
  text-align: center
.fleet-diff__body
  display: flex
  flex: 1
  min-height: 0
  @media (max-width: 799px)
    flex-direction: column
.fleet-diff__files
  width: 220px
  flex: none
  overflow: auto
  border-right: 1px solid var(--nt-border-1)
  padding: var(--nt-space-1)
  @media (max-width: 799px)
    width: 100%
    max-height: 30%
    border-right: 0
    border-bottom: 1px solid var(--nt-border-1)
.fleet-diff__file
  display: flex
  align-items: center
  gap: var(--nt-space-1)
  width: 100%
  min-height: 30px
  padding: 0 var(--nt-space-2)
  border: 0
  border-radius: var(--nt-radius-s)
  background: transparent
  color: var(--nt-text-1)
  font-size: var(--nt-fs-caption)
  text-align: left
  cursor: pointer
  &:hover, &.is-active
    background: var(--nt-bg-2)
  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 2px
.fleet-diff__fname
  flex: 1
  min-width: 0
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap
.fleet-diff__fstat
  font-size: var(--nt-fs-micro)
.fleet-diff__ncount
  padding: 0 var(--nt-space-1)
  border-radius: var(--nt-radius-pill)
  background: var(--nt-accent-soft)
  color: var(--nt-accent)
  font-size: var(--nt-fs-micro)
.fleet-diff__badge
  width: 16px
  flex: none
  font-family: var(--nt-font-mono)
  font-size: var(--nt-fs-micro)
  text-align: center
  color: var(--nt-warn)
  &.is-added, &.is-untracked
    color: var(--nt-success)
  &.is-deleted
    color: var(--nt-danger)
  &.is-renamed
    color: var(--nt-info)
.fleet-diff__hunks
  flex: 1
  min-width: 0
  overflow: auto
.fleet-diff__section
  margin-bottom: var(--nt-space-3)
.fleet-diff__fhead
  position: sticky
  top: 0
  z-index: 1
  display: flex
  align-items: center
  gap: var(--nt-space-1)
  margin: 0
  padding: var(--nt-space-1) var(--nt-space-3)
  border-bottom: 1px solid var(--nt-border-1)
  background: var(--nt-bg-2)
  color: var(--nt-text-1)
  font-size: var(--nt-fs-caption)
  font-weight: 600
.fleet-diff__note-muted
  padding: var(--nt-space-2) var(--nt-space-3)
  color: var(--nt-text-3)
  font-size: var(--nt-fs-caption)
.fleet-diff__table
  width: 100%
  border-collapse: collapse
  font-size: var(--nt-fs-caption)
  line-height: 1.5
.fleet-diff__hunkhead td
  padding: var(--nt-space-1) var(--nt-space-3)
  color: var(--nt-info)
  background: var(--nt-bg-1)
.fleet-diff__table--split
  table-layout: fixed
  .fleet-diff__split-code
    width: 50%
    overflow: hidden
    text-overflow: ellipsis
  .fleet-diff__split-code--left
    border-right: 1px solid var(--nt-border-1)
.fleet-diff__split-cell,
.fleet-diff__split-code
  &.is-add
    background: color-mix(in srgb, var(--nt-success) 12%, transparent)
  &.is-del
    background: color-mix(in srgb, var(--nt-danger) 12%, transparent)
  &.is-empty
    background: var(--nt-tile-bg)
.fleet-diff__split-row:hover .fleet-diff__add
  opacity: 1
.fleet-diff__line
  &.is-add
    background: color-mix(in srgb, var(--nt-success) 12%, transparent)
  &.is-del
    background: color-mix(in srgb, var(--nt-danger) 12%, transparent)
  &:hover .fleet-diff__add
    opacity: 1
.fleet-diff__no
  position: relative
  width: 48px
  padding: 0 var(--nt-space-1)
  color: var(--nt-text-3)
  text-align: right
  user-select: none
  white-space: nowrap
.fleet-diff__add
  position: absolute
  left: 0
  top: 0
  width: 18px
  height: 100%
  padding: 0
  border: 0
  border-radius: var(--nt-radius-s)
  background: var(--nt-accent)
  color: var(--nt-on-accent)
  font-weight: 700
  cursor: pointer
  opacity: 0
  &:focus-visible
    opacity: 1
    outline: var(--focus-ring)
    outline-offset: 2px
.fleet-diff__sign
  width: 16px
  color: var(--nt-text-3)
  user-select: none
.fleet-diff__code
  padding-right: var(--nt-space-3)
  color: var(--nt-text-1)
  white-space: pre
.is-wrap .fleet-diff__code
  white-space: pre-wrap
  word-break: break-all
.fleet-diff__noterow td
  padding: var(--nt-space-1) var(--nt-space-3) var(--nt-space-2) var(--nt-space-6)
.fleet-diff__notecard
  min-width: 240px
  max-width: 640px
  padding: var(--nt-space-2) var(--nt-space-3)
  border: 1px solid var(--nt-accent-border)
  border-radius: var(--nt-radius-m)
  background: var(--nt-bg-2)
  font-family: var(--nt-font-sans)
  &.is-resolved
    opacity: .6
.fleet-diff__notehead
  display: flex
  align-items: center
  gap: var(--nt-space-2)
  color: var(--nt-text-2)
  font-size: var(--nt-fs-micro)
  white-space: nowrap
.fleet-diff__sent
  color: var(--nt-success)
.fleet-diff__notebody
  color: var(--nt-text-1)
  white-space: pre-wrap
.fleet-diff__noteactions
  display: flex
  justify-content: flex-end
  gap: var(--nt-space-2)
  margin-top: var(--nt-space-2)
</style>
