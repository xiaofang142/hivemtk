import test from 'node:test'
import assert from 'node:assert/strict'
import { existsSync, readdirSync, readFileSync } from 'node:fs'
import { createSSRApp } from 'vue'
import { renderToString } from 'vue/server-renderer'
import { createServer } from 'vite'
import { demoInquiries } from '../src/config/inboxDemo.js'
import { channels, notificationRoutes, journeyAt, journeyDuration } from '../src/config/messageJourney.js'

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

test('the demo does not mark a reply or notification complete before its own delivery step', () => {
  assert.equal(journeyAt(0).chapter, 'report')
  assert.equal(journeyAt(3).chapter, 'bus')
  assert.equal(journeyAt(6).chapter, 'agents')
  assert.deepEqual(journeyAt(8.99).completed, [])
  assert.deepEqual(journeyAt(9).completed, ['reply', 'profile'])
  assert.deepEqual(journeyAt(11.99).completed, ['reply', 'profile'])
  assert.deepEqual(journeyAt(12).completed, ['reply', 'profile', 'lead'])
  assert.equal(journeyAt(journeyDuration).chapter, 'notified')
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
      assert.equal(title, translate('一条消息，') + translate('怎样到店员手里？'), locale)
      const inquiry = demoInquiries[1]
      assert.ok(section.includes(translate(inquiry.message)), locale)
      assert.ok(!section.includes(translate(inquiry.reply)), locale)
      assert.ok(!section.includes(translate(inquiry.lead)), locale)
      assert.deepEqual([...section.matchAll(/data-channel="([^"]+)"/g)].map(result => result[1]), publicChannels, locale)
      assert.equal(section.match(/data-notify=/g)?.length, notificationRoutes.length)
      assert.equal(section.match(/data-chapter=/g)?.length, 5)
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
