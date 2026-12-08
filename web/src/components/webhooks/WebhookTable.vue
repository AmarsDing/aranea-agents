<template>
  <div class="app-registry-table-shell wh-table-shell">
    <AppRegistryTable
      :rows="rows"
      :columns="columns"
      row-key="id"
      :loading="loading"
      hide-pagination
      :pagination="{ rowsPerPage: 0 }"
      class="wh-table"
      @row-click="onRowClick"
      @row-contextmenu="onRowContextMenu"
    >
      <template #body-cell-name="slotProps">
        <q-td :props="slotProps" :class="{ 'wh-table__cell--selected': slotProps.row.id === selectedId }">
          <div class="wh-table__primary">
            <span
              class="wh-table__icon"
              :class="slotProps.row.enabled ? 'wh-table__icon--on' : 'wh-table__icon--off'"
              aria-hidden="true"
            >
              <q-icon name="send" size="15px" />
            </span>
            <div class="wh-table__name-col">
              <div class="wh-table__name" :title="slotProps.row.name">{{ slotProps.row.name }}</div>
              <div class="wh-table__url-row" @click.stop>
                <span class="wh-table__url cx-num" translate="no" :title="slotProps.row.url">{{
                  slotProps.row.url
                }}</span>
                <q-btn
                  flat
                  dense
                  round
                  size="xs"
                  class="wh-table__copy"
                  :icon="copiedId === slotProps.row.id ? 'check' : 'content_copy'"
                  :aria-label="t('connect.webhooks.copyUrl')"
                  @click="copyUrl(slotProps.row)"
                >
                  <q-tooltip>{{
                    copiedId === slotProps.row.id ? t('connect.common.copied') : t('connect.webhooks.copyUrl')
                  }}</q-tooltip>
                </q-btn>
              </div>
            </div>
          </div>
        </q-td>
      </template>

      <template #body-cell-events="slotProps">
        <q-td :props="slotProps" :class="{ 'wh-table__cell--selected': slotProps.row.id === selectedId }">
          <div class="wh-table__events">
            <span
              v-for="evt in parseWebhookEvents(slotProps.row.event_types_json).slice(0, 2)"
              :key="evt"
              class="wh-table__chip"
            >
              {{ eventLabel(evt) }}
            </span>
            <span
              v-if="parseWebhookEvents(slotProps.row.event_types_json).length > 2"
              class="wh-table__chip wh-table__chip--more cx-num"
            >
              +{{ parseWebhookEvents(slotProps.row.event_types_json).length - 2 }}
            </span>
          </div>
        </q-td>
      </template>

      <template #body-cell-signing="slotProps">
        <q-td :props="slotProps" :class="{ 'wh-table__cell--selected': slotProps.row.id === selectedId }">
          <span class="td-pill" :class="slotProps.row.secret ? 'td-pill--ok' : 'td-pill--warn'">
            <q-icon :name="slotProps.row.secret ? 'verified_user' : 'shield'" size="12px" aria-hidden="true" />
            {{ slotProps.row.secret ? t('connect.webhooks.facts.signed') : t('connect.webhooks.facts.unsigned') }}
          </span>
        </q-td>
      </template>

      <template #body-cell-enabled="slotProps">
        <q-td :props="slotProps" :class="{ 'wh-table__cell--selected': slotProps.row.id === selectedId }" @click.stop>
          <div class="wh-table__status">
            <q-toggle
              :model-value="slotProps.row.enabled"
              dense
              :disable="busyId === slotProps.row.id"
              :aria-label="slotProps.row.enabled ? t('connect.common.disable') : t('connect.common.enable')"
              @update:model-value="emit('toggle', slotProps.row, Boolean($event))"
            />
            <span class="wh-table__status-label">
              {{ slotProps.row.enabled ? t('connect.common.enabled') : t('connect.common.disabled') }}
            </span>
          </div>
        </q-td>
      </template>

      <template #body-cell-test="slotProps">
        <q-td :props="slotProps" :class="{ 'wh-table__cell--selected': slotProps.row.id === selectedId }">
          <span
            v-if="lastTest[slotProps.row.id]"
            class="td-pill cx-num"
            :class="lastTest[slotProps.row.id].success ? 'td-pill--ok' : 'td-pill--danger'"
          >
            {{
              lastTest[slotProps.row.id].success
                ? t('connect.webhooks.testOk', {
                    status: lastTest[slotProps.row.id].status_code,
                    duration: lastTest[slotProps.row.id].duration_ms,
                  })
                : t('connect.common.abnormal')
            }}
          </span>
          <span v-else class="wh-table__muted">{{ t('connect.common.none') }}</span>
        </q-td>
      </template>

      <template #body-cell-updated_at="slotProps">
        <q-td
          :props="slotProps"
          class="cx-num wh-table__time"
          :class="{ 'wh-table__cell--selected': slotProps.row.id === selectedId }"
          :title="formatFullWebhookTime(slotProps.row.updated_at)"
        >
          {{ formatConnectTime(slotProps.row.updated_at) }}
        </q-td>
      </template>

      <template #body-cell-actions="slotProps">
        <q-td :props="slotProps" :class="{ 'wh-table__cell--selected': slotProps.row.id === selectedId }" @click.stop>
          <div class="wh-table__actions">
            <q-btn
              flat
              dense
              round
              size="sm"
              icon="send"
              :loading="testingId === slotProps.row.id"
              :disable="testingId !== '' && testingId !== slotProps.row.id"
              :aria-label="t('connect.webhooks.testRun')"
              @click="emit('test', slotProps.row)"
            >
              <q-tooltip>{{ t('connect.webhooks.testRun') }}</q-tooltip>
            </q-btn>
            <q-btn
              flat
              dense
              round
              size="sm"
              icon="edit"
              :aria-label="t('connect.common.edit')"
              @click="emit('edit', slotProps.row)"
            >
              <q-tooltip>{{ t('connect.common.edit') }}</q-tooltip>
            </q-btn>
            <q-btn
              flat
              dense
              round
              size="sm"
              icon="delete_outline"
              color="negative"
              :aria-label="t('connect.common.remove')"
              @click="emit('delete', slotProps.row)"
            >
              <q-tooltip>{{ t('connect.common.remove') }}</q-tooltip>
            </q-btn>
          </div>
        </q-td>
      </template>
    </AppRegistryTable>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import type { QTableColumn } from 'quasar';
