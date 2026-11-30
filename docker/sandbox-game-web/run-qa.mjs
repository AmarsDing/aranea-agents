import http from 'node:http';
import { promises as fs } from 'node:fs';
import path from 'node:path';
import { pathToFileURL } from 'node:url';
import { constants as zlibConstants, crc32, deflateRawSync } from 'node:zlib';

export const DEFAULT_OPTIONS = Object.freeze({
  root: '/tmp/game-web-project',
  entry: 'index.html',
  out: '/workspace/out/game-web-qa.zip',
});

export const QA_VIEWPORTS = Object.freeze([
  Object.freeze({ name: 'desktop', width: 1280, height: 720 }),
  Object.freeze({ name: 'mobile', width: 390, height: 844 }),
]);

const NETWORK_IDLE_TIMEOUT_MS = 15_000;
const SCREENSHOT_TIMEOUT_MS = 15_000;
const JPEG_QUALITY = 65;
const MAX_ARCHIVE_BYTES = 9 * 1024 * 1024;
const MAX_ERRORS_PER_KIND = 200;
const MAX_ERROR_TEXT = 4_000;
const FIXED_ZIP_TIME = 0;
const FIXED_ZIP_DATE = 0x0021; // 1980-01-01 00:00:00
const ZIP_UTF8_FLAG = 0x0800;
const ZIP_FILE_MODE = 0o100644;

const ERROR_CATEGORIES = Object.freeze([
  'console_errors',
  'page_errors',
  'network_errors',
  'blocked_requests',
]);

const CONTENT_TYPES = Object.freeze({
  '.html': 'text/html; charset=utf-8',
  '.htm': 'text/html; charset=utf-8',
  '.js': 'text/javascript; charset=utf-8',
  '.mjs': 'text/javascript; charset=utf-8',
  '.css': 'text/css; charset=utf-8',
  '.json': 'application/json; charset=utf-8',
  '.map': 'application/json; charset=utf-8',
  '.txt': 'text/plain; charset=utf-8',
  '.xml': 'application/xml; charset=utf-8',
  '.svg': 'image/svg+xml',
  '.png': 'image/png',
  '.jpg': 'image/jpeg',
  '.jpeg': 'image/jpeg',
  '.gif': 'image/gif',
  '.webp': 'image/webp',
  '.avif': 'image/avif',
  '.ico': 'image/x-icon',
  '.wasm': 'application/wasm',
  '.mp3': 'audio/mpeg',
  '.wav': 'audio/wav',
  '.ogg': 'audio/ogg',
  '.mp4': 'video/mp4',
  '.webm': 'video/webm',
  '.woff': 'font/woff',
  '.woff2': 'font/woff2',
  '.ttf': 'font/ttf',
  '.otf': 'font/otf',
});

class QaError extends Error {
  constructor(message) {
    super(message);
    this.name = 'QaError';
  }
}

function toPosixPath(value) {
  return String(value).replace(/\\/g, '/');
}

function isPathInside(root, candidate) {
  const relative = path.relative(root, candidate);
  return relative === '' || (
    relative !== '..'
    && !relative.startsWith(`..${path.sep}`)
    && !path.isAbsolute(relative)
  );
}

function assertEntryName(entry) {
  if (typeof entry !== 'string' || entry.length === 0 || entry.includes('\0')) {
    throw new QaError('entry must be a non-empty relative file path');
  }
  if (
    path.posix.isAbsolute(entry)
    || path.win32.isAbsolute(entry)
    || /^[A-Za-z]:/.test(entry)
    || entry.split(/[\\/]/).includes('..')
  ) {
    throw new QaError('entry must be a relative path without parent traversal');
  }
}

