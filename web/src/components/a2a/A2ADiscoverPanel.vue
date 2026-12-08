<template>
  <div class="a2a-panel">
    <AppPageToolbar>
      <q-input
        v-model="workspace"
        class="app-page-toolbar__field"
        dense
        outlined
        clearable
        :label="t('connect.a2a.filterWorkspace')"
        @keyup.enter="onDiscover"
      />
      <q-input
        v-model="capability"
        class="app-page-toolbar__field"
        dense
        outlined
        clearable
        :label="t('connect.a2a.filterCapability')"
        @keyup.enter="onDiscover"
      />
      <template #actions>
        <q-btn flat dense round icon="restart_alt" :aria-label="t('connect.common.clearFilter')" @click="resetFilters">
          <q-tooltip>{{ t('connect.common.clearFilter') }}</q-tooltip>
        </q-btn>
        <q-btn
          color="primary"
          unelevated
          dense
          no-caps
          icon="search"
          label="发现"
          :loading="loading"
          @click="onDiscover"
        />
      </template>
    </AppPageToolbar>

    <AppRegistryTable
      :rows="pagedRows"
      :columns="columns"
      row-key="agent_id"
      :loading="loading"
      hide-pagination
      :pagination="{ rowsPerPage: 0 }"
      :no-data-label="t('connect.common.noMatch')"
    >
      <template #body-cell-display_name="slotProps">
        <q-td :props="slotProps">
          <div class="app-registry-cell-primary ellipsis" :title="slotProps.row.display_name || slotProps.row.agent_id">
            {{ slotProps.row.display_name || slotProps.row.agent_id }}
          </div>
          <div class="a2a-cell-sub cx-num ellipsis" :title="slotProps.row.agent_id">
            {{ slotProps.row.agent_id }}
          </div>
        </q-td>
      </template>
      <template #body-cell-source="slotProps">
        <q-td :props="slotProps">
          <span
            class="a2a-source-tag"
            :class="slotProps.row.source === 'remote' ? 'a2a-source-tag--remote' : 'a2a-source-tag--local'"
          >
            <q-icon :name="slotProps.row.source === 'remote' ? 'cloud' : 'dns'" size="13px" aria-hidden="true" />
            {{ slotProps.row.source === 'remote' ? t('connect.a2a.sourceRemote') : t('connect.a2a.sourceLocal') }}
          </span>
        </q-td>
      </template>
      <template #body-cell-workspace="slotProps">
        <q-td :props="slotProps">
          <span class="app-registry-cell-sub cx-num ellipsis">{{ slotProps.row.workspace || 'default' }}</span>
        </q-td>
      </template>
      <template #body-cell-enabled="slotProps">
        <q-td :props="slotProps">
          <AppStatusChip :status="slotProps.row.enabled ? 'enabled' : 'disabled'" />
        </q-td>
      </template>
      <template #body-cell-capabilities="slotProps">
        <q-td :props="slotProps">
          <div v-if="slotProps.row.capabilities.length" class="app-registry-chip-wrap">
            <button
              v-for="c in slotProps.row.capabilities"
              :key="c.name"
              type="button"
              class="a2a-cap-chip cx-num"
              @click="emit('tryInvoke', { card: slotProps.row, capability: c.name })"
            >
              {{ c.name }}
              <q-tooltip max-width="280px"> {{ c.description || c.name }} · 点击前往试调用 </q-tooltip>
            </button>
          </div>
          <span v-else class="cx-inspect__empty">—</span>
        </q-td>
      </template>
      <template #body-cell-actions="slotProps">
        <q-td :props="slotProps">
          <div class="app-registry-cell-actions">
            <q-btn
              v-if="slotProps.row.endpoint_url || slotProps.row.remote_url"
              flat
              dense
              round
              icon="content_copy"
              :aria-label="t('connect.a2a.copyEndpoint')"
              @click="copyEndpoint(slotProps.row.endpoint_url || slotProps.row.remote_url || '')"
            >
              <q-tooltip>{{ t('connect.a2a.copyEndpoint') }}</q-tooltip>
            </q-btn>
            <q-btn
              flat
              dense
              round
              color="primary"
              icon="play_arrow"
              :disable="!slotProps.row.enabled"
              :aria-label="t('connect.a2a.tryInvoke')"
              @click="emit('tryInvoke', { card: slotProps.row, capability: slotProps.row.capabilities[0]?.name ?? '' })"
            >
              <q-tooltip>{{ t('connect.a2a.tryInvoke') }}</q-tooltip>
            </q-btn>
          </div>
        </q-td>
      </template>
    </AppRegistryTable>

    <AppRegistryPagination
      v-if="agents.length > 0"
      v-model:page="page"
      v-model:page-size="pageSize"
      :page-max="pageMax"
      :total="agents.length"
      :loading="loading"
      label="个 Agent"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { copyToClipboard, useQuasar } from 'quasar';
import { useI18n } from 'vue-i18n';
import AppPageToolbar from '../layout/AppPageToolbar.vue';
import AppRegistryTable from '../layout/AppRegistryTable.vue';
import AppRegistryPagination from '../layout/AppRegistryPagination.vue';
import AppStatusChip from '../common/AppStatusChip.vue';
import type { A2AAgentCard } from '../../features/a2a/types';
import type { RegistryTableColumn } from '../../features/ui/registryTableColumns';

const props = defineProps<{
  agents: A2AAgentCard[];
  loading: boolean;
  columns: RegistryTableColumn<A2AAgentCard>[];
}>();

const workspace = defineModel<string>('workspace', { default: '' });
const capability = defineModel<string>('capability', { default: '' });

watch(workspace, (v) => {
  if (v == null) workspace.value = '';
});
watch(capability, (v) => {
  if (v == null) capability.value = '';
});

const emit = defineEmits<{
  discover: [];
  tryInvoke: [payload: { card: A2AAgentCard; capability: string }];
}>();

const { t } = useI18n();
const $q = useQuasar();

const page = ref(1);
const pageSize = ref(10);
const pageMax = computed(() => Math.max(1, Math.ceil(props.agents.length / pageSize.value)));
watch(pageMax, (max) => {
  if (page.value > max) page.value = max;
});
const pagedRows = computed(() => {
  const start = (page.value - 1) * pageSize.value;
  return props.agents.slice(start, start + pageSize.value);
});

function resetFilters() {
  workspace.value = '';
  capability.value = '';
  page.value = 1;
  emit('discover');
}

function onDiscover() {
  page.value = 1;
  emit('discover');
}

async function copyEndpoint(url: string) {
  if (!url) return;
  try {
    await copyToClipboard(url);
    $q.notify({ type: 'positive', message: t('connect.common.copied'), timeout: 1500 });
  } catch {
    $q.notify({ type: 'negative', message: '复制失败' });
  }
}
</script>
