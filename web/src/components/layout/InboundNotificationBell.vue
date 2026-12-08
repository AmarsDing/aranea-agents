<template>
  <q-btn round flat class="app-header-icon-btn" icon="notifications_none" size="md" :aria-label="buttonAriaLabel">
    <q-tooltip>{{ buttonAriaLabel }}</q-tooltip>
    <q-badge v-if="totalUnread > 0" color="negative" floating rounded>
      {{ totalUnread > 99 ? '99+' : totalUnread }}
    </q-badge>
    <q-menu
      v-model="menuOpen"
      anchor="bottom right"
      self="bottom left"
      :offset="[10, 0]"
      class="inbound-notification-menu"
      @before-show="emit('refreshOffice')"
    >
      <div class="ntf-panel" role="region" :aria-label="t('notifyBell.title')">
        <header class="ntf-panel__head">
          <div class="ntf-panel__title-wrap">
            <h2 class="ntf-panel__title">{{ t('notifyBell.title') }}</h2>
            <span v-if="totalUnread > 0" class="ntf-panel__unread-pill">
              {{ t('notifyBell.unreadBadge', { n: totalUnread > 99 ? '99+' : totalUnread }) }}
            </span>
            <span v-else class="ntf-panel__all-read">{{ t('notifyBell.allRead') }}</span>
          </div>
          <div class="ntf-panel__actions">
            <q-btn
              flat
              dense
              round
              size="sm"
              icon="refresh"
              :loading="officeLoading"
              :aria-label="t('notifyBell.refresh')"
              @click="emit('refreshOffice')"
            >
              <q-tooltip>{{ t('notifyBell.refresh') }}</q-tooltip>
            </q-btn>
            <q-btn
              v-if="totalUnread > 0"
              flat
              dense
              size="sm"
              no-caps
              icon="done_all"
              :label="t('notifyBell.markAllRead')"
              @click="onMarkAllRead"
            />
          </div>
        </header>

        <div
          v-if="combinedEntries.length > 0"
          class="ntf-panel__filters"
          role="tablist"
          :aria-label="t('notifyBell.title')"
        >
          <button
            type="button"
            role="tab"
            class="ntf-filter-chip"
            :class="{ 'ntf-filter-chip--active': activeFilter === 'all' }"
            :aria-selected="activeFilter === 'all'"
            @click="activeFilter = 'all'"
          >
            <span>{{ t('notifyBell.filter.all') }}</span>
            <span class="ntf-filter-chip__num">{{ combinedEntries.length }}</span>
          </button>
          <button
            type="button"
            role="tab"
            class="ntf-filter-chip"
            :class="{ 'ntf-filter-chip--active': activeFilter === 'unread' }"
            :aria-selected="activeFilter === 'unread'"
            @click="activeFilter = 'unread'"
          >
            <span>{{ t('notifyBell.filter.unread') }}</span>
            <span class="ntf-filter-chip__num">{{ totalUnread }}</span>
          </button>
          <button
            v-for="cat in visibleCategories"
            :key="cat.key"
            type="button"
            role="tab"
            class="ntf-filter-chip"
            :class="{ 'ntf-filter-chip--active': activeFilter === cat.key }"
            :aria-selected="activeFilter === cat.key"
            @click="activeFilter = cat.key"
          >
            <span>{{ cat.label }}</span>
            <span class="ntf-filter-chip__num">{{ cat.count }}</span>
          </button>
        </div>

        <div class="ntf-panel__body">
          <div v-if="filteredEntries.length === 0" class="ntf-panel__empty">
            <q-icon name="notifications_none" size="24px" aria-hidden="true" />
            <span>{{ emptyLabel }}</span>
            <q-btn
              v-if="combinedEntries.length > 0 && activeFilter !== 'all'"
              flat
              dense
              size="sm"
              no-caps
              :label="t('notifyBell.showAll')"
              @click="activeFilter = 'all'"
            />
          </div>

          <article
            v-for="entry in filteredEntries"
            :key="entry.key"
            class="ntf-card"
            :class="{ 'ntf-card--unread': !entry.read }"
            @click="onCardClick(entry)"
          >
            <div class="ntf-card__head">
              <div class="ntf-card__head-left">
                <span v-if="!entry.read" class="ntf-card__unread-dot" :title="t('notifyBell.unreadTag')" />
                <span class="ntf-kind-pill" :class="`ntf-kind-pill--${entry.kind}`">
                  <q-icon :name="entry.icon" size="12px" aria-hidden="true" />
                  <span>{{ entry.kindLabel }}</span>
                </span>
                <span class="ntf-card__title" :title="entry.title">{{ entry.title }}</span>
              </div>
              <div class="ntf-card__head-right">
                <span class="ntf-card__ts">{{ entry.timeLabel }}</span>
                <q-btn
                  v-if="!entry.read"
                  flat
                  dense
                  round
                  size="xs"
                  icon="done"
                  :aria-label="t('notifyBell.markRead')"
                  @click.stop="onMarkSingleRead(entry)"
                >
                  <q-tooltip>{{ t('notifyBell.markRead') }}</q-tooltip>
                </q-btn>
              </div>
            </div>

            <p v-if="entry.body" class="ntf-card__body">{{ entry.body }}</p>

            <footer v-if="entry.canOpen" class="ntf-card__foot">
              <span />
              <button type="button" class="ntf-card__link-btn" @click.stop="onOpenEntry(entry)">
                <span>{{ t('notifyBell.openDetail') }}</span>
                <q-icon name="arrow_forward" size="12px" aria-hidden="true" />
              </button>
            </footer>
          </article>
        </div>
      </div>
    </q-menu>
  </q-btn>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import { useRouter } from 'vue-router';
