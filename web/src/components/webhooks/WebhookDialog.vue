<template>
  <AppDialog
    :model-value="open"
    persistent
    position="standard"
    size="md"
    :icon="isEdit ? 'edit' : 'send'"
    :title="dialogTitle"
    :subtitle="dialogSubtitle"
    :loading="saving"
    card-class="wh-editor-dialog"
    @update:model-value="onDialogModelUpdate"
  >
    <template #header-actions>
      <span v-if="diff.dirty" class="wh-editor__dirty">
        <i class="cap-dot cap-dot--watch" aria-hidden="true" />
        {{ t('connect.webhooks.editor.dirtyBadge') }}
      </span>
    </template>

    <form
      class="wh-editor"
      novalidate
      @submit.prevent="handleSubmit"
      @keydown.ctrl.s.prevent="handleSubmit"
      @keydown.meta.s.prevent="handleSubmit"
    >
      <!-- 1. 基础端点 -->
      <section class="wh-editor__section">
        <header class="wh-editor__section-head">
          <h3 class="wh-editor__section-title">{{ t('connect.webhooks.editor.sectionBasic') }}</h3>
        </header>

        <div class="wh-editor__basic-grid">
          <div class="wh-editor__field">
            <label class="wh-editor__label" for="wh-field-name">
              <span>{{ t('webhooksPage.fieldName') }}</span>
              <span class="wh-editor__req" aria-hidden="true">*</span>
            </label>
            <q-input
              id="wh-field-name"
              ref="nameInputRef"
              v-model="form.name"
              dense
              outlined
              :placeholder="t('connect.webhooks.editor.fieldNamePlaceholder')"
              :disable="saving"
              :error="Boolean(errors.name)"
              hide-bottom-space
              @update:model-value="errors.name = ''"
            />
            <p v-if="errors.name" class="wh-editor__err" role="alert">{{ errors.name }}</p>
          </div>

          <div class="wh-editor__field wh-editor__field--status">
            <span class="wh-editor__label">{{ t('webhooksPage.fieldEnabled') }}</span>
            <label class="wh-editor__status-tile" :class="{ 'wh-editor__status-tile--on': form.enabled }">
              <span class="wh-editor__status-info">
                <i class="cap-dot" :class="form.enabled ? 'cap-dot--ok' : 'cap-dot--off'" aria-hidden="true" />
                <span class="wh-editor__status-text">
                  {{ form.enabled ? t('connect.common.enabled') : t('connect.common.disabled') }}
                </span>
              </span>
              <q-toggle v-model="form.enabled" dense :disable="saving" :aria-label="t('webhooksPage.fieldEnabled')" />
              <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="260px">
                {{
                  form.enabled
                    ? t('connect.webhooks.editor.enabledDescOn')
                    : t('connect.webhooks.editor.enabledDescOff')
                }}
              </q-tooltip>
            </label>
          </div>

          <div class="wh-editor__field wh-editor__field--full">
            <div class="wh-editor__label-row">
              <label class="wh-editor__label" for="wh-field-url">
                <span>{{ t('webhooksPage.fieldUrl') }}</span>
                <span class="wh-editor__req" aria-hidden="true">*</span>
              </label>
              <button type="button" class="app-hint-btn" :aria-label="t('webhooksPage.fieldUrlHint')">
                <q-icon name="error_outline" size="14px" aria-hidden="true" />
                <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="340px">
                  {{ t('webhooksPage.fieldUrlHint') }}
                </q-tooltip>
              </button>
              <span class="wh-editor__label-spacer" />
              <span v-if="urlInfo.valid && urlInfo.protocol === 'https'" class="td-pill td-pill--ok">HTTPS</span>
              <span v-else-if="urlInfo.valid && urlInfo.protocol === 'http'" class="td-pill td-pill--warn">
                {{ t('connect.webhooks.editor.urlHttpWarn') }}
                <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="280px">
                  {{ t('connect.webhooks.editor.urlHttpTip') }}
                </q-tooltip>
              </span>
              <span v-if="urlInfo.valid && urlInfo.isPrivate" class="td-pill td-pill--warn">
                <q-icon name="lan" size="12px" aria-hidden="true" />
                {{ t('connect.webhooks.editor.urlPrivateWarn') }}
                <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="300px">
                  {{ t('connect.webhooks.editor.urlPrivateTip') }}
                </q-tooltip>
              </span>
            </div>
            <q-input
              id="wh-field-url"
              ref="urlInputRef"
              v-model="form.url"
              dense
              outlined
              type="url"
              class="cx-num"
              spellcheck="false"
              autocomplete="off"
              :placeholder="t('connect.webhooks.editor.fieldUrlPlaceholder')"
              :disable="saving"
              :error="Boolean(errors.url)"
              hide-bottom-space
              @update:model-value="errors.url = ''"
            >
              <template #prepend>
                <q-icon name="link" size="16px" />
              </template>
            </q-input>
            <p v-if="errors.url" class="wh-editor__err" role="alert">{{ errors.url }}</p>
          </div>
        </div>
      </section>

      <!-- 2. 订阅事件 -->
      <section class="wh-editor__section">
        <header class="wh-editor__section-head">
          <h3 class="wh-editor__section-title">
            <span>{{ t('connect.webhooks.editor.sectionEvents') }}</span>
            <span class="wh-editor__req" aria-hidden="true">*</span>
          </h3>
          <span class="wh-editor__count cx-num">
            {{
              t('connect.webhooks.editor.selectedCount', {
                selected: selectedEventTypes.length,
                total: WEBHOOK_EVENT_META.length,
              })
            }}
          </span>
          <span class="wh-editor__head-spacer" />
          <div class="wh-editor__quick-links">
            <button type="button" class="wh-editor__link-btn" :disabled="saving" @click="selectAllEvents">
              {{ t('connect.webhooks.editor.selectAllEvents') }}
            </button>
            <button type="button" class="wh-editor__link-btn" :disabled="saving" @click="selectFailOnly">
              {{ t('connect.webhooks.editor.selectFailOnly') }}
            </button>
            <button
              v-if="selectedEventTypes.length"
              type="button"
              class="wh-editor__link-btn"
              :disabled="saving"
              @click="clearEvents"
            >
              {{ t('connect.webhooks.editor.clearEvents') }}
            </button>
          </div>
        </header>

        <div class="wh-event-grid" role="group" :aria-label="t('connect.webhooks.editor.sectionEvents')">
          <button
            v-for="evt in WEBHOOK_EVENT_META"
            :key="evt.value"
            type="button"
            role="checkbox"
            class="wh-event-card"
            :class="[`wh-event-card--${evt.tone}`, { 'wh-event-card--selected': isEventSelected(evt.value) }]"
            :aria-checked="isEventSelected(evt.value)"
            :disabled="saving"
            @click="toggleEvent(evt.value)"
          >
            <span class="wh-event-card__icon" aria-hidden="true">
              <q-icon :name="evt.icon" size="16px" />
            </span>
            <span class="wh-event-card__copy">
              <span class="wh-event-card__top">
                <span class="wh-event-card__name">{{ t(evt.labelKey) }}</span>
                <code class="wh-event-card__code cx-num" translate="no">{{ evt.value }}</code>
              </span>
              <span class="wh-event-card__desc">{{ t(evt.descKey) }}</span>
            </span>
            <span class="wh-event-card__check" aria-hidden="true">
              <q-icon :name="isEventSelected(evt.value) ? 'check_circle' : 'radio_button_unchecked'" size="16px" />
            </span>
          </button>
        </div>

        <p v-if="errors.events" class="wh-editor__err" role="alert">{{ errors.events }}</p>
      </section>

      <!-- 3. 签名安全 -->
      <section class="wh-editor__section">
        <header class="wh-editor__section-head">
          <h3 class="wh-editor__section-title">{{ t('connect.webhooks.editor.sectionSigning') }}</h3>
          <button type="button" class="app-hint-btn" :aria-label="t('connect.webhooks.signingVerifyHint')">
            <q-icon name="error_outline" size="14px" aria-hidden="true" />
            <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="340px">
              {{ t('connect.webhooks.signingVerifyHint') }}
            </q-tooltip>
          </button>
          <span class="wh-editor__head-spacer" />
          <span class="td-pill" :class="effectiveSigned ? 'td-pill--ok' : 'td-pill--neutral'">
            <q-icon :name="effectiveSigned ? 'verified_user' : 'shield'" size="12px" aria-hidden="true" />
            {{
              effectiveSigned
                ? t('connect.webhooks.editor.secretSignedBadge')
                : t('connect.webhooks.editor.secretUnsignedBadge')
            }}
          </span>
        </header>

        <!-- 编辑态：已有/未配置签名状态条 + 显式更换开关 -->
        <div v-if="isEdit" class="wh-secret-box">
          <div class="wh-secret-box__bar">
            <span class="wh-secret-box__notice">
              {{
                originalHasSecret
                  ? t('connect.webhooks.editor.secretKeepNotice')
                  : t('connect.webhooks.editor.secretUnsignedNotice')
              }}
            </span>
            <span class="wh-editor__head-spacer" />
            <q-btn
              v-if="!secretExpanded"
              flat
              dense
              no-caps
              size="sm"
              color="primary"
              icon="key"
              :label="
                originalHasSecret
                  ? t('connect.webhooks.editor.startReplaceSecret')
                  : t('connect.webhooks.editor.startAddSecret')
              "
              :disable="saving"
              @click="expandSecretReplace"
            />
            <q-btn
              v-else
              flat
              dense
              no-caps
              size="sm"
              icon="close"
              :label="t('connect.webhooks.editor.cancelReplaceSecret')"
              :disable="saving"
              @click="cancelSecretReplace"
            />
          </div>

          <div v-if="secretExpanded" class="wh-secret-box__input">
            <q-input
              id="wh-field-secret-edit"
              ref="secretInputRef"
              v-model="form.secret"
              dense
              outlined
              :type="showSecret ? 'text' : 'password'"
              class="cx-num"
              autocomplete="new-password"
              spellcheck="false"
              :placeholder="t('connect.webhooks.editor.fieldSecretReplacePlaceholder')"
              :disable="saving"
              :error="Boolean(errors.secret)"
              hide-bottom-space
              @update:model-value="errors.secret = ''"
            >
              <template #append>
                <q-btn
                  v-if="form.secret.trim()"
                  flat
                  dense
                  round
                  size="xs"
                  :icon="secretCopied ? 'check' : 'content_copy'"
                  :aria-label="t('connect.webhooks.copySecret')"
                  @click="copySecretValue"
                >
                  <q-tooltip>{{
                    secretCopied ? t('connect.common.copied') : t('connect.webhooks.copySecret')
                  }}</q-tooltip>
                </q-btn>
                <q-btn
                  flat
                  dense
                  round
                  size="xs"
                  :icon="showSecret ? 'visibility_off' : 'visibility'"
                  :aria-label="
                    showSecret ? t('connect.webhooks.editor.hideSecret') : t('connect.webhooks.editor.showSecret')
                  "
                  @click="showSecret = !showSecret"
                >
                  <q-tooltip>{{
                    showSecret ? t('connect.webhooks.editor.hideSecret') : t('connect.webhooks.editor.showSecret')
                  }}</q-tooltip>
                </q-btn>
                <q-btn
                  flat
                  dense
                  no-caps
                  size="xs"
                  color="primary"
                  icon="auto_fix_high"
                  :label="t('connect.webhooks.editor.generateSecret')"
                  :disable="saving"
                  @click="fillGeneratedSecret"
                >
                  <q-tooltip max-width="260px">{{ t('connect.webhooks.editor.generateSecretTip') }}</q-tooltip>
                </q-btn>
              </template>
            </q-input>
            <p v-if="errors.secret" class="wh-editor__err" role="alert">{{ errors.secret }}</p>
          </div>
        </div>

        <!-- 新建态：直接输入或一键生成 -->
        <div v-else class="wh-editor__field">
          <q-input
            id="wh-field-secret-create"
            ref="secretInputRef"
            v-model="form.secret"
            dense
            outlined
            :type="showSecret ? 'text' : 'password'"
            class="cx-num"
            autocomplete="new-password"
            spellcheck="false"
            :placeholder="t('connect.webhooks.editor.fieldSecretPlaceholder')"
            :disable="saving"
            hide-bottom-space
          >
            <template #prepend>
              <q-icon name="vpn_key" size="16px" />
            </template>
            <template #append>
              <q-btn
                v-if="form.secret.trim()"
                flat
                dense
                round
                size="xs"
                :icon="secretCopied ? 'check' : 'content_copy'"
                :aria-label="t('connect.webhooks.copySecret')"
                @click="copySecretValue"
              >
                <q-tooltip>{{
                  secretCopied ? t('connect.common.copied') : t('connect.webhooks.copySecret')
                }}</q-tooltip>
              </q-btn>
              <q-btn
                flat
                dense
                round
                size="xs"
                :icon="showSecret ? 'visibility_off' : 'visibility'"
                :aria-label="
                  showSecret ? t('connect.webhooks.editor.hideSecret') : t('connect.webhooks.editor.showSecret')
                "
                @click="showSecret = !showSecret"
              >
                <q-tooltip>{{
                  showSecret ? t('connect.webhooks.editor.hideSecret') : t('connect.webhooks.editor.showSecret')
                }}</q-tooltip>
              </q-btn>
              <q-btn
                flat
                dense
                no-caps
                size="xs"
                color="primary"
                icon="auto_fix_high"
                :label="t('connect.webhooks.editor.generateSecret')"
                :disable="saving"
                @click="fillGeneratedSecret"
              >
                <q-tooltip max-width="260px">{{ t('connect.webhooks.editor.generateSecretTip') }}</q-tooltip>
              </q-btn>
            </template>
          </q-input>
        </div>
      </section>

      <!-- 4. 自定义请求头 -->
      <section class="wh-editor__section">
        <header class="wh-editor__section-head">
          <h3 class="wh-editor__section-title">{{ t('connect.webhooks.editor.sectionHeaders') }}</h3>
          <span v-if="validHeaderCount" class="wh-editor__count cx-num">{{ validHeaderCount }}</span>
          <button type="button" class="app-hint-btn" :aria-label="t('connect.webhooks.editor.headersHint')">
            <q-icon name="error_outline" size="14px" aria-hidden="true" />
            <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="340px">
              {{ t('connect.webhooks.editor.headersHint') }}
            </q-tooltip>
          </button>
          <span class="wh-editor__head-spacer" />
          <q-btn
            flat
            dense
            no-caps
            size="sm"
            color="primary"
            icon="add"
            :label="t('webhooksPage.addHeader')"
            :disable="saving"
            @click="addHeaderRow()"
          />
        </header>

        <div v-if="!headerEntries.length" class="wh-headers-empty">
          <span class="wh-headers-empty__label">{{ t('connect.webhooks.editor.headersEmpty') }}</span>
          <div class="wh-headers-empty__chips">
            <button
              v-for="preset in WEBHOOK_HEADER_PRESETS"
              :key="preset.key"
              type="button"
              class="wh-header-chip cx-num"
              :disabled="saving"
              @click="addHeaderRow(preset.key)"
            >
              <q-icon name="add" size="13px" aria-hidden="true" />
              <span>{{ preset.key }}</span>
            </button>
          </div>
        </div>

        <div v-else class="wh-headers-list">
          <div v-for="(entry, idx) in headerEntries" :key="idx" class="wh-header-row">
            <q-input
              v-model="entry.key"
              dense
              outlined
              class="wh-header-row__key cx-num"
              spellcheck="false"
              :placeholder="t('connect.webhooks.editor.headerKeyPlaceholder')"
              :aria-label="t('webhooksPage.headerKey')"
              :disable="saving"
              hide-bottom-space
            />
            <q-input
              v-model="entry.value"
              dense
              outlined
              class="wh-header-row__val cx-num"
              spellcheck="false"
              :placeholder="t('connect.webhooks.editor.headerValuePlaceholder')"
              :aria-label="t('webhooksPage.headerValue')"
              :disable="saving"
              hide-bottom-space
            />
            <q-btn
              flat
              dense
              round
              size="sm"
              icon="delete_outline"
              color="negative"
              :disable="saving"
              :aria-label="t('connect.webhooks.editor.removeHeader')"
              @click="headerEntries.splice(idx, 1)"
            >
              <q-tooltip>{{ t('connect.webhooks.editor.removeHeader') }}</q-tooltip>
            </q-btn>
          </div>
        </div>
      </section>
    </form>

    <template #actions>
      <div class="wh-editor__footer">
        <span class="wh-editor__summary">{{ footerSummary }}</span>
        <div class="wh-editor__footer-btns">
          <q-btn flat no-caps :label="t('webhooksPage.btnCancel')" :disable="saving" @click="requestClose" />
          <q-btn
            color="primary"
            unelevated
            no-caps
            data-test="webhook-save"
            :icon="isEdit ? 'save' : 'add'"
            :label="isEdit ? t('connect.webhooks.editor.btnSave') : t('connect.webhooks.editor.btnCreate')"
            :loading="saving"
            @click="handleSubmit"
          />
        </div>
      </div>
    </template>
  </AppDialog>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, reactive, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import type { QInput } from 'quasar';
