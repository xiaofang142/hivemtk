import { cpSync, existsSync, mkdirSync, readFileSync, readdirSync, rmSync, statSync, writeFileSync } from 'fs'
import { resolve, dirname } from 'path'
import { fileURLToPath } from 'url'
import { createHash } from 'node:crypto'

const __dirname = dirname(fileURLToPath(import.meta.url))
const distDir = resolve(__dirname, '../dist')
const publicDir = resolve(__dirname, '../public')

if (!existsSync(distDir)) {
  console.error('✗ dist 目录不存在，请先执行 vite build')
  process.exit(1)
}

console.log('  → 清理 Vite 默认生成的多入口产物（index-*.html）...')
try {
  for (const name of readdirSync(distDir)) {
    if (/^index-.*\.html$/.test(name)) {
      rmSync(resolve(distDir, name))
      console.log(`    ✓ removed ${name}`)
    }
  }
} catch (e) {}

console.log('  → 确保 favicon.svg 存在...')
const distFavicon = resolve(distDir, 'favicon.svg')
const publicFavicon = resolve(publicDir, 'favicon.svg')
if (!existsSync(distFavicon) && existsSync(publicFavicon)) {
  cpSync(publicFavicon, distFavicon)
  console.log('    ✓ public/favicon.svg -> dist/favicon.svg')
}

console.log('  → 铺设静态路由的 <route>/index.html ...')
const distIndex = resolve(distDir, 'index.html')
if (!existsSync(distIndex)) {
  console.error('✗ dist/index.html 不存在，无法铺设路由壳文件')
  process.exit(1)
}
const shellText = readFileSync(distIndex, 'utf-8').replace(
  /(<meta (?:property="og:image"|name="twitter:image") content=")\/(?!\/)/g,
  '$1https://xapptool.cn/'
)

const widgetInitPath = resolve(distDir, 'widget-init.js')
const widgetText = existsSync(widgetInitPath) ? readFileSync(widgetInitPath, 'utf-8') : ''
const widgetOrigin = 'https://work.xapptool.cn'
const cspMeta = [...shellText.matchAll(/<meta\b[^>]*>/gi)]
  .map(([tag]) => tag)
  .find((tag) => /http-equiv\s*=\s*(["'])Content-Security-Policy\1/i.test(tag)) || ''
const cspContent = cspMeta.match(/\bcontent\s*=\s*(["'])(.*?)\1/i)?.[2] || ''
const cspDirectives = Object.fromEntries(cspContent.split(';').map((directive) => {
  const [name, ...sources] = directive.trim().split(/\s+/)
  return [name, sources]
}))
const widgetChecks = [
  ['页面加载 /widget-init.js', /<script\b[^>]*\bsrc\s*=\s*(["'])\/widget-init\.js(?:\?v=[a-f0-9]{12})?\1[^>]*>/i.test(shellText)],
  ['引导文件存在', existsSync(widgetInitPath)],
  ['配置全局 window.MarketingChatWidgetConfig', widgetText.includes('window.MarketingChatWidgetConfig')],
  ['有效 identifyCode', /\bidentifyCode\s*:\s*(["'])cid_[A-Za-z0-9_-]+\1/.test(widgetText)],
  ['客服 SDK 地址', widgetText.includes(`${widgetOrigin}/embed/marketing-chat-widget.iife.js`)],
  ["script-src 允许同源引导", cspDirectives['script-src']?.includes("'self'")],
  ['script-src 允许客服 SDK', cspDirectives['script-src']?.includes(widgetOrigin)],
  ['frame-src 允许客服面板', cspDirectives['frame-src']?.includes(widgetOrigin)],
]
const missing = widgetChecks.filter(([, passed]) => !passed)
if (missing.length > 0) {
  console.error('✗ 客服引导不可用（dist/index.html / dist/widget-init.js）：')
  for (const [label] of missing) console.error(`    - ${label}`)
  process.exit(1)
}
console.log('    ✓ 客服引导已引用，识别码、SDK 与 CSP 检查通过')

const routerSrc = readFileSync(resolve(__dirname, '../src/router/index.js'), 'utf-8')
const routes = [...new Set(
  [...routerSrc.matchAll(/path:\s*'\/([^'*:?]+)'/g)].map((m) => m[1])
)]
if (routes.length < 5) {
  console.error(`✗ 从 src/router/index.js 只解析到 ${routes.length} 条静态路由（<5），疑似解析失效`)
  process.exit(1)
}
const widgetVersion = createHash('sha256').update(widgetText).digest('hex').slice(0, 12)
const shell = shellText.replace(
  /(<script\b[^>]*\bsrc\s*=\s*)(["'])\/widget-init\.js(?:\?v=[a-f0-9]{12})?\2/gi,
  `$1$2/widget-init.js?v=${widgetVersion}$2`
)
writeFileSync(distIndex, shell)
for (const route of routes) {
  const dir = resolve(distDir, route)
  mkdirSync(dir, { recursive: true })
  writeFileSync(resolve(dir, 'index.html'), shell)
}
console.log(`    ✓ ${routes.length} 个路由目录: ${routes.join(', ')}`)

console.log('  → 生成 404.html（SPA 兜底）...')
writeFileSync(resolve(distDir, '404.html'), shell)
console.log('    ✓ dist/index.html -> dist/404.html')

console.log('✓ postbuild 完成')
console.log('  dist 内容:')
try {
  for (const name of readdirSync(distDir).sort()) {
    const p = resolve(distDir, name)
    if (statSync(p).isFile()) {
      console.log(`    ${name}`)
    } else if (statSync(p).isDirectory()) {
      console.log(`    ${name}/`)
    }
  }
} catch (e) {}
