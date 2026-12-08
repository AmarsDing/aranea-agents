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
      <q-toggle v-model="checkHealth" dense label="主动探测健康" />
      <template #actions>
        <q-btn flat dense round icon="restart_alt" :aria-label="t('connect.common.clearFilter')" @click="resetFilters">
          <q-tooltip>{{ t('connect.common.clearFilter') }}</q-tooltip>
        </q-btn>
        <q-btn
          color="primary"
          unelevated
          dense
          no-caps
          icon="hub"
          label="刷新端点"
          :loading="loading"
          @click="onDiscover"
        />
      </template>
    </AppPageToolbar>

    <AppRegistryTable
      :rows="pagedRows"
      :columns="columns"
      :row-key="(row: A2AGatewayEntry) => row.registry_id || `${row.source}:${row.card?.agent_id ?? ''}`"
      :loading="loading"
      hide-pagination
      :pagination="{ rowsPerPage: 0 }"
      :no-data-label="t('connect.common.noMatch')"
    >
      <template #body-cell-source="slotProps">
        <q-td :props="slotProps">
          <span
            class="a2a-source-tag"
            :class="slotProps.row.source === 'local' ? 'a2a-source-tag--local' : 'a2a-source-tag--remote'"
          >
            <q-icon :name="slotProps.row.source === 'local' ? 'dns' : 'cloud'" size="13px" aria-hidden="true" />
            {{ slotProps.row.source === 'local' ? t('connect.a2a.sourceLocal') : t('connect.a2a.sourceRemote') }}
          </span>
        </q-td>
      </template>
      <template #body-cell-display_name="slotProps">
        <q-td :props="slotProps">
          <div class="app-registry-cell-primary ellipsis">
            {{ slotProps.row.card?.display_name || slotProps.row.card?.agent_id || '—' }}
          </div>
          <div class="a2a-cell-sub cx-num ellipsis">{{ slotProps.row.card?.agent_id || '—' }}</div>
        </q-td>
      </template>
      <template #body-cell-workspace="slotProps">
        <q-td :props="slotProps">
          <span class="app-registry-cell-sub cx-num ellipsis">{{ slotProps.row.card?.workspace || 'default' }}</span>
        </q-td>
      </template>
      <template #body-cell-capabilities="slotProps">
        <q-td :props="slotProps">
          <div v-if="(slotProps.row.card?.capabilities ?? []).length" class="app-registry-chip-wrap">
            <button
              v-for="c in slotProps.row.card?.capabilities ?? []"
              :key="c.name"
              type="button"
              class="a2a-cap-chip cx-num"
              @click="emit('tryInvoke', { card: slotProps.row.card, capability: c.name })"
            >
              {{ c.name }}
              <q-tooltip max-width="280px">{{ c.description || c.name }} · 点击前往试调用</q-tooltip>
            </button>
          </div>
          <span v-else class="cx-inspect__empty">—</span>
        </q-td>
      </template>
      <template #body-cell-healthy="slotProps">
        <q-td :props="slotProps">
          <AppStatusChip :status="slotProps.row.healthy ? 'healthy' : 'unhealthy'" />
        </q-td>
      </template>
      <template #body-cell-endpoint_url="slotProps">
        <q-td :props="slotProps">
          <AppRegistryHoverTip
            v-if="slotProps.row.endpoint_url || slotProps.row.remote_url"
            :text="slotProps.row.endpoint_url || slotProps.row.remote_url"
            empty-label="暂无 URL"
          >
            <span class="app-registry-cell-sub cx-num ellipsis">{{
              slotProps.row.endpoint_url || slotProps.row.remote_url || '—'
            }}</span>
          </AppRegistryHoverTip>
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
              @click="copyEndpoint(slotProps.row.endpoint_url || slotProps.row.remote_url)"
            >
              <q-tooltip>{{ t('connect.a2a.copyEndpoint') }}</q-tooltip>
            </q-btn>
            <q-btn
              flat
              dense
              round
              color="primary"
              icon="play_arrow"
              :aria-label="t('connect.a2a.tryInvoke')"
              @click="
                emit('tryInvoke', {
                  card: slotProps.row.card,
                  capability: slotProps.row.card?.capabilities?.[0]?.name ?? '',
                })
              "
            >
              <q-tooltip>{{ t('connect.a2a.tryInvoke') }}</q-tooltip>
            </q-btn>
          </div>
        </q-td>
      </template>
    </AppRegistryTable>

    <AppRegistryPagination
      v-if="entries.length > 0"
      v-model:page="page"
      v-model:page-size="pageSize"
      :page-max="pageMax"
      :total="entries.length"
      :loading="loading"
      label="个端点"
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
import AppRegistryHoverTip from '../layout/AppRegistryHoverTip.vue';
import AppStatusChip from '../common/AppStatusChip.vue';
import type { A2AAgentCard, A2AGatewayEntry } from '../../features/a2a/types';
import type { RegistryTableColumn } from '../../features/ui/registryTableColumns';

const props = defineProps<{
  entries: A2AGatewayEntry[];
  loading: boolean;
  columns: RegistryTableColumn<A2AGatewayEntry>[];
}>();

const workspace = defineModel<string>('workspace', { default: '' });
const capability = defineModel<string>('capability', { default: '' });
const checkHealth = defineModel<boolean>('checkHealth', { default: false });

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
const pageMax = computed(() => Math.max(1, Math.ceil(props.entries.length / pageSize.value)));
watch(pageMax, (max) => {
  if (page.value > max) page.value = max;
});
const pagedRows = computed(() => {
  const start = (page.value - 1) * pageSize.value;
  return props.entries.slice(start, start + pageSize.value);
});

function resetFilters() {
  workspace.value = '';
  capability.value = '';
  checkHealth.value = false;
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
