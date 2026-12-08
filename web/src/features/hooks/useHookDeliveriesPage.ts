import { computed, onMounted, ref, watch } from 'vue';
import { storeToRefs } from 'pinia';
import { useRoute } from 'vue-router';
import { useI18n } from 'vue-i18n';
import { useHooksStore } from '../../stores/hooks';
import { isForbiddenApiError } from '../../utils/kratosError';
import { createHookDeliveryStatusOptions, type HookDeliveryRow } from './deliveries';

function formatPayloadJson(raw: string): string {
  const trimmed = raw?.trim();
  if (!trimmed) return '';
  try {
    return JSON.stringify(JSON.parse(trimmed), null, 2);
  } catch {
    return trimmed;
  }
}

export function useHookDeliveriesPage() {
  const { t } = useI18n();
  const route = useRoute();
  const hooksStore = useHooksStore();
  const { deliveries: rows, deliveriesTotal: total, deliveriesLoading: loading } = storeToRefs(hooksStore);

  const hookKey = ref('');
  const status = ref('');
  const from = ref('');
  const to = ref('');
  const error = ref('');
  /** 403 / PERMISSION_DENIED：页面渲染 forbidden 态，不提供重试。 */
  const forbidden = ref(false);
  const page = ref(1);
  const pageSize = ref(20);
  const pageMax = computed(() => Math.max(1, Math.ceil(total.value / pageSize.value)));
  const detailOpen = ref(false);
  const detailRow = ref<HookDeliveryRow | null>(null);
  const detailText = ref('');
  const detailUrl = ref('');
  const detailError = ref('');

  const statusOptions = computed(() => createHookDeliveryStatusOptions(t));

  function toRFC3339(local: string | null | undefined): string | undefined {
    const val = String(local ?? '').trim();
    if (!val) return undefined;
    const d = new Date(val);
    if (Number.isNaN(d.getTime())) return undefined;
    return d.toISOString();
  }

  const timeRangeInvalid = computed(() => {
    const fromIso = toRFC3339(from.value);
    const toIso = toRFC3339(to.value);
    return Boolean(fromIso && toIso && new Date(fromIso).getTime() > new Date(toIso).getTime());
  });

  let reqSeq = 0;
  async function loadRows(nextPage = page.value, nextPageSize = pageSize.value) {
    if (timeRangeInvalid.value) return;
    const seq = ++reqSeq;
    error.value = '';
    forbidden.value = false;
    try {
      await hooksStore.loadDeliveries({
        hook_key: String(hookKey.value ?? '').trim() || undefined,
        status: String(status.value ?? '').trim() || undefined,
        from: toRFC3339(from.value),
        to: toRFC3339(to.value),
        page: nextPage,
        page_size: nextPageSize,
      });
    } catch (err) {
      if (seq !== reqSeq) return;
      error.value = err instanceof Error ? err.message : t('hooksPage.deliveries.loadFailed');
      forbidden.value = isForbiddenApiError(err);
    }
  }

  let skipNextPageWatch = false;
  function onFilterChange() {
    if (timeRangeInvalid.value) return;
    if (page.value !== 1) {
      skipNextPageWatch = true;
      page.value = 1;
    }
    void loadRows(1, pageSize.value);
  }

  watch([page, pageSize], ([, nextSize], [, prevSize]) => {
    if (skipNextPageWatch) {
      skipNextPageWatch = false;
      return;
    }
    if (nextSize !== prevSize && page.value !== 1) {
      page.value = 1;
      return;
    }
    void loadRows();
  });

  function resetFilters() {
    hookKey.value = '';
    status.value = '';
    from.value = '';
    to.value = '';
    if (page.value !== 1) {
      skipNextPageWatch = true;
      page.value = 1;
    }
    void loadRows(1, pageSize.value);
  }

  function openDetail(row: HookDeliveryRow) {
    detailRow.value = row;
    detailUrl.value = row.webhook_url;
    detailError.value = row.last_error;
    detailText.value = formatPayloadJson(row.payload_json) || JSON.stringify(row, null, 2);
    detailOpen.value = true;
  }

  watch(
    () => route.query.hook_key,
    (qk) => {
      const next = typeof qk === 'string' ? qk.trim() : '';
      if (next === String(hookKey.value ?? '').trim()) return;
      hookKey.value = next;
      onFilterChange();
    },
  );

  onMounted(() => {
    const qk = route.query.hook_key;
    if (typeof qk === 'string' && qk.trim()) hookKey.value = qk.trim();
    void loadRows();
  });

  return {
    rows,
    total,
    loading,
    hookKey,
    status,
    from,
    to,
    timeRangeInvalid,
    error,
    forbidden,
    page,
    pageSize,
    pageMax,
    detailOpen,
    detailRow,
    detailText,
    detailUrl,
    detailError,
    statusOptions,
    resetFilters,
    loadRows,
    onFilterChange,
    openDetail,
  };
}