import AppDialog from '../common/AppDialog.vue';
import { confirm } from '../../composables/useAppConfirm';
import { hostOf } from '../../features/connect/format';
import type { WebhookEventType, WebhookRow } from '../../features/webhooks/types';
import {
  WEBHOOK_EVENT_META,
  WEBHOOK_HEADER_PRESETS,
  computeWebhookDiff,
  generateSigningSecret,
  inspectWebhookUrl,
  parseWebhookEvents,
  type WebhookDiffField,
  type WebhookHeaderEntry,
} from '../../features/webhooks/webhookUi';
import type { WebhookCreateSeed } from '../../features/webhooks/useWebhooksPage';

const props = withDefaults(
  defineProps<{
    editingId: string;
    original?: WebhookRow | null;
    focusSecret?: boolean;
    saving: boolean;
  }>(),
  {
    original: null,
    focusSecret: false,
  },
);

const open = defineModel<boolean>('open', { required: true });

const emit = defineEmits<{ save: [] }>();

const { t } = useI18n();
const nameInputRef = ref<InstanceType<typeof QInput> | null>(null);
const urlInputRef = ref<InstanceType<typeof QInput> | null>(null);
const secretInputRef = ref<InstanceType<typeof QInput> | null>(null);

const form = reactive({
  name: '',
  url: '',
  secret: '',
  enabled: true,
});

