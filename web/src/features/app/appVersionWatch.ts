// 发版后提示刷新（对话页检查报告 §7.3 O6 / §7.5 第五步，2026-12-08）
//
// 前后端重新部署后，已经打开的页面仍在跑旧脚本，不刷新就看不到修复，容易被当成
// 「改了没效果」。这里比较入口脚本：启动时页面加载的 /assets/index-*.js 与线上
// index.html 里引用的是否相同，不同就提示刷新。index.html 由 nginx 以 no-store
// 下发（web/nginx.conf），构建产物文件名带内容 hash。
import { Notify } from 'quasar';

const SCRIPT_TAG = /<script\b[^>]*>/gi;

/** 取标签里某个属性的值；值可能带双引号、单引号，或不带引号（HTML 压缩会去掉引号） */
function attrOf(tag: string, name: string): string {
  const m = new RegExp(`\\b${name}=(?:"([^"]*)"|'([^']*)'|([^\\s>]+))`, 'i').exec(tag);
  return (m && (m[1] ?? m[2] ?? m[3])) || '';
}

/** 从 index.html 文本里取入口模块脚本地址 */
export function entryScriptOf(html: string): string {
  for (const m of html.matchAll(SCRIPT_TAG)) {
    const tag = m[0];
    const src = attrOf(tag, 'src');
    if (src && attrOf(tag, 'type').toLowerCase() === 'module') return src;
  }
  return '';
}

/** 当前页面实际加载的入口脚本地址（路径部分） */
export function loadedEntryScript(doc: Document = document): string {
  const el = doc.querySelector<HTMLScriptElement>('script[type="module"][src]');
  if (!el) return '';
  try {
    return new URL(el.src, doc.baseURI).pathname;
  } catch {
    return el.getAttribute('src') ?? '';
  }
}

const pathOf = (src: string) => {
  try {
    return new URL(src, 'http://x').pathname;
  } catch {
    return src;
  }
};

/** 线上入口与已加载入口都取得到且不同 → 有新版本 */
export function isNewVersion(loaded: string, latest: string): boolean {
  return Boolean(loaded && latest && pathOf(loaded) !== pathOf(latest));
}

const CHECK_EVERY_MS = 10 * 60_000;
const MIN_GAP_MS = 60_000;

export interface VersionWatchLabels {
  message: string;
  reload: string;
}

/** 启动监听：切回页面时（至少隔 1 分钟）和每 10 分钟检查一次；发现新版本只提示一次 */
export function startAppVersionWatch(labels: () => VersionWatchLabels): () => void {
  const loaded = loadedEntryScript();
  if (!loaded) return () => undefined;
  let lastCheck = 0;
  let notified = false;
  let stopped = false;

  async function check() {
    if (stopped || notified) return;
    const now = Date.now();
    if (now - lastCheck < MIN_GAP_MS) return;
    lastCheck = now;
    try {
      const resp = await fetch('/index.html', { cache: 'no-store' });
      if (!resp.ok) return;
      const latest = entryScriptOf(await resp.text());
      if (!isNewVersion(loaded, latest) || notified || stopped) return;
      notified = true;
      const l = labels();
      Notify.create({
        type: 'info',
        message: l.message,
        timeout: 0,
        actions: [
          { label: l.reload, color: 'white', handler: () => window.location.reload() },
          { icon: 'close', color: 'white', round: true, handler: () => undefined },
        ],
      });
    } catch {
      // 离线或后端重启中：下次再查
    }
  }

  const onVisible = () => {
    if (!document.hidden) void check();
  };
  document.addEventListener('visibilitychange', onVisible);
  // 隐藏的标签页不轮询，切回时由 visibilitychange 补查
  const timer = setInterval(() => {
    if (!document.hidden) void check();
  }, CHECK_EVERY_MS);
  return () => {
    stopped = true;
    document.removeEventListener('visibilitychange', onVisible);
    clearInterval(timer);
  };
}
