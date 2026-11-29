import { print as _print } from './lib/stdout.cjs';
import { chromium } from 'playwright';
import { readFileSync, writeFileSync } from 'fs';

/**
 * 用法: node scripts/full_scan.mjs [--dry-run] [--allow-write]
 *        [--allow-destructive --allow-label=精确按钮文本 ...]
 *
 * 安全默认：第一阶段只做路由导航（GET）；第二阶段默认只点击「只读」按钮。
 * 写操作必须显式 --allow-write；写/危险动词即使开启开关，危险类仍需
 * --allow-destructive + --allow-label 精确放行。每次点击/跳过都会记录。
 */
const ADMIN_USER = process.env.UIT_ADMIN_USER;
const ADMIN_PASSWORD = process.env.UIT_ADMIN_PASS;
if (!ADMIN_USER || !ADMIN_PASSWORD) {
  console.error('UIT_ADMIN_USER / UIT_ADMIN_PASS 未设置，拒绝运行（禁止在脚本中硬编码口令）');
  process.exit(1);
}

const ALLOW_WRITE = process.argv.includes('--allow-write');
const ALLOW_DESTRUCTIVE = process.argv.includes('--allow-destructive');
const DRY_RUN = process.argv.includes('--dry-run');
const ALLOW_LABELS = new Set(
  process.argv.filter(a => a.startsWith('--allow-label=')).map(a => a.slice('--allow-label='.length).trim()).filter(Boolean)
);

const DANGER_PATTERNS = [/删除|移除|清空|销毁|注销|吊销|断开|解绑|封禁|禁用|停用|下架|冻结|退款|终止|重置|发布|发送|执行|运行|delete|remove|destroy|revoke|disable|deactivate|terminate|reset|publish|send|execute|run/i];
const WRITE_PATTERNS = [/新建|创建|添加|新增|保存|提交|生成|导入|同步|开通|连接|授权|审核|通过|驳回|打款|结算|save|submit|create|add|import|sync|authorize|approve|reject/i];
const READ_PATTERNS = [/查看|详情|预览|展开|更多|日志|历史|统计|说明|文档|帮助|指南|复制|下载|导出|搜索|查询|筛选|刷新|view|detail|preview|expand|more|log|history|stat|help|guide|copy|download|export|search|query|filter|refresh/i];

function classifyButton(text) {
  if (!text) return 'unknown';
  if (DANGER_PATTERNS.some(p => p.test(text))) return 'danger';
  if (WRITE_PATTERNS.some(p => p.test(text))) return 'write';
  if (READ_PATTERNS.some(p => p.test(text))) return 'read';
  return 'unknown';
}

function clickPolicy(kind, text) {
  const allowlisted = ALLOW_LABELS.has(text);
  if (kind === 'read') return { allowed: true, reason: '只读' };
  if (kind === 'danger') {
    if (!ALLOW_DESTRUCTIVE) return { allowed: false, reason: '危险操作默认拒绝（--allow-destructive 未开启）' };
    if (!allowlisted) return { allowed: false, reason: '危险动词需 --allow-label 精确放行' };
    return { allowed: true, reason: '--allow-destructive + --allow-label' };
  }
  if (kind === 'write') {
    return ALLOW_WRITE
      ? { allowed: true, reason: '--allow-write' }
      : { allowed: false, reason: '写操作默认拒绝（--allow-write 未开启）' };
  }
  return ALLOW_WRITE
    ? { allowed: true, reason: '未分类按钮，--allow-write 放行' }
    : { allowed: false, reason: '未分类按钮默认拒绝（--allow-write 未开启）' };
}

const BASE = 'http://localhost:8211';
const routes = readFileSync('/tmp/routes.txt', 'utf8').trim().split('\n').filter(Boolean);

_print(`📋 共 ${routes.length} 个路由待扫描\n`);

const browser = await chromium.launch({ headless: true });
const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 } });
const page = await ctx.newPage();

const pageErrors = new Map(); // route -> [errors]
page.on('console', msg => {
  if (msg.type() === 'error') {
    const url = new URL(page.url());
    const key = url.hash.replace('#/', '').split('?')[0] || '/';
    if (!pageErrors.has(key)) pageErrors.set(key, []);
    pageErrors.get(key).push(msg.text().slice(0, 120));
  }
});
page.on('pageerror', err => {
  const url = new URL(page.url());
  const key = url.hash.replace('#/', '').split('?')[0] || '/';
  if (!pageErrors.has(key)) pageErrors.set(key, []);
  pageErrors.get(key).push('PAGE: ' + err.message.slice(0, 100));
});

