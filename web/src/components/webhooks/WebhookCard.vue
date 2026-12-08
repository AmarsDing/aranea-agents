<template>
  <article
    class="wh-card"
    :class="{
      'wh-card--selected': selected,
      'wh-card--off': !row.enabled,
    }"
    tabindex="0"
    :aria-label="row.name"
    :aria-current="selected ? 'true' : undefined"
    @click="emit('open', row)"
    @keydown.enter.self.prevent="emit('open', row)"
    @keydown.space.self.prevent="emit('open', row)"
    @contextmenu.prevent.stop="emit('contextmenu', $event, row)"
  >
    <header class="wh-card__head">
      <span class="wh-card__icon" :class="row.enabled ? 'wh-card__icon--on' : 'wh-card__icon--off'" aria-hidden="true">
        <q-icon name="send" size="17px" />
      </span>

      <div class="wh-card__host-wrap" @click.stop @keydown.stop>
        <span class="wh-card__host cx-num" translate="no" :title="row.url">{{ host }}</span>
        <q-btn
          flat
          dense
          round
          size="xs"
          class="wh-card__copy"
          :icon="copied ? 'check' : 'content_copy'"
          :aria-label="t('connect.webhooks.copyUrl')"
          @click="copyUrl"
        >
          <q-tooltip>{{ copied ? t('connect.common.copied') : t('connect.webhooks.copyUrl') }}</q-tooltip>
        </q-btn>
      </div>

      <div class="wh-card__state" @click.stop @keydown.stop>
        <span class="td-pill" :class="row.enabled ? 'td-pill--ok' : 'td-pill--neutral'">
          <i class="cap-dot" :class="row.enabled ? 'cap-dot--ok' : 'cap-dot--off'" aria-hidden="true" />
          {{ row.enabled ? t('connect.common.enabled') : t('connect.common.disabled') }}
        </span>
        <q-toggle
          :model-value="row.enabled"
          dense
          :disable="busy"
          :aria-label="row.enabled ? t('connect.common.disable') : t('connect.common.enable')"
          @update:model-value="emit('toggle', row, Boolean($event))"
        />
      </div>
    </header>

    <div class="wh-card__identity">
      <h3 class="wh-card__title" :title="row.name">{{ row.name }}</h3>
      <p class="wh-card__url cx-num" translate="no" :title="row.url">{{ row.url }}</p>
    </div>

    <ul v-if="events.length" class="wh-card__tags" role="list">
      <li v-for="evt in visibleEvents" :key="evt" class="wh-card__tag">
        <q-icon :name="eventIcon(evt)" size="12px" aria-hidden="true" />
        <span>{{ eventLabel(evt) }}</span>
      </li>
      <li v-if="extraEventsCount > 0" class="wh-card__tag wh-card__tag--more cx-num">+{{ extraEventsCount }}</li>
    </ul>

    <dl class="wh-card__facts">
      <div class="wh-card__fact">
        <dt>{{ t('connect.webhooks.facts.events') }}</dt>
        <dd class="cx-num">{{ t('connect.webhooks.facts.eventsCount', { count: events.length }) }}</dd>
      </div>

      <div class="wh-card__fact">
        <dt>{{ t('connect.webhooks.facts.signing') }}</dt>
        <dd :class="row.secret ? 'wh-card__val--ok' : 'wh-card__val--warn'">
          <q-icon :name="row.secret ? 'verified_user' : 'shield'" size="13px" aria-hidden="true" />
          <span class="wh-card__fact-text">
            {{ row.secret ? t('connect.webhooks.facts.signed') : t('connect.webhooks.facts.unsigned') }}
          </span>
        </dd>
      </div>

      <div class="wh-card__fact">
        <dt>{{ t('connect.webhooks.testTitle') }}</dt>
        <dd
          class="cx-num"
          :class="lastTest ? (lastTest.success ? 'wh-card__val--ok' : 'wh-card__val--danger') : 'wh-card__val--muted'"
        >
          <span class="wh-card__fact-text">{{ testSummary }}</span>
        </dd>
      </div>
    </dl>

    <footer class="wh-card__foot">
      <span class="wh-card__time cx-num" :title="fullUpdatedTime">
        {{ t('connect.common.updatedAt') }} {{ updatedTime }}
      </span>
      <div class="wh-card__actions" @click.stop @keydown.stop>
        <q-btn
          flat
          dense
          no-caps
          size="sm"
          icon="send"
          :label="t('connect.webhooks.testShort')"
          :loading="testing"
          :disable="testDisabled"
          @click="emit('test', row)"
        />
        <q-btn flat dense no-caps size="sm" icon="edit" :label="t('connect.common.edit')" @click="emit('edit', row)" />
        <q-btn flat dense round size="sm" icon="more_horiz" :aria-label="t('connect.common.more')">
          <q-menu anchor="bottom right" self="top right">
            <q-list dense>
              <q-item v-close-popup clickable @click="emit('open', row)">
                <q-item-section avatar><q-icon name="visibility" size="16px" /></q-item-section>
                <q-item-section>{{ t('connect.common.inspect') }}</q-item-section>
              </q-item>
              <q-item v-close-popup clickable @click="emit('test', row)">
                <q-item-section avatar><q-icon name="send" size="16px" /></q-item-section>
                <q-item-section>{{ t('connect.webhooks.testRun') }}</q-item-section>
              </q-item>
              <q-item v-close-popup clickable @click="emit('edit', row)">
                <q-item-section avatar><q-icon name="edit" size="16px" /></q-item-section>
                <q-item-section>{{ t('connect.webhooks.editAction') }}</q-item-section>
              </q-item>
              <q-item v-close-popup clickable @click="emit('toggle', row, !row.enabled)">
                <q-item-section avatar>
                  <q-icon :name="row.enabled ? 'pause_circle' : 'play_circle'" size="16px" />
                </q-item-section>
                <q-item-section>
                  {{ row.enabled ? t('connect.common.disable') : t('connect.common.enable') }}
                </q-item-section>
              </q-item>
              <q-item v-close-popup clickable @click="copyUrl">
                <q-item-section avatar><q-icon name="content_copy" size="16px" /></q-item-section>
                <q-item-section>{{ t('connect.webhooks.copyUrl') }}</q-item-section>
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
import type { WebhookRow } from '../../features/webhooks/types';
import type { WebhookTestSnapshot } from '../../features/webhooks/useWebhooksPage';
import { formatConnectTime, hostOf } from '../../features/connect/format';
import { formatFullWebhookTime, getWebhookEventMeta, parseWebhookEvents } from '../../features/webhooks/webhookUi';

