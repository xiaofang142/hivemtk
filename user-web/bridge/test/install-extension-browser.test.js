// @vitest-environment node
import { describe, expect, it } from 'vitest';
import { copyFileSync, existsSync, lstatSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, readlinkSync, symlinkSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { spawnSync } from 'node:child_process';

const extensionId = 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa';
const otherExtensionId = 'bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb';
const extensionName = '合成扩展安装入口';

function fixture({ installed = true, configId, browserFailure = '', reloadFails = false, targetFailure = '', malformedConfig = false, fixedTime = false, rootSymlink = false, realHelper = false, saveFails = false, runtimeFailsAfterResult = false, corruptResultAfterWrite = false } = {}) {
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
    if (rootSymlink) {
      const installedDirectory = join(directory, 'installed-real');
      mkdirSync(installedDirectory);
      symlinkSync(installedDirectory, loadDir, 'dir');
    } else mkdirSync(loadDir);
    writeFileSync(join(loadDir, 'manifest.json'), JSON.stringify(oldManifest));
  }
  writeFileSync(join(home, '.hivebridge-publish.json'), malformedConfig ? '{invalid' : JSON.stringify({ loadDir, ...(configId ? { extensionId: configId } : {}) }));
  writeFileSync(join(root, 'scripts/lib/ego-browser.mjs'), `
    import fs from 'node:fs';
    const record = (event) => {
      const path = ${JSON.stringify(eventsPath)};
      const events = fs.existsSync(path) ? JSON.parse(fs.readFileSync(path, 'utf8')) : [];
      events.push(event); fs.writeFileSync(path, JSON.stringify(events));
    };
    export function reloadExtension(options) {
      if (options.verifyOnly) {
        record({ type: 'preflight', options });
        const unchanged = JSON.parse(fs.readFileSync(${JSON.stringify(join(loadDir, 'manifest.json'))}, 'utf8')).version === '1.3.6';
        if (!unchanged) throw new Error('preflight ran after installation');
        if (${JSON.stringify(targetFailure)}) return ${JSON.stringify({ ok: false, step: 'target-binding', reason: targetFailure, beforeSnapshot: 'synthetic preflight evidence' })};
        return { ok: true, loadDir: fs.realpathSync(options.loadDir) };
      }
      record({ type: 'reload', options });
      return ${JSON.stringify(reloadFails ? {
    ok: false, step: 'synthetic-reload-failure', error: 'synthetic snapshot failure',
    waitError: 'original Timeout 20000ms exceeded', beforeSnapshot: 'before evidence preserved',
    afterSnapshot: 'after evidence preserved', reason: 'synthetic-reason', resultPath: '/synthetic/private/result.json',
  } : { ok: true, version: manifest.version })};
    }
    export async function tryLoadUnpacked(options) {
      record({ type: 'manual', options });
      return { ok: false, reason: 'manual-required', detail: 'synthetic manual boundary' };
    }
  `);
  if (realHelper) copyFileSync(resolve('scripts/lib/ego-browser.mjs'), join(root, 'scripts/lib/ego-browser.mjs'));
  const executable = (name, body) => writeFileSync(join(bin, name), `#!${process.execPath}\n${body}`, { mode: 0o755 });
  executable('npm', 'throw new Error("unexpected build or dependency command");');
  executable('unzip', `
    const fs = require('node:fs');
    if (process.argv.includes('-p')) process.stdout.write(${JSON.stringify(JSON.stringify(manifest))});
    else {
      const path = ${JSON.stringify(eventsPath)};
      const events = fs.existsSync(path) ? JSON.parse(fs.readFileSync(path, 'utf8')) : [];
      events.push({ type: 'unzip' }); fs.writeFileSync(path, JSON.stringify(events));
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
    const observedVersion = '1.3.6';
    const extensionItem = {
      id: ${JSON.stringify(extensionId)},
      data: { id: ${JSON.stringify(extensionId)}, name: ${JSON.stringify(extensionName)}, location: 'UNPACKED', path: ${JSON.stringify(loadDir)} },
      getClientRects: () => [{}],
      shadowRoot: { querySelector: (selector) => selector === '#name' ? { textContent: ${JSON.stringify(extensionName)} }
        : selector === '#extension-version' || selector === '#version' ? { textContent: observedVersion }
        : selector === '#dev-reload-button' ? { setAttribute: (attribute, value) => record({ type: 'mark-reload', attribute, value }) } : null },
    };
    const extensionList = { shadowRoot: { querySelector: (selector) => selector === 'extensions-item[id="${extensionId}"]' ? extensionItem : null } };
    const extensionManager = { shadowRoot: { querySelector: (selector) => selector === 'extensions-item-list' ? extensionList : null } };
    globalThis.document = {
      body: { innerText: failure === 'login' ? '登录' : failure === 'offline' ? '桥接扩展安装包 未接入平台' : '桥接扩展安装包 版本 1.3.7 下载安装包' },
      querySelector: (selector) => {
        if (${JSON.stringify(realHelper)} && selector === 'extensions-manager') return extensionManager;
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
          snapshot: async () => { record({ type: 'snapshot' }); return ${JSON.stringify(realHelper)} ? 'synthetic extension observed version ' + observedVersion : document.body.innerText; },
          evaluate: async (fn, arg) => fn(arg),
          waitForEvent: async (event) => {
            if (event !== 'download') throw new Error('unexpected event');
            record({ type: 'arm-download' });
            return {
              saveAs: async (path) => {
                record({ type: 'save-download', path });
                if (${JSON.stringify(saveFails)}) throw new Error('synthetic saveAs failed');
                fs.writeFileSync(path, 'synthetic archive');
              },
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
    const script = process.argv.at(-1);
    import('data:text/javascript;base64,' + Buffer.from(script).toString('base64')).then(() => {
      const match = /const RESULT = (".*");/.exec(script);
      if (match) {
        const resultPath = JSON.parse(match[1]);
        record({ type: 'browser-result', resultPath });
        if (${JSON.stringify(corruptResultAfterWrite)}) fs.writeFileSync(resultPath, '{synthetic-invalid');
      }
      if (${JSON.stringify(runtimeFailsAfterResult)}) throw new Error('synthetic runtime failed after result write');
    }).catch(error => { console.error(error); process.exitCode = 1; });
  `);
  const clockPath = join(directory, 'clock.mjs');
  if (fixedTime) writeFileSync(clockPath, `
    const OriginalDate = Date;
    globalThis.Date = class extends OriginalDate {
      constructor(...args) { super(...(args.length ? args : ['2026-12-06T00:00:00.000Z'])); }
      static now() { return OriginalDate.parse('2026-12-06T00:00:00.000Z'); }
    };
  `);
  const run = (script, args = [], env = {}) => spawnSync(process.execPath, [...(fixedTime ? ['--import', clockPath] : []), join(root, 'scripts', script), ...args], {
    cwd: root, encoding: 'utf8', timeout: 15000,
    env: { ...process.env, HOME: home, PATH: `${bin}:${process.env.PATH}`, HIVEBRIDGE_LOAD_DIR: loadDir, HIVEBRIDGE_EXTENSION_ID: '', BRIDGE_ONLINE_SERVER: '', ...env },
  });
  const events = () => existsSync(eventsPath) ? JSON.parse(readFileSync(eventsPath, 'utf8')) : [];
  const backups = () => readdirSync(directory).filter(path => path.startsWith('hivebridge-rollback-'));
  return { directory, root, loadDir, sourceDir, run, events, backups };
}

