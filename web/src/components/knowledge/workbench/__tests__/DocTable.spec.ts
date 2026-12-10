// 文档表（2026-12-08 界面重设计）：取行、打开、行菜单（重嵌入 / 可见范围的置灰规则）、筛选排序、五态。
// 行菜单的几条规则原来在 WorkbenchSidebar.spec.ts（文件列表搬到了这里，用例跟着搬）。
import { describe, expect, it, vi } from 'vitest';
import { mount } from '@vue/test-utils';
import { createI18n } from 'vue-i18n';
import DocTable from '../DocTable.vue';
import type { KnowledgeCollection, KnowledgeDocument } from '../../../../features/knowledge/types';

vi.mock('quasar', () => ({
  useQuasar: () => ({ notify: vi.fn(), dialog: vi.fn() }),
}));

const i18n = createI18n({ legacy: false, locale: 'zh-CN', missing: (_l, k) => k, messages: { 'zh-CN': {} } });

// 右键菜单是 Teleport 到 body 的浮层：这里换成原地渲染的桩，按 key 点。
const ctxStub = {
  props: ['visible', 'items'],
  emits: ['select', 'close'],
  template:
    '<div v-if="visible" class="ctx"><button v-for="it in items" :key="it.key" :data-key="it.key" :disabled="it.disabled" @click="$emit(\'select\', it.key)">{{ it.label }}</button></div>',
};

const stubs = {
  'q-icon': { template: '<i />' },
  'q-btn': { emits: ['click'], template: '<button @click="$emit(\'click\', $event)"><slot /></button>' },
  'q-input': {
    props: ['modelValue'],
    emits: ['update:modelValue'],
    template: '<input :value="modelValue" @input="$emit(\'update:modelValue\', $event.target.value)" />',
  },
  'q-tooltip': { template: '<span />' },
  AppContextMenu: ctxStub,
  BulkActionsBar: { props: ['count'], template: '<div class="bulk">{{ count }}</div>' },
};

const semanticVault = { id: 'v1', name: '语义库', embedding_model: 'bge-m3' } as KnowledgeCollection;
const lexicalVault = { id: 'v1', name: '词法库', embedding_model: '' } as KnowledgeCollection;

function doc(id: string, rel: string, extra: Partial<KnowledgeDocument> = {}): KnowledgeDocument {
  return {
    id,
    collection_id: 'v1',
    source: rel.slice(rel.lastIndexOf('/') + 1),
    rel_path: rel,
    status: 'indexed',
    chunk_count: 3,
    size_bytes: 1024,
    doc_type: 'design',
    updated_at: '2026-12-01T00:00:00Z',
    tags: [],
    summary: '',
    ...extra,
  } as KnowledgeDocument;
}

const docs = [
  doc('d1', 'docs/note.md', { chunk_count: 9 }),
  doc('d2', 'docs/sub/plan.md', { doc_type: 'plan', chunk_count: 2 }),
  doc('d3', 'docs/bad.html', { status: 'error', error_message: 'too big', chunk_count: 0 }),
  doc('d4', 'other/x.md'),
];

function mountTable(over: Record<string, unknown> = {}) {
  return mount(DocTable, {
    props: {
      documents: docs,
      currentVaultId: 'v1',
      currentPrefix: 'docs/',
      collections: [semanticVault],
      stats: { d1: { in: 4, out: 1, entities: 7 } },
      ...over,
    },
    global: { plugins: [i18n], stubs },
  });
}