import AppRegistryTable from '../layout/AppRegistryTable.vue';
import type { WebhookRow } from '../../features/webhooks/types';
import type { WebhookTestSnapshot } from '../../features/webhooks/useWebhooksPage';
import { formatConnectTime } from '../../features/connect/format';
import { formatFullWebhookTime, parseWebhookEvents } from '../../features/webhooks/webhookUi';

defineProps<{
  rows: WebhookRow[];
  selectedId?: string;
  loading?: boolean;
  busyId?: string;
  testingId?: string;
  lastTest: Record<string, WebhookTestSnapshot>;
  eventLabel: (evt: string) => string;
}>();

const emit = defineEmits<{
  open: [row: WebhookRow];
  edit: [row: WebhookRow];
  test: [row: WebhookRow];
  toggle: [row: WebhookRow, enabled: boolean];
  delete: [row: WebhookRow];
  contextmenu: [event: MouseEvent, row: WebhookRow];
}>();

const { t } = useI18n();
const copiedId = ref('');
let copyTimer: number | null = null;

const columns = computed<QTableColumn[]>(() => [
  { name: 'name', label: t('webhooksPage.fieldName'), field: 'name', align: 'left', sortable: true },
  { name: 'events', label: t('connect.webhooks.facts.events'), field: 'event_types_json', align: 'left' },
  { name: 'signing', label: t('connect.webhooks.facts.signing'), field: 'secret', align: 'left' },
  { name: 'enabled', label: t('webhooksPage.fieldEnabled'), field: 'enabled', align: 'left' },
  { name: 'test', label: t('connect.webhooks.testTitle'), field: 'id', align: 'left' },
  { name: 'updated_at', label: t('connect.common.updatedAt'), field: 'updated_at', align: 'right', sortable: true },
  { name: 'actions', label: '', field: 'id', align: 'right' },
]);

