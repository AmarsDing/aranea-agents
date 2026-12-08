<template>
  <div class="fleet-runs">
    <aside class="fleet-runs__list">
      <header class="fleet-runs__bar">
        <span class="fleet-runs__count">{{ $t('fleet.runs.count', { count: runs.length }) }}</span>
        <q-space />
        <q-btn dense unelevated no-caps color="primary" icon="add" :label="$t('schedulePage.btnNew')" @click="openNew" />
      </header>
      <button
        v-for="r in runs"
        :key="r.id"
        type="button"
        class="fleet-run"
        :class="{ 'is-active': r.id === currentId }"
        @click="select(r.id)"
      >
        <div class="fleet-run__obj">{{ r.objective }}</div>
        <div class="fleet-run__meta mono">
          <span :class="`is-${r.status}`">{{ runStatus(r.status) }}</span>
          <span>{{ $t('fleet.runs.taskProgress', { done: r.doneCount, total: r.taskCount }) }}</span>
          <span v-if="r.unread" class="fleet-run__q">{{ $t('fleet.runs.awaitingAnswers', { count: r.unread }) }}</span>
          <span>{{ ago(r.createdAt) }}</span>
        </div>
      </button>
      <div v-if="runs.length === 0" class="fleet-runs__empty">
        {{ $t('fleet.runs.empty') }}
      </div>
    </aside>

    <section class="fleet-runs__detail">
      <template v-if="creating">
        <h3>{{ $t('fleet.runs.create') }}</h3>
        <div class="fleet-runs__form">
          <q-select
            v-model="form.projectId"
            dense
            outlined
            emit-value
            map-options
            :label="$t('cc.compose.project')"
            :options="projectOptions"
          />
          <q-input
            v-model="form.objective"
            dense
            outlined
            autogrow
            type="textarea"
            :label="$t('fleet.runs.objective')"
            :placeholder="$t('fleet.runs.objectiveExample')"
          />
          <div class="fleet-runs__row">
            <q-select
              v-model="form.agent"
              class="col"
              dense
              outlined
              emit-value
              map-options
              :label="$t('fleet.runs.coordinatorAgent')"
              :options="agentOptions"
            />
            <q-toggle v-model="form.fullAccess" dense :label="$t('fleet.runs.workersFullAccess')" />
          </div>
          <i18n-t keypath="fleet.runs.coordinatorHint" tag="p" class="fleet-runs__hint" scope="global">
            <template #cli><code>fleetctl</code></template>
          </i18n-t>
          <div class="fleet-runs__row">
            <q-space />
            <q-btn flat no-caps :label="$t('common.cancel')" @click="creating = false" />
            <q-btn
              unelevated
              no-caps
              color="primary"
              :label="$t('fleet.runs.startCoordinator')"
              :loading="busy"
              :disable="!form.projectId || !form.objective.trim()"
              @click="create"
            />
          </div>
        </div>
      </template>

      <template v-else-if="detail">
        <header class="fleet-runs__dhead">
          <div>
            <h3 ref="detailHeading" tabindex="-1">{{ detail.run.objective }}</h3>
            <div class="fleet-run__meta mono">
              <span :class="`is-${detail.run.status}`" aria-live="polite">{{ runStatus(detail.run.status) }}</span>
              <span>{{ $t('cc.compose.coordinator') }} {{ agentLabel(detail.run.agent) }}</span>
              <span>{{ detail.run.id }}</span>
            </div>
          </div>
          <q-space />
          <q-btn
            dense
            flat
            no-caps
            icon="terminal"
            :label="$t('fleet.runs.coordinatorTerminal')"
            :disable="!hasTerminal(detail.run.coordinatorTerminalId)"
            @click="focusTerminal(detail.run.coordinatorTerminalId)"
          />
          <q-btn
            v-if="detail.run.status === 'running'"
            dense
            flat
            no-caps
            color="negative"
            icon="stop"
            :label="$t('cc.action.stop')"
            @click="stop"
          />
          <q-btn
            v-if="canResume"
            class="fleet-runs__resume"
            unelevated
            no-caps
            color="primary"
            icon="play_arrow"
            :label="t('company.attention.resumeRun')"
            :loading="Boolean(resumingId)"
            @click="resume"
          />
        </header>
        <div v-if="detail.runnerConnections.length" class="fleet-run__connections" aria-live="polite">
          <span v-for="runner in detail.runnerConnections" :key="runner.id">
            <b class="mono">{{ runner.id }}</b>
            · {{ t(runner.state === 'online' ? 'fleet.runs.runnerOnline' : runner.state === 'offline' ? 'fleet.runs.runnerOffline' : 'fleet.runs.runnerUnknown') }}
            <span v-if="runner.agents.length"> · {{ runner.agents.map(agentLabel).join(', ') }}</span>
          </span>
        </div>
        <p v-if="canResume" class="fleet-runs__resume-hint">{{ t('company.attention.resumeRunHint') }}</p>
        <p v-if="resumingId === detail.run.id" class="fleet-runs__resume-hint" role="status">
          {{ t('company.attention.resumingRun') }}
        </p>
        <p v-if="resumeError?.id === detail.run.id" class="fleet-runs__resume-error" role="alert">
          {{ t('company.attention.resumeRunError', { message: resumeError.message }) }}
        </p>

        <h4>{{ $t('fleet.runs.tasksCount', { count: detail.tasks.length }) }}</h4>
        <table class="fleet-runs__table">
          <thead>
            <tr>
              <th>{{ $t('fleet.runs.task') }}</th>
              <th>{{ $t('schedulePage.fieldStatus') }}</th>
              <th>worker</th>
              <th>{{ $t('chat.toolResult') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="task in detail.tasks" :key="task.id">
              <td>
                <div class="fleet-runs__ttitle">{{ task.title }}</div>
                <div class="fleet-runs__muted mono">
                  {{ task.id }}<template v-if="task.deps.length"> · {{ $t('fleet.runs.dependsOn', { tasks: task.deps.join(', ') }) }}</template>
                </div>
              </td>
              <td>
                <span
                  class="fleet-runs__status"
                  :class="`is-${task.outcome === 'interrupted' ? task.outcome : task.status}`"
                >
                  {{ taskStatus(task) }}
                </span>
              </td>
              <td>
                <button
                  v-if="task.workerTerminalId || task.workerWorkspaceId"
                  type="button"
                  class="fleet-runs__link"
                  :title="task.workerWorkspaceId || undefined"
                  @click="openWorker(task)"
                >
                  <StatusGlyph v-if="task.workerTerminalId" :status="workerStatus(task.workerTerminalId)" />
                  {{ workerLabel(task) }}
                </button>
                <span v-else-if="task.runnerId" class="mono">
                  {{ t('fleet.runs.remoteHost', { id: task.runnerId }) }}
                </span>
                <span v-else class="fleet-runs__muted">{{ t('company.attention.noWorker') }}</span>
              </td>
              <td class="fleet-runs__summary">
                {{ task.summary }}
                <div v-if="task.resultSha" class="mono" :title="task.resultSha">{{ task.resultSha.slice(0, 12) }}</div>
              </td>
            </tr>
            <tr v-if="detail.tasks.length === 0">
              <td colspan="4" class="fleet-runs__muted">{{ $t('fleet.runs.noTasks') }}</td>
            </tr>
          </tbody>
        </table>

        <details v-if="detail.attempts.length">
          <summary>{{ t('company.attention.attempts', { count: detail.attempts.length }) }}</summary>
          <ol class="fleet-runs__msgs">
            <li v-for="attempt in detail.attempts" :key="attempt.dispatchId" class="fleet-msg">
              <div class="fleet-msg__head mono">
                <span>{{ attempt.title }}</span>
                <span>{{ taskStatus(attempt) }}</span>
                <span>{{ attempt.dispatchId }}</span>
                <span v-if="attempt.runnerId">{{ t('fleet.runs.remoteHost', { id: attempt.runnerId }) }}</span>
              </div>
              <div v-if="attempt.baseSha" class="fleet-msg__body mono">
                {{ attempt.baseSha.slice(0, 12)
                }}<span v-if="attempt.resultSha"> → {{ attempt.resultSha.slice(0, 12) }}</span>
              </div>
              <button
                v-if="attempt.workerWorkspaceId"
                type="button"
                class="fleet-runs__link"
                @click="openWorker(attempt)"
              >
                {{ t('company.attention.openWorktree') }}
              </button>
              <details v-if="attempt.runnerLog">
                <summary>{{ t('fleet.runs.remoteLog') }}</summary>
                <div class="fleet-msg__body mono">{{ attempt.runnerLog }}</div>
              </details>
            </li>
          </ol>
        </details>

        <h4>{{ $t('mailPage.view.inbox') }}</h4>
        <ol class="fleet-runs__msgs">
          <li
            v-for="m in detail.messages"
            :key="m.id"
            class="fleet-msg"
            :class="{ 'is-question': m.type === 'question' && !m.answer && canAnswer(m) }"
          >
            <div class="fleet-msg__head mono">
              <span>{{
                m.humanOnly && canAnswer(m) ? t('company.attention.humanDecision') : (MSG_TEXT[m.type] ?? m.type)
              }}</span>
              <span>{{ m.from }}</span>
              <span>{{ ago(m.createdAt) }}</span>
            </div>
            <div class="fleet-msg__body">{{ m.body || m.subject }}</div>
            <div v-if="m.type === 'question'" class="fleet-msg__answer">
              <template v-if="m.answer">{{ $t('fleet.runs.answerText', { answer: m.answer }) }}</template>
              <span v-else-if="!canAnswer(m)" class="fleet-runs__muted">
                {{ t('company.attention.closedDispatchQuestion') }}
              </span>
              <template v-else>
                <q-btn
                  v-for="o in m.options"
                  :key="o"
                  dense
                  outline
                  no-caps
                  size="sm"
                  color="primary"
                  :label="o"
                  @click="answer(m.id, o)"
                />
                <q-input
                  v-model="answers[m.id]"
                  dense
                  outlined
                  class="col"
                  :placeholder="$t('fleet.runs.replyPlaceholder')"
                  @keydown.enter.prevent="answer(m.id, answers[m.id] ?? '')"
                />
                <q-btn
                  dense
                  unelevated
                  no-caps
                  size="sm"
                  color="primary"
                  :label="$t('fleet.runs.reply')"
                  :disable="!(answers[m.id] ?? '').trim()"
                  @click="answer(m.id, answers[m.id] ?? '')"
                />
              </template>
            </div>
          </li>
          <li v-if="detail.messages.length === 0" class="fleet-runs__muted">{{ $t('fleet.runs.noMessages') }}</li>
        </ol>
      </template>

      <div v-else class="fleet-runs__empty">{{ $t('fleet.runs.selectOrCreate') }}</div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { i18n as workflowI18n } from '../../../i18n';
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue';
import { useRoute } from 'vue-router';
import { useI18n } from 'vue-i18n';
import { Dialog, Notify } from 'quasar';
import * as api from '../api';
import type { Message, Run, RunDetail, Task } from '../api';
import { ago, useFleet } from '../useFleet';
import { createOfficeTask } from '../../office/api';
import { randomUUID } from '../../../utils/uuid';
import StatusGlyph from './StatusGlyph.vue';

const { state, availableAgents, agentLabel, focusTerminal, selectWorkspace, refreshTerminals, refreshWorkspaces } =
  useFleet();

const RUN_TEXT = computed<Record<string, string>>(() => ({
  running: workflowI18n.global.t('fleet.runs.inProgress'),
  done: workflowI18n.global.t('fleet.runs.completed'),
  stopped: workflowI18n.global.t('fleet.runs.stopped'),
}));
const TASK_TEXT = computed<Record<string, string>>(() => ({
  pending: workflowI18n.global.t('fleet.runs.waitingDependencies'),
  ready: workflowI18n.global.t('fleet.runs.ready'),
  dispatched: workflowI18n.global.t('fleet.runs.inProgress'),
  completed: workflowI18n.global.t('fleet.board.finished'),
  failed: workflowI18n.global.t('common.status.failed'),
  blocked: workflowI18n.global.t('fleet.runs.blocked'),
}));
const MSG_TEXT = computed<Record<string, string>>(() => ({
  worker_done: workflowI18n.global.t('fleet.runs.report'),
  question: workflowI18n.global.t('fleet.runs.question'),
  answer: workflowI18n.global.t('fleet.runs.answer'),
  status: workflowI18n.global.t('schedulePage.fieldStatus'),
  escalation: workflowI18n.global.t('fleet.runs.escalation'),
}));

const runs = ref<Run[]>([]);
const route = useRoute();
const { t } = useI18n();
const currentId = ref(typeof route.query.run === 'string' ? route.query.run : '');
const detail = ref<RunDetail | null>(null);
const detailHeading = ref<HTMLElement>();
const creating = ref(false);
const busy = ref(false);
const resumingId = ref('');
const resumeError = ref<{ id: string; message: string }>();
const answers = reactive<Record<string, string>>({});
let loadVersion = 0;
let pendingRun: { signature: string; requestId: string; officeTaskId?: string } | undefined;
const form = reactive({ projectId: '', objective: '', agent: '', fullAccess: false });

const projectOptions = computed(() =>
  state.projects.filter((p) => p.isGit).map((p) => ({ label: p.name, value: p.id })),
);
const agentOptions = computed(() => availableAgents.value.map((a) => ({ label: a.label, value: a.id })));
const hasTerminal = (id: string) => state.terminals.some((t) => t.id === id);
const workerStatus = (id: string) => state.terminals.find((t) => t.id === id)?.status ?? 'exited';
const canResume = computed(() => detail.value?.run.status === 'stopped' || detail.value?.run.status === 'interrupted');

function runStatus(status: string) {
  return status === 'interrupted' ? t('company.attention.runInterrupted') : (RUN_TEXT.value[status] ?? status);
}

function taskStatus(task: Task) {
  return task.outcome === 'interrupted'
    ? t('company.attention.runInterrupted')
    : (TASK_TEXT.value[task.status] ?? task.status);
}

function workerLabel(task: Task) {
  const workspace = state.workspaces.find((item) => item.id === task.workerWorkspaceId);
  const agent = task.workerAgent ? agentLabel(task.workerAgent) : '';
  return [agent, workspace?.name || task.workerWorkspaceId].filter(Boolean).join(' · ') || task.workerTerminalId;
}

function canAnswer(message: Message) {
  return (
    detail.value?.run.status === 'running' &&
    detail.value.tasks.some(
      (task) =>
        task.id === message.taskId &&
        task.dispatchId === message.dispatchId &&
        (task.status === 'blocked' || task.status === 'dispatched'),
    )
  );
}

async function load() {
  const version = ++loadVersion;
  try {
    const result = await api.listRuns();
    if (version !== loadVersion) return;
    runs.value = result;
    if (!currentId.value && runs.value[0] && !creating.value) currentId.value = runs.value[0].id;
    const id = currentId.value;
    if (!id) return;
    const selectedRun = await api.getRun(id);
    if (version === loadVersion && id === currentId.value) detail.value = selectedRun;
  } catch {
    /* 轮询失败下一轮再试 */
  }
}

watch(
  () => route.query.run,
  (id) => {
    if (typeof id === 'string' && id !== currentId.value) select(id);
  },
);

function select(id: string) {
  creating.value = false;
  if (id !== currentId.value) detail.value = null;
  currentId.value = id;
  void load();
}

function openNew() {
  creating.value = true;
  form.projectId =
    form.projectId || state.workspaces.find((w) => w.id === state.currentWs)?.projectId || state.projects[0]?.id || '';
  form.agent = form.agent || availableAgents.value[0]?.id || '';
}

async function create() {
  if (busy.value) return;
  busy.value = true;
  try {
    const objective = form.objective.trim();
    const signature = JSON.stringify([form.projectId, form.agent, form.fullAccess, objective]);
    if (pendingRun?.signature !== signature) pendingRun = { signature, requestId: randomUUID() };
    if (!pendingRun.officeTaskId) {
      const [title = '', ...description] = objective.split('\n');
      const office = await createOfficeTask(title, description.join('\n'), {
        sessionId: '',
        assigneeKind: 'run',
        assigneeId: form.agent,
        assigneeName: agentLabel(form.agent),
      });
      pendingRun.officeTaskId = office.id;
    }
    const r = await api.createRun({
      ...form,
      objective,
      requestId: pendingRun.requestId,
      officeTaskId: pendingRun.officeTaskId,
    });
    pendingRun = undefined;
    creating.value = false;
    form.objective = '';
    currentId.value = r.id;
    await Promise.all([load(), refreshTerminals()]);
    const needsAttention = r.status === 'stopped' || r.status === 'interrupted';
    Notify.create({
      type: needsAttention ? 'warning' : 'positive',
      message: needsAttention ? t('company.attention.runStopped') : t('company.attention.runStarted'),
    });
  } catch (e) {
    Notify.create({ type: 'negative', message: api.errText(e) });
  } finally {
    busy.value = false;
  }
}

function stop() {
  const run = detail.value?.run;
  if (!run) return;
  Dialog.create({
    title: workflowI18n.global.t('fleet.runs.confirmStop'),
    message: workflowI18n.global.t('fleet.runs.stopEffect'),
    cancel: { label: workflowI18n.global.t('common.cancel'), flat: true },
    ok: { label: workflowI18n.global.t('cc.action.stop'), color: 'negative', unelevated: true },
  }).onOk(async () => {
    try {
      await api.stopRun(run.id);
      await Promise.all([load(), refreshTerminals()]);
    } catch (e) {
      Notify.create({ type: 'negative', message: api.errText(e) });
    }
  });
}

async function resume() {
  const id = detail.value?.run.id;
  if (!id || id !== currentId.value || !canResume.value || resumingId.value) return;
  resumingId.value = id;
  resumeError.value = undefined;
  try {
    const run = await api.resumeRun(id);
    if (detail.value?.run.id === id && currentId.value === id) {
      detail.value = { ...detail.value, run };
      await nextTick();
      detailHeading.value?.focus();
    }
    void Promise.allSettled([load(), refreshTerminals()]);
  } catch (e) {
    resumeError.value = { id, message: api.errText(e) };
  } finally {
    resumingId.value = '';
  }
}

async function answer(messageId: string, text: string) {
  if (!text.trim()) return;
  try {
    await api.answerQuestion(messageId, text.trim());
    answers[messageId] = '';
    await load();
  } catch (e) {
    Notify.create({ type: 'negative', message: api.errText(e) });
  }
}

async function openWorker(t: Task) {
  await refreshWorkspaces();
  if (hasTerminal(t.workerTerminalId)) focusTerminal(t.workerTerminalId);
  else if (t.workerWorkspaceId) selectWorkspace(t.workerWorkspaceId);
}

let timer: ReturnType<typeof setInterval> | null = null;
onMounted(() => {
  void load();
  timer = setInterval(() => void load(), 3000);
});
onBeforeUnmount(() => timer && clearInterval(timer));
</script>

<style scoped lang="sass">
.fleet-run__connections
  display: flex
  flex-wrap: wrap
  gap: var(--nt-space-3)
  color: var(--nt-text-1)
  font-size: var(--nt-fs-caption)
.fleet-runs
  display: flex
  height: 100%
  min-height: 0
.mono
  font-family: var(--nt-font-mono)
  font-variant-numeric: tabular-nums
.fleet-runs__list
  display: flex
  flex-direction: column
  width: 320px
  flex: none
  overflow: auto
  padding: var(--nt-space-4) var(--nt-space-3)
  border-right: 1px solid var(--nt-border-1)
  gap: var(--nt-space-2)
.fleet-runs__bar
  display: flex
  align-items: center
.fleet-runs__count
  color: var(--nt-text-3)
  font-size: var(--nt-fs-caption)
.fleet-run
  display: flex
  flex-direction: column
  gap: var(--nt-space-1)
  padding: var(--nt-space-2) var(--nt-space-3)
  border: 1px solid var(--nt-border-1)
  border-radius: var(--nt-radius-m)
  background: var(--nt-bg-1)
  color: var(--nt-text-1)
  text-align: left
  cursor: pointer
  &.is-active
    border-color: var(--nt-accent-border)
    background: var(--nt-bg-2)
  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 2px
.fleet-run__obj
  display: -webkit-box
  overflow: hidden
  -webkit-line-clamp: 2
  -webkit-box-orient: vertical
  color: var(--nt-text-0)
  font-size: var(--nt-fs-body)
.fleet-run__meta
  display: flex
  flex-wrap: wrap
  gap: var(--nt-space-2)
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)
  .is-running
    color: var(--nt-accent)
  .is-done
    color: var(--nt-success)
  .is-interrupted
    color: var(--nt-warn)
.fleet-run__q
  color: var(--nt-warn)
.fleet-runs__empty
  padding: var(--nt-space-5)
  color: var(--nt-text-3)
  font-size: var(--nt-fs-caption)
.fleet-runs__detail
  flex: 1
  min-width: 0
  overflow: auto
  padding: var(--nt-space-4) var(--nt-space-5)
  color: var(--nt-text-1)
  h3
    margin: 0 0 var(--nt-space-1)
    font-size: var(--nt-fs-panel)
    color: var(--nt-text-0)
  h4
    margin: var(--nt-space-4) 0 var(--nt-space-2)
    font-size: var(--nt-fs-body)
    color: var(--nt-text-2)
.fleet-runs__form
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)
  max-width: 720px