// ref (not reactive): avoids breaking reactivity when reassigning the whole array.
const selectedEventTypes = ref<string[]>([]);
const headerEntries = reactive<WebhookHeaderEntry[]>([]);
const showSecret = ref(false);
const secretExpanded = ref(false);
const secretCopied = ref(false);
let copyTimer: number | null = null;

const errors = reactive({
  name: '',
  url: '',
  events: '',
  secret: '',
});

const isEdit = computed(() => Boolean(props.editingId));
const originalHasSecret = computed(() => Boolean(props.original?.secret));
const effectiveSigned = computed(() =>
  isEdit.value ? originalHasSecret.value || Boolean(form.secret.trim()) : Boolean(form.secret.trim()),
);
const urlInfo = computed(() => inspectWebhookUrl(form.url));
const validHeaderCount = computed(() => headerEntries.filter((h) => h.key.trim() && h.value.trim()).length);

const diff = computed(() =>
  computeWebhookDiff(isEdit.value ? props.original : null, {
    name: form.name,
    url: form.url,
    secret: form.secret,
    enabled: form.enabled,
    eventTypes: selectedEventTypes.value,
    headers: headerEntries,
  }),
);

const dialogTitle = computed(() =>
  isEdit.value ? t('connect.webhooks.editor.editTitle') : t('connect.webhooks.editor.createTitle'),
);

