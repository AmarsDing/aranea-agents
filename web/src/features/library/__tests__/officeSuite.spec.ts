import { describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { i18n } from '../../../i18n';
import LibraryPreview from '../components/LibraryPreview.vue';
import * as kbApi from '../../knowledge/api';

vi.mock('quasar', async (importOriginal) => {
  const actual = await importOriginal<typeof import('quasar')>();
  return {
    ...actual,
    useQuasar: () => ({ notify: vi.fn(), dialog: vi.fn() }),
  };
});
import {
  createBlankOfficeBlob,
  OFFICE_MIME,
  parseDocxArchive,
  parsePptxArchive,
  parseXlsxArchive,
  serializeDocxArchive,
  serializePptxArchive,
  serializeXlsxArchive,
  unzipRaw,
  updateXlsxCellInput,
  zipRaw,
} from '../officeSuite';

const ENC = new TextEncoder();

describe('officeSuite 高保真解析与在线编辑回写', () => {
  it('Word (.docx)：解析样式/合并单元格/内嵌图片，并支持 DOM 编辑后无损回写原归档', async () => {
    const fakePng = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]);
    const entries = new Map<string, Uint8Array>([
      [
        'word/styles.xml',
        ENC.encode(`<w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
          <w:style w:type="paragraph" w:styleId="Heading1"><w:name w:val="heading 1"/><w:pPr><w:jc w:val="center"/></w:pPr></w:style>
        </w:styles>`),
      ],
      [
        'word/_rels/document.xml.rels',
        ENC.encode(`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
          <Relationship Id="rIdImg1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="media/image1.png"/>
        </Relationships>`),
      ],
      ['word/media/image1.png', fakePng],
      [
        'word/document.xml',
        ENC.encode(`<?xml version="1.0" encoding="UTF-8"?>
          <w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"
                      xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"
                      xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing"
                      xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main">
            <w:body>
              <w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>公司 AI 实施方案</w:t></w:r></w:p>
              <w:p><w:r><w:rPr><w:b/><w:color w:val="C00000"/></w:rPr><w:t>重点结论</w:t></w:r></w:p>
              <w:p><w:r><w:drawing><wp:inline><wp:extent cx="952500" cy="476250"/><a:graphic><a:graphicData><a:blip r:embed="rIdImg1"/></a:graphicData></a:graphic></wp:inline></w:drawing></w:r></w:p>
              <w:tbl>
                <w:tblGrid><w:gridCol w:w="4500"/><w:gridCol w:w="4500"/></w:tblGrid>
                <w:tr><w:tc><w:tcPr><w:gridSpan w:val="2"/><w:shd w:fill="E2E8F0"/></w:tcPr><w:p><w:r><w:t>合并表头</w:t></w:r></w:p></w:tc></w:tr>
                <w:tr>
                  <w:tc><w:p><w:r><w:t>编制单位</w:t></w:r></w:p></w:tc>
                  <w:tc><w:p><w:r><w:t>AI 工作组</w:t></w:r></w:p></w:tc>
                </w:tr>
              </w:tbl>
              <w:sectPr><w:pgSz w:w="11906" w:h="16838"/></w:sectPr>
            </w:body>
          </w:document>`),
      ],
    ]);

    const initialBlob = await zipRaw(entries, OFFICE_MIME.docx);
    const parsed = await parseDocxArchive(await initialBlob.arrayBuffer());
    expect(parsed.headings).toHaveLength(1);
    expect(parsed.headings[0]?.text).toBe('公司 AI 实施方案');
    expect(parsed.pages[0]).toContain('colspan="2"');
    expect(parsed.pages[0]).toContain('data-rid="rIdImg1"');

    // Simulate online WYSIWYG edit in paper DOM
    const host = document.createElement('div');
    const paperContent = document.createElement('div');
    paperContent.className = 'ofc-paper__content';
    paperContent.innerHTML = parsed.pages[0]!.replace('AI 工作组', 'AI 平台研发中心 V2');
    host.appendChild(paperContent);

    const savedBlob = await serializeDocxArchive(parsed, host);
    const reparsed = await parseDocxArchive(await savedBlob.arrayBuffer());
    expect(reparsed.pages[0]).toContain('AI 平台研发中心 V2');
    expect(reparsed.pages[0]).toContain('colspan="2"');
    expect(reparsed.pages[0]).toContain('data-rid="rIdImg1"');
    // Original embedded PNG binary is preserved byte-for-byte
    const rawMap = await unzipRaw(await savedBlob.arrayBuffer());
    expect(Array.from(rawMap.get('word/media/image1.png') ?? [])).toEqual(Array.from(fakePng));
  });

  it('Excel (.xlsx)：解析日期/百分比格式、合并单元格与公式求值，并支持编辑与新增工作表回写', async () => {
    const entries = new Map<string, Uint8Array>([
      [
        '[Content_Types].xml',
        ENC.encode(`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
          <Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>
          <Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>
        </Types>`),
      ],
      [
        'xl/workbook.xml',
        ENC.encode(`<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
          <sheets><sheet name="预算表" sheetId="1" r:id="rId1"/></sheets>
        </workbook>`),
      ],
      [
        'xl/_rels/workbook.xml.rels',
        ENC.encode(`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
          <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/>
        </Relationships>`),
      ],
      [
        'xl/styles.xml',
        ENC.encode(`<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
          <fonts count="1"><font><b/></font></fonts>
          <fills count="1"><fill><patternFill patternType="none"/></fill></fills>
          <cellXfs count="2">
            <xf numFmtId="0" fontId="0" fillId="0"/>
            <xf numFmtId="14" fontId="0" fillId="0"/>
          </cellXfs>
        </styleSheet>`),
      ],
      ['xl/sharedStrings.xml', ENC.encode('<sst><si><t>总计</t></si></sst>')],
      [
        'xl/worksheets/sheet1.xml',
        ENC.encode(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
          <sheetData>
            <row r="1"><c r="A1" t="s"><v>0</v></c><c r="C1" s="1"><v>45635</v></c></row>
            <row r="2"><c r="A2"><v>100</v></c><c r="B2"><v>250</v></c><c r="C2"><f>SUM(A2:B2)</f><v>0</v></c></row>
          </sheetData>
          <mergeCells count="1"><mergeCell ref="A1:B1"/></mergeCells>
        </worksheet>`),
      ],
    ]);

    const wb = await parseXlsxArchive(await (await zipRaw(entries, OFFICE_MIME.xlsx)).arrayBuffer());
    const sheet = wb.sheets[0]!;
    expect(sheet.name).toBe('预算表');
    expect(sheet.cells[0]![0]!.merge).toEqual({ rowSpan: 1, colSpan: 2 });
    expect(sheet.cells[0]![1]!.merge).toBe('hidden');
    expect(sheet.cells[0]![2]!.display).toBe('2024-12-09');
    expect(sheet.cells[1]![2]!.display).toBe('350');

    // Update A2 -> formula C2 updates live to 650
    updateXlsxCellInput(sheet, 1, 0, '400');
    expect(sheet.cells[1]![2]!.display).toBe('650');

    const saved = await serializeXlsxArchive(wb);
    const reparsed = await parseXlsxArchive(await saved.arrayBuffer());
    expect(reparsed.sheets[0]!.cells[1]![0]!.raw).toBe('400');
    expect(reparsed.sheets[0]!.cells[1]![2]!.formula).toBe('SUM(A2:B2)');
    expect(reparsed.sheets[0]!.cells[1]![2]!.display).toBe('650');
  });

  it('PowerPoint (.pptx)：解析 16:9 画布与定位文本框，支持改字与增页后无损回写', async () => {
    const entries = new Map<string, Uint8Array>([
      [
        '[Content_Types].xml',
        ENC.encode(`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
          <Override PartName="/ppt/presentation.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.presentation.main+xml"/>
          <Override PartName="/ppt/slides/slide1.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.slide+xml"/>
        </Types>`),
      ],
      [
        'ppt/presentation.xml',
        ENC.encode(`<p:presentation xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
          <p:sldIdLst><p:sldId id="256" r:id="rId1"/></p:sldIdLst>
          <p:sldSz cx="12192000" cy="6858000"/>
        </p:presentation>`),
      ],
      [
        'ppt/_rels/presentation.xml.rels',
        ENC.encode(`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
          <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slide" Target="slides/slide1.xml"/>
        </Relationships>`),
      ],
      [
        'ppt/slides/slide1.xml',
        ENC.encode(`<p:sld xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main">
          <p:cSld><p:spTree>
            <p:sp>
              <p:nvSpPr><p:nvPr><p:ph type="title"/></p:nvPr></p:nvSpPr>
              <p:spPr><a:xfrm><a:off x="914400" y="685800"/><a:ext cx="10363200" cy="1143000"/></a:xfrm></p:spPr>
              <p:txBody><a:p><a:r><a:rPr sz="3200" b="1"/><a:t>年度战略汇报</a:t></a:r></a:p></p:txBody>
            </p:sp>
          </p:spTree></p:cSld>
        </p:sld>`),
      ],
    ]);

    const pres = await parsePptxArchive(await (await zipRaw(entries, OFFICE_MIME.pptx)).arrayBuffer());
    expect(pres.slides).toHaveLength(1);
    expect(pres.slides[0]!.title).toBe('年度战略汇报');
    const firstEl = pres.slides[0]!.elements[0]!;
    expect(firstEl.kind).toBe('text');
    if (firstEl.kind === 'text') {
      firstEl.paragraphs[0]!.text = '年度战略汇报（已修订）';
    }

    const saved = await serializePptxArchive(pres);
    const reparsed = await parsePptxArchive(await saved.arrayBuffer());
    expect(reparsed.slides[0]!.title).toBe('年度战略汇报（已修订）');
  });

  it('LibraryPreview + OfficeSuiteWorkspace 真实挂载渲染 .docx 无运行时异常', async () => {
    const entries = new Map<string, Uint8Array>([
      [
        'word/document.xml',
        ENC.encode(`<?xml version="1.0" encoding="UTF-8"?>
          <w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
            <w:body><w:p><w:r><w:t>正文测试段落</w:t></w:r></w:p></w:body>
          </w:document>`),
      ],
    ]);
    const docxBlob = await zipRaw(entries, OFFICE_MIME.docx);
    vi.spyOn(kbApi, 'createDocumentOfficeSession').mockResolvedValue({
      provider: 'builtin',
      available: false,
      can_edit: true,
    });
    vi.spyOn(kbApi, 'fetchDocumentAsset').mockResolvedValue({ blob: docxBlob, filename: '方案.docx' });

    const wrapper = mount(LibraryPreview, {
      props: {
        node: {
          name: '公司AI落地实施方案（V1.9）.docx',
          path: '公司AI落地实施方案（V1.9）.docx',
          kind: 'file',
          doc_id: '93c88738-5fe2-417f-a426-7bb3bad16550',
          summary: '',
          tags: [],
          doc_type: 'note',
          status: 'indexed',
          size_bytes: 316077,
          updated_at: '2026-12-09T09:32:00Z',
          error_message: '',
        },
        library: {
          id: '7a0ac2509b7a629e56e1',
          name: '工作区文档 · 知识编译',
          description: '',
          embedding_model: '',
          dim: 0,
          status: 'active',
          document_count: 1,
          chunk_count: 1,
          workspace: 'default',
          created_at: '',
          updated_at: '',
          root_path: '',
          sync_state: '',
          last_sync_at: '',
          vault_backend: 'team',
          space: 'mine',
        },
        localEnabled: false,
        favorite: false,
      },
      global: {
        plugins: [i18n],
        stubs: {
          'q-btn': { template: '<button><slot /></button>' },
          'q-icon': true,
          'q-tooltip': true,
          'q-menu': true,
          'q-list': true,
          'q-item': true,
          'q-item-section': true,
          'q-linear-progress': true,
        },
        directives: {
          'close-popup': {},
        },
      },
    });
    await flushPromises();
    await new Promise((r) => setTimeout(r, 50));
    await flushPromises();
    expect(wrapper.find('.ofc-suite--docx').exists()).toBe(true);
    expect(wrapper.find('.ofc-paper__content').html()).toContain('正文测试段落');
    expect(wrapper.find('.ofc-paper').attributes('style')).toContain('width: 100%');
  });

  it('Word 目录支持层级展开/折叠、一键全折/全展，且表格深浅底色自动保障对比度', async () => {
    const entries = new Map<string, Uint8Array>([
      [
        'word/styles.xml',
        ENC.encode(`<w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
          <w:style w:type="paragraph" w:styleId="Heading1"><w:name w:val="heading 1"/></w:style>
          <w:style w:type="paragraph" w:styleId="Heading2"><w:name w:val="heading 2"/></w:style>
        </w:styles>`),
      ],
      [
        'word/document.xml',
        ENC.encode(`<?xml version="1.0" encoding="UTF-8"?>
          <w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
            <w:body>
              <w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>1 总体说明</w:t></w:r></w:p>
              <w:p><w:pPr><w:pStyle w:val="Heading2"/></w:pPr><w:r><w:t>1.1 编制目的</w:t></w:r></w:p>
              <w:p><w:pPr><w:pStyle w:val="Heading2"/></w:pPr><w:r><w:t>1.2 建设背景</w:t></w:r></w:p>
              <w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>2 现有资源分析</w:t></w:r></w:p>
              <w:tbl>
                <w:tr>
                  <w:tc><w:tcPr><w:shd w:fill="DCE6F1"/></w:tcPr><w:p><w:r><w:t>浅蓝表头</w:t></w:r></w:p></w:tc>
                  <w:tc><w:tcPr><w:shd w:fill="1F3864"/></w:tcPr><w:p><w:r><w:t>深蓝表头</w:t></w:r></w:p></w:tc>
                </w:tr>
              </w:tbl>
            </w:body>
          </w:document>`),
      ],
    ]);
    const docxBlob = await zipRaw(entries, OFFICE_MIME.docx);
    const parsed = await parseDocxArchive(await docxBlob.arrayBuffer());
    // 浅蓝单元格保持纸面深墨色（不注入白色），深蓝单元格自动反白
    expect(parsed.pages[0]).toContain('background-color:#DCE6F1');
    expect(parsed.pages[0]).not.toMatch(/background-color:#DCE6F1[^"]*color:#ffffff/i);
    expect(parsed.pages[0]).toMatch(/background-color:#1F3864;color:#ffffff/i);

    vi.spyOn(kbApi, 'createDocumentOfficeSession').mockResolvedValue({
      provider: 'builtin',
      available: false,
      can_edit: true,
    });
    vi.spyOn(kbApi, 'fetchDocumentAsset').mockResolvedValue({ blob: docxBlob, filename: '方案.docx' });
    const wrapper = mount(LibraryPreview, {
      props: {
        node: {
          name: '公司AI落地实施方案（V1.9）.docx',
          path: '公司AI落地实施方案（V1.9）.docx',
          kind: 'file',
          doc_id: '93c88738-5fe2-417f-a426-7bb3bad16550',
          summary: '',
          tags: [],
          doc_type: 'note',
          status: 'indexed',
          size_bytes: 316077,
          updated_at: '2026-12-09T09:32:00Z',
          error_message: '',
        },
        library: null,
        localEnabled: false,
        favorite: false,
      },
      global: {
        plugins: [i18n],
        stubs: {
          'q-btn': { template: '<button><slot /></button>' },
          'q-icon': true,
          'q-tooltip': true,
          'q-menu': true,
          'q-list': true,
          'q-item': true,
          'q-item-section': true,
          'q-linear-progress': true,
        },
        directives: { 'close-popup': {} },
      },
    });
    await flushPromises();
    await new Promise((r) => setTimeout(r, 50));
    await flushPromises();

    // 初始展开 4 个标题，只有第 1 章拥有子级折叠按钮
    expect(wrapper.findAll('.ofc-word-nav__row')).toHaveLength(4);
    const foldBtns = wrapper.findAll('.ofc-word-nav__tog');
    expect(foldBtns).toHaveLength(1);

    // 点击折叠第 1 章 -> 1.1、1.2 隐藏，只剩 1、2 两章
    await foldBtns[0]!.trigger('click');
    expect(wrapper.findAll('.ofc-word-nav__row')).toHaveLength(2);

    // 点击顶栏“全部展开”按钮 -> 恢复 4 项
    const headBtns = wrapper.findAll('.ofc-word-nav__hbtn');
    await headBtns[0]!.trigger('click');
    expect(wrapper.findAll('.ofc-word-nav__row')).toHaveLength(4);

    // 点击顶栏收起目录侧栏按钮 -> 目录窗格隐藏
    await headBtns[1]!.trigger('click');
    expect(wrapper.find('.ofc-word-nav').exists()).toBe(false);
  });

  it('createBlankOfficeBlob：新建空白 Word / Excel / PPT 均可正常解析并立即在线编辑', async () => {
    const docx = await parseDocxArchive(await (await createBlankOfficeBlob('docx', '新立项书')).arrayBuffer());
    expect(docx.pages[0]).toContain('新立项书');

    const xlsx = await parseXlsxArchive(await (await createBlankOfficeBlob('xlsx', '月度台账')).arrayBuffer());
    expect(xlsx.sheets[0]?.cells[0]?.[0]?.display).toBe('月度台账');

    const pptx = await parsePptxArchive(await (await createBlankOfficeBlob('pptx', '产品发布')).arrayBuffer());
    expect(pptx.slides[0]?.title).toBe('产品发布');
  });

  it('LibraryPreview + ExternalOfficeEditor 支持 ONLYOFFICE 与 Collabora Online (WOPI) 双协议挂载', async () => {
    let capturedEvents: Record<string, (ev?: { data?: boolean }) => void> = {};
    const destroySpy = vi.fn();
    window.DocsAPI = {
      DocEditor: class {
        constructor(_id: string, cfg: Record<string, unknown>) {
          capturedEvents = (cfg.events ?? {}) as Record<string, (ev?: { data?: boolean }) => void>;
          capturedEvents.onAppReady?.();
        }
        destroyEditor = destroySpy;
      },
    };

    // 1. ONLYOFFICE 模式
    vi.spyOn(kbApi, 'createDocumentOfficeSession').mockResolvedValueOnce({
      provider: 'onlyoffice',
      available: true,
      can_edit: true,
      public_url: 'http://127.0.0.1:9324',
      script_url: 'http://127.0.0.1:9324/web-apps/apps/api/documents/api.js',
      onlyoffice: {
        config: { documentType: 'word', token: 'signed-jwt' },
      },
    });

    const wrapper = mount(LibraryPreview, {
      attachTo: document.body,
      props: {
        node: {
          name: '公司AI落地实施方案（V1.9）.docx',
          path: '公司AI落地实施方案（V1.9）.docx',
          kind: 'file',
          doc_id: 'doc-oo-1',
          summary: '',
          tags: [],
          doc_type: 'note',
          status: 'indexed',
          size_bytes: 316077,
          updated_at: '2026-12-09T09:32:00Z',
          error_message: '',
        },
        library: null,
        localEnabled: false,
        favorite: false,
      },
      global: {
        plugins: [i18n],
        stubs: {
          'q-btn': { template: '<button><slot /></button>' },
          'q-icon': true,
          'q-tooltip': true,
          'q-menu': true,
          'q-list': true,
          'q-item': true,
          'q-item-section': true,
          'q-linear-progress': true,
        },
        directives: { 'close-popup': {} },
      },
    });
    await flushPromises();
    expect(wrapper.find('.ofc-ext[data-provider="onlyoffice"]').exists()).toBe(true);

    capturedEvents.onDocumentStateChange?.({ data: true });
    await flushPromises();
    expect(wrapper.emitted('dirty')?.at(-1)).toEqual([true]);

    capturedEvents.onDocumentStateChange?.({ data: false });
    await flushPromises();
    expect(wrapper.emitted('saved')?.length).toBe(1);

    // 2. 切换到另一份文档走 Collabora Online (WOPI) 模式
    const submitSpy = vi.spyOn(HTMLFormElement.prototype, 'submit').mockImplementation(() => {});
    vi.spyOn(kbApi, 'createDocumentOfficeSession').mockResolvedValueOnce({
      provider: 'collabora',
      available: true,
      can_edit: true,
      public_url: 'http://127.0.0.1:9325',
      collabora: {
        iframe_url:
          'http://127.0.0.1:9325/browser/dist/cool.html?WOPISrc=http%3A%2F%2Fhost.docker.internal%3A9320%2Fv1%2Fknowledge%2Foffice-gateway%2Fwopi%2Ffiles%2Fdoc-co-2',
        access_token: 'wopi-signed-token',
        access_token_ttl: 1796880000000,
      },
    });

    await wrapper.setProps({
      node: {
        name: '财务预算总表.xlsx',
        path: '财务预算总表.xlsx',
        kind: 'file',
        doc_id: 'doc-co-2',
        summary: '',
        tags: [],
        doc_type: 'note',
        status: 'indexed',
        size_bytes: 54200,
        updated_at: '2026-12-09T10:00:00Z',
        error_message: '',
      },
    });
    await flushPromises();
    expect(destroySpy).toHaveBeenCalled();
    expect(wrapper.find('.ofc-ext[data-provider="collabora"]').exists()).toBe(true);
    expect(wrapper.find('input[name="access_token"]').attributes('value')).toBe('wopi-signed-token');
    expect(submitSpy).toHaveBeenCalled();

    submitSpy.mockRestore();
    delete window.DocsAPI;
    wrapper.unmount();
  });
});