export async function resolveProjectTarget(rootValue, entryValue) {
  if (typeof rootValue !== 'string' || rootValue.length === 0) {
    throw new QaError('root must be a non-empty directory path');
  }
  assertEntryName(entryValue);

  let root;
  try {
    root = await fs.realpath(path.resolve(rootValue));
  } catch {
    throw new QaError('root does not exist or cannot be resolved');
  }
  let rootStat;
  try {
    rootStat = await fs.stat(root);
  } catch {
    throw new QaError('root directory cannot be inspected');
  }
  if (!rootStat.isDirectory()) {
    throw new QaError('root must be a directory');
  }

  const normalizedEntry = entryValue
    .split(/[\\/]/)
    .filter((segment) => segment !== '' && segment !== '.')
    .join(path.sep);
  if (normalizedEntry.length === 0) {
    throw new QaError('entry must name a regular file');
  }

  const candidate = path.resolve(root, normalizedEntry);
  if (!isPathInside(root, candidate)) {
    throw new QaError('entry resolves outside root');
  }

  let entry;
  try {
    entry = await fs.realpath(candidate);
  } catch {
    throw new QaError('entry does not exist or cannot be resolved');
  }
  if (!isPathInside(root, entry)) {
    throw new QaError('entry symlink resolves outside root');
  }

  let entryStat;
  try {
    entryStat = await fs.stat(entry);
  } catch {
    throw new QaError('entry cannot be inspected');
  }
  if (!entryStat.isFile()) {
    throw new QaError('entry must be a regular file');
  }

  return {
    root,
    entry,
    relativeEntry: toPosixPath(path.relative(root, entry)),
  };
}

function sendResponse(response, status, body, headers = {}) {
  const payload = Buffer.isBuffer(body) ? body : Buffer.from(body);
  response.writeHead(status, {
    'Content-Length': payload.length,
    'Cache-Control': 'no-store',
    'X-Content-Type-Options': 'nosniff',
    'Referrer-Policy': 'no-referrer',
    ...headers,
  });
  response.end(payload);
}

async function serveStaticRequest(request, response, root, entry) {
  if (request.method !== 'GET' && request.method !== 'HEAD') {
    sendResponse(response, 405, 'Method Not Allowed', { Allow: 'GET, HEAD' });
    return;
  }

  let pathname;
  try {
    pathname = decodeURIComponent(new URL(request.url ?? '/', 'http://127.0.0.1').pathname);
  } catch {
    sendResponse(response, 404, 'Not Found');
    return;
  }
  // Backslashes are not URL path separators in the generated URLs. Rejecting
  // them also prevents platform-dependent traversal if this helper is reused.
  if (!pathname.startsWith('/') || pathname.includes('\\') || pathname.includes('\0')) {
    sendResponse(response, 404, 'Not Found');
    return;
  }

  const requestedRelative = pathname === '/'
    ? path.relative(root, entry)
    : pathname.replace(/^\/+/, '');
  const candidate = path.resolve(root, requestedRelative);
  if (!isPathInside(root, candidate)) {
    sendResponse(response, 404, 'Not Found');
    return;
  }

  let resolved;
  try {
    resolved = await fs.realpath(candidate);
  } catch {
    sendResponse(response, 404, 'Not Found');
    return;
  }
  if (!isPathInside(root, resolved)) {
    sendResponse(response, 404, 'Not Found');
    return;
  }

  let fileStat;
  try {
    fileStat = await fs.stat(resolved);
  } catch {
    sendResponse(response, 404, 'Not Found');
    return;
  }
  // Directories deliberately return 404; this server never generates listings.
  if (!fileStat.isFile()) {
    sendResponse(response, 404, 'Not Found');
    return;
  }

  let data;
  try {
    data = await fs.readFile(resolved);
  } catch {
    sendStaticError(response);
    return;
  }
  const contentType = CONTENT_TYPES[path.extname(resolved).toLowerCase()]
    ?? 'application/octet-stream';
  sendResponse(response, 200, request.method === 'HEAD' ? Buffer.alloc(0) : data, {
    'Content-Length': data.length,
    'Content-Type': contentType,
    'Cross-Origin-Resource-Policy': 'same-origin',
  });
}

