import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import ElementPlus, { ElMessage, ElSelect } from 'element-plus'
import Archive from '@/views/leads/Archive.vue'
import ChannelSelect from '@/components/ChannelSelect.vue'
import ChannelAccountSelect from '@/components/ChannelAccountSelect.vue'
import { leadsApi } from '@/api/leads'
import { settle } from './settle-helper'

vi.mock('@/api/leads', () => ({ leadsApi: { archiveClue: vi.fn().mockResolvedValue({}) } }))
vi.mock('@/api/channelAccount', () => ({ default: { listChannels: async () => [] } }))
vi.mock('@/api/channelCatalog', () => ({ default: { catalog: async () => ({
  channels: [{ id: 7, code: 'douyin', name: '抖音' }, { id: 8, code: 'kuaishou', name: '快手' }],
  accounts: [{ id: 41, channel_code: 'douyin', name: '测试账号' }]
}) } }))

let wrapper

async function selectValue(component, value) {
  wrapper.getComponent(component).getComponent(ElSelect).vm.$emit('update:modelValue', value)
  await settle(wrapper)
}

async function submitArchive() {
  await wrapper.get('button.el-button--primary').trigger('click')
  await settle(wrapper)
  expect(leadsApi.archiveClue).toHaveBeenCalledOnce()
  return leadsApi.archiveClue.mock.calls[0][0]
}

beforeEach(async () => {
  vi.clearAllMocks()
  wrapper = mount(Archive, { global: {
    plugins: [createPinia(), ElementPlus],
    stubs: { EntitySelect: true, EntityLabel: true }
  } })
  await settle(wrapper)
  await wrapper.get('input[placeholder="待归档线索ID"]').setValue('clue-1')
  await selectValue(ChannelSelect, 'douyin')
  await selectValue(ChannelAccountSelect, 41)
})

afterEach(() => {
  wrapper.unmount()
  ElMessage.closeAll()
})

describe('线索归档来源', () => {
  it('按字符串提交当前渠道的账号编号', async () => {
    expect(await submitArchive()).toMatchObject({ source_channel: 'douyin', source_account_id: '41' })
  })

  it('切换到没有账号的渠道时移除旧账号', async () => {
    await selectValue(ChannelSelect, 'kuaishou')
    expect(await submitArchive()).toMatchObject({ source_channel: 'kuaishou', source_account_id: '' })
    expect(wrapper.getComponent(ChannelAccountSelect).getComponent(ElSelect).props('modelValue')).toBeNull()
  })

  it('清除来源渠道后不再提交上一渠道的账号', async () => {
    await selectValue(ChannelSelect, undefined)
    expect(await submitArchive()).toMatchObject({ source_account_id: '' })
  })
})
