// @vitest-environment node
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { existsSync, mkdtempSync, readFileSync, realpathSync, symlinkSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

const calls = vi.hoisted(() => ({ runtime: null, scripts: [] }));
vi.mock('node:child_process', async (importOriginal) => {
  const actual = await importOriginal();
  return {
    ...actual,
    execFileSync: vi.fn((_command, args) => {
      const script = args.at(-1);
      calls.scripts.push(script);
      const wrapper = `
        import fs from 'node:fs';
        import { syncBuiltinESMExports } from 'node:module';
        const fixture = ${JSON.stringify(calls.runtime)};
        let current = fixture.delayedTarget ? [] : fixture.items;
        const record = (event) => {
          const entries = fs.existsSync(fixture.eventsPath) ? JSON.parse(fs.readFileSync(fixture.eventsPath, 'utf8')) : [];
          entries.push(event);
          fs.writeFileSync(fixture.eventsPath, JSON.stringify(entries));
        };
        const resolvePath = fs.realpathSync;
        fs.realpathSync = (path, ...args) => {
          if (path === fixture.trackedLoadedPath) {
            record({ type: 'resolve-loaded-path', path });
            if (fixture.pathFailure) {
              const error = new Error(fixture.pathFailure + ': synthetic browser path resolution failed, realpath ' + path);
              Object.assign(error, { code: fixture.pathFailure, syscall: 'realpath', path });
              throw error;
            }
          }
          return resolvePath(path, ...args);
        };
        syncBuiltinESMExports();
        const itemNode = (item) => ({
          id: item.id,
          data: { id: item.id, name: item.name, location: item.location || 'UNPACKED', path: item.path ?? fixture.loadDir },
          getClientRects: () => [{}],
          shadowRoot: { querySelector: (selector) => {
            if (selector === '#name') return { textContent: item.name };
            if (selector === '#extension-version' || selector === '#version') return { textContent: item.version };
            if (selector === '#dev-reload-button' && item.withButton !== false) return {
              setAttribute: (attribute, value) => record({ type: 'mark-reload', attribute, value }),
              click: () => { record({ type: 'forbidden-dom-click' }); throw new Error('DOM clicks bypass explicit page actions'); },
            };
            return null;
          } },
        });
        const list = { shadowRoot: {
          querySelectorAll: () => current.map(itemNode),
          querySelector: (selector) => {
            const id = /extensions-item(?:\\[id="([a-p]{32})"\\]|#([a-p]{32}))/.exec(selector);
            const item = current.find((candidate) => candidate.id === (id?.[1] || id?.[2]));
            return item ? itemNode(item) : null;
          },
        } };
        const manager = { shadowRoot: { querySelector: (selector) => selector === 'extensions-item-list' ? list : null } };
        globalThis.document = { querySelector: (selector) => selector === 'extensions-manager' ? manager : null };
        globalThis.taskSpace = async (name) => {
          record({ type: 'space', name });
          return {
            spaceId: 77,
            page: () => ({
              goto: async (url) => record({ type: 'goto', url }),
              waitForFunction: async (fn, arg) => {
                if (fixture.waitFailure && current === fixture.afterItems) throw new Error(fixture.waitFailure);
                if (fixture.delayedTarget && current.length === 0 && !await fn(arg)) {
                  record({ type: 'target-arrived' }); current = fixture.items;
                }
                if (await fn(arg)) return true;
                const error = new Error('page.waitForFunction: Timeout 20000ms exceeded');
                error.name = 'TimeoutError';
                throw error;
              },
              snapshot: async () => {
                record({ type: 'snapshot' });
                if (fixture.afterSnapshotFails && current === fixture.afterItems) throw new Error('synthetic after snapshot failed');
                return JSON.stringify(current);
              },
              evaluate: async (fn, arg) => { record({ type: 'evaluate' }); return fn(arg); },
              click: async (selector) => {
                if (selector !== '[data-hivebridge-reload-target="' + fixture.extensionId + '"]') throw new Error('reload selector did not use the marked button of the explicit extension ID');
                record({ type: 'click', selector });
                if (fixture.clickFails) throw new Error('synthetic click failed');
                if (fixture.afterItems) current = fixture.afterItems;
              },
            }),
            finish: async () => {
              record({ type: 'finish' });
              if (fixture.finishFails) throw new Error('synthetic finish failed');
            },
          };
        };
        await import('data:text/javascript;base64,' + Buffer.from(${JSON.stringify(script)}, 'utf8').toString('base64'));
      `;
      const run = actual.spawnSync(process.execPath, ['--input-type=module', '-e', wrapper], { encoding: 'utf8' });
      if (run.status !== 0) throw new Error(run.stderr || `mocked browser script exited ${run.status}`);
      if (calls.runtime?.runtimeFailsAfterResult) throw new Error('synthetic runtime failed after writing evidence');
    }),
  };
});

import { reloadExtension, tryLoadUnpacked } from '../scripts/lib/ego-browser.mjs';

const NAME = 'HiveBridge 蜂桥 — 抖音/小红书/TikTok/闲鱼/快手/京东/B站/微博 私信桥接';
const ID = 'ijjfoaghckkdimglbbgdhhagkhemhnam';
const OTHER_ID = 'bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb';
const item = (version = '1.3.8', options = {}) => ({ name: NAME, version, id: ID, ...options });

beforeEach(() => { calls.scripts = []; calls.runtime = null; });

function runBrowser({ items = [item()], afterItems = [item('1.3.9')], extensionId = ID, clickFails = false, finishFails = false, waitFailure = '', afterSnapshotFails = false, verifyOnly = false, delayedTarget = false, directoryAlias = false, runtimeFailsAfterResult = false, expectedVersion, trackedLoadedPath = '', pathFailure = '' } = {}) {
  const directory = mkdtempSync(join(tmpdir(), 'bridge-reload-test-'));
  const resultPath = join(directory, 'result.json');
  const eventsPath = join(directory, 'events.json');
  const loadDir = directoryAlias ? join(directory, 'alias') : directory;
  if (directoryAlias) symlinkSync(directory, loadDir, 'dir');
  calls.runtime = { items, afterItems, extensionId, eventsPath, clickFails, finishFails, waitFailure, afterSnapshotFails, delayedTarget, runtimeFailsAfterResult, loadDir: directory, trackedLoadedPath, pathFailure };
  const result = reloadExtension({ name: NAME, expectVersion: expectedVersion === undefined ? (verifyOnly ? '1.3.8' : '1.3.9') : expectedVersion, extensionId, resultPath, verifyOnly, loadDir });
  return { result, events: existsSync(eventsPath) ? JSON.parse(readFileSync(eventsPath, 'utf8')) : [] };
}

describe('reloadExtension explicit browser actions', () => {
  it.each(['1.3.9', null])('preserves the observed version during identity-only preflight with disk expectation %s', (expectedVersion) => {
    const { result, events } = runBrowser({ verifyOnly: true, expectedVersion });
    expect(result.ok, JSON.stringify(result)).toBe(true);
    expect(result.version).toBe('1.3.8');
    expect(result.beforeSnapshot).toContain('1.3.8');
    expect(events.some(event => event.type === 'click' || event.type === 'finish')).toBe(false);
  });

  it.each(['ENOENT', 'EACCES'])('retains the original %s browser path resolution failure and both sides after one attempt', (pathFailure) => {
    const browserLoadedPath = '/synthetic/browser-unresolvable-extension';
    const { result, events } = runBrowser({ verifyOnly: true, items: [item('1.3.8', { path: browserLoadedPath })], trackedLoadedPath: browserLoadedPath, pathFailure });
    expect(result).toMatchObject({ ok: false, reason: 'load-path-unresolvable', pathBinding: {
      browserLoadedPath,
      expandedBrowserPath: browserLoadedPath,
      error: { code: pathFailure, syscall: 'realpath', path: browserLoadedPath },
    } });
    expect(result.pathBinding.requestedPath).toBe(calls.runtime.loadDir);
    expect(result.pathBinding.requestedCanonicalPath).toBe(realpathSync(calls.runtime.loadDir));
    expect(result.pathBinding.error.message).toContain('synthetic browser path resolution failed');
    expect(result.pathBinding.error.stack).toContain(pathFailure);
    expect(events.filter(event => event.type === 'resolve-loaded-path')).toEqual([{ type: 'resolve-loaded-path', path: browserLoadedPath }]);
    expect(events.some(event => event.type === 'click' || event.type === 'finish')).toBe(false);
    expect(JSON.parse(readFileSync(result.resultPath, 'utf8')).pathBinding).toEqual(result.pathBinding);
  });

  it('records both resolved directories once when the browser path resolves to a different target', () => {
    const browserLoadedPath = mkdtempSync(join(tmpdir(), 'bridge-resolved-different-'));
    const { result, events } = runBrowser({ verifyOnly: true, items: [item('1.3.8', { path: browserLoadedPath })], trackedLoadedPath: browserLoadedPath });
    expect(result).toMatchObject({ ok: false, reason: 'load-directory-mismatch', pathBinding: {
      browserLoadedPath,
      resolvedBrowserPath: realpathSync(browserLoadedPath),
    } });
    expect(result.pathBinding.requestedCanonicalPath).toBe(realpathSync(calls.runtime.loadDir));
    expect(result.pathBinding.error).toBeUndefined();
    expect(events.filter(event => event.type === 'resolve-loaded-path')).toHaveLength(1);
    expect(events.some(event => event.type === 'click' || event.type === 'finish')).toBe(false);
  });

  it('waits for the exact target card when the container arrives before the target', () => {
    const { result, events } = runBrowser({ delayedTarget: true });
    expect(result.ok, JSON.stringify(result)).toBe(true);
    expect(events.some(event => event.type === 'target-arrived')).toBe(true);
    expect(events.filter(event => event.type === 'click')).toHaveLength(1);
  });

  it('binds the explicit target to its canonical unpacked directory without clicking during preflight', () => {
    const { result, events } = runBrowser({ verifyOnly: true });
    expect(result.ok, JSON.stringify(result)).toBe(true);
    expect(result.extensionId).toBe(ID);
    expect(result.loadDir).toBeTruthy();
    expect(result.beforeSnapshot).toContain(ID);
    expect(events.some(event => event.type === 'click' || event.type === 'finish')).toBe(false);
  });

  it('compares canonical directories when the requested load path is a symlink', () => {
    const { result, events } = runBrowser({ verifyOnly: true, directoryAlias: true });
    expect(result.ok, JSON.stringify(result)).toBe(true);
    expect(result.loadDir).toBe(realpathSync(calls.runtime.loadDir));
    expect(events.some(event => event.type === 'click' || event.type === 'finish')).toBe(false);
  });

  it('rejects the same name and version bound to another existing directory', () => {
    const otherDirectory = mkdtempSync(join(tmpdir(), 'bridge-other-loaded-'));
    const { result, events } = runBrowser({ verifyOnly: true, items: [item('1.3.8', { path: otherDirectory })] });
    expect(result).toMatchObject({ ok: false, reason: 'load-directory-mismatch' });
    expect(events.some(event => event.type === 'click' || event.type === 'finish')).toBe(false);
  });

  it.each([
    { path: '/synthetic/another-loaded-directory', reason: 'load-path-unresolvable' },
    { path: '', reason: 'load-path-unavailable' },
    { path: 'relative/directory', reason: 'load-path-unavailable' },
    { location: 'FROM_STORE', reason: 'not-unpacked' },
  ])('rejects an unbound target during read-only preflight: $reason', ({ reason, ...properties }) => {
    const { result, events } = runBrowser({ verifyOnly: true, items: [item('1.3.8', properties)] });
    expect(result.ok).toBe(false);
    expect(result.reason).toBe(reason);
    expect(events.some(event => event.type === 'click' || event.type === 'finish')).toBe(false);
  });

  it('returns the private result evidence path with the original failure', () => {
    const { result } = runBrowser({ afterItems: [item()], afterSnapshotFails: true });
    expect(result.ok).toBe(false);
    expect(result.resultPath).toBeTruthy();
    const stored = JSON.parse(readFileSync(result.resultPath, 'utf8'));
    expect(stored.waitError).toBe(result.waitError);
    expect(stored.beforeSnapshot).toBe(result.beforeSnapshot);
  });

  it('preserves written evidence when the browser runtime subsequently fails', () => {
    const { result, events } = runBrowser({ afterItems: [item()], afterSnapshotFails: true, runtimeFailsAfterResult: true });
    expect(result).toMatchObject({ ok: false, step: 'ego-browser', error: 'synthetic after snapshot failed' });
    expect(result.executionError).toContain('runtime failed after writing evidence');
    expect(result.waitError).toContain('Timeout 20000ms exceeded');
    expect(result.beforeSnapshot).toContain(ID);
    expect(JSON.parse(readFileSync(result.resultPath, 'utf8')).waitError).toBe(result.waitError);
    expect(events.filter(event => event.type === 'click')).toHaveLength(1);
    expect(events.some(event => event.type === 'finish')).toBe(false);
  });

  it('reads a snapshot, clicks one exact extension ID and verifies its version before finishing separately', () => {
    const { result, events } = runBrowser();
    expect(result.ok, JSON.stringify(result)).toBe(true);
    expect(result.version).toBe('1.3.9');
    expect(result.extensionId).toBe(ID);
    expect(events.filter(({ type }) => type === 'space')).toEqual([{ type: 'space', name: 'hivemtk-local' }, { type: 'space', name: 77 }]);
    expect(events.filter(({ type }) => type === 'click')).toEqual([{ type: 'click', selector: `[data-hivebridge-reload-target="${ID}"]` }]);
    expect(events.filter(({ type }) => type === 'snapshot')).toHaveLength(2);
    expect(events.findIndex(({ type }) => type === 'snapshot')).toBeLessThan(events.findIndex(({ type }) => type === 'click'));
    expect(events.at(-1).type).toBe('finish');
    expect(events.some(({ type }) => type === 'forbidden-dom-click')).toBe(false);
  });

  it('keeps the configured identity when another extension has the same name', () => {
    const { result, events } = runBrowser({ items: [item(), item('1.3.8', { id: OTHER_ID })] });
    expect(result.ok).toBe(true);
    expect(result.extensionId).toBe(ID);
    expect(events.filter(({ type }) => type === 'click')).toHaveLength(1);
  });

  it('refuses a missing reload button without clicking or finishing the evidence page', () => {
    const { result, events } = runBrowser({ items: [item('1.3.8', { withButton: false })] });
    expect(result.ok).toBe(false);
    expect(result.reason).toBe('reload-button-missing');
    expect(events.some(({ type }) => type === 'click' || type === 'finish')).toBe(false);
  });

  it('refuses a missing explicit ID even if an identically named extension exists', () => {
    const { result, events } = runBrowser({ items: [item('1.3.8', { id: OTHER_ID })] });
    expect(result.ok).toBe(false);
    expect(result.reason).toBe('item-not-found');
    expect(events.some(({ type }) => type === 'click')).toBe(false);
  });

  it('refuses an ID whose name does not match the expected extension', () => {
    const { result, events } = runBrowser({ items: [item('1.3.8', { name: '另一个扩展' })] });
    expect(result.ok).toBe(false);
    expect(result.reason).toBe('name-mismatch');
    expect(events.some(({ type }) => type === 'click')).toBe(false);
  });

  it('refuses a changed or disappeared ID after reload without clicking an alternative', () => {
    const { result, events } = runBrowser({ afterItems: [item('1.3.9', { id: OTHER_ID })] });
    expect(result.ok).toBe(false);
    expect(result.step).toBe('identity-mismatch');
    expect(result.waitError).toContain('Timeout 20000ms exceeded');
    expect(result.beforeSnapshot).toContain(ID);
    expect(result.afterSnapshot).toContain(OTHER_ID);
    expect(events.filter(({ type }) => type === 'click')).toHaveLength(1);
    expect(events.some(({ type }) => type === 'finish')).toBe(false);
  });

  it('does not let another extension with the expected version mask the target version mismatch', () => {
    const { result } = runBrowser({ afterItems: [item(), item('1.3.9', { id: OTHER_ID })] });
    expect(result.ok).toBe(false);
    expect(result.step).toBe('version-mismatch');
    expect(result.waitError).toContain('Timeout 20000ms exceeded');
    expect(result.afterSnapshot).toContain('1.3.8');
  });

  it.each(['', 'not-an-extension-id', 'A'.repeat(32)])('rejects an invalid explicit identity %j before launching the browser', (extensionId) => {
    const { result } = runBrowser({ extensionId });
    expect(result).toMatchObject({ ok: false, step: 'arguments' });
    expect(calls.scripts).toEqual([]);
  });

  it('reports a failed explicit click without cleanup or retry', () => {
    const { result, events } = runBrowser({ clickFails: true });
    expect(result.ok).toBe(false);
    expect(events.filter(({ type }) => type === 'click')).toHaveLength(1);
    expect(events.some(({ type }) => type === 'finish')).toBe(false);
  });

  it('preserves a non-timeout wait failure without cleanup or another click', () => {
    const { result, events } = runBrowser({ waitFailure: 'synthetic browser disconnected' });
    expect(result).toMatchObject({ ok: false, step: 'exception', error: 'synthetic browser disconnected' });
    expect(events.filter(({ type }) => type === 'click')).toHaveLength(1);
    expect(events.some(({ type }) => type === 'finish')).toBe(false);
  });

  it('retains the original timeout when the after snapshot also fails', () => {
    const { result, events } = runBrowser({ afterItems: [item()], afterSnapshotFails: true });
    expect(result).toMatchObject({ ok: false, step: 'version-timeout', error: 'synthetic after snapshot failed' });
    expect(result.waitError).toContain('Timeout 20000ms exceeded');
    expect(result.beforeSnapshot).toContain(ID);
    expect(events.filter(({ type }) => type === 'click')).toHaveLength(1);
    expect(events.some(({ type }) => type === 'finish')).toBe(false);
  });

  it('reports cleanup failure without losing the confirmed extension identity', () => {
    const { result } = runBrowser({ finishFails: true });
    expect(result).toMatchObject({ ok: false, step: 'cleanup', extensionId: ID, version: '1.3.9' });
  });

  it('preserves existing result evidence without starting a browser', () => {
    const resultPath = join(mkdtempSync(join(tmpdir(), 'bridge-existing-reload-')), 'result.json');
    writeFileSync(resultPath, 'prior evidence');
    expect(reloadExtension({ name: NAME, expectVersion: '1.3.9', extensionId: ID, resultPath })).toMatchObject({ ok: false, step: 'result-exists' });
    expect(readFileSync(resultPath, 'utf8')).toBe('prior evidence');
    expect(calls.scripts).toEqual([]);
  });

  it('keeps dry runs free of browser actions', () => {
    expect(reloadExtension({ name: NAME, expectVersion: '1.3.9', extensionId: ID, dryRun: true })).toEqual({ ok: true, dryRun: true });
    expect(calls.scripts).toEqual([]);
  });

  it('hands first unpacked loading to the user without opening or controlling a native chooser', async () => {
    const result = await tryLoadUnpacked({ name: NAME, loadDir: '/synthetic/first-load' });
    expect(result).toMatchObject({ ok: false, reason: 'manual-required', loadDir: '/synthetic/first-load' });
    expect(calls.scripts).toEqual([]);
  });
});
