import { describe, expect, it } from 'vitest';
import {
  appMonogram,
  extractDroppedWebUrl,
  fallbackNameFromUrl,
  formatAppSubtitle,
  shouldReadShortcutContent,
} from '../appsHelper';

describe('appsHelper', () => {
  it('decides when to read shortcut bytes vs pass filename only', () => {
    expect(shouldReadShortcutContent({ name: 'WeChat.lnk', size: 2048 })).toBe(true);
    expect(shouldReadShortcutContent({ name: 'GitHub.URL', size: 120 })).toBe(true);
    // 可执行文件不读取二进制内容，由后端按文件名定位
    expect(shouldReadShortcutContent({ name: 'Code.exe', size: 95_000_000 })).toBe(false);
    expect(shouldReadShortcutContent({ name: 'huge.lnk', size: 5 * 1024 * 1024 })).toBe(false);
    expect(shouldReadShortcutContent({ name: 'empty.lnk', size: 0 })).toBe(false);
  });

  it('extracts http/https URLs from dropped DataTransfer text safely', () => {
    expect(extractDroppedWebUrl('# comment\r\nhttps://github.com/openai\r\n', '')).toBe('https://github.com/openai');
    expect(extractDroppedWebUrl('', 'http://localhost:8080/dashboard')).toBe('http://localhost:8080/dashboard');
    expect(extractDroppedWebUrl('javascript:alert(1)', 'ftp://example.com')).toBe('');
  });

  it('formats subtitle for web and desktop app cards', () => {
    expect(formatAppSubtitle({ kind: 'web', url: 'https://docs.github.com/en/get-started', target_path: '' })).toBe(
      'docs.github.com',
    );
    expect(
      formatAppSubtitle({
        kind: 'desktop',
        url: '',
        target_path: 'C:\\Program Files\\Tencent\\WeChat\\WeChat.exe',
      }),
    ).toBe('WeChat.exe');
    expect(
      formatAppSubtitle({
        kind: 'desktop',
        url: '',
        target_path: '/usr/bin/code',
      }),
    ).toBe('code');
  });

  it('derives fallback name and monogram cleanly', () => {
    expect(fallbackNameFromUrl('https://www.feishu.cn/drive')).toBe('feishu.cn');
    expect(appMonogram('微信')).toBe('微');
    expect(appMonogram('github')).toBe('G');
    expect(appMonogram('')).toBe('?');
  });
});
