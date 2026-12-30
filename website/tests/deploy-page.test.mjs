import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { createServer } from 'vite'
import { createSSRApp } from 'vue'
import { renderToString } from 'vue/server-renderer'

const websiteRoot = new URL('../', import.meta.url).pathname
const component = readFileSync(new URL('../src/views/DeployPage.vue', import.meta.url), 'utf8')

test('deploy page renders a selected command tab that labels the visible snippet', async () => {
  const server = await createServer({ root: websiteRoot, server: { middlewareMode: true, ws: false }, appType: 'custom' })
  try {
    const { default: view } = await server.ssrLoadModule('/src/views/DeployPage.vue')
    const { default: i18n } = await server.ssrLoadModule('/src/i18n/index.js')
    const application = createSSRApp(view)
    application.use(i18n)
    application.component('router-link', { props: ['to'], template: '<a :href="to"><slot /></a>' })
    const html = await renderToString(application)
    assert.match(html, /id="tab-docker"[^>]*class="active"[^>]*aria-selected="true"/)
    assert.match(html, /id="tab-source"[^>]*aria-selected="false"/)
    assert.match(html, /id="panel-snippet"[^>]*aria-labelledby="tab-docker"/)
    assert.match(html, /<pre id="panel-snippet"[^>]*>[\s\S]*?make install/)
  } finally {
    await server.close()
  }
})

test('deploy snippet panel label follows the active source tab', () => {
  assert.match(component, /:aria-labelledby="activeTab === 'docker' \? 'tab-docker' : 'tab-source'"/)
  assert.doesNotMatch(component, /aria-labelledby="tab-docker"/)
})

test('documentation card keeps a valid command tab selected', () => {
  assert.doesNotMatch(component, /@click="activeTab = m\.key"/)
  assert.match(component, /@click="selectMethod\(m\.key\)"/)
  assert.match(component, /function selectMethod\(key\)\s*\{\s*if \(key === 'docker' \|\| key === 'source'\) activeTab\.value = key\s*\}/)
})
