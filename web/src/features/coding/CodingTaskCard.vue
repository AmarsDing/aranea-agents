<template>
  <q-card flat bordered class="coding-task-card q-mb-sm">
    <q-card-section class="cursor-pointer q-py-sm" @click="$emit('toggle', task.id)">
      <div class="row items-center q-gutter-sm no-wrap">
        <q-checkbox
          v-if="selectable"
          dense
          :data-test="`row-select-${task.id}`"
          :aria-label="t('shell.bulkBar.selectRow', { name: title })"
          :model-value="selected"
          @update:model-value="$emit('toggle-select', task.id || '', $event)"
          @click.stop
        />
        <q-avatar size="32px" color="primary" text-color="white" class="text-weight-bold">
          <img v-if="agent?.iconUrl" :src="agent.iconUrl" :alt="agent.displayName || agent.agentKey" />
          <template v-else>{{ agentInitial(agent) }}</template>
        </q-avatar>
        <div class="col ellipsis">
          <div class="row items-center q-gutter-sm">
            <span class="text-weight-medium ellipsis">{{ title }}</span>
            <q-badge :color="statusColor(task.status)" text-color="white" :label="statusLabel(task.status)" />
            <q-badge v-if="silentBadge" color="orange-2" text-color="orange-10" :label="silentBadge" />
          </div>
          <div class="text-caption text-grey-7 ellipsis">
        {{ $t('codingWorkflow.card.runDetails', {
          agent: agent?.displayName || task.agentKey, project: task.projectName,
          started: formatDateTime(task.createdAt), duration: formatDuration(task, now),
        }) }}
          </div>
      <div v-if="task.lastExcerpt" class="text-caption text-grey-6 ellipsis">
        {{ $t('codingWorkflow.card.latestStep', { excerpt: task.lastExcerpt }) }}
      </div>
        </div>
        <q-btn
          flat
          dense
          round
          icon="info"
          color="primary"
          :aria-label="$t('shell.registry.inspect')"
          @click.stop="$emit('inspect', task)"
        />
        <q-icon :name="expanded ? 'expand_less' : 'expand_more'" color="grey-6" />
      </div>
    </q-card-section>

    <template v-if="expanded">
      <q-separator />
      <q-card-section class="q-py-sm">
        <div v-if="currentAction || isActiveStatus(task.status)" class="row items-center q-gutter-sm q-mb-sm">
          <q-icon name="bolt" color="primary" size="sm" />
          <div class="col ellipsis text-body2">
            {{ currentAction || $t('codingWorkflow.card.waitingForOutput') }}
          </div>
          <span class="text-caption text-grey-7">{{ $t('codingWorkflow.card.ranFor') }} {{ formatDuration(task, now) }}</span>
          <q-btn
            v-if="isActiveStatus(task.status)"
            flat
            dense
            color="negative"
            icon="stop"
            :label="$t('teamsPage.parallelFailAbort')"
            :loading="cancelling"
            @click.stop="confirmCancel"
          />
        </div>

        <div v-if="events.length === 0" class="text-caption text-grey-6 q-pa-sm">{{ $t('codingWorkflow.card.noSteps') }}</div>
        <q-list v-else dense separator class="coding-task-events">
          <q-item v-for="ev in events" :key="ev.id || ev.seq" dense>
            <q-item-section side top>
              <q-badge :color="eventKindColor(ev.kind)" text-color="white" :label="eventKindLabel(ev.kind)" />
            </q-item-section>
            <q-item-section>
              <q-item-label v-if="ev.title" class="text-weight-medium">{{ ev.title }}</q-item-label>
              <q-item-label v-if="ev.text" caption class="coding-task-event-text">{{ ev.text }}</q-item-label>
            </q-item-section>
            <q-item-section side top>
              <span class="text-caption text-grey-6">#{{ ev.seq }} · {{ formatDateTime(ev.createdAt) }}</span>
            </q-item-section>
          </q-item>
        </q-list>

        <q-expansion-item
          dense
          dense-toggle
          expand-separator
          icon="article"
          :label="$t('codingWorkflow.card.rawLogs')"
          class="q-mt-sm"
          header-class="text-grey-7"
        >
          <pre class="coding-task-rawlog q-pa-sm">{{ rawLog }}</pre>
        </q-expansion-item>

        <template v-if="isTerminalStatus(task.status)">
          <q-banner v-if="task.summary" rounded dense class="bg-green-1 text-grey-9 q-mt-sm">
            <template #avatar><q-icon name="summarize" color="positive" /></template>
            {{ task.summary }}
          </q-banner>
          <q-banner v-if="task.error" rounded dense class="bg-red-1 text-negative q-mt-sm">
            <template #avatar><q-icon name="error" color="negative" /></template>
            {{ task.error }}
          </q-banner>

          <div v-if="reviewDetails?.worktreeId" class="coding-review-evidence">
            <q-btn
              flat
              no-caps
              icon="account_tree"
              :label="t('company.attention.codeReview')"
              :to="{ name: 'fleet', query: { ws: reviewDetails.worktreeId, view: 'diff', codingTask: task.id } }"
            />
            <p v-if="!reviewDetails.evidenceId && !reviewDetails.reviewedEvidenceId" class="text-caption">
              {{ t('company.attention.commitBeforeReview') }}
            </p>
            <p v-if="approvalChanged" class="text-caption" role="status">{{ t('codingWorkflow.review.approvalChanged') }}</p>
            <p v-if="reviewDetails.reviewProgress?.stage" class="text-caption" role="status">
              {{ t(`codingWorkflow.review.stage.${reviewDetails.reviewProgress.stage}`) }}
              <span v-if="reviewDetails.reviewProgress.agent"> · {{ reviewDetails.reviewProgress.agent }}</span>
              <span v-if="reviewDetails.reviewProgress.openNotes"> · {{ t('codingWorkflow.review.openNotes', { count: reviewDetails.reviewProgress.openNotes }) }}</span>
            </p>
            <details v-if="reviewDetails.evidenceId || reviewDetails.reviewedEvidenceId" class="coding-review-snapshots">
              <summary>{{ t('codingWorkflow.review.showSnapshots') }}</summary>
              <dl>
                <template v-if="reviewDetails.evidenceId">
                  <dt>{{ t(reviewDetails.evidenceId === reviewDetails.reviewedEvidenceId ? 'codingWorkflow.review.matchedSnapshot' : 'company.attention.snapshot') }}</dt>
                  <dd><code class="mono" translate="no">{{ reviewDetails.evidenceId }}</code></dd>
                </template>
                <template v-if="reviewDetails.reviewedEvidenceId && reviewDetails.reviewedEvidenceId !== reviewDetails.evidenceId">
                  <dt>{{ t('company.attention.reviewedSnapshot') }}</dt>
                  <dd><code class="mono" translate="no">{{ reviewDetails.reviewedEvidenceId }}</code></dd>
                </template>
              </dl>
            </details>
          </div>
          <p v-if="evidenceState === 'loading'" class="text-caption" role="status">{{ t('company.loading') }}</p>
          <p v-if="evidenceState === 'error'" class="text-caption" role="alert">
            {{ t('company.attention.loadFailed') }}
          </p>
          <div
            v-if="reviewActionAvailable"
            :id="task.id ? `coding-review-actions-${task.id}` : undefined"
            class="coding-review-actions row q-gutter-sm q-mt-sm"
            role="group"
            :aria-label="t('codingWorkflow.review.acceptanceActions')"
            tabindex="-1"
          >
            <q-btn
              outline
              dense
              color="positive"
              icon="check"
              :label="effectiveReviewStatus ? t('codingWorkflow.review.approveAgain') : t('common.status.passed')"
              :disable="!canApprove"
              :loading="reviewing === 'approve'"
              @click.stop="doReview('approve')"
            />
            <q-btn
              v-if="evidenceState !== 'loading'"
              flat
              dense
              icon="refresh"
              :aria-label="t('company.attention.evidence')"
              @click.stop="loadReviewDetails"
            />
            <q-btn
              v-if="effectiveReviewStatus !== 'approved'"
              outline
              dense
              color="warning"
              icon="undo"
              :label="$t('codingWorkflow.card.returnTask')"
              :loading="reviewing === 'reject'"
              @click.stop="rejectOpen = true"
            />
            <q-btn
              v-if="effectiveReviewStatus !== 'approved'"
              flat
              dense
              color="grey-7"
              icon="archive"
              :label="$t('codingWorkflow.card.archiveResult')"
              :loading="reviewing === 'archive'"
              @click.stop="doReview('archive')"
            />
          </div>
          <div v-else class="row items-center q-gutter-sm q-mt-sm">
            <q-badge
              :color="
                task.reviewStatus === 'approved' ? 'positive' : task.reviewStatus === 'rejected' ? 'warning' : 'grey-6'
              "
              text-color="white"
              :label="reviewStatusLabel"
            />
            <span v-if="task.reviewComment" class="text-caption text-grey-7">{{ task.reviewComment }}</span>
            <q-btn
              v-if="task.reviewStatus === 'rejected'"
              flat
              dense
              color="primary"
              icon="replay"
              :label="$t('codingWorkflow.card.redo')"
              @click.stop="$emit('redo', task)"
            />
          </div>
        </template>
      </q-card-section>
    </template>

    <app-dialog v-model="rejectOpen" :title="$t('codingWorkflow.card.returnTitle')" icon="undo" size="sm" persistent>
      <q-input
        v-model="rejectComment"
        dense
        outlined
        type="textarea"
        autogrow
        :label="$t('codingWorkflow.card.feedback')"
        :hint="$t('codingWorkflow.card.feedbackHint')"
      />
      <template #actions>
        <q-btn flat rounded :label="$t('common.cancel')" @click="rejectOpen = false" />
        <q-btn
          color="warning"
          rounded
          unelevated
          :label="$t('codingWorkflow.card.confirmReturn')"
          :disable="!rejectComment.trim()"
          :loading="reviewing === 'reject'"
          @click="doReview('reject')"
        />
      </template>
    </app-dialog>
  </q-card>