// 登录
_print('🔐 登录...');
await page.goto(BASE + '/#/login');
await page.waitForTimeout(1500);
await page.getByRole('textbox', { name: '用户名' }).fill(ADMIN_USER);
await page.getByRole('textbox', { name: '密码' }).fill(ADMIN_PASSWORD);
await page.getByRole('button', { name: '登录' }).click();
await page.waitForTimeout(2500);
_print(`✅ 已登录, 当前: ${page.url()}\n`);

const results = { passed: [], failed: [], zeroBtn: [], consoleErr: [] };
let btnTotal = 0, clickTotal = 0, clickFail = 0;

for (const route of routes) {
  const url = BASE + '#/' + route.replace(/^\//, '');
  await page.goto(url, { timeout: 8000 });
  await page.waitForTimeout(700);
  
  const currentErrors = pageErrors.get(route) || [];
  
  // 页面是否 404
  const info = await page.evaluate(() => {
    const text = document.body?.innerText || '';
    const has404 = text.includes('404') && text.length < 600;
    const bodyLen = text.length;
    const title = document.title;
    
    // 扫按钮
    const buttons = [];
    document.querySelectorAll('button, .el-button, [role="button"], .el-link--primary').forEach(b => {
      if (b.offsetParent === null || b.offsetHeight === 0) return;
      const text = (b.innerText || b.textContent || '').trim().replace(/\s+/g, ' ').slice(0, 30);
      if (!text) return;
      const rect = b.getBoundingClientRect();
      buttons.push({ 
        text, 
        tag: b.tagName.toLowerCase(),
        disabled: b.disabled || b.getAttribute('disabled') !== null || b.getAttribute('aria-disabled') === 'true',
        cls: b.className?.includes('el-button') ? 'el' : '',
        w: Math.round(rect.width),
        h: Math.round(rect.height),
        x: Math.round(rect.x),
        y: Math.round(rect.y)
      });
    });
    
    // 去重（同文本同位置只算一个）
    const seen = new Set();
    const unique = [];
    for (const btn of buttons) {
      const k = `${btn.text}_${btn.x}_${btn.y}`;
      if (!seen.has(k)) { seen.add(k); unique.push(btn); }
    }
    
    return { has404, bodyLen, title, buttons: unique };
  });
  
  btnTotal += info.buttons.length;
  
  if (info.has404) {
    results.failed.push({ route, reason: '404 Page' });
    _print(`  ❌ ${route} → 404`);
  } else {
    results.passed.push({ 
      route, 
      bodyLen: info.bodyLen, 
      btnCount: info.buttons.length,
      errCount: currentErrors.length
    });
    
    const flags = [];
    if (info.buttons.length === 0 && info.bodyLen > 200) { flags.push('无按钮'); results.zeroBtn.push(route); }
    if (currentErrors.length > 0) { flags.push(`err=${currentErrors.length}`); results.consoleErr.push({ route, errors: currentErrors.slice(0, 3) }); }
    
    const flagStr = flags.length ? ` [${flags.join(',')}]` : '';
    _print(`  ✅ ${route} (${info.buttons.length} btn)${flagStr}`);
  }
}

// ======== 第二阶段：对有按钮的页面尝试点击（默认只读） ========
_print(`\n========================================`);
_print(`第二阶段: 按钮交互测试`);
_print(`策略: ${DRY_RUN ? 'dry-run（不点击）' : ALLOW_WRITE ? '允许写操作' : '只读'}${ALLOW_DESTRUCTIVE ? ' + 危险操作需 allow-label' : ''}`);
_print(`========================================\n`);

const clickablePages = results.passed.filter(p => p.btnCount > 0 && p.btnCount < 30);
_print(`🎯 选 ${clickablePages.length} 个页面做按钮点击测试\n`);

const clickResults = [];
let skippedTotal = 0;

if (DRY_RUN) {
  _print('🧪 --dry-run：跳过按钮点击阶段\n');
} else {
  for (const pageInfo of clickablePages.slice(0, 40)) {
    const route = pageInfo.route;
    const url = BASE + '#/' + route.replace(/^\//, '');

    await page.goto(url, { timeout: 8000 });
    await page.waitForTimeout(600);

    // 重新扫按钮（页面可能已变）
    const buttons = await page.evaluate(() => {
      const arr = [];
      document.querySelectorAll('button, .el-button, .el-link--primary').forEach((b, i) => {
        if (b.offsetParent === null || b.offsetHeight === 0) return;
        const text = (b.innerText || b.textContent || '').trim().replace(/\s+/g, ' ').slice(0, 25);
        if (!text) return;
        arr.push({ text, disabled: b.disabled, index: i });
      });
      return arr;
    });

    // 按文本分类，并应用点击策略；默认只点只读按钮，最多 3 个
    const candidates = buttons.filter(b => !b.disabled).map(b => {
      const kind = classifyButton(b.text);
      return { ...b, kind, policy: clickPolicy(kind, b.text) };
    });
    const allowed = candidates.filter(b => b.policy.allowed).slice(0, 3);
    const denied = candidates.filter(b => !b.policy.allowed);
    const pageClickResult = { route, clicks: [], skipped: [] };

    for (const btn of denied) {
      skippedTotal++;
      pageClickResult.skipped.push({ btn: btn.text, kind: btn.kind, reason: btn.policy.reason });
      if (pageClickResult.skipped.length <= 5) {
        _print(`    ⏭️  跳过 [${btn.kind}] "${btn.text}"（${btn.policy.reason}）`);
      }
    }

    for (const btn of allowed) {
      clickTotal++;
      try {
        // 用 text 找按钮
        const btnEl = page.getByRole('button', { name: new RegExp(btn.text.replace(/[.*+?^${}()|[\]\\]/g, '\\$&').slice(0, 15)) }).first();
        const beforeUrl = page.url();

        await btnEl.click({ timeout: 2000 }).catch(() => {
          // fallback: 用 index 点击（不使用 force，避免绕过遮挡/禁用状态）
          return page.locator('button, .el-button').nth(btn.index).click({ timeout: 2000 });
        });
        await page.waitForTimeout(400);

        const afterUrl = page.url();
        const afterModal = await page.evaluate(() => !!document.querySelector('.el-dialog[aria-hidden="false"], .el-message-box, .el-drawer'));

        // 如果弹出对话框，关掉
        if (afterModal) {
          await page.keyboard.press('Escape').catch(() => {});
          await page.waitForTimeout(200);
        }

        const navigated = beforeUrl !== afterUrl;
        pageClickResult.clicks.push({ btn: btn.text, kind: btn.kind, policy: btn.policy.reason, ok: true, navigated, modal: afterModal });
        _print(`    👆 [${btn.kind}] "${btn.text}" → ${navigated ? '导航' : afterModal ? '弹窗' : '无变化'}`);

      } catch (e) {
        clickFail++;
        pageClickResult.clicks.push({ btn: btn.text, kind: btn.kind, policy: btn.policy.reason, ok: false, error: e.message.slice(0, 60) });
        _print(`    ❌ "${btn.text}" 点击失败: ${e.message.slice(0, 50)}`);
      }
    }

    clickResults.push(pageClickResult);
    _print(`  📄 ${route}: 点击 ${allowed.length}/${buttons.length}，跳过 ${denied.length}（明细见 JSON）`);
  }
}

// ======== 汇总 ========
_print(`\n========================================`);
_print(`最终汇总`);
_print(`========================================`);
_print(`✅ 页面通过: ${results.passed.length}/${routes.length}`);
_print(`❌ 页面失败: ${results.failed.length}`);
_print(`📊 总按钮数: ${btnTotal}`);
_print(`👆 按钮点击: ${clickTotal} (${clickFail} 失败)`);
_print(`⏭️  策略跳过: ${skippedTotal}`);
_print(`⚠️  有 console error: ${results.consoleErr.length}`);
_print(`📭 无按钮页面: ${results.zeroBtn.length}`);

if (results.failed.length) {
  _print(`\n❌ 失败路由:`);
  results.failed.forEach(f => _print(`  ${f.route} → ${f.reason}`));
}
if (results.consoleErr.length) {
  _print(`\n⚠️  Console error (前 10):`);
  results.consoleErr.slice(0, 10).forEach(e => _print(`  ${e.route}: ${e.errors[0]}`));
}

writeFileSync('/tmp/full_scan_result.json', JSON.stringify({
  policy: { dryRun: DRY_RUN, allowWrite: ALLOW_WRITE, allowDestructive: ALLOW_DESTRUCTIVE, allowLabels: [...ALLOW_LABELS] },
  results,
  clickResults,
}, null, 2));
_print(`\n💾 完整结果 → /tmp/full_scan_result.json`);

await browser.close();
