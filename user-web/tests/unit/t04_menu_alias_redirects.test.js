import { describe, it, expect } from 'vitest'
import platformAccountRoutes from '@/router/modules/platformAccount.js'
import telegramRoutes from '@/router/modules/telegram.js'
import qqRoutes from '@/router/modules/qq.js'
import feishuRoutes from '@/router/modules/feishu.js'
import whatsappRoutes from '@/router/modules/whatsapp.js'
import whatsappCloudRoutes from '@/router/modules/whatsappCloud.js'
import wecomAccountRoutes from '@/router/modules/wecomAccount.js'
import wecomRoutes from '@/router/modules/wecom.js'
import wecomcsRoutes from '@/router/modules/wecomcs.js'
import dingtalkAppRoutes from '@/router/modules/dingtalkApp.js'
import douyinCardRoutes from '@/router/modules/douyinCard.js'
import kuaishouCardRoutes from '@/router/modules/kuaishouCard.js'
import xiaohongshuCardRoutes from '@/router/modules/xiaohongshuCard.js'
import xianyuCardRoutes from '@/router/modules/xianyuCard.js'
import tiktokRoutes from '@/router/modules/tiktok.js'
import channelRoutes from '@/router/modules/channels.js'

const listOf = module => Array.isArray(module) ? module : [module]
const routeOf = (module, path) => listOf(module).find(route => route.path === path)

describe('旧品牌入口统一收敛到通用渠道账号页', () => {
  it('平台账号旧路由不挂载页面，重定向到渠道账号', () => {
    for (const path of ['/platformAccount', '/platformAccount/list']) {
      const old = routeOf(platformAccountRoutes, path)
      expect(old, `${path} 路由缺失`).toBeTruthy()
      expect(old.redirect).toBe('/channels/accounts')
      expect(old.component).toBeUndefined()
    }
    expect(routeOf(channelRoutes, '/channels/accounts')).toBeTruthy()
  })

  it.each([
    ['/telegram', telegramRoutes],
    ['/telegram/account', telegramRoutes],
    ['/telegram/gate', telegramRoutes],
    ['/qq', qqRoutes],
    ['/qq/account', qqRoutes],
    ['/feishu', feishuRoutes],
    ['/feishu/account', feishuRoutes],
    ['/whatsapp', whatsappRoutes],
    ['/whatsapp/account', whatsappRoutes],
    ['/whatsapp-cloud', whatsappCloudRoutes],
    ['/wecomAccount', wecomAccountRoutes],
    ['/wecomAccount/list', wecomAccountRoutes],
    ['/wecomAccount/data', wecomAccountRoutes],
    ['/wecom', wecomRoutes],
    ['/wecom/application', wecomRoutes],
    ['/wecomcs', wecomcsRoutes],
    ['/wecomcs/account', wecomcsRoutes],
    ['/dingtalk-app', dingtalkAppRoutes]
  ])('%s 重定向到通用渠道账号页，不再挂载品牌专属组件', (path, routes) => {
    const route = routeOf(routes, path)
    expect(route, `${path} 路由缺失`).toBeTruthy()
    expect(route.redirect).toBe('/channels/accounts')
    expect(route.component, `${path} 不应再挂载品牌组件`).toBeUndefined()
  })

  it('旧群发入口重定向到通用消息中心与收件箱', () => {
    expect(routeOf(whatsappRoutes, '/whatsapp/drafts')?.redirect).toBe('/messageHub/list')
    expect(routeOf(whatsappRoutes, '/whatsapp/jobs')?.redirect).toBe('/messageHub/list')
    expect(routeOf(whatsappRoutes, '/whatsapp/group-messaging')?.redirect).toBe('/messageHub/list')
    expect(routeOf(whatsappRoutes, '/whatsapp/bulk-matrix')?.redirect).toBe('/messageHub/list')
    expect(routeOf(whatsappRoutes, '/whatsapp/lead-group-selection')?.redirect).toBe('/inbox/list')
  })

  it.each([
    ['/douyinCard', douyinCardRoutes],
    ['/douyin/stats', douyinCardRoutes],
    ['/douyin-card-stats/:id', douyinCardRoutes],
    ['/kuaishouCard', kuaishouCardRoutes],
    ['/kuaishou/stats', kuaishouCardRoutes],
    ['/kuaishou-card-stats/:id', kuaishouCardRoutes],
    ['/xiaohongshuCard', xiaohongshuCardRoutes],
    ['/xiaohongshu/stats', xiaohongshuCardRoutes],
    ['/xiaohongshu-card-stats/:id', xiaohongshuCardRoutes],
    ['/xianyuCard', xianyuCardRoutes],
    ['/xianyu/stats', xianyuCardRoutes],
    ['/xianyu-card-stats/:id', xianyuCardRoutes],
    ['/tiktok', tiktokRoutes],
    ['/tiktok/list', tiktokRoutes],
    ['/tiktok/stats', tiktokRoutes],
    ['/tiktok-card-stats/:id', tiktokRoutes]
  ])('%s 重定向到统一收件箱，不再挂载卡片页面', (path, routes) => {
    const route = routeOf(routes, path)
    expect(route, `${path} 路由缺失`).toBeTruthy()
    expect(route.redirect).toBe('/inbox/list')
    expect(route.component, `${path} 不应再挂载卡片组件`).toBeUndefined()
  })
})
