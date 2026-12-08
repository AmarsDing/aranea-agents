<template>
  <AppDialog
    :model-value="modelValue"
    :title="t('cap.mcp.hubConnect.title')"
    :subtitle="t('cap.mcp.hubConnect.subtitle')"
    icon="share"
    size="md"
    @update:model-value="$emit('update:modelValue', $event)"
  >
    <div class="hub-connect">
      <div class="cap-seg" role="tablist" :aria-label="t('cap.mcp.hubConnect.endpointLabel')">
        <button
          type="button"
          role="tab"
          :aria-selected="mode === 'hub'"
          :aria-pressed="mode === 'hub'"
          @click="mode = 'hub'"
        >
          {{ t('cap.mcp.hubConnect.tabHub') }}
        </button>
        <button
          type="button"
          role="tab"
          :aria-selected="mode === 'control-plane'"
          :aria-pressed="mode === 'control-plane'"
          @click="mode = 'control-plane'"
        >
          {{ t('cap.mcp.hubConnect.tabControlPlane') }}
        </button>
      </div>

      <p class="hub-connect__desc">
        {{ mode === 'hub' ? t('cap.mcp.hubConnect.hubDesc') : t('cap.mcp.hubConnect.controlPlaneDesc') }}
      </p>

      <div class="hub-connect__url cap-mono">
        <span>{{ endpointUrl }}</span>
        <q-btn
          flat
          dense
          round
          size="sm"
          icon="content_copy"
          :aria-label="t('cap.mcp.drawer.copy')"
          @click="copyText(endpointUrl)"
        />
      </div>

      <div class="hub-connect__snippet">
        <div class="hub-connect__snippet-head">
          <span>{{ t('cap.mcp.hubConnect.snippetLabel') }}</span>
          <q-btn
            flat
            dense
            no-caps
            size="sm"
            color="primary"
            icon="content_copy"
            :label="t('cap.mcp.drawer.copy')"
            @click="copyText(snippet)"
          />
        </div>
        <pre class="hub-connect__code cap-mono">{{ snippet }}</pre>
      </div>
    </div>

    <template #actions>
      <q-space />
      <q-btn flat rounded no-caps :label="t('domains.mcpForm.close')" @click="$emit('update:modelValue', false)" />
    </template>
  </AppDialog>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue';
import { useQuasar } from 'quasar';
import { useI18n } from 'vue-i18n';
import AppDialog from '../../components/common/AppDialog.vue';
import { buildAraneaHubExportConfig } from './importers';

defineProps<{ modelValue: boolean }>();
defineEmits<{ 'update:modelValue': [value: boolean] }>();

const { t } = useI18n();
const $q = useQuasar();
const mode = ref<'hub' | 'control-plane'>('hub');

const origin = computed(() => (typeof window !== 'undefined' ? window.location.origin : 'http://127.0.0.1:8810'));
const endpointUrl = computed(() => (mode.value === 'hub' ? `${origin.value}/mcp/hub/` : `${origin.value}/mcp`));
const snippet = computed(() => buildAraneaHubExportConfig(origin.value, mode.value));

async function copyText(text: string) {
  try {
    await navigator.clipboard.writeText(text);
    $q.notify({ type: 'positive', message: t('cap.mcp.drawer.copiedJson'), timeout: 1800 });
  } catch {
    $q.notify({ type: 'warning', message: t('cap.mcp.drawer.copyFailed') });
  }
}
</script>

<style scoped lang="sass">
.hub-connect
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)

.hub-connect__desc
  margin: 0
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  line-height: 1.5

.hub-connect__url
  display: flex
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-2)
  padding: var(--nt-space-2) var(--nt-space-3)
  border-radius: var(--nt-radius-s)
  border: 1px solid var(--nt-border-1)
  background: var(--nt-data-inset)
  color: var(--nt-accent)
  font-size: var(--nt-fs-caption)

.hub-connect__snippet
  display: flex
  flex-direction: column
  gap: var(--nt-space-1)

.hub-connect__snippet-head
  display: flex
  align-items: center
  justify-content: space-between
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  font-weight: 600

.hub-connect__code
  margin: 0
  padding: var(--nt-space-3)
  border-radius: var(--nt-radius-m)
  border: 1px solid var(--nt-border-1)
  background: var(--nt-data-inset)
  color: var(--nt-text-1)
  font-size: var(--nt-fs-micro)
  line-height: 1.5
  overflow-x: auto
</style>
