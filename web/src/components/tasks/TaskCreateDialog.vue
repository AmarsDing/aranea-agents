<template>
  <!--
    新建任务居中弹框（position="standard"，强制居中模态框）：
      Container: approved
      1. 执行方式三选一（自己待办 / 立即开始 / 直接派给 AI）
      2. 派给 AI 时采用图4同款「派给谁」级联选择器（支持精灵 / 编码工具直派 / 公司总经理 / 悬停部门选主管或个人；选编码工具时同排展示目标项目）
      3. 任务标题 + 说明正文
      4. 截止时间（含快捷预设 + 内嵌清空）与附件资料严格同高双列水平齐平
  -->
  <AppDialog
    :model-value="open"
    position="standard"
    size="md"
    icon="add_task"
    :title="t('taskBoard.createDialog.title')"
    :loading="submitting"
    @update:model-value="!$event && close()"
  >
    <form id="tk-create-form" class="tk-create" @submit.prevent="submit">
      <!-- 1. 执行方式 -->
      <div class="tk-create__field">
        <span class="tk-create__label">{{ t('taskBoard.createDialog.modeLabel') }}</span>
        <div class="tk-create__modes" role="radiogroup" :aria-label="t('taskBoard.createDialog.modeLabel')">
          <button
            v-for="m in modes"
            :key="m.key"
            type="button"
            role="radio"
            class="tk-create__mode"
            :class="{ 'tk-create__mode--on': form.mode === m.key }"
            :aria-checked="form.mode === m.key"
            @click="selectMode(m.key)"
          >
            <q-icon :name="m.icon" size="16px" aria-hidden="true" />
            <span>{{ m.label }}</span>
          </button>
        </div>
      </div>

      <!-- 2. 标题 -->
      <div class="tk-create__field">
        <div class="tk-create__label-row">
          <label class="tk-create__label" for="tk-create-title">
            {{ t('taskBoard.createDialog.titleLabel') }}
            <span class="tk-create__req">*</span>
          </label>
        </div>
        <input
          id="tk-create-title"
          ref="titleInputEl"
          v-model="form.title"
          class="tk-create__input"
          type="text"
          maxlength="200"
          required
          :placeholder="t('taskBoard.createDialog.titlePlaceholder')"
        />
      </div>

      <!-- 3. 派给 AI 时：图4同款级联选择器（选编码工具时右侧并排联动目标项目） -->
      <div
        v-if="form.mode === 'ai'"
        class="tk-create__dispatch-row"
        :class="{ 'tk-create__dispatch-row--split': selectedRecipient?.kind === 'tool' }"
      >
        <div class="tk-create__field">
          <div class="tk-create__label-row">
            <span class="tk-create__label">
              {{ t('taskBoard.createDialog.recipientLabel') }}
              <span class="tk-create__req">*</span>
            </span>
          </div>

          <button
            type="button"
            class="tk-create__target-btn"
            :class="{ 'tk-create__target-btn--open': pickerOpen }"
            data-test="tk-create-target-btn"
            :aria-expanded="pickerOpen"
          >
            <template v-if="selectedRecipient">
              <img
                v-if="selectedRecipient.kind === 'tool' && selectedRecipient.icon"
                :src="selectedRecipient.icon"
                alt=""
                class="tk-create__target-logo"
              />
              <span
                v-else-if="isSpiritRecipient(selectedRecipient) && !selectedRecipient.icon"
                class="tk-create__target-badge-icon"
                aria-hidden="true"
              >
                <q-icon name="auto_awesome" size="14px" />
              </span>
              <AgentAvatarQ
                v-else-if="selectedRecipient.kind === 'agent'"
                :icon="selectedRecipient.icon || ''"
                :alt="selectedRecipient.name"
                size="22px"
                rounded
              />
              <span v-else class="tk-create__target-badge-icon" aria-hidden="true">
                <q-icon
                  :name="
                    selectedRecipient.kind === 'tool'
                      ? 'terminal'
                      : selectedRecipient.kind === 'flow'
                        ? 'account_tree'
                        : 'groups'
                  "
                  size="14px"
                />
              </span>

              <span class="tk-create__target-name">
                {{ isSpiritRecipient(selectedRecipient) ? t('chat.to.spirit') : selectedRecipient.name }}
              </span>
              <span class="tk-create__target-tag">{{ selectedKindTag }}</span>
              <span class="tk-create__target-ready">
                <i class="tk-create__target-dot" aria-hidden="true" />
                <span>{{ t('chat.to.status.ready') }}</span>
              </span>
            </template>
            <template v-else>
              <span class="tk-create__target-placeholder">{{ t('taskBoard.createDialog.recipientLabel') }}</span>
            </template>

            <q-icon name="expand_more" size="16px" class="tk-create__target-arrow" aria-hidden="true" />

            <q-menu
              v-model="pickerOpen"
              anchor="bottom left"
              self="top left"
              :offset="[0, 6]"
              class="tk-pick"
              @before-show="onPickerShow"
              @hide="onPickerHide"
            >
              <TaskAssigneePopover
                ref="popoverEl"
                :selected-key="selectedRecipientKey"
                :project="selectedProject"
                @pick="onPickRecipient"
              />
            </q-menu>
          </button>
        </div>

        <div v-if="selectedRecipient?.kind === 'tool'" class="tk-create__field">
          <div class="tk-create__label-row">
            <label class="tk-create__label" for="tk-create-project">
              {{ t('taskBoard.createDialog.projectLabel') }}
            </label>
          </div>
          <AppSelect
            id="tk-create-project"
            v-model="selectedProject"
            icon="folder_open"
            :options="codingProjectOptions"
            :placeholder="t('taskBoard.createDialog.projectEmpty')"
            :aria-label="t('taskBoard.createDialog.projectLabel')"
            :disabled="codingProjects.length === 0"
          />
        </div>
      </div>

      <!-- 若所选标准流程声明了额外必填状态变量，按需展示紧凑参数输入 -->
      <div
        v-if="form.mode === 'ai' && selectedRecipient?.kind === 'flow' && (selectedRecipient.flowRequiredFields?.length ?? 0) > 0"
        class="tk-create__field"
      >
        <div
          v-for="fieldName in selectedRecipient.flowRequiredFields"
          :key="fieldName"
          class="tk-create__field"
        >
          <div class="tk-create__label-row">
            <label class="tk-create__label" :for="`tk-flow-field-${fieldName}`">
              {{ fieldName }}
              <span class="tk-create__req">*</span>
            </label>
          </div>
          <input
            :id="`tk-flow-field-${fieldName}`"
            v-model="flowFieldValues[fieldName]"
            class="tk-create__input"
            type="text"
            :placeholder="t('taskBoard.createDialog.flowFieldPlaceholder', { name: fieldName })"
          />
        </div>
      </div>

      <!-- 4. 说明 -->
      <div class="tk-create__field">
        <div class="tk-create__label-row">
          <label class="tk-create__label" for="tk-create-body">
            {{ t('taskBoard.createDialog.bodyLabel') }}
          </label>
        </div>
        <textarea
          id="tk-create-body"
          v-model="form.body"
          class="tk-create__textarea"
          rows="3"
          maxlength="4000"
          :placeholder="t('taskBoard.createDialog.bodyPlaceholder')"
        />
      </div>

      <!-- 5. 截止时间 & 附件（严格同高双列网格，顶底边缘像素级水平齐平） -->
      <div class="tk-create__grid">
        <div class="tk-create__field">
          <div class="tk-create__label-row">
            <label class="tk-create__label" for="tk-create-due">
              {{ t('taskBoard.createDialog.dueLabel') }}
            </label>
            <div class="tk-create__presets">
              <button
                type="button"
                class="tk-create__chip"
                :class="{ 'tk-create__chip--on': activePreset === 'today' }"
                @click="setPreset('today')"
              >
                {{ t('taskBoard.createDialog.presetToday') }}
              </button>
              <button
                type="button"
                class="tk-create__chip"
                :class="{ 'tk-create__chip--on': activePreset === 'tomorrow' }"
                @click="setPreset('tomorrow')"
              >
                {{ t('taskBoard.createDialog.presetTomorrow') }}
              </button>
              <button
                type="button"
                class="tk-create__chip"
                :class="{ 'tk-create__chip--on': activePreset === 'friday' }"
                @click="setPreset('friday')"
              >
                {{ t('taskBoard.createDialog.presetFriday') }}
              </button>
            </div>
          </div>
          <AppDateTimePicker
            v-model="form.dueLocal"
            input-id="tk-create-due"
            clearable
            @change="activePreset = ''"
          />
        </div>

        <div class="tk-create__field">
          <div class="tk-create__label-row">
            <span class="tk-create__label">{{ t('taskBoard.createDialog.filesLabel') }}</span>
            <span v-if="files.length" class="tk-create__file-count today-mono">{{ files.length }}</span>
          </div>
          <button type="button" class="tk-create__upload-btn" @click="fileInputEl?.click()">
            <q-icon name="upload_file" size="16px" aria-hidden="true" />
            <span>{{ t('taskBoard.createDialog.addFile') }}</span>
          </button>
          <input ref="fileInputEl" type="file" multiple class="tk-sr" @change="onFilesPicked" />
        </div>
      </div>

      <ul v-if="files.length > 0" class="tk-create__files">
        <li v-for="(file, idx) in files" :key="`${file.name}-${idx}`" class="tk-create__file">
          <q-icon name="attach_file" size="14px" aria-hidden="true" />
          <span class="tk-create__file-name">{{ file.name }}</span>
          <span class="tk-create__file-size today-mono">{{ formatSize(file.size) }}</span>
          <q-btn flat dense round size="xs" icon="close" @click="removeFile(idx)" />
        </li>
      </ul>

      <p v-if="errorText" class="today-note today-note--danger" role="alert">{{ errorText }}</p>
    </form>

    <template #actions>
      <q-btn flat dense no-caps :label="t('common.cancel')" :disable="submitting" @click="close" />
      <q-btn
        unelevated
        dense
        no-caps
        color="primary"
        text-color="dark"
        type="submit"
        form="tk-create-form"
        :icon="
          form.mode === 'ai'
            ? selectedRecipient?.kind === 'tool'
              ? 'terminal'
              : selectedRecipient?.kind === 'flow'
                ? 'account_tree'
                : selectedRecipient?.kind === 'team'
                  ? 'groups'
                  : 'smart_toy'
            : 'check'
        "
        :loading="submitting"
        :disable="!canSubmit"
        :label="submitLabel"
      />
    </template>
  </AppDialog>
