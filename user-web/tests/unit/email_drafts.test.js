import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createRequire } from 'node:module'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage } from 'element-plus'
import { createPinia } from 'pinia'
import { useUserStore } from '@/stores/user'
import { markUserReported } from '@/utils/errorReporting'
import Drafts from '@/views/email/Drafts.vue'
import { compileEmail, createBlock } from '@/views/email/editorBlocks'
import { settle } from './settle-helper'

const { ElForm, ElFormItem } = createRequire(import.meta.url)('element-plus')
const http = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), put: vi.fn(), delete: vi.fn() }))
vi.mock('@/utils/request', () => ({ http }))
vi.mock('@/i18n', () => ({ default: { global: { t: key => key } } }))

const firstDraft = { id: 'a', subject: '详情甲', content: '<b>正文甲</b>', attachments: ['a.pdf'] }
const secondDraft = { id: 'b', subject: '详情乙', content: '<p>正文乙</p>', attachments: ['b.pdf'] }
const draftsPath = '/api/email/drafts'
const sendReceipt = { id: '83d39b01-c411-40d5-bd61-0d3699e83dee', to: 'one+tag@example.test', subject: secondDraft.subject, status: 0 }
const originalUrl = location.href
let wrapper
let user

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
  const pinia = createPinia()
  user = useUserStore(pinia)
  user.userInfo.role = 'admin'
  wrapper = mount(Drafts, {
    attachTo: document.body,
    global: {
      plugins: [ElementPlus, pinia],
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

async function prepareSend(recipient = sendReceipt.to) {
  await rowAction('列表乙', '发送').trigger('click')
  await settle(wrapper)
  await dialog().get('input:not([disabled])').setValue(recipient)
  await dialog().get('select').setValue('7')
  return dialog().get('.el-dialog__footer .el-button--primary').element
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
    await dialog().get('input:not([disabled])').setValue('  one+tag@example.test  ')
    await dialog().get('select').setValue('7')
    const send = dialog().get('.el-dialog__footer .el-button--primary').element
    send.click()
    send.click()
    await settle(wrapper)
    expect(http.post).toHaveBeenCalledExactlyOnceWith('/api/email/send', {
      draftId: 'b', subject: secondDraft.subject, content: secondDraft.content, attachments: secondDraft.attachments,
      to: 'one+tag@example.test', smtpId: '7', immediateSend: true
    })
    expect(send.disabled).toBe(true)
    expect(ElMessage.success).not.toHaveBeenCalled()
    sending.resolve(sendReceipt)
    await settle(wrapper)
    expect(visibleDialogs()).toHaveLength(0)
    expect(ElMessage.success).toHaveBeenCalledExactlyOnceWith('emailEditor.submitted')
    expect(rowAction('列表乙', '发送').element.disabled).toBe(true)
    expect(wrapper.text()).toContain('emailEditor.submitted')
    expect(wrapper.text()).not.toContain('emailEditor.sendUnknown')
    expect(rowAction('列表甲', '发送').element.disabled).toBe(false)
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

  it.each(['a@example.test,b@example.test', 'a@example.test; b@example.test', 'a@example.test b@example.test',
    'a@example.test，b@example.test', 'a@example.test,a@example.test', 'a@example.test;', 'A <a@example.test>',
    'a..b@example.test', 'a@example.test(comment)', `${'a'.repeat(65)}@example.test`])('单收件人表单拒绝 %s，改正后只发一个字符串', async invalid => {
    vi.stubGlobal('ASYNC_VALIDATOR_NO_WARNING', true)
    const send = await prepareSend(invalid)
    send.click()
    await settle(wrapper)
    expect(http.post).not.toHaveBeenCalled()
    expect(dialog().find('.el-form-item.is-error').exists()).toBe(true)
    const recipient = dialog().get('input:not([disabled])')
    expect(recipient.attributes('placeholder')).toBe('emailEditor.singleRecipient')
    await recipient.setValue(sendReceipt.to)
    http.post.mockResolvedValueOnce(sendReceipt)
    send.click()
    await settle(wrapper)
    expect(http.post).toHaveBeenCalledExactlyOnceWith('/api/email/send', expect.objectContaining({ to: sendReceipt.to }))
  })

  it('普通用户能编辑草稿，撤销管理员角色后也不能发送已打开的草稿', async () => {
    const send = await prepareSend()
    user.userInfo.role = 'staff'
    await settle(wrapper)
    send.click()
    await settle(wrapper)
    expect(http.post).not.toHaveBeenCalled()
    expect(send.disabled).toBe(true)
    await dialog().get('.el-dialog__footer button:not(.el-button--primary)').trigger('click')
    await settle(wrapper)
    expect(rowAction('列表甲', '发送').element.disabled).toBe(true)
    await rowAction('列表甲', '编辑').trigger('click')
    await settle(wrapper)
    expect(dialog().get('input').element.value).toBe(firstDraft.subject)
  })

  it('超时后保留核对提示，连点和重开均无法重发，其他草稿仍可用', async () => {
    const logged = vi.spyOn(console, 'error').mockImplementation(() => {})
    http.post.mockRejectedValueOnce(markUserReported(new Error('timeout')))
    const send = await prepareSend()
    send.click()
    send.click()
    await settle(wrapper)
    send.click()
    await settle(wrapper)
    expect(http.post).toHaveBeenCalledTimes(1)
    expect(logged).not.toHaveBeenCalled()
    expect(ElMessage.error).not.toHaveBeenCalled()
    expect(ElMessage.success).not.toHaveBeenCalled()
    expect(dialog().get('[role="alert"]').text()).toContain('emailEditor.sendUnknown')
    expect(dialog().findAll('input')[1].element.value).toBe(sendReceipt.to)
    expect(dialog().get('select').element.value).toBe('7')
    expect(send.disabled).toBe(true)
    await dialog().get('.el-dialog__footer button:not(.el-button--primary)').trigger('click')
    await settle(wrapper)
    expect(wrapper.text()).toContain('emailEditor.sendUnknown')
    const blocked = rowAction('列表乙', '发送')
    expect(blocked.element.disabled).toBe(true)
    await blocked.trigger('click')
    await settle(wrapper)
    expect(visibleDialogs()).toHaveLength(0)
    expect(http.get.mock.calls.filter(([path]) => path === `${draftsPath}/b`)).toHaveLength(1)
    await rowAction('列表甲', '发送').trigger('click')
    await settle(wrapper)
    expect(dialog().get('input:not([disabled])').element.value).toBe('')
    expect(dialog().find('[role="alert"]').exists()).toBe(false)
    expect(http.post).toHaveBeenCalledTimes(1)
  })

  it.each([
    ['无法确定是否入队的 400', () => Promise.reject(Object.assign(new Error('rejected'), { status: 400 }))],
    ['服务异常', () => Promise.reject(Object.assign(new Error('server error'), { status: 500 }))],
    ['无回执', () => undefined],
    ['非法编号', () => ({ ...sendReceipt, id: 'invalid' })],
    ['非字符串编号', () => ({ ...sendReceipt, id: [sendReceipt.id] })],
    ['其他收件人', () => ({ ...sendReceipt, to: 'other@example.test' })],
    ['其他主题', () => ({ ...sendReceipt, subject: '其他主题' })],
    ['未知状态', () => ({ ...sendReceipt, status: 99 })]
  ])('%s时不报成功且禁止再次提交', async (_scenario, response) => {
    vi.spyOn(console, 'error').mockImplementation(() => {})
    http.post.mockImplementationOnce(response)
    const send = await prepareSend()
    send.click()
    await settle(wrapper)
    expect(ElMessage.success).not.toHaveBeenCalled()
    expect(send.disabled).toBe(true)
    expect(dialog().text()).toContain('emailEditor.sendUnknown')
    send.click()
    await settle(wrapper)
    expect(http.post).toHaveBeenCalledTimes(1)
  })

  it('草稿缺少正文时先阻止正式请求，允许关闭弹窗编辑', async () => {
    http.get.mockResolvedValueOnce({ ...secondDraft, content: '' })
    const send = await prepareSend()
    send.click()
    await settle(wrapper)
    expect(http.post).not.toHaveBeenCalled()
    expect(ElMessage.error).toHaveBeenCalledWith('请输入邮件内容')
    expect(rowAction('列表乙', '发送').element.disabled).toBe(false)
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

function compiledDocument() {
  const translate = key => key
  return compileEmail([createBlock('divider', 1, translate)], translate)
}

async function editExisting(content, subject = firstDraft.subject) {
  http.get.mockResolvedValueOnce({ ...firstDraft, subject, content })
  await rowAction('列表甲', '编辑').trigger('click')
  await settle(wrapper)
}

async function saveExisting() {
  await dialog().get('.dialog-footer .el-button--primary').trigger('click')
  await settle(wrapper)
}

async function appendLineBreak() {
  const editor = dialog().get('.editor-content')
  editor.element.append(document.createElement('br'))
  await editor.trigger('input')
  await settle(wrapper)
}

describe('草稿文档往返', () => {
  it('只改标题时原封保留 MJML 编译结果与附件', async () => {
    const content = compiledDocument()
    await editExisting(content)
    await dialog().get('input').setValue('修订')
    await saveExisting()
    expect(http.put).toHaveBeenCalledExactlyOnceWith(`${draftsPath}/a`, { ...firstDraft, subject: '修订', content })
  })

  it('编辑正文后保留文档类型、文档头、响应式样式及正文属性，再开仍可编辑', async () => {
    const source = compiledDocument()
    const parse = html => new DOMParser().parseFromString(html, 'text/html')
    const original = parse(source)
    expect(original.head.textContent).toContain('@media')
    await editExisting(source)
    await appendLineBreak()
    await saveExisting()
    expect(http.put).toHaveBeenCalledTimes(1)
    const updated = http.put.mock.lastCall[1]
    const saved = parse(updated.content)
    expect(saved.doctype?.name).toBe('html')
    expect(saved.head.outerHTML).toBe(original.head.outerHTML)
    expect(saved.body.getAttribute('style')).toBe(original.body.getAttribute('style'))
    expect(saved.body.lastElementChild?.tagName).toBe('BR')
    expect(updated.attachments).toEqual(firstDraft.attachments)
    await editExisting(updated.content)
    await appendLineBreak()
    await saveExisting()
    const reopened = parse(http.put.mock.lastCall[1].content)
    expect(reopened.head.outerHTML).toBe(original.head.outerHTML)
    expect(reopened.body.querySelectorAll('br')).toHaveLength(2)
  })

  it('在隔离预览中反映最新正文和原始文档头，预览后保存相同内容并保留附件', async () => {
    const content = compiledDocument()
    await editExisting(content)
    expect.soft(dialog().text()).toContain('a.pdf')
    await dialog().get('button.draft-preview-toggle').trigger('click')
    await settle(wrapper)
    const frame = dialog().get('iframe')
    expect(frame.attributes('sandbox')).toBe('')
    expect(frame.attributes('referrerpolicy')).toBe('no-referrer')
    expect(frame.attributes('srcdoc')).toBe(content)
    await appendLineBreak()
    const preview = frame.attributes('srcdoc')
    expect(preview).toContain('@media')
    expect(preview).toContain('<br>')
    expect(dialog().find('.editor-content style').exists()).toBe(false)
    expect(http.post).not.toHaveBeenCalled()
    expect(http.put).not.toHaveBeenCalled()
    await saveExisting()
    expect(http.put).toHaveBeenCalledExactlyOnceWith(`${draftsPath}/a`, { ...firstDraft, content: preview })
    await createDraft()
    expect(dialog().find('iframe').exists()).toBe(false)
    expect(dialog().text()).not.toContain('a.pdf')
    expect(dialog().get('.editor-content').element.innerHTML).toBe('')
  })

  it('切换到片段草稿时前一个文档和迟到的详情不会污染正文或附件', async () => {
    const full = compiledDocument()
    await editExisting(full)
    await dialog().get('.dialog-footer button:not(.el-button--primary)').trigger('click')
    await settle(wrapper)
    const pending = Promise.withResolvers()
    http.get.mockReturnValueOnce(pending.promise)
    await rowAction('列表甲', '编辑').trigger('click')
    await rowAction('列表乙', '编辑').trigger('click')
    await settle(wrapper)
    pending.resolve({ ...firstDraft, content: full })
    await settle(wrapper)
    await appendLineBreak()
    await saveExisting()
    expect(http.put).toHaveBeenCalledExactlyOnceWith(`${draftsPath}/b`, { ...secondDraft, content: `${secondDraft.content}<br>` })
  })

  it('101 字符的既有主题可以再次保存', async () => {
    vi.stubGlobal('ASYNC_VALIDATOR_NO_WARNING', true)
    const subject = '甲'.repeat(101)
    await editExisting(firstDraft.content, subject)
    await saveExisting()
    expect(http.put).toHaveBeenCalledExactlyOnceWith(`${draftsPath}/a`, { ...firstDraft, subject })
  })

  it('发送表单拒绝超长旧主题并保持打开', async () => {
    http.get.mockResolvedValueOnce({ ...firstDraft, subject: '甲'.repeat(256) })
    await rowAction('列表甲', '发送').trigger('click')
    await settle(wrapper)
    await dialog().get('input:not([disabled])').setValue('one@example.test')
    await dialog().get('select').setValue('7')
    await dialog().get('.el-dialog__footer .el-button--primary').trigger('click')
    await settle(wrapper)
    expect(http.post).not.toHaveBeenCalled()
    expect(ElMessage.error).toHaveBeenCalledWith('emailEditor.subjectTooLong')
    expect(visibleDialogs()).toHaveLength(1)
  })

  it('主题去除首尾空白后接受 255 个 Unicode 码点，拒绝 256 个和空白', async () => {
    vi.stubGlobal('ASYNC_VALIDATOR_NO_WARNING', true)
    const limit = '甲'.repeat(254) + '🌱'
    await editExisting(firstDraft.content)
    const subject = dialog().get('input')
    await subject.setValue(`${limit}乙`)
    await saveExisting()
    expect(http.put).not.toHaveBeenCalled()
    await subject.setValue('   ')
    await saveExisting()
    expect(http.put).not.toHaveBeenCalled()
    await subject.setValue(`  ${limit}  `)
    await saveExisting()
    expect(http.put).toHaveBeenCalledExactlyOnceWith(`${draftsPath}/a`, { ...firstDraft, subject: limit })
  })
})
