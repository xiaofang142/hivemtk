import { execFileSync } from 'node:child_process';
import { existsSync, readFileSync, mkdtempSync, realpathSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

export function reloadExtension({ name, expectVersion, extensionId, loadDir, verifyOnly = false, resultPath, dryRun = false }) {
  if (!name || (!verifyOnly && !/^\d+\.\d+\.\d+$/.test(expectVersion || '')) || !/^[a-p]{32}$/.test(extensionId || '')) {
    return { ok: false, step: 'arguments', error: '扩展名称、明确的扩展 ID 及重载时的期望版本必须有效' };
  }
  if (verifyOnly && !loadDir) return { ok: false, step: 'arguments', reason: 'load-path-unavailable' };
  const requestedLoadDir = loadDir;
  if (loadDir) {
    try { loadDir = realpathSync(loadDir); }
    catch (error) { return { ok: false, step: 'arguments', reason: 'load-path-unavailable', error: error.message }; }
  }
  if (dryRun) return { ok: true, dryRun: true };
  resultPath ||= join(mkdtempSync(join(tmpdir(), 'hivebridge-reload-')), 'result.json');
  if (existsSync(resultPath)) return { ok: false, step: 'result-exists', resultPath };
  const script = String.raw`
const fs = await import('node:fs');
const RESULT = ${JSON.stringify(resultPath)};
const NAME = ${JSON.stringify(name)};
const EXPECTED = ${JSON.stringify(expectVersion)};
const ID = ${JSON.stringify(extensionId)};
const LOAD_DIR = ${JSON.stringify(loadDir || '')};
const REQUESTED_LOAD_DIR = ${JSON.stringify(requestedLoadDir || '')};
const VERIFY_ONLY = ${JSON.stringify(verifyOnly)};
const path = await import('node:path');
const os = await import('node:os');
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
  const reloadButton = target.shadowRoot?.querySelector('#dev-reload-button');
  if (reloadButton) reloadButton.setAttribute('data-hivebridge-reload-target', id);
  return {
    ok: true,
    id: target.id,
    metadataId: target.data?.id,
    metadataName: target.data?.name,
    location: target.data?.location,
    loadPath: target.data?.path,
    hasReloadButton: Boolean(reloadButton),
    reloadSelector: reloadButton ? '[data-hivebridge-reload-target="' + id + '"]' : null,
    version: target.shadowRoot?.querySelector('#extension-version')?.textContent?.trim()
      || target.shadowRoot?.querySelector('#version')?.textContent?.trim() || null,
  };
};
const bindingFailure = (card) => {
  if (!LOAD_DIR) return null;
  if (card.metadataId !== ID || card.metadataName !== NAME) return { reason: 'identity-mismatch' };
  if (card.location !== 'UNPACKED') return { reason: 'not-unpacked' };
  const loadedPath = typeof card.loadPath === 'string' && card.loadPath.startsWith('~/')
    ? path.join(os.homedir(), card.loadPath.slice(2)) : card.loadPath;
  const pathBinding = {
    requestedPath: REQUESTED_LOAD_DIR,
    requestedCanonicalPath: LOAD_DIR,
    browserLoadedPath: card.loadPath,
    expandedBrowserPath: loadedPath,
  };
  if (typeof loadedPath !== 'string' || !path.isAbsolute(loadedPath)) return { reason: 'load-path-unavailable', pathBinding };
  try {
    pathBinding.resolvedBrowserPath = fs.realpathSync(loadedPath);
    return pathBinding.resolvedBrowserPath === LOAD_DIR ? null : { reason: 'load-directory-mismatch', pathBinding };
  } catch (error) {
    pathBinding.error = { name: error.name, message: error.message, code: error.code, syscall: error.syscall, path: error.path, stack: error.stack };
    return { reason: 'load-path-unresolvable', pathBinding };
  }
};
try {
  const task = await taskSpace('hivemtk-local');
  spaceId = task.spaceId;
  const page = task.page('p1');
  await page.goto('chrome://extensions/');
  try {
    await page.waitForFunction(({ id }) => {
      const manager = document.querySelector('extensions-manager');
      const list = manager?.shadowRoot?.querySelector('extensions-item-list');
      const target = list?.shadowRoot?.querySelector('extensions-item[id="' + id + '"]');
      return Boolean(target && target.getClientRects().length);
    }, { id: ID }, { timeout: 20000 });
  } catch (error) {
    if (error?.name !== 'TimeoutError' && !/waitForFunction.*(?:timed out|timeout \d+ms exceeded)/i.test(String(error?.message || error))) throw error;
    waitError = String(error?.stack || error);
  }
  beforeSnapshot = await page.snapshot({ scope: 'full_page' });
  const before = await page.evaluate(readCard, { id: ID, name: NAME });
  const beforeBinding = before.ok && !waitError ? bindingFailure(before) : null;
  if (!before.ok) {
    write({ ok: false, step: 'target-card', reason: before.reason, beforeSnapshot, waitError });
  } else if (waitError) {
    write({ ok: false, step: 'target-card', reason: 'target-timeout', beforeSnapshot, waitError });
  } else if (beforeBinding) {
    write({ ok: false, step: 'target-binding', ...beforeBinding, beforeSnapshot });
  } else if (VERIFY_ONLY) {
    write({ ok: true, version: before.version, extensionId: before.id, loadDir: LOAD_DIR, beforeSnapshot });
  } else if (!before.hasReloadButton) {
    write({ ok: false, step: 'target-card', reason: 'reload-button-missing', beforeSnapshot });
  } else {
    await page.click(before.reloadSelector, { label: '重新加载 ' + NAME });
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
    const afterBinding = after.ok ? bindingFailure(after) : null;
    if (!after.ok) {
      write({ ok: false, step: 'identity-mismatch', reason: after.reason, beforeSnapshot, afterSnapshot, waitError });
    } else if (afterBinding) {
      write({ ok: false, step: 'identity-mismatch', ...afterBinding, beforeSnapshot, afterSnapshot, waitError });
    } else if (after.version !== EXPECTED) {
      write({ ok: false, step: 'version-mismatch', version: after.version, beforeSnapshot, afterSnapshot, waitError });
    } else if (waitError) {
      write({ ok: false, step: 'version-timeout', beforeSnapshot, afterSnapshot, waitError });
    } else {
      write({ ok: true, version: after.version, extensionId: after.id, loadDir: LOAD_DIR, beforeSnapshot, afterSnapshot });
    }
  }
} catch (error) {
  write({ ok: false, step: waitError ? 'version-timeout' : 'exception', error: String(error?.message || error), waitError, beforeSnapshot, afterSnapshot });
}
`;
  let executionError;
  try {
    execFileSync('ego-browser', ['nodejs', '-e', script], { stdio: 'inherit', timeout: 180000 });
  } catch (error) {
    executionError = error.message;
  }
  if (!existsSync(resultPath)) return { ok: false, step: executionError ? 'ego-browser' : 'no-result', error: executionError, resultPath };
  let result;
  try { result = JSON.parse(readFileSync(resultPath, 'utf8')); }
  catch { return { ok: false, step: 'invalid-result', error: executionError, resultPath }; }
  result = { ...result, resultPath };
  if (executionError) return { ...result, ok: false, step: 'ego-browser', executionError };
  if (!result.ok) return result;
  if ((!verifyOnly && result.version !== expectVersion) || result.extensionId !== extensionId || !Number.isInteger(result.spaceId)) {
    return { ...result, ok: false, step: 'identity-or-version-mismatch' };
  }
  if (verifyOnly) return result;
  try {
    execFileSync('ego-browser', ['nodejs', '-e',
      `const task = await taskSpace(${result.spaceId}); await task.finish({ keep: [] });`],
    { stdio: 'inherit', timeout: 30000 });
  } catch (error) {
    return { ...result, ok: false, step: 'cleanup', error: error.message };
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
