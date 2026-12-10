/** 工具的官方图标（public/coding-tools/tool-<id>.*）；优先使用预设自定义 iconUrl，没有的返回空串，页面用首字母占位。 */
const TOOL_ICON_EXT: Record<string, string> = {
  antigravity: 'svg',
  agy: 'svg',
  claude: 'svg',
  codex: 'svg',
  gemini: 'svg',
  cursor: 'svg',
  copilot: 'svg',
  qwen: 'svg',
  codebuddy: 'svg',
  qoder: 'svg',
  grok: 'png',
  trae: 'png',
  doubao: 'png',
  deepseek: 'svg',
  dsh: 'svg',
  amp: 'png',
  opencode: 'png',
  kimi: 'ico',
  droid: 'ico',
};

const TOOL_ICON_ALIAS: Record<string, string> = {
  agy: 'antigravity',
  dsh: 'deepseek',
  claude_code: 'claude',
  workbuddy: 'codebuddy',
};

export function toolIcon(id: string, customIconUrl?: string): string {
  const custom = (customIconUrl ?? '').trim();
  if (custom) return custom;
  const clean = id.trim().toLowerCase().replace(/^(fleet:|cli[_:-])/, '');
  const canonical = TOOL_ICON_ALIAS[clean] ?? clean;
  const ext = TOOL_ICON_EXT[canonical];
  return ext ? `coding-tools/tool-${canonical}.${ext}` : '';
}
