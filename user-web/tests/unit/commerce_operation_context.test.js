import { afterEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import { settle } from './settle-helper'
import i18n from '@/i18n'
import Operations from '@/views/commerce/OperationsPanel.vue'

const commerce = vi.hoisted(() => ({ listCommerceProfiles: vi.fn(), listCommerceOperations: vi.fn() }))
vi.mock('@/api/commerce', () => commerce)
let wrapper
const operations = [
  { id: 'operation-a', profile: 'shop-a', shop_id: '甲', order_id: 1, state: 'draft', action: 'refund' },
  { id: 'operation-b', profile: 'shop-a', shop_id: '甲', order_id: 2, state: 'draft', action: 'cancel' }
]

async function select(selector, value) {
  const select = wrapper.get(selector).getComponent({ name: 'ElSelect' })
  select.vm.$emit('update:modelValue', value)
  select.vm.$emit('change', value)
  await settle(wrapper)
}

async function openShop() {
  commerce.listCommerceProfiles.mockResolvedValue({ list: [
    { id: 'shop-a', actions: [{ action: 'refund' }, { action: 'cancel' }] },
    { id: 'shop-b', actions: [{ action: 'cancel' }] }
  ] })
  wrapper = mount(Operations, { attachTo: document.body, global: { plugins: [ElementPlus, i18n] } })
  await settle(wrapper)
  await select('.commerce-target', 'shop-a')
  await wrapper.get('.commerce-target input[maxlength="160"]').setValue('甲')
  await settle(wrapper)
}

afterEach(() => {
  wrapper?.unmount()
  document.body.replaceChildren()
  vi.resetAllMocks()
})

describe('电商账本和草稿的目标归属', () => {
  it('切换动作会清空旧意图键和参数，切换平台还会清除店铺与版本', async () => {
    await openShop()
    await select('.commerce-create', 'refund')
    await wrapper.get('.commerce-create input[maxlength="128"]').setValue('意图甲')
    await wrapper.get('.commerce-create input[maxlength="1000"]').setValue('100')
    await select('.commerce-create', 'cancel')
    expect(wrapper.get('.commerce-create input[maxlength="128"]').element.value).toBe('')
    await select('.commerce-create', 'refund')
    expect(wrapper.get('.commerce-create input[maxlength="1000"]').element.value).toBe('')
    await wrapper.get('.commerce-create .el-input__inner').setValue('版本甲')
    await select('.commerce-target', 'shop-b')
    expect(wrapper.get('.commerce-target input[maxlength="160"]').element.value).toBe('')
    expect(wrapper.get('.commerce-create .el-input__inner').element.value).toBe('')
  })

  it('切换店铺后迟到的旧账本不能显示', async () => {
    let resolvePage
    commerce.listCommerceOperations.mockReturnValue(new Promise(resolve => { resolvePage = resolve }))
    await openShop()
    await wrapper.get('.commerce-target button.el-button').trigger('click')
    await wrapper.get('.commerce-target input[maxlength="160"]').setValue('乙')
    resolvePage({ list: operations, total: 2 })
    await settle(wrapper)
    expect(wrapper.get('.commerce-list').text()).not.toContain('operation-a')
    expect(wrapper.get('.commerce-list .el-card__header').text()).toContain('0')
  })

  it('店铺级账本标明各自的订单，切换记录不会带入前一条人工证明', async () => {
    commerce.listCommerceOperations.mockResolvedValue({ list: operations, total: 2 })
    await openShop()
    await wrapper.get('.commerce-target button.el-button').trigger('click')
    await settle(wrapper)
    await wrapper.get('.commerce-list tbody tr:first-child').trigger('click')
    await settle(wrapper)
    await wrapper.get('.commerce-detail input[maxlength="512"]').setValue('甲证明')
    await wrapper.get('.commerce-list tbody tr:nth-child(2)').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('.commerce-detail input[maxlength="512"]').element.value).toBe('')
    expect(wrapper.get('.commerce-list thead').text()).toContain(i18n.global.t('commerce.order'))
    expect(wrapper.get('.commerce-detail').text()).toContain('operation-b')
    expect(wrapper.get('.commerce-detail').text()).toContain(i18n.global.t('commerce.order'))
  })
})
