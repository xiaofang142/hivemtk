import test from 'node:test'
import assert from 'node:assert/strict'
import { createServer } from 'vite'
import { createSSRApp } from 'vue'
import { renderToString } from 'vue/server-renderer'
import { fileURLToPath } from 'node:url'

const websiteRoot = fileURLToPath(new URL('../', import.meta.url))

test('pricing page renders the configured plans and FAQ', async () => {
  const server = await createServer({ root: websiteRoot, server: { middlewareMode: true, ws: false }, appType: 'custom' })
  try {
    const { default: component } = await server.ssrLoadModule('/src/views/PricingPage.vue')
    const { default: i18n } = await server.ssrLoadModule('/src/i18n/index.js')
    for (const locale of ['zh', 'en', 'ja', 'ar']) {
      i18n.global.locale.value = locale
      const application = createSSRApp(component)
      application.use(i18n)
      application.component('router-link', { props: ['to'], template: '<a :href="to"><slot /></a>' })
      const html = await renderToString(application)
      for (const key of ['模块能力', '基础能力', '可选能力', '如何获取报价？', '可选模块是否默认开启？']) {
        assert.equal(i18n.global.te(key, locale), true, `${locale} is missing ${key}`)
        assert.match(html, new RegExp(i18n.global.t(key, locale).replace(/[.*+?^${}()|[\]\\]/g, '\\$&')))
      }
      assert.match(html, /href="\/modules"/)
      assert.match(html, /href="\/docs"/)
      assert.match(html, /href="https:\/\/work\.xapptool\.cn"/)
      assert.ok(html.length > 1000)
    }
  } finally {
    await server.close()
  }
})