function sendStaticError(response) {
  if (!response.headersSent) {
    sendResponse(response, 404, 'Not Found');
  } else {
    response.destroy();
  }
}

export function createStaticServer(root, entry) {
  return http.createServer((request, response) => {
    void serveStaticRequest(request, response, root, entry).catch(() => sendStaticError(response));
  });
}

export async function startStaticServer(root, entry) {
  const server = createStaticServer(root, entry);
  let listenError;
  try {
    await new Promise((resolve, reject) => {
      listenError = reject;
      server.once('error', listenError);
      server.listen(0, '127.0.0.1', resolve);
    });
  } catch {
    throw new QaError('static server could not bind to 127.0.0.1');
  }
  server.off('error', listenError);

  const address = server.address();
  if (!address || typeof address === 'string' || address.address !== '127.0.0.1') {
    server.close();
    throw new QaError('static server did not bind exclusively to 127.0.0.1');
  }

  return {
    server,
    origin: `http://127.0.0.1:${address.port}`,
    close: () => new Promise((resolve) => {
      server.close(() => resolve());
      server.closeAllConnections?.();
    }),
  };
}

export function isAllowedGameUrl(value, generatedOrigin) {
  try {
    const requestUrl = new URL(value);
    const originUrl = new URL(generatedOrigin);
    return (originUrl.protocol === 'http:' || originUrl.protocol === 'https:')
      && (requestUrl.protocol === 'http:' || requestUrl.protocol === 'https:')
      && requestUrl.username === ''
      && requestUrl.password === ''
      && requestUrl.origin === originUrl.origin;
  } catch {
    return false;
  }
}

function canonicalize(value) {
  if (Array.isArray(value)) {
    return value.map(canonicalize);
  }
  if (value && typeof value === 'object') {
    return Object.fromEntries(
      Object.keys(value).sort().map((key) => [key, canonicalize(value[key])]),
    );
  }
  return value;
}

export function sortErrors(errors) {
  return errors
    .map((error) => canonicalize(error))
    .sort((left, right) => {
      const leftText = JSON.stringify(left);
      const rightText = JSON.stringify(right);
      return leftText < rightText ? -1 : leftText > rightText ? 1 : 0;
    });
}

export function buildQaReport({
  entry,
  consoleErrors = [],
  pageErrors = [],
  networkErrors = [],
  blockedRequests = [],
  screenshots = {},
  fatalError,
}) {
  const sortedConsoleErrors = sortErrors(consoleErrors);
  const sortedPageErrors = sortErrors(pageErrors);
  const sortedNetworkErrors = sortErrors(networkErrors);
  const sortedBlockedRequests = sortErrors(blockedRequests);
  const hasQaErrors = sortedConsoleErrors.length > 0
    || sortedPageErrors.length > 0
    || sortedNetworkErrors.length > 0
    || sortedBlockedRequests.length > 0;
  const hasFatalError = fatalError !== undefined && fatalError !== null && fatalError !== '';

  const report = {
    schema_version: 1,
    entry: toPosixPath(entry),
    status: hasFatalError ? 'fatal' : hasQaErrors ? 'fail' : 'pass',
    viewports: Object.fromEntries(QA_VIEWPORTS.map(({ name, width, height }) => [
      name,
      { width, height },
    ])),
    screenshots: Object.fromEntries(QA_VIEWPORTS
      .filter(({ name }) => typeof screenshots[name] === 'string' && screenshots[name] !== '')
      .map(({ name }) => [name, screenshots[name]])),
    console_errors: sortedConsoleErrors,
    page_errors: sortedPageErrors,
    network_errors: sortedNetworkErrors,
    blocked_requests: sortedBlockedRequests,
  };
  if (hasFatalError) {
    report.fatal_error = String(fatalError);
  }
  return report;
}

function uint16(value) {
  const buffer = Buffer.allocUnsafe(2);
  buffer.writeUInt16LE(value);
  return buffer;
}

function uint32(value) {
  const buffer = Buffer.allocUnsafe(4);
  buffer.writeUInt32LE(value >>> 0);
  return buffer;
}

