<template>
  <div class="a2a-panel">
    <AppPageToolbar>
      <q-input
        v-model="capability"
        class="app-page-toolbar__field"
        dense
        outlined
        clearable
        :label="t('a2a.federation.dirCapability')"
        @keyup.enter="emit('search')"
      />
      <q-select
        v-model="orgId"
        class="app-page-toolbar__field"
        dense
        outlined
        emit-value
        map-options
        :options="orgFilterOptions"
        :label="t('a2a.federation.dirOrg')"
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
          :label="t('a2a.federation.dirSearch')"
          :loading="loading"
          @click="emit('search')"
        />
      </template>
    </AppPageToolbar>

    <AppRegistryTable
      :row-key="(row: FederationAgentEntry) => row.remote_agent.id"
      :rows="entries"
      :columns="columns"
      :loading="loading"
      hide-pagination
      :pagination="{ rowsPerPage: 0 }"
      :no-data-label="t('a2a.federation.dirEmpty')"
    >
      <template #body-cell-agent="slotProps">
        <q-td :props="slotProps">
          <div class="app-registry-cell-primary ellipsis">
            {{ slotProps.row.card.display_name || slotProps.row.card.agent_id }}
          </div>
          <div class="a2a-cell-sub cx-num ellipsis">{{ slotProps.row.remote_agent.id }}</div>
        </q-td>
      </template>
      <template #body-cell-org="slotProps">
        <q-td :props="slotProps">
          <div class="app-registry-cell-primary ellipsis">{{ slotProps.row.org.name || slotProps.row.org.domain }}</div>
          <div class="a2a-cell-sub cx-num ellipsis">{{ slotProps.row.org.domain }}</div>
        </q-td>
      </template>
      <template #body-cell-capabilities="slotProps">
        <q-td :props="slotProps">
          <div v-if="slotProps.row.card.capabilities.length" class="app-registry-chip-wrap">
            <button
              v-for="c in slotProps.row.card.capabilities"
              :key="c.name"
              type="button"
              class="a2a-cap-chip cx-num"
              @click="emit('tryInvoke', { entry: slotProps.row, capability: c.name })"
            >
              {{ c.name }}
              <q-tooltip max-width="280px"
                >{{ c.description || c.name }} · {{ t('connect.a2a.clickToFedInvoke') }}</q-tooltip
              >
            </button>
          </div>
          <span v-else class="cx-inspect__empty">—</span>
        </q-td>
      </template>
      <template #body-cell-remote_url="slotProps">
        <q-td :props="slotProps">
          <AppRegistryHoverTip :text="slotProps.row.remote_agent.remote_url" empty-label="—">
            <span class="app-registry-cell-sub cx-num ellipsis">{{
              slotProps.row.remote_agent.remote_url || '—'
            }}</span>
          </AppRegistryHoverTip>
        </q-td>
      </template>
      <template #body-cell-actions="slotProps">
        <q-td :props="slotProps">
          <div class="app-registry-cell-actions">
            <q-btn
              flat
              dense
              round
              color="primary"
              icon="play_arrow"
              :aria-label="t('connect.a2a.tryInvoke')"
              @click="
                emit('tryInvoke', {
                  entry: slotProps.row,
                  capability: slotProps.row.card.capabilities[0]?.name ?? '',
                })
              "
            >
              <q-tooltip>{{ t('connect.a2a.tryInvoke') }}</q-tooltip>
            </q-btn>
          </div>
        </q-td>
      </template>
    </AppRegistryTable>
  </div>
</template>

<script setup lang="ts">
import { computed, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import AppPageToolbar from '../../layout/AppPageToolbar.vue';
import AppRegistryTable from '../../layout/AppRegistryTable.vue';
import AppRegistryHoverTip from '../../layout/AppRegistryHoverTip.vue';
import type { FederationAgentEntry, FederationOrg } from '../../../features/a2a/federationTypes';
import type { RegistryTableColumn } from '../../../features/ui/registryTableColumns';

const props = defineProps<{
  entries: FederationAgentEntry[];
  orgs: FederationOrg[];
  loading: boolean;
  columns: RegistryTableColumn<FederationAgentEntry>[];
}>();

const emit = defineEmits<{
  search: [];
  tryInvoke: [payload: { entry: FederationAgentEntry; capability: string }];
}>();

const capability = defineModel<string>('capability', { default: '' });
const orgId = defineModel<string>('orgId', { default: '' });

watch(capability, (v) => {
  if (v == null) capability.value = '';
});

const { t } = useI18n();

const orgFilterOptions = computed(() => [
  { label: t('a2a.federation.dirOrgAll'), value: '' },
  ...props.orgs.map((o) => ({ label: `${o.name || o.domain} (${o.domain})`, value: o.id })),
]);

function resetFilters() {
  capability.value = '';
  orgId.value = '';
  emit('search');
}
</script>
