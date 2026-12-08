<template>
  <AppRegistryInspector
    :model-value="open"
    :title="webhook?.name ?? ''"
    :eyebrow="webhook ? `WEBHOOK / ${hostOf(webhook.url)}` : undefined"
    @update:model-value="emit('update:open', $event)"
  >
    <div v-if="webhook" class="wd-inspect">
      <!-- 1. 身份头卡 -->
      <div class="wd-hero">
        <div class="wd-hero__top">
          <span
            class="wd-hero__icon"
            :class="webhook.enabled ? 'wd-hero__icon--on' : 'wd-hero__icon--off'"
            aria-hidden="true"
          >
            <q-icon name="send" size="20px" />
          </span>
          <div class="wd-hero__copy">
            <div class="wd-hero__host-row">
              <code class="wd-hero__host cx-num" translate="no" :title="webhook.url">{{ hostOf(webhook.url) }}</code>
              <q-btn
                flat
                dense
                round
                size="xs"
                class="wd-copy-btn"
                :icon="copied ? 'check' : 'content_copy'"
                :aria-label="t('connect.webhooks.copyUrl')"
                @click="copyUrl"
              >
                <q-tooltip>{{ copied ? t('connect.common.copied') : t('connect.webhooks.copyUrl') }}</q-tooltip>
              </q-btn>
              <span class="wd-hero__spacer" />
              <q-toggle
                :model-value="webhook.enabled"
                dense
                :disable="busy"
                :aria-label="webhook.enabled ? t('connect.common.disable') : t('connect.common.enable')"
                @update:model-value="emit('toggle', webhook, Boolean($event))"
              />
            </div>

            <div class="wd-hero__pills">
              <span class="td-pill" :class="webhook.enabled ? 'td-pill--ok' : 'td-pill--neutral'">
                <i class="cap-dot" :class="webhook.enabled ? 'cap-dot--ok' : 'cap-dot--off'" aria-hidden="true" />
                {{ webhook.enabled ? t('connect.common.enabled') : t('connect.common.disabled') }}
              </span>
              <span class="td-pill" :class="webhook.secret ? 'td-pill--ok' : 'td-pill--warn'">
                <q-icon :name="webhook.secret ? 'verified_user' : 'shield'" size="12px" aria-hidden="true" />
                {{ webhook.secret ? t('connect.webhooks.facts.signed') : t('connect.webhooks.facts.unsigned') }}
              </span>
              <span v-if="headerEntries.length" class="td-pill td-pill--neutral cx-num">
                {{ t('connect.webhooks.facts.headersCount', { count: headerEntries.length }) }}
              </span>
            </div>
          </div>
        </div>

        <!-- 3 列关键指标 -->
        <div class="wd-summary">
          <div class="wd-summary__cell">
            <span class="wd-summary__label">{{ t('connect.webhooks.facts.events') }}</span>
            <strong class="wd-summary__val cx-num">
              {{ t('connect.webhooks.facts.eventsCount', { count: events.length }) }}
            </strong>
          </div>
          <div class="wd-summary__cell">
            <span class="wd-summary__label">{{ t('connect.webhooks.facts.signing') }}</span>
            <strong class="wd-summary__val" :class="webhook.secret ? 'wd-summary__val--ok' : 'wd-summary__val--warn'">
              {{ webhook.secret ? t('connect.webhooks.facts.signed') : t('connect.webhooks.facts.unsigned') }}
            </strong>
          </div>
          <div class="wd-summary__cell">
            <span class="wd-summary__label">{{ t('connect.webhooks.testTitle') }}</span>
            <strong
              class="wd-summary__val cx-num"
              :class="
                lastTest
                  ? lastTest.success
                    ? 'wd-summary__val--ok'
                    : 'wd-summary__val--danger'
                  : 'wd-summary__val--muted'
              "
            >
              {{ summaryTestLabel }}
            </strong>
          </div>
        </div>
      </div>

      <!-- 2. 完整接收地址 -->
      <section class="wd-section">
        <div class="wd-url-box">
          <div class="wd-url-box__head">
            <span class="wd-url-box__label">{{ t('connect.webhooks.facts.url') }}</span>
            <q-btn
              flat
              dense
              round
              size="xs"
              class="wd-copy-btn"
              :icon="copied ? 'check' : 'content_copy'"
              :aria-label="t('connect.webhooks.copyUrl')"
              @click="copyUrl"
            >
              <q-tooltip>{{ copied ? t('connect.common.copied') : t('connect.webhooks.copyUrl') }}</q-tooltip>
            </q-btn>
          </div>
          <code class="wd-url-box__text cx-num" translate="no">{{ webhook.url }}</code>
        </div>
      </section>

      <!-- 3. 订阅事件 -->
      <section class="wd-section">
        <header class="wd-section__head">
          <h3 class="wd-section__title">
            <span>{{ t('connect.webhooks.facts.events') }}</span>
            <span class="wd-count-badge cx-num">{{ events.length }}</span>
          </h3>
        </header>
        <ul class="wd-event-list" role="list">
          <li v-for="evt in events" :key="evt" class="wd-event-item">
            <q-icon :name="eventIcon(evt)" size="15px" class="wd-event-item__icon" aria-hidden="true" />
            <span class="wd-event-item__name">{{ eventLabel(evt) }}</span>
            <code class="wd-event-item__code cx-num" translate="no">{{ evt }}</code>
          </li>
        </ul>
      </section>

      <!-- 4. 签名与请求头 -->
      <section class="wd-section">
        <header class="wd-section__head">
          <h3 class="wd-section__title">{{ t('connect.webhooks.signingSectionTitle') }}</h3>
          <button type="button" class="app-hint-btn" :aria-label="t('connect.webhooks.signingVerifyHint')">
            <q-icon name="error_outline" size="15px" aria-hidden="true" />
            <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="320px">
              {{ t('connect.webhooks.signingVerifyHint') }}
            </q-tooltip>
          </button>
        </header>

        <div class="wd-signing-box">
          <div class="wd-signing-box__row">
            <span class="wd-signing-box__val">
              <q-icon :name="webhook.secret ? 'verified_user' : 'shield'" size="15px" aria-hidden="true" />
              <span>{{
                webhook.secret ? t('connect.webhooks.facts.signedFull') : t('connect.webhooks.facts.unsigned')
              }}</span>
            </span>
            <q-btn
              flat
              dense
              no-caps
              size="sm"
              color="primary"
              icon="key"
              :label="webhook.secret ? t('connect.webhooks.replaceSigning') : t('connect.webhooks.configureSigning')"
              @click="emit('edit-secret', webhook)"
            />
          </div>
        </div>

        <ul v-if="headerEntries.length" class="wd-headers-list" role="list">
          <li v-for="[k, v] in headerEntries" :key="k" class="wd-headers-item">
            <code class="wd-headers-item__key cx-num" translate="no">{{ k }}</code>
            <span class="wd-headers-item__val cx-num" translate="no" :title="v">{{ v }}</span>
          </li>
        </ul>
        <div v-else class="wd-empty-tile">
          <q-icon name="tune" size="15px" aria-hidden="true" />
          <span>{{ t('connect.webhooks.facts.noHeaders') }}</span>
        </div>
      </section>

      <!-- 5. 连通性测试 -->
      <section class="wd-section" aria-live="polite">
        <header class="wd-section__head">
          <h3 class="wd-section__title">{{ t('connect.webhooks.testTitle') }}</h3>
          <button type="button" class="app-hint-btn" :aria-label="t('connect.webhooks.testHint')">
            <q-icon name="error_outline" size="15px" aria-hidden="true" />
            <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="320px">
              {{ t('connect.webhooks.testHint') }}
            </q-tooltip>
          </button>
          <span class="wd-section__spacer" />
          <q-btn
            flat
            dense
            no-caps
            size="xs"
            color="primary"
            icon="send"
            :label="t('connect.webhooks.testRun')"
            :loading="testing"
            @click="emit('test', webhook)"
          />
        </header>

        <div v-if="lastTest" class="wd-test-card" :class="lastTest.success ? 'wd-test-card--ok' : 'wd-test-card--fail'">
          <div class="wd-test-card__top">
            <span class="td-pill" :class="lastTest.success ? 'td-pill--ok' : 'td-pill--danger'">
              <q-icon :name="lastTest.success ? 'check_circle' : 'error'" size="12px" aria-hidden="true" />
              {{ lastTest.success ? t('connect.webhooks.testOkBadge') : t('connect.webhooks.testFailBadge') }}
            </span>
            <span v-if="lastTest.tested_at" class="wd-test-card__time cx-num">
              {{ t('connect.webhooks.testLastAt', { time: formatConnectTime(lastTest.tested_at) }) }}
            </span>
          </div>
          <p class="wd-test-card__detail cx-num">
            {{
              lastTest.success
                ? t('connect.webhooks.testOk', { status: lastTest.status_code, duration: lastTest.duration_ms })
                : t('connect.webhooks.testFail', { error: lastTest.error || `HTTP ${lastTest.status_code}` })
            }}
          </p>
        </div>
        <div v-else class="wd-empty-tile">
          <q-icon name="network_check" size="15px" aria-hidden="true" />
          <span>{{ t('connect.webhooks.testNever') }}</span>
        </div>
      </section>

      <!-- 6. 时间戳 -->
      <div class="wd-time-grid">
        <div class="wd-time-cell">
          <span class="wd-time-cell__label">{{ t('connect.common.createdAt') }}</span>
          <span class="wd-time-cell__val cx-num" :title="formatFullWebhookTime(webhook.created_at)">
            {{ formatConnectTime(webhook.created_at) }}
          </span>
        </div>
        <div class="wd-time-cell">
          <span class="wd-time-cell__label">{{ t('connect.common.updatedAt') }}</span>
          <span class="wd-time-cell__val cx-num" :title="formatFullWebhookTime(webhook.updated_at)">
            {{ formatConnectTime(webhook.updated_at) }}
          </span>
        </div>
      </div>
    </div>

    <template v-if="webhook" #footer>
      <div class="wd-footer">
        <div class="wd-footer__left">
          <q-btn
            unelevated
            dense
            no-caps
            color="primary"
            icon="send"
            :label="t('connect.webhooks.testRun')"
            :loading="testing"
            @click="emit('test', webhook)"
          />
          <q-btn
            flat
            dense
            no-caps
            icon="edit"
            :label="t('connect.webhooks.editAction')"
            @click="emit('edit', webhook)"
          />
        </div>
        <q-btn
          flat
          dense
          no-caps
          color="negative"
          icon="delete"
          :label="t('connect.common.remove')"
          @click="emit('delete', webhook)"
        />
      </div>
    </template>
  </AppRegistryInspector>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import AppRegistryInspector from '../layout/AppRegistryInspector.vue';
