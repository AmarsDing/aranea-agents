// 工作台骨架 smoke（2026-12-08 界面重设计后）：工具栏切视图、标签条（固定的文档列表 + 文档标签）、
// 目录栏、以及 Workbench 装配（文档表点行 → 打开成标签）。
import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest';
import { mount } from '@vue/test-utils';
import { createI18n } from 'vue-i18n';
import { createPinia, setActivePinia } from 'pinia';
import WorkbenchTopBar from '../workbench/WorkbenchTopBar.vue';
import WorkbenchTabs from '../workbench/WorkbenchTabs.vue';
import WorkbenchSidebar from '../workbench/WorkbenchSidebar.vue';
import KnowledgeWorkbench from '../workbench/KnowledgeWorkbench.vue';
import { createKnowledgeWorkbench, type WorkbenchTab } from '../../../features/knowledge/useKnowledgeWorkbench';
import { useKnowledgeStore } from '../../../stores/knowledge';
import type { KnowledgeCollection, KnowledgeDocument } from '../../../features/knowledge/types';

vi.mock('quasar', () => ({
  useQuasar: () => ({ notify: vi.fn(), dialog: vi.fn() }),
}));

vi.stubGlobal(
  'matchMedia',
  vi.fn().mockImplementation(() => ({
    matches: true, // reduced-motion：粒子不渲染
    media: '(prefers-reduced-motion: reduce)',
    addEventListener: () => {},
    removeEventListener: () => {},
  })),
);

const i18n = createI18n({
  legacy: false,
  locale: 'zh-CN',
  missing: (_l, k) => k,
  messages: { 'zh-CN': {} },
});

const quasarStubs = {
  'q-icon': { template: '<i />' },
  // q-btn 声明 click emit，与真实 Quasar 行为一致（避免未声明时 onClick 既透传又 $emit 的双触发）
  'q-btn': { emits: ['click'], template: '<button @click="$emit(\'click\', $event)"><slot /></button>' },
  'q-btn-dropdown': { template: '<div><slot /></div>' },
  'q-list': { template: '<div><slot /></div>' },
  'q-item': { template: '<div @click="$emit(\'click\', $event)"><slot /></div>' },
  'q-item-section': { template: '<div><slot /></div>' },
  'q-tooltip': { template: '<span />' },
  'q-dialog': { template: '<div><slot /></div>' },
  'q-linear-progress': { template: '<div />' },
  'q-banner': { template: '<div><slot /></div>' },
  'q-card': { template: '<div><slot /></div>' },
  'q-tree': { template: '<div />' },
  'q-slider': { template: '<div />' },
  'q-menu': { template: '<div><slot /></div>' },
  'q-separator': { template: '<hr />' },
  'q-input': { template: '<input />' },
  'q-toggle': { template: '<span />' },
  'q-select': { template: '<span />' },
};

function globalOpts() {
  return { global: { plugins: [i18n], stubs: quasarStubs, directives: { 'close-popup': {} } } };
}

const vault: KnowledgeCollection = {
  id: 'v1',
  name: '主库',
  document_count: 3,
} as KnowledgeCollection;

function makeTab(partial: Partial<WorkbenchTab> = {}): WorkbenchTab {
  return {
    docId: 'd1',
    relPath: 'docs/note.md',
    title: 'note.md',
    mode: 'edit',
    editable: true,
    dirty: false,
    saving: false,
    baseHash: 'h1',
    content: '# hello',
    conflict: false,
    ...partial,
  };
}

