<script setup lang="ts">
import { computed, nextTick, ref, useId, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import type { RouteLocationRaw } from 'vue-router';
import type { AttentionLane, AttentionTab } from '../../features/company/attentionLocation';
import BoardEvidence from './BoardEvidence.vue';

export type Lane = AttentionLane;
export interface AttentionItem {
  id: string;
  title: string;
  route: string;
  at: string;
  company: string;
  department: string;
  node: string;
  agent?: string;
  actions?: string[];
  hot?: boolean;
  fromInbox?: boolean;
  rejectRequiresNote?: boolean;
  summary?: string;
}

export interface AttentionTask {
  agentKey?: string;
  status?: string;
  summary?: string;
  error?: string;
  worktreeId?: string;
  baseSha?: string;
  evidenceId?: string;
  reviewedEvidenceId?: string;
  worktreeBranch?: string;
  reviewProgress?: { stage?: string; openNotes?: number; agent?: string; requestedAt?: string };
}
export type AttentionTaskState = 'idle' | 'loading' | 'error' | 'forbidden' | 'unavailable';

const props = defineProps<{
  lane: Lane;
  items: AttentionItem[];
  active: AttentionItem | null;
  partial: boolean;
  codingId?: string;
  task?: AttentionTask;
  taskState?: AttentionTaskState;
  detailTab?: AttentionTab;
  diffTarget?: RouteLocationRaw;
  business?: { description: string; observedAt: string; sourceLabel: string };
  deciding?: boolean;
}>();
const emit = defineEmits<{
  close: [];
  back: [];
  pick: [item: AttentionItem];
  retry: [];
  tab: [tab: AttentionTab];
  decide: [payload: { action: 'approve' | 'reject'; note: string }];
}>();
const { t, locale } = useI18n();
const headingId = useId();
const laneIcons = {
  waiting: 'pending_actions',
  running: 'play_circle_outline',
  stuck: 'error_outline',
  review: 'fact_check',
};
const tabs = [
  { id: 'summary', icon: 'subject' },
  { id: 'runtime', icon: 'timeline' },
  { id: 'evidence', icon: 'fact_check' },
] as const;
const availableTabs = computed(() =>
  props.business ? tabs.filter(({ id }) => id !== 'runtime') : props.codingId ? tabs : tabs.slice(0, 1),
);

const localTab = ref<AttentionTab>('summary');
const tab = computed({
  get: () => (availableTabs.value.length === 1 ? 'summary' : (props.detailTab ?? localTab.value)),
  set: (value: AttentionTab) => {
    if (props.detailTab) emit('tab', value);
    else localTab.value = value;
  },
});
const pane = ref<HTMLElement | null>(null);
let lastItem = '';
const activeRoute = computed(() => {
  const route = props.active?.route;
  if (route?.startsWith('/') && !route.startsWith('//') && !route.includes('\\')) return route;
  return props.business ? undefined : '/workbench';
});
const comparison = computed(() => {
  const { evidenceId, reviewedEvidenceId } = props.task ?? {};
  if (!evidenceId || !reviewedEvidenceId) return undefined;
  return evidenceId === reviewedEvidenceId ? 'matching' : 'changed';
});
const reviewProgress = computed(() => props.task?.reviewProgress);
const taskReady = computed(() => Boolean(props.task && (!props.taskState || props.taskState === 'idle')));
const taskDiff = computed(() => {
  const ws = taskReady.value && props.task?.worktreeId;
  if (!ws) return undefined;
  return props.diffTarget ?? { name: 'fleet', query: { ws, view: 'diff' } };
});
const taskStage = computed(() => {
  if (reviewProgress.value?.stage) return t(`codingWorkflow.review.stage.${reviewProgress.value.stage}`);
  if (comparison.value === 'changed') return t('company.attention.reviewCurrent');
  return t(`company.attention.taskStatus.${props.task?.status}`, props.task?.status || '—');
});
const taskOwner = computed(() => reviewProgress.value?.agent || props.task?.agentKey);
const taskMessage = computed(() => {
  if (props.taskState === 'forbidden') return t('company.attention.taskForbidden');
  if (props.taskState === 'unavailable') return t('company.attention.taskUnavailable');
  return t('company.attention.loadFailed');
});
const evidenceRows = computed(() => {
  const task = props.task;
  return [
    { key: 'current', label: t('company.attention.snapshot'), value: task?.evidenceId },
    ...(task?.reviewedEvidenceId && comparison.value !== 'matching'
      ? [{ key: 'approved', label: t('company.attention.reviewedSnapshot'), value: task.reviewedEvidenceId }]
      : []),
    { key: 'base', label: t('company.attention.base'), value: task?.baseSha },
    ...(task?.worktreeBranch
      ? [{ key: 'branch', label: t('company.attention.branch'), value: task.worktreeBranch }]
      : []),
    { key: 'worktree', label: 'Worktree', value: task?.worktreeId },
  ];
});

function select(item: AttentionItem) {
  lastItem = item.id;
  localTab.value = 'summary';
  emit('pick', item);
  if (!props.detailTab) void nextTick(() => pane.value?.querySelector<HTMLElement>('[data-preview-back]')?.focus());
}

function back() {
  lastItem = props.active?.id ?? lastItem;
  emit('back');
  if (props.detailTab) return;
  void nextTick(() => {
    const buttons = pane.value?.querySelectorAll<HTMLButtonElement>('[data-preview-item]');
    (
      Array.from(buttons ?? []).find((button) => button.dataset.previewItem === lastItem) ??
      pane.value?.querySelector<HTMLElement>('[data-queue-close]')
    )?.focus();
  });
}

function time(value: string) {
  const date = new Date(value);
  if (!Number.isFinite(date.getTime())) return t('company.attention.noTime');
  return new Intl.DateTimeFormat(locale.value, {
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    hourCycle: 'h23',
    timeZone: 'Asia/Shanghai',
  }).format(date);
}

function allows(action: 'approve' | 'reject') {
  return (
    !props.business &&
    Boolean(props.active) &&
    (props.active?.fromInbox
      ? Boolean(props.active.actions?.includes(action))
      : Boolean(props.codingId && props.lane === 'review' && taskReady.value))
  );
}
const canDecideInline = computed(() => allows('approve') || allows('reject'));

const rejecting = ref(false);
const rejectNote = ref('');
const rejectNoteError = ref('');
const pendingAction = ref<'approve' | 'reject' | null>(null);
const rejectInputRef = ref<{ focus?: () => void } | null>(null);

watch(
  () => props.active?.id,
  () => {
    rejecting.value = false;
    rejectNote.value = '';
    rejectNoteError.value = '';
    pendingAction.value = null;
  },
);

watch(
  () => props.deciding,
  (busy) => {
    if (!busy) pendingAction.value = null;
  },
);

function onApproveClick() {
  if (props.deciding || !props.active) return;
  pendingAction.value = 'approve';
  emit('decide', { action: 'approve', note: '' });
}

function openRejectBox() {
  if (props.deciding) return;
  rejecting.value = true;
  rejectNoteError.value = '';
  void nextTick(() => rejectInputRef.value?.focus?.());
}

function cancelReject() {
  if (props.deciding) return;
  rejecting.value = false;
  rejectNote.value = '';
  rejectNoteError.value = '';
}

function submitReject() {
  if (props.deciding || !props.active) return;
  const note = rejectNote.value.trim();
  const noteRequired = Boolean(props.codingId) || Boolean(props.active.rejectRequiresNote);
  if (noteRequired && !note) {
    rejectNoteError.value = t('domains.boardLoop.rejectNoteRequired');
    return;
  }
  rejectNoteError.value = '';
  pendingAction.value = 'reject';
  emit('decide', { action: 'reject', note });
}
</script>

<template>
  <aside
    ref="pane"
    class="kb-insp kb-preview-insp"
    :class="{ 'kb-preview-insp--embedded': business }"
    :data-lane="lane"
    :aria-labelledby="business ? undefined : headingId"
    @keydown.esc.stop="emit('close')"
  >
    <header v-if="!business" class="kb-attention-head">
      <div v-if="active" class="kb-attention-head__tools">
        <q-btn
          data-preview-back
          flat
          no-caps
          icon="arrow_back"
          class="kb-attention-back"
          :label="t('company.attention.back')"
          @click="back"
        />
        <q-btn
          data-queue-close
          flat
          round
          icon="close"
          :aria-label="t('company.attention.close')"
          @click="emit('close')"
        />
      </div>

      <template v-if="active">
        <p class="kb-attention-context">
          <q-icon name="account_tree" aria-hidden="true" />
          <span>{{ active.company }} / {{ active.department }}</span>
        </p>
        <h2 :id="headingId" class="kb-attention-title">{{ active.title }}</h2>
        <span class="kb-attention-pill">
          <q-icon :name="laneIcons[lane]" aria-hidden="true" />
          {{ t(`company.loop.${lane}`) }}
        </span>
      </template>

      <div v-else class="kb-attention-head__queue">
        <q-icon :name="laneIcons[lane]" class="kb-attention-icon" aria-hidden="true" />
        <h2 :id="headingId" class="kb-attention-title">{{ t(`company.loop.${lane}`) }}</h2>
        <span class="kb-attention-pill kb-mono" aria-live="polite">{{
          t('company.attention.count', { count: items.length })
        }}</span>
        <q-btn
          data-queue-close
          flat
          round
          icon="close"
          :aria-label="t('company.attention.close')"
          @click="emit('close')"
        />
      </div>
    </header>

    <div v-if="!active" class="kb-insp__body kb-attention-scroll">
      <div class="kb-attention-sort">
        <span>{{ t(`company.attention.sort.${lane}`) }}</span>
        <span class="kb-mono">UTC+8</span>
      </div>
      <p v-if="partial" class="kb-attention-notice" role="status">
        <q-icon name="info_outline" aria-hidden="true" /> {{ t('company.attention.partial') }}
      </p>
      <p v-else-if="!items.length" class="kb-attention-notice">
        <q-icon name="inbox" aria-hidden="true" /> {{ t('company.attention.empty') }}
      </p>
      <ul v-if="items.length" class="kb-attention-queue">
        <li v-for="item in items" :key="item.id">
          <button type="button" class="kb-preview-row" :data-preview-item="item.id" @click="select(item)">
            <span class="kb-attention-row-title">{{ item.title }}</span>
            <q-icon name="chevron_right" class="kb-attention-row-arrow" aria-hidden="true" />
            <span class="kb-attention-row-place">{{ item.agent || item.company + ' / ' + item.department }}</span>
            <span class="kb-attention-row-time kb-mono">{{ time(item.at) }}</span>
            <span v-if="item.hot" class="kb-attention-risk">{{ t('company.attention.highRisk') }}</span>
          </button>
        </li>
      </ul>
    </div>

    <template v-else>
      <div v-if="codingId && !taskReady" class="kb-insp__body kb-attention-scroll" :aria-busy="taskState === 'loading'">
        <p v-if="taskState === 'loading'" class="kb-attention-notice" role="status">
          <q-spinner size="18px" /> {{ t('company.loading') }}
        </p>
        <div v-else class="kb-attention-notice kb-attention-notice--error" role="alert">
          <q-icon :name="taskState === 'forbidden' ? 'lock_outline' : 'error_outline'" aria-hidden="true" />
          <span>{{ taskMessage }}</span>
          <q-btn
            v-if="taskState === 'error'"
            flat
            no-caps
            icon="refresh"
            :label="t('shell.common.retry')"
            @click="emit('retry')"
          />
        </div>
      </div>
      <template v-else>
        <div v-if="taskReady" class="kb-attention-brief">
          <div class="kb-attention-brief__info" role="status">
            <strong>{{ taskStage }}</strong>
            <span v-if="taskOwner" class="kb-attention-brief__owner">
              <q-icon name="smart_toy" aria-hidden="true" />
              {{ taskOwner }}
            </span>
            <span v-if="reviewProgress?.openNotes">{{
              t('codingWorkflow.review.openNotes', { count: reviewProgress.openNotes })
            }}</span>
            <span v-if="comparison === 'changed' && reviewProgress?.stage">{{
              t('company.attention.reviewCurrent')
            }}</span>
          </div>
          <div class="kb-attention-brief__actions">
            <q-btn
              v-if="taskDiff"
              unelevated
              no-caps
              color="primary"
              icon="difference"
              :to="taskDiff"
              :label="t('company.attention.openCurrentDiff')"
            />
            <q-btn
              v-if="activeRoute"
              :flat="Boolean(taskDiff)"
              :unelevated="!taskDiff"
              no-caps
              color="primary"
              icon-right="arrow_forward"
              :to="activeRoute"
              :label="t('company.attention.openCoding')"
            />
          </div>
        </div>
        <div
          v-if="availableTabs.length > 1"
          class="kb-attention-tabbar"
          role="group"
          :aria-label="t('company.attention.inspect')"
        >
          <q-btn
            v-for="{ id, icon } in availableTabs"
            :key="id"
            flat
            no-caps
            :icon="icon"
            :label="t(`company.attention.${id}`)"
            :aria-pressed="tab === id"
            @click="tab = id"
          />
        </div>
        <div class="kb-insp__body kb-attention-scroll">
          <section v-if="tab === 'summary'" class="kb-attention-block">
            <p v-if="business || active.summary || task?.summary" class="kb-insp__now">
              {{ business?.description || active.summary || task?.summary }}
            </p>
            <dl class="kb-insp__facts">
              <template v-if="active.agent"
                ><dt>Agent</dt>
                <dd>{{ active.agent }}</dd></template
              >
              <dt>{{ t('company.attention.owner') }}</dt>
              <dd>{{ business && active.company ? active.company + ' / ' + active.department : active.department }}</dd>
              <dt>{{ t(lane === 'waiting' ? 'company.attention.deadline' : 'company.attention.updated') }}</dt>
              <dd class="kb-mono">{{ time(active.at) }}</dd>
              <dt>{{ t('company.attention.source') }}</dt>
              <dd>
                {{
                  business?.sourceLabel ||
                  t(
                    codingId
                      ? 'company.attention.coding'
                      : lane === 'waiting'
                        ? 'company.attention.inbox'
                        : 'company.attention.office',
                  )
                }}
              </dd>
            </dl>
          </section>

          <section v-else-if="tab === 'runtime' && task" class="kb-attention-block">
            <dl class="kb-insp__facts">
              <dt>{{ t('company.attention.status') }}</dt>
              <dd>{{ t(`company.attention.taskStatus.${task.status}`, task.status || '—') }}</dd>
              <dt>Agent</dt>
              <dd>{{ task.agentKey || '—' }}</dd>
              <dt>Worktree</dt>
              <dd class="kb-mono">{{ task.worktreeId || '—' }}</dd>
            </dl>
            <p v-if="task.error" class="kb-attention-notice kb-attention-notice--error">
              <q-icon name="error_outline" aria-hidden="true" /> {{ task.error }}
            </p>
          </section>

          <section v-else-if="tab === 'evidence' && business" class="kb-attention-block">
            <p class="kb-insp__now">{{ business.description }}</p>
            <dl class="kb-insp__facts">
              <dt>{{ t('company.attention.source') }}</dt>
              <dd>{{ business.sourceLabel }}</dd>
              <dt>{{ t('company.attention.observedAt') }}</dt>
              <dd class="kb-mono">{{ time(business.observedAt) }}</dd>
            </dl>
          </section>

          <BoardEvidence
            v-else-if="tab === 'evidence' && (task?.evidenceId || task?.reviewedEvidenceId)"
            :key="active.id"
            :rows="evidenceRows"
            :comparison="comparison"
          />

          <p v-else class="kb-attention-notice">
            <q-icon name="info_outline" aria-hidden="true" /> {{ t('company.attention.checkSource') }}
          </p>
        </div>

        <div v-if="canDecideInline" class="kb-attention-decide">
          <template v-if="!rejecting">
            <div class="kb-attention-decide__btns">
              <q-btn
                unelevated
                no-caps
                color="positive"
                icon="check_circle"
                v-if="allows('approve')"
                data-test="board-attention-approve"
                :loading="deciding && pendingAction === 'approve'"
                :disable="deciding"
                :label="t('domains.boardLoop.approveBtn')"
                @click="onApproveClick"
              />
              <q-btn
                outline
                no-caps
                color="negative"
                icon="cancel"
                v-if="allows('reject')"
                data-test="board-attention-reject"
                :disable="deciding"
                :label="t('domains.boardLoop.rejectBtn')"
                @click="openRejectBox"
              />
            </div>
          </template>
          <div v-else class="kb-attention-decide__reject" @keydown.esc.stop.prevent="cancelReject">
            <q-input
              ref="rejectInputRef"
              v-model="rejectNote"
              dense
              outlined
              autogrow
              type="textarea"
              data-test="board-attention-reject-note"
              :label="t('domains.boardLoop.rejectNoteLabel')"
              :placeholder="t('domains.boardLoop.rejectNotePlaceholder')"
              :disable="deciding"
              @keydown.esc.stop.prevent="cancelReject"
            />
            <p v-if="rejectNoteError" class="kb-attention-decide__err" role="alert">{{ rejectNoteError }}</p>
            <div class="kb-attention-decide__btns">
              <q-btn
                unelevated
                no-caps
                color="negative"
                icon="send"
                data-test="board-attention-confirm-reject"
                :loading="deciding && pendingAction === 'reject'"
                :disable="deciding"
                :label="t('domains.boardLoop.confirmRejectBtn')"
                @click="submitReject"
              />
              <q-btn
                flat
                no-caps
                data-test="board-attention-cancel-reject"
                :disable="deciding"
                :label="t('domains.boardLoop.cancelRejectBtn')"
                @click="cancelReject"
              />
            </div>
          </div>
        </div>

        <footer v-if="activeRoute && !taskReady" class="kb-attention-foot">
          <q-btn
            no-caps
            unelevated
            color="primary"
            icon-right="arrow_forward"
            :to="activeRoute"
            :label="
              business?.sourceLabel || t(codingId ? 'company.attention.openCoding' : 'company.attention.openSource')
            "
          />
        </footer>
      </template>
    </template>
  </aside>
</template>

<style scoped lang="sass">
.kb-preview-insp
  --attention-accent: var(--nt-accent)
  &[data-lane='waiting']
    --attention-accent: var(--nt-warn)
  &[data-lane='running']
    --attention-accent: var(--nt-run)
  &[data-lane='stuck']
    --attention-accent: var(--nt-danger)
  &--embedded
    width: 100%
    border: 0
    background: none
    box-shadow: none
    .kb-attention-tabbar, .kb-attention-scroll, .kb-attention-foot
      padding-inline: var(--nt-space-2)

.kb-attention-head
  position: relative
  display: grid
  justify-items: start
  gap: var(--nt-space-2)
  padding: var(--nt-space-3) var(--nt-space-4)
  &::after
    position: absolute
    bottom: 0
    left: var(--nt-space-3)
    right: var(--nt-space-3)
    height: 1px
    background: linear-gradient(90deg, transparent, var(--nt-border-2), transparent)
    content: ''

.kb-attention-head__tools, .kb-attention-head__queue
  display: flex
  align-items: center
  gap: var(--nt-space-2)
  width: 100%
  min-width: 0
  > .q-btn:last-child
    margin-inline-start: auto

.kb-attention-head__queue
  flex-wrap: wrap
  .kb-attention-title
    flex: 1

.kb-attention-title
  min-width: 0
  margin: 0
  color: var(--nt-text-0)
  font-size: var(--nt-fs-title)
  font-weight: 600
  line-height: 1.35
  overflow-wrap: anywhere

.kb-attention-icon
  display: grid
  flex: none
  place-items: center
  inline-size: 32px
  block-size: 32px
  color: var(--attention-accent)
  background: linear-gradient(180deg, color-mix(in srgb, var(--attention-accent) 24%, transparent), color-mix(in srgb, var(--attention-accent) 8%, transparent))
  border: 1px solid color-mix(in srgb, var(--attention-accent) 45%, var(--nt-border-1))
  border-radius: var(--nt-radius-pill)
  box-shadow: inset 0 1px 0 color-mix(in srgb, var(--attention-accent) 32%, var(--nt-glass-highlight))
  font-size: var(--nt-fs-title)

.kb-attention-context
  display: flex
  align-items: baseline
  gap: var(--nt-space-2)
  max-width: 100%
  margin: 0
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  overflow-wrap: anywhere

.kb-attention-pill
  display: inline-flex
  flex: none
  align-items: center
  gap: var(--nt-space-1)
  padding: 2px var(--nt-space-2)
  color: var(--attention-accent)
  background: linear-gradient(180deg, color-mix(in srgb, var(--attention-accent) 20%, transparent), color-mix(in srgb, var(--attention-accent) 7%, transparent))
  border: 1px solid color-mix(in srgb, var(--attention-accent) 42%, var(--nt-border-1))
  border-radius: var(--nt-radius-pill)
  font-size: var(--nt-fs-caption)
  white-space: nowrap

.kb-attention-back
  color: var(--nt-accent)

.kb-attention-tabbar
  display: flex
  flex-wrap: wrap
  gap: var(--nt-space-1)
  padding: var(--nt-space-2) var(--nt-space-4) 0
  .q-btn
    flex: 1
    padding-inline: var(--nt-space-2)
    background: linear-gradient(180deg, color-mix(in srgb, var(--nt-text-0) 8%, transparent), color-mix(in srgb, var(--nt-text-0) 2%, transparent))
    border: 1px solid var(--nt-border-1)
    border-radius: var(--nt-radius-pill)
    color: var(--nt-text-2)
  .q-btn[aria-pressed='true']
    background: linear-gradient(180deg, color-mix(in srgb, var(--nt-accent) 24%, transparent), var(--nt-accent-soft))
    border-color: var(--nt-accent-border)
    color: var(--nt-accent)
    font-weight: 600

.kb-attention-scroll
  gap: var(--nt-space-3)
  overscroll-behavior: contain

.kb-attention-sort
  display: flex
  flex-wrap: wrap
  justify-content: space-between
  gap: var(--nt-space-2)
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)

