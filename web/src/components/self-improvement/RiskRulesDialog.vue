<template>
  <AppDialog
    :model-value="modelValue"
    :title="t('selfImprovementPage.rules.title')"
    size="md"
    persistent
    :loading="saving"
    @update:model-value="$emit('update:modelValue', $event)"
  >
    <template #header-actions>
      <button type="button" class="app-hint-btn" :aria-label="t('selfImprovementPage.rules.title')">
        <q-icon name="error_outline" size="16px" aria-hidden="true" />
        <q-tooltip anchor="bottom middle" self="top middle" :offset="[0, 6]" max-width="360px">
          {{ t('selfImprovementPage.rules.subtitle') }}
        </q-tooltip>
      </button>
    </template>

    <div class="si-rules-grid-3">
      <div class="op-form-field">
        <label class="op-form-field__label" for="si-risk-low">
          <span>{{ t('selfImprovementPage.rules.lowMax') }}</span>
          <button type="button" class="app-hint-btn" :aria-label="t('selfImprovementPage.rules.lowMax')">
            <q-icon name="error_outline" size="16px" aria-hidden="true" />
            <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="320px">
              {{ t('selfImprovementPage.rules.lowMaxHint', { value: effective.lowMaxLines }) }}
            </q-tooltip>
          </button>
        </label>
        <q-input id="si-risk-low" v-model.number="lowMaxLines" type="number" dense outlined :min="0" step="1" />
      </div>

      <div class="op-form-field">
        <label class="op-form-field__label" for="si-risk-medium">
          <span>{{ t('selfImprovementPage.rules.mediumMax') }}</span>
          <button type="button" class="app-hint-btn" :aria-label="t('selfImprovementPage.rules.mediumMax')">
            <q-icon name="error_outline" size="16px" aria-hidden="true" />
            <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="320px">
              {{ t('selfImprovementPage.rules.mediumMaxHint', { value: effective.mediumMaxLines }) }}
            </q-tooltip>
          </button>
        </label>
        <q-input id="si-risk-medium" v-model.number="mediumMaxLines" type="number" dense outlined :min="0" step="1" />
      </div>

      <div class="op-form-field">
        <label class="op-form-field__label" for="si-risk-quota">
          <span>{{ t('selfImprovementPage.rules.quota') }}</span>
          <button type="button" class="app-hint-btn" :aria-label="t('selfImprovementPage.rules.quota')">
            <q-icon name="error_outline" size="16px" aria-hidden="true" />
            <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="320px">
              {{ t('selfImprovementPage.rules.quotaHint', { value: effective.dailyAutoQuota }) }}
            </q-tooltip>
          </button>
        </label>
        <q-input id="si-risk-quota" v-model.number="dailyAutoQuota" type="number" dense outlined :min="0" step="1" />
      </div>
    </div>

    <div class="op-form-field q-mt-md">
      <label class="op-form-field__label" for="si-risk-globs">
        <span>{{ t('selfImprovementPage.rules.globs') }}</span>
        <button type="button" class="app-hint-btn" :aria-label="t('selfImprovementPage.rules.globs')">
          <q-icon name="error_outline" size="16px" aria-hidden="true" />
          <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="320px">
            {{ t('selfImprovementPage.rules.globsHint') }}
          </q-tooltip>
        </button>
      </label>
      <q-input id="si-risk-globs" v-model="globsText" type="textarea" dense outlined autogrow />
    </div>

    <div class="si-rules-effective q-mt-md">
      <div class="si-rules-effective__head">
        <span class="si-rules-effective__title">{{ t('selfImprovementPage.rules.effective') }}</span>
        <span
          class="si-rules-effective__mode"
          :class="effective.dailyAutoQuota > 0 ? 'si-rules-effective__mode--auto' : 'si-rules-effective__mode--manual'"
        >
          {{
            effective.dailyAutoQuota > 0
              ? t('selfImprovementPage.rules.quotaModeAuto', { quota: effective.dailyAutoQuota })
              : t('selfImprovementPage.rules.quotaModeManual')
          }}
        </span>
      </div>
      <div class="si-rules-effective__summary op-num">
        {{
          t('selfImprovementPage.rules.effectiveSummary', {
            low: effective.lowMaxLines,
            medium: effective.mediumMaxLines,
            quota: effective.dailyAutoQuota,
          })
        }}
      </div>
      <div v-if="effective.corePathGlobs.length" class="si-rules-effective__globs op-num app-break-all">
        {{ effective.corePathGlobs.join(', ') }}
      </div>
    </div>

    <div v-if="validationError" class="op-note op-note--danger q-mt-sm" role="alert">{{ validationError }}</div>

    <template #actions>
      <q-btn
        flat
        rounded
        no-caps
        :label="t('selfImprovementPage.rules.cancel')"
        @click="$emit('update:modelValue', false)"
      />
      <q-btn
        unelevated
        rounded
        no-caps
        color="primary"
        :label="t('selfImprovementPage.rules.save')"
        :disable="validationError !== ''"
        :loading="saving"
        @click="onSubmit"
      />
    </template>
  </AppDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import AppDialog from '../common/AppDialog.vue';
