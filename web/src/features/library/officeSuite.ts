/**
 * Office 套件高保真解析与无损回写引擎（Word .docx / Excel .xlsx / PowerPoint .pptx）
 * - 读取完整 ZIP 归档（保留原始样式表、主题、关系、媒体图片、页眉页脚、母版）
 * - 解析高保真排版模型（Word A4 分页纸面 + 合并单元格 + 内嵌图片；Excel 数字/日期格式 + 合并单元格 + 列宽 + 公式求值；PPT 16:9 画布定位元素 + 主题色 + 内嵌图片/表格）
 * - 支持在浏览器内直接可视化编辑，使用 CompressionStream + IEEE CRC32 重新打包为标准 OOXML 原文件写回
 */

import { colLabel, esc, type OfficeKind } from './office';

export const OFFICE_MIME: Record<OfficeKind, string> = {
  docx: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document',
  xlsx: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
  pptx: 'application/vnd.openxmlformats-officedocument.presentationml.presentation',
};

const UTF8_ENC = new TextEncoder();
const UTF8_DEC = new TextDecoder('utf-8');

// ==================== CRC32 & ZIP 读写 ====================

const CRC32_TABLE = (() => {
  const table = new Uint32Array(256);
  for (let i = 0; i < 256; i++) {
    let c = i;
    for (let k = 0; k < 8; k++) {
      c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
    }
    table[i] = c >>> 0;
  }
  return table;
})();

export function crc32(bytes: Uint8Array): number {
  let crc = 0xffffffff;
  for (let i = 0; i < bytes.length; i++) {
    crc = CRC32_TABLE[(crc ^ bytes[i]!) & 0xff]! ^ (crc >>> 8);
  }
  return (crc ^ 0xffffffff) >>> 0;
}

async function inflateRawBytes(data: Uint8Array): Promise<Uint8Array> {
  const stream = new Blob([data.slice()]).stream().pipeThrough(new DecompressionStream('deflate-raw'));
  return new Uint8Array(await new Response(stream).arrayBuffer());
}

async function deflateRawBytes(data: Uint8Array): Promise<Uint8Array | null> {
  if (typeof CompressionStream === 'undefined' || data.length < 64) return null;
  try {
    const stream = new Blob([data.slice()]).stream().pipeThrough(new CompressionStream('deflate-raw'));
    const compressed = new Uint8Array(await new Response(stream).arrayBuffer());
    return compressed.length < data.length ? compressed : null;
  } catch {
    return null;
  }
}

/** 解开完整 ZIP 归档为原始字节表（保留媒体图片与全部 XML）。 */
export async function unzipRaw(buf: ArrayBuffer): Promise<Map<string, Uint8Array>> {
  const v = new DataView(buf);
  const bytes = new Uint8Array(buf);
  let eocd = -1;
  for (let i = bytes.length - 22; i >= Math.max(0, bytes.length - 65_557); i--) {
    if (v.getUint32(i, true) === 0x06054b50) {
      eocd = i;
      break;
    }
  }
  if (eocd < 0) throw new Error('Invalid Office ZIP archive');
  const count = v.getUint16(eocd + 10, true);
  let p = v.getUint32(eocd + 16, true);
  const out = new Map<string, Uint8Array>();
  for (let n = 0; n < count && p + 46 <= bytes.length && v.getUint32(p, true) === 0x02014b50; n++) {
    const method = v.getUint16(p + 10, true);
    const csize = v.getUint32(p + 20, true);
    const nameLen = v.getUint16(p + 28, true);
    const extraLen = v.getUint16(p + 30, true);
    const commentLen = v.getUint16(p + 32, true);
    const local = v.getUint32(p + 42, true);
    const name = UTF8_DEC.decode(bytes.subarray(p + 46, p + 46 + nameLen));
    p += 46 + nameLen + extraLen + commentLen;
    if (name.endsWith('/')) continue;
    const start = local + 30 + v.getUint16(local + 26, true) + v.getUint16(local + 28, true);
    const raw = bytes.subarray(start, start + csize);
    if (method === 0) out.set(name, raw.slice());
    else if (method === 8) out.set(name, await inflateRawBytes(raw));
  }
  return out;
}

/** 将条目表重新打包为标准 OOXML ZIP Blob（带 CRC32 与 DOS 时间戳）。 */
export async function zipRaw(
  entries: ReadonlyMap<string, Uint8Array>,
  mimeType = 'application/octet-stream',
): Promise<Blob> {
  const localParts: Uint8Array[] = [];
  const centralParts: Uint8Array[] = [];
  let offset = 0;
  const now = new Date();
  const dosTime = ((now.getHours() & 0x1f) << 11) | ((now.getMinutes() & 0x3f) << 5) | ((now.getSeconds() >> 1) & 0x1f);
  const dosDate =
    (((Math.max(1980, now.getFullYear()) - 1980) & 0x7f) << 9) |
    (((now.getMonth() + 1) & 0x0f) << 5) |
    (now.getDate() & 0x1f);

  for (const [name, raw] of entries) {
    const nameBytes = UTF8_ENC.encode(name);
    const isAlreadyCompressed = /\.(png|jpe?g|gif|webp|mp4|mp3|zip)$/i.test(name);
    const deflated = isAlreadyCompressed ? null : await deflateRawBytes(raw);
    const method = deflated ? 8 : 0;
    const payload = deflated ?? raw;
    const sum = crc32(raw);

    const lh = new DataView(new ArrayBuffer(30));
    lh.setUint32(0, 0x04034b50, true);
    lh.setUint16(4, 20, true); // version needed 2.0
    lh.setUint16(6, 0x0800, true); // UTF-8 filename flag
    lh.setUint16(8, method, true);
    lh.setUint16(10, dosTime, true);
    lh.setUint16(12, dosDate, true);
    lh.setUint32(14, sum, true);
    lh.setUint32(18, payload.length, true);
    lh.setUint32(22, raw.length, true);
    lh.setUint16(26, nameBytes.length, true);
    lh.setUint16(28, 0, true);

    localParts.push(new Uint8Array(lh.buffer), nameBytes, payload);

    const ch = new DataView(new ArrayBuffer(46));
    ch.setUint32(0, 0x02014b50, true);
    ch.setUint16(4, 20, true);
    ch.setUint16(6, 20, true);
    ch.setUint16(8, 0x0800, true);
    ch.setUint16(10, method, true);
    ch.setUint16(12, dosTime, true);
    ch.setUint16(14, dosDate, true);
    ch.setUint32(16, sum, true);
    ch.setUint32(20, payload.length, true);
    ch.setUint32(24, raw.length, true);
    ch.setUint16(28, nameBytes.length, true);
    ch.setUint32(42, offset, true);

    centralParts.push(new Uint8Array(ch.buffer), nameBytes);
    offset += 30 + nameBytes.length + payload.length;
  }

  const cdSize = centralParts.reduce((s, p) => s + p.length, 0);
  const eocd = new DataView(new ArrayBuffer(22));
  eocd.setUint32(0, 0x06054b50, true);
  eocd.setUint16(8, entries.size, true);
  eocd.setUint16(10, entries.size, true);
  eocd.setUint32(12, cdSize, true);
  eocd.setUint32(16, offset, true);

  const chunks: BlobPart[] = [
    ...localParts.map((u) => u.slice()),
    ...centralParts.map((u) => u.slice()),
    new Uint8Array(eocd.buffer),
  ];
  return new Blob(chunks, { type: mimeType });
}

// ==================== XML & 通用辅助 ====================

function readXmlEntry(entries: ReadonlyMap<string, Uint8Array>, path: string): Document | null {
  const bytes = entries.get(path);
  if (!bytes) return null;
  return new DOMParser().parseFromString(UTF8_DEC.decode(bytes), 'application/xml');
}

function kids(el: Element | undefined | null, local: string): Element[] {
  if (!el) return [];
  return Array.from(el.children).filter((c) => c.localName === local);
}

function firstKid(el: Element | undefined | null, local: string): Element | undefined {
  if (!el) return undefined;
  for (const c of Array.from(el.children)) if (c.localName === local) return c;
  return undefined;
}

function all(el: Element | Document | null | undefined, local: string): Element[] {
  if (!el) return [];
  return Array.from(el.getElementsByTagName('*')).filter((c) => c.localName === local);
}

function attr(el: Element | undefined | null, local: string): string {
  if (!el) return '';
  for (const a of Array.from(el.attributes)) {
    if (a.localName === local || a.name === local || a.name.endsWith(`:${local}`)) return a.value;
  }
  return '';
}

function relId(el: Element | undefined | null): string {
  if (!el) return '';
  for (const a of Array.from(el.attributes)) {
    if (a.name.includes(':') && (a.name.endsWith(':id') || a.name.endsWith(':embed'))) return a.value;
  }
  return '';
}

function bytesToBase64(bytes: Uint8Array): string {
  let bin = '';
  const step = 0x8000;
  for (let i = 0; i < bytes.length; i += step) {
    bin += String.fromCharCode(...bytes.subarray(i, i + step));
  }
  return btoa(bin);
}

function mediaMime(path: string): string {
  const ext = path.split('.').pop()?.toLowerCase() ?? '';
  const map: Record<string, string> = {
    png: 'image/png',
    jpg: 'image/jpeg',
    jpeg: 'image/jpeg',
    gif: 'image/gif',
    webp: 'image/webp',
    bmp: 'image/bmp',
    svg: 'image/svg+xml',
  };
  return map[ext] ?? 'image/png';
}

function resolveRelPath(baseDir: string, target: string): string {
  if (target.startsWith('/')) return target.slice(1);
  const parts = [...baseDir.split('/').filter(Boolean), ...target.split('/').filter(Boolean)];
  const stack: string[] = [];
  for (const seg of parts) {
    if (seg === '.') continue;
    if (seg === '..') stack.pop();
    else stack.push(seg);
  }
  return stack.join('/');
}

