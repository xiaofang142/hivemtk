import { describe, it, expect } from 'vitest'
import legacyRedirectRoutes from '@/router/modules/legacyRedirects.js'
import channelRoutes from '@/router/modules/channels.js'

const listOf = module => Array.isArray(module) ? module : [module]
const routeOf = (module, path) => listOf(module).find(route => route.path === path)

describe('旧品牌入口统一收敛到通用渠道账号页', () => {
  it('平台账号旧路由不挂载页面，重定向到渠道账号', () => {
    for (const path of ['/platformAccount', '/platformAccount/list']) {
      const old = routeOf(legacyRedirectRoutes, path)
      expect(old, `${path} 路由缺失`).toBeTruthy()
      expect(old.redirect).toBe('/channels/accounts')
      expect(old.component).toBeUndefined()
    }
    expect(routeOf(channelRoutes, '/channels/accounts')).toBeTruthy()
  })

  it.each([
    '/telegram',
    '/telegram/account',
    '/telegram/gate',
    '/qq',
    '/qq/account',
    '/feishu',
    '/feishu/account',
    '/whatsapp',
    '/whatsapp/account',
    '/whatsapp-cloud',
    '/wecomAccount',
    '/wecomAccount/list',
    '/wecomAccount/data',
    '/wecom',
    '/wecom/application',
    '/wecomcs',
    '/wecomcs/account',
    '/dingtalk-app',
    '/businessAccountAuth/list'
  ])('%s 重定向到通用渠道账号页，不再挂载品牌专属组件', (path) => {
    const route = routeOf(legacyRedirectRoutes, path)
    expect(route, `${path} 路由缺失`).toBeTruthy()
    expect(route.redirect).toBe('/channels/accounts')
    expect(route.component, `${path} 不应再挂载品牌组件`).toBeUndefined()
  })

  it('社群管理旧入口重定向到统一收件箱，不再挂载死页', () => {
    for (const path of ['/community', '/community/list']) {
      const route = routeOf(legacyRedirectRoutes, path)
      expect(route, `${path} 路由缺失`).toBeTruthy()
      expect(route.redirect).toBe('/inbox/list')
      expect(route.component, `${path} 不应再挂载社群组件`).toBeUndefined()
    }
  })

  it('旧群发入口重定向到通用消息中心与收件箱', () => {
    expect(routeOf(legacyRedirectRoutes, '/whatsapp/drafts')?.redirect).toBe('/messageHub/list')
    expect(routeOf(legacyRedirectRoutes, '/whatsapp/jobs')?.redirect).toBe('/messageHub/list')
    expect(routeOf(legacyRedirectRoutes, '/whatsapp/group-messaging')?.redirect).toBe('/messageHub/list')
    expect(routeOf(legacyRedirectRoutes, '/whatsapp/bulk-matrix')?.redirect).toBe('/messageHub/list')
    expect(routeOf(legacyRedirectRoutes, '/whatsapp/lead-group-selection')?.redirect).toBe('/inbox/list')
  })

  it.each([
    '/douyinCard',
    '/douyin/stats',
    '/douyin-card-stats/:id',
    '/kuaishouCard',
    '/kuaishou/stats',
    '/kuaishou-card-stats/:id',
    '/xiaohongshuCard',
    '/xiaohongshu/stats',
    '/xiaohongshu-card-stats/:id',
    '/xianyuCard',
    '/xianyu/stats',
    '/xianyu-card-stats/:id',
    '/tiktok',
    '/tiktok/list',
    '/tiktok/stats',
    '/tiktok-card-stats/:id'
  ])('%s 重定向到统一收件箱，不再挂载卡片页面', (path) => {
    const route = routeOf(legacyRedirectRoutes, path)
    expect(route, `${path} 路由缺失`).toBeTruthy()
    expect(route.redirect).toBe('/inbox/list')
    expect(route.component, `${path} 不应再挂载卡片组件`).toBeUndefined()
  })
})