.kb-attention-queue
  display: grid
  gap: var(--nt-space-2)
  margin: 0
  padding: 0
  list-style: none

.kb-preview-row
  display: grid
  grid-template-columns: minmax(0, 1fr) auto
  align-items: start
  gap: var(--nt-space-1) var(--nt-space-2)
  width: 100%
  padding: var(--nt-space-3)
  color: var(--nt-text-1)
  text-align: left
  background: linear-gradient(180deg, color-mix(in srgb, var(--nt-text-0) 8%, transparent), color-mix(in srgb, var(--nt-text-0) 2%, transparent))
  border: 1px solid color-mix(in srgb, var(--nt-border-1) 84%, transparent)
  border-radius: var(--nt-radius-l)
  box-shadow: inset 0 1px 0 var(--nt-glass-highlight)
  cursor: pointer
  transition: background var(--nt-transition), border-color var(--nt-transition), transform var(--nt-transition)
  &:hover, &:active
    background: linear-gradient(180deg, color-mix(in srgb, var(--nt-accent) 18%, transparent), var(--nt-accent-soft))
    border-color: var(--nt-accent-border)
    transform: translateY(-1px)
  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 4px

.kb-attention-row-title
  color: var(--nt-text-0)
  font-size: var(--nt-fs-panel)
  font-weight: 600
  overflow-wrap: anywhere

