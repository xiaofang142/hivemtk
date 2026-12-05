import { execFileSync } from 'node:child_process';
import { existsSync, mkdtempSync, readFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

const ASSET_LIST_URL = 'https://manage.xapptool.cn/#/platform/asset-market/list';
const API_BASE = 'https://manageapi.xapptool.cn';
const TENANT_PAGE_URL = 'https://work.xapptool.cn/#/bridge/extension';

export function uploadExtensionAsset({
  zipPath, name, industry = 'general', version, notes = '', dryRun = false,
  publish = true, resultPath,
}) {
  if (!existsSync(zipPath)) {
    return { ok: false, step: 'zip-missing', error: `${zipPath} 不存在（先 npm run release）` };
  }
  resultPath ||= join(mkdtempSync(join(tmpdir(), 'hivebridge-upload-')), 'result.json');
  if (existsSync(resultPath)) return { ok: false, step: 'result-exists' };
  const zipB64 = readFileSync(zipPath).toString('base64');
  const zipName = zipPath.split('/').pop();
  const script = `
const fs = await import('node:fs');
const RESULT = ${JSON.stringify(resultPath)};
const B64 = ${JSON.stringify(zipB64)};
const FNAME = ${JSON.stringify(zipName)};
const NAME = ${JSON.stringify(name)};
const INDUSTRY = ${JSON.stringify(industry)};
const VERSION = ${JSON.stringify(version)};
const NOTES = ${JSON.stringify(notes)};
const DRY = ${dryRun ? 'true' : 'false'};
const DO_PUBLISH = ${publish ? 'true' : 'false'};
let spaceId;
const write = (o) => fs.writeFileSync(RESULT, JSON.stringify({ ...o, spaceId }), { flag: 'wx', mode: 0o600 });
const fail = (step, extra) => { write({ ok: false, step, ...(extra || {}) }); return Promise.resolve(); };
(async () => {
  try {
    const ts = await taskSpace('hivemtk-online');
    spaceId = ts.spaceId;
    const p = ts.page('p1');
    await p.goto(${JSON.stringify(ASSET_LIST_URL)});
    await p.waitForFunction(() => /资产市场|登录/.test(document.body?.innerText || ''), undefined, { timeout: 20000 });
    const snapshot = await p.snapshot({ scope: 'full_page' });

    const session = await p.evaluate(() => {
      const t = localStorage.getItem('token') || '';
      const body = document.body ? document.body.innerText.replace(/\\s+/g, ' ') : '';
      const hasSession = t.length > 20 || (/资产市场/.test(body) && !/^登录/.test(body.trim()));
      return { hasToken: t.length > 20, hasSession, loginPage: /登录/.test(body.slice(0, 200)) && !/资产市场/.test(body), tokenLen: t.length, body: body.slice(0, 160) };
    });
    if (session.loginPage || !session.hasSession) return fail('not-logged-in', { session, snapshot });
    if (DRY) return write({ ok: true, dryRun: true, session, snapshot });

    const upload = await p.evaluate(async (arg) => {
      const [B64, FNAME, NAME, INDUSTRY, VERSION, NOTES] = arg;
      const token = localStorage.getItem('token') || '';
      const bin = atob(B64);
      const u8 = new Uint8Array(bin.length);
      for (let i = 0; i < bin.length; i++) u8[i] = bin.charCodeAt(i);
      const blob = new Blob([u8], { type: 'application/zip' });
      const fd = new FormData();
      fd.append('file', blob, FNAME);
      fd.append('name', NAME);
      fd.append('industry', INDUSTRY);
      fd.append('version', VERSION);
      fd.append('changelog', NOTES || ('v' + VERSION + ' 发行构建'));
      const r = await fetch(${JSON.stringify(API_BASE + '/platform/asset-market/file-assets')}, {
        method: 'POST',
        headers: { ...(token ? { Authorization: 'Bearer ' + token } : {}) },
        credentials: 'include',
        body: fd,
      });
      const text = await r.text();
      let json = null;
      try { json = JSON.parse(text); } catch {}
      return { status: r.status, json, raw: text.slice(0, 800) };
    }, [B64, FNAME, NAME, INDUSTRY, VERSION, NOTES]);
    const u = upload.json || {};
    if (upload.status !== 200 || u.code !== 200 || !u.data) {
      return fail('upload-failed', { upload: { status: upload.status, code: u.code, msg: u.msg, raw: upload.raw } });
    }
    const assetId = u.data.asset_id;

    let publishRes = null;
    if (DO_PUBLISH) {
      if (!assetId) {
        return fail('review-snapshot-failed', { error: 'upload response has no asset_id' });
      }
      const review = await p.evaluate(async (arg) => {
        const [id, expectedVersion, expectedSHA256] = arg;
        const token = localStorage.getItem('token') || '';
        const headers = { ...(token ? { Authorization: 'Bearer ' + token } : {}) };
        const listResponse = await fetch(${JSON.stringify(API_BASE + '/platform/asset-market/assets?status=pending&page=1&size=100')}, { headers, credentials: 'include' });
        const listText = await listResponse.text();
        let listEnvelope = null;
        try { listEnvelope = JSON.parse(listText); } catch {}
        const rows = listEnvelope && listEnvelope.data && listEnvelope.data.list;
        if (listResponse.status !== 200 || !listEnvelope || listEnvelope.code !== 200 || !Array.isArray(rows)) {
          return { ok: false, step: 'review-list-failed', status: listResponse.status, code: listEnvelope && listEnvelope.code, raw: listText.slice(0, 600) };
        }
        const row = rows.find((item) => item.asset_id === id);
        if (!row || !Number.isInteger(row.id) || row.id <= 0) {
          return { ok: false, step: 'review-row-not-found', error: 'uploaded asset was not present in pending review list' };
        }
        const detailResponse = await fetch(${JSON.stringify(API_BASE + '/platform/asset-market/assets/')} + encodeURIComponent(row.id), { headers, credentials: 'include' });
        const detailText = await detailResponse.text();
        let detailEnvelope = null;
        try { detailEnvelope = JSON.parse(detailText); } catch {}
        const detail = detailEnvelope && detailEnvelope.data;
        const identity = detail && detail.review_identity;
        if (detailResponse.status !== 200 || !detailEnvelope || detailEnvelope.code !== 200 ||
            !detail || detail.id !== row.id || detail.asset_id !== id || !identity ||
            identity.status !== 'pending' || !Number.isInteger(identity.version_id) || identity.version_id <= 0 ||
            identity.sha256 !== expectedSHA256 || identity.revision < 1 ||
            !detail.version_info || detail.version_info.version !== expectedVersion) {
          return { ok: false, step: 'review-snapshot-failed', status: detailResponse.status, code: detailEnvelope && detailEnvelope.code, raw: detailText.slice(0, 600) };
        }
        return { ok: true, target: { id: detail.id, asset_id: id, review_identity: identity } };
      }, [assetId, u.data.version, u.data.file_sha256]);
      if (!review.ok) {
        return fail(review.step || 'review-snapshot-failed', { upload: { status: upload.status, code: u.code, msg: u.msg }, review });
      }
      const pub = await p.evaluate(async (target) => {
        const token = localStorage.getItem('token') || '';
        const r = await fetch(${JSON.stringify(API_BASE + '/platform/asset-market/assets/batch-publish')}, {
          method: 'POST',
          headers: {
            ...(token ? { Authorization: 'Bearer ' + token } : {}),
            'Content-Type': 'application/json',
          },
          credentials: 'include',
          body: JSON.stringify({ asset_ids: [target.asset_id], targets: [target] }),
        });
        const text = await r.text();
        let json = null;
        try { json = JSON.parse(text); } catch {}
        return { status: r.status, json, raw: text.slice(0, 600) };
      }, review.target);
      publishRes = pub;
      if (pub.status !== 200 || !pub.json || pub.json.code !== 200 || !pub.json.data || pub.json.data.approved !== 1) {
        return fail('publish-failed', { publish: { status: pub.status, code: pub.json && pub.json.code, msg: pub.json && pub.json.msg, raw: pub.raw } });
      }
    }
    write({
      ok: true,
      assetId,
      fileUrl: u.data.file_url,
      status: publishRes ? 'approved' : u.data.status,
      version: u.data.version,
      sizeBytes: u.data.size_bytes,
      publish: publishRes ? { status: publishRes.status, json: publishRes.json, raw: publishRes.raw } : null,
    });
  } catch (e) {
    write({ ok: false, step: 'exception', error: String((e && e.stack) || e) });
  }
})();
`;
  return executeBrowserScript(script, resultPath, 300000);
}

export function verifyTenantExtensionPage({ version, resultPath }) {
  resultPath ||= join(mkdtempSync(join(tmpdir(), 'hivebridge-tenant-page-')), 'result.json');
  if (existsSync(resultPath)) return { ok: false, step: 'result-exists' };
  const script = String.raw`
const fs = await import('node:fs');
const RESULT = ${JSON.stringify(resultPath)};
const V = ${JSON.stringify(version)};
let spaceId;
let waitError;
let snapshot;
const write = (o) => fs.writeFileSync(RESULT, JSON.stringify({ ...o, spaceId }), { flag: 'wx', mode: 0o600 });
(async () => {
  try {
    const ts = await taskSpace('hivemtk-online');
    spaceId = ts.spaceId;
    const p = ts.page('p1');
    await p.goto(${JSON.stringify(TENANT_PAGE_URL)});
    const inspectPackage = ({ version, readyOnly = false }) => {
      const text = (document.body?.innerText || '').replace(/\s+/g, ' ');
      const labels = Array.from(document.querySelectorAll('.el-card:first-child .el-descriptions__label')).filter((label) => label.textContent.trim() === '版本');
      const content = labels.length === 1 ? labels[0].nextElementSibling : null;
      const packageVersion = content?.matches('.el-descriptions__content') ? content.textContent.trim() : '';
      const hasVersion = packageVersion === version;
      const offline = /未接入平台|尚未上架/.test(text);
      const loginPage = /登录/.test(text.slice(0, 200)) && !/桥接扩展安装包/.test(text);
      const error = document.querySelector('.el-card:first-child .el-alert--warning')?.innerText?.trim() || (/获取安装包信息失败/.test(text) ? '获取安装包信息失败' : '');
      return readyOnly ? Boolean(hasVersion || offline || loginPage || error) : { hasVersion, packageVersion, offline, loginPage, error, text: text.slice(0, 1200) };
    };
    try {
      await p.waitForFunction(inspectPackage, { version: V, readyOnly: true }, { timeout: 20000 });
    } catch (e) {
      if (e?.name !== 'TimeoutError' && !/waitForFunction.*(?:timed out|timeout \d+ms exceeded)/i.test(String(e?.message || e))) throw e;
      waitError = String((e && e.stack) || e);
    }
    snapshot = await p.snapshot({ scope: 'full_page' });
    const state = await p.evaluate(inspectPackage, { version: V });
    const step = waitError ? 'version-timeout' : state.loginPage ? 'not-logged-in' : state.offline ? 'package-unavailable' : state.error ? 'package-request-failed' : !state.hasVersion ? 'version-timeout' : undefined;
    write({ ok: !step, step, version: V, ...state, snapshot, waitError });
  } catch (e) {
    write({ ok: false, step: waitError ? 'version-timeout' : 'exception', snapshot, waitError, error: String((e && e.stack) || e) });
  }
})();
`;
  return executeBrowserScript(script, resultPath, 180000);
}

function executeBrowserScript(script, resultPath, timeout) {
  try {
    execFileSync('ego-browser', ['nodejs', '-e', script], { stdio: 'inherit', timeout });
  } catch (error) {
    return { ok: false, step: 'ego-browser', error: error.message };
  }
  if (!existsSync(resultPath)) return { ok: false, step: 'no-result' };
  let result;
  try { result = JSON.parse(readFileSync(resultPath, 'utf8')); }
  catch { return { ok: false, step: 'invalid-result' }; }
  if (!result.ok) return result;
  if (!Number.isInteger(result.spaceId)) return { ...result, ok: false, step: 'invalid-space' };
  try {
    execFileSync('ego-browser', ['nodejs', '-e', `const task = await taskSpace(${result.spaceId}); await task.finish({ keep: [] });`], { stdio: 'inherit', timeout: 30000 });
  } catch (error) {
    return { ...result, ok: false, step: 'cleanup', error: error.message };
  }
  return result;
}
