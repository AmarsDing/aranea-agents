<template>
  <!-- 重置表单必须在 before-show：@show 在开场动画之后才触发，会清掉用户已经打的字。 -->
  <q-dialog v-model="state.createOpen" @before-show="onShow">
    <q-card class="fleet-create">
      <q-card-section class="fleet-create__title">{{ $t('fleet.workspace.create') }}</q-card-section>
      <q-card-section class="fleet-create__body">
        <div class="fleet-create__row">
          <q-select
            v-model="projectId"
            class="col"
            dense
            outlined
            emit-value
            map-options
            :label="$t('cc.compose.project')"
            :options="projectOptions"
          />
          <q-select
            v-model="startFrom"
            class="col"
            dense
            outlined
            use-input
            fill-input
            hide-selected
            input-debounce="0"
            :label="$t('fleet.workspace.base')"
            :options="refOptions"
            @filter="filterRefs"
            @input-value="(v: string) => (startFrom = v)"
          />
        </div>
        <q-input
          v-model="name"
          dense
          outlined
          autofocus
          :label="$t('fleet.workspace.taskName')"
          :placeholder="$t('fleet.workspace.taskExample')"
          @keydown.enter.prevent="submit"
        />
        <q-select v-model="agent" dense outlined emit-value map-options label="Agent" :options="agentOptions">
          <template #after>
            <q-toggle v-model="fullAccess" dense size="sm" :label="$t('cap.coding.modes.full')" :disable="!agentSupportsFull" />
          </template>
        </q-select>
        <div v-if="fullAccess" class="fleet-create__warn" role="note">
           {{ $t('fleet.workspace.fullAccessHint', { option: fullFlag }) }}
        </div>
        <q-input
          v-if="agent"
          v-model="prompt"
          dense
          outlined
          autogrow
          type="textarea"
          :label="$t('fleet.workspace.initialPrompt')"
          :placeholder="$t('fleet.workspace.initialPromptHint')"
        />
        <q-expansion-item dense dense-toggle :label="$t('toolsPage.editor.advancedTitle')" class="fleet-create__adv">
          <div class="fleet-create__advbody">
            <q-input v-model="linkedIssue" dense outlined :maxlength="512" :label="$t('fleet.workspace.sourceAddress')" />
            <q-input
              v-model="branch"
              dense
              outlined
              :label="$t('fleet.workspace.branchName')"
              placeholder="feature/my-branch"
            />
            <q-toggle v-model="fetch" dense :label="$t('fleet.workspace.fetchFirst')" />
          </div>
        </q-expansion-item>
      </q-card-section>
      <q-card-actions class="fleet-create__actions">
        <q-toggle v-model="more" dense size="sm" :label="$t('fleet.workspace.proceed')" />
        <q-space />
        <q-btn v-close-popup flat no-caps :label="$t('common.cancel')" />
        <q-btn
          unelevated
          no-caps
          color="primary"
          :label="$t('fleet.workspace.createEnter')"
          :loading="busy"
          :disable="!projectId"
          @click="submit"
        />
      </q-card-actions>
    </q-card>
  </q-dialog>
</template>

<script setup lang="ts">
import { i18n as workflowI18n } from '../../../i18n';
import { computed, ref, watch } from 'vue';
import { Notify } from 'quasar';
import * as api from '../api';
import { useFleet } from '../useFleet';

const { state, availableAgents, refreshWorkspaces, selectWorkspace } = useFleet();

const projectId = ref('');
const name = ref('');
const startFrom = ref('');
const agent = ref('');
const prompt = ref('');
const fullAccess = ref(false);
const branch = ref('');
const linkedIssue = ref('');
const fetch = ref(false);
const more = ref(false);
const busy = ref(false);
const refs = ref<string[]>([]);
const refOptions = ref<string[]>([]);

const AGENT_KEY = 'fleet:create:agent';

