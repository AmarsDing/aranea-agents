<template>
  <!--
    新建 / 编辑项目居中弹框（严格遵循 AGENTS.md §6 #17-#21）：
      - 全表单统一双列 1fr:1fr 左对齐轴，所有标签行固定 24px 等高，所有输入/下拉/分段/滑块容器固定 38px 等高，左右像素级水平齐平
      - 补充说明全部采用 AppHintTip 紧贴 2-6 字标签（零常驻说明墙）
      - 新建态顶部提供单行「模拟数据快填」预设胶囊，一键填入完整立项示例与初始里程碑
  -->
  <AppDialog
    :model-value="open"
    position="standard"
    size="lg"
    :icon="editing ? 'edit_note' : 'rocket_launch'"
    :title="editing ? t('projects.form.editTitle') : t('projects.form.createTitle')"
    :loading="submitting"
    @update:model-value="!$event && onClose()"
  >
    <form id="proj-upsert-form" class="tk-create proj-form" @submit.prevent="onSubmit">
      <!-- 0. 新建态：单行模拟数据一键快填 -->
      <div v-if="!editing" class="proj-form__samples">
        <span class="proj-form__samples-label">{{ t('projects.form.sampleFillLabel') }}</span>
        <div class="proj-form__samples-list">
          <button
            v-for="(tpl, idx) in sampleTemplates"
            :key="tpl.code"
            type="button"
            class="tk-create__chip"
            :class="{ 'tk-create__chip--on': activeTemplateIdx === idx }"
            @click="applySampleTemplate(idx)"
          >
            {{ tpl.chipLabel }}
          </button>
        </div>
      </div>

      <!-- 1. 项目名称 + 项目代号（统一 1fr:1fr 轴、24px 标签行、38px 控件高） -->
      <div class="proj-form__grid">
        <div class="tk-create__field">
          <div class="proj-form__label-row">
            <label class="tk-create__label" for="pf-name">
              {{ t('projects.form.name') }} <span class="tk-create__req">*</span>
            </label>
          </div>
          <input
            id="pf-name"
            ref="nameInputEl"
            v-model="form.name"
            class="tk-create__input"
            type="text"
            maxlength="120"
            required
            :placeholder="t('projects.form.namePlaceholder')"
          />
        </div>

        <div class="tk-create__field">
          <div class="proj-form__label-row">
            <span class="proj-form__label-inline">
              <label class="tk-create__label" for="pf-code">{{ t('projects.form.code') }}</label>
              <AppHintTip :text="t('projects.form.codeHint')" />
            </span>
          </div>
          <input
            id="pf-code"
            v-model="form.code"
            class="tk-create__input today-mono"
            type="text"
            maxlength="24"
            :placeholder="t('projects.form.codePlaceholder')"
          />
        </div>
      </div>

      <!-- 2. 当前阶段（五等分） + 进度健康度（三等分） -->
      <div class="proj-form__grid">
        <div class="tk-create__field">
          <div class="proj-form__label-row">
            <span class="tk-create__label">{{ t('projects.form.stage') }}</span>
          </div>
          <div class="proj-seg proj-seg--field" role="radiogroup" :aria-label="t('projects.form.stage')">
            <button
              v-for="st in PROJECT_STAGES"
              :key="st"
              type="button"
              role="radio"
              class="proj-seg__btn"
              :class="{ 'proj-seg__btn--on': form.stage === st }"
              :aria-checked="form.stage === st"
              @click="form.stage = st"
            >
              {{ t(`projects.stage.${st}`) }}
            </button>
          </div>
        </div>

        <div class="tk-create__field">
          <div class="proj-form__label-row">
            <span class="proj-form__label-inline">
              <span class="tk-create__label">{{ t('projects.form.health') }}</span>
              <AppHintTip :text="t('projects.form.healthHint')" />
            </span>
          </div>
          <div class="proj-seg proj-seg--field" role="radiogroup" :aria-label="t('projects.form.health')">
            <button
              v-for="hl in PROJECT_HEALTHS"
              :key="hl"
              type="button"
              role="radio"
              class="proj-seg__btn"
              :class="[{ 'proj-seg__btn--on': form.health === hl }, form.health === hl ? `proj-seg__btn--${hl}` : '']"
              :aria-checked="form.health === hl"
              @click="form.health = hl"
            >
              {{ t(`projects.health.${hl}`) }}
            </button>
          </div>
        </div>
      </div>

      <!-- 3. 项目类型 + 优先级（三等分） -->
      <div class="proj-form__grid">
        <div class="tk-create__field">
          <div class="proj-form__label-row">
            <label class="tk-create__label" for="pf-cat">{{ t('projects.form.category') }}</label>
          </div>
          <AppSelect
            id="pf-cat"
            :model-value="form.category"
            :options="categorySelectOptions"
            :aria-label="t('projects.form.category')"
            @update:model-value="(v) => (form.category = v as OfficeProjectCategory)"
          />
        </div>

        <div class="tk-create__field">
          <div class="proj-form__label-row">
            <span class="tk-create__label">{{ t('projects.form.priority') }}</span>
          </div>
          <div class="proj-seg proj-seg--field" role="radiogroup" :aria-label="t('projects.form.priority')">
            <button
              v-for="pr in PROJECT_PRIORITIES"
              :key="pr"
              type="button"
              role="radio"
              class="proj-seg__btn"
              :class="{ 'proj-seg__btn--on': form.priority === pr }"
              :aria-checked="form.priority === pr"
              @click="form.priority = pr"
            >
              {{ t(`projects.priority.${pr}`) }}
            </button>
          </div>
        </div>
      </div>

      <!-- 4. 计划开始日 + 计划交付日（标签行严格 24px，左右日期框顶底像素齐平） -->
      <div class="proj-form__grid">
        <div class="tk-create__field">
          <div class="proj-form__label-row">
            <label class="tk-create__label" for="pf-start">{{ t('projects.form.startDate') }}</label>
          </div>
          <input id="pf-start" v-model="form.startDate" class="tk-create__input today-mono" type="date" />
        </div>

        <div class="tk-create__field">
          <div class="proj-form__label-row">
            <label class="tk-create__label" for="pf-target">{{ t('projects.form.targetDate') }}</label>
            <div class="tk-create__presets">
              <button type="button" class="tk-create__chip proj-form__preset" @click="applyTargetOffset(7)">
                {{ t('projects.form.preset7d') }}
              </button>
              <button type="button" class="tk-create__chip proj-form__preset" @click="applyTargetOffset(14)">
                {{ t('projects.form.preset14d') }}
              </button>
              <button type="button" class="tk-create__chip proj-form__preset" @click="applyTargetOffset(30)">
                {{ t('projects.form.preset30d') }}
              </button>
            </div>
          </div>
          <input id="pf-target" v-model="form.targetDate" class="tk-create__input today-mono" type="date" />
        </div>
      </div>

      <!-- 5. 归属公司 + 项目负责人 -->
      <div class="proj-form__grid">
        <div class="tk-create__field">
          <div class="proj-form__label-row">
            <span class="proj-form__label-inline">
              <label class="tk-create__label" for="pf-company">{{ t('projects.form.company') }}</label>
              <AppHintTip :text="t('projects.form.companyHint')" />
            </span>
          </div>
          <AppSelect
            id="pf-company"
            v-model="selectedCompanyKey"
            icon="business"
            :options="companySelectOptions"
            :aria-label="t('projects.form.company')"
            @change="onCompanyPicked"
          />
        </div>

        <div class="tk-create__field">
          <div class="proj-form__label-row">
            <label class="tk-create__label" for="pf-owner">{{ t('projects.form.owner') }}</label>
          </div>
          <AppSelect
            id="pf-owner"
            v-model="selectedOwnerKey"
            icon="person_outline"
            :options="ownerSelectOptions"
            :aria-label="t('projects.form.owner')"
          />
        </div>
      </div>

      <!-- 6. 关联工作目录 + 基准进度（38px 等高框体内嵌滑块与等宽数值） -->
      <div class="proj-form__grid">
        <div class="tk-create__field">
          <div class="proj-form__label-row">
            <span class="proj-form__label-inline">
              <label class="tk-create__label" for="pf-dir">{{ t('projects.form.repoDir') }}</label>
              <AppHintTip :text="t('projects.form.repoDirHint')" />
            </span>
          </div>
          <AppSelect
            id="pf-dir"
            v-model="selectedDirName"
            icon="folder_open"
            :options="dirSelectOptions"
            :aria-label="t('projects.form.repoDir')"
            @change="onDirPicked"
          />
        </div>

        <div class="tk-create__field">
          <div class="proj-form__label-row">
            <label class="tk-create__label" for="pf-pct">{{ t('projects.form.baseProgress') }}</label>
          </div>
          <div class="proj-form__range-box">
            <input
              id="pf-pct"
              v-model.number="form.progressPct"
              class="proj-form__range"
              type="range"
              min="0"
              max="100"
              step="5"
            />
            <span class="proj-form__pct-val today-mono">{{ form.progressPct }}%</span>
          </div>
        </div>
      </div>

      <!-- 7. 项目目标与交付物 -->
      <div class="tk-create__field">
        <div class="proj-form__label-row">
          <label class="tk-create__label" for="pf-goal">{{ t('projects.form.goal') }}</label>
        </div>
        <textarea
          id="pf-goal"
          v-model="form.goal"
          class="tk-create__textarea"
          rows="2"
          maxlength="2000"
          :placeholder="t('projects.form.goalPlaceholder')"
        />
      </div>

      <!-- 8. 风险或延期说明 -->
      <div v-if="form.health !== 'on_track' || form.riskNote" class="tk-create__field">
        <div class="proj-form__label-row">
          <label class="tk-create__label" for="pf-risk">{{ t('projects.form.riskNote') }}</label>
        </div>
        <input
          id="pf-risk"
          v-model="form.riskNote"
          class="tk-create__input"
          type="text"
          maxlength="500"
          :placeholder="t('projects.form.riskNotePlaceholder')"
        />
      </div>

      <!-- 9. 初始里程碑 -->
      <div v-if="!editing" class="tk-create__field">
        <div class="proj-form__label-row">
          <span class="tk-create__label">{{ t('projects.form.initialMilestones') }}</span>
          <button type="button" class="tk-create__chip proj-form__preset" @click="addDraftMilestone">
            + {{ t('projects.detail.addMilestone') }}
          </button>
        </div>
        <div v-if="draftMilestones.length > 0" class="proj-form__ms-list">
          <div v-for="(ms, idx) in draftMilestones" :key="idx" class="proj-form__ms-row">
            <span class="proj-form__ms-idx today-mono">M{{ idx + 1 }}</span>
            <input
              v-model="ms.title"
              class="tk-create__input proj-form__ms-title"
              type="text"
              maxlength="140"
              :placeholder="t('projects.detail.milestonePlaceholder')"
            />
            <input v-model="ms.targetDate" class="tk-create__input proj-form__ms-date today-mono" type="date" />
            <q-btn
              flat
              dense
              round
              size="xs"
              icon="close"
              :aria-label="t('common.delete')"
              @click="removeDraftMilestone(idx)"
            />
          </div>
        </div>
      </div>

      <p v-if="errorText" class="today-note today-note--danger" role="alert">{{ errorText }}</p>
    </form>

    <template #actions>
      <q-btn flat dense no-caps :label="t('common.cancel')" :disable="submitting" @click="onClose" />
      <q-btn
        unelevated
        dense
        no-caps
        color="primary"
        text-color="dark"
        type="submit"
        form="proj-upsert-form"
        icon="check"
        :loading="submitting"
        :disable="!form.name.trim()"
        :label="editing ? t('common.save') : t('projects.form.createSubmit')"
      />
    </template>
  </AppDialog>
