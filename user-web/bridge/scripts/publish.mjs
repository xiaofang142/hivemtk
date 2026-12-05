#!/usr/bin/env node
import { execFileSync } from 'node:child_process';
import { readFileSync, existsSync, cpSync, mkdirSync, readdirSync } from 'node:fs';
import { homedir } from 'node:os';
import { resolve, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';
import { reloadExtension } from './lib/ego-browser.mjs';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const args = process.argv.slice(2);
const opt = {
  reload: args.includes('--reload'),
  skipBuild: args.includes('--skip-build'),
  selfHosted: args.includes('--self-hosted'),
  dryRun: args.includes('--dry-run'),
};

const log = (s) => console.log(s);
const fail = (s) => {
  console.error(`\n❌ ${s}\n`);
  process.exit(1);
};

const pkg = JSON.parse(readFileSync(resolve(root, 'package.json'), 'utf8'));
const version = pkg.version;
const dist = resolve(root, 'dist');
const releaseDir = resolve(root, 'release');

const manifest = JSON.parse(readFileSync(resolve(root, 'manifest.json'), 'utf8'));
if (manifest.version !== version) {
  fail(`版本不一致：package.json=${version} / manifest.json=${manifest.version}\n   请先改成同一个版本再发版。`);
}

const onlineServer = process.env.BRIDGE_ONLINE_SERVER || '';
if (!opt.skipBuild && !opt.selfHosted && !onlineServer) {
  fail(
    '未提供 BRIDGE_ONLINE_SERVER。\n' +
    '   官方发行包必须注入线上地址，例如：\n' +
    '     BRIDGE_ONLINE_SERVER=https://workapi.xapptool.cn npm run publish -- --reload\n' +
    '   如果确实要发自部署产物（默认 localhost:8204），请显式加 --self-hosted。',
  );
}

log(`\n🐝 HiveBridge 发布链 v${version}`);
log(`   构建口径：${opt.skipBuild ? '跳过构建（--skip-build）' : onlineServer ? `线上地址注入 ${onlineServer}` : '自部署（localhost:8204）'}`);
if (opt.dryRun) log('   模式：--dry-run（只打印，不动文件）');

let loadDir = process.env.HIVEBRIDGE_LOAD_DIR || '';
let extensionId = process.env.HIVEBRIDGE_EXTENSION_ID || '';
if (!loadDir || !extensionId) {
  const cfgPath = resolve(homedir(), '.hivebridge-publish.json');
  if (existsSync(cfgPath)) {
    try {
      const cfg = JSON.parse(readFileSync(cfgPath, 'utf8'));
      if (!loadDir && cfg && typeof cfg.loadDir === 'string' && cfg.loadDir) loadDir = cfg.loadDir;
      if (!extensionId && cfg && typeof cfg.extensionId === 'string') extensionId = cfg.extensionId;
    } catch (e) {
      fail(`读取 ${cfgPath} 失败：${e.message}`);
    }
  }
}
if (!loadDir) {
  fail(
    '未配置 Chrome 扩展加载目录。请用环境变量或配置文件二选一：\n' +
    '   export HIVEBRIDGE_LOAD_DIR=/路径/到/Chrome加载的扩展目录\n' +
    '   echo \'{"loadDir":"/路径/到/Chrome加载的扩展目录"}\' > ~/.hivebridge-publish.json',
  );
}
loadDir = resolve(loadDir.replace(/^~/, homedir()));
if (!opt.dryRun && !/^[a-p]{32}$/.test(extensionId)) fail('更新需要有效的 HIVEBRIDGE_EXTENSION_ID 或 ~/.hivebridge-publish.json 的 extensionId');

if (!existsSync(loadDir)) fail(`加载目录不存在：${loadDir}`);
const installedManifestPath = resolve(loadDir, 'manifest.json');
if (!existsSync(installedManifestPath)) {
  fail(`${loadDir} 下没有 manifest.json，不像一个已加载的扩展目录——拒绝 --delete 同步。`);
}
let installedVersion = null;
try {
  const im = JSON.parse(readFileSync(installedManifestPath, 'utf8'));
  installedVersion = im.version;
  if (im.name !== manifest.name) {
    fail(`目录名不匹配：${loadDir} 的 manifest.name=${im.name}，仓库是 ${manifest.name}——指错目录了。`);
  }
} catch (e) {
  fail(`读取 ${installedManifestPath} 失败：${e.message}`);
}
log(`\n==> 加载目录：${loadDir}`);
log(`    当前已装版本 v${installedVersion} -> 将安装 v${version}`);

if (!opt.dryRun) {
  const preflight = reloadExtension({ name: manifest.name, expectVersion: installedVersion, extensionId, loadDir, verifyOnly: true });
  if (!preflight.ok) fail(`安装前身份预检失败，未备份或覆盖加载目录：${JSON.stringify(preflight, null, 2)}`);
}

if (!opt.skipBuild) {
  log(`\n==> [1/4] 构建与打包（npm run release）`);
  if (!opt.dryRun) {
    execFileSync('npm', ['run', 'release'], { cwd: root, stdio: 'inherit' });
  }
} else {
  log(`\n==> [1/4] 跳过构建`);
}
if (!existsSync(dist)) fail(`dist 不存在：${dist}（先跑一次构建）`);

log(`\n==> [2/4] 产物校验`);
const checks = [];
const distManifest = JSON.parse(readFileSync(resolve(dist, 'manifest.json'), 'utf8'));
checks.push([`dist/manifest.json 版本 = ${version}`, distManifest.version === version]);

const zipPath = resolve(releaseDir, `hivebridge-${version}.zip`);
if (existsSync(zipPath)) {
  let zipManifest = '';
  try {
    zipManifest = execFileSync('unzip', ['-p', zipPath, 'manifest.json'], { encoding: 'utf8' });
  } catch {
    checks.push(['zip 可读取', false]);
  }
  if (zipManifest) {
    checks.push([`zip 内 manifest.json 版本 = ${version}`, JSON.parse(zipManifest).version === version]);
  }
} else {
  checks.push([`release/hivebridge-${version}.zip 存在`, false]);
}

if (onlineServer) {
  const popup = readFileSync(resolve(dist, 'popup.js'), 'utf8');
  checks.push([`popup.js 含注入地址 ${onlineServer}`, popup.includes(onlineServer)]);
}

const failed = checks.filter(([, ok]) => !ok);
for (const [label, ok] of checks) log(`    ${ok ? '✅' : '❌'} ${label}`);
if (failed.length) fail(`产物校验未通过（${failed.length} 项），终止安装。`);

log(`\n==> [3/4] 安装到 Chrome 加载目录`);
const stamp = new Date().toISOString().replace(/[:.]/g, '-').replace('T', '_').slice(0, 19);
const backupDir = resolve(dirname(loadDir), `hivebridge-rollback-v${installedVersion}-${stamp}`);
if (opt.dryRun) {
  log(`    （dry-run）将备份 ${loadDir} -> ${backupDir}`);
  log(`    （dry-run）将 rsync -a --delete ${dist}/ -> ${loadDir}/`);
} else {
  try {
    mkdirSync(backupDir);
    for (const entry of readdirSync(loadDir)) {
      cpSync(resolve(loadDir, entry), resolve(backupDir, entry), {
        recursive: true, force: false, errorOnExist: true,
      });
    }
  } catch (e) {
    fail(`不能创建独立备份，未开始安装：${e.message}`);
  }
  log(`    已备份旧版 -> ${backupDir}`);
  execFileSync('rsync', ['-a', '--delete', `${dist}/`, `${loadDir}/`], { stdio: 'inherit' });
  const nowVersion = JSON.parse(readFileSync(installedManifestPath, 'utf8')).version;
  if (nowVersion !== version) {
    fail(`安装后校验失败：${loadDir} 里是 v${nowVersion}，期望 v${version}。可从 ${backupDir} 回滚。`);
  }
  log(`    已同步，目录内版本 v${nowVersion}`);

}

if (!opt.reload) {
  log(`\n==> [4/4] 跳过重新加载（未传 --reload）`);
  log(`\n✅ 完成。手动收尾：chrome://extensions 搜 HiveBridge -> 点「重新加载」\n`);
} else {
  log(`\n==> [4/4] 重新加载扩展（ego-browser）`);
  const r = reloadExtension({ name: manifest.name, expectVersion: version, extensionId, loadDir, dryRun: opt.dryRun });
  if (!opt.dryRun) {
    if (!r.ok) {
      fail(`重新加载未完成，已保留安装目录与备份及浏览器证据：${JSON.stringify(r, null, 2)}`);
    }
    log(`    ✅ 已重新加载，快照中版本=${r.version || '未读到'}`);
  } else {
    log('    （dry-run）将调 ego-browser 打开 chrome://extensions 并点「重新加载」');
  }
  if (!opt.dryRun) log(`\n✅ 发布链完成：v${version} 已安装、已重新加载。\n`);
}
