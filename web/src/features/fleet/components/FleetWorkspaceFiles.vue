<template>
  <div class="fleet-files">
    <aside class="fleet-files__directory" :aria-label="$t('fleet.workspaceFiles.title')">
      <q-input
        v-model="query"
        dense outlined clearable
        :debounce="250"
        :maxlength="128"
        :label="$t('fleet.workspaceFiles.search')"
      />
      <p v-if="listing" role="status">{{ $t('common.loading') }}</p>
      <div v-else-if="listError" role="alert">
        <p>{{ listError }}</p>
        <q-btn flat no-caps :label="$t('common.retry')" @click="listFiles" />
      </div>
      <template v-else>
        <p v-if="truncated" role="status">{{ $t('fleet.workspaceFiles.truncated') }}</p>
        <p v-if="!paths.length" role="status">{{ $t('fleet.workspaceFiles.empty') }}</p>
        <nav v-else class="fleet-files__paths" :aria-label="$t('fleet.workspaceFiles.tracked')">
          <button v-for="path in paths" :key="path" type="button" :aria-current="file?.path === path ? 'true' : undefined" @click="openFile(path)">
            {{ path }}
          </button>
        </nav>
      </template>
    </aside>
    <section class="fleet-files__editor" :aria-busy="reading || saving">
      <p v-if="notice" role="status">{{ notice }}</p>
      <p v-if="editError" role="alert" class="text-negative">{{ editError }}</p>
      <p v-if="reading" role="status">{{ $t('common.loading') }}</p>
      <template v-else-if="file">
        <div class="fleet-files__toolbar">
          <h3 class="mono">{{ file.path }}</h3>
          <q-btn flat no-caps :disable="saving" :label="$t(dirty ? 'fleet.workspaceFiles.revert' : 'common.refresh')" @click="reloadFile" />
          <q-btn unelevated no-caps color="primary" :disable="!dirty || mixedLineEndings" :loading="saving" :label="$t('common.save')" @click="saveFile" />
        </div>
        <p v-if="mixedLineEndings" role="status">{{ $t('fleet.workspaceFiles.mixedEndings') }}</p>
        <textarea
          :value="file.content"
          :aria-label="$t('fleet.workspaceFiles.editor', { path: file.path })"
          :readonly="saving || mixedLineEndings"
          spellcheck="false"
          @input="editFile"
          @keydown.ctrl.s.prevent="saveFile"
          @keydown.meta.s.prevent="saveFile"
        />
      </template>
      <p v-else-if="!editError">{{ $t('fleet.workspaceFiles.pick') }}</p>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import * as api from '../api';
import { useFleet } from '../useFleet';

const props = defineProps<{ workspaceId: string }>();
const { t } = useI18n();
const { state } = useFleet();
const file = computed(() => state.fileDrafts.get(props.workspaceId));
const dirty = computed(() => Boolean(file.value && file.value.content !== file.value.saved));
const mixedLineEndings = computed(() => {
  const saved = file.value?.saved ?? '';
  return /\r(?!\n)/.test(saved) || (saved.includes('\r\n') && /(^|[^\r])\n/.test(saved));
});
const query = ref<string | null>('');
const paths = ref<string[]>([]);
const truncated = ref(false);
const listing = ref(false);
const reading = ref(false);
const saving = ref(false);
const editError = ref('');
const listError = ref('');
const notice = ref('');
let listRequest = 0;
let readRequest = 0;

async function listFiles() {
  const request = ++listRequest;
  listing.value = true;
  listError.value = '';
  try {
    const data = await api.listWorkspaceFiles(props.workspaceId, query.value ?? '');
    if (request !== listRequest) return;
    paths.value = data.paths ?? [];
    truncated.value = data.truncated ?? false;
  } catch (err) {
    if (request === listRequest) listError.value = api.errText(err);
  } finally {
    if (request === listRequest) listing.value = false;
  }
}

