<template>
  <AppDialog
    :model-value="modelValue"
    :title="t('cap.mcp.grant.title')"
    :subtitle="t('cap.mcp.grant.subtitle')"
    icon="bolt"
    size="sm"
    :persistent="saving"
    :loading="saving"
    @update:model-value="emit('update:modelValue', $event)"
  >
    <div class="mcp-grant">
      <q-input
        v-model="keyword"
        dense
        outlined
        clearable
        debounce="150"
        :placeholder="t('cap.mcp.grant.searchPlaceholder')"
        :aria-label="t('cap.mcp.grant.searchPlaceholder')"
      >
        <template #prepend><q-icon name="search" size="18px" /></template>
      </q-input>

      <div class="mcp-grant__bar">
        <span class="mcp-grant__count">{{ t('cap.mcp.grant.selectedCount', { n: selectedIds.length }) }}</span>
        <div class="mcp-grant__bar-actions">
          <q-btn
            flat
            dense
            no-caps
            size="sm"
            color="primary"
            :label="t('cap.mcp.grant.selectAll')"
            :disable="loadingAgents || !filteredAgents.length"
            @click="selectVisible"
          />
          <q-btn
            flat
            dense
            no-caps
            size="sm"
            :label="t('cap.mcp.grant.clearAll')"
            :disable="loadingAgents || !selectedIds.length"
            @click="selectedIds = []"
          />
        </div>
      </div>

      <div v-if="loadingAgents" class="mcp-grant__loading">
        <q-spinner color="primary" size="24px" />
      </div>
      <div v-else-if="!filteredAgents.length" class="mcp-grant__empty">
        {{ t('cap.mcp.grant.empty') }}
      </div>
      <div v-else class="mcp-grant__list" role="group" :aria-label="t('cap.mcp.grant.title')">
        <label
          v-for="agent in filteredAgents"
          :key="agent.id"
          class="mcp-grant__item"
          :class="{ 'mcp-grant__item--checked': selectedSet.has(agent.id) }"
        >
          <q-checkbox
            :model-value="selectedSet.has(agent.id)"
            dense
            color="primary"
            @update:model-value="toggleAgent(agent.id, Boolean($event))"
          />
          <div class="mcp-grant__info">
            <div class="mcp-grant__name-row">
              <span class="mcp-grant__name">{{ agent.display_name || agent.agent_key }}</span>
              <span v-if="isSpirit(agent)" class="mcp-grant__badge">{{ t('cap.mcp.grant.spiritBadge') }}</span>
            </div>
            <span class="mcp-grant__key">{{ agent.agent_key }}</span>
          </div>
        </label>
      </div>
    </div>

    <template #actions>
      <q-btn
        flat
        no-caps
        :label="t('cap.mcp.grant.cancel')"
        :disable="saving"
        @click="emit('update:modelValue', false)"
      />
      <q-btn
        unelevated
        no-caps
        color="primary"
        icon="bolt"
        data-test="mcp-grant-confirm"
        :loading="saving"
        :disable="loadingAgents || selectedIds.length === 0"
        :label="t('cap.mcp.grant.confirm', { n: selectedIds.length })"
        @click="submitGrant"
      />
    </template>
  </AppDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useQuasar } from 'quasar';
import { useI18n } from 'vue-i18n';
import AppDialog from '../../components/common/AppDialog.vue';
import { listAgents } from '../agents/api';
import type { Agent } from '../agents/types';
import { SPIRIT_AGENT_KEY } from '../spirit/types';
import { useToolsStore } from '../../stores/tools';
import { parseKratosApiError } from '../../utils/kratosError';

const props = defineProps<{
  modelValue: boolean;
}>();

const emit = defineEmits<{
  'update:modelValue': [value: boolean];
  granted: [];
}>();

const $q = useQuasar();
const { t } = useI18n();
const toolsStore = useToolsStore();

const loadingAgents = ref(false);
const saving = ref(false);
const keyword = ref('');
const agents = ref<Agent[]>([]);
const selectedIds = ref<string[]>([]);

const selectedSet = computed(() => new Set(selectedIds.value));

function isSpirit(agent: Agent): boolean {
  return agent.agent_key === SPIRIT_AGENT_KEY || agent.id === SPIRIT_AGENT_KEY;
}

const sortedAgents = computed(() =>
  [...agents.value]
    .filter((a) => !a.deleted_at)
    .sort(
      (a, b) =>
        Number(isSpirit(b)) - Number(isSpirit(a)) ||
        (a.display_name || a.agent_key).localeCompare(b.display_name || b.agent_key),
    ),
);

