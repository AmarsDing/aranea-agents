<template>
  <!--
    从本机会话接着做：列出本机最近的 Claude Code / Codex 会话（只读对话记录），选一段，
    交给登记的编码工具在对应项目里接着做。说明收在标题旁的感叹号里。
  -->
  <AppDialog v-model="open" :title="t('cc.import.title')" icon="move_down" size="lg" :loading="loading">
    <template #header-actions>
      <AppHintTip :text="t('cc.import.hint')" />
    </template>
    <p v-if="!loading && !items.length" class="cci-empty">{{ t('cc.import.empty') }}</p>
    <ul v-else class="cci-list" role="listbox" :aria-label="t('cc.import.title')">
      <li
        v-for="s in items"
        :key="s.tool + ':' + s.nativeId"
        role="option"
        tabindex="0"
        class="cci-row"
        :class="{ 'cci-row--on': picked === s, 'cci-row--off': !s.projectName }"
        :aria-selected="picked === s"
        :aria-disabled="!s.projectName"
        @click="pick(s)"
        @keydown.enter.prevent="pick(s)"
        @keydown.space.prevent="pick(s)"
      >
        <span class="cci-tool">{{ toolLabel(s.tool) }}</span>
        <span class="cci-title" :title="s.title">{{ s.title }}</span>
        <span class="cci-meta">
          <span v-if="s.projectName">{{ s.projectName }}</span>
          <span v-else class="cci-warn">{{ t('cc.import.noProject') }}</span>
          · {{ t('cc.import.turns', { n: s.turns ?? 0 }) }} ·
          <time :datetime="s.updatedAt">{{ when(s.updatedAt) }}</time>
        </span>
      </li>
    </ul>
    <div v-if="picked" class="cci-form">
      <div class="cci-row2">
        <q-select
          v-model="agentKey"
          class="cci-sel"
          dense
          outlined
          emit-value
          map-options
          options-dense
          :label="t('cc.dispatch.to')"
          :options="agentOptions"
        />
        <q-select
          v-model="workspaceMode"
          class="cci-sel"
          dense
          outlined
          emit-value
          map-options
          options-dense
          :label="t('cc.dispatch.where')"
          :options="workspaceOptions"
        />
      </div>
      <p v-if="workspaceMode === 'project_dir'" class="cci-note">{{ t('cc.import.projectDirNote') }}</p>
      <p v-else class="cci-note">{{ t('cc.import.isolatedNote') }}</p>
      <q-input
        v-model="prompt"
        dense
        outlined
        autogrow
        type="textarea"
        :placeholder="t('cc.import.placeholder')"
        @keydown.ctrl.enter.prevent="send"
        @keydown.meta.enter.prevent="send"
      />
    </div>
    <template #actions>
      <q-btn flat no-caps :label="t('common.cancel')" @click="open = false" />
      <q-btn
        unelevated
        no-caps
        color="primary"
        :label="t('cc.bridge.next.send')"
        :loading="busy"
        :disable="!picked || !agentKey || busy"
        @click="send"
      />
    </template>
  </AppDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { Notify } from 'quasar';
import AppDialog from '../../../components/common/AppDialog.vue';
import AppHintTip from '../../../components/common/AppHintTip.vue';
import {
  continueLocalSession,
  listDispatchTargets,
  listLocalSessions,
  type DispatchTarget,
  type LocalSession,
} from '../../coding/api';
import { targetCaption } from '../dispatchTargets';
import { parseKratosApiError } from '../../../utils/kratosError';
import { randomUUID } from '../../../utils/uuid';

const open = defineModel<boolean>({ required: true });
const emit = defineEmits<{ continued: [taskId: string] }>();
const { t } = useI18n();

const items = ref<LocalSession[]>([]);
const targets = ref<DispatchTarget[]>([]);
const loading = ref(false);
const busy = ref(false);
const picked = ref<LocalSession | null>(null);
const agentKey = ref('');
const workspaceMode = ref('project_dir');
const prompt = ref('');
let requestId = randomUUID();
watch([picked, agentKey, workspaceMode, prompt], () => {
  requestId = randomUUID();
});

