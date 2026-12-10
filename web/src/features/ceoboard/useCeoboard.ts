// 流程健康数据编排（整合 P2-8）：15s 轮询总览 + 节点抽屉下钻。
import { onMounted, onUnmounted, ref } from 'vue';
import { i18n } from '../../i18n';
import { createCeoboardService } from '../../services';
import { parseKratosApiError } from '../../utils/kratosError';
import { normalizeNodeDetail, normalizeOverview } from './normalize';
import type { NodeDetail, Overview } from './types';

export const CEOBOARD_POLL_INTERVAL_MS = 15_000;

function errMessage(e: unknown): string {
  return e instanceof Error ? e.message : String(e);
}

export function useCeoboard() {
  const svc = createCeoboardService();
  const ov = ref<Overview | null>(null);
  const err = ref('');
  /** 后端没有启用流程看板（配置里 ceoboard 一节未打开，路由不存在 → 404）：页面显示接入引导，不当成故障。 */
  const notConfigured = ref(false);
  const loading = ref(false);
  const drawer = ref<NodeDetail | null>(null);
  const nodeLoading = ref(false);
  let timer: number | undefined;
  let nodeReqSeq = 0;

  async function refresh() {
    loading.value = true;
    try {
      ov.value = normalizeOverview(await svc.GetOverview({}));
      err.value = '';
      notConfigured.value = false;
    } catch (e: unknown) {
      notConfigured.value = parseKratosApiError(e).status === 404;
      err.value = i18n.global.t('ceoboard.page.backendUnreachable', { msg: errMessage(e) });
    } finally {
      loading.value = false;
    }
  }

  async function openNode(wfId: string, nodeId: string) {
    if (!wfId || !nodeId) return;
    const seq = ++nodeReqSeq;
    nodeLoading.value = true;
    try {
      const detail = normalizeNodeDetail(await svc.GetNode({ workflowId: wfId, nodeId }));
      if (seq !== nodeReqSeq) return;
      drawer.value = detail;
    } catch (e: unknown) {
      if (seq !== nodeReqSeq) return;
      const wf = ov.value?.lanes.flatMap((l) => l.workflows).find((w) => w.id === wfId);
      const nv = wf?.nodes.find((nd) => nd.id === nodeId);
      if (wf && nv && ov.value) {
        drawer.value = {
          ...nv,
          workflow_id: wf.id,
          workflow_name: wf.name,
          enter: i18n.global.t('ceoboard.drawer.detailMissing'),
          exit: i18n.global.t('ceoboard.drawer.detailMissing'),
          as_of: ov.value.as_of,
          fetch_err: i18n.global.t('ceoboard.drawer.fetchErr', { msg: errMessage(e) }),
        };
      } else {
        err.value = i18n.global.t('ceoboard.drawer.openFailed', { msg: errMessage(e) });
      }
    } finally {
      if (seq === nodeReqSeq) nodeLoading.value = false;
    }
  }

  function closeDrawer() {
    nodeReqSeq += 1;
    nodeLoading.value = false;
    drawer.value = null;
  }

  onMounted(() => {
    void refresh();
    timer = window.setInterval(() => {
      if (notConfigured.value) return;
      if (typeof document !== 'undefined' && document.visibilityState !== 'visible') return;
      void refresh();
    }, CEOBOARD_POLL_INTERVAL_MS);
  });
  onUnmounted(() => {
    if (timer !== undefined) window.clearInterval(timer);
  });

  return { ov, err, notConfigured, loading, drawer, nodeLoading, refresh, openNode, closeDrawer };
}