</template>

<script setup lang="ts">
import { i18n as workflowI18n } from '../../i18n';
import { computed, onBeforeUnmount, ref, watch } from 'vue';
import { useQuasar } from 'quasar';
import { confirm } from '../../composables/useAppConfirm';
import { useI18n } from 'vue-i18n';
import AppDialog from '../../components/common/AppDialog.vue';
import {
  agentInitial,
  cancelCodingTask,
  getCodingTask,
  eventKindColor,
  eventKindLabel,
  formatDateTime,
  formatDuration,
  isActiveStatus,
  isTerminalStatus,
  listCodingTaskEvents,
  reviewCodingTask,
  silentMinutes,
  statusColor,
  statusLabel,
} from './api';
import type { CodingAgent, CodingTask, CodingTaskEvent } from './api';

const props = defineProps<{
  task: CodingTask;
  agent?: CodingAgent | undefined;
  expanded: boolean;
  now: number;
  /** 是否展示行选择框（批量操作条由页面挂载）。 */
  selectable?: boolean;
  /** 当前行是否已选。 */
  selected?: boolean;
}>();

const { t } = useI18n();

const emit = defineEmits<{
  (e: 'inspect', task: CodingTask): void;
  (e: 'toggle', id: string | undefined): void;
  (e: 'updated'): void;
  (e: 'redo', task: CodingTask): void;
  (e: 'toggle-select', id: string, checked: boolean): void;
}>();