.fleet-runs__row
  display: flex
  align-items: center
  gap: var(--nt-space-3)
.fleet-runs__hint
  margin: 0
  color: var(--nt-text-3)
  font-size: var(--nt-fs-caption)
  code
    font-family: var(--nt-font-mono)
    color: var(--nt-accent)
.fleet-runs__dhead
  display: flex
  align-items: flex-start
  flex-wrap: wrap
  gap: var(--nt-space-2)
.fleet-runs__resume
  min-height: 44px
.fleet-runs__resume-hint, .fleet-runs__resume-error
  margin: var(--nt-space-2) 0 0
  max-width: 72ch
  font-size: var(--nt-fs-caption)
.fleet-runs__resume-hint
  color: var(--nt-text-2)
.fleet-runs__resume-error
  color: var(--nt-danger)
.fleet-runs__table
  width: 100%
  border-collapse: collapse
  font-size: var(--nt-fs-caption)
  th
    padding: var(--nt-space-1) var(--nt-space-2)
    border-bottom: 1px solid var(--nt-border-2)
    color: var(--nt-text-3)
    font-weight: 500
    text-align: left
  td
    padding: var(--nt-space-2)
    border-bottom: 1px solid var(--nt-border-1)
    vertical-align: top
.fleet-runs__ttitle
  color: var(--nt-text-0)