function onRowClick(_evt: Event, row: WebhookRow) {
  emit('open', row);
}

function onRowContextMenu(evt: Event, row: WebhookRow) {
  if (evt instanceof MouseEvent) {
    evt.preventDefault();
    evt.stopPropagation();
    emit('contextmenu', evt, row);
  }
}

async function copyUrl(row: WebhookRow) {
  if (!row.url) return;
  try {
    await navigator.clipboard.writeText(row.url);
    copiedId.value = row.id;
    if (copyTimer) window.clearTimeout(copyTimer);
    copyTimer = window.setTimeout(() => {
      copiedId.value = '';
      copyTimer = null;
    }, 1500);
  } catch {
    // ignore clipboard permission error
  }
}

onBeforeUnmount(() => {
  if (copyTimer) window.clearTimeout(copyTimer);
});
</script>

<style scoped lang="sass">
.wh-table-shell
  min-width: 0

.wh-table__cell--selected
  background: var(--nt-accent-soft)

.wh-table__primary
  display: flex
  align-items: center
  gap: var(--nt-space-2)
  min-width: 0
  max-width: 340px

.wh-table__icon
  display: inline-flex
  flex: none
  align-items: center
  justify-content: center
  width: 28px
  height: 28px
  border-radius: var(--nt-radius-s)

.wh-table__icon--on
  background: var(--nt-accent-soft)
  border: 1px solid color-mix(in srgb, var(--nt-accent) 36%, transparent)
  color: var(--nt-accent)

.wh-table__icon--off
  background: var(--nt-tile-bg)
  border: 1px solid var(--nt-border-1)
  color: var(--nt-text-3)

.wh-table__name-col
  display: flex
  flex-direction: column
  gap: calc(var(--nt-space-1) / 2)
  min-width: 0

.wh-table__name
  overflow: hidden
  color: var(--nt-text-0)
  font-size: var(--nt-fs-body)
  font-weight: 600
  text-overflow: ellipsis
  white-space: nowrap

.wh-table__url-row
  display: inline-flex
  align-items: center
  gap: var(--nt-space-1)
  min-width: 0

.wh-table__url
  overflow: hidden
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)
  text-overflow: ellipsis
  white-space: nowrap

.wh-table__copy
  flex: none
  opacity: 0.45
  color: var(--nt-text-2)

  &:hover,
  &:focus-visible
    opacity: 1
    color: var(--nt-accent)

.wh-table__events
  display: flex
  flex-wrap: wrap
  gap: var(--nt-space-1)

.wh-table__chip
  display: inline-flex
  align-items: center
  padding: 1px var(--nt-space-2)
  border-radius: var(--nt-radius-pill)
  background: var(--nt-tile-bg)
  border: 1px solid var(--nt-border-0)
  color: var(--nt-text-1)
  font-size: var(--nt-fs-micro)
  white-space: nowrap

.wh-table__chip--more
  color: var(--nt-text-3)

.wh-table__status
  display: inline-flex
  align-items: center
  gap: var(--nt-space-1)

.wh-table__status-label
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  white-space: nowrap

.wh-table__muted
  color: var(--nt-text-3)
  font-size: var(--nt-fs-caption)

.wh-table__time
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  white-space: nowrap

.wh-table__actions
  display: inline-flex
  align-items: center
  justify-content: flex-end
  gap: calc(var(--nt-space-1) / 2)
</style>
