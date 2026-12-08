import { onMounted, ref } from 'vue';
import { useQuasar } from 'quasar';
import { confirm as appConfirm } from '../../composables/useAppConfirm';
import { useRouter } from 'vue-router';
import { useSkillsStore } from '../../stores/skills';
import type { Skill, SkillFile, SkillFileContent, SkillHealthMetric, SkillVersionDetail } from './types';

export function useSkillDetailPage(skillId: string) {
  const $q = useQuasar();
  const router = useRouter();
  const skillsStore = useSkillsStore();

  const skill = ref<Skill | null>(null);
  const health = ref<SkillHealthMetric | null>(null);
  const versions = ref<SkillVersionDetail[]>([]);
  const files = ref<SkillFile[]>([]);
  const loadingSkill = ref(false);
  const loadingHealth = ref(false);
  const loadingVersions = ref(false);
  const loadingFiles = ref(false);
  const rollingId = ref('');
  const toggling = ref(false);
  const publishing = ref(false);
  const skillError = ref('');
  const healthError = ref('');
  const versionsError = ref('');
  const filesError = ref('');
  const bodyMarkdown = ref('');

  const editorOpen = ref(false);
  const editorInitialFile = ref('');

  function notify(opts: { type: string; message: string }) {
    $q.notify({ type: opts.type, message: opts.message });
  }

  function confirmDialog(opts: {
    title: string;
    message: string;
    okLabel?: string;
    cancelLabel?: string;
    okColor?: string;
  }) {
    return appConfirm({
      title: opts.title,
      message: opts.message,
      confirmLabel: opts.okLabel ?? '确定',
      cancelLabel: opts.cancelLabel ?? '取消',
      tone: opts.okColor === 'negative' ? 'danger' : 'primary',
    });
  }

  async function loadSkill() {
    loadingSkill.value = true;
    skillError.value = '';
    try {
      const result = await skillsStore.loadSkill(skillId);
      skill.value = result.skill;
      bodyMarkdown.value = result.bodyMarkdown;
    } catch (err) {
      skillError.value = err instanceof Error ? err.message : '加载 Skill 失败';
    } finally {
      loadingSkill.value = false;
    }
  }

  async function loadHealth() {
    loadingHealth.value = true;
    healthError.value = '';
    try {
      health.value = await skillsStore.loadSkillHealth(skillId);
    } catch (err) {
      healthError.value = err instanceof Error ? err.message : '加载健康数据失败';
    } finally {
      loadingHealth.value = false;
    }
  }

  async function loadVersions() {
    loadingVersions.value = true;
    versionsError.value = '';
    try {
      const result = await skillsStore.loadVersions(skillId, 1, 50);
      versions.value = result.items;
    } catch (err) {
      versionsError.value = err instanceof Error ? err.message : '加载版本失败';
    } finally {
      loadingVersions.value = false;
    }
  }

  async function loadFiles() {
    loadingFiles.value = true;
    filesError.value = '';
    try {
      files.value = await skillsStore.listSkillFiles(skillId);
    } catch (err) {
      filesError.value = err instanceof Error ? err.message : '加载文件列表失败';
    } finally {
      loadingFiles.value = false;
    }
  }

  async function refreshAll() {
    await Promise.all([loadSkill(), loadHealth(), loadVersions(), loadFiles()]);
  }

  async function toggleEnabled() {
    if (!skill.value || toggling.value) return;
    toggling.value = true;
    try {
      const next = !skill.value.enabled;
      const updated = await skillsStore.toggle(skillId, next);
      skill.value = updated;
      notify({ type: 'positive', message: updated.enabled ? '技能已启用' : '技能已停用' });
    } catch (err) {
      notify({ type: 'negative', message: err instanceof Error ? err.message : '切换启停状态失败' });
    } finally {
      toggling.value = false;
    }
  }

  async function publishSkill() {
    if (!skill.value || publishing.value) return;
    publishing.value = true;
    try {
      const updated = await skillsStore.publish(skillId);
      skill.value = updated;
      notify({
        type: 'positive',
        message: updated.enabled ? '技能已发布并自动启用' : '技能已发布',
      });
      await Promise.all([loadSkill(), loadVersions()]);
    } catch (err) {
      notify({ type: 'negative', message: err instanceof Error ? err.message : '发布失败' });
    } finally {
      publishing.value = false;
    }
  }

  async function rollbackVersion(version: SkillVersionDetail) {
    const ok = await appConfirm({
      title: '回滚版本',
      message: `确认回滚到 ${version.version || version.id}？将新建版本并保留历史。`,
      cancelLabel: '取消',
      confirmLabel: '回滚',
      tone: 'primary',
    });
    if (!ok) return;
    rollingId.value = version.id;
    try {
      const updated = await skillsStore.rollbackVersion(skillId, version.id);
      skill.value = updated;
      notify({ type: 'positive', message: '已回滚并生成新版本' });
      await Promise.all([loadVersions(), loadSkill(), loadFiles()]);
    } catch (err) {
      notify({ type: 'negative', message: err instanceof Error ? err.message : '回滚失败' });
    } finally {
      rollingId.value = '';
    }
  }

  function openEditor(filePath = '') {
    editorInitialFile.value = filePath;
    editorOpen.value = true;
  }

  function onFileSaved(_file: SkillFileContent) {
    void Promise.all([loadSkill(), loadFiles()]);
  }

  function listSkillFiles(id: string) {
    return skillsStore.listSkillFiles(id);
  }

  function readSkillFile(id: string, path: string) {
    return skillsStore.readSkillFile(id, path);
  }

  function updateSkillFile(id: string, path: string, content: string) {
    return skillsStore.updateSkillFile(id, path, content);
  }

  function goBack() {
    void router.push({ name: 'skills' });
  }

  onMounted(() => {
    void refreshAll();
  });

  return {
    router,
    skill,
    health,
    versions,
    files,
    bodyMarkdown,
    loadingSkill,
    loadingHealth,
    loadingVersions,
    loadingFiles,
    rollingId,
    toggling,
    publishing,
    skillError,
    healthError,
    versionsError,
    filesError,
    editorOpen,
    editorInitialFile,
    loadSkill,
    loadHealth,
    loadVersions,
    loadFiles,
    refreshAll,
    toggleEnabled,
    publishSkill,
    rollbackVersion,
    openEditor,
    onFileSaved,
    listSkillFiles,
    readSkillFile,
    updateSkillFile,
    notify,
    confirm: confirmDialog,
    goBack,
  };
}
