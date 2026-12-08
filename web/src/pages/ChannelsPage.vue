<template>
  <!-- Harness › 连接 › 通道：关键数（在线 / 异常 / 未连上 / 停用）→ 单行工具栏 → 构件卡 + 检视面板；无通道时按平台快速接入 -->
  <q-page class="app-standard-page cap-page channels-page">
    <AppStatePanel v-if="forbidden" variant="forbidden" />
    <AppStatePanel v-else-if="!loaded && loading" variant="loading" :rows="4" />
    <AppStatePanel
      v-else-if="error && !rows.length"
      variant="error"
      :description="error"
      :action-label="t('channelsPage.retry')"
      action-icon="refresh"
      @action="loadAll"
    />

    <!-- 空态：简洁引导 + 极速平台目录网格 -->
    <section v-else-if="!rows.length" class="ch-empty" :aria-label="t('connect.channels.guideTitle')">
      <header class="ch-empty__head">
        <div class="ch-empty__lead">
          <span class="ch-empty__icon" aria-hidden="true">
            <q-icon name="forum" size="20px" />
          </span>
          <div class="ch-empty__title-group">
            <div class="ch-empty__title-row">
              <h1 class="ch-empty__title">{{ t('connect.channels.guideTitle') }}</h1>
              <button type="button" class="app-hint-btn" :aria-label="t('channelEditor.fieldHelpAria')">
                <q-icon name="error_outline" size="15px" aria-hidden="true" />
                <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="380px">
                  {{ t('connect.channels.guideDesc') }}
                </q-tooltip>
              </button>
            </div>
            <ol class="ch-empty__steps" role="list">
              <li v-for="(step, idx) in guideSteps" :key="step.short" class="ch-empty__step">
                <span class="ch-empty__step-num cx-num">{{ idx + 1 }}</span>
                <span class="ch-empty__step-label">{{ step.short }}</span>
                <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="320px">
                  {{ step.detail }}
                </q-tooltip>
                <q-icon
                  v-if="idx < guideSteps.length - 1"
                  name="chevron_right"
                  size="14px"
                  class="ch-empty__step-sep"
                  aria-hidden="true"
                />
              </li>
            </ol>
          </div>
        </div>

        <div class="cap-bar__actions">
          <q-btn
            v-if="showLockdownPanel"
            flat
            dense
            no-caps
            icon="shield"
            :label="t('connect.channels.lockdownBtn')"
            @click="lockdownOpen = true"
          >
            <q-tooltip max-width="300px">{{ t('connect.channels.lockdownBtnTip') }}</q-tooltip>
          </q-btn>
          <q-btn
            flat
            dense
            round
            icon="refresh"
            :loading="loading"
            :aria-label="t('connect.common.refresh')"
            @click="loadAll"
          >
            <q-tooltip>{{ t('connect.common.refresh') }}</q-tooltip>
          </q-btn>
          <q-btn
            unelevated
            dense
            no-caps
            color="primary"
            icon="add"
            :label="t('connect.channels.create')"
            @click="openCreate()"
          />
        </div>
      </header>

      <div class="ch-empty__toolbar" role="search">
        <div class="cap-seg" role="group" :aria-label="t('connect.channels.guidePick')">
          <button type="button" :aria-pressed="emptyGroup === ''" @click="emptyGroup = ''">
            {{ t('connect.channels.allGroups') }}
            <span class="ch-seg-count cx-num">{{ catalog.length }}</span>
          </button>
          <button
            v-for="group in catalogGroups"
            :key="group.name"
            type="button"
            :aria-pressed="emptyGroup === group.name"
            @click="emptyGroup = group.name"
          >
            {{ group.name }}
            <span class="ch-seg-count cx-num">{{ group.items.length }}</span>
          </button>
        </div>
        <span class="cap-bar__spacer" />
        <q-input
          v-model="emptySearch"
          class="ch-empty__search"
          dense
          outlined
          clearable
          debounce="120"
          :placeholder="t('connect.channels.searchPlatform')"
          :aria-label="t('connect.channels.searchPlatform')"
        >
          <template #prepend><q-icon name="search" size="16px" /></template>
        </q-input>
      </div>

      <p v-if="!filteredCatalogGroups.length" class="cap-note cap-note--info">
        <q-icon name="filter_alt_off" size="16px" />
        <span class="cap-note__body">{{ t('connect.channels.emptyFilterPlatform') }}</span>
      </p>

      <div v-else class="ch-catalog-groups">
        <section v-for="group in filteredCatalogGroups" :key="group.name" class="ch-catalog-group">
          <div v-if="filteredCatalogGroups.length > 1" class="ch-catalog-group__head">
            <h2 class="ch-catalog-group__title">{{ group.name }}</h2>
            <span class="ch-catalog-group__count cx-num">{{ group.items.length }}</span>
            <span class="ch-catalog-group__line" aria-hidden="true" />
          </div>
          <div class="ch-pick-grid">
            <button
              v-for="item in group.items"
              :key="item.type"
              type="button"
              class="ch-pick"
              :class="{ 'ch-pick--disabled': !item.bundled }"
              :disabled="!item.bundled"
              @click="item.bundled && openCreate(item.type)"
            >
              <ChannelPlatformAvatar :type="item.type" :label="item.label" size="32px" />
              <span class="ch-pick__body">
                <span class="ch-pick__name-row">
                  <span class="ch-pick__name">{{ item.label }}</span>
                  <span v-if="!item.bundled" class="ch-pick__soon">{{ t('channelEditor.comingSoon') }}</span>
                </span>
                <span class="ch-pick__modes">
                  <span v-for="mode in item.receive_modes" :key="mode" class="ch-mode-chip" translate="no">
                    {{ mode }}
                  </span>
                </span>
              </span>
              <span v-if="item.bundled" class="ch-pick__cta" aria-hidden="true">
                <q-icon name="arrow_forward" size="15px" />
              </span>
            </button>
          </div>
        </section>
      </div>
    </section>

    <!-- 已有通道：关键数 → 单行工具栏 → 构件卡 + 检视面板 -->
    <template v-else>
      <AppStatePanel
        v-if="error"
        variant="partial"
        dense
        :description="error"
        :action-label="t('channelsPage.retry')"
        action-icon="refresh"
        @action="loadAll"
      />
      <CapStats
        :stats="stats"
        :label="t('connect.common.stripLabel')"
        :active="stateFilter"
        @pick="stateFilter = stateFilter === $event ? '' : $event"
      />
      <div class="cap-bar cap-bar--inline" role="search">
        <q-input
          v-model="search"
          class="cap-bar__search"
          dense
          outlined
          clearable
          debounce="150"
          :placeholder="t('connect.channels.search')"
          :aria-label="t('connect.channels.search')"
        >
          <template #prepend><q-icon name="search" size="18px" /></template>
        </q-input>
        <q-select
          v-model="typeFilter"
          dense
          outlined
          emit-value
          map-options
          options-dense
          :options="typeOptions"
          :aria-label="t('connect.channels.facts.platform')"
        />
        <span class="cap-bar__spacer" />
        <div class="cap-bar__actions">
          <span class="cap-bar__meta cx-num">{{
            t('connect.common.shownOf', { shown: total, total: rows.length })
          }}</span>
          <q-btn
            v-if="showLockdownPanel"
            flat
            dense
            no-caps
            icon="shield"
            :label="t('connect.channels.lockdownBtn')"
            @click="lockdownOpen = true"
          >
            <q-tooltip max-width="300px">{{ t('connect.channels.lockdownBtnTip') }}</q-tooltip>
          </q-btn>
          <q-btn
            flat
            dense
            round
            icon="refresh"
            :loading="loading"
            :aria-label="t('connect.common.refresh')"
            @click="loadAll"
          >
            <q-tooltip>{{ t('connect.common.refresh') }}</q-tooltip>
          </q-btn>
          <q-btn
            unelevated
            dense
            no-caps
            color="primary"
            icon="add"
            :label="t('connect.channels.create')"
            @click="openCreate()"
          />
        </div>
      </div>

      <div class="cx-workspace" :class="{ 'cx-workspace--inspecting': inspectorOpen }">
        <div class="cx-workspace__main">
          <p v-if="!pagedRows.length" class="cap-note cap-note--info">
            <q-icon name="filter_alt_off" size="16px" />
            <span class="cap-note__body">{{ t('connect.common.noMatch') }}</span>
          </p>
          <div v-else class="cap-grid">
            <CapCard
              v-for="row in pagedRows"
              :key="row.id"
              icon="forum"
              :code="row.key"
              :title="row.name"
              :description="channelMetadata(row).last_error_message || row.description"
              :status="statusOf(row)"
              :facts="cardFacts(row)"
              :tags="isChannelShared(row) ? [{ label: t('connect.channels.shared') }] : []"
              :selected="inspected?.id === row.id"
              @open="inspect(row)"
            >
              <template #icon>
                <ChannelPlatformAvatar
                  :type="channelType(row)"
                  :label="row.name"
                  :metadata="channelMetadata(row)"
                  size="32px"
                  :rounded="false"
                />
              </template>
              <template #switch>
                <q-toggle
                  :model-value="row.enabled"
                  dense
                  :disable="togglingId === row.id || isChannelShared(row)"
                  :aria-label="row.enabled ? t('connect.common.disable') : t('connect.common.enable')"
                  @update:model-value="toggleRow(row, Boolean($event))"
                />
              </template>
              <template #relation>{{ answeredByText(row) }}</template>
              <template #actions>
                <q-btn
                  flat
                  dense
                  no-caps
                  icon="science"
                  :label="t('connect.channels.test')"
                  :loading="testingId === row.id"
                  :disable="isChannelShared(row)"
                  @click="testRow(row)"
                />
                <q-btn flat dense round icon="more_horiz" :aria-label="t('connect.common.more')">
                  <q-menu anchor="bottom right" self="top right">
                    <q-list dense>
                      <q-item
                        v-if="channelSupportsWebhook(row, catalog)"
                        v-close-popup
                        clickable
                        @click="copyWebhook(row)"
                      >
                        <q-item-section>{{ t('channelsPage.copyWebhook') }}</q-item-section>
                      </q-item>
                      <q-item v-close-popup clickable :disable="isChannelShared(row)" @click="openEdit(row)">
                        <q-item-section>{{ t('connect.common.edit') }}</q-item-section>
                      </q-item>
                      <q-item v-close-popup clickable :disable="isChannelShared(row)" @click="confirmDelete(row)">
                        <q-item-section class="text-negative">{{ t('connect.common.remove') }}</q-item-section>
                      </q-item>
                    </q-list>
                  </q-menu>
                </q-btn>
              </template>
            </CapCard>
          </div>
          <AppRegistryPagination
            v-if="total > pageSize"
            v-model:page="page"
            v-model:page-size="pageSize"
            :page-max="pageMax"
            :total="total"
            :loading="loading"
            :label="t('channelsPage.paginationUnit')"
            :page-size-options="[12, 24, 48]"
          />
        </div>

        <AppRegistryInspector
          v-model="inspectorOpen"
          :title="inspected?.name ?? ''"
          :eyebrow="inspected ? `CHANNEL / ${inspected.key}` : undefined"
        >
          <div v-if="inspected" class="cx-inspect">
            <div class="cx-inspect__lead">
              <ChannelPlatformAvatar
                :type="channelType(inspected)"
                :label="inspected.name"
                :metadata="channelMetadata(inspected)"
                size="32px"
              />
              <span class="cap-card__status">
                <i class="cap-dot" :class="`cap-dot--${statusOf(inspected).tone}`" aria-hidden="true" />
                {{ statusOf(inspected).label }}
              </span>
              <span v-if="isChannelShared(inspected)" class="cap-tag">{{ t('connect.channels.shared') }}</span>
            </div>
            <p v-if="channelMetadata(inspected).last_error_message" class="cap-note" role="alert">
              <q-icon name="error_outline" size="16px" />
              <span class="cap-note__body">
                <b>{{ t('connect.channels.facts.lastError') }}</b> · {{ channelMetadata(inspected).last_error_message }}
              </span>
            </p>
            <dl class="cx-facts">
              <div>
                <dt>{{ t('connect.channels.facts.answeredBy') }}</dt>
                <dd>{{ answeredByText(inspected) }}</dd>
              </div>
              <div>
                <dt>{{ t('connect.channels.facts.platform') }}</dt>
                <dd>{{ platformLabel(inspected) }}</dd>
              </div>
              <div>
                <dt>{{ t('connect.channels.facts.mode') }}</dt>
                <dd class="cx-num" translate="no">{{ receiveMode(inspected) }}</dd>
              </div>
              <div>
                <dt>{{ t('connect.channels.facts.key') }}</dt>
                <dd class="cx-num" translate="no">{{ inspected.key }}</dd>
              </div>
              <div v-if="channelExternalID(inspected) !== '—'">
                <dt>{{ t('connect.channels.facts.externalId') }}</dt>
                <dd class="cx-num" translate="no">{{ channelExternalID(inspected) }}</dd>
              </div>
              <div v-if="channelMetadata(inspected).runtime_connected_since">
                <dt>{{ t('connect.channels.facts.connectedSince') }}</dt>
                <dd class="cx-num">{{ formatTime(channelMetadata(inspected).runtime_connected_since) }}</dd>
              </div>
              <div>
                <dt>{{ t('connect.common.updatedAt') }}</dt>
                <dd class="cx-num">{{ formatTime(inspected.updated_at) }}</dd>
              </div>
            </dl>

            <section v-if="channelSupportsWebhook(inspected, catalog)" class="cx-inspect__section">
              <h3 class="cx-inspect__section-title">
                {{ t('connect.channels.facts.webhookUrl') }}
                <q-btn
                  flat
                  dense
                  no-caps
                  :icon="webhookCopied ? 'check' : 'content_copy'"
                  :color="webhookCopied ? 'positive' : undefined"
                  :label="webhookCopied ? t('connect.common.copied') : t('connect.common.copy')"
                  @click="copyInspectedWebhook(inspected)"
                />
              </h3>
              <div class="cx-code" translate="no">{{ channelWebhookURL(inspected) }}</div>
            </section>

            <p v-if="!supportsTest(inspected)" class="cap-note cap-note--info">
              <q-icon name="info_outline" size="16px" />
              <span class="cap-note__body">{{ t('connect.channels.testStaticHint') }}</span>
            </p>

            <section class="cx-inspect__section">
              <h3 class="cx-inspect__section-title">
                {{ t('connect.channels.activityTitle') }}
                <q-btn
                  flat
                  dense
                  no-caps
                  icon="open_in_full"
                  :label="t('connect.channels.activityOpen')"
                  @click="opsOpen = true"
                />
              </h3>
              <p class="cx-inspect__empty">{{ t('connect.channels.activityHint') }}</p>
            </section>
          </div>
          <template v-if="inspected && !isChannelShared(inspected)" #footer>
            <div class="cx-inspect__actions">
              <q-btn
                unelevated
                dense
                no-caps
                color="primary"
                icon="science"
                :label="t('connect.channels.test')"
                :loading="testingId === inspected.id"
                @click="testRow(inspected)"
              />
              <q-btn flat dense no-caps icon="edit" :label="t('connect.common.edit')" @click="openEdit(inspected)" />
              <q-btn
                flat
                dense
                no-caps
                color="negative"
                icon="delete"
                :label="t('connect.common.remove')"
                @click="confirmDelete(inspected)"
              />
            </div>
          </template>
        </AppRegistryInspector>
      </div>
    </template>

    <AppDialog
      v-model="lockdownOpen"
      size="md"
      position="standard"
      icon="shield"
      :title="t('connect.channels.lockdownDialogTitle')"
      :subtitle="t('connect.channels.lockdownBtnTip')"
    >
      <ChannelLockdownVerifyPanel embedded />
    </AppDialog>

    <AppDialog
      v-model="opsOpen"
      size="xl"
      position="standard"
      :title="t('connect.channels.activityTitle')"
      :subtitle="inspected ? `${inspected.name} · ${inspected.key}` : ''"
    >
      <div v-if="inspected" class="channel-ops-grid">
        <ChannelTurnJobsPanel :channel-id="inspected.id" />
        <ChannelDeliveriesPanel :channel-id="inspected.id" />
      </div>
    </AppDialog>

    <ChannelEditorDialog
      v-model="editorOpen"
      :catalog="catalog"
      :row="editingRow"
      :credentials="editingCredentials"
      :initial-type="createType"
      @saved="onSaved"
      @tested="loadAll"
    />
  </q-page>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue';
