import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import i18n from '@/i18n'
import Embed from '@/views/chat/embed/Index.vue'
import chatApi from '@/api/chatPublic'
import { settle } from './settle-helper'

vi.mock('@/api/chatPublic', () => ({ default: {
  getAvailableAgents: vi.fn(), openSession: vi.fn(), getRecentClosedSessions: vi.fn(), getMessages: vi.fn(), closeSession: vi.fn()
} }))

let wrapper
let router
async function openPage(path) {
  router = createRouter({ history: createMemoryHistory(), routes: [
    { path: '/chat/embed/default', component: Embed },
    { path: '/chat/embed/:channel_ref', component: Embed }
  ] })
  await router.push(path)
  wrapper = mount(Embed, { global: { plugins: [router, i18n] } })
  await settle(wrapper)
}

beforeEach(() => {
  vi.resetAllMocks()
  i18n.global.locale.value = 'zh'
  chatApi.getRecentClosedSessions.mockResolvedValue({ list: [] })
  chatApi.getAvailableAgents.mockResolvedValue({ data: { available: 1 } })
  chatApi.openSession.mockResolvedValue({ session: { session_id: 'sample' }, visitor_token: 'synthetic' })
  chatApi.getMessages.mockResolvedValue({ list: [] })
})
afterEach(() => wrapper?.unmount())

describe('访客窗口连接与草稿', () => {
  it('未配置渠道时不创建会话且禁用附件和发送', async () => {
    await openPage('/chat/embed/default')
    expect(chatApi.openSession).not.toHaveBeenCalled()
    expect(chatApi.getRecentClosedSessions).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('缺少渠道识别码')
    expect(wrapper.get('.attach').element.disabled).toBe(true)
    await wrapper.get('textarea').setValue('草稿')
    await wrapper.get('textarea').trigger('keydown.enter')
    expect(wrapper.get('textarea').element.value).toBe('草稿')
    expect(wrapper.get('.send').element.disabled).toBe(true)
  })

  it('失败重试只显示一次错误，恢复后保留未发草稿', async () => {
    const unavailable = { response: { data: { message: '渠道不可用' } } }
    chatApi.getAvailableAgents.mockRejectedValueOnce(unavailable).mockRejectedValueOnce(unavailable)
    await openPage('/chat/embed/sample')
    await wrapper.get('textarea').setValue('草稿')
    await wrapper.get('.error-banner button').trigger('click')
    await settle(wrapper)
    expect(wrapper.text().match(/渠道不可用/g)).toHaveLength(1)
    await wrapper.get('.error-banner button').trigger('click')
    await settle(wrapper)
    expect(wrapper.text()).not.toContain('渠道不可用')
    expect(wrapper.get('textarea').element.value).toBe('草稿')
    expect(wrapper.get('.send').element.disabled).toBe(false)
  })

  it('关闭后可以重开，切换路由也能重新显示对应渠道', async () => {
    await openPage('/chat/embed/north?welcome=北站')
    await wrapper.get('.close-btn').trigger('click')
    await settle(wrapper)
    expect(wrapper.text()).toContain('会话已结束')
    await wrapper.get('.closed-container button').trigger('click')
    await settle(wrapper)
    expect(wrapper.text()).toContain('北站')
    await wrapper.get('.close-btn').trigger('click')
    await settle(wrapper)
    await router.push('/chat/embed/south?welcome=南站')
    await settle(wrapper)
    expect(wrapper.text()).toContain('南站')
    expect(wrapper.text()).not.toContain('北站')
  })

  it('等待坐席时关闭窗口不再发起后续请求', async () => {
    const pending = Promise.withResolvers()
    chatApi.getAvailableAgents.mockReturnValueOnce(pending.promise)
    await openPage('/chat/embed/north')
    await wrapper.get('.close-btn').trigger('click')
    await settle(wrapper)
    pending.resolve({ data: { available: 2 } })
    await settle(wrapper)
    expect(chatApi.openSession).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('会话已结束')
  })

  it('响应缺少会话信息时提示重试，保留草稿', async () => {
    chatApi.openSession.mockResolvedValueOnce({ data: {} })
    await openPage('/chat/embed/north')
    await wrapper.get('textarea').setValue('草稿')
    expect(wrapper.get('.error-banner').text()).toContain('重试')
    expect(wrapper.get('.send').element.disabled).toBe(true)
    expect(wrapper.get('.attach').element.disabled).toBe(true)
    expect(chatApi.getMessages).not.toHaveBeenCalled()
  })
})