function validateZipName(name) {
  if (
    typeof name !== 'string'
    || name.length === 0
    || name.includes('\0')
    || name.includes('\\')
    || name.startsWith('/')
    || name.endsWith('/')
    || name.split('/').some((segment) => segment === '' || segment === '.' || segment === '..')
  ) {
    throw new QaError('ZIP entry names must be safe relative UTF-8 paths');
  }
}

export function createDeterministicZip(entries) {
  const normalized = entries.map((entry) => {
    validateZipName(entry.name);
    const name = entry.name.normalize('NFC');
    validateZipName(name);
    let data;
    if (Buffer.isBuffer(entry.data)) {
      data = entry.data;
    } else if (entry.data instanceof Uint8Array) {
      data = Buffer.from(entry.data);
    } else if (typeof entry.data === 'string') {
      data = Buffer.from(entry.data, 'utf8');
    } else {
      throw new QaError('ZIP entry data must be bytes or UTF-8 text');
    }
    return { name, data };
  }).sort((left, right) => Buffer.compare(Buffer.from(left.name, 'utf8'), Buffer.from(right.name, 'utf8')));

  const names = new Set();
  for (const entry of normalized) {
    if (names.has(entry.name)) {
      throw new QaError('ZIP entry names must be unique');
    }
    names.add(entry.name);
  }
  if (normalized.length > 0xffff) {
    throw new QaError('ZIP has too many entries');
  }

  const localParts = [];
  const centralParts = [];
  let offset = 0;
  let centralSize = 0;

  for (const { name, data } of normalized) {
    const nameBytes = Buffer.from(name, 'utf8');
    const compressed = deflateRawSync(data, {
      level: 9,
      strategy: zlibConstants.Z_DEFAULT_STRATEGY,
    });
    const checksum = crc32(data);
    if (data.length > 0xffffffff || compressed.length > 0xffffffff || offset > 0xffffffff) {
      throw new QaError('ZIP entry exceeds the non-ZIP64 format limit');
    }

    const local = Buffer.concat([
      uint32(0x04034b50),
      uint16(20),
      uint16(ZIP_UTF8_FLAG),
      uint16(8),
      uint16(FIXED_ZIP_TIME),
      uint16(FIXED_ZIP_DATE),
      uint32(checksum),
      uint32(compressed.length),
      uint32(data.length),
      uint16(nameBytes.length),
      uint16(0),
      nameBytes,
      compressed,
    ]);
    localParts.push(local);

    const central = Buffer.concat([
      uint32(0x02014b50),
      uint16(0x0314), // UNIX, ZIP specification 2.0
      uint16(20),
      uint16(ZIP_UTF8_FLAG),
      uint16(8),
      uint16(FIXED_ZIP_TIME),
      uint16(FIXED_ZIP_DATE),
      uint32(checksum),
      uint32(compressed.length),
      uint32(data.length),
      uint16(nameBytes.length),
      uint16(0),
      uint16(0),
      uint16(0),
      uint16(0),
      uint32((ZIP_FILE_MODE & 0xffff) << 16),
      uint32(offset),
      nameBytes,
    ]);
    centralParts.push(central);
    centralSize += central.length;
    offset += local.length;
  }

  if (centralSize > 0xffffffff || offset > 0xffffffff) {
    throw new QaError('ZIP exceeds the non-ZIP64 format limit');
  }
  const centralDirectory = Buffer.concat(centralParts);
  const end = Buffer.concat([
    uint32(0x06054b50),
    uint16(0),
    uint16(0),
    uint16(normalized.length),
    uint16(normalized.length),
    uint32(centralSize),
    uint32(offset),
    uint16(0),
  ]);

  return Buffer.concat([...localParts, centralDirectory, end]);
}

function clipText(value) {
  const text = String(value ?? '');
  return text.length > MAX_ERROR_TEXT ? `${text.slice(0, MAX_ERROR_TEXT)}…` : text;
}

