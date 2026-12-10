<template>
  <!-- 交给编码工具时：模型 / 权限换成这个工具自己的，多出「项目」（含在哪做）。都只对这一个任务生效。 -->
  <span class="ctp">
    <!-- 模型与思考强度 -->
    <button
      type="button"
      class="composer-model-btn ctp-fixed"
      :class="{ 'composer-model-btn--open': modelOpen }"
      :disabled="!target.presetId"
      :aria-label="t('chat.to.model')"
      :aria-expanded="modelOpen"
      data-test="composer-tool-model"
    >
      <span class="composer-model-btn__name">{{ target.model || t('chat.to.modelDefault') }}</span>
      <span v-if="target.effort" class="composer-model-btn__effort">· {{ effortLabel(target.effort) }}</span>
      <q-icon name="expand_more" size="14px" class="composer-model-btn__arrow" aria-hidden="true" />
      <q-tooltip v-if="!modelOpen" :delay="350">{{
        target.presetId ? t('chat.to.modelTip') : t('chat.to.modelUnsupported')
      }}</q-tooltip>
      <q-menu
        v-if="target.presetId"
        ref="modelMenuRef"
        v-model="modelOpen"
        anchor="top left"
        self="bottom left"
        :offset="[0, 8]"
        class="composer-model-menu"
        @before-show="loadModels"
        @click.stop
      >
        <div class="composer-model-popover">
          <div v-if="efforts.length" class="composer-effort-box">
            <div class="composer-effort-box__head">
              <q-icon name="psychology" size="14px" aria-hidden="true" />
              <span>{{ t('chat.thinkingEffort', '思考强度') }}</span>
            </div>
            <div class="composer-effort-pills" role="radiogroup" :aria-label="t('chat.thinkingEffort', '思考强度')">
              <button
                v-for="e in ['', ...efforts]"
                :key="e || 'auto'"
                type="button"
                role="radio"
                class="composer-effort-pill"
                :class="{ 'composer-effort-pill--on': target.effort === e }"
                :aria-checked="target.effort === e"
                @click="patch({ effort: e })"
              >
                {{ e ? effortLabel(e) : t('chat.to.effortDefault') }}
              </button>
            </div>
          </div>
          <q-list dense class="composer-model-list" role="listbox" :aria-label="t('chat.to.model')">
            <q-item
              clickable
              :active="!target.model"
              class="composer-model-item"
              role="option"
              :aria-selected="!target.model"
              @click="pickModel('')"
            >
              <q-item-section>
                <q-item-label class="composer-model-item__name">{{ t('chat.to.modelDefault') }}</q-item-label>
              </q-item-section>
            </q-item>
            <q-item v-if="modelsLoading && !models.length" dense>
              <q-item-section><q-skeleton type="text" /></q-item-section>
            </q-item>
            <q-item
              v-for="m in models"
              :key="m.id"
              clickable
              :active="m.id === target.model"
              class="composer-model-item"
              role="option"
              :aria-selected="m.id === target.model"
              @click="pickModel(m.id)"
            >
              <q-item-section>
                <q-item-label class="composer-model-item__name">
                  <span class="ellipsis">{{ m.name || m.id }}</span>
                </q-item-label>
                <q-item-label v-if="m.name && m.name !== m.id" caption class="composer-model-item__cap ellipsis">{{
                  m.id
                }}</q-item-label>
              </q-item-section>
              <q-item-section v-if="m.id === target.model" side>
                <q-icon name="check" size="14px" class="composer-model-item__check" />
              </q-item-section>
            </q-item>
          </q-list>
        </div>
      </q-menu>
    </button>

    <!-- 权限：只对这一个任务 -->
    <button
      v-if="target.permissionModes.length"
      type="button"
      class="composer-model-btn ctp-fixed"
      :class="[{ 'composer-model-btn--open': permOpen }, `ctp-perm--${target.permission || 'manual'}`]"
      :aria-label="t('chat.to.permission')"
      :aria-expanded="permOpen"
      data-test="composer-tool-permission"
    >
      <q-icon
        :name="PERM_ICON[target.permission] ?? 'verified_user'"
        size="14px"
        class="ctp-perm__ico"
        aria-hidden="true"
      />
      <span class="composer-model-btn__name">{{ permLabel(target.permission || 'manual') }}</span>
      <q-icon name="expand_more" size="14px" class="composer-model-btn__arrow" aria-hidden="true" />
      <q-tooltip v-if="!permOpen" :delay="350">{{ t('chat.to.permissionTip') }}</q-tooltip>
      <q-menu
        v-model="permOpen"
        anchor="top left"
        self="bottom left"
        :offset="[0, 8]"
        class="composer-model-menu"
        @click.stop
      >
        <div class="composer-perm-popover">
          <div class="composer-perm-list" role="radiogroup" :aria-label="t('chat.to.permission')">
            <button
              v-for="m in target.permissionModes"
              :key="m"
              type="button"
              role="radio"
              class="composer-perm-row"
              :class="{ 'composer-perm-row--on': (target.permission || 'manual') === m }"
              :aria-checked="(target.permission || 'manual') === m"
              @click="pickPermission(m)"
            >
              <q-icon
                :name="PERM_ICON[m] ?? 'verified_user'"
                size="17px"
                class="composer-perm-row__ico"
                aria-hidden="true"
              />
              <span class="composer-perm-row__body">
                <span class="composer-perm-row__top">
                  <strong class="composer-perm-row__title">{{ permLabel(m) }}</strong>
                </span>
                <span class="composer-perm-row__desc">{{ t(`chat.to.permDesc.${m}`) }}</span>
              </span>
              <q-icon
                v-if="(target.permission || 'manual') === m"
                name="check"
                size="15px"
                class="composer-perm-row__check"
                aria-hidden="true"
              />
            </button>
          </div>
        </div>
      </q-menu>
    </button>

    <!-- 项目与在哪做 -->
    <button
      type="button"
      class="composer-model-btn ctp-proj"
      :class="{
        'composer-model-btn--open': projOpen,
        'ctp-proj--empty': !target.project,
        'ctp-proj--direct': currentWhere === 'project_dir',
      }"
      :aria-label="t('chat.to.project')"
      :aria-expanded="projOpen"
      data-test="composer-tool-project"
    >
      <q-icon name="folder_open" size="14px" class="ctp-proj__ico" aria-hidden="true" />
      <span class="composer-model-btn__name">{{ target.project || t('chat.to.pickProject') }}</span>
      <span v-if="target.project" class="ctp-proj__where">· {{ whereLabel }}</span>
      <q-icon name="expand_more" size="14px" class="composer-model-btn__arrow" aria-hidden="true" />
      <q-tooltip v-if="!projOpen" :delay="350">{{
        target.project ? `${target.project} · ${whereLabel}` : t('chat.to.projectTip')
      }}</q-tooltip>
      <q-menu
        ref="projMenuRef"
        v-model="projOpen"
        anchor="top left"
        self="bottom left"
        :offset="[0, 8]"
        class="composer-model-menu"
        @before-show="loadProjects"
        @click.stop
      >
        <div class="composer-model-popover ctp-pop">
          <q-list dense class="composer-model-list">
            <q-item-label header class="cct-group">{{ t('chat.to.project') }}</q-item-label>
            <p v-if="!projects.length && !projectsLoading" class="cct-empty">{{ t('chat.to.noProjects') }}</p>
            <q-item
              v-for="p in projects"
              :key="p.id"
              clickable
              :active="p.name === target.project"
              class="composer-model-item"
              role="option"
              :aria-selected="p.name === target.project"
              @click="pickProject(p.name ?? '')"
            >
              <q-item-section>
                <q-item-label class="composer-model-item__name">
                  <span class="ellipsis">{{ p.name }}</span>
                </q-item-label>
                <q-item-label caption class="composer-model-item__cap ellipsis ctp-path">{{ p.path }}</q-item-label>
              </q-item-section>
              <q-item-section v-if="p.name === target.project" side>
                <q-icon name="check" size="14px" class="composer-model-item__check" />
              </q-item-section>
            </q-item>
            <template v-if="target.project && git">
              <q-item-label header class="cct-group">{{ t('cc.dispatch.where') }}</q-item-label>
              <q-item
                v-for="w in WHERE"
                :key="w"
                clickable
                :active="currentWhere === w"
                class="composer-model-item"
                role="option"
                :aria-selected="currentWhere === w"
                @click="patch({ workspaceMode: w })"
              >
                <q-item-section>
                  <q-item-label class="composer-model-item__name">
                    <span class="ellipsis">{{ t(`chat.to.where.${w}`) }}</span>
                    <span v-if="w === 'isolated_worktree'" class="cct-badge cct-badge--rec">{{
                      t('chat.to.recommended')
                    }}</span>
                  </q-item-label>
                  <q-item-label caption class="composer-model-item__cap">{{
                    t(`chat.to.whereDesc.${w}`)
                  }}</q-item-label>
                </q-item-section>
                <q-item-section v-if="currentWhere === w" side>
                  <q-icon name="check" size="14px" class="composer-model-item__check" />
                </q-item-section>
              </q-item>
            </template>
          </q-list>
        </div>
      </q-menu>
    </button>
  </span>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue';
