<template>
  <!-- Harness › 连接 › 出站推送：空态场景快启 → 关键数 → 单行工具栏 → 卡片/表格 + 右侧检视面板 → 聚焦弹框 -->
  <q-page class="app-standard-page cap-page webhooks-page" @contextmenu="onPageContextMenu">
    <AppStatePanel v-if="forbidden" variant="forbidden" />
    <AppStatePanel v-else-if="!loaded && loading" variant="loading" :rows="4" />
    <AppStatePanel
      v-else-if="error && !rows.length"
      variant="error"
      :description="error"
      :action-label="t('webhooksPage.retry')"
      action-icon="refresh"
      @action="loadRows"
    />

    <!-- 空态：紧凑抬头 + 三步提示 + 场景快捷模板 + 可点选事件与投递规范 -->
    <section v-else-if="!rows.length" class="wh-empty" :aria-label="t('connect.webhooks.guideTitle')">
      <header class="wh-empty__head">
        <div class="wh-empty__lead">
          <span class="wh-empty__icon" aria-hidden="true">
            <q-icon name="send" size="20px" />
          </span>
          <div class="wh-empty__title-group">
            <div class="wh-empty__title-row">
              <h1 class="wh-empty__title">{{ t('connect.webhooks.guideTitle') }}</h1>
              <button type="button" class="app-hint-btn" :aria-label="t('connect.webhooks.guideDesc')">
                <q-icon name="error_outline" size="15px" aria-hidden="true" />
                <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="380px">
                  {{ t('connect.webhooks.guideDesc') }}
                </q-tooltip>
              </button>
            </div>
            <ol class="wh-empty__steps" role="list">
              <li v-for="(step, idx) in guideSteps" :key="step.short" class="wh-empty__step">
                <span class="wh-empty__step-num cx-num">{{ idx + 1 }}</span>
                <span class="wh-empty__step-label">{{ step.short }}</span>
                <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="320px">
                  {{ step.detail }}
                </q-tooltip>
                <q-icon
                  v-if="idx < guideSteps.length - 1"
                  name="chevron_right"
                  size="14px"
                  class="wh-empty__step-sep"
                  aria-hidden="true"
                />
              </li>
            </ol>
          </div>
        </div>

        <div class="cap-bar__actions">
          <q-btn
            flat
            dense
            round
            icon="refresh"
            :loading="loading"
            :aria-label="t('connect.common.refresh')"
            @click="loadRows"
          >
            <q-tooltip>{{ t('connect.common.refresh') }}</q-tooltip>
          </q-btn>
          <q-btn
            unelevated
            dense
            no-caps
            color="primary"
            icon="add"
            :label="t('connect.webhooks.create')"
            @click="openCreate()"
          />
        </div>
      </header>

      <!-- 快速开始场景卡片：点击直接带入预设事件与名称 -->
      <div class="wh-empty__section">
        <div class="wh-empty__section-head">
          <h2 class="wh-empty__section-title">{{ t('connect.webhooks.guidePresetsTitle') }}</h2>
          <span class="wh-empty__section-count cx-num">
            {{ t('connect.webhooks.guidePresetsCount', { count: WEBHOOK_CREATE_PRESETS.length }) }}
          </span>
          <span class="wh-empty__section-line" aria-hidden="true" />
        </div>

        <div class="wh-preset-grid">
          <button
            v-for="preset in WEBHOOK_CREATE_PRESETS"
            :key="preset.id"
            type="button"
            class="wh-preset-card"
            :class="`wh-preset-card--${preset.tone}`"
            @click="openCreateFromPreset(preset)"
          >
            <span class="wh-preset-card__icon" aria-hidden="true">
              <q-icon :name="preset.icon" size="18px" />
            </span>
            <span class="wh-preset-card__body">
              <span class="wh-preset-card__title">{{ t(preset.titleKey) }}</span>
              <span class="wh-preset-card__desc">{{ t(preset.descKey) }}</span>
              <span class="wh-preset-card__chips">
                <span v-for="evt in preset.eventTypes" :key="evt" class="wh-preset-chip cx-num" translate="no">
                  {{ evt }}
                </span>
              </span>
            </span>
            <span class="wh-preset-card__cta" aria-hidden="true">
              <q-icon name="arrow_forward" size="15px" />
            </span>
          </button>
        </div>
      </div>

      <!-- 底部：支持的事件快选 + 投递协议摘要 -->
      <footer class="wh-empty__footer">
        <div class="wh-empty__events">
          <span class="wh-empty__events-label">{{ t('connect.webhooks.guideEvents') }}</span>
          <div class="wh-empty__event-chips">
            <button
              v-for="evt in WEBHOOK_EVENT_META"
              :key="evt.value"
              type="button"
              class="wh-event-pill"
              @click="openCreateFromEvent(evt.value)"
            >
              <q-icon :name="evt.icon" size="13px" aria-hidden="true" />
              <span>{{ t(evt.labelKey) }}</span>
              <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="280px">
                {{ t(evt.descKey) }} · {{ t('connect.webhooks.guideEventsHint') }}
              </q-tooltip>
            </button>
          </div>
        </div>

        <div class="wh-empty__spec">
          <span class="wh-spec-badge cx-num">{{ t('connect.webhooks.guideProtocolBadge') }}</span>
          <span class="wh-spec-badge cx-num">{{ t('connect.webhooks.guideSigningBadge') }}</span>
          <span class="wh-spec-badge">{{ t('connect.webhooks.guideRetryBadge') }}</span>
          <button type="button" class="app-hint-btn" :aria-label="t('connect.webhooks.guideSpecTip')">
            <q-icon name="error_outline" size="15px" aria-hidden="true" />
            <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="380px">
              {{ t('connect.webhooks.guideSpecTip') }}
            </q-tooltip>
          </button>
        </div>
      </footer>
    </section>

    <!-- 已有推送：关键数 → 单行工具栏 → 卡片/表格 + 右侧检视面板 -->
    <template v-else>
      <AppStatePanel
        v-if="error"
        variant="partial"
        dense
        :description="error"
        :action-label="t('webhooksPage.retry')"
        action-icon="refresh"
        @action="loadRows"
      />

      <CapStats
        :stats="stats"
        :label="t('connect.common.stripLabel')"
        :active="stateFilter"
        @pick="stateFilter = stateFilter === $event ? '' : $event"
      />

      <!-- 单行内联工具栏（AGENTS.md §6 第 19 条） -->
      <div class="cap-bar cap-bar--inline" role="search">
        <q-input
          v-model="search"
          class="cap-bar__search"
          dense
          outlined
          clearable
          debounce="150"
          :placeholder="t('connect.webhooks.search')"
          :aria-label="t('connect.webhooks.search')"
        >
          <template #prepend><q-icon name="search" size="18px" /></template>
        </q-input>

        <q-select
          v-model="eventFilter"
          class="wh-bar__select"
          dense
          outlined
          emit-value
          map-options
          options-dense
          :options="eventFilterOptions"
          :aria-label="t('connect.webhooks.facts.events')"
        />

        <q-btn
          v-if="filtersActive"
          flat
          dense
          round
          icon="filter_alt_off"
          :aria-label="t('connect.common.clearFilter')"
          @click="resetFilters"
        >
          <q-tooltip>{{ t('connect.common.clearFilter') }}</q-tooltip>
        </q-btn>

        <span class="cap-bar__spacer" />

        <div class="cap-bar__actions">
          <span class="cap-bar__meta cx-num">
            {{ t('connect.common.shownOf', { shown: total, total: rows.length }) }}
          </span>

          <div class="wh-view-toggle" role="group" :aria-label="t('connect.webhooks.viewCards')">
            <button
              type="button"
              class="wh-view-toggle__btn"
              :aria-pressed="viewMode === 'cards'"
              :aria-label="t('connect.webhooks.viewCards')"
              @click="viewMode = 'cards'"
            >
              <q-icon name="grid_view" size="16px" aria-hidden="true" />
              <q-tooltip>{{ t('connect.webhooks.viewCards') }}</q-tooltip>
            </button>
            <button
              type="button"
              class="wh-view-toggle__btn"
              :aria-pressed="viewMode === 'table'"
              :aria-label="t('connect.webhooks.viewTable')"
              @click="viewMode = 'table'"
            >
              <q-icon name="view_list" size="16px" aria-hidden="true" />
              <q-tooltip>{{ t('connect.webhooks.viewTable') }}</q-tooltip>
            </button>
          </div>

          <q-btn
            flat
            dense
            round
            icon="refresh"
            :loading="loading"
            :aria-label="t('connect.common.refresh')"
            @click="loadRows"
          >
            <q-tooltip>{{ t('connect.common.refresh') }}</q-tooltip>
          </q-btn>

          <q-btn
            unelevated
            dense
            no-caps
            color="primary"
            icon="add"
            :label="t('connect.webhooks.create')"
            @click="openCreate()"
          />
        </div>
      </div>

      <div class="cx-workspace" :class="{ 'cx-workspace--inspecting': inspectorOpen }">
        <div class="cx-workspace__main">
          <AppStatePanel
            v-if="!pagedRows.length"
            variant="empty"
            icon="filter_alt_off"
            :title="t('connect.common.noMatch')"
            :action-label="filtersActive ? t('connect.common.clearFilter') : ''"
            action-icon="filter_alt_off"
            @action="resetFilters"
          />

          <div v-else-if="viewMode === 'cards'" class="cap-grid wh-card-grid">
            <WebhookCard
              v-for="row in pagedRows"
              :key="row.id"
              :row="row"
              :selected="inspected?.id === row.id"
              :busy="busyId === row.id"
              :testing="testingId === row.id"
              :test-disabled="testingId !== '' && testingId !== row.id"
              :last-test="lastTest[row.id]"
              :event-label="eventLabel"
              @open="inspect"
              @edit="openEdit"
              @test="testRow"
              @toggle="toggleEnabled"
              @delete="confirmDelete"
              @contextmenu="openContextMenu"
            />
          </div>

          <WebhookTable
            v-else
            :rows="pagedRows"
            :selected-id="inspected?.id"
            :loading="loading"
            :busy-id="busyId"
            :testing-id="testingId"
            :last-test="lastTest"
            :event-label="eventLabel"
            @open="inspect"
            @edit="openEdit"
            @test="testRow"
            @toggle="toggleEnabled"
            @delete="confirmDelete"
            @contextmenu="openContextMenu"
          />

          <AppRegistryPagination
            v-if="total > pageSize"
            v-model:page="page"
            v-model:page-size="pageSize"
            :page-max="pageMax"
            :total="total"
            :loading="loading"
            :label="t('webhooksPage.paginationLabel')"
            :page-size-options="[12, 24, 48]"
          />
        </div>

        <WebhookDetailInspector
          v-model:open="inspectorOpen"
          :webhook="inspected"
          :busy="Boolean(inspected && busyId === inspected.id)"
          :testing="Boolean(inspected && testingId === inspected.id)"
          :last-test="inspected ? lastTest[inspected.id] : undefined"
          :event-label="eventLabel"
          @edit="openEdit"
          @edit-secret="(row) => openEdit(row, { focusSecret: true })"
          @test="testRow"
          @toggle="toggleEnabled"
          @delete="confirmDelete"
        />
      </div>
    </template>

    <WebhookContextMenu
      :visible="ctxMenu.visible"
      :x="ctxMenu.x"
      :y="ctxMenu.y"
      :row="ctxMenu.row"
      @select="onContextAction"
      @close="closeContextMenu"
    />

    <WebhookDialog
      ref="dialogRef"
      v-model:open="editorOpen"
      :editing-id="editingId"
      :original="editingOriginal"
      :focus-secret="focusSecret"
      :saving="saving"
      @save="saveWebhook"
    />
  </q-page>
