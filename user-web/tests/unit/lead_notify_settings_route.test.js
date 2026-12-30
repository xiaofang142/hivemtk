import { describe, it, expect } from 'vitest'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import leadsRoutes from '@/router/modules/leads.js'

const at = (p) => resolve(process.cwd(), p)

describe('线索通知设置路由与菜单文案', () => {
  it('/leads/notify-routes 按产品收敛重定向到人员管理', () => {
    const route = leadsRoutes.find((item) => item.path === '/leads/notify-routes')
    expect(route).toBeTruthy()
    expect(route.redirect).toBe('/system/users')
    expect(route.component).toBeUndefined()
  })

  it('后端菜单标题与页面文案一致，九份语言包不再显示线索通知路由', () => {
    const locales = ['zh', 'en', 'ja', 'ar', 'es', 'fr', 'de', 'ru', 'pt']
    for (const lang of locales) {
      const menu = JSON.parse(readFileSync(at(`src/i18n/locales/${lang}.json`), 'utf8')).menu
      expect(menu.leadNotifyRoutes, `${lang}.json 缺 menu.leadNotifyRoutes`).toBeTruthy()
    }
    const zhMenu = JSON.parse(readFileSync(at('src/i18n/locales/zh.json'), 'utf8')).menu
    expect(zhMenu.leadNotifyRoutes).toBe('员工通知设置')
  })
})
