import mjml2html from 'mjml-browser'
import { EditPen, Link, Minus, Picture, PriceTag, Share } from '@element-plus/icons-vue'

export const blockTypes = [
  { type: 'text', icon: EditPen, fields: [{ key: 'content', type: 'textarea' }] },
  { type: 'image', icon: Picture, fields: [{ key: 'src' }, { key: 'alt' }] },
  { type: 'button', icon: Link, fields: [{ key: 'text' }, { key: 'url' }, { key: 'color', initial: '#4F46E5' }] },
  { type: 'divider', icon: Minus, fields: [
    { key: 'lineColor', initial: '#CBD5E1' }, { key: 'thickness', type: 'number', initial: '1', min: 1, max: 10 }
  ] },
  { type: 'social', icon: Share, fields: [{ key: 'wechat' }, { key: 'weibo' }] },
  { type: 'coupon', icon: PriceTag, fields: [
    { key: 'code', initial: 'SAVE10' }, { key: 'amount', type: 'number', initial: '10', min: 0, step: '0.01' }, { key: 'expires', initial: '30d' }
  ] }
]

export function createBlock(type, id, t) {
  const definition = blockTypes.find(item => item.type === type)
  if (!definition) return null
  const values = Object.fromEntries(definition.fields.map(field => [field.key, field.initial ?? '']))
  if (type === 'button') values.text = t('emailEditor.defaultButton')
  return { id, type, fields: definition.fields, values }
}

function escapeMarkup(value) {
  return String(value).replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;')
    .replaceAll('"', '&quot;').replaceAll("'", '&#39;')
}

function validLink(value, image = false) {
  if (!value || /[\s<>"'\\]/.test(value)) return false
  if (/^\/(?!\/)/.test(value)) return true
  if (!image && /^(?:mailto:|tel:|#).+/i.test(value)) return true
  if (!/^https?:\/\//i.test(value)) return false
  try {
    return Boolean(new URL(value).hostname)
  } catch {
    return false
  }
}

const validColor = value => /^#[\da-f]{6}$/i.test(value)

function blockMarkup({ type, values }, index, t) {
  const invalid = reason => {
    throw new Error(t('emailEditor.invalidBlock', { index: index + 1, reason }))
  }
  switch (type) {
    case 'text': {
      if (!values.content.trim()) invalid(t('emailEditor.missingText'))
      return `<mj-text>${escapeMarkup(values.content).replace(/\r\n?|\n/g, '<br />')}</mj-text>`
    }
    case 'image': {
      const src = values.src.trim()
      if (!validLink(src, true)) invalid(t('emailEditor.invalidImage'))
      return `<mj-image src="${escapeMarkup(src)}" alt="${escapeMarkup(values.alt)}" />`
    }
    case 'button': {
      const url = values.url.trim()
      if (!values.text.trim()) invalid(t('emailEditor.missingButton'))
      if (!validLink(url)) invalid(t('emailEditor.invalidUrl'))
      if (!validColor(values.color)) invalid(t('emailEditor.invalidColor'))
      return `<mj-button href="${escapeMarkup(url)}" background-color="${values.color}">${escapeMarkup(values.text)}</mj-button>`
    }
    case 'divider': {
      if (!validColor(values.lineColor)) invalid(t('emailEditor.invalidColor'))
      const thickness = Number(values.thickness)
      if (!Number.isInteger(thickness) || thickness < 1 || thickness > 10) invalid(t('emailEditor.invalidThickness'))
      return `<mj-divider border-color="${values.lineColor}" border-width="${thickness}px" />`
    }
    case 'social': {
      const links = ['wechat', 'weibo'].filter(network => values[network].trim()).map(network => {
        const url = values[network].trim()
        if (!validLink(url)) invalid(t('emailEditor.invalidUrl'))
        const label = network === 'wechat' ? t('emailEditor.wechat') : t('emailEditor.weibo')
        return `<a href="${escapeMarkup(url)}">${escapeMarkup(label)}</a>`
      })
      if (!links.length) invalid(t('emailEditor.missingSocial'))
      return `<mj-text align="center">${links.join(' · ')}</mj-text>`
    }
    case 'coupon': {
      const { code, amount, expires } = values
      if (!code.trim() || !expires.trim() || !/^\d+(?:\.\d{1,2})?$/.test(amount) || Number(amount) <= 0) invalid(t('emailEditor.invalidCoupon'))
      return `<mj-text>${escapeMarkup(t('emailEditor.couponText', { code, amount, expires }))}</mj-text>`
    }
    default:
      invalid(t('emailEditor.compileFailed'))
  }
}

export function compileEmail(blocks, t) {
  if (!blocks.length) throw new Error(t('emailEditor.empty'))
  const body = blocks.map((block, index) => blockMarkup(block, index, t)).join('\n')
  const document = `<mjml><mj-body><mj-section><mj-column>${body}</mj-column></mj-section></mj-body></mjml>`
  let result
  try {
    result = mjml2html(document, { validationLevel: 'strict' })
  } catch {
    throw new Error(t('emailEditor.compileFailed'))
  }
  const html = typeof result?.html === 'string' ? result.html.trim() : ''
  if (result?.errors?.length || !html.startsWith('<!doctype html') || !html.endsWith('</html>')) {
    throw new Error(t('emailEditor.compileFailed'))
  }
  return html
}
