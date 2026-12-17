import { describe, it, expect, vi } from 'vitest'
import fs from 'node:fs'
import path from 'node:path'
import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import ElementPlus from 'element-plus'
import { createPageTours } from '@/config/onboarding/pageTours'
import { createI18n } from 'vue-i18n'
import { messages } from '@/i18n/catalog'
import { usePermissionStore } from '@/stores/permission'
import agentRoutes from '@/router/modules/aiAgent'
import leadRoutes from '@/router/modules/leads'
import customerRoutes from '@/router/modules/customer360'
import channelRoutes from '@/router/modules/channels'
import { settle } from './settle-helper'

vi.mock('@/utils/request', () => ({
  http: { get: async () => ({ list: [], channels: [], accounts: [] }) }
}))

const REPO = path.resolve(__dirname, '../../..')
const LOCALES_DIR = path.join(REPO, 'user-web/src/i18n/locales')
const LANGS = ['zh', 'en', 'ja', 'ar', 'es', 'fr', 'de', 'ru', 'pt']
const DOTTED_KEY = /^[A-Za-z0-9_]+(\.[A-Za-z0-9_]+)+$/

const locales = Object.fromEntries(
  LANGS.map((lang) => [lang, JSON.parse(fs.readFileSync(path.join(LOCALES_DIR, `${lang}.json`), 'utf8'))])
)

function keyPath(key) {
  return key.split('.')
}

function pick(obj, key) {
  return keyPath(key).reduce((acc, part) => (acc == null ? undefined : acc[part]), obj)
}

function conditionalClasses(relPath) {
  const file = path.join(REPO, 'user-web/src', relPath)
  if (!fs.existsSync(file)) return new Set()
  const src = fs.readFileSync(file, 'utf8')
  const all = new Map()
  const re = /<([a-zA-Z][\w-]*)\b([^>]*?)\/?>/g
  let m
  const occurrences = []
  while ((m = re.exec(src)) !== null) {
    const attrs = m[2] || ''
    const cm = attrs.match(/class="([^"]*)"/)
    if (!cm) continue
    const classes = cm[1].split(/\s+/).filter(Boolean)
    classes.forEach((c) => all.set(c, (all.get(c) || 0) + 1))
    occurrences.push({ attrs, classes })
  }
  const out = new Set()
  occurrences.forEach(({ attrs, classes }) => {
    if (!/\bv-if\b/.test(attrs)) return
    classes.forEach((c) => {
      if ((all.get(c) || 0) <= 1) out.add(c)
    })
  })
  return out
}