const toolLabel = (tool?: string) => (tool === 'codex' ? 'Codex' : 'Claude Code');
const when = (iso?: string) => {
  const d = iso ? new Date(iso) : null;
  return d && !Number.isNaN(d.getTime())
    ? d.toLocaleString([], { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' })
    : '';
};
const agentOptions = computed(() =>
  targets.value
    .filter((a) => a.enabled)
    .map((a) => ({ value: a.agentKey ?? '', label: a.displayName || a.agentKey || '', caption: targetCaption(a, t) })),
);
const workspaceOptions = computed(() => [
  { value: 'project_dir', label: t('cc.import.projectDirLabel') },
  { value: 'isolated_worktree', label: t('cc.dispatch.isolated') },
]);

async function load() {
  loading.value = true;
  picked.value = null;
  try {
    const [sessions, list] = await Promise.all([listLocalSessions(), listDispatchTargets()]);
    items.value = sessions;
    targets.value = list.agents ?? [];
    agentKey.value = list.recommendedAgentKey ?? '';
  } catch (err) {
    Notify.create({ type: 'negative', message: parseKratosApiError(err).message });
  } finally {
    loading.value = false;
  }
}
watch(open, (on) => {
  if (on) void load();
});

function pick(s: LocalSession) {
  if (!s.projectName) return;
  picked.value = s;
}

async function send() {
  if (!picked.value || !agentKey.value || busy.value) return;
  busy.value = true;
  try {
    const res = await continueLocalSession({
      tool: picked.value.tool ?? '',
      nativeId: picked.value.nativeId ?? '',
      agentKey: agentKey.value,
      prompt: prompt.value.trim(),
      workspaceMode: workspaceMode.value,
      requestId,
    });
    const who = targets.value.find((a) => a.agentKey === agentKey.value)?.displayName || agentKey.value;
    Notify.create({ type: 'positive', message: t('cc.bridge.next.sent', { who }) });
    open.value = false;
    prompt.value = '';
    if (res.task?.id) emit('continued', res.task.id);
  } catch (err) {
    Notify.create({ type: 'negative', message: t('cc.bridge.next.failed', { msg: parseKratosApiError(err).message }) });
  } finally {
    busy.value = false;
  }
}
</script>

<style lang="sass" scoped>
.cci-empty
  margin: 0
  color: var(--nt-text-3)

.cci-list
  display: grid
  gap: var(--nt-space-1)
  max-height: 320px
  margin: 0
  padding: 0
  overflow: auto
  list-style: none

.cci-row
  display: grid
  grid-template-columns: auto 1fr
  gap: 2px var(--nt-space-2)
  align-items: center
  min-height: 44px
  padding: var(--nt-space-2) var(--nt-space-3)
  border: 1px solid var(--nt-border-1)
  border-radius: var(--nt-radius-m)
  cursor: pointer

  &:hover
    background: var(--nt-accent-soft)

  &:focus-visible
    outline: 2px solid var(--nt-focus-ring)
    outline-offset: 2px

.cci-row--on
  border-color: var(--nt-accent-border)
  background: var(--nt-accent-soft)

.cci-row--off
  opacity: .6
  cursor: default

.cci-tool
  padding: 0 var(--nt-space-2)
  border: 1px solid var(--nt-border-1)
  border-radius: 999px
  color: var(--nt-text-2)
  font-size: var(--nt-fs-micro)
  white-space: nowrap

.cci-title
  min-width: 0
  overflow: hidden
  color: var(--nt-text-0)
  text-overflow: ellipsis
  white-space: nowrap

.cci-meta
  grid-column: 2
  color: var(--nt-text-3)
  font-size: var(--nt-fs-caption)
  font-variant-numeric: tabular-nums

.cci-warn
  color: var(--nt-warn)

.cci-form
  display: grid
  gap: var(--nt-space-2)
  margin-top: var(--nt-space-3)

.cci-row2
  display: flex
  gap: var(--nt-space-2)

.cci-sel
  flex: 1
  min-width: 0

.cci-note
  margin: 0
  color: var(--nt-text-3)
  font-size: var(--nt-fs-caption)

@media (max-width: 640px)
  .cci-row2
    flex-direction: column
</style>
