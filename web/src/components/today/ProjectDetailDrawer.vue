<template>
  <!--
    项目详情右侧抽屉（五阶段生命周期 + 独立三态健康度双维度标准版）：
      - 顶部：一键五阶段生命周期步进条（规划中 → 进行中 → 待验收 → 已完成，及已暂停）+ 独立健康度三态快切
      - 风险与延期处置卡：显示逾期天数、风险阻塞说明，支持就地编辑说明与一键顺延 7 天
      - 紧凑 2x2 事实格：有效进度条、计划起止周期、归属公司与负责人（Agent 直达对话）、关联代码目录（复制/派编码）
      - 关键里程碑节点：勾选即时驱动项目进度与健康度重算，行内回车快速添加节点
      - 关联工作台任务：正式 project_id 关联清单，一键新建项目任务或穿透查看任务
  -->
  <AppDialog
    :model-value="open"
    position="right"
    size="md"
    icon="AccountTree"
    :title="project?.name || t('today.projects.detailTitle')"
    :subtitle="drawerSubtitle"
    :loading="busy"
    @update:model-value="!$event && emit('close')"
  >
    <div v-if="project" class="proj-detail">
      <!-- 1. 五阶段生命周期流转条 -->
      <section class="proj-detail__sec">
        <div class="proj-detail__sec-head">
          <h3 class="proj-detail__sec-title">{{ t('projects.detail.lifecycleTitle') }}</h3>
          <q-btn flat dense no-caps size="sm" icon="edit" :label="t('common.edit')" @click="emit('edit', project)" />
        </div>
        <div class="proj-stage-bar" role="radiogroup" :aria-label="t('projects.detail.lifecycleTitle')">
          <button
            v-for="st in PROJECT_STAGES"
            :key="st"
            type="button"
            role="radio"
            class="proj-stage-bar__step"
            :class="[{ 'proj-stage-bar__step--on': project.stage === st }, `proj-stage-bar__step--${st}`]"
            :aria-checked="project.stage === st"
            :disabled="busy"
            @click="project.stage !== st && emit('setStage', project, st)"
          >
            {{ t(`projects.stage.${st}`) }}
          </button>
        </div>
      </section>

      <!-- 2. 独立健康度三态徽章 + 风险/延期处置 -->
      <section class="proj-detail__sec">
        <div class="proj-detail__sec-head">
          <div class="proj-detail__label-wrap">
            <h3 class="proj-detail__sec-title">{{ t('projects.form.health') }}</h3>
            <button type="button" class="app-hint-btn" :aria-label="t('projects.form.healthHint')">
              <q-icon name="error_outline" size="14px" />
              <q-tooltip max-width="280px">{{ t('projects.form.healthHint') }}</q-tooltip>
            </button>
          </div>
          <div class="proj-seg proj-seg--compact" role="radiogroup" :aria-label="t('projects.form.health')">
            <button
              v-for="hl in PROJECT_HEALTHS"
              :key="hl"
              type="button"
              role="radio"
              class="proj-seg__btn"
              :class="[
                { 'proj-seg__btn--on': project.effective_health === hl },
                project.effective_health === hl ? `proj-seg__btn--${hl}` : '',
              ]"
              :aria-checked="project.effective_health === hl"
              :disabled="busy"
              @click="onPickHealth(hl)"
            >
              {{ t(`projects.health.${hl}`) }}
            </button>
          </div>
        </div>

        <div
          v-if="project.effective_health !== 'on_track' || project.risk_note || editingRisk"
          class="proj-risk-box"
          :class="`proj-risk-box--${project.effective_health}`"
        >
          <div class="proj-risk-box__head">
            <span class="proj-health-pill" :class="`proj-health-pill--${project.effective_health}`">
              {{
                project.effective_health === 'delayed' && project.overdue_days > 0
                  ? t('projects.overdueBadge', { n: project.overdue_days })
                  : t(`projects.health.${project.effective_health}`)
              }}
            </span>
            <span class="proj-risk-box__acts">
              <button
                v-if="project.effective_health === 'delayed'"
                type="button"
                class="today-link"
                :disabled="busy"
                @click="emit('extend7d', project)"
              >
                {{ t('projects.actions.extend7d') }}
              </button>
              <button v-if="!editingRisk" type="button" class="today-link" @click="startEditRisk">
                {{ project.risk_note ? t('common.edit') : t('projects.detail.addRiskNote') }}
              </button>
            </span>
          </div>

          <form v-if="editingRisk" class="proj-risk-box__form" @submit.prevent="submitRiskNote">
            <input
              v-model="riskDraft"
              class="tk-create__input"
              type="text"
              maxlength="500"
              :placeholder="t('projects.form.riskNotePlaceholder')"
            />
            <q-btn flat dense no-caps size="sm" :label="t('common.cancel')" @click="editingRisk = false" />
            <q-btn
              unelevated
              dense
              no-caps
              size="sm"
              color="primary"
              text-color="dark"
              type="submit"
              :label="t('common.save')"
            />
          </form>
          <p v-else-if="project.risk_note" class="proj-risk-box__text">{{ project.risk_note }}</p>
        </div>
      </section>

      <!-- 3. 核心进度与排期事实格 -->
      <dl class="tk-facts">
        <div class="tk-facts__cell">
          <dt class="tk-facts__label">{{ t('projects.detail.progress') }}</dt>
          <dd class="tk-facts__val">
            <div class="proj-progress-inline">
              <strong class="today-mono">{{ project.effective_progress_pct }}%</strong>
              <span class="proj-bar">
                <span
                  class="proj-bar__fill"
                  :class="`proj-bar__fill--${barTone}`"
                  :style="{ width: `${project.effective_progress_pct}%` }"
                />
              </span>
            </div>
          </dd>
        </div>

        <div class="tk-facts__cell">
          <dt class="tk-facts__label">{{ t('projects.detail.schedule') }}</dt>
          <dd class="tk-facts__val today-mono">
            {{ formatShortDate(project.start_date) }} → {{ formatShortDate(project.target_date) }}
            <span v-if="scheduleHint" class="proj-detail__muted"> · {{ scheduleHint }}</span>
          </dd>
        </div>

        <div class="tk-facts__cell">
          <dt class="tk-facts__label">{{ t('projects.form.company') }}</dt>
          <dd class="tk-facts__val">{{ project.company_name || t('projects.form.companyDirect') }}</dd>
        </div>

        <div class="tk-facts__cell">
          <dt class="tk-facts__label">{{ t('projects.form.owner') }}</dt>
          <dd class="tk-facts__val tk-facts__val--row">
            <span>{{ project.owner_name || t('projects.form.ownerMeShort') }}</span>
            <router-link
              v-if="project.owner_kind === 'agent' && project.owner_id"
              class="today-link"
              :to="`/chat?agent=${encodeURIComponent(project.owner_id)}`"
            >
              {{ t('taskBoard.actions.openChat') }}
            </router-link>
          </dd>
        </div>

        <div v-if="project.repo_path" class="tk-facts__cell proj-detail__cell-full">
          <dt class="tk-facts__label">{{ t('today.projects.detailPath') }}</dt>
          <dd class="tk-facts__val tk-facts__val--row">
            <code class="proj-detail__path today-mono">{{ project.repo_path }}</code>
            <q-btn
              flat
              dense
              round
              size="xs"
              icon="content_copy"
              :aria-label="t('workbenchCtx.copyPath')"
              @click="copyText(project.repo_path)"
            >
              <q-tooltip>{{ t('workbenchCtx.copyPath') }}</q-tooltip>
            </q-btn>
          </dd>
        </div>
      </dl>

      <p v-if="project.goal" class="proj-detail__desc">{{ project.goal }}</p>

      <!-- 4. 主操作栏 -->
      <div class="proj-detail__acts">
        <q-btn
          unelevated
          dense
          no-caps
          color="primary"
          text-color="dark"
          icon="add_task"
          :label="t('today.projects.createProjectTask')"
          @click="onCreateTaskForProject"
        />
        <q-btn outline dense no-caps icon="smart_toy" :label="t('projects.actions.dispatchAi')" @click="onDispatchAi" />
        <q-btn
          v-if="project.repo_path || project.coding_project_name"
          outline
          dense
          no-caps
          icon="terminal"
          :label="t('today.projects.dispatchCoding')"
          @click="onDispatchCoding"
        />
      </div>

      <!-- 5. 关键里程碑节点 -->
      <section class="proj-detail__sec">
        <div class="proj-detail__sec-head">
          <h3 class="proj-detail__sec-title">
            {{ t('projects.detail.milestones') }}
            <span class="proj-detail__muted today-mono">
              {{ project.milestone_done }}/{{ project.milestone_total }}
            </span>
          </h3>
        </div>

        <ul v-if="project.milestones.length > 0" class="proj-ms-list">
          <li v-for="ms in project.milestones" :key="ms.id" class="proj-ms-row">
            <label class="proj-ms-row__check">
              <input
                type="checkbox"
                :checked="ms.done"
                :disabled="busy"
                @change="emit('toggleMilestone', project, ms, !ms.done)"
              />
              <span class="proj-ms-row__title" :class="{ 'proj-ms-row__title--done': ms.done }">
                {{ ms.title }}
              </span>
            </label>
            <span
              v-if="ms.target_date"
              class="proj-ms-row__date today-mono"
              :class="{ 'proj-ms-row__date--overdue': isMilestoneOverdue(ms) }"
            >
              {{ formatShortDate(ms.target_date) }}
            </span>
            <q-btn
              flat
              dense
              round
              size="xs"
              icon="close"
              :aria-label="t('common.delete')"
              :disable="busy"
              @click="emit('removeMilestone', project, ms.id)"
            />
          </li>
        </ul>
        <p v-else class="today-empty">{{ t('projects.detail.noMilestones') }}</p>

        <form class="proj-ms-add" @submit.prevent="submitNewMilestone">
          <input
            v-model="newMsTitle"
            class="tk-create__input"
            type="text"
            maxlength="140"
            :placeholder="t('projects.detail.milestonePlaceholder')"
          />
          <input v-model="newMsDate" class="tk-create__input proj-ms-add__date today-mono" type="date" />
          <q-btn
            flat
            dense
            no-caps
            size="sm"
            icon="add"
            type="submit"
            :disable="!newMsTitle.trim() || busy"
            :label="t('today.tasks.add')"
          />
        </form>
      </section>

      <!-- 6. 关联工作台任务 -->
      <section class="proj-detail__sec">
        <div class="proj-detail__sec-head">
          <h3 class="proj-detail__sec-title">
            {{ t('today.projects.linkedWorkbenchTasks') }}
            <span class="proj-detail__muted today-mono">
              {{ project.task_done }}/{{ Math.max(project.task_total, linkedTasks.length) }}
            </span>
          </h3>
        </div>
        <p v-if="linkedTasks.length === 0" class="today-empty">{{ t('projects.detail.noLinkedTasks') }}</p>
        <ul v-else class="proj-detail__list">
          <li v-for="ot in linkedTasks" :key="ot.id" class="proj-detail__row">
            <button type="button" class="proj-detail__row-btn" @click="emit('openTask', ot)">
              <span class="proj-detail__row-title" :class="{ 'proj-ms-row__title--done': ot.status === 'done' }">
                {{ ot.title }}
              </span>
              <span class="proj-detail__row-meta today-mono">
                {{ ot.assignee_name || t('taskBoard.detail.ownerMe') }} ·
                {{
                  t(
                    `projects.taskState.${ot.status === 'done' ? 'done' : ot.status === 'doing' || ot.assignee_kind ? 'doing' : 'open'}`,
                  )
                }}
              </span>
            </button>
          </li>
        </ul>
      </section>

      <!-- 7. 危险区：删除项目 -->
      <div class="proj-detail__danger">
        <q-btn
          v-if="!confirmingDelete"
          flat
          dense
          no-caps
          color="negative"
          icon="delete_outline"
          :label="t('projects.actions.deleteProject')"
          @click="confirmingDelete = true"
        />
        <div v-else class="proj-detail__confirm" role="alert">
          <span>{{ t('projects.detail.deleteConfirm') }}</span>
          <q-btn flat dense no-caps size="sm" :label="t('common.cancel')" @click="confirmingDelete = false" />
          <q-btn
            unelevated
            dense
            no-caps
            size="sm"
            color="negative"
            :label="t('common.delete')"
            @click="onConfirmDelete"
          />
        </div>
      </div>
    </div>
  </AppDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import AppDialog from '../common/AppDialog.vue';