</template>

<script setup lang="ts">
import { computed, reactive } from 'vue';
import { useQuasar } from 'quasar';
import AppStatePanel from '../components/common/AppStatePanel.vue';
import AppRegistryPagination from '../components/layout/AppRegistryPagination.vue';
import CapStats from '../components/capability/CapStats.vue';
import WebhookCard from '../components/webhooks/WebhookCard.vue';
import WebhookTable from '../components/webhooks/WebhookTable.vue';
import WebhookDetailInspector from '../components/webhooks/WebhookDetailInspector.vue';
import WebhookContextMenu, { type WebhookContextAction } from '../components/webhooks/WebhookContextMenu.vue';
import WebhookDialog from '../components/webhooks/WebhookDialog.vue';
import { WEBHOOK_EVENT_TYPES, type WebhookEventType, type WebhookRow } from '../features/webhooks/types';
import { WEBHOOK_CREATE_PRESETS, WEBHOOK_EVENT_META, type WebhookCreatePreset } from '../features/webhooks/webhookUi';
import { useWebhooksPage } from '../features/webhooks/useWebhooksPage';

const $q = useQuasar();

const {
  t,
  rows,
  loaded,
  loading,
  saving,
  error,
  forbidden,
  search,
  stateFilter,
  eventFilter,
  filtersActive,
  viewMode,
  stats,
  editorOpen,
  editingId,
  editingOriginal,
  focusSecret,
  busyId,
  testingId,
  dialogRef,
  page,
  pageSize,
  total,
  pagedRows,
  pageMax,
  inspected,
  inspectorOpen,
  lastTest,
  eventLabel,
  resetFilters,
  loadRows,
  openCreate,
  openEdit,
  inspect,
  saveWebhook,
  toggleEnabled,
  testRow,
  confirmDelete,
} = useWebhooksPage();

