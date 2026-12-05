import { execFileSync } from 'node:child_process';
import { existsSync, readFileSync, mkdtempSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

export function reloadExtension({ name, expectVersion, extensionId, resultPath, dryRun = false }) {
  if (!name || !/^\d+\.\d+\.\d+$/.test(expectVersion || '') || !/^[a-p]{32}$/.test(extensionId || '')) {
    return { ok: false, step: 'arguments', error: '扩展名称、期望版本及明确的扩展 ID 必须有效' };
  }
  if (dryRun) return { ok: true, dryRun: true };
  resultPath ||= join(mkdtempSync(join(tmpdir(), 'hivebridge-reload-')), 'result.json');
  if (existsSync(resultPath)) return { ok: false, step: 'result-exists' };
  const script = String.raw`
const fs = await import('node:fs');
const RESULT = ${JSON.stringify(resultPath)};
const NAME = ${JSON.stringify(name)};
const EXPECTED = ${JSON.stringify(expectVersion)};
const ID = ${JSON.stringify(extensionId)};
let spaceId;
let beforeSnapshot;
let afterSnapshot;
let waitError;
const write = (value) => fs.writeFileSync(RESULT, JSON.stringify({ ...value, spaceId }), { flag: 'wx', mode: 0o600 });
const readCard = ({ id, name }) => {
  const manager = document.querySelector('extensions-manager');
  const list = manager?.shadowRoot?.querySelector('extensions-item-list');
  const target = list?.shadowRoot?.querySelector('extensions-item[id="' + id + '"]');
  if (!target || target.getClientRects().length === 0) return { ok: false, reason: 'item-not-found' };
  if (target.id !== id) return { ok: false, reason: 'identity-mismatch' };
  if (target.shadowRoot?.querySelector('#name')?.textContent?.trim() !== name) return { ok: false, reason: 'name-mismatch' };
  return {
    ok: true,
    id: target.id,
    hasReloadButton: Boolean(target.shadowRoot?.querySelector('#dev-reload-button')),
    version: target.shadowRoot?.querySelector('#extension-version')?.textContent?.trim()
      || target.shadowRoot?.querySelector('#version')?.textContent?.trim() || null,
  };
};
try {
  const task = await taskSpace('hivemtk-local');
  spaceId = task.spaceId;
  const page = task.page('p1');
  await page.goto('chrome://extensions/');
  await page.waitForFunction(() => Boolean(document.querySelector('extensions-manager')?.shadowRoot?.querySelector('extensions-item-list')), undefined, { timeout: 20000 });
  beforeSnapshot = await page.snapshot({ scope: 'full_page' });
  const before = await page.evaluate(readCard, { id: ID, name: NAME });
  if (!before.ok) {
    write({ ok: false, step: 'target-card', reason: before.reason, beforeSnapshot });
  } else if (!before.hasReloadButton) {
    write({ ok: false, step: 'target-card', reason: 'reload-button-missing', beforeSnapshot });
  } else {
    await page.click('extensions-item[id="' + ID + '"] #dev-reload-button', { label: '重新加载 ' + NAME });
    try {
      await page.waitForFunction(({ id, expected }) => {
        const manager = document.querySelector('extensions-manager');
        const list = manager?.shadowRoot?.querySelector('extensions-item-list');
        const target = list?.shadowRoot?.querySelector('extensions-item[id="' + id + '"]');
        return (target?.shadowRoot?.querySelector('#extension-version')?.textContent?.trim()
          || target?.shadowRoot?.querySelector('#version')?.textContent?.trim()) === expected;
      }, { id: ID, expected: EXPECTED }, { timeout: 20000 });
    } catch (error) {
      if (error?.name !== 'TimeoutError' && !/waitForFunction.*(?:timed out|timeout \d+ms exceeded)/i.test(String(error?.message || error))) throw error;
      waitError = String(error?.stack || error);
    }
    afterSnapshot = await page.snapshot({ scope: 'full_page' });
    const after = await page.evaluate(readCard, { id: ID, name: NAME });
    if (!after.ok) {
      write({ ok: false, step: 'identity-mismatch', reason: after.reason, beforeSnapshot, afterSnapshot, waitError });
    } else if (after.version !== EXPECTED) {
      write({ ok: false, step: 'version-mismatch', version: after.version, beforeSnapshot, afterSnapshot, waitError });
    } else if (waitError) {
      write({ ok: false, step: 'version-timeout', beforeSnapshot, afterSnapshot, waitError });
    } else {
      write({ ok: true, version: after.version, extensionId: after.id, beforeSnapshot, afterSnapshot });
    }
  }
} catch (error) {
  write({ ok: false, step: waitError ? 'version-timeout' : 'exception', error: String(error?.message || error), waitError, beforeSnapshot, afterSnapshot });
}
`;
  try {
    execFileSync('ego-browser', ['nodejs', '-e', script], { stdio: 'inherit', timeout: 180000 });
  } catch (error) {
    return { ok: false, step: 'ego-browser', error: error.message };
  }
  if (!existsSync(resultPath)) return { ok: false, step: 'no-result' };
  let result;
  try { result = JSON.parse(readFileSync(resultPath, 'utf8')); }
  catch { return { ok: false, step: 'invalid-result' }; }
  if (!result.ok) return result;
  if (result.version !== expectVersion || result.extensionId !== extensionId || !Number.isInteger(result.spaceId)) {
    return { ...result, ok: false, step: 'identity-or-version-mismatch' };
  }
  try {
    execFileSync('ego-browser', ['nodejs', '-e',
      `const task = await taskSpace(${result.spaceId}); await task.finish({ keep: [] });`],
    { stdio: 'inherit', timeout: 30000 });
  } catch {
    return { ...result, ok: false, step: 'cleanup' };
  }
  return result;
}

export async function tryLoadUnpacked({ name, loadDir }) {
  return {
    ok: false,
    reason: 'manual-required',
    name,
    loadDir,
    detail: `请在 chrome://extensions/ 手动加载目录 ${loadDir}，确认扩展 ID 后再执行重载。`,
  };
}
