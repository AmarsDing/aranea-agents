<template>
  <section v-if="repository" class="coding-draft-pr">
    <h3>{{ t('codingWorkflow.draftPR.heading') }}</h3>
    <div v-if="receipt" class="coding-draft-pr__results" aria-live="polite" :aria-busy="statusLoading">
      <p v-if="historicalReceipt" class="coding-draft-pr__notice">
        {{ t('codingWorkflow.review.historicalReceipt') }}
      </p>
      <p v-if="statusError" class="registry-inspector-description" role="alert">{{ t('codingWorkflow.draftPR.statusUnavailable') }}</p>
      <template v-else-if="status">
        <p class="registry-inspector-description" :class="{ 'coding-draft-pr__notice': needsDiff }">
          {{ t(`codingWorkflow.draftPR.${stateKey}`) }} · {{ t(`codingWorkflow.draftPR.${checksKey}`, { count: status.totalChecks ?? 0 }) }}
        </p>
        <ul v-if="status.failingChecks?.length" class="draft-pr-checks">
          <li v-for="(check, index) in status.failingChecks" :key="index">{{ check }}</li>
        </ul>
      </template>
    </div>
    <div ref="action" class="coding-draft-pr__actions">
      <q-btn
        v-if="receipt && needsDiff && task.worktreeId"
        unelevated color="primary" no-caps icon="difference"
        :label="t('company.attention.openCurrentDiff')"
        :to="{ name: 'fleet', query: { ws: task.worktreeId, view: 'diff', codingTask: task.id } }"
      />
      <q-btn
        v-if="receipt"
        data-pr-receipt
        :flat="needsDiff && Boolean(task.worktreeId)"
        :outline="!needsDiff || !task.worktreeId"
        no-caps
        icon-right="open_in_new"
        :href="receipt"
        target="_blank"
        rel="noopener noreferrer"
        :label="t('codingWorkflow.draftPR.open', { repository })"
      />
      <q-btn v-else outline no-caps :label="t('codingWorkflow.draftPR.create')" @click="open = true" />
      <q-btn v-if="receipt" flat no-caps icon="refresh" :label="t('codingWorkflow.draftPR.refreshStatus')" :loading="statusLoading" @click="refreshStatus" />
    </div>
    <AppDialog
      v-model="open"
      size="sm"
      :loading="busy"
      :title="t('codingWorkflow.draftPR.create')"
      :aria-describedby="descriptionId"
    >
      <q-form :id="formId" class="registry-inspector-stack" @submit.prevent="submit">
        <p :id="descriptionId" class="registry-inspector-description">
          {{ t('codingWorkflow.draftPR.destination', { repository }) }}
        </p>
        <q-input
          v-model="title"
          outlined
          stack-label
          autofocus
          :disable="busy"
          :label="t('codingWorkflow.draftPR.title')"
          :maxlength="256"
          required
        />
        <q-input
          v-model="description"
          type="textarea"
          outlined
          stack-label
          :disable="busy"
          :label="t('codingWorkflow.draftPR.description')"
          :maxlength="4000"
        />
        <p v-if="error" role="alert" class="text-negative">{{ error }}</p>
      </q-form>
      <template #actions>
        <q-btn flat no-caps :disable="busy" :label="t('common.cancel')" @click="open = false" />
        <q-btn
          type="submit"
          :form="formId"
          color="primary"
          unelevated
          no-caps
          :disable="!title.trim()"
          :loading="busy"
          :label="t('codingWorkflow.draftPR.create')"
        />
      </template>
    </AppDialog>
  </section>
</template>

