import { afterEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage, ElProgress } from 'element-plus'
import PushCenter from '@/views/geo/PushCenter.vue'
import { settle } from './settle-helper'

const http = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }))
vi.mock('@/utils/request', () => ({ http }))

const quota = {
  google: { registered: true, used: 50, remain: 50 },
  indexnow: { registered: true, used: 11, remain: -1 }
}
const url = 'https://news.example.test/first'
const googleSuccess = { platform: 'google', url, success_count: 1, fail_count: 0 }
const indexFailure = { platform: 'indexnow', url, success_count: 0, fail_count: 1 }
let wrapper

async function openCenter(status = quota) {
  http.get.mockResolvedValue(status)
  wrapper = mount(PushCenter, { global: { plugins: [ElementPlus] } })
  await settle(wrapper)
  await wrapper.get('textarea').setValue(url)
}

async function select(platform) {
  await wrapper.get(`input[type="checkbox"][value="${platform}"]`).setValue(true)
}

async function submit() {
  await wrapper.get('.el-button--primary').trigger('click')
  await settle(wrapper)
}

afterEach(() => {
  wrapper?.unmount()
  ElMessage.closeAll()
  vi.resetAllMocks()
})

describe('手动推送', () => {
  it('只列已注册平台，按真实用量展示进度且不预选', async () => {
    await openCenter()
    expect(wrapper.getComponent(ElProgress).props('percentage')).toBe(50)
    expect(wrapper.text()).toContain('已用 50')
    expect(wrapper.text()).toContain('无限额')
    expect(wrapper.find('input[value="baidu"]').exists()).toBe(false)
    await submit()
    expect(http.post).not.toHaveBeenCalled()
  })

  it('配额失败可以重读，不能当作无限额', async () => {
    http.get.mockResolvedValueOnce({ error: 'provider details' })
    await openCenter()
    expect(wrapper.text()).toContain('配额读取失败')
    expect(wrapper.text()).not.toContain('无限额')
    await wrapper.get('button').trigger('click')
    await settle(wrapper)
    expect(wrapper.text()).toContain('已用 50')
  })

  it('拒绝超额、格式错误和超过两千个地址的批次', async () => {
    await openCenter({ google: { registered: true, used: 4, remain: 1 }, indexnow: quota.indexnow })
    await select('google')
    await wrapper.get('textarea').setValue(`${url}\n${url}/2`)
    await submit()
    expect(http.post).not.toHaveBeenCalled()
    await wrapper.get('input[value="google"]').setValue(false)
    await select('indexnow')
    await wrapper.get('textarea').setValue('file:///example')
    await submit()
    await wrapper.get('textarea').setValue(Array.from({ length: 2001 }, (_, n) => `${url}/${n}`).join('\n'))
    await submit()
    expect(http.post).not.toHaveBeenCalled()
  })

  it('去重提交，等待回执期间阻止重复操作', async () => {
    let finish
    http.post.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    await openCenter()
    await select('google')
    await wrapper.get('textarea').setValue(`${url}\n ${url} `)
    await submit()
    await submit()
    expect(http.post).toHaveBeenCalledExactlyOnceWith('/api/geo/push/urls', { platforms: ['google'], urls: [url] })
    finish({ records: [googleSuccess] })
    await settle(wrapper)
    expect(wrapper.text()).toContain('已受理')
    expect(wrapper.get('textarea').element.value).toBe('')
  })

  it('部分失败后重读配额，只重试失败平台的单个 URL', async () => {
    http.post.mockRejectedValueOnce({ response: { status: 503, data: { data: { records: [googleSuccess, indexFailure] } } } })
    await openCenter()
    await select('google')
    await select('indexnow')
    await submit()
    expect(http.get).toHaveBeenCalledTimes(2)
    expect(wrapper.text()).toContain('已受理')
    expect(wrapper.text()).toContain('失败')
    await submit()
    expect(http.post).toHaveBeenCalledTimes(1)
    http.post.mockResolvedValueOnce({ records: [{ ...googleSuccess, platform: 'indexnow' }] })
    await wrapper.get('.push-results button').trigger('click')
    await settle(wrapper)
    expect(http.post).toHaveBeenLastCalledWith('/api/geo/push/urls', { urls: [url], platforms: ['indexnow'] })
    expect(wrapper.find('.push-results button').exists()).toBe(false)
    expect(wrapper.get('.push-results').text()).toContain('google')
  })

  it.each([[], [googleSuccess, googleSuccess], [{ ...googleSuccess, url: 'other' }], [{ ...googleSuccess, fail_count: 1 }]])('缺失、重复、错配或矛盾的回执不支持重试 %#', async (...args) => {
    http.post.mockResolvedValue({ records: args })
    await openCenter()
    await select('google')
    await submit()
    expect(wrapper.text()).toContain('结果待核实')
    expect(wrapper.text()).toContain(url)
    expect(wrapper.find('.push-results button').exists()).toBe(false)
  })

  it('百度批次只返回部分成功数量时不能猜测具体受理地址', async () => {
    await openCenter({ baidu: quota.google })
    await select('baidu')
    await wrapper.get('textarea').setValue(`${url}\n${url}/2`)
    http.post.mockRejectedValueOnce({ response: { status: 503, data: { data: { records: [
      { ...googleSuccess, platform: 'baidu' }, { ...indexFailure, platform: 'baidu', url: `${url}/2` }
    ] } } } })
    await submit()
    expect(wrapper.text()).toContain('结果待核实')
    expect(wrapper.text()).not.toContain('已受理')
    expect(wrapper.find('.push-results button').exists()).toBe(false)
  })
})