import AppDialog from '../components/common/AppDialog.vue';
import AppStatePanel from '../components/common/AppStatePanel.vue';
import AppRegistryInspector from '../components/layout/AppRegistryInspector.vue';
import AppRegistryPagination from '../components/layout/AppRegistryPagination.vue';
import CapCard from '../components/capability/CapCard.vue';
import CapStats from '../components/capability/CapStats.vue';
import type { CapFact, CapStatus } from '../components/capability/capTypes';
import ChannelPlatformAvatar from '../components/channels/ChannelPlatformAvatar.vue';
import {
  channelExternalID,
  channelMetadata,
  channelSupportsWebhook,
  channelType,
  channelWebhookURL,
  isChannelShared,
  receiveMode,
} from '../components/channels/channelUi';
import ChannelEditorDialog from '../features/channels/ChannelEditorDialog.vue';
import ChannelDeliveriesPanel from '../features/channels/ChannelDeliveriesPanel.vue';
import ChannelTurnJobsPanel from '../features/channels/ChannelTurnJobsPanel.vue';
import ChannelLockdownVerifyPanel from '../features/channels/ChannelLockdownVerifyPanel.vue';
import { canManageExtensions } from '../features/extensions/permissions';
import type { ChannelRow } from '../features/channels/types';
import { CHANNEL_HEALTH_TONE, channelHealth, useChannelsPage } from '../features/channels/useChannelsPage';
import { formatConnectTime as formatTime } from '../features/connect/format';
import { useNavStore } from '../stores/nav';