const dialogSubtitle = computed(() => {
  if (!isEdit.value) return t('connect.webhooks.editor.createSubtitle');
  return props.original ? hostOf(props.original.url) : '';
});

const fieldLabelMap = computed<Record<WebhookDiffField, string>>(() => ({
  name: t('connect.webhooks.editor.fieldNameShort'),
  url: t('connect.webhooks.editor.fieldUrlShort'),
  enabled: t('connect.webhooks.editor.fieldEnabledShort'),
  events: t('connect.webhooks.editor.fieldEventsShort'),
  headers: t('connect.webhooks.editor.fieldHeadersShort'),
}));

const footerSummary = computed(() => {
  if (!isEdit.value) {
    return t('connect.webhooks.editor.summaryCreate', {
      events: selectedEventTypes.value.length,
      signing: effectiveSigned.value
        ? t('connect.webhooks.editor.secretSignedBadge')
        : t('connect.webhooks.editor.secretUnsignedBadge'),
    });
  }
  if (!diff.value.dirty) return t('connect.webhooks.editor.summaryNoChanges');
  const fieldsText = diff.value.changedFields.map((f) => fieldLabelMap.value[f]).join('、');
  if (diff.value.willChangeSecret && fieldsText) {
    return t('connect.webhooks.editor.summaryWillChangeSecretAnd', { fields: fieldsText });
  }
  if (diff.value.willChangeSecret) return t('connect.webhooks.editor.summaryWillChangeSecret');
  return t('connect.webhooks.editor.summaryWillUpdate', { fields: fieldsText });
});

