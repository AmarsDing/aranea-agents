<template>
  <div class="sys-speech-layout">
    <div class="sys-speech-grid">
      <!-- ASR Card -->
      <section class="sys-card">
        <header class="sys-card__head">
          <div class="sys-card__title-group">
            <q-icon name="hearing" size="18px" class="sys-card__icon" aria-hidden="true" />
            <h2 class="sys-card__title">{{ t('settingsPage.speech.asrTitle') }}</h2>
            <button type="button" class="app-hint-btn" :aria-label="t('settingsPage.helpAria')">
              <q-icon name="error_outline" size="15px" aria-hidden="true" />
              <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="340px">
                {{ t('settingsPage.speech.asrHint') }}
              </q-tooltip>
            </button>
          </div>
          <AppStatusChip :status="asrConfigured ? 'configured' : 'unconfigured'" />
        </header>

        <div class="sys-card__body">
          <div class="sys-form-2col">
            <q-select
              v-model="form.asr_driver"
              class="app-glass-control"
              dense
              outlined
              hide-bottom-space
              emit-value
              map-options
              :label="t('settingsPage.speech.driver')"
              :options="driverOptions"
            />
            <q-select
              v-model="form.asr_language"
              class="app-glass-control"
              dense
              outlined
              hide-bottom-space
              emit-value
              map-options
              :label="t('settingsPage.speech.language')"
              :options="languageOptions"
            />
            <q-input
              v-model="form.asr_endpoint"
              class="app-glass-control sys-span-full sys-mono-input"
              dense
              outlined
              hide-bottom-space
              :label="t('settingsPage.speech.endpoint')"
              placeholder="wss://openspeech.bytedance.com/api/v3/sauc/bigmodel"
            >
              <template #append>
                <button type="button" class="app-hint-btn" :aria-label="t('settingsPage.helpAria')">
                  <q-icon name="error_outline" size="15px" aria-hidden="true" />
                  <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="320px">
                    {{ t('settingsPage.speech.endpointHint') }}
                  </q-tooltip>
                </button>
              </template>
            </q-input>
            <q-input
              v-model="form.asr_resource_id"
              class="app-glass-control sys-span-full sys-mono-input"
              dense
              outlined
              hide-bottom-space
              :label="t('settingsPage.speech.resourceId')"
              placeholder="volc.bigasr.sauc.duration"
            />
          </div>

          <div class="sys-cred-box">
            <div class="sys-cred-box__head">
              <span class="sys-cred-box__label">
                {{ t('settingsPage.speech.authMode') }}
                <button type="button" class="app-hint-btn" :aria-label="t('settingsPage.helpAria')">
                  <q-icon name="error_outline" size="14px" aria-hidden="true" />
                  <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="340px">
                    {{ t('settingsPage.speech.apiKeyHint') }}
                  </q-tooltip>
                </button>
              </span>
              <div class="sys-seg" role="tablist">
                <button
                  type="button"
                  role="tab"
                  class="sys-seg__btn"
                  :class="{ 'is-active': asrAuthMode === 'apikey' }"
                  :aria-selected="asrAuthMode === 'apikey'"
                  @click="asrAuthMode = 'apikey'"
                >
                  {{ t('settingsPage.speech.authModeApiKey') }}
                </button>
                <button
                  type="button"
                  role="tab"
                  class="sys-seg__btn"
                  :class="{ 'is-active': asrAuthMode === 'legacy' }"
                  :aria-selected="asrAuthMode === 'legacy'"
                  @click="asrAuthMode = 'legacy'"
                >
                  {{ t('settingsPage.speech.authModeLegacy') }}
                </button>
              </div>
            </div>

            <q-input
              v-if="asrAuthMode === 'apikey'"
              v-model="form.asr_api_key"
              class="app-glass-control sys-mono-input"
              dense
              outlined
              hide-bottom-space
              :type="showAsrKey ? 'text' : 'password'"
              :label="t('settingsPage.speech.apiKey')"
              :placeholder="asrHasApiKey ? t('settingsPage.speech.apiKeySet') : t('settingsPage.speech.apiKeyEmpty')"
            >
              <template #append>
                <q-btn
                  flat
                  dense
                  round
                  size="sm"
                  :icon="showAsrKey ? 'visibility_off' : 'visibility'"
                  @click="showAsrKey = !showAsrKey"
                />
              </template>
            </q-input>

            <div v-else class="sys-form-2col">
              <q-input
                v-model="form.asr_app_key"
                class="app-glass-control sys-mono-input"
                dense
                outlined
                hide-bottom-space
                :type="showAsrKey ? 'text' : 'password'"
                :label="t('settingsPage.speech.appKey')"
                :placeholder="asrHasApiKey ? t('settingsPage.speech.apiKeySet') : t('settingsPage.speech.apiKeyEmpty')"
              />
              <q-input
                v-model="form.asr_access_key"
                class="app-glass-control sys-mono-input"
                dense
                outlined
                hide-bottom-space
                :type="showAsrKey ? 'text' : 'password'"
                :label="t('settingsPage.speech.accessKey')"
                :placeholder="asrHasApiKey ? t('settingsPage.speech.apiKeySet') : t('settingsPage.speech.apiKeyEmpty')"
              >
                <template #append>
                  <q-btn
                    flat
                    dense
                    round
                    size="sm"
                    :icon="showAsrKey ? 'visibility_off' : 'visibility'"
                    @click="showAsrKey = !showAsrKey"
                  />
                </template>
              </q-input>
            </div>
          </div>
        </div>
      </section>

      <!-- TTS Card -->
      <section class="sys-card">
        <header class="sys-card__head">
          <div class="sys-card__title-group">
            <q-icon name="record_voice_over" size="18px" class="sys-card__icon" aria-hidden="true" />
            <h2 class="sys-card__title">{{ t('settingsPage.speech.ttsTitle') }}</h2>
            <button type="button" class="app-hint-btn" :aria-label="t('settingsPage.helpAria')">
              <q-icon name="error_outline" size="15px" aria-hidden="true" />
              <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="340px">
                {{ t('settingsPage.speech.ttsHint') }}
              </q-tooltip>
            </button>
          </div>
          <AppStatusChip :status="ttsConfigured ? 'configured' : 'unconfigured'" />
        </header>

        <div class="sys-card__body">
          <div class="sys-form-2col">
            <q-select
              v-model="form.tts_driver"
              class="app-glass-control"
              dense
              outlined
              hide-bottom-space
              emit-value
              map-options
              :label="t('settingsPage.speech.driver')"
              :options="driverOptions"
            />
            <q-input
              v-model.number="form.tts_speed_ratio"
              class="app-glass-control"
              dense
              outlined
              hide-bottom-space
              type="number"
              min="0.5"
              max="2"
              step="0.05"
              :label="t('settingsPage.speech.speedRatio')"
              :rules="[(v) => (Number.isFinite(Number(v)) && Number(v) >= 0.5 && Number(v) <= 2) || '0.5–2.0']"
            >
              <template #append>
                <button type="button" class="app-hint-btn" :aria-label="t('settingsPage.helpAria')">
                  <q-icon name="error_outline" size="15px" aria-hidden="true" />
                  <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]">
                    {{ t('settingsPage.speech.speedRatioHint') }}
                  </q-tooltip>
                </button>
              </template>
            </q-input>
            <q-input
              v-model="form.tts_endpoint"
              class="app-glass-control sys-span-full sys-mono-input"
              dense
              outlined
              hide-bottom-space
              :label="t('settingsPage.speech.endpoint')"
              placeholder="wss://openspeech.bytedance.com/api/v3/tts/unidirectional/stream"
            >
              <template #append>
                <button type="button" class="app-hint-btn" :aria-label="t('settingsPage.helpAria')">
                  <q-icon name="error_outline" size="15px" aria-hidden="true" />
                  <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="320px">
                    {{ t('settingsPage.speech.endpointHint') }}
                  </q-tooltip>
                </button>
              </template>
            </q-input>
            <q-input
              v-model="form.tts_voice"
              class="app-glass-control sys-mono-input"
              dense
              outlined
              hide-bottom-space
              :label="t('settingsPage.speech.voice')"
              placeholder="zh_female_*"
            >
              <template #append>
                <button type="button" class="app-hint-btn" :aria-label="t('settingsPage.helpAria')">
                  <q-icon name="error_outline" size="15px" aria-hidden="true" />
                  <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="320px">
                    {{ t('settingsPage.speech.voiceHint') }}
                  </q-tooltip>
                </button>
              </template>
            </q-input>
            <q-input
              v-model="form.tts_resource_id"
              class="app-glass-control sys-mono-input"
              dense
              outlined
              hide-bottom-space
              :label="t('settingsPage.speech.resourceId')"
              placeholder="volc.service_type.10029"
            />
          </div>

          <div class="sys-cred-box">
            <div class="sys-cred-box__head">
              <span class="sys-cred-box__label">
                {{ t('settingsPage.speech.authMode') }}
                <button type="button" class="app-hint-btn" :aria-label="t('settingsPage.helpAria')">
                  <q-icon name="error_outline" size="14px" aria-hidden="true" />
                  <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="340px">
                    {{ t('settingsPage.speech.apiKeyHint') }}
                  </q-tooltip>
                </button>
              </span>
              <div class="sys-seg" role="tablist">
                <button
                  type="button"
                  role="tab"
                  class="sys-seg__btn"
                  :class="{ 'is-active': ttsAuthMode === 'apikey' }"
                  :aria-selected="ttsAuthMode === 'apikey'"
                  @click="ttsAuthMode = 'apikey'"
                >
                  {{ t('settingsPage.speech.authModeApiKey') }}
                </button>
                <button
                  type="button"
                  role="tab"
                  class="sys-seg__btn"
                  :class="{ 'is-active': ttsAuthMode === 'legacy' }"
                  :aria-selected="ttsAuthMode === 'legacy'"
                  @click="ttsAuthMode = 'legacy'"
                >
                  {{ t('settingsPage.speech.authModeLegacy') }}
                </button>
              </div>
            </div>

            <q-input
              v-if="ttsAuthMode === 'apikey'"
              v-model="form.tts_api_key"
              class="app-glass-control sys-mono-input"
              dense
              outlined
              hide-bottom-space
              :type="showTtsKey ? 'text' : 'password'"
              :label="t('settingsPage.speech.apiKey')"
              :placeholder="ttsHasApiKey ? t('settingsPage.speech.apiKeySet') : t('settingsPage.speech.apiKeyEmpty')"
            >
              <template #append>
                <q-btn
                  flat
                  dense
                  round
                  size="sm"
                  :icon="showTtsKey ? 'visibility_off' : 'visibility'"
                  @click="showTtsKey = !showTtsKey"
                />
              </template>
            </q-input>

            <div v-else class="sys-form-2col">
              <q-input
                v-model="form.tts_app_key"
                class="app-glass-control sys-mono-input"
                dense
                outlined
                hide-bottom-space
                :type="showTtsKey ? 'text' : 'password'"
                :label="t('settingsPage.speech.appKey')"
                :placeholder="ttsHasApiKey ? t('settingsPage.speech.apiKeySet') : t('settingsPage.speech.apiKeyEmpty')"
              />
              <q-input
                v-model="form.tts_access_key"
                class="app-glass-control sys-mono-input"
                dense
                outlined
                hide-bottom-space
                :type="showTtsKey ? 'text' : 'password'"
                :label="t('settingsPage.speech.accessKey')"
                :placeholder="ttsHasApiKey ? t('settingsPage.speech.apiKeySet') : t('settingsPage.speech.apiKeyEmpty')"
              >
                <template #append>
                  <q-btn
                    flat
                    dense
                    round
                    size="sm"
                    :icon="showTtsKey ? 'visibility_off' : 'visibility'"
                    @click="showTtsKey = !showTtsKey"
                  />
                </template>
              </q-input>
            </div>
          </div>
        </div>
      </section>
    </div>

    <!-- Archive compact row -->
    <section class="sys-card sys-card--inline">
      <div class="sys-card__title-group">
        <q-icon name="graphic_eq" size="18px" class="sys-card__icon" aria-hidden="true" />
        <h2 class="sys-card__title">{{ t('settingsPage.speech.archiveTitle') }}</h2>
        <button type="button" class="app-hint-btn" :aria-label="t('settingsPage.helpAria')">
          <q-icon name="error_outline" size="15px" aria-hidden="true" />
          <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="360px">
            {{ t('settingsPage.speech.archiveHint') }}
          </q-tooltip>
        </button>
      </div>
      <div class="sys-inline-control">
        <q-toggle v-model="form.archive_user_audio" dense :label="t('settingsPage.speech.archiveToggle')" />
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { ref } from 'vue';
import { useI18n } from 'vue-i18n';
import AppStatusChip from '../common/AppStatusChip.vue';
import {
  SPEECH_ASR_LANGUAGE_OPTIONS,
  SPEECH_DRIVER_OPTIONS,
  type SpeechFormState,
} from '../../features/system-settings/speech';

const form = defineModel<SpeechFormState>('form', { required: true });

defineProps<{
  asrConfigured?: boolean;
  asrHasApiKey?: boolean;
  ttsConfigured?: boolean;
  ttsHasApiKey?: boolean;
}>();

const { t } = useI18n();
const driverOptions = SPEECH_DRIVER_OPTIONS;
const languageOptions = SPEECH_ASR_LANGUAGE_OPTIONS;

const asrAuthMode = ref<'apikey' | 'legacy'>('apikey');
const ttsAuthMode = ref<'apikey' | 'legacy'>('apikey');
const showAsrKey = ref(false);
const showTtsKey = ref(false);
</script>
