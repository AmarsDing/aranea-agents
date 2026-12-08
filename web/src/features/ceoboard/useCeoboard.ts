// 经营驾驶舱数据编排（整合 P2-8）：15s 轮询总览 + 节点抽屉下钻。
// 行为口径与 ceo-dashboard 原 App.vue 一致：
//   - 刷新失败保留旧数据，仅以 banner 明示「看板后端不可达」；
//   - 下钻回源失败降级：用总览已物化的节点快照开抽屉，banner 明示
//     「明细不可用」而非空白（扫漏项）；
//   - 错误提示不经全局 toast（axiosHandler 对 CeoboardService skipErrorNotify），
//     全部由页面 banner 自呈现——轮询场景避免 15s 一次的 toast 风暴。

import { onMounted, onUnmounted, ref } from 'vue';
import { i18n } from '../../i18n';
import { createCeoboardService } from '../../services';
import { parseKratosApiError } from '../../utils/kratosError';
import { fetchCompanySnapshot } from './company';
import { normalizeNodeDetail, normalizeOverview } from './normalize';
import type { CompanySnapshot, NodeDetail, Overview } from './types';

export const CEOBOARD_POLL_INTERVAL_MS = 15_000;

export interface UseCeoboardOptions {
  /** 是否同时轮询 /v1/ceoboard/company 经营快照；值班/流程健康页仅需总览，传 false 避免无谓轮询。 */
  includeCompany?: boolean;
}

function errMessage(e: unknown): string {
  return e instanceof Error ? e.message : String(e);
}

export function useCeoboard(options: UseCeoboardOptions = {}) {
  const includeCompany = options.includeCompany ?? true;
  const svc = createCeoboardService();
  const ov = ref<Overview | null>(null);
  const snap = ref<CompanySnapshot | null>(null);
  const err = ref('');
  /** 后端没有启用流程看板（配置里 ceoboard 一节未打开，路由不存在 → 404）：页面显示接入引导，不当成故障。 */
  const notConfigured = ref(false);
  const snapErr = ref('');
  const loading = ref(false);
  const drawer = ref<NodeDetail | null>(null);
  const nodeLoading = ref(false);
  let timer: number | undefined;
  let nodeReqSeq = 0;

  async function refresh() {
    loading.value = true;
    try {
      if (!includeCompany) {
        try {
          ov.value = normalizeOverview(await svc.GetOverview({}));
          err.value = '';
          notConfigured.value = false;
        } catch (e: unknown) {
          notConfigured.value = parseKratosApiError(e).status === 404;
          err.value = i18n.global.t('ceoboard.page.backendUnreachable', { msg: errMessage(e) });
        }
        return;
      }

      // 两个数据源互不阻塞：流程总览失败不影响经营快照展示，反之亦然。
      const [ovRes, snapRes] = await Promise.allSettled([svc.GetOverview({}), fetchCompanySnapshot()]);
      if (ovRes.status === 'fulfilled') {
        ov.value = normalizeOverview(ovRes.value);
        err.value = '';
        notConfigured.value = false;
      } else {
        notConfigured.value = parseKratosApiError(ovRes.reason).status === 404;
        err.value = i18n.global.t('ceoboard.page.backendUnreachable', { msg: errMessage(ovRes.reason) });
      }
      if (snapRes.status === 'fulfilled') {
        snap.value = snapRes.value;
        snapErr.value = '';
      } else {
        // 保留上一次快照；仅提示经营数据暂不可用。
        snapErr.value = i18n.global.t('ceoboard.ops.unavailable', { msg: errMessage(snapRes.reason) });
      }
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
      // 下钻回源失败降级：用总览快照开抽屉，明示「明细不可用」。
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

  return { ov, snap, err, snapErr, notConfigured, loading, drawer, nodeLoading, refresh, openNode, closeDrawer };
}
