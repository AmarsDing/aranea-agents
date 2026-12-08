<template>
  <div class="monitor-log-stream-panel">
    <FlowLogStream
      v-if="subTab === 'flow'"
      :sub-tab="subTab"
      @update:sub-tab="$emit('update:subTab', $event)"
      @clear="$emit('clearFlow')"
      @open-trace="$emit('openTrace', $event)"
      @notify="$emit('notify', $event)"
    />
    <ProcessLogStream
      v-else
      :sub-tab="subTab"
      @update:sub-tab="$emit('update:subTab', $event)"
      @notify="$emit('notify', $event)"
    />
  </div>
</template>

<script setup lang="ts">
import FlowLogStream from './FlowLogStream.vue';
import ProcessLogStream from './ProcessLogStream.vue';

defineProps<{
  subTab: 'flow' | 'process';
}>();

defineEmits<{
  'update:subTab': [value: 'flow' | 'process'];
  clearFlow: [];
  openTrace: [traceId: string];
  notify: [payload: { message: string; type: 'positive' | 'negative' | 'warning' }];
}>();
</script>
