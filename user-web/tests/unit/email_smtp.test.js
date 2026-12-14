import { createRequire } from 'node:module'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage, ElMessageBox } from 'element-plus'
import Smtp from '@/views/email/Smtp.vue'
import i18n from '@/i18n'
import { markUserReported } from '@/utils/errorReporting'
import { settle, settleBody } from './settle-helper'

const { ElForm, ElFormItem } = createRequire(import.meta.url)('element-plus')
const http = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), put: vi.fn(), delete: vi.fn() }))
vi.mock('@/utils/request', () => ({ http }))

const sender = { name: '销售', server: 'smtp.example.test', username: 'sales@example.test', port: 465, limit: 50 }
const senderRow = { id: 'sender-1', ...sender }
let wrapper
let previousLocale

beforeEach(() => {
  vi.resetAllMocks()
  previousLocale = i18n.global.locale.value
  i18n.global.locale.value = 'zh'
  http.get.mockResolvedValue({ list: [senderRow], total: 1 })
  http.post.mockResolvedValue(senderRow)
  http.put.mockResolvedValue(null)
})

afterEach(() => {
  wrapper?.unmount()
  ElMessage.closeAll()
  vi.restoreAllMocks()
  document.body.replaceChildren()
  i18n.global.locale.value = previousLocale
})

async function mountPage() {
  wrapper = mount(Smtp, {
    attachTo: document.body,
    global: { plugins: [ElementPlus, i18n], stubs: { ElForm, ElFormItem } }
  })
  await settle(wrapper)
}

async function openCreate() {
  await wrapper.get('.toolbar button').trigger('click')
  await settleBody()
}

async function openEdit() {
  await wrapper.get('tbody tr:first-child button:first-child').trigger('click')
  await settleBody()
}

async function cancel() {
  await wrapper.get('.el-dialog__footer button:first-child').trigger('click')
  await settleBody()
}

function field(prop) {
  return wrapper.findAllComponents({ name: 'ElFormItem' }).find(item => item.props('prop') === prop)
}

async function fillSender() {
  await field('name').get('input').setValue(sender.name)
  await field('server').get('input').setValue(sender.server)
  await field('username').get('input').setValue(sender.username)
}

async function submit() {
  await wrapper.get('.el-dialog__footer .el-button--primary').trigger('click')
  await settleBody()
}