const {
  t,
  rows,
  catalog,
  loaded,
  loading,
  error,
  forbidden,
  search,
  typeFilter,
  stateFilter,
  typeOptions,
  healthCounts,
  page,
  pageSize,
  pageMax,
  total,
  pagedRows,
  togglingId,
  testingId,
  editorOpen,
  editingRow,
  editingCredentials,
  createType,
  inspected,
  inspectorOpen,
  platformLabel,
  supportsTest,
  answeredBy,
  loadAll,
  openCreate,
  openEdit,
  inspect,
  onSaved,
  toggleRow,
  testRow,
  copyWebhook,
  confirmDelete,
} = useChannelsPage();

const nav = useNavStore();
const showLockdownPanel = computed(
  () => canManageExtensions(nav.permissions, nav.loaded) && !forbidden.value && (loaded.value || !loading.value),
);

const opsOpen = ref(false);
const lockdownOpen = ref(false);
const emptyGroup = ref('');
const emptySearch = ref('');
const webhookCopied = ref(false);
let copyResetTimer: ReturnType<typeof setTimeout> | undefined;

async function copyInspectedWebhook(row: ChannelRow) {
  await copyWebhook(row);
  webhookCopied.value = true;
  clearTimeout(copyResetTimer);
  copyResetTimer = setTimeout(() => {
    webhookCopied.value = false;
  }, 1600);
}