function sanitizeText(value, origin) {
  return clipText(String(value ?? '').split(origin).join(''));
}

function reportUrl(value, origin) {
  let text;
  try {
    const parsed = new URL(value);
    if (parsed.origin === origin) {
      text = `${parsed.pathname}${parsed.search}${parsed.hash}`;
    } else if (['http:', 'https:', 'ws:', 'wss:'].includes(parsed.protocol)) {
      text = `${parsed.protocol}//${parsed.host}${parsed.pathname}${parsed.search}${parsed.hash}`;
    } else {
      text = `${parsed.protocol}${parsed.pathname}${parsed.search}${parsed.hash}`;
    }
  } catch {
    text = '[invalid-url]';
  }
  return clipText(text);
}

export function fatalErrorMessage(error) {
  if (error instanceof QaError) {
    return error.message;
  }
  if (error?.name === 'TimeoutError') {
    return 'QA operation timed out';
  }
  const messages = {
    ENOENT: 'required path does not exist',
    EACCES: 'required path is not accessible',
    EPERM: 'operation is not permitted',
    ENOSPC: 'no space left for QA output',
    EROFS: 'QA output filesystem is read-only',
  };
  return messages[error?.code] ?? 'unexpected QA runtime failure';
}

export function parseCliArgs(argv, defaults = DEFAULT_OPTIONS) {
  const options = { ...defaults };
  const valueFlags = new Set(['--root', '--entry', '--out']);
  for (let index = 0; index < argv.length; index += 1) {
    const argument = argv[index];
    const equalsIndex = argument.indexOf('=');
    const flag = equalsIndex === -1 ? argument : argument.slice(0, equalsIndex);
    if (!valueFlags.has(flag)) {
      throw new QaError(`unknown argument: ${flag}`);
    }
    let value = equalsIndex === -1 ? argv[index + 1] : argument.slice(equalsIndex + 1);
    if (equalsIndex === -1) {
      index += 1;
    }
    if (value === undefined || value === '' || value.startsWith('--')) {
      throw new QaError(`missing value for ${flag}`);
    }
    const key = flag.slice(2);
    options[key] = value;
  }
  return options;
}

async function writeArchive(out, report, screenshotEntries) {
  let finalReport = report;
  let archive = createDeterministicZip([
    { name: 'report.json', data: `${JSON.stringify(finalReport, null, 2)}\n` },
    ...screenshotEntries,
  ]);
  if (archive.length > MAX_ARCHIVE_BYTES) {
    finalReport = {
      ...finalReport,
      status: 'fatal',
      screenshots: {},
      fatal_error: 'QA archive exceeded the size limit; screenshots omitted',
    };
    archive = createDeterministicZip([
      { name: 'report.json', data: `${JSON.stringify(finalReport, null, 2)}\n` },
    ]);
  }

  const output = path.resolve(out);
  await fs.mkdir(path.dirname(output), { recursive: true });
  try {
    await fs.writeFile(output, archive);
  } catch (error) {
    throw new QaError(fatalErrorMessage(error));
  }
  return { output, archiveBytes: archive.length, report: finalReport };
}

