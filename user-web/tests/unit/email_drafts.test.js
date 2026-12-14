import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createRequire } from 'node:module'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage } from 'element-plus'
import Drafts from '@/views/email/Drafts.vue'
import { settle } from './settle-helper'

const { ElForm, ElFormItem } = createRequire(import.meta.url)('element-plus')
const http = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), put: vi.fn(), delete: vi.fn() }))
vi.mock('@/utils/request', () => ({ http }))
vi.mock('@/i18n', () => ({ default: { global: { t: key => key } } }))

const firstDraft = { id: 'a', subject: '详情甲', content: '<b>正文甲</b>', attachments: ['a.pdf'] }
const secondDraft = { id: 'b', subject: '详情乙', content: '<p>正文乙</p>', attachments: ['b.pdf'] }
const draftsPath = '/api/email/drafts'
const originalUrl = location.href
let wrapper

beforeEach(async () => {
  vi.resetAllMocks()
  http.get.mockImplementation(async path => {
    if (path === '/api/email/smtp') return { list: [{ id: 7, username: 'smtp@example.test' }] }
    if (path === draftsPath) return { list: [{ id: 'a', subject: '列表甲' }, { id: 'b', subject: '列表乙' }] }
    if (path === `${draftsPath}/a`) return firstDraft
    if (path === `${draftsPath}/b`) return secondDraft
    throw new Error(path)
  })
  vi.spyOn(ElMessage, 'success').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'error').mockImplementation(() => {})
  document.queryCommandState = vi.fn(() => false)
  document.execCommand = vi.fn()
  history.replaceState(null, '', '/email/drafts?source=regression')
  wrapper = mount(Drafts, {
    attachTo: document.body,
    global: {
      plugins: [ElementPlus],
      mocks: { $t: key => key },
      stubs: {
        ElForm,
        ElFormItem,
        ElIconEdit: true,
        ElIconPlus: true,
        ElSelect: {
          props: ['modelValue'],
          template: '<select :value="modelValue" @change="$emit(\'update:modelValue\', $event.target.value)"><slot /></select>'
        },
        ElOption: { props: ['label', 'value'], template: '<option :value="value">{{ label }}</option>' }
      }
    }
  })
  await settle(wrapper)
})

