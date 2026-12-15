import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage, ElMessageBox } from 'element-plus'
import { settle } from './settle-helper'

const api = vi.hoisted(() => ({ list: vi.fn(), decide: vi.fn() }))

vi.mock('@/api/customer360.js', async () => {
  const actual = await vi.importActual('@/api/customer360.js')
  return { ...actual, listTagSuggestions: api.list, decideTagSuggestion: api.decide }
})

import ProfileTagSuggestions from '@/components/ProfileTagSuggestions.vue'
import i18n from '@/i18n'

let wrapper

const suggestion = {
  id: 12,
  name: '游泳课程意向',
  category: 'interest',
  trigger_hub_id: 103,
  evidence_hub_ids: [103],
  created_at: '2026-12-15T10:00:00Z',
  status: 'pending'
}

const listResult = () => ({
  list: [suggestion],
  total: 1,
  vocabulary_version: 3,
  vocabulary: [{ name: '游泳意向', category: 'interest' }]
})

function button(label) {
  return wrapper.findAll('button').find(candidate => candidate.text().trim() === i18n.global.t(`profileTagSuggestions.${label}`))
}

async function mountSuggestions() {
  wrapper = mount(ProfileTagSuggestions, {
    props: { accounts: [{ id: 41, name: 'QQ 客服' }, { id: 42, name: '企业微信' }] },
    global: { plugins: [ElementPlus, i18n] },
    attachTo: document.body
  })
  await settle(wrapper)
}

beforeEach(() => {
  api.list.mockReset().mockResolvedValue(listResult())
  api.decide.mockReset().mockResolvedValue({ status: 'decided' })
  vi.spyOn(ElMessageBox, 'prompt').mockResolvedValue({ value: '游泳意向' })
  vi.spyOn(ElMessageBox, 'confirm').mockResolvedValue()
})

afterEach(() => {
  wrapper?.unmount()
  wrapper = null
  ElMessage.closeAll()
  vi.restoreAllMocks()
})

describe('画像标签建议审核', () => {
  it('映射建议并携带所选账号和当前词表版本', async () => {
    await mountSuggestions()
    await button('map').trigger('click')
    await settle(wrapper)

    expect(api.decide).toHaveBeenCalledWith(41, 12, expect.objectContaining({
      action: 'map',
      tag: '游泳意向',
      vocabulary_version: 3,
      request_id: expect.any(String)
    }))
  })

  it('创建规范词后刷新待审核队列', async () => {
    await mountSuggestions()
    await button('create').trigger('click')
    await settle(wrapper)

    expect(api.decide).toHaveBeenCalledWith(41, 12, expect.objectContaining({ action: 'create', tag: '游泳意向' }))
    expect(api.list).toHaveBeenCalledTimes(2)
  })

  it('拒绝建议而不创建标签', async () => {
    await mountSuggestions()
    await button('reject').trigger('click')
    await settle(wrapper)

    expect(api.decide).toHaveBeenCalledWith(41, 12, expect.objectContaining({ action: 'reject', tag: '' }))
  })

  it('重复提交失败时沿用同一请求 ID', async () => {
    api.decide.mockRejectedValueOnce(new Error('temporary failure'))
    await mountSuggestions()
    await button('create').trigger('click')
    await settle(wrapper)
    await button('create').trigger('click')
    await settle(wrapper)

    const firstRequestID = api.decide.mock.calls[0][2].request_id
    expect(api.decide.mock.calls[1][2].request_id).toBe(firstRequestID)
  })

  it('账号在确认框打开期间切换后不提交旧账号建议', async () => {
    let resolvePrompt
    ElMessageBox.prompt.mockReturnValueOnce(new Promise(resolve => { resolvePrompt = resolve }))
    await mountSuggestions()
    await button('create').trigger('click')
    await wrapper.setProps({ accounts: [{ id: 42, name: '企业微信' }] })
    await settle(wrapper)
    resolvePrompt({ value: '游泳意向' })
    await settle(wrapper)

    expect(api.decide).not.toHaveBeenCalled()
  })

  it('词表冲突后刷新服务端建议', async () => {
    api.decide.mockRejectedValueOnce(Object.assign(new Error('conflict'), { status: 409 }))
    await mountSuggestions()
    await button('reject').trigger('click')
    await settle(wrapper)

    expect(api.list).toHaveBeenCalledTimes(2)
  })
})