async function captureViewport(browser, viewport, origin, collections, omitted) {
  const context = await browser.newContext({
    viewport: { width: viewport.width, height: viewport.height },
    deviceScaleFactor: 1,
    isMobile: viewport.name === 'mobile',
    hasTouch: viewport.name === 'mobile',
    locale: 'en-US',
    timezoneId: 'UTC',
    colorScheme: 'light',
    reducedMotion: 'reduce',
    serviceWorkers: 'block',
    ignoreHTTPSErrors: false,
  });

  let acceptingEvents = true;
  const blockedCounts = new Map();
  const record = (category, error) => {
    if (!acceptingEvents) return;
    if (collections[category].length < MAX_ERRORS_PER_KIND) {
      collections[category].push(error);
    } else {
      omitted[category] += 1;
    }
  };

  await context.route('**/*', async (route) => {
    const request = route.request();
    if (!acceptingEvents) {
      await route.abort('blockedbyclient').catch(() => {});
      return;
    }
    if (!isAllowedGameUrl(request.url(), origin)) {
      const key = `${request.method()} ${request.url()}`;
      blockedCounts.set(key, (blockedCounts.get(key) ?? 0) + 1);
      record('blocked_requests', {
        kind: 'blocked_request',
        method: request.method(),
        url: reportUrl(request.url(), origin),
      });
      await route.abort('blockedbyclient');
      return;
    }
    await route.continue();
  });

  if (typeof context.routeWebSocket === 'function') {
    context.routeWebSocket('**/*', (webSocket) => {
      if (!acceptingEvents) {
        webSocket.close({ code: 1008, reason: 'QA context closed' });
        return;
      }
      if (!isAllowedGameUrl(webSocket.url(), origin)) {
        record('blocked_requests', {
          kind: 'blocked_websocket',
          method: 'WEBSOCKET',
          url: reportUrl(webSocket.url(), origin),
        });
        webSocket.close({ code: 1008, reason: 'Blocked by QA network policy' });
        return;
      }
      webSocket.connectToServer();
    });
  }

  await context.addInitScript(() => {
    const styleId = 'aranea-game-web-qa-motion';
    const install = () => {
      if (!document.head || document.getElementById(styleId)) return;
      const style = document.createElement('style');
      style.id = styleId;
      style.textContent = [
        'html { scroll-behavior: auto !important; }',
        '*, *::before, *::after { animation: none !important; transition: none !important; }',
      ].join('\n');
      document.head.appendChild(style);
    };
    install();
    new MutationObserver(install).observe(document, { childList: true, subtree: true });
  });

  const page = await context.newPage();
  page.on('console', (message) => {
    if (!acceptingEvents || message.type() !== 'error') return;
    const location = message.location();
    record('console_errors', {
      text: sanitizeText(message.text(), origin),
      url: reportUrl(location.url, origin),
      line: Number.isInteger(location.line) ? location.line : null,
      column: Number.isInteger(location.column) ? location.column : null,
    });
  });
  page.on('pageerror', (error) => {
    if (!acceptingEvents) return;
    record('page_errors', {
      name: clipText(error.name || 'Error'),
      message: sanitizeText(error.message, origin),
    });
  });
  page.on('requestfailed', (request) => {
    if (!acceptingEvents) return;
    const key = `${request.method()} ${request.url()}`;
    const blockedCount = blockedCounts.get(key) ?? 0;
    if (blockedCount > 0) {
      blockedCounts.set(key, blockedCount - 1);
      return;
    }
    record('network_errors', {
      kind: 'request_failed',
      method: request.method(),
      url: reportUrl(request.url(), origin),
      error: clipText(request.failure()?.errorText ?? 'request failed'),
    });
  });
  page.on('response', (response) => {
    if (!acceptingEvents || response.status() < 400) return;
    record('network_errors', {
      kind: 'http_status',
      method: response.request().method(),
      url: reportUrl(response.url(), origin),
      status: response.status(),
    });
  });

  try {
    await page.goto(`${origin}/`, {
      waitUntil: 'networkidle',
      timeout: NETWORK_IDLE_TIMEOUT_MS,
    });
  } catch (error) {
    record('network_errors', {
      kind: error?.name === 'TimeoutError' ? 'networkidle_timeout' : 'navigation_error',
      method: 'GET',
      url: '/',
      error: error?.name === 'TimeoutError' ? 'networkidle_timeout' : 'navigation_failed',
    });
  }

  let screenshot;
  try {
    screenshot = await page.screenshot({
      type: 'jpeg',
      quality: JPEG_QUALITY,
      animations: 'disabled',
      timeout: SCREENSHOT_TIMEOUT_MS,
      fullPage: false,
    });
  } catch {
    throw new QaError(`${viewport.name} screenshot failed`);
  } finally {
    acceptingEvents = false;
    await context.close().catch(() => {});
  }

  return {
    name: `screenshots/${viewport.name}.jpg`,
    data: screenshot,
  };
}

