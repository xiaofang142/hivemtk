import { afterEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import { createPinia } from 'pinia'
import i18n from '@/i18n'
import ReplyGroupGrants from '@/components/ReplyGroupGrants.vue'
import * as replyAuthorizationApi from '@/api/replyAuthorization'
import { settle } from './settle-helper.js'

vi.mock('@/api/replyAuthorization', () => ({
  listReplyGroupGrants: vi.fn(),
  createReplyGroupGrant: vi.fn(),
  revokeReplyGroupGrant: vi.fn()
}))

describe('ReplyGroupGrants', () => {
  afterEach(() => vi.clearAllMocks())

  it('sends stable group identity and configured reply scope', async () => {
    replyAuthorizationApi.listReplyGroupGrants.mockResolvedValue({ list: [] })
    replyAuthorizationApi.createReplyGroupGrant.mockResolvedValue({ id: 9, version: 1 })
    const wrapper = mount(ReplyGroupGrants, {
      props: { accountId: 12, groupCode: 'douyin', agentId: 45 },
      global: { plugins: [createPinia(), ElementPlus, i18n] }
    })
    await wrapper.get('[data-testid="reply-grant-group-id"]').setValue('group-stable-1')
    await wrapper.get('[data-testid="reply-grant-topics"]').setValue('部署\n服务')
    await wrapper.get('[data-testid="reply-grant-help-expressions"]').setValue('怎么查\n报错')
    await wrapper.get('[data-testid="reply-grant-exclusions"]').setValue('早安\n闲聊')
    await wrapper.get('[data-testid="reply-grant-save"]').trigger('click')
    expect(replyAuthorizationApi.createReplyGroupGrant).toHaveBeenCalledWith(12, {
      group_code: 'douyin',
      group_id: 'group-stable-1',
      agent_id: 45,
      topics: ['部署', '服务'],
      help_expressions: ['怎么查', '报错'],
      exclusions: ['早安', '闲聊']
    })
  })

  it('revokes only the selected active group grant', async () => {
    replyAuthorizationApi.listReplyGroupGrants.mockResolvedValue({ list: [
      { id: 27, group_id: 'group-stable-2', group_name: '客服群', agent_id: 45, version: 4, current: true, topics: ['部署'], help_expressions: ['怎么查'], exclusions: ['早安'] }
    ] })
    replyAuthorizationApi.revokeReplyGroupGrant.mockResolvedValue({})
    const wrapper = mount(ReplyGroupGrants, {
      props: { accountId: 12, groupCode: 'douyin', agentId: 45 },
      global: { plugins: [createPinia(), ElementPlus, i18n] }
    })
    await settle(wrapper)
    await wrapper.get('[data-testid="reply-grant-revoke-27"]').trigger('click')
    expect(replyAuthorizationApi.revokeReplyGroupGrant).toHaveBeenCalledWith(12, 27)
  })
})
