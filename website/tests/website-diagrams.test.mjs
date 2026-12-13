import test from 'node:test'
import assert from 'node:assert/strict'
import { existsSync, readFileSync, readdirSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { createServer } from 'vite'
import { createSSRApp } from 'vue'
import { renderToString } from 'vue/server-renderer'

const websiteRoot = fileURLToPath(new URL('../', import.meta.url))

test('diagram colors use defined website design tokens', () => {
  const stylesheet = readFileSync(new URL('../src/style.css', import.meta.url), 'utf8')
  const tokens = new Set([...stylesheet.matchAll(/(--[a-z-]+)\s*:/g)].map((match) => match[1]))
  for (const component of ['ArchitectureMap', 'MessageBusDiagram']) {
    const source = readFileSync(new URL(`../src/components/${component}.vue`, import.meta.url), 'utf8')
    for (const match of source.matchAll(/var\((--[a-z-]+)\)/g)) assert.ok(tokens.has(match[1]), `${component}: ${match[1]}`)
  }
})

test('all diagram labels have actual translations in every supported language', async () => {
  const dictionaries = { en: {}, ja: {}, ar: {} }
  const directory = new URL('../src/i18n/modules/', import.meta.url)
  for (const filename of readdirSync(directory).filter((name) => name.endsWith('.js'))) {
    const { default: translations } = await import(new URL(filename, directory))
    for (const locale of Object.keys(dictionaries)) Object.assign(dictionaries[locale], translations[locale])
  }
  for (const component of ['ArchitectureMap', 'MessageBusDiagram']) {
    const source = readFileSync(new URL(`../src/components/${component}.vue`, import.meta.url), 'utf8')
    const labels = [...source.matchAll(/'([^'\n]*[\u3400-\u9fff][^'\n]*)'/g)].map((match) => match[1])
    for (const label of labels) for (const locale of Object.keys(dictionaries)) {
      assert.ok(dictionaries[locale][label], `${locale}: ${label}`)
      assert.notEqual(dictionaries[locale][label], label, `${locale}: ${label}`)
    }
  }
})

test('architecture renders connected client, backend and storage levels', async () => {
  const server = await createServer({ root: websiteRoot, server: { middlewareMode: true, ws: false }, appType: 'custom' })
  try {
    const { default: component } = await server.ssrLoadModule('/src/components/ArchitectureDiagram.vue')
    const application = createSSRApp(component)
    application.config.globalProperties.$t = (text) => text
    const html = await renderToString(application)
    assert.match(html, /<figure/)
    for (const name of ['Router', 'Controller', 'Service', 'Repository', 'Model', 'PostgreSQL']) assert.ok(html.includes(name), name)
    assert.match(html, /<svg/)
    assert.match(html, /aria-hidden="true"/)
  } finally {
    await server.close()
  }
})

test('message flow renders both directions and an explicit unavailable permit boundary', async () => {
  assert.ok(existsSync(new URL('../src/components/MessageBusDiagram.vue', import.meta.url)), 'message flow diagram must exist')
  const server = await createServer({ root: websiteRoot, server: { middlewareMode: true, ws: false }, appType: 'custom' })
  try {
    const { default: component } = await server.ssrLoadModule('/src/components/MessageBusDiagram.vue')
    const application = createSSRApp(component)
    application.config.globalProperties.$t = (text) => text
    const html = await renderToString(application)
    for (const text of ['message_hub', 'inbox_conversations', '/api/bridge/outbox', '/api/bridge/outbox/ack', '尚未注册 HTTP 路由']) assert.ok(html.includes(text), text)
    assert.match(html, /<figure/)
    assert.match(html, /<svg/)
    assert.doesNotMatch(html, /<pre/)
  } finally {
    await server.close()
  }
})
