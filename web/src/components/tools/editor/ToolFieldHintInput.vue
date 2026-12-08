<template>
  <q-input
    :model-value="modelValue"
    dense
    outlined
    :label="label"
    :disable="disable"
    :class="{ 'cap-mono': mono }"
    @update:model-value="$emit('update:modelValue', String($event ?? ''))"
  >
    <template v-if="hint" #append>
      <button type="button" class="app-hint-btn" :aria-label="`${label}说明`" @click.stop>
        <q-icon name="error_outline" size="14px" aria-hidden="true" />
        <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="320px">
          {{ hint }}
        </q-tooltip>
      </button>
    </template>
  </q-input>
</template>

<script setup lang="ts">
defineProps<{
  modelValue: string;
  label: string;
  hint?: string;
  disable?: boolean;
  mono?: boolean;
}>();

defineEmits<{ 'update:modelValue': [value: string] }>();
</script>
