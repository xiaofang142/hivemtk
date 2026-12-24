import { describe, it, expect } from 'vitest'
import platformAccountRoutes from '@/router/modules/platformAccount.js'
import telegramRoutes from '@/router/modules/telegram.js'
import qqRoutes from '@/router/modules/qq.js'
import feishuRoutes from '@/router/modules/feishu.js'
import whatsappRoutes from '@/router/modules/whatsapp.js'
import channelRoutes from '@/router/modules/channels.js'

describe('旧品牌入口统一收敛到通用渠道账号页', () => {
  it('平台账号旧路由不挂载页面，重定向到渠道账号', () => {
    const old = platformAccountRoutes.find(r => r.path === '/platformAccount/list')
    expect(old).toBeTruthy()
    expect(old.redirect).toBe('/channels/accounts')
    expect(old.component).toBeUndefined()
    expect(channelRoutes.find(r => r.path === '/channels/accounts')).toBeTruthy()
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
    ['/whatsapp/account', whatsappRoutes]
  ])('%s 重定向到通用渠道账号页，不再挂载品牌专属组件', (path, routes) => {
    const route = routes.find(r => r.path === path)
    expect(route, `${path} 路由缺失`).toBeTruthy()
    expect(route.redirect).toBe('/channels/accounts')
    expect(route.component, `${path} 不应再挂载品牌组件`).toBeUndefined()
  })

  it('旧群发入口重定向到通用消息中心与收件箱', () => {
    expect(whatsappRoutes.find(r => r.path === '/whatsapp/drafts')?.redirect).toBe('/messageHub/list')
    expect(whatsappRoutes.find(r => r.path === '/whatsapp/jobs')?.redirect).toBe('/messageHub/list')
    expect(whatsappRoutes.find(r => r.path === '/whatsapp/group-messaging')?.redirect).toBe('/messageHub/list')
    expect(whatsappRoutes.find(r => r.path === '/whatsapp/bulk-matrix')?.redirect).toBe('/messageHub/list')
    expect(whatsappRoutes.find(r => r.path === '/whatsapp/lead-group-selection')?.redirect).toBe('/inbox/list')
  })
})
