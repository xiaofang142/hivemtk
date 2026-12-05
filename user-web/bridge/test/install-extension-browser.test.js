// @vitest-environment node
import { describe, expect, it } from 'vitest';
import { copyFileSync, existsSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { spawnSync } from 'node:child_process';

const extensionId = 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa';
const otherExtensionId = 'bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb';
const extensionName = '合成扩展安装入口';

function fixture({ installed = true, configId, browserFailure = '', reloadFails = false } = {}) {
  const directory = mkdtempSync(join(tmpdir(), 'bridge-install-browser-'));
  const root = join(directory, 'bridge');
  const loadDir = join(directory, 'loaded');
  const sourceDir = join(directory, 'source');
  const home = join(directory, 'home');
  const bin = join(directory, 'bin');
  const eventsPath = join(directory, 'events.json');
  for (const path of [join(root, 'scripts/lib'), join(root, 'dist'), join(root, 'release'), sourceDir, home, bin]) mkdirSync(path, { recursive: true });
  for (const script of ['install-extension.mjs', 'publish.mjs']) copyFileSync(resolve('scripts', script), join(root, 'scripts', script));
  const manifest = { name: extensionName, version: '1.3.7' };
  const oldManifest = { name: extensionName, version: '1.3.6' };
  writeFileSync(join(root, 'package.json'), JSON.stringify({ version: manifest.version, type: 'module' }));
  for (const path of [join(root, 'manifest.json'), join(root, 'dist/manifest.json'), join(sourceDir, 'manifest.json')]) writeFileSync(path, JSON.stringify(manifest));
  writeFileSync(join(root, 'release/hivebridge-1.3.7.zip'), 'synthetic archive');
  if (installed) {
    mkdirSync(loadDir);
    writeFileSync(join(loadDir, 'manifest.json'), JSON.stringify(oldManifest));
  }
  writeFileSync(join(home, '.hivebridge-publish.json'), JSON.stringify({ loadDir, ...(configId ? { extensionId: configId } : {}) }));
  writeFileSync(join(root, 'scripts/lib/ego-browser.mjs'), `
    import fs from 'node:fs';
    const record = (event) => {
      const path = ${JSON.stringify(eventsPath)};
      const events = fs.existsSync(path) ? JSON.parse(fs.readFileSync(path, 'utf8')) : [];
      events.push(event); fs.writeFileSync(path, JSON.stringify(events));
    };
    export function reloadExtension(options) {
      record({ type: 'reload', options });
      return ${JSON.stringify(reloadFails ? { ok: false, step: 'synthetic-reload-failure' } : { ok: true, version: manifest.version })};
    }
    export async function tryLoadUnpacked(options) {
      record({ type: 'manual', options });
      return { ok: false, reason: 'manual-required', detail: 'synthetic manual boundary' };
    }
  `);
  const executable = (name, body) => writeFileSync(join(bin, name), `#!${process.execPath}\n${body}`, { mode: 0o755 });
  executable('npm', 'throw new Error("unexpected build or dependency command");');
  executable('unzip', `
    const fs = require('node:fs');
    if (process.argv.includes('-p')) process.stdout.write(${JSON.stringify(JSON.stringify(manifest))});
    else {
      const target = process.argv[process.argv.indexOf('-d') + 1];
      fs.mkdirSync(target, { recursive: true });
      fs.writeFileSync(target + '/manifest.json', ${JSON.stringify(JSON.stringify(manifest))});
    }
  `);
  executable('rsync', `
    const fs = require('node:fs');
    const args = process.argv.slice(2);
    const path = ${JSON.stringify(eventsPath)};
    const events = fs.existsSync(path) ? JSON.parse(fs.readFileSync(path, 'utf8')) : [];
    events.push({ type: 'rsync' }); fs.writeFileSync(path, JSON.stringify(events));
    fs.copyFileSync(args.at(-2) + 'manifest.json', args.at(-1) + 'manifest.json');
  `);
  executable('ego-browser', `
    const fs = require('node:fs');
    const record = (event) => {
      const path = ${JSON.stringify(eventsPath)};
      const events = fs.existsSync(path) ? JSON.parse(fs.readFileSync(path, 'utf8')) : [];
      events.push(event); fs.writeFileSync(path, JSON.stringify(events));
    };
    const failure = ${JSON.stringify(browserFailure)};
    globalThis.document = {
      body: { innerText: failure === 'login' ? '登录' : failure === 'offline' ? '桥接扩展安装包 未接入平台' : '桥接扩展安装包 版本 1.3.7 下载安装包' },
      querySelector: (selector) => {
        if (selector === '.el-card:first-child .el-alert--warning' && failure === 'offline') return { textContent: '未接入平台' };
        if (selector.includes('button') && !failure) return { textContent: '下载安装包', disabled: false };
        return null;
      },
    };
    globalThis.taskSpace = async (name) => {
      record({ type: 'space', name });
      return {
        spaceId: 81,
        page: () => ({
          goto: async () => record({ type: 'goto' }),
          waitForFunction: async (fn, arg) => {
            if (await fn(arg)) return true;
            const error = new Error('page.waitForFunction: Timeout 20000ms exceeded');
            error.name = 'TimeoutError';
            throw error;
          },
          snapshot: async () => { record({ type: 'snapshot' }); return document.body.innerText; },
          evaluate: async (fn, arg) => fn(arg),
          waitForEvent: async (event) => {
            if (event !== 'download') throw new Error('unexpected event');
            record({ type: 'arm-download' });
            return {
              saveAs: async (path) => { record({ type: 'save-download', path }); fs.writeFileSync(path, 'synthetic archive'); },
              suggestedFilename: () => 'synthetic.zip', url: () => 'https://synthetic.invalid/extension.zip',
            };
          },
          click: async (selector) => {
            if (selector !== 'loc=role:button[name="下载安装包"]') throw new Error('download action must name the exact button');
            record({ type: 'download-click', selector });
          },
        }),
        finish: async () => record({ type: 'finish' }),
      };
    };
    import('data:text/javascript;base64,' + Buffer.from(process.argv.at(-1)).toString('base64')).catch(error => { console.error(error); process.exitCode = 1; });
  `);
  const run = (script, args = [], env = {}) => spawnSync(process.execPath, [join(root, 'scripts', script), ...args], {
    cwd: root, encoding: 'utf8', timeout: 15000,
    env: { ...process.env, HOME: home, PATH: `${bin}:${process.env.PATH}`, HIVEBRIDGE_LOAD_DIR: loadDir, HIVEBRIDGE_EXTENSION_ID: '', BRIDGE_ONLINE_SERVER: '', ...env },
  });
  const events = () => existsSync(eventsPath) ? JSON.parse(readFileSync(eventsPath, 'utf8')) : [];
  const backups = () => readdirSync(directory).filter(path => path.startsWith('hivebridge-rollback-'));
  return { root, loadDir, sourceDir, run, events, backups };
}

describe('extension install and publish browser boundaries', () => {
  it.each(['zip', 'dir'])('installs the explicit local %s source without invoking a browser', (kind) => {
    const f = fixture({ configId: extensionId });
    const path = kind === 'zip' ? join(f.root, 'release/hivebridge-1.3.7.zip') : f.sourceDir;
    const result = f.run('install-extension.mjs', [`--${kind}`, path, '--no-reload']);
    expect(result.status, result.stderr).toBe(0);
    expect(JSON.parse(readFileSync(join(f.loadDir, 'manifest.json'), 'utf8')).version).toBe('1.3.7');
    expect(f.backups()).toHaveLength(1);
    expect(f.events().map(event => event.type)).toEqual(['rsync']);
  });

  it.each([
    { args: [] },
    { args: ['--download', '--zip', '/synthetic/unread.zip'] },
    { args: ['--dir', '/synthetic/unread', '--zip', '/synthetic/unread.zip'] },
    { args: ['--download', '--dir', '/synthetic/unread', '--zip', '/synthetic/unread.zip'] },
  ])('rejects missing or conflicting source arguments $args before any file or browser action', ({ args }) => {
    const f = fixture({ configId: extensionId });
    const result = f.run('install-extension.mjs', args);
    expect(result.status).not.toBe(0);
    expect(result.stderr).toMatch(/必须指定取包来源|取包来源只能选一个/);
    expect(f.events()).toEqual([]);
    expect(f.backups()).toEqual([]);
    expect(JSON.parse(readFileSync(join(f.loadDir, 'manifest.json'), 'utf8')).version).toBe('1.3.6');
  });

  it.each(['zip', 'dir'])('rejects a nonexistent local %s source before any installation action', (kind) => {
    const f = fixture({ configId: extensionId });
    const result = f.run('install-extension.mjs', [`--${kind}`, join(f.root, 'absent')]);
    expect(result.status).not.toBe(0);
    expect(result.stderr).toMatch(/zip 不存在|目录里没有 manifest.json/);
    expect(f.events()).toEqual([]);
    expect(f.backups()).toEqual([]);
  });

  it.each(['install-extension.mjs', 'publish.mjs'])('rejects a missing reload identity before installing with %s', (script) => {
    const f = fixture();
    const args = script === 'publish.mjs' ? ['--skip-build', '--reload'] : ['--dir', f.sourceDir];
    const result = f.run(script, args);
    expect(result.status).not.toBe(0);
    expect(result.stderr).toContain('HIVEBRIDGE_EXTENSION_ID');
    expect(f.events()).toEqual([]);
    expect(f.backups()).toEqual([]);
    expect(JSON.parse(readFileSync(join(f.loadDir, 'manifest.json'), 'utf8')).version).toBe('1.3.6');
  });

  it.each(['install-extension.mjs', 'publish.mjs'])('passes the configured identity even when the load directory is supplied by environment with %s', (script) => {
    const f = fixture({ configId: extensionId });
    const args = script === 'publish.mjs' ? ['--skip-build', '--reload'] : ['--dir', f.sourceDir];
    const result = f.run(script, args);
    expect(result.status, result.stderr).toBe(0);
    expect(f.events().find(event => event.type === 'reload')?.options.extensionId).toBe(extensionId);
  });

  it.each(['install-extension.mjs', 'publish.mjs'])('uses the explicit environment identity over the configured identity with %s', (script) => {
    const f = fixture({ configId: extensionId });
    const args = script === 'publish.mjs' ? ['--skip-build', '--reload'] : ['--dir', f.sourceDir];
    const result = f.run(script, args, { HIVEBRIDGE_EXTENSION_ID: otherExtensionId });
    expect(result.status, result.stderr).toBe(0);
    expect(f.events().find(event => event.type === 'reload')?.options.extensionId).toBe(otherExtensionId);
  });

  it.each(['install-extension.mjs', 'publish.mjs'])('rejects malformed identity before creating a backup with %s', (script) => {
    const f = fixture();
    const args = script === 'publish.mjs' ? ['--skip-build', '--reload'] : ['--dir', f.sourceDir];
    const result = f.run(script, args, { HIVEBRIDGE_EXTENSION_ID: 'not-an-extension-id' });
    expect(result.status).not.toBe(0);
    expect(f.events()).toEqual([]);
    expect(f.backups()).toEqual([]);
  });

  it('hands first installation to the user without invoking reload or claiming completion', () => {
    const f = fixture({ installed: false });
    const result = f.run('install-extension.mjs', ['--dir', f.sourceDir]);
    expect(result.status).not.toBe(0);
    expect(result.stdout + result.stderr).toContain('manual-required');
    expect(f.events().map(event => event.type)).toEqual(['manual']);
    expect(result.stdout).not.toContain('安装链完成');
  });

  it('propagates a reload failure after installation without claiming completion', () => {
    const f = fixture({ configId: extensionId, reloadFails: true });
    const result = f.run('install-extension.mjs', ['--dir', f.sourceDir]);
    expect(result.status).not.toBe(0);
    expect(result.stdout + result.stderr).toContain('synthetic-reload-failure');
    expect(result.stdout).not.toContain('安装链完成');
  });

  it('rejects an unrelated unpacked source before backing up or overwriting the load directory', () => {
    const f = fixture({ configId: extensionId });
    writeFileSync(join(f.sourceDir, 'manifest.json'), JSON.stringify({ name: '另一个扩展', version: '1.3.7' }));
    const result = f.run('install-extension.mjs', ['--dir', f.sourceDir]);
    expect(result.status).not.toBe(0);
    expect(f.events()).toEqual([]);
    expect(f.backups()).toEqual([]);
  });

  it('keeps download dry runs free of browser or installation actions', () => {
    const f = fixture({ configId: extensionId });
    const result = f.run('install-extension.mjs', ['--download', '--dry-run']);
    expect(result.status, result.stderr).toBe(0);
    expect(f.events()).toEqual([]);
    expect(f.backups()).toEqual([]);
  });

  it('downloads in ESM using the fixed online space and one explicit button action before saving and finishing', () => {
    const f = fixture({ configId: extensionId });
    const result = f.run('install-extension.mjs', ['--download', '--no-reload']);
    expect(result.status, result.stderr).toBe(0);
    const events = f.events();
    expect(events.filter(event => event.type === 'space')).toEqual([{ type: 'space', name: 'hivemtk-online' }, { type: 'space', name: 81 }]);
    expect(events.filter(event => event.type === 'download-click')).toEqual([{ type: 'download-click', selector: 'loc=role:button[name="下载安装包"]' }]);
    expect(events.findIndex(event => event.type === 'snapshot')).toBeLessThan(events.findIndex(event => event.type === 'download-click'));
    expect(events.findIndex(event => event.type === 'arm-download')).toBeLessThan(events.findIndex(event => event.type === 'download-click'));
    expect(events.findIndex(event => event.type === 'save-download')).toBeLessThan(events.findIndex(event => event.type === 'finish'));
    expect(events.filter(event => event.type === 'save-download')[0].path).not.toBe('/tmp/hivebridge-downloaded.zip');
  });

  it.each(['login', 'offline'])('keeps the %s page open without download or install actions', (browserFailure) => {
    const f = fixture({ configId: extensionId, browserFailure });
    const result = f.run('install-extension.mjs', ['--download']);
    expect(result.status).not.toBe(0);
    expect(f.events().some(event => ['download-click', 'finish', 'rsync', 'reload'].includes(event.type))).toBe(false);
    expect(f.backups()).toEqual([]);
  });
});
