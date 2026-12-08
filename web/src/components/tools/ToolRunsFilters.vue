<template>
  <div class="cap-bar" role="search">
    <q-input
      :model-value="toolKey"
      dense
      outlined
      clearable
      debounce="350"
      label="Tool Key"
      @update:model-value="onToolKey($event)"
    />
    <q-input
      :model-value="agentId"
      dense
      outlined
      clearable
      debounce="350"
      label="Agent ID"
      @update:model-value="onAgentId($event)"
    />
    <q-input
      :model-value="sessionId"
      dense
      outlined
      clearable
      debounce="350"
      label="Session ID"
      @update:model-value="onSessionId($event)"
    />
    <q-select
      :model-value="status"
      dense
      outlined
      clearable
      emit-value
      map-options
      options-dense
      :label="$t('toolsPage.filters.status')"
      :options="statusOptions"
      @update:model-value="onStatus($event)"
    />
    <q-input
      :model-value="from"
      dense
      outlined
      clearable
      :label="$t('toolsPage.filters.fromIso')"
      @update:model-value="onFrom($event)"
    />
    <q-toggle
      :model-value="hasError"
      dense
      color="negative"
      :label="$t('toolsPage.filters.errorOnly')"
      @update:model-value="onHasError($event)"
    >
      <q-tooltip>{{ $t('toolsPage.filters.errorOnlyTip') }}</q-tooltip>
    </q-toggle>
    <q-btn
      v-if="filtersActive"
      flat
      dense
      round
      icon="filter_alt_off"
      :aria-label="$t('cap.common.reset')"
      @click="$emit('reset')"
    >
      <q-tooltip>{{ $t('cap.common.reset') }}</q-tooltip>
    </q-btn>
    <span class="cap-bar__spacer" />
    <div class="cap-bar__actions">
      <q-btn
        flat
        dense
        round
        icon="refresh"
        :aria-label="$t('cap.common.refresh')"
        :loading="loading"
        @click="$emit('refresh')"
      >
        <q-tooltip>{{ $t('cap.common.refresh') }}</q-tooltip>
      </q-btn>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue';

const props = defineProps<{
  toolKey: string | null;
  agentId: string | null;
  sessionId: string | null;
  status: string | null;
  hasError: boolean;
  from: string | null;
  statusOptions: { label: string; value: string }[];
  loading?: boolean;
}>();

const emit = defineEmits<{
  'update:toolKey': [v: string | null];
  'update:agentId': [v: string | null];
  'update:sessionId': [v: string | null];
  'update:status': [v: string | null];
  'update:hasError': [v: boolean];
  'update:from': [v: string | null];
  reset: [];
  refresh: [];
}>();

const filtersActive = computed(() =>
  Boolean(props.toolKey || props.agentId || props.sessionId || props.status || props.from || props.hasError),
);

const onToolKey = (v: string | number | null) => emit('update:toolKey', v == null ? null : String(v));
const onAgentId = (v: string | number | null) => emit('update:agentId', v == null ? null : String(v));
const onSessionId = (v: string | number | null) => emit('update:sessionId', v == null ? null : String(v));
const onStatus = (v: string | number | null) => emit('update:status', v == null ? null : String(v));
const onHasError = (v: boolean) => emit('update:hasError', Boolean(v));
const onFrom = (v: string | number | null) => emit('update:from', v == null ? null : String(v));
</script>
