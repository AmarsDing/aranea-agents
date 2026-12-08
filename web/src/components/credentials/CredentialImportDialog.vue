<template>
  <AppDialog
    :model-value="open"
    persistent
    position="standard"
    size="md"
    icon="upload_file"
    :title="t('credentialsPage.importTitle')"
    :subtitle="t('connect.credentials.importer.subtitle')"
    :loading="importing"
    @update:model-value="emit('update:open', $event)"
  >
    <div class="cred-import">
      <!-- 文件拖拽 / 选择区 -->
      <div
        class="cred-import__drop"
        :class="{ 'cred-import__drop--drag': dragging }"
        @dragover.prevent="dragging = true"
        @dragleave.prevent="dragging = false"
        @drop.prevent="onDropFile"
      >
        <span class="cred-import__drop-icon" aria-hidden="true">
          <q-icon name="upload_file" size="20px" />
        </span>
        <div class="cred-import__drop-copy">
          <span class="cred-import__drop-title">
            {{
              loadedFileName
                ? t('connect.credentials.importer.fileLoaded', { name: loadedFileName })
                : t('connect.credentials.importer.dropTitle')
            }}
          </span>
          <span class="cred-import__drop-sub">{{ t('connect.credentials.importer.dropSub') }}</span>
        </div>
        <input
          ref="fileInputRef"
          type="file"
          accept=".json,application/json"
          class="cred-import__file-input"
          @change="onFilePicked"
        />
        <q-btn
          flat
          dense
          no-caps
          size="sm"
          icon="folder_open"
          :label="t('connect.credentials.importer.chooseFile')"
          :disable="importing"
          @click="fileInputRef?.click()"
        />
      </div>

      <!-- JSON 内容区 -->
      <div class="cred-import__field">
        <div class="cred-import__label-row">
          <label class="cred-import__label" for="cred-import-json">{{ t('credentialsPage.importJsonLabel') }}</label>
          <button type="button" class="app-hint-btn" :aria-label="t('credentialsPage.importHint')">
            <q-icon name="error_outline" size="14px" aria-hidden="true" />
            <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="320px">
              {{ t('credentialsPage.importHint') }}
            </q-tooltip>
          </button>
          <span class="cred-import__spacer" />
          <q-btn
            v-if="modelValue.trim()"
            flat
            dense
            no-caps
            size="xs"
            icon="delete_sweep"
            :label="t('connect.credentials.importer.clearJson')"
            :disable="importing"
            @click="clearContent"
          />
        </div>
        <q-input
          id="cred-import-json"
          :model-value="modelValue"
          dense
          outlined
          type="textarea"
          :rows="6"
          class="cx-num cred-import__textarea"
          spellcheck="false"
          :disable="importing"
          hide-bottom-space
          @update:model-value="onTextChange(String($event ?? ''))"
        />
      </div>

      <!-- 实时本地预解析结果 -->
      <div v-if="preview.state === 'invalid'" class="cred-import__status cred-import__status--danger" role="alert">
        <q-icon name="error_outline" size="16px" aria-hidden="true" />
        <span>{{ t('connect.credentials.importer.previewInvalid') }}</span>
      </div>
      <div
        v-else-if="preview.state === 'ready' && preview.loginCount === 0"
        class="cred-import__status cred-import__status--warn"
        role="status"
      >
        <q-icon name="info_outline" size="16px" aria-hidden="true" />
        <span>{{ t('connect.credentials.importer.previewNoLogin', { total: preview.totalItems }) }}</span>
      </div>
      <div v-else-if="preview.state === 'ready'" class="cred-import__status cred-import__status--ok" role="status">
        <q-icon name="check_circle_outline" size="16px" aria-hidden="true" />
        <div class="cred-import__status-copy">
          <span>
            {{
              t('connect.credentials.importer.previewReady', { login: preview.loginCount, total: preview.totalItems })
            }}
          </span>
          <span v-if="preview.sampleSites.length" class="cred-import__sites cx-num">
            {{ t('connect.credentials.importer.previewSites', { sites: preview.sampleSites.join(', ') }) }}
            <template v-if="preview.extraSiteCount > 0">
              {{ t('connect.credentials.importer.previewMoreSites', { count: preview.extraSiteCount }) }}
            </template>
          </span>
        </div>
      </div>
    </div>

    <template #actions>
      <q-btn
        flat
        no-caps
        :label="t('credentialsPage.btnCancel')"
        :disable="importing"
        @click="emit('update:open', false)"
      />
      <q-btn
        color="primary"
        unelevated
        no-caps
        icon="upload_file"
        :label="runLabel"
        :loading="importing"
        @click="emit('run')"
      />
    </template>
  </AppDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import AppDialog from '../common/AppDialog.vue';
