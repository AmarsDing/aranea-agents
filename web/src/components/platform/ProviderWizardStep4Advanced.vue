<template>
  <div class="provider-wizard-panel pm-adv">
    <div class="pm-adv__toggles">
      <div class="pm-adv__tile">
        <q-toggle
          v-model="providerForm.enable_token_tailoring"
          dense
          :label="t('resourceManager.advanced.tokenTailoring')"
        />
        <q-icon name="help_outline" size="15px" class="pm-adv__tip-icon" aria-hidden="true" />
        <q-tooltip>{{ t('resourceManager.advanced.tokenTailoringTip') }}</q-tooltip>
      </div>

      <div v-if="providerForm.provider_type === 'openai'" class="pm-adv__tile">
        <q-toggle v-model="providerForm.optimize_for_cache" dense :label="t('resourceManager.advanced.promptCache')" />
        <q-icon name="help_outline" size="15px" class="pm-adv__tip-icon" aria-hidden="true" />
        <q-tooltip>{{ t('resourceManager.advanced.promptCacheTip') }}</q-tooltip>
      </div>

      <div v-if="providerForm.provider_type === 'openai' && providerForm.variant === 'deepseek'" class="pm-adv__tile">
        <q-toggle
          v-model="providerForm.reasoning_backfill"
          dense
          :label="t('resourceManager.advanced.reasoningBackfill')"
        />
        <q-icon name="help_outline" size="15px" class="pm-adv__tip-icon" aria-hidden="true" />
        <q-tooltip>{{ t('resourceManager.advanced.reasoningBackfillTip') }}</q-tooltip>
      </div>

      <div v-if="['openai', 'anthropic'].includes(providerForm.provider_type)" class="pm-adv__tile">
        <q-toggle
          v-model="providerForm.show_tool_call_delta"
          dense
          :label="t('resourceManager.advanced.toolCallDelta')"
        />
        <q-icon name="help_outline" size="15px" class="pm-adv__tip-icon" aria-hidden="true" />
        <q-tooltip>{{ t('resourceManager.advanced.toolCallDeltaTip') }}</q-tooltip>
      </div>
    </div>

    <div class="pm-adv__limits">
      <q-input
        v-model.number="providerForm.rate_limit_rpm"
        dense
        outlined
        type="number"
        min="0"
        :label="t('resourceManager.advanced.rateLimitRpm')"
      >
        <q-tooltip>{{ t('resourceManager.advanced.rateLimitRpmTip') }}</q-tooltip>
      </q-input>

      <q-input
        v-if="providerForm.provider_type === 'ollama'"
        v-model.number="providerForm.keep_alive_minutes"
        dense
        outlined
        type="number"
        min="0"
        :label="t('resourceManager.advanced.keepAliveMinutes')"
      >
        <q-tooltip>{{ t('resourceManager.advanced.keepAliveMinutesTip') }}</q-tooltip>
      </q-input>
    </div>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n';
import type { ProviderForm } from '../../features/platform/types';

const { t } = useI18n();
const providerForm = defineModel<ProviderForm>('providerForm', { required: true });
</script>

<style scoped>
.pm-adv {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-4);
}

.pm-adv__toggles {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: var(--nt-space-3);
}

.pm-adv__tile {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--nt-space-2);
  min-height: 44px;
  padding: var(--nt-space-2) var(--nt-space-3);
  border-radius: var(--nt-radius-m);
  background: var(--nt-tile-bg);
  border: 1px solid var(--nt-border-0);
  transition:
    background-color var(--nt-transition),
    border-color var(--nt-transition);
}

.pm-adv__tile:hover {
  background: var(--nt-tile-hover);
  border-color: var(--nt-border-1);
}

.pm-adv__tip-icon {
  flex-shrink: 0;
  color: var(--nt-text-3);
}

.pm-adv__limits {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: var(--nt-space-3);
}

@media (width <= 640px) {
  .pm-adv__toggles,
  .pm-adv__limits {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
