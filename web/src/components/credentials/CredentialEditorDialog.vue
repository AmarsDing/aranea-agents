<template>
  <AppDialog
    :model-value="open"
    persistent
    position="standard"
    size="md"
    :icon="dialogIcon"
    :title="dialogTitle"
    :subtitle="dialogSubtitle"
    :loading="saving"
    card-class="cred-editor-dialog"
    @update:model-value="onDialogModelUpdate"
  >
    <template #header-actions>
      <span v-if="diff.dirty" class="cred-editor__dirty">
        <i class="cap-dot cap-dot--watch" aria-hidden="true" />
        {{ t('connect.credentials.editor.dirtyBadge') }}
      </span>
    </template>

    <form
      class="cred-editor"
      novalidate
      @submit.prevent="handleSubmit"
      @keydown.ctrl.s.prevent="handleSubmit"
      @keydown.meta.s.prevent="handleSubmit"
    >
      <!-- 编辑态：锁定身份条（站点 + 类型不可修改，替代灰置输入框） -->
      <div v-if="isEdit && original" class="cred-editor__locked">
        <span
          class="cred-editor__locked-icon"
          :class="form.sensitivity === 'high' ? 'cred-editor__locked-icon--high' : 'cred-editor__locked-icon--normal'"
          aria-hidden="true"
        >
          <q-icon :name="secretKindIcon(original.secret_kind)" size="18px" />
        </span>
        <div class="cred-editor__locked-meta">
          <span class="cred-editor__locked-site cx-num" translate="no">{{ original.site }}</span>
          <span class="td-pill td-pill--neutral">
            {{ t(`credentialsPage.kind_${original.secret_kind}`) }}
          </span>
        </div>
        <button type="button" class="app-hint-btn" :aria-label="t('connect.credentials.editor.lockedIdentityHint')">
          <q-icon name="error_outline" size="15px" aria-hidden="true" />
          <q-tooltip anchor="bottom middle" self="top middle" :offset="[0, 6]" max-width="320px">
            {{ t('connect.credentials.editor.lockedIdentityHint') }}
          </q-tooltip>
        </button>
      </div>

      <!-- 1. 基础身份 -->
      <section class="cred-editor__section">
        <header class="cred-editor__section-head">
          <h3 class="cred-editor__section-title">{{ t('connect.credentials.editor.sectionBasic') }}</h3>
        </header>

        <div class="cred-editor__grid">
          <div class="cred-editor__field" :class="{ 'cred-editor__field--full': isEdit }">
            <label class="cred-editor__label" for="cred-field-name">
              <span>{{ t('credentialsPage.fieldName') }}</span>
              <span class="cred-editor__req" aria-hidden="true">*</span>
            </label>
            <q-input
              id="cred-field-name"
              ref="nameInputRef"
              :model-value="form.name"
              dense
              outlined
              :placeholder="t('connect.credentials.editor.fieldNamePlaceholder')"
              :disable="saving"
              :error="Boolean(errors.name)"
              hide-bottom-space
              @update:model-value="patchField('name', String($event ?? ''))"
            />
            <p v-if="errors.name" class="cred-editor__err" role="alert">{{ errors.name }}</p>
          </div>

          <div v-if="!isEdit" class="cred-editor__field">
            <div class="cred-editor__label-row">
              <label class="cred-editor__label" for="cred-field-site">
                <span>{{ t('credentialsPage.fieldSite') }}</span>
                <span class="cred-editor__req" aria-hidden="true">*</span>
              </label>
              <button type="button" class="app-hint-btn" :aria-label="t('credentialsPage.fieldSiteHint')">
                <q-icon name="error_outline" size="14px" aria-hidden="true" />
                <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="300px">
                  {{ t('credentialsPage.fieldSiteHint') }}
                </q-tooltip>
              </button>
            </div>
            <q-input
              id="cred-field-site"
              ref="siteInputRef"
              :model-value="form.site"
              dense
              outlined
              class="cx-num"
              spellcheck="false"
              autocomplete="off"
              :placeholder="t('connect.credentials.editor.fieldSitePlaceholder')"
              :disable="saving"
              :error="Boolean(errors.site)"
              hide-bottom-space
              @update:model-value="patchField('site', String($event ?? ''))"
              @blur="onSiteBlur"
            />
            <p v-if="errors.site" class="cred-editor__err" role="alert">{{ errors.site }}</p>
            <p v-else-if="normalizedNotice" class="cred-editor__info" aria-live="polite">{{ normalizedNotice }}</p>
          </div>

          <div class="cred-editor__field">
            <label class="cred-editor__label" for="cred-field-url">{{ t('credentialsPage.fieldUrl') }}</label>
            <q-input
              id="cred-field-url"
              :model-value="form.url"
              dense
              outlined
              class="cx-num"
              type="url"
              spellcheck="false"
              autocomplete="off"
              :placeholder="t('connect.credentials.editor.fieldUrlPlaceholder')"
              :disable="saving"
              hide-bottom-space
              @update:model-value="patchField('url', String($event ?? ''))"
            >
              <template v-if="canExtractSiteFromUrl" #append>
                <q-btn
                  flat
                  dense
                  round
                  size="xs"
                  icon="auto_fix_high"
                  color="primary"
                  :aria-label="t('connect.credentials.editor.extractSite')"
                  @click="extractSiteFromUrl"
                >
                  <q-tooltip>{{ t('connect.credentials.editor.extractSite') }}</q-tooltip>
                </q-btn>
              </template>
            </q-input>
          </div>

          <div class="cred-editor__field">
            <label class="cred-editor__label" for="cred-field-username">{{ t('credentialsPage.fieldUsername') }}</label>
            <q-input
              id="cred-field-username"
              :model-value="form.username"
              dense
              outlined
              class="cx-num"
              spellcheck="false"
              autocomplete="off"
              :placeholder="t('connect.credentials.editor.fieldUsernamePlaceholder')"
              :disable="saving"
              hide-bottom-space
              @update:model-value="patchField('username', String($event ?? ''))"
            />
          </div>
        </div>
      </section>

      <!-- 2. 类型与密文 -->
      <section class="cred-editor__section">
        <header class="cred-editor__section-head">
          <h3 class="cred-editor__section-title">{{ t('connect.credentials.editor.sectionSecret') }}</h3>
          <button type="button" class="app-hint-btn" :aria-label="t('credentialsPage.fieldSecretHint')">
            <q-icon name="error_outline" size="14px" aria-hidden="true" />
            <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="320px">
              {{ t('credentialsPage.fieldSecretHint') }}
            </q-tooltip>
          </button>
        </header>

        <!-- 新建态：3 档可视化类型选择 -->
        <div
          v-if="!isEdit"
          class="cred-editor__choices cred-editor__choices--3"
          role="radiogroup"
          :aria-label="t('credentialsPage.fieldKind')"
        >
          <button
            v-for="opt in kindChoices"
            :key="opt.value"
            type="button"
            role="radio"
            class="cred-choice"
            :class="{ 'cred-choice--active': form.secret_kind === opt.value }"
            :aria-checked="form.secret_kind === opt.value"
            :disabled="saving"
            @click="patchField('secret_kind', opt.value)"
          >
            <span class="cred-choice__icon" aria-hidden="true">
              <q-icon :name="opt.icon" size="16px" />
            </span>
            <span class="cred-choice__copy">
              <span class="cred-choice__label">{{ opt.label }}</span>
              <span class="cred-choice__desc">{{ opt.desc }}</span>
            </span>
          </button>
        </div>

        <!-- 编辑态：已加密状态栏 + 显式轮换开关 -->
        <div v-if="isEdit" class="cred-vault-box">
          <div class="cred-vault-box__bar">
            <span class="td-pill td-pill--ok">
              <q-icon name="verified_user" size="12px" aria-hidden="true" />
              {{ t('connect.credentials.editor.secretStoredBadge') }}
            </span>
            <span v-if="!rotateExpanded" class="cred-vault-box__keep">
              {{ t('connect.credentials.editor.secretKeepNotice') }}
            </span>
            <span class="cred-vault-box__spacer" />
            <q-btn
              v-if="!rotateExpanded"
              flat
              dense
              no-caps
              size="sm"
              color="primary"
              icon="key"
              :label="t('connect.credentials.editor.startRotate')"
              :disable="saving"
              @click="enableRotate"
            />
            <q-btn
              v-else
              flat
              dense
              no-caps
              size="sm"
              icon="close"
              :label="t('connect.credentials.editor.cancelRotate')"
              :disable="saving"
              @click="cancelRotate"
            />
          </div>

          <div v-if="rotateExpanded" class="cred-vault-box__input">
            <q-input
              id="cred-field-secret-rotate"
              ref="secretInputRef"
              :model-value="form.secret"
              dense
              outlined
              :type="resolvedSecretInputType"
              :autogrow="useMultilineSecret"
              class="cx-num"
              autocomplete="new-password"
              spellcheck="false"
              :placeholder="t('connect.credentials.editor.fieldSecretRotatePlaceholder')"
              :disable="saving"
              :error="Boolean(errors.secret)"
              hide-bottom-space
              @update:model-value="patchField('secret', String($event ?? ''))"
            >
              <template #append>
                <q-btn
                  flat
                  dense
                  round
                  size="xs"
                  :icon="showSecret ? 'visibility_off' : 'visibility'"
                  :aria-label="
                    showSecret ? t('connect.credentials.editor.hideSecret') : t('connect.credentials.editor.showSecret')
                  "
                  @click="showSecret = !showSecret"
                >
                  <q-tooltip>{{
                    showSecret ? t('connect.credentials.editor.hideSecret') : t('connect.credentials.editor.showSecret')
                  }}</q-tooltip>
                </q-btn>
              </template>
            </q-input>
            <p v-if="errors.secret" class="cred-editor__err" role="alert">{{ errors.secret }}</p>
          </div>
        </div>

        <!-- 新建态：密文输入 -->
        <div v-else class="cred-editor__field">
          <label class="cred-editor__label" for="cred-field-secret">
            <span>{{ t('credentialsPage.fieldSecret') }}</span>
            <span class="cred-editor__req" aria-hidden="true">*</span>
          </label>
          <q-input
            id="cred-field-secret"
            ref="secretInputRef"
            :model-value="form.secret"
            dense
            outlined
            :type="resolvedSecretInputType"
            :autogrow="useMultilineSecret"
            class="cx-num"
            autocomplete="new-password"
            spellcheck="false"
            :placeholder="t('connect.credentials.editor.fieldSecretPlaceholder')"
            :disable="saving"
            :error="Boolean(errors.secret)"
            hide-bottom-space
            @update:model-value="patchField('secret', String($event ?? ''))"
          >
            <template #append>
              <q-btn
                flat
                dense
                round
                size="xs"
                :icon="showSecret ? 'visibility_off' : 'visibility'"
                :aria-label="
                  showSecret ? t('connect.credentials.editor.hideSecret') : t('connect.credentials.editor.showSecret')
                "
                @click="showSecret = !showSecret"
              >
                <q-tooltip>{{
                  showSecret ? t('connect.credentials.editor.hideSecret') : t('connect.credentials.editor.showSecret')
                }}</q-tooltip>
              </q-btn>
            </template>
          </q-input>
          <p v-if="errors.secret" class="cred-editor__err" role="alert">{{ errors.secret }}</p>
        </div>
      </section>

      <!-- 3. 安全策略与备注 -->
      <section class="cred-editor__section">
        <header class="cred-editor__section-head">
          <h3 class="cred-editor__section-title">{{ t('connect.credentials.editor.sectionSecurity') }}</h3>
          <button type="button" class="app-hint-btn" :aria-label="t('credentialsPage.fieldSensitivityHint')">
            <q-icon name="error_outline" size="14px" aria-hidden="true" />
            <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="320px">
              {{ t('credentialsPage.fieldSensitivityHint') }}
            </q-tooltip>
          </button>
        </header>

        <div
          class="cred-editor__choices"
          :class="isEdit ? 'cred-editor__choices--2' : 'cred-editor__choices--3'"
          role="radiogroup"
          :aria-label="t('credentialsPage.fieldSensitivity')"
        >
          <button
            v-for="opt in sensitivityChoices"
            :key="opt.value || 'auto'"
            type="button"
            role="radio"
            class="cred-choice"
            :class="[
              { 'cred-choice--active': form.sensitivity === opt.value },
              opt.tone ? `cred-choice--${opt.tone}` : '',
            ]"
            :aria-checked="form.sensitivity === opt.value"
            :disabled="saving"
            @click="patchField('sensitivity', opt.value)"
          >
            <span class="cred-choice__dot-wrap" aria-hidden="true">
              <i v-if="opt.dotClass" class="cap-dot" :class="opt.dotClass" />
              <q-icon v-else name="auto_awesome" size="14px" />
            </span>
            <span class="cred-choice__copy">
              <span class="cred-choice__label">{{ opt.label }}</span>
              <span class="cred-choice__desc">{{ opt.desc }}</span>
            </span>
          </button>
        </div>

        <div class="cred-editor__field">
          <label class="cred-editor__label" for="cred-field-note">{{ t('credentialsPage.fieldNote') }}</label>
          <q-input
            id="cred-field-note"
            :model-value="form.note"
            dense
            outlined
            type="textarea"
            :rows="2"
            autogrow
            :placeholder="t('connect.credentials.editor.fieldNotePlaceholder')"
            :disable="saving"
            hide-bottom-space
            @update:model-value="patchField('note', String($event ?? ''))"
          />
        </div>
      </section>
    </form>

    <template #actions>
      <div class="cred-editor__footer">
        <span class="cred-editor__summary">{{ changeSummaryText }}</span>
        <div class="cred-editor__footer-btns">
          <q-btn flat no-caps :label="t('credentialsPage.btnCancel')" :disable="saving" @click="requestClose" />
          <q-btn
            color="primary"
            unelevated
            no-caps
            :icon="submitIcon"
            :label="submitLabel"
            :loading="saving"
            @click="handleSubmit"
          />
        </div>
      </div>
    </template>
  </AppDialog>
