<template>
  <q-btn round flat class="app-header-icon-btn" icon="mail_outline" size="md" :aria-label="buttonAriaLabel">
    <q-tooltip>{{ buttonAriaLabel }}</q-tooltip>
    <q-badge
      v-if="inboxUnread > 0"
      floating
      rounded
      class="qm-badge"
      :class="badgeTone === 'urgent' ? 'qm-badge--urgent' : 'qm-badge--calm'"
    >
      {{ inboxUnread > 99 ? '99+' : inboxUnread }}
    </q-badge>
    <q-menu
      v-model="menuOpen"
      anchor="bottom right"
      self="bottom left"
      :offset="[10, 0]"
      class="quick-mail-menu"
      @before-show="onBeforeShow"
    >
      <div class="qm-panel" role="region" :aria-label="t('quickMail.title')">
        <header class="qm-panel__head">
          <div class="qm-panel__title-wrap">
            <h2 class="qm-panel__title">{{ t('quickMail.title') }}</h2>
            <span v-if="inboxUnread > 0" class="qm-panel__unread-pill" :class="`qm-panel__unread-pill--${badgeTone}`">
              {{ t('quickMail.unreadBadge', { n: inboxUnread > 99 ? '99+' : inboxUnread }) }}
            </span>
            <span v-else class="qm-panel__all-read">{{ t('quickMail.allClear') }}</span>
          </div>
          <div class="qm-panel__actions">
            <q-btn
              flat
              dense
              round
              size="sm"
              icon="sync"
              :loading="syncing"
              :aria-label="t('quickMail.syncNow')"
              @click="emit('sync')"
            >
              <q-tooltip>{{ t('quickMail.syncNow') }}</q-tooltip>
            </q-btn>
            <q-btn flat dense round size="sm" icon="edit" :aria-label="t('quickMail.compose')" @click="onCompose">
              <q-tooltip>{{ t('quickMail.compose') }}</q-tooltip>
            </q-btn>
            <q-btn
              v-if="inboxUnread > 0"
              flat
              dense
              size="sm"
              no-caps
              icon="done_all"
              :label="t('quickMail.markAllRead')"
              @click="emit('markAllRead')"
            />
          </div>
        </header>

        <div v-if="unhealthyAccounts.length > 0" class="qm-panel__alert" role="alert">
          <q-icon name="warning_amber" size="14px" aria-hidden="true" />
          <span class="qm-panel__alert-text">
            {{ t('quickMail.accountIssue', { name: unhealthyAccounts[0]?.name || unhealthyAccounts[0]?.email }) }}
          </span>
          <button type="button" class="qm-link-btn" @click="onOpenMailbox">{{ t('quickMail.fixAccount') }}</button>
        </div>

        <div
          v-if="hasAccounts || items.length > 0"
          class="qm-panel__tabs"
          role="tablist"
          :aria-label="t('quickMail.title')"
        >
          <button
            v-for="tab in tabs"
            :key="tab.key"
            type="button"
            role="tab"
            class="ntf-filter-chip"
            :class="{ 'ntf-filter-chip--active': activeTab === tab.key }"
            :aria-selected="activeTab === tab.key"
            @click="emit('selectTab', tab.key)"
          >
            <span>{{ tab.label }}</span>
            <span class="ntf-filter-chip__num">{{ tab.count }}</span>
          </button>
        </div>

        <div class="qm-panel__body">
          <div v-if="loading && items.length === 0" class="qm-panel__empty">
            <q-spinner-dots size="20px" />
            <span>{{ t('quickMail.loading') }}</span>
          </div>

          <div v-else-if="loadedAccounts && !hasAccounts && items.length === 0" class="qm-panel__empty">
            <q-icon name="mail_outline" size="26px" aria-hidden="true" />
            <span>{{ t('quickMail.noAccount') }}</span>
            <q-btn flat dense size="sm" no-caps icon="add" :label="t('quickMail.addAccount')" @click="onOpenMailbox" />
          </div>

          <div v-else-if="items.length === 0" class="qm-panel__empty">
            <q-icon name="mark_email_read" size="26px" aria-hidden="true" />
            <span>{{ emptyLabel }}</span>
          </div>

          <template v-else-if="showPartitioned">
            <section class="qm-section">
              <div class="qm-section__head">
                <span class="qm-section__title qm-section__title--priority">{{ t('quickMail.sectionPriority') }}</span>
                <span class="qm-section__count">{{ partitioned.priority.length }}</span>
              </div>
              <div class="qm-section__list">
                <article
                  v-for="msg in partitioned.priority"
                  :key="msg.id"
                  class="qm-card"
                  :class="{ 'qm-card--unread': !msg.seen }"
                  tabindex="0"
                  @click="onOpenMessage(msg)"
                  @keydown.enter.prevent="onOpenMessage(msg)"
                >
                  <div class="qm-avatar" :class="`qm-avatar--${avatarTone(msg.sender)}`" aria-hidden="true">
                    {{ initial(msg.sender) }}
                  </div>
                  <div class="qm-card__main">
                    <div class="qm-card__top">
                      <span class="qm-card__sender" :title="msg.sender">{{ displayName(msg.sender) }}</span>
                      <span v-if="priorityTagOf(msg)" class="qm-tag" :class="`qm-tag--${priorityTagOf(msg)!.tone}`">
                        {{ t(`quickMail.tag.${priorityTagOf(msg)!.key}`) }}
                      </span>
                      <span class="qm-card__time">{{ listTime(msg.received_at, now) }}</span>
                    </div>
                    <div class="qm-card__subject" :title="msg.subject">
                      {{ msg.subject || t('quickMail.noSubject') }}
                    </div>
                    <div class="qm-card__bottom">
                      <span class="qm-card__snippet">{{ msg.snippet || t('quickMail.noSnippet') }}</span>
                      <span v-if="msg.has_attachments" class="qm-card__meta-icon" :title="t('quickMail.hasAttachment')">
                        <q-icon name="attach_file" size="12px" aria-hidden="true" />
                      </span>
                      <span
                        v-if="msg.task_ref"
                        class="qm-card__meta-icon qm-card__meta-icon--task"
                        :title="t('quickMail.hasTask')"
                      >
                        <q-icon name="task_alt" size="12px" aria-hidden="true" />
                      </span>
                      <span v-if="accountLabel(msg.account_id)" class="qm-card__acct">
                        {{ accountLabel(msg.account_id) }}
                      </span>
                    </div>
                  </div>
                  <div class="qm-card__actions" @click.stop>
                    <q-btn
                      v-if="!msg.seen"
                      flat
                      dense
                      round
                      size="xs"
                      icon="mark_email_read"
                      :aria-label="t('quickMail.actionRead')"
                      @click="emit('markRead', msg)"
                    >
                      <q-tooltip>{{ t('quickMail.actionRead') }}</q-tooltip>
                    </q-btn>
                    <q-btn
                      flat
                      dense
                      round
                      size="xs"
                      :icon="msg.flagged ? 'star' : 'star_border'"
                      :class="{ 'qm-star--on': msg.flagged }"
                      :aria-label="msg.flagged ? t('quickMail.actionUnflag') : t('quickMail.actionFlag')"
                      @click="emit('toggleFlag', msg)"
                    >
                      <q-tooltip>{{ msg.flagged ? t('quickMail.actionUnflag') : t('quickMail.actionFlag') }}</q-tooltip>
                    </q-btn>
                    <q-btn
                      flat
                      dense
                      round
                      size="xs"
                      icon="archive"
                      :aria-label="t('quickMail.actionArchive')"
                      @click="emit('archive', msg)"
                    >
                      <q-tooltip>{{ t('quickMail.actionArchive') }}</q-tooltip>
                    </q-btn>
                    <q-btn
                      flat
                      dense
                      round
                      size="xs"
                      icon="delete_outline"
                      :aria-label="t('quickMail.actionTrash')"
                      @click="emit('trash', msg)"
                    >
                      <q-tooltip>{{ t('quickMail.actionTrash') }}</q-tooltip>
                    </q-btn>
                  </div>
                </article>
              </div>
            </section>

            <section class="qm-section">
              <div class="qm-section__head">
                <span class="qm-section__title">{{ t('quickMail.sectionFeed') }}</span>
                <span class="qm-section__count">{{ partitioned.other.length }}</span>
                <button
                  v-if="partitioned.other.length > DEFAULT_FEED_PREVIEW"
                  type="button"
                  class="ntf-card__toggle-btn qm-section__toggle"
                  @click="feedExpanded = !feedExpanded"
                >
                  {{
                    feedExpanded
                      ? t('quickMail.collapseFeed')
                      : t('quickMail.expandFeed', { n: partitioned.other.length - DEFAULT_FEED_PREVIEW })
                  }}
                </button>
              </div>
              <div class="qm-section__list">
                <article
                  v-for="msg in visibleFeedItems"
                  :key="msg.id"
                  class="qm-card qm-card--feed"
                  :class="{ 'qm-card--unread': !msg.seen }"
                  tabindex="0"
                  @click="onOpenMessage(msg)"
                  @keydown.enter.prevent="onOpenMessage(msg)"
                >
                  <div class="qm-avatar" :class="`qm-avatar--${avatarTone(msg.sender)}`" aria-hidden="true">
                    {{ initial(msg.sender) }}
                  </div>
                  <div class="qm-card__main">
                    <div class="qm-card__top">
                      <span class="qm-card__sender" :title="msg.sender">{{ displayName(msg.sender) }}</span>
                      <span class="qm-card__time">{{ listTime(msg.received_at, now) }}</span>
                    </div>
                    <div class="qm-card__subject" :title="msg.subject">
                      {{ msg.subject || t('quickMail.noSubject') }}
                    </div>
                    <div class="qm-card__bottom">
                      <span class="qm-card__snippet">{{ msg.snippet || t('quickMail.noSnippet') }}</span>
                      <span v-if="msg.has_attachments" class="qm-card__meta-icon" :title="t('quickMail.hasAttachment')">
                        <q-icon name="attach_file" size="12px" aria-hidden="true" />
                      </span>
                      <span v-if="accountLabel(msg.account_id)" class="qm-card__acct">
                        {{ accountLabel(msg.account_id) }}
                      </span>
                    </div>
                  </div>
                  <div class="qm-card__actions" @click.stop>
                    <q-btn
                      v-if="!msg.seen"
                      flat
                      dense
                      round
                      size="xs"
                      icon="mark_email_read"
                      :aria-label="t('quickMail.actionRead')"
                      @click="emit('markRead', msg)"
                    >
                      <q-tooltip>{{ t('quickMail.actionRead') }}</q-tooltip>
                    </q-btn>
                    <q-btn
                      flat
                      dense
                      round
                      size="xs"
                      :icon="msg.flagged ? 'star' : 'star_border'"
                      :class="{ 'qm-star--on': msg.flagged }"
                      :aria-label="msg.flagged ? t('quickMail.actionUnflag') : t('quickMail.actionFlag')"
                      @click="emit('toggleFlag', msg)"
                    >
                      <q-tooltip>{{ msg.flagged ? t('quickMail.actionUnflag') : t('quickMail.actionFlag') }}</q-tooltip>
                    </q-btn>
                    <q-btn
                      flat
                      dense
                      round
                      size="xs"
                      icon="archive"
                      :aria-label="t('quickMail.actionArchive')"
                      @click="emit('archive', msg)"
                    >
                      <q-tooltip>{{ t('quickMail.actionArchive') }}</q-tooltip>
                    </q-btn>
                    <q-btn
                      flat
                      dense
                      round
                      size="xs"
                      icon="delete_outline"
                      :aria-label="t('quickMail.actionTrash')"
                      @click="emit('trash', msg)"
                    >
                      <q-tooltip>{{ t('quickMail.actionTrash') }}</q-tooltip>
                    </q-btn>
                  </div>
                </article>
              </div>
            </section>
          </template>

          <div v-else class="qm-section__list">
            <article
              v-for="msg in items"
              :key="msg.id"
              class="qm-card"
              :class="{ 'qm-card--unread': !msg.seen }"
              tabindex="0"
              @click="onOpenMessage(msg)"
              @keydown.enter.prevent="onOpenMessage(msg)"
            >
              <div class="qm-avatar" :class="`qm-avatar--${avatarTone(msg.sender)}`" aria-hidden="true">
                {{ initial(msg.sender) }}
              </div>
              <div class="qm-card__main">
                <div class="qm-card__top">
                  <span class="qm-card__sender" :title="msg.sender">{{ displayName(msg.sender) }}</span>
                  <span v-if="priorityTagOf(msg)" class="qm-tag" :class="`qm-tag--${priorityTagOf(msg)!.tone}`">
                    {{ t(`quickMail.tag.${priorityTagOf(msg)!.key}`) }}
                  </span>
                  <span class="qm-card__time">{{ listTime(msg.received_at, now) }}</span>
                </div>
                <div class="qm-card__subject" :title="msg.subject">
                  {{ msg.subject || t('quickMail.noSubject') }}
                </div>
                <div class="qm-card__bottom">
                  <span class="qm-card__snippet">{{ msg.snippet || t('quickMail.noSnippet') }}</span>
                  <span v-if="msg.has_attachments" class="qm-card__meta-icon" :title="t('quickMail.hasAttachment')">
                    <q-icon name="attach_file" size="12px" aria-hidden="true" />
                  </span>
                  <span
                    v-if="msg.task_ref"
                    class="qm-card__meta-icon qm-card__meta-icon--task"
                    :title="t('quickMail.hasTask')"
                  >
                    <q-icon name="task_alt" size="12px" aria-hidden="true" />
                  </span>
                  <span v-if="accountLabel(msg.account_id)" class="qm-card__acct">
                    {{ accountLabel(msg.account_id) }}
                  </span>
                </div>
              </div>
              <div class="qm-card__actions" @click.stop>
                <q-btn
                  v-if="!msg.seen"
                  flat
                  dense
                  round
                  size="xs"
                  icon="mark_email_read"
                  :aria-label="t('quickMail.actionRead')"
                  @click="emit('markRead', msg)"
                >
                  <q-tooltip>{{ t('quickMail.actionRead') }}</q-tooltip>
                </q-btn>
                <q-btn
                  flat
                  dense
                  round
                  size="xs"
                  :icon="msg.flagged ? 'star' : 'star_border'"
                  :class="{ 'qm-star--on': msg.flagged }"
                  :aria-label="msg.flagged ? t('quickMail.actionUnflag') : t('quickMail.actionFlag')"
                  @click="emit('toggleFlag', msg)"
                >
                  <q-tooltip>{{ msg.flagged ? t('quickMail.actionUnflag') : t('quickMail.actionFlag') }}</q-tooltip>
                </q-btn>
                <q-btn
                  flat
                  dense
                  round
                  size="xs"
                  icon="archive"
                  :aria-label="t('quickMail.actionArchive')"
                  @click="emit('archive', msg)"
                >
                  <q-tooltip>{{ t('quickMail.actionArchive') }}</q-tooltip>
                </q-btn>
                <q-btn
                  flat
                  dense
                  round
                  size="xs"
                  icon="delete_outline"
                  :aria-label="t('quickMail.actionTrash')"
                  @click="emit('trash', msg)"
                >
                  <q-tooltip>{{ t('quickMail.actionTrash') }}</q-tooltip>
                </q-btn>
              </div>
            </article>
          </div>
        </div>

        <footer class="qm-panel__foot">
          <span class="qm-panel__foot-meta">
            <template v-if="accounts.length > 0">
              {{ t('quickMail.accountCount', { n: accounts.length }) }}
            </template>
          </span>
          <button type="button" class="qm-link-btn" @click="onOpenMailbox">
            <span>{{ t('quickMail.openMailbox') }}</span>
            <q-icon name="arrow_forward" size="12px" aria-hidden="true" />
          </button>
        </footer>
      </div>
    </q-menu>
  </q-btn>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import { useRouter } from 'vue-router';
