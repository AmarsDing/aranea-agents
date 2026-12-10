/**
 * 分层拓扑的配色：全部从皮肤令牌（--nt-*）读，这里不写色值。
 * 颜色分工沿用蓝图皮肤的约定：冰青 = 当前对象，淡紫 = 模型产出的内容（实体），
 * 钢蓝 = 数据（主题和平面），青绿 = 运行中（检索路径），琥珀 / 红 = 要人处理。
 */
import type { TopoPalette } from './draw';

/** 文档类型色位依次取哪些令牌（顺序对应 draw.ts 的 KNOWN_TYPES）。 */
export const TYPE_SLOT_TOKENS = [
  '--nt-line-2',
  '--nt-line-1',
  '--nt-line-4',
  '--nt-line-5',
  '--nt-line-3',
  '--nt-info',
  '--nt-run',
] as const;

export function readTopoPalette(el: Element): TopoPalette {
  const cs = getComputedStyle(el);
  // 令牌缺失时退回元素自己的文字色：至少看得见，也不用在这里写死颜色。
  const fallback = cs.color || 'currentColor';
  const v = (name: string) => cs.getPropertyValue(name).trim() || fallback;
  return {
    types: TYPE_SLOT_TOKENS.map(v),
    other: v('--nt-text-3'),
    ent: v('--nt-ai'),
    topic: v('--nt-accent-2'),
    plane: v('--nt-accent-2'),
    link: v('--nt-info'),
    trace: v('--nt-run'),
    accent: v('--nt-accent'),
    warn: v('--nt-warn'),
    danger: v('--nt-danger'),
    info: v('--nt-info'),
    text0: v('--nt-text-0'),
    text1: v('--nt-text-1'),
    text3: v('--nt-text-3'),
    bg: v('--nt-bg-0'),
    heat0: v('--nt-bg-3'),
    font: cs.getPropertyValue('--nt-font-sans').trim() || cs.fontFamily || 'sans-serif',
    mono: cs.getPropertyValue('--nt-font-mono').trim() || 'monospace',
  };
}