</template>

<script setup lang="ts">
import { computed, nextTick, reactive, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import type { QInput } from 'quasar';
import AppDialog from '../common/AppDialog.vue';
import { confirm } from '../../composables/useAppConfirm';
import type {
  CredentialFormModel,
  CredentialRow,
  CredentialSecretKind,
  CredentialSensitivity,
} from '../../features/credentials/types';
import {
  computeCredentialDiff,
  isSafeHttpUrl,
  normalizeSiteInput,
  secretKindIcon,
  type CredentialDiffField,
} from '../../features/credentials/credentialUi';

const props = defineProps<{
  open: boolean;
  editingId: string;
  original: CredentialRow | null;
  focusRotate?: boolean;
  saving?: boolean;
  form: CredentialFormModel;
}>();

const emit = defineEmits<{
  'update:open': [value: boolean];
  'update:form': [value: CredentialFormModel];
  save: [];
}>();

const { t } = useI18n();
const nameInputRef = ref<InstanceType<typeof QInput> | null>(null);
const siteInputRef = ref<InstanceType<typeof QInput> | null>(null);
const secretInputRef = ref<InstanceType<typeof QInput> | null>(null);

const rotateExpanded = ref(false);
const showSecret = ref(false);
const normalizedNotice = ref('');
const errors = reactive<{ name: string; site: string; secret: string }>({
  name: '',
  site: '',
  secret: '',
});

const isEdit = computed(() => Boolean(props.editingId));
const diff = computed(() => computeCredentialDiff(isEdit.value ? props.original : null, props.form));

const dialogTitle = computed(() => {
  if (!isEdit.value) return t('connect.credentials.editor.createTitle');
  if (rotateExpanded.value && props.focusRotate) return t('connect.credentials.editor.rotateTitle');
  return t('connect.credentials.editor.editTitle');
});

const dialogSubtitle = computed(() => {
  if (!isEdit.value) return t('connect.credentials.editor.createSubtitle');
  return props.original?.site || props.form.site;
});

const dialogIcon = computed(() => {
  if (isEdit.value && rotateExpanded.value) return 'key';
  return secretKindIcon(props.form.secret_kind);
});

const useMultilineSecret = computed(() => showSecret.value && props.form.secret_kind !== 'password');
const resolvedSecretInputType = computed(() => {
  if (!showSecret.value) return 'password';
  return props.form.secret_kind === 'password' ? 'text' : 'textarea';
});

const canExtractSiteFromUrl = computed(() => !isEdit.value && !props.form.site.trim() && isSafeHttpUrl(props.form.url));

const kindChoices = computed<Array<{ value: CredentialSecretKind; label: string; desc: string; icon: string }>>(() => [
  {
    value: 'password',
    label: t('credentialsPage.kind_password'),
    desc: t('connect.credentials.editor.kindPasswordDesc'),
    icon: 'password',
  },
  {
    value: 'token',
    label: t('credentialsPage.kind_token'),
    desc: t('connect.credentials.editor.kindTokenDesc'),
    icon: 'vpn_key',
  },
  {
    value: 'cookie',
    label: t('credentialsPage.kind_cookie'),
    desc: t('connect.credentials.editor.kindCookieDesc'),
    icon: 'cookie',
  },
]);

const sensitivityChoices = computed<
  Array<{
    value: CredentialSensitivity | '';
    label: string;
    desc: string;
    dotClass?: string;
    tone?: 'ok' | 'warn';
  }>
>(() => {
  const base: Array<{
    value: CredentialSensitivity | '';
    label: string;
    desc: string;
    dotClass?: string;
    tone?: 'ok' | 'warn';
  }> = [
    {
      value: 'normal',
      label: t('credentialsPage.sensitivityNormal'),
      desc: t('connect.credentials.editor.sensitivityNormalDesc'),
      dotClass: 'cap-dot--ok',
      tone: 'ok',
    },
    {
      value: 'high',
      label: t('credentialsPage.sensitivityHigh'),
      desc: t('connect.credentials.editor.sensitivityHighDesc'),
      dotClass: 'cap-dot--watch',
      tone: 'warn',
    },
  ];
  if (!isEdit.value) {
    base.unshift({
      value: '',
      label: t('connect.credentials.editor.sensitivityAuto'),
      desc: t('connect.credentials.editor.sensitivityAutoDesc'),
    });
  }
  return base;
});

const fieldLabelMap = computed<Record<CredentialDiffField, string>>(() => ({
  name: t('credentialsPage.fieldName'),
  url: t('credentialsPage.fieldUrl'),
  username: t('credentialsPage.fieldUsername'),
  sensitivity: t('credentialsPage.fieldSensitivity'),
  note: t('credentialsPage.fieldNote'),
}));

const changeSummaryText = computed(() => {
  if (!isEdit.value) return '';
  if (!diff.value.dirty) return t('connect.credentials.editor.noChanges');
  const fieldsText = diff.value.changedFields.map((f) => fieldLabelMap.value[f]).join('、');
  if (diff.value.willRotate && fieldsText) {
    return t('connect.credentials.editor.willRotateAndUpdate', { fields: fieldsText });
  }
  if (diff.value.willRotate) return t('connect.credentials.editor.willRotateOnly');
  return t('connect.credentials.editor.willUpdate', { fields: fieldsText });
});

const submitLabel = computed(() => {
  if (!isEdit.value) return t('connect.credentials.editor.btnCreate');
  if (diff.value.willRotate) return t('connect.credentials.editor.btnSaveRotate');
  return t('connect.credentials.editor.btnSave');
});

const submitIcon = computed(() => {
  if (!isEdit.value) return 'add';
  if (diff.value.willRotate) return 'key';
  return 'save';
});

function clearErrors() {
  errors.name = '';
  errors.site = '';
  errors.secret = '';
}

function patchField<K extends keyof CredentialFormModel>(key: K, value: CredentialFormModel[K]) {
  emit('update:form', { ...props.form, [key]: value });
  if (key === 'name') errors.name = '';
  if (key === 'site') {
    errors.site = '';
    normalizedNotice.value = '';
  }
  if (key === 'secret') errors.secret = '';
}

function onSiteBlur() {
  if (isEdit.value) return;
  const raw = props.form.site.trim();
  if (!raw) return;
  const normalized = normalizeSiteInput(raw);
  if (normalized && normalized !== raw) {
    emit('update:form', { ...props.form, site: normalized });
    normalizedNotice.value = t('connect.credentials.editor.siteNormalized', { site: normalized });
  }
}

function extractSiteFromUrl() {
  const host = normalizeSiteInput(props.form.url);
  if (!host) return;
  emit('update:form', { ...props.form, site: host });
  errors.site = '';
  normalizedNotice.value = t('connect.credentials.editor.siteNormalized', { site: host });
}

function focusInput(target: InstanceType<typeof QInput> | null) {
  if (target && typeof target.focus === 'function') {
    target.focus();
  }
}

async function enableRotate() {
  rotateExpanded.value = true;
  errors.secret = '';
  await nextTick();
  focusInput(secretInputRef.value);
}

function cancelRotate() {
  rotateExpanded.value = false;
  showSecret.value = false;
  errors.secret = '';
  if (props.form.secret) {
    emit('update:form', { ...props.form, secret: '' });
  }
}

async function validateAndFocus(): Promise<boolean> {
  clearErrors();
  if (!props.form.name.trim()) {
    errors.name = t('connect.credentials.editor.errNameRequired');
    await nextTick();
    focusInput(nameInputRef.value);
    return false;
  }
  if (!isEdit.value) {
    const normalized = normalizeSiteInput(props.form.site);
    if (!normalized) {
      errors.site = t('connect.credentials.editor.errSiteRequired');
      await nextTick();
      focusInput(siteInputRef.value);
      return false;
    }
    if (normalized !== props.form.site) {
      emit('update:form', { ...props.form, site: normalized });
    }
    if (!props.form.secret.trim()) {
      errors.secret = t('connect.credentials.editor.errSecretRequired');
      await nextTick();
      focusInput(secretInputRef.value);
      return false;
    }
  } else if (rotateExpanded.value && !props.form.secret.trim()) {
    errors.secret = t('connect.credentials.editor.errRotateEmpty');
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
      title: t('connect.credentials.editor.discardTitle'),
      message: t('connect.credentials.editor.discardMessage'),
      tone: 'danger',
    });
    if (!ok) return;
  }
  emit('update:open', false);
}

