<template>
  <!--
    精灵派编码任务的确认卡正文：交给谁、为什么、哪个项目、在哪做、什么权限，一眼看清；
    工具和项目可以下拉改选，批准时按改选执行（先把改选记到后端，再发批准）。
  -->
  <div class="cdc" :aria-busy="loading">
    <p v-if="loading" class="cdc__muted" aria-live="polite">{{ t('cc.dispatch.loading') }}</p>
    <template v-else>
      <div class="cdc__row">
        <span class="cdc__k">{{ t('cc.dispatch.to') }}</span>
        <q-select
          v-model="agentKey"
          class="cdc__select"
          dense
          outlined
          emit-value
          map-options
          options-dense
          :options="agentOptions"
          :disable="disabled"
          :aria-label="t('cc.dispatch.to')"
          @update:model-value="refresh"
        >
          <template #option="{ itemProps, opt }">
            <q-item v-bind="itemProps">
              <q-item-section>
                <q-item-label>{{ opt.label }}</q-item-label>
                <q-item-label caption>{{ opt.caption }}</q-item-label>
              </q-item-section>
            </q-item>
          </template>
        </q-select>
        <span v-if="autoRouted && !changed" class="cdc__badge">{{ t('cc.dispatch.auto') }}</span>
      </div>
      <div v-if="reason" class="cdc__row">
        <span class="cdc__k">{{ t('cc.dispatch.why') }}</span>
        <span class="cdc__v">{{ reason }}</span>
      </div>
      <div class="cdc__row">
        <span class="cdc__k">{{ t('cc.dispatch.project') }}</span>
        <q-select
          v-model="project"
          class="cdc__select"
          dense
          outlined
          emit-value
          map-options
          options-dense
          :options="projectOptions"
          :disable="disabled"
          :aria-label="t('cc.dispatch.project')"
          @update:model-value="refresh"
        />
      </div>
      <div v-if="workspaceMode" class="cdc__row">
        <span class="cdc__k">{{ t('cc.dispatch.where') }}</span>
        <span class="cdc__v">{{
          workspaceMode === 'isolated_worktree' ? t('cc.dispatch.isolated') : t('cc.dispatch.projectDir')
        }}</span>
      </div>
      <div v-if="permission" class="cdc__row">
        <span class="cdc__k">{{ t('cc.dispatch.perm') }}</span>
        <span class="cdc__v">{{ t(`cc.dispatch.perms.${permission}`) }}</span>
      </div>
      <p v-if="problem" class="cdc__problem" role="alert">{{ t('cc.dispatch.problem', { msg: problem }) }}</p>
      <p v-if="changed" class="cdc__muted">{{ t('cc.dispatch.changed') }}</p>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import { previewDispatch, setDispatchChoice, type DispatchTarget } from './api';
import type { CodingProject } from '../../services/kratos/agentbridge/v1';
import { targetCaption } from '../conversations/dispatchTargets';
import { parseKratosApiError } from '../../utils/kratosError';

const props = defineProps<{
  sessionId: string;
  toolCallId: string;
  /** 精灵给的参数（agent_key 可能为空 = 让系统挑） */
  args: unknown;
  disabled?: boolean;
}>();
const { t } = useI18n();

const parsed = computed(() => {
  const a = (typeof props.args === 'string' ? safeParse(props.args) : props.args) as Record<string, unknown> | null;
  return {
    agentKey: typeof a?.agent_key === 'string' ? a.agent_key : '',
    project: typeof a?.project_name === 'string' ? a.project_name : '',
  };
});
function safeParse(s: string): unknown {
  try {
    return JSON.parse(s);
  } catch {
    return null;
  }
}

const loading = ref(true);
const agents = ref<DispatchTarget[]>([]);
const projects = ref<CodingProject[]>([]);
const agentKey = ref('');
const project = ref('');
const initialAgent = ref('');
const initialProject = ref('');
const reason = ref('');
const autoRouted = ref(false);
const workspaceMode = ref('');
const permission = ref('');
const problem = ref('');

const agentOptions = computed(() =>
  agents.value
    .filter((a) => a.enabled)
    .map((a) => ({ value: a.agentKey ?? '', label: a.displayName || a.agentKey || '', caption: targetCaption(a, t) })),
);
const projectOptions = computed(() => projects.value.map((p) => ({ value: p.name ?? '', label: p.name ?? '' })));
const changed = computed(() => agentKey.value !== initialAgent.value || project.value !== initialProject.value);

async function load(agent: string, proj: string, first: boolean) {
  try {
    const p = await previewDispatch(agent, proj);
    agents.value = p.agents ?? [];
    projects.value = p.projects ?? [];
    reason.value = p.reason ?? '';
    autoRouted.value = Boolean(p.autoRouted);
    workspaceMode.value = p.workspaceMode ?? '';
    permission.value = p.agent?.permissionMode ?? '';
    problem.value = p.problem ?? '';
    if (first) {
      agentKey.value = initialAgent.value = p.agent?.agentKey ?? agent;
      project.value = initialProject.value = p.project?.name ?? proj;
    }
  } catch (err) {
    problem.value = parseKratosApiError(err).message;
  } finally {
    loading.value = false;
  }
}
onMounted(() => void load(parsed.value.agentKey, parsed.value.project, true));
const refresh = () => void load(agentKey.value, project.value, false);

/**
 * 批准前调用：改选过就先记到后端（批准时按它执行）。
 * 没改选返回 true；记不上返回错误信息，调用方不要发批准。
 */
async function commitChoice(): Promise<true | string> {
  // 系统挑的工具也钉住：批准后执行的就是卡片上看到的这个，不会因为此刻状态变了又换一个
  const pinAgent = Boolean(agentKey.value) && (agentKey.value !== initialAgent.value || !parsed.value.agentKey);
  const pinProject = project.value !== initialProject.value;
  if (!pinAgent && !pinProject) return true;
  try {
    await setDispatchChoice(
      props.sessionId,
      props.toolCallId,
      pinAgent ? agentKey.value : '',
      pinProject ? project.value : '',
    );
    return true;
  } catch (err) {
    return t('cc.dispatch.choiceFailed', { msg: parseKratosApiError(err).message });
  }
}
defineExpose({ commitChoice });
</script>

<style lang="sass" scoped>
.cdc
  display: grid
  gap: var(--nt-space-2)
  margin: var(--nt-space-2) 0

.cdc__row
  display: flex
  align-items: center
  gap: var(--nt-space-2)
  min-height: 32px

.cdc__k
  flex: 0 0 56px
  color: var(--nt-text-3)
  font-size: var(--nt-fs-caption)

.cdc__v
  flex: 1
  min-width: 0
  color: var(--nt-text-1)
  font-size: var(--nt-fs-caption)
  line-height: 1.5

.cdc__select
  flex: 0 1 260px
  min-width: 0

.cdc__badge
  padding: 0 var(--nt-space-2)
  border: 1px solid var(--nt-border-1)
  border-radius: 999px
  color: var(--nt-text-2)
  font-size: var(--nt-fs-micro)
  white-space: nowrap

.cdc__muted
  margin: 0
  color: var(--nt-text-3)
  font-size: var(--nt-fs-caption)

.cdc__problem
  margin: 0
  color: var(--nt-danger)
  font-size: var(--nt-fs-caption)

@media (max-width: 480px)
  .cdc__row
    flex-wrap: wrap

  .cdc__select
    flex-basis: 100%
</style>