function clearErrors() {
  errors.name = '';
  errors.url = '';
  errors.events = '';
  errors.secret = '';
}

function isEventSelected(value: WebhookEventType): boolean {
  return selectedEventTypes.value.includes(value);
}

function toggleEvent(value: WebhookEventType) {
  if (selectedEventTypes.value.includes(value)) {
    selectedEventTypes.value = selectedEventTypes.value.filter((v) => v !== value);
  } else {
    selectedEventTypes.value = [...selectedEventTypes.value, value];
  }
  if (selectedEventTypes.value.length > 0) errors.events = '';
}

function selectAllEvents() {
  selectedEventTypes.value = WEBHOOK_EVENT_META.map((e) => e.value);
  errors.events = '';
}

function selectFailOnly() {
  selectedEventTypes.value = ['run.failed'];
  errors.events = '';
}

function clearEvents() {
  selectedEventTypes.value = [];
}

function addHeaderRow(key = '') {
  headerEntries.push({ key, value: '' });
}

function focusInput(target: InstanceType<typeof QInput> | null) {
  if (target && typeof target.focus === 'function') {
    target.focus();
  }
}

async function expandSecretReplace() {
  secretExpanded.value = true;
  errors.secret = '';
  await nextTick();
  focusInput(secretInputRef.value);
}

function cancelSecretReplace() {
  secretExpanded.value = false;
  showSecret.value = false;
  form.secret = '';
  errors.secret = '';
}

function fillGeneratedSecret() {
  form.secret = generateSigningSecret();
  showSecret.value = true;
  errors.secret = '';
}

