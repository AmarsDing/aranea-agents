<template>
  <q-btn round flat class="app-header-icon-btn" icon="mail_outline" size="md" :aria-label="buttonAriaLabel">
    <q-tooltip>{{ buttonAriaLabel }}</q-tooltip>
    <q-badge v-if="unreadCount > 0" color="negative" floating rounded>
      {{ unreadCount > 99 ? '99+' : unreadCount }}
    </q-badge>
    <q-menu
      v-model="menuOpen"
      anchor="bottom right"
      self="bottom left"
      :offset="[10, 0]"
      class="office-notification-menu"
      @before-show="onBeforeShow"
    >
      <div class="ntf-panel" role="region" :aria-label="t('notifyBell.title')">
        <header class="ntf-panel__head">
          <div class="ntf-panel__title-wrap">
            <h2 class="ntf-panel__title">{{ t('notifyBell.title') }}</h2>
            <span v-if="unreadCount > 0" class="ntf-panel__unread-pill">
              {{ t('notifyBell.unreadBadge', { n: unreadCount > 99 ? '99+' : unreadCount }) }}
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
              :loading="loading"
              :aria-label="t('notifyBell.refresh')"
              @click="emit('refresh')"
            >
              <q-tooltip>{{ t('notifyBell.refresh') }}</q-tooltip>
            </q-btn>
            <q-btn
              v-if="unreadCount > 0"
              flat
              dense
              size="sm"
              no-caps
              icon="done_all"
              :label="t('notifyBell.markAllRead')"
              @click="emit('markAllRead')"
            />
          </div>
        </header>

        <div v-if="items.length > 0" class="ntf-panel__filters" role="tablist" :aria-label="t('notifyBell.title')">
          <button
            type="button"
            role="tab"
            class="ntf-filter-chip"
            :class="{ 'ntf-filter-chip--active': activeFilter === 'all' }"
            :aria-selected="activeFilter === 'all'"
            @click="activeFilter = 'all'"
          >
            <span>{{ t('notifyBell.filter.all') }}</span>
            <span class="ntf-filter-chip__num">{{ items.length }}</span>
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
            <span class="ntf-filter-chip__num">{{ unreadCount }}</span>
          </button>
          <button
            v-for="cat in visibleCategories"
            :key="cat.kind"
            type="button"
            role="tab"
            class="ntf-filter-chip"
            :class="{ 'ntf-filter-chip--active': activeFilter === cat.kind }"
            :aria-selected="activeFilter === cat.kind"
            @click="activeFilter = cat.kind"
          >
            <span>{{ t(`notifyBell.kind.${cat.kind}`) }}</span>
            <span class="ntf-filter-chip__num">{{ cat.count }}</span>
          </button>
        </div>

        <div class="ntf-panel__body">
          <div v-if="filteredEntries.length === 0" class="ntf-panel__empty">
            <q-icon name="notifications_none" size="24px" aria-hidden="true" />
            <span>{{ emptyLabel }}</span>
            <q-btn
              v-if="items.length > 0 && activeFilter !== 'all'"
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
            :key="entry.item.id"
            class="ntf-card"
            :class="{ 'ntf-card--unread': !entry.item.read }"
            @click="onCardClick(entry.item)"
          >
            <div class="ntf-card__head">
              <div class="ntf-card__head-left">
                <span v-if="!entry.item.read" class="ntf-card__unread-dot" :title="t('notifyBell.unreadTag')" />
                <span class="ntf-kind-pill" :class="`ntf-kind-pill--${entry.kind}`">
                  <q-icon :name="kindIcon(entry.kind)" size="12px" aria-hidden="true" />
                  <span>{{ t(`notifyBell.kind.${entry.kind}`) }}</span>
                </span>
                <span class="ntf-card__title" :title="entry.item.title">{{ entry.displayTitle }}</span>
                <span v-if="entry.digest && entry.digest.totalCount > 0" class="ntf-card__count">
                  {{ t('notifyBell.mailCount', { n: entry.digest.totalCount }) }}
                </span>
              </div>
              <div class="ntf-card__head-right">
                <span class="ntf-card__ts">{{ formatTs(entry.item.created_at) }}</span>
                <q-btn
                  v-if="!entry.item.read"
                  flat
                  dense
                  round
                  size="xs"
                  icon="done"
                  :aria-label="t('notifyBell.markRead')"
                  @click.stop="onMarkRead(entry.item)"
                >
                  <q-tooltip>{{ t('notifyBell.markRead') }}</q-tooltip>
                </q-btn>
              </div>
            </div>

            <template v-if="entry.digest && entry.digest.entries.length > 0">
              <div v-if="entry.digest.window" class="ntf-card__window">
                <q-icon name="schedule" size="12px" aria-hidden="true" />
                <span>{{ entry.digest.window }}</span>
              </div>

              <div class="ntf-mail-list">
                <button
                  v-for="(mail, idx) in visibleMailEntries(entry.item.id, entry.digest.entries)"
                  :key="`${entry.item.id}-${idx}`"
                  type="button"
                  class="ntf-mail-card"
                  @click.stop="onOpenLink(entry.item)"
                >
                  <div class="ntf-mail-card__meta">
                    <span class="ntf-mail-tag" :class="`ntf-mail-tag--${mail.category}`">
                      {{ t(`notifyBell.mailCategory.${mail.category}`) }}
                    </span>
                    <span v-if="mail.senderName" class="ntf-mail-card__sender" :title="mail.senderRaw">
                      {{ mail.senderName }}
                    </span>
                    <span v-if="mail.senderEmail" class="ntf-mail-card__addr" :title="mail.senderRaw">
                      {{ mail.senderEmail }}
                    </span>
                  </div>
                  <div class="ntf-mail-card__subject" :title="mail.subject">{{ mail.subject }}</div>
                </button>
              </div>

              <p v-if="entry.digest.fallbackBody" class="ntf-card__body">{{ entry.digest.fallbackBody }}</p>

              <footer class="ntf-card__foot">
                <div class="ntf-card__foot-left">
                  <button
                    v-if="entry.digest.entries.length > DEFAULT_VISIBLE_MAILS"
                    type="button"
                    class="ntf-card__toggle-btn"
                    @click.stop="onToggleExpand(entry.item)"
                  >
                    <q-icon
                      :name="isExpanded(entry.item.id) ? 'expand_less' : 'expand_more'"
                      size="14px"
                      aria-hidden="true"
                    />
                    <span>
                      {{
                        isExpanded(entry.item.id)
                          ? t('notifyBell.collapseEmails')
                          : t('notifyBell.expandEmails', { n: entry.digest.entries.length })
                      }}
                    </span>
                  </button>
                  <span v-if="entry.digest.overflowCount > 0" class="ntf-card__more-hint">
                    {{ t('notifyBell.moreHidden', { n: entry.digest.overflowCount }) }}
                  </span>
                </div>
                <button
                  v-if="entry.item.link"
                  type="button"
                  class="ntf-card__link-btn"
                  @click.stop="onOpenLink(entry.item)"
                >
                  <span>{{ t('notifyBell.openMail') }}</span>
                  <q-icon name="arrow_forward" size="12px" aria-hidden="true" />
                </button>
              </footer>
            </template>

            <template v-else>
              <p v-if="entry.item.body" class="ntf-card__body">{{ entry.item.body }}</p>
              <footer v-if="entry.item.link" class="ntf-card__foot">
                <span />
                <button type="button" class="ntf-card__link-btn" @click.stop="onOpenLink(entry.item)">
                  <span>{{
                    entry.kind === 'mail_digest' ? t('notifyBell.openMail') : t('notifyBell.openDetail')
                  }}</span>
                  <q-icon name="arrow_forward" size="12px" aria-hidden="true" />
                </button>
              </footer>
            </template>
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
import type { OfficeNotificationRow } from '../../features/office/types';
import {
  countNotificationKinds,
  normalizeNotificationKind,
  parseMailDigestBody,
  stripMailDigestPrefix,
  type NotificationCategory,
  type ParsedMailDigest,
  type ParsedMailDigestEntry,
} from '../../features/office/notificationModel';

