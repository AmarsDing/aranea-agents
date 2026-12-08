<!-- Container: approved — feature-local ops panel; manages delivery/turn-job data through channels store. Self-contained CRUD lifecycle within this panel. -->
<template>
  <div class="channel-deliveries-panel">
    <div class="row items-center justify-between q-mb-sm">
      <div class="text-subtitle2">{{ t('channelEditor.deliveriesTitle') }}</div>
      <q-btn
        flat
        dense
        no-caps
        icon="refresh"
        :label="t('channelEditor.deliveriesRefresh')"
        :loading="loading"
        @click="load"
      />
    </div>
    <p class="text-caption app-text-secondary q-mb-sm">{{ t('channelEditor.deliveriesHint') }}</p>
    <q-banner v-if="error" dense rounded class="bg-negative text-white q-mb-sm">{{ error }}</q-banner>
    <AppRegistryTable
      :rows="rows"
      :columns="columns"
      row-key="id"
      :loading="loading"
      hide-pagination
      :pagination="{ rowsPerPage: 10 }"
      table-class="channel-deliveries-table"
    >
      <template #body-cell-status="slotProps">
        <q-td :props="slotProps">
          <q-badge
            :color="statusColor(String(slotProps.row.status))"
            :label="statusLabel(String(slotProps.row.status))"
          />
        </q-td>
      </template>
      <template #body-cell-agent_id="slotProps">
        <q-td :props="slotProps">
          <span class="app-registry-cell-primary ellipsis">{{ agentNameById(slotProps.row.agent_id) }}</span>
        </q-td>
      </template>
      <template #body-cell-payload="slotProps">
        <q-td :props="slotProps">
          <AppRegistryHoverTip
            :text="slotProps.row.error_message || slotProps.row.payload_json"
            :empty-label="t('channelEditor.noContent')"
          >
            <span class="app-registry-cell-sub ellipsis">{{ payloadPreview(slotProps.row.payload_json) }}</span>
          </AppRegistryHoverTip>
        </q-td>
      </template>
      <template #body-cell-updated_at="slotProps">
        <q-td :props="slotProps">{{ slotProps.row.updated_at || slotProps.row.created_at || '—' }}</q-td>
      </template>
      <template #no-data>
        <div class="full-width text-center app-text-secondary q-pa-md">{{ t('channelEditor.deliveriesEmpty') }}</div>
      </template>
    </AppRegistryTable>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import AppRegistryTable from '../../components/layout/AppRegistryTable.vue';
import AppRegistryHoverTip from '../../components/layout/AppRegistryHoverTip.vue';
import { useChannelsStore } from '../../stores/channels';
import {
  channelDeliveriesColumns,
  deliveryStatusColor as statusColor,
  deliveryStatusLabel as statusLabel,
} from '../../components/channels/channelUi';
import type { ChannelDeliveryRow } from './types';
import type { Agent } from '../agents/types';

const props = defineProps<{ channelId: string }>();

const { t } = useI18n();
const channelsStore = useChannelsStore();
const loading = ref(false);
const error = ref('');
const rows = ref<ChannelDeliveryRow[]>([]);
const columns = channelDeliveriesColumns(t);
const agentCache = ref<Agent[]>([]);

function agentNameById(id: string): string {
  if (!id) return '—';
  const agent = agentCache.value.find((a) => a.id === id);
  return agent ? agent.display_name || agent.agent_key || id : id;
}

function payloadPreview(raw: string) {
  const compact = raw.trim().replace(/\s+/g, ' ');
  return compact ? (compact.length > 80 ? `${compact.slice(0, 80)}…` : compact) : '—';
}

let loadSeq = 0;

async function load() {
  const id = props.channelId;
  if (!id) return;
  const seq = ++loadSeq;
  loading.value = true;
  error.value = '';
  try {
    const nextRows = await channelsStore.loadDeliveries(id, 30);
    if (seq !== loadSeq) return;
    rows.value = nextRows;
    // Agent 名称只是装饰：名册读不到时照样显示投递记录（列里退回显示 ID）
    if (channelsStore.routingAgents.length > 0) agentCache.value = channelsStore.routingAgents;
    else void channelsStore.loadRoutingOptions().then((r) => (agentCache.value = r.agents)).catch(() => undefined);
  } catch (err) {
    if (seq !== loadSeq) return;
    error.value = err instanceof Error ? err.message : t('channelEditor.loadFailed');
  } finally {
    if (seq === loadSeq) {
      loading.value = false;
    }
  }
}

watch(
  () => props.channelId,
  () => void load(),
  { immediate: false },
);
onMounted(() => void load());
</script>