async function copySecretValue() {
  const value = form.secret.trim();
  if (!value) return;
  try {
    await navigator.clipboard.writeText(value);
    secretCopied.value = true;
    if (copyTimer) window.clearTimeout(copyTimer);
    copyTimer = window.setTimeout(() => {
      secretCopied.value = false;
      copyTimer = null;
    }, 1500);
  } catch {
    // ignore clipboard permission denial
  }
}

async function validateAndFocus(): Promise<boolean> {
  clearErrors();
  if (!form.name.trim()) {
    errors.name = t('connect.webhooks.editor.errNameRequired');
    await nextTick();
    focusInput(nameInputRef.value);
    return false;
  }
  if (!form.url.trim()) {
    errors.url = t('connect.webhooks.editor.errUrlRequired');
    await nextTick();
    focusInput(urlInputRef.value);
    return false;
  }
  if (!inspectWebhookUrl(form.url).valid) {
    errors.url = t('connect.webhooks.editor.errUrlInvalid');
    await nextTick();
    focusInput(urlInputRef.value);
    return false;
  }
  if (selectedEventTypes.value.length === 0) {
    errors.events = t('connect.webhooks.editor.errEventsRequired');
    return false;
  }
  if (isEdit.value && secretExpanded.value && !form.secret.trim()) {
    errors.secret = t('connect.webhooks.editor.errSecretEmpty');
    await nextTick();
    focusInput(secretInputRef.value);
    return false;
  }
  return true;
}

async function handleSubmit() {
  if (props.saving) return;
  const ok = await validateAndFocus();
  if (!ok) return;
  emit('save');
}

async function requestClose() {
  if (props.saving) return;
  if (diff.value.dirty) {
    const ok = await confirm({
      title: t('connect.webhooks.editor.discardTitle'),
      message: t('connect.webhooks.editor.discardMessage'),
      tone: 'danger',
    });
    if (!ok) return;
  }
  open.value = false;
}

function onDialogModelUpdate(nextOpen: boolean) {
  if (nextOpen) {
    open.value = true;
    return;
  }
  void requestClose();
}

function reset(seed?: WebhookCreateSeed) {
  clearErrors();
  form.name = seed?.name ?? '';
  form.url = '';
  form.secret = '';
  form.enabled = true;
  selectedEventTypes.value = seed?.eventTypes ? [...seed.eventTypes] : [];
  headerEntries.splice(0, headerEntries.length);
  showSecret.value = false;
  secretExpanded.value = false;
  secretCopied.value = false;
}

function fill(row: WebhookRow, opts?: { focusSecret?: boolean }) {
  clearErrors();
  form.name = row.name;
  form.url = row.url;
  // Never prefill secret — backend returns masked value on list/get
  form.secret = '';
  form.enabled = row.enabled;
  selectedEventTypes.value = parseWebhookEvents(row.event_types_json);
  headerEntries.splice(0, headerEntries.length);
  if (row.headers && typeof row.headers === 'object') {
    for (const [key, value] of Object.entries(row.headers)) {
      headerEntries.push({ key, value: String(value) });
    }
  }
  showSecret.value = false;
  secretExpanded.value = Boolean(opts?.focusSecret);
  secretCopied.value = false;
}

function getPayload(): {
  name: string;
  url: string;
  event_types_json: string;
  secret?: string;
  headers: Record<string, string>;
  enabled: boolean;
} {
  const headers: Record<string, string> = {};
  for (const entry of headerEntries) {
    const k = entry.key?.trim();
    const v = entry.value?.trim();
    // Skip incomplete rows: empty values would persist and ship as blank headers.
    if (k && v) headers[k] = v;
  }
  const payload: {
    name: string;
    url: string;
    event_types_json: string;
    secret?: string;
    headers: Record<string, string>;
    enabled: boolean;
  } = {
    name: form.name,
    url: form.url,
    event_types_json: JSON.stringify(selectedEventTypes.value),
    headers,
    enabled: form.enabled,
  };
  // Only include secret when non-empty (empty = keep original on update, or unsigned on create)
  if (form.secret.trim()) {
    payload.secret = form.secret.trim();
  }
  return payload;
}

watch(
  () => [open.value, props.editingId, props.focusSecret] as const,
  async ([visible, , focusSec]) => {
    if (!visible) return;
    clearErrors();
    await nextTick();
    if (isEdit.value && (focusSec || secretExpanded.value)) {
      secretExpanded.value = true;
      await nextTick();
      focusInput(secretInputRef.value);
    } else if (!isEdit.value) {
      focusInput(form.name ? urlInputRef.value : nameInputRef.value);
    }
  },
);

onBeforeUnmount(() => {
  if (copyTimer) window.clearTimeout(copyTimer);
});