describe('智能体配置与渠道绑定导览', () => {
  it.each(['/aiAgent/list', '/leads/mining-agents', '/customer360/profile-agents', '/channels/accounts'])(
    '%s 空列表且未打开表单时，导览都能定位到页面内容', async (route) => {
      const router = createRouter({
        history: createMemoryHistory(),
        routes: [...agentRoutes, ...leadRoutes, ...customerRoutes, ...channelRoutes]
      })
      const pinia = createPinia()
      const permission = usePermissionStore(pinia)
      permission.menusLoaded = true
      permission.menus = [{ path: route }]
      await router.push(route)
      const page = router.currentRoute.value.matched.at(-1).components.default
      const i18n = createI18n({ legacy: false, locale: 'zh', messages })
      const tour = createPageTours(i18n.global.t)[route]
      expect(tour, route).toBeDefined()
      expect(tour.steps).toHaveLength(route === '/channels/accounts' ? 5 : 4)
      const wrapper = mount(page, { global: { plugins: [pinia, router, ElementPlus, i18n] } })
      try {
        await settle(wrapper)
        for (const step of tour.steps) {
          expect(wrapper.find(step.element).exists(), `${route} 缺少 ${step.element}`).toBe(true)
        }
      } finally {
        wrapper.unmount()
      }
    }
  )

  describe.each(['zh', 'en'])('%s 引导文案', (locale) => {
    const { t } = createI18n({ legacy: false, locale, messages }).global
    const tours = createPageTours(t)

    it.each([
      ['/aiAgent/list', /人设|persona/i, /自动回复|auto-repl/i, 'menu.unifiedInbox'],
      ['/leads/mining-agents', /关键词|keyword/i, /线索发现|lead discovery/i, 'menu.leadEvidence'],
      ['/customer360/profile-agents', /画像池|tag pool/i, /客户画像|profiling/i, 'menu.customer360']
    ])('%s 依次说明配置、账号绑定、触发条件和结果入口', (route, settings, feature, resultKey) => {
      const tour = tours[route]
      expect(tour, route).toBeDefined()
      const [configure, bind, trigger, review] = tour.steps.map(step => step.description)
      expect(configure).toMatch(settings)
      expect(configure).toMatch(/模型|model/i)
      expect(bind).toMatch(/绑定|assign|bind/i)
      expect(bind).toContain(t('channels.title'))
      expect(bind).toContain(t('channels.accounts'))
      expect(bind).toMatch(feature)
      expect(trigger).toMatch(/群聊|group/i)
      expect(trigger).toMatch(/单聊|direct/i)
      expect(trigger).toMatch(/新消息|new messages?/i)
      if (route === '/customer360/profile-agents') {
        expect(trigger).not.toMatch(/阈值|条数|累计|threshold|message count/i)
        expect(review).toMatch(/标签|tags/i)
      } else {
        expect(trigger).toMatch(/条数|message count/i)
      }
      expect(review).toContain(t(resultKey))
    })

    it('渠道账号按绑定顺序列出三个配置入口，用同一段测试单聊核对结果', () => {
      const guide = tours['/channels/accounts'].steps.map(step => step.description).join(' ')
      const entries = ['menu.aiAgentList', 'menu.leadMiningAgents', 'menu.customerProfileAgents']
      const positions = entries.map(key => guide.indexOf(t(key)))
      expect(positions[0]).toBeGreaterThanOrEqual(0)
      expect(positions[1]).toBeGreaterThan(positions[0])
      expect(positions[2]).toBeGreaterThan(positions[1])
      expect(guide).toMatch(/绑定|bind|assign/i)
      expect(guide).toMatch(/客户画像有新消息|new messages trigger profiling/i)
      expect(guide).toMatch(/测试单聊|test direct chat/i)
      for (const key of ['menu.unifiedInbox', 'menu.leadEvidence', 'menu.customer360']) {
        expect(guide).toContain(t(key))
      }
    })

    it('新建回复智能体时先创建再测试', () => {
      const guide = tours['/aiAgent/create'].steps.map(step => step.description).join(' ')
      expect(guide).toMatch(/创建后.{0,20}测试|after creat(?:ing|ion).{0,60}test/i)
      expect(guide).not.toMatch(/保存前.{0,20}测试|test.{0,50}before saving/i)
    })
  })
})

