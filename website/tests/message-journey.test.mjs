import test from 'node:test'
import assert from 'node:assert/strict'
import { existsSync, readdirSync, readFileSync } from 'node:fs'
import { createSSRApp } from 'vue'
import { renderToString } from 'vue/server-renderer'
import { createServer } from 'vite'
import { demoInquiries } from '../src/config/inboxDemo.js'
import { channels, chapters, notificationRoutes, journeyAt, journeyDuration, advanceJourney } from '../src/config/messageJourney.js'

const backend = path => readFileSync(new URL(`../../user-server/internal/${path}`, import.meta.url), 'utf8')
const publicChannels = ['web_embed', 'tiktok', 'wechat', 'wecom', 'wecomcs', 'wecombot', 'telegram', 'whatsapp', 'feishu', 'dingtalk', 'slack', 'onebot', 'custom', 'shopee', 'walmart_us']

test('the channel picker publishes the selected inbound sources and uses website chat by default', () => {
  assert.deepEqual(channels.map(channel => channel.id), publicChannels)
  const gateway = backend('channelgw/registry.go')
  const experimental = [...gateway.matchAll(/Name: model\.(Channel\w+),[^\n]+Experimental: true/g)].map(match => match[1])
  const codes = backend('model/message_event.go')
  const experimentalCodes = experimental.map(name => codes.match(new RegExp(`\\b${name}\\s+=\\s+"(\\w+)"`))[1])
  assert.deepEqual(channels.filter(channel => channel.experimental).map(channel => channel.id).sort(), experimentalCodes.filter(code => publicChannels.includes(code)).sort())
  const alerts = [...backend('model/lead_notify.go').matchAll(/LeadNotifyChannel\w+\s+=\s+"(\w+)"/g)].map(match => match[1])
  assert.deepEqual(notificationRoutes.map(route => route.id).sort(), alerts.sort())
})

test('the website only ships channel logos for the public journey', () => {
  const logos = readdirSync(new URL('../src/assets/channels/', import.meta.url)).filter(name => name.endsWith('.webp'))
  assert.deepEqual(logos.sort(), publicChannels.filter(id => !['web_embed', 'wecombot', 'custom'].includes(id)).map(id => `${id}.webp`).sort())
})

test('the journey hands off one inquiry in order and holds the owner notification through the last frame', () => {
  assert.equal(journeyDuration, 18)
  assert.deepEqual(chapters.map(({ id, start }) => [id, start]), [
    ['report', 0], ['reply', 3], ['profile', 6], ['lead', 9], ['supply', 12], ['notified', 15],
  ])
  const order = ['reply', 'profile', 'lead', 'supply']
  for (const [index, agent] of order.entries()) {
    const start = 3 + index * 3
    assert.equal(journeyAt(start).chapter, agent)
    assert.deepEqual(journeyAt(start + 2.99).completed, order.slice(0, index))
    assert.deepEqual(journeyAt(start + 3).completed, order.slice(0, index + 1))
  }
  assert.deepEqual(journeyAt(18), { chapter: 'notified', completed: order })
  assert.equal(advanceJourney(17.75, .5, false), .25)
  assert.equal(advanceJourney(17.75, .5, true), 18)
})

test('home serves local channel marks and a localized, navigable message journey before playback', async () => {
  const server = await createServer({ server: { middlewareMode: true, ws: false }, appType: 'custom' })
  try {
    const { default: i18n } = await server.ssrLoadModule('/src/i18n/index.js')
    const { default: home } = await server.ssrLoadModule('/src/views/HomePage.vue')
    for (const locale of ['zh', 'en', 'ja', 'ar']) {
      i18n.global.locale.value = locale
      const html = await renderToString(createSSRApp(home).use(i18n))
      const section = html.match(/<section\b.*?<\/section>/s)?.[0]
      assert.match(section, /id="message-bus"/, locale)
      assert.equal(html.match(/<h1\b/g)?.length, 1, locale)
      const title = section.match(/<h1\b.*?<\/h1>/s)?.[0].replace(/<[^>]+>/g, '')
      const translate = i18n.global.t
      assert.equal(title, translate('一条咨询，') + translate('四个 AI 接力。'), locale)
      const inquiry = demoInquiries[1]
      assert.ok(section.includes(translate(inquiry.message)), locale)
      assert.ok(!section.includes(translate(inquiry.reply)), locale)
      assert.ok(!section.includes(translate(inquiry.lead)), locale)
      assert.deepEqual([...section.matchAll(/data-channel="([^"]+)"/g)].map(result => result[1]), publicChannels, locale)
      assert.equal(section.match(/data-notify=/g)?.length, notificationRoutes.length)
      assert.equal(section.match(/data-chapter=/g)?.length, 6)
      assert.deepEqual([...section.matchAll(/data-agent="([^"]+)"/g)].map(match => match[1]), ['reply', 'profile', 'lead', 'supply'], locale)
      const names = { zh: 'AI 客服', en: 'AI Support', ja: 'AI接客', ar: 'خدمة العملاء الذكية' }
      assert.ok(section.includes(names[locale]), locale)
      for (const chapter of chapters) {
        for (const key of [chapter.label, chapter.message, chapter.name, chapter.action, chapter.result].filter(Boolean)) {
          assert.ok(i18n.global.te(key, locale), `${locale}: ${key}`)
          if (locale !== 'zh') assert.notEqual(translate(key), key, `${locale}: ${key}`)
        }
      }
      assert.ok(section.includes(translate('在授权范围内匹配上下游供需')), locale)
      assert.ok(section.includes(translate('AI 供应链')), locale)
      assert.ok(section.includes(translate('供应链推荐')), locale)
      assert.ok(section.includes(translate('管理员需创建并启用供应链智能体、绑定渠道账号并授权撮合范围。业务人员负责交易对接，系统不代替签约、支付或履约。')), locale)
      assert.match(section, /wecom\.webp/)
      assert.doesNotMatch(section, /src="(?:https?:|\/\/|undefined)|<img(?![^>]*src=)/)
      if (locale === 'en' || locale === 'ar') assert.doesNotMatch(section, /[\u4e00-\u9fff]/)
    }
  } finally {
    await server.close()
  }
})

test('footer and deploy help link to the issue tracker without serving a personal contact QR code', async () => {
  assert.equal(existsSync(new URL('../public/wechat.jpg', import.meta.url)), false)
  const server = await createServer({ server: { middlewareMode: true, ws: false }, appType: 'custom' })
  try {
    const { default: i18n } = await server.ssrLoadModule('/src/i18n/index.js')
    const { default: footer } = await server.ssrLoadModule('/src/components/FooterSection.vue')
    const { default: deploy } = await server.ssrLoadModule('/src/views/DeployPage.vue')
    const issueLabels = { zh: '提交问题', en: 'File an issue', ja: 'Issue を作成', ar: 'أبلغ عن مشكلة' }
    for (const [locale, issueLabel] of Object.entries(issueLabels)) {
      i18n.global.locale.value = locale
      for (const page of [footer, deploy]) {
        const app = createSSRApp(page).use(i18n)
        app.component('RouterLink', { render: () => null })
        const html = await renderToString(app)
        const issueLink = html.match(/<a\b[^>]*href="https:\/\/github\.com\/xiaofang142\/hivemtk\/issues"[^>]*>([^<]+)<\/a>/)
        assert.equal(issueLink?.[1], issueLabel, locale)
        assert.doesNotMatch(html, /wechat\.jpg|Copy WeChat ID|复制微信号|wechat-id/)
      }
    }
  } finally {
    await server.close()
  }
})
