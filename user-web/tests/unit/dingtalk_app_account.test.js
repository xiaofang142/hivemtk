import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createRequire } from 'node:module'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage, ElMessageBox } from 'element-plus'
import i18n from '@/i18n'
import { http } from '@/utils/request'
import { markUserReported } from '@/utils/errorReporting'
import DingtalkAppAccount from '@/views/dingtalkApp/DingtalkAppAccount.vue'
import { settle } from './settle-helper'

vi.mock('@/utils/request', () => ({
  http: { get: vi.fn(), post: vi.fn(), put: vi.fn(), delete: vi.fn() }
}))

const { ElForm, ElFormItem } = createRequire(import.meta.url)('element-plus')
const accountsPath = '/api/dingtalk-app/accounts'
const account = id => ({
  id, account_name: `应用 ${id}`, app_key: `key-${id}`, agent_id: `agent-${id}`,
  inbound_enabled: true, ai_agent_id: '', status: 1,
  app_secret: 'stored-secret', token: 'stored-token', aes_key: 'stored-key'
})
let wrapper

beforeEach(() => {
  vi.resetAllMocks()
  i18n.global.locale.value = 'zh'
  vi.spyOn(ElMessage, 'success').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'error').mockImplementation(() => {})
  vi.spyOn(ElMessageBox, 'confirm').mockResolvedValue('confirm')
})

afterEach(() => {
  wrapper?.unmount()
  vi.restoreAllMocks()
  document.body.replaceChildren()
})

async function openAccounts(count = 2) {
  http.get.mockResolvedValue(Array.from({ length: count }, (_, index) => account(count - index)))
  wrapper = mount(DingtalkAppAccount, {
    attachTo: document.body,
    global: {
      plugins: [ElementPlus, i18n],
      stubs: { ElForm, ElFormItem, AgentBindingDialog: true, EntityLabel: true, EntitySelect: true }
    }
  })
  await settle(wrapper)
}

const rows = () => wrapper.findAll('.el-table__row')
const dialog = () => wrapper.get('[role="dialog"]')
const field = prop => wrapper.findAllComponents(ElFormItem).find(item => item.props('prop') === prop).get('input')

async function click(selector) {
  await wrapper.get(selector).trigger('click')
  await settle(wrapper)
}

async function rowAction(index, label) {
  const button = rows()[index].findAll('button').find(button => button.text() === label)
  expect(button, label).toBeDefined()
  await button.trigger('click')
  await settle(wrapper)
}

const create = () => click('.card-header .el-button--primary')
const save = () => click('.el-dialog__footer .el-button--primary')

describe('钉钉应用账号列表', () => {
  it('将倒序数组按每页十条展示，翻页不重新请求列表', async () => {
    await openAccounts(11)
    expect(rows()).toHaveLength(10)
    expect(rows()[0].text()).toContain('key-11')
    expect(wrapper.get('.el-pagination__total').text()).toContain('11')
    await click('.pager .btn-next')
    expect(rows()).toHaveLength(1)
    expect(rows()[0].text()).toContain('key-1')
    expect(http.get).toHaveBeenCalledTimes(1)
    expect(http.get).toHaveBeenCalledWith(accountsPath, undefined)
  })

  it('末页最后一条删除后刷新回到有效页', async () => {
    await openAccounts(11)
    await click('.pager .btn-next')
    http.get.mockResolvedValueOnce(Array.from({ length: 10 }, (_, index) => account(11 - index)))
    await rowAction(0, '删除')
    expect(http.delete).toHaveBeenCalledWith(`${accountsPath}/1`)
    expect(rows()).toHaveLength(10)
    expect(rows()[0].text()).toContain('key-11')
    expect(wrapper.find('.pager').exists()).toBe(false)
  })

  it('删除请求在途时不能再编辑或重复删除该行，删除失败可重新操作', async () => {
    await openAccounts(1)
    const pending = Promise.withResolvers()
    http.delete.mockReturnValueOnce(pending.promise)
    await rowAction(0, '删除')
    await rowAction(0, '编辑')
    await rowAction(0, '删除')
    expect(http.get).toHaveBeenCalledTimes(1)
    expect(http.delete).toHaveBeenCalledTimes(1)
    pending.reject(markUserReported(new Error('offline')))
    await settle(wrapper)
    http.get.mockResolvedValueOnce(account(1))
    await rowAction(0, '编辑')
    expect(field('account_name').element.value).toBe('应用 1')
  })

  it('删除后的刷新失败不保留旧行，已提示的错误不重复弹出，可重试恢复', async () => {
    await openAccounts(1)
    http.get.mockRejectedValueOnce(markUserReported(new Error('offline'))).mockResolvedValueOnce([account(3)])
    await rowAction(0, '删除')
    expect(rows()).toHaveLength(0)
    expect(wrapper.get('.el-table__empty-text').text()).toContain('加载失败')
    expect(ElMessage.error).not.toHaveBeenCalled()
    await click('.el-table__empty-text button')
    expect(rows()[0].text()).toContain('key-3')
  })

  it('旧列表晚到不能覆盖新增后的账号', async () => {
    const previous = Promise.withResolvers()
    http.get.mockReturnValueOnce(previous.promise)
    await openAccounts(1)
    await create()
    await field('account_name').setValue('应用 1')
    await field('app_key').setValue('key-1')
    await field('app_secret').setValue('new-secret')
    await save()
    previous.resolve([])
    await settle(wrapper)
    expect(rows()).toHaveLength(1)
    expect(rows()[0].text()).toContain('key-1')
  })
})

