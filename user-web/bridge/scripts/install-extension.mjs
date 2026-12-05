#!/usr/bin/env node
import { execFileSync } from 'node:child_process';
import { readFileSync, existsSync, mkdirSync, mkdtempSync, rmSync, cpSync } from 'node:fs';
import { homedir, tmpdir } from 'node:os';
import { resolve, dirname, basename } from 'node:path';
import { fileURLToPath } from 'node:url';
import { reloadExtension, tryLoadUnpacked } from './lib/ego-browser.mjs';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const args = process.argv.slice(2);
const opt = {
  zip: argValue('--zip'),
  dir: argValue('--dir'),
  download: args.includes('--download'),
  noReload: args.includes('--no-reload'),
  dryRun: args.includes('--dry-run'),
};

function argValue(flag) {
  const i = args.indexOf(flag);
  return i >= 0 && args[i + 1] && !args[i + 1].startsWith('--') ? args[i + 1] : null;
}

const log = (s) => console.log(s);
const fail = (s) => {
  console.error(`\n❌ ${s}\n`);
  process.exit(1);
};

const manifest = JSON.parse(readFileSync(resolve(root, 'manifest.json'), 'utf8'));
const extName = manifest.name;

const cfgPath = resolve(homedir(), '.hivebridge-publish.json');
let config = {};
if ((!process.env.HIVEBRIDGE_LOAD_DIR || !process.env.HIVEBRIDGE_EXTENSION_ID) && existsSync(cfgPath)) {
  try { config = JSON.parse(readFileSync(cfgPath, 'utf8')); }
  catch (error) { fail(`读取 ${cfgPath} 失败：${error.message}`); }
}
const configuredLoadDir = process.env.HIVEBRIDGE_LOAD_DIR || config?.loadDir;
if (typeof configuredLoadDir !== 'string' || !configuredLoadDir) fail(`未配置 Chrome 加载目录：设置 HIVEBRIDGE_LOAD_DIR 或 ${cfgPath} 的 loadDir`);
const loadDir = resolve(configuredLoadDir.replace(/^~/, homedir()));
const extensionId = process.env.HIVEBRIDGE_EXTENSION_ID || config?.extensionId || '';
const alreadyLoaded = existsSync(resolve(loadDir, 'manifest.json'));
if (alreadyLoaded) {
  const installedManifest = JSON.parse(readFileSync(resolve(loadDir, 'manifest.json'), 'utf8'));
  if (installedManifest.name !== extName) fail('目标目录的 manifest.name 不一致，拒绝覆盖其他扩展');
  if (!opt.dryRun && !/^[a-p]{32}$/.test(extensionId)) fail(`更新需要有效的 HIVEBRIDGE_EXTENSION_ID 或 ${cfgPath} 的 extensionId`);
}
log(`==> 目标加载目录：${loadDir}`);
log(`==> 该目录${alreadyLoaded ? '包含扩展文件（覆盖更新后按明确 ID 重载）' : '没有扩展文件（首次加载需人工确认）'}`);

let source;
const sources = [opt.zip && `--zip ${opt.zip}`, opt.dir && `--dir ${opt.dir}`, opt.download && '--download'].filter(Boolean);
if (sources.length === 0) fail('必须指定取包来源之一：--zip <path> / --dir <path> / --download');
if (sources.length > 1) fail(`取包来源只能选一个，收到了 ${sources.length} 个：${sources.join('、')}`);

let tmpUnpack;
let verifiedLoadDir;

function verifyInstalledTarget() {
  const installedVersion = JSON.parse(readFileSync(resolve(loadDir, 'manifest.json'), 'utf8')).version;
  const preflight = reloadExtension({ name: extName, expectVersion: installedVersion, extensionId, loadDir, verifyOnly: true });
  if (!preflight.ok) fail(`安装前身份预检失败，未备份或覆盖加载目录：${JSON.stringify(preflight, null, 2)}`);
  return preflight.loadDir;
}

if (opt.download && alreadyLoaded && !opt.dryRun) verifiedLoadDir = verifyInstalledTarget();

