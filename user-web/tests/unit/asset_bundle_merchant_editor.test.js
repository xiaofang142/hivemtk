import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter, RouterView } from 'vue-router'
import ElementPlus, { ElMessage, ElMessageBox } from 'element-plus'
import { Plus } from '@element-plus/icons-vue'
import i18n from '@/i18n'
import MerchantEditor from '@/views/assetBundle/MerchantEditor.vue'
import { settle } from './settle-helper'

const bundles = vi.hoisted(() => ({
  getBundleByAssetID: vi.fn(), listEnabledBundles: vi.fn(), merchantParse: vi.fn(), merchantSave: vi.fn(),
  updateBundle: vi.fn(), uploadCover: vi.fn(), enableBundle: vi.fn(), disableBundle: vi.fn()
}))
vi.mock('@/api/assetBundle', () => bundles)
vi.mock('@/stores/user', () => ({ useUserStore: () => ({ username: 'merchant' }) }))
vi.mock('@/stores/permission', () => ({ usePermissionStore: () => ({ getMenuReturnPath: path => path }) }))

let wrapper
let router
let confirmLeave
const listPath = '/asset-bundle/list'
const editPath = '/asset-bundle/merchant/sample'

async function openEditor(path = editPath) {
  router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: listPath, component: { template: '<main>列表</main>' } },
      { path: '/asset-bundle/merchant-new', component: MerchantEditor },
      { path: '/asset-bundle/merchant/:aid', component: MerchantEditor }
    ]
  })
  await router.push(path)
  wrapper = mount(RouterView, { global: { plugins: [router, ElementPlus, i18n], components: { Plus } } })
  await settle(wrapper)
}

beforeEach(() => {
  vi.resetAllMocks()
  confirmLeave = vi.spyOn(ElMessageBox, 'confirm').mockRejectedValue('cancel')
  bundles.getBundleByAssetID.mockResolvedValue({ id: 7, asset_id: 'sample', title: '测试资产', cover_image: '/cover.jpg' })
  bundles.listEnabledBundles.mockResolvedValue({ list: [{ id: 7, asset_id: 'sample' }], total: 1 })
  bundles.merchantParse.mockResolvedValue({ crisis_threshold: '', tone_level: 'medium', qa_cards: [] })
  bundles.merchantSave.mockResolvedValue({ id: 7, asset_id: 'sample' })
  bundles.updateBundle.mockResolvedValue({ id: 7, cover_image: '/cover.jpg' })
})

afterEach(() => {
  wrapper?.unmount()
  vi.restoreAllMocks()
  ElMessage.closeAll()
})

describe('商户话术包编辑', () => {
  it('按启用列表展示真实托管状态，回显封面、空阈值及独立语气，未修改可直接离开', async () => {
    await openEditor()
    expect(wrapper.get('.status-title').text()).toContain('托管中')
    expect(wrapper.get('.cover-preview img').attributes('src')).toBe('/cover.jpg')
    expect(wrapper.text()).toContain('选择阈值')
    expect(wrapper.text()).toContain('中等')
    await router.push(listPath)
    expect(confirmLeave).not.toHaveBeenCalled()
  })

  it('点击返回后可保留新建草稿，再确认放弃后才离开', async () => {
    await openEditor('/asset-bundle/merchant-new')
    const title = 'input[placeholder*="销冠自动留资"]'
    await wrapper.get(title).setValue('新建草稿')
    await wrapper.get('.footer-actions button:last-child').trigger('click')
    await settle(wrapper)
    expect(confirmLeave).toHaveBeenCalledOnce()
    expect(wrapper.get(title).element.value).toBe('新建草稿')
    confirmLeave.mockResolvedValueOnce('confirm')
    await router.replace(listPath)
    expect(router.currentRoute.value.path).toBe(listPath)
    expect(bundles.merchantSave).not.toHaveBeenCalled()
  })

  it('解析失败后禁止用空白模板覆盖已有资产', async () => {
    bundles.merchantParse.mockRejectedValueOnce(new Error('解析失败'))
    await openEditor()
    expect(wrapper.get('.status-right .el-button--primary').element.disabled).toBe(true)
    expect(wrapper.get('.footer-actions .el-button--primary').element.disabled).toBe(true)
    expect(wrapper.text()).toContain(i18n.global.t('assetBundlePage.notFoundTitle'))
    await wrapper.get('.footer-actions button:last-child').trigger('click')
    await settle(wrapper)
    expect(router.currentRoute.value.path).toBe(listPath)
  })

  it('表单保存后补回封面再启用，已保存时退出无需再次确认', async () => {
    await openEditor()
    await wrapper.get('.add-card-btn').trigger('click')
    await wrapper.get('.footer-actions .el-button--primary').trigger('click')
    await settle(wrapper)
    expect(bundles.updateBundle).toHaveBeenCalledWith(7, { cover_image: '/cover.jpg' })
    expect(bundles.enableBundle).toHaveBeenCalledWith(7)
    await router.push(listPath)
    expect(confirmLeave).not.toHaveBeenCalled()
  })

  it('封面保存失败保留表单并停止启用，离开时仍需确认', async () => {
    bundles.updateBundle.mockRejectedValueOnce(new Error('封面失败'))
    await openEditor()
    await wrapper.get('.add-card-btn').trigger('click')
    await wrapper.get('.status-right .el-button--primary').trigger('click')
    await settle(wrapper)
    expect(bundles.enableBundle).not.toHaveBeenCalled()
    await router.replace(listPath)
    expect(router.currentRoute.value.path).toBe(editPath)
  })

  it('启用列表读取失败时不提供错误的恢复操作', async () => {
    bundles.listEnabledBundles.mockRejectedValueOnce(new Error('暂不可用'))
    await openEditor()
    expect(wrapper.get('.status-title').text()).not.toContain('暂停')
    expect(wrapper.get('.status-right .el-button--success').element.disabled).toBe(true)
  })
})