const filteredAgents = computed(() => {
  const kw = keyword.value.trim().toLowerCase();
  if (!kw) return sortedAgents.value;
  return sortedAgents.value.filter(
    (a) => (a.display_name || '').toLowerCase().includes(kw) || a.agent_key.toLowerCase().includes(kw),
  );
});

async function loadAgentList() {
  loadingAgents.value = true;
  keyword.value = '';
  try {
    const list = await listAgents({ limit: 200 });
    agents.value = list;
    const spirit = list.find((a) => isSpirit(a) && !a.deleted_at);
    selectedIds.value = spirit ? [spirit.id] : [];
  } catch (err) {
    agents.value = [];
    selectedIds.value = [];
    $q.notify({
      type: 'negative',
      message: parseKratosApiError(err).message || t('cap.mcp.grant.loadFailed'),
    });
  } finally {
    loadingAgents.value = false;
  }
}

watch(
  () => props.modelValue,
  (open) => {
    if (open) void loadAgentList();
  },
  { immediate: true },
);

function toggleAgent(id: string, checked: boolean) {
  const next = new Set(selectedIds.value);
  if (checked) next.add(id);
  else next.delete(id);
  selectedIds.value = [...next];
}

function selectVisible() {
  const next = new Set(selectedIds.value);
  for (const a of filteredAgents.value) next.add(a.id);
  selectedIds.value = [...next];
}

async function submitGrant() {
  if (!selectedIds.value.length || saving.value) return;
  saving.value = true;
  try {
    const results = await Promise.allSettled(
      selectedIds.value.map((agentId) =>
        toolsStore.saveOverride({
          tool_id: 'mcp_broker',
          agent_id: agentId,
          enabled: true,
          mode: 'allow',
          requires_confirmation: false,
          config_override_json: '{}',
        }),
      ),
    );
    const ok = results.filter((r) => r.status === 'fulfilled').length;
    const fail = results.length - ok;
    if (ok > 0) {
      $q.notify({
        type: fail > 0 ? 'warning' : 'positive',
        message: fail > 0 ? t('cap.mcp.grant.partialToast', { ok, fail }) : t('cap.mcp.grant.successToast', { n: ok }),
      });
      emit('granted');
      if (fail === 0) {
        emit('update:modelValue', false);
      }
    } else {
      const firstErr = results.find((r) => r.status === 'rejected');
      $q.notify({
        type: 'negative',
        message:
          (firstErr?.status === 'rejected' && parseKratosApiError(firstErr.reason).message) ||
          t('toolsPage.agentTools.saveFailed'),
      });
    }
  } finally {
    saving.value = false;
  }
}
</script>

<style scoped lang="sass">
.mcp-grant
  display: grid
  gap: var(--nt-space-3)

.mcp-grant__bar
  display: flex
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-2)

.mcp-grant__count
  font-size: var(--nt-fs-caption)
  color: var(--nt-text-2)

.mcp-grant__bar-actions
  display: flex
  align-items: center
  gap: var(--nt-space-1)

.mcp-grant__loading,
.mcp-grant__empty
  display: grid
  place-items: center
  min-height: 120px
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)

.mcp-grant__list
  display: grid
  gap: var(--nt-space-2)
  max-height: 320px
  overflow-y: auto
  padding-inline-end: var(--nt-space-1)

.mcp-grant__item
  display: flex
  align-items: center
  gap: var(--nt-space-3)
  min-height: 44px
  padding: var(--nt-space-2) var(--nt-space-3)
  border-radius: var(--nt-radius-m)
  border: 1px solid var(--nt-border-1)
  background: var(--nt-data-bg)
  cursor: pointer
  transition: border-color var(--nt-transition), background-color var(--nt-transition)
  &:hover
    background: var(--nt-bg-2)
    border-color: var(--nt-border-2)
  &--checked
    background: var(--nt-bg-2)
    border-color: var(--nt-accent-border)

.mcp-grant__info
  display: grid
  min-width: 0
  flex: 1

.mcp-grant__name-row
  display: flex
  align-items: center
  gap: var(--nt-space-2)
  min-width: 0

.mcp-grant__name
  color: var(--nt-text-0)
  font-size: var(--nt-fs-panel)
  font-weight: 500
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap

.mcp-grant__badge
  padding: 2px var(--nt-space-2)
  border-radius: var(--nt-radius-pill)
  background: var(--nt-bg-3)
  color: var(--nt-accent)
  font-size: var(--nt-fs-micro)
  white-space: nowrap

.mcp-grant__key
  color: var(--nt-text-2)
  font-family: var(--nt-font-mono, monospace)
  font-size: var(--nt-fs-micro)
</style>
