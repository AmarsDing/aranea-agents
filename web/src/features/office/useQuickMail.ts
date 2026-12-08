import { computed, onBeforeUnmount, onMounted, ref, watch, type Ref } from 'vue';
import {
  getMailboxSummary,
  listMailAccounts,
  listMailMessages,
  markAllMailRead,
  markMailMessages,
  syncMailAccount,
} from './api';
import { quickMailBadgeTone, unhealthyMailAccounts, type QuickMailTab } from './quickMailModel';
import type { MailAccountRow, MailboxSummaryRow, MailMessageRow } from './types';

// 侧栏邮件速览轮询节奏（与通知中心一致：30s 轻量汇总轮询 + 聚焦/切回/打开面板即刷；
// MailPage 内的任何操作也会经 setQuickMailSummary 实时同步角标）。
const POLL_INTERVAL_MS = 30_000;
const QUICK_PAGE_SIZE = 20;

// 模块级共享摘要：MailPage 读写后直接同步到侧栏角标，零额外延迟。
const sharedSummary = ref<MailboxSummaryRow | null>(null);
const sharedAccounts = ref<MailAccountRow[]>([]);

export function setQuickMailSummary(next: MailboxSummaryRow | null): void {
  sharedSummary.value = next ? { ...next } : null;
}

function isForbiddenError(err: unknown): boolean {
  const status = (err as { response?: { status?: number } } | null)?.response?.status;
  return status === 403;
}

