import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { createSSRApp } from 'vue'
import { renderToString } from 'vue/server-renderer'
import { createServer } from 'vite'
import { demoInquiries } from '../src/config/inboxDemo.js'
import { channels, notificationRoutes, journeyAt, journeyDuration } from '../src/config/messageJourney.js'

const backend = path => readFileSync(new URL(`../../user-server/internal/${path}`, import.meta.url), 'utf8')

test('the channel picker covers inbound capabilities and distinguishes experimental bridges from outreach', () => {
  const incoming = [...backend('capregistry/channels.go').matchAll(/Platform: "(\w+)", Cap: Cap(?:DMReceive|Webhook)\b/g)].map(match => match[1])
  assert.deepEqual(channels.map(channel => channel.id).sort(), [...incoming, 'dingtalk', 'web_embed'].sort())
  const gateway = backend('channelgw/registry.go')
  const experimental = [...gateway.matchAll(/Name: model\.(Channel\w+),[^\n]+Experimental: true/g)].map(match => match[1])
  const codes = backend('model/message_event.go')
  const experimentalCodes = experimental.map(name => codes.match(new RegExp(`\\b${name}\\s+=\\s+"(\\w+)"`))[1])
  assert.deepEqual(channels.filter(channel => channel.experimental).map(channel => channel.id).sort(), experimentalCodes.sort())
  const alerts = [...backend('model/lead_notify.go').matchAll(/LeadNotifyChannel\w+\s+=\s+"(\w+)"/g)].map(match => match[1])
  assert.deepEqual(notificationRoutes.map(route => route.id).sort(), alerts.sort())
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
      for (const channel of channels) {
        assert.ok(section.includes(`data-channel="${channel.id}"`), channel.id)
      }
      assert.equal(section.match(/data-notify=/g)?.length, notificationRoutes.length)
      assert.equal(section.match(/data-chapter=/g)?.length, 5)
      assert.match(section, /tmall\.webp/)
      assert.doesNotMatch(section, /src="(?:https?:|\/\/|undefined)|<img(?![^>]*src=)/)
      if (locale === 'en' || locale === 'ar') assert.doesNotMatch(section, /[\u4e00-\u9fff]/)
    }
  } finally {
    await server.close()
  }
})