const guideSteps = computed(() => [
  { short: t('connect.webhooks.guideStepShort1'), detail: t('connect.webhooks.guideStep1') },
  { short: t('connect.webhooks.guideStepShort2'), detail: t('connect.webhooks.guideStep2') },
  { short: t('connect.webhooks.guideStepShort3'), detail: t('connect.webhooks.guideStep3') },
]);

const eventFilterOptions = computed(() => [
  { label: t('connect.webhooks.allEvents'), value: '' },
  ...WEBHOOK_EVENT_TYPES.map((et) => ({ label: t(et.labelKey), value: et.value })),
]);

const ctxMenu = reactive<{ visible: boolean; x: number; y: number; row: WebhookRow | null }>({
  visible: false,
  x: 0,
  y: 0,
  row: null,
});

function openCreateFromPreset(preset: WebhookCreatePreset) {
  openCreate({
    name: t(preset.defaultNameKey),
    eventTypes: [...preset.eventTypes],
  });
}

function openCreateFromEvent(evt: WebhookEventType) {
  openCreate({
    eventTypes: [evt],
  });
}

function isEditableTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false;
  return Boolean(target.closest('input, textarea, [contenteditable="true"]'));
}

function onPageContextMenu(evt: MouseEvent) {
  if (isEditableTarget(evt.target)) return;
  evt.preventDefault();
  closeContextMenu();
}

