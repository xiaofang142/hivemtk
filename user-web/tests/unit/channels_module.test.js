import { afterEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import ElementPlus from 'element-plus'
import i18n from '@/i18n'
import Channels from '@/views/channels/index.vue'
import { usePermissionStore } from '@/stores/permission'
import { useUserStore } from '@/stores/user'
import { settle } from './settle-helper'

vi.mock('@/views/channels/ChannelAccess.vue', () => ({ default: { template: '<div data-testid="access-content">渠道接入配置</div>' } }))
vi.mock('@/views/channels/channel-manage.vue', () => ({ default: { template: '<div data-testid="catalog-content">渠道列表</div>' } }))
vi.mock('@/views/channels/account-manage.vue', () => ({ default: { props: ['focusAccountId', 'initialGroupCode', 'entrySource', 'suggestedOwnerId', 'suggestedReplyAgentId'], emits: ['focusConsumed'], template: '<div data-testid="accounts-content" :data-focus="focusAccountId" :data-group="initialGroupCode" :data-source="entrySource" :data-owner="suggestedOwnerId" :data-agent="suggestedReplyAgentId">示例公司客服账号<button data-testid="consume-focus" @click="$emit(\'focusConsumed\')">consume</button></div>' } }))
vi.mock('@/views/channels/adapter-account-manage.vue', () => ({ default: { props: ['initialGroupCode'], template: '<div data-testid="adapters-content" :data-group="initialGroupCode">平台应用凭据</div>' } }))
vi.mock('@/views/channels/identify-code-manage.vue', () => ({ default: { template: '<div data-testid="codes-content">识别码列表</div>' } }))

let wrapper
afterEach(() => wrapper?.unmount())

async function openModule(paths, path, role = '') {
  i18n.global.locale.value = 'zh'
  const pinia = createPinia()
  if (role) useUserStore(pinia).setUserInfo({ role })
  const permission = usePermissionStore(pinia)
  permission.menusLoaded = true
  permission.menus = [{ key: 'channels', children: paths.map(path => ({ key: path, path })) }]
  const router = createRouter({ history: createMemoryHistory(), routes: paths.map(path => ({ path, component: Channels })) })
  await router.push(path)
  wrapper = mount(Channels, { global: { plugins: [pinia, router, ElementPlus, i18n] } })
  await settle(wrapper)
  return router
}

describe('独立渠道模块', () => {
  it('深链显示对应内容，页内切换保持原路由', async () => {
    const router = await openModule(['/channels/manage', '/channels/accounts', '/channels/identify-codes'], '/channels/accounts')
    expect(wrapper.get('h1').text()).toBe('渠道')
    expect(wrapper.findAll('[role="tab"]')).toHaveLength(3)
    expect(wrapper.get('[data-testid="accounts-content"]').text()).toContain('示例公司')
    expect(wrapper.text()).not.toContain('SageX')
    expect(wrapper.text()).toContain('账号名称由运营自由填写')
    expect(wrapper.findAll('.channels-flow-item')).toHaveLength(2)
    expect(wrapper.get('[data-testid="channels-flow-accounts"]').classes()).toContain('is-active')
    await wrapper.get('#tab-\\/channels\\/manage').trigger('click')
    await settle(wrapper)
    expect(router.currentRoute.value.path).toBe('/channels/manage')
    expect(wrapper.find('[data-testid="catalog-content"]').exists()).toBe(true)
  })

  it('只展示已授权的页内入口', async () => {
    await openModule(['/channels/accounts'], '/channels/accounts')
    expect(wrapper.findAll('[role="tab"]').map(tab => tab.text())).toEqual(['账号'])
    expect(wrapper.find('[data-testid="accounts-content"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="codes-content"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="channels-flow-guide"]').exists()).toBe(false)
  })

  it('管理员在账号授权下可见接入配置入口，非管理员不展示', async () => {
    await openModule(['/channels/accounts'], '/channels/accounts', 'admin')
    expect(wrapper.findAll('[role="tab"]').map(tab => tab.text())).toEqual(['接入配置', '平台应用', '账号'])
    expect(wrapper.findAll('.channels-flow-item').map(step => step.text())).toEqual([
      '1配置平台应用（可选）飞书、企业微信、企业微信客服、Telegram 先填写平台应用凭据；其他分组可跳过。',
      '2配置业务账号先查找已关联的账号，再设置负责人、智能体和会话范围。'
    ])
    wrapper.unmount()
    await openModule(['/channels/accounts', '/channels/access'], '/channels/access', 'staff')
    expect(wrapper.findAll('[role="tab"]').map(tab => tab.text())).toEqual(['账号'])
    expect(wrapper.find('[data-testid="access-content"]').exists()).toBe(false)
  })

  it('从人员管理或智能体入口转交候选，重复或非法参数不传给账号表单', async () => {
    const router = await openModule(['/channels/accounts'], '/channels/accounts?source=users&owner_user_id=5&reply_agent_id=19&group_code=custom_v2&channel_account_id=67', 'admin')
    expect(wrapper.get('[data-testid="accounts-content"]').attributes()).toMatchObject({
      'data-focus': '67', 'data-source': 'users', 'data-group': 'custom_v2', 'data-owner': '5', 'data-agent': '19'
    })
    await router.push('/channels/accounts?source=https://other&owner_user_id=-4&reply_agent_id=1&reply_agent_id=2&group_code=../a&channel_account_id=4&channel_account_id=5')
    await settle(wrapper)
    const accountAttributes = wrapper.get('[data-testid="accounts-content"]').attributes()
    expect(accountAttributes).toMatchObject({ 'data-testid': 'accounts-content' })
    for (const attribute of ['data-focus', 'data-source', 'data-group', 'data-owner', 'data-agent']) {
      expect(accountAttributes[attribute]).toBeUndefined()
    }
  })

  it('平台步骤与账号步骤间只保留分组和来源，不能转发旧的账号或无关参数', async () => {
    const router = await openModule(['/channels/accounts', '/channels/adapters'], '/channels/adapters?group_code=wecomcs&source=access&extra=hidden&channel_account_id=5', 'admin')
    expect(wrapper.get('[data-testid="adapters-content"]').attributes('data-group')).toBe('wecomcs')
    await wrapper.get('[data-testid="channels-flow-accounts"] button').trigger('click')
    await settle(wrapper)
    expect(router.currentRoute.value.query).toEqual({ group_code: 'wecomcs', source: 'adapters' })
    expect(wrapper.get('[data-testid="accounts-content"]').attributes('data-group')).toBe('wecomcs')
  })

  it('配置链路只包含已授权步骤并可直接切换', async () => {
    const router = await openModule(
      ['/channels/accounts', '/channels/adapters', '/channels/identify-codes'],
      '/channels/accounts',
      'admin'
    )
    expect(wrapper.findAll('.channels-flow-item')).toHaveLength(3)
    expect(wrapper.get('[data-testid="channels-flow-accounts"]').classes()).toContain('is-active')
    await wrapper.get('[data-testid="channels-flow-codes"] button').trigger('click')
    await settle(wrapper)
    expect(router.currentRoute.value.path).toBe('/channels/identify-codes')
    expect(wrapper.get('[data-testid="channels-flow-codes"]').classes()).toContain('is-active')
    expect(wrapper.get('[data-testid="channels-flow-accounts"]').classes()).not.toContain('is-active')
  })

  it('将关联账号查询参数传给渠道账号页，切换页签后参数不再保留', async () => {
    const router = await openModule(['/channels/accounts', '/channels/manage'], '/channels/accounts')
    await router.push({ path: '/channels/accounts', query: { channel_account_id: '67' } })
    await settle(wrapper)
    expect(wrapper.get('[data-testid="accounts-content"]').attributes('data-focus')).toBe('67')
    await wrapper.get('#tab-\\/channels\\/manage').trigger('click')
    await settle(wrapper)
    expect(router.currentRoute.value.path).toBe('/channels/manage')
    expect(router.currentRoute.value.query.channel_account_id).toBeUndefined()
    await wrapper.get('#tab-\\/channels\\/accounts').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('[data-testid="accounts-content"]').attributes('data-focus')).toBeUndefined()
  })

  it('关联账号参数消费后原地清理地址栏，不触发渠道页重挂载', async () => {
    const replaceState = vi.spyOn(window.history, 'replaceState').mockImplementation(() => {})
    const router = await openModule(['/channels/accounts'], '/channels/accounts')
    await router.push({ path: '/channels/accounts', query: { channel_account_id: '67' } })
    await settle(wrapper)
    await wrapper.get('[data-testid="consume-focus"]').trigger('click')
    await settle(wrapper)
    expect(replaceState).toHaveBeenCalledTimes(1)
    const [state, , url] = replaceState.mock.calls[0]
    expect(url).toBe('/channels/accounts')
    expect(String(url)).not.toContain('channel_account_id')
    expect(state.current).toBe('/channels/accounts')
    expect(wrapper.get('[data-testid="accounts-content"]').exists()).toBe(true)
    replaceState.mockRestore()
  })

  it('平台应用凭据入口仅管理员可见并支持深链渲染', async () => {
    const router = await openModule(['/channels/accounts', '/channels/adapters'], '/channels/adapters', 'admin')
    expect(wrapper.findAll('[role="tab"]').map(tab => tab.text())).toEqual(['接入配置', '平台应用', '账号'])
    expect(wrapper.find('[data-testid="adapters-content"]').exists()).toBe(true)
    expect(router.currentRoute.value.path).toBe('/channels/adapters')
    wrapper.unmount()
    await openModule(['/channels/accounts', '/channels/adapters'], '/channels/adapters', 'staff')
    expect(wrapper.findAll('[role="tab"]').map(tab => tab.text())).toEqual(['账号'])
    expect(wrapper.find('[data-testid="adapters-content"]').exists()).toBe(false)
  })

  it('T08：渠道模块为左侧导航 + 右侧内容的左右分栏', async () => {
    await openModule(['/channels/manage', '/channels/accounts', '/channels/identify-codes'], '/channels/accounts')
    expect(wrapper.get('[data-testid="channels-tabs"]').classes()).toContain('el-tabs--left')
    expect(wrapper.get('[data-testid="channels-tabs"]').find('[data-testid="accounts-content"]').exists()).toBe(true)
  })
})