onBeforeUnmount(() => {
  clearTimeout(copyResetTimer);
});

const guideSteps = computed(() => [
  { short: t('connect.channels.guideStepShort1'), detail: t('connect.channels.guideStep1') },
  { short: t('connect.channels.guideStepShort2'), detail: t('connect.channels.guideStep2') },
  { short: t('connect.channels.guideStepShort3'), detail: t('connect.channels.guideStep3') },
]);

const healthLabel = computed(() => ({
  online: t('connect.channels.online'),
  alert: t('connect.common.abnormal'),
  pending: t('connect.channels.pending'),
  off: t('connect.common.disabled'),
}));

const stats = computed(() => [
  { key: '', label: t('connect.common.all'), value: rows.value.length, clickable: true },
  ...(['online', 'alert', 'pending', 'off'] as const).map((key) => ({
    key,
    label: healthLabel.value[key],
    value: healthCounts.value[key],
    tone: CHANNEL_HEALTH_TONE[key],
    clickable: true,
  })),
]);

const catalogGroups = computed(() => {
  const groups = new Map<string, typeof catalog.value>();
  for (const item of [...catalog.value].sort((a, b) => a.sort_order - b.sort_order)) {
    const name = item.group || '—';
    groups.set(name, [...(groups.get(name) ?? []), item]);
  }
  return [...groups.entries()].map(([name, items]) => ({ name, items }));
});

