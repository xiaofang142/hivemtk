import test from 'node:test'
import assert from 'node:assert/strict'
import { mkdtempSync, mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { spawnSync } from 'node:child_process'
import { runInNewContext } from 'node:vm'
import { createHash } from 'node:crypto'

const websiteRoot = fileURLToPath(new URL('../', import.meta.url))
const postbuild = readFileSync(join(websiteRoot, 'scripts/postbuild.mjs'), 'utf8')
const widgetOrigin = 'https://work.xapptool.cn'
const widgetSource = `window.MarketingChatWidgetConfig = { identifyCode: 'cid_websitefixture' }; document.head.appendChild(Object.assign(document.createElement('script'), { src: '${widgetOrigin}/embed/marketing-chat-widget.iife.js' }));`
const shell = `<html><head><meta http-equiv="Content-Security-Policy" content="default-src 'self'; script-src 'self' ${widgetOrigin}; frame-src ${widgetOrigin}"></head><body><script src="/widget-init.js" defer></script></body></html>`

function runPostbuild({ html = shell, widget = widgetSource } = {}) {
  const fixtureRoot = mkdtempSync(join(tmpdir(), 'website-widget-gate-'))
  try {
    mkdirSync(join(fixtureRoot, 'scripts'), { recursive: true })
    mkdirSync(join(fixtureRoot, 'src/router'), { recursive: true })
    mkdirSync(join(fixtureRoot, 'dist'), { recursive: true })
    writeFileSync(join(fixtureRoot, 'scripts/postbuild.mjs'), postbuild)
    writeFileSync(join(fixtureRoot, 'src/router/index.js'), "[{path:'/docs'},{path:'/features'},{path:'/modules'},{path:'/pricing'},{path:'/faq'}]")
    writeFileSync(join(fixtureRoot, 'dist/index.html'), html)
    if (widget !== null) writeFileSync(join(fixtureRoot, 'dist/widget-init.js'), widget)
    const result = spawnSync(process.execPath, ['scripts/postbuild.mjs'], { cwd: fixtureRoot, encoding: 'utf8' })
    return {
      status: result.status,
      output: result.stdout + result.stderr,
      indexShell: result.status === 0 ? readFileSync(join(fixtureRoot, 'dist/index.html'), 'utf8') : null,
      notFoundShell: result.status === 0 ? readFileSync(join(fixtureRoot, 'dist/404.html'), 'utf8') : null,
      docsShell: result.status === 0 ? readFileSync(join(fixtureRoot, 'dist/docs/index.html'), 'utf8') : null
    }
  } finally {
    rmSync(fixtureRoot, { recursive: true, force: true })
  }
}

test('website source loads the customer widget with its channel identify code', () => {
  const html = readFileSync(join(websiteRoot, 'index.html'), 'utf8')
  const widget = readFileSync(join(websiteRoot, 'public/widget-init.js'), 'utf8')
  assert.match(html, /<script\b[^>]*\bsrc=["']\/widget-init\.js["'][^>]*>/)
  assert.match(widget, /identifyCode:\s*['"]cid_[A-Za-z0-9_-]+['"]/)
  assert.doesNotMatch(widget, /\bappKey\s*:/)
})

test('widget lifecycle events synchronize the floating button expansion state', () => {
  const attributes = new Map()
  const document = {
    createElement: () => ({}),
    head: { appendChild() {} },
    querySelector(selector) {
      assert.equal(selector, '.mcw-floating-btn')
      return { setAttribute: (name, value) => attributes.set(name, value) }
    }
  }
  const window = {}
  runInNewContext(readFileSync(join(websiteRoot, 'public/widget-init.js'), 'utf8'), { window, document })
  const events = window.MarketingChatWidgetConfig.events
  assert.equal(typeof events?.onOpen, 'function')
  assert.equal(typeof events?.onClose, 'function')
  events.onOpen()
  assert.equal(attributes.get('aria-expanded'), 'true')
  events.onClose()
  assert.equal(attributes.get('aria-expanded'), 'false')
})

test('postbuild preserves a working widget in deep route shells', () => {
  const result = runPostbuild()
  assert.equal(result.status, 0, result.output)
  const digest = createHash('sha256').update(widgetSource).digest('hex').slice(0, 12)
  assert.equal(result.docsShell, shell.replace('/widget-init.js', `/widget-init.js?v=${digest}`))
  assert.equal(result.indexShell, result.docsShell)
  assert.equal(result.notFoundShell, result.docsShell)
})

test('postbuild changes the widget URL when its contents change', () => {
  const original = runPostbuild()
  const changed = runPostbuild({ widget: widgetSource.replace('cid_websitefixture', 'cid_updatedfixture') })
  assert.equal(original.status, 0, original.output)
  assert.equal(changed.status, 0, changed.output)
  assert.notEqual(original.indexShell, changed.indexShell)
  assert.equal(runPostbuild({ html: original.indexShell }).indexShell, original.indexShell)
})

test('postbuild rejects a widget file that the page never loads', () => {
  const result = runPostbuild({ html: shell.replace('<script src="/widget-init.js" defer></script>', '') })
  assert.notEqual(result.status, 0, result.output)
  assert.match(result.output, /widget-init\.js/)
})

test('postbuild rejects a missing widget file', () => {
  assert.notEqual(runPostbuild({ widget: null }).status, 0)
})

test('postbuild rejects legacy appKey configuration without an identify code', () => {
  const result = runPostbuild({ widget: widgetSource.replace("identifyCode: 'cid_websitefixture'", "appKey: 'ak_obsolete'") })
  assert.notEqual(result.status, 0, result.output)
  assert.match(result.output, /identifyCode/)
})

test('postbuild rejects CSP that blocks the widget SDK', () => {
  const result = runPostbuild({ html: shell.replace(`script-src 'self' ${widgetOrigin}`, "script-src 'self'") })
  assert.notEqual(result.status, 0, result.output)
  assert.match(result.output, /script-src/)
})

test('postbuild rejects CSP that blocks the customer iframe', () => {
  const result = runPostbuild({ html: shell.replace(`frame-src ${widgetOrigin}`, "frame-src 'none'") })
  assert.notEqual(result.status, 0, result.output)
  assert.match(result.output, /frame-src/)
})
