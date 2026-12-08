<template>
  <div class="app-registry-table-shell cred-table-shell">
    <AppRegistryTable
      :rows="rows"
      :columns="columns"
      row-key="id"
      :loading="loading"
      hide-pagination
      :pagination="{ rowsPerPage: 0 }"
      class="cred-table"
      @row-click="onRowClick"
      @row-contextmenu="onRowContextMenu"
    >
      <template #body-cell-name="props">
        <q-td :props="props" :class="{ 'cred-table__cell--selected': props.row.id === selectedId }">
          <div class="cred-table__primary">
            <span
              class="cred-table__icon"
              :class="props.row.sensitivity === 'high' ? 'cred-table__icon--high' : 'cred-table__icon--normal'"
              aria-hidden="true"
            >
              <q-icon :name="secretKindIcon(props.row.secret_kind)" size="16px" />
            </span>
            <div class="cred-table__name-col">
              <div class="cred-table__name" :title="props.row.name">{{ props.row.name }}</div>
              <div class="cred-table__site-row" @click.stop>
                <span class="cred-table__site cx-num" translate="no" :title="props.row.site">{{ props.row.site }}</span>
                <q-btn
                  flat
                  dense
                  round
                  size="xs"
                  class="cred-table__copy"
                  :icon="copiedKey === `site:${props.row.id}` ? 'check' : 'content_copy'"
                  :aria-label="t('connect.credentials.copySite')"
                  @click="copyValue(props.row.site, `site:${props.row.id}`)"
                >
                  <q-tooltip>{{
                    copiedKey === `site:${props.row.id}`
                      ? t('connect.common.copied')
                      : t('connect.credentials.copySite')
                  }}</q-tooltip>
                </q-btn>
              </div>
            </div>
          </div>
        </q-td>
      </template>

      <template #body-cell-username="props">
        <q-td :props="props" :class="{ 'cred-table__cell--selected': props.row.id === selectedId }">
          <div class="cred-table__user-row" @click.stop>
            <span class="cx-num cred-table__user-text" :title="props.row.username || undefined">
              {{ props.row.username || t('connect.common.none') }}
            </span>
            <q-btn
              v-if="props.row.username"
              flat
              dense
              round
              size="xs"
              class="cred-table__copy"
              :icon="copiedKey === `user:${props.row.id}` ? 'check' : 'content_copy'"
              :aria-label="t('connect.credentials.copyUsername')"
              @click="copyValue(props.row.username, `user:${props.row.id}`)"
            >
              <q-tooltip>{{
                copiedKey === `user:${props.row.id}`
                  ? t('connect.common.copied')
                  : t('connect.credentials.copyUsername')
              }}</q-tooltip>
            </q-btn>
          </div>
        </q-td>
      </template>

      <template #body-cell-secret_kind="props">
        <q-td :props="props" :class="{ 'cred-table__cell--selected': props.row.id === selectedId }">
          <span class="td-pill td-pill--neutral">
            <q-icon :name="secretKindIcon(props.row.secret_kind)" size="13px" aria-hidden="true" />
            {{ t(`credentialsPage.kind_${props.row.secret_kind}`) }}
          </span>
        </q-td>
      </template>

      <template #body-cell-sensitivity="props">
        <q-td :props="props" :class="{ 'cred-table__cell--selected': props.row.id === selectedId }">
          <span class="td-pill" :class="props.row.sensitivity === 'high' ? 'td-pill--warn' : 'td-pill--ok'">
            <i
              class="cap-dot"
              :class="props.row.sensitivity === 'high' ? 'cap-dot--watch' : 'cap-dot--ok'"
              aria-hidden="true"
            />
            {{ props.row.sensitivity === 'high' ? t('connect.credentials.high') : t('connect.credentials.normal') }}
          </span>
        </q-td>
      </template>

      <template #body-cell-secret="props">
        <q-td :props="props" :class="{ 'cred-table__cell--selected': props.row.id === selectedId }">
          <span class="cred-table__secret cx-num" :title="t('connect.credentials.encryptedBadge')">
            <q-icon name="lock" size="13px" aria-hidden="true" />
            {{ t('connect.credentials.maskedSecret') }}
          </span>
        </q-td>
      </template>

      <template #body-cell-updated_at="props">
        <q-td
          :props="props"
          class="cx-num cred-table__time"
          :class="{ 'cred-table__cell--selected': props.row.id === selectedId }"
          :title="formatFullCredentialTime(props.row.updated_at)"
        >
          {{ formatConnectTime(props.row.updated_at) }}
        </q-td>
      </template>

      <template #body-cell-actions="props">
        <q-td
          :props="props"
          class="cred-table__actions-cell"
          :class="{ 'cred-table__cell--selected': props.row.id === selectedId }"
          @click.stop
        >
          <div class="app-registry-cell-actions">
            <q-btn
              flat
              dense
              no-caps
              size="sm"
              icon="edit"
              :label="t('connect.common.edit')"
              @click="emit('edit', props.row)"
            />
            <q-btn flat dense round size="sm" icon="more_horiz" :aria-label="t('connect.common.more')">
              <q-menu anchor="bottom right" self="top right">
                <q-list dense>
                  <q-item v-close-popup clickable @click="emit('open', props.row)">
                    <q-item-section avatar><q-icon name="visibility" size="16px" /></q-item-section>
                    <q-item-section>{{ t('connect.common.inspect') }}</q-item-section>
                  </q-item>
                  <q-item v-close-popup clickable @click="emit('rotate', props.row)">
                    <q-item-section avatar><q-icon name="key" size="16px" /></q-item-section>
                    <q-item-section>{{ t('connect.credentials.rotate') }}</q-item-section>
                  </q-item>
                  <q-separator />
                  <q-item v-close-popup clickable @click="emit('delete', props.row)">
                    <q-item-section avatar><q-icon name="delete" size="16px" color="negative" /></q-item-section>
                    <q-item-section class="text-negative">{{ t('connect.common.remove') }}</q-item-section>
                  </q-item>
                </q-list>
              </q-menu>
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
import AppRegistryTable from '../layout/AppRegistryTable.vue';
import type { CredentialRow } from '../../features/credentials/types';
import { formatFullCredentialTime, secretKindIcon } from '../../features/credentials/credentialUi';
import { formatConnectTime } from '../../features/connect/format';

