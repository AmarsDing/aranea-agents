// useSkillsPage — 行为契约：
// 1) 筛选变更时 page>1 自动归 1（useListPage watch 重置逻辑）；
// 2) 删除当前页最后一个条目后空页回退（deleteTargetSkill 的 page 回退）；
// 3) S-2 冒烟：rows/total 不再本地维护副本，直接别名 store 状态，行操作无需手动同步。
import { describe, it, expect, vi, beforeEach } from 'vitest';
import { setActivePinia, createPinia } from 'pinia';
import { mount, flushPromises } from '@vue/test-utils';
import { defineComponent } from 'vue';
import { useSkillsPage } from '../useSkillsPage';
import { useSkillsStore } from '../../../stores/skills';
import { listSkills, toggleSkillEnabled, deleteSkill, publishSkill, getSkillFilesystemHealth } from '../api';
import type { Skill, SkillListQuery } from '../types';

vi.mock('../../../composables/useAppConfirm', () => ({
  confirm: vi.fn(async () => true),
}));

vi.mock('quasar', () => ({
  useQuasar: () => ({ notify: vi.fn(), dialog: vi.fn(() => ({ onOk: vi.fn(), onCancel: vi.fn() })) }),
}));

vi.mock('vue-i18n', async (importOriginal) => ({
  ...(await importOriginal<typeof import('vue-i18n')>()),
  useI18n: () => ({ t: (key: string) => key }),
}));

vi.mock('../../../stores/ecosystem', () => ({
  useEcosystemStore: () => ({ products: [] as { name: string }[], load: vi.fn(async () => {}) }),
}));

vi.mock('../api', () => ({
  listSkills: vi.fn(async () => ({ items: [], total: 0, page: 1, page_size: 20 })),
  listSkillRuns: vi.fn(async () => ({ items: [], total: 0, page: 1, page_size: 20 })),
  toggleSkillEnabled: vi.fn(),
  publishSkill: vi.fn(),
  duplicateSkill: vi.fn(),
  deleteSkill: vi.fn(async () => {}),
  uploadSkillZip: vi.fn(),
  getSkillImportJob: vi.fn(),
  refineSkillConflictGroup: vi.fn(),
  applySkillImport: vi.fn(),
  getSkillFilesystemHealth: vi.fn(async () => ({
    root_accessible: true,
    resolved_root: '/tmp/skills',
    missing_count: 0,
    pending_filesystem_count: 0,
  })),
  getSkill: vi.fn(async () => ({ skill: { id: 's1' }, bodyMarkdown: '' })),
  getSkillHealth: vi.fn(),
  listSkillFiles: vi.fn(async () => []),
  readSkillFile: vi.fn(async () => ({ path: 'SKILL.md', content: '' })),
  updateSkillFile: vi.fn(),
  createSkill: vi.fn(),
  updateSkill: vi.fn(),
  getSkillVersions: vi.fn(),
  rollbackSkillVersion: vi.fn(),
  listSkillTags: vi.fn(async () => []),
  createSkillTag: vi.fn(),
  renameSkillTag: vi.fn(),
  deleteSkillTag: vi.fn(),
}));

const skillA: Skill = {
  id: 's1',
  name: 'Alpha',
  slug: 'alpha',
  description: '',
  tags: [],
  status: 'published',
  enabled: true,
  current_version: null,
  invoke_count: 0,
  success_count: 0,
  failure_count: 0,
  usage_count_7d: 0,
  avg_duration_ms: null,
  last_duration_ms: null,
  created_at: '',
  updated_at: '',
  permissions: { can_edit: true, can_delete: true, can_toggle_enabled: true, can_duplicate: true },
};
const skillB: Skill = { ...skillA, id: 's2', name: 'Beta', slug: 'beta' };

function setupPage() {
  let page!: ReturnType<typeof useSkillsPage>;
  mount(
    defineComponent({
      setup() {
        page = useSkillsPage();
        return () => null;
      },
    }),
  );
  return page;
}

