<template>
  <AppDialog
    :model-value="open"
    position="right"
    size="md"
    icon="terminal"
    :title="drawerTitle"
    :subtitle="drawerSubtitle"
    @update:model-value="!$event && emit('close')"
  >
    <div class="coding-drawer">
      <div v-if="returnToAttention" class="coding-drawer__back">
        <q-btn
          flat
          dense
          no-caps
          icon="arrow_back"
          :to="returnToAttention"
          :label="t('company.attention.returnToBoard')"
        />
      </div>

      <p v-if="loading && !codingTask" class="coding-drawer__muted" role="status">{{ t('common.loading') }}</p>
      <p v-else-if="loadError && !codingTask" class="today-note today-note--danger" role="alert">
        {{ t('company.attention.loadFailed') }}
      </p>

      <dl class="coding-drawer__outcome" aria-live="polite">
        <div>
          <dt>{{ t('codingWorkflow.review.executionResult') }}</dt>
          <dd>{{ displayStatus }}</dd>
        </div>
        <div v-if="reviewBadge">
          <dt>{{ t('codingWorkflow.review.acceptanceResult') }}</dt>
          <dd :data-result="reviewBadge.result">{{ reviewBadge.label }}</dd>
        </div>
      </dl>

      <div v-if="diffTarget" class="coding-drawer__actions">
        <q-btn
          outline
          dense
          no-caps
          icon="difference"
          color="primary"
          :label="t('company.attention.codeReview')"
          :to="diffTarget"
        />
      </div>

      <section
        v-if="codingTask && isTerminalStatus(codingTask.status) && reviewActionAvailable"
        class="coding-drawer__section"
        :class="{ 'coding-drawer__section--highlight': reviewMode }"
        :aria-label="t('codingWorkflow.review.acceptanceActions')"
      >
        <h3 class="coding-drawer__h">{{ t('codingWorkflow.review.acceptanceActions') }}</h3>
        <div class="coding-drawer__actions">
          <q-btn
            unelevated
            dense
            no-caps
            color="positive"
            icon="check"
            :label="effectiveReviewStatus ? t('codingWorkflow.review.approveAgain') : t('common.status.passed')"
            :disable="!canApprove || Boolean(reviewing)"
            :loading="reviewing === 'approve'"
            @click="doReview('approve')"
          />
          <q-btn
            v-if="effectiveReviewStatus !== 'approved'"
            outline
            dense
            no-caps
            color="warning"
            icon="undo"
            :label="t('codingWorkflow.card.returnTask')"
            :disable="Boolean(reviewing)"
            @click="rejectOpen = !rejectOpen"
          />
          <q-btn
            v-if="effectiveReviewStatus !== 'approved'"
            flat
            dense
            no-caps
            icon="archive"
            :label="t('codingWorkflow.card.archiveResult')"
            :disable="Boolean(reviewing)"
            :loading="reviewing === 'archive'"
            @click="doReview('archive')"
          />
        </div>
        <div v-if="rejectOpen" class="coding-drawer__reject">
          <q-input
            v-model="rejectComment"
            dense
            outlined
            autogrow
            type="textarea"
            :label="t('codingWorkflow.card.feedback')"
            :hint="t('codingWorkflow.card.feedbackHint')"
          />
          <div class="coding-drawer__actions">
            <q-btn flat dense no-caps :label="t('common.cancel')" @click="rejectOpen = false" />
            <q-btn
              unelevated
              dense
              no-caps
              color="warning"
              :label="t('codingWorkflow.card.confirmReturn')"
              :disable="!rejectComment.trim() || Boolean(reviewing)"
              :loading="reviewing === 'reject'"
              @click="doReview('reject')"
            />
          </div>
        </div>
      </section>

      <CodingDraftPullRequest v-if="codingTask" :key="codingTask.id" :task="codingTask" />

      <dl class="coding-drawer__facts">
        <div>
          <dt>{{ t('shell.registry.identifier') }}</dt>
          <dd class="today-mono">{{ codingTask?.id || taskId || '—' }}</dd>
        </div>
        <div>
          <dt>{{ t('shell.registry.tool') }}</dt>
          <dd>{{ codingTask?.agentKey || run?.agentKey || '—' }}</dd>
        </div>
        <div v-if="codingTask?.projectName">
          <dt>{{ t('shell.registry.project') }}</dt>
          <dd>{{ codingTask.projectName }}</dd>
        </div>
        <div v-if="codingTask?.createdAt || run?.at">
          <dt>{{ t('shell.registry.createdAt') }}</dt>
          <dd class="today-mono">{{ formatDateTime(codingTask?.createdAt || run?.at) }}</dd>
        </div>
      </dl>

      <section v-if="codingTask?.prompt" class="coding-drawer__section">
        <h3 class="coding-drawer__h">{{ t('shell.registry.description') }}</h3>
        <p class="coding-drawer__text coding-drawer__preline">{{ codingTask.prompt }}</p>
      </section>

      <section v-if="codingTask?.lastExcerpt" class="coding-drawer__section">
        <h3 class="coding-drawer__h">{{ t('shell.registry.latestStep') }}</h3>
        <p class="coding-drawer__text">{{ codingTask.lastExcerpt }}</p>
      </section>

      <section v-if="codingTask?.summary || codingTask?.error" class="coding-drawer__section">
        <h3 class="coding-drawer__h">{{ t('shell.registry.summary') }}</h3>
        <p class="coding-drawer__text" :class="{ 'coding-drawer__text--error': Boolean(codingTask.error) }">
          {{ codingTask.summary || codingTask.error }}
        </p>
      </section>

      <CodingResumeSession
        v-if="codingTask"
        :key="`resume-${codingTask.id}`"
        :task="codingTask"
        @resumed="onResumed"
      />
    </div>
  </AppDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import type { RouteLocationRaw } from 'vue-router';