defineProps<{
  rows: CredentialRow[];
  loading?: boolean;
  selectedId?: string;
}>();

const emit = defineEmits<{
  open: [row: CredentialRow];
  edit: [row: CredentialRow];
  rotate: [row: CredentialRow];
  delete: [row: CredentialRow];
  contextmenu: [event: MouseEvent, row: CredentialRow];
}>();

const { t } = useI18n();
const copiedKey = ref('');
let copyTimer: number | null = null;

const columns = computed(() => [
  { name: 'name', label: t('credentialsPage.colName'), field: 'name', align: 'left' as const },
  { name: 'username', label: t('connect.credentials.facts.username'), field: 'username', align: 'left' as const },
  { name: 'secret_kind', label: t('connect.credentials.facts.kind'), field: 'secret_kind', align: 'left' as const },
  {
    name: 'sensitivity',
    label: t('connect.credentials.facts.sensitivity'),
    field: 'sensitivity',
    align: 'left' as const,
  },
  { name: 'secret', label: t('connect.credentials.facts.secret'), field: 'id', align: 'left' as const },
  { name: 'updated_at', label: t('credentialsPage.colUpdatedAt'), field: 'updated_at', align: 'right' as const },
  { name: 'actions', label: '', field: 'id', align: 'right' as const },
]);

function onRowClick(_evt: Event, row: CredentialRow) {
  emit('open', row);
}

function onRowContextMenu(evt: MouseEvent, row: CredentialRow) {
  evt.preventDefault();
  evt.stopPropagation();
  emit('contextmenu', evt, row);
}

async function copyValue(value: string, key: string) {
  if (!value) return;
  try {
    await navigator.clipboard.writeText(value);
    copiedKey.value = key;
    if (copyTimer) window.clearTimeout(copyTimer);
    copyTimer = window.setTimeout(() => {
      copiedKey.value = '';
      copyTimer = null;
    }, 1500);
  } catch {
    // 忽略无剪贴板权限时的错误
  }
}

onBeforeUnmount(() => {
  if (copyTimer) window.clearTimeout(copyTimer);
});
</script>

<style scoped lang="sass">
.cred-table :deep(tbody tr)
  cursor: pointer

.cred-table__cell--selected
  background: var(--nt-accent-soft)

.cred-table__primary
  display: flex
  align-items: flex-start
  gap: var(--nt-space-3)
  min-width: 0

.cred-table__icon
  display: inline-flex
  flex: none
  align-items: center
  justify-content: center
  width: 32px
  height: 32px
  border-radius: var(--nt-radius-m)

.cred-table__icon--normal
  background: var(--nt-accent-soft)
  border: 1px solid color-mix(in srgb, var(--nt-accent) 34%, transparent)
  color: var(--nt-accent)

.cred-table__icon--high
  background: color-mix(in srgb, var(--nt-warn) 12%, transparent)
  border: 1px solid color-mix(in srgb, var(--nt-warn) 40%, transparent)
  color: var(--nt-warn)

.cred-table__name-col
  display: flex
  flex-direction: column
  gap: calc(var(--nt-space-1) / 2)
  min-width: 0

.cred-table__name
  color: var(--nt-text-0)
  font-weight: 600
  line-height: 1.3
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap
  max-width: 280px

.cred-table__site-row,
.cred-table__user-row
  display: inline-flex
  align-items: center
  gap: var(--nt-space-1)
  min-width: 0
  max-width: 240px

.cred-table__site,
.cred-table__user-text
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap

.cred-table__copy
  flex: none
  opacity: 0.45
  color: var(--nt-text-2)

  &:hover,
  &:focus-visible
    opacity: 1
    color: var(--nt-accent)

.cred-table__secret
  display: inline-flex
  align-items: center
  gap: var(--nt-space-1)
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)

.cred-table__time
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  white-space: nowrap

.cred-table__actions-cell
  white-space: nowrap
</style>
