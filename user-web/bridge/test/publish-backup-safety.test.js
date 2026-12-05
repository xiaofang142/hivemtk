// @vitest-environment node
import { describe, expect, it } from 'vitest';
import { mkdtempSync, mkdirSync, writeFileSync, readFileSync, readdirSync, copyFileSync, existsSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { resolve, join } from 'node:path';
import { spawnSync } from 'node:child_process';
import { pathToFileURL } from 'node:url';

const scripts = resolve('scripts');
const name = '合成HiveBridge发行测试';
const extensionId = 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa';
const fixedDate = '2026-11-17T06:00:00.000Z';

function fixture() {
  const directory = mkdtempSync(join(tmpdir(), 'hivebridge-publish-contract-'));
  const root = join(directory, 'bridge');
  const load = join(directory, 'loaded');
  const bin = join(directory, 'bin');
  const home = join(directory, 'home');
  const preflight = join(directory, 'preflight.json');
  mkdirSync(join(root, 'scripts/lib'), { recursive: true });
  mkdirSync(join(root, 'dist'));
  mkdirSync(join(root, 'release'));
  mkdirSync(load);
  mkdirSync(bin);
  mkdirSync(home);
  copyFileSync(join(scripts, 'publish.mjs'), join(root, 'scripts/publish.mjs'));
  copyFileSync(join(scripts, 'lib/ego-browser.mjs'), join(root, 'scripts/lib/ego-browser.mjs'));
  writeFileSync(join(root, 'package.json'), JSON.stringify({ version: '1.3.7', type: 'module' }));
  const manifest = { name, version: '1.3.7' };
  writeFileSync(join(root, 'manifest.json'), JSON.stringify(manifest));
  writeFileSync(join(root, 'dist/manifest.json'), JSON.stringify(manifest));
  writeFileSync(join(root, 'dist/popup.js'), 'const server = "https://service.example.test";');
  writeFileSync(join(root, 'release/hivebridge-1.3.7.zip'), '合成归档，解包命令由桩校验');
  writeFileSync(join(load, 'manifest.json'), JSON.stringify({ name, version: '1.3.6' }));
  writeFileSync(join(load, 'old-evidence.txt'), '必须保留的旧版本证据');
  writeFileSync(join(bin, 'unzip'), `#!${process.execPath}\nprocess.stdout.write(${JSON.stringify(JSON.stringify(manifest))});\n`, { mode: 0o755 });
  const synced = join(directory, 'rsync-receipt.txt');
  writeFileSync(join(bin, 'rsync'), `#!${process.execPath}
    const fs = require('node:fs');
    const args = process.argv.slice(2);
    fs.writeFileSync(${JSON.stringify(synced)}, JSON.stringify(args));
    fs.copyFileSync(args[args.length-2] + 'manifest.json', args[args.length-1] + 'manifest.json');
  `, { mode: 0o755 });
  writeFileSync(join(bin, 'ego-browser'), `#!${process.execPath}
    const fs = require('node:fs');
    const item = {
      id: ${JSON.stringify(extensionId)},
      data: { id: ${JSON.stringify(extensionId)}, name: ${JSON.stringify(name)}, location: 'UNPACKED', path: ${JSON.stringify(load)} },
      getClientRects: () => [{}],
      shadowRoot: { querySelector: selector => selector === '#name' ? { textContent: ${JSON.stringify(name)} }
        : selector === '#extension-version' ? { textContent: '1.3.6' } : null },
    };
    const list = { shadowRoot: { querySelector: selector => selector === 'extensions-item[id="${extensionId}"]' ? item : null } };
    const manager = { shadowRoot: { querySelector: selector => selector === 'extensions-item-list' ? list : null } };
    globalThis.document = { querySelector: selector => selector === 'extensions-manager' ? manager : null };
    globalThis.taskSpace = async space => {
      if (space !== 'hivemtk-local') throw new Error('unexpected browser space');
      return {
        spaceId: 81,
        page: () => ({
          goto: async url => { if (url !== 'chrome://extensions/') throw new Error('unexpected browser URL'); },
          waitForFunction: async (fn, arg) => { if (!await fn(arg)) throw new Error('synthetic target unavailable'); },
          snapshot: async () => 'synthetic extension identity before backup',
          evaluate: async (fn, arg) => fn(arg),
          click: async () => { throw new Error('unexpected extension reload'); },
        }),
        finish: async () => { throw new Error('unexpected browser cleanup'); },
      };
    };
    const script = process.argv.at(-1);
    const installedVersion = JSON.parse(fs.readFileSync(${JSON.stringify(join(load, 'manifest.json'))}, 'utf8')).version;
    const synchronized = fs.existsSync(${JSON.stringify(synced)});
    import('data:text/javascript;base64,' + Buffer.from(script).toString('base64')).then(() => {
      const resultPath = JSON.parse(script.match(/const RESULT = (".*");/)[1]);
      fs.writeFileSync(${JSON.stringify(preflight)}, JSON.stringify({ installedVersion, synchronized,
        result: JSON.parse(fs.readFileSync(resultPath, 'utf8')) }), { flag: 'wx' });
    }).catch(error => { console.error(error); process.exitCode = 1; });
  `, { mode: 0o755 });
  const wrapper = join(root, 'run.mjs');
  writeFileSync(wrapper, `const OriginalDate = Date;
    globalThis.Date = class extends OriginalDate {
      constructor(...args) { super(...(args.length ? args : [${JSON.stringify(fixedDate)}])); }
      static now() { return OriginalDate.parse(${JSON.stringify(fixedDate)}); }
    };
    await import(${JSON.stringify(pathToFileURL(join(root, 'scripts/publish.mjs')).href)});
  `);
  const run = (...args) => spawnSync(process.execPath, [wrapper, '--skip-build', ...args], {
    cwd: root, encoding: 'utf8', timeout: 15000, env: { ...process.env, HOME: home, PATH: `${bin}:${process.env.PATH}`,
      HIVEBRIDGE_LOAD_DIR: load, HIVEBRIDGE_EXTENSION_ID: extensionId, BRIDGE_ONLINE_SERVER: 'https://service.example.test' },
  });
  return { directory, root, load, synced, preflight, run };
}

function expectBoundPreflight(f) {
  expect(JSON.parse(readFileSync(f.preflight, 'utf8'))).toMatchObject({
    installedVersion: '1.3.6', synchronized: false,
    result: { ok: true, extensionId, spaceId: 81, version: '1.3.6', beforeSnapshot: 'synthetic extension identity before backup' },
  });
}

describe('发行备份只增不删', () => {
  it('安装不会删除或修改第六份以外的旧回滚副本', () => {
    const f = fixture();
    const backups = Array.from({ length: 7 }, (_, index) => `hivebridge-rollback-v1.0.${index}-old`);
    for (const backup of backups) {
      mkdirSync(join(f.directory, backup));
      writeFileSync(join(f.directory, backup, 'evidence.txt'), backup);
    }
    const result = f.run();
    expect(result.status, result.stderr).toBe(0);
    expectBoundPreflight(f);
    for (const backup of backups) {
      expect(existsSync(join(f.directory, backup, 'evidence.txt')), backup).toBe(true);
      expect(readFileSync(join(f.directory, backup, 'evidence.txt'), 'utf8')).toBe(backup);
    }
    const created = readdirSync(f.directory).filter(entry => entry.startsWith('hivebridge-rollback-') && !backups.includes(entry));
    expect(created).toHaveLength(1);
    expect(readFileSync(join(f.directory, created[0], 'old-evidence.txt'), 'utf8')).toBe('必须保留的旧版本证据');
    expect(JSON.parse(readFileSync(join(f.load, 'manifest.json'), 'utf8')).version).toBe('1.3.7');
  });

  it('同秒备份路径已存在时，不合并旧证据、不开始安装', () => {
    const f = fixture();
    const backup = join(f.directory, 'hivebridge-rollback-v1.3.6-2026-11-17_06-00-00');
    mkdirSync(backup);
    writeFileSync(join(backup, 'old-evidence.txt'), '前次独立备份，禁止覆盖');
    const result = f.run();
    expect(result.status).not.toBe(0);
    expect(result.stderr).toContain('不能创建独立备份');
    expectBoundPreflight(f);
    expect(readFileSync(join(backup, 'old-evidence.txt'), 'utf8')).toBe('前次独立备份，禁止覆盖');
    expect(existsSync(f.synced)).toBe(false);
    expect(JSON.parse(readFileSync(join(f.load, 'manifest.json'), 'utf8')).version).toBe('1.3.6');
  });

  it('错误产物在备份前拒绝，dry-run不创建备份或同步', () => {
    const f = fixture();
    const dry = f.run('--dry-run');
    expect(dry.status, dry.stderr).toBe(0);
    expect(existsSync(f.preflight)).toBe(false);
    expect(readdirSync(f.directory).filter(entry => entry.startsWith('hivebridge-rollback-'))).toEqual([]);
    expect(existsSync(f.synced)).toBe(false);
    writeFileSync(join(f.root, 'dist/manifest.json'), JSON.stringify({ name, version: '1.3.5' }));
    const invalid = f.run();
    expect(invalid.status).not.toBe(0);
    expect(invalid.stderr).toContain('产物校验未通过');
    expectBoundPreflight(f);
    expect(existsSync(f.synced)).toBe(false);
    expect(readdirSync(f.directory).filter(entry => entry.startsWith('hivebridge-rollback-'))).toEqual([]);
  });
});
