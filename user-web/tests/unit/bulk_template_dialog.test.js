import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createRequire } from 'node:module'
import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { createRouter, createMemoryHistory } from 'vue-router'
import { useUserStore } from '@/stores/user'
import ElementPlus, { ElMessage, ElSelect } from 'element-plus'
import BulkMessaging from '@/views/whatsappBot/BulkMessaging.vue'
import i18n from '@/i18n'
import { settle, settleBody } from './settle-helper'

const api = vi.hoisted(() => ({ post: vi.fn(), put: vi.fn() }))
vi.mock('@/utils/request', () => ({ http: {
  get: vi.fn(async url => url === '/api/whatsapp/templates' ? { data: [
    { id: 'template-a', name: '模板甲', content: '甲内容', category: 'product', is_active: false, description: '甲描述', tenant_id: 7 },
    { id: 'template-b', name: '模板乙', content: '乙内容', isActive: true },
  ] } : []),
  post: api.post,
  put: api.put,
} }))

const originalLocale = i18n.global.locale.value
const { ElForm, ElFormItem } = createRequire(import.meta.url)('element-plus')
let wrapper

beforeEach(async () => {
  i18n.global.locale.value = 'zh'
  const pinia = createPinia()
  useUserStore(pinia).setUserInfo({ id: 'alice', tenant_id: 7, role: 'admin' })
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/', component: BulkMessaging }] })
  await router.push('/')
  wrapper = mount(BulkMessaging, {
    attachTo: document.body,
    global: { plugins: [pinia, router, ElementPlus, i18n], stubs: { ElForm, ElFormItem } },
  })
  await settle(wrapper)
  await wrapper.get('#tab-templates').trigger('click')
  await settle(wrapper)
})

afterEach(() => {
  wrapper.unmount()
  ElMessage.closeAll()
  document.body.innerHTML = ''
  i18n.global.locale.value = originalLocale
  vi.resetAllMocks()
})

async function clickButton(label, container = wrapper) {
  await container.findAll('button').find(button => button.text() === label).trigger('click')
  await settleBody()
}

const dialog = () => wrapper.get('.el-dialog')
const nameField = () => dialog().get('input[placeholder="请输入模板名称"]')
const contentField = () => dialog().get('textarea[placeholder^="请输入消息内容"]')
const descriptionField = () => dialog().get('textarea[placeholder="请输入模板描述"]')
const activeSwitch = () => dialog().get('[role="switch"]')

describe('群发消息模板弹窗', () => {
  it('取消草稿后重新新建，清空全部字段并恢复默认分类和启用状态', async () => {
    await clickButton('新建模板')
    await nameField().setValue('草稿')
    await contentField().setValue('旧内容')
    await descriptionField().setValue('旧描述')
    dialog().getComponent(ElSelect).vm.$emit('update:modelValue', 'notification')
    await activeSwitch().trigger('click')
    await settleBody()
    expect(dialog().text()).toContain('活动通知')
    expect(activeSwitch().attributes('aria-checked')).toBe('false')
    await clickButton('取消', dialog())
    await clickButton('新建模板')
    expect(nameField().element.value).toBe('')
    expect(contentField().element.value).toBe('')
    expect(descriptionField().element.value).toBe('')
    expect(dialog().text()).toContain('营销推广')
    expect(activeSwitch().attributes('aria-checked')).toBe('true')
    expect(dialog().get('.el-dialog__title').text()).toBe('新建模板')
    expect(dialog().text()).toContain('{{.name}}')
    expect(api.put).not.toHaveBeenCalled()
    expect(api.post).not.toHaveBeenCalled()
  })

  it('关闭编辑后新建只创建新模板，不带原行标识、状态或其他字段', async () => {
    await clickButton('编辑')
    expect(nameField().element.value).toBe('模板甲')
    await dialog().get('.el-dialog__headerbtn').trigger('click')
    await settleBody()
    await clickButton('新建模板')
    await nameField().setValue('新模板')
    await contentField().setValue('新内容')
    await clickButton('确定', dialog())
    expect(api.put).not.toHaveBeenCalled()
    expect(api.post).toHaveBeenCalledExactlyOnceWith('/api/whatsapp/templates', {
      name: '新模板', content: '新内容', category: 'marketing', is_active: true, description: '',
    })
  })

  it('编辑失败保留表单与编辑对象，重试只更新当前模板', async () => {
    api.put.mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce({})
    await clickButton('编辑')
    expect(dialog().get('.el-dialog__title').text()).toBe('编辑模板')
    expect(activeSwitch().attributes('aria-checked')).toBe('false')
    await nameField().setValue('修订甲')
    await activeSwitch().trigger('click')
    await clickButton('确定', dialog())
    expect(dialog().isVisible()).toBe(true)
    expect(nameField().element.value).toBe('修订甲')
    expect(descriptionField().element.value).toBe('甲描述')
    expect(activeSwitch().attributes('aria-checked')).toBe('true')
    await clickButton('确定', dialog())
    expect(api.put).toHaveBeenCalledTimes(2)
    expect(api.put).toHaveBeenLastCalledWith('/api/whatsapp/templates/template-a', {
      name: '修订甲', content: '甲内容', category: 'product', is_active: true, description: '甲描述',
    })
    expect(api.post).not.toHaveBeenCalled()
  })

  it('切换编辑行时不继承上一行的描述、分类和校验错误', async () => {
    await clickButton('编辑')
    await nameField().setValue('')
    await clickButton('确定', dialog())
    expect(api.put).not.toHaveBeenCalled()
    await vi.waitFor(() => expect(dialog().get('.el-form-item__error').text()).toBe('请输入模板名称'))
    await clickButton('取消', dialog())
    await clickButton('编辑', wrapper.get('#pane-templates .el-table__body tr:nth-child(2)'))
    expect(dialog().find('.el-form-item.is-error').exists()).toBe(false)
    await vi.waitFor(() => expect(dialog().find('.el-form-item__error').exists()).toBe(false))
    expect(nameField().element.value).toBe('模板乙')
    expect(descriptionField().element.value).toBe('')
    expect(dialog().text()).toContain('营销推广')
    await clickButton('确定', dialog())
    expect(api.put).toHaveBeenCalledExactlyOnceWith('/api/whatsapp/templates/template-b', {
      name: '模板乙', content: '乙内容', category: 'marketing', is_active: true, description: '',
    })
    expect(api.post).not.toHaveBeenCalled()
  })

  it('新建保存失败保留输入，再次提交仍走创建', async () => {
    api.post.mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce({})
    await clickButton('新建模板')
    await nameField().setValue('重试模板')
    await contentField().setValue('保留内容')
    await clickButton('确定', dialog())
    expect(dialog().isVisible()).toBe(true)
    expect(contentField().element.value).toBe('保留内容')
    await clickButton('确定', dialog())
    expect(api.post).toHaveBeenCalledTimes(2)
    expect(api.post).toHaveBeenLastCalledWith('/api/whatsapp/templates', expect.objectContaining({ name: '重试模板', content: '保留内容' }))
    expect(api.put).not.toHaveBeenCalled()
  })
})
