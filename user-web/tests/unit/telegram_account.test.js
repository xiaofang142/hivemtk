import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import ElementPlus from 'element-plus'
import i18n from '@/i18n'
import TelegramAccount from '@/views/telegram/account.vue'
import { listAccounts } from '@/api/telegram'
import { settleBody } from './settle-helper'

const routerPush = vi.hoisted(() => vi.fn())
vi.mock('vue-router', () => ({ useRouter: () => ({ push: routerPush }) }))
vi.mock('@/api/telegram', () => ({
  listAccounts: vi.fn(), createAccount: vi.fn(), updateAccount: vi.fn(),
  deleteAccount: vi.fn(), registerWebhook: vi.fn(), testSend: vi.fn()
}))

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
  it('策略按钮跳转到关联渠道账号的完整配置页', async () => {
    const policy = wrapper.get('[data-testid="telegram-policy-9"]')
    expect(policy.attributes('disabled')).toBeUndefined()
    await policy.trigger('click')
    await settleBody()
    expect(routerPush).toHaveBeenCalledExactlyOnceWith({
      path: '/channels/accounts',
      query: { channel_account_id: '68' }
    })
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
