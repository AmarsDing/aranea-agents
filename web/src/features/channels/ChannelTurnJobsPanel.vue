<!-- Container: approved — feature-local panel/dialog; data from Page composable via props. -->
<template>
  <div class="channel-turn-jobs-panel">
    <div class="row items-center justify-between q-mb-sm">
      <div class="text-subtitle2">{{ t('channelEditor.turnJobsTitle') }}</div>
      <q-btn
        flat
        dense
        no-caps
        icon="refresh"
        :label="t('channelEditor.turnJobsRefresh')"
        :loading="loading"
        @click="load"
      />
    </div>
    <p class="text-caption app-text-secondary q-mb-sm">{{ t('channelEditor.turnJobsHint') }}</p>
    <q-banner v-if="error" dense rounded class="bg-negative text-white q-mb-sm">{{ error }}</q-banner>
    <AppRegistryTable
      :rows="rows"
      :columns="columns"
      row-key="id"
      :loading="loading"
      hide-pagination
      :pagination="{ rowsPerPage: 10 }"
      table-class="channel-turn-jobs-table"
    >
      <template #body-cell-peer_id="slotProps">
        <q-td :props="slotProps">
          <AppRegistryHoverTip :text="slotProps.row.content_preview" :empty-label="t('channelEditor.noContent')">
            <span class="app-registry-cell-primary ellipsis">{{ slotProps.row.peer_id || '—' }}</span>
          </AppRegistryHoverTip>
        </q-td>
      </template>
      <template #body-cell-status="slotProps">
        <q-td :props="slotProps">
          <AppStatusChip :status="String(slotProps.row.status)" />
        </q-td>
      </template>
      <template #no-data>
        <div class="full-width text-center app-text-secondary q-pa-md">{{ t('channelEditor.turnJobsEmpty') }}</div>
      </template>
    </AppRegistryTable>
  </div>
</template>

<script setup lang="ts">
import AppRegistryTable from '../../components/layout/AppRegistryTable.vue';
import AppRegistryHoverTip from '../../components/layout/AppRegistryHoverTip.vue';
import AppStatusChip from '../../components/common/AppStatusChip.vue';
import { useChannelTurnJobsPanel } from './useChannelTurnJobsPanel';

const props = defineProps<{ channelId: string }>();

const { t, loading, error, rows, columns, load } = useChannelTurnJobsPanel(() => props.channelId);
</script>
