import assert from 'node:assert/strict';
import { promises as fs } from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { crc32 } from 'node:zlib';
import { inflateRawSync } from 'node:zlib';
import {
  buildQaReport,
  createDeterministicZip,
  isAllowedGameUrl,
  resolveProjectTarget,
  sortErrors,
  startStaticServer,
} from './run-qa.mjs';

async function makeTempDirectory(t, prefix) {
  const directory = await fs.mkdtemp(path.join(os.tmpdir(), prefix));
  t.after(() => fs.rm(directory, { recursive: true, force: true }));
  return directory;
}

async function linkDirectory(target, link) {
  await fs.symlink(target, link, process.platform === 'win32' ? 'junction' : 'dir');
}

function inspectDeterministicZip(buffer) {
  assert.ok(buffer.length >= 22);
  const endOffset = buffer.length - 22;
  assert.equal(buffer.readUInt32LE(endOffset), 0x06054b50);
  assert.equal(buffer.readUInt16LE(endOffset + 20), 0, 'EOCD comment must be empty');

  const entryCount = buffer.readUInt16LE(endOffset + 10);
  const centralSize = buffer.readUInt32LE(endOffset + 12);
  const centralOffset = buffer.readUInt32LE(endOffset + 16);
  assert.equal(entryCount, buffer.readUInt16LE(endOffset + 8));
  assert.equal(centralOffset + centralSize, endOffset);

  const entries = [];
  let cursor = centralOffset;
  for (let index = 0; index < entryCount; index += 1) {
    assert.equal(buffer.readUInt32LE(cursor), 0x02014b50);
    const flags = buffer.readUInt16LE(cursor + 8);
    const method = buffer.readUInt16LE(cursor + 10);
    const time = buffer.readUInt16LE(cursor + 12);
    const date = buffer.readUInt16LE(cursor + 14);
    const checksum = buffer.readUInt32LE(cursor + 16);
    const compressedSize = buffer.readUInt32LE(cursor + 20);
    const size = buffer.readUInt32LE(cursor + 24);
    const nameLength = buffer.readUInt16LE(cursor + 28);
    const extraLength = buffer.readUInt16LE(cursor + 30);
    const commentLength = buffer.readUInt16LE(cursor + 32);
    const mode = buffer.readUInt32LE(cursor + 38) >>> 16;
    const localOffset = buffer.readUInt32LE(cursor + 42);
    const name = buffer.subarray(cursor + 46, cursor + 46 + nameLength).toString('utf8');

    assert.equal(flags & 0x0800, 0x0800, `${name} must set the UTF-8 name flag`);
    assert.equal(method, 8, `${name} must use deflate`);
    assert.equal(time, 0);
    assert.equal(date, 0x0021);
    assert.equal(mode, 0o100644);
    assert.equal(extraLength, 0);
    assert.equal(commentLength, 0);

    assert.equal(buffer.readUInt32LE(localOffset), 0x04034b50);
    assert.equal(buffer.readUInt16LE(localOffset + 6), flags);
    assert.equal(buffer.readUInt16LE(localOffset + 8), 8);
    assert.equal(buffer.readUInt16LE(localOffset + 10), 0);
    assert.equal(buffer.readUInt16LE(localOffset + 12), 0x0021);
    assert.equal(buffer.readUInt32LE(localOffset + 14), checksum);
    assert.equal(buffer.readUInt32LE(localOffset + 18), compressedSize);
    assert.equal(buffer.readUInt32LE(localOffset + 22), size);
    assert.equal(buffer.readUInt16LE(localOffset + 26), nameLength);
    assert.equal(buffer.readUInt16LE(localOffset + 28), 0);
    assert.equal(
      buffer.subarray(localOffset + 30, localOffset + 30 + nameLength).toString('utf8'),
      name,
    );

    const dataOffset = localOffset + 30 + nameLength;
    const data = inflateRawSync(buffer.subarray(dataOffset, dataOffset + compressedSize));
    assert.equal(data.length, size);
    assert.equal(crc32(data), checksum);
    entries.push({ name, data });
    cursor += 46 + nameLength + extraLength + commentLength;
  }
  assert.equal(cursor, centralOffset + centralSize);
  return entries;
}

