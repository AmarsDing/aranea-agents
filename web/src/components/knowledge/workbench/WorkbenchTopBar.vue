<template>
  <div class="kbv-panel kbv-bar" role="toolbar" :aria-label="t('kbView.toolbar.aria')">
    <!-- 库切换：全页只有这一处 -->
    <q-btn-dropdown
      flat
      dense
      no-caps
      class="kbv-bar__vault"
      :label="currentVaultName"
      :icon="currentVault?.vault_backend === 'team' ? 'groups' : 'inventory_2'"
      :aria-label="t('kbView.toolbar.vaultSwitch')"
    >
      <q-list dense class="kbv-menu">
        <q-item
          v-for="c in collections"
          :key="c.id"
          v-close-popup
          clickable
          :active="c.id === currentVaultId"
          @click="$emit('switch-vault', c.id)"
        >
          <q-item-section avatar>
            <q-icon :name="c.vault_backend === 'team' ? 'groups' : 'inventory_2'" size="18px" />
          </q-item-section>
          <q-item-section>{{ c.name || c.id }}</q-item-section>
          <q-item-section side>
            <span class="kbv-num">{{ c.document_count.toLocaleString('en-US') }}</span>
          </q-item-section>
        </q-item>
        <q-separator />
        <q-item v-close-popup clickable @click="$emit('create-vault')">
          <q-item-section avatar><q-icon name="add" size="18px" /></q-item-section>
          <q-item-section>{{ t('kbView.toolbar.newVault') }}</q-item-section>
        </q-item>
      </q-list>
    </q-btn-dropdown>

    <button
      v-if="currentVault"
      type="button"
      class="kbv-bar__sync"
      :data-state="syncState"
      @click="$emit('update:view', 'gov')"
    >
      <span class="kbv-dot" :class="`kbv-dot--${syncTone}`" />
      <span>{{ t(`kbView.toolbar.sync.${syncState}`) }}</span>
      <q-tooltip>{{ syncTooltip }}</q-tooltip>
    </button>

    <!-- 视图切换 -->
    <div class="kbv-seg kbv-seg--lg" role="tablist" :aria-label="t('kbView.toolbar.views')">
      <button
        v-for="v in VIEWS"
        :key="v.key"
        type="button"
        role="tab"
        :aria-selected="view === v.key"
        :class="{ 'kbv-seg__on': view === v.key }"
        :data-test="`kb-view-${v.key}`"
        @click="$emit('update:view', v.key)"
      >
        <q-icon :name="v.icon" size="14px" />
        <span class="kbv-bar__vlabel">{{ t(`kbView.toolbar.${v.key}`) }}</span>
        <span
          v-if="v.key === 'gov' && issueBadge > 0"
          class="kbv-badge"
          :aria-label="t('kbView.toolbar.govBadge', { n: issueBadge })"
        >
          {{ issueBadge > 99 ? '99+' : issueBadge }}
        </span>
      </button>
    </div>

    <span class="kbv-bar__sp" />

    <button
      type="button"
      class="kbv-bar__search"
      :aria-label="t('kbView.toolbar.search')"
      @click="$emit('open-search')"
    >
      <q-icon name="search" size="16px" />
      <span class="kbv-bar__search-text ellipsis">{{ t('kbView.toolbar.search') }}</span>
      <kbd class="kbv-kbd">Ctrl ⇧ F</kbd>
    </button>
    <q-btn
      flat
      dense
      no-caps
      icon="chat_bubble_outline"
      class="kbv-bar__btn"
      :aria-label="t('kbView.toolbar.ask')"
      @click="$emit('ask-vault')"
    >
      <span class="kbv-bar__blabel">{{ t('kbView.toolbar.ask') }}</span>
      <q-tooltip>{{ t('kbView.toolbar.askTip') }}</q-tooltip>
    </q-btn>
    <q-btn
      unelevated
      dense
      no-caps
      color="primary"
      icon="upload_file"
      class="kbv-bar__btn"
      :aria-label="t('kbView.toolbar.import')"
      @click="$emit('upload')"
    >
      <span class="kbv-bar__blabel">{{ t('kbView.toolbar.import') }}</span>
    </q-btn>
    <q-btn flat dense round icon="more_horiz" :aria-label="t('kbView.toolbar.more')">
      <q-tooltip>{{ t('kbView.toolbar.more') }}</q-tooltip>
      <q-menu auto-close>
        <q-list dense class="kbv-menu">
          <q-item clickable @click="$emit('new-note')">
            <q-item-section avatar><q-icon name="note_add" size="18px" /></q-item-section>
            <q-item-section>{{ t('kbView.toolbar.newNote') }}</q-item-section>
          </q-item>
          <q-item clickable @click="$emit('ingest-text')">
            <q-item-section avatar><q-icon name="content_paste" size="18px" /></q-item-section>
            <q-item-section>{{ t('kbView.toolbar.ingestText') }}</q-item-section>
          </q-item>
          <q-separator />
          <q-item clickable @click="$emit('open-command-palette')">
            <q-item-section avatar><q-icon name="terminal" size="18px" /></q-item-section>
            <q-item-section>{{ t('kbView.toolbar.commandPalette') }}</q-item-section>
            <q-item-section side><kbd class="kbv-kbd">Ctrl K</kbd></q-item-section>
          </q-item>
          <q-item clickable @click="$emit('open-quick-switcher')">
            <q-item-section avatar><q-icon name="bolt" size="18px" /></q-item-section>
            <q-item-section>{{ t('kbView.toolbar.quickSwitcher') }}</q-item-section>
            <q-item-section side><kbd class="kbv-kbd">Ctrl O</kbd></q-item-section>
          </q-item>
          <q-item clickable class="kbv-bar__drawer-item" @click="$emit('toggle-right-drawer')">
            <q-item-section avatar><q-icon name="view_sidebar" size="18px" /></q-item-section>
            <q-item-section>{{ t('kbView.toolbar.sidePanel') }}</q-item-section>
          </q-item>
        </q-list>
      </q-menu>
    </q-btn>
  </div>
