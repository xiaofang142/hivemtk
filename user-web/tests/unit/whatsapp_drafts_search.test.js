import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { useUserStore } from '@/stores/user'
import ElementPlus from 'element-plus'
import i18n from '@/i18n'
import { http } from '@/utils/request'
import WhatsappDrafts from '@/views/whatsapp/WhatsappDrafts.vue'
import { settle } from './settle-helper'

vi.mock('@/utils/request', () => ({ http: { get: vi.fn() } }))

let wrapper
const titleInput = () => wrapper.get('.search-form input')
const draftsPath = '/api/whatsapp/drafts'

beforeEach(async () => {
  http.get.mockReset().mockImplementation(async (_url, { params }) => ({
    list: [{ id: params.page, title: `${params.title || '全部'}-${params.page}` }],
    total: 31
  }))
  const pinia = createPinia()
  useUserStore(pinia).setUserInfo({ id: 'alice', tenant_id: 2, role: 'admin' })
  wrapper = mount(WhatsappDrafts, { attachTo: document.body, global: { plugins: [pinia, ElementPlus, i18n] } })
  await settle(wrapper)
  http.get.mockClear()
})

afterEach(() => wrapper.unmount())

async function click(selector) {
  await wrapper.get(selector).trigger('click')
  await settle(wrapper)
}

function expectSingleQuery(title, page, pageSize = 10) {
  expect(http.get).toHaveBeenCalledExactlyOnceWith(draftsPath, { params: { title, page, page_size: pageSize } })
  expect(wrapper.get('.el-table__row').text()).toContain(`${title || '全部'}-${page}`)
  http.get.mockClear()
}

describe('WhatsApp 草稿箱标题查询', () => {
  it('回车阻止原生表单跳转，保留标题并且只查询一次第一页', async () => {
    await click('.pagination .btn-next')
    expectSingleQuery('', 2)
    await titleInput().setValue('audit265')
    await titleInput().trigger('keydown.enter')
    const submit = new Event('submit', { bubbles: true, cancelable: true })
    wrapper.get('form.search-form').element.dispatchEvent(submit)
    await titleInput().trigger('keyup.enter')
    await settle(wrapper)
    expect(submit.defaultPrevented).toBe(true)
    expect(titleInput().element.value).toBe('audit265')
    expectSingleQuery('audit265', 1)
  })

  it('点击搜索回到首页，翻页沿用已提交的标题，清除后立即恢复首页', async () => {
    await click('.pagination .btn-next')
    expectSingleQuery('', 2)
    await titleInput().setValue('audit265')
    await click('.search-form button')
    expectSingleQuery('audit265', 1)
    await titleInput().setValue('尚未提交')
    await click('.pagination .btn-next')
    expectSingleQuery('audit265', 2)
    await wrapper.get('.search-form .el-input').trigger('mouseenter')
    await click('.search-form .el-input__clear')
    expect(titleInput().element.value).toBe('')
    expectSingleQuery('', 1)
  })

  it('更改每页条数时保留查询条件，只加载一次新首页', async () => {
    await titleInput().setValue('audit265')
    await click('.search-form button')
    expectSingleQuery('audit265', 1)
    await click('.pagination .btn-next')
    expectSingleQuery('audit265', 2)
    wrapper.getComponent({ name: 'ElSelect' }).vm.$emit('change', 20)
    await settle(wrapper)
    expectSingleQuery('audit265', 1, 20)
  })

  it('清除后忽略迟到的标题查询结果', async () => {
    const previous = Promise.withResolvers()
    http.get.mockReturnValueOnce(previous.promise)
    await titleInput().setValue('audit265')
    await click('.search-form button')
    await wrapper.get('.search-form .el-input').trigger('mouseenter')
    await click('.search-form .el-input__clear')
    previous.resolve({ list: [{ id: 2, title: '过期结果' }], total: 1 })
    await settle(wrapper)
    expect(http.get).toHaveBeenCalledTimes(2)
    expect(wrapper.get('.el-table__row').text()).toContain('全部-1')
    expect(wrapper.get('.el-pagination__total').text()).toContain('31')
  })
})
