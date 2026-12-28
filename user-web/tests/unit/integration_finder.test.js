import { afterEach, describe, expect, it, vi } from 'vitest'
import { DOMWrapper, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import ElementPlus from 'element-plus'
import Layout from '@/layout/Layout.vue'
import i18n from '@/i18n'
import { usePermissionStore } from '@/stores/permission'
import { useUserStore } from '@/stores/user'
import channelRoutes from '@/router/modules/channels'
import knowledgeRoutes from '@/router/modules/knowledge'
import modelRoutes from '@/router/modules/llmRouting'
import agentRoutes from '@/router/modules/aiAgent'
import mcpRoutes from '@/router/modules/mcpCredential'
import integrationRoutes from '@/router/modules/integration'
import { settleBody } from './settle-helper'

vi.mock('@/utils/request', () => ({ updateRequestConfig: vi.fn(), http: {}, default: {} }))
vi.mock('@/api/notification', () => ({ notificationApi: { unreadCount: async () => ({ count: 0 }) } }))
vi.mock('@/composables/useOnboarding', () => ({
  useOnboarding: () => ({ destroy: vi.fn(), destroyModuleTour: vi.fn() }),
  resolveRoutePattern: () => ''
}))

const trigger = '.app-header button[data-testid="integration-finder"]'
const body = new DOMWrapper(document.body)
const destinations = [
  '/llmRouting/list', '/channels/adapters', '/channels/identify-codes',
  '/knowledge/tokens', '/knowledge/external', '/knowledge/openapi',
  '/aiAgent/integrations', '/mcp/credentials', '/integration/list'
]
const menuPaths = destinations.map(path => path === '/channels/adapters' ? '/channels/accounts' : path)
const routeRecords = [...modelRoutes, ...channelRoutes, ...knowledgeRoutes, ...agentRoutes, ...mcpRoutes, ...integrationRoutes]
const grantedMenus = paths => [{ key: 'system', children: paths.map(path => ({ key: path, path })) }]
const visiblePaths = () => body.findAll('[role="dialog"] a').map(link => link.attributes('href'))
let wrapper

async function mountHeader(paths, role = 'admin') {
  const pinia = createPinia()
  const user = useUserStore(pinia)
  user.login({ id: 'finder-user', role }, 'fixture')
  const permission = usePermissionStore(pinia)
  permission.menusLoaded = true
  permission.menus = grantedMenus(paths)
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/profile' }, ...routeRecords.filter(route => destinations.includes(route.path))]
      .map(route => ({ ...route, component: { render: () => null } }))
  })
  await router.push('/profile')
  wrapper = mount(Layout, {
    attachTo: document.body,
    global: {
      plugins: [pinia, router, ElementPlus, i18n],
      stubs: { MessageNotification: true, SubscriptionBanner: true, LanguageSwitcher: true, ListEditorOutlet: true }
    }
  })
  await settleBody()
  return { permission, user, router }
}

async function openGuide() {
  expect(wrapper.find(trigger).exists()).toBe(true)
  await wrapper.get(trigger).trigger('click')
  await settleBody()
}

afterEach(() => {
  wrapper?.unmount()
  i18n.global.locale.value = 'zh'
  localStorage.removeItem('user_info')
})

describe('管理端接入指南', () => {
  it('从头部打开八种接入用途和独立的手动导入入口，链接均指向现有页面', async () => {
    await mountHeader(menuPaths)
    await openGuide()
    expect(visiblePaths()).toEqual(destinations)
    expect(routeRecords.filter(route => destinations.includes(route.path))).toHaveLength(destinations.length)
  })

  it('菜单叶子与管理员限制同时生效，收回授权时关闭指南', async () => {
    const { permission, user } = await mountHeader(menuPaths, 'member')
    permission.allAccess = true
    await openGuide()
    const allowed = routeRecords.filter(route => destinations.includes(route.path) && !route.meta.requiresAdmin)
    expect(visiblePaths().sort()).toEqual(allowed.map(route => route.path).sort())
    permission.menus = grantedMenus(['/channels/accounts', '/channels/identify-codes', '/integration/list'])
    await settleBody()
    expect(wrapper.find(trigger).exists()).toBe(false)
    expect(visiblePaths()).toEqual([])
    user.setUserInfo({ role: 'admin' })
    await settleBody()
    expect(body.find('[role="dialog"]').exists()).toBe(false)
    await openGuide()
    expect(visiblePaths()).toEqual(['/channels/adapters', '/channels/identify-codes', '/integration/list'])
  })

  it('管理员也不能用父菜单、平台深链或未加载的授权代替有效叶子', async () => {
    const { permission, user } = await mountHeader(['/knowledge', '/channels/adapters', '/channels/manage'])
    expect(wrapper.find(trigger).exists()).toBe(false)
    permission.menus = grantedMenus(['/knowledge/external'])
    permission.menusLoaded = false
    await settleBody()
    expect(wrapper.find(trigger).exists()).toBe(false)
    permission.menusLoaded = true
    permission.menusLoadError = true
    await settleBody()
    expect(wrapper.find(trigger).exists()).toBe(false)
    permission.menusLoadError = false
    await settleBody()
    await openGuide()
    expect(visiblePaths()).toEqual(['/knowledge/external'])
    permission.menus = grantedMenus(['/knowledge/tokens'])
    await settleBody()
    expect(visiblePaths()).toEqual(['/knowledge/tokens'])
    user.setToken('')
    await settleBody()
    expect(wrapper.find(trigger).exists()).toBe(false)
    expect(visiblePaths()).toEqual([])
  })
})