.kb-attention-row-arrow
  justify-self: end
  color: var(--nt-accent)

.kb-attention-row-place, .kb-attention-row-time, .kb-attention-risk
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  overflow-wrap: anywhere

.kb-attention-row-time
  justify-self: end
  white-space: nowrap

.kb-attention-risk
  color: var(--nt-danger)

.kb-attention-block
  display: grid
  gap: var(--nt-space-3)
  padding: var(--nt-space-3)
  background: linear-gradient(180deg, color-mix(in srgb, var(--nt-text-0) 7.5%, transparent), color-mix(in srgb, var(--nt-text-0) 2%, transparent))
  border: 1px solid color-mix(in srgb, var(--nt-border-1) 84%, transparent)
  border-radius: var(--nt-radius-l)
  box-shadow: inset 0 1px 0 var(--nt-glass-highlight)
  dd, p
    min-width: 0
    overflow-wrap: anywhere
  dt
    color: var(--nt-text-2)

.kb-attention-notice
  display: flex
  align-items: baseline
  flex-wrap: wrap
  gap: var(--nt-space-2)
  margin: 0
  padding: var(--nt-space-3)
  color: var(--nt-text-2)
  border: 1px solid var(--nt-border-1)
  border-radius: var(--nt-radius-l)
  font-size: var(--nt-fs-panel)
  overflow-wrap: anywhere
  &--error
    color: var(--nt-danger)
  .q-btn
    padding-inline: var(--nt-space-2)

