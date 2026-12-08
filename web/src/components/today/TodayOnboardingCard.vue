<template>
  <section v-if="showCard" class="today-panel today-onboarding" :aria-label="t('today.onboarding.title')">
    <header class="today-onboarding__head">
      <div class="today-onboarding__lead">
        <span class="today-onboarding__badge-icon" aria-hidden="true">
          <q-icon name="rocket_launch" size="18px" />
        </span>
        <div class="today-onboarding__heading">
          <div class="today-onboarding__title-row">
            <h2 class="today-onboarding__title">{{ t('today.onboarding.title') }}</h2>
            <span class="today-onboarding__progress today-mono"> {{ completedCount }} / {{ steps.length }} </span>
          </div>
          <p class="today-onboarding__subtitle">{{ t('today.onboarding.subtitle') }}</p>
        </div>
      </div>

      <div class="today-onboarding__head-actions">
        <div
          class="today-onboarding__bar"
          role="progressbar"
          :aria-valuenow="completedCount"
          :aria-valuemin="0"
          :aria-valuemax="steps.length"
        >
          <span class="today-onboarding__bar-fill" :style="{ width: `${progressPercent}%` }" />
        </div>
        <q-btn
          flat
          dense
          no-caps
          size="sm"
          icon="close"
          class="today-onboarding__dismiss"
          :label="t('today.onboarding.dismiss')"
          @click="emit('dismiss')"
        />
      </div>
    </header>

    <ol class="today-onboarding__steps" role="list">
      <li
        v-for="(step, idx) in steps"
        :key="step.key"
        class="today-onboarding__step"
        :class="{
          'today-onboarding__step--done': step.done,
          'today-onboarding__step--next': !step.done && idx === nextStepIndex,
        }"
      >
        <div class="today-onboarding__step-top">
          <span class="today-onboarding__step-icon" aria-hidden="true">
            <q-icon :name="step.done ? 'check' : step.icon" size="18px" />
          </span>
          <div class="today-onboarding__step-copy">
            <div class="today-onboarding__step-title-row">
              <h3 class="today-onboarding__step-title">{{ t(step.titleKey) }}</h3>
              <span v-if="step.optional" class="today-onboarding__opt-badge">{{
                t('shell.onboarding.optionalBadge')
              }}</span>
            </div>
            <p class="today-onboarding__step-desc">{{ t(step.descKey) }}</p>
          </div>
        </div>
        <div class="today-onboarding__step-foot">
          <span v-if="step.done" class="today-onboarding__done-label">
            <q-icon name="check_circle" size="16px" aria-hidden="true" />
            {{ t('today.onboarding.done') }}
          </span>
          <q-btn
            v-else
            :unelevated="idx === nextStepIndex"
            :outline="idx !== nextStepIndex"
            dense
            no-caps
            size="sm"
            :color="idx === nextStepIndex ? 'primary' : undefined"
            class="today-onboarding__cta"
            :label="
              step.key === 'model'
                ? quickFormOpen
                  ? t('shell.onboarding.quickToggleClose')
                  : t('shell.onboarding.quickToggleOpen')
                : t(step.ctaKey)
            "
            @click="onStepCtaClick(step)"
          />
        </div>
      </li>
    </ol>

    <form
      v-if="modelStep && !modelStep.done && quickFormOpen"
      class="today-onboarding__quick"
      @submit.prevent="submitQuickModel"
    >
      <div class="today-onboarding__quick-head">
        <span class="today-onboarding__quick-title">{{ t('shell.onboarding.quickTitle') }}</span>
        <span class="today-onboarding__quick-proto today-mono">
          {{
            t('shell.onboarding.quickProtocolHint', {
              protocol: activePreset.providerType,
              url: activePreset.apiBaseUrl,
            })
          }}
        </span>
      </div>
      <div class="today-onboarding__quick-grid">
        <label class="today-onboarding__field">
          <span class="today-onboarding__field-label">{{ t('shell.onboarding.quickProvider') }}</span>
          <select v-model="presetId" class="today-onboarding__control" :disabled="quickSaving" @change="onPresetChange">
            <option v-for="preset in presets" :key="preset.id" :value="preset.id">
              {{ t(preset.labelKey) }}
            </option>
          </select>
        </label>
        <label class="today-onboarding__field">
          <span class="today-onboarding__field-label">{{ t('shell.onboarding.quickApiKey') }}</span>
          <div class="today-onboarding__key-wrap">
            <input
              v-model="apiKey"
              :type="showApiKey ? 'text' : 'password'"
              class="today-onboarding__control"
              autocomplete="off"
              :disabled="quickSaving || !activePreset.requiresApiKey"
              :placeholder="
                activePreset.requiresApiKey
                  ? t('shell.onboarding.quickApiKeyPlaceholder')
                  : t('shell.onboarding.quickApiKeyOptional')
              "
            />
            <button
              v-if="activePreset.requiresApiKey"
              type="button"
              class="today-onboarding__vis-btn"
              :aria-label="t('shell.onboarding.quickApiKey')"
              @click="showApiKey = !showApiKey"
            >
              <q-icon :name="showApiKey ? 'visibility_off' : 'visibility'" size="16px" aria-hidden="true" />
            </button>
          </div>
        </label>
        <label class="today-onboarding__field">
          <span class="today-onboarding__field-label">{{ t('shell.onboarding.quickModelId') }}</span>
          <input
            v-model="modelId"
            type="text"
            class="today-onboarding__control today-mono"
            autocomplete="off"
            :disabled="quickSaving"
            :placeholder="t('shell.onboarding.quickModelPlaceholder')"
          />
        </label>
      </div>
      <p v-if="quickError" class="today-onboarding__quick-error" role="alert">{{ quickError }}</p>
      <div class="today-onboarding__quick-actions">
        <q-btn
          type="submit"
          unelevated
          dense
          no-caps
          color="primary"
          class="today-onboarding__quick-submit"
          :loading="quickSaving"
          :label="t('shell.onboarding.quickSubmit')"
        />
        <button type="button" class="today-onboarding__adv-link" @click="emit('action', modelStep)">
          {{ t('shell.onboarding.quickAdvanced') }} ↗
        </button>
      </div>
    </form>
  </section>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import {
  ONBOARDING_QUICK_PRESETS,
  quickSetupOnboardingModel,
  type OnboardingQuickPresetId,
  type OnboardingStep,
} from '../../features/today/useTodayOnboarding';
import { parseKratosApiError } from '../../utils/kratosError';

