<template>
  <AppDialog
    :model-value="modelValue"
    title="编辑 Skill 文件"
    :subtitle="skill?.name"
    size="xl"
    card-class="skill-editor-dialog"
    persistent
    @update:model-value="onDialogUpdate"
  >
    <div class="skill-editor">
      <aside class="skill-editor__sidebar" aria-label="Skill 文件列表">
        <div class="skill-editor__sidebar-head">
          <span class="skill-editor__sidebar-title">目录文件</span>
          <span class="skill-editor__count cap-mono">{{ files.length }}</span>
        </div>

        <div class="skill-editor__file-list">
          <div v-if="filesLoading" class="skill-editor__empty">
            <q-spinner color="primary" size="20px" />
            <span>正在加载文件…</span>
          </div>
          <div v-else-if="files.length === 0" class="skill-editor__empty">该 Skill 暂无可编辑文件</div>
          <button
            v-for="file in files"
            v-else
            :key="file.path"
            type="button"
            class="skill-editor__file-item"
            :class="{ 'skill-editor__file-item--active': file.path === selectedFile?.path }"
            :title="file.path"
            @click="selectFile(file.path)"
          >
            <q-icon :name="fileIcon(file.language)" size="18px" class="skill-editor__file-icon" aria-hidden="true" />
            <span class="skill-editor__file-copy">
              <span class="skill-editor__file-name">{{ file.name }}</span>
              <span class="skill-editor__file-path cap-mono">{{ file.path }}</span>
            </span>
          </button>
        </div>
      </aside>

      <section class="skill-editor__main" aria-label="文件内容编辑区">
        <header class="skill-editor__toolbar">
          <div class="skill-editor__file-meta">
            <div class="skill-editor__active-path cap-mono" :title="selectedFile?.path || ''">
              {{ selectedFile?.path || '请选择文件' }}
            </div>
            <div class="skill-editor__active-sub">
              <span class="skill-editor__lang-tag cap-mono">{{ selectedFile?.language || 'text' }}</span>
              <span v-if="hasChanges" class="skill-editor__dirty">
                <span class="cap-dot cap-dot--watch" aria-hidden="true" />
                有未保存修改
              </span>
            </div>
          </div>

          <div class="skill-editor__actions">
            <q-btn
              flat
              dense
              round
              icon="undo"
              aria-label="撤销未保存修改"
              :disable="!hasChanges || savingFile"
              @click="cancelEdit"
            >
              <q-tooltip>撤销未保存修改</q-tooltip>
            </q-btn>
            <q-btn
              color="primary"
              dense
              round
              unelevated
              icon="save"
              aria-label="保存当前文件"
              :disable="!selectedFile || !hasChanges || readingFile"
              :loading="savingFile"
              @click="saveFile"
            >
              <q-tooltip>保存当前文件 (Ctrl+S)</q-tooltip>
            </q-btn>
          </div>
        </header>

        <div class="skill-editor__body">
          <div v-if="readingFile" class="skill-editor__reading">
            <q-spinner color="primary" size="24px" />
            <span>正在读取文件…</span>
          </div>
          <textarea
            v-else
            v-model="content"
            class="skill-editor__textarea"
            spellcheck="false"
            :disabled="!selectedFile"
            :placeholder="selectedFile ? '输入文件内容…' : '选择左侧文件后编辑内容'"
            @keydown.ctrl.s.prevent="saveFile"
            @keydown.meta.s.prevent="saveFile"
          />
        </div>
      </section>
    </div>
  </AppDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import AppDialog from '../common/AppDialog.vue';
import type { Skill, SkillFile, SkillFileContent } from '../../features/skills/types';

const props = defineProps<{
  modelValue: boolean;
  skill: Skill | null;
  /** 打开弹窗时优先定位的文件路径（如从详情页点击具体文件打开）。 */
  initialFilePath?: string;
  /** 由 Page 绑定 `features/skills/api`，展示层不直连 API */
  listSkillFiles: (id: string) => Promise<SkillFile[]>;
  readSkillFile: (id: string, path: string) => Promise<SkillFileContent>;
  updateSkillFile: (id: string, path: string, content: string) => Promise<SkillFileContent>;
  /** 由 composable 注入通知函数，展示层不直接 useQuasar */
  notify: (opts: { type: string; message: string }) => void;
  /** 由 composable 注入确认对话框函数，展示层不直接 useQuasar */
  confirm: (opts: {
    title: string;
    message: string;
    okLabel?: string;
    cancelLabel?: string;
    okColor?: string;
  }) => Promise<boolean>;
}>();