import type { WebhookRow } from '../../features/webhooks/types';
import type { WebhookTestSnapshot } from '../../features/webhooks/useWebhooksPage';
import { formatConnectTime, hostOf } from '../../features/connect/format';
import { formatFullWebhookTime, getWebhookEventMeta, parseWebhookEvents } from '../../features/webhooks/webhookUi';

const props = defineProps<{
  open: boolean;
  webhook: WebhookRow | null;
  busy?: boolean;
  testing?: boolean;
  lastTest?: WebhookTestSnapshot;
  eventLabel: (evt: string) => string;
}>();

const emit = defineEmits<{
  'update:open': [value: boolean];
  edit: [row: WebhookRow];
  'edit-secret': [row: WebhookRow];
  test: [row: WebhookRow];
  toggle: [row: WebhookRow, enabled: boolean];
  delete: [row: WebhookRow];
}>();

const { t } = useI18n();
const copied = ref(false);
let copyTimer: number | null = null;

const events = computed(() => (props.webhook ? parseWebhookEvents(props.webhook.event_types_json) : []));
const headerEntries = computed(() => Object.entries(props.webhook?.headers ?? {}));

const summaryTestLabel = computed(() => {
  if (!props.lastTest) return t('connect.common.none');
  if (props.lastTest.success) {
    return `${props.lastTest.status_code} · ${props.lastTest.duration_ms}ms`;
  }
  return t('connect.common.abnormal');
});