function onDialogModelUpdate(nextOpen: boolean) {
  if (nextOpen) {
    emit('update:open', true);
    return;
  }
  void requestClose();
}

watch(
  () => [props.open, props.editingId, props.focusRotate] as const,
  async ([open, , focusRotate]) => {
    if (!open) return;
    clearErrors();
    normalizedNotice.value = '';
    showSecret.value = false;
    rotateExpanded.value = Boolean(isEdit.value && focusRotate);
    await nextTick();
    if (isEdit.value && focusRotate) {
      focusInput(secretInputRef.value);
    } else if (!isEdit.value) {
      focusInput(nameInputRef.value);
    }
  },
);
</script>

<style scoped lang="sass">
.cred-editor__dirty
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

.cred-editor
  display: flex
  flex-direction: column
  gap: var(--nt-space-5)

.cred-editor__locked
  display: flex
  align-items: center
  gap: var(--nt-space-3)
  padding: var(--nt-space-2) var(--nt-space-3)
  background: var(--nt-tile-bg)
  border: 1px solid var(--nt-border-1)
  border-radius: var(--nt-radius-m)

.cred-editor__locked-icon
  display: inline-flex
  flex: none
  align-items: center
  justify-content: center
  width: 32px
  height: 32px
  border-radius: var(--nt-radius-m)

