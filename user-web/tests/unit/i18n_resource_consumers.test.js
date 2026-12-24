import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { reactive } from 'vue'
import ElementPlus, { ElMessage, ElMessageBox } from 'element-plus'
import i18n from '@/i18n'
import AccountManage from '@/views/channels/account-manage.vue'
import IdentifyCodeManage from '@/views/channels/identify-code-manage.vue'
import MaterialLibrary from '@/views/system/MaterialLibrary.vue'
import { settle } from './settle-helper'

const api = vi.hoisted(() => ({
  accounts: vi.fn(),
  codes: vi.fn(),
  rotate: vi.fn(),
  ensure: vi.fn(),
  materials: vi.fn(),
  categories: vi.fn()
}))

vi.mock('@/api/channelCatalog', () => ({ default: { managedAccounts: api.accounts } }))
vi.mock('@/api/channelGroup', () => ({ listChannelGroupOptions: vi.fn().mockResolvedValue({ list: [{ group_code: 'sagex', name: 'SageX' }, { group_code: 'telegram', name: 'Telegram' }, { group_code: 'wecom', name: 'WeCom' }, { group_code: 'wecomcs', name: 'WeComCS' }, { group_code: 'custom', name: 'Custom' }] }) }))
vi.mock('@/api/channelIdentifyCode', () => ({ default: { list: api.codes, rotateForAccount: api.rotate } }))
vi.mock('@/api/channelAccount', () => ({ default: { listLeadMiningAgents: vi.fn().mockResolvedValue([]) } }))
vi.mock('@/api/aiAgent', () => ({ listAgents: vi.fn().mockResolvedValue([]) }))
vi.mock('@/api/customerProfileAgent', () => ({ customerProfileAgentApi: { listAgents: vi.fn().mockResolvedValue([]) } }))
vi.mock('@/api/systemUser', () => ({ listSystemUsers: vi.fn().mockResolvedValue({ list: [] }) }))
vi.mock('@/stores/user', () => ({ useUserStore: () => ({ isAdmin: true }) }))
vi.mock('@/stores/channelCatalog', () => ({ useChannelCatalogStore: () => catalog }))
vi.mock('@/components/ChannelSelect.vue', () => ({ default: { template: '<span />' } }))
vi.mock('@/components/ReplyGroupGrants.vue', () => ({ default: { template: '<span />' } }))
vi.mock('@/utils/runtimeConfig', () => ({ rtNum: () => 10 }))
vi.mock('@/api/material', () => ({
  getMaterialList: api.materials,
  getMaterialCategories: api.categories,
  uploadMaterial: vi.fn(),
  deleteMaterial: vi.fn(),
  createMaterialCategory: vi.fn(),
  updateMaterialCategory: vi.fn(),
  deleteMaterialCategory: vi.fn()
}))
vi.mock('@/api/supplyChain', () => ({
  listSupplyChainAgents: vi.fn().mockResolvedValue([]),
  listSupplyChainBindings: vi.fn().mockResolvedValue([]),
  saveSupplyChainAccountBinding: vi.fn().mockResolvedValue({})
}))

vi.mock('element-plus', async importOriginal => ({

  ...await importOriginal(),
  ElMessage: { success: vi.fn(), warning: vi.fn(), error: vi.fn() },
  ElMessageBox: { confirm: vi.fn() }
}))

const catalog = reactive({ channelById: {}, ensure: api.ensure, channelLabel: () => 'Channel' })
const account = { id: 81, channel_id: 4, group_code: 'wecom', name: 'Team assistant', status: 1 }
const identification = { id: 19, channel_id: 4, account_id: 81, account_name: account.name, code: 'old-code' }
let wrapper
let previousLocale

async function mountPage(component, channelCode = 'wecom') {
  catalog.channelById = channelCode ? { 4: { id: 4, code: channelCode } } : {}
  wrapper = mount(component, { global: { plugins: [ElementPlus, i18n] } })
  await settle(wrapper)
}

beforeEach(() => {
  previousLocale = i18n.global.locale.value
  vi.clearAllMocks()
  api.accounts.mockResolvedValue({ list: [{ ...account }] })
  api.codes.mockResolvedValue({ list: [{ ...identification }] })
  api.rotate.mockResolvedValue({ code: 'new-code' })
  api.ensure.mockResolvedValue()
  api.materials.mockResolvedValue({ list: [], total: 0 })
  api.categories.mockResolvedValue({ list: [], total: 0 })
  ElMessageBox.confirm.mockResolvedValue('confirm')
})

afterEach(() => {
  wrapper?.unmount()
  wrapper = null
  i18n.global.locale.value = previousLocale
})