function eventIcon(evt: string): string {
  return getWebhookEventMeta(evt)?.icon ?? 'bolt';
}

async function copyUrl() {
  const url = props.webhook?.url;
  if (!url) return;
  try {
    await navigator.clipboard.writeText(url);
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
.wd-inspect
  display: flex
  flex-direction: column
  gap: var(--nt-space-4)
  min-width: 0

.wd-hero
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)
  padding: var(--nt-space-3)
  background: var(--nt-tile-bg)
  border: 1px solid var(--nt-border-0)
  border-radius: var(--nt-radius-m)

.wd-hero__top
  display: flex
  align-items: flex-start
  gap: var(--nt-space-3)
  min-width: 0

.wd-hero__icon
  display: inline-flex
  flex: none
  align-items: center
  justify-content: center
  width: 40px
  height: 40px
  border-radius: var(--nt-radius-m)

.wd-hero__icon--on
  background: var(--nt-accent-soft)
  border: 1px solid color-mix(in srgb, var(--nt-accent) 36%, transparent)
  color: var(--nt-accent)

.wd-hero__icon--off
  background: var(--nt-data-inset, var(--nt-bg-1))
  border: 1px solid var(--nt-border-1)
  color: var(--nt-text-3)

.wd-hero__copy
  display: flex
  flex: 1 1 auto
  flex-direction: column
  gap: var(--nt-space-2)
  min-width: 0

.wd-hero__host-row
  display: flex
  align-items: center
  gap: var(--nt-space-1)
  min-width: 0

.wd-hero__host
  color: var(--nt-text-0)
  font-size: var(--nt-fs-caption)
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap

.wd-hero__spacer,
.wd-section__spacer
  flex: 1 1 auto

.wd-hero__pills
  display: flex
  flex-wrap: wrap
  gap: var(--nt-space-1)

.wd-copy-btn
  flex: none
  color: var(--nt-text-2)

  &:hover
    color: var(--nt-accent)

.wd-summary
  display: grid
  grid-template-columns: repeat(3, minmax(0, 1fr))
  background: var(--nt-data-inset, var(--nt-bg-1))
  border: 1px solid var(--nt-border-0)
  border-radius: var(--nt-radius-s)
  overflow: hidden

.wd-summary__cell
  display: flex
  flex-direction: column
  gap: calc(var(--nt-space-1) / 2)
  padding: var(--nt-space-2) var(--nt-space-3)
  min-width: 0

  & + &
    border-left: 1px solid var(--nt-border-0)

.wd-summary__label
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)
  white-space: nowrap
  overflow: hidden
  text-overflow: ellipsis

