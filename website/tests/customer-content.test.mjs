import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync, readdirSync } from 'node:fs'
import { createServer } from 'vite'
import { createSSRApp } from 'vue'
import { renderToString } from 'vue/server-renderer'
import { fileURLToPath } from 'node:url'

const websiteRoot = fileURLToPath(new URL('../', import.meta.url))
const readSource = (path) => readFileSync(new URL(`../${path}`, import.meta.url), 'utf8')
const editorialText = /据实填写|具实填写|基于当前|当前代码|源码核对|核对源码|可核对|事实源|按事实展示|按当前源码|代码事实|未经核实|不在本页硬编码|不展示硬编码|不能宣称|官网仅|官网页面应|不应做绝对承诺/

test('feature cards render translated configuration after changing languages', async () => {
  const server = await createServer({ root: websiteRoot, server: { middlewareMode: true, ws: false }, appType: 'custom' })
  try {
    const { default: component } = await server.ssrLoadModule('/src/components/FeaturesSection.vue')
    const { default: i18n } = await server.ssrLoadModule('/src/i18n/index.js')
    for (const locale of ['en', 'ja', 'ar']) {
      i18n.global.locale.value = locale
      const application = createSSRApp(component)
      application.use(i18n)
      const html = await renderToString(application)
      assert.ok(html.includes(i18n.global.t('五层后端架构')), locale)
      assert.ok(html.includes(i18n.global.t('从客户与会话到知识库、AI 和营销触达，按租户模块配置启用。')), locale)
      assert.ok(html.includes(i18n.global.t('供应链协同方案')), locale)
      assert.ok(html.includes(i18n.global.t('整理上下游供需信息，在已授权的渠道账号范围内推荐匹配线索，并通知账号负责人跟进。需由管理员创建并启用智能体、绑定账号及授予撮合范围；业务人员负责后续交易对接，系统不代替签约、支付或履约。')), locale)
      assert.doesNotMatch(html, /五层后端架构|按业务组合/)
    }
  } finally {
    await server.close()
  }
})

test('desktop, mobile and home experience links use the configured application address', async () => {
  const server = await createServer({ root: websiteRoot, server: { middlewareMode: true, ws: false }, appType: 'custom' })
  try {
    const { CLOUD_URL, nav, hero } = await server.ssrLoadModule('/src/config/content.js')
    assert.equal(nav.cta.href, CLOUD_URL)
    assert.equal(nav.cta.label, '在线体验')
    assert.equal(hero.cloudCta.href, CLOUD_URL)
    assert.equal(hero.cloudCta.text, '在线体验')
    const navbar = readSource('src/components/Navbar.vue')
    assert.doesNotMatch(navbar, /@click\.prevent="navigate\(nav\.cta\.href\)"/)
  } finally {
    await server.close()
  }
})

test('customer copy omits editorial notes and revision review controls', () => {
  for (const path of ['src/config/content.js', 'src/views/DocsPage.vue', 'src/views/FeaturesPage.vue', 'src/views/ToolchainPage.vue', 'src/components/HeroSection.vue', 'src/components/FooterSection.vue', 'src/components/TechnicalReferenceOverview.vue', 'src/components/ReferenceDetails.vue', 'src/router/index.js', 'index.html']) {
    assert.doesNotMatch(readSource(path), editorialText, path)
  }
  assert.doesNotMatch(readSource('src/components/TechnicalReferenceOverview.vue'), /reviewedAt/)
  assert.doesNotMatch(readSource('src/views/DocsPage.vue'), /sourceRevision|reviewedAt/)
  assert.doesNotMatch(readSource('src/components/ReferenceDetails.vue'), /block\.sources|sourceBase/)
})

test('customer configuration and updated page copy have translations in every supported language', async () => {
  const dictionaries = { en: {}, ja: {}, ar: {} }
  const directory = new URL('../src/i18n/modules/', import.meta.url)
  for (const filename of readdirSync(directory).filter((name) => name.endsWith('.js'))) {
    const { default: translations } = await import(new URL(filename, directory))
    for (const locale of Object.keys(dictionaries)) Object.assign(dictionaries[locale], translations[locale])
  }
  const labels = new Set()
  for (const path of ['src/config/content.js', 'src/config/technicalReference.js', 'src/router/index.js']) {
    for (const match of readSource(path).matchAll(/'([^'\n]*[\u3400-\u9fff][^'\n]*)'/g)) labels.add(match[1])
  }
  for (const path of ['src/views/DocsPage.vue', 'src/components/HeroSection.vue', 'src/components/FooterSection.vue', 'src/components/TechnicalReferenceOverview.vue']) {
    for (const match of readSource(path).matchAll(/\$t\('([^']*[\u3400-\u9fff][^']*)'\)/g)) labels.add(match[1])
  }
  labels.add('了解 Go 五层架构、渠道接入、统一消息处理、数据存储与 HTTP outbox 投递。')
  const missing = []
  const sharedJapaneseLabels = new Set(['名称', '入口'])
  for (const label of labels) for (const locale of Object.keys(dictionaries)) {
    const sharedJapaneseLabel = locale === 'ja' && sharedJapaneseLabels.has(label)
    if (!dictionaries[locale][label] || (dictionaries[locale][label] === label && !sharedJapaneseLabel)) missing.push(`${locale}: ${label}`)
  }
  assert.deepEqual(missing, [])
})