const $q = useQuasar();

const events = ref<CodingTaskEvent[]>([]);
const cancelling = ref(false);
const reviewing = ref('');
const reviewDetails = ref<CodingTask>();
const evidenceState = ref<'loading' | 'ready' | 'error'>('loading');
let reviewLoad = 0;

async function loadReviewDetails() {
  const sequence = ++reviewLoad;
  const id = props.task.id;
  reviewDetails.value = undefined;
  evidenceState.value = 'loading';
  if (!id || !props.expanded || !isTerminalStatus(props.task.status)) return;
  try {
    const row = await getCodingTask(id);
    if (sequence === reviewLoad) {
      reviewDetails.value = row;
      evidenceState.value = 'ready';
    }
  } catch {
    if (sequence === reviewLoad) evidenceState.value = 'error';
  }
}

watch(
  () => [props.task.id, props.task.status, props.task.reviewStatus, props.expanded],
  () => void loadReviewDetails(),
  { immediate: true },
);
const canApprove = computed(
  () =>
    evidenceState.value === 'ready' && (!reviewDetails.value?.worktreeId || Boolean(reviewDetails.value.evidenceId)) &&
    !reviewDetails.value?.reviewProgress?.openNotes && reviewDetails.value?.reviewProgress?.stage !== 'unavailable',
);
const effectiveReviewStatus = computed(() => reviewDetails.value?.reviewStatus ?? props.task.reviewStatus ?? '');
const approvalChanged = computed(() => {
  const details = reviewDetails.value;
  if (!details?.reviewedEvidenceId) return false;
  return effectiveReviewStatus.value === 'rework' || (effectiveReviewStatus.value === 'approved' &&
    Boolean(details.evidenceId && details.evidenceId !== details.reviewedEvidenceId));
});
const reviewActionAvailable = computed(() => !effectiveReviewStatus.value || effectiveReviewStatus.value === 'rework' || approvalChanged.value);
const rejectOpen = ref(false);
const rejectComment = ref('');