</template>

<script setup lang="ts">
import { computed, nextTick, reactive, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import AgentAvatarQ from '../avatar/AgentAvatarQ.vue';
import AppDateTimePicker from '../common/AppDateTimePicker.vue';
import AppDialog from '../common/AppDialog.vue';
import AppSelect, { type AppSelectOption } from '../common/AppSelect.vue';
import { createOfficeTask, setOfficeTaskStatus, uploadTaskFile } from '../../features/office/api';
import type { OfficeTaskRow } from '../../features/office/types';
import { SPIRIT_AGENT_KEY } from '../../features/spirit/types';
import { useDispatchCatalog } from '../../features/tasks/useDispatchCatalog';
import { useTaskDispatch } from '../../features/tasks/useTaskDispatch';
import { recipientRef, type Recipient } from '../../features/today/command';
import { parseKratosApiError } from '../../utils/kratosError';
import TaskAssigneePopover from './TaskAssigneePopover.vue';

type CreateMode = 'todo' | 'doing' | 'ai';

const props = withDefaults(
  defineProps<{
    open: boolean;
    initialPrefix?: string;
    initialProjectId?: string;
    initialFiles?: File[];
    initialMode?: CreateMode;
    initialTo?: string;
    initialPrefer?: string;
  }>(),
  {
    initialPrefix: '',
    initialProjectId: '',
    initialFiles: () => [],
    initialMode: 'todo',
    initialTo: '',
    initialPrefer: '',
  },
);

const emit = defineEmits<{
  close: [];
  created: [
    payload: {
      task: OfficeTaskRow;
      dispatched: boolean;
      link?: string;
      warning?: string;
      recipient?: Recipient | null;
    },
  ];
}>();

const { t } = useI18n();
const { recipients, ensureRecipients, dispatch } = useTaskDispatch();
const { catalog, ensureCatalog } = useDispatchCatalog();

const titleInputEl = ref<HTMLInputElement | null>(null);
const fileInputEl = ref<HTMLInputElement | null>(null);
const popoverEl = ref<{ focusSearch: () => void; closeFlyoutNow: () => void } | null>(null);

const submitting = ref(false);
const pickerOpen = ref(false);
const errorText = ref('');
const files = ref<File[]>([]);
const chosenRecipient = ref<Recipient | null>(null);
const selectedProject = ref('');
const flowFieldValues = reactive<Record<string, string>>({});
const activePreset = ref<'' | 'today' | 'tomorrow' | 'friday'>('');

const form = reactive({
  title: '',
  body: '',
  dueLocal: '',
  mode: 'todo' as CreateMode,
});

const modes = computed(() => [
  { key: 'todo' as const, icon: 'radio_button_unchecked', label: t('taskBoard.createDialog.modeTodo') },
  { key: 'doing' as const, icon: 'play_arrow', label: t('taskBoard.createDialog.modeDoing') },
  { key: 'ai' as const, icon: 'smart_toy', label: t('taskBoard.createDialog.modeAi') },
]);

const codingProjects = computed(() => catalog.value?.projects ?? []);
const codingProjectOptions = computed<AppSelectOption[]>(() =>
  codingProjects.value
    .filter((proj) => Boolean(proj.name))
    .map((proj) => ({
      value: proj.name ?? '',
      label: proj.name ?? '',
      caption: proj.path || undefined,
      icon: 'folder_open',
    })),
);

const selectedRecipient = computed<Recipient | null>(() => {
  if (!chosenRecipient.value) return null;
  if (chosenRecipient.value.kind === 'tool') {
    return { ...chosenRecipient.value, project: selectedProject.value || chosenRecipient.value.project || '' };
  }
  if (chosenRecipient.value.kind === 'flow') {
    return { ...chosenRecipient.value, flowState: { ...flowFieldValues } };
  }
  return chosenRecipient.value;
});

const selectedRecipientKey = computed(() =>
  selectedRecipient.value ? recipientRef(selectedRecipient.value) : '',
);

const selectedKindTag = computed(() => {
  const r = selectedRecipient.value;
  if (!r) return '';
  if (isSpiritRecipient(r)) return t('chat.to.default');
  if (r.kind === 'tool') return t('taskBoard.coding');
  if (r.kind === 'flow') return t('taskBoard.createDialog.pickerFlowTag');
  if (r.kind === 'team') return t('taskBoard.dispatch.team');
  return t('taskBoard.dispatch.agent');
});

const canSubmit = computed(() => {
  if (!form.title.trim() || submitting.value) return false;
  if (form.mode === 'ai') {
    if (!selectedRecipient.value) return false;
    if (selectedRecipient.value.kind === 'flow') {
      const reqFields = selectedRecipient.value.flowRequiredFields ?? [];
      if (reqFields.some((f) => !(flowFieldValues[f] ?? '').trim())) return false;
    }
  }
  return true;
});

const submitLabel = computed(() => {
  if (form.mode === 'ai') return t('taskBoard.createDialog.submitAi');
  if (form.mode === 'doing') return t('taskBoard.createDialog.submitDoing');
  return t('taskBoard.createDialog.submitTodo');
});

function isSpiritRecipient(r: Recipient): boolean {
  return r.kind === 'agent' && (r.key === SPIRIT_AGENT_KEY || r.key === 'spirit' || r.name.includes('精灵'));
}

function toLocalDatetimeValue(d: Date): string {
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

function setPreset(kind: 'today' | 'tomorrow' | 'friday') {
  const d = new Date();
  d.setSeconds(0, 0);
  if (kind === 'today') {
    d.setHours(18, 0);
  } else if (kind === 'tomorrow') {
    d.setDate(d.getDate() + 1);
    d.setHours(18, 0);
  } else {
    const diff = (5 - d.getDay() + 7) % 7 || 7;
    d.setDate(d.getDate() + diff);
    d.setHours(18, 0);
  }
  activePreset.value = kind;
  form.dueLocal = toLocalDatetimeValue(d);
}

function selectMode(mode: CreateMode) {
  form.mode = mode;
  if (mode === 'ai') {
    void Promise.all([ensureCatalog(), ensureRecipients()]).then(([snap]) => {
      if (snap?.defaultProject && !selectedProject.value) {
        selectedProject.value = snap.defaultProject;
      }
      if (!chosenRecipient.value) {
        if (snap?.spirit) {
          chosenRecipient.value = snap.spirit.recipient;
        } else {
          const spiritFallback =
            recipients.value.find((r) => r.key === SPIRIT_AGENT_KEY || r.key === 'spirit' || r.name.includes('精灵')) ??
            recipients.value[0] ??
            snap?.tools[0]?.recipient ??
            null;
          chosenRecipient.value = spiritFallback;
        }
      }
    });
  }
}

function onPickerShow() {
  popoverEl.value?.focusSearch();
}

function onPickerHide() {
  popoverEl.value?.closeFlyoutNow();
}

function onPickRecipient(r: Recipient) {
  chosenRecipient.value = r;
  if (r.kind === 'tool' && !selectedProject.value) {
    selectedProject.value = r.project || catalog.value?.defaultProject || '';
  }
  pickerOpen.value = false;
}

function onFilesPicked(event: Event) {
  const input = event.target as HTMLInputElement;
  if (input.files?.length) {
    files.value = [...files.value, ...Array.from(input.files)];
    input.value = '';
  }
}

function removeFile(idx: number) {
  files.value = files.value.filter((_, i) => i !== idx);
}

function formatSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

function reset() {
  form.title = '';
  form.body = '';
  form.dueLocal = '';
  form.mode = 'todo';
  activePreset.value = '';
  pickerOpen.value = false;
  files.value = [];
  errorText.value = '';
}

function close() {
  if (submitting.value) return;
  pickerOpen.value = false;
  emit('close');
}

async function submit() {
  if (!canSubmit.value) return;
  submitting.value = true;
  errorText.value = '';
  try {
    const dueIso = form.dueLocal ? new Date(form.dueLocal).toISOString() : '';
    let task = await createOfficeTask(
      form.title.trim(),
      form.body.trim(),
      'manual',
      dueIso,
      props.initialProjectId || '',
    );

    if (files.value.length > 0) {
      for (const file of files.value) {
        await uploadTaskFile(task.id, file);
      }
      task = { ...task, file_count: files.value.length };
    }

    if (form.mode === 'doing') {
      task = await setOfficeTaskStatus(task.id, 'doing');
      emit('created', { task, dispatched: false });
      reset();
      emit('close');
      return;
    }

    if (form.mode === 'ai' && selectedRecipient.value) {
      const targetPicked = selectedRecipient.value;
      const outcome = await dispatch(task, targetPicked);
      if (outcome.ok) {
        emit('created', {
          task: outcome.task ?? task,
          dispatched: true,
          link: outcome.link,
          recipient: targetPicked,
        });
      } else {
        emit('created', {
          task,
          dispatched: false,
          link: outcome.link,
          warning: outcome.message,
          recipient: targetPicked,
        });
      }
      reset();
      emit('close');
      return;
    }

    emit('created', { task, dispatched: false });
    reset();
    emit('close');
  } catch (err) {
    errorText.value = parseKratosApiError(err).message || t('today.tasks.saveFailed', { message: 'error' });
  } finally {
    submitting.value = false;
  }
}

function findPreferredRecipient(prefer: string, toHint: string): Recipient | null {
  const snap = catalog.value;
  if (!snap) return null;

  const allCandidates: Recipient[] = [];
  if (snap.spirit) allCandidates.push(snap.spirit.recipient);
  for (const tl of snap.tools) allCandidates.push(tl.recipient);
  for (const co of snap.companies) {
    if (co.ceo) allCandidates.push(co.ceo.recipient);
    for (const d of co.depts) {
      if (d.lead) allCandidates.push(d.lead.recipient);
      for (const m of d.members) allCandidates.push(m.recipient);
    }
  }
  for (const sa of snap.standaloneAgents) allCandidates.push(sa.recipient);
  for (const tm of snap.teams) allCandidates.push(tm.recipient);
  for (const fl of snap.flows) allCandidates.push(fl.recipient);

  const p = prefer.trim();
  if (p) {
    const exact = allCandidates.find(
      (r) =>
        recipientRef(r) === p || `tool:${r.key}` === p || `flow:${r.id}` === p || r.key === p || r.id === p,
    );
    if (exact) return exact;
  }

  if (toHint === 'flow') {
    const firstFlow = snap.flows[0];
    if (firstFlow) return firstFlow.recipient;
  }

  if (toHint === 'tool' || toHint === 'run') {
    const recTool = snap.tools.find((tl) => tl.recommended && !tl.busy) ?? snap.tools.find((tl) => !tl.busy);
    if (recTool) return recTool.recipient;
  }

  return snap.spirit?.recipient ?? allCandidates[0] ?? null;
}

watch(
  () => props.open,
  (isOpen) => {
    if (isOpen) {
      reset();
      if (props.initialPrefix) {
        const raw = props.initialPrefix.trim();
        if (raw.includes('\n')) {
          const lines = raw.split(/\r?\n/).map((l) => l.trim()).filter(Boolean);
          form.title = (lines[0] ?? '').slice(0, 200);
          form.body = raw.slice(0, 4000);
        } else {
          form.title = raw.slice(0, 200);
        }
      }
      if (props.initialFiles?.length) {
        files.value = [...props.initialFiles];
      }
      const wantAi = Boolean(props.initialMode === 'ai' || props.initialTo || props.initialPrefer);
      if (wantAi) {
        chosenRecipient.value = null;
        form.mode = 'ai';
        void Promise.all([ensureCatalog(), ensureRecipients()]).then(([snap]) => {
          if (snap?.defaultProject && !selectedProject.value) {
            selectedProject.value = snap.defaultProject;
          }
          chosenRecipient.value = findPreferredRecipient(props.initialPrefer || '', props.initialTo || '');
        });
      } else {
        form.mode = props.initialMode || 'todo';
        void ensureCatalog();
      }
      void nextTick(() => titleInputEl.value?.focus());
    } else {
      pickerOpen.value = false;
    }
  },
);
</script>
