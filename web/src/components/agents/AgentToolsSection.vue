<template>
  <div class="tool-overrides">
    <div class="tool-overrides__toolbar">
      <q-input
        v-model="search"
        dense
        outlined
        clearable
        debounce="120"
        :placeholder="$t('agentSettings.toolOverrideSearchPlaceholder')"
        class="tool-overrides__search"
      >
        <template #prepend>
          <q-icon name="search" />
        </template>
      </q-input>
      <q-select
        v-model="groupFilter"
        dense
        outlined
        emit-value
        map-options
        :options="groupFilterOptions"
        :label="$t('toolsPage.agentTools.filterGroup')"
        class="tool-overrides__filter"
      />
      <q-select
        v-model="stateFilter"
        dense
        outlined
        emit-value
        map-options
        :options="stateFilterOptions"
        :label="$t('toolsPage.agentTools.filterState')"
        class="tool-overrides__filter"
      />
      <q-toggle v-model="onlyOverridden" dense :label="$t('toolsPage.agentTools.onlyOverridden')" />
      <q-space />
      <span v-if="overriddenCount" class="tool-overrides__count">
        {{ $t('toolsPage.agentTools.overriddenBadge', { count: overriddenCount }) }}
      </span>
      <q-btn
        v-if="groupedRows.length > 1 && !hasActiveFilter"
        flat
        dense
        round
        size="sm"
        :icon="allCollapsed ? 'unfold_more' : 'unfold_less'"
        :aria-label="allCollapsed ? $t('toolsPage.agentTools.expandAll') : $t('toolsPage.agentTools.collapseAll')"
        @click="toggleAllGroups()"
      >
        <q-tooltip>{{
          allCollapsed ? $t('toolsPage.agentTools.expandAll') : $t('toolsPage.agentTools.collapseAll')
        }}</q-tooltip>
      </q-btn>
      <q-btn
        flat
        dense
        no-caps
        icon="refresh"
        :label="$t('common.refresh')"
        :loading="refreshing"
        @click="reload({ refreshCatalog: true })"
      />
    </div>

    <q-banner v-if="!toolsEnabled" rounded class="settings-warning-banner">
      {{ $t('toolsPage.agentTools.masterOff') }}
    </q-banner>

    <div v-if="loading && !groupedRows.length" class="tool-overrides__loading">
      <q-spinner-dots size="28px" />
    </div>
    <div v-else-if="!groupedRows.length" class="tool-overrides__empty">
      {{ $t('toolsPage.agentTools.empty') }}
    </div>

    <div v-else class="tool-overrides__groups">
      <section v-for="group in groupedRows" :key="group.category" class="tool-group">
        <button
          type="button"
          class="tool-group__head"
          :aria-expanded="!isGroupCollapsed(group.category)"
          @click="toggleGroup(group.category)"
        >
          <span class="material-icons tool-group__chev" aria-hidden="true">{{
            isGroupCollapsed(group.category) ? 'chevron_right' : 'expand_more'
          }}</span>
          <span class="tool-group__name">{{ group.category }}</span>
          <span class="tool-group__meta">
            {{ $t('toolsPage.agentTools.groupSummary', { count: group.rows.length }) }}
          </span>
          <span v-if="group.overriddenCount" class="tool-group__overridden">
            {{ $t('toolsPage.agentTools.overriddenBadge', { count: group.overriddenCount }) }}
          </span>
        </button>
        <ul v-if="!isGroupCollapsed(group.category)" class="tool-group__list">
          <li
            v-for="row in group.rows"
            :key="row.tool_key"
            class="tool-row"
            :class="{ 'tool-row--overridden': Boolean(row.override) }"
          >
            <span
              class="tool-row__state"
              :class="row.effective_state === 'allowed' ? 'is-allowed' : 'is-denied'"
              :title="row.reason || effectiveStateLabel(row.effective_state)"
            />
            <div class="tool-row__main">
              <span class="tool-row__key" :title="row.tool_key">{{ row.tool_key }}</span>
              <span class="tool-row__name" :title="row.display_name">{{ row.display_name }}</span>
            </div>
            <div class="tool-row__controls">
              <q-spinner v-if="pendingKeys.has(row.tool_key)" size="18px" color="primary" />
              <template v-else>
                <div class="tool-row__mode" role="group" :aria-label="row.tool_key">
                  <button
                    v-for="opt in modeSegOptions"
                    :key="opt.value"
                    type="button"
                    class="tool-row__mode-btn"
                    :class="[
                      `tool-row__mode-btn--${opt.value}`,
                      { 'is-active': (row.override?.mode ?? 'inherit') === opt.value },
                    ]"
                    :aria-pressed="(row.override?.mode ?? 'inherit') === opt.value"
                    @click="quickSetMode(row, opt.value)"
                  >
                    {{ opt.label }}
                  </button>
                </div>
                <button
                  v-if="row.catalog_requires_confirmation"
                  type="button"
                  class="tool-row__icon-btn tool-row__icon-btn--warn is-locked"
                  :title="$t('toolsPage.agentTools.confirmLockedHint')"
                  :aria-label="$t('toolsPage.agentTools.confirmLockedHint')"
                >
                  <span class="material-icons tool-row__ic" aria-hidden="true">lock</span>
                </button>
                <button
                  v-else
                  type="button"
                  class="tool-row__icon-btn"
                  :class="row.effective_requires_confirmation ? 'tool-row__icon-btn--warn' : 'tool-row__confirm--off'"
                  :title="$t('toolsPage.agentTools.requiresConfirmation')"
                  :aria-label="$t('toolsPage.agentTools.requiresConfirmation')"
                  :aria-pressed="row.effective_requires_confirmation"
                  @click="quickToggleConfirm(row)"
                >
                  <span class="material-icons tool-row__ic" aria-hidden="true">warning</span>
                </button>
                <button
                  type="button"
                  class="tool-row__icon-btn"
                  :title="row.override ? $t('toolsPage.agentTools.editOverride') : $t('toolsPage.agentTools.addOverride')"
                  :aria-label="row.override ? $t('toolsPage.agentTools.editOverride') : $t('toolsPage.agentTools.addOverride')"
                  @click="openEditor(row)"
                >
                  <span class="material-icons tool-row__ic" aria-hidden="true">tune</span>
                </button>
              </template>
            </div>
          </li>
        </ul>
      </section>
    </div>

    <agent-tool-override-editor-dialog
      :open="editorOpen"
      :editing="Boolean(editingRow?.override)"
      :saving="saving"
      :row="editingRow"
      :form="form"
      :mode-options="modeOptions"
      @update:open="editorOpen = $event"
      @update:form="form = $event"
      @save="saveOverride()"
      @remove="onEditorRemove()"
    />

    <app-dialog
      :model-value="confirmRemoveOpen"
      :title="$t('toolsPage.agentTools.removeTitle')"
      icon="delete_outline"
      size="sm"
      persistent
      @update:model-value="cancelRemoveOverride()"
    >
      <p class="text-body2 q-mb-none">
        {{ $t('toolsPage.agentTools.removeMessage', { key: pendingRemoveRow?.tool_key }) }}
      </p>
      <template #actions>
        <q-btn flat rounded no-caps :label="$t('common.cancel')" @click="cancelRemoveOverride()" />
        <q-btn color="negative" rounded unelevated no-caps :label="$t('common.delete')" @click="confirmRemoveOverride()" />
      </template>
    </app-dialog>
  </div>
