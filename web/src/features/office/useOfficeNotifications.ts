import { onBeforeUnmount, onMounted, ref } from 'vue';
import { dismissNotification, listNotifications, markAllNotificationsRead } from './api';
import type { OfficeNotificationRow } from './types';

// 通知中心轮询节奏（F1：无用户级 WS 推送原语，30s 轮询 + 窗口聚焦/标签页切回/打开面板即刷；
// WS 化留待后续拍板）。
const POLL_INTERVAL_MS = 30_000;

/** useOfficeNotifications 侧栏通知中心数据源（MainLayout 单例承载）。 */
export function useOfficeNotifications() {
  const items = ref<OfficeNotificationRow[]>([]);
  const unreadCount = ref(0);
  const loading = ref(false);
  let timer: ReturnType<typeof setInterval> | null = null;
  let inflight: Promise<void> | null = null;
  let refreshSeq = 0;
  // 写操作代数：避免旧的轮询响应在 dismiss / markAll 之后返回并把未读角标覆盖回旧值。
  let mutationEpoch = 0;

  async function refresh(force = false): Promise<void> {
    if (!force && inflight) return inflight;
    const epoch = mutationEpoch;
    const seq = ++refreshSeq;
    loading.value = true;
    const req = (async () => {
      try {
        const res = await listNotifications({ page: 1, pageSize: 20 });
        if (epoch !== mutationEpoch) return;
        items.value = res.items;
        unreadCount.value = res.unread_count;
      } catch {
        // 轮询失败静默（下轮自愈）；手动写操作路径的错误由调用方提示。
      } finally {
        if (refreshSeq === seq) {
          inflight = null;
          loading.value = false;
        }
      }
    })();
    inflight = req;
    return req;
  }

  async function dismiss(id: string): Promise<void> {
    const target = items.value.find((it) => it.id === id);
    // 已读条目不重复请求，避免无效网络调用与角标误减。
    if (target?.read) return;

    mutationEpoch += 1;
    const prevRead = target ? target.read : false;
    const prevUnread = unreadCount.value;
    if (target) target.read = true;
    unreadCount.value = Math.max(0, unreadCount.value - 1);

    try {
      await dismissNotification(id);
      await refresh(true);
    } catch (err) {
      if (target) target.read = prevRead;
      unreadCount.value = prevUnread;
      throw err;
    }
  }

  async function markAll(): Promise<void> {
    if (unreadCount.value === 0 && items.value.every((it) => it.read)) return;

    mutationEpoch += 1;
    const prevReadMap = new Map(items.value.map((it) => [it.id, it.read]));
    const prevUnread = unreadCount.value;
    for (const it of items.value) it.read = true;
    unreadCount.value = 0;

    try {
      await markAllNotificationsRead();
      await refresh(true);
    } catch (err) {
      for (const it of items.value) {
        const prev = prevReadMap.get(it.id);
        if (prev !== undefined) it.read = prev;
      }
      unreadCount.value = prevUnread;
      throw err;
    }
  }

  function onFocus() {
    void refresh();
  }

  function onVisibility() {
    if (!document.hidden) void refresh();
  }

  onMounted(() => {
    void refresh();
    timer = setInterval(() => {
      if (!document.hidden) void refresh();
    }, POLL_INTERVAL_MS);
    window.addEventListener('focus', onFocus);
    document.addEventListener('visibilitychange', onVisibility);
  });

  onBeforeUnmount(() => {
    if (timer) clearInterval(timer);
    window.removeEventListener('focus', onFocus);
    document.removeEventListener('visibilitychange', onVisibility);
  });

  return { items, unreadCount, loading, refresh, dismiss, markAll };
}
