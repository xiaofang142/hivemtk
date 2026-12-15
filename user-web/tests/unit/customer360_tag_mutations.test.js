import { beforeEach, describe, expect, it, vi } from 'vitest'

const http = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn(), post: vi.fn(), delete: vi.fn() }))
vi.mock('@/utils/request', () => ({ http }))

import { addCustomerTag, removeCustomerTag } from '@/api/customer360.js'

let persistedTags

beforeEach(() => {
  vi.resetAllMocks()
  persistedTags = ['待跟进', '已联系']
  http.get.mockImplementation(async () => ({ tags: [...persistedTags] }))
  http.put.mockImplementation(async (_path, { tags }) => {
    persistedTags = [...tags]
    return { tags: [...persistedTags] }
  })
  http.post.mockImplementation(async (_path, { tag }) => {
    persistedTags = [...new Set([...persistedTags, tag])]
    return { tags: [...persistedTags] }
  })
  http.delete.mockImplementation(async path => {
    const tag = decodeURIComponent(path.split('/').at(-1))
    persistedTags = persistedTags.filter(value => value !== tag)
    return { tags: [...persistedTags] }
  })
})

describe('客户标签增量写入', () => {
  it('撤销指定来源筛选参数不进入标签路径', async () => {
    await removeCustomerTag('customer-a', 'VIP & A', 'profile')
    expect(http.delete).toHaveBeenCalledWith('/api/customer/customer-a/tags/VIP%20%26%20A?source=profile')
  })

  it('并发移除不同标签时两个删除都持久化', async () => {
    await Promise.all([
      removeCustomerTag('customer-a', '待跟进'),
      removeCustomerTag('customer-a', '已联系')
    ])

    expect(persistedTags).toEqual([])
    expect(http.get).not.toHaveBeenCalled()
    expect(http.put).not.toHaveBeenCalled()
  })

  it('同时增删标签不覆盖另一操作，并编码客户与标签路径', async () => {
    await Promise.all([
      addCustomerTag('customer/a ?', ' 关注/产品 '),
      removeCustomerTag('customer/a ?', '待跟进')
    ])

    expect(persistedTags).toEqual(['已联系', ' 关注/产品 '])
    expect(http.post).toHaveBeenCalledWith('/api/customer/customer%2Fa%20%3F/tags', { tag: ' 关注/产品 ' })
    expect(http.delete).toHaveBeenCalledWith('/api/customer/customer%2Fa%20%3F/tags/%E5%BE%85%E8%B7%9F%E8%BF%9B')
  })

  it('删除包含斜线的标签保持一个路径参数并返回服务端规范化结果', async () => {
    http.delete.mockResolvedValueOnce({ user_id: 'customer-a', tags: ['服务端标签'] })

    await expect(removeCustomerTag('customer-a', '关注/产品')).resolves.toEqual({ user_id: 'customer-a', tags: ['服务端标签'] })
    expect(http.delete).toHaveBeenCalledWith('/api/customer/customer-a/tags/%E5%85%B3%E6%B3%A8%2F%E4%BA%A7%E5%93%81')
  })

  it('权限拒绝直接向调用方传播，不能回退为整集合覆盖', async () => {
    const forbidden = new Error('无权修改客户标签')
    http.post.mockRejectedValueOnce(forbidden)

    await expect(addCustomerTag('customer-a', '新标签')).rejects.toBe(forbidden)
    expect(http.get).not.toHaveBeenCalled()
    expect(http.put).not.toHaveBeenCalled()
  })
})