</template>

<script setup lang="ts">
// Container: Agent 设置「工具覆盖」分区；编排 useAgentToolOverrides，行内快捷操作点击即存。
// 性能关键：每行采用原生 button + material-icons（零 Quasar 组件实例开销），配合分组按需挂载（v-if）与大列表默认折叠。
import { computed, ref, toRef, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import AgentToolOverrideEditorDialog from './AgentToolOverrideEditorDialog.vue';
import AppDialog from '../common/AppDialog.vue';
import { useAgentToolOverrides } from '../../features/agents/useAgentToolOverrides';

const props = defineProps<{
  agentId: string;
}>();

const { t } = useI18n();

const {
  loading,
  refreshing,
  saving,
  toolsEnabled,
  rows,
  search,
  stateFilter,
  groupFilter,
  onlyOverridden,
  groupedRows,
  groupOptions,
  overriddenCount,
  pendingKeys,
  editorOpen,
  editingRow,
  confirmRemoveOpen,
  pendingRemoveRow,
  form,
  modeOptions,
  effectiveStateLabel,
  reload,
  openEditor,
  saveOverride,
  quickSetMode,
  quickToggleConfirm,
  requestRemoveOverride,
  confirmRemoveOverride,
  cancelRemoveOverride,
} = useAgentToolOverrides(toRef(props, 'agentId'));

/** 工具总数超过此阈值时，首次加载默认仅展开含覆盖的分组（或首组），避免一次展开数百行。 */
const AUTO_COLLAPSE_ROW_THRESHOLD = 24;

/** 分组折叠为纯 UI 状态，保留在容器本地。 */
const collapsed = ref<Set<string>>(new Set());
let foldInitializedForAgent = '';

const hasActiveFilter = computed(() =>
  Boolean(String(search.value ?? '').trim() || stateFilter.value || groupFilter.value || onlyOverridden.value),
);

// 首次加载完当前 Agent 的工具清单时，按总量决定默认折叠态；切换 Agent 时重新初始化。
watch(
  [() => props.agentId, groupedRows],
  ([id, groups]) => {
    if (!id || !groups.length) return;
    if (foldInitializedForAgent === id) return;
    foldInitializedForAgent = id;
    if (rows.value.length <= AUTO_COLLAPSE_ROW_THRESHOLD) {
      collapsed.value = new Set();
      return;
    }
    const next = new Set<string>();
    const hasAnyOverride = groups.some((g) => g.overriddenCount > 0);
    groups.forEach((g, idx) => {
      const keepOpen = hasAnyOverride ? g.overriddenCount > 0 : idx === 0;
      if (!keepOpen) next.add(g.category);
    });
    collapsed.value = next;
  },
  { immediate: true },
);

function isGroupCollapsed(category: string): boolean {
  if (hasActiveFilter.value) return false;
  return collapsed.value.has(category);
}

function toggleGroup(category: string) {
  const next = new Set(collapsed.value);
  if (next.has(category)) next.delete(category);
  else next.add(category);
  collapsed.value = next;
}

const allCollapsed = computed(
  () => groupedRows.value.length > 0 && groupedRows.value.every((g) => collapsed.value.has(g.category)),
);

function toggleAllGroups() {
  if (allCollapsed.value) {
    collapsed.value = new Set();
  } else {
    collapsed.value = new Set(groupedRows.value.map((g) => g.category));
  }
}

const modeSegOptions = computed(() => [
  { label: t('toolsPage.overrideMode.shortInherit'), value: 'inherit' },
  { label: t('toolsPage.overrideMode.shortAllow'), value: 'allow' },
  { label: t('toolsPage.overrideMode.shortDeny'), value: 'deny' },
]);

const stateFilterOptions = computed(() => [
  { label: t('toolsPage.agentTools.stateAll'), value: '' },
  { label: t('toolsPage.agentTools.stateAllowed'), value: 'allowed' },
  { label: t('toolsPage.agentTools.stateDenied'), value: 'denied' },
]);

const groupFilterOptions = computed(() => [
  { label: t('toolsPage.agentTools.stateAll'), value: '' },
  ...groupOptions.value,
]);

function onEditorRemove() {
  const row = editingRow.value;
  editorOpen.value = false;
  if (row) requestRemoveOverride(row);
}
</script>
