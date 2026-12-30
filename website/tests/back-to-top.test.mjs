import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

const component = readFileSync(new URL('../src/components/BackToTop.vue', import.meta.url), 'utf8')
const widget = readFileSync(new URL('../../embed-sdk/src/floating-button.js', import.meta.url), 'utf8')
const style = component.match(/<style scoped>([\s\S]*?)<\/style>/)[1]

function declarations(block) {
  return Object.fromEntries(
    [...block.matchAll(/([a-z-]+)\s*:\s*([^;]+);/g)].map(([, property, value]) => [property, value.trim()])
  )
}

function backToTopBox(block) {
  const values = declarations(block)
  return {
    right: Number.parseFloat(values.right),
    bottom: Number.parseFloat(values.bottom),
    width: Number.parseFloat(values.width),
    height: Number.parseFloat(values.height)
  }
}

function overlaps(first, second) {
  const horizontal = first.right < second.right + second.width && second.right < first.right + first.width
  const vertical = first.bottom < second.bottom + second.height && second.bottom < first.bottom + first.height
  return horizontal && vertical
}

const baseBlock = style.match(/(?:^|\n)\.back-to-top\s*\{([^}]*)\}/)[1]
const mobileBlock = style.match(/@media\s*\(max-width:\s*480px\)\s*\{[\s\S]*?\.back-to-top\s*\{([^}]*)\}/)[1]
const widgetOffsetX = Number(widget.match(/this\.offsetX = options\.offsetX \|\| (\d+)/)[1])
const widgetOffsetY = Number(widget.match(/this\.offsetY = options\.offsetY \|\| (\d+)/)[1])
const widgetSize = Number(widget.match(/'width: (\d+)px'/)[1])
const widgetBox = { right: widgetOffsetX, bottom: widgetOffsetY, width: widgetSize, height: widgetSize }

test('back-to-top button does not overlap the floating customer service button', () => {
  assert.equal(overlaps(backToTopBox(baseBlock), widgetBox), false)
  assert.equal(overlaps(backToTopBox(mobileBlock), widgetBox), false)
})

test('back-to-top svg does not intercept pointer clicks on the button', () => {
  const svgBlock = style.match(/\.back-to-top svg\s*\{([^}]*)\}/)[1]
  assert.equal(declarations(svgBlock)['pointer-events'], 'none')
})