describe('DocTable', () => {
  it('只列当前目录（含子目录）下的文档，带上后端给的三个数字', () => {
    const w = mountTable();
    const rows = w.findAll('tr.kbv-tbl__row');
    expect(rows.length).toBe(3);
    const text = w.text();
    expect(text).toContain('note.md');
    expect(text).toContain('plan.md');
    expect(text).not.toContain('x.md');
    const d1 = w.find('tr[data-doc="d1"]').text();
    expect(d1).toContain('4 / 1');
    expect(d1).toContain('7');
    // 子目录里的文档在名字后面带出相对目录
    expect(w.find('tr[data-doc="d2"]').text()).toContain('sub');
  });

  it('后端没给统计时三列显示破折号，不显示 0', () => {
    const w = mountTable({ stats: null });
    expect(w.find('tr[data-doc="d1"]').text()).toContain('—');
    expect(w.find('tr[data-doc="d1"]').text()).not.toContain('0 / 0');
  });

  it('点行发 open-file，带的是既有文件操作要的节点形状', async () => {
    const w = mountTable();
    await w.find('tr[data-doc="d1"]').trigger('click');
    const node = w.emitted('open-file')?.[0]?.[0] as { doc_id: string; path: string; kind: string };
    expect(node.doc_id).toBe('d1');
    expect(node.path).toBe('docs/note.md');
    expect(node.kind).toBe('file');
  });

  it('Ctrl 点行是多选，不打开；选中后工具条换成批量操作', async () => {
    const w = mountTable();
    await w.find('tr[data-doc="d1"]').trigger('click', { ctrlKey: true });
    expect(w.emitted('open-file')).toBeUndefined();
    expect(w.find('.bulk').exists()).toBe(true);
    expect(w.find('.bulk').text()).toBe('1');
  });

  it('行右键菜单：重新向量化发 file-action reembed', async () => {
    const w = mountTable();
    await w.find('tr[data-doc="d1"]').trigger('contextmenu');
    const item = w.find('.ctx [data-key="reembed"]');
    expect(item.exists()).toBe(true);
    await item.trigger('click');
    const ev = w.emitted('file-action')?.[0] as [string, { doc_id: string }];
    expect(ev[0]).toBe('reembed');
    expect(ev[1].doc_id).toBe('d1');
  });

  it('仅词法的库（没绑向量模型）：重新向量化置灰', async () => {
    const w = mountTable({ collections: [lexicalVault] });
    await w.find('tr[data-doc="d1"]').trigger('contextmenu');
    expect(w.find('.ctx [data-key="reembed"]').attributes('disabled')).toBeDefined();
  });

  it('不是属主也不是管理员：改可见范围的三项置灰', async () => {
    const w = mountTable();
    await w.find('tr[data-doc="d1"]').trigger('contextmenu');
    for (const k of ['private', 'collection', 'sharing']) {
      expect(w.find(`.ctx [data-key="${k}"]`).attributes('disabled')).toBeDefined();
    }
  });

  it('管理员可以改可见范围', async () => {
    const w = mountTable({ isAdmin: true });
    await w.find('tr[data-doc="d1"]').trigger('contextmenu');
    await w.find('.ctx [data-key="private"]').trigger('click');
    expect((w.emitted('file-action')?.[0] as [string])[0]).toBe('private');
  });

  it('右键菜单里的「在图谱中定位」「检查分段」走各自的事件', async () => {
    const w = mountTable();
    await w.find('tr[data-doc="d2"]').trigger('contextmenu');
    await w.find('.ctx [data-key="locate"]').trigger('click');
    expect(w.emitted('locate')?.[0]).toEqual(['d2']);
    await w.find('tr[data-doc="d2"]').trigger('contextmenu');
    await w.find('.ctx [data-key="chunks"]').trigger('click');
    expect((w.emitted('open-chunks')?.[0]?.[0] as { doc_id: string }).doc_id).toBe('d2');
  });

  it('只看失败：只剩解析失败的那篇', async () => {
    const w = mountTable();
    await w.find('[data-test="filter-failed"]').trigger('click');
    const rows = w.findAll('tr.kbv-tbl__row');
    expect(rows.length).toBe(1);
    expect(rows[0].attributes('data-doc')).toBe('d3');
  });

  it('点表头按分段数排序，再点一次反向', async () => {
    const w = mountTable();
    const th = w.findAll('button.kbv-tbl__th').find((b) => b.text().includes('kbView.docs.col.chunks'));
    await th?.trigger('click');
    expect(w.findAll('tr.kbv-tbl__row')[0].attributes('data-doc')).toBe('d1');
    await th?.trigger('click');
    expect(w.findAll('tr.kbv-tbl__row')[0].attributes('data-doc')).toBe('d3');
  });

  it('路径上点上级目录发 select-prefix', async () => {
    const w = mountTable({ currentPrefix: 'docs/sub/' });
    const crumbs = w.findAll('.kbv-scope__crumb');
    expect(crumbs.length).toBe(2); // 库名、docs；当前目录 sub 不是按钮
    await crumbs[1].trigger('click');
    expect(w.emitted('select-prefix')?.[0]).toEqual(['docs/']);
  });

  // 五态契约：失败和空数据互斥。
  it('没有文档也没有错误时才显示空态', () => {
    const w = mountTable({ documents: [] });
    expect(w.find('.kbv-empty').exists()).toBe(true);
  });

  it('页面级加载失败时不显示空态', () => {
    const w = mountTable({ documents: [], loadError: 'collections 500' });
    expect(w.find('.kbv-empty').exists()).toBe(false);
  });
});