test('ZIP output is byte-identical, sorted, and has fixed metadata', () => {
  const entries = [
    { name: 'screenshots/mobile.jpg', data: Buffer.from([0xff, 0xd8, 0x02, 0xff, 0xd9]) },
    { name: 'report.json', data: '{"schema_version":1,"status":"pass"}\n' },
    { name: 'screenshots/desktop.jpg', data: Buffer.from([0xff, 0xd8, 0x01, 0xff, 0xd9]) },
  ];
  const first = createDeterministicZip(entries);
  const second = createDeterministicZip([...entries].reverse());

  assert.deepEqual(first, second);
  assert.ok(first.length < 10 * 1024 * 1024);
  const inspected = inspectDeterministicZip(first);
  assert.deepEqual(inspected.map(({ name }) => name), [
    'report.json',
    'screenshots/desktop.jpg',
    'screenshots/mobile.jpg',
  ]);
  assert.equal(inspected[0].data.toString('utf8'), entries[1].data);
  assert.deepEqual(inspected[1].data, entries[2].data);
  assert.deepEqual(inspected[2].data, entries[0].data);
});

test('root and entry canonicalization rejects absolute, traversal, symlink escapes, and non-files', async (t) => {
  const temporary = await makeTempDirectory(t, 'aranea-game-web-containment-');
  const root = path.join(temporary, 'project');
  const outside = path.join(temporary, 'outside');
  await fs.mkdir(path.join(root, 'assets'), { recursive: true });
  await fs.mkdir(outside, { recursive: true });
  await fs.writeFile(path.join(root, 'index.html'), '<!doctype html><title>QA</title>');
  await fs.writeFile(path.join(root, 'assets', 'game.js'), 'export default 1;');
  await fs.writeFile(path.join(outside, 'index.html'), 'outside');
  await linkDirectory(outside, path.join(root, 'linked'));

  const target = await resolveProjectTarget(root, 'assets/game.js');
  assert.equal(target.root, await fs.realpath(root));
  assert.equal(target.entry, await fs.realpath(path.join(root, 'assets', 'game.js')));
  assert.equal(target.relativeEntry, 'assets/game.js');

  await assert.rejects(
    resolveProjectTarget(root, path.join(outside, 'index.html')),
    /relative path without parent traversal/,
  );
  await assert.rejects(
    resolveProjectTarget(root, 'assets/../index.html'),
    /parent traversal/,
  );
  await assert.rejects(
    resolveProjectTarget(root, 'linked/index.html'),
    /outside root/,
  );
  await assert.rejects(
    resolveProjectTarget(root, 'assets'),
    /regular file/,
  );
  await assert.rejects(
    resolveProjectTarget(root, 'missing.html'),
    /does not exist/,
  );
  await assert.rejects(
    resolveProjectTarget(path.join(root, 'index.html'), 'index.html'),
    /root must be a directory/,
  );
});

test('static server is loopback-only, contains paths, and never lists directories', async (t) => {
  const temporary = await makeTempDirectory(t, 'aranea-game-web-server-');
  const root = path.join(temporary, 'project');
  const outside = path.join(temporary, 'outside');
  await fs.mkdir(path.join(root, 'assets'), { recursive: true });
  await fs.mkdir(outside, { recursive: true });
  const html = '<!doctype html><title>QA</title>';
  await fs.writeFile(path.join(root, 'index.html'), html);
  await fs.writeFile(path.join(root, 'assets', 'game.js'), 'console.log("game");');
  await fs.writeFile(path.join(outside, 'secret.txt'), 'secret');
  await linkDirectory(outside, path.join(root, 'linked'));

  const target = await resolveProjectTarget(root, 'index.html');
  const running = await startStaticServer(target.root, target.entry);
  t.after(() => running.close());
  assert.equal(running.server.address().address, '127.0.0.1');

  const index = await fetch(`${running.origin}/?cache-bust=1`);
  assert.equal(index.status, 200);
  assert.equal(await index.text(), html);

  const head = await fetch(`${running.origin}/`, { method: 'HEAD' });
  assert.equal(head.status, 200);
  assert.equal(Number(head.headers.get('content-length')), Buffer.byteLength(html));
  assert.equal(await head.text(), '');

  const asset = await fetch(`${running.origin}/assets/game.js`);
  assert.equal(asset.status, 200);
  assert.equal(await asset.text(), 'console.log("game");');

  for (const requestPath of ['/assets/', '/%2e%2e/outside/secret.txt', '/linked/secret.txt']) {
    const response = await fetch(`${running.origin}${requestPath}`);
    assert.equal(response.status, 404, requestPath);
    assert.equal(await response.text(), 'Not Found');
  }
});