import { parseBitwardenPreview } from '../../features/credentials/credentialUi';

const props = defineProps<{
  open: boolean;
  modelValue: string;
  importing?: boolean;
}>();

const emit = defineEmits<{
  'update:open': [value: boolean];
  'update:modelValue': [value: string];
  run: [];
}>();

const { t } = useI18n();
const fileInputRef = ref<HTMLInputElement | null>(null);
const dragging = ref(false);
const loadedFileName = ref('');

const preview = computed(() => parseBitwardenPreview(props.modelValue));
const runLabel = computed(() => {
  if (preview.value.state === 'ready' && preview.value.loginCount > 0) {
    return t('connect.credentials.importer.btnRunCount', { count: preview.value.loginCount });
  }
  return t('credentialsPage.btnImportRun');
});

function onTextChange(val: string) {
  loadedFileName.value = '';
  emit('update:modelValue', val);
}

function clearContent() {
  loadedFileName.value = '';
  emit('update:modelValue', '');
  if (fileInputRef.value) fileInputRef.value.value = '';
}

async function readFile(file: File) {
  try {
    const text = await file.text();
    loadedFileName.value = file.name;
    emit('update:modelValue', text);
  } catch {
    // 忽略读取异常
  }
}

function onFilePicked(e: Event) {
  const input = e.target as HTMLInputElement;
  const file = input.files?.[0];
  if (file) void readFile(file);
}

function onDropFile(e: DragEvent) {
  dragging.value = false;
  const file = e.dataTransfer?.files?.[0];
  if (file) void readFile(file);
}

watch(
  () => props.open,
  (open) => {
    if (!open) {
      dragging.value = false;
      loadedFileName.value = '';
    }
  },
);
</script>

<style scoped lang="sass">
.cred-import
  display: flex
  flex-direction: column
  gap: var(--nt-space-4)

.cred-import__drop
  display: flex
  align-items: center
  gap: var(--nt-space-3)
  padding: var(--nt-space-3) var(--nt-space-4)
  background: var(--nt-tile-bg)
  border: 1px dashed var(--nt-border-2)
  border-radius: var(--nt-radius-m)
  transition: border-color var(--nt-transition), background-color var(--nt-transition)

.cred-import__drop--drag
  border-color: var(--nt-accent)
  background: var(--nt-accent-soft)

.cred-import__drop-icon
  display: inline-flex
  flex: none
  align-items: center
  justify-content: center
  width: 32px
  height: 32px
  border-radius: var(--nt-radius-m)
  background: var(--nt-accent-soft)
  color: var(--nt-accent)

.cred-import__drop-copy
  display: flex
  flex: 1 1 auto
  flex-direction: column
  gap: calc(var(--nt-space-1) / 2)
  min-width: 0

.cred-import__drop-title
  color: var(--nt-text-0)
  font-size: var(--nt-fs-caption)
  font-weight: 500
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap

.cred-import__drop-sub
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)

.cred-import__file-input
  display: none

.cred-import__field
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)

.cred-import__label-row
  display: flex
  align-items: center
  gap: var(--nt-space-1)

.cred-import__label
  color: var(--nt-text-1)
  font-size: var(--nt-fs-caption)
  font-weight: 500

.cred-import__spacer
  flex: 1 1 auto

.cred-import__textarea :deep(textarea)
  max-height: 240px

.cred-import__status
  display: flex
  align-items: flex-start
  gap: var(--nt-space-2)
  padding: var(--nt-space-2) var(--nt-space-3)
  border-radius: var(--nt-radius-m)
  font-size: var(--nt-fs-caption)
  line-height: 1.5

.cred-import__status--ok
  background: color-mix(in srgb, var(--nt-success) 10%, transparent)
  border: 1px solid color-mix(in srgb, var(--nt-success) 34%, transparent)
  color: var(--nt-success)

.cred-import__status--warn
  background: color-mix(in srgb, var(--nt-warn) 10%, transparent)
  border: 1px solid color-mix(in srgb, var(--nt-warn) 38%, transparent)
  color: var(--nt-warn)

.cred-import__status--danger
  background: color-mix(in srgb, var(--nt-danger) 10%, transparent)
  border: 1px solid color-mix(in srgb, var(--nt-danger) 40%, transparent)
  color: var(--nt-danger)

.cred-import__status-copy
  display: flex
  flex-direction: column
  gap: calc(var(--nt-space-1) / 2)
  min-width: 0

.cred-import__sites
  color: var(--nt-text-2)
  font-size: var(--nt-fs-micro)
  overflow-wrap: anywhere
</style>