<script setup lang="ts">
import { computed, nextTick, ref, useId, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import AppDialog from '../../components/common/AppDialog.vue';
import { parseKratosApiError } from '../../utils/kratosError';
import { createCodingDraftPullRequest, getCodingDraftPullRequestStatus, type CodingTask } from './api';

const props = defineProps<{ task: CodingTask }>();
const { t } = useI18n();
const formId = useId();
const descriptionId = useId();
const repository = computed(() => props.task.draftPullRequestRepository);
const historicalReceipt = computed(() => props.task.reviewStatus === 'rework' ||
  Boolean(props.task.evidenceId && props.task.reviewedEvidenceId && props.task.evidenceId !== props.task.reviewedEvidenceId));
const created = ref<{ id: string; evidence: string; url: string }>();
const receipt = computed(() => created.value?.id === props.task.id && created.value?.evidence === props.task.reviewedEvidenceId
  ? created.value?.url
  : props.task.draftPullRequestUrl);
const open = ref(false);
const action = ref<HTMLElement | null>(null);
const busy = ref(false);
const title = ref('');
const description = ref('');
const error = ref('');
const status = ref<Awaited<ReturnType<typeof getCodingDraftPullRequestStatus>>>();
const needsDiff = computed(() => historicalReceipt.value || ['failed', 'outdated'].includes(status.value?.checksState ?? ''));
const statusLoading = ref(false);
const statusError = ref(false);
let statusRequest = 0;

const stateKey = computed(() => ({ draft: 'stateDraft', open: 'stateOpen', closed: 'stateClosed', merged: 'stateMerged' })[
  status.value?.state as 'draft' | 'open' | 'closed' | 'merged'
] ?? 'statusUnavailable');
const checkKeys: Record<string, string> = {
  passed: 'checksPassed', pending: 'checksPending', failed: 'checksFailed', none: 'checksNone',
  outdated: 'checksOutdated', unavailable: 'checksUnavailable',
};
const checksKey = computed(() => checkKeys[status.value?.checksState ?? ''] ?? 'checksUnavailable');

async function refreshStatus() {
  const request = ++statusRequest;
  status.value = undefined;
  statusError.value = false;
  statusLoading.value = Boolean(props.task.id && receipt.value);
  if (!props.task.id || !receipt.value) return;
  try {
    const result = await getCodingDraftPullRequestStatus(props.task.id);
    if (request === statusRequest) status.value = result;
  } catch {
    if (request === statusRequest) statusError.value = true;
  } finally {
    if (request === statusRequest) statusLoading.value = false;
  }
}

watch([() => props.task.id, () => props.task.reviewedEvidenceId, receipt], () => void refreshStatus(), { immediate: true });

async function submit() {
  const { id, reviewedEvidenceId } = props.task;
  if (!id || !reviewedEvidenceId || !title.value.trim() || busy.value) return;
  busy.value = true;
  error.value = '';
  try {
    const draft = await createCodingDraftPullRequest(id, reviewedEvidenceId, title.value.trim(), description.value);
    if (!draft.url) {
      error.value = t('codingWorkflow.draftPR.missingReceipt');
      return;
    }
    created.value = { id, evidence: reviewedEvidenceId, url: draft.url };
    open.value = false;
    await nextTick();
    action.value?.querySelector<HTMLElement>('[data-pr-receipt]')?.focus({ preventScroll: true });
  } catch (cause) {
    error.value = parseKratosApiError(cause).message;
  } finally {
    busy.value = false;
  }
}
</script>

<style scoped lang="sass">
.coding-draft-pr
  display: grid
  gap: var(--nt-space-2)
  min-width: 0
  padding: var(--nt-space-3)
  background: var(--nt-data-bg)
  border: 1px solid var(--nt-border-1)
  border-radius: var(--nt-radius-l)
  h3
    margin: 0
    color: var(--nt-text-1)
    font-size: var(--nt-fs-panel)
    font-weight: 600
.coding-draft-pr__results
  display: grid
  gap: var(--nt-space-2)
  font-size: var(--nt-fs-caption)
  overflow-wrap: anywhere
.coding-draft-pr .coding-draft-pr__notice
  margin: 0
  color: var(--nt-warn)
.coding-draft-pr__actions
  display: flex
  flex-wrap: wrap
  gap: var(--nt-space-1) var(--nt-space-2)
  .q-btn
    min-width: 0
    min-height: calc(var(--nt-space-8) + var(--nt-space-3))
    overflow-wrap: anywhere
.draft-pr-checks
  margin-block: 0
  padding-inline-start: var(--nt-space-5)
  overflow-wrap: anywhere
</style>
