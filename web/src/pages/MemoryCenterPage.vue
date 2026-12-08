<template>
  <!--
    AI 底座 › 能力 › 记忆。2026-12-07 重设计：全页一行工具栏（左视图、右「看谁的」+ 搜索 + 记一条 + 刷新），
    下面是五个视图之一。设计与取舍见 docs/aranea-agents/design/2026-12-07-记忆页重设计方案.md。
  -->
  <q-page class="app-standard-page mem-page" :style-fn="fillViewport">
    <div class="mem-bar">
      <div class="mem-seg" role="tablist" :aria-label="t('memoryPage.views.label')">
        <button
          v-for="v in views"
          :key="v.name"
          type="button"
          role="tab"
          :aria-label="v.label"
          :aria-selected="page.tab === v.name"
          :class="{ 'mem-seg__on': page.tab === v.name }"
          @click="page.goTo(v.name)"
        >
          <q-icon :name="v.icon" size="16px" aria-hidden="true" />
          <span>{{ v.label }}</span>
          <span v-if="v.badge" class="mem-badge mem-num">{{ v.badge }}</span>
          <q-tooltip :delay="500">{{ v.label }}：{{ v.tip }}</q-tooltip>
        </button>
      </div>
      <span class="mem-bar__sp" />
      <q-select
        :model-value="page.selectedAgentId"
        class="mem-pick"
        dense
        outlined
        emit-value
        map-options
        use-input
        hide-selected
        fill-input
        input-debounce="0"
        options-dense
        :placeholder="page.selectedAgentId ? '' : t('memoryPage.toolbar.pickAgent')"
        :aria-label="t('memoryPage.toolbar.pickAgent')"
        :options="agentPickOptions"
        @filter="onAgentFilter"
        @update:model-value="page.selectedAgentId = $event as string | null"
      >
        <template #prepend><q-icon name="smart_toy" size="18px" /></template>
        <template #append>
          <span v-if="page.selectedAgentId" class="mem-pick__sum">{{ agentSummary }}</span>
        </template>
        <template #option="scope">
          <q-item v-bind="scope.itemProps" dense>
            <q-item-section>{{ scope.opt.label }}</q-item-section>
            <q-item-section v-if="scope.opt.count" side class="mem-num">{{ scope.opt.count }}</q-item-section>
          </q-item>
        </template>
        <template #no-option>
          <q-item dense>
            <q-item-section class="text-caption">{{ t('memoryPage.toolbar.noAgentMatch') }}</q-item-section>
          </q-item>
        </template>
      </q-select>
      <q-input
        ref="searchRef"
        :model-value="page.library.keyword"
        class="mem-find"
        dense
        outlined
        clearable
        :placeholder="t('memoryPage.toolbar.search')"
        :aria-label="t('memoryPage.toolbar.search')"
        @update:model-value="onSearch"
      >
        <template #prepend><q-icon name="search" size="18px" /></template>
        <template #append><kbd class="mem-kbd">/</kbd></template>
      </q-input>
      <q-btn
        unelevated
        dense
        no-caps
        class="mem-btn"
        color="primary"
        icon="add"
        :label="t('memoryPage.toolbar.create')"
        :disable="!page.selectedAgentId"
        @click="page.openCreate()"
      />
      <q-btn
        flat
        dense
        round
        icon="refresh"
        :aria-label="t('memoryPage.toolbar.refresh')"
        :loading="page.loadingAgents"
        @click="page.loadAll()"
      >
        <q-tooltip>{{ t('memoryPage.toolbar.refresh') }}</q-tooltip>
      </q-btn>
    </div>

    <AppStatePanel v-if="page.forbidden" variant="forbidden" />
    <AppStatePanel
      v-else-if="page.error && !page.agents.length"
      variant="error"
      :description="page.error"
      :action-label="t('memoryPage.common.retry')"
      action-icon="refresh"
      @action="page.loadAll()"
    />
    <div
      v-else-if="!page.selectedAgentId && !page.loadingAgents"
      class="mem-card mem-card--auto mem-empty mem-empty--center"
    >
      {{ t('memoryPage.common.noAgent') }}
    </div>
    <template v-else>
      <MemoryOverviewView v-if="page.tab === 'overview'" />
      <MemoryLibraryView v-else-if="page.tab === 'library'" />
      <MemoryInboxView v-else-if="page.tab === 'inbox'" />
      <MemoryRecallView v-else-if="page.tab === 'recall'" />
      <MemoryOpsView v-else-if="page.tab === 'ops' && page.isPlatformAdmin" />
    </template>

    <MemoryEditDialog
      v-model:open="page.editDialog.open"
      :mode="page.editDialog.mode"
      :initial="page.editDialog.fact?.statement ?? ''"
      :agent-name="page.selectedAgentName"
      :saving="page.library.acting"
      @refine="page.submitRefine"
      @create="page.submitCreate"
    />
    <MemorySagaDrawer
      v-model="page.trust.cascadeSagaDrawerOpen"
      :loading="page.trust.loadingCascadeSaga"
      :steps="page.trust.sagaSteps"
    />
  </q-page>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, provide, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import type { QInput } from 'quasar';
