<template>
  <q-page class="mobile-tasks-page column no-wrap">
    <!-- 待我处理签收卡：直接复用桌面 useInbox（/v1/inbox 与 /v1/inbox/decide） -->
    <section class="mobile-signoff" :aria-label="t('today.inbox.title')">
      <div v-if="signoffOffline" class="mobile-signoff__offline" role="status">
        {{ t('mobile.tasks.offline') }}
      </div>
      <div v-else-if="signoffNotice" class="mobile-signoff__notice" role="status">
        {{ signoffNotice }}
      </div>

      <div class="mobile-signoff__head">
        <h2 class="mobile-signoff__title">{{ t('today.inbox.title') }}</h2>
        <span v-if="inbox.total.value > 0" class="mobile-signoff__badge mobile-tasks__mono">
          {{ inbox.total.value }}
        </span>
        <q-space />
        <q-btn
          flat
          dense
          round
          icon="refresh"
          :loading="inbox.loading.value"
          :aria-label="t('today.refresh')"
          @click="refreshAll"
        />
      </div>

      <div v-if="!inbox.loaded.value" class="mobile-signoff__empty">
        {{ t('today.inbox.loading') }}
      </div>
      <div v-else-if="inbox.rows.value.length === 0" class="mobile-signoff__empty">
        {{ t('today.inbox.empty') }}
      </div>
      <div v-else class="mobile-signoff__list">
        <article v-for="item in signoffItems" :key="item.id" class="mobile-signoff__item">
          <div class="mobile-signoff__meta">
            <span class="mobile-signoff__risk" :class="`mobile-signoff__risk--${item.risk_level}`">
              {{ t(`today.risk.${item.risk_level}`) }}
            </span>
            <span class="mobile-signoff__source">{{ sourceLabel(item.source) }}</span>
            <span v-if="item.requester || item.agent_key" class="mobile-signoff__who">
              {{ item.requester || item.agent_key }}
            </span>
          </div>
          <div class="mobile-signoff__summary">{{ item.title || item.summary }}</div>
          <div class="mobile-signoff__actions">
            <q-btn
              v-if="item.actions.includes('approve')"
              unelevated
              no-caps
              class="mobile-signoff__btn"
              :color="isArmed(item.id, 'approve') ? 'warning' : 'positive'"
              :label="isArmed(item.id, 'approve') ? t('mobile.tasks.confirmTap') : t('today.action.approve')"
              :disable="signoffOffline || inbox.busyIds.value.has(item.id)"
              @click="onDecide(item, 'approve')"
            />
            <q-btn
              v-if="item.actions.includes('reject')"
              outline
              no-caps
              class="mobile-signoff__btn"
              color="negative"
              :label="isArmed(item.id, 'reject') ? t('mobile.tasks.confirmTap') : t('today.action.reject')"
              :disable="signoffOffline || inbox.busyIds.value.has(item.id)"
              @click="onDecide(item, 'reject')"
            />
            <q-btn
              v-if="item.actions.includes('ack')"
              unelevated
              no-caps
              class="mobile-signoff__btn"
              color="positive"
              :label="isArmed(item.id, 'ack') ? t('mobile.tasks.confirmTap') : t('today.action.ack')"
              :disable="signoffOffline || inbox.busyIds.value.has(item.id)"
              @click="onDecide(item, 'ack')"
            />
            <q-btn
              v-if="item.actions.includes('resolve')"
              outline
              no-caps
              class="mobile-signoff__btn"
              color="primary"
              :label="isArmed(item.id, 'resolve') ? t('mobile.tasks.confirmTap') : t('today.action.resolve')"
              :disable="signoffOffline || inbox.busyIds.value.has(item.id)"
              @click="onDecide(item, 'resolve')"
            />
            <q-btn
              v-if="item.actions.length === 0 && item.link"
              flat
              no-caps
              class="mobile-signoff__btn"
              color="primary"
              :label="t('today.inbox.openDetail')"
              @click="onOpenLink(item.link)"
            />
          </div>
        </article>
      </div>
    </section>

    <!-- 我的待办与进行中（复用 useTodaySide('tasks')） -->
    <section
      v-if="activeTasks.length > 0 || side.delegated.value.length > 0"
      class="mobile-active-tasks"
      :aria-label="t('today.tasks.title')"
    >
      <div class="mobile-active-tasks__head">
        <h2 class="mobile-signoff__title">{{ t('today.tasks.title') }}</h2>
        <span class="mobile-active-tasks__count mobile-tasks__mono">
          {{ activeTasks.length + side.delegated.value.length }}
        </span>
      </div>
      <ul class="mobile-active-tasks__list" role="list">
        <li v-for="task in activeTasks.slice(0, 6)" :key="task.id" class="mobile-active-tasks__row">
          <q-btn
            flat
            dense
            round
            icon="check_circle_outline"
            :disable="side.taskBusy.value.has(task.id)"
            :aria-label="t('today.tasks.complete', { title: task.title })"
            @click="onCompleteTask(task.id)"
          />
          <span class="mobile-active-tasks__title">{{ task.title }}</span>
        </li>
        <li
          v-for="row in side.delegated.value.slice(0, 4)"
          :key="row.id"
          class="mobile-active-tasks__row mobile-active-tasks__row--delegated"
        >
          <span class="mobile-active-tasks__state" :class="`mobile-active-tasks__state--${row.state}`">
            {{ t(`today.delegated.state.${row.state}`) }}
          </span>
          <span class="mobile-active-tasks__title">{{ row.title }}</span>
          <q-btn
            v-if="row.to"
            flat
            dense
            no-caps
            size="sm"
            color="primary"
            :label="t('today.inbox.openDetail')"
            @click="onOpenLink(row.to)"
          />
        </li>
      </ul>
    </section>

    <!-- 当前会话任务流 -->
    <div v-if="!workspace.coreReady" class="col flex flex-center">
      <q-spinner-dots size="40px" color="accent" />
    </div>

    <template v-else>
      <div class="mobile-tasks-page__header">
        <div class="mobile-tasks-page__title">{{ t('mobile.tasksTitle') }}</div>
        <div v-if="session" class="mobile-tasks-page__sub">{{ sessionTitle }}</div>
      </div>

      <div v-if="viewState === 'no-session'" class="col column flex-center mobile-tasks-page__empty">
        <q-icon name="task_alt" size="40px" class="q-mb-md" />
        <div class="mobile-tasks-page__empty-text q-mb-md">{{ t('mobile.noSessionForTasks') }}</div>
        <q-btn unelevated no-caps color="primary" :label="t('mobile.goToSessions')" @click="goToSessions" />
      </div>

      <div v-else-if="viewState === 'empty'" class="col column flex-center mobile-tasks-page__empty">
        <q-icon name="playlist_play" size="40px" class="q-mb-md" />
        <div class="mobile-tasks-page__empty-text">{{ t('mobile.tasksEmpty') }}</div>
      </div>

      <q-scroll-area v-else ref="scrollRef" class="col">
        <div class="q-pa-sm">
          <TaskList
            :session-id="session!.id"
            @regenerate="workspace.composer.regenerateV2Task"
            @add-to-eval="workspace.evalCase.openFromTask"
            @feedback="workspace.composer.onMessageFeedback"
            @resume-task="workspace.session.resumeTask"
            @pause-agent="handlers.onPauseAgent"
            @inject-agent="handlers.onInjectAgent"
            @expand="handlers.onExpandChildren"
            @confirm-step="workspace.session.onConfirmActivityGrant"
            @submit-clarification="workspace.session.onSubmitClarification"
          />
        </div>
      </q-scroll-area>
    </template>
  </q-page>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, provide, ref } from 'vue';