import type { QMenu } from 'quasar';
import { useI18n } from 'vue-i18n';
import { listToolModels, type ToolModel } from '../../features/fleet/api';
import { previewDispatch } from '../../features/coding/api';
import { loadDispatchData, type ToolTarget } from '../../features/chat/composerTarget';
import type { CodingProject } from '../../services/kratos/agentbridge/v1';

const props = defineProps<{ target: ToolTarget }>();
const emit = defineEmits<{ 'update:target': [value: ToolTarget] }>();
const { t, te } = useI18n();

const PERM_ICON: Record<string, string> = { manual: 'verified_user', auto_edit: 'edit_note', full: 'lock_open' };
const WHERE = ['isolated_worktree', 'project_dir'] as const;

const modelOpen = ref(false);
const modelMenuRef = ref<QMenu | null>(null);
const projMenuRef = ref<QMenu | null>(null);
const permOpen = ref(false);
const projOpen = ref(false);
const models = ref<ToolModel[]>([]);
const modelsLoading = ref(false);
const efforts = ref<string[]>([]);
const projects = ref<CodingProject[]>([]);
const projectsLoading = ref(false);
/** 项目是不是 Git 仓库（能建隔离工作树）：由派单预览告诉我们 */
const git = ref(true);

const patch = (p: Partial<ToolTarget>) => emit('update:target', { ...props.target, ...p });
const permLabel = (m: string) => t(`chat.to.perm.${m}`);
const effortLabel = (e: string) => (te(`chat.to.effort.${e}`) ? t(`chat.to.effort.${e}`) : e);
const currentWhere = computed(() => props.target.workspaceMode || (git.value ? 'isolated_worktree' : 'project_dir'));
const whereLabel = computed(() => t(`chat.to.where.${currentWhere.value}`));