.kb-attention-foot
  padding: var(--nt-space-3) var(--nt-space-4)
  background: transparent
  border-top: 1px solid var(--nt-border-0)
  .q-btn
    width: 100%

.kb-attention-decide
  display: grid
  gap: var(--nt-space-2)
  padding: var(--nt-space-3) var(--nt-space-4)
  background: transparent
  border-top: 1px solid var(--nt-border-0)

.kb-attention-decide__btns
  display: flex
  flex-wrap: wrap
  gap: var(--nt-space-2)
  > .q-btn
    flex: 1 1 auto

.kb-attention-decide__reject
  display: grid
  gap: var(--nt-space-2)

.kb-attention-decide__err
  margin: 0
  color: var(--nt-danger)
  font-size: var(--nt-fs-caption)

.kb-attention-brief
  display: grid
  gap: var(--nt-space-2)
  padding: var(--nt-space-3) var(--nt-space-4) var(--nt-space-2)
  border-bottom: 1px solid var(--nt-border-1)

.kb-attention-brief__info
  display: flex
  flex-wrap: wrap
  align-items: baseline
  gap: var(--nt-space-1) var(--nt-space-3)
  overflow-wrap: anywhere
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  strong
    flex-basis: 100%
    color: var(--nt-text-1)
    font-size: var(--nt-fs-panel)

.kb-attention-brief__owner
  display: inline-flex
  align-items: baseline
  gap: var(--nt-space-1)
  min-width: 0

.kb-attention-brief__actions
  display: flex
  flex-wrap: wrap
  gap: var(--nt-space-1) var(--nt-space-2)

.kb-preview-insp :deep(.q-btn)
  min-height: 44px
  min-width: 44px
  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 4px

@media (max-width: 799px)
  .kb-preview-insp:not(.kb-preview-insp--embedded)
    max-height: 75dvh
</style>