afterEach(() => {
  wrapper?.unmount()
  document.body.replaceChildren()
  delete document.queryCommandState
  delete document.execCommand
  history.replaceState(null, '', originalUrl)
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

const visibleDialogs = () => wrapper.findAll('.el-dialog').filter(dialog => dialog.isVisible())

function dialog() {
  const dialogs = visibleDialogs()
  expect(dialogs).toHaveLength(1)
  return dialogs[0]
}

function rowAction(subject, label) {
  const row = wrapper.findAll('.el-table__row').find(item => item.text().includes(subject))
  return row.findAll('button').find(button => button.text() === label)
}

async function createDraft() {
  await wrapper.get('.drafts-header .el-button--primary').trigger('click')
  await settle(wrapper)
}

async function enterBody() {
  const editor = dialog().get('.editor-content')
  editor.element.innerHTML = '<p>新正文</p>'
  await editor.trigger('input')
  return editor
}

describe('邮件草稿表单', () => {
  it('输入正文再加粗只执行编辑命令，工具栏没有提交按钮', async () => {
    await createDraft()
    const editor = await enterBody()
    const submitted = vi.fn(event => event.preventDefault())
    dialog().get('form').element.addEventListener('submit', submitted)
    const bold = dialog().get('button[title="加粗"]')
    const press = new MouseEvent('mousedown', { bubbles: true, cancelable: true })
    bold.element.dispatchEvent(press)
    await bold.trigger('click')
    await settle(wrapper)

    expect(document.execCommand).toHaveBeenCalledExactlyOnceWith('bold', false, null)
    expect(submitted).not.toHaveBeenCalled()
    expect(press.defaultPrevented).toBe(true)
    expect(dialog().find('.editor-toolbar button:not([type="button"])').exists()).toBe(false)
    expect(editor.element.innerHTML).toBe('<p>新正文</p>')
    expect(location.search).toBe('?source=regression')
    expect(http.post).not.toHaveBeenCalled()
  })

  it.each(['新建草稿', '发送'])('%s 阻止原生表单提交，取消再开时不残留错误', async action => {
    vi.stubGlobal('ASYNC_VALIDATOR_NO_WARNING', true)
    const open = async () => {
      if (action === '新建草稿') return createDraft()
      await rowAction('列表甲', '发送').trigger('click')
      await settle(wrapper)
    }
    await open()
    const submit = new Event('submit', { bubbles: true, cancelable: true })
    dialog().get('form').element.dispatchEvent(submit)
    expect.soft(submit.defaultPrevented).toBe(true)
    await dialog().get('.el-dialog__footer .el-button--primary').trigger('click')
    await settle(wrapper)
    expect(dialog().findAll('.el-form-item.is-error')).toHaveLength(2)
    await dialog().get('.el-dialog__footer button:not(.el-button--primary)').trigger('click')
    await open()
    expect(dialog().find('.el-form-item.is-error').exists()).toBe(false)
    expect(http.post).not.toHaveBeenCalled()
  })

  it('新建期间迟到的编辑详情不能覆盖正文或改变保存目标', async () => {
    const previous = Promise.withResolvers()
    http.get.mockReturnValueOnce(previous.promise)
    await rowAction('列表甲', '编辑').trigger('click')
    await createDraft()
    await dialog().get('input').setValue('新主题')
    await enterBody()
    previous.resolve(firstDraft)
    await settle(wrapper)
    expect(dialog().get('input').element.value).toBe('新主题')
    const save = dialog().get('.dialog-footer .el-button--primary').element
    save.click()
    await settle(wrapper)
    expect(http.post).toHaveBeenCalledExactlyOnceWith(draftsPath, { id: '', subject: '新主题', content: '<p>新正文</p>' })
    expect(http.put).not.toHaveBeenCalled()
    expect(visibleDialogs()).toHaveLength(0)
  })

  it('新建时连续点击保存只创建一份草稿', async () => {
    await createDraft()
    await dialog().get('input').setValue('新主题')
    await enterBody()
    const save = dialog().get('.dialog-footer .el-button--primary').element
    save.click()
    save.click()
    await settle(wrapper)
    expect(http.post).toHaveBeenCalledTimes(1)
    expect(ElMessage.success).toHaveBeenCalledExactlyOnceWith('草稿创建成功')
  })

  it('先编辑甲再编辑乙，保存乙时保留附件并锁住重复点击和编辑', async () => {
    const previous = Promise.withResolvers()
    const saving = Promise.withResolvers()
    http.get.mockReturnValueOnce(previous.promise)
    http.put.mockReturnValue(saving.promise)
    await rowAction('列表甲', '编辑').trigger('click')
    await rowAction('列表乙', '编辑').trigger('click')
    await settle(wrapper)
    previous.resolve(firstDraft)
    await settle(wrapper)
    expect(dialog().get('input').element.value).toBe(secondDraft.subject)
    expect(dialog().get('.editor-content').element.innerHTML).toBe(secondDraft.content)
    const save = dialog().get('.dialog-footer .el-button--primary').element
    save.click()
    save.click()
    await settle(wrapper)
    expect(http.put).toHaveBeenCalledExactlyOnceWith(`${draftsPath}/b`, secondDraft)
    expect(dialog().get('.editor-content').attributes('contenteditable')).toBe('false')
    expect(dialog().get('button[title="加粗"]').element.disabled).toBe(true)
    expect(save.disabled).toBe(true)
    saving.resolve()
    await settle(wrapper)
    expect(visibleDialogs()).toHaveLength(0)
    expect(ElMessage.success).toHaveBeenCalledExactlyOnceWith('草稿更新成功')
  })

  it('编辑请求晚于发送详情时只显示发送弹窗，连点只提交最新内容一次', async () => {
    const previous = Promise.withResolvers()
    const sending = Promise.withResolvers()
    http.get.mockReturnValueOnce(previous.promise)
    http.post.mockReturnValue(sending.promise)
    await rowAction('列表甲', '编辑').trigger('click')
    await rowAction('列表乙', '发送').trigger('click')
    await settle(wrapper)
    previous.resolve(firstDraft)
    await settle(wrapper)
    expect(dialog().get('input[disabled]').element.value).toBe(secondDraft.subject)
    expect(dialog().text()).toContain('b.pdf')
    await dialog().get('input[placeholder^="收件人"]').setValue('one@example.test; two@example.test')
    await dialog().get('select').setValue('7')
    const send = dialog().get('.el-dialog__footer .el-button--primary').element
    send.click()
    send.click()
    await settle(wrapper)
    expect(http.post).toHaveBeenCalledExactlyOnceWith('/api/email/send', {
      draftId: 'b', subject: secondDraft.subject, content: secondDraft.content, attachments: secondDraft.attachments,
      to: 'one@example.test,two@example.test', smtpId: '7', immediateSend: true
    })
    expect(send.disabled).toBe(true)
    expect(ElMessage.success).not.toHaveBeenCalled()
    sending.resolve()
    await settle(wrapper)
    expect(visibleDialogs()).toHaveLength(0)
    expect(ElMessage.success).toHaveBeenCalledExactlyOnceWith('已提交发送，投递结果以服务端日志为准')
  })

  it('发送甲的旧请求失败不能影响后来打开的乙，双击发送按钮不会触发行编辑', async () => {
    const previous = Promise.withResolvers()
    http.get.mockReturnValueOnce(previous.promise)
    const send = rowAction('列表甲', '发送')
    await send.trigger('click')
    await send.trigger('dblclick')
    await settle(wrapper)
    expect(http.get.mock.calls.filter(([path]) => path === `${draftsPath}/a`)).toHaveLength(1)
    expect(visibleDialogs()).toHaveLength(0)
    await rowAction('列表乙', '发送').trigger('click')
    await settle(wrapper)
    previous.reject(new Error('甲详情超时'))
    await settle(wrapper)
    expect(dialog().get('input[disabled]').element.value).toBe(secondDraft.subject)
    expect(ElMessage.error).not.toHaveBeenCalled()
    expect(http.post).not.toHaveBeenCalled()
  })

  it('提交失败后保留收件人和发件账号，校验期间连点只发送一次', async () => {
    const failure = new Error('提交失败')
    const failedRequest = vi.spyOn(console, 'error').mockImplementation(() => {})
    http.post.mockRejectedValueOnce(failure)
    await rowAction('列表乙', '发送').trigger('click')
    await settle(wrapper)
    const recipient = dialog().get('input[placeholder^="收件人"]')
    await recipient.setValue('one@example.test')
    await dialog().get('select').setValue('7')
    const send = dialog().get('.el-dialog__footer .el-button--primary').element
    send.click()
    send.click()
    await settle(wrapper)
    expect(http.post).toHaveBeenCalledTimes(1)
    expect(failedRequest).toHaveBeenCalledWith('发送邮件失败:', failure)
    expect(ElMessage.error).toHaveBeenCalledExactlyOnceWith('发送邮件失败')
    expect(recipient.element.value).toBe('one@example.test')
    expect(dialog().get('select').element.value).toBe('7')
    expect(send.disabled).toBe(false)
  })

  it.each(['编辑', '发送'])('%s 收到不属于当前草稿的详情时不打开弹窗', async action => {
    http.get.mockResolvedValueOnce(secondDraft)
    await rowAction('列表甲', action).trigger('click')
    await settle(wrapper)
    expect(visibleDialogs()).toHaveLength(0)
    expect(ElMessage.error).toHaveBeenCalledExactlyOnceWith('获取草稿详情失败')
    expect(http.post).not.toHaveBeenCalled()
    expect(http.put).not.toHaveBeenCalled()
  })
})