function pickModel(id: string) {
  const m = models.value.find((x) => x.id === id);
  const allowed = m?.efforts.length ? m.efforts : efforts.value;
  patch({
    model: id,
    effort: props.target.effort && !allowed.includes(props.target.effort) ? '' : props.target.effort,
  });
  modelOpen.value = false;
}

function pickPermission(m: string) {
  patch({ permission: m });
  permOpen.value = false;
}

function pickProject(name: string) {
  patch({ project: name, workspaceMode: '' });
  projOpen.value = false;
}

let modelsFor = '';
async function loadModels() {
  if (!props.target.presetId || modelsFor === props.target.presetId) return;
  modelsLoading.value = true;
  try {
    const r = await listToolModels(props.target.presetId);
    models.value = r.models;
    efforts.value = [...new Set(r.models.flatMap((m) => m.efforts))];
    modelsFor = props.target.presetId;
  } catch {
    models.value = [];
  } finally {
    modelsLoading.value = false;
    await nextTick();
    modelMenuRef.value?.updatePosition();
  }
}

async function loadProjects() {
  projectsLoading.value = true;
  try {
    projects.value = (await loadDispatchData()).projects ?? [];
  } catch {
    projects.value = [];
  } finally {
    projectsLoading.value = false;
    await nextTick();
    projMenuRef.value?.updatePosition();
  }
}

// 项目清单先取好（与交给谁共用缓存），点开菜单时不会先空后满
onMounted(() => void loadProjects());

// 换了工具或项目：问一下派单预览这个项目能不能建隔离工作树
watch(
  () => [props.target.agentKey, props.target.project] as const,
  async ([agentKey, project]) => {
    if (!project) return;
    try {
      const p = await previewDispatch(agentKey, project);
      git.value = p.workspaceMode !== 'project_dir';
    } catch {
      git.value = true;
    }
  },
  { immediate: true },
);
</script>

<style lang="sass">
.ctp
  display: inline-flex
  flex: 0 1 auto
  align-items: center
  gap: 2px
  min-width: 0

// 模型 / 权限字少，保持原宽；挤的时候先截项目名
.ctp-fixed
  flex-shrink: 0

.ctp .ctp-proj
  flex-shrink: 1
  min-width: 72px

// 很窄时三个胶囊一起收，各留得下图标和几个字
@container composer-toolbar (max-width: 560px)
  .ctp .ctp-fixed
    flex-shrink: 1
    min-width: 56px

.ctp-perm__ico,
.ctp-proj__ico
  flex: none
  color: var(--nt-text-2)

.ctp-perm--auto_edit .ctp-perm__ico
  color: var(--nt-accent)

.ctp-perm--full .ctp-perm__ico
  color: var(--nt-warn)

.ctp-proj__where
  flex: none
  color: var(--nt-text-3)
  white-space: nowrap

.ctp-proj--empty
  color: var(--nt-warn)

// 直接在项目目录：图标用警示色（文字收起时也看得出来）
.ctp-proj--direct .ctp-proj__ico
  color: var(--nt-warn)

@container composer-toolbar (max-width: 860px)
  .ctp-proj__where
    display: none

.ctp-pop
  width: min(calc(100vw - 24px), 320px)

.ctp-path
  font-family: var(--nt-font-mono)

.ctp-pop .cct-group
  padding: var(--nt-space-2) var(--nt-space-3) calc(var(--nt-space-1) / 2)
  min-height: 0
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)

.ctp-pop .cct-badge
  flex: none
  margin-left: calc(var(--nt-space-1) * 1.5)
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)
  font-weight: 400

.ctp-pop .cct-badge--rec
  color: var(--nt-accent)

@media (max-width: 640px)
  .ctp-proj__where
    display: none
</style>