const projectOptions = computed(() =>
  state.projects.filter((p) => p.isGit).map((p) => ({ label: p.name, value: p.id })),
);
const agentOptions = computed(() => [
  { label: workflowI18n.global.t('fleet.workspace.noAgent'), value: '' },
  ...availableAgents.value.map((a) => ({ label: a.label, value: a.id })),
]);
const preset = computed(() => state.presets.find((p) => p.id === agent.value));
const agentSupportsFull = computed(() => !!preset.value?.supportsFullAccess);
const fullFlag = computed(() => (preset.value?.supportsFullAccess ? workflowI18n.global.t('fleet.workspace.toolFullAccessArgument', { tool: preset.value.command }) : ''));

function onShow() {
  projectId.value = state.createProjectId || projectId.value || state.projects[0]?.id || '';
  name.value = '';
  prompt.value = '';
  branch.value = '';
  linkedIssue.value = '';
  try {
    agent.value = localStorage.getItem(AGENT_KEY) ?? availableAgents.value[0]?.id ?? '';
  } catch {
    agent.value = availableAgents.value[0]?.id ?? '';
  }
  if (agent.value && !availableAgents.value.some((a) => a.id === agent.value))
    agent.value = availableAgents.value[0]?.id ?? '';
}

watch(projectId, async (id) => {
  if (!id) return;
  try {
    const r = await api.listRefs(id);
    refs.value = [...r.local, ...r.remote];
    refOptions.value = refs.value;
    startFrom.value = r.defaultRef;
  } catch {
    refs.value = [];
  }
});

watch(agent, (a) => {
  if (!preset.value?.supportsFullAccess) fullAccess.value = false;
  try {
    localStorage.setItem(AGENT_KEY, a);
  } catch {
    /* 只是记住上次选择 */
  }
});

function filterRefs(val: string, update: (fn: () => void) => void) {
  update(() => {
    const q = val.toLowerCase();
    refOptions.value = q ? refs.value.filter((r) => r.toLowerCase().includes(q)) : refs.value;
  });
}

async function submit() {
  if (!projectId.value || busy.value) return;
  busy.value = true;
  try {
    const w = await api.createWorkspace({
      projectId: projectId.value,
      name: name.value.trim(),
      branch: branch.value.trim(),
      startFrom: startFrom.value.trim(),
      agent: agent.value,
      prompt: prompt.value.trim(),
      fullAccess: fullAccess.value,
      fetch: fetch.value,
      linkedIssue: linkedIssue.value.trim(),
    });
    Notify.create({ type: 'info', message: workflowI18n.global.t('fleet.workspace.creatingNamed', { name: w.name, branch: w.branch }) });
    await refreshWorkspaces();
    selectWorkspace(w.id);
    if (more.value) {
      name.value = '';
      prompt.value = '';
      branch.value = '';
      linkedIssue.value = '';
    } else {
      state.createOpen = false;
    }
  } catch (e) {
    Notify.create({ type: 'negative', message: api.errText(e) });
  } finally {
    busy.value = false;
  }
}
</script>

<style scoped lang="sass">
.fleet-create
  width: 560px
  max-width: 94vw
  background: var(--nt-bg-2)
.fleet-create__title
  font-size: var(--nt-fs-panel)
  font-weight: 600
  color: var(--nt-text-0)
.fleet-create__body
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)
.fleet-create__row
  display: flex
  gap: var(--nt-space-2)
.fleet-create__warn
  padding: var(--nt-space-2) var(--nt-space-3)
  border: 1px solid var(--nt-warn)
  border-radius: var(--nt-radius-m)
  color: var(--nt-warn)
  font-size: var(--nt-fs-caption)
.fleet-create__adv
  border-radius: var(--nt-radius-m)
  color: var(--nt-text-2)
.fleet-create__advbody
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)
  padding: var(--nt-space-2) 0
.fleet-create__actions
  padding: var(--nt-space-2) var(--nt-space-4) var(--nt-space-4)
</style>