let pollTimer: ReturnType<typeof setInterval> | null = null;

const title = computed(() => {
  const firstLine = (props.task.prompt ?? '').split('\n')[0] ?? '';
  return firstLine.length > 60 ? `${firstLine.slice(0, 60)}…` : firstLine || workflowI18n.global.t('codingWorkflow.card.noDescription');
});

const silentBadge = computed(() => {
  if (props.task.status !== 'running') return '';
  const mins = silentMinutes(props.task, props.now);
  return mins >= 2 ? workflowI18n.global.t('codingWorkflow.card.noOutputMinutes', { minutes: mins }) : '';
});

const currentAction = computed(() => {
  const last = events.value[events.value.length - 1];
  if (!last) return '';
  return [last.title, last.text].filter(Boolean).join('：');
});

const rawLog = computed(() =>
  events.value.map((ev) => `#${ev.seq} [${ev.kind}] ${ev.title ?? ''} ${ev.text ?? ''}`.trim()).join('\n'),
);

const reviewStatusLabel = computed(() => {
  switch (effectiveReviewStatus.value) {
    case 'approved':
      return workflowI18n.global.t('codingWorkflow.card.approved');
    case 'rejected':
      return workflowI18n.global.t('codingWorkflow.card.returned');
    case 'archived':
      return workflowI18n.global.t('codingWorkflow.card.archived');
    default:
      return effectiveReviewStatus.value;
  }
});

async function fetchEvents() {
  try {
    const lastSeq = events.value.length ? (events.value[events.value.length - 1]?.seq ?? 0) : 0;
    const items = await listCodingTaskEvents(props.task.id ?? '', lastSeq);
    if (items.length > 0) {
      events.value = [...events.value, ...items].sort((a, b) => (a.seq ?? 0) - (b.seq ?? 0));
    }
  } catch {
    // 轮询失败静默，下一轮重试。
  }
}

function stopPolling() {
  if (pollTimer) {
    clearInterval(pollTimer);
    pollTimer = null;
  }
}

