import { computed, onMounted, ref } from 'vue';
import { storeToRefs } from 'pinia';
import { useI18n } from 'vue-i18n';
import { useQuasar } from 'quasar';
import { confirm as appConfirm } from '../../composables/useAppConfirm';
import type { Skill, SkillFilesystemHealth } from './types';
import { listSkills } from './api';
import { useSkillsStore } from '../../stores/skills';
import { useEcosystemStore } from '../../stores/ecosystem';
import { useListPage } from '../../composables/useListPage';
import { isForbiddenApiError } from '../../utils/kratosError';

export function useSkillsPage() {
  const $q = useQuasar();
  const { t } = useI18n();
  const skillsStore = useSkillsStore();
  const ecosystemStore = useEcosystemStore();

  const uploadRef = ref<{ openDialog: () => void } | null>(null);
  const search = ref('');
  const enabled = ref<boolean | null>(null);
  const status = ref('');
  const syncOrigin = ref('');
  const selectedTags = ref<string[]>([]);
  const filesystemMissing = ref<boolean | null>(null);
  const filesystemHealth = ref<SkillFilesystemHealth | null>(null);
  /** 排序：默认按标签升序（用户需求：默认标签排序）。 */
  const sortBy = ref<'tag' | 'name'>('tag');
  const sortOrder = ref<'asc' | 'desc'>('asc');
  /** 列表数据唯一真相源在 store：rows/total 直接别名 store 状态，行操作由 store action 自行更新。 */
  const { skills: rows, total } = storeToRefs(skillsStore);
  const loading = ref(false);
  const error = ref('');
  /** 列表接口 403：页面据此渲染 forbidden 态（无重试）。 */
  const forbidden = ref(false);
  const togglingId = ref('');
  const publishingId = ref('');
  const batchPublishing = ref(false);
  const batchPublishProgress = ref({ done: 0, total: 0 });
  const publishingEcosystemId = ref('');
  const duplicatingId = ref('');
  /** 生态市场发布确认对话框 */
  const ecosystemPublishOpen = ref(false);
  const ecosystemPublishTarget = ref<Skill | null>(null);
  /** 本次会话内发布失败的 skill id（内存态，刷新即失效；已发布状态以市场 products 为准） */
  const ecosystemFailedIds = ref<Set<string>>(new Set());
  const deleteOpen = ref(false);
  const deleteTarget = ref<Skill | null>(null);
  const deleting = ref(false);
  const editorOpen = ref(false);
  const editorTarget = ref<Skill | null>(null);
  const metaOpen = ref(false);
  const metaTarget = ref<Skill | null>(null);
  const metaBody = ref('');
  const metaSaving = ref(false);

  /** 标签字典选项源（MetaDialog / FilterBar 共用），首次打开时加载。 */
  const tagOptions = computed(() => skillsStore.tagNameOptions());
  function ensureTagOptionsLoaded() {
    void skillsStore.loadSkillTags().catch(() => {});
  }

  function notify(opts: { type: string; message: string }) {
    $q.notify(opts);
  }

  async function confirm(opts: {
    title: string;
    message: string;
    okLabel?: string;
    cancelLabel?: string;
    okColor?: string;
  }): Promise<boolean> {
    return appConfirm({
      title: opts.title,
      message: opts.message,
      confirmLabel: opts.okLabel,
      cancelLabel: opts.cancelLabel,
      tone: opts.okColor === 'negative' ? 'danger' : 'primary',
    });
  }

  function openUpload() {
    uploadRef.value?.openDialog();
  }

  function openCreate() {
    ensureTagOptionsLoaded();
    metaTarget.value = null;
    metaBody.value = '';
    metaOpen.value = true;
  }

  let metaEditorSeq = 0;

  async function openMetaEditor(skill: Skill) {
    const seq = ++metaEditorSeq;
    ensureTagOptionsLoaded();
    metaTarget.value = skill;
    metaBody.value = '';
    metaOpen.value = true;
    try {
      const detail = await skillsStore.loadSkill(skill.id);
      if (seq !== metaEditorSeq || !metaOpen.value) return;
      metaTarget.value = detail.skill;
      metaBody.value = detail.bodyMarkdown || '';
    } catch (err) {
      if (seq !== metaEditorSeq) return;
      $q.notify({ type: 'negative', message: err instanceof Error ? err.message : '加载 Skill 失败' });
    }
  }

  async function onMetaSubmit(payload: {
    id?: string;
    name: string;
    slug: string;
    description: string;
    tags: string[];
    bodyMarkdown: string;
  }) {
    metaSaving.value = true;
    try {
      if (payload.id) {
        await skillsStore.update(payload.id, {
          name: payload.name,
          description: payload.description,
          tags: payload.tags,
          bodyMarkdown: payload.bodyMarkdown,
        });
        $q.notify({ type: 'positive', message: 'Skill 已保存' });
      } else {
        await skillsStore.create({
          name: payload.name,
          slug: payload.slug,
          description: payload.description,
          tags: payload.tags,
          bodyMarkdown: payload.bodyMarkdown,
        });
        $q.notify({ type: 'positive', message: 'Skill 草稿已创建' });
        await loadRows();
      }
      metaOpen.value = false;
      // 标签可能新增/变更，字典选项源缓存失效（下次打开时重新拉取）。
      skillsStore.invalidateSkillTags();
    } catch (err) {
      $q.notify({ type: 'negative', message: err instanceof Error ? err.message : '保存失败' });
    } finally {
      metaSaving.value = false;
    }
  }

  async function loadFilesystemHealth() {
    try {
      filesystemHealth.value = await skillsStore.loadFilesystemHealth();
    } catch {
      filesystemHealth.value = null;
    }
  }

  const { page, pageSize, pageMax } = useListPage({
    filters: [search, enabled, status, syncOrigin, selectedTags, filesystemMissing, sortBy, sortOrder],
    total,
    load: loadRows,
  });

  async function loadRows() {
    loading.value = true;
    error.value = '';
    forbidden.value = false;
    try {
      await skillsStore.loadSkills({
        search: search.value,
        enabled: enabled.value,
        status: status.value,
        sync_origin: syncOrigin.value || undefined,
        tags: selectedTags.value.length ? [...selectedTags.value] : undefined,
        filesystem_missing: filesystemMissing.value,
        sort_by: sortBy.value || undefined,
        sort_order: sortBy.value ? sortOrder.value : undefined,
        page: page.value,
        page_size: pageSize.value,
      });
      await loadFilesystemHealth();
    } catch (err) {
      forbidden.value = isForbiddenApiError(err);
      error.value = err instanceof Error ? err.message : '加载 Skill 失败';
    } finally {
      loading.value = false;
    }
  }

  function resetFilters() {
    search.value = '';
    enabled.value = null;
    status.value = '';
    syncOrigin.value = '';
    selectedTags.value = [];
    filesystemMissing.value = null;
    sortBy.value = 'tag';
    sortOrder.value = 'asc';
    page.value = 1;
    // filter watch 会自动触发 loadRows
  }

  function filterPendingFilesystem() {
    syncOrigin.value = 'filesystem';
    status.value = 'draft';
    filesystemMissing.value = null;
    page.value = 1;
    // filter watch 会自动触发 loadRows
  }

  function filterMissingFilesystem() {
    filesystemMissing.value = true;
    page.value = 1;
    // filter watch 会自动触发 loadRows
  }

  async function onPublishSkill(skill: Skill) {
    publishingId.value = skill.id;
    try {
      const updated = await skillsStore.publish(skill.id);
      void loadFilesystemHealth();
      $q.notify({
        type: 'positive',
        message: updated.enabled
          ? '技能已发布并自动启用'
          : '技能已发布；打开卡片上的「启用」开关后，Agent 才会用到它',
      });
    } catch (err) {
      $q.notify({ type: 'negative', message: err instanceof Error ? err.message : '发布失败' });
    } finally {
      publishingId.value = '';
    }
  }

  /** 拉取全部待发布磁盘导入技能并并发批量发布（每次并发 5 条，失败项独立汇总）。 */
  async function onBatchPublishPending() {
    if (batchPublishing.value) return;
    batchPublishing.value = true;
    batchPublishProgress.value = { done: 0, total: 0 };
    try {
      const candidates: Skill[] = [];
      let curPage = 1;
      const batchPageSize = 100;
      while (true) {
        const res = await listSkills({
          sync_origin: 'filesystem',
          status: 'draft',
          filesystem_missing: false,
          page: curPage,
          page_size: batchPageSize,
        });
        candidates.push(...res.items);
        if (candidates.length >= res.total || res.items.length < batchPageSize) {
          break;
        }
        curPage += 1;
      }

      if (candidates.length === 0) {
        await loadFilesystemHealth();
        $q.notify({ type: 'info', message: '当前没有待发布的磁盘导入技能' });
        return;
      }

      const ok = await confirm({
        title: '批量发布技能',
        message: `确认发布全部 ${candidates.length} 个磁盘导入的草稿技能？发布后将自动启用供 Agent 使用。`,
        okLabel: '批量发布',
        cancelLabel: '取消',
      });
      if (!ok) return;

      batchPublishProgress.value = { done: 0, total: candidates.length };
      let succeeded = 0;
      const failed: Array<{ name: string; reason: string }> = [];
      let cursor = 0;
      const concurrency = Math.min(5, candidates.length);

      async function worker() {
        while (cursor < candidates.length) {
          const item = candidates[cursor++];
          if (!item) break;
          try {
            await skillsStore.publish(item.id);
            succeeded += 1;
          } catch (err) {
            failed.push({
              name: item.name || item.slug || item.id,
              reason: err instanceof Error ? err.message : '发布失败',
            });
          } finally {
            batchPublishProgress.value = {
              done: batchPublishProgress.value.done + 1,
              total: candidates.length,
            };
          }
        }
      }

      await Promise.all(Array.from({ length: concurrency }, () => worker()));
      await loadRows();

      if (failed.length === 0) {
        $q.notify({ type: 'positive', message: `已批量发布并启用 ${succeeded} 个技能` });
      } else if (succeeded > 0) {
        $q.notify({
          type: 'warning',
          message: `已发布 ${succeeded} 个技能，${failed.length} 个失败（${failed[0]?.name}：${failed[0]?.reason}）`,
        });
      } else {
        $q.notify({
          type: 'negative',
          message: `批量发布失败（${failed.length} 个）：${failed[0]?.reason ?? '未知错误'}`,
        });
      }
    } catch (err) {
      $q.notify({ type: 'negative', message: err instanceof Error ? err.message : '批量发布失败' });
    } finally {
      batchPublishing.value = false;
      batchPublishProgress.value = { done: 0, total: 0 };
    }
  }

  /** 复制 Skill（FN-2：后端/store 已就绪，此处接 UI 事件）。 */
  async function onDuplicateSkill(skill: Skill) {
    duplicatingId.value = skill.id;
    try {
      const copy = await skillsStore.duplicate(skill.id);
      $q.notify({ type: 'positive', message: t('skillsPage.duplicateOk', { name: copy.name }) });
      await loadRows();
    } catch (err) {
      $q.notify({ type: 'negative', message: err instanceof Error ? err.message : t('skillsPage.duplicateFailed') });
    } finally {
      duplicatingId.value = '';
    }
  }

  /** 发布到生态市场（区别于生命周期启用：上架为 ecosystem product）。 */
  type EcosystemPublishState = 'published' | 'failed' | 'unpublished';

  /** 市场上已上架的 product 名集合（product.name = skill.slug 兜底 skill.name）。 */
  const ecosystemPublishedNames = computed(() => new Set(ecosystemStore.products.map((p) => p.name)));

  function ecosystemPublishState(skill: Skill): EcosystemPublishState {
    if (ecosystemFailedIds.value.has(skill.id)) return 'failed';
    return ecosystemPublishedNames.value.has(skill.slug || skill.name) ? 'published' : 'unpublished';
  }

  function onPublishToEcosystem(skill: Skill) {
    ecosystemPublishTarget.value = skill;
    ecosystemPublishOpen.value = true;
  }

  async function confirmPublishToEcosystem() {
    const skill = ecosystemPublishTarget.value;
    if (!skill) return;
    publishingEcosystemId.value = skill.id;
    try {
      await ecosystemStore.publish({
        name: skill.slug || skill.name,
        display_name: skill.name,
        description: skill.description,
        type: 'skill',
      });
      ecosystemFailedIds.value.delete(skill.id);
      ecosystemFailedIds.value = new Set(ecosystemFailedIds.value);
      ecosystemPublishOpen.value = false;
      $q.notify({ type: 'positive', message: t('skillsPage.ecosystemPublishOk') });
    } catch (err) {
      ecosystemFailedIds.value = new Set(ecosystemFailedIds.value).add(skill.id);
      ecosystemPublishOpen.value = false;
      $q.notify({
        type: 'negative',
        message: err instanceof Error ? err.message : t('skillsPage.ecosystemPublishFailed'),
      });
    } finally {
      publishingEcosystemId.value = '';
    }
  }

  async function onToggleEnabled(skill: Skill, next: boolean) {
    togglingId.value = skill.id;
    try {
      await skillsStore.toggle(skill.id, next);
      $q.notify({
        type: 'positive',
        message: next ? t('skillsPage.toggleEnabledOk') : t('skillsPage.toggleDisabledOk'),
      });
    } catch (err) {
      $q.notify({ type: 'negative', message: err instanceof Error ? err.message : t('skillsPage.toggleFailed') });
    } finally {
      togglingId.value = '';
    }
  }

  function openEditor(skill: Skill) {
    editorTarget.value = skill;
    editorOpen.value = true;
  }

  function confirmDelete(skill: Skill) {
    deleteTarget.value = skill;
    deleteOpen.value = true;
  }

  async function deleteTargetSkill() {
    if (!deleteTarget.value) return;
    deleting.value = true;
    try {
      await skillsStore.remove(deleteTarget.value.id);
      deleteOpen.value = false;
      $q.notify({ type: 'positive', message: t('skillsPage.deletedOk') });
      await loadRows();
      if (rows.value.length === 0 && page.value > 1) {
        page.value = Math.max(1, page.value - 1);
      }
    } catch (err) {
      $q.notify({ type: 'negative', message: err instanceof Error ? err.message : '删除失败' });
    } finally {
      deleting.value = false;
    }
  }

  onMounted(() => {
    ensureTagOptionsLoaded();
    // loadRows 由 useListPage autoLoad 触发
    // 拉取市场 products 以判定「已发布」状态；失败静默（按钮按未发布展示）。
    void ecosystemStore.load().catch(() => {});
  });

  return {
    uploadRef,
    openUpload,
    openCreate,
    search,
    enabled,
    status,
    syncOrigin,
    selectedTags,
    tagOptions,
    filesystemMissing,
    filesystemHealth,
    sortBy,
    sortOrder,
    page,
    pageSize,
    rows,
    total,
    loading,
    error,
    forbidden,
    togglingId,
    publishingId,
    batchPublishing,
    batchPublishProgress,
    publishingEcosystemId,
    duplicatingId,
    ecosystemPublishOpen,
    ecosystemPublishTarget,
    ecosystemPublishState,
    confirmPublishToEcosystem,
    deleteOpen,
    deleteTarget,
    deleting,
    editorOpen,
    editorTarget,
    metaOpen,
    metaTarget,
    metaBody,
    metaSaving,
    pageMax,
    loadRows,
    resetFilters,
    filterPendingFilesystem,
    filterMissingFilesystem,
    onPublishSkill,
    onBatchPublishPending,
    onPublishToEcosystem,
    onDuplicateSkill,
    onToggleEnabled,
    openEditor,
    openMetaEditor,
    onMetaSubmit,
    confirmDelete,
    deleteTargetSkill,
    uploadSkillZip: skillsStore.uploadSkillZip,
    getSkillImportJob: skillsStore.getSkillImportJob,
    refineSkillConflictGroup: skillsStore.refineSkillConflictGroup,
    applySkillImport: skillsStore.applySkillImport,
    listSkillFiles: skillsStore.listSkillFiles,
    readSkillFile: skillsStore.readSkillFile,
    updateSkillFile: skillsStore.updateSkillFile,
    loadSkillHealth: skillsStore.loadSkillHealth,
    notify,
    confirm,
  };
}