describe('现存账号操作消费翻译资源', () => {
  it.each(['zh', 'en', 'fr'])('账号页在 %s 下重置企微应用前后提醒更新回调地址', async locale => {
    i18n.global.locale.value = locale
    await mountPage(AccountManage)
    await wrapper.get('[data-testid="rotate-81"]').trigger('click')
    await settle(wrapper)
    const english = locale === 'en'
    expect(ElMessageBox.confirm).toHaveBeenCalledWith(
      english
        ? 'Reset the code for Team assistant? Update the callback URL in the WeCom app immediately to keep receiving messages.'
        : '确认重置「Team assistant」的识别码？请立即在企业微信自建应用中更新回调地址，以免中断接收。',
      expect.any(String), expect.any(Object)
    )
    expect(api.rotate).toHaveBeenCalledExactlyOnceWith(4, 81)
    expect(ElMessage.success).toHaveBeenCalledWith(english
      ? 'Code reset. Update the callback URL in your WeCom app.'
      : '识别码已重置，请将新的回调地址同步到企业微信自建应用。')
  })

  it.each(['zh', 'en', 'fr'])('识别码页在 %s 下重置企微应用前后提醒更新回调地址', async locale => {
    i18n.global.locale.value = locale
    await mountPage(IdentifyCodeManage)
    await wrapper.get('button.el-button--warning').trigger('click')
    await settle(wrapper)
    expect(ElMessageBox.confirm.mock.calls[0][0]).toBe(locale === 'en'
      ? 'Reset the code for Team assistant? Update the callback URL in the WeCom app immediately to keep receiving messages.'
      : '确认重置「Team assistant」的识别码？请立即在企业微信自建应用中更新回调地址，以免中断接收。')
    expect(api.rotate).toHaveBeenCalledExactlyOnceWith(4, 81)
    expect(ElMessage.success).toHaveBeenCalledWith(locale === 'en'
      ? 'Code reset. Update the callback URL in your WeCom app.'
      : '识别码已重置，请将新的回调地址同步到企业微信自建应用。')
  })

  it('账号页的其他渠道仍显示原通用确认和新码', async () => {
    i18n.global.locale.value = 'en'
    await mountPage(AccountManage, 'qq')
    await wrapper.get('[data-testid="rotate-81"]').trigger('click')
    await settle(wrapper)
    expect(ElMessageBox.confirm.mock.calls[0][0]).toBe('确认重置账号「Team assistant」的识别码？旧码仅在短暂在途窗口内有效。')
    expect(ElMessage.success).toHaveBeenCalledWith('已重置，新识别码：new-code')
  })

  it('识别码页的其他渠道仍显示原通用确认和新码', async () => {
    i18n.global.locale.value = 'en'
    await mountPage(IdentifyCodeManage, 'qq')
    await wrapper.get('button.el-button--warning').trigger('click')
    await settle(wrapper)
    expect(ElMessageBox.confirm.mock.calls[0][0]).toBe('确认重置账号「Team assistant」的识别码？旧码仅在短暂在途窗口内有效。')
    expect(ElMessage.success).toHaveBeenCalledWith('已重置，新识别码：new-code')
  })

  it('识别码页保留微信客服的英文回调提醒', async () => {
    i18n.global.locale.value = 'en'
    await mountPage(IdentifyCodeManage, 'wecomcs')
    await wrapper.get('button.el-button--warning').trigger('click')
    await settle(wrapper)
    expect(ElMessageBox.confirm.mock.calls[0][0]).toBe('Reset the identification code for Team assistant? Update the callback URL in WeCom immediately afterwards to keep receiving messages.')
    expect(ElMessage.success).toHaveBeenCalledWith('Code rotated. Update WeCom with the new callback URL from your service account settings.')
  })

  it('取消企微重置不写入也不报告成功', async () => {
    ElMessageBox.confirm.mockRejectedValueOnce('cancel')
    await mountPage(AccountManage)
    await wrapper.get('[data-testid="rotate-81"]').trigger('click')
    await settle(wrapper)
    expect(api.rotate).not.toHaveBeenCalled()
    expect(ElMessage.success).not.toHaveBeenCalled()
  })

  it('渠道目录缺项时仍翻译动态未知状态', async () => {
    i18n.global.locale.value = 'en'
    await mountPage(AccountManage, '')
    expect(wrapper.get('[data-testid="reply-state-81"]').text()).toBe('Unconfirmed')
  })
})

describe('现存分类新增按钮消费九语言原译文', () => {
  it.each([
    ['zh', '新建分类'], ['en', 'Add Category'], ['ar', 'فئة جديدة'],
    ['de', 'Add Category'], ['es', 'Add Category'], ['fr', 'Add Category'],
    ['ja', '新しいクラス'], ['pt', 'Add Category'], ['ru', 'Add Category']
  ])('%s 下按钮显示原译文并打开分类表单', async (locale, label) => {
    i18n.global.locale.value = locale
    await mountPage(MaterialLibrary)
    await wrapper.get('.header-actions button.el-button--success').trigger('click')
    await settle(wrapper)
    const button = wrapper.get('.category-add button')
    expect(button.text()).toBe(`+ ${label}`)
    await button.trigger('click')
    await settle(wrapper)
    expect(wrapper.get('.category-form input').attributes('placeholder')).toBe('请输入分类名称')
    expect(wrapper.find('.category-add').exists()).toBe(false)
  })
})