.wd-summary__val
  color: var(--nt-text-0)
  font-size: var(--nt-fs-caption)
  font-weight: 600
  white-space: nowrap
  overflow: hidden
  text-overflow: ellipsis

.wd-summary__val--ok
  color: var(--nt-success)

.wd-summary__val--warn
  color: var(--nt-warn)

.wd-summary__val--danger
  color: var(--nt-danger)

.wd-summary__val--muted
  color: var(--nt-text-3)

.wd-section
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)

.wd-section__head
  display: flex
  align-items: center
  gap: var(--nt-space-1)

.wd-section__title
  display: inline-flex
  align-items: center
  gap: var(--nt-space-2)
  margin: 0
  color: var(--nt-text-0)
  font-size: var(--nt-fs-body)
  font-weight: 600
  line-height: 1.35

.wd-count-badge
  padding: 0 var(--nt-space-2)
  border-radius: var(--nt-radius-pill)
  background: var(--nt-tab-track-bg, var(--nt-tile-bg))
  color: var(--nt-text-2)
  font-size: var(--nt-fs-micro)
  line-height: 1.6

.wd-url-box
  display: flex
  flex-direction: column
  gap: var(--nt-space-1)
  padding: var(--nt-space-2) var(--nt-space-3)
  background: var(--nt-tile-bg)
  border: 1px solid var(--nt-border-0)
  border-radius: var(--nt-radius-m)

.wd-url-box__head
  display: flex
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-2)

.wd-url-box__label
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)

