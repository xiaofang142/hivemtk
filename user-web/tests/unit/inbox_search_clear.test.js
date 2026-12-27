import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElInput, ElOption, ElPagination, ElSelect } from 'element-plus'
import { settle } from './settle-helper'

const mocks = vi.hoisted(() => ({
  get: vi.fn((url, params) => Promise.resolve(url === '/api/inbox/conversations'
    ? {
        list: params.nickname || params.keyword ? [] : [
          { id: 'conv-search', customer_name: '搜索回归客户', group_code: 'web', status: 'open', unread_count: 0 }
        ],
        total: params.nickname || params.keyword ? 0 : 40
      }
    : {}))
}))

vi.mock('@/utils/request', () => ({ http: { get: mocks.get } }))
vi.mock('@/stores/user', () => ({ useUserStore: () => ({ userInfo: {} }) }))
vi.mock('@/stores/channelGroup', () => ({
  useChannelGroupStore: () => ({
    ensure: vi.fn(),
    ensureAll: vi.fn(),
    groups: [{ group_code: 'relay_a', name: '接入分组 A', enabled: true }],
    allGroups: [],
    options: [{ value: 'relay_a', label: '接入分组 A' }]
  })
}))
vi.mock('@/stores/channelCatalog', () => ({
  useChannelCatalogStore: () => ({
    ensure: vi.fn(),
    channels: [{ id: 1, code: 'relay_a', label: '接入分组 A' }],
    accountOptions: (platform) => platform
      ? [{ value: 12, label: '接入账号' }]
      : [{ value: 4, label: '客服账号' }, { value: 12, label: '接入账号' }],
    channelLabel: (value) => value,
    accountLabel: (value) => value
  })
}))

import List from '@/views/inbox/List.vue'
import i18n from '@/i18n'

let wrapper

beforeEach(async () => {
  vi.clearAllMocks()
  i18n.global.locale.value = 'zh'
  wrapper = mount(List, {
    global: {
      plugins: [ElementPlus, i18n],
      stubs: { EntityLabel: true }
    }
  })
  await settle(wrapper)
})

afterEach(() => wrapper?.unmount())

const listRequests = () => mocks.get.mock.calls.filter(([url]) => url === '/api/inbox/conversations')

async function expectClearRestoresFirstPage(placeholder, field) {
  const input = wrapper.findAllComponents(ElInput).find((item) => item.props('placeholder') === placeholder)
  expect(input).toBeTruthy()
  await input.find('input').setValue('no-matching-customer')
  await input.find('input').trigger('keyup.enter')
  await settle(wrapper)
  expect(listRequests().at(-1)[1][field]).toBe('no-matching-customer')
  expect(wrapper.findAll('.conv-item')).toHaveLength(0)

  wrapper.findAllComponents(ElPagination)[0].vm.$emit('current-change', 2)
  await settle(wrapper)
  expect(listRequests().at(-1)[1].page).toBe(2)

  const requestsBeforeClear = listRequests().length
  input.vm.$emit('update:modelValue', '')
  input.vm.$emit('clear')
  await settle(wrapper)

  expect(listRequests()).toHaveLength(requestsBeforeClear + 1)
  expect(listRequests().at(-1)[1]).toMatchObject({ page: 1, page_size: 20 })
  expect(listRequests().at(-1)[1][field]).toBeUndefined()
  expect(wrapper.findAll('.conv-item')).toHaveLength(1)
}

describe('收件箱搜索清除', () => {
  it.each(['切换', '清空'])('%s平台后首次查询就移除旧账号并保留会话类型', async (action) => {
    const [platform, account, conversationType] = wrapper.findAllComponents(ElSelect)
    const relayOption = platform.findComponent(ElOption)
    const clearing = action === '清空'
    if (clearing) {
      await relayOption.trigger('click')
      await settle(wrapper)
    }
    const group = conversationType.findAllComponents(ElOption).find(option => option.props('value') === 'group')
    await group.trigger('click')
    await settle(wrapper)
    await account.findComponent(ElOption).trigger('click')
    await settle(wrapper)
    await wrapper.get('.el-pagination .btn-next').trigger('click')
    await settle(wrapper)
    expect(listRequests().at(-1)[1]).toMatchObject({ page: 2, account_id: clearing ? 12 : 4, conversation_type: 'group' })
    mocks.get.mockClear()
    if (clearing) {
      await platform.trigger('mouseenter')
      await platform.get('.el-select__clear').trigger('click')
    } else {
      await relayOption.trigger('click')
    }
    await settle(wrapper)
    expect(listRequests()).toHaveLength(1)
    const params = listRequests()[0][1]
    expect(params).toMatchObject({ page: 1, conversation_type: 'group' })
    expect(params.group_code).toBe(clearing ? undefined : 'relay_a')
    expect(params).not.toHaveProperty('account_id')
  })

  it('旧账号的查询较迟返回时不覆盖新平台的会话和分页', async () => {
    const [platform, account] = wrapper.findAllComponents(ElSelect)
    let resolvePreviousAccount
    mocks.get.mockReturnValueOnce(new Promise(resolve => { resolvePreviousAccount = resolve }))
    await account.findComponent(ElOption).trigger('click')
    await settle(wrapper)
    expect(listRequests().at(-1)[1].account_id).toBe(4)
    await platform.findComponent(ElOption).trigger('click')
    await settle(wrapper)
    expect(listRequests().at(-1)[1].group_code).toBe('relay_a')
    resolvePreviousAccount({ list: [], total: 0 })
    await settle(wrapper)
    expect(wrapper.findAll('.conv-item')).toHaveLength(1)
    expect(wrapper.findComponent(ElPagination).props('total')).toBe(40)
  })

  it('清除昵称筛选后立即恢复第一页会话', async () => {
    await expectClearRestoresFirstPage('用户昵称/客户ID', 'nickname')
  })

  it('清除客户关键词后立即恢复第一页会话', async () => {
    await expectClearRestoresFirstPage('客户名/ID', 'keyword')
  })
})
