import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { readFileSync, readdirSync, existsSync } from 'node:fs'
import { fileURLToPath, pathToFileURL } from 'node:url'
import path from 'node:path'
import test from 'node:test'
import { moduleCatalog } from '../src/config/moduleCatalog.js'
import { technicalReference, referenceTopics, sourceRevision } from '../src/config/technicalReference.js'

const repositoryRoot = fileURLToPath(new URL('../../', import.meta.url))
const source = (filename) => readFileSync(path.join(repositoryRoot, filename), 'utf8')
const hasChinese = (text) => /[\u3400-\u9fff]/u.test(text)
const translatedKeys = new Set()
function collectKeys(value) {
  if (typeof value === 'string' && hasChinese(value)) translatedKeys.add(value)
  else if (Array.isArray(value)) value.forEach(collectKeys)
  else if (value && typeof value === 'object') Object.values(value).forEach(collectKeys)
}
collectKeys(technicalReference)
collectKeys(referenceTopics)
collectKeys(moduleCatalog)

test('module names, categories and dependency keys match the Go registry', () => {
  const registry = source('user-server/internal/model/module_bindings.go')
  const constants = Object.fromEntries([...registry.matchAll(/\b(Module\w+)\s*=\s*"([^"]+)"/g)].map((match) => [match[1], match[2]]))
  const catalog = registry.split('var ModuleCatalogMeta = []ModuleMeta{')[1].split('\n}\n')[0]
  const entries = [...catalog.matchAll(/\{Key:\s*(Module\w+),\s*Name:\s*"([^"]+)",\s*Category:\s*(Module\w+)([\s\S]*?)(?=\n\s*\{Key:|$)/g)]
  assert.equal(entries.length, 24)
  const expected = entries.map(([, key, name, category, rest]) => ({
    key: constants[key], name, category: constants[category],
    depends: [...(rest.match(/DependsOn:\s*\[\]string\{([^}]+)\}/)?.[1] ?? '').matchAll(/Module\w+/g)].map(([constant]) => constants[constant]),
  }))
  assert.deepEqual(moduleCatalog.map(({ key, name, category, depends }) => ({ key, name, category, depends })), expected)
  for (const module of moduleCatalog) for (const dependency of module.depends) assert.ok(moduleCatalog.some(({ key }) => key === dependency))
})

test('public endpoint examples match routes at the pinned source revision', () => {
  const router = execFileSync('git', ['show', `${sourceRevision}:user-server/internal/router/router.go`], {
    cwd: repositoryRoot,
    encoding: 'utf8',
  })
  const docs = source('website/src/views/DocsPage.vue')
  for (const [method, route] of [
    ['POST', '/bridge/gateway'],
    ['GET', '/bridge/gateway'],
    ['GET', '/bridge/outbox'],
    ['POST', '/bridge/outbox/ack'],
  ]) {
    assert.ok(router.includes(`bridgeWS.${method}("${route}"`), `${method} /api${route} must be registered at ${sourceRevision}`)
  }
  assert.ok(router.includes('bridgeWS := r.Group("/api")'))
  assert.ok(!/\.(?:POST|GET)\("[^"\n]*outbox\/commit"/.test(router))
  assert.ok(!router.includes('NewBridgeOutboundController('))
  assert.ok(!/Group\("\/channelbus"\)/.test(router))
  assert.ok(docs.includes('API 接入约束'))
  assert.ok(docs.includes('尚未注册 HTTP 路由'))
  assert.ok(docs.includes('POST /api/bridge/gateway'))
  assert.ok(!docs.includes('POST /api/channelbus/gateway'))
})

test('documented protocol versions and incoming field locations match Go DTOs', () => {
  const protocol = source('user-server/internal/pkg/channelbus/protocol.go')
  const outbound = source('user-server/internal/dto/bridge_outbound.go')
  const ingest = source('user-server/internal/channelgw/protocol.go').split('type IngestMessage struct {')[1].split('\n}')[0]
  const jsonFields = [...ingest.matchAll(/json:"([^",]+)/g)].map(([, field]) => field)
  assert.match(protocol, /SchemaVersion\s*=\s*"hivemtk\.channel\.v1"/)
  assert.match(outbound, /BridgeOutboundProtocol\s*=\s*4/)
  for (const field of ['event_id', 'conversation_id', 'sender_id', 'timestamp', 'history', 'extra', 'content_hash']) assert.ok(jsonFields.includes(field), field)
  for (const field of ['conversation_key', 'client_seq', 'occurred_at']) assert.ok(!jsonFields.includes(field), field)
  for (const status of ['accepted', 'duplicate', 'retry', 'rejected']) assert.ok(protocol.includes(`"${status}"`))
})

test('all six sections and their pinned source references exist', () => {
  const docs = source('website/src/views/DocsPage.vue')
  assert.equal(referenceTopics.length, 6)
  assert.match(sourceRevision, /^[a-f0-9]{40}$/)
  for (const { id } of referenceTopics) assert.ok(docs.includes(`id="${id}"`), id)
  for (const blocks of Object.values(technicalReference)) {
    assert.ok(blocks.length)
    for (const block of blocks) {
      assert.ok(block.sources.length, block.title)
      for (const filename of block.sources) assert.ok(existsSync(path.join(repositoryRoot, filename)), filename)
      if (block.code) assert.doesNotThrow(() => JSON.parse(block.code))
      for (const row of block.rows ?? []) assert.equal(row.length, block.columns.length, block.title)
    }
  }
})

test('API JSON examples parse and reuse the exact outbound claim', () => {
  const docs = source('website/src/views/DocsPage.vue')
  const examples = [...docs.matchAll(/<pre><code>([\s\S]*?)<\/code><\/pre>/g)]
    .map(([, text]) => text.match(/(?:^|\n)(\{\s*\n[\s\S]*)/)?.[1]).filter(Boolean).map((text) => JSON.parse(text))
  const outbox = examples.find((value) => value.messages?.[0]?.claimed_at).messages[0]
  const commit = examples.find((value) => value.v === 4 && value.msg_id)
  const ack = examples.find((value) => value.v === 4 && value.items)
  for (const field of ['tenant_id', 'platform', 'account_id', 'msg_id', 'conversation_id', 'claimed_at', 'push_attempts']) {
    assert.deepEqual(commit[field], outbox[field], field)
    assert.deepEqual(ack.items[0][field], outbox[field], field)
  }
  assert.equal(ack.items[0].status, 'delivered')
  assert.equal(examples.find((value) => value.affected_count === 1).items[0].status, 'acked')
})

test('technical content and module labels have actual translations in all four locales', async () => {
  const directory = path.join(repositoryRoot, 'website/src/i18n/modules')
  const messages = Object.fromEntries(['zh', 'en', 'ja', 'ar'].map((locale) => [locale, {}]))
  for (const [, key] of source('website/src/views/DocsPage.vue').matchAll(/\$t\('([^']+)'\)/g)) if (hasChinese(key)) translatedKeys.add(key)
  for (const filename of readdirSync(directory).filter((filename) => filename.endsWith('.js')).sort()) {
    const dictionaries = (await import(pathToFileURL(path.join(directory, filename)).href)).default
    for (const locale of Object.keys(messages)) Object.assign(messages[locale], dictionaries[locale])
  }
  for (const locale of Object.keys(messages)) for (const key of translatedKeys) {
    assert.ok(messages[locale][key]?.trim(), `${locale}: ${key}`)
    if (locale === 'en' || locale === 'ar') assert.notEqual(messages[locale][key], key, `${locale}: copied Chinese for ${key}`)
  }
})
