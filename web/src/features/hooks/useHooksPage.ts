import { computed, onMounted, reactive, ref, watch } from 'vue';
import { storeToRefs } from 'pinia';
import { useI18n } from 'vue-i18n';
import { useQuasar } from 'quasar';
import { useCallbackPointOptions } from '../callback/constants';
import { defaultHookRuleConfig, parseHookConfig, type HookRow, type HookRuleConfig } from '../hooks/types';
import { useHooksStore } from '../../stores/hooks';
import { isForbiddenApiError } from '../../utils/kratosError';
import { confirm } from '../../composables/useAppConfirm';

export function useHooksPage() {
  const { t } = useI18n();
  const $q = useQuasar();
  const hooksStore = useHooksStore();
  const { hooks: storeRows, total, loading: storeLoading } = storeToRefs(hooksStore);
  const loading = storeLoading;
  const saving = ref(false);
  const error = ref('');
  /** 403 / PERMISSION_DENIED：页面渲染 forbidden 态，不提供重试。 */
  const forbidden = ref(false);
  const search = ref('');
  const filterPoint = ref('');
  const page = ref(1);
  const pageSize = ref(20);
  const callbackPointOptions = useCallbackPointOptions();
  const editorOpen = ref(false);
  const editingId = ref('');
  const busyId = ref('');
  const form = reactive({
    key: '',
    name: '',
    description: '',
    enabled: true,
    sort_order: 0,
    rule: defaultHookRuleConfig() as HookRuleConfig,
  });
  const formValid = ref(true);

  function ruleOf(row: HookRow) {
    return parseHookConfig(row.config_json);
  }

  const filteredRows = computed(() => storeRows.value);
  const pagedRows = computed(() => storeRows.value);
  const pageMax = computed(() => Math.max(1, Math.ceil(Math.max(0, total.value) / pageSize.value)));

  let reqSeq = 0;
  let skipNextPageWatch = false;

  async function loadRows() {
    const seq = ++reqSeq;
    error.value = '';
    forbidden.value = false;
    const query = {
      page: page.value,
      page_size: pageSize.value,
      search: String(search.value ?? '').trim(),
      callback_point: String(filterPoint.value ?? '').trim(),
    };
    try {
      await hooksStore.loadHooks(query);
      if (seq !== reqSeq) return;
      if (page.value > pageMax.value) {
        const clamped = pageMax.value;
        skipNextPageWatch = true;
        page.value = clamped;
        // 仅在总条数 > 0 且当前页落空时补拉一次，避免空列表时多余二次请求。
        if (total.value > 0) {
          await hooksStore.loadHooks({ ...query, page: clamped });
        }
      }
    } catch (e) {
      if (seq !== reqSeq) return;
      error.value = e instanceof Error ? e.message : String(e);
      forbidden.value = isForbiddenApiError(e);
    }
  }

  function resetFilters() {
    const filtersChanged = Boolean(search.value || filterPoint.value);
    search.value = '';
    filterPoint.value = '';
    if (page.value !== 1) {
      if (filtersChanged) skipNextPageWatch = true;
      page.value = 1;
    } else if (!filtersChanged) {
      void loadRows();
    }
  }

  watch([search, filterPoint], () => {
    if (page.value !== 1) {
      skipNextPageWatch = true;
      page.value = 1;
    }
    void loadRows();
  });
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

  function openCreate() {
    editingId.value = '';
    form.key = '';
    form.name = '';
    form.description = '';
    form.enabled = true;
    form.sort_order = 0;
    form.rule = defaultHookRuleConfig();
    editorOpen.value = true;
  }

  function openEdit(row: HookRow) {
    editingId.value = row.id;
    form.key = row.key;
    form.name = row.name;
    form.description = row.description;
    form.enabled = row.enabled;
    form.sort_order = row.sort_order;
    form.rule = ruleOf(row);
    editorOpen.value = true;
  }

  async function saveHook() {
    if (!form.key.trim() || !form.name.trim()) {
      $q.notify({ type: 'warning', message: t('hooksPage.notifyRequired') });
      return;
    }
    if (!formValid.value) {
      $q.notify({ type: 'warning', message: t('hooksPage.notifyFixErrors') });
      return;
    }
    saving.value = true;
    try {
      if (editingId.value) {
        await hooksStore.saveHook(editingId.value, {
          key: form.key,
          name: form.name,
          description: form.description,
          enabled: form.enabled,
          sort_order: form.sort_order,
          rule: form.rule,
        });
      } else {
        await hooksStore.addHook(
          {
            key: form.key,
            name: form.name,
            description: form.description,
            enabled: form.enabled,
            sort_order: form.sort_order,
            rule: form.rule,
          },
          { optimistic: false },
        );
      }
      editorOpen.value = false;
      $q.notify({ type: 'positive', message: t('hooksPage.notifySaved') });
      await loadRows();
    } catch (e) {
      $q.notify({ type: 'negative', message: e instanceof Error ? e.message : String(e) });
    } finally {
      saving.value = false;
    }
  }

  async function toggleEnabled(row: HookRow, enabled: boolean) {
    busyId.value = row.id;
    try {
      await hooksStore.saveHook(row.id, { enabled });
    } catch (e) {
      $q.notify({ type: 'negative', message: e instanceof Error ? e.message : String(e) });
    } finally {
      busyId.value = '';
    }
  }

  async function confirmDelete(row: HookRow) {
    const ok = await confirm({
      title: t('hooksPage.confirmDeleteTitle'),
      message: t('hooksPage.confirmDeleteMessage', { name: row.name }),
      tone: 'danger',
    });
    if (!ok) return;
    try {
      await hooksStore.removeHook(row.id);
      if (page.value > pageMax.value) {
        skipNextPageWatch = true;
        page.value = pageMax.value;
      }
      await loadRows();
    } catch (e) {
      $q.notify({ type: 'negative', message: e instanceof Error ? e.message : String(e) });
    }
  }

  onMounted(loadRows);

  return {
    t,
    loading,
    saving,
    error,
    forbidden,
    search,
    filterPoint,
    callbackPointOptions,
    editorOpen,
    editingId,
    busyId,
    form,
    formValid,
    page,
    pageSize,
    total,
    filteredRows,
    pagedRows,
    pageMax,
    resetFilters,
    loadRows,
    openCreate,
    openEdit,
    saveHook,
    toggleEnabled,
    confirmDelete,
  };
}
