<template>
  <article
    class="cred-card"
    :class="{
      'cred-card--selected': selected,
      'cred-card--high': row.sensitivity === 'high',
    }"
    tabindex="0"
    :aria-label="row.name"
    :aria-current="selected ? 'true' : undefined"
    @click="emit('open', row)"
    @keydown.enter.self.prevent="emit('open', row)"
    @keydown.space.self.prevent="emit('open', row)"
    @contextmenu.prevent.stop="emit('contextmenu', $event, row)"
  >
    <header class="cred-card__head">
      <span
        class="cred-card__icon"
        :class="row.sensitivity === 'high' ? 'cred-card__icon--high' : 'cred-card__icon--normal'"
        aria-hidden="true"
      >
        <q-icon :name="kindIcon" size="18px" />
      </span>

      <div class="cred-card__host-wrap" @click.stop @keydown.stop>
        <span class="cred-card__host cx-num" translate="no" :title="row.site">{{ row.site }}</span>
        <q-btn
          flat
          dense
          round
          size="xs"
          class="cred-card__copy"
          :icon="copiedField === 'site' ? 'check' : 'content_copy'"
          :aria-label="t('connect.credentials.copySite')"
          @click="copyValue(row.site, 'site')"
        >
          <q-tooltip>{{
            copiedField === 'site' ? t('connect.common.copied') : t('connect.credentials.copySite')
          }}</q-tooltip>
        </q-btn>
      </div>

      <span class="td-pill cred-card__sens" :class="row.sensitivity === 'high' ? 'td-pill--warn' : 'td-pill--ok'">
        <i class="cap-dot" :class="row.sensitivity === 'high' ? 'cap-dot--watch' : 'cap-dot--ok'" aria-hidden="true" />
        {{ row.sensitivity === 'high' ? t('connect.credentials.high') : t('connect.credentials.normal') }}
        <q-tooltip max-width="260px">
          {{
            row.sensitivity === 'high'
              ? t('connect.credentials.policyHighTip')
              : t('connect.credentials.policyNormalTip')
          }}
        </q-tooltip>
      </span>
    </header>

    <div class="cred-card__identity">
      <h3 class="cred-card__title" :title="row.name">{{ row.name }}</h3>
      <p class="cred-card__note" :class="{ 'cred-card__note--empty': !row.note }" :title="row.note || undefined">
        {{ row.note || t('connect.credentials.noNote') }}
      </p>
    </div>

    <dl class="cred-card__facts">
      <div class="cred-card__fact">
        <dt>{{ t('connect.credentials.facts.kind') }}</dt>
        <dd class="cred-card__fact-kind">
          <q-icon :name="kindIcon" size="13px" aria-hidden="true" />
          <span>{{ t(`credentialsPage.kind_${row.secret_kind}`) }}</span>
        </dd>
      </div>

      <div class="cred-card__fact">
        <dt>{{ t('connect.credentials.facts.username') }}</dt>
        <dd class="cred-card__fact-user" @click.stop @keydown.stop>
          <span class="cred-card__fact-text cx-num" :title="row.username || undefined">
            {{ row.username || t('connect.common.none') }}
          </span>
          <q-btn
            v-if="row.username"
            flat
            dense
            round
            size="xs"
            class="cred-card__copy"
            :icon="copiedField === 'username' ? 'check' : 'content_copy'"
            :aria-label="t('connect.credentials.copyUsername')"
            @click="copyValue(row.username, 'username')"
          >
            <q-tooltip>{{
              copiedField === 'username' ? t('connect.common.copied') : t('connect.credentials.copyUsername')
            }}</q-tooltip>
          </q-btn>
        </dd>
      </div>

      <div class="cred-card__fact">
        <dt>{{ t('connect.credentials.facts.secret') }}</dt>
        <dd class="cred-card__fact-secret cx-num" :title="t('connect.credentials.encryptedBadge')">
          <q-icon name="lock" size="12px" aria-hidden="true" />
          <span>{{ t('connect.credentials.maskedSecret') }}</span>
        </dd>
      </div>
    </dl>

    <footer class="cred-card__foot">
      <span class="cred-card__time cx-num" :title="fullUpdatedTime">
        {{ t('connect.common.updatedAt') }} {{ updatedTime }}
      </span>
      <div class="cred-card__actions" @click.stop @keydown.stop>
        <q-btn flat dense no-caps size="sm" icon="edit" :label="t('connect.common.edit')" @click="emit('edit', row)" />
        <q-btn flat dense round size="sm" icon="more_horiz" :aria-label="t('connect.common.more')">
          <q-menu anchor="bottom right" self="top right">
            <q-list dense>
              <q-item v-close-popup clickable @click="emit('open', row)">
                <q-item-section avatar><q-icon name="visibility" size="16px" /></q-item-section>
                <q-item-section>{{ t('connect.common.inspect') }}</q-item-section>
              </q-item>
              <q-item v-close-popup clickable @click="emit('rotate', row)">
                <q-item-section avatar><q-icon name="key" size="16px" /></q-item-section>
                <q-item-section>{{ t('connect.credentials.rotate') }}</q-item-section>
              </q-item>
              <q-item v-close-popup clickable @click="copyValue(row.site, 'site')">
                <q-item-section avatar><q-icon name="content_copy" size="16px" /></q-item-section>
                <q-item-section>{{ t('connect.credentials.copySite') }}</q-item-section>
              </q-item>
              <q-item v-if="row.username" v-close-popup clickable @click="copyValue(row.username, 'username')">
                <q-item-section avatar><q-icon name="person" size="16px" /></q-item-section>
                <q-item-section>{{ t('connect.credentials.copyUsername') }}</q-item-section>
              </q-item>
              <q-item
                v-if="hasSafeUrl"
                v-close-popup
                clickable
                tag="a"
                :href="row.url"
                target="_blank"
                rel="noopener noreferrer"
              >
                <q-item-section avatar><q-icon name="open_in_new" size="16px" /></q-item-section>
                <q-item-section>{{ t('connect.credentials.openUrl') }}</q-item-section>
              </q-item>
              <q-separator />
              <q-item v-close-popup clickable @click="emit('delete', row)">
                <q-item-section avatar><q-icon name="delete" size="16px" color="negative" /></q-item-section>
                <q-item-section class="text-negative">{{ t('connect.common.remove') }}</q-item-section>
              </q-item>
            </q-list>
          </q-menu>
        </q-btn>
      </div>
    </footer>
  </article>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import type { CredentialRow } from '../../features/credentials/types';