.fleet-runs__muted
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)
.fleet-runs__status
  &.is-dispatched
    color: var(--nt-accent)
  &.is-completed
    color: var(--nt-success)
  &.is-failed
    color: var(--nt-danger)
  &.is-interrupted
    color: var(--nt-warn)
  &.is-pending
    color: var(--nt-text-3)
.fleet-runs__link
  display: inline-flex
  align-items: center
  gap: var(--nt-space-1)
  border: 0
  background: transparent
  color: var(--nt-accent)
  cursor: pointer
  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 2px
.fleet-runs__summary
  max-width: 360px
  color: var(--nt-text-2)
  white-space: pre-wrap
.fleet-runs__msgs
  margin: 0
  padding: 0
  list-style: none
.fleet-msg
  margin-bottom: var(--nt-space-2)
  padding: var(--nt-space-2) var(--nt-space-3)
  border: 1px solid var(--nt-border-1)
  border-radius: var(--nt-radius-m)
  background: var(--nt-bg-1)
  &.is-question
    border-color: var(--nt-warn)
.fleet-msg__head
  display: flex
  gap: var(--nt-space-2)
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)
.fleet-msg__body
  margin-top: var(--nt-space-1)
  overflow-wrap: anywhere
  white-space: pre-wrap
.fleet-msg__answer
  display: flex
  flex-wrap: wrap
  align-items: center
  gap: var(--nt-space-2)
  margin-top: var(--nt-space-2)
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
</style>
