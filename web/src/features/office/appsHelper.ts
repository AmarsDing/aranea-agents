import type { OfficeAppRow } from './types';

export const MAX_SHORTCUT_UPLOAD_BYTES = 2 * 1024 * 1024; // 2 MB

const SHORTCUT_UPLOAD_EXTS = new Set(['.lnk', '.url']);

export function getFileExtension(name: string): string {
  const trimmed = name.trim();
  const dot = trimmed.lastIndexOf('.');
  if (dot <= 0) return '';
  return trimmed.slice(dot).toLowerCase();
}

/**
 * 判断拖入文件是否应读取字节上传：
 * - `.lnk` / `.url` 快捷方式体积小且内含目标路径/URL，应读取内容上传解析；
 * - `.exe` 等可执行文件体积大，不读取二进制，只传文件名交由宿主机后端定位路径并提取图标。
 */
export function shouldReadShortcutContent(file: { name: string; size: number }): boolean {
  const ext = getFileExtension(file.name);
  return SHORTCUT_UPLOAD_EXTS.has(ext) && file.size > 0 && file.size <= MAX_SHORTCUT_UPLOAD_BYTES;
}

/** 从拖放的 DataTransfer 文本中提取第一个 http/https URL。 */
export function extractDroppedWebUrl(uriList: string, plainText: string): string {
  for (const raw of [uriList, plainText]) {
    const lines = raw
      .split(/\r?\n/)
      .map((l) => l.trim())
      .filter((l) => l && !l.startsWith('#'));
    for (const line of lines) {
      try {
        const u = new URL(line);
        if (u.protocol === 'http:' || u.protocol === 'https:') {
          return u.toString();
        }
      } catch {
        // ignore non-URL lines
      }
    }
  }
  return '';
}

/** 卡片副标题：网页应用显示主机名，本机应用显示可执行文件名。 */
export function formatAppSubtitle(app: Pick<OfficeAppRow, 'kind' | 'url' | 'target_path'>): string {
  if (app.kind === 'desktop') {
    const p = app.target_path.trim();
    if (!p) return '';
    const idx = Math.max(p.lastIndexOf('\\'), p.lastIndexOf('/'));
    return idx >= 0 ? p.slice(idx + 1) : p;
  }
  const raw = app.url.trim();
  if (!raw) return '';
  try {
    const u = new URL(raw);
    return u.host;
  } catch {
    return raw;
  }
}

/** 从 URL 推导默认展示名称（抓不到网页 <title> 时兜底）。 */
export function fallbackNameFromUrl(rawUrl: string): string {
  try {
    const u = new URL(rawUrl);
    return u.hostname.replace(/^www\./i, '') || rawUrl;
  } catch {
    return rawUrl;
  }
}

/** 卡片缺失真实图标时取 1 个可读首字母/汉字作为图标座占位。 */
export function appMonogram(name: string): string {
  const s = name.trim();
  if (!s) return '?';
  return Array.from(s)[0]!.toUpperCase();
}

/** 判断拖入的是否包含可识别文件或网页链接。 */
export function hasDroppablePayload(dt: DataTransfer | null): boolean {
  if (!dt) return false;
  if (dt.files && dt.files.length > 0) return true;
  const types = Array.from(dt.types ?? []);
  return types.includes('Files') || types.includes('text/uri-list') || types.includes('text/plain');
}

/** 判断网页应用是否需要经宿主机独立 Chrome/Edge 窗口携带登录态打开。 */
export function usesManagedWebBrowser(app: Pick<OfficeAppRow, 'kind' | 'persist_session' | 'auth_mode'>): boolean {
  if (app.kind !== 'web') return false;
  return Boolean(app.persist_session || (app.auth_mode && app.auth_mode !== 'none'));
}

/** 拦截非文本输入区的浏览器原生右键菜单（AGENTS.md §6 第 18 条）。 */
export function isEditableContextTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false;
  const tag = target.tagName;
  if (tag === 'INPUT' || tag === 'TEXTAREA') return true;
  return target.isContentEditable || Boolean(target.closest('input, textarea, [contenteditable="true"]'));
}