const emit = defineEmits<{
  'update:modelValue': [value: boolean];
  saved: [file: SkillFileContent];
}>();

const files = ref<SkillFile[]>([]);
const selectedFile = ref<SkillFile | null>(null);
const content = ref('');
const originalContent = ref('');
const filesLoading = ref(false);
const readingFile = ref(false);
const savingFile = ref(false);

const hasChanges = computed(() => selectedFile.value !== null && content.value !== originalContent.value);

watch(
  () => [props.modelValue, props.skill?.id, props.initialFilePath] as const,
  ([open]) => {
    if (open && props.skill) {
      void loadFiles();
    }
    if (!open) {
      resetEditor();
    }
  },
);

async function loadFiles() {
  if (!props.skill) return;
  resetEditor();
  filesLoading.value = true;
  try {
    files.value = await props.listSkillFiles(props.skill.id);
    const preferred =
      (props.initialFilePath && files.value.find((file) => file.path === props.initialFilePath)) ||
      files.value.find((file) => file.path.toLowerCase() === 'skill.md') ||
      files.value[0];
    if (preferred) {
      await selectFile(preferred.path);
    }
  } catch (err) {
    props.notify({ type: 'negative', message: err instanceof Error ? err.message : '加载 Skill 文件失败' });
  } finally {
    filesLoading.value = false;
  }
}

async function selectFile(path: string) {
  if (!props.skill) return;
  if (selectedFile.value?.path === path) return;
  if (hasChanges.value) {
    const confirmed = await props.confirm({
      title: '未保存的更改',
      message: '当前文件有未保存的修改，切换文件将丢失更改，确定继续？',
      okLabel: '放弃更改',
      okColor: 'negative',
      cancelLabel: '留在当前文件',
    });
    if (!confirmed) return;
  }
  const file = files.value.find((item) => item.path === path);
  if (!file) return;
  selectedFile.value = file;
  readingFile.value = true;
  try {
    const data = await props.readSkillFile(props.skill.id, path);
    content.value = data.content;
    originalContent.value = data.content;
  } catch (err) {
    props.notify({ type: 'negative', message: err instanceof Error ? err.message : '读取文件失败' });
  } finally {
    readingFile.value = false;
  }
}

async function saveFile() {
  if (!props.skill || !selectedFile.value || !hasChanges.value || savingFile.value) return;
  savingFile.value = true;
  try {
    const data = await props.updateSkillFile(props.skill.id, selectedFile.value.path, content.value);
    content.value = data.content;
    originalContent.value = data.content;
    props.notify({ type: 'positive', message: '文件已保存' });
    emit('saved', data);
  } catch (err) {
    props.notify({ type: 'negative', message: err instanceof Error ? err.message : '保存文件失败' });
  } finally {
    savingFile.value = false;
  }
}

function cancelEdit() {
  content.value = originalContent.value;
}

function resetEditor() {
  files.value = [];
  selectedFile.value = null;
  content.value = '';
  originalContent.value = '';
  filesLoading.value = false;
  readingFile.value = false;
  savingFile.value = false;
}

function fileIcon(language: string) {
  return language === 'markdown'
    ? 'description'
    : language === 'python'
      ? 'data_object'
      : language === 'javascript' || language === 'typescript'
        ? 'code'
        : 'insert_drive_file';
}

function tryClose() {
  if (hasChanges.value) {
    void props
      .confirm({
        title: '未保存的更改',
        message: '当前文件有未保存的修改，确定要关闭吗？',
        okLabel: '放弃更改',
        okColor: 'negative',
        cancelLabel: '继续编辑',
      })
      .then((ok) => {
        if (ok) emit('update:modelValue', false);
      });
  } else {
    emit('update:modelValue', false);
  }
}

function onDialogUpdate(val: boolean) {
  if (!val) {
    tryClose();
  }
}
</script>