function openContextMenu(evt: MouseEvent, row: WebhookRow) {
  ctxMenu.x = evt.clientX;
  ctxMenu.y = evt.clientY;
  ctxMenu.row = row;
  ctxMenu.visible = true;
}

function closeContextMenu() {
  ctxMenu.visible = false;
}

async function onContextAction(action: WebhookContextAction, row: WebhookRow) {
  if (action === 'inspect') {
    inspect(row);
  } else if (action === 'test') {
    await testRow(row);
  } else if (action === 'edit') {
    openEdit(row);
  } else if (action === 'toggle') {
    await toggleEnabled(row, !row.enabled);
  } else if (action === 'copyUrl') {
    try {
      await navigator.clipboard.writeText(row.url);
      $q.notify({ type: 'positive', message: t('connect.common.copied'), timeout: 1600 });
    } catch {
      // ignore clipboard permission error
    }
  } else if (action === 'delete') {
    await confirmDelete(row);
  }
}
</script>

<style scoped lang="sass">
// ——— 空态引导（对齐 ChannelsPage .ch-empty 蓝图规范） ———
.wh-empty
  display: flex
  flex-direction: column
  gap: var(--nt-space-5)
  padding: var(--nt-space-6)
  background: var(--nt-glass-panel)
  border: 1px solid var(--nt-glass-border)
  border-radius: var(--nt-radius-l)
  box-shadow: inset 0 1px 0 var(--nt-glass-highlight)

.wh-empty__head
  display: flex
  flex-wrap: wrap
  align-items: flex-start
  justify-content: space-between
  gap: var(--nt-space-4)

.wh-empty__lead
  display: flex
  align-items: flex-start
  gap: var(--nt-space-3)
  flex: 1 1 420px
  min-width: 0

