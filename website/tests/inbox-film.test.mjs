import test from 'node:test'
import assert from 'node:assert/strict'
import { createServer } from 'vite'
import { createSSRApp } from 'vue'
import { renderToString } from 'vue/server-renderer'

test('home and FAQ introduce the conversation in the chosen language before playback', async () => {
  const server = await createServer({ server: { middlewareMode: true, ws: false }, appType: 'custom' })
  try {
    const { default: i18n } = await server.ssrLoadModule('/src/i18n/index.js')
    const { CLOUD_URL } = await server.ssrLoadModule('/src/config/content.js')
    for (const page of ['HomePage', 'FaqPage']) {
      const { default: view } = await server.ssrLoadModule(`/src/views/${page}.vue`)
      for (const [locale, inquiry] of Object.entries({ zh: '试骑', en: 'test ride', ja: '試乗', ar: 'الدراجة' })) {
        i18n.global.locale.value = locale
        const html = await renderToString(createSSRApp(view).use(i18n))
        const video = html.match(/<video\b[^>]+>/g) || []
        assert.equal(video.length, 1, `${page} ${locale}`)
        assert.match(video[0], /poster="[^"]+"/)
        assert.doesNotMatch(video[0], /autoplay/)
        assert.ok(html.includes(inquiry), `${page} ${locale}`)
        if (page === 'HomePage') {
          assert.ok(html.includes(`href="${CLOUD_URL}"`))
          assert.doesNotMatch(html, /outbox|channelgw|HTTP ingress/i)
        } else {
          assert.match(html, /<details\b/)
          assert.doesNotMatch(html, /<details\b[^>]*\bopen\b/)
        }
      }
    }
  } finally {
    await server.close()
  }
})