if (opt.download) {
  if (opt.dryRun) {
    log('（dry-run）将从用户端下载、校验并安装扩展，未启动浏览器或修改文件');
    process.exit(0);
  }
  log(`\n==> [1/4] 从用户端页面下载安装包（ego-browser）`);
  const downloadDirectory = mkdtempSync(resolve(tmpdir(), 'hivebridge-download-'));
  const resultPath = resolve(downloadDirectory, 'result.json');
  const downloadPath = resolve(downloadDirectory, 'extension.zip');
  const script = String.raw`
const fs = await import('node:fs');
const RESULT = ${JSON.stringify(resultPath)};
const OUTPUT = ${JSON.stringify(downloadPath)};
let spaceId;
let snapshot;
const write = (value) => fs.writeFileSync(RESULT, JSON.stringify({ ...value, spaceId }), { flag: 'wx', mode: 0o600 });
try {
    const ts = await taskSpace('hivemtk-online');
    spaceId = ts.spaceId;
    const p = ts.page('p1');
    await p.goto('https://work.xapptool.cn/#/bridge/extension');
    await p.waitForFunction(() => Boolean(document.querySelector('.el-card:first-child button.el-button--primary')
      || document.querySelector('.el-card:first-child .el-alert--warning')
      || /登录|暂无安装包信息/.test(document.body?.innerText || '')), undefined, { timeout: 20000 });
    snapshot = await p.snapshot({ scope: 'full_page' });
    const state = await p.evaluate(() => {
      const text = document.body?.innerText || '';
      return {
        loginPage: /登录/.test(text.slice(0, 200)) && !/桥接扩展安装包/.test(text),
        warning: document.querySelector('.el-card:first-child .el-alert--warning')?.textContent?.trim() || '',
        hasDownload: Boolean(document.querySelector('.el-card:first-child button.el-button--primary')),
      };
    });
    if (state.loginPage) write({ ok: false, reason: 'not-logged-in', snapshot });
    else if (state.warning) write({ ok: false, reason: 'platform-no-asset', detail: state.warning, snapshot });
    else if (!state.hasDownload) write({ ok: false, reason: 'download-button-not-found', snapshot });
    else {
      const pendingDownload = p.waitForEvent('download', { timeout: 60000 }).then(download => ({ download }), error => ({ error: String(error?.message || error) }));
      await p.click('loc=role:button[name="下载安装包"]', { label: '下载桥接扩展安装包' });
      const completed = await pendingDownload;
      if (completed.error) write({ ok: false, reason: 'download-timeout', detail: completed.error, snapshot });
      else {
        await completed.download.saveAs(OUTPUT);
        if (!fs.existsSync(OUTPUT) || fs.statSync(OUTPUT).size === 0) write({ ok: false, reason: 'download-empty', snapshot });
        else write({ ok: true, path: OUTPUT, filename: completed.download.suggestedFilename(), url: completed.download.url(), snapshot });
      }
    }
} catch (error) {
  write({ ok: false, reason: 'exception', detail: String(error?.message || error), error: String(error?.stack || error), snapshot });
}
`;
  let executionError;
  try {
    execFileSync('ego-browser', ['nodejs', '-e', script], { stdio: 'inherit', timeout: 180000 });
  } catch (error) {
    executionError = String(error?.stack || error);
  }
  let r;
  if (!existsSync(resultPath)) r = { ok: false, reason: 'no-result' };
  else {
    try {
      r = JSON.parse(readFileSync(resultPath, 'utf8'));
      if (!r || typeof r !== 'object' || Array.isArray(r)) throw new Error('下载结果必须是对象');
    } catch (error) {
      r = { ok: false, reason: 'invalid-result', resultReadError: { name: error.name, message: error.message, stack: error.stack } };
    }
  }
  r = { ...r, resultPath, ...(executionError ? { ok: false, executionError } : {}) };
  if (!r.ok) {
    fail(`下载失败，已保留浏览器与结果证据：${JSON.stringify(r, null, 2)}`);
  }
  if (!Number.isInteger(r.spaceId) || r.path !== downloadPath || !existsSync(downloadPath)) fail(`下载结果的空间或文件身份校验失败：${JSON.stringify(r, null, 2)}`);
  try {
    execFileSync('ego-browser', ['nodejs', '-e', `const task = await taskSpace(${r.spaceId}); await task.finish({ keep: [] });`], { stdio: 'inherit', timeout: 30000 });
  } catch (error) { fail(`下载已保存，但浏览器收尾失败：${JSON.stringify({ ...r, ok: false, cleanupError: String(error?.stack || error) }, null, 2)}`); }
  source = { kind: 'zip', path: r.path };
  log(`    ✅ 已下载 ${r.filename} -> ${r.path}`);
} else if (opt.zip) {
  const zp = resolve(opt.zip);
  if (!existsSync(zp)) fail(`zip 不存在：${zp}`);
  source = { kind: 'zip', path: zp };
  log(`\n==> [1/4] 使用本地 zip：${zp}`);
} else {
  const dp = resolve(opt.dir);
  if (!existsSync(resolve(dp, 'manifest.json'))) fail(`目录里没有 manifest.json：${dp}`);
  if (JSON.parse(readFileSync(resolve(dp, 'manifest.json'), 'utf8')).name !== extName) fail('manifest.name 不一致，拒绝安装其他扩展');
  source = { kind: 'dir', path: dp };
  log(`\n==> [1/4] 使用已解压目录：${dp}`);
}