export async function runQa(options) {
  const resolvedOptions = { ...DEFAULT_OPTIONS, ...options };
  const collections = Object.fromEntries(ERROR_CATEGORIES.map((category) => [category, []]));
  const omitted = Object.fromEntries(ERROR_CATEGORIES.map((category) => [category, 0]));
  const screenshotEntries = [];
  const screenshots = {};
  let entry = toPosixPath(resolvedOptions.entry);
  let fatalError;
  let staticServer;
  let browser;

  try {
    const target = await resolveProjectTarget(resolvedOptions.root, resolvedOptions.entry);
    entry = target.relativeEntry;
    staticServer = await startStaticServer(target.root, target.entry);

    let chromium;
    try {
      ({ chromium } = await import('playwright-core'));
    } catch {
      throw new QaError('pinned playwright-core is not installed');
    }
    try {
      browser = await chromium.launch({
        headless: true,
        args: [
          '--no-sandbox',
          '--disable-dev-shm-usage',
          '--disable-gpu',
          '--no-first-run',
          '--no-default-browser-check',
          '--disable-background-networking',
          '--disable-component-update',
          '--disable-sync',
          '--disable-domain-reliability',
          '--disable-client-side-phishing-detection',
          '--disable-default-apps',
          '--disable-extensions',
          '--disable-service-worker',
          '--disable-breakpad',
          '--disable-crash-reporter',
          '--metrics-recording-only',
          '--safebrowsing-disable-auto-update',
          '--no-proxy-server',
          '--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1',
          '--disable-features=MediaRouter,OptimizationHints',
          '--force-color-profile=srgb',
          '--font-render-hinting=none',
        ],
      });
    } catch {
      throw new QaError('Chromium launch failed');
    }

    for (const viewport of QA_VIEWPORTS) {
      const screenshotEntry = await captureViewport(
        browser,
        viewport,
        staticServer.origin,
        collections,
        omitted,
      );
      screenshotEntries.push(screenshotEntry);
      screenshots[viewport.name] = screenshotEntry.name;
    }
  } catch (error) {
    fatalError = fatalErrorMessage(error);
  } finally {
    if (browser) {
      await browser.close().catch(() => {});
    }
    if (staticServer) {
      await staticServer.close();
    }
  }

  for (const category of ERROR_CATEGORIES) {
    if (omitted[category] > 0) {
      collections[category].push({ kind: 'report_truncated', omitted: omitted[category] });
    }
  }
  const report = buildQaReport({
    entry,
    consoleErrors: collections.console_errors,
    pageErrors: collections.page_errors,
    networkErrors: collections.network_errors,
    blockedRequests: collections.blocked_requests,
    screenshots,
    fatalError,
  });
  return writeArchive(resolvedOptions.out, report, screenshotEntries);
}

export async function main(argv = process.argv.slice(2)) {
  let options;
  try {
    options = parseCliArgs(argv);
  } catch (error) {
    const report = buildQaReport({
      entry: DEFAULT_OPTIONS.entry,
      fatalError: fatalErrorMessage(error),
    });
    await writeArchive(DEFAULT_OPTIONS.out, report, []);
    process.stderr.write(`${report.fatal_error}\n`);
    return 1;
  }

  const result = await runQa(options);
  process.stdout.write(`game-web QA ${result.report.status}: ${path.basename(result.output)}\n`);
  return result.report.status === 'pass' ? 0 : 1;
}

const invokedPath = process.argv[1] ? path.resolve(process.argv[1]) : '';
if (invokedPath && import.meta.url === pathToFileURL(invokedPath).href) {
  main().then((exitCode) => {
    process.exitCode = exitCode;
  }).catch((error) => {
    process.stderr.write(`${fatalErrorMessage(error)}\n`);
    process.exitCode = 1;
  });
}