describe('extension install and publish browser boundaries', () => {
  it.each(['install-extension.mjs', 'publish.mjs'])('uses the real helper after a no-reload update with disk newer than browser in %s', (script) => {
    const f = fixture({ configId: extensionId, realHelper: true });
    writeFileSync(join(f.loadDir, 'manifest.json'), JSON.stringify({ name: extensionName, version: '1.3.7' }));
    const args = script === 'publish.mjs' ? ['--skip-build'] : ['--dir', f.sourceDir, '--no-reload'];
    const result = f.run(script, args);
    expect(result.status, result.stderr).toBe(0);
    const evidence = f.events().find(event => event.type === 'browser-result');
    expect(evidence).toBeTruthy();
    expect(JSON.parse(readFileSync(evidence.resultPath, 'utf8'))).toMatchObject({ ok: true, version: '1.3.6', extensionId });
    expect(f.events().filter(event => event.type === 'rsync')).toHaveLength(1);
    expect(f.events().some(event => ['download-click', 'finish'].includes(event.type))).toBe(false);
  });

  it('preserves download saveAs failure evidence and the private result path without cleanup or retry', () => {
    const f = fixture({ configId: extensionId, saveFails: true });
    const result = f.run('install-extension.mjs', ['--download']);
    expect(result.status).not.toBe(0);
    const evidence = f.events().find(event => event.type === 'browser-result');
    const stored = JSON.parse(readFileSync(evidence.resultPath, 'utf8'));
    expect(stored).toMatchObject({ ok: false, detail: 'synthetic saveAs failed', snapshot: '桥接扩展安装包 版本 1.3.7 下载安装包' });
    expect(result.stderr).toContain(evidence.resultPath);
    expect(result.stderr).toContain(stored.snapshot);
    expect(f.events().filter(event => event.type === 'download-click')).toHaveLength(1);
    expect(f.events().filter(event => event.type === 'save-download')).toHaveLength(1);
    expect(f.events().some(event => ['finish', 'unzip', 'rsync', 'reload'].includes(event.type))).toBe(false);
    expect(f.backups()).toEqual([]);
  });

  it.each([false, true])('reads written download evidence after a runtime failure with saveAs failure %s', (saveFails) => {
    const f = fixture({ configId: extensionId, saveFails, runtimeFailsAfterResult: true });
    const result = f.run('install-extension.mjs', ['--download']);
    expect(result.status).not.toBe(0);
    const evidence = f.events().find(event => event.type === 'browser-result');
    const stored = JSON.parse(readFileSync(evidence.resultPath, 'utf8'));
    expect(result.stderr).toContain('executionError');
    expect(result.stderr).toContain('synthetic runtime failed after result write');
    expect(result.stderr).toContain(evidence.resultPath);
    expect(stored.snapshot).toBe('桥接扩展安装包 版本 1.3.7 下载安装包');
    expect(result.stderr).toContain(stored.snapshot);
    if (saveFails) expect(result.stderr).toContain('synthetic saveAs failed');
    else expect(result.stderr).toContain(stored.path);
    expect(f.events().filter(event => event.type === 'download-click')).toHaveLength(1);
    expect(f.events().filter(event => event.type === 'save-download')).toHaveLength(1);
    expect(f.events().some(event => ['finish', 'unzip', 'rsync', 'reload'].includes(event.type))).toBe(false);
    expect(f.backups()).toEqual([]);
  });

  it('retains download evidence-read failure alongside the original runtime failure', () => {
    const f = fixture({ configId: extensionId, runtimeFailsAfterResult: true, corruptResultAfterWrite: true });
    const result = f.run('install-extension.mjs', ['--download']);
    const evidence = f.events().find(event => event.type === 'browser-result');
    expect(result.status).not.toBe(0);
    expect(result.stderr).toContain('executionError');
    expect(result.stderr).toContain('synthetic runtime failed after result write');
    expect(result.stderr).toContain('resultReadError');
    expect(result.stderr).toContain(evidence.resultPath);
    expect(readFileSync(evidence.resultPath, 'utf8')).toBe('{synthetic-invalid');
    expect(f.events().some(event => ['finish', 'unzip', 'rsync', 'reload'].includes(event.type))).toBe(false);
    expect(f.backups()).toEqual([]);
  });

  it('backs up the canonical root of a symlinked installer target and preserves internal relative links', () => {
    const f = fixture({ configId: extensionId, rootSymlink: true });
    symlinkSync('manifest.json', join(f.loadDir, 'manifest-link.json'));
    const result = f.run('install-extension.mjs', ['--dir', f.sourceDir, '--no-reload']);
    expect(result.status, result.stderr).toBe(0);
    expect(f.events().map(event => event.type)).toEqual(['preflight', 'rsync']);
    expect(lstatSync(f.loadDir).isSymbolicLink()).toBe(true);
    expect(JSON.parse(readFileSync(join(f.loadDir, 'manifest.json'), 'utf8')).version).toBe('1.3.7');
    expect(f.backups()).toHaveLength(1);
    const backup = join(f.directory, f.backups()[0]);
    expect(lstatSync(backup).isSymbolicLink()).toBe(false);
    expect(JSON.parse(readFileSync(join(backup, 'manifest.json'), 'utf8')).version).toBe('1.3.6');
    expect(lstatSync(join(backup, 'manifest-link.json')).isSymbolicLink()).toBe(true);
    expect(readlinkSync(join(backup, 'manifest-link.json'))).toBe('manifest.json');
    expect(JSON.parse(readFileSync(join(backup, 'manifest-link.json'), 'utf8')).version).toBe('1.3.6');
  });

  it.each(['item-not-found', 'name-mismatch', 'load-directory-mismatch', 'load-path-unavailable'])('rejects download identity %s before click, save, finish or extraction', (targetFailure) => {
    const f = fixture({ configId: extensionId, targetFailure });
    const result = f.run('install-extension.mjs', ['--download']);
    expect(result.status).not.toBe(0);
    expect(result.stderr).toContain(targetFailure);
    expect(f.events().map(event => event.type)).toEqual(['preflight']);
    expect(f.backups()).toEqual([]);
    expect(JSON.parse(readFileSync(join(f.loadDir, 'manifest.json'), 'utf8')).version).toBe('1.3.6');
  });

  it('rejects a mismatched download identity before actions when reload is disabled', () => {
    const f = fixture({ configId: extensionId, targetFailure: 'load-directory-mismatch' });
    const result = f.run('install-extension.mjs', ['--download', '--no-reload']);
    expect(result.status).not.toBe(0);
    expect(f.events().map(event => event.type)).toEqual(['preflight']);
    expect(f.backups()).toEqual([]);
  });

  it('preserves every historical publisher backup after a bound preflight', () => {
    const f = fixture({ configId: extensionId });
    writeFileSync(join(f.loadDir, 'old-evidence.txt'), 'original installed evidence');
    const historical = Array.from({ length: 7 }, (_, index) => `hivebridge-rollback-v1.0.${index}-old`);
    for (const backup of historical) {
      mkdirSync(join(f.directory, backup));
      writeFileSync(join(f.directory, backup, 'evidence.txt'), backup);
    }
    const result = f.run('publish.mjs', ['--skip-build']);
    expect(result.status, result.stderr).toBe(0);
    for (const backup of historical) expect(readFileSync(join(f.directory, backup, 'evidence.txt'), 'utf8')).toBe(backup);
    const created = f.backups().filter(backup => !historical.includes(backup));
    expect(created).toHaveLength(1);
    expect(readFileSync(join(f.directory, created[0], 'old-evidence.txt'), 'utf8')).toBe('original installed evidence');
    expect(f.events().map(event => event.type)).toEqual(['preflight', 'rsync']);
  });

  it('refuses a colliding publisher backup without merging evidence or synchronizing', () => {
    const f = fixture({ configId: extensionId, fixedTime: true });
    const backup = join(f.directory, 'hivebridge-rollback-v1.3.6-2026-12-06_00-00-00');
    mkdirSync(backup);
    writeFileSync(join(backup, 'evidence.txt'), 'previous independent backup');
    const result = f.run('publish.mjs', ['--skip-build']);
    expect(result.status).not.toBe(0);
    expect(result.stderr).toContain('不能创建独立备份');
    expect(readFileSync(join(backup, 'evidence.txt'), 'utf8')).toBe('previous independent backup');
    expect(f.events().map(event => event.type)).toEqual(['preflight']);
    expect(JSON.parse(readFileSync(join(f.loadDir, 'manifest.json'), 'utf8')).version).toBe('1.3.6');
  });

  it('keeps publisher dry runs and invalid artifacts free of installation writes', () => {
    const f = fixture({ configId: extensionId });
    const dry = f.run('publish.mjs', ['--skip-build', '--dry-run']);
    expect(dry.status, dry.stderr).toBe(0);
    expect(f.events()).toEqual([]);
    writeFileSync(join(f.root, 'dist/manifest.json'), JSON.stringify({ name: extensionName, version: '1.3.5' }));
    const invalid = f.run('publish.mjs', ['--skip-build']);
    expect(invalid.status).not.toBe(0);
    expect(invalid.stderr).toContain('产物校验未通过');
    expect(f.events().map(event => event.type)).toEqual(['preflight']);
    expect(f.backups()).toEqual([]);
  });

  it.each(['install-extension.mjs', 'publish.mjs'])('requires a bound identity even when %s will not reload', (script) => {
    const f = fixture();
    const args = script === 'publish.mjs' ? ['--skip-build'] : ['--dir', f.sourceDir, '--no-reload'];
    const result = f.run(script, args);
    expect(result.status).not.toBe(0);
    expect(result.stderr).toContain('HIVEBRIDGE_EXTENSION_ID');
    expect(f.events()).toEqual([]);
    expect(f.backups()).toEqual([]);
  });

  it('does not advise another reload after an unknown publisher result', () => {
    const f = fixture({ configId: extensionId, reloadFails: true });
    const result = f.run('publish.mjs', ['--skip-build', '--reload']);
    expect(result.status).not.toBe(0);
    expect(result.stdout + result.stderr).not.toMatch(/点「重新加载」/);
    expect(f.events().filter(event => event.type === 'reload')).toHaveLength(1);
  });

  it.each(['install-extension.mjs', 'publish.mjs'])('preserves complete helper failure evidence at the %s entry', (script) => {
    const f = fixture({ configId: extensionId, reloadFails: true });
    const args = script === 'publish.mjs' ? ['--skip-build', '--reload'] : ['--dir', f.sourceDir];
    const result = f.run(script, args);
    expect(result.status).not.toBe(0);
    for (const text of ['original Timeout 20000ms exceeded', 'before evidence preserved', 'after evidence preserved', 'synthetic-reason', '/synthetic/private/result.json']) {
      expect(result.stderr).toContain(text);
    }
    expect(f.events().filter(event => event.type === 'reload')).toHaveLength(1);
    expect(f.events().some(event => event.type === 'finish')).toBe(false);
  });

  it.each(['item-not-found', 'name-mismatch', 'load-directory-mismatch', 'load-path-unavailable'])('rejects %s in a read-only preflight before installer writes', (targetFailure) => {
    const f = fixture({ configId: extensionId, targetFailure });
    const result = f.run('install-extension.mjs', ['--dir', f.sourceDir]);
    expect(result.status).not.toBe(0);
    expect(result.stderr).toContain(targetFailure);
    expect(f.events().map(event => event.type)).toEqual(['preflight']);
    expect(f.backups()).toEqual([]);
    expect(JSON.parse(readFileSync(join(f.loadDir, 'manifest.json'), 'utf8')).version).toBe('1.3.6');
  });

  it.each(['item-not-found', 'name-mismatch', 'load-directory-mismatch', 'load-path-unavailable'])('rejects %s in a read-only preflight before publisher writes', (targetFailure) => {
    const f = fixture({ configId: extensionId, targetFailure });
    const result = f.run('publish.mjs', ['--skip-build', '--reload']);
    expect(result.status).not.toBe(0);
    expect(result.stderr).toContain(targetFailure);
    expect(f.events().map(event => event.type)).toEqual(['preflight']);
    expect(f.backups()).toEqual([]);
    expect(JSON.parse(readFileSync(join(f.loadDir, 'manifest.json'), 'utf8')).version).toBe('1.3.6');
  });

  it.each(['install-extension.mjs', 'publish.mjs'])('keeps read-only preflight mandatory when reload is disabled in %s', (script) => {
    const f = fixture({ configId: extensionId, targetFailure: 'load-directory-mismatch' });
    const args = script === 'publish.mjs' ? ['--skip-build'] : ['--dir', f.sourceDir, '--no-reload'];
    const result = f.run(script, args);
    expect(result.status).not.toBe(0);
    expect(f.events().map(event => event.type)).toEqual(['preflight']);
    expect(f.backups()).toEqual([]);
    expect(JSON.parse(readFileSync(join(f.loadDir, 'manifest.json'), 'utf8')).version).toBe('1.3.6');
  });

  it.each(['install-extension.mjs', 'publish.mjs'])('ignores malformed unused fallback with complete environment in %s', (script) => {
    const f = fixture({ malformedConfig: true });
    const args = script === 'publish.mjs' ? ['--skip-build', '--reload'] : ['--dir', f.sourceDir];
    const result = f.run(script, args, { HIVEBRIDGE_EXTENSION_ID: extensionId });
    expect(result.status, result.stderr).toBe(0);
    expect(f.events().find(event => event.type === 'reload')?.options.extensionId).toBe(extensionId);
  });

  it.each(['zip', 'dir'])('installs the explicit local %s source after read-only preflight without reloading', (kind) => {
    const f = fixture({ configId: extensionId });
    const path = kind === 'zip' ? join(f.root, 'release/hivebridge-1.3.7.zip') : f.sourceDir;
    const result = f.run('install-extension.mjs', [`--${kind}`, path, '--no-reload']);
    expect(result.status, result.stderr).toBe(0);
    expect(JSON.parse(readFileSync(join(f.loadDir, 'manifest.json'), 'utf8')).version).toBe('1.3.7');
    expect(f.backups()).toHaveLength(1);
    expect(f.events().map(event => event.type)).toEqual(kind === 'zip' ? ['unzip', 'preflight', 'rsync'] : ['preflight', 'rsync']);
    expect(f.events().find(event => event.type === 'preflight').options).toMatchObject({ extensionId, loadDir: f.loadDir, verifyOnly: true });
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
    expect(events[0].type).toBe('preflight');
    expect(events.filter(event => event.type === 'preflight')).toHaveLength(1);
    expect(events.filter(event => event.type === 'space')).toEqual([{ type: 'space', name: 'hivemtk-online' }, { type: 'space', name: 81 }]);
    expect(events.filter(event => event.type === 'download-click')).toEqual([{ type: 'download-click', selector: 'loc=role:button[name="下载安装包"]' }]);
    expect(events.findIndex(event => event.type === 'snapshot')).toBeLessThan(events.findIndex(event => event.type === 'download-click'));
    expect(events.findIndex(event => event.type === 'arm-download')).toBeLessThan(events.findIndex(event => event.type === 'download-click'));
    expect(events.findIndex(event => event.type === 'save-download')).toBeLessThan(events.findIndex(event => event.type === 'finish'));
    expect(events.findIndex(event => event.type === 'preflight')).toBeLessThan(events.findIndex(event => event.type === 'unzip'));
    expect(events.filter(event => event.type === 'save-download')[0].path).not.toBe('/tmp/hivebridge-downloaded.zip');
  });

  it('keeps a first downloaded installation at the manual loading boundary without preflight or reload', () => {
    const f = fixture({ installed: false });
    const result = f.run('install-extension.mjs', ['--download']);
    expect(result.status).toBe(2);
    expect(result.stderr).toContain('manual-required');
    expect(result.stdout).not.toContain('安装链完成');
    const types = f.events().map(event => event.type);
    expect(types.filter(type => ['download-click', 'save-download', 'finish', 'unzip', 'manual'].includes(type))).toEqual(['download-click', 'save-download', 'finish', 'unzip', 'manual']);
    expect(types.some(type => ['preflight', 'reload', 'rsync'].includes(type))).toBe(false);
  });

  it.each(['login', 'offline'])('keeps the %s page open without download or install actions', (browserFailure) => {
    const f = fixture({ configId: extensionId, browserFailure });
    const result = f.run('install-extension.mjs', ['--download']);
    expect(result.status).not.toBe(0);
    expect(f.events().some(event => ['download-click', 'finish', 'rsync', 'reload'].includes(event.type))).toBe(false);
    expect(f.backups()).toEqual([]);
  });
});