import { useRouter } from 'vue-router';
import { useI18n } from 'vue-i18n';
import type { QScrollArea } from 'quasar';
import { useQuasar } from 'quasar';
import TaskList from '../../components/chat/v2/TaskList.vue';
import { prompt } from '../../composables/useAppPrompt';
import type { InboxAction, InboxItemRow } from '../../features/approval/api';
import { injectChatWorkspace } from '../../features/chat/composables/chatWorkspaceInjection';
import { useChatMessagePanelBindings } from '../../features/chat/composables/useChatMessagePanelBindings';
import { useActivityQueries } from '../../features/chat/composables/useActivityQueries';
import { CHAT_SCROLL_EL_KEY } from '../../features/chat/composables/useLazyTaskHydration';
import { resolveMobileTasksView } from '../../features/chat/composables/mobileTasksView';
import { useInbox } from '../../features/today/useInbox';
import { useTodaySide } from '../../features/today/useTodaySide';
import { useNetworkStatus } from '../../features/mobile/useNetworkStatus';

const { t, te } = useI18n();
const $q = useQuasar();
const router = useRouter();
const workspace = injectChatWorkspace();
const { handlers } = useChatMessagePanelBindings(workspace);
const queries = useActivityQueries();

const inbox = useInbox();
const side = useTodaySide('tasks');

const { online } = useNetworkStatus();
const signoffOffline = computed(() => !online.value);
const armedMap = ref(new Map<string, number>());
const armTick = ref(0);
let armTimer: ReturnType<typeof setInterval> | null = null;

const signoffItems = computed(() => inbox.rows.value.slice(0, 10));
const activeTasks = computed(() => side.tasks.value.filter((task) => task.status !== 'done'));