import { avatarTone, displayName, initial, listTime } from '../../features/mail/model';
import {
  mailPriorityTag,
  partitionUnreadMail,
  type MailPriorityTag,
  type QuickMailTab,
} from '../../features/office/quickMailModel';
import type { MailAccountRow, MailMessageRow } from '../../features/office/types';

const DEFAULT_FEED_PREVIEW = 2;

const props = withDefaults(
  defineProps<{
    items: MailMessageRow[];
    accounts: MailAccountRow[];
    unhealthyAccounts: MailAccountRow[];
    activeTab: QuickMailTab;
    inboxUnread: number;
    actionNeeded: number;
    flaggedCount: number;
    badgeTone: 'urgent' | 'calm' | 'none';
    loading?: boolean;
    syncing?: boolean;
    hasAccounts?: boolean;
    loadedAccounts?: boolean;
  }>(),
  {
    loading: false,
    syncing: false,
    hasAccounts: false,
    loadedAccounts: false,
  },
);

const emit = defineEmits<{
  open: [];
  sync: [];
  selectTab: [tab: QuickMailTab];
  markRead: [msg: MailMessageRow];
  toggleFlag: [msg: MailMessageRow];
  archive: [msg: MailMessageRow];
  trash: [msg: MailMessageRow];
  markAllRead: [];
}>();

