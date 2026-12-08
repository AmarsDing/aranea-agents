import { computed, onMounted, ref, watch } from 'vue';
import type { SkillInvocation } from './types';
import { useSkillsStore } from '../../stores/skills';
import { isForbiddenApiError } from '../../utils/kratosError';

export function useSkillRunsPage() {
  const skillsStore = useSkillsStore();

  const skillId = ref('');
  const agentId = ref('');
  const status = ref('');
  const from = ref('');
  const to = ref('');
  const page = ref(1);
  const pageSize = ref(20);
  const rows = ref<SkillInvocation[]>([]);
  const total = ref(0);
  const loading = ref(false);
  const error = ref('');
  /** 运行记录 403：页面据此渲染 forbidden 态（无重试）。 */
  const forbidden = ref(false);

  const statusOptions = [
    { label: '成功', value: 'success' },
    { label: '失败', value: 'failure' },
    { label: '执行中', value: 'pending' },
  ];
  const pageMax = computed(() => Math.max(1, Math.ceil(total.value / pageSize.value)));

  let loadSeq = 0;

  async function loadRows() {
    const seq = ++loadSeq;
    loading.value = true;
    error.value = '';
    forbidden.value = false;
    try {
      const data = await skillsStore.loadSkillRuns({
        skill_id: skillId.value,
        agent_id: agentId.value,
        status: status.value,
        from: from.value,
        to: to.value,
        page: page.value,
        page_size: pageSize.value,
      });
      if (seq !== loadSeq) return;
      rows.value = data.items;
      total.value = data.total;
    } catch (err) {
      if (seq !== loadSeq) return;
      forbidden.value = isForbiddenApiError(err);
      error.value = err instanceof Error ? err.message : '加载运行记录失败';
    } finally {
      if (seq === loadSeq) loading.value = false;
    }
  }

  function resetFilters() {
    const unchanged =
      skillId.value === '' &&
      agentId.value === '' &&
      status.value === '' &&
      from.value === '' &&
      to.value === '' &&
      page.value === 1;
    skillId.value = '';
    agentId.value = '';
    status.value = '';
    from.value = '';
    to.value = '';
    page.value = 1;
    if (unchanged) {
      void loadRows();
    }
  }

  watch([skillId, agentId, status, from, to, page, pageSize], (newVals, oldVals) => {
    const filtersChanged = newVals.slice(0, 5).some((v, i) => v !== oldVals[i]);
    if (filtersChanged && page.value !== 1) {
      page.value = 1;
      return;
    }
    void loadRows();
  });

  onMounted(loadRows);

  return {
    skillId,
    agentId,
    status,
    from,
    to,
    page,
    pageSize,
    rows,
    total,
    loading,
    error,
    forbidden,
    statusOptions,
    pageMax,
    loadRows,
    resetFilters,
  };
}