describe('SMTP 发件账号', () => {
  it('端口 65536、上限 -1、空密码一起提示错误，不发起保存', async () => {
    await mountPage()
    await openCreate()
    await fillSender()
    await field('port').get('input').setValue('65536')
    await field('limit').get('input').setValue('-1')
    await submit()

    await vi.waitFor(() => {
      expect(wrapper.findAll('.el-form-item__error').map(item => item.text())).toEqual([
        '请输入 1 到 65535 之间的整数', '请输入密码', '请输入 1 到 9007199254740991 之间的整数'
      ])
    })
    expect(http.post).not.toHaveBeenCalled()
  })

  it('取消后重新新增，清空旧错误和输入，恢复默认上限', async () => {
    await mountPage()
    await openCreate()
    await fillSender()
    await field('port').get('input').setValue('65536')
    await field('limit').get('input').setValue('-1')
    await submit()
    await vi.waitFor(() => expect(field('password').text()).toContain('请输入密码'))
    await cancel()
    await openCreate()

    expect(wrapper.findAll('.el-form-item__error')).toHaveLength(0)
    expect(wrapper.findAll('.el-dialog input').map(input => input.element.value)).toEqual(['', '', '', '', '', '50'])
  })

  it.each([
    ['', ''], [' ', ' '], ['0', '0'], ['-1', '-1'], ['1.5', '2.5'], ['1e2', '3e1'], ['65536', '9007199254740992']
  ])('拒绝无效端口 %j 和每日上限 %j，校验前不转换输入', async (port, limit) => {
    await mountPage()
    await openEdit()
    await field('port').get('input').setValue(port)
    await field('limit').get('input').setValue(limit)
    await submit()

    expect(field('port').classes()).toContain('is-error')
    expect(field('limit').classes()).toContain('is-error')
    expect(field('limit').get('input').element.value).toBe(limit)
    expect(http.put).not.toHaveBeenCalled()
  })

  it('拒绝全空白名称、地址、用户名和密码', async () => {
    await mountPage()
    await openCreate()
    await field('name').get('input').setValue('   ')
    await field('server').get('input').setValue(' ')
    await field('port').get('input').setValue('465')
    await field('username').get('input').setValue('　')
    await field('password').get('input').setValue(' ')
    await submit()
    expect(wrapper.findAll('.el-form-item.is-error')).toHaveLength(4)
    expect(http.post).not.toHaveBeenCalled()
  })

  it('新增提交规范化的文本和数字，原样保留有效密码，连续确认仅创建一次', async () => {
    const pending = Promise.withResolvers()
    http.post.mockReturnValueOnce(pending.promise)
    await mountPage()
    await openCreate()
    await field('name').get('input').setValue(` ${sender.name} `)
    await field('server').get('input').setValue(` ${sender.server} `)
    await field('username').get('input').setValue(` ${sender.username} `)
    await field('port').get('input').setValue('65535')
    await field('limit').get('input').setValue(String(Number.MAX_SAFE_INTEGER))
    await field('password').get('input').setValue(' new value ')
    const confirm = wrapper.get('.el-dialog__footer .el-button--primary')
    await Promise.all([confirm.trigger('click'), confirm.trigger('click')])
    await settleBody()
    expect(confirm.classes()).toContain('is-loading')
    expect(wrapper.get('.el-dialog__footer button:first-child').element.disabled).toBe(true)
    expect(wrapper.find('.el-dialog__headerbtn').exists()).toBe(false)
    expect(http.post).toHaveBeenCalledTimes(1)
    pending.resolve(senderRow)
    await settleBody()
    expect(http.post).toHaveBeenCalledExactlyOnceWith('/api/email/smtp', {
      ...sender, port: 65535, limit: Number.MAX_SAFE_INTEGER, password: ' new value '
    })
    expect(http.get).toHaveBeenCalledTimes(2)
    expect(http.put).not.toHaveBeenCalled()
    await openCreate()
    expect(field('password').get('input').element.value).toBe('')
  })

  it('取消新增后编辑不沿用密码，留空时只向路径指定的账号提交可编辑字段', async () => {
    await mountPage()
    await openCreate()
    await field('password').get('input').setValue('discarded')
    await cancel()
    await openEdit()
    const password = field('password').get('input')
    expect(password.element.value).toBe('')
    expect(password.attributes('type')).toBe('password')
    expect(password.attributes('placeholder')).toContain('留空')
    await field('port').get('input').setValue('1')
    await field('limit').get('input').setValue('1')
    await submit()
    expect(http.put).toHaveBeenCalledExactlyOnceWith('/api/email/smtp/sender-1', { ...sender, port: 1, limit: 1 })
    expect(http.post).not.toHaveBeenCalled()
  })

  it('屏蔽列表意外附带的密码，编辑拒绝全空白，只提交本次输入的新密码', async () => {
    http.get.mockResolvedValue({ list: [{ ...senderRow, password: 'unexpected', extra: 123 }], total: 1 })
    await mountPage()
    expect(wrapper.get('.el-table').text()).not.toContain('unexpected')
    await openEdit()
    const password = field('password').get('input')
    expect(password.element.value).toBe('')
    await password.setValue('   ')
    await submit()
    expect(field('password').classes()).toContain('is-error')
    expect(http.put).not.toHaveBeenCalled()
    await password.setValue(' changed ')
    await submit()
    expect(http.put).toHaveBeenCalledExactlyOnceWith('/api/email/smtp/sender-1', { ...sender, password: ' changed ' })
  })

  it('保存失败保留输入并允许重试，已提示的请求错误不重复弹出', async () => {
    const errorMessage = vi.spyOn(ElMessage, 'error')
    http.put.mockRejectedValueOnce(markUserReported(new Error('rejected')))
    await mountPage()
    await openEdit()
    await field('name').get('input').setValue('更名')
    await submit()
    expect(wrapper.get('.el-dialog').isVisible()).toBe(true)
    expect(field('name').get('input').element.value).toBe('更名')
    expect(errorMessage).not.toHaveBeenCalled()
    expect(http.get).toHaveBeenCalledTimes(1)
    await submit()
    expect(http.put).toHaveBeenCalledTimes(2)
    expect(http.get).toHaveBeenCalledTimes(2)
  })

  it('读取失败与无效列表显示可重试提示，重试成功后可编辑，英文提示留空保留密码', async () => {
    i18n.global.locale.value = 'en'
    http.get.mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce({ list: null })
    await mountPage()
    expect(http.get).toHaveBeenCalledExactlyOnceWith('/api/email/smtp')
    expect(wrapper.get('[role="alert"]').text()).toContain('Failed to load sender accounts')
    expect(wrapper.find('.el-table').exists()).toBe(false)
    await wrapper.get('[role="alert"] button').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('[role="alert"]').text()).toContain('Failed to load sender accounts')
    await wrapper.get('[role="alert"] button').trigger('click')
    await settle(wrapper)
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    await openEdit()
    expect(field('password').get('input').attributes('placeholder')).toContain('Leave blank')
  })

  it('编辑成功后刷新失败，隐藏旧列表，重试只重新读取', async () => {
    await mountPage()
    await openEdit()
    await field('name').get('input').setValue('已更名')
    http.get.mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValueOnce({ list: [{ ...senderRow, name: '已更名' }], total: 1 })
    await submit()
    expect(wrapper.find('.el-form').exists()).toBe(false)
    expect(wrapper.find('.el-table').exists()).toBe(false)
    expect(wrapper.get('[role="alert"]').text()).toContain('加载发件账号失败')
    await wrapper.get('[role="alert"] button').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('tbody').text()).toContain('已更名')
    expect(http.put).toHaveBeenCalledTimes(1)
  })

  it('删除确认期间防重复，取消后可重新确认并刷新列表', async () => {
    const pending = Promise.withResolvers()
    const confirm = vi.spyOn(ElMessageBox, 'confirm').mockReturnValueOnce(pending.promise).mockResolvedValue('confirm')
    await mountPage()
    const remove = wrapper.get('tbody .el-button--danger')
    await remove.trigger('click')
    await remove.trigger('click')
    expect(confirm).toHaveBeenCalledTimes(1)
    pending.reject('cancel')
    await settle(wrapper)
    expect(http.delete).not.toHaveBeenCalled()
    http.get.mockResolvedValueOnce({ list: [], total: 0 })
    await remove.trigger('click')
    await settle(wrapper)
    expect(http.delete).toHaveBeenCalledExactlyOnceWith('/api/email/smtp/sender-1')
    expect(wrapper.find('tbody .el-button--danger').exists()).toBe(false)
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
  })
})
