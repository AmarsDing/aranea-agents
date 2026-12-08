<template>
  <span v-if="badgeConfig" class="kind-badge" :class="`kind-badge--${badgeConfig.tone}`">
    {{ badgeConfig.label }}
  </span>
</template>

<script setup lang="ts">
import { computed } from 'vue';

const props = defineProps<{
  kind?: string;
}>();

const kindMap: Record<string, { label: string; tone: string }> = {
  system_builtin: { label: '内置', tone: 'builtin' },
  ecosystem_preset: { label: '预设', tone: 'preset' },
  marketplace: { label: '商城', tone: 'marketplace' },
  certified: { label: '认证', tone: 'certified' },
};

const badgeConfig = computed(() => (props.kind ? (kindMap[props.kind] ?? null) : null));
</script>

<style scoped lang="sass">
.kind-badge
  display: inline-flex
  align-items: center
  height: 22px
  padding: 0 var(--nt-space-2)
  border: 1px solid var(--nt-border-1)
  border-radius: var(--nt-radius-pill)
  font-size: var(--nt-fs-micro)
  font-weight: 600
  line-height: 1
  white-space: nowrap

.kind-badge--builtin
  border-color: color-mix(in srgb, var(--nt-accent) 34%, transparent)
  background: var(--nt-accent-soft)
  color: var(--nt-accent)

.kind-badge--preset
  border-color: color-mix(in srgb, var(--nt-accent-2) 38%, transparent)
  background: color-mix(in srgb, var(--nt-accent-2) 12%, transparent)
  color: var(--nt-accent-2)

.kind-badge--marketplace
  border-color: color-mix(in srgb, var(--nt-ai) 38%, transparent)
  background: color-mix(in srgb, var(--nt-ai) 12%, transparent)
  color: var(--nt-ai)

.kind-badge--certified
  border-color: color-mix(in srgb, var(--nt-warn) 38%, transparent)
  background: color-mix(in srgb, var(--nt-warn) 12%, transparent)
  color: var(--nt-warn)
</style>
