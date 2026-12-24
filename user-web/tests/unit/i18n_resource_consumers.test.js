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
vi.mock('@/api/channelGroup', () => ({ listChannelGroupOptions: vi.fn().mockResolvedValue({ list: [{ group_code: 'sagex', name: 'SageX' }, { group_code: 'relay_inbound', name: '入站中继' }, { group_code: 'relay_direct', name: '直连发送' }, { group_code: 'relay_api', name: '接口中继' }, { group_code: 'custom', name: '通用回调' }] }) }))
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
const account = { id: 81, channel_id: 4, group_code: 'relay_direct', name: 'Team assistant', status: 1 }
const identification = { id: 19, channel_id: 4, account_id: 81, account_name: account.name, code: 'old-code' }
let wrapper
let previousLocale

async function mountPage(component, channelCode = 'relay_direct') {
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

const GENERIC_ROTATE_CONFIRM = '确认重置账号「Team assistant」的识别码？旧码仅在短暂在途窗口内有效，请同步更新上报端。'

describe('现存账号操作消费分组翻译资源', () => {
  it.each(['zh', 'en', 'fr'])('账号页在 %s 下使用同一套通用分组重置确认', async locale => {
    i18n.global.locale.value = locale
    await mountPage(AccountManage)
    await wrapper.get('[data-testid="rotate-81"]').trigger('click')
    await settle(wrapper)
    expect(ElMessageBox.confirm).toHaveBeenCalledWith(
      GENERIC_ROTATE_CONFIRM,
      expect.any(String), expect.any(Object)
    )
    expect(api.rotate).toHaveBeenCalledExactlyOnceWith(4, 81)
    expect(ElMessage.success).toHaveBeenCalledWith('已重置，新识别码：new-code')
  })

  it.each(['zh', 'en', 'fr'])('识别码页在 %s 下使用同一套通用分组重置确认', async locale => {
    i18n.global.locale.value = locale
    await mountPage(IdentifyCodeManage)
    await wrapper.get('button.el-button--warning').trigger('click')
    await settle(wrapper)
    expect(ElMessageBox.confirm.mock.calls[0][0]).toBe(GENERIC_ROTATE_CONFIRM)
    expect(api.rotate).toHaveBeenCalledExactlyOnceWith(4, 81)
    expect(ElMessage.success).toHaveBeenCalledWith('已重置，新识别码：new-code')
  })

  it('账号页对任意分组使用同一通用确认和新码，不按品牌分支', async () => {
    i18n.global.locale.value = 'en'
    await mountPage(AccountManage, 'legacy')
    await wrapper.get('[data-testid="rotate-81"]').trigger('click')
    await settle(wrapper)
    expect(ElMessageBox.confirm.mock.calls[0][0]).toBe(GENERIC_ROTATE_CONFIRM)
    expect(ElMessage.success).toHaveBeenCalledWith('已重置，新识别码：new-code')
  })

  it('识别码页对任意分组使用同一通用确认和新码', async () => {
    i18n.global.locale.value = 'en'
    await mountPage(IdentifyCodeManage, 'legacy')
    await wrapper.get('button.el-button--warning').trigger('click')
    await settle(wrapper)
    expect(ElMessageBox.confirm.mock.calls[0][0]).toBe(GENERIC_ROTATE_CONFIRM)
    expect(ElMessage.success).toHaveBeenCalledWith('已重置，新识别码：new-code')
  })

  it('识别码页不再为特定分组保留专属回调提醒', async () => {
    i18n.global.locale.value = 'en'
    await mountPage(IdentifyCodeManage, 'relay_api')
    await wrapper.get('button.el-button--warning').trigger('click')
    await settle(wrapper)
    expect(ElMessageBox.confirm.mock.calls[0][0]).toBe(GENERIC_ROTATE_CONFIRM)
    expect(ElMessage.success).toHaveBeenCalledWith('已重置，新识别码：new-code')
  })

  it('取消重置不写入也不报告成功', async () => {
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