defineExpose({ form, reset, fill, getPayload });
</script>

<style scoped lang="sass">
.wh-editor__dirty
  display: inline-flex
  align-items: center
  gap: var(--nt-space-1)
  padding: 2px var(--nt-space-2)
  border-radius: var(--nt-radius-pill)
  background: color-mix(in srgb, var(--nt-warn) 12%, transparent)
  border: 1px solid color-mix(in srgb, var(--nt-warn) 38%, transparent)
  color: var(--nt-warn)
  font-size: var(--nt-fs-micro)
  white-space: nowrap

.wh-editor
  display: flex
  flex-direction: column
  gap: var(--nt-space-5)

.wh-editor__section
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)

.wh-editor__section-head
  display: flex
  flex-wrap: wrap
  align-items: center
  gap: var(--nt-space-2)
  padding-bottom: var(--nt-space-1)
  border-bottom: 1px solid var(--nt-border-0)

.wh-editor__section-title
  display: inline-flex
  align-items: center
  gap: calc(var(--nt-space-1) / 2)
  margin: 0
  color: var(--nt-text-0)
  font-size: var(--nt-fs-panel)
  font-weight: 600
  line-height: 1.35

.wh-editor__head-spacer,
.wh-editor__label-spacer
  flex: 1 1 auto

.wh-editor__count
  padding: 0 var(--nt-space-2)
  border-radius: var(--nt-radius-pill)
  background: var(--nt-tile-bg)
  border: 1px solid var(--nt-border-0)
  color: var(--nt-text-2)
  font-size: var(--nt-fs-micro)
  line-height: 1.6

.wh-editor__quick-links
  display: inline-flex
  align-items: center
  gap: var(--nt-space-2)

.wh-editor__link-btn
  padding: 0
  background: transparent
  border: 0
  color: var(--nt-accent)
  font: inherit
  font-size: var(--nt-fs-caption)
  cursor: pointer
  transition: opacity var(--nt-transition)

  &:hover:not(:disabled)
    opacity: 0.8
    text-decoration: underline

  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 2px
    border-radius: var(--nt-radius-s)

  &:disabled
    opacity: 0.45
    cursor: not-allowed

.wh-editor__basic-grid
  display: grid
  grid-template-columns: minmax(0, 1fr) minmax(156px, 0.44fr)
  gap: var(--nt-space-3)

.wh-editor__field
  display: flex
  flex-direction: column
  gap: var(--nt-space-1)
  min-width: 0

.wh-editor__field--full
  grid-column: 1 / -1

.wh-editor__label-row
  display: flex
  flex-wrap: wrap
  align-items: center
  gap: var(--nt-space-1)

.wh-editor__label
  display: inline-flex
  align-items: center
  gap: calc(var(--nt-space-1) / 2)
  color: var(--nt-text-1)
  font-size: var(--nt-fs-caption)
  font-weight: 500
  line-height: 1.3

.wh-editor__req
  color: var(--nt-danger)

.wh-editor__status-tile
  display: flex
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-2)
  min-height: 40px
  padding: 0 var(--nt-space-3)
  background: var(--nt-tile-bg)
  border: 1px solid var(--nt-border-1)
  border-radius: var(--nt-radius-m)
  cursor: pointer
  transition: border-color var(--nt-transition), background-color var(--nt-transition)

  &:hover
    background: var(--nt-tile-hover)
    border-color: var(--nt-border-2)

.wh-editor__status-tile--on
  border-color: color-mix(in srgb, var(--nt-success) 38%, transparent)
  background: color-mix(in srgb, var(--nt-success) 7%, var(--nt-tile-bg))

.wh-editor__status-info
  display: inline-flex
  align-items: center
  gap: var(--nt-space-2)
  min-width: 0

.wh-editor__status-text
  color: var(--nt-text-0)
  font-size: var(--nt-fs-caption)
  font-weight: 500
  white-space: nowrap

.wh-editor__err
  margin: 0
  color: var(--nt-danger)
  font-size: var(--nt-fs-micro)
  line-height: 1.4

.wh-event-grid
  display: grid
  grid-template-columns: repeat(2, minmax(0, 1fr))
  gap: var(--nt-space-2)

.wh-event-card
  display: flex
  align-items: flex-start
  gap: var(--nt-space-2)
  padding: var(--nt-space-2) var(--nt-space-3)
  background: var(--nt-tile-bg)
  border: 1px solid var(--nt-border-1)
  border-radius: var(--nt-radius-m)
  color: var(--nt-text-1)
  font: inherit
  text-align: left
  cursor: pointer
  transition: border-color var(--nt-transition), background-color var(--nt-transition), box-shadow var(--nt-transition)

  &:hover:not(:disabled)
    background: var(--nt-tile-hover)
    border-color: var(--nt-border-2)

  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 2px

  &:disabled
    opacity: 0.56
    cursor: not-allowed