describe('useSkillsPage', () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    vi.clearAllMocks();
  });

  it('筛选变更时 page>1 自动归 1', async () => {
    vi.mocked(listSkills).mockImplementation(async (query?: SkillListQuery) => ({
      items: query?.page === 2 ? [skillB] : [skillA],
      total: 21,
      page: query?.page ?? 1,
      page_size: query?.page_size ?? 20,
    }));
    const page = setupPage();
    await flushPromises();
    expect(page.page.value).toBe(1);

    page.page.value = 2;
    await flushPromises();
    expect(vi.mocked(listSkills).mock.calls.at(-1)?.[0]?.page).toBe(2);

    page.search.value = 'foo';
    await flushPromises();
    expect(page.page.value).toBe(1);
    const lastQuery = vi.mocked(listSkills).mock.calls.at(-1)?.[0];
    expect(lastQuery?.page).toBe(1);
    expect(lastQuery?.search).toBe('foo');
  });

  it('删除当前页最后一个条目后空页回退到上一页', async () => {
    let deleted = false;
    vi.mocked(deleteSkill).mockImplementation(async () => {
      deleted = true;
    });
    vi.mocked(listSkills).mockImplementation(async (query?: SkillListQuery) => {
      if (query?.page === 2)
        return { items: deleted ? [] : [skillB], total: deleted ? 20 : 21, page: 2, page_size: query.page_size ?? 20 };
      return { items: [skillA], total: deleted ? 20 : 21, page: query?.page ?? 1, page_size: query?.page_size ?? 20 };
    });
    const page = setupPage();
    await flushPromises();

    page.page.value = 2;
    await flushPromises();
    expect(page.rows.value.map((s) => s.id)).toEqual(['s2']);

    page.confirmDelete(skillB);
    expect(page.deleteOpen.value).toBe(true);
    await page.deleteTargetSkill();
    await flushPromises();

    expect(deleteSkill).toHaveBeenCalledWith('s2');
    expect(page.deleteOpen.value).toBe(false);
    // 空页触发回退：page 归 1，并重新加载上一页内容
    expect(page.page.value).toBe(1);
    expect(page.rows.value.map((s) => s.id)).toEqual(['s1']);
  });

  it('S-2：rows/total 直接来自 store，行操作无需手动同步', async () => {
    vi.mocked(listSkills).mockResolvedValue({ items: [skillA], total: 1, page: 1, page_size: 20 });
    const store = useSkillsStore();
    const page = setupPage();
    await flushPromises();

    // 同一引用：composable 不再持有本地 rows/total 副本
    expect(page.rows.value).toBe(store.skills);
    expect(page.total.value).toBe(1);

    vi.mocked(toggleSkillEnabled).mockResolvedValue({ ...skillA, enabled: false });
    await page.onToggleEnabled(skillA, false);
    expect(page.rows.value[0]?.enabled).toBe(false);
    expect(store.skills[0]?.enabled).toBe(false);
  });

  it('单个发布成功后刷新磁盘健康计数', async () => {
    const draftA: Skill = { ...skillA, status: 'draft', enabled: false };
    vi.mocked(listSkills).mockResolvedValue({ items: [draftA], total: 1, page: 1, page_size: 20 });
    vi.mocked(publishSkill).mockResolvedValue({ ...draftA, status: 'published', enabled: true });
    const page = setupPage();
    await flushPromises();
    const healthCallsBefore = vi.mocked(getSkillFilesystemHealth).mock.calls.length;

    await page.onPublishSkill(draftA);
    await flushPromises();

    expect(publishSkill).toHaveBeenCalledWith('s1');
    expect(vi.mocked(getSkillFilesystemHealth).mock.calls.length).toBeGreaterThan(healthCallsBefore);
  });

  it('批量发布拉取全部待发布磁盘草稿并逐条发布后刷新列表', async () => {
    const draftA: Skill = { ...skillA, id: 'd1', status: 'draft', enabled: false, sync_origin: 'filesystem' };
    const draftB: Skill = { ...skillB, id: 'd2', status: 'draft', enabled: false, sync_origin: 'filesystem' };
    vi.mocked(listSkills).mockImplementation(async (query?: SkillListQuery) => {
      if (query?.sync_origin === 'filesystem' && query?.status === 'draft') {
        return { items: [draftA, draftB], total: 2, page: 1, page_size: 100 };
      }
      return { items: [draftA, draftB], total: 2, page: 1, page_size: 20 };
    });
    vi.mocked(publishSkill).mockImplementation(async (id: string) => ({
      ...(id === 'd1' ? draftA : draftB),
      status: 'published',
      enabled: true,
    }));

    const page = setupPage();
    await flushPromises();
    await page.onBatchPublishPending();
    await flushPromises();

    expect(publishSkill).toHaveBeenCalledTimes(2);
    expect(publishSkill).toHaveBeenCalledWith('d1');
    expect(publishSkill).toHaveBeenCalledWith('d2');
    expect(page.batchPublishing.value).toBe(false);
  });
});