let unpacked = source.path;
if (source.kind === 'zip') {
  if (opt.dryRun) {
    log('    （dry-run）跳过解压');
  } else {
    tmpUnpack = mkdtempSync(resolve(tmpdir(), 'hivebridge-unpack-'));
    log(`\n==> [2/4] 解压到 ${tmpUnpack}`);
    try {
      execFileSync('unzip', ['-q', source.path, '-d', tmpUnpack], { stdio: 'inherit' });
    } catch (e) {
      fail(`解压失败：${e.message}`);
    }
    const inner = resolve(tmpUnpack, 'manifest.json');
    if (existsSync(inner)) {
      unpacked = tmpUnpack;
    } else {
      const { readdirSync } = await import('node:fs');
      const sub = readdirSync(tmpUnpack).filter((f) => existsSync(resolve(tmpUnpack, f, 'manifest.json')));
      if (sub.length !== 1) fail('解压后找不到 manifest.json（根目录或唯一一层子目录内应直接是 manifest.json）');
      unpacked = resolve(tmpUnpack, sub[0]);
    }
    const m = JSON.parse(readFileSync(resolve(unpacked, 'manifest.json'), 'utf8'));
    if (m.name !== extName) fail(`manifest.name 不一致：包内 "${m.name}" vs 仓库 "${extName}"——装错包了`);
    log(`    ✅ 包内版本 v${m.version}，name 校验通过`);
  }
} else {
  log(`\n==> [2/4] 跳过解压（已是目录）`);
}

if (alreadyLoaded && !opt.dryRun && !verifiedLoadDir) verifiedLoadDir = verifyInstalledTarget();

log(`\n==> [3/4] 安装到 ${loadDir}`);
if (opt.dryRun) {
  log('    （dry-run）跳过文件安装');
} else if (alreadyLoaded) {
  const stamp = new Date().toISOString().replace(/[:.]/g, '-').replace('T', '_').slice(0, 19);
  const oldVer = JSON.parse(readFileSync(resolve(loadDir, 'manifest.json'), 'utf8')).version;
  const backupDir = resolve(dirname(loadDir), `hivebridge-rollback-v${oldVer}-${stamp}`);
  cpSync(verifiedLoadDir, backupDir, { recursive: true, verbatimSymlinks: true });
  log(`    ✅ 旧版备份到 ${basename(backupDir)}/`);
  try {
    execFileSync('rsync', ['-a', '--delete', `${unpacked}/`, `${loadDir}/`], { stdio: 'inherit' });
  } catch (e) {
    fail(`rsync 失败：${e.message}`);
  }
  const nowVer = JSON.parse(readFileSync(resolve(loadDir, 'manifest.json'), 'utf8')).version;
  log(`    ✅ 已覆盖安装，目录内版本 v${nowVer}`);
} else {
  mkdirSync(dirname(loadDir), { recursive: true });
  cpSync(unpacked, loadDir, { recursive: true });
  const m = JSON.parse(readFileSync(resolve(loadDir, 'manifest.json'), 'utf8'));
  log(`    ✅ 已解压就位（v${m.version}）——目录路径此后不要改，改了扩展 ID 会变、chrome.storage 会丢`);
  log(`\n==> [3.5/4] 首次加载需要人工完成`);
  const r = await tryLoadUnpacked({ name: extName, loadDir });
  if (tmpUnpack) rmSync(tmpUnpack, { recursive: true, force: true });
  console.error(`manual-required：${r.detail || '请在 chrome://extensions/ 手动加载目录并确认扩展 ID'}`);
  process.exit(2);
}

const wantVer = opt.dryRun
  ? manifest.version
  : alreadyLoaded
    ? JSON.parse(readFileSync(resolve(loadDir, 'manifest.json'), 'utf8')).version
    : manifest.version;
if (opt.noReload) {
  log(`\n==> [4/4] 跳过重新加载（--no-reload）。手动收尾：chrome://extensions 搜 HiveBridge -> 点「重新加载」`);
} else {
  log(`\n==> [4/4] 重新加载扩展（ego-browser）`);
  const r = reloadExtension({ name: extName, expectVersion: wantVer, extensionId, loadDir, dryRun: opt.dryRun });
  if (opt.dryRun) {
    log('    （dry-run）跳过重载');
  } else if (!r.ok) {
    fail(`重载未完成，已保留安装目录与备份及浏览器证据：${JSON.stringify(r, null, 2)}`);
  } else {
    log(`    ✅ 已重新加载，快照中版本=${r.version || '未读到'}`);
  }
}

if (tmpUnpack) rmSync(tmpUnpack, { recursive: true, force: true });
log(`\n✅ 安装链完成。\n`);