import type { SIRiskRules } from '../../features/self-improvement/types';

// Presentational risk-rules editor (73-self-iteration-v3, design §七).
// Configured values are editable; 0 / empty means "inherit the code default"
// and the effective (normalized) view is shown read-only for reference.

const DEFAULT_LOW_MAX_LINES = 100;
const DEFAULT_MEDIUM_MAX_LINES = 300;

const { t } = useI18n();

const props = defineProps<{
  modelValue: boolean;
  configured: SIRiskRules;
  effective: SIRiskRules;
  saving?: boolean;
}>();

const emit = defineEmits<{
  'update:modelValue': [v: boolean];
  submit: [payload: SIRiskRules];
}>();

const lowMaxLines = ref<number | string>(0);
const mediumMaxLines = ref<number | string>(0);
const dailyAutoQuota = ref<number | string>(0);
const globsText = ref('');

watch(
  () => props.modelValue,
  (open) => {
    if (open) {
      lowMaxLines.value = props.configured.lowMaxLines;
      mediumMaxLines.value = props.configured.mediumMaxLines;
      dailyAutoQuota.value = props.configured.dailyAutoQuota;
      globsText.value = props.configured.corePathGlobs.join('\n');
    }
  },
  { immediate: true },
);

const validationError = computed(() => {
  const rawNums = [lowMaxLines.value, mediumMaxLines.value, dailyAutoQuota.value];
  for (const raw of rawNums) {
    const n = raw === '' ? 0 : Number(raw);
    if (Number.isNaN(n) || !Number.isInteger(n) || n < 0) {
      return t('selfImprovementPage.rules.errNegative');
    }
  }
  const low = lowMaxLines.value === '' ? 0 : Number(lowMaxLines.value);
  const medium = mediumMaxLines.value === '' ? 0 : Number(mediumMaxLines.value);
  const defaultLow =
    props.configured.lowMaxLines === 0 && props.effective.lowMaxLines > 0
      ? props.effective.lowMaxLines
      : DEFAULT_LOW_MAX_LINES;
  const defaultMedium =
    props.configured.mediumMaxLines === 0 && props.effective.mediumMaxLines > 0
      ? props.effective.mediumMaxLines
      : DEFAULT_MEDIUM_MAX_LINES;
  const effLow = low > 0 ? low : defaultLow;
  const effMedium = medium > 0 ? medium : defaultMedium;
  if (effLow > effMedium) {
    return t('selfImprovementPage.rules.errLowGtMedium');
  }
  return '';
});

function onSubmit() {
  if (validationError.value) return;
  emit('submit', {
    lowMaxLines: Math.max(0, Math.trunc(Number(lowMaxLines.value) || 0)),
    mediumMaxLines: Math.max(0, Math.trunc(Number(mediumMaxLines.value) || 0)),
    dailyAutoQuota: Math.max(0, Math.trunc(Number(dailyAutoQuota.value) || 0)),
    corePathGlobs: globsText.value
      .split('\n')
      .map((s) => s.trim())
      .filter((s) => s.length > 0),
  });
}
</script>

<style scoped lang="sass">
.si-rules-grid-3
  display: grid
  grid-template-columns: repeat(3, minmax(0, 1fr))
  gap: var(--nt-space-3)
  width: 100%

  @media (max-width: 639px)
    grid-template-columns: minmax(0, 1fr)

.si-rules-effective
  padding: var(--nt-space-3)
  background: var(--nt-tile-bg, var(--nt-data-raised))
  border: 1px solid var(--nt-border-1)
  border-radius: var(--nt-radius-m)

  &__head
    display: flex
    align-items: center
    justify-content: space-between
    gap: var(--nt-space-2)

  &__title
    color: var(--nt-text-1)
    font-size: var(--nt-fs-caption)
    font-weight: 600

  &__mode
    padding: 2px var(--nt-space-2)
    border-radius: var(--nt-radius-pill)
    font-size: var(--nt-fs-micro)
    font-weight: 500
    white-space: nowrap

    &--manual
      background: color-mix(in srgb, var(--nt-warn) 14%, transparent)
      border: 1px solid color-mix(in srgb, var(--nt-warn) 38%, transparent)
      color: var(--nt-warn)

    &--auto
      background: color-mix(in srgb, var(--nt-success) 14%, transparent)
      border: 1px solid color-mix(in srgb, var(--nt-success) 38%, transparent)
      color: var(--nt-success)

  &__summary
    margin-top: var(--nt-space-2)
    color: var(--nt-text-2)
    font-size: var(--nt-fs-caption)

  &__globs
    margin-top: var(--nt-space-1)
    color: var(--nt-text-3)
    font-size: var(--nt-fs-micro)
</style>