async function openFile(path: string, reload = false) {
  if (saving.value || (!reload && file.value?.path === path)) return;
  if (!reload && dirty.value) {
    notice.value = t('fleet.workspaceFiles.saveFirst');
    return;
  }
  const id = props.workspaceId;
  const request = ++readRequest;
  reading.value = true;
  editError.value = '';
  notice.value = '';
  try {
    const data = await api.readWorkspaceFile(id, path);
    if (request !== readRequest || id !== props.workspaceId) return;
    if (!data.revision) throw new Error(t('fleet.workspaceFiles.versionMissing'));
    const content = data.content ?? '';
    state.fileDrafts.set(id, { path, revision: data.revision, saved: content, content });
  } catch (err) {
    if (request === readRequest) editError.value = api.errText(err);
  } finally {
    if (request === readRequest) reading.value = false;
  }
}

function reloadFile() {
  if (file.value) void openFile(file.value.path, true);
}

function editFile(event: Event) {
  const text = (event.target as HTMLTextAreaElement).value;
  if (!file.value || mixedLineEndings.value) return;
  file.value.content = file.value.saved.includes('\r\n') ? text.replace(/\n/g, '\r\n') : text;
  notice.value = '';
}

async function saveFile() {
  const draft = file.value;
  const id = props.workspaceId;
  if (!draft || !dirty.value || mixedLineEndings.value || saving.value) return;
  saving.value = true;
  editError.value = '';
  notice.value = '';
  try {
    const result = await api.writeWorkspaceFile(id, draft.path, draft.content, draft.revision);
    if (!result.revision) throw new Error(t('fleet.workspaceFiles.versionMissing'));
    if (state.fileDrafts.get(id) === draft) {
      draft.revision = result.revision;
      draft.saved = result.content ?? '';
      draft.content = draft.saved;
    }
    if (id === props.workspaceId) notice.value = t('fleet.workspaceFiles.saved');
  } catch (err) {
    if (id === props.workspaceId) editError.value = api.errText(err);
  } finally {
    saving.value = false;
  }
}

watch([query, () => props.workspaceId], () => void listFiles(), { immediate: true });
watch(() => props.workspaceId, () => {
  readRequest++;
  reading.value = false;
  editError.value = '';
  notice.value = '';
});
</script>

<style scoped lang="sass">
.fleet-files
  display: grid
  grid-template-columns: minmax(0, 1fr) minmax(0, 2fr)
  gap: var(--nt-space-3)
  height: 100%
  min-height: 0
  padding: var(--nt-space-3)
  color: var(--nt-text-1)
  @media (max-width: 799px)
    grid-template-columns: minmax(0, 1fr)
    grid-template-rows: minmax(0, 32%) minmax(0, 1fr)
.fleet-files__directory,
.fleet-files__editor
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)
  min-height: 0
  overflow: auto
.fleet-files__directory p,
.fleet-files__editor p,
.fleet-files__toolbar h3
  margin: 0
.fleet-files__paths
  display: grid
  gap: var(--nt-space-1)
  button
    min-height: calc(var(--nt-space-8) + var(--nt-space-3))
    padding-inline: var(--nt-space-2)
    text-align: start
    overflow-wrap: anywhere
    cursor: pointer
    border: 1px solid var(--nt-border-1)
    border-radius: var(--nt-radius-s)
    background: var(--nt-bg-2)
    color: var(--nt-text-1)
    &[aria-current]
      border-color: var(--nt-accent)
.fleet-files__toolbar
  display: flex
  flex-wrap: wrap
  align-items: center
  gap: var(--nt-space-2)
  h3
    flex: 1 1 12ch
    overflow-wrap: anywhere
    font-size: var(--nt-fs-body)
.mono,
.fleet-files__paths,
.fleet-files__editor textarea
  font-family: var(--nt-font-mono)
  font-variant-numeric: tabular-nums
.fleet-files__editor textarea
  flex: 1
  min-height: var(--nt-space-8)
  padding: var(--nt-space-2)
  resize: none
  border: 1px solid var(--nt-border-1)
  border-radius: var(--nt-radius-m)
  background: var(--nt-bg-2)
  color: var(--nt-text-0)
.fleet-files__editor textarea:focus-visible,
.fleet-files__paths button:focus-visible
  outline: 2px solid var(--nt-warn)
  outline-offset: -2px
</style>