import type { InboundNotification } from '../../stores/inboundNotifications';
import type { OfficeNotificationRow } from '../../features/office/types';
import { normalizeNotificationKind } from '../../features/office/notificationModel';

type UnifiedKind = 'channel' | 'schedule_reminder' | 'approval_todo' | 'system';
type FilterKey = 'all' | 'unread' | UnifiedKind;

type UnifiedEntry = {
  key: string;
  source: 'inbound' | 'office';
  id: string;
  kind: UnifiedKind;
  kindLabel: string;
  icon: string;
  title: string;
  body: string;
  read: boolean;
  ts: number;
  timeLabel: string;
  canOpen: boolean;
  inbound?: InboundNotification;
  office?: OfficeNotificationRow;
};

const props = withDefaults(
  defineProps<{
    items: InboundNotification[];
    unreadCount: number;
    officeItems?: OfficeNotificationRow[];
    officeLoading?: boolean;
  }>(),
  {
    officeItems: () => [],
    officeLoading: false,
  },
);

const emit = defineEmits<{
  openSession: [sessionId: string, agentId: string];
  markRead: [id: string];
  markAllRead: [];
  markOfficeRead: [id: string];
  markAllOfficeRead: [];
  refreshOffice: [];
}>();

const { t } = useI18n();
const router = useRouter();

const menuOpen = ref(false);
const activeFilter = ref<FilterKey>('all');

// 邮件摘要已升级为侧栏独立实时「邮件速览」入口，铃铛专注渠道消息 + 日程提醒 + 审批待办 + 系统通知。
const nonMailOfficeItems = computed(() =>
  props.officeItems.filter((item) => normalizeNotificationKind(item.kind) !== 'mail_digest'),
);

const officeUnreadCount = computed(() => nonMailOfficeItems.value.filter((it) => !it.read).length);
const totalUnread = computed(() => props.unreadCount + officeUnreadCount.value);

const buttonAriaLabel = computed(() =>
  totalUnread.value > 0
    ? `${t('notifyBell.ariaLabel')} · ${t('notifyBell.unreadBadge', { n: totalUnread.value })}`
    : t('notifyBell.ariaLabel'),
);

