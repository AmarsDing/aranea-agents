import { describe, expect, it } from 'vitest';
import { entryScriptOf, isNewVersion } from '../appVersionWatch';

const html = (src: string) =>
  `<!doctype html><html><head><script type="module" crossorigin src="${src}"></script></head><body></body></html>`;

describe('appVersionWatch', () => {
  it('从 index.html 取入口模块脚本', () => {
    expect(entryScriptOf(html('/assets/index-AbC123.js'))).toBe('/assets/index-AbC123.js');
    expect(entryScriptOf('<script src="/assets/index-x.js" type="module"></script>')).toBe('/assets/index-x.js');
    expect(entryScriptOf('<script type=module crossorigin src=/assets/index-u.js></script>')).toBe(
      '/assets/index-u.js',
    );
    expect(entryScriptOf('<script src=/x.js></script><html></html>')).toBe('');
  });

  it('入口脚本不同才算新版本；取不到任一方不提示', () => {
    expect(isNewVersion('/assets/index-old.js', '/assets/index-new.js')).toBe(true);
    expect(isNewVersion('/assets/index-same.js', '/assets/index-same.js')).toBe(false);
    expect(isNewVersion('', '/assets/index-new.js')).toBe(false);
    expect(isNewVersion('/assets/index-old.js', '')).toBe(false);
  });

  it('绝对地址与相对地址按路径比较', () => {
    expect(isNewVersion('http://127.0.0.1:9402/assets/index-a.js', '/assets/index-a.js')).toBe(false);
  });
});