describe('钉钉应用账号草稿', () => {
  it('新增拦截纯空白名称、AppKey 和 AppSecret，取消后清空校验和开关', async () => {
    await openAccounts(0)
    await create()
    await field('account_name').setValue('  ')
    await field('app_key').setValue('  ')
    await field('app_secret').setValue('  ')
    await click('.el-dialog .el-switch')
    await save()
    expect(http.post).not.toHaveBeenCalled()
    await vi.waitFor(() => expect(dialog().findAll('.el-form-item__error')).toHaveLength(3))
    await click('.el-dialog__footer button:first-child')
    await create()
    expect(field('account_name').element.value).toBe('')
    expect(dialog().get('[role="switch"]').attributes('aria-checked')).toBe('false')
    expect(dialog().find('.el-form-item.is-error').exists()).toBe(false)
    await vi.waitFor(() => expect(dialog().find('.el-form-item__error').exists()).toBe(false))
  })

  it('新增时去掉首尾空白，按字符串发送智能体 ID，提交期间防止重复保存并在成功后回首页', async () => {
    await openAccounts(11)
    await click('.pager .btn-next')
    await create()
    await field('account_name').setValue('  应用 12 ')
    await field('app_key').setValue(' key-12 ')
    await field('app_secret').setValue(' new-secret ')
    wrapper.getComponent({ name: 'EntitySelect' }).vm.$emit('update:modelValue', 42)
    const pending = Promise.withResolvers()
    http.post.mockReturnValueOnce(pending.promise)
    http.get.mockResolvedValueOnce(Array.from({ length: 12 }, (_, index) => account(12 - index)))
    await save()
    await save()
    expect(http.post).toHaveBeenCalledTimes(1)
    expect(http.post).toHaveBeenCalledWith(accountsPath, expect.objectContaining({
      account_name: '应用 12', app_key: 'key-12', app_secret: 'new-secret', inbound_enabled: false, ai_agent_id: '42'
    }))
    expect(dialog().get('.el-dialog__footer button:first-child').element.disabled).toBe(true)
    pending.resolve(account(12))
    await settle(wrapper)
    expect(rows()[0].text()).toContain('key-12')
    expect(wrapper.get('.el-pager .is-active').text()).toBe('1')
  })

  it('编辑可核对已有配置，名称和 AppKey 仍必填，未改或留空的密钥不回传', async () => {
    await openAccounts(1)
    http.get.mockResolvedValueOnce(account(1))
    await rowAction(0, '编辑')
    expect(field('app_secret').element.value).toBe('stored-secret')
    expect(field('token').element.value).toBe('stored-token')
    expect(field('aes_key').element.value).toBe('stored-key')
    expect(field('app_secret').attributes('placeholder')).toContain('留空')
    await field('app_secret').setValue('')
    await field('account_name').setValue('   ')
    await field('app_key').setValue('')
    await save()
    expect(http.put).not.toHaveBeenCalled()
    await vi.waitFor(() => expect(dialog().findAll('.el-form-item__error')).toHaveLength(2))
    await field('account_name').setValue(' 新名称 ')
    await field('app_key').setValue('key-1')
    await field('token').setValue('  ')
    await click('.el-dialog .el-switch')
    await save()
    expect(http.put).toHaveBeenCalledWith(`${accountsPath}/1`, {
      account_name: '新名称', app_key: 'key-1', agent_id: 'agent-1', inbound_enabled: false, ai_agent_id: ''
    })
  })

  it('编辑只提交主动替换的密钥，保存失败保留草稿并允许重试', async () => {
    await openAccounts(1)
    http.get.mockResolvedValueOnce(account(1))
    await rowAction(0, '编辑')
    await field('app_secret').setValue(' replacement ')
    http.put.mockRejectedValueOnce(markUserReported(new Error('offline')))
    await save()
    expect(field('app_secret').element.value.trim()).toBe('replacement')
    expect(ElMessage.success).not.toHaveBeenCalled()
    expect(ElMessage.error).not.toHaveBeenCalled()
    await save()
    expect(http.put).toHaveBeenCalledTimes(2)
    expect(http.put.mock.lastCall[1].app_secret).toBe('replacement')
    expect(http.put.mock.lastCall[1]).not.toHaveProperty('token')
    expect(http.put.mock.lastCall[1]).not.toHaveProperty('aes_key')
  })

  it('旧详情晚到不能把新建草稿变成更新或覆盖输入', async () => {
    await openAccounts()
    const previous = Promise.withResolvers()
    http.get.mockReturnValueOnce(previous.promise)
    await rowAction(0, '编辑')
    await create()
    await field('account_name').setValue('新账号')
    previous.resolve(account(2))
    await settle(wrapper)
    expect(field('account_name').element.value).toBe('新账号')
    expect(dialog().text()).toContain('新增钉钉应用账号')
  })

  it('两条编辑请求逆序完成时只更新最后选择的账号', async () => {
    await openAccounts()
    const previous = Promise.withResolvers()
    http.get.mockReturnValueOnce(previous.promise).mockResolvedValueOnce(account(1))
    await rowAction(0, '编辑')
    await rowAction(1, '编辑')
    await field('account_name').setValue('当前草稿')
    previous.resolve(account(2))
    await settle(wrapper)
    expect(field('account_name').element.value).toBe('当前草稿')
    await save()
    expect(http.put).toHaveBeenCalledWith(`${accountsPath}/1`, expect.objectContaining({ account_name: '当前草稿' }))
  })

  it('详情 ID 与选择不符时拒绝打开编辑框', async () => {
    await openAccounts()
    http.get.mockResolvedValueOnce(account(1))
    await rowAction(0, '编辑')
    expect(wrapper.find('.el-form').exists()).toBe(false)
    expect(ElMessage.error).toHaveBeenCalledTimes(1)
  })

  it('切页后旧详情不能打开编辑框，过期失败不再弹错', async () => {
    await openAccounts(11)
    const first = Promise.withResolvers()
    const second = Promise.withResolvers()
    http.get.mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise)
    await rowAction(0, '编辑')
    await rowAction(1, '编辑')
    await click('.pager .btn-next')
    first.reject(new Error('older request'))
    second.resolve(account(10))
    await settle(wrapper)
    expect(wrapper.find('.el-form').exists()).toBe(false)
    expect(ElMessage.error).not.toHaveBeenCalled()
  })

  it('英文界面提示新增所需字段，编辑不要求重新输入 AppSecret', async () => {
    i18n.global.locale.value = 'en'
    await openAccounts(1)
    await create()
    await save()
    await vi.waitFor(() => expect(dialog().find('.el-form-item__error').text()).toContain('account name'))
    await click('.el-dialog__footer button:first-child')
    http.get.mockResolvedValueOnce({ ...account(1), app_secret: '' })
    await rowAction(0, 'Edit')
    expect(field('app_secret').attributes('placeholder')).toContain('blank')
    await save()
    expect(http.put).toHaveBeenCalledTimes(1)
    expect(http.put.mock.lastCall[1]).not.toHaveProperty('app_secret')
  })
})
