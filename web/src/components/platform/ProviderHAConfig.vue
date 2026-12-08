<template>
  <div class="pm-ha">
    <div class="pm-ha__top">
      <q-select
        :model-value="modelValue.haMode"
        :options="haModeOptions"
        :label="t('resourceManager.ha.modeLabel')"
        emit-value
        map-options
        options-dense
        outlined
        dense
        @update:model-value="updateField('haMode', ($event ?? '') as ProviderHAForm['haMode'])"
      >
        <q-tooltip>{{ t('resourceManager.ha.modeTip') }}</q-tooltip>
      </q-select>

      <q-input
        v-if="modelValue.haMode === 'hedge'"
        :model-value="modelValue.haHedgeDelayMs"
        type="number"
        min="0"
        :label="t('resourceManager.ha.hedgeDelay')"
        suffix="ms"
        dense
        outlined
        @update:model-value="updateField('haHedgeDelayMs', Number($event ?? 0))"
      >
        <q-tooltip>{{ t('resourceManager.ha.hedgeDelayTip') }}</q-tooltip>
      </q-input>
    </div>

    <template v-if="modelValue.haMode">
      <div v-for="(candidate, idx) in modelValue.haCandidates" :key="idx" class="pm-ha__candidate">
        <q-input
          :model-value="candidate.name"
          :label="t('resourceManager.ha.candidateModel')"
          dense
          outlined
          @update:model-value="updateCandidate(idx, 'name', String($event ?? ''))"
        />
        <q-select
          :model-value="candidate.providerType"
          :options="providerTypeOptions"
          :label="t('resourceManager.ha.candidateProtocol')"
          emit-value
          map-options
          options-dense
          dense
          outlined
          @update:model-value="updateCandidate(idx, 'providerType', String($event ?? ''))"
        />
        <q-input
          :model-value="candidate.baseUrl"
          :label="t('resourceManager.ha.candidateBaseUrl')"
          dense
          outlined
          @update:model-value="updateCandidate(idx, 'baseUrl', String($event ?? ''))"
        />
        <q-input
          :model-value="candidate.apiKey"
          :label="t('resourceManager.ha.candidateApiKey')"
          :type="isCandidateKeyVisible(idx) ? 'text' : 'password'"
          dense
          outlined
          @update:model-value="updateCandidate(idx, 'apiKey', String($event ?? ''))"
        >
          <template #append>
            <q-btn
              flat
              dense
              round
              class="pwd-vis-toggle"
              :icon="isCandidateKeyVisible(idx) ? 'visibility_off' : 'visibility'"
              :aria-label="
                isCandidateKeyVisible(idx)
                  ? t('resourceManager.connect.hideApiKey')
                  : t('resourceManager.connect.showApiKey')
              "
              @click="toggleCandidateKeyVisibility(idx)"
            />
          </template>
        </q-input>
        <q-btn
          flat
          round
          dense
          icon="close"
          color="negative"
          :aria-label="t('resourceManager.ha.removeCandidate')"
          @click="removeCandidate(idx)"
        >
          <q-tooltip>{{ t('resourceManager.ha.removeCandidate') }}</q-tooltip>
        </q-btn>
      </div>

      <div class="pm-ha__actions">
        <q-btn
          flat
          dense
          no-caps
          color="primary"
          icon="add"
          :label="t('resourceManager.ha.addCandidate')"
          @click="addCandidate"
        >
          <q-tooltip>{{ t('resourceManager.ha.addCandidateTip') }}</q-tooltip>
        </q-btn>
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, reactive } from 'vue';
import { useI18n } from 'vue-i18n';
import type { HACandidateForm, ProviderHAForm } from '../../features/platform/types';

const { t } = useI18n();

const props = defineProps<{
  modelValue: ProviderHAForm;
  providerTypeOptions: { label: string; value: string }[];
}>();

const emit = defineEmits<{
  'update:modelValue': [value: ProviderHAForm];
}>();

const haModeOptions = computed(() => [
  { label: t('resourceManager.ha.modeOff'), value: '' },
  { label: t('resourceManager.ha.modeFailover'), value: 'failover' },
  { label: t('resourceManager.ha.modeHedge'), value: 'hedge' },
]);

function updateField<K extends keyof ProviderHAForm>(key: K, value: ProviderHAForm[K]) {
  emit('update:modelValue', { ...props.modelValue, [key]: value });
}

function updateCandidate(idx: number, key: keyof HACandidateForm, value: string) {
  const next = props.modelValue.haCandidates.map((item, i) => (i === idx ? { ...item, [key]: value } : item));
  updateField('haCandidates', next);
}

function addCandidate() {
  updateField('haCandidates', [
    ...props.modelValue.haCandidates,
    { name: '', providerType: 'openai', baseUrl: '', apiKey: '' },
  ]);
}

function removeCandidate(idx: number) {
  updateField(
    'haCandidates',
    props.modelValue.haCandidates.filter((_, i) => i !== idx),
  );
  Object.keys(visibleCandidateKeys).forEach((k) => {
    delete visibleCandidateKeys[Number(k)];
  });
}

const visibleCandidateKeys = reactive<Record<number, boolean>>({});

function isCandidateKeyVisible(idx: number): boolean {
  return Boolean(visibleCandidateKeys[idx]);
}

function toggleCandidateKeyVisibility(idx: number) {
  visibleCandidateKeys[idx] = !visibleCandidateKeys[idx];
}
</script>

<style scoped>
.pm-ha {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-3);
}

.pm-ha__top {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: var(--nt-space-3);
}

.pm-ha__candidate {
  display: grid;
  grid-template-columns: minmax(0, 1.2fr) minmax(0, 1fr) minmax(0, 1.5fr) minmax(0, 1.2fr) auto;
  gap: var(--nt-space-2);
  align-items: center;
  padding: var(--nt-space-2) var(--nt-space-3);
  border-radius: var(--nt-radius-m);
  background: var(--nt-tile-bg);
  border: 1px solid var(--nt-border-0);
}

.pm-ha__actions {
  display: flex;
  justify-content: flex-start;
}

@media (width <= 768px) {
  .pm-ha__top,
  .pm-ha__candidate {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