import { openAssign } from '../../features/conversations/assign';
import type {
  OfficeProjectHealth,
  OfficeProjectMilestoneRow,
  OfficeProjectRow,
  OfficeProjectStage,
  OfficeTaskRow,
} from '../../features/office/types';
import {
  dateInputToIso,
  daysUntilTarget,
  formatShortDate,
  PROJECT_HEALTHS,
  PROJECT_STAGES,
} from '../../features/projects/model';

const props = withDefaults(
  defineProps<{
    open: boolean;
    project: OfficeProjectRow | null;
    linkedTasks?: OfficeTaskRow[];
    busy?: boolean;
  }>(),
  {
    linkedTasks: () => [],
    busy: false,
  },
);

const emit = defineEmits<{
  close: [];
  edit: [project: OfficeProjectRow];
  setStage: [project: OfficeProjectRow, stage: OfficeProjectStage];
  setHealth: [project: OfficeProjectRow, health: OfficeProjectHealth];
  saveRiskNote: [project: OfficeProjectRow, riskNote: string];
  extend7d: [project: OfficeProjectRow];
  addMilestone: [project: OfficeProjectRow, title: string, targetIso: string];
  toggleMilestone: [project: OfficeProjectRow, milestone: OfficeProjectMilestoneRow, done: boolean];
  removeMilestone: [project: OfficeProjectRow, milestoneId: string];
  createTask: [project: OfficeProjectRow];
  openTask: [task: OfficeTaskRow];
  delete: [project: OfficeProjectRow];
  say: [text: string, error?: boolean];
}>();

