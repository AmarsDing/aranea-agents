<template>
  <div class="a2a-panel">
    <AppPageToolbar>
      <q-select
        v-model="calleeOrgId"
        class="app-page-toolbar__field"
        dense
        outlined
        emit-value
        map-options
        :options="calleeFilterOptions"
        :label="t('a2a.federation.auditFilterCallee')"
        @update:model-value="emit('search')"
      />
      <q-select
        v-model="decision"
        class="app-page-toolbar__field"
        dense
        outlined
        emit-value
        map-options
        :options="decisionOptions"
        :label="t('a2a.federation.auditFilterDecision')"
        @update:model-value="emit('search')"
      />
      <q-select
        v-model="status"
        class="app-page-toolbar__field"
        dense
        outlined
        emit-value
        map-options
        :options="statusOptions"
        :label="t('a2a.federation.auditFilterStatus')"
        @update:model-value="emit('search')"
      />
      <template #actions>
        <q-btn flat dense round icon="restart_alt" :aria-label="t('connect.common.clearFilter')" @click="resetFilters">
          <q-tooltip>{{ t('connect.common.clearFilter') }}</q-tooltip>
        </q-btn>
        <q-btn
          unelevated
          dense
          no-caps
          color="primary"
          icon="search"
          :label="t('a2a.federation.auditSearch')"
          :loading="loading"
          @click="emit('search')"
        />
      </template>
    </AppPageToolbar>

    <AppRegistryTable
      row-key="id"
      :rows="rows"
      :columns="columns"
      :loading="loading"
      hide-pagination
      :pagination="{ rowsPerPage: 0 }"
      :no-data-label="t('a2a.federation.auditEmpty')"
    >
      <template #body-cell-created_at="slotProps">
        <q-td :props="slotProps">
          <span class="a2a-cell-sub cx-num">{{ formatA2ATime(slotProps.row.created_at) }}</span>
        </q-td>
      </template>
      <template #body-cell-caller="slotProps">
        <q-td :props="slotProps">
          <div class="app-registry-cell-primary ellipsis" :title="slotProps.row.caller_org_id">
            {{ resolveOrgName(slotProps.row.caller_org_id) }}
          </div>
          <div class="a2a-cell-sub cx-num ellipsis">{{ slotProps.row.caller_agent_id || '—' }}</div>
        </q-td>
      </template>
      <template #body-cell-callee="slotProps">
        <q-td :props="slotProps">
          <div class="app-registry-cell-primary ellipsis" :title="slotProps.row.callee_org_id">
            {{ resolveOrgName(slotProps.row.callee_org_id) }}
          </div>
          <div class="a2a-cell-sub cx-num ellipsis">{{ slotProps.row.callee_agent_id || '—' }}</div>
        </q-td>
      </template>
      <template #body-cell-capability="slotProps">
        <q-td :props="slotProps">
          <span class="a2a-cap-chip cx-num">{{ slotProps.row.capability || '—' }}</span>
        </q-td>
      </template>
      <template #body-cell-decision="slotProps">
        <q-td :props="slotProps">
          <AppStatusChip :status="slotProps.row.decision" />
        </q-td>
      </template>
      <template #body-cell-status="slotProps">
        <q-td :props="slotProps">
          <AppStatusChip :status="slotProps.row.status" :tooltip="slotProps.row.error_message" />
        </q-td>
      </template>
      <template #body-cell-latency_ms="slotProps">
        <q-td :props="slotProps">
          <span class="cx-num">{{ slotProps.row.latency_ms }} ms</span>
        </q-td>
      </template>
      <template #body-cell-error_message="slotProps">
        <q-td :props="slotProps">
          <AppRegistryHoverTip v-if="slotProps.row.error_message" :text="slotProps.row.error_message" empty-label="—">
            <span class="a2a-cell-sub ellipsis">{{ slotProps.row.error_message }}</span>
          </AppRegistryHoverTip>
          <span v-else class="cx-inspect__empty">—</span>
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
      :label="t('a2a.federation.auditRowsLabel')"
      @update:page="emit('page-change', $event)"
      @update:page-size="emit('page-size-change', $event)"
    />
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import AppPageToolbar from '../../layout/AppPageToolbar.vue';
import AppRegistryTable from '../../layout/AppRegistryTable.vue';
import AppRegistryPagination from '../../layout/AppRegistryPagination.vue';
import AppRegistryHoverTip from '../../layout/AppRegistryHoverTip.vue';
import AppStatusChip from '../../common/AppStatusChip.vue';
import type { FederationAuditEntry, FederationOrg } from '../../../features/a2a/federationTypes';
import {
  federationAuditStatusFilterOptions,
  federationDecisionFilterOptions,
  federationOrgDisplay,
} from '../../../features/a2a/federationUi';
import { formatA2ATime } from '../../../features/a2a/a2aTableUi';
import type { RegistryTableColumn } from '../../../features/ui/registryTableColumns';

const props = defineProps<{
  rows: FederationAuditEntry[];
  orgs: FederationOrg[];
  total: number;
  loading: boolean;
  columns: RegistryTableColumn<FederationAuditEntry>[];
  page: number;
  pageSize: number;
}>();

const emit = defineEmits<{
  search: [];
  'page-change': [page: number];
  'page-size-change': [pageSize: number];
}>();

const calleeOrgId = defineModel<string>('calleeOrgId', { default: '' });
const decision = defineModel<string>('decision', { default: '' });
const status = defineModel<string>('status', { default: '' });

const { t } = useI18n();

const pageMax = computed(() => Math.max(1, Math.ceil(Math.max(0, props.total) / props.pageSize)));

const orgNameMap = computed(() => {
  const m = new Map<string, string>();
  for (const o of props.orgs) {
    m.set(o.id, o.name || o.domain);
  }
  return m;
});

function resolveOrgName(orgId: string): string {
  if (!orgId || orgId === 'local') return federationOrgDisplay(t, orgId);
  return orgNameMap.value.get(orgId) ?? orgId;
}

const calleeFilterOptions = computed(() => [
  { label: t('a2a.federation.auditFilterAll'), value: '' },
  ...props.orgs.map((o) => ({ label: `${o.name || o.domain} (${o.domain})`, value: o.id })),
]);
const decisionOptions = computed(() => federationDecisionFilterOptions(t));
const statusOptions = computed(() => federationAuditStatusFilterOptions(t));

function resetFilters() {
  calleeOrgId.value = '';
  decision.value = '';
  status.value = '';
  emit('search');
}
</script>