.wh-empty__icon
  display: inline-flex
  flex: none
  align-items: center
  justify-content: center
  width: 40px
  height: 40px
  border: 1px solid var(--nt-accent-border)
  border-radius: var(--nt-radius-m)
  background: var(--nt-accent-soft)
  color: var(--nt-accent)

.wh-empty__title-group
  display: flex
  flex: 1
  flex-direction: column
  gap: var(--nt-space-2)
  min-width: 0

.wh-empty__title-row
  display: flex
  align-items: center
  gap: var(--nt-space-1)
  min-width: 0

.wh-empty__title
  margin: 0
  color: var(--nt-text-0)
  font-size: var(--nt-fs-title)
  font-weight: 600
  line-height: 1.35

.wh-empty__steps
  display: flex
  flex-wrap: wrap
  align-items: center
  gap: var(--nt-space-1) var(--nt-space-2)
  margin: 0
  padding: 0
  list-style: none

.wh-empty__step
  display: inline-flex
  align-items: center
  gap: var(--nt-space-1)
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  line-height: 1.4
  cursor: default

.wh-empty__step-num
  display: inline-flex
  flex: none
  align-items: center
  justify-content: center
  width: 20px
  height: 20px
  border: 1px solid var(--nt-border-1)
  border-radius: var(--nt-radius-pill)
  background: var(--nt-tile-bg)
  color: var(--nt-accent)
  font-size: var(--nt-fs-micro)
  font-weight: 600

.wh-empty__step-label
  white-space: nowrap

.wh-empty__step-sep
  margin-left: var(--nt-space-1)
  color: var(--nt-text-3)

.wh-empty__section
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)
  padding-top: var(--nt-space-4)
  border-top: 1px solid var(--nt-border-0)

.wh-empty__section-head
  display: flex
  align-items: center
  gap: var(--nt-space-2)

.wh-empty__section-title
  margin: 0
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  font-weight: 600
  line-height: 1.3
  white-space: nowrap

.wh-empty__section-count
  padding: 0 var(--nt-space-2)
  border-radius: var(--nt-radius-pill)
  background: var(--nt-tile-bg)
  border: 1px solid var(--nt-border-0)
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)
  line-height: 1.5

.wh-empty__section-line
  flex: 1
  height: 1px
  background: var(--nt-border-0)

.wh-preset-grid
  display: grid
  grid-template-columns: repeat(auto-fill, minmax(min(100%, 280px), 1fr))
  gap: var(--nt-space-3)

.wh-preset-card
  display: flex
  align-items: flex-start
  gap: var(--nt-space-3)
  padding: var(--nt-space-3) var(--nt-space-4)
  background: var(--nt-tile-bg)
  border: 1px solid var(--nt-border-1)
  border-radius: var(--nt-radius-m)
  color: var(--nt-text-1)
  font: inherit
  text-align: left
  cursor: pointer
  transition: border-color var(--nt-transition), background-color var(--nt-transition), box-shadow var(--nt-transition), transform var(--nt-transition)

  &:hover
    border-color: var(--nt-accent-border)
    background: var(--nt-tile-hover)
    box-shadow: inset 0 1px 0 var(--nt-glass-highlight), var(--nt-glow-soft)
    transform: translateY(-1px)

    .wh-preset-card__cta
      opacity: 1
      color: var(--nt-accent)
      transform: translateX(2px)

  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 2px

.wh-preset-card__icon
  display: inline-flex
  flex: none
  align-items: center
  justify-content: center
  width: 32px
  height: 32px
  border-radius: var(--nt-radius-m)
  background: var(--nt-accent-soft)
  border: 1px solid color-mix(in srgb, var(--nt-accent) 36%, transparent)
  color: var(--nt-accent)

.wh-preset-card--alert .wh-preset-card__icon
  background: color-mix(in srgb, var(--nt-danger) 12%, transparent)
  border-color: color-mix(in srgb, var(--nt-danger) 40%, transparent)
  color: var(--nt-danger)

.wh-preset-card--ok .wh-preset-card__icon
  background: color-mix(in srgb, var(--nt-success) 12%, transparent)
  border-color: color-mix(in srgb, var(--nt-success) 38%, transparent)
  color: var(--nt-success)

.wh-preset-card--pending .wh-preset-card__icon
  background: color-mix(in srgb, var(--nt-info) 12%, transparent)
  border-color: color-mix(in srgb, var(--nt-info) 38%, transparent)
  color: var(--nt-info)