import { formatFullCredentialTime, isSafeHttpUrl, secretKindIcon } from '../../features/credentials/credentialUi';
import { formatConnectTime } from '../../features/connect/format';

const props = defineProps<{
  row: CredentialRow;
  selected?: boolean;
}>();

const emit = defineEmits<{
  open: [row: CredentialRow];
  edit: [row: CredentialRow];
  rotate: [row: CredentialRow];
  delete: [row: CredentialRow];
  contextmenu: [event: MouseEvent, row: CredentialRow];
}>();

const { t } = useI18n();
const copiedField = ref<'' | 'site' | 'username'>('');
let copyTimer: number | null = null;

const kindIcon = computed(() => secretKindIcon(props.row.secret_kind));
const hasSafeUrl = computed(() => isSafeHttpUrl(props.row.url));
const updatedTime = computed(() => formatConnectTime(props.row.updated_at));
const fullUpdatedTime = computed(() => formatFullCredentialTime(props.row.updated_at));

async function copyValue(value: string, field: 'site' | 'username') {
  if (!value) return;
  try {
    await navigator.clipboard.writeText(value);
    copiedField.value = field;
    if (copyTimer) window.clearTimeout(copyTimer);
    copyTimer = window.setTimeout(() => {
      copiedField.value = '';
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
.cred-card
  position: relative
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)
  height: 100%
  min-width: 0
  padding: var(--nt-space-4)
  background: var(--nt-glass-panel, var(--nt-bg-1))
  border: 1px solid var(--nt-border-1)
  border-radius: var(--nt-radius-l)
  box-shadow: var(--glass-inner-highlight)
  cursor: pointer
  outline: none
  transition: border-color var(--nt-transition), box-shadow var(--nt-transition), transform var(--nt-transition)

  &:hover
    border-color: var(--nt-accent-border)
    box-shadow: var(--glass-inner-highlight), var(--nt-glow-soft)
    transform: translateY(-1px)

    .cred-card__copy
      opacity: 1

  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 2px
    border-color: var(--nt-warn)

.cred-card--high
  &:hover
    border-color: color-mix(in srgb, var(--nt-warn) 56%, transparent)

.cred-card--selected
  background: linear-gradient(180deg, var(--nt-accent-soft), transparent 64%), var(--nt-glass-panel, var(--nt-bg-1))
  border-color: var(--nt-accent-border)
  box-shadow: var(--glass-inner-highlight), var(--nt-glow-soft)

.cred-card__head
  display: flex
  align-items: center
  gap: var(--nt-space-2)
  min-width: 0

.cred-card__icon
  display: inline-flex
  flex: none
  align-items: center
  justify-content: center
  width: 32px
  height: 32px
  border-radius: var(--nt-radius-m)

.cred-card__icon--normal
  background: var(--nt-accent-soft)
  border: 1px solid color-mix(in srgb, var(--nt-accent) 36%, transparent)
  color: var(--nt-accent)

.cred-card__icon--high
  background: color-mix(in srgb, var(--nt-warn) 12%, transparent)
  border: 1px solid color-mix(in srgb, var(--nt-warn) 42%, transparent)
  color: var(--nt-warn)

.cred-card__host-wrap
  display: inline-flex
  flex: 1 1 auto
  align-items: center
  gap: var(--nt-space-1)
  min-width: 0

.cred-card__host
  overflow: hidden
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  text-overflow: ellipsis
  white-space: nowrap

.cred-card__copy
  flex: none
  opacity: 0.45
  color: var(--nt-text-2)
  transition: opacity var(--nt-transition), color var(--nt-transition)

  &:hover,
  &:focus-visible
    opacity: 1
    color: var(--nt-accent)

.cred-card__sens
  flex: none

.cred-card__identity
  display: flex
  flex-direction: column
  gap: var(--nt-space-1)
  min-width: 0

.cred-card__title
  margin: 0
  overflow: hidden
  color: var(--nt-text-0)
  font-size: var(--nt-fs-title)
  font-weight: 600
  line-height: 1.35
  text-overflow: ellipsis
  white-space: nowrap

.cred-card__note
  display: -webkit-box
  min-height: calc(var(--nt-fs-caption) * 1.55 * 2)
  margin: 0
  overflow: hidden
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  line-height: 1.55
  -webkit-box-orient: vertical
  -webkit-line-clamp: 2

.cred-card__note--empty
  color: var(--nt-text-3)

.cred-card__facts
  display: grid
  grid-template-columns: repeat(3, minmax(0, 1fr))
  gap: var(--nt-space-2)
  margin: 0
  padding: var(--nt-space-2) var(--nt-space-3)
  background: var(--nt-tile-bg)
  border: 1px solid var(--nt-border-0)
  border-radius: var(--nt-radius-m)

.cred-card__fact
  display: flex
  flex-direction: column
  gap: calc(var(--nt-space-1) / 2)
  min-width: 0

  dt
    color: var(--nt-text-3)
    font-size: var(--nt-fs-micro)
    line-height: 1.25
    overflow: hidden
    text-overflow: ellipsis
    white-space: nowrap

  dd
    display: inline-flex
    align-items: center
    gap: var(--nt-space-1)
    min-width: 0
    margin: 0
    color: var(--nt-text-0)
    font-size: var(--nt-fs-caption)
    font-weight: 500
    line-height: 1.35

.cred-card__fact-kind
  color: var(--nt-text-1)

.cred-card__fact-text
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap

.cred-card__fact-secret
  color: var(--nt-text-2)
  letter-spacing: 0.04em

.cred-card__foot
  display: flex
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-2)
  margin-top: auto
  padding-top: var(--nt-space-2)
  border-top: 1px solid var(--nt-border-0)

.cred-card__time
  overflow: hidden
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)
  text-overflow: ellipsis
  white-space: nowrap

.cred-card__actions
  display: inline-flex
  flex: none
  align-items: center
  gap: var(--nt-space-1)
</style>