.wh-event-card--selected
  background: var(--nt-accent-soft)
  border-color: var(--nt-accent-border)
  box-shadow: inset 0 1px 0 var(--nt-glass-highlight)

  .wh-event-card__check
    color: var(--nt-accent)
    opacity: 1

.wh-event-card__icon
  display: inline-flex
  flex: none
  align-items: center
  justify-content: center
  width: 24px
  height: 24px
  margin-top: 2px
  border-radius: var(--nt-radius-s)
  background: var(--nt-data-inset, var(--nt-bg-1))
  border: 1px solid var(--nt-border-0)
  color: var(--nt-text-2)

.wh-event-card--ok .wh-event-card__icon
  color: var(--nt-success)

.wh-event-card--alert .wh-event-card__icon
  color: var(--nt-danger)

.wh-event-card--pending .wh-event-card__icon
  color: var(--nt-info)

.wh-event-card--running .wh-event-card__icon
  color: var(--nt-run, var(--nt-accent))

.wh-event-card__copy
  display: flex
  flex: 1 1 auto
  flex-direction: column
  gap: calc(var(--nt-space-1) / 2)
  min-width: 0

.wh-event-card__top
  display: flex
  flex-wrap: wrap
  align-items: center
  gap: var(--nt-space-1)
  min-width: 0

.wh-event-card__name
  color: var(--nt-text-0)
  font-size: var(--nt-fs-caption)
  font-weight: 600
  line-height: 1.35

.wh-event-card__code
  padding: 0 var(--nt-space-1)
  border-radius: var(--nt-radius-s)
  background: var(--nt-data-inset, var(--nt-bg-1))
  border: 1px solid var(--nt-border-0)
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)
  line-height: 1.45

.wh-event-card__desc
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)
  line-height: 1.4

.wh-event-card__check
  flex: none
  margin-top: 2px
  color: var(--nt-text-3)
  opacity: 0.45
  transition: opacity var(--nt-transition), color var(--nt-transition)

.wh-secret-box
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)
  padding: var(--nt-space-3)
  background: var(--nt-tile-bg)
  border: 1px solid var(--nt-border-1)
  border-radius: var(--nt-radius-m)

.wh-secret-box__bar
  display: flex
  flex-wrap: wrap
  align-items: center
  gap: var(--nt-space-2)

.wh-secret-box__notice
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)

.wh-secret-box__input
  display: flex
  flex-direction: column
  gap: var(--nt-space-1)

.wh-headers-empty
  display: flex
  flex-wrap: wrap
  align-items: center
  gap: var(--nt-space-2)
  padding: var(--nt-space-2) var(--nt-space-3)
  background: var(--nt-tile-bg)
  border: 1px dashed var(--nt-border-1)
  border-radius: var(--nt-radius-m)

.wh-headers-empty__label
  color: var(--nt-text-3)
  font-size: var(--nt-fs-caption)

.wh-headers-empty__chips
  display: inline-flex
  flex-wrap: wrap
  align-items: center
  gap: var(--nt-space-1)

.wh-header-chip
  display: inline-flex
  align-items: center
  gap: calc(var(--nt-space-1) / 2)
  min-height: 24px
  padding: 0 var(--nt-space-2)
  background: var(--nt-data-inset, var(--nt-bg-1))
  border: 1px solid var(--nt-border-1)
  border-radius: var(--nt-radius-pill)
  color: var(--nt-text-1)
  font-size: var(--nt-fs-micro)
  cursor: pointer
  transition: border-color var(--nt-transition), color var(--nt-transition), background-color var(--nt-transition)

  &:hover:not(:disabled)
    border-color: var(--nt-accent-border)
    background: var(--nt-accent-soft)
    color: var(--nt-accent)

  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 2px

.wh-headers-list
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)

.wh-header-row
  display: grid
  grid-template-columns: minmax(120px, 0.42fr) minmax(0, 1fr) auto
  align-items: center
  gap: var(--nt-space-2)

.wh-editor__footer
  display: flex
  flex-wrap: wrap
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-3)
  width: 100%

.wh-editor__summary
  flex: 1 1 auto
  min-width: 0
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap

.wh-editor__footer-btns
  display: inline-flex
  flex: none
  align-items: center
  gap: var(--nt-space-2)

@media (max-width: 639px)
  .wh-editor__basic-grid,
  .wh-event-grid
    grid-template-columns: minmax(0, 1fr)

  .wh-header-row
    grid-template-columns: minmax(0, 1fr) auto
</style>