.cred-editor__locked-icon--normal
  background: var(--nt-accent-soft)
  border: 1px solid color-mix(in srgb, var(--nt-accent) 36%, transparent)
  color: var(--nt-accent)

.cred-editor__locked-icon--high
  background: color-mix(in srgb, var(--nt-warn) 12%, transparent)
  border: 1px solid color-mix(in srgb, var(--nt-warn) 42%, transparent)
  color: var(--nt-warn)

.cred-editor__locked-meta
  display: flex
  flex: 1 1 auto
  flex-wrap: wrap
  align-items: center
  gap: var(--nt-space-2)
  min-width: 0

.cred-editor__locked-site
  color: var(--nt-text-0)
  font-size: var(--nt-fs-body)
  font-weight: 600
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap

.cred-editor__section
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)

.cred-editor__section-head
  display: flex
  align-items: center
  gap: var(--nt-space-1)
  padding-bottom: var(--nt-space-1)
  border-bottom: 1px solid var(--nt-border-0)

.cred-editor__section-title
  margin: 0
  color: var(--nt-text-0)
  font-size: var(--nt-fs-panel)
  font-weight: 600
  line-height: 1.35

.cred-editor__grid
  display: grid
  grid-template-columns: repeat(2, minmax(0, 1fr))
  gap: var(--nt-space-3)