const { t } = useI18n();

const editingRisk = ref(false);
const riskDraft = ref('');
const newMsTitle = ref('');
const newMsDate = ref('');
const confirmingDelete = ref(false);

watch(
  () => props.project?.id,
  () => {
    editingRisk.value = false;
    confirmingDelete.value = false;
    newMsTitle.value = '';
    newMsDate.value = '';
  },
);

const drawerSubtitle = computed(() => {
  const p = props.project;
  if (!p) return '';
  const code = p.code ? `${p.code} · ` : '';
  return `${code}${t(`projects.category.${p.category}`)} · ${t(`projects.priority.${p.priority}`)}`;
});

const barTone = computed(() => {
  const p = props.project;
  if (!p) return 'active';
  if (p.stage === 'completed') return 'completed';
  if (p.effective_health === 'delayed') return 'delayed';
  if (p.effective_health === 'at_risk') return 'at_risk';
  return 'active';
});

const scheduleHint = computed(() => {
  const p = props.project;
  if (!p || p.stage === 'completed') return '';
  if (p.overdue_days > 0) return t('projects.overdueBadge', { n: p.overdue_days });
  const left = daysUntilTarget(p.target_date);
  if (left === null) return '';
  if (left === 0) return t('projects.dueToday');
  if (left > 0) return t('projects.daysLeft', { n: left });
  return '';
});