import AppStatePanel from '../components/common/AppStatePanel.vue';
import { createMemoryPageContext, MEMORY_PAGE_KEY } from '../features/memory/useMemoryCenterPage';
import { annotateAgentOptions } from '../features/memory/memoryFootprint';
import MemoryOverviewView from '../features/memory/overview/MemoryOverviewView.vue';
import MemoryLibraryView from '../features/memory/library/MemoryLibraryView.vue';
import MemoryInboxView from '../features/memory/inbox/MemoryInboxView.vue';
import MemoryRecallView from '../features/memory/recall/MemoryRecallView.vue';
import MemoryOpsView from '../features/memory/ops/MemoryOpsView.vue';
import MemoryEditDialog from '../features/memory/library/MemoryEditDialog.vue';
import MemorySagaDrawer from '../features/memory/MemorySagaDrawer.vue';

const { t } = useI18n();
const page = createMemoryPageContext();
provide(MEMORY_PAGE_KEY, page);

/** 页面占满内容区，各视图在自己的卡片里滚动（1440×900 一屏放下概览）。 */
function fillViewport(offset: number, height: number) {
  return { height: `${height - offset}px` };
}

const views = computed(() => {
  const list = [
    {
      name: 'overview',
      icon: 'person_outline',
      label: t('memoryPage.views.overview'),
      tip: t('memoryPage.views.overviewTip'),
      badge: 0,
    },
    {
      name: 'library',
      icon: 'layers',
      label: t('memoryPage.views.library'),
      tip: t('memoryPage.views.libraryTip'),
      badge: 0,
    },
    {
      name: 'inbox',
      icon: 'inbox',
      label: t('memoryPage.views.inbox'),
      tip: t('memoryPage.views.inboxTip'),
      badge: page.inboxCount,
    },
    {
      name: 'recall',
      icon: 'manage_search',
      label: t('memoryPage.views.recall'),
      tip: t('memoryPage.views.recallTip'),
      badge: 0,
    },
  ];
  if (page.isPlatformAdmin) {
    list.push({
      name: 'ops',
      icon: 'monitor_heart',
      label: t('memoryPage.views.ops'),
      tip: t('memoryPage.views.opsTip'),
      badge: 0,
    });
  }
  return list;
});

// ——— 看谁的记忆：输入即过滤（Agent 有几百个），有记忆的排前面并标条数 ———
const agentNeedle = ref('');
const agentPickOptions = computed(() => {
  // 有记忆的排前面；条数单独放在选项右边，输入框里只显示名字
  const counts = new Map(page.footprint.agents.map((a) => [a.agent_id, a.facts + a.episodes]));
  const all = annotateAgentOptions(page.agentOptions, page.footprint, () => '').map((o) => ({
    value: o.value,
    label: page.agentOptions.find((x) => x.value === o.value)?.label ?? o.label,
    count: counts.get(o.value) ?? 0,
  }));
  const kw = agentNeedle.value.trim().toLowerCase();
  return kw ? all.filter((o) => o.label.toLowerCase().includes(kw)) : all;
});
function onAgentFilter(val: string, update: (fn: () => void) => void) {
  update(() => {
    agentNeedle.value = val;
  });
}
const agentSummary = computed(() =>
  page.inboxCount
    ? t('memoryPage.toolbar.agentSummary', { facts: page.overview.activeTotal, pending: page.inboxCount })
    : t('memoryPage.toolbar.agentSummaryNoPending', { facts: page.overview.activeTotal }),
);

// ——— 搜记忆：输入后切到记忆库列表 ———
const searchRef = ref<QInput | null>(null);
function onSearch(value: string | number | null) {
  page.library.keyword = String(value ?? '');
  if (page.library.keyword && (page.tab !== 'library' || page.libraryDisplay !== 'list')) page.goTo('library');
}
function onSlash(e: KeyboardEvent) {
  if (e.key !== '/' || e.ctrlKey || e.metaKey || e.altKey) return;
  const target = e.target as HTMLElement | null;
  if (target && (target.closest('input, textarea, [contenteditable="true"]') || document.querySelector('.q-dialog')))
    return;
  e.preventDefault();
  searchRef.value?.focus();
}
onMounted(() => window.addEventListener('keydown', onSlash));
onBeforeUnmount(() => window.removeEventListener('keydown', onSlash));
</script>