const props = withDefaults(
  defineProps<{
    steps: readonly OnboardingStep[];
    dismissed?: boolean;
  }>(),
  {
    dismissed: false,
  },
);

const emit = defineEmits<{
  dismiss: [];
  action: [step: OnboardingStep];
  configured: [payload: { provider: string; model: string }];
}>();

const { t } = useI18n();

const presets = ONBOARDING_QUICK_PRESETS;
const presetId = ref<OnboardingQuickPresetId>('deepseek');
const apiKey = ref('');
const modelId = ref(presets[0]!.defaultModel);
const showApiKey = ref(false);
const quickFormOpen = ref(true);
const quickSaving = ref(false);
const quickError = ref('');

const activePreset = computed(() => presets.find((p) => p.id === presetId.value) ?? presets[0]!);
const modelStep = computed(() => props.steps.find((s) => s.key === 'model') ?? null);

function onPresetChange() {
  modelId.value = activePreset.value.defaultModel;
  if (!activePreset.value.requiresApiKey) {
    apiKey.value = '';
  }
  quickError.value = '';
}

function onStepCtaClick(step: OnboardingStep) {
  if (step.key === 'model') {
    quickFormOpen.value = !quickFormOpen.value;
    return;
  }
  emit('action', step);
}

async function submitQuickModel() {
  if (quickSaving.value) return;
  quickError.value = '';
  if (activePreset.value.requiresApiKey && !apiKey.value.trim()) {
    quickError.value = t('shell.onboarding.quickKeyRequired');
    return;
  }
  if (!modelId.value.trim()) {
    quickError.value = t('shell.onboarding.quickModelRequired');
    return;
  }
  quickSaving.value = true;
  try {
    const saved = await quickSetupOnboardingModel({
      presetId: presetId.value,
      apiKey: apiKey.value,
      modelId: modelId.value,
    });
    apiKey.value = '';
    emit('configured', saved);
  } catch (err) {
    quickError.value = parseKratosApiError(err).message || (err instanceof Error ? err.message : String(err));
  } finally {
    quickSaving.value = false;
  }
}