.cred-editor__field
  display: flex
  flex-direction: column
  gap: var(--nt-space-1)
  min-width: 0

.cred-editor__field--full
  grid-column: 1 / -1

.cred-editor__label-row
  display: inline-flex
  align-items: center
  gap: var(--nt-space-1)

.cred-editor__label
  display: inline-flex
  align-items: center
  gap: calc(var(--nt-space-1) / 2)
  color: var(--nt-text-1)
  font-size: var(--nt-fs-caption)
  font-weight: 500
  line-height: 1.3

.cred-editor__req
  color: var(--nt-danger)

.cred-editor__err
  margin: 0
  color: var(--nt-danger)
  font-size: var(--nt-fs-micro)
  line-height: 1.4

.cred-editor__info
  margin: 0
  color: var(--nt-accent)
  font-size: var(--nt-fs-micro)
  line-height: 1.4

.cred-editor__choices
  display: grid
  gap: var(--nt-space-2)

.cred-editor__choices--2
  grid-template-columns: repeat(2, minmax(0, 1fr))

.cred-editor__choices--3
  grid-template-columns: repeat(3, minmax(0, 1fr))

.cred-choice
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
  transition: border-color var(--nt-transition), background-color var(--nt-transition)

  &:hover:not(:disabled)
    background: var(--nt-tile-hover)
    border-color: var(--nt-border-2)

  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 2px

  &:disabled
    opacity: 0.6
    cursor: not-allowed

