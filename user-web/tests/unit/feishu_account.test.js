import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createRequire } from 'node:module'
import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import ElementPlus, { ElMessage } from 'element-plus'
import i18n from '@/i18n'
import FeishuAccount from '@/views/feishu/FeishuAccount.vue'
import channelAccountApi from '@/api/channelAccount'
import { settleBody } from './settle-helper'

const { ElForm, ElFormItem } = createRequire(import.meta.url)('element-plus')
const http = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), put: vi.fn() }))
vi.mock('@/utils/request', () => ({ http }))
vi.mock('@/api/channelAccount', () => ({ default: {
  getAccount: vi.fn(), updateAccount: vi.fn()
} }))

const account = {
  id: 23, channel_account_id: 67, account_name: '售后', app_id: 'app-demo', status: 1,
  webhook_enabled: true, ai_agent_enabled: false,
  app_secret_masked: '***', encrypt_key_masked: '***', verification_token: 'existing-value',
  last_error_msg: 'third-party response with details https://example.invalid/trace'
}

let wrapper
let previousLocale

async function clickButton(text) {
  const button = wrapper.findAll('button').find(candidate => candidate.text() === text)
  expect(button, text).toBeDefined()
  await button.trigger('click')
  await settleBody()
}

beforeEach(async () => {
  vi.resetAllMocks()
  previousLocale = i18n.global.locale.value
  i18n.global.locale.value = 'zh'
  http.get.mockResolvedValue([account])
  channelAccountApi.getAccount.mockResolvedValue({
    id: 67, channel_id: 77, name: '售后', status: 1, auto_reply_agent_id: 41,
    owner_user_ids: [], data_scope: '{}', group_reply_enabled: false,
    private_reply_enabled: false, private_lead_enabled: false, private_profile_enabled: false
  })
  channelAccountApi.updateAccount.mockResolvedValue({})
  wrapper = mount(FeishuAccount, {
    attachTo: document.body,
    global: { plugins: [createPinia(), ElementPlus, i18n], stubs: { ElForm, ElFormItem } }
  })
  await settleBody()
})

afterEach(() => {
  wrapper.unmount()
  i18n.global.locale.value = previousLocale
  ElMessage.closeAll()
  document.body.innerHTML = ''
})