</template>

<script setup lang="ts">
import { computed, nextTick, reactive, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import AppDialog from '../../../components/common/AppDialog.vue';
import AppHintTip from '../../../components/common/AppHintTip.vue';
import AppSelect, { type AppSelectOption } from '../../../components/common/AppSelect.vue';
import type { CodingProject } from '../../coding/api';
import type { CompanyNode } from '../../company/tree';
import type { CreateOfficeProjectInput, UpdateOfficeProjectPatch } from '../../office/api';
import type {
  OfficeProjectCategory,
  OfficeProjectHealth,
  OfficeProjectPriority,
  OfficeProjectRow,
  OfficeProjectStage,
} from '../../office/types';
import { parseKratosApiError } from '../../../utils/kratosError';
import {
  dateInputToIso,
  PROJECT_CATEGORIES,
  PROJECT_HEALTHS,
  PROJECT_PRIORITIES,
  PROJECT_STAGES,
  toDateInputValue,
} from '../model';
import type { ProjectOwnerOption } from '../useProjects';

const props = withDefaults(
  defineProps<{
    open: boolean;
    project?: OfficeProjectRow | null;
    companies?: CompanyNode[];
    codingDirs?: CodingProject[];
    ownerOptions?: ProjectOwnerOption[];
  }>(),
  {
    project: null,
    companies: () => [],
    codingDirs: () => [],
    ownerOptions: () => [],
  },
);

const emit = defineEmits<{
  close: [];
  submitCreate: [input: CreateOfficeProjectInput, done: (err?: unknown) => void];
  submitUpdate: [id: string, patch: UpdateOfficeProjectPatch, done: (err?: unknown) => void];
}>();

const { t } = useI18n();
const nameInputEl = ref<HTMLInputElement | null>(null);
const submitting = ref(false);
const errorText = ref('');
const activeTemplateIdx = ref(-1);

const editing = computed(() => Boolean(props.project?.id));

const form = reactive({
  name: '',
  code: '',
  category: 'product_rd' as OfficeProjectCategory,
  stage: 'active' as OfficeProjectStage,
  health: 'on_track' as OfficeProjectHealth,
  priority: 'normal' as OfficeProjectPriority,
  startDate: '',
  targetDate: '',
  goal: '',
  riskNote: '',
  progressPct: 0,
  companyName: '',
  repoPath: '',
});

const selectedCompanyKey = ref('');
const selectedOwnerKey = ref('me');
const selectedDirName = ref('');
const draftMilestones = ref<Array<{ title: string; targetDate: string }>>([]);

const categorySelectOptions = computed<AppSelectOption[]>(() =>
  PROJECT_CATEGORIES.map((cat) => ({
    value: cat,
    label: t(`projects.category.${cat}`),
  })),
);

const companySelectOptions = computed<AppSelectOption[]>(() => [
  { value: '', label: t('projects.form.companyDirect') },
  ...props.companies.map((comp) => ({
    value: comp.id,
    label: comp.name,
  })),
]);

const ownerSelectOptions = computed<AppSelectOption[]>(() => [
  { value: 'me', label: t('projects.form.ownerMe') },
  ...props.ownerOptions.map((opt) => ({
    value: opt.key,
    label: opt.name,
    caption: opt.roleHint || undefined,
  })),
]);

const dirSelectOptions = computed<AppSelectOption[]>(() => [
  { value: '', label: t('projects.form.repoNone') },
  ...props.codingDirs
    .filter((dir) => Boolean(dir.name))
    .map((dir) => ({
      value: dir.name ?? '',
      label: dir.name ?? '',
      caption: dir.path || undefined,
      icon: 'folder_open',
    })),
]);

function offsetDateStr(days: number): string {
  const d = new Date();
  d.setDate(d.getDate() + days);
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

type SampleTemplate = {
  chipLabel: string;
  name: string;
  code: string;
  category: OfficeProjectCategory;
  stage: OfficeProjectStage;
  health: OfficeProjectHealth;
  priority: OfficeProjectPriority;
  startOffset: number;
  targetOffset: number;
  progressPct: number;
  goal: string;
  riskNote: string;
  milestones: Array<{ title: string; offset: number }>;
};

const sampleTemplates = computed<SampleTemplate[]>(() => [
  {
    chipLabel: t('projects.form.tplGameChip'),
    name: t('projects.form.tplGameName'),
    code: 'CCGS-ED1',
    category: 'product_rd',
    stage: 'active',
    health: 'on_track',
    priority: 'high',
    startOffset: -5,
    targetOffset: 21,
    progressPct: 35,
    goal: t('projects.form.tplGameGoal'),
    riskNote: '',
    milestones: [
      { title: t('projects.form.tplGameMs1'), offset: 4 },
      { title: t('projects.form.tplGameMs2'), offset: 12 },
      { title: t('projects.form.tplGameMs3'), offset: 21 },
    ],
  },
  {
    chipLabel: t('projects.form.tplGrowthChip'),
    name: t('projects.form.tplGrowthName'),
    code: 'MKT-CNY',
    category: 'business_ops',
    stage: 'active',
    health: 'delayed',
    priority: 'urgent',
    startOffset: -18,
    targetOffset: -3,
    progressPct: 45,
    goal: t('projects.form.tplGrowthGoal'),
    riskNote: t('projects.form.tplGrowthRisk'),
    milestones: [
      { title: t('projects.form.tplGrowthMs1'), offset: -10 },
      { title: t('projects.form.tplGrowthMs2'), offset: -3 },
    ],
  },
  {
    chipLabel: t('projects.form.tplInfraChip'),
    name: t('projects.form.tplInfraName'),
    code: 'OPS-SEC2',
    category: 'infra_internal',
    stage: 'planning',
    health: 'at_risk',
    priority: 'normal',
    startOffset: 0,
    targetOffset: 15,
    progressPct: 10,
    goal: t('projects.form.tplInfraGoal'),
    riskNote: t('projects.form.tplInfraRisk'),
    milestones: [
      { title: t('projects.form.tplInfraMs1'), offset: 6 },
      { title: t('projects.form.tplInfraMs2'), offset: 15 },
    ],
  },
]);

function applySampleTemplate(idx: number) {
  const tpl = sampleTemplates.value[idx];
  if (!tpl) return;
  activeTemplateIdx.value = idx;
  form.name = tpl.name;
  form.code = tpl.code;
  form.category = tpl.category;
  form.stage = tpl.stage;
  form.health = tpl.health;
  form.priority = tpl.priority;
  form.startDate = offsetDateStr(tpl.startOffset);
  form.targetDate = offsetDateStr(tpl.targetOffset);
  form.progressPct = tpl.progressPct;
  form.goal = tpl.goal;
  form.riskNote = tpl.riskNote;
  draftMilestones.value = tpl.milestones.map((m) => ({
    title: m.title,
    targetDate: offsetDateStr(m.offset),
  }));
}

function applyTargetOffset(days: number) {
  form.targetDate = offsetDateStr(days);
  if (!form.startDate) {
    form.startDate = offsetDateStr(0);
  }
}

function onCompanyPicked() {
  const hit = props.companies.find((c) => c.id === selectedCompanyKey.value);
  form.companyName = hit?.name ?? '';
  if (hit?.ceo?.id && selectedOwnerKey.value === 'me') {
    const opt = props.ownerOptions.find((o) => o.id === hit.ceo!.id);
    if (opt) selectedOwnerKey.value = opt.key;
  }
}

function onDirPicked() {
  const hit = props.codingDirs.find((d) => d.name === selectedDirName.value);
  form.repoPath = hit?.path ?? '';
}

function addDraftMilestone() {
  if (draftMilestones.value.length >= 10) return;
  draftMilestones.value.push({ title: '', targetDate: form.targetDate || '' });
}

function removeDraftMilestone(idx: number) {
  draftMilestones.value.splice(idx, 1);
}

function hydrateFromProps() {
  errorText.value = '';
  activeTemplateIdx.value = -1;
  const p = props.project;
  if (p) {
    form.name = p.name;
    form.code = p.code;
    form.category = p.category || 'product_rd';
    form.stage = p.stage || 'active';
    form.health = p.health || 'on_track';
    form.priority = p.priority || 'normal';
    form.startDate = toDateInputValue(p.start_date);
    form.targetDate = toDateInputValue(p.target_date);
    form.goal = p.goal || '';
    form.riskNote = p.risk_note || '';
    form.progressPct = p.progress_pct ?? 0;
    form.companyName = p.company_name || '';
    form.repoPath = p.repo_path || '';

    const byId = p.company_id ? props.companies.find((c) => c.id === p.company_id) : null;
    const byName = !byId && p.company_name ? props.companies.find((c) => c.name === p.company_name) : null;
    selectedCompanyKey.value = byId?.id ?? byName?.id ?? '';

    if (p.owner_kind === 'agent' && p.owner_id) {
      selectedOwnerKey.value = `agent:${p.owner_id}`;
    } else {
      selectedOwnerKey.value = 'me';
    }
    selectedDirName.value = p.coding_project_name || '';
    draftMilestones.value = [];
  } else {
    form.name = '';
    form.code = '';
    form.category = 'product_rd';
    form.stage = 'active';
    form.health = 'on_track';
    form.priority = 'normal';
    form.startDate = offsetDateStr(0);
    form.targetDate = '';
    form.goal = '';
    form.riskNote = '';
    form.progressPct = 0;
    form.companyName = '';
    form.repoPath = '';
    selectedCompanyKey.value = '';
    selectedOwnerKey.value = 'me';
    selectedDirName.value = '';
    draftMilestones.value = [];
  }
}

function resolveOwnerFields() {
  if (selectedOwnerKey.value === 'me') {
    return { owner_kind: 'me' as const, owner_id: '', owner_name: t('projects.form.ownerMeShort') };
  }
  const hit = props.ownerOptions.find((o) => o.key === selectedOwnerKey.value);
  if (hit) {
    return { owner_kind: 'agent' as const, owner_id: hit.id, owner_name: hit.name };
  }
  return { owner_kind: 'me' as const, owner_id: '', owner_name: t('projects.form.ownerMeShort') };
}

function onClose() {
  if (submitting.value) return;
  emit('close');
}

function onSubmit() {
  if (!form.name.trim() || submitting.value) return;
  if (form.startDate && form.targetDate && form.targetDate < form.startDate) {
    errorText.value = t('projects.form.dateOrderError');
    return;
  }

  submitting.value = true;
  errorText.value = '';

  const comp = props.companies.find((c) => c.id === selectedCompanyKey.value);
  const companyId = comp?.id ?? '';
  const companyName = comp?.name ?? (selectedCompanyKey.value ? form.companyName : '');
  const dirHit = props.codingDirs.find((d) => d.name === selectedDirName.value);
  const codingProjectName = dirHit?.name ?? '';
  const repoPath = dirHit?.path ?? '';
  const owner = resolveOwnerFields();

  const finish = (err?: unknown) => {
    submitting.value = false;
    if (err) {
      errorText.value = parseKratosApiError(err).message || t('today.projects.failed');
    } else {
      emit('close');
    }
  };

  if (editing.value && props.project) {
    emit(
      'submitUpdate',
      props.project.id,
      {
        name: form.name.trim(),
        code: form.code.trim().toUpperCase(),
        category: form.category,
        stage: form.stage,
        health: form.health,
        priority: form.priority,
        goal: form.goal.trim(),
        risk_note: form.riskNote.trim(),
        company_id: companyId,
        company_name: companyName,
        ...owner,
        coding_project_name: codingProjectName,
        repo_path: repoPath,
        progress_pct: form.progressPct,
        start_date: form.startDate ? dateInputToIso(form.startDate) : null,
        target_date: form.targetDate ? dateInputToIso(form.targetDate) : null,
      },
      finish,
    );
  } else {
    emit(
      'submitCreate',
      {
        name: form.name.trim(),
        code: form.code.trim().toUpperCase(),
        category: form.category,
        stage: form.stage,
        health: form.health,
        priority: form.priority,
        goal: form.goal.trim(),
        risk_note: form.riskNote.trim(),
        company_id: companyId,
        company_name: companyName,
        ...owner,
        coding_project_name: codingProjectName,
        repo_path: repoPath,
        progress_pct: form.progressPct,
        start_date: form.startDate ? dateInputToIso(form.startDate) : '',
        target_date: form.targetDate ? dateInputToIso(form.targetDate) : '',
        milestones: draftMilestones.value
          .filter((m) => m.title.trim())
          .map((m) => ({
            title: m.title.trim(),
            target_date: m.targetDate ? dateInputToIso(m.targetDate) : '',
          })),
      },
      finish,
    );
  }
}

watch(
  () => props.open,
  (isOpen) => {
    if (isOpen) {
      hydrateFromProps();
      void nextTick(() => nameInputEl.value?.focus());
    }
  },
);
</script>