const completedCount = computed(() => props.steps.filter((s) => s.done).length);
const requiredSteps = computed(() => {
  const req = props.steps.filter((s) => !s.optional);
  return req.length > 0 ? req : props.steps;
});
const allDone = computed(() => requiredSteps.value.length > 0 && requiredSteps.value.every((s) => s.done));
const showCard = computed(() => !props.dismissed && !allDone.value && props.steps.length > 0);
const nextStepIndex = computed(() => {
  const reqIdx = props.steps.findIndex((s) => !s.done && !s.optional);
  return reqIdx >= 0 ? reqIdx : props.steps.findIndex((s) => !s.done);
});
const progressPercent = computed(() =>
  props.steps.length ? Math.round((completedCount.value / props.steps.length) * 100) : 0,
);
</script>

<style scoped>
.today-onboarding {
  flex: none;
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-3);
  padding: var(--nt-space-4);
  overflow: visible;
}

.today-onboarding__head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--nt-space-3);
}

.today-onboarding__lead {
  display: flex;
  align-items: flex-start;
  gap: var(--nt-space-3);
  min-width: 0;
}

.today-onboarding__badge-icon {
  display: inline-flex;
  flex: none;
  align-items: center;
  justify-content: center;
  width: 32px;
  height: 32px;
  border-radius: var(--nt-radius-m);
  background: var(--nt-accent-soft);
  border: 1px solid var(--nt-accent-border);
  color: var(--nt-accent);
}

.today-onboarding__heading {
  min-width: 0;
}

.today-onboarding__title-row {
  display: flex;
  align-items: baseline;
  gap: var(--nt-space-2);
}

.today-onboarding__title {
  margin: 0;
  font-size: var(--nt-fs-title);
  font-weight: 600;
  line-height: 1.3;
  color: var(--nt-text-0);
}

.today-onboarding__progress {
  font-size: var(--nt-fs-caption);
  color: var(--nt-accent);
}

.today-onboarding__subtitle {
  margin: var(--nt-space-1) 0 0;
  font-size: var(--nt-fs-caption);
  color: var(--nt-text-2);
}

.today-onboarding__head-actions {
  display: flex;
  align-items: center;
  gap: var(--nt-space-3);
}

.today-onboarding__bar {
  width: 120px;
  height: 6px;
  overflow: hidden;
  border-radius: var(--nt-radius-pill);
  background: var(--nt-bg-3);
}

.today-onboarding__bar-fill {
  display: block;
  height: 100%;
  border-radius: var(--nt-radius-pill);
  background: var(--nt-accent);
  transition: width var(--nt-transition);
}

.today-onboarding__dismiss {
  color: var(--nt-text-2);
}

.today-onboarding__steps {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: var(--nt-space-3);
  margin: 0;
  padding: 0;
  list-style: none;
}

.today-onboarding__step {
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  gap: var(--nt-space-3);
  padding: var(--nt-space-3);
  border-radius: var(--nt-radius-m);
  background: var(--nt-tile-bg);
  border: 1px solid var(--nt-border-0);
  transition:
    border-color var(--nt-transition),
    background-color var(--nt-transition);
}

.today-onboarding__step--next {
  border-color: var(--nt-accent-border);
  background: color-mix(in srgb, var(--nt-accent) 6%, var(--nt-tile-bg));
}

.today-onboarding__step--done {
  opacity: 72%;
}

.today-onboarding__step-top {
  display: flex;
  align-items: flex-start;
  gap: var(--nt-space-2);
}

.today-onboarding__step-icon {
  display: inline-flex;
  flex: none;
  align-items: center;
  justify-content: center;
  width: 32px;
  height: 32px;
  border-radius: var(--nt-radius-s);
  background: var(--nt-bg-2);
  color: var(--nt-text-2);
}

.today-onboarding__step--next .today-onboarding__step-icon {
  background: var(--nt-accent-soft);
  color: var(--nt-accent);
}

.today-onboarding__step--done .today-onboarding__step-icon {
  background: color-mix(in srgb, var(--nt-success) 16%, transparent);
  color: var(--nt-success);
}

.today-onboarding__step-copy {
  min-width: 0;
  flex: 1;
}