describe('workbench skeleton', () => {
  beforeEach(() => vi.restoreAllMocks());
  afterEach(() => vi.unstubAllGlobals());

  it('WorkbenchTopBar 显示库名，点视图切换发 update:view', async () => {
    const w = mount(WorkbenchTopBar, {
      props: { collections: [vault], currentVaultId: 'v1', view: 'docs' },
      ...globalOpts(),
    });
    expect(w.text()).toContain('主库');
    expect(w.find('[data-test="kb-view-docs"]').classes()).toContain('kbv-seg__on');
    await w.find('[data-test="kb-view-graph"]').trigger('click');
    expect(w.emitted('update:view')?.[0]).toEqual(['graph']);
  });

  it('WorkbenchTabs：第一个标签固定是文档列表，点文档标签发 activate', async () => {
    const w = mount(WorkbenchTabs, {
      props: { tabs: [makeTab()], activeTabId: 'd1', listActive: false, candidates: [] },
      ...globalOpts(),
    });
    const tabs = w.findAll('.kb-tabs__tab');
    expect(tabs.length).toBe(2);
    expect(tabs[0].attributes('data-test')).toBe('tab-list');
    expect(tabs[1].text()).toContain('note.md');
    await tabs[1].trigger('click');
    expect(w.emitted('activate')?.[0]).toEqual(['d1']);
    await tabs[0].trigger('click');
    expect(w.emitted('activate-list')).toHaveLength(1);
  });

  it('WorkbenchTabs：没有打开的文档时显示列表插槽，不再有空态', () => {
    const w = mount(WorkbenchTabs, {
      props: { tabs: [], activeTabId: '', listActive: false, candidates: [] },
      slots: { list: '<div class="the-list">LIST</div>' },
      ...globalOpts(),
    });
    expect(w.find('.the-list').isVisible()).toBe(true);
    expect(w.find('.kb-tabs__empty').exists()).toBe(false);
    expect(w.find('.kb-tabs__head').exists()).toBe(false);
  });

  it('WorkbenchTabs：阅读 / 编辑 / 分段；只读文档没有「编辑」', async () => {
    const w = mount(WorkbenchTabs, {
      props: { tabs: [makeTab({ mode: 'preview' })], activeTabId: 'd1', listActive: false, candidates: [] },
      ...globalOpts(),
    });
    expect(w.find('[data-test="doc-mode-read"]').classes()).toContain('kbv-seg__on');
    await w.find('[data-test="doc-mode-edit"]').trigger('click');
    expect(w.emitted('toggle-mode')?.[0]).toEqual(['d1']);
    await w.find('[data-test="doc-mode-chunk"]').trigger('click');
    expect(w.find('.kb-tabs__split').exists()).toBe(true);
    expect(w.find('[data-test="doc-mode-chunk"]').classes()).toContain('kbv-seg__on');

    const ro = mount(WorkbenchTabs, {
      props: {
        tabs: [makeTab({ mode: 'preview', editable: false })],
        activeTabId: 'd1',
        listActive: false,
        candidates: [],
      },
      ...globalOpts(),
    });
    expect(ro.find('[data-test="doc-mode-edit"]').exists()).toBe(false);
  });

  it('WorkbenchSidebar 只放库和目录：显示库的个数，不再有文件行', () => {
    const w = mount(WorkbenchSidebar, {
      props: {
        nodes: [],
        selectedKey: null,
        expandedKeys: [],
        loading: false,
        error: '',
        dragFile: null,
        currentVaultId: 'v1',
        collections: [vault],
      },
      ...globalOpts(),
    });
    expect(w.find('.kbv-panel__count').text()).toBe('1');
    expect(w.find('.kb-sidebar__file').exists()).toBe(false);
  });

  it('KnowledgeWorkbench：文档表点行 → 打开成标签，并从列表切到文档', async () => {
    // A3/B4 后右栏面板经 store 缓存取数：挂 Pinia 并桩掉异步加载，避免真实网络。
    const pinia = createPinia();
    setActivePinia(pinia);
    const store = useKnowledgeStore();
    store.loadDocument = vi.fn().mockResolvedValue({
      id: 'd1',
      collection_id: 'v1',
      rel_path: 'docs/note.md',
      source: 'note.md',
      mime_type: 'text/markdown',
    } as KnowledgeDocument);
    store.loadBlockBacklinks = vi.fn().mockResolvedValue([]);
    store.loadDanglingLinks = vi.fn().mockResolvedValue([]);
    store.loadDocumentLinks = vi.fn().mockResolvedValue([]);
    store.loadDocumentNeighborhood = vi.fn().mockResolvedValue({ nodes: [], edges: [] });

    const wb = createKnowledgeWorkbench({
      getDocumentContent: vi.fn(async (id: string) => ({
        id,
        content_text: '# note',
        base_hash: 'h1',
        organized: false,
        raw_content: '',
      })),
      updateDocumentContent: vi.fn(),
    });
    const w = mount(KnowledgeWorkbench, {
      props: {
        workbench: wb,
        collections: [vault],
        documents: [
          {
            id: 'd1',
            collection_id: 'v1',
            rel_path: 'docs/note.md',
            source: 'note.md',
            status: 'indexed',
          } as KnowledgeDocument,
        ],
        currentVaultId: 'v1',
        nodes: [],
        selectedKey: null,
        expandedKeys: [],
        treeLoading: false,
        treeError: '',
        dragFile: null,
        currentPrefix: 'docs/',
      },
      ...globalOpts(),
    });
    // 一进来是文档列表，右侧检视不出现。
    expect(w.find('[data-test="tab-list"]').classes()).toContain('kb-tabs__tab--active');
    expect(w.find('.kb-side-panels').exists()).toBe(false);
    await w.find('tr[data-doc="d1"]').trigger('click');
    await vi.waitFor(() => expect(wb.tabs.value.length).toBe(1));
    expect(wb.tabs.value[0].docId).toBe('d1');
    expect(wb.activeTabId.value).toBe('d1');
    await vi.waitFor(() => expect(w.find('[data-test="tab-list"]').classes()).not.toContain('kb-tabs__tab--active'));
    expect(w.find('.kb-side-panels').exists()).toBe(true);
  });
});