const props = defineProps<{
  row: WebhookRow;
  selected?: boolean;
  busy?: boolean;
  testing?: boolean;
  testDisabled?: boolean;
  lastTest?: WebhookTestSnapshot;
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
const copied = ref(false);
let copyTimer: number | null = null;

const host = computed(() => hostOf(props.row.url));
const events = computed(() => parseWebhookEvents(props.row.event_types_json));
const visibleEvents = computed(() => events.value.slice(0, 3));
const extraEventsCount = computed(() => Math.max(0, events.value.length - 3));
const updatedTime = computed(() => formatConnectTime(props.row.updated_at));
const fullUpdatedTime = computed(() => formatFullWebhookTime(props.row.updated_at));

const testSummary = computed(() => {
  if (!props.lastTest) return t('connect.common.none');
  if (props.lastTest.success) {
    return t('connect.webhooks.testOk', {
      status: props.lastTest.status_code,
      duration: props.lastTest.duration_ms,
    });
  }
  return t('connect.common.abnormal');
});

function eventIcon(evt: string): string {
  return getWebhookEventMeta(evt)?.icon ?? 'bolt';
}

async function copyUrl() {
  if (!props.row.url) return;
  try {
    await navigator.clipboard.writeText(props.row.url);
    copied.value = true;
    if (copyTimer) window.clearTimeout(copyTimer);
    copyTimer = window.setTimeout(() => {
      copied.value = false;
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
.wh-card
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

    .wh-card__copy
      opacity: 1

  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 2px
    border-color: var(--nt-warn)

.wh-card--selected
  background: linear-gradient(180deg, var(--nt-accent-soft), transparent 64%), var(--nt-glass-panel, var(--nt-bg-1))
  border-color: var(--nt-accent-border)
  box-shadow: var(--glass-inner-highlight), var(--nt-glow-soft)

.wh-card--off
  .wh-card__title,
  .wh-card__icon
    opacity: 0.65

.wh-card__head
  display: flex
  align-items: center
  gap: var(--nt-space-2)
  min-width: 0

.wh-card__icon
  display: inline-flex
  flex: none
  align-items: center
  justify-content: center
  width: 32px
  height: 32px
  border-radius: var(--nt-radius-m)

.wh-card__icon--on
  background: var(--nt-accent-soft)
  border: 1px solid color-mix(in srgb, var(--nt-accent) 36%, transparent)
  color: var(--nt-accent)

.wh-card__icon--off
  background: var(--nt-tile-bg)
  border: 1px solid var(--nt-border-1)
  color: var(--nt-text-3)

.wh-card__host-wrap
  display: inline-flex
  flex: 1 1 auto
  align-items: center
  gap: var(--nt-space-1)
  min-width: 0

.wh-card__host
  overflow: hidden
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  text-overflow: ellipsis
  white-space: nowrap

.wh-card__copy
  flex: none
  opacity: 0.45
  color: var(--nt-text-2)
  transition: opacity var(--nt-transition), color var(--nt-transition)

  &:hover,
  &:focus-visible
    opacity: 1
    color: var(--nt-accent)

.wh-card__state
  display: inline-flex
  flex: none
  align-items: center
  gap: var(--nt-space-1)

.wh-card__identity
  display: flex
  flex-direction: column
  gap: var(--nt-space-1)
  min-width: 0

.wh-card__title
  margin: 0
  overflow: hidden
  color: var(--nt-text-0)
  font-size: var(--nt-fs-title)
  font-weight: 600
  line-height: 1.35
  text-overflow: ellipsis
  white-space: nowrap

.wh-card__url
  margin: 0
  overflow: hidden
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  line-height: 1.45
  text-overflow: ellipsis
  white-space: nowrap

.wh-card__tags
  display: flex
  flex-wrap: wrap
  gap: var(--nt-space-1)
  margin: 0
  padding: 0
  list-style: none

.wh-card__tag
  display: inline-flex
  align-items: center
  gap: calc(var(--nt-space-1) / 2)
  padding: 2px var(--nt-space-2)
  border-radius: var(--nt-radius-pill)
  background: var(--nt-tile-bg)
  border: 1px solid var(--nt-border-0)
  color: var(--nt-text-1)
  font-size: var(--nt-fs-micro)
  line-height: 1.4

.wh-card__tag--more
  color: var(--nt-text-3)

.wh-card__facts
  display: grid
  grid-template-columns: repeat(3, minmax(0, 1fr))
  gap: var(--nt-space-2)
  margin: 0
  padding: var(--nt-space-2) var(--nt-space-3)
  background: var(--nt-tile-bg)
  border: 1px solid var(--nt-border-0)
  border-radius: var(--nt-radius-m)

.wh-card__fact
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
    gap: calc(var(--nt-space-1) / 2)
    min-width: 0
    margin: 0
    color: var(--nt-text-0)
    font-size: var(--nt-fs-caption)
    font-weight: 500
    line-height: 1.35

.wh-card__fact-text
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap

.wh-card__val--ok
  color: var(--nt-success)

.wh-card__val--warn
  color: var(--nt-warn)

.wh-card__val--danger
  color: var(--nt-danger)

.wh-card__val--muted
  color: var(--nt-text-3)

.wh-card__foot
  display: flex
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-2)
  margin-top: auto
  padding-top: var(--nt-space-2)
  border-top: 1px solid var(--nt-border-0)

.wh-card__time
  overflow: hidden
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)
  text-overflow: ellipsis
  white-space: nowrap

.wh-card__actions
  display: inline-flex
  flex: none
  align-items: center
  gap: var(--nt-space-1)
</style>
