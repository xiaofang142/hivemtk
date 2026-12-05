// @vitest-environment node
import { describe, expect, it, vi } from 'vitest';
import { mkdtempSync, readFileSync, writeFileSync, existsSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

const calls = vi.hoisted(() => ({ runtime: null, scripts: [] }));
vi.mock('node:child_process', async (importOriginal) => {
  const actual = await importOriginal();
  const { createRequire } = await import('node:module');
  const jsdomPath = createRequire(import.meta.url).resolve('jsdom');
  return {
    ...actual,
    execFileSync: vi.fn((_command, args) => {
      const script = args.at(-1);
      const runtime = calls.runtime;
      calls.scripts.push(script);
      const wrapper = `
        import fs from 'node:fs';
        const { JSDOM } = await import(${JSON.stringify(jsdomPath)});
        const RESULT = ${JSON.stringify(runtime.resultPath)};
        const REQUESTS = ${JSON.stringify(runtime.requestPath)};
        const FAILURE = ${JSON.stringify(runtime.failAt || '')};
        const EVENTS = ${JSON.stringify(runtime.eventPath)};
        const record = (event) => {
          const entries = fs.existsSync(EVENTS) ? JSON.parse(fs.readFileSync(EVENTS, 'utf8')) : [];
          entries.push(event);
          fs.writeFileSync(EVENTS, JSON.stringify(entries));
        };
        globalThis.localStorage = { getItem: () => FAILURE === 'login' ? '' : 'synthetic-admin-token' };
        const pageStates = ${JSON.stringify(runtime.pageStates || [{ text: '资产市场' }])};
        let stateIndex = 0;
        const dom = new JSDOM('<!doctype html><html><body></body></html>');
        globalThis.document = dom.window.document;
        Object.defineProperty(dom.window.HTMLElement.prototype, 'innerText', {
          get() { return this.textContent; },
        });
        Object.defineProperty(document.body, 'innerText', {
          get: () => FAILURE === 'login' || FAILURE === 'stale-login' ? '登录' : pageStates[stateIndex].text,
        });
        const renderPage = () => {
          const state = pageStates[stateIndex];
          const root = document.createElement('div');
          const packageCard = document.createElement('section');
          packageCard.className = 'el-card';
          const heading = document.createElement('header');
          heading.textContent = '桥接扩展安装包';
          packageCard.append(heading);
          const table = document.createElement('table');
          table.className = 'el-descriptions__table is-bordered';
          const body = document.createElement('tbody');
          for (const field of state.fields || []) {
            const row = document.createElement('tr');
            const label = document.createElement('td');
            label.className = 'el-descriptions__cell el-descriptions__label is-bordered-label';
            label.textContent = field.label;
            const content = document.createElement('td');
            content.className = 'el-descriptions__cell el-descriptions__content is-bordered-content';
            content.textContent = field.value;
            row.append(label, content);
            body.append(row);
          }
          table.append(body);
          const descriptions = document.createElement('div');
          descriptions.className = 'el-descriptions';
          descriptions.append(table);
          packageCard.append(descriptions);
          if (state.warning) {
            const warning = document.createElement('div');
            warning.className = 'el-alert el-alert--warning';
            warning.textContent = state.warning;
            packageCard.append(warning);
          }
          const installationCard = document.createElement('section');
          installationCard.className = 'el-card mt-4';
          if (state.unrelatedWarning) {
            const warning = document.createElement('div');
            warning.className = 'el-alert el-alert--warning';
            warning.textContent = state.unrelatedWarning;
            installationCard.append(warning);
          }
          root.append(packageCard, installationCard);
          document.body.replaceChildren(root);
        };
        renderPage();
        globalThis.fetch = async (url, init = {}) => {
          const path = String(url);
          const method = init.method || 'GET';
          const request = { path, method, body: init.body || null };
          const requests = fs.existsSync(REQUESTS) ? JSON.parse(fs.readFileSync(REQUESTS, 'utf8')) : [];
          requests.push(request);
          fs.writeFileSync(REQUESTS, JSON.stringify(requests));
          let response;
          if (path.includes('/file-assets')) {
            response = { code: 200, data: { asset_id: 'ast-synthetic-1', status: 'pending', file_url: '/synthetic/file.zip', file_sha256: '${'a'.repeat(64)}', version: '1.0.0', size_bytes: 7 } };
          } else if (FAILURE === 'detail' && path.endsWith('/assets/46')) {
            response = { code: 409, msg: 'snapshot unavailable' };
          } else if (path.includes('/assets?')) {
            response = { code: 200, data: { list: [{ id: 46, asset_id: 'ast-synthetic-1' }] } };
          } else if (path.endsWith('/assets/46')) {
            response = { code: 200, data: { id: 46, asset_id: 'ast-synthetic-1', version_info: { version: '1.0.0' }, review_identity: { version_id: 88, sha256: '${'a'.repeat(64)}', status: 'pending', revision: 3 } } };
          } else if (path.endsWith('/batch-publish')) {
            const body = JSON.parse(init.body || '{}');
            response = FAILURE === 'publish'
              ? { code: 409, msg: 'stale review snapshot' }
              : body.targets?.[0]?.review_identity
              ? { code: 200, data: { approved: 1 } }
              : { code: 400, msg: 'missing review target' };
          } else {
            response = { code: 404, msg: 'unexpected route' };
          }
          return { status: response.code === 200 ? 200 : response.code, text: async () => JSON.stringify(response) };
        };
        globalThis.listTaskSpaces = async () => [];
        globalThis.taskSpace = async (name) => {
          record({ type: 'space', name });
          return {
          spaceId: 71,
          page: () => ({
            goto: async () => record({ type: 'goto' }),
            waitForFunction: async (fn, arg, options) => {
              if (${JSON.stringify(runtime.waitFailure || '')}) throw new Error(${JSON.stringify(runtime.waitFailure || '')});
              while (true) {
                const ready = Boolean(fn(arg));
                record({ type: 'wait', text: document.body.innerText, ready });
                if (ready) return true;
                if (stateIndex + 1 === pageStates.length) {
                  const error = new Error('page.waitForFunction: Timeout ' + options.timeout + 'ms exceeded');
                  error.name = 'TimeoutError';
                  record({ type: 'wait-rejected', name: error.name, message: error.message });
                  throw error;
                }
                stateIndex++;
                renderPage();
                await Promise.resolve();
              }
            },
            snapshot: async () => {
              if (${Boolean(runtime.snapshotFailure)}) throw new Error('synthetic snapshot unavailable');
              record({ type: 'snapshot', text: document.body.innerText });
              return document.body.innerText;
            },
            evaluate: async (fn, arg) => { record({ type: 'evaluate' }); return fn(arg); },
          }),
          finish: async () => record({ type: 'finish' }),
          };
        };
        (async () => { await import('data:text/javascript;base64,' + Buffer.from(${JSON.stringify(script)}, 'utf8').toString('base64')); })()
          .catch((error) => { fs.writeFileSync(RESULT, JSON.stringify({ ok: false, step: 'runtime', error: String(error) })); process.exitCode = 2; });
      `;
      const run = actual.spawnSync(process.execPath, ['--input-type=module', '-e', wrapper], { encoding: 'utf8' });
      if (run.status !== 0) throw new Error(run.stderr || `mocked browser script exited ${run.status}`);
    }),
  };
});

import { uploadExtensionAsset, verifyTenantExtensionPage } from '../scripts/lib/platform-asset.mjs';

const API_BASE = 'https://manageapi.xapptool.cn';

function runUpload(failAt = '', options = {}) {
  const directory = mkdtempSync(join(tmpdir(), 'fa16-bridge-contract-'));
  const zipPath = join(directory, 'synthetic.zip');
  const resultPath = join(directory, 'result.json');
  const requestPath = join(directory, 'requests.json');
  const eventPath = join(directory, 'events.json');
  writeFileSync(zipPath, 'synthetic zip bytes');
  calls.runtime = { resultPath, requestPath, eventPath, failAt };
  const result = uploadExtensionAsset({ zipPath, name: 'synthetic', version: '1.0.0', resultPath, ...options });
  return {
    result,
    requests: existsSync(requestPath) ? JSON.parse(readFileSync(requestPath, 'utf8')) : [],
    events: existsSync(eventPath) ? JSON.parse(readFileSync(eventPath, 'utf8')) : [],
  };
}

function runTenantPage(pageStates, options = {}) {
  const directory = mkdtempSync(join(tmpdir(), 'bridge-tenant-states-'));
  const resultPath = join(directory, 'result.json');
  const requestPath = join(directory, 'requests.json');
  const eventPath = join(directory, 'events.json');
  calls.runtime = { resultPath, requestPath, eventPath, pageStates, ...options };
  const result = verifyTenantExtensionPage({ version: '1.0.0', resultPath });
  return {
    result,
    requests: existsSync(requestPath) ? JSON.parse(readFileSync(requestPath, 'utf8')) : [],
    events: existsSync(eventPath) ? JSON.parse(readFileSync(eventPath, 'utf8')) : [],
  };
}

describe('FA-16 release upload/publish contract', () => {
  it('loads the administrator snapshot and publishes its exact target while preserving result fields', () => {
    const { result, requests } = runUpload();
    expect(result.ok, JSON.stringify(result)).toBe(true);
    expect(result.assetId).toBe('ast-synthetic-1');
    expect(result.fileUrl).toBe('/synthetic/file.zip');
    expect(result.version).toBe('1.0.0');
    expect(result.sizeBytes).toBe(7);
    expect(requests.map(({ path, method }) => [path, method])).toEqual([
      [`${API_BASE}/platform/asset-market/file-assets`, 'POST'],
      [`${API_BASE}/platform/asset-market/assets?status=pending&page=1&size=100`, 'GET'],
      [`${API_BASE}/platform/asset-market/assets/46`, 'GET'],
      [`${API_BASE}/platform/asset-market/assets/batch-publish`, 'POST'],
    ]);
    const publish = JSON.parse(requests.at(-1).body);
    expect(publish).toEqual({
      asset_ids: ['ast-synthetic-1'],
      targets: [{ id: 46, asset_id: 'ast-synthetic-1', review_identity: { version_id: 88, sha256: 'a'.repeat(64), status: 'pending', revision: 3 } }],
    });
    expect(result.publish.status).toBe(200);
  });

  it('reports approved only after batch publish confirms approval', () => {
    const { result } = runUpload();
    expect(result.status).toBe('approved');
  });

  it('propagates snapshot failure and never claims a successful publish', () => {
    const { result, requests } = runUpload('detail');
    expect(result.ok).toBe(false);
    expect(result.step).toBe('review-snapshot-failed');
    expect(requests.some(({ path }) => path.endsWith('/batch-publish'))).toBe(false);
  });

  it('propagates a rejected version-bound publish response', () => {
    const { result, requests } = runUpload('publish');
    expect(result.ok).toBe(false);
    expect(result.step).toBe('publish-failed');
    expect(result.publish.status).toBe(409);
    expect(JSON.parse(requests.at(-1).body).targets[0].review_identity.version_id).toBe(88);
  });

  it('preserves no-publish mode and its result shape', () => {
    const directory = mkdtempSync(join(tmpdir(), 'fa16-bridge-no-publish-'));
    const zipPath = join(directory, 'synthetic.zip');
    const resultPath = join(directory, 'result.json');
    const requestPath = join(directory, 'requests.json');
    writeFileSync(zipPath, 'synthetic zip bytes');
    calls.runtime = { resultPath, requestPath, eventPath: join(directory, 'events.json'), failAt: '' };
    const result = uploadExtensionAsset({ zipPath, name: 'synthetic', version: '1.0.0', resultPath, publish: false });
    const requests = JSON.parse(readFileSync(requestPath, 'utf8'));
    expect(result.ok).toBe(true);
    expect(result.status).toBe('pending');
    expect(result.publish).toBe(null);
    expect(requests.map(({ path }) => path)).toEqual([`${API_BASE}/platform/asset-market/file-assets`]);
  });

  it('uses the fixed online space, observes the page before requests and finishes separately', () => {
    const { result, events } = runUpload();
    expect(result.ok).toBe(true);
    expect(events.filter(({ type }) => type === 'space')).toEqual([{ type: 'space', name: 'hivemtk-online' }, { type: 'space', name: 71 }]);
    expect(events.map(({ type }) => type).slice(0, 5)).toEqual(['space', 'goto', 'wait', 'snapshot', 'evaluate']);
    expect(events.at(-1)).toEqual({ type: 'finish' });
  });

  it('dry run observes the login session without uploading or publishing', () => {
    const { result, requests, events } = runUpload('', { dryRun: true });
    expect(result.ok).toBe(true);
    expect(result.dryRun).toBe(true);
    expect(result.snapshot).toContain('资产市场');
    expect(requests).toEqual([]);
    expect(events.at(-1).type).toBe('finish');
  });

  it('refuses a login page without making upload requests or finishing the error page', () => {
    const { result, requests, events } = runUpload('login');
    expect(result.ok).toBe(false);
    expect(result.step).toBe('not-logged-in');
    expect(requests).toEqual([]);
    expect(events.some(({ type }) => type === 'finish')).toBe(false);
  });

  it.each([false, true])('rejects a login page with a stale token before any request (dryRun=%s)', (dryRun) => {
    const { result, requests, events } = runUpload('stale-login', { dryRun });
    expect(result.ok, JSON.stringify(result)).toBe(false);
    expect(result.step).toBe('not-logged-in');
    expect(result.session.loginPage).toBe(true);
    expect(result.session.hasToken).toBe(true);
    expect(requests).toEqual([]);
    expect(events.some(({ type }) => type === 'finish')).toBe(false);
  });

  it('preserves an existing result file and never starts the browser', () => {
    const directory = mkdtempSync(join(tmpdir(), 'bridge-existing-result-'));
    const resultPath = join(directory, 'result.json');
    const zipPath = join(directory, 'synthetic.zip');
    writeFileSync(resultPath, 'prior result');
    writeFileSync(zipPath, 'synthetic zip bytes');
    const before = calls.scripts.length;
    expect(uploadExtensionAsset({ zipPath, resultPath })).toEqual({ ok: false, step: 'result-exists' });
    expect(readFileSync(resultPath, 'utf8')).toBe('prior result');
    expect(calls.scripts).toHaveLength(before);
  });

  it('verifies tenant version in ESM with page evidence and no upload requests', () => {
    const { result, requests } = runTenantPage([{ text: '桥接扩展 v1.0.0', fields: [{ label: '版本', value: '1.0.0' }] }]);
    expect(result.ok, JSON.stringify(result)).toBe(true);
    expect(result.snapshot).toContain('v1.0.0');
    expect(requests).toEqual([]);
  });

  it('waits for the tenant package version after the heading renders', () => {
    const { result, requests, events } = runTenantPage([
      { text: '桥接扩展安装包 安装步骤' },
      { text: '桥接扩展安装包 安装步骤' },
      { text: '桥接扩展安装包 版本 1.0.0 下载安装包', fields: [{ label: '版本', value: '1.0.0' }] },
    ]);
    expect(result.ok, JSON.stringify(result)).toBe(true);
    expect(result.hasVersion).toBe(true);
    expect(result.snapshot).toContain('版本 1.0.0');
    expect(events.filter(({ type }) => type === 'wait').map(({ ready }) => ready)).toEqual([false, false, true]);
    expect(events.filter(({ type }) => type === 'snapshot')).toEqual([{ type: 'snapshot', text: '桥接扩展安装包 版本 1.0.0 下载安装包' }]);
    expect(requests).toEqual([]);
  });

  it('waits for tenant package data when the installation card has a warning', () => {
    const { result, events } = runTenantPage([
      { text: '桥接扩展安装包 安装步骤 租户短码必填', unrelatedWarning: '租户短码必填' },
      { text: '桥接扩展安装包 版本 1.0.0 下载安装包 安装步骤 租户短码必填', unrelatedWarning: '租户短码必填', fields: [{ label: '版本', value: '1.0.0' }] },
    ]);
    expect(result.ok, JSON.stringify(result)).toBe(true);
    expect(events.filter(({ type }) => type === 'wait').map(({ ready }) => ready)).toEqual([false, true]);
  });

  it.each([
    ['not-logged-in', { text: '登录 账号 密码' }],
    ['package-unavailable', { text: '桥接扩展安装包 当前部署未接入平台，或平台尚未上架桥接扩展包' }],
    ['package-request-failed', { text: '桥接扩展安装包 获取安装包信息失败', warning: '获取安装包信息失败' }],
    ['package-request-failed', { text: '桥接扩展安装包 服务暂不可用', warning: '服务暂不可用' }],
  ])('keeps a failed tenant package terminal visible (%s)', (step, terminal) => {
    const { result, requests, events } = runTenantPage([{ text: '桥接扩展安装包' }, terminal]);
    expect(result.ok).toBe(false);
    expect(result.step).toBe(step);
    expect(result.snapshot).toBe(terminal.text);
    expect(events.filter(({ type }) => type === 'wait').map(({ ready }) => ready)).toEqual([false, true]);
    expect(events.some(({ type }) => type === 'finish')).toBe(false);
    expect(requests).toEqual([]);
  });

  it.each(['桥接扩展安装包', '桥接扩展安装包 版本 1.0.01'])('does not accept an incomplete tenant package terminal (%s)', (text) => {
    const { result, events } = runTenantPage([{ text }]);
    expect(result.ok).toBe(false);
    expect(result.step).toBe('version-timeout');
    expect(result.hasVersion).toBe(false);
    expect(result.snapshot).toBe(text);
    expect(result.waitError).toContain('page.waitForFunction: Timeout 20000ms exceeded');
    expect(events.some(({ type }) => type === 'wait-rejected')).toBe(true);
    expect(events.some(({ type }) => type === 'finish')).toBe(false);
  });

  it('preserves the timeout when snapshot evidence cannot be captured', () => {
    const { result, events } = runTenantPage([{ text: '桥接扩展安装包' }], { snapshotFailure: true });
    expect(result.ok).toBe(false);
    expect(result.step).toBe('version-timeout');
    expect(result.waitError).toContain('Timeout 20000ms exceeded');
    expect(result.error).toContain('synthetic snapshot unavailable');
    expect(events.some(({ type }) => type === 'finish')).toBe(false);
  });

  it('keeps a non-timeout wait error as an exception', () => {
    const { result, events } = runTenantPage([{ text: '桥接扩展安装包' }], { waitFailure: 'synthetic browser transport disconnected' });
    expect(result.ok).toBe(false);
    expect(result.step).toBe('exception');
    expect(result.error).toContain('synthetic browser transport disconnected');
    expect(result.waitError).toBeUndefined();
    expect(events.some(({ type }) => type === 'finish')).toBe(false);
  });

  it.each([
    ['wrong version field', [{ label: '扩展名称', value: 'HiveBridge v1.0.0' }, { label: '版本', value: '1.0.01' }]],
    ['missing version field', [{ label: '扩展名称', value: 'HiveBridge v1.0.0' }]],
    ['similar label', [{ label: '扩展名称', value: 'HiveBridge v1.0.0' }, { label: '版本说明', value: '1.0.0' }]],
    ['duplicate version fields', [{ label: '版本', value: '1.0.0' }, { label: '版本', value: '1.0.01' }]],
  ])('does not use a package name as the package version (%s)', (_name, fields) => {
    const text = '桥接扩展安装包 ' + fields.map(({ label, value }) => label + ' ' + value).join(' ') + ' 下载安装包';
    const { result, requests, events } = runTenantPage([{ text, fields }]);
    expect(result.ok, JSON.stringify(result)).toBe(false);
    expect(result.hasVersion).toBe(false);
    expect(result.snapshot).toBe(text);
    expect(events.some(({ type }) => type === 'finish')).toBe(false);
    expect(requests).toEqual([]);
  });

  it('accepts only the exact structured package version beside its label', () => {
    const { result, requests, events } = runTenantPage([{
      text: '桥接扩展安装包 扩展名称 HiveBridge v2.0.0 版本 1.0.0 下载安装包',
      fields: [{ label: '扩展名称', value: 'HiveBridge v2.0.0' }, { label: '版本', value: ' 1.0.0 ' }],
    }]);
    expect(result.ok, JSON.stringify(result)).toBe(true);
    expect(result.packageVersion).toBe('1.0.0');
    expect(result.hasVersion).toBe(true);
    expect(events.at(-1)).toEqual({ type: 'finish' });
    expect(requests).toEqual([]);
  });
});