import AppDialog from '../../../components/common/AppDialog.vue';
import { parseKratosApiError } from '../../../utils/kratosError';
import {
  formatDateTime,
  getCodingTask,
  isTerminalStatus,
  reviewCodingTask,
  statusLabel,
  type CodingTask,
} from '../../coding/api';
import CodingDraftPullRequest from '../../coding/CodingDraftPullRequest.vue';
import CodingResumeSession from '../../coding/CodingResumeSession.vue';
import type { DelegatedRow } from '../../today/logic';

const props = defineProps<{
  open: boolean;
  taskId: string;
  run: DelegatedRow | null;
  reviewMode?: boolean;
  returnToAttention?: RouteLocationRaw;
  attentionQueryParams?: Record<string, string | undefined>;
}>();

const emit = defineEmits<{
  close: [];
  changed: [];
  say: [text: string, error?: boolean, link?: string];
}>();

const { t } = useI18n();

const codingTask = ref<CodingTask | null>(null);
const loading = ref(false);
const loadError = ref(false);
const reviewing = ref('');
const rejectOpen = ref(false);
const rejectComment = ref('');
let loadSeq = 0;

async function loadTask(id: string) {
  const seq = ++loadSeq;
  loading.value = true;
  loadError.value = false;
  try {
    const detail = await getCodingTask(id, { skipErrorNotify: true });
    if (seq !== loadSeq) return;
    codingTask.value = detail;
  } catch {
    if (seq !== loadSeq) return;
    loadError.value = true;
  } finally {
    if (seq === loadSeq) loading.value = false;
  }
}

watch(
  () => [props.open, props.taskId] as const,
  ([open, id]) => {
    if (!open || !id) {
      codingTask.value = null;
      loadError.value = false;
      rejectOpen.value = false;
      rejectComment.value = '';
      return;
    }
    if (codingTask.value?.id !== id) {
      codingTask.value = null;
      rejectOpen.value = false;
      rejectComment.value = '';
    }
    void loadTask(id);
  },
  { immediate: true },
);

const drawerTitle = computed(() => {
  const firstLine = (codingTask.value?.prompt ?? '').split('\n')[0]?.trim();
  return firstLine || props.run?.title || t('taskBoard.coding');
});

const drawerSubtitle = computed(() => {
  const id = codingTask.value?.id || props.taskId;
  return id ? `TASK / ${id}` : t('taskBoard.coding');
});

const displayStatus = computed(() => {
  if (codingTask.value?.status) return statusLabel(codingTask.value.status);
  if (props.run?.state) return t(`taskBoard.state.${props.run.state}`);
  return '—';
});

const effectiveReviewStatus = computed(() => codingTask.value?.reviewStatus ?? '');

const approvalChanged = computed(() => {
  const task = codingTask.value;
  if (!task?.reviewedEvidenceId) return false;
  return (
    effectiveReviewStatus.value === 'rework' ||
    (effectiveReviewStatus.value === 'approved' &&
      Boolean(task.evidenceId && task.evidenceId !== task.reviewedEvidenceId))
  );
});

const reviewActionAvailable = computed(
  () => !effectiveReviewStatus.value || effectiveReviewStatus.value === 'rework' || approvalChanged.value,
);

const canApprove = computed(() => {
  const task = codingTask.value;
  if (!task) return false;
  return (
    (!task.worktreeId || Boolean(task.evidenceId)) &&
    !task.reviewProgress?.openNotes &&
    task.reviewProgress?.stage !== 'unavailable'
  );
});