export function useQuickMail(options?: { enabled?: Ref<boolean> }) {
  const enabled = options?.enabled ?? ref(true);
  const activeTab = ref<QuickMailTab>('unread');
  const items = ref<MailMessageRow[]>([]);
  const loading = ref(false);
  const syncing = ref(false);
  const forbidden = ref(false);
  const loadedAccounts = ref(false);

  let timer: ReturnType<typeof setInterval> | null = null;
  let summaryInflight: Promise<void> | null = null;
  let summarySeq = 0;
  let listSeq = 0;
  let mutationEpoch = 0;

  const inboxUnread = computed(() => sharedSummary.value?.inbox_unread ?? 0);
  const actionNeeded = computed(() => sharedSummary.value?.action_needed ?? 0);
  const flaggedCount = computed(() => sharedSummary.value?.flagged ?? 0);
  const hasAccounts = computed(() => sharedAccounts.value.length > 0);
  const unhealthyAccounts = computed(() => unhealthyMailAccounts(sharedAccounts.value));
  const badgeTone = computed(() =>
    quickMailBadgeTone(sharedSummary.value, activeTab.value === 'unread' ? items.value : []),
  );

  async function refreshSummary(force = false): Promise<void> {
    if (!enabled.value || forbidden.value) return;
    if (!force && summaryInflight) return summaryInflight;
    const epoch = mutationEpoch;
    const seq = ++summarySeq;
    const req = (async () => {
      try {
        const [sum, accs] = await Promise.all([
          getMailboxSummary(),
          loadedAccounts.value && !force ? Promise.resolve(sharedAccounts.value) : listMailAccounts(),
        ]);
        if (epoch !== mutationEpoch) return;
        sharedSummary.value = sum;
        sharedAccounts.value = accs;
        loadedAccounts.value = true;
      } catch (err) {
        if (isForbiddenError(err)) {
          forbidden.value = true;
        }
      } finally {
        if (summarySeq === seq) {
          summaryInflight = null;
        }
      }
    })();
    summaryInflight = req;
    return req;
  }

  async function loadList(tab = activeTab.value): Promise<void> {
    if (!enabled.value || forbidden.value) return;
    const epoch = mutationEpoch;
    const seq = ++listSeq;
    loading.value = true;
    try {
      const res = await listMailMessages({
        view: tab,
        page: 1,
        pageSize: QUICK_PAGE_SIZE,
      });
      if (epoch !== mutationEpoch || seq !== listSeq) return;
      items.value = res.items;
    } catch (err) {
      if (isForbiddenError(err)) {
        forbidden.value = true;
      }
    } finally {
      if (seq === listSeq) {
        loading.value = false;
      }
    }
  }

  async function refreshPanel(force = true): Promise<void> {
    await Promise.all([refreshSummary(force), loadList(activeTab.value)]);
  }

  async function setTab(tab: QuickMailTab): Promise<void> {
    activeTab.value = tab;
    await loadList(tab);
  }

  function snapshot() {
    return {
      items: items.value.map((m) => ({ ...m })),
      summary: sharedSummary.value ? { ...sharedSummary.value } : null,
    };
  }

  function restore(snap: ReturnType<typeof snapshot>) {
    items.value = snap.items;
    sharedSummary.value = snap.summary;
  }

  async function markRead(msg: MailMessageRow): Promise<void> {
    if (msg.seen) return;
    mutationEpoch += 1;
    const snap = snapshot();

    if (activeTab.value === 'unread') {
      items.value = items.value.filter((m) => m.id !== msg.id);
    } else {
      items.value = items.value.map((m) => (m.id === msg.id ? { ...m, seen: true } : m));
    }
    if (sharedSummary.value) {
      sharedSummary.value = {
        ...sharedSummary.value,
        inbox_unread: Math.max(0, sharedSummary.value.inbox_unread - 1),
      };
    }

    try {
      await markMailMessages([msg.id], { seen: true });
      await refreshPanel(true);
    } catch (err) {
      restore(snap);
      throw err;
    }
  }

  async function toggleFlag(msg: MailMessageRow): Promise<void> {
    mutationEpoch += 1;
    const snap = snapshot();
    const nextFlagged = !msg.flagged;

    if (activeTab.value === 'flagged' && !nextFlagged) {
      items.value = items.value.filter((m) => m.id !== msg.id);
    } else {
      items.value = items.value.map((m) => (m.id === msg.id ? { ...m, flagged: nextFlagged } : m));
    }
    if (sharedSummary.value) {
      sharedSummary.value = {
        ...sharedSummary.value,
        flagged: Math.max(0, sharedSummary.value.flagged + (nextFlagged ? 1 : -1)),
      };
    }

    try {
      await markMailMessages([msg.id], { flagged: nextFlagged });
      await refreshPanel(true);
    } catch (err) {
      restore(snap);
      throw err;
    }
  }

  async function archive(msg: MailMessageRow): Promise<void> {
    mutationEpoch += 1;
    const snap = snapshot();

    items.value = items.value.filter((m) => m.id !== msg.id);
    if (sharedSummary.value) {
      sharedSummary.value = {
        ...sharedSummary.value,
        inbox_unread: msg.seen ? sharedSummary.value.inbox_unread : Math.max(0, sharedSummary.value.inbox_unread - 1),
        action_needed:
          msg.quadrant && ['Q1', 'Q2', 'Q3'].includes(msg.quadrant.toUpperCase())
            ? Math.max(0, sharedSummary.value.action_needed - 1)
            : sharedSummary.value.action_needed,
      };
    }

    try {
      await markMailMessages([msg.id], { archived: true });
      await refreshPanel(true);
    } catch (err) {
      restore(snap);
      throw err;
    }
  }

  async function trash(msg: MailMessageRow): Promise<void> {
    mutationEpoch += 1;
    const snap = snapshot();

    items.value = items.value.filter((m) => m.id !== msg.id);
    if (sharedSummary.value) {
      sharedSummary.value = {
        ...sharedSummary.value,
        inbox_unread: msg.seen ? sharedSummary.value.inbox_unread : Math.max(0, sharedSummary.value.inbox_unread - 1),
        flagged: msg.flagged ? Math.max(0, sharedSummary.value.flagged - 1) : sharedSummary.value.flagged,
        action_needed:
          msg.quadrant && ['Q1', 'Q2', 'Q3'].includes(msg.quadrant.toUpperCase())
            ? Math.max(0, sharedSummary.value.action_needed - 1)
            : sharedSummary.value.action_needed,
      };
    }

    try {
      await markMailMessages([msg.id], { trashed: true });
      await refreshPanel(true);
    } catch (err) {
      restore(snap);
      throw err;
    }
  }

  async function markAllUnreadRead(): Promise<void> {
    if (inboxUnread.value === 0) return;
    mutationEpoch += 1;
    const snap = snapshot();

    if (activeTab.value === 'unread') {
      items.value = [];
    } else {
      items.value = items.value.map((m) => ({ ...m, seen: true }));
    }
    if (sharedSummary.value) {
      sharedSummary.value = { ...sharedSummary.value, inbox_unread: 0 };
    }

    try {
      await markAllMailRead('unread');
      await refreshPanel(true);
    } catch (err) {
      restore(snap);
      throw err;
    }
  }

  async function syncNow(): Promise<{ imported: number }> {
    if (!enabled.value || forbidden.value) return { imported: 0 };
    syncing.value = true;
    try {
      const accs = sharedAccounts.value.length > 0 ? sharedAccounts.value : await listMailAccounts();
      sharedAccounts.value = accs;
      loadedAccounts.value = true;
      let imported = 0;
      if (accs.length > 0) {
        const results = await Promise.allSettled(accs.map((a) => syncMailAccount(a.id)));
        for (const r of results) {
          if (r.status === 'fulfilled') imported += r.value.imported;
        }
      }
      await refreshPanel(true);
      return { imported };
    } finally {
      syncing.value = false;
    }
  }

  function onFocus() {
    void refreshSummary();
  }

  function onVisibility() {
    if (!document.hidden) void refreshSummary();
  }

  watch(enabled, (ok) => {
    if (ok && !forbidden.value) void refreshSummary();
  });

  onMounted(() => {
    if (enabled.value) void refreshSummary();
    timer = setInterval(() => {
      if (!document.hidden && enabled.value) void refreshSummary();
    }, POLL_INTERVAL_MS);
    window.addEventListener('focus', onFocus);
    document.addEventListener('visibilitychange', onVisibility);
  });

  onBeforeUnmount(() => {
    if (timer) clearInterval(timer);
    window.removeEventListener('focus', onFocus);
    document.removeEventListener('visibilitychange', onVisibility);
  });

  return {
    summary: sharedSummary,
    accounts: sharedAccounts,
    activeTab,
    items,
    loading,
    syncing,
    forbidden,
    loadedAccounts,
    hasAccounts,
    unhealthyAccounts,
    inboxUnread,
    actionNeeded,
    flaggedCount,
    badgeTone,
    refreshSummary,
    refreshPanel,
    setTab,
    markRead,
    toggleFlag,
    archive,
    trash,
    markAllUnreadRead,
    syncNow,
  };
}