const { t } = useI18n();
const router = useRouter();

const menuOpen = ref(false);
const feedExpanded = ref(false);
const now = ref(new Date());

const buttonAriaLabel = computed(() => {
  if (props.inboxUnread <= 0) return t('quickMail.ariaLabel');
  if (props.actionNeeded > 0) {
    return `${t('quickMail.ariaLabel')} · ${t('quickMail.unreadBadge', { n: props.inboxUnread })} · ${t('quickMail.actionBadge', { n: props.actionNeeded })}`;
  }
  return `${t('quickMail.ariaLabel')} · ${t('quickMail.unreadBadge', { n: props.inboxUnread })}`;
});

const tabs = computed<Array<{ key: QuickMailTab; label: string; count: number }>>(() => [
  { key: 'unread', label: t('quickMail.tab.unread'), count: props.inboxUnread },
  { key: 'action', label: t('quickMail.tab.action'), count: props.actionNeeded },
  { key: 'flagged', label: t('quickMail.tab.flagged'), count: props.flaggedCount },
]);

const partitioned = computed(() => partitionUnreadMail(props.items));
const showPartitioned = computed(
  () => props.activeTab === 'unread' && partitioned.value.priority.length > 0 && partitioned.value.other.length > 0,
);
const visibleFeedItems = computed(() =>
  feedExpanded.value ? partitioned.value.other : partitioned.value.other.slice(0, DEFAULT_FEED_PREVIEW),
);

const emptyLabel = computed(() => {
  if (props.activeTab === 'unread') return t('quickMail.emptyUnread');
  if (props.activeTab === 'action') return t('quickMail.emptyAction');
  return t('quickMail.emptyFlagged');
});

const accountNameMap = computed(() => {
  const m = new Map<string, string>();
  for (const a of props.accounts) {
    m.set(a.id, a.name || a.email);
  }
  return m;
});

function accountLabel(accountId: string): string {
  if (props.accounts.length <= 1) return '';
  return accountNameMap.value.get(accountId) ?? '';
}

function priorityTagOf(msg: MailMessageRow): MailPriorityTag | null {
  return mailPriorityTag(msg);
}

function onBeforeShow() {
  now.value = new Date();
  emit('open');
}

function onOpenMessage(msg: MailMessageRow) {
  if (!msg.seen) {
    emit('markRead', msg);
  }
  menuOpen.value = false;
  void router.push({ path: '/mail', query: { message: msg.id } });
}

function onCompose() {
  menuOpen.value = false;
  void router.push({ path: '/mail', query: { compose: '1' } });
}

function onOpenMailbox() {
  menuOpen.value = false;
  void router.push('/mail');
}
</script>