describe('页面导览注册表 · 不变量', () => {
  const tours = createPageTours((k) => k)

  function collectKeys() {
    const src = fs.readFileSync(path.join(REPO, 'user-web/src/config/onboarding/pageTours.ts'), 'utf8')
    const keys = new Set()
    for (const m of src.matchAll(/t\(\s*'([A-Za-z0-9_.]+)'\s*\)/g)) keys.add(m[1])
    return keys
  }

  it('至少注册了一页导览（空表 = 整套引导是死的）', () => {
    expect(Object.keys(tours).length).toBeGreaterThan(0)
  })

  it('每条导览的键与 route 字段一致', () => {
    Object.entries(tours).forEach(([key, tour]) => {
      expect(tour.route).toBe(key)
    })
  })

  it('每条导览至少两步，且每步字段齐全', () => {
    Object.entries(tours).forEach(([route, tour]) => {
      expect(Array.isArray(tour.steps), `${route} 缺 steps`).toBe(true)
      expect(tour.steps.length, `${route} 步骤太少`).toBeGreaterThanOrEqual(2)
      tour.steps.forEach((step, i) => {
        expect(typeof step.element, `${route} step${i + 1} 缺 element`).toBe('string')
        expect(step.element.length, `${route} step${i + 1} element 为空`).toBeGreaterThan(0)
        expect(typeof step.title, `${route} step${i + 1} 缺 title`).toBe('string')
        expect(typeof step.description, `${route} step${i + 1} 缺 description`).toBe('string')
        expect(step.description.length, `${route} step${i + 1} description 为空`).toBeGreaterThan(0)
      })
    })
  })

  it('i18n 键都是合法点分键（i18n 门禁只认这个形状）', () => {
    const keys = collectKeys()
    keys.forEach((key) => {
      expect(DOTTED_KEY.test(key), `非法 i18n 键：${key}`).toBe(true)
      expect(
        key.startsWith('setup.onboarding.page.') || key.startsWith('navigationGuide.pages.'),
        `键必须在已注册的页面导览命名空间下：${key}`
      ).toBe(true)
    })
  })

  it('9 个语言包都收录了全部页面导览词条（coverage 门要求 100%）', () => {
    const keys = [...collectKeys()].filter(key => key.startsWith('setup.onboarding.page.'))
    LANGS.forEach((lang) => {
      keys.forEach((key) => {
        const value = pick(locales[lang], key)
        expect(value, `${lang}.json 缺 ${key}`).toBeDefined()
        expect(typeof value === 'string' && value.length > 0, `${lang}.json 的 ${key} 是空值`).toBe(true)
      })
    })
  })

  it('新增页面词条从实际 catalog 解析，双语齐全且九语言按正式配置回落', () => {
    const keys = [...collectKeys()].filter(key => key.startsWith('navigationGuide.pages.'))
    expect(keys.length).toBeGreaterThan(0)
    for (const lang of ['zh', 'en']) {
      for (const key of keys) {
        const value = pick(messages[lang], key)
        expect(value, `${lang} catalog 缺 ${key}`).toBeDefined()
        expect(typeof value === 'function' || (typeof value === 'string' && value.length > 0)).toBe(true)
      }
    }
    for (const lang of LANGS) {
      const i18n = createI18n({ legacy: false, locale: lang, fallbackLocale: 'zh', messages, missingWarn: false, fallbackWarn: false })
      for (const key of keys) {
        const value = i18n.global.t(key)
        expect(value, `${lang} 无法解析 ${key}`).not.toBe(key)
        expect(value.length).toBeGreaterThan(0)
        expect(value).not.toMatch(/\{\{|\}\}|@[^\s]/)
      }
    }
  })

  it.each(['zh', 'en'])('%s 收件箱线程导览复用当前摘要操作说明', (lang) => {
    const i18n = createI18n({ legacy: false, locale: lang, fallbackLocale: 'zh', messages, missingWarn: false, fallbackWarn: false })
    const inboxTour = createPageTours(i18n.global.t)['/inbox/list']
    const threadStep = inboxTour.steps.find(step => step.element === '.inbox-page .thread-panel')
    expect(threadStep.description).toContain(i18n.global.t('inboxT10.summary.guide'))
  })

  it('选择器不锚在条件渲染的元素上（否则气泡落到空气里）', () => {
    const ROUTE_TO_COMPONENT = {
      '/inbox/list': 'views/inbox/List.vue',
      '/crm/list': 'views/crm/List.vue',
      '/leads/mining-agents': 'views/leads/MiningAgents.vue',
      '/customer360/profile-agents': 'views/customer360/ProfileAgents.vue',
      '/channels/accounts': 'views/channels/account-manage.vue',
      '/geo-tools/brand-config': 'views/geo/BrandConfig.vue',
      '/messageHub/list': 'views/messageHub/List.vue',
      '/abExperiment/list': 'views/abExperiment/List.vue',
      '/aiAgent/list': 'views/aiAgent/List.vue',
      '/aiAgent/create': 'views/aiAgent/Edit.vue',
      '/aiAgent/edit/:id': 'views/aiAgent/Edit.vue',
      '/aiProductivity/list': 'views/aiProductivity/List.vue',
      '/analytics/cohort-path': 'views/analytics/CohortPath.vue',
      '/approvalTask/list': 'views/approvalTask/List.vue',
      '/asset-bundle/list': 'views/assetBundle/List.vue',
      '/asset-bundle/playground': 'views/assetBundle/Playground.vue',
      '/asset-bundle/merchant-new': 'views/assetBundle/MerchantEditor.vue',
      '/asset-market': 'views/assetMarket/Market.vue',
      '/asset-market/detail/:id': 'views/assetMarket/Detail.vue',
      '/asset-market/my-assets': 'views/assetMarket/MyAssets.vue',
      '/asset-market/sync-log': 'views/assetMarket/SyncLog.vue',
      '/backup/list': 'views/backup/List.vue',
      '/badCase/list': 'views/badCase/List.vue',
      '/batchOperation/list': 'views/batchOperation/List.vue',
      '/browser-automation/tasks': 'views/browserAutomation/List.vue',
      '/browser-automation/tasks/create': 'views/browserAutomation/Editor.vue',
      '/browser-automation/tasks/:id/edit': 'views/browserAutomation/Editor.vue',
      '/browser-automation/tasks/:id': 'views/browserAutomation/Detail.vue',
      '/browser-automation/sessions/:id': 'views/browserAutomation/Monitor.vue',
      '/browser-automation/cron': 'views/browserAutomation/Cron.vue',
      '/churnPrediction/list': 'views/churnPrediction/List.vue',
      '/clue/list': 'views/clue/List.vue',
      '/community/list': 'views/community/List.vue',
      '/conversionFunnel/list': 'views/conversionFunnel/List.vue',
      '/customer360/list': 'views/customer360/List.vue'
    }
    Object.entries(tours).forEach(([route, tour]) => {
      const rel = ROUTE_TO_COMPONENT[route]
      if (!rel) return
      const conditional = conditionalClasses(rel)
      tour.steps.forEach((step, i) => {
        const classes = (step.element.match(/\.[A-Za-z][\w-]*/g) || []).map((c) => c.slice(1))
        classes.forEach((cls) => {
          expect(
            conditional.has(cls),
            `${route} step${i + 1} 的选择器 "${step.element}" 命中了条件渲染的 class "${cls}"（在 ${rel} 里带 v-if/v-show）——首屏不存在，锚点会落到空气里`
          ).toBe(false)
        })
      })
    })
  })

  it('文案里不能出现 Vue 模板占位符（会直接把整页编译崩掉）', () => {
    LANGS.forEach((lang) => {
      const page = pick(locales[lang], 'setup.onboarding.page') || {}
      Object.entries(page).forEach(([pageKey, entry]) => {
        if (pageKey === 'common' || !entry || typeof entry !== 'object') return
        const texts = []
        const collect = (node) => {
          if (typeof node === 'string') texts.push(node)
          else if (node && typeof node === 'object') Object.values(node).forEach(collect)
        }
        collect(entry)
        texts.forEach((text) => {
          expect(text, `${lang} 的 ${pageKey} 文案里出现了 {{ }}，会触发 vue-i18n 编译错误`).not.toMatch(/\{\{|\}\}/)
          expect(text, `${lang} 的 ${pageKey} 文案里出现了 @ 引用语法，会触发 vue-i18n 编译错误`).not.toMatch(/@[^\s]/)
        })
      })
    })
  })

  it('路由模式在 router 里真实存在（写错就是永远走不到的一页）', () => {
    const routerSrc = [
      fs.readFileSync(path.join(REPO, 'user-web/src/router/index.js'), 'utf8'),
      ...fs
        .readdirSync(path.join(REPO, 'user-web/src/router/modules'))
        .filter((f) => f.endsWith('.js'))
        .map((f) => fs.readFileSync(path.join(REPO, 'user-web/src/router/modules', f), 'utf8'))
    ].join('\n')
    const declared = new Set()
    for (const m of routerSrc.matchAll(/path:\s*'([^']+)'/g)) declared.add(m[1])

    Object.keys(tours).forEach((route) => {
      const parts = route.split('/').filter(Boolean)
      let ok = declared.has(route)
      for (let i = 1; i < parts.length && !ok; i++) {
        const parent = '/' + parts.slice(0, i).join('/')
        const child = parts.slice(i).join('/')
        if (declared.has(parent) && declared.has(child)) ok = true
      }
      expect(ok, `路由 ${route} 在 router 里找不到对应声明`).toBe(true)
    })
  })
})
