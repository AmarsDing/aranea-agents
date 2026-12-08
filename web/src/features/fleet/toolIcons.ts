/** 工具的官方图标（public/coding-tools/tool-<id>.*）；没有的返回空串，页面用首字母占位。 */
const TOOL_ICON_EXT: Record<string, string> = {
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
  amp: 'png',
  opencode: 'png',
  kimi: 'ico',
  droid: 'ico',
};
export function toolIcon(id: string): string {
  const ext = TOOL_ICON_EXT[id];
  return ext ? `coding-tools/tool-${id}.${ext}` : '';
}