.wh-preset-card__body
  display: flex
  flex: 1 1 auto
  flex-direction: column
  gap: var(--nt-space-1)
  min-width: 0

.wh-preset-card__title
  color: var(--nt-text-0)
  font-size: var(--nt-fs-panel)
  font-weight: 600
  line-height: 1.35

.wh-preset-card__desc
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  line-height: 1.45

.wh-preset-card__chips
  display: flex
  flex-wrap: wrap
  gap: var(--nt-space-1)
  margin-top: var(--nt-space-1)

.wh-preset-chip
  display: inline-flex
  align-items: center
  padding: 0 var(--nt-space-2)
  border-radius: var(--nt-radius-s)
  border: 1px solid var(--nt-border-0)
  background: var(--nt-data-inset, var(--nt-bg-1))
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)
  line-height: 1.6
  white-space: nowrap

.wh-preset-card__cta
  display: inline-flex
  flex: none
  align-items: center
  justify-content: center
  width: 24px
  height: 24px
  margin-top: var(--nt-space-1)
  color: var(--nt-text-3)
  opacity: 0.45
  transition: opacity var(--nt-transition), color var(--nt-transition), transform var(--nt-transition)

.wh-empty__footer
  display: flex
  flex-wrap: wrap
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-3)
  padding-top: var(--nt-space-4)
  border-top: 1px solid var(--nt-border-0)

.wh-empty__events
  display: flex
  flex-wrap: wrap
  align-items: center
  gap: var(--nt-space-2)
  min-width: 0

.wh-empty__events-label
  color: var(--nt-text-3)
  font-size: var(--nt-fs-caption)
  white-space: nowrap

.wh-empty__event-chips
  display: flex
  flex-wrap: wrap
  align-items: center
  gap: var(--nt-space-1)

.wh-event-pill
  display: inline-flex
  align-items: center
  gap: calc(var(--nt-space-1) / 2)
  min-height: 26px
  padding: 0 var(--nt-space-2)
  background: var(--nt-tile-bg)
  border: 1px solid var(--nt-border-1)
  border-radius: var(--nt-radius-pill)
  color: var(--nt-text-1)
  font: inherit
  font-size: var(--nt-fs-micro)
  cursor: pointer
  transition: border-color var(--nt-transition), color var(--nt-transition), background-color var(--nt-transition)

  &:hover
    border-color: var(--nt-accent-border)
    background: var(--nt-accent-soft)
    color: var(--nt-accent)

  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 2px

.wh-empty__spec
  display: inline-flex
  flex-wrap: wrap
  align-items: center
  gap: var(--nt-space-1)

.wh-spec-badge
  display: inline-flex
  align-items: center
  padding: 2px var(--nt-space-2)
  border-radius: var(--nt-radius-s)
  background: var(--nt-data-inset, var(--nt-bg-1))
  border: 1px solid var(--nt-border-0)
  color: var(--nt-text-2)
  font-size: var(--nt-fs-micro)
  white-space: nowrap

// ——— 工具栏补充（视图切换与筛选下拉） ———
.wh-bar__select
  flex: 0 1 180px
  min-width: 140px

.wh-view-toggle
  display: inline-flex
  align-items: center
  gap: 2px
  padding: 2px
  background: var(--nt-tab-track-bg, var(--nt-tile-bg))
  border: 1px solid var(--nt-tab-track-border, var(--nt-border-1))
  border-radius: var(--nt-radius-m)

.wh-view-toggle__btn
  display: inline-flex
  align-items: center
  justify-content: center
  width: 28px
  height: 28px
  padding: 0
  background: transparent
  border: 0
  border-radius: var(--nt-radius-s)
  color: var(--nt-text-2)
  cursor: pointer
  transition: background-color var(--nt-transition), color var(--nt-transition)

  &:hover
    color: var(--nt-text-0)

  &[aria-pressed='true']
    background: var(--nt-accent-soft)
    color: var(--nt-accent)

  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 1px

.wh-card-grid
  grid-template-columns: repeat(auto-fill, minmax(min(100%, 320px), 1fr))

@media (max-width: 799px)
  .wh-empty
    padding: var(--nt-space-4)
</style>
