import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import ElementPlus from 'element-plus'
import i18n from '@/i18n'
import TelegramAccount from '@/views/telegram/account.vue'
import channelAccountApi from '@/api/channelAccount'
import { listAccounts } from '@/api/telegram'
import { settleBody } from './settle-helper'

vi.mock('@/api/telegram', () => ({
  listAccounts: vi.fn(), createAccount: vi.fn(), updateAccount: vi.fn(),
  deleteAccount: vi.fn(), registerWebhook: vi.fn(), testSend: vi.fn()
}))
vi.mock('@/api/channelAccount', () => ({ default: {
  getAccount: vi.fn(), updateAccount: vi.fn()
} }))

const account = {
  id: 9, channel_account_id: 68, account_name: '通知Bot', bot_username: 'notice_bot',
  bot_token_masked: '***', webhook_url: 'https://example.test/api/webhook/telegram/9',
  webhook_enabled: true, ai_agent_enabled: false, status: 1
}

let wrapper

beforeEach(() => {
  vi.clearAllMocks()
  i18n.global.locale.value = 'zh'
  listAccounts.mockResolvedValue({ list: [account] })
  channelAccountApi.getAccount.mockResolvedValue({
    id: 68, channel_id: 31, name: '通知Bot', status: 1, auto_reply_agent_id: 41,
    owner_user_ids: [], data_scope: '{}', group_reply_enabled: false,
    private_reply_enabled: false, private_lead_enabled: false, private_profile_enabled: false
  })
  channelAccountApi.updateAccount.mockResolvedValue({})
  wrapper = mount(TelegramAccount, {
    attachTo: document.body,
    global: { plugins: [createPinia(), ElementPlus, i18n], stubs: { AgentBindingDialog: true } }
  })
  return settleBody()
})

afterEach(() => {
  wrapper?.unmount()
  document.body.replaceChildren()
})

describe('Telegram 机器人账号', () => {
  it('策略按钮按关联渠道账号打开并保存回复策略', async () => {
    const policy = wrapper.get('[data-testid="telegram-policy-9"]')
    expect(policy.attributes('disabled')).toBeUndefined()
    await policy.trigger('click')
    await settleBody()
    expect(channelAccountApi.getAccount).toHaveBeenCalledExactlyOnceWith(68)
    await vi.waitFor(() => expect(document.body.querySelector('[data-testid="account-save"]')).toBeTruthy())
    document.body.querySelector('[data-testid="account-save"]').click()
    await vi.waitFor(() => expect(channelAccountApi.updateAccount).toHaveBeenCalledWith(68, expect.objectContaining({
      name: '通知Bot', channel_id: 31, status: 1, auto_reply_agent_id: 41
    })))
  })

  it('未关联渠道账号时禁用策略按钮', async () => {
    listAccounts.mockResolvedValue({ list: [{ ...account, channel_account_id: 0 }] })
    wrapper.unmount()
    wrapper = mount(TelegramAccount, {
      attachTo: document.body,
      global: { plugins: [createPinia(), ElementPlus, i18n], stubs: { AgentBindingDialog: true } }
    })
    await settleBody()
    expect(wrapper.get('[data-testid="telegram-policy-9"]').attributes('disabled')).toBeDefined()
  })
})