.today-onboarding__step-title-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--nt-space-2);
}

.today-onboarding__opt-badge {
  padding: 1px var(--nt-space-2);
  border-radius: var(--nt-radius-pill);
  background: var(--nt-bg-2);
  border: 1px solid var(--nt-border-1);
  color: var(--nt-text-2);
  font-size: var(--nt-fs-micro);
  line-height: 1.4;
}

.today-onboarding__step-title {
  margin: 0;
  font-size: var(--nt-fs-panel);
  font-weight: 600;
  line-height: 1.35;
  color: var(--nt-text-0);
}

.today-onboarding__step-desc {
  margin: var(--nt-space-1) 0 0;
  font-size: var(--nt-fs-caption);
  line-height: 1.45;
  color: var(--nt-text-2);
}

.today-onboarding__step-foot {
  display: flex;
  align-items: center;
  justify-content: flex-start;
  padding-left: calc(32px + var(--nt-space-2));
}

.today-onboarding__done-label {
  display: inline-flex;
  align-items: center;
  gap: var(--nt-space-1);
  font-size: var(--nt-fs-caption);
  color: var(--nt-success);
}

.today-onboarding__cta {
  padding: 0 var(--nt-space-3);
}

.today-onboarding__quick {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-3);
  padding: var(--nt-space-3);
  border-radius: var(--nt-radius-m);
  background: var(--nt-bg-2);
  border: 1px solid var(--nt-accent-border);
}

.today-onboarding__quick-head {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  justify-content: space-between;
  gap: var(--nt-space-2);
}

.today-onboarding__quick-title {
  font-size: var(--nt-fs-body);
  font-weight: 600;
  color: var(--nt-text-0);
}

.today-onboarding__quick-proto {
  font-size: var(--nt-fs-micro);
  color: var(--nt-text-2);
}

.today-onboarding__quick-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: var(--nt-space-3);
}

.today-onboarding__field {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-1);
  min-width: 0;
}

.today-onboarding__field-label {
  font-size: var(--nt-fs-caption);
  color: var(--nt-text-1);
}

.today-onboarding__key-wrap {
  position: relative;
  display: flex;
  align-items: center;
}

.today-onboarding__control {
  width: 100%;
  height: 36px;
  padding: 0 var(--nt-space-3);
  border: 1px solid var(--nt-field-border);
  border-radius: var(--nt-radius-m);
  background: var(--nt-field-bg);
  color: var(--nt-text-0);
  font: inherit;
  font-size: var(--nt-fs-body);
}

.today-onboarding__key-wrap .today-onboarding__control {
  padding-right: var(--nt-space-8);
}

.today-onboarding__control:focus-visible {
  outline: var(--focus-ring);
  outline-offset: 2px;
}

.today-onboarding__control:disabled {
  opacity: 60%;
}

.today-onboarding__vis-btn {
  position: absolute;
  right: var(--nt-space-1);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 28px;
  height: 28px;
  padding: 0;
  border: 0;
  border-radius: var(--nt-radius-s);
  background: transparent;
  color: var(--nt-text-2);
  cursor: pointer;
}

.today-onboarding__vis-btn:focus-visible {
  outline: var(--focus-ring);
  outline-offset: 2px;
}

.today-onboarding__quick-error {
  margin: 0;
  font-size: var(--nt-fs-caption);
  color: var(--nt-danger);
}

.today-onboarding__quick-actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--nt-space-3);
}

.today-onboarding__adv-link {
  padding: var(--nt-space-1) var(--nt-space-2);
  border: 0;
  border-radius: var(--nt-radius-s);
  background: transparent;
  color: var(--nt-accent);
  font: inherit;
  font-size: var(--nt-fs-caption);
  cursor: pointer;
}

.today-onboarding__adv-link:hover {
  text-decoration: underline;
}

.today-onboarding__adv-link:focus-visible {
  outline: var(--focus-ring);
  outline-offset: 2px;
}

@media (width <= 1100px) {
  .today-onboarding__steps {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .today-onboarding__quick-grid {
    grid-template-columns: 1fr;
  }
}

@media (width <= 640px) {
  .today-onboarding__steps {
    grid-template-columns: 1fr;
  }

  .today-onboarding__bar {
    width: 80px;
  }
}
</style>
