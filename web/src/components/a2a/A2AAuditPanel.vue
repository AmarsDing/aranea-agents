<template>
  <div class="a2a-panel">
    <AppPageToolbar>
      <q-input
        v-model="callerAgentId"
        class="app-page-toolbar__field"
        dense
        outlined
        clearable
        :label="t('connect.a2a.filterCaller')"
        @keyup.enter="emit('search')"
      />
      <q-input
        v-model="calleeAgentId"
        class="app-page-toolbar__field"
        dense
        outlined
        clearable
        :label="t('connect.a2a.filterCallee')"
        @keyup.enter="emit('search')"
      />
      <template #actions>
        <q-btn flat dense round icon="restart_alt" :aria-label="t('connect.common.clearFilter')" @click="emit('reset')">
          <q-tooltip>{{ t('connect.common.clearFilter') }}</q-tooltip>
        </q-btn>
        <q-btn
          color="primary"
          unelevated
          dense
          no-caps
          icon="search"
          label="查询"
          :loading="loading"
          @click="emit('search')"
        />
      </template>
    </AppPageToolbar>

    <AppRegistryTable
      :rows="rows"
      :columns="columns"
      row-key="id"
      :loading="loading"
      hide-pagination
      :pagination="{ rowsPerPage: 0 }"
      :no-data-label="t('connect.a2a.auditEmpty')"
    >
      <template #body-cell-created_at="slotProps">
        <q-td :props="slotProps">
          <span class="a2a-cell-sub cx-num">{{ formatA2ATime(slotProps.row.created_at) }}</span>
        </q-td>
      </template>
      <template #body-cell-caller_agent_id="slotProps">
        <q-td :props="slotProps">
          <span class="app-registry-cell-sub cx-num ellipsis">{{ slotProps.row.caller_agent_id || 'admin' }}</span>
        </q-td>
      </template>
      <template #body-cell-callee_agent_id="slotProps">
        <q-td :props="slotProps">
          <span class="app-registry-cell-primary cx-num ellipsis">{{ slotProps.row.callee_agent_id || '—' }}</span>
        </q-td>
      </template>
      <template #body-cell-capability="slotProps">
        <q-td :props="slotProps">
          <span class="a2a-cap-chip cx-num">{{ slotProps.row.capability || '—' }}</span>
        </q-td>
      </template>
      <template #body-cell-status="slotProps">
        <q-td :props="slotProps">
          <AppStatusChip :status="slotProps.row.status" />
        </q-td>
      </template>
      <template #body-cell-duration_ms="slotProps">
        <q-td :props="slotProps">
          <span class="cx-num">{{ slotProps.row.duration_ms }} ms</span>
        </q-td>
      </template>
    </AppRegistryTable>

    <AppRegistryPagination
      v-if="total > 0"
      :page="page"
      :page-size="pageSize"
      :page-max="pageMax"
      :total="total"
      :loading="loading"
      :label="t('connect.a2a.auditUnit')"
      @update:page="emit('page-change', $event)"
      @update:page-size="emit('page-size-change', $event)"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import type { A2AAuditEntry } from '../../features/a2a/types';
import { formatA2ATime } from '../../features/a2a/a2aTableUi';
import type { RegistryTableColumn } from '../../features/ui/registryTableColumns';
import AppPageToolbar from '../layout/AppPageToolbar.vue';
import AppRegistryTable from '../layout/AppRegistryTable.vue';
import AppRegistryPagination from '../layout/AppRegistryPagination.vue';
import AppStatusChip from '../common/AppStatusChip.vue';

const props = defineProps<{
  rows: A2AAuditEntry[];
  total: number;
  loading: boolean;
  columns: RegistryTableColumn<A2AAuditEntry>[];
  page: number;
  pageSize: number;
}>();

const callerAgentId = defineModel<string>('callerAgentId', { default: '' });
const calleeAgentId = defineModel<string>('calleeAgentId', { default: '' });

watch(callerAgentId, (v) => {
  if (v == null) callerAgentId.value = '';
});
watch(calleeAgentId, (v) => {
  if (v == null) calleeAgentId.value = '';
});

const emit = defineEmits<{
  search: [];
  reset: [];
  'page-change': [page: number];
  'page-size-change': [pageSize: number];
}>();

const { t } = useI18n();
const pageMax = computed(() => Math.max(1, Math.ceil(Math.max(0, props.total) / props.pageSize)));
</script>