const reviewBadge = computed(() => {
  const task = codingTask.value;
  if (!task) return undefined;
  if (approvalChanged.value || task.reviewStatus === 'rework') {
    return { result: 'rework', label: t('codingWorkflow.review.approveAgain') };
  }
  switch (task.reviewStatus) {
    case 'approved':
      return { result: 'approved', label: t('codingWorkflow.card.approved') };
    case 'rejected':
      return { result: 'rejected', label: t('codingWorkflow.card.returned') };
    case 'archived':
      return { result: 'archived', label: t('codingWorkflow.card.archived') };
    default:
      return task.status === 'done' ? { result: 'pending', label: t('company.loop.review') } : undefined;
  }
});

const diffTarget = computed<RouteLocationRaw | undefined>(() => {
  const task = codingTask.value;
  if (!task?.worktreeId) return undefined;
  return {
    name: 'fleet',
    query: {
      ws: task.worktreeId,
      view: 'diff',
      codingTask: task.id,
      ...(props.attentionQueryParams ?? {}),
    },
  };
});

async function doReview(action: 'approve' | 'reject' | 'archive') {
  const task = codingTask.value;
  if (!task?.id || reviewing.value) return;
  const comment = action === 'reject' ? rejectComment.value.trim() : '';
  if (action === 'reject' && !comment) return;
  reviewing.value = action;
  try {
    const updated = await reviewCodingTask(task.id, action, comment, task.evidenceId);
    codingTask.value = updated;
    rejectOpen.value = false;
    rejectComment.value = '';
    emit('changed');
  } catch (err) {
    emit('say', t('today.tasks.saveFailed', { message: parseKratosApiError(err).message || 'error' }), true);
  } finally {
    reviewing.value = '';
  }
}

function onResumed(updated: CodingTask) {
  codingTask.value = updated;
  emit('changed');
}
</script>

<style scoped>
.coding-drawer {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-4);
  color: var(--nt-text-1);
}

.coding-drawer__back {
  display: flex;
  justify-content: flex-start;
}

.coding-drawer__muted {
  margin: 0;
  font-size: var(--nt-fs-caption);
  color: var(--nt-text-2);
}

.coding-drawer__outcome {
  display: flex;
  flex-wrap: wrap;
  gap: var(--nt-space-3);
  margin: 0;
  padding: var(--nt-space-3);
  border-radius: var(--nt-radius-l);
  background: var(--nt-data-bg);
  border: 1px solid var(--nt-border-1);
}

.coding-drawer__outcome > div {
  flex: 1 1 10ch;
  min-width: 0;
}

.coding-drawer__outcome dt {
  font-size: var(--nt-fs-caption);
  color: var(--nt-text-2);
}

.coding-drawer__outcome dd {
  margin: var(--nt-space-1) 0 0;
  font-weight: 600;
  color: var(--nt-text-0);
}

.coding-drawer__outcome dd[data-result='approved'] {
  color: var(--nt-success);
}

.coding-drawer__outcome dd[data-result='rework'],
.coding-drawer__outcome dd[data-result='rejected'] {
  color: var(--nt-warn);
}

.coding-drawer__actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--nt-space-2);
}

.coding-drawer__section {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-2);
  padding: var(--nt-space-3);
  border-radius: var(--nt-radius-m);
  background: var(--nt-tile-bg);
  border: 1px solid var(--nt-border-1);
}

.coding-drawer__section--highlight {
  border-color: var(--nt-accent-border);
  background: color-mix(in srgb, var(--nt-accent) 6%, var(--nt-tile-bg));
}

.coding-drawer__h {
  margin: 0;
  font-size: var(--nt-fs-caption);
  font-weight: 600;
  color: var(--nt-text-0);
}

.coding-drawer__reject {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-2);
  padding-top: var(--nt-space-2);
  border-top: 1px solid var(--nt-border-0);
}

.coding-drawer__facts {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: var(--nt-space-2);
  margin: 0;
}

.coding-drawer__facts > div {
  display: flex;
  flex-direction: column;
  gap: calc(var(--nt-space-1) / 2);
  min-width: 0;
}

.coding-drawer__facts dt {
  font-size: var(--nt-fs-micro);
  color: var(--nt-text-3);
}

.coding-drawer__facts dd {
  margin: 0;
  font-size: var(--nt-fs-caption);
  color: var(--nt-text-1);
  overflow-wrap: anywhere;
}

.coding-drawer__text {
  margin: 0;
  font-size: var(--nt-fs-caption);
  line-height: 1.5;
  color: var(--nt-text-1);
  overflow-wrap: anywhere;
}

.coding-drawer__preline {
  white-space: pre-wrap;
}

.coding-drawer__text--error {
  color: var(--nt-danger);
}
</style>