type FilterTab = 'all' | 'unread' | NotificationCategory;

const DEFAULT_VISIBLE_MAILS = 3;
const CATEGORY_ORDER: NotificationCategory[] = ['mail_digest', 'schedule_reminder', 'approval_todo', 'system'];

const props = withDefaults(
  defineProps<{
    items: OfficeNotificationRow[];
    unreadCount: number;
    loading?: boolean;
  }>(),
  { loading: false },
);

const emit = defineEmits<{
  markRead: [id: string];
  markAllRead: [];
  refresh: [];
}>();

const { t } = useI18n();
const router = useRouter();

const menuOpen = ref(false);
const activeFilter = ref<FilterTab>('all');
const expandedIds = ref<Set<string>>(new Set());

const buttonAriaLabel = computed(() =>
  props.unreadCount > 0
    ? `${t('notifyBell.ariaLabel')} · ${t('notifyBell.unreadBadge', { n: props.unreadCount })}`
    : t('notifyBell.ariaLabel'),
);

const kindCounts = computed(() => countNotificationKinds(props.items));

const visibleCategories = computed(() =>
  CATEGORY_ORDER.filter((kind) => kindCounts.value[kind] > 0).map((kind) => ({
    kind,
    count: kindCounts.value[kind],
  })),
);

type RenderEntry = {
  item: OfficeNotificationRow;
  kind: NotificationCategory;
  displayTitle: string;
  digest: ParsedMailDigest | null;
};

