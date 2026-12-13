import { describe, expect, it } from 'vitest'
import { readFileSync, readdirSync } from 'node:fs'
import { resolve } from 'node:path'
import resources from '@/i18n/resources.json'
import { assembleResources } from '@/i18n/assembleResources'
import { messages } from '@/i18n/catalog'
import i18n from '@/i18n'

const directory = resolve(process.cwd(), 'src/i18n/locales')
const raw = assembleResources(resources, file => JSON.parse(readFileSync(resolve(directory, file), 'utf8')))

const values = (object, prefix = '') => Object.entries(object).flatMap(([key, value]) => {
  const path = prefix ? `${prefix}.${key}` : key
  return value && typeof value === 'object' ? values(value, path) : [[path, value]]
})

describe('i18n 资源清单', () => {
  it('所有资源均登记且原始 JSON 与运行时预编译消息提供相同的键', () => {
    const registered = resources.locales.map(locale => `${locale}.json`)
    for (const bundle of resources.bundles) {
      for (const locale of bundle.locales) registered.push(`${bundle.namespace}.${locale}.json`)
    }
    expect(registered.sort()).toEqual(readdirSync(directory).filter(file => file.endsWith('.json')).sort())
    const keys = object => Object.entries(object).flatMap(([key, value]) => value && typeof value === 'object'
      ? keys(value).map(child => `${key}.${child}`) : [key]).sort()
    for (const locale of resources.locales) expect(keys(messages[locale])).toEqual(keys(raw[locale]))
  })

  it('分包以业务命名空间接入，尚未翻译的语种使用中文兜底', () => {
    for (const locale of resources.locales) {
      const source = locale === 'en' ? raw.en : raw.zh
      expect(i18n.global.t('workflowNavigation.dedupe', {}, { locale })).toBe(source.workflowNavigation.dedupe)
      expect(i18n.global.t('navigationContent.geoDetails.leadsCaptured', {}, { locale }))
        .toBe(source.navigationContent.geoDetails.leadsCaptured)
    }
  })

  it.each(resources.locales)('%s 下分别显示部署与群发结果，保留计数和模板示例', locale => {
    const text = (key, params = {}) => i18n.global.t(key, params, { locale })
    const english = locale === 'en'
    expect(text('geoSitePublish.accepted')).toBe(english ? 'Deployment request accepted' : '部署请求已受理')
    expect(text('geoSitePublish.exported', { count: 37 })).toBe(english ? 'Articles exported: 37' : '已导出 37 篇')
    expect(text('geoFunnel.exported')).toBe(english ? 'Articles with an export record' : '有导出记录')
    expect(text('whatsappDelivery.accepted')).toContain(english ? 'Queued for sending' : '已加入发送队列')
    expect(text('whatsappDelivery.invalidTemplate')).toContain('{{.name}}')
    expect(text('whatsappDelivery.uncertain')).toContain(english ? 'Check sending history' : '请先查看发送记录')
    expect(text('whatsappDelivery.sendingUnavailable')).toContain(english ? 'unavailable' : '暂不支持')
    expect(text('whatsappJobHistory.creationUnavailable')).toContain(english ? 'paused' : '已暂停')
    expect(text('geoPusher.quotaHint')).toContain(english ? 'unlimited' : '无限额')
    expect(text('obsStorage.cloudScope')).toContain(english ? 'does not connect' : '不会连接')
  })

  // F-S119-02：CAT 工具回写的 PO/XLIFF 内联标记（<g id="Bold">、<x id="1"/>）
  // 会被 Element Plus 当普通文本渲染，用户直接看到标签本身。
  it('语言包值不含 PO/XLIFF 内联标记', () => {
    const offenders = []
    for (const file of readdirSync(directory).filter(file => file.endsWith('.json'))) {
      const data = JSON.parse(readFileSync(resolve(directory, file), 'utf8'))
      for (const [key, value] of values(data)) {
        if (typeof value === 'string' && /<\s*(g|x|b|i|string)\b[^>]*>/.test(value)) {
          offenders.push(`${file} :: ${key} = ${value}`)
        }
      }
    }
    expect(offenders).toEqual([])
  })
})