const signoffNotice = computed(() => {
  if (inbox.failed.value) return t('today.inbox.failed');
  if (inbox.degraded.value.length > 0) {
    return t('today.inbox.degraded', { sources: inbox.degraded.value.join(', ') });
  }
  return '';
});

function sourceLabel(source: string): string {
  const key = `today.source.${source}`;
  return te(key) ? t(key) : source;
}

function isArmed(id: string, action: InboxAction): boolean {
  void armTick.value;
  const at = armedMap.value.get(`${id}:${action}`);
  return Boolean(at) && Date.now() - (at ?? 0) < 4000;
}

function onOpenLink(to: string): void {
  if (!to) return;
  if (to.startsWith('/chat')) {
    const sessionId = new URLSearchParams(to.split('?')[1] ?? '').get('session') ?? '';
    void router.push({ name: 'mobile-chat', query: sessionId ? { session: sessionId } : {} });
    return;
  }
  void router.push(to);
}

async function promptRejectReason(): Promise<string> {
  const reason = await prompt({
    title: t('today.inbox.rejectNote'),
    type: 'textarea',
    required: true,
  });
  return reason ?? '';
}

async function onDecide(item: InboxItemRow, action: InboxAction): Promise<void> {
  if (signoffOffline.value || inbox.busyIds.value.has(item.id)) return;
  const key = `${item.id}:${action}`;
  if (!isArmed(item.id, action)) {
    const next = new Map(armedMap.value);
    next.set(key, Date.now());
    armedMap.value = next;
    return;
  }
  const next = new Map(armedMap.value);
  next.delete(key);
  armedMap.value = next;

  let note = '';
  if (action === 'reject' && item.reject_requires_note) {
    note = await promptRejectReason();
    if (!note) return;
  }
  const outcome = await inbox.decide(item, action, note);
  if (outcome.ok) {
    $q.notify({
      type: 'positive',
      message: t(`today.result.${action}`, { title: item.title || item.summary }),
      timeout: 2000,
    });
  } else if (outcome.gone) {
    $q.notify({ type: 'info', message: t('today.result.gone'), timeout: 2500 });
  } else if (outcome.message) {
    $q.notify({ type: 'negative', message: t('today.result.failed', { message: outcome.message }) });
  }
}

async function onCompleteTask(taskId: string): Promise<void> {
  const err = await side.completeTask(taskId);
  if (err) {
    $q.notify({ type: 'negative', message: t('today.tasks.saveFailed', { message: err }) });
  }
}

function refreshAll(): void {
  void inbox.refresh();
  void side.refresh();
}

const session = computed(() => workspace.session.selectedSessionForUi);
const sessionTitle = computed(() => session.value?.title || t('chat.untitledSession'));
const taskCount = computed(() => (session.value ? queries.getSessionTasks(session.value.id).length : 0));
const viewState = computed(() => resolveMobileTasksView(session.value?.id, taskCount.value));

const scrollRef = ref<QScrollArea | null>(null);
const scrollEl = ref<HTMLElement | null>(null);
provide(CHAT_SCROLL_EL_KEY, scrollEl);

onMounted(() => {
  const target = scrollRef.value?.getScrollTarget();
  scrollEl.value = target instanceof HTMLElement ? target : null;
  armTimer = setInterval(() => {
    armTick.value = Date.now();
    let dirty = false;
    const next = new Map(armedMap.value);
    for (const [k, at] of next) {
      if (Date.now() - at >= 4000) {
        next.delete(k);
        dirty = true;
      }
    }
    if (dirty) armedMap.value = next;
  }, 500);
});

onUnmounted(() => {
  if (armTimer) clearInterval(armTimer);
});

function goToSessions() {
  void router.push({ name: 'mobile-sessions' });
}
</script>

<style scoped>
.mobile-tasks-page {
  background: var(--nt-bg-0);
  color: var(--nt-text-1);
}

.mobile-tasks__mono {
  font-family: var(--nt-font-mono);
  font-variant-numeric: tabular-nums;
}

.mobile-signoff {
  flex: none;
  border-bottom: 1px solid var(--nt-border-1);
  background: color-mix(in srgb, var(--nt-warn) 6%, var(--nt-bg-1));
}

.mobile-signoff__offline {
  padding: var(--nt-space-1) var(--nt-space-4);
  font-size: var(--nt-fs-caption);
  color: var(--nt-warn);
  background: color-mix(in srgb, var(--nt-warn) 14%, transparent);
}

.mobile-signoff__notice {
  padding: var(--nt-space-1) var(--nt-space-4);
  font-size: var(--nt-fs-caption);
  color: var(--nt-text-2);
  border-bottom: 1px solid var(--nt-border-0);
}