function formatTsMs(ms: number): string {
  const d = new Date(ms);
  if (Number.isNaN(d.getTime())) return '';
  return d.toLocaleString([], { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' });
}

function officeKindIcon(kind: Exclude<UnifiedKind, 'channel'>): string {
  if (kind === 'schedule_reminder') return 'event';
  if (kind === 'approval_todo') return 'fact_check';
  return 'notifications';
}

const combinedEntries = computed<UnifiedEntry[]>(() => {
  const list: UnifiedEntry[] = [];
  for (const item of props.items) {
    list.push({
      key: `in:${item.id}`,
      source: 'inbound',
      id: item.id,
      kind: 'channel',
      kindLabel: t('notifyBell.kind.channel'),
      icon: 'forum',
      title: item.title,
      body: item.preview,
      read: item.read,
      ts: item.ts,
      timeLabel: formatTsMs(item.ts),
      canOpen: Boolean(item.sessionId),
      inbound: item,
    });
  }
  for (const item of nonMailOfficeItems.value) {
    const kind = normalizeNotificationKind(item.kind) as Exclude<UnifiedKind, 'channel'>;
    const ms = Date.parse(item.created_at) || 0;
    list.push({
      key: `of:${item.id}`,
      source: 'office',
      id: item.id,
      kind,
      kindLabel: t(`notifyBell.kind.${kind}`),
      icon: officeKindIcon(kind),
      title: item.title,
      body: item.body,
      read: item.read,
      ts: ms,
      timeLabel: ms > 0 ? formatTsMs(ms) : '',
      canOpen: Boolean(item.link),
      office: item,
    });
  }
  list.sort((a, b) => b.ts - a.ts);
  return list;
});

const CATEGORY_ORDER: UnifiedKind[] = ['channel', 'schedule_reminder', 'approval_todo', 'system'];

const visibleCategories = computed(() => {
  const counts: Record<UnifiedKind, number> = {
    channel: 0,
    schedule_reminder: 0,
    approval_todo: 0,
    system: 0,
  };
  for (const e of combinedEntries.value) counts[e.kind] += 1;
  return CATEGORY_ORDER.filter((k) => counts[k] > 0).map((key) => ({
    key,
    label: t(`notifyBell.kind.${key}`),
    count: counts[key],
  }));
});

const filteredEntries = computed(() => {
  if (activeFilter.value === 'all') return combinedEntries.value;
  if (activeFilter.value === 'unread') return combinedEntries.value.filter((e) => !e.read);
  return combinedEntries.value.filter((e) => e.kind === activeFilter.value);
});

const emptyLabel = computed(() => {
  if (combinedEntries.value.length === 0) return t('notifyBell.empty');
  if (activeFilter.value === 'unread') return t('notifyBell.emptyUnread');
  return t('notifyBell.emptyCategory');
});

function onMarkSingleRead(entry: UnifiedEntry) {
  if (entry.read) return;
  if (entry.source === 'inbound') emit('markRead', entry.id);
  else emit('markOfficeRead', entry.id);
}

function onCardClick(entry: UnifiedEntry) {
  if (!entry.read) onMarkSingleRead(entry);
}

function onOpenEntry(entry: UnifiedEntry) {
  if (!entry.read) onMarkSingleRead(entry);
  menuOpen.value = false;
  if (entry.source === 'inbound' && entry.inbound) {
    emit('openSession', entry.inbound.sessionId, entry.inbound.agentId);
    return;
  }
  const target = entry.office?.link?.trim() ?? '';
  if (!target) return;
  if (/^https?:\/\//i.test(target)) {
    window.open(target, '_blank', 'noopener,noreferrer');
  } else {
    void router.push(target);
  }
}

function onMarkAllRead() {
  if (props.unreadCount > 0) emit('markAllRead');
  if (officeUnreadCount.value > 0) emit('markAllOfficeRead');
}
</script>