.wd-url-box__text
  color: var(--nt-text-0)
  font-size: var(--nt-fs-caption)
  line-height: 1.5
  overflow-wrap: anywhere

.wd-event-list
  display: flex
  flex-direction: column
  gap: var(--nt-space-1)
  margin: 0
  padding: 0
  list-style: none

.wd-event-item
  display: flex
  align-items: center
  gap: var(--nt-space-2)
  padding: var(--nt-space-2) var(--nt-space-3)
  background: var(--nt-tile-bg)
  border: 1px solid var(--nt-border-0)
  border-radius: var(--nt-radius-m)
  min-width: 0

.wd-event-item__icon
  flex: none
  color: var(--nt-accent)

.wd-event-item__name
  flex: 1 1 auto
  min-width: 0
  color: var(--nt-text-0)
  font-size: var(--nt-fs-caption)
  font-weight: 500
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap

.wd-event-item__code
  flex: none
  padding: 0 var(--nt-space-2)
  border-radius: var(--nt-radius-s)
  background: var(--nt-data-inset, var(--nt-bg-1))
  border: 1px solid var(--nt-border-0)
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)
  line-height: 1.6

.wd-signing-box
  padding: var(--nt-space-2) var(--nt-space-3)
  background: var(--nt-tile-bg)
  border: 1px solid var(--nt-border-1)
  border-radius: var(--nt-radius-m)

.wd-signing-box__row
  display: flex
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-2)

.wd-signing-box__val
  display: inline-flex
  align-items: center
  gap: var(--nt-space-2)
  color: var(--nt-text-1)
  font-size: var(--nt-fs-caption)
  font-weight: 500

.wd-headers-list
  display: flex
  flex-direction: column
  gap: var(--nt-space-1)
  margin: 0
  padding: 0
  list-style: none

.wd-headers-item
  display: flex
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-2)
  padding: var(--nt-space-2) var(--nt-space-3)
  background: var(--nt-tile-bg)
  border: 1px solid var(--nt-border-0)
  border-radius: var(--nt-radius-s)
  min-width: 0

.wd-headers-item__key
  flex: none
  color: var(--nt-accent)
  font-size: var(--nt-fs-micro)

.wd-headers-item__val
  flex: 1 1 auto
  min-width: 0
  color: var(--nt-text-2)
  font-size: var(--nt-fs-micro)
  text-align: right
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap

.wd-empty-tile
  display: flex
  align-items: center
  gap: var(--nt-space-2)
  padding: var(--nt-space-2) var(--nt-space-3)
  background: var(--nt-tile-bg)
  border: 1px solid var(--nt-border-0)
  border-radius: var(--nt-radius-m)
  color: var(--nt-text-3)
  font-size: var(--nt-fs-caption)

.wd-test-card
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)
  padding: var(--nt-space-3)
  background: var(--nt-tile-bg)
  border: 1px solid var(--nt-border-1)
  border-radius: var(--nt-radius-m)

.wd-test-card--ok
  border-color: color-mix(in srgb, var(--nt-success) 38%, transparent)

.wd-test-card--fail
  border-color: color-mix(in srgb, var(--nt-danger) 42%, transparent)

.wd-test-card__top
  display: flex
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-2)

.wd-test-card__time
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)

.wd-test-card__detail
  margin: 0
  color: var(--nt-text-1)
  font-size: var(--nt-fs-caption)
  overflow-wrap: anywhere

.wd-time-grid
  display: grid
  grid-template-columns: repeat(2, minmax(0, 1fr))
  gap: var(--nt-space-2)

.wd-time-cell
  display: flex
  flex-direction: column
  gap: calc(var(--nt-space-1) / 2)
  padding: var(--nt-space-2) var(--nt-space-3)
  background: var(--nt-tile-bg)
  border: 1px solid var(--nt-border-0)
  border-radius: var(--nt-radius-m)
  min-width: 0

.wd-time-cell__label
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)

.wd-time-cell__val
  color: var(--nt-text-1)
  font-size: var(--nt-fs-caption)

.wd-footer
  display: flex
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-2)
  width: 100%

.wd-footer__left
  display: inline-flex
  align-items: center
  gap: var(--nt-space-2)
</style>