.mobile-signoff__head {
  display: flex;
  align-items: center;
  gap: var(--nt-space-2);
  padding: var(--nt-space-2) var(--nt-space-4);
}

.mobile-signoff__title {
  margin: 0;
  font-size: var(--nt-fs-panel);
  font-weight: 600;
  color: var(--nt-text-0);
}

.mobile-signoff__badge {
  min-width: 20px;
  padding: 2px var(--nt-space-2);
  border-radius: var(--nt-radius-pill);
  font-size: var(--nt-fs-micro);
  font-weight: 600;
  text-align: center;
  color: var(--nt-on-accent);
  background: var(--nt-warn);
}

.mobile-signoff__empty {
  padding: 0 var(--nt-space-4) var(--nt-space-3);
  font-size: var(--nt-fs-caption);
  color: var(--nt-text-2);
}

.mobile-signoff__list {
  max-height: 36vh;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-2);
  padding: 0 var(--nt-space-3) var(--nt-space-3);
}

.mobile-signoff__item {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-2);
  padding: var(--nt-space-3);
  border-radius: var(--nt-radius-m);
  background: var(--nt-bg-1);
  border: 1px solid var(--nt-border-1);
}

.mobile-signoff__meta {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--nt-space-2);
  font-size: var(--nt-fs-micro);
  color: var(--nt-text-2);
}

.mobile-signoff__risk {
  padding: 1px var(--nt-space-2);
  border-radius: var(--nt-radius-pill);
  border: 1px solid var(--nt-border-1);
}

.mobile-signoff__risk--high {
  color: var(--nt-danger);
  border-color: color-mix(in srgb, var(--nt-danger) 45%, transparent);
}

.mobile-signoff__risk--medium {
  color: var(--nt-warn);
  border-color: color-mix(in srgb, var(--nt-warn) 45%, transparent);
}

.mobile-signoff__risk--low {
  color: var(--nt-text-3);
}

.mobile-signoff__source {
  color: var(--nt-text-2);
}

.mobile-signoff__who {
  color: var(--nt-text-3);
}

.mobile-signoff__summary {
  font-size: var(--nt-fs-body);
  line-height: 1.45;
  color: var(--nt-text-0);
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}

.mobile-signoff__actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--nt-space-2);
}

.mobile-signoff__btn {
  flex: 1 1 100px;
  min-height: 44px;
  font-weight: 600;
}

.mobile-active-tasks {
  flex: none;
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-2);
  padding: var(--nt-space-3) var(--nt-space-4);
  border-bottom: 1px solid var(--nt-border-1);
  background: var(--nt-bg-1);
}

.mobile-active-tasks__head {
  display: flex;
  align-items: center;
  gap: var(--nt-space-2);
}

.mobile-active-tasks__count {
  font-size: var(--nt-fs-caption);
  color: var(--nt-text-3);
}

.mobile-active-tasks__list {
  margin: 0;
  padding: 0;
  list-style: none;
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-1);
  max-height: 24vh;
  overflow-y: auto;
}

.mobile-active-tasks__row {
  display: flex;
  align-items: center;
  gap: var(--nt-space-2);
  min-height: 44px;
  padding: 0 var(--nt-space-2);
  border-radius: var(--nt-radius-m);
  background: var(--nt-tile-bg);
}

.mobile-active-tasks__title {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: var(--nt-fs-caption);
  color: var(--nt-text-0);
}

.mobile-active-tasks__state {
  flex: none;
  padding: 1px var(--nt-space-2);
  border-radius: var(--nt-radius-pill);
  font-size: var(--nt-fs-micro);
  background: var(--nt-bg-2);
  color: var(--nt-text-2);
}

.mobile-active-tasks__state--stuck {
  color: var(--nt-danger);
}

.mobile-active-tasks__state--review {
  color: var(--nt-warn);
}

.mobile-active-tasks__state--running {
  color: var(--nt-accent);
}

.mobile-tasks-page__header {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-1);
  padding: var(--nt-space-3) var(--nt-space-4);
  border-bottom: 1px solid var(--nt-border-1);
}

.mobile-tasks-page__title {
  font-size: var(--nt-fs-panel);
  font-weight: 600;
  color: var(--nt-text-0);
}

.mobile-tasks-page__sub {
  font-size: var(--nt-fs-caption);
  color: var(--nt-text-2);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.mobile-tasks-page__empty {
  padding: var(--nt-space-8) var(--nt-space-4);
  color: var(--nt-text-2);
  text-align: center;
}

.mobile-tasks-page__empty-text {
  font-size: var(--nt-fs-body);
}
</style>