function isMilestoneOverdue(ms: OfficeProjectMilestoneRow): boolean {
  if (ms.done || !ms.target_date) return false;
  const left = daysUntilTarget(ms.target_date);
  return left !== null && left < 0;
}

function onPickHealth(hl: OfficeProjectHealth) {
  if (!props.project) return;
  emit('setHealth', props.project, hl);
  if (hl !== 'on_track' && !props.project.risk_note) {
    riskDraft.value = '';
    editingRisk.value = true;
  }
}

function startEditRisk() {
  riskDraft.value = props.project?.risk_note ?? '';
  editingRisk.value = true;
}

function submitRiskNote() {
  if (!props.project) return;
  emit('saveRiskNote', props.project, riskDraft.value.trim());
  editingRisk.value = false;
}

function submitNewMilestone() {
  if (!props.project || !newMsTitle.value.trim()) return;
  const iso = newMsDate.value ? dateInputToIso(newMsDate.value) : '';
  emit('addMilestone', props.project, newMsTitle.value.trim(), iso);
  newMsTitle.value = '';
  newMsDate.value = '';
}

async function copyText(text: string) {
  if (!text) return;
  try {
    await navigator.clipboard?.writeText(text);
    emit('say', t('workbenchCtx.copied'));
  } catch {
    // ignore
  }
}

function onCreateTaskForProject() {
  if (!props.project) return;
  const target = props.project;
  emit('close');
  emit('createTask', target);
}

function onDispatchAi() {
  if (!props.project) return;
  const p = props.project;
  emit('close');
  openAssign({
    to: p.owner_kind === 'agent' && p.owner_id ? 'agent' : undefined,
    prefer: p.owner_kind === 'agent' && p.owner_id ? `agent:${p.owner_id}` : undefined,
    text: `[${p.name}] `,
  });
}

function onDispatchCoding() {
  if (!props.project) return;
  const p = props.project;
  emit('close');
  openAssign({ to: 'tool', text: `[${p.name}] ` });
}

function onConfirmDelete() {
  if (!props.project) return;
  confirmingDelete.value = false;
  emit('delete', props.project);
}
</script>
