import test from 'node:test'
import assert from 'node:assert/strict'
import { createServer } from 'vite'
import { createSSRApp } from 'vue'
import { renderToString } from 'vue/server-renderer'

const filmCopy = {
  zh: { inquiry: '试骑', headline: '都有下一步。', agents: ['AI 回复', 'AI 线索', 'AI 客户'] },
  en: { inquiry: 'test ride', headline: 'a next step.', agents: ['AI Replies', 'AI Leads', 'AI Profiles'] },
  ja: { inquiry: '試乗', headline: '次の一歩へ。', agents: ['AI返信', 'AIリード', 'AI顧客分析'] },
  ar: { inquiry: 'دراجة', headline: 'خطوة تالية.', agents: ['الردود', 'الفرص', 'ملفات العملاء'] },
}

test('home and FAQ show the inquiry and three localized agent controls before playback', async () => {
  const server = await createServer({ server: { middlewareMode: true, ws: false }, appType: 'custom' })
  try {
    const { default: i18n } = await server.ssrLoadModule('/src/i18n/index.js')
    const { CLOUD_URL } = await server.ssrLoadModule('/src/config/content.js')
    for (const page of ['HomePage', 'FaqPage']) {
      const { default: view } = await server.ssrLoadModule(`/src/views/${page}.vue`)
      for (const [locale, { inquiry, headline, agents }] of Object.entries(filmCopy)) {
        i18n.global.locale.value = locale
        const html = await renderToString(createSSRApp(view).use(i18n))
        const video = html.match(/<video\b[^>]+>/g) || []
        assert.equal(video.length, 1, `${page} ${locale}`)
        assert.match(video[0], /poster="[^"]+"/)
        assert.doesNotMatch(video[0], /autoplay/)
        assert.ok(html.includes(inquiry), `${page} ${locale}`)
        const controls = html.match(/<figcaption\b[^>]*>(.*?)<\/figcaption>/s)?.[1] ?? ''
        const buttons = controls.match(/<button\b.*?<\/button>/gs) ?? []
        assert.equal(buttons.length, agents.length)
        agents.forEach((agent, index) => assert.ok(buttons[index].includes(agent), `${page} ${locale} ${agent}`))
        if (page === 'HomePage') {
          assert.ok(html.match(/<h1\b.*?<\/h1>/s)?.[0].includes(headline), locale)
          assert.ok(html.includes(`href="${CLOUD_URL}"`))
          assert.match(html, /00:00 \/ 00:15/)
          assert.equal(html.match(/aria-pressed="true"/g)?.length, 1)
          assert.equal(html.match(/aria-pressed="false"/g)?.length, 2)
          const switches = html.match(/<button[^>]+role="switch"[^>]*>/g) ?? []
          assert.equal(switches.length, agents.length)
          agents.forEach((agent, index) => {
            assert.ok(switches[index].includes(`aria-label="${agent}"`))
            assert.match(switches[index], /aria-checked="true"/)
          })
          if (locale !== 'zh') assert.doesNotMatch(html, /只问了营业时间|试骑咨询|关闭任意智能体|店员下一步/)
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
