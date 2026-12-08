<template>
  <div class="fleet-local-preview">
    <form class="fleet-local-preview__bar" @submit.prevent="show">
      <q-input v-model="address" type="url" dense outlined :label="$t('fleet.workspacePreview.address')" />
      <q-btn type="submit" unelevated no-caps color="primary" :label="$t('fleet.workspacePreview.show')" />
      <q-btn v-if="url" flat no-caps :href="url" target="_blank" rel="noopener noreferrer" :label="$t('fleet.workspacePreview.newTab')" />
    </form>
    <p v-if="invalid" role="alert" class="text-negative">{{ $t('fleet.workspacePreview.invalid') }}</p>
    <p v-else-if="!url">{{ $t('fleet.workspacePreview.hint') }}</p>
    <iframe v-if="url && active" :key="revision" :src="url" :title="$t('fleet.workspacePreview.title')" sandbox="allow-scripts allow-forms" referrerpolicy="no-referrer" />
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useFleet } from '../useFleet';

const props = defineProps<{ workspaceId: string; active: boolean }>();
const { state } = useFleet();
const url = computed(() => state.previewURLs.get(props.workspaceId));
const address = ref(url.value ?? '');
const invalid = ref(false);
const revision = ref(0);

function show() {
  let target: URL;
  try {
    target = new URL(address.value.trim());
  } catch {
    invalid.value = true;
    return;
  }
  if (!['http:', 'https:'].includes(target.protocol) || !['localhost', '127.0.0.1', '[::1]'].includes(target.hostname) ||
      target.username || target.password || target.origin === window.location.origin) {
    invalid.value = true;
    return;
  }
  invalid.value = false;
  state.previewURLs.set(props.workspaceId, target.href);
  revision.value++;
}

watch(() => props.workspaceId, () => {
  invalid.value = false;
  address.value = url.value ?? '';
});
</script>

<style scoped lang="sass">
.fleet-local-preview
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)
  height: 100%
  padding: var(--nt-space-3)
  color: var(--nt-text-1)
  p
    margin: 0
  iframe
    flex: 1
    width: 100%
    border: 1px solid var(--nt-border-1)
    border-radius: var(--nt-radius-m)
    background: var(--nt-bg-1)
.fleet-local-preview__bar
  display: flex
  flex-wrap: wrap
  gap: var(--nt-space-2)
  .q-field
    flex: 1 1 20ch
</style>