</template>

<script setup lang="ts">
// 知识库页唯一的工具栏（2026-12-08 界面重设计）：库、同步状态、四个视图、搜索、主操作。
// 纯受控：视图由父组件持有；待审数量走 useReviewBadge（跟随当前库轮询，失败静默）。
import { computed, toRef } from 'vue';
import { useI18n } from 'vue-i18n';
import { useReviewBadge } from '../../../features/knowledge/useReviewBadge';
import type { KbView } from '../../../features/knowledge/kbViewUi';
import type { KnowledgeCollection } from '../../../features/knowledge/types';

const props = defineProps<{
  collections: KnowledgeCollection[];
  currentVaultId: string;
  view: KbView;
  /** 体检告警数（同步异常、解析失败等），和待审数加在一起显示在「治理」上。 */
  issueCount?: number;
}>();

defineEmits<{
  'switch-vault': [id: string];
  'update:view': [view: KbView];
  'create-vault': [];
  'open-search': [];
  'open-quick-switcher': [];
  'open-command-palette': [];
  'ask-vault': [];
  upload: [];
  'new-note': [];
  'ingest-text': [];
  'toggle-right-drawer': [];
}>();

const { t } = useI18n();

const VIEWS: { key: KbView; icon: string }[] = [
  { key: 'docs', icon: 'table_rows' },
  { key: 'graph', icon: 'layers' },
  { key: 'hit', icon: 'route' },
  { key: 'gov', icon: 'health_and_safety' },
];

const currentVault = computed(() => props.collections.find((c) => c.id === props.currentVaultId) ?? null);
const currentVaultName = computed(() => currentVault.value?.name ?? '—');

const { total: reviewTotal } = useReviewBadge(toRef(props, 'currentVaultId'));
const issueBadge = computed(() => (props.issueCount ?? 0) + (reviewTotal.value || 0));

const syncState = computed<'active' | 'unreachable' | 'error' | 'disabled'>(() => {
  const st = currentVault.value?.sync_state;
  return st === 'unreachable' || st === 'error' || st === 'disabled' ? st : 'active';
});
const syncTone = computed(() =>
  syncState.value === 'active' ? 'ok' : syncState.value === 'disabled' ? 'wait' : 'err',
);
const syncTooltip = computed(() => {
  const c = currentVault.value;
  if (!c) return '';
  if (syncState.value !== 'active') return t(`kbView.toolbar.syncTip.${syncState.value}`);
  return c.last_sync_at ? t('kbView.toolbar.lastSync', { time: c.last_sync_at }) : t('kbView.toolbar.syncTip.active');
});
</script>
