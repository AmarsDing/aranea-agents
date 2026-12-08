<template>
  <div ref="host" class="kb-note-editor" />
</template>

<script setup lang="ts">
// NoteEditor（SP2 §SP2-5/§SP2-6）：CodeMirror 6 + Live Preview 行级装饰 + wikilink 芯片/补全。
// 源文本即真相源：updateListener 同步写回（不防抖——保存正确性优先，消费方如大纲自行防抖）。
import { onBeforeUnmount, onMounted, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import { markdown } from '@codemirror/lang-markdown';
import { EditorState, RangeSetBuilder, type Extension } from '@codemirror/state';
import {
  Decoration,
  EditorView,
  ViewPlugin,
  WidgetType,
  keymap,
  type DecorationSet,
  type ViewUpdate,
} from '@codemirror/view';
import { HighlightStyle, syntaxHighlighting, syntaxTree } from '@codemirror/language';
import { tags } from '@lezer/highlight';
import { autocompletion, closeBrackets } from '@codemirror/autocomplete';
import { defaultKeymap, history, historyKeymap, redo, undo } from '@codemirror/commands';
import {
  parseWikiLinks,
  resolveWikiTarget,
  wikiLinkCompletionSource,
  wikiLinkLabel,
} from '../../../features/knowledge/wikilink';
import { debounceTrailing } from '../../../features/knowledge/timing';

const props = withDefaults(
  defineProps<{
    content: string;
    documentId?: string;
    /** 只读预览（全文装饰，无光标行回退） */
    readOnly?: boolean;
    /** wikilink 候选（当前库文档 relPath/文件名） */
    candidates?: string[];
    /** P2-5：`[[target#` 标题补全数据源（容器提供：已打开 tab 的大纲标题） */
    getHeadings?: (target: string) => string[];
    /** B4 #8：空查询 [[ 补全的最近引用名次（归一化名 → 名次，0=最近） */
    linkRecencyRank?: ReadonlyMap<string, number>;
  }>(),
  { documentId: undefined, readOnly: false, candidates: () => [], getHeadings: undefined, linkRecencyRank: undefined },
);

const emit = defineEmits<{
  'update-content': [content: string, documentId?: string];
  save: [];
  /** 跳链：目标已存在（target 为链接原文，上层按名归一化解析 docId；heading 供滚动定位） */
  'open-doc': [target: string, heading?: string];
  /** 目标不存在：新建并打开（Obsidian 语义） */
  'create-doc': [target: string];
  /** B4 #8：wikilink 补全落链（target 为选中的原始候选 relPath，供上报 recency） */
  'pick-link': [target: string];
}>();

const { t } = useI18n();
const host = ref<HTMLElement | null>(null);

let view: EditorView | null = null;

// ---------- C6：写回 150ms 防抖（保存时 flush） ----------

let pendingContent: string | null = null;

/** 尾触发写回：连续输入只在停顿后同步一次父级，避免每 keystroke 触发下游响应式链路。 */
const contentWriteback = debounceTrailing(() => {
  if (pendingContent !== null) {
    if (props.documentId) emit('update-content', pendingContent, props.documentId);
    else emit('update-content', pendingContent);
    pendingContent = null;
  }
}, 150);

function queueContentUpdate(content: string) {
  pendingContent = content;
  contentWriteback.call();
}

/** 保存前 flush：确保父级拿到最新文本，保存语义不受防抖影响。 */
function flushContentUpdate() {
  contentWriteback.flush();
}

onBeforeUnmount(() => {
  // 卸载前若仍有挂起写回，立即 flush（组件销毁后 emit 无意义，但避免父级丢失最后一次输入）。
  flushContentUpdate();
  contentWriteback.cancel();
});

// ---------- Live Preview 行级装饰 ----------

/** 光标行集合（readOnly 时为空 → 全文装饰）。 */
function cursorLineSet(v: EditorView): Set<number> {
  const set = new Set<number>();
  if (props.readOnly) return set;
  for (const r of v.state.selection.ranges) {
    const from = v.state.doc.lineAt(r.from).number;
    const to = v.state.doc.lineAt(r.to).number;
    for (let l = from; l <= to; l++) set.add(l);
  }
  return set;
}

/** 代码块（fence/缩进）行区间：syntaxTree 节点行集合。 */
function codeLineSet(v: EditorView): Set<number> {
  const set = new Set<number>();
  syntaxTree(v.state)
    .cursor()
    .iterate((node) => {
      if (node.name !== 'FencedCode' && node.name !== 'CodeBlock') return;
      const from = v.state.doc.lineAt(node.from).number;
      const to = v.state.doc.lineAt(node.to).number;
      for (let l = from; l <= to; l++) set.add(l);
    });
  return set;
}

function onWikiJump(target: string, heading: string) {
  const exists = resolveWikiTarget(target, props.candidates ?? []);
  if (!exists) {
    emit('create-doc', target);
    return;
  }
  // 无 heading 时保持单参数载荷（下游/测试契约：[target]）
  if (heading) emit('open-doc', target, heading);
  else emit('open-doc', target);
}

class WikiLinkWidget extends WidgetType {
  constructor(
    readonly label: string,
    readonly target: string,
    readonly heading: string,
    readonly dangling: boolean,
  ) {
    super();
  }

  eq(other: WikiLinkWidget): boolean {
    return (
      other.label === this.label &&
      other.target === this.target &&
      other.heading === this.heading &&
      other.dangling === this.dangling
    );
  }

  toDOM(): HTMLElement {
    const el = document.createElement('span');
    el.className = 'kb-wikilink' + (this.dangling ? ' kb-wikilink--dangling' : '');
    el.textContent = this.label;
    el.title = this.dangling
      ? t('knowledgePage.workbench.wikilinkDangling')
      : this.heading
        ? `${this.target}#${this.heading}`
        : this.target;
    el.onmousedown = (e: MouseEvent) => {
      // 编辑态 Ctrl/Cmd+点击；预览态单击
      if (!props.readOnly && !e.ctrlKey && !e.metaKey) return;
      e.preventDefault();
      e.stopPropagation();
      onWikiJump(this.target, this.heading);
    };
    return el;
  }

  ignoreEvent(): boolean {
    return false;
  }
}

const INLINE_RE =
  /(\[\[[^\]|#]+?(?:#[^\]|]*?)?(?:\|[^\]]*?)?\]\])|(\*\*|__)(.+?)\2|(\*|_)([^*_]+?)\4|(~~)(.+?)~~|(`)([^`]+?)`/g;

const markDim = Decoration.mark({ class: 'kb-lp-mark' });

type DecoItem = { from: number; to: number; deco: Decoration };

function collectLineDecos(
  v: EditorView,
  line: { from: number; to: number; text: string; number: number },
  codeLines: Set<number>,
  out: DecoItem[],
) {
  const { from, text } = line;

  // line decoration 为 zero-length（行首点装饰）
  if (codeLines.has(line.number)) {
    out.push({ from, to: from, deco: Decoration.line({ class: 'kb-lp-codeblock' }) });
    return;
  }

  // ATX 标题
  const h = /^(#{1,6})\s+/.exec(text);
  if (h) {
    out.push({ from, to: from, deco: Decoration.line({ class: `kb-lp-h${h[1].length}` }) });
    out.push({ from, to: from + h[0].length, deco: markDim });
  }

  // 引用
  if (/^>\s?/.test(text)) {
    out.push({ from, to: from, deco: Decoration.line({ class: 'kb-lp-quote' }) });
  }

  // 列表 marker：无序 → •
  const li = /^(\s*)([-*+])\s+/.exec(text);
  if (li) {
    out.push({
      from: from + li[1].length,
      to: from + li[1].length + 1,
      deco: Decoration.replace({ widget: new BulletWidget() }),
    });
  }

  // 行内样式 + wikilink
  for (const m of text.matchAll(INLINE_RE)) {
    const mFrom = from + (m.index ?? 0);
    const mTo = mFrom + m[0].length;
    if (m[1]) {
      // wikilink → 芯片
      const ref = parseWikiLinks(m[1])[0];
      if (!ref) continue;
      const dangling = !resolveWikiTarget(ref.target, props.candidates ?? []);
      out.push({
        from: mFrom,
        to: mTo,
        deco: Decoration.replace({
          widget: new WikiLinkWidget(wikiLinkLabel(ref), ref.target, ref.heading, dangling),
        }),
      });
    } else if (m[2]) {
      // bold：内容加粗，标记淡化
      out.push({ from: mFrom + 2, to: mTo - 2, deco: Decoration.mark({ class: 'kb-lp-bold' }) });
      out.push({ from: mFrom, to: mFrom + 2, deco: markDim });
      out.push({ from: mTo - 2, to: mTo, deco: markDim });
    } else if (m[4]) {
      out.push({ from: mFrom + 1, to: mTo - 1, deco: Decoration.mark({ class: 'kb-lp-italic' }) });
      out.push({ from: mFrom, to: mFrom + 1, deco: markDim });
      out.push({ from: mTo - 1, to: mTo, deco: markDim });
    } else if (m[6]) {
      out.push({ from: mFrom + 2, to: mTo - 2, deco: Decoration.mark({ class: 'kb-lp-strike' }) });
      out.push({ from: mFrom, to: mFrom + 2, deco: markDim });
      out.push({ from: mTo - 2, to: mTo, deco: markDim });
    } else if (m[8]) {
      out.push({ from: mFrom, to: mTo, deco: Decoration.mark({ class: 'kb-lp-code' }) });
    }
  }
}

class BulletWidget extends WidgetType {
  eq(): boolean {
    return true;
  }
  toDOM(): HTMLElement {
    const el = document.createElement('span');
    el.className = 'kb-lp-bullet';
    el.textContent = '•';
    return el;
  }
}

const livePreview = ViewPlugin.fromClass(
  class {
    decorations: DecorationSet;
    constructor(v: EditorView) {
      this.decorations = this.build(v);
    }
    update(u: ViewUpdate) {
      if (u.docChanged || u.selectionSet || u.viewportChanged) {
        this.decorations = this.build(u.view);
      }
    }
    build(v: EditorView): DecorationSet {
      const items: DecoItem[] = [];
      const cursorLines = cursorLineSet(v);
      const codeLines = codeLineSet(v);
      for (const vr of v.visibleRanges) {
        let line = v.state.doc.lineAt(vr.from);
        for (;;) {
          if (!cursorLines.has(line.number)) {
            collectLineDecos(v, line, codeLines, items);
          }
          if (line.to >= vr.to || line.number >= v.state.doc.lines) break;
          line = v.state.doc.line(line.number + 1);
        }
      }
      // RangeSetBuilder 要求按 from 升序：先排序再一次性 add
      items.sort((a, b) => a.from - b.from || a.to - b.to);
      const builder = new RangeSetBuilder<Decoration>();
      for (const it of items) builder.add(it.from, it.to, it.deco);
      return builder.finish();
    }
  },
  { decorations: (v) => v.decorations },
);

// ---------- 深空主题 ----------

const kbTheme = EditorView.theme(
  {
    '&': {
      backgroundColor: 'transparent',
      color: 'var(--kb-text-primary)',
      fontSize: '14px',
      height: '100%',
    },
    '.cm-scroller': {
      fontFamily: "'JetBrains Mono', 'Fira Code', Consolas, monospace",
      lineHeight: '1.75',
    },
    '.cm-content': { padding: '18px 22px', caretColor: 'var(--kb-accent-cyan)' },
    '.cm-cursor': { borderLeftColor: 'var(--kb-accent-cyan)' },
    '&.cm-focused': { outline: 'none' },
    '.cm-selectionBackground, &.cm-focused .cm-selectionBackground': {
      backgroundColor: 'rgba(var(--hud-sky-rgb), 0.15)',
    },
    '.cm-tooltip': {
      background: 'var(--kb-bg-deep)',
      border: '1px solid var(--kb-glass-border)',
      color: 'var(--kb-text-primary)',
    },
    '.cm-tooltip-autocomplete ul li[aria-selected]': {
      background: 'rgba(var(--hud-sky-rgb), 0.15)',
      color: 'var(--kb-text-primary)',
    },
    // Live Preview 样式
    '.kb-lp-mark': { opacity: '0.35' },
    '.kb-lp-bold': { fontWeight: '700' },
    '.kb-lp-italic': { fontStyle: 'italic' },
    '.kb-lp-strike': { textDecoration: 'line-through' },
    '.kb-lp-code': {
      background: 'rgba(var(--hud-sky-rgb), 0.08)',
      borderRadius: '4px',
      padding: '1px 4px',
    },
    '.kb-lp-codeblock': { background: 'rgba(var(--hud-sky-rgb), 0.05)' },
    '.kb-lp-quote': {
      borderLeft: '3px solid var(--kb-accent-cyan)',
      paddingLeft: '10px',
      color: 'var(--kb-text-dim)',
    },
    '.kb-lp-h1': { fontSize: '1.6em', fontWeight: '700', color: 'var(--kb-accent-cyan)' },
    '.kb-lp-h2': { fontSize: '1.4em', fontWeight: '700', color: 'var(--kb-accent-cyan)' },
    '.kb-lp-h3': { fontSize: '1.25em', fontWeight: '600' },
    '.kb-lp-h4': { fontSize: '1.15em', fontWeight: '600' },
    '.kb-lp-h5': { fontSize: '1.08em', fontWeight: '600' },
    '.kb-lp-h6': { fontSize: '1.02em', fontWeight: '600', color: 'var(--kb-text-dim)' },
    '.kb-lp-bullet': { color: 'var(--kb-accent-cyan)' },
    // U3 wikilink 芯片（研究 F2）：accent 10% 底 + 6px 圆角；hover 底色升 20% + 微光
    '.kb-wikilink': {
      display: 'inline-block',
      padding: '1px 7px',
      borderRadius: '6px',
      background: 'color-mix(in srgb, var(--kb-accent-cyan) 10%, transparent)',
      border: '1px solid color-mix(in srgb, var(--kb-accent-cyan) 22%, transparent)',
      color: 'var(--kb-accent-cyan)',
      cursor: 'pointer',
      transition: 'background 150ms ease-out, border-color 150ms ease-out, box-shadow 150ms ease-out',
    },
    '.kb-wikilink:hover': {
      background: 'color-mix(in srgb, var(--kb-accent-cyan) 20%, transparent)',
      borderColor: 'color-mix(in srgb, var(--kb-accent-cyan) 38%, transparent)',
      boxShadow: '0 0 12px color-mix(in srgb, var(--kb-accent-cyan) 25%, transparent)',
    },
    // 断链降级：虚线边 + 降透明度，与可解析链拉开视觉层级
    '.kb-wikilink--dangling': {
      color: 'var(--kb-text-faint)',
      border: '1px dashed color-mix(in srgb, var(--kb-text-dim) 45%, transparent)',
      background: 'color-mix(in srgb, var(--kb-text-dim) 8%, transparent)',
      opacity: '0.6',
    },
    '.kb-wikilink--dangling:hover': {
      background: 'color-mix(in srgb, var(--kb-text-dim) 14%, transparent)',
      borderColor: 'color-mix(in srgb, var(--kb-text-dim) 60%, transparent)',
      boxShadow: 'none',
      opacity: '0.8',
    },
  },
  { dark: true },
);

const kbHighlight = HighlightStyle.define([
  { tag: tags.keyword, color: '#9d6bff' },
  { tag: tags.string, color: '#7ee0a3' },
  { tag: tags.comment, color: '#5a6a85', fontStyle: 'italic' },
  { tag: tags.link, color: '#4fd8ff' },
  { tag: tags.monospace, color: '#7ee0a3' },
]);

// ---------- 装配 ----------

function buildExtensions(): Extension[] {
  const exts: Extension[] = [
    history(),
    keymap.of([
      {
        key: 'Mod-s',
        preventDefault: true,
        run: () => {
          // C6：保存前 flush 挂起的写回，保证 CAS 保存读到最新文本。
          flushContentUpdate();
          emit('save');
          return true;
        },
      },
      ...defaultKeymap,
      ...historyKeymap,
    ]),
    markdown(),
    syntaxHighlighting(kbHighlight),
    closeBrackets(),
    autocompletion({
      override: [
        wikiLinkCompletionSource(
          () => props.candidates ?? [],
          (target) => props.getHeadings?.(target) ?? [],
          () => props.linkRecencyRank ?? new Map(),
          (target) => emit('pick-link', target),
        ),
      ],
      activateOnTyping: true,
      maxRenderedOptions: 20,
    }),
    kbTheme,
    livePreview,
    EditorView.lineWrapping,
    EditorView.updateListener.of((u: ViewUpdate) => {
      if (u.docChanged) queueContentUpdate(u.state.doc.toString());
    }),
  ];
  if (props.readOnly) {
    exts.push(EditorState.readOnly.of(true), EditorView.editable.of(false));
  }
  return exts;
}

onMounted(() => {
  if (!host.value) return;
  view = new EditorView({
    state: EditorState.create({ doc: props.content, extensions: buildExtensions() }),
    parent: host.value,
  });
});

onBeforeUnmount(() => {
  // 闪烁定时器若在卸载后触发，会对已销毁 DOM 做 classList 操作——先清掉。
  if (flashTimer) clearTimeout(flashTimer);
  view?.destroy();
  view = null;
});

/** 供右栏大纲面板滚动定位（SP2-5）：按文档偏移选区 + scrollIntoView。 */
function scrollToOffset(offset: number) {
  if (!view) return;
  const pos = Math.min(Math.max(0, offset), view.state.doc.length);
  view.dispatch({ selection: { anchor: pos }, effects: EditorView.scrollIntoView(pos, { y: 'start' }) });
  view.focus();
}

/** 二轮复核 F9：只滚动、不动选区/不抢焦点的被动定位。引用点击是「读」意图——
 *  锚点失效兜底若复用 scrollToOffset，编辑态 tab 会把 caret 落到文档头并 focus()，
 *  用户随后的按键直接写进正文。 */
function scrollToOffsetPassive(offset: number) {
  if (!view) return;
  const pos = Math.min(Math.max(0, offset), view.state.doc.length);
  view.dispatch({ effects: EditorView.scrollIntoView(pos, { y: 'start' }) });
}

/** G-17 引用锚定：与 scrollToOffset 同定位，叠加块级闪烁（引用现场直感）。 */
let flashTimer: ReturnType<typeof setTimeout> | undefined;
let flashEl: Element | null = null;
function scrollToOffsetExact(offset: number) {
  if (!view) return;
  scrollToOffset(offset);
  const pos = Math.min(Math.max(0, offset), view.state.doc.length);
  try {
    const node = view.domAtPos(pos).node;
    const el = node instanceof Element ? node : (node?.parentElement ?? null);
    if (!el) return;
    const block = el.closest('h1,h2,h3,h4,h5,h6,p,li,blockquote,pre,table') ?? el.closest('.cm-line');
    if (!block) return;
    // 二轮复核 F11：先卸下上一块的闪烁 class 再放新块——cancel 定时器不清
    // 旧 class 会永久残留，同块二次点击 classList.add 变成 no-op 无法重闪。
    // 同块重闪时 remove/add 无样式变化中断，显式 reflow 让动画重新起播。
    if (flashEl) flashEl.classList.remove('kb-cite-flash');
    void block.clientWidth; // 强制 reflow：同块重点击时动画可重新触发
    block.classList.add('kb-cite-flash');
    flashEl = block;
    if (flashTimer) clearTimeout(flashTimer);
    flashTimer = setTimeout(() => {
      block.classList.remove('kb-cite-flash');
      if (flashEl === block) flashEl = null;
    }, 1400);
  } catch {
    // domAtPos 在跨节点越界时可能抛错——定位仍成功，仅丢失闪烁，静默降级。
  }
}

/** 可视化编辑工具栏操作（插入/包裹选区、块前缀、撤销/重做）。 */
export type NoteFormatAction =
  | 'h1'
  | 'h2'
  | 'h3'
  | 'bold'
  | 'italic'
  | 'strike'
  | 'code'
  | 'codeblock'
  | 'quote'
  | 'ul'
  | 'ol'
  | 'task'
  | 'table'
  | 'link'
  | 'hr'
  | 'undo'
  | 'redo';

function applyFormat(action: NoteFormatAction) {
  if (!view || props.readOnly) return;
  if (action === 'undo') {
    undo(view);
    view.focus();
    return;
  }
  if (action === 'redo') {
    redo(view);
    view.focus();
    return;
  }
  const { state } = view;
  const sel = state.selection.main;
  const selected = state.sliceDoc(sel.from, sel.to);

  const wrap = (before: string, after: string, placeholder: string) => {
    const inner = selected || placeholder;
    const insert = `${before}${inner}${after}`;
    const anchor = sel.from + before.length;
    view!.dispatch({
      changes: { from: sel.from, to: sel.to, insert },
      selection: { anchor, head: anchor + inner.length },
    });
  };

  const prefixLines = (prefix: string) => {
    const fromLine = state.doc.lineAt(sel.from);
    const toLine = state.doc.lineAt(sel.to);
    const changes: Array<{ from: number; to: number; insert: string }> = [];
    for (let ln = fromLine.number; ln <= toLine.number; ln++) {
      const line = state.doc.line(ln);
      const p = prefix === '1. ' ? `${ln - fromLine.number + 1}. ` : prefix;
      changes.push({ from: line.from, to: line.from, insert: p });
    }
    view!.dispatch({ changes });
  };

  switch (action) {
    case 'h1':
      prefixLines('# ');
      break;
    case 'h2':
      prefixLines('## ');
      break;
    case 'h3':
      prefixLines('### ');
      break;
    case 'bold':
      wrap('**', '**', t('library.editor.bold'));
      break;
    case 'italic':
      wrap('*', '*', t('library.editor.italic'));
      break;
    case 'strike':
      wrap('~~', '~~', t('library.editor.strike'));
      break;
    case 'code':
      wrap('`', '`', 'code');
      break;
    case 'codeblock':
      wrap('\n```\n', '\n```\n', '// code');
      break;
    case 'quote':
      prefixLines('> ');
      break;
    case 'ul':
      prefixLines('- ');
      break;
    case 'ol':
      prefixLines('1. ');
      break;
    case 'task':
      prefixLines('- [ ] ');
      break;
    case 'link':
      wrap('[', '](https://)', t('library.editor.link'));
      break;
    case 'table': {
      const tpl = '\n| Col 1 | Col 2 | Col 3 |\n| --- | --- | --- |\n| ... | ... | ... |\n';
      view.dispatch({
        changes: { from: sel.from, to: sel.to, insert: tpl },
        selection: { anchor: sel.from + tpl.length },
      });
      break;
    }
    case 'hr': {
      const tpl = '\n---\n';
      view.dispatch({
        changes: { from: sel.from, to: sel.to, insert: tpl },
        selection: { anchor: sel.from + tpl.length },
      });
      break;
    }
  }
  view.focus();
}

function getScrollElement(): HTMLElement | null {
  return view?.scrollDOM ?? null;
}

/** 返回当前编辑器视口顶部对应的 1-based 精确行号（含行内小数进度，用于分屏预览精准对齐）。 */
function getTopVisibleLine(): number {
  if (!view) return 1;
  const top = view.scrollDOM.scrollTop;
  const block = view.lineBlockAtHeight(top);
  const line = view.state.doc.lineAt(block.from);
  const frac = block.height > 0 ? Math.min(1, Math.max(0, (top - block.top) / block.height)) : 0;
  return line.number + frac;
}

/** 将编辑器滚动到指定 1-based 行号（含小数进度）对齐视口顶部。 */
function scrollToLine(targetLine: number) {
  if (!view) return;
  const maxLine = view.state.doc.lines;
  const clamped = Math.min(maxLine, Math.max(1, targetLine));
  const ln = Math.floor(clamped);
  const frac = clamped - ln;
  const lineInfo = view.state.doc.line(ln);
  const block = view.lineBlockAt(lineInfo.from);
  view.scrollDOM.scrollTop = Math.max(0, Math.round(block.top + frac * block.height));
}

defineExpose({
  scrollToOffset,
  scrollToOffsetPassive,
  scrollToOffsetExact,
  flushPendingContent: flushContentUpdate,
  applyFormat,
  getScrollElement,
  getTopVisibleLine,
  scrollToLine,
});
</script>

<style lang="sass" scoped>
.kb-note-editor
  flex: 1
  min-height: 0
  height: 100%

  :deep(.cm-editor)
    height: 100%

  // G-17 引用锚定：跳转后块级闪烁（与 NotePreview .kb-flash 同款脉冲）。
  :deep(.kb-cite-flash)
    animation: kb-cite-pulse 1.2s ease-out
    border-radius: 6px

@keyframes kb-cite-pulse
  0%
    background: color-mix(in srgb, var(--kb-accent-cyan) 30%, transparent)
  100%
    background: transparent
</style>