const filteredCatalogGroups = computed(() => {
  const q = (emptySearch.value ?? '').trim().toLowerCase();
  return catalogGroups.value
    .filter((group) => !emptyGroup.value || group.name === emptyGroup.value)
    .map((group) => ({
      name: group.name,
      items: group.items.filter((item) => {
        if (!q) return true;
        return (
          item.label.toLowerCase().includes(q) ||
          item.type.toLowerCase().includes(q) ||
          item.receive_modes.some((m) => m.toLowerCase().includes(q))
        );
      }),
    }))
    .filter((group) => group.items.length > 0);
});

function statusOf(row: ChannelRow): CapStatus {
  const health = channelHealth(row);
  return { tone: CHANNEL_HEALTH_TONE[health], label: healthLabel.value[health] };
}

function answeredByText(row: ChannelRow): string {
  const target = answeredBy(row);
  const base = target.label || t('connect.channels.facts.notRouted');
  return target.rules ? `${base} · ${t('connect.channels.rulesMore', { count: target.rules })}` : base;
}

function cardFacts(row: ChannelRow): CapFact[] {
  const target = answeredBy(row);
  return [
    { label: t('connect.channels.facts.platform'), value: platformLabel(row) },
    { label: t('connect.channels.facts.mode'), value: receiveMode(row) },
    {
      label: t('connect.channels.facts.answeredBy'),
      value: target.label ? target.label.split(' · ').pop() || target.label : t('connect.channels.facts.notRouted'),
      tone: target.label ? undefined : 'watch',
    },
  ];
}
</script>

<style scoped>
.channel-ops-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: var(--nt-space-4);
}

@media (width <= 1100px) {
  .channel-ops-grid {
    grid-template-columns: 1fr;
  }
}
</style>