test('same-origin allowlist accepts only the generated HTTP(S) origin', () => {
  const origin = 'http://127.0.0.1:43123';
  assert.equal(isAllowedGameUrl(`${origin}/assets/game.js?version=1`, origin), true);
  assert.equal(isAllowedGameUrl(`${origin}/`, origin), true);
  assert.equal(isAllowedGameUrl('https://127.0.0.1:43123/', 'https://127.0.0.1:43123'), true);

  for (const url of [
    'https://127.0.0.1:43123/',
    'http://127.0.0.1:43124/',
    'http://localhost:43123/',
    'http://127.0.0.1.evil.example:43123/',
    'http://user:pass@127.0.0.1:43123/',
    'https://example.com/game.js',
    'data:text/javascript,export default 1',
    'file:///tmp/game.js',
    '/assets/game.js',
    '//example.com/game.js',
  ]) {
    assert.equal(isAllowedGameUrl(url, origin), false, url);
  }
});

test('report errors are canonically sorted and output is deterministic without runtime metadata', () => {
  const first = buildQaReport({
    entry: 'assets\\index.html',
    consoleErrors: [{ text: 'z-error', url: '/z.js' }, { url: '/a.js', text: 'a-error' }],
    pageErrors: [{ message: 'z-page' }, { name: 'Error', message: 'a-page' }],
    networkErrors: [
      { kind: 'http_status', status: 500, url: '/z' },
      { kind: 'http_status', url: '/a', status: 404 },
    ],
    blockedRequests: [{ url: 'https://z.example/' }, { url: 'https://a.example/' }],
    screenshots: { mobile: 'screenshots/mobile.jpg', desktop: 'screenshots/desktop.jpg' },
  });
  const second = buildQaReport({
    entry: 'assets/index.html',
    consoleErrors: [{ text: 'a-error', url: '/a.js' }, { url: '/z.js', text: 'z-error' }],
    pageErrors: [{ message: 'a-page', name: 'Error' }, { message: 'z-page' }],
    networkErrors: [
      { status: 404, url: '/a', kind: 'http_status' },
      { url: '/z', status: 500, kind: 'http_status' },
    ],
    blockedRequests: [{ url: 'https://a.example/' }, { url: 'https://z.example/' }],
    screenshots: { desktop: 'screenshots/desktop.jpg', mobile: 'screenshots/mobile.jpg' },
  });

  assert.deepEqual(first, second);
  assert.equal(first.status, 'fail');
  assert.equal(first.entry, 'assets/index.html');
  assert.deepEqual(first.console_errors.map(({ text }) => text), ['a-error', 'z-error']);
  assert.deepEqual(first.page_errors.map(({ message }) => message), ['a-page', 'z-page']);
  assert.deepEqual(first.network_errors.map(({ status }) => status), [404, 500]);
  assert.deepEqual(first.blocked_requests.map(({ url }) => url), [
    'https://a.example/',
    'https://z.example/',
  ]);
  assert.deepEqual(Object.keys(first.screenshots), ['desktop', 'mobile']);
  assert.deepEqual(first.viewports, {
    desktop: { width: 1280, height: 720 },
    mobile: { width: 390, height: 844 },
  });
  assert.equal('fatal_error' in first, false);
  assert.deepEqual(sortErrors([{ text: 'z' }, { text: 'a' }]), [{ text: 'a' }, { text: 'z' }]);

  const forbiddenKeys = /^(timestamp|duration|elapsed|random|started_at|finished_at)$/;
  const visit = (value) => {
    if (Array.isArray(value)) {
      value.forEach(visit);
    } else if (value && typeof value === 'object') {
      for (const [key, child] of Object.entries(value)) {
        assert.equal(forbiddenKeys.test(key), false, key);
        visit(child);
      }
    }
  };
  visit(first);

  const fatal = buildQaReport({ entry: 'index.html', fatalError: 'Chromium launch failed' });
  assert.equal(fatal.status, 'fatal');
  assert.equal(fatal.fatal_error, 'Chromium launch failed');
});
