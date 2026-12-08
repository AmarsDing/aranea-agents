import { onMounted, provide, ref, watch, type Ref } from 'vue';
import { useMonitorLogHub } from './useLogStreamHub';
import { useMonitorStore } from '../../stores/monitor/index';

const RECENT_FLOW_HISTORY_WINDOW_MS = 24 * 60 * 60 * 1000;
const RECENT_FLOW_HISTORY_LIMIT = 150;

export function useMonitorLogStreamPanel(isLogsTabActive?: Ref<boolean>) {
  const subTab = ref<'flow' | 'process'>('flow');
  const hub = useMonitorLogHub();
  const monitorStore = useMonitorStore();
  const processLogConfigured = ref(false);
  const flowHistoryLoading = ref(false);
  const logsActive = isLogsTabActive ?? ref(true);

  provide('monitorLogHub', hub);
  provide('processLogConfigured', processLogConfigured);
  provide('flowHistoryLoading', flowHistoryLoading);

  async function loadRecentFlowHistory() {
    flowHistoryLoading.value = true;
    try {
      const since = new Date(Date.now() - RECENT_FLOW_HISTORY_WINDOW_MS).toISOString();
      const res = await monitorStore.fetchFlowLogs({ since, limit: RECENT_FLOW_HISTORY_LIMIT });
      if (res.items.length > 0) {
        hub.mergeFlowHistory(res.items);
      }
    } catch {
      /* 历史回补失败不阻断实时流 */
    } finally {
      flowHistoryLoading.value = false;
    }
  }

  provide('refreshFlowHistory', loadRecentFlowHistory);

  // 进程日志默认关闭（paused=true）：切离进程子页签或切离日志主 Tab 均强制暂停并关闭服务端推流；
  // 切回不自动恢复，由用户在进程日志工具行手动点「恢复」开启。
  watch(
    [subTab, logsActive],
    ([tab, active]) => {
      if (!processLogConfigured.value || !active || tab !== 'process') {
        hub.setProcessPaused(true);
      }
    },
    { immediate: true },
  );

  onMounted(async () => {
    try {
      await monitorStore.loadLogs();
      const snapshot = monitorStore.logSnapshot;
      processLogConfigured.value = Boolean(snapshot?.enabled);
      if (snapshot?.enabled) {
        hub.setProcessEnabled(true);
      }
    } catch {
      processLogConfigured.value = false;
    }
    hub.setProcessPaused(true);
    hub.connect();
    void loadRecentFlowHistory();
  });

  // 清空流程日志视图：hub 实时行 + Store 快照一并清（此前只清快照，界面行残留）。
  function clearFlowLogs() {
    hub.clearFlow();
    monitorStore.clearFlowLogs();
  }

  return {
    subTab,
    backpressureMessage: hub.backpressureMessage,
    clearBackpressure: hub.clearBackpressure,
    clearFlowLogs,
    loadRecentFlowHistory,
  };
}