const normalizedEntries = computed<RenderEntry[]>(() =>
  props.items.map((item) => {
    const kind = normalizeNotificationKind(item.kind);
    const isMailDigest = kind === 'mail_digest';
    return {
      item,
      kind,
      displayTitle: isMailDigest ? stripMailDigestPrefix(item.title) : item.title,
      digest: isMailDigest ? parseMailDigestBody(item.body) : null,
    };
  }),
);

const filteredEntries = computed(() => {
  if (activeFilter.value === 'all') return normalizedEntries.value;
  if (activeFilter.value === 'unread') return normalizedEntries.value.filter((e) => !e.item.read);
  return normalizedEntries.value.filter((e) => e.kind === activeFilter.value);
});

const emptyLabel = computed(() => {
  if (props.items.length === 0) return t('notifyBell.empty');
  if (activeFilter.value === 'unread') return t('notifyBell.emptyUnread');
  return t('notifyBell.emptyCategory');
});

function kindIcon(kind: NotificationCategory): string {
  switch (kind) {
    case 'mail_digest':
      return 'mail';
    case 'schedule_reminder':
      return 'event';
    case 'approval_todo':
      return 'fact_check';
    default:
      return 'notifications';
  }
}

function formatTs(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  return d.toLocaleString([], { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' });
}

function isExpanded(id: string): boolean {
  return expandedIds.value.has(id);
}

function visibleMailEntries(id: string, entries: ParsedMailDigestEntry[]): ParsedMailDigestEntry[] {
  return isExpanded(id) ? entries : entries.slice(0, DEFAULT_VISIBLE_MAILS);
}

function onBeforeShow() {
  emit('refresh');
}

function onMarkRead(item: OfficeNotificationRow) {
  if (!item.read) {
    emit('markRead', item.id);
  }
}

function onCardClick(item: OfficeNotificationRow) {
  if (!item.read) {
    emit('markRead', item.id);
  }
}

function onToggleExpand(item: OfficeNotificationRow) {
  const next = new Set(expandedIds.value);
  if (next.has(item.id)) next.delete(item.id);
  else next.add(item.id);
  expandedIds.value = next;
  if (!item.read) {
    emit('markRead', item.id);
  }
}

function onOpenLink(item: OfficeNotificationRow) {
  if (!item.read) {
    emit('markRead', item.id);
  }
  menuOpen.value = false;
  const target = item.link.trim();
  if (!target) return;
  if (/^https?:\/\//i.test(target)) {
    window.open(target, '_blank', 'noopener,noreferrer');
  } else {
    void router.push(target);
  }
}
</script>