.cred-choice--active
  background: var(--nt-accent-soft)
  border-color: var(--nt-accent-border)
  color: var(--nt-text-0)

  .cred-choice__icon
    color: var(--nt-accent)

.cred-choice--active.cred-choice--warn
  background: color-mix(in srgb, var(--nt-warn) 12%, transparent)
  border-color: color-mix(in srgb, var(--nt-warn) 48%, transparent)

.cred-choice--active.cred-choice--ok
  background: color-mix(in srgb, var(--nt-success) 10%, transparent)
  border-color: color-mix(in srgb, var(--nt-success) 42%, transparent)

.cred-choice__icon,
.cred-choice__dot-wrap
  display: inline-flex
  flex: none
  align-items: center
  justify-content: center
  width: 20px
  height: 20px
  color: var(--nt-text-2)

.cred-choice__copy
  display: flex
  flex-direction: column
  gap: calc(var(--nt-space-1) / 2)
  min-width: 0

.cred-choice__label
  color: var(--nt-text-0)
  font-size: var(--nt-fs-caption)
  font-weight: 600
  line-height: 1.35

.cred-choice__desc
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)
  line-height: 1.35

.cred-vault-box
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)
  padding: var(--nt-space-3)
  background: var(--nt-tile-bg)
  border: 1px solid var(--nt-border-1)
  border-radius: var(--nt-radius-m)

.cred-vault-box__bar
  display: flex
  flex-wrap: wrap
  align-items: center
  gap: var(--nt-space-2)

.cred-vault-box__keep
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)

.cred-vault-box__spacer
  flex: 1 1 auto

.cred-vault-box__input
  display: flex
  flex-direction: column
  gap: var(--nt-space-1)

.cred-editor__footer
  display: flex
  flex-wrap: wrap
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-3)
  width: 100%

.cred-editor__summary
  flex: 1 1 auto
  min-width: 0
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap

.cred-editor__footer-btns
  display: inline-flex
  flex: none
  align-items: center
  gap: var(--nt-space-2)

@media (max-width: 639px)
  .cred-editor__grid,
  .cred-editor__choices--2,
  .cred-editor__choices--3
    grid-template-columns: minmax(0, 1fr)
</style>
