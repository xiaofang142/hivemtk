import { afterEach, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElForm } from 'element-plus'
import { settle } from './settle-helper'
import CrawlerSources from '@/views/KnowledgeWorkspace/CrawlerSources.vue'
import { kbCrawlerApi } from '@/api/kbCrawler'

vi.mock('@/api/knowledgeBase', () => ({ listKBs: async () => ({ list: [{ id: 5, name: 'FAQ' }] }) }))
vi.mock('@/api/kbCrawler', () => ({
  kbCrawlerApi: { listSources: async () => [], createSource: vi.fn() }
}))
vi.mock('@/i18n', () => ({ default: { global: { t: key => key } } }))

let wrapper
afterEach(() => wrapper?.unmount())

it('取消后再次新建爬取源时清空地址和知识库并恢复默认抓取参数', async () => {
  wrapper = mount(CrawlerSources, {
    global: { plugins: [ElementPlus], mocks: { $t: key => key } }
  })
  await settle(wrapper)
  const openDraft = async () => {
    await wrapper.get('.toolbar-right .el-button--primary').trigger('click')
    await settle(wrapper)
    return wrapper.getComponent(ElForm).props('model')
  }
  const draft = await openDraft()
  const defaults = { ...draft }
  Object.assign(draft, {
    kb_id: 5, source_type: 'sitemap', start_url: 'https://example.com/sitemap.xml',
    include_patterns: 'https://example.com/docs/', max_pages: 2000, interval_hours: 720, qa_split_enabled: false
  })
  await settle(wrapper)
  expect(wrapper.get('.el-dialog input[placeholder="https://example.com/sitemap.xml"]').element.value).toBe(draft.start_url)
  await wrapper.get('.el-dialog__footer button:first-child').trigger('click')
  await settle(wrapper)
  expect(await openDraft()).toEqual(defaults)
  expect(kbCrawlerApi.createSource).not.toHaveBeenCalled()
})
