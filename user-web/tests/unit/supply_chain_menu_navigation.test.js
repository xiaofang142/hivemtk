import { beforeEach, describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { h } from 'vue'
import ElementPlus, { ElMenu } from 'element-plus'
import i18n from '@/i18n'
import SubMenuItem from '@/components/SubMenuItem.vue'
import router from '@/router/index.js'
import { findNavigationTrail, getMenuLanding } from '@/utils/menuNavigation'
import { settle } from './settle-helper'

const supplyChainTree = () => [{
  key: 'customer',
  path: '',
  children: [{
    key: 'customer360',
    path: '/customer360/list',
    children: [{
      key: 'customer360SupplyChain',
      path: '/customer360/supply-chain',
      children: [
        { key: 'supplyChainConfig', path: '/supplyChain/config' },
        { key: 'supplyChainWorkspace', path: '/supplyChain/workspace' }
      ]
    }, {
      key: 'customerConsents',
      path: '/customer360/consents'
    }]
  }]
}]

describe('供应链菜单层级与导航', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'zh'
  })

  it('客户 360 与供应链分组各自保留可点击默认路径', () => {
    const tree = supplyChainTree()
    expect(getMenuLanding(tree[0])).toBe('/customer360/list')
    expect(getMenuLanding(tree[0].children[0].children[0])).toBe('/customer360/supply-chain')
  })

  it('客户 360 列表与供应链叶子都能解析完整归属链', () => {
    const tree = supplyChainTree()
    expect(findNavigationTrail(tree, { path: '/customer360/list', matched: [{ path: '/customer360/list' }] }).map(node => node.key))
      .toEqual(['customer', 'customer360'])
    expect(findNavigationTrail(tree, { path: '/supplyChain/workspace', matched: [{ path: '/supplyChain/workspace' }] }).map(node => node.key))
      .toEqual(['customer', 'customer360', 'customer360SupplyChain', 'supplyChainWorkspace'])
    expect(findNavigationTrail(tree, { path: '/supplyChain/config', matched: [{ path: '/supplyChain/config' }] }).map(node => node.key))
      .toEqual(['customer', 'customer360', 'customer360SupplyChain', 'supplyChainConfig'])
  })

  it('三级菜单保留父分组标题并支持点击分组标题跳转', async () => {
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: '/', component: { template: '<div />' } },
        { path: '/customer360/list', component: { template: '<div />' } },
        { path: '/supplyChain/workspace', component: { template: '<div />' } }
      ]
    })
    await router.push('/supplyChain/workspace')
    await router.isReady()
    const menu = supplyChainTree()[0].children[0]
    const wrapper = mount({
      render: () => h(ElMenu, {}, () => h(SubMenuItem, { menu }))
    }, {
      global: { plugins: [router, ElementPlus, i18n] }
    })
    await settle(wrapper)
    const subMenus = wrapper.findAll('.el-sub-menu')
    expect(subMenus).toHaveLength(2)
    expect(wrapper.text()).toContain('客户 360')
    expect(wrapper.text()).toContain('供应链')
    expect(wrapper.text()).toContain('供应链智能体')
    expect(wrapper.text()).toContain('供应链工作台')
    await wrapper.get('.submenu-label-link').trigger('click')
    await settle(wrapper)
    expect(router.currentRoute.value.path).toBe('/customer360/list')
    wrapper.unmount()
  })

  it('供应链旧地址重定向到客户 360 供应链 tab', async () => {
    const module = await import('@/router/modules/customer360.js')
    const route = module.default.find(r => r.path === '/customer360/supply-chain')
    expect(route).toBeTruthy()
    expect(route.redirect).toEqual({ path: '/customer360/list', query: { tab: 'supplyChain' } })
  })

  it('旧授权页面地址保留重定向避免死链', () => {
    const routes = router.getRoutes()
    expect(routes.find(route => route.path === '/system/permissions')?.redirect).toBe('/system/users')
    expect(routes.find(route => route.path === '/businessAccountAuth/list')?.redirect).toBe('/channels/accounts')
  })
})