describe('飞书账号', () => {
  it('最近错误只展示摘要，未提供缓存状态时不推断为未缓存', async () => {
    expect(wrapper.html()).not.toContain('third-party response')
    expect(wrapper.text()).toContain('飞书请求失败')
    expect(wrapper.text()).toContain('状态未知')
    http.get.mockResolvedValue([{ ...account, token_cached: false, last_error_msg: '' }])
    await clickButton('刷新')
    expect(wrapper.text()).toContain('未缓存')
    expect(wrapper.text()).not.toContain('飞书请求失败')
  })

  it('仅改名称可提交，省略未改的凭据和只读应用标识', async () => {
    await clickButton('编辑')
    await wrapper.get('input[placeholder="用于识别，例如：飞书客服Bot"]').setValue('技术支持')
    await clickButton('确定')
    expect(http.put).toHaveBeenCalledExactlyOnceWith('/api/feishu/accounts/23', {
      account_name: '技术支持', status: 1, webhook_enabled: true, ai_agent_enabled: false
    })
    expect(http.post).not.toHaveBeenCalled()
  })

  it('编辑只能主动填写替换值，重新新建仍校验必填字段', async () => {
    await clickButton('编辑')
    expect(wrapper.get('input[placeholder="飞书开放平台 App ID"]').element.readOnly).toBe(true)
    const secret = wrapper.get('input[placeholder="留空则保持原 Secret 不变"]')
    expect(secret.element.type).toBe('password')
    expect(secret.element.value).toBe('')
    const token = wrapper.get('input[placeholder="留空则保持原 Verification Token 不变"]')
    const key = wrapper.get('input[placeholder="留空则保持原 Encrypt Key 不变"]')
    expect(token.element.value).toBe('')
    expect(key.element.value).toBe('')
    expect(token.element.type).toBe('password')
    expect(key.element.type).toBe('password')
    await secret.setValue('replacement')
    await token.setValue('new-token')
    await key.setValue('   ')
    await clickButton('确定')
    expect(http.put).toHaveBeenCalledExactlyOnceWith('/api/feishu/accounts/23', {
      account_name: '售后', status: 1, webhook_enabled: true, ai_agent_enabled: false,
      app_secret: 'replacement', verification_token: 'new-token'
    })
    await clickButton('添加飞书账号')
    await clickButton('确定')
    await vi.waitFor(() => expect(wrapper.findAll('.el-form-item__error')).toHaveLength(3))
    expect(wrapper.text()).toContain('请输入账号名称')
    expect(wrapper.text()).toContain('请输入 App ID')
    expect(wrapper.text()).toContain('请输入 App Secret')
    expect(http.post).not.toHaveBeenCalled()
  })

  it('新建时拒绝纯空白密钥，提交仅包含创建契约中的字段', async () => {
    await clickButton('添加飞书账号')
    await wrapper.get('input[placeholder="用于识别，例如：飞书客服Bot"]').setValue('运营')
    await wrapper.get('input[placeholder="飞书开放平台 App ID"]').setValue('app-new')
    const secret = wrapper.get('input[placeholder="请输入飞书 App Secret"]')
    await secret.setValue('   ')
    await clickButton('确定')
    expect(http.post).not.toHaveBeenCalled()
    await vi.waitFor(() => expect(wrapper.text()).toContain('请输入 App Secret'))
    expect(wrapper.find('.el-radio-group').exists()).toBe(false)
    await secret.setValue('new-secret')
    await clickButton('确定')
    expect(http.post).toHaveBeenCalledExactlyOnceWith('/api/feishu/accounts', {
      account_name: '运营', app_id: 'app-new', app_secret: 'new-secret', webhook_enabled: false, ai_agent_enabled: false
    })
  })

  it('策略按钮按关联渠道账号打开并保存回复策略', async () => {
    await clickButton('策略')
    expect(channelAccountApi.getAccount).toHaveBeenCalledExactlyOnceWith(67)
    await vi.waitFor(() => expect(document.body.querySelector('[data-testid="account-save"]')).toBeTruthy())
    document.body.querySelector('[data-testid="account-save"]').click()
    await vi.waitFor(() => expect(channelAccountApi.updateAccount).toHaveBeenCalledWith(67, expect.objectContaining({
      name: '售后', channel_id: 77, status: 1, auto_reply_agent_id: 41
    })))
  })

  it('刷新失败只提示一次摘要，避免请求拦截器显示原始响应', async () => {
    http.post.mockRejectedValueOnce(new Error('third-party response'))
    await clickButton('刷新Token')
    expect(http.post).toHaveBeenCalledExactlyOnceWith('/api/feishu/accounts/23/refresh-token', null, { _silent: true })
    const errors = document.body.querySelectorAll('.el-message--error')
    expect(errors).toHaveLength(1)
    expect(errors[0].textContent).toContain('飞书请求失败')
    expect(document.body.textContent).not.toContain('third-party response')
  })

  it('测试发送仅支持用户文本，拒绝群聊标识并隐藏上游失败详情', async () => {
    await clickButton('测试发送')
    expect(wrapper.text()).not.toContain('消息类型')
    const recipient = wrapper.get('input[placeholder="请输入用户 open_id（ou_xxx）"]')
    await recipient.setValue('oc_group')
    await clickButton('发送')
    expect(http.post).not.toHaveBeenCalled()
    await recipient.setValue('ou_demo')
    await wrapper.get('textarea').setValue('模拟文本')
    http.post.mockRejectedValueOnce(new Error('third-party response'))
    await clickButton('发送')
    expect(http.post).toHaveBeenCalledExactlyOnceWith('/api/feishu/accounts/23/test-send', {
      open_id: 'ou_demo', content: '模拟文本'
    }, { _silent: true })
    expect(document.body.querySelector('.el-message--error')?.textContent).toContain('飞书请求失败')
    expect(document.body.textContent).not.toContain('third-party response')
  })
})