function cleanHexColor(val: string): string {
  const clean = val.trim().replace(/^#/, '');
  if (!clean || clean.toLowerCase() === 'auto' || clean.toLowerCase() === 'none') return '';
  if (/^[0-9a-fA-F]{8}$/.test(clean)) return `#${clean.slice(2)}`;
  if (/^[0-9a-fA-F]{6}$/.test(clean)) return `#${clean}`;
  return '';
}

const HIGHLIGHT_COLOR_MAP: Record<string, string> = {
  yellow: '#fff3a3',
  green: '#bbf7d0',
  cyan: '#a5f3fc',
  magenta: '#f5d0fe',
  blue: '#bfdbfe',
  red: '#fecaca',
  darkBlue: '#93c5fd',
  darkCyan: '#67e8f9',
  darkGreen: '#86efac',
  darkMagenta: '#e9d5ff',
  darkRed: '#fca5a5',
  darkYellow: '#fde68a',
  lightGray: '#e5e7eb',
  darkGray: '#d1d5db',
};

function cssColorToHex(raw: string): string {
  const s = raw.trim();
  if (!s) return '';
  if (s.startsWith('#')) {
    const h = s.slice(1);
    if (h.length === 3) {
      return `${h[0]}${h[0]}${h[1]}${h[1]}${h[2]}${h[2]}`.toUpperCase();
    }
    if (h.length >= 6) return h.slice(0, 6).toUpperCase();
  }
  const m = /rgba?\(\s*(\d+)\s*,\s*(\d+)\s*,\s*(\d+)/i.exec(s);
  if (m) {
    const toHex = (n: string) =>
      Math.min(255, Math.max(0, Number(n)))
        .toString(16)
        .padStart(2, '0');
    return `${toHex(m[1]!)}${toHex(m[2]!)}${toHex(m[3]!)}`.toUpperCase();
  }
  return '';
}

// ==================== 1. Word (.docx) ====================

export type DocxHeading = {
  id: string;
  level: number;
  text: string;
  page: number;
};

export type DocxPageSetup = {
  widthPx: number;
  minHeightPx: number;
  padTopPx: number;
  padRightPx: number;
  padBottomPx: number;
  padLeftPx: number;
};

export type DocxDocument = {
  entries: Map<string, Uint8Array>;
  pages: string[];
  headings: DocxHeading[];
  pageSetup: DocxPageSetup;
  sectPrXml: string;
};

type WordStyleDef = {
  name: string;
  basedOn: string;
  headingLevel: number;
  align?: string;
  fontSizePt?: number;
  fontFamily?: string;
  color?: string;
  bold?: boolean;
  italic?: boolean;
  spaceBeforePx?: number;
  spaceAfterPx?: number;
};

function twipsToPx(twips: string | number, fallback: number): number {
  const n = Number(twips);
  if (!Number.isFinite(n) || n <= 0) return fallback;
  return Math.round((n / 1440) * 96);
}

function emuToPx(emu: string | number, fallback = 0): number {
  const n = Number(emu);
  if (!Number.isFinite(n) || n <= 0) return fallback;
  return Math.round(n / 9525);
}

function parseWordStyles(doc: Document | null): Map<string, WordStyleDef> {
  const map = new Map<string, WordStyleDef>();
  if (!doc) return map;
  for (const st of all(doc, 'style')) {
    const id = attr(st, 'styleId');
    if (!id) continue;
    const name = attr(firstKid(st, 'name'), 'val');
    const basedOn = attr(firstKid(st, 'basedOn'), 'val');
    const pPr = firstKid(st, 'pPr');
    const rPr = firstKid(st, 'rPr');
    const outlineLvl = attr(firstKid(pPr, 'outlineLvl'), 'val');
    let headingLevel = 0;
    const lowerName = `${id} ${name}`.toLowerCase();
    const hm = /(?:heading|标题)\s*([1-6])/i.exec(lowerName); // i18n-exempt: OOXML Word built-in style ID
    if (hm?.[1]) headingLevel = Number(hm[1]);
    else if (/\btitle\b/.test(lowerName) && !/subtitle/.test(lowerName)) headingLevel = 1;
    else if (outlineLvl !== '' && Number(outlineLvl) >= 0 && Number(outlineLvl) <= 5) {
      headingLevel = Number(outlineLvl) + 1;
    }
    const jc = attr(firstKid(pPr, 'jc'), 'val');
    const spacing = firstKid(pPr, 'spacing');
    const szVal = Number(attr(firstKid(rPr, 'sz'), 'val'));
    const rFonts = firstKid(rPr, 'rFonts');
    const fontFamily = attr(rFonts, 'eastAsia') || attr(rFonts, 'ascii') || attr(rFonts, 'hAnsi');
    const color = cleanHexColor(attr(firstKid(rPr, 'color'), 'val'));
    const bEl = firstKid(rPr, 'b');
    const iEl = firstKid(rPr, 'i');
    map.set(id.toLowerCase(), {
      name,
      basedOn: basedOn.toLowerCase(),
      headingLevel,
      align: jc === 'both' ? 'justify' : jc || undefined,
      fontSizePt: szVal > 0 ? szVal / 2 : undefined,
      fontFamily: fontFamily || undefined,
      color: color || undefined,
      bold: bEl ? attr(bEl, 'val') !== '0' && attr(bEl, 'val') !== 'false' : undefined,
      italic: iEl ? attr(iEl, 'val') !== '0' && attr(iEl, 'val') !== 'false' : undefined,
      spaceBeforePx: spacing && attr(spacing, 'before') ? twipsToPx(attr(spacing, 'before'), 0) : undefined,
      spaceAfterPx: spacing && attr(spacing, 'after') ? twipsToPx(attr(spacing, 'after'), 0) : undefined,
    });
  }
  return map;
}

function resolveWordStyle(styles: Map<string, WordStyleDef>, styleId: string): WordStyleDef | undefined {
  if (!styleId) return undefined;
  const visited = new Set<string>();
  const chain: WordStyleDef[] = [];
  let cur = styles.get(styleId.toLowerCase());
  while (cur && !visited.has(cur.name + cur.basedOn)) {
    visited.add(cur.name + cur.basedOn);
    chain.unshift(cur);
    cur = cur.basedOn ? styles.get(cur.basedOn) : undefined;
  }
  if (!chain.length) return undefined;
  return chain.reduce<WordStyleDef>(
    (acc, item) => ({
      name: item.name || acc.name,
      basedOn: item.basedOn,
      headingLevel: item.headingLevel || acc.headingLevel,
      align: item.align ?? acc.align,
      fontSizePt: item.fontSizePt ?? acc.fontSizePt,
      fontFamily: item.fontFamily ?? acc.fontFamily,
      color: item.color ?? acc.color,
      bold: item.bold ?? acc.bold,
      italic: item.italic ?? acc.italic,
      spaceBeforePx: item.spaceBeforePx ?? acc.spaceBeforePx,
      spaceAfterPx: item.spaceAfterPx ?? acc.spaceAfterPx,
    }),
    chain[0]!,
  );
}

function parseWordNumbering(doc: Document | null): Map<string, 'bullet' | 'decimal'> {
  const abstractFmt = new Map<string, 'bullet' | 'decimal'>();
  const out = new Map<string, 'bullet' | 'decimal'>();
  if (!doc) return out;
  for (const abs of all(doc, 'abstractNum')) {
    const absId = attr(abs, 'abstractNumId');
    for (const lvl of kids(abs, 'lvl')) {
      const ilvl = attr(lvl, 'ilvl') || '0';
      const fmt = attr(firstKid(lvl, 'numFmt'), 'val');
      abstractFmt.set(`${absId}:${ilvl}`, fmt === 'bullet' ? 'bullet' : 'decimal');
    }
  }
  for (const num of all(doc, 'num')) {
    const numId = attr(num, 'numId');
    const absId = attr(firstKid(num, 'abstractNumId'), 'val');
    for (let lv = 0; lv < 9; lv++) {
      const fmt = abstractFmt.get(`${absId}:${lv}`);
      if (fmt) out.set(`${numId}:${lv}`, fmt);
    }
  }
  return out;
}

export async function parseDocxArchive(buf: ArrayBuffer): Promise<DocxDocument> {
  const entries = await unzipRaw(buf);
  const doc = readXmlEntry(entries, 'word/document.xml');
  const stylesDoc = readXmlEntry(entries, 'word/styles.xml');
  const numDoc = readXmlEntry(entries, 'word/numbering.xml');
  const relsDoc = readXmlEntry(entries, 'word/_rels/document.xml.rels');

  const styles = parseWordStyles(stylesDoc);
  const numMap = parseWordNumbering(numDoc);

  const relTargets = new Map<string, { target: string; external: boolean; dataUrl?: string }>();
  for (const r of relsDoc ? all(relsDoc, 'Relationship') : []) {
    const id = attr(r, 'Id');
    const target = attr(r, 'Target');
    const external = attr(r, 'TargetMode').toLowerCase() === 'external';
    let dataUrl: string | undefined;
    if (!external && target) {
      const mediaPath = resolveRelPath('word', target);
      const rawImg = entries.get(mediaPath);
      if (rawImg && /\.(png|jpe?g|gif|webp|bmp|svg)$/i.test(mediaPath)) {
        dataUrl = `data:${mediaMime(mediaPath)};base64,${bytesToBase64(rawImg)}`;
      }
    }
    if (id) relTargets.set(id, { target, external, dataUrl });
  }

  const body = doc ? all(doc, 'body')[0] : undefined;
  const sectPr = firstKid(body, 'sectPr') ?? (doc ? all(doc, 'sectPr').pop() : undefined);
  const sectPrXml = sectPr ? new XMLSerializer().serializeToString(sectPr) : '';

  const pgSz = firstKid(sectPr, 'pgSz');
  const pgMar = firstKid(sectPr, 'pgMar');
  const pageSetup: DocxPageSetup = {
    widthPx: Math.min(1120, Math.max(580, twipsToPx(attr(pgSz, 'w'), 794))),
    minHeightPx: Math.min(1580, Math.max(760, twipsToPx(attr(pgSz, 'h'), 1123))),
    padTopPx: Math.min(140, Math.max(36, twipsToPx(attr(pgMar, 'top'), 72))),
    padRightPx: Math.min(140, Math.max(36, twipsToPx(attr(pgMar, 'right'), 76))),
    padBottomPx: Math.min(140, Math.max(36, twipsToPx(attr(pgMar, 'bottom'), 72))),
    padLeftPx: Math.min(140, Math.max(36, twipsToPx(attr(pgMar, 'left'), 76))),
  };

  if (!body) {
    return { entries, pages: ['<p><br></p>'], headings: [], pageSetup, sectPrXml };
  }

  const headings: DocxHeading[] = [];
  const pages: string[] = [];
  let currentBlocks: string[] = [];
  let currentHeight = 0;
  const usablePageHeight = Math.max(520, pageSetup.minHeightPx - pageSetup.padTopPx - pageSetup.padBottomPx);
  const listCounters = new Map<string, number>();
  let headingSeq = 0;

  const flushPage = () => {
    if (currentBlocks.length) {
      pages.push(currentBlocks.join(''));
      currentBlocks = [];
      currentHeight = 0;
    }
  };

  const pushBlock = (html: string, estHeight: number) => {
    if (currentHeight > 0 && currentHeight + estHeight > usablePageHeight && currentBlocks.length >= 2) {
      flushPage();
    }
    currentBlocks.push(html);
    currentHeight += estHeight;
  };

  const renderDrawing = (drawingEl: Element): string => {
    const blip = all(drawingEl, 'blip')[0] ?? all(drawingEl, 'imagedata')[0];
    const rid = relId(blip);
    const rel = rid ? relTargets.get(rid) : undefined;
    if (!rel?.dataUrl) return '';
    const extent = all(drawingEl, 'extent')[0];
    const cx = attr(extent, 'cx');
    const cy = attr(extent, 'cy');
    const maxW = pageSetup.widthPx - pageSetup.padLeftPx - pageSetup.padRightPx;
    let wPx = emuToPx(cx, 0);
    let hPx = emuToPx(cy, 0);
    if (wPx > maxW && wPx > 0) {
      const ratio = maxW / wPx;
      wPx = Math.round(maxW);
      hPx = Math.round(hPx * ratio);
    }
    const styleParts: string[] = ['max-width:100%'];
    if (wPx > 0) styleParts.push(`width:${wPx}px`);
    if (hPx > 0) styleParts.push(`height:${hPx}px`);
    return `<img class="ofc-docx-img" src="${rel.dataUrl}" alt="" data-rid="${esc(rid)}" data-cx="${esc(cx)}" data-cy="${esc(cy)}" style="${styleParts.join(';')}" />`;
  };

  const renderRun = (r: Element): { html: string; pageBreak: boolean } => {
    const pr = firstKid(r, 'rPr');
    let chunk = '';
    let pageBreak = false;
    for (const c of Array.from(r.children)) {
      if (c.localName === 't') chunk += esc(c.textContent ?? '');
      else if (c.localName === 'tab') chunk += '&emsp;';
      else if (c.localName === 'br') {
        if (attr(c, 'type') === 'page') pageBreak = true;
        else chunk += '<br>';
      } else if (c.localName === 'lastRenderedPageBreak') {
        // Explicit Word layout page boundary marker when accompanied by content
      } else if (c.localName === 'drawing' || c.localName === 'pict') {
        chunk += renderDrawing(c);
      }
    }
    if (!chunk) return { html: '', pageBreak };

    const on = (k: string) => {
      const e = firstKid(pr, k);
      return !!e && attr(e, 'val') !== '0' && attr(e, 'val') !== 'false' && attr(e, 'val') !== 'none';
    };
    if (on('b')) chunk = `<strong>${chunk}</strong>`;
    if (on('i')) chunk = `<em>${chunk}</em>`;
    if (on('u')) chunk = `<u>${chunk}</u>`;
    if (on('strike') || on('dstrike')) chunk = `<s>${chunk}</s>`;
    const vert = attr(firstKid(pr, 'vertAlign'), 'val');
    if (vert === 'superscript') chunk = `<sup>${chunk}</sup>`;
    else if (vert === 'subscript') chunk = `<sub>${chunk}</sub>`;

    const spanStyles: string[] = [];
    const color = cleanHexColor(attr(firstKid(pr, 'color'), 'val'));
    if (color) spanStyles.push(`color:${color}`);
    const hlKey = attr(firstKid(pr, 'highlight'), 'val');
    const shdFill = cleanHexColor(attr(firstKid(pr, 'shd'), 'fill'));
    if (hlKey && HIGHLIGHT_COLOR_MAP[hlKey]) spanStyles.push(`background-color:${HIGHLIGHT_COLOR_MAP[hlKey]}`);
    else if (shdFill) spanStyles.push(`background-color:${shdFill}`);
    const sz = Number(attr(firstKid(pr, 'sz'), 'val'));
    if (sz > 0) spanStyles.push(`font-size:${sz / 2}pt`);
    const rf = firstKid(pr, 'rFonts');
    const ff = attr(rf, 'eastAsia') || attr(rf, 'ascii') || attr(rf, 'hAnsi');
    if (ff) spanStyles.push(`font-family:'${esc(ff)}',sans-serif`);

    if (spanStyles.length) {
      chunk = `<span style="${spanStyles.join(';')}">${chunk}</span>`;
    }
    return { html: chunk, pageBreak };
  };

  const renderPara = (
    p: Element,
    insideTable = false,
  ): { html: string; estHeight: number; pageBreakBefore: boolean; pageBreakAfter: boolean } => {
    const pr = firstKid(p, 'pPr');
    const rawStyleId = attr(firstKid(pr, 'pStyle'), 'val');
    const stDef = resolveWordStyle(styles, rawStyleId);
    const pageBreakBefore = !!firstKid(pr, 'pageBreakBefore');
    const sectBreak = !!firstKid(pr, 'sectPr');

    let inner = '';
    let runPageBreak = false;
    for (const c of Array.from(p.children)) {
      if (c.localName === 'r') {
        const rr = renderRun(c);
        if (rr.pageBreak) runPageBreak = true;
        inner += rr.html;
      } else if (c.localName === 'hyperlink') {
        const rid = relId(c);
        const rel = rid ? relTargets.get(rid) : undefined;
        const linkText = kids(c, 'r')
          .map((r) => renderRun(r).html)
          .join('');
        if (rel?.external && /^https?:\/\//i.test(rel.target)) {
          inner += `<a href="${esc(rel.target)}" target="_blank" rel="noopener noreferrer">${linkText}</a>`;
        } else {
          inner += linkText;
        }
      }
    }

    const level =
      stDef?.headingLevel ||
      (/^(?:heading|标题)\s*([1-6])$/i.exec(rawStyleId)?.[1] ? Number(/([1-6])/.exec(rawStyleId)![1]) : 0); // i18n-exempt: Word style identifier
    const pStyles: string[] = [];
    const jc = attr(firstKid(pr, 'jc'), 'val');
    const align = jc === 'both' ? 'justify' : jc || stDef?.align || '';
    if (align && ['left', 'center', 'right', 'justify'].includes(align)) pStyles.push(`text-align:${align}`);

    const ind = firstKid(pr, 'ind');
    if (ind) {
      const leftPx = twipsToPx(attr(ind, 'left'), 0);
      const firstLinePx = twipsToPx(attr(ind, 'firstLine'), 0);
      if (leftPx > 0) pStyles.push(`padding-left:${leftPx}px`);
      if (firstLinePx > 0) pStyles.push(`text-indent:${firstLinePx}px`);
    }

    const spacing = firstKid(pr, 'spacing');
    const beforePx = spacing && attr(spacing, 'before') ? twipsToPx(attr(spacing, 'before'), 0) : stDef?.spaceBeforePx;
    const afterPx = spacing && attr(spacing, 'after') ? twipsToPx(attr(spacing, 'after'), 0) : stDef?.spaceAfterPx;
    if (beforePx !== undefined && beforePx > 0 && !insideTable) pStyles.push(`margin-top:${beforePx}px`);
    if (afterPx !== undefined && afterPx >= 0 && !insideTable) pStyles.push(`margin-bottom:${afterPx}px`);

    const pShd = cleanHexColor(attr(firstKid(pr, 'shd'), 'fill'));
    if (pShd) {
      pStyles.push(`background-color:${pShd}`);
      pStyles.push('padding:4px 8px');
    }
    if (stDef?.fontSizePt && !level) pStyles.push(`font-size:${stDef.fontSizePt}pt`);
    if (stDef?.color) pStyles.push(`color:${stDef.color}`);

    const numPr = firstKid(pr, 'numPr');
    let listPrefix = '';
    let isList = false;
    if (numPr) {
      isList = true;
      const numId = attr(firstKid(numPr, 'numId'), 'val') || '1';
      const ilvl = Number(attr(firstKid(numPr, 'ilvl'), 'val') || '0');
      const key = `${numId}:${ilvl}`;
      const fmt = numMap.get(key) ?? 'bullet';
      if (fmt === 'decimal') {
        const nextN = (listCounters.get(key) ?? 0) + 1;
        listCounters.set(key, nextN);
        listPrefix = `<span class="ofc-list-marker" data-list="decimal">${nextN}. </span>`;
      } else {
        listPrefix = '<span class="ofc-list-marker" data-list="bullet">• </span>';
      }
      if (!ind) pStyles.push(`padding-left:${(ilvl + 1) * 20}px`);
    }

    const styleAttr = pStyles.length ? ` style="${pStyles.join(';')}"` : '';
    const plainLen = (p.textContent ?? '').length;
    const hasImg = inner.includes('ofc-docx-img');
    const estLines = Math.max(1, Math.ceil(plainLen / 38));
    const estHeight =
      (hasImg ? 220 : 0) + estLines * (level === 1 ? 38 : level === 2 ? 32 : 25) + (insideTable ? 4 : 10);

    if (level >= 1 && level <= 6 && !insideTable) {
      const hid = `ofc-h-${++headingSeq}`;
      const plain = (p.textContent ?? '').trim();
      if (plain) {
        headings.push({
          id: hid,
          level,
          text: plain,
          page: pages.length + 1,
        });
      }
      return {
        html: `<h${level} id="${hid}"${styleAttr}>${inner || '<br>'}</h${level}>`,
        estHeight,
        pageBreakBefore,
        pageBreakAfter: runPageBreak || sectBreak,
      };
    }

    const cls = isList ? ' class="ofc-li"' : '';
    return {
      html: `<p${cls}${styleAttr}>${listPrefix}${inner || '<br>'}</p>`,
      estHeight,
      pageBreakBefore,
      pageBreakAfter: runPageBreak || sectBreak,
    };
  };

  const renderTable = (t: Element): { html: string; estHeight: number } => {
    const tblGrid = firstKid(t, 'tblGrid');
    const colTwips = kids(tblGrid, 'gridCol').map((c) => Number(attr(c, 'w')) || 0);
    const totalTwips = colTwips.reduce((a, b) => a + b, 0);
    const colGroup =
      totalTwips > 0
        ? `<colgroup>${colTwips.map((w) => `<col style="width:${((w / totalTwips) * 100).toFixed(2)}%" />`).join('')}</colgroup>`
        : '';

    const rawRows = kids(t, 'tr');
    type CellSlot = {
      tc: Element;
      colSpan: number;
      rowSpan: number;
      skip: boolean;
    };
    const matrix: CellSlot[][] = [];
    // Track active vertical merge starters by column index
    const activeVMerge = new Map<number, CellSlot>();

    for (const tr of rawRows) {
      const rowSlots: CellSlot[] = [];
      let colCursor = 0;
      for (const tc of kids(tr, 'tc')) {
        const tcPr = firstKid(tc, 'tcPr');
        const spanVal = Number(attr(firstKid(tcPr, 'gridSpan'), 'val') || '1');
        const colSpan = Math.max(1, spanVal);
        const vMergeEl = firstKid(tcPr, 'vMerge');
        const vMergeVal = vMergeEl ? attr(vMergeEl, 'val') || 'continue' : '';

        if (vMergeVal === 'continue' && activeVMerge.has(colCursor)) {
          const starter = activeVMerge.get(colCursor)!;
          starter.rowSpan += 1;
          rowSlots.push({ tc, colSpan, rowSpan: 1, skip: true });
        } else {
          const slot: CellSlot = { tc, colSpan, rowSpan: 1, skip: false };
          rowSlots.push(slot);
          if (vMergeVal === 'restart') {
            activeVMerge.set(colCursor, slot);
          } else {
            for (let k = 0; k < colSpan; k++) activeVMerge.delete(colCursor + k);
          }
        }
        colCursor += colSpan;
      }
      matrix.push(rowSlots);
    }

    let estHeight = 24;
    const rowsHtml = matrix
      .map((slots) => {
        let rowEst = 30;
        const cellsHtml = slots
          .filter((s) => !s.skip)
          .map((s) => {
            const tcPr = firstKid(s.tc, 'tcPr');
            const cellStyles: string[] = [];
            const fill = cleanHexColor(attr(firstKid(tcPr, 'shd'), 'fill'));
            if (fill) {
              cellStyles.push(`background-color:${fill}`);
              // Word auto ink rule: flip default text ink to white on dark cell fills
              const r = parseInt(fill.slice(1, 3), 16) / 255;
              const g = parseInt(fill.slice(3, 5), 16) / 255;
              const b = parseInt(fill.slice(5, 7), 16) / 255;
              const lum = 0.2126 * r + 0.7152 * g + 0.0722 * b;
              if (lum < 0.36) cellStyles.push('color:#ffffff');
            }
            const vAlign = attr(firstKid(tcPr, 'vAlign'), 'val');
            if (vAlign === 'center' || vAlign === 'bottom')
              cellStyles.push(`vertical-align:${vAlign === 'center' ? 'middle' : 'bottom'}`);
            const tcW = firstKid(tcPr, 'tcW');
            if (!totalTwips && tcW && attr(tcW, 'type') === 'pct') {
              const pct = Number(attr(tcW, 'w')) / 50;
              if (pct > 0 && pct <= 100) cellStyles.push(`width:${pct.toFixed(1)}%`);
            }
            const paras = kids(s.tc, 'p').map((p) => renderPara(p, true));
            const innerEst = paras.reduce((acc, x) => acc + x.estHeight, 0);
            rowEst = Math.max(rowEst, innerEst + 10);
            const attrs: string[] = [];
            if (s.colSpan > 1) attrs.push(`colspan="${s.colSpan}"`);
            if (s.rowSpan > 1) attrs.push(`rowspan="${s.rowSpan}"`);
            if (cellStyles.length) attrs.push(`style="${cellStyles.join(';')}"`);
            return `<td${attrs.length ? ' ' + attrs.join(' ') : ''}>${paras.map((x) => x.html).join('') || '<p><br></p>'}</td>`;
          })
          .join('');
        estHeight += rowEst;
        return `<tr>${cellsHtml}</tr>`;
      })
      .join('');

    return {
      html: `<table class="ofc-docx-tbl">${colGroup}<tbody>${rowsHtml}</tbody></table>`,
      estHeight,
    };
  };

  for (const child of Array.from(body.children)) {
    if (child.localName === 'p') {
      const res = renderPara(child, false);
      if (res.pageBreakBefore) flushPage();
      pushBlock(res.html, res.estHeight);
      if (res.pageBreakAfter) flushPage();
    } else if (child.localName === 'tbl') {
      const res = renderTable(child);
      pushBlock(res.html, res.estHeight);
    }
  }
  flushPage();
  if (!pages.length) pages.push('<p><br></p>');

  return { entries, pages, headings, pageSetup, sectPrXml };
}

type RunFormatState = {
  bold?: boolean;
  italic?: boolean;
  underline?: boolean;
  strike?: boolean;
  sup?: boolean;
  sub?: boolean;
  colorHex?: string;
  bgHex?: string;
  fontSizeHalfPt?: number;
  fontFamily?: string;
  href?: string;
};

function escapeXml(s: string): string {
  return s.replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&apos;' })[c]!);
}

function buildRunXml(text: string, fmt: RunFormatState): string {
  if (!text) return '';
  const rPr: string[] = [];
  if (fmt.fontFamily) {
    const clean = escapeXml(fmt.fontFamily.replace(/['"]/g, '').split(',')[0]!.trim());
    if (clean) rPr.push(`<w:rFonts w:ascii="${clean}" w:hAnsi="${clean}" w:eastAsia="${clean}"/>`);
  }
  if (fmt.bold) rPr.push('<w:b/>');
  if (fmt.italic) rPr.push('<w:i/>');
  if (fmt.underline) rPr.push('<w:u w:val="single"/>');
  if (fmt.strike) rPr.push('<w:strike/>');
  if (fmt.sup) rPr.push('<w:vertAlign w:val="superscript"/>');
  else if (fmt.sub) rPr.push('<w:vertAlign w:val="subscript"/>');
  if (fmt.colorHex) rPr.push(`<w:color w:val="${fmt.colorHex}"/>`);
  if (fmt.bgHex) rPr.push(`<w:shd w:val="clear" w:color="auto" w:fill="${fmt.bgHex}"/>`);
  if (fmt.fontSizeHalfPt && fmt.fontSizeHalfPt > 0) {
    rPr.push(`<w:sz w:val="${fmt.fontSizeHalfPt}"/><w:szCs w:val="${fmt.fontSizeHalfPt}"/>`);
  }
  const rPrXml = rPr.length ? `<w:rPr>${rPr.join('')}</w:rPr>` : '';
  return `<w:r>${rPrXml}<w:t xml:space="preserve">${escapeXml(text)}</w:t></w:r>`;
}

function buildImageRunXml(img: HTMLElement): string {
  const rid = img.getAttribute('data-rid') || '';
  if (!rid) return '';
  const cxAttr = Number(img.getAttribute('data-cx'));
  const cyAttr = Number(img.getAttribute('data-cy'));
  const wPx = img.clientWidth || parseInt(img.style.width || '320', 10) || 320;
  const hPx = img.clientHeight || parseInt(img.style.height || '200', 10) || 200;
  const cx = cxAttr > 0 ? cxAttr : Math.round(wPx * 9525);
  const cy = cyAttr > 0 ? cyAttr : Math.round(hPx * 9525);
  return `<w:r><w:drawing><wp:inline distT="0" distB="0" distL="0" distR="0"><wp:extent cx="${cx}" cy="${cy}"/><wp:docPr id="1" name="Picture"/><a:graphic xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/picture"><pic:pic xmlns:pic="http://schemas.openxmlformats.org/drawingml/2006/picture"><pic:nvPicPr><pic:cNvPr id="0" name="Image"/><pic:cNvPicPr/></pic:nvPicPr><pic:blipFill><a:blip r:embed="${escapeXml(rid)}"/><a:stretch><a:fillRect/></a:stretch></pic:blipFill><pic:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="${cx}" cy="${cy}"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></pic:spPr></pic:pic></a:graphicData></a:graphic></wp:inline></w:drawing></w:r>`;
}

function collectRunsFromNode(node: Node, fmt: RunFormatState, out: string[]) {
  if (node.nodeType === Node.TEXT_NODE) {
    const txt = (node.nodeValue ?? '').replace(/\u00a0/g, ' ');
    if (txt) out.push(buildRunXml(txt, fmt));
    return;
  }
  if (node.nodeType !== Node.ELEMENT_NODE) return;
  const el = node as HTMLElement;
  const tag = el.tagName.toLowerCase();
  if (el.classList.contains('ofc-list-marker')) return;
  if (tag === 'br') {
    out.push('<w:r><w:br/></w:r>');
    return;
  }
  if (tag === 'img') {
    const xml = buildImageRunXml(el);
    if (xml) out.push(xml);
    return;
  }
  const next: RunFormatState = { ...fmt };
  if (tag === 'b' || tag === 'strong') next.bold = true;
  if (tag === 'i' || tag === 'em') next.italic = true;
  if (tag === 'u') next.underline = true;
  if (tag === 's' || tag === 'strike' || tag === 'del') next.strike = true;
  if (tag === 'sup') next.sup = true;
  if (tag === 'sub') next.sub = true;
  if (el.style) {
    if (el.style.fontWeight === 'bold' || Number(el.style.fontWeight) >= 600) next.bold = true;
    if (el.style.fontStyle === 'italic') next.italic = true;
    if (el.style.textDecoration.includes('underline')) next.underline = true;
    if (el.style.textDecoration.includes('line-through')) next.strike = true;
    const cHex = cssColorToHex(el.style.color);
    if (cHex) next.colorHex = cHex;
    const bgHex = cssColorToHex(el.style.backgroundColor);
    if (bgHex) next.bgHex = bgHex;
    if (el.style.fontSize) {
      const mPt = /([\d.]+)\s*pt/i.exec(el.style.fontSize);
      const mPx = /([\d.]+)\s*px/i.exec(el.style.fontSize);
      const pt = mPt ? Number(mPt[1]) : mPx ? Number(mPx[1]) * 0.75 : 0;
      if (pt > 0) next.fontSizeHalfPt = Math.round(pt * 2);
    }
    if (el.style.fontFamily) next.fontFamily = el.style.fontFamily;
  }
  for (const child of Array.from(el.childNodes)) {
    collectRunsFromNode(child, next, out);
  }
}

function serializeParaElement(el: HTMLElement, forcedList?: 'bullet' | 'decimal', pageBreakBefore = false): string {
  const tag = el.tagName.toLowerCase();
  const pPr: string[] = [];
  if (pageBreakBefore) pPr.push('<w:pageBreakBefore/>');

  const hm = /^h([1-6])$/.exec(tag);
  let baseFmt: RunFormatState = {};
  if (hm?.[1]) {
    const lv = Number(hm[1]);
    pPr.push(`<w:pStyle w:val="Heading${lv}"/>`);
    const ptMap: Record<number, number> = { 1: 20, 2: 16, 3: 14, 4: 12.5, 5: 11.5, 6: 11 };
    baseFmt = { bold: true, fontSizeHalfPt: Math.round((ptMap[lv] ?? 12) * 2) };
  }

  const marker = el.querySelector<HTMLElement>(':scope > .ofc-list-marker');
  const listKind = forcedList || (marker?.dataset.list === 'decimal' ? 'decimal' : marker ? 'bullet' : undefined);
  if (listKind) {
    pPr.push(`<w:numPr><w:ilvl w:val="0"/><w:numId w:val="${listKind === 'decimal' ? '2' : '1'}"/></w:numPr>`);
  }

  const ta = el.style?.textAlign;
  if (ta === 'center' || ta === 'right' || ta === 'justify') {
    pPr.push(`<w:jc w:val="${ta === 'justify' ? 'both' : ta}"/>`);
  }
  const bg = cssColorToHex(el.style?.backgroundColor || '');
  if (bg) pPr.push(`<w:shd w:val="clear" w:color="auto" w:fill="${bg}"/>`);

  const runs: string[] = [];
  for (const child of Array.from(el.childNodes)) {
    collectRunsFromNode(child, baseFmt, runs);
  }
  const pPrXml = pPr.length ? `<w:pPr>${pPr.join('')}</w:pPr>` : '';
  return `<w:p>${pPrXml}${runs.join('')}</w:p>`;
}

function serializeTableElement(tbl: HTMLTableElement): string {
  const rows = Array.from(tbl.rows);
  if (!rows.length) return '';

  // Reconstruct 2D occupancy grid to emit accurate w:gridSpan and w:vMerge continuation cells
  type GridCell =
    | { kind: 'real'; td: HTMLTableCellElement; colSpan: number; rowSpan: number }
    | { kind: 'vmerge-cont'; colSpan: number }
    | { kind: 'covered' };

  const grid: GridCell[][] = rows.map(() => []);
  for (let r = 0; r < rows.length; r++) {
    const tr = rows[r]!;
    let cCursor = 0;
    for (const td of Array.from(tr.cells)) {
      while (grid[r]![cCursor]) cCursor++;
      const cs = Math.max(1, td.colSpan || 1);
      const rs = Math.max(1, td.rowSpan || 1);
      grid[r]![cCursor] = { kind: 'real', td, colSpan: cs, rowSpan: rs };
      for (let dc = 1; dc < cs; dc++) {
        grid[r]![cCursor + dc] = { kind: 'covered' };
      }
      for (let dr = 1; dr < rs; dr++) {
        if (!grid[r + dr]) grid[r + dr] = [];
        grid[r + dr]![cCursor] = { kind: 'vmerge-cont', colSpan: cs };
        for (let dc = 1; dc < cs; dc++) {
          grid[r + dr]![cCursor + dc] = { kind: 'covered' };
        }
      }
      cCursor += cs;
    }
  }

  const maxCols = Math.max(1, ...grid.map((r) => r.length));
  const colWidthTwips = Math.floor(9000 / maxCols);
  const tblGridXml = `<w:tblGrid>${Array.from({ length: maxCols }, () => `<w:gridCol w:w="${colWidthTwips}"/>`).join('')}</w:tblGrid>`;
  const tblPrXml = `<w:tblPr><w:tblW w:w="5000" w:type="pct"/><w:tblBorders><w:top w:val="single" w:sz="4" w:space="0" w:color="CBD5E1"/><w:left w:val="single" w:sz="4" w:space="0" w:color="CBD5E1"/><w:bottom w:val="single" w:sz="4" w:space="0" w:color="CBD5E1"/><w:right w:val="single" w:sz="4" w:space="0" w:color="CBD5E1"/><w:insideH w:val="single" w:sz="4" w:space="0" w:color="CBD5E1"/><w:insideV w:val="single" w:sz="4" w:space="0" w:color="CBD5E1"/></w:tblBorders></w:tblPr>`;

  const trXmlList = grid.map((row) => {
    const tcList: string[] = [];
    for (let c = 0; c < maxCols; c++) {
      const slot = row[c];
      if (!slot) {
        tcList.push('<w:tc><w:p/></w:tc>');
      } else if (slot.kind === 'covered') {
        continue;
      } else if (slot.kind === 'vmerge-cont') {
        const spanXml = slot.colSpan > 1 ? `<w:gridSpan w:val="${slot.colSpan}"/>` : '';
        tcList.push(`<w:tc><w:tcPr>${spanXml}<w:vMerge/></w:tcPr><w:p/></w:tc>`);
      } else {
        const tcPr: string[] = [];
        if (slot.colSpan > 1) tcPr.push(`<w:gridSpan w:val="${slot.colSpan}"/>`);
        if (slot.rowSpan > 1) tcPr.push('<w:vMerge w:val="restart"/>');
        const fill = cssColorToHex(slot.td.style?.backgroundColor || '');
        if (fill) tcPr.push(`<w:shd w:val="clear" w:color="auto" w:fill="${fill}"/>`);
        const blockParas = Array.from(slot.td.children).filter((ch) =>
          ['P', 'DIV', 'H1', 'H2', 'H3', 'H4', 'H5', 'H6'].includes(ch.tagName),
        ) as HTMLElement[];
        const innerParas = blockParas.length
          ? blockParas.map((p) => serializeParaElement(p)).join('')
          : serializeParaElement(slot.td);
        tcList.push(`<w:tc>${tcPr.length ? `<w:tcPr>${tcPr.join('')}</w:tcPr>` : ''}${innerParas || '<w:p/>'}</w:tc>`);
      }
    }
    return `<w:tr>${tcList.join('')}</w:tr>`;
  });

  return `<w:tbl>${tblPrXml}${tblGridXml}${trXmlList.join('')}</w:tbl>`;
}

/** 将编辑后的多页纸面 DOM 序列化回标准 .docx Blob（保留原归档媒体、样式、页眉页脚与页面尺寸）。 */
export async function serializeDocxArchive(doc: DocxDocument, pagesContainer: HTMLElement): Promise<Blob> {
  const pageEls = Array.from(pagesContainer.querySelectorAll<HTMLElement>('.ofc-paper__content'));
  const sources = pageEls.length ? pageEls : [pagesContainer];
  const bodyParts: string[] = [];

  sources.forEach((pageEl, pageIdx) => {
    let firstBlockOnNewPage = pageIdx > 0;
    const emitElement = (node: Node) => {
      if (node.nodeType === Node.TEXT_NODE) {
        const t = (node.nodeValue ?? '').trim();
        if (t) {
          const pPr = firstBlockOnNewPage ? '<w:pPr><w:pageBreakBefore/></w:pPr>' : '';
          firstBlockOnNewPage = false;
          bodyParts.push(`<w:p>${pPr}${buildRunXml(t, {})}</w:p>`);
        }
        return;
      }
      if (node.nodeType !== Node.ELEMENT_NODE) return;
      const el = node as HTMLElement;
      const tag = el.tagName.toLowerCase();
      if (tag === 'table') {
        if (firstBlockOnNewPage) {
          bodyParts.push('<w:p><w:r><w:br w:type="page"/></w:r></w:p>');
          firstBlockOnNewPage = false;
        }
        bodyParts.push(serializeTableElement(el as HTMLTableElement));
      } else if (tag === 'ul' || tag === 'ol') {
        const kind = tag === 'ol' ? 'decimal' : 'bullet';
        for (const li of Array.from(el.children)) {
          bodyParts.push(serializeParaElement(li as HTMLElement, kind, firstBlockOnNewPage));
          firstBlockOnNewPage = false;
        }
      } else if (tag === 'hr' && el.classList.contains('ofc-page-break')) {
        bodyParts.push('<w:p><w:r><w:br w:type="page"/></w:r></w:p>');
      } else {
        bodyParts.push(serializeParaElement(el, undefined, firstBlockOnNewPage));
        firstBlockOnNewPage = false;
      }
    };

    for (const child of Array.from(pageEl.childNodes)) {
      emitElement(child);
    }
  });

  if (!bodyParts.length) bodyParts.push('<w:p/>');
  const sectXml =
    doc.sectPrXml ||
    '<w:sectPr><w:pgSz w:w="11906" w:h="16838"/><w:pgMar w:top="1440" w:right="1440" w:bottom="1440" w:left="1440"/></w:sectPr>';

  const documentXml = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"
            xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"
            xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing"
            xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"
            xmlns:pic="http://schemas.openxmlformats.org/drawingml/2006/picture">
  <w:body>${bodyParts.join('')}${sectXml}</w:body>
</w:document>`;

  const nextEntries = new Map(doc.entries);
  nextEntries.set('word/document.xml', UTF8_ENC.encode(documentXml));
  if (!nextEntries.has('word/numbering.xml')) {
    const numberingXml = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:numbering xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
  <w:abstractNum w:abstractNumId="0"><w:lvl w:ilvl="0"><w:start w:val="1"/><w:numFmt w:val="bullet"/><w:lvlText w:val="•"/></w:lvl></w:abstractNum>
  <w:abstractNum w:abstractNumId="1"><w:lvl w:ilvl="0"><w:start w:val="1"/><w:numFmt w:val="decimal"/><w:lvlText w:val="%1."/></w:lvl></w:abstractNum>
  <w:num w:numId="1"><w:abstractNumId w:val="0"/></w:num>
  <w:num w:numId="2"><w:abstractNumId w:val="1"/></w:num>
</w:numbering>`;
    nextEntries.set('word/numbering.xml', UTF8_ENC.encode(numberingXml));
  }
  return zipRaw(nextEntries, OFFICE_MIME.docx);
}

/** 打开独立打印窗口输出多页 Word 纸面内容。 */
export function printWordDocument(pagesRoot: HTMLElement, fileName: string): void {
  const win = window.open('', '_blank', 'width=900,height=1100');
  if (!win) return;
  const pagesHtml = Array.from(pagesRoot.querySelectorAll<HTMLElement>('.ofc-paper__content'))
    .map((el) => `<section class="print-page">${el.innerHTML}</section>`)
    .join('');
  const styleEl = win.document.createElement('style');
  styleEl.textContent = [
    "body{margin:0;font-family:'Microsoft YaHei',sans-serif}",
    '.print-page{padding:20mm;page-break-after:always;line-height:1.7}',
    '.print-page:last-child{page-break-after:auto}',
    'table{width:100%;border-collapse:collapse;margin:8px 0}',
    'td,th{border:1px solid gray;padding:6px 8px}',
    'img{max-width:100%}',
  ].join('\n');
  win.document.title = fileName;
  win.document.head.appendChild(styleEl);
  win.document.body.innerHTML = pagesHtml;
  win.focus();
  win.print();
}

// ==================== 2. Excel (.xlsx) ====================

export type XlsxCellStyle = {
  bold?: boolean;
  italic?: boolean;
  colorHex?: string;
  bgHex?: string;
  align?: 'left' | 'center' | 'right';
  wrap?: boolean;
  numFmtId?: number;
  numFmtCode?: string;
};

export type XlsxCell = {
  raw: string;
  display: string;
  formula?: string;
  type: 's' | 'n' | 'b' | '';
  styleIdx?: number;
  style?: XlsxCellStyle;
  merge?: { rowSpan: number; colSpan: number } | 'hidden';
};

export type XlsxSheetModel = {
  name: string;
  path: string;
  relId: string;
  sheetId: string;
  rowCount: number;
  colCount: number;
  colWidthsPx: number[];
  rowHeightsPx: Record<number, number>;
  merges: string[];
  cells: XlsxCell[][];
};

export type XlsxWorkbook = {
  entries: Map<string, Uint8Array>;
  sheets: XlsxSheetModel[];
  styles: XlsxCellStyle[];
};

function colRefToIndex(ref: string): number {
  let n = 0;
  for (const ch of ref.replace(/\d+$/, '').toUpperCase()) {
    n = n * 26 + (ch.charCodeAt(0) - 64);
  }
  return Math.max(0, n - 1);
}

export function cellCoordOf(r: number, c: number): string {
  return `${colLabel(c)}${r + 1}`;
}

export function parseCellCoord(coord: string): { r: number; c: number } | null {
  const m = /^([A-Za-z]+)(\d+)$/.exec(coord.trim());
  if (!m) return null;
  return { c: colRefToIndex(m[1]!), r: Math.max(0, Number(m[2]) - 1) };
}

function excelSerialToDateString(serial: number, includeTime = false): string {
  if (!Number.isFinite(serial) || serial < 1 || serial > 2958465) return String(serial);
  // Excel 1900 leap-year bug offset: 25569 days from 1899-12-30 to 1970-01-01
  const utcMs = Math.round((serial - 25569) * 86400 * 1000);
  const d = new Date(utcMs);
  const y = d.getUTCFullYear();
  const m = String(d.getUTCMonth() + 1).padStart(2, '0');
  const day = String(d.getUTCDate()).padStart(2, '0');
  if (!includeTime) return `${y}-${m}-${day}`;
  const hh = String(d.getUTCHours()).padStart(2, '0');
  const mm = String(d.getUTCMinutes()).padStart(2, '0');
  return `${y}-${m}-${day} ${hh}:${mm}`;
}

function formatExcelNumber(raw: string, style?: XlsxCellStyle): string {
  const n = Number(raw);
  if (raw === '' || !Number.isFinite(n)) return raw;
  const id = style?.numFmtId ?? 0;
  const code = (style?.numFmtCode ?? '').toLowerCase();
  const isDateId = (id >= 14 && id <= 22) || (id >= 45 && id <= 47);
  const isDateCode =
    !code.includes('#') &&
    !code.includes('0') &&
    (/(yyyy|yy|mm|dd)/.test(code) || (code.includes('h') && code.includes('s')));
  if (isDateId || isDateCode) {
    return excelSerialToDateString(n, id === 22 || code.includes('h'));
  }
  if (id === 9 || code === '0%') return `${Math.round(n * 100)}%`;
  if (id === 10 || code.includes('0.00%') || code.includes('0.0%')) return `${(n * 100).toFixed(2)}%`;
  if (id === 2 || id === 4 || code.includes('0.00')) {
    return n.toLocaleString('en-US', { minimumFractionDigits: 2, maximumFractionDigits: 2 });
  }
  if (id === 3 || code.includes('#,##0')) {
    return n.toLocaleString('en-US', { maximumFractionDigits: 2 });
  }
  // Strip IEEE floating point noise (e.g. 0.15000000000000002 -> 0.15)
  if (!Number.isInteger(n)) {
    return String(Number(n.toPrecision(12)));
  }
  return raw;
}

function parseExcelStyles(doc: Document | null): XlsxCellStyle[] {
  if (!doc) return [];
  const numFmts = new Map<number, string>();
  for (const nf of all(firstKid(doc.documentElement, 'numFmts'), 'numFmt')) {
    numFmts.set(Number(attr(nf, 'numFmtId')), attr(nf, 'formatCode'));
  }
  const fonts = kids(firstKid(doc.documentElement, 'fonts'), 'font').map((f) => ({
    bold: !!firstKid(f, 'b') && attr(firstKid(f, 'b'), 'val') !== '0',
    italic: !!firstKid(f, 'i') && attr(firstKid(f, 'i'), 'val') !== '0',
    colorHex: cleanHexColor(attr(firstKid(f, 'color'), 'rgb')),
  }));
  const fills = kids(firstKid(doc.documentElement, 'fills'), 'fill').map((fl) => {
    const pf = firstKid(fl, 'patternFill');
    const pType = attr(pf, 'patternType');
    if (!pf || pType === 'none' || pType === 'gray125') return '';
    return cleanHexColor(attr(firstKid(pf, 'fgColor'), 'rgb'));
  });
  const xfsRoot = firstKid(doc.documentElement, 'cellXfs');
  return kids(xfsRoot, 'xf').map((xf) => {
    const font = fonts[Number(attr(xf, 'fontId')) || 0];
    const fill = fills[Number(attr(xf, 'fillId')) || 0];
    const numFmtId = Number(attr(xf, 'numFmtId')) || 0;
    const al = firstKid(xf, 'alignment');
    const h = attr(al, 'horizontal');
    return {
      bold: font?.bold,
      italic: font?.italic,
      colorHex: font?.colorHex || undefined,
      bgHex: fill || undefined,
      align: h === 'center' || h === 'right' || h === 'left' ? h : undefined,
      wrap: attr(al, 'wrapText') === '1' || attr(al, 'wrapText') === 'true',
      numFmtId,
      numFmtCode: numFmts.get(numFmtId),
    };
  });
}

/** 轻量公式求值器：支持 SUM / AVERAGE / COUNT / MIN / MAX 与四则运算。 */
export function evaluateSheetFormulas(sheet: XlsxSheetModel): void {
  const numAt = (r: number, c: number): number | null => {
    const cell = sheet.cells[r]?.[c];
    if (!cell || cell.raw === '') return null;
    const v = Number(cell.raw);
    return Number.isFinite(v) ? v : null;
  };

  const expandRange = (rangeStr: string): number[] => {
    const parts = rangeStr.split(':');
    if (parts.length !== 2) {
      const single = parseCellCoord(rangeStr);
      const val = single ? numAt(single.r, single.c) : null;
      return val !== null ? [val] : [];
    }
    const a = parseCellCoord(parts[0]!);
    const b = parseCellCoord(parts[1]!);
    if (!a || !b) return [];
    const out: number[] = [];
    for (let r = Math.min(a.r, b.r); r <= Math.max(a.r, b.r); r++) {
      for (let c = Math.min(a.c, b.c); c <= Math.max(a.c, b.c); c++) {
        const val = numAt(r, c);
        if (val !== null) out.push(val);
      }
    }
    return out;
  };

  for (let r = 0; r < sheet.rowCount; r++) {
    const row = sheet.cells[r];
    if (!row) continue;
    for (let c = 0; c < sheet.colCount; c++) {
      const cell = row[c];
      if (!cell?.formula) continue;
      const expr = cell.formula.trim().replace(/^=/, '');
      const fnMatch = /^(SUM|AVERAGE|AVG|COUNT|MIN|MAX)\(([^()]+)\)$/i.exec(expr);
      if (fnMatch) {
        const fn = fnMatch[1]!.toUpperCase();
        const vals = fnMatch[2]!.split(',').flatMap((seg) => {
          const trimmed = seg.trim();
          if (/^-?\d+(\.\d+)?$/.test(trimmed)) return [Number(trimmed)];
          return expandRange(trimmed);
        });
        let result = 0;
        if (fn === 'COUNT') result = vals.length;
        else if (fn === 'SUM') result = vals.reduce((a, b) => a + b, 0);
        else if (fn === 'AVERAGE' || fn === 'AVG')
          result = vals.length ? vals.reduce((a, b) => a + b, 0) / vals.length : 0;
        else if (fn === 'MIN') result = vals.length ? Math.min(...vals) : 0;
        else if (fn === 'MAX') result = vals.length ? Math.max(...vals) : 0;
        cell.raw = String(Number(result.toPrecision(12)));
        cell.type = 'n';
        cell.display = formatExcelNumber(cell.raw, cell.style);
        continue;
      }
      // Simple cell arithmetic e.g. A1+B1*2
      if (/^[A-Za-z0-9_.\s+\-*/()]+$/.test(expr) && /[A-Za-z]+\d+/.test(expr)) {
        const substituted = expr.replace(/[A-Za-z]+\d+/g, (ref) => {
          const pos = parseCellCoord(ref);
          const v = pos ? numAt(pos.r, pos.c) : 0;
          return String(v ?? 0);
        });
        if (/^[\d.\s+\-*/()]+$/.test(substituted)) {
          try {
            // Safe arithmetic-only token evaluator without eval
            const val = evalSimpleArithmetic(substituted);
            if (val !== null && Number.isFinite(val)) {
              cell.raw = String(Number(val.toPrecision(12)));
              cell.type = 'n';
              cell.display = formatExcelNumber(cell.raw, cell.style);
            }
          } catch {
            // Keep existing cached value from XML
          }
        }
      }
    }
  }
}

function evalSimpleArithmetic(expr: string): number | null {
  const tokens = expr.match(/\d+(?:\.\d+)?|[+\-*/()]/g);
  if (!tokens) return null;
  let pos = 0;
  const parseExpr = (): number => {
    let val = parseTerm();
    while (tokens[pos] === '+' || tokens[pos] === '-') {
      const op = tokens[pos++]!;
      const rhs = parseTerm();
      val = op === '+' ? val + rhs : val - rhs;
    }
    return val;
  };
  const parseTerm = (): number => {
    let val = parseFactor();
    while (tokens[pos] === '*' || tokens[pos] === '/') {
      const op = tokens[pos++]!;
      const rhs = parseFactor();
      val = op === '*' ? val * rhs : rhs === 0 ? 0 : val / rhs;
    }
    return val;
  };
  const parseFactor = (): number => {
    if (tokens[pos] === '-') {
      pos++;
      return -parseFactor();
    }
    if (tokens[pos] === '(') {
      pos++;
      const v = parseExpr();
      if (tokens[pos] === ')') pos++;
      return v;
    }
    return Number(tokens[pos++] ?? 0);
  };
  return parseExpr();
}

export async function parseXlsxArchive(buf: ArrayBuffer): Promise<XlsxWorkbook> {
  const entries = await unzipRaw(buf);
  const wbDoc = readXmlEntry(entries, 'xl/workbook.xml');
  const relsDoc = readXmlEntry(entries, 'xl/_rels/workbook.xml.rels');
  const ssDoc = readXmlEntry(entries, 'xl/sharedStrings.xml');
  const stylesDoc = readXmlEntry(entries, 'xl/styles.xml');

  const styles = parseExcelStyles(stylesDoc);
  const shared = ssDoc
    ? all(ssDoc, 'si').map((si) =>
        all(si, 't')
          .map((t) => t.textContent ?? '')
          .join(''),
      )
    : [];

  const relTarget = new Map<string, string>();
  for (const r of relsDoc ? all(relsDoc, 'Relationship') : []) {
    relTarget.set(attr(r, 'Id'), attr(r, 'Target'));
  }

  const sheets: XlsxSheetModel[] = [];
  const sheetEls = wbDoc ? all(wbDoc, 'sheet') : [];
  for (let idx = 0; idx < Math.min(sheetEls.length, 20); idx++) {
    const sEl = sheetEls[idx]!;
    const rId = relId(sEl) || `rId${idx + 1}`;
    const sheetId = attr(sEl, 'sheetId') || String(idx + 1);
    const target = relTarget.get(rId) ?? `worksheets/sheet${idx + 1}.xml`;
    const path = target.startsWith('/') ? target.slice(1) : `xl/${target.replace(/^xl\//, '')}`;
    const doc = readXmlEntry(entries, path);
    if (!doc) continue;

    let maxRow = 24;
    let maxCol = 10;
    const rawCells = new Map<string, XlsxCell>();
    const rowHeightsPx: Record<number, number> = {};

    for (const rowEl of all(doc, 'row').slice(0, 600)) {
      const r = Math.max(0, (Number(attr(rowEl, 'r')) || 1) - 1);
      const ht = Number(attr(rowEl, 'ht'));
      if (ht > 0) rowHeightsPx[r] = Math.round(ht * 1.33);
      maxRow = Math.max(maxRow, r + 4);

      kids(rowEl, 'c').forEach((cEl, k) => {
        const refStr = attr(cEl, 'r');
        const c = refStr ? colRefToIndex(refStr) : k;
        if (c >= 64) return;
        maxCol = Math.max(maxCol, c + 3);

        const t = attr(cEl, 't');
        const sIdxStr = attr(cEl, 's');
        const styleIdx = sIdxStr !== '' ? Number(sIdxStr) : undefined;
        const style = styleIdx !== undefined ? styles[styleIdx] : undefined;
        const formula = firstKid(cEl, 'f')?.textContent ?? undefined;
        const vText = firstKid(cEl, 'v')?.textContent ?? '';

        let raw = '';
        let cellType: XlsxCell['type'] = '';
        if (t === 's') {
          raw = shared[Number(vText)] ?? '';
          cellType = 's';
        } else if (t === 'inlineStr') {
          raw = all(cEl, 't')
            .map((x) => x.textContent ?? '')
            .join('');
          cellType = 's';
        } else if (t === 'b') {
          raw = vText === '1' ? 'TRUE' : 'FALSE';
          cellType = 'b';
        } else if (t === 'str' || t === 'e') {
          raw = vText;
          cellType = 's';
        } else if (vText !== '') {
          raw = vText;
          cellType = Number.isFinite(Number(vText)) ? 'n' : 's';
        }

        const display = cellType === 'n' ? formatExcelNumber(raw, style) : raw;
        rawCells.set(`${r}:${c}`, {
          raw,
          display,
          formula,
          type: cellType,
          styleIdx,
          style: style ? { ...style } : undefined,
        });
      });
    }

    const merges: string[] = [];
    for (const mc of all(doc, 'mergeCell')) {
      const refRange = attr(mc, 'ref');
      if (refRange) {
        merges.push(refRange);
        const [, endRef] = refRange.split(':');
        const endPos = endRef ? parseCellCoord(endRef) : null;
        if (endPos) {
          maxRow = Math.max(maxRow, endPos.r + 2);
          maxCol = Math.max(maxCol, endPos.c + 2);
        }
      }
    }

    const rowCount = Math.min(600, Math.max(25, maxRow));
    const colCount = Math.min(64, Math.max(10, maxCol));
    const colWidthsPx = Array.from({ length: colCount }, () => 104);

    for (const colEl of all(doc, 'col')) {
      const minC = Math.max(1, Number(attr(colEl, 'min')) || 1) - 1;
      const maxC = Math.min(colCount, Number(attr(colEl, 'max')) || minC + 1) - 1;
      const wChars = Number(attr(colEl, 'width'));
      if (wChars > 0) {
        const px = Math.min(420, Math.max(44, Math.round(wChars * 7.5 + 12)));
        for (let ci = minC; ci <= maxC; ci++) colWidthsPx[ci] = px;
      }
    }

    const cells: XlsxCell[][] = Array.from({ length: rowCount }, (_, r) =>
      Array.from({ length: colCount }, (__, c) => rawCells.get(`${r}:${c}`) ?? { raw: '', display: '', type: '' }),
    );

    for (const refRange of merges) {
      const [startRef, endRef] = refRange.split(':');
      const a = startRef ? parseCellCoord(startRef) : null;
      const b = endRef ? parseCellCoord(endRef) : null;
      if (!a || !b || a.r >= rowCount || a.c >= colCount) continue;
      const rEnd = Math.min(rowCount - 1, Math.max(a.r, b.r));
      const cEnd = Math.min(colCount - 1, Math.max(a.c, b.c));
      const rStart = Math.min(a.r, b.r);
      const cStart = Math.min(a.c, b.c);
      if (rEnd === rStart && cEnd === cStart) continue;
      cells[rStart]![cStart]!.merge = { rowSpan: rEnd - rStart + 1, colSpan: cEnd - cStart + 1 };
      for (let r = rStart; r <= rEnd; r++) {
        for (let c = cStart; c <= cEnd; c++) {
          if (r === rStart && c === cStart) continue;
          cells[r]![c]!.merge = 'hidden';
        }
      }
    }

    const sheetModel: XlsxSheetModel = {
      name: attr(sEl, 'name') || `Sheet${idx + 1}`,
      path,
      relId: rId,
      sheetId,
      rowCount,
      colCount,
      colWidthsPx,
      rowHeightsPx,
      merges,
      cells,
    };
    evaluateSheetFormulas(sheetModel);
    sheets.push(sheetModel);
  }

  return { entries, sheets, styles };
}

export function updateXlsxCellInput(sheet: XlsxSheetModel, r: number, c: number, input: string): void {
  const row = sheet.cells[r];
  const cell = row?.[c];
  if (!cell) return;
  const trimmed = input.trim();
  if (trimmed.startsWith('=')) {
    cell.formula = trimmed.slice(1);
    cell.raw = '';
    cell.display = trimmed;
    evaluateSheetFormulas(sheet);
    return;
  }
  cell.formula = undefined;
  cell.raw = input;
  if (trimmed === '') {
    cell.type = '';
    cell.display = '';
  } else if (trimmed.toUpperCase() === 'TRUE' || trimmed.toUpperCase() === 'FALSE') {
    cell.type = 'b';
    cell.raw = trimmed.toUpperCase();
    cell.display = cell.raw;
  } else if (/^-?\d+(\.\d+)?$/.test(trimmed)) {
    cell.type = 'n';
    cell.raw = trimmed;
    cell.display = formatExcelNumber(trimmed, cell.style);
  } else {
    cell.type = 's';
    cell.display = input;
  }
  evaluateSheetFormulas(sheet);
}

/** 将编辑后的工作簿模型序列化回标准 .xlsx Blob（保留原样式索引、列宽、合并单元格、公式与工作表关系）。 */
export async function serializeXlsxArchive(wb: XlsxWorkbook): Promise<Blob> {
  const nextEntries = new Map(wb.entries);
  const sharedIndex = new Map<string, number>();
  const sharedList: string[] = [];

  const getSharedId = (s: string): number => {
    const found = sharedIndex.get(s);
    if (found !== undefined) return found;
    const id = sharedList.length;
    sharedList.push(s);
    sharedIndex.set(s, id);
    return id;
  };

  for (const sheet of wb.sheets) {
    const colsXml = `<cols>${sheet.colWidthsPx
      .map((px, i) => {
        const w = Math.max(6, (px - 12) / 7.5).toFixed(2);
        return `<col min="${i + 1}" max="${i + 1}" width="${w}" customWidth="1"/>`;
      })
      .join('')}</cols>`;

    const rowsXml: string[] = [];
    for (let r = 0; r < sheet.rowCount; r++) {
      const row = sheet.cells[r];
      if (!row) continue;
      const cellXmls: string[] = [];
      for (let c = 0; c < sheet.colCount; c++) {
        const cell = row[c];
        if (!cell) continue;
        const hasContent = cell.raw !== '' || !!cell.formula || cell.styleIdx !== undefined;
        if (!hasContent) continue;
        const ref = cellCoordOf(r, c);
        const sAttr = cell.styleIdx !== undefined ? ` s="${cell.styleIdx}"` : '';
        const fXml = cell.formula ? `<f>${escapeXml(cell.formula)}</f>` : '';

        if (cell.raw === '' && !cell.formula) {
          cellXmls.push(`<c r="${ref}"${sAttr}/>`);
        } else if (cell.type === 'n' && Number.isFinite(Number(cell.raw))) {
          cellXmls.push(`<c r="${ref}"${sAttr}>${fXml}<v>${escapeXml(cell.raw)}</v></c>`);
        } else if (cell.type === 'b') {
          cellXmls.push(`<c r="${ref}" t="b"${sAttr}>${fXml}<v>${cell.raw === 'TRUE' ? '1' : '0'}</v></c>`);
        } else {
          const sid = getSharedId(cell.raw);
          cellXmls.push(`<c r="${ref}" t="s"${sAttr}>${fXml}<v>${sid}</v></c>`);
        }
      }
      const ht = sheet.rowHeightsPx[r];
      if (cellXmls.length || ht) {
        const htAttr = ht ? ` ht="${(ht / 1.33).toFixed(1)}" customHeight="1"` : '';
        rowsXml.push(`<row r="${r + 1}"${htAttr}>${cellXmls.join('')}</row>`);
      }
    }

    const mergeXml = sheet.merges.length
      ? `<mergeCells count="${sheet.merges.length}">${sheet.merges.map((m) => `<mergeCell ref="${escapeXml(m)}"/>`).join('')}</mergeCells>`
      : '';

    const wsXml = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"
           xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
  ${colsXml}
  <sheetData>${rowsXml.join('')}</sheetData>
  ${mergeXml}
</worksheet>`;
    nextEntries.set(sheet.path, UTF8_ENC.encode(wsXml));
  }

  const sstXml = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" count="${sharedList.length}" uniqueCount="${sharedList.length}">${sharedList
    .map((s) => `<si><t xml:space="preserve">${escapeXml(s)}</t></si>`)
    .join('')}</sst>`;
  nextEntries.set('xl/sharedStrings.xml', UTF8_ENC.encode(sstXml));

  // Sync workbook.xml sheet names & order
  const wbDoc = readXmlEntry(nextEntries, 'xl/workbook.xml');
  if (wbDoc) {
    const sheetsEl = all(wbDoc, 'sheets')[0];
    if (sheetsEl) {
      while (sheetsEl.firstChild) sheetsEl.removeChild(sheetsEl.firstChild);
      const ns = sheetsEl.namespaceURI || 'http://schemas.openxmlformats.org/spreadsheetml/2006/main';
      for (const s of wb.sheets) {
        const el = wbDoc.createElementNS(ns, 'sheet');
        el.setAttribute('name', s.name);
        el.setAttribute('sheetId', s.sheetId);
        el.setAttributeNS('http://schemas.openxmlformats.org/officeDocument/2006/relationships', 'r:id', s.relId);
        sheetsEl.appendChild(el);
      }
      nextEntries.set('xl/workbook.xml', UTF8_ENC.encode(new XMLSerializer().serializeToString(wbDoc)));
    }
  }

  // Ensure workbook.xml.rels has relationships for all sheets + sharedStrings
  const relsDoc = readXmlEntry(nextEntries, 'xl/_rels/workbook.xml.rels');
  if (relsDoc) {
    const root = relsDoc.documentElement;
    const relNs = root.namespaceURI || 'http://schemas.openxmlformats.org/package/2006/relationships';
    const existingIds = new Set(all(relsDoc, 'Relationship').map((r) => attr(r, 'Id')));
    const hasSharedStrings = all(relsDoc, 'Relationship').some((r) => attr(r, 'Target').includes('sharedStrings.xml'));
    if (!hasSharedStrings) {
      const ssRel = relsDoc.createElementNS(relNs, 'Relationship');
      ssRel.setAttribute('Id', 'rIdSharedStrings');
      ssRel.setAttribute('Type', 'http://schemas.openxmlformats.org/officeDocument/2006/relationships/sharedStrings');
      ssRel.setAttribute('Target', 'sharedStrings.xml');
      root.appendChild(ssRel);
    }
    for (const s of wb.sheets) {
      if (!existingIds.has(s.relId)) {
        const relEl = relsDoc.createElementNS(relNs, 'Relationship');
        relEl.setAttribute('Id', s.relId);
        relEl.setAttribute('Type', 'http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet');
        relEl.setAttribute('Target', s.path.replace(/^xl\//, ''));
        root.appendChild(relEl);
      }
    }
    nextEntries.set('xl/_rels/workbook.xml.rels', UTF8_ENC.encode(new XMLSerializer().serializeToString(relsDoc)));
  }

  // Ensure [Content_Types].xml covers any newly added worksheet + sharedStrings
  const ctDoc = readXmlEntry(nextEntries, '[Content_Types].xml');
  if (ctDoc) {
    const ctRoot = ctDoc.documentElement;
    const ctNs = ctRoot.namespaceURI || 'http://schemas.openxmlformats.org/package/2006/content-types';
    const registeredParts = new Set(all(ctDoc, 'Override').map((o) => attr(o, 'PartName')));
    const ensureOverride = (partName: string, contentType: string) => {
      if (registeredParts.has(partName)) return;
      const ov = ctDoc.createElementNS(ctNs, 'Override');
      ov.setAttribute('PartName', partName);
      ov.setAttribute('ContentType', contentType);
      ctRoot.appendChild(ov);
      registeredParts.add(partName);
    };
    ensureOverride(
      '/xl/sharedStrings.xml',
      'application/vnd.openxmlformats-officedocument.spreadsheetml.sharedStrings+xml',
    );
    for (const s of wb.sheets) {
      ensureOverride(`/${s.path}`, 'application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml');
    }
    nextEntries.set('[Content_Types].xml', UTF8_ENC.encode(new XMLSerializer().serializeToString(ctDoc)));
  }

  return zipRaw(nextEntries, OFFICE_MIME.xlsx);
}

// ==================== 3. PowerPoint (.pptx) ====================

export type PptxParagraph = {
  text: string;
  align: 'left' | 'center' | 'right';
  fontSizePt: number;
  bold: boolean;
  italic: boolean;
  colorHex: string;
  bullet: boolean;
};

export type PptxSlideElement =
  | {
      kind: 'text';
      shapeIdx: number;
      isTitle: boolean;
      xPct: number;
      yPct: number;
      wPct: number;
      hPct: number;
      fillHex: string;
      borderHex: string;
      paragraphs: PptxParagraph[];
    }
  | {
      kind: 'image';
      xPct: number;
      yPct: number;
      wPct: number;
      hPct: number;
      dataUrl: string;
    }
  | {
      kind: 'table';
      tableIdx: number;
      xPct: number;
      yPct: number;
      wPct: number;
      hPct: number;
      rows: string[][];
    };

export type PptxSlide = {
  path: string;
  relId: string;
  slideNum: number;
  title: string;
  bgHex: string;
  elements: PptxSlideElement[];
  notes: string;
};

export type PptxPresentation = {
  entries: Map<string, Uint8Array>;
  aspectRatio: number;
  slideWidthEmu: number;
  slideHeightEmu: number;
  slides: PptxSlide[];
};

function parsePptThemeColors(doc: Document | null): Map<string, string> {
  const map = new Map<string, string>([
    ['dk1', '#1e293b'],
    ['lt1', '#ffffff'],
    ['dk2', '#334155'],
    ['lt2', '#f1f5f9'],
    ['tx1', '#1e293b'],
    ['bg1', '#ffffff'],
    ['accent1', '#2563eb'],
    ['accent2', '#ea580c'],
    ['accent3', '#16a34a'],
    ['accent4', '#ca8a04'],
    ['accent5', '#0284c7'],
    ['accent6', '#7c3aed'],
  ]);
  if (!doc) return map;
  const clrScheme = all(doc, 'clrScheme')[0];
  if (!clrScheme) return map;
  for (const child of Array.from(clrScheme.children)) {
    const srgb = firstKid(child, 'srgbClr');
    const sys = firstKid(child, 'sysClr');
    const hex = cleanHexColor(attr(srgb, 'val') || attr(sys, 'lastClr'));
    if (hex) map.set(child.localName, hex);
  }
  if (map.get('dk1')) map.set('tx1', map.get('dk1')!);
  if (map.get('lt1')) map.set('bg1', map.get('lt1')!);
  return map;
}

function resolveDrawingColor(container: Element | undefined, theme: Map<string, string>): string {
  if (!container) return '';
  const solid = firstKid(container, 'solidFill') ?? (container.localName === 'solidFill' ? container : undefined);
  if (!solid) return '';
  const srgb = firstKid(solid, 'srgbClr');
  if (srgb) return cleanHexColor(attr(srgb, 'val'));
  const scheme = firstKid(solid, 'schemeClr');
  if (scheme) return theme.get(attr(scheme, 'val')) ?? '';
  return '';
}

export async function parsePptxArchive(buf: ArrayBuffer): Promise<PptxPresentation> {
  const entries = await unzipRaw(buf);
  const presDoc = readXmlEntry(entries, 'ppt/presentation.xml');
  const relsDoc = readXmlEntry(entries, 'ppt/_rels/presentation.xml.rels');
  const themeDoc = readXmlEntry(entries, 'ppt/theme/theme1.xml');
  const theme = parsePptThemeColors(themeDoc);

  const sldSz = presDoc ? all(presDoc, 'sldSz')[0] : undefined;
  const slideWidthEmu = Number(attr(sldSz, 'cx')) || 12192000; // 16:9 default
  const slideHeightEmu = Number(attr(sldSz, 'cy')) || 6858000;
  const aspectRatio = slideWidthEmu / Math.max(1, slideHeightEmu);

  const relTargets = new Map<string, string>();
  for (const r of relsDoc ? all(relsDoc, 'Relationship') : []) {
    relTargets.set(attr(r, 'Id'), attr(r, 'Target'));
  }

  const ordered: Array<{ path: string; relId: string }> = [];
  for (const sldIdEl of presDoc ? all(presDoc, 'sldId') : []) {
    const rid = relId(sldIdEl);
    const t = relTargets.get(rid);
    if (t) ordered.push({ path: resolveRelPath('ppt', t), relId: rid });
  }
  if (!ordered.length) {
    const fallback = Array.from(entries.keys())
      .filter((k) => /^ppt\/slides\/slide\d+\.xml$/.test(k))
      .sort((a, b) => Number(/\d+/.exec(a.slice(11))?.[0]) - Number(/\d+/.exec(b.slice(11))?.[0]));
    fallback.forEach((path, i) => ordered.push({ path, relId: `rId${i + 1}` }));
  }

  const pctX = (emu: string | number) => Math.min(96, Math.max(0, (Number(emu) / slideWidthEmu) * 100));
  const pctY = (emu: string | number) => Math.min(96, Math.max(0, (Number(emu) / slideHeightEmu) * 100));

  const slides: PptxSlide[] = [];
  for (let i = 0; i < ordered.length; i++) {
    const { path, relId: sRelId } = ordered[i]!;
    const doc = readXmlEntry(entries, path);
    if (!doc) continue;

    const slideFileName = path.split('/').pop()!;
    const slideRelsDoc = readXmlEntry(entries, `ppt/slides/_rels/${slideFileName}.rels`);
    const mediaMap = new Map<string, string>();
    let notesPath = '';
    for (const r of slideRelsDoc ? all(slideRelsDoc, 'Relationship') : []) {
      const id = attr(r, 'Id');
      const target = attr(r, 'Target');
      const rType = attr(r, 'Type');
      const resolved = resolveRelPath('ppt/slides', target);
      if (rType.includes('notesSlide')) {
        notesPath = resolved;
      } else if (entries.has(resolved) && /\.(png|jpe?g|gif|webp|bmp|svg)$/i.test(resolved)) {
        mediaMap.set(id, `data:${mediaMime(resolved)};base64,${bytesToBase64(entries.get(resolved)!)}`);
      }
    }

    const bgPr = all(doc, 'bgPr')[0];
    const bgHex = resolveDrawingColor(bgPr, theme) || '#ffffff';

    const cSld = all(doc, 'cSld')[0];
    const spTree = firstKid(cSld, 'spTree') ?? doc.documentElement;
    const elements: PptxSlideElement[] = [];
    let slideTitle = '';
    let autoFlowY = 10;

    // Collect shapes (top-level + group shapes)
    const shapeNodes = all(spTree, 'sp');
    shapeNodes.forEach((sp, shapeIdx) => {
      const ph = all(sp, 'ph')[0];
      const phType = attr(ph, 'type').toLowerCase();
      const isTitle = phType === 'title' || phType === 'ctrtitle';
      const isSubtitle = phType === 'subtitle';

      const spPr = firstKid(sp, 'spPr');
      const xfrm = firstKid(spPr, 'xfrm');
      const off = firstKid(xfrm, 'off');
      const ext = firstKid(xfrm, 'ext');
      const hasBox = !!off && !!ext && Number(attr(ext, 'cx')) > 0 && Number(attr(ext, 'cy')) > 0;

      const txBody = firstKid(sp, 'txBody');
      if (!txBody) return;

      const paragraphs: PptxParagraph[] = [];
      for (const p of kids(txBody, 'p')) {
        const pPr = firstKid(p, 'pPr');
        const algn = attr(pPr, 'algn');
        const align: PptxParagraph['align'] =
          algn === 'ctr' ? 'center' : algn === 'r' ? 'right' : phType === 'ctrtitle' ? 'center' : 'left';
        const bullet = !!firstKid(pPr, 'buChar') || !!firstKid(pPr, 'buAutoNum');

        const runs = kids(p, 'r');
        const firstRPr = firstKid(runs[0], 'rPr') ?? firstKid(pPr, 'defRPr');
        const szVal = Number(attr(firstRPr, 'sz'));
        const defaultPt = isTitle ? 28 : isSubtitle ? 18 : 16;
        const fontSizePt = szVal > 0 ? Math.round(szVal / 100) : defaultPt;
        const bold = attr(firstRPr, 'b') === '1' || attr(firstRPr, 'b') === 'true' || isTitle;
        const italic = attr(firstRPr, 'i') === '1' || attr(firstRPr, 'i') === 'true';
        const colorHex = resolveDrawingColor(firstRPr, theme) || (isSubtitle ? '#475569' : '#0f172a');

        const text = all(p, 't')
          .map((t) => t.textContent ?? '')
          .join('');
        if (text.trim() || paragraphs.length > 0) {
          paragraphs.push({ text, align, fontSizePt, bold, italic, colorHex, bullet });
        }
      }

      if (!paragraphs.length || paragraphs.every((p) => !p.text.trim())) return;
      if (isTitle && !slideTitle) slideTitle = paragraphs[0]!.text.trim();

      let xPct = 7;
      let yPct: number;
      let wPct = 86;
      let hPct: number;
      if (hasBox) {
        xPct = pctX(attr(off, 'x'));
        yPct = pctY(attr(off, 'y'));
        wPct = Math.min(100 - xPct, Math.max(12, (Number(attr(ext, 'cx')) / slideWidthEmu) * 100));
        hPct = Math.min(100 - yPct, Math.max(8, (Number(attr(ext, 'cy')) / slideHeightEmu) * 100));
      } else if (isTitle) {
        yPct = 8;
        hPct = 16;
        autoFlowY = Math.max(autoFlowY, 27);
      } else {
        yPct = autoFlowY;
        hPct = Math.min(68, Math.max(16, paragraphs.length * 8 + 8));
        autoFlowY = Math.min(84, yPct + hPct + 4);
      }

      const fillHex = resolveDrawingColor(spPr, theme);
      const ln = firstKid(spPr, 'ln');
      const borderHex = resolveDrawingColor(ln, theme);

      elements.push({
        kind: 'text',
        shapeIdx,
        isTitle,
        xPct,
        yPct,
        wPct,
        hPct,
        fillHex,
        borderHex,
        paragraphs,
      });
    });

    // Pictures (p:pic)
    for (const pic of all(spTree, 'pic')) {
      const blip = all(pic, 'blip')[0];
      const rid = relId(blip);
      const dataUrl = rid ? mediaMap.get(rid) : undefined;
      if (!dataUrl) continue;
      const xfrm = all(pic, 'xfrm')[0];
      const off = firstKid(xfrm, 'off');
      const ext = firstKid(xfrm, 'ext');
      const xPct = off ? pctX(attr(off, 'x')) : 55;
      const yPct = off ? pctY(attr(off, 'y')) : 24;
      const wPct = ext ? Math.min(100 - xPct, Math.max(10, (Number(attr(ext, 'cx')) / slideWidthEmu) * 100)) : 36;
      const hPct = ext ? Math.min(100 - yPct, Math.max(10, (Number(attr(ext, 'cy')) / slideHeightEmu) * 100)) : 48;
      elements.push({ kind: 'image', xPct, yPct, wPct, hPct, dataUrl });
    }

    // GraphicFrame tables (a:tbl)
    all(spTree, 'graphicFrame').forEach((gf, tableIdx) => {
      const tbl = all(gf, 'tbl')[0];
      if (!tbl) return;
      const xfrm = firstKid(gf, 'xfrm');
      const off = firstKid(xfrm, 'off');
      const ext = firstKid(xfrm, 'ext');
      const xPct = off ? pctX(attr(off, 'x')) : 8;
      const yPct = off ? pctY(attr(off, 'y')) : 28;
      const wPct = ext ? Math.min(100 - xPct, Math.max(20, (Number(attr(ext, 'cx')) / slideWidthEmu) * 100)) : 84;
      const hPct = ext ? Math.min(100 - yPct, Math.max(16, (Number(attr(ext, 'cy')) / slideHeightEmu) * 100)) : 52;
      const rows = kids(tbl, 'tr').map((tr) =>
        kids(tr, 'tc').map((tc) =>
          all(tc, 't')
            .map((t) => t.textContent ?? '')
            .join(' '),
        ),
      );
      if (rows.length) {
        elements.push({ kind: 'table', tableIdx, xPct, yPct, wPct, hPct, rows });
      }
    });

    if (!slideTitle) {
      const firstText = elements.find((e): e is Extract<PptxSlideElement, { kind: 'text' }> => e.kind === 'text');
      slideTitle = firstText?.paragraphs[0]?.text.slice(0, 40) || `#${i + 1}`;
    }

    let notes = '';
    if (notesPath && entries.has(notesPath)) {
      const notesDoc = readXmlEntry(entries, notesPath);
      if (notesDoc) {
        notes = all(notesDoc, 'sp')
          .filter((sp) => attr(all(sp, 'ph')[0], 'type') === 'body')
          .flatMap((sp) => kids(firstKid(sp, 'txBody'), 'p'))
          .map((p) =>
            all(p, 't')
              .map((t) => t.textContent ?? '')
              .join(''),
          )
          .filter(Boolean)
          .join('\n');
      }
    }

    slides.push({
      path,
      relId: sRelId,
      slideNum: i + 1,
      title: slideTitle,
      bgHex,
      elements,
      notes,
    });
  }

  return {
    entries,
    aspectRatio,
    slideWidthEmu,
    slideHeightEmu,
    slides,
  };
}

function buildStandaloneSlideXml(slide: PptxSlide, slideW: number, slideH: number): string {
  const spXmls = slide.elements
    .filter((e): e is Extract<PptxSlideElement, { kind: 'text' }> => e.kind === 'text')
    .map((el, idx) => {
      const x = Math.round((el.xPct / 100) * slideW);
      const y = Math.round((el.yPct / 100) * slideH);
      const cx = Math.round((el.wPct / 100) * slideW);
      const cy = Math.round((el.hPct / 100) * slideH);
      const phXml = el.isTitle ? '<p:ph type="title"/>' : '';
      const parasXml = el.paragraphs
        .map((p) => {
          const algn = p.align === 'center' ? 'ctr' : p.align === 'right' ? 'r' : 'l';
          const sz = Math.round((p.fontSizePt || 18) * 100);
          const bAttr = p.bold ? ' b="1"' : '';
          const iAttr = p.italic ? ' i="1"' : '';
          const hex = (p.colorHex || '#0f172a').replace(/^#/, '').toUpperCase();
          return `<a:p><a:pPr algn="${algn}"/><a:r><a:rPr lang="zh-CN" sz="${sz}"${bAttr}${iAttr}><a:solidFill><a:srgbClr val="${hex}"/></a:solidFill></a:rPr><a:t>${escapeXml(p.text)}</a:t></a:r></a:p>`;
        })
        .join('');
      return `<p:sp><p:nvSpPr><p:cNvPr id="${idx + 2}" name="TextBox ${idx + 1}"/><p:cNvSpPr txBox="1"/><p:nvPr>${phXml}</p:nvPr></p:nvSpPr><p:spPr><a:xfrm><a:off x="${x}" y="${y}"/><a:ext cx="${cx}" cy="${cy}"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></p:spPr><p:txBody><a:bodyPr wrap="square"/><a:lstStyle/>${parasXml || '<a:p/>'}</p:txBody></p:sp>`;
    })
    .join('');

  return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<p:sld xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"
       xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"
       xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main">
  <p:cSld><p:spTree><p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr/>${spXmls}</p:spTree></p:cSld>
</p:sld>`;
}

/** 将编辑后的幻灯片文本、样式与增删页无损写回标准 .pptx Blob（保留原母版、布局、图片与图形）。 */
export async function serializePptxArchive(pres: PptxPresentation): Promise<Blob> {
  const nextEntries = new Map(pres.entries);
  const A_NS = 'http://schemas.openxmlformats.org/drawingml/2006/main';

  for (const slide of pres.slides) {
    const existingDoc = readXmlEntry(nextEntries, slide.path);
    if (!existingDoc) {
      nextEntries.set(
        slide.path,
        UTF8_ENC.encode(buildStandaloneSlideXml(slide, pres.slideWidthEmu, pres.slideHeightEmu)),
      );
      continue;
    }

    const cSld = all(existingDoc, 'cSld')[0];
    const spTree = firstKid(cSld, 'spTree') ?? existingDoc.documentElement;
    const shapeNodes = all(spTree, 'sp');
    const gfNodes = all(spTree, 'graphicFrame');

    for (const el of slide.elements) {
      if (el.kind === 'text') {
        const sp = shapeNodes[el.shapeIdx];
        const txBody = firstKid(sp, 'txBody');
        if (!txBody) continue;
        // Preserve bodyPr and lstStyle, replace a:p children
        for (const oldP of kids(txBody, 'p')) {
          txBody.removeChild(oldP);
        }
        for (const para of el.paragraphs) {
          const pEl = existingDoc.createElementNS(A_NS, 'a:p');
          const pPr = existingDoc.createElementNS(A_NS, 'a:pPr');
          pPr.setAttribute('algn', para.align === 'center' ? 'ctr' : para.align === 'right' ? 'r' : 'l');
          if (para.bullet) {
            const bu = existingDoc.createElementNS(A_NS, 'a:buChar');
            bu.setAttribute('char', '•');
            pPr.appendChild(bu);
          }
          pEl.appendChild(pPr);

          const rEl = existingDoc.createElementNS(A_NS, 'a:r');
          const rPr = existingDoc.createElementNS(A_NS, 'a:rPr');
          rPr.setAttribute('sz', String(Math.round((para.fontSizePt || 16) * 100)));
          rPr.setAttribute('b', para.bold ? '1' : '0');
          rPr.setAttribute('i', para.italic ? '1' : '0');
          const hex = (para.colorHex || '').replace(/^#/, '').toUpperCase();
          if (/^[0-9A-F]{6}$/.test(hex)) {
            const fill = existingDoc.createElementNS(A_NS, 'a:solidFill');
            const clr = existingDoc.createElementNS(A_NS, 'a:srgbClr');
            clr.setAttribute('val', hex);
            fill.appendChild(clr);
            rPr.appendChild(fill);
          }
          const tEl = existingDoc.createElementNS(A_NS, 'a:t');
          tEl.textContent = para.text;
          rEl.appendChild(rPr);
          rEl.appendChild(tEl);
          pEl.appendChild(rEl);
          txBody.appendChild(pEl);
        }
      } else if (el.kind === 'table') {
        const gf = gfNodes[el.tableIdx];
        const tbl = all(gf, 'tbl')[0];
        if (!tbl) continue;
        const trEls = kids(tbl, 'tr');
        el.rows.forEach((rowCells, ri) => {
          const tcEls = kids(trEls[ri], 'tc');
          rowCells.forEach((cellVal, ci) => {
            const tc = tcEls[ci];
            if (!tc) return;
            const tNodes = all(tc, 't');
            if (tNodes.length) {
              tNodes[0]!.textContent = cellVal;
              for (let k = 1; k < tNodes.length; k++) tNodes[k]!.textContent = '';
            }
          });
        });
      }
    }

    nextEntries.set(slide.path, UTF8_ENC.encode(new XMLSerializer().serializeToString(existingDoc)));
  }

  // Sync presentation.xml slide order, presentation.xml.rels, and [Content_Types].xml
  const presDoc = readXmlEntry(nextEntries, 'ppt/presentation.xml');
  const relsDoc = readXmlEntry(nextEntries, 'ppt/_rels/presentation.xml.rels');
  const ctDoc = readXmlEntry(nextEntries, '[Content_Types].xml');

  if (presDoc && relsDoc) {
    const sldIdLst = all(presDoc, 'sldIdLst')[0];
    if (sldIdLst) {
      while (sldIdLst.firstChild) sldIdLst.removeChild(sldIdLst.firstChild);
      const pNs = sldIdLst.namespaceURI || 'http://schemas.openxmlformats.org/presentationml/2006/main';
      const relRoot = relsDoc.documentElement;
      const relNs = relRoot.namespaceURI || 'http://schemas.openxmlformats.org/package/2006/relationships';
      const existingRels = new Set(all(relsDoc, 'Relationship').map((r) => attr(r, 'Id')));

      pres.slides.forEach((s, idx) => {
        const sldEl = presDoc.createElementNS(pNs, 'p:sldId');
        sldEl.setAttribute('id', String(256 + idx));
        sldEl.setAttributeNS('http://schemas.openxmlformats.org/officeDocument/2006/relationships', 'r:id', s.relId);
        sldIdLst.appendChild(sldEl);

        if (!existingRels.has(s.relId)) {
          const rEl = relsDoc.createElementNS(relNs, 'Relationship');
          rEl.setAttribute('Id', s.relId);
          rEl.setAttribute('Type', 'http://schemas.openxmlformats.org/officeDocument/2006/relationships/slide');
          rEl.setAttribute('Target', s.path.replace(/^ppt\//, ''));
          relRoot.appendChild(rEl);
          existingRels.add(s.relId);
        }
      });

      nextEntries.set('ppt/presentation.xml', UTF8_ENC.encode(new XMLSerializer().serializeToString(presDoc)));
      nextEntries.set(
        'ppt/_rels/presentation.xml.rels',
        UTF8_ENC.encode(new XMLSerializer().serializeToString(relsDoc)),
      );
    }
  }

  if (ctDoc) {
    const ctRoot = ctDoc.documentElement;
    const ctNs = ctRoot.namespaceURI || 'http://schemas.openxmlformats.org/package/2006/content-types';
    const registered = new Set(all(ctDoc, 'Override').map((o) => attr(o, 'PartName')));
    for (const s of pres.slides) {
      const partName = `/${s.path}`;
      if (!registered.has(partName)) {
        const ov = ctDoc.createElementNS(ctNs, 'Override');
        ov.setAttribute('PartName', partName);
        ov.setAttribute('ContentType', 'application/vnd.openxmlformats-officedocument.presentationml.slide+xml');
        ctRoot.appendChild(ov);
        registered.add(partName);
      }
    }
    nextEntries.set('[Content_Types].xml', UTF8_ENC.encode(new XMLSerializer().serializeToString(ctDoc)));
  }

  return zipRaw(nextEntries, OFFICE_MIME.pptx);
}

/** 创建标准空白 Office 文档（.docx / .xlsx / .pptx），填入初始标题以便入库提取并立即可在线编辑。 */
export async function createBlankOfficeBlob(kind: OfficeKind, title: string): Promise<Blob> {
  const safeTitle = escapeXml(title.trim() || 'Document');
  if (kind === 'docx') {
    const entries = new Map<string, Uint8Array>([
      [
        '[Content_Types].xml',
        UTF8_ENC.encode(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
  <Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
  <Default Extension="xml" ContentType="application/xml"/>
  <Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>
  <Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/>
  <Override PartName="/word/numbering.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.numbering+xml"/>
</Types>`),
      ],
      [
        '_rels/.rels',
        UTF8_ENC.encode(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/>
</Relationships>`),
      ],
      [
        'word/_rels/document.xml.rels',
        UTF8_ENC.encode(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rIdStyles" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>
  <Relationship Id="rIdNum" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/numbering" Target="numbering.xml"/>
</Relationships>`),
      ],
      [
        'word/styles.xml',
        UTF8_ENC.encode(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
  <w:style w:type="paragraph" w:styleId="Heading1"><w:name w:val="heading 1"/><w:rPr><w:b/><w:sz w:val="40"/></w:rPr></w:style>
  <w:style w:type="paragraph" w:styleId="Heading2"><w:name w:val="heading 2"/><w:rPr><w:b/><w:sz w:val="32"/></w:rPr></w:style>
  <w:style w:type="paragraph" w:styleId="Heading3"><w:name w:val="heading 3"/><w:rPr><w:b/><w:sz w:val="28"/></w:rPr></w:style>
</w:styles>`),
      ],
      [
        'word/numbering.xml',
        UTF8_ENC.encode(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:numbering xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
  <w:abstractNum w:abstractNumId="0"><w:lvl w:ilvl="0"><w:start w:val="1"/><w:numFmt w:val="bullet"/><w:lvlText w:val="•"/></w:lvl></w:abstractNum>
  <w:abstractNum w:abstractNumId="1"><w:lvl w:ilvl="0"><w:start w:val="1"/><w:numFmt w:val="decimal"/><w:lvlText w:val="%1."/></w:lvl></w:abstractNum>
  <w:num w:numId="1"><w:abstractNumId w:val="0"/></w:num>
  <w:num w:numId="2"><w:abstractNumId w:val="1"/></w:num>
</w:numbering>`),
      ],
      [
        'word/document.xml',
        UTF8_ENC.encode(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"
            xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
  <w:body>
    <w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>${safeTitle}</w:t></w:r></w:p>
    <w:p/>
    <w:sectPr><w:pgSz w:w="11906" w:h="16838"/><w:pgMar w:top="1440" w:right="1440" w:bottom="1440" w:left="1440"/></w:sectPr>
  </w:body>
</w:document>`),
      ],
    ]);
    return zipRaw(entries, OFFICE_MIME.docx);
  }

  if (kind === 'xlsx') {
    const entries = new Map<string, Uint8Array>([
      [
        '[Content_Types].xml',
        UTF8_ENC.encode(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
  <Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
  <Default Extension="xml" ContentType="application/xml"/>
  <Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>
  <Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>
  <Override PartName="/xl/sharedStrings.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sharedStrings+xml"/>
</Types>`),
      ],
      [
        '_rels/.rels',
        UTF8_ENC.encode(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/>
</Relationships>`),
      ],
      [
        'xl/workbook.xml',
        UTF8_ENC.encode(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"
          xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
  <sheets><sheet name="Sheet1" sheetId="1" r:id="rId1"/></sheets>
</workbook>`),
      ],
      [
        'xl/_rels/workbook.xml.rels',
        UTF8_ENC.encode(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/>
  <Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/sharedStrings" Target="sharedStrings.xml"/>
</Relationships>`),
      ],
      [
        'xl/sharedStrings.xml',
        UTF8_ENC.encode(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" count="1" uniqueCount="1">
  <si><t>${safeTitle}</t></si>
</sst>`),
      ],
      [
        'xl/worksheets/sheet1.xml',
        UTF8_ENC.encode(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <sheetData><row r="1"><c r="A1" t="s"><v>0</v></c></row></sheetData>
</worksheet>`),
      ],
    ]);
    return zipRaw(entries, OFFICE_MIME.xlsx);
  }

  // pptx
  const entries = new Map<string, Uint8Array>([
    [
      '[Content_Types].xml',
      UTF8_ENC.encode(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
  <Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
  <Default Extension="xml" ContentType="application/xml"/>
  <Override PartName="/ppt/presentation.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.presentation.main+xml"/>
  <Override PartName="/ppt/slides/slide1.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.slide+xml"/>
</Types>`),
    ],
    [
      '_rels/.rels',
      UTF8_ENC.encode(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="ppt/presentation.xml"/>
</Relationships>`),
    ],
    [
      'ppt/presentation.xml',
      UTF8_ENC.encode(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<p:presentation xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"
                xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"
                xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main">
  <p:sldIdLst><p:sldId id="256" r:id="rId1"/></p:sldIdLst>
  <p:sldSz cx="12192000" cy="6858000"/>
</p:presentation>`),
    ],
    [
      'ppt/_rels/presentation.xml.rels',
      UTF8_ENC.encode(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slide" Target="slides/slide1.xml"/>
</Relationships>`),
    ],
    [
      'ppt/slides/slide1.xml',
      UTF8_ENC.encode(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<p:sld xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"
       xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"
       xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main">
  <p:cSld><p:spTree>
    <p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr/>
    <p:sp>
      <p:nvSpPr><p:cNvPr id="2" name="Title 1"/><p:cNvSpPr/><p:nvPr><p:ph type="title"/></p:nvPr></p:nvSpPr>
      <p:spPr><a:xfrm><a:off x="914400" y="685800"/><a:ext cx="10363200" cy="1143000"/></a:xfrm></p:spPr>
      <p:txBody><a:bodyPr/><a:lstStyle/><a:p><a:pPr algn="l"/><a:r><a:rPr sz="3200" b="1"><a:solidFill><a:srgbClr val="0F172A"/></a:solidFill></a:rPr><a:t>${safeTitle}</a:t></a:r></a:p></p:txBody>
    </p:sp>
  </p:spTree></p:cSld>
</p:sld>`),
    ],
  ]);
  return zipRaw(entries, OFFICE_MIME.pptx);
}