function startPolling() {
  stopPolling();
  events.value = [];
  void fetchEvents();
  if (isTerminalStatus(props.task.status)) return;
  pollTimer = setInterval(() => {
    if (document.hidden) return;
    void fetchEvents();
    if (isTerminalStatus(props.task.status)) stopPolling();
  }, 2000);
}

watch(
  () => [props.expanded, props.task.status] as const,
  ([expanded]) => {
    if (expanded) startPolling();
    else stopPolling();
  },
  { immediate: true },
);

onBeforeUnmount(() => {
  reviewLoad++;
  stopPolling();
});

async function confirmCancel() {
  const ok = await confirm({
    title: workflowI18n.global.t('codingWorkflow.card.confirmAbort'),
    message: workflowI18n.global.t('codingWorkflow.card.abortEffect'),
    tone: 'danger',
  });
  if (!ok) return;
  cancelling.value = true;
  try {
    await cancelCodingTask(props.task.id ?? '');
    $q.notify({ type: 'positive', message: workflowI18n.global.t('codingWorkflow.card.abortRequested') });
    emit('updated');
  } catch (err) {
    $q.notify({ type: 'negative', message: err instanceof Error ? err.message : workflowI18n.global.t('codingWorkflow.card.abortFailed') });
  } finally {
    cancelling.value = false;
  }
}

async function doReview(action: string) {
  if ((action === 'approve' && !canApprove.value) || (action === 'reject' && !rejectComment.value.trim())) return;
  reviewing.value = action;
  try {
    await reviewCodingTask(
      props.task.id ?? '',
      action,
      action === 'reject' ? rejectComment.value.trim() : '',
      action === 'approve' ? reviewDetails.value?.evidenceId : undefined,
    );
    $q.notify({
      type: 'positive',
      message: action === 'approve' ? workflowI18n.global.t('codingWorkflow.card.reviewPassed') : action === 'reject' ? workflowI18n.global.t('codingWorkflow.card.returned') : workflowI18n.global.t('codingWorkflow.card.archived'),
    });
    if (action === 'reject') {
      rejectOpen.value = false;
      // 打回成功后提供「按意见重做」入口（由页面预填发起条）。
      emit('redo', { ...props.task, reviewComment: rejectComment.value.trim() });
      rejectComment.value = '';
    }
    emit('updated');
  } catch (err) {
    $q.notify({ type: 'negative', message: err instanceof Error ? err.message : workflowI18n.global.t('codingWorkflow.card.actionFailed') });
  } finally {
    reviewing.value = '';
  }
}
</script>

<style scoped>
.coding-review-evidence {
  margin-block-start: var(--nt-space-3);
  padding: var(--nt-space-2);
  background: var(--nt-data-bg);
  border: 1px solid var(--nt-border-1);
  border-radius: var(--nt-radius-m);
}

.coding-review-snapshots {
  border-top: 1px solid var(--nt-border-1);
  color: var(--nt-text-2);
  font-size: var(--nt-fs-caption);
  overflow-wrap: anywhere;
}

.coding-review-snapshots summary {
  align-content: center;
  min-block-size: calc(var(--nt-space-8) + var(--nt-space-3));
  cursor: pointer;
}

.coding-review-snapshots summary:focus-visible {
  outline: 2px solid var(--nt-warn);
  outline-offset: 4px;
}

.coding-review-actions:focus-visible {
  outline: 2px solid var(--nt-warn);
  outline-offset: 4px;
}

@media (width <= 559px) {
  .coding-review-actions .q-btn {
    min-height: calc(var(--nt-space-8) + var(--nt-space-3));
  }
}

.coding-review-snapshots dl {
  margin: 0;
  padding: var(--nt-space-2);
}

.coding-review-snapshots dd {
  margin: 0 0 var(--nt-space-2);
  color: var(--nt-text-1);
}

.coding-task-event-text {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

.coding-task-rawlog {
  margin: 0;
  font-size: var(--nt-fs-caption);
  line-height: 1.5;
  max-height: 320px;
  overflow: auto;
  white-space: pre-wrap;
  word-break: break-all;
}
</style>
