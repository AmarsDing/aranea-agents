import { onMounted, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import type { ChannelTurnJobRow } from './types';
import { useChannelsStore } from '../../stores/channels';
import { channelTurnJobsColumns } from '../../components/channels/channelUi';

export function useChannelTurnJobsPanel(channelId: () => string) {
  const { t } = useI18n();
  const channelsStore = useChannelsStore();
  const loading = ref(false);
  const error = ref('');
  const rows = ref<ChannelTurnJobRow[]>([]);
  const columns = channelTurnJobsColumns(t);

  let loadSeq = 0;

  async function load() {
    const id = channelId();
    if (!id) return;
    const seq = ++loadSeq;
    loading.value = true;
    error.value = '';
    try {
      const nextRows = await channelsStore.loadTurnJobs(id, 30);
      if (seq !== loadSeq) return;
      rows.value = nextRows;
    } catch (err) {
      if (seq !== loadSeq) return;
      error.value = err instanceof Error ? err.message : t('channelEditor.loadFailed');
    } finally {
      if (seq === loadSeq) {
        loading.value = false;
      }
    }
  }

  watch(channelId, () => void load(), { immediate: false });
  onMounted(() => void load());

  return { t, loading, error, rows, columns, load };
}
