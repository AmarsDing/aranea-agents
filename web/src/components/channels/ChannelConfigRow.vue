<template>
  <div
    class="ch-field"
    :class="{
      'ch-field--full': fullWidth,
      'ch-field--toggle': inline,
    }"
  >
    <div class="ch-field__head">
      <div class="ch-field__label-group">
        <label class="ch-field__label" :for="inputId">{{ label }}</label>
        <button v-if="help" type="button" class="app-hint-btn" :aria-label="helpAriaLabel">
          <q-icon name="error_outline" size="15px" aria-hidden="true" />
          <q-tooltip max-width="340px" anchor="top middle" self="bottom middle" :offset="[0, 6]">
            <div class="app-field-help-tooltip">
              <div>{{ help.description }}</div>
              <div v-if="help.example" class="app-field-help-tooltip__example">
                {{ helpExamplePrefix }}{{ help.example }}
              </div>
            </div>
          </q-tooltip>
        </button>
      </div>
      <span v-if="status" class="ch-field__status" :class="resolvedTone && `ch-field__status--${resolvedTone}`">
        {{ status }}
      </span>
    </div>
    <div class="ch-field__control">
      <slot />
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import type { ChannelFieldHelp } from '../../domain/channel';

export type { ChannelFieldHelp };

const props = withDefaults(
  defineProps<{
    label: string;
    status?: string;
    statusTone?: 'required' | 'configured' | 'pending' | 'info' | '';
    fieldKey?: string;
    help?: ChannelFieldHelp;
    fullWidth?: boolean;
    inline?: boolean;
  }>(),
  {
    status: '',
    statusTone: '',
    fieldKey: '',
    help: undefined,
    fullWidth: false,
    inline: false,
  },
);

const { t } = useI18n();

const inputId = computed(() => (props.fieldKey ? `channel-field-${props.fieldKey}` : undefined));
const helpAriaLabel = computed(() => t('channelEditor.fieldHelpAria'));
const helpExamplePrefix = computed(() => t('channelEditor.fieldHelpExamplePrefix'));
const resolvedTone = computed(() => props.statusTone);
</script>
