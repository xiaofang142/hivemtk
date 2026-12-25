import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage } from 'element-plus'
import { createPinia } from 'pinia'
import mjml2html from 'mjml-browser'
import { http } from '@/utils/request'
import { markUserReported } from '@/utils/errorReporting'
import i18n from '@/i18n'
import { useUserStore } from '@/stores/user'
import DragEditor from '@/views/email/DragEditor.vue'
import { settle, settleBody } from './settle-helper'

vi.mock('mjml-browser', async importOriginal => ({ default: vi.fn((await importOriginal()).default) }))
vi.mock('@/utils/request', () => ({ http: { post: vi.fn(), put: vi.fn() } }))

const fullDocument = '<!doctype html><html><head><style>body{color:red}</style></head><body><p>完整邮件</p><script>window.previewExecuted=true</script></body></html>'
const draftId = '58d3c525-0662-4392-bf22-ed48874661ee'
const draftsPath = '/api/email/drafts'
const testPath = '/api/email/test-send'

let wrapper
beforeEach(() => {
  vi.resetAllMocks()
  vi.spyOn(ElMessage, 'success').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'info').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'warning').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'error').mockImplementation(() => {})
  http.post.mockImplementation(async (path, payload) => path === testPath
    ? { sent: payload.to.length, failed: 0 } : { id: draftId, ...payload })
  i18n.global.locale.value = 'zh'
})
afterEach(() => {
  wrapper?.unmount()
  vi.restoreAllMocks()
  document.body.replaceChildren()
})

async function openEditor(role = 'admin') {
  const pinia = createPinia()
  useUserStore(pinia).userInfo.role = role
  wrapper = mount(DragEditor, { attachTo: document.body, global: { plugins: [ElementPlus, pinia, i18n] } })
  await settle(wrapper)
}

const blocks = () => wrapper.findAll('.canvas-block')
const field = (index, label) => blocks()[index].get(`[aria-label="${label}"]`)
const action = label => wrapper.findAll('button').find(button => button.text().includes(label))
const address = () => wrapper.get('input[aria-label="测试邮箱"]')

async function click(label) {
  const button = action(label)
  expect(button, label).toBeDefined()
  await button.trigger('click')
  await settle(wrapper)
}

async function add(label) {
  await wrapper.get(`[aria-label="添加${label}块"]`).trigger('click')
  await settle(wrapper)
}

async function addRecipient(email) {
  await address().setValue(email)
  await address().trigger('keyup.enter')
  await settle(wrapper)
}

async function prepareMessage() {
  await openEditor()
  await add('文本')
  await field(0, '正文').setValue('第一版')
  await wrapper.get('input[aria-label="主题"]').setValue('  本周动态  ')
  await addRecipient('test@example.test')
}

async function openPreview(label) {
  await openEditor()
  await add('文本')
  await field(0, '正文').setValue('完整邮件')
  mjml2html.mockReturnValue({ html: fullDocument, errors: [] })
  await click(label)
  await settleBody()
  return document.querySelector('.preview-frame')
}

describe('邮件预览隔离而不修改邮件载荷', () => {
  it.each(['桌面预览', '移动预览'])('%s使用没有脚本/同源/导航权限的独立文档', async label => {
    const frame = await openPreview(label)
    expect(frame?.tagName).toBe('IFRAME')
    expect(frame.getAttribute('sandbox')).toBe('')
    expect(frame.getAttribute('referrerpolicy')).toBe('no-referrer')
    expect(frame.getAttribute('title')).toBe('预览')
    expect(frame.getAttribute('srcdoc')).toBe(fullDocument)
    expect(frame.style.width).toBe(label === '移动预览' ? '375px' : '600px')
    expect(document.querySelector('.el-dialog script, .el-dialog style')).toBeNull()
    expect(http.post).not.toHaveBeenCalled()
  })

  it('预览隔离不改变保存的完整邮件HTML', async () => {
    await openPreview('桌面预览')
    expect(wrapper.text()).toContain('重新打开后只能编辑富文本')
    await click('保存')
    expect(http.post).toHaveBeenCalledExactlyOnceWith(draftsPath, {
      subject: '未命名拖拽模板', content: fullDocument,
    })
  })
})

describe('邮件内容块与真实 MJML 编译', () => {
  it('六种内容均可编辑并按顺序生成合法邮件，保留换行与变量，转义文字和属性', async () => {
    await openEditor()
    await add('文本')
    await field(0, '正文').setValue('你好 {{customer.name}}\n<活动> & 规则')
    await add('图片')
    await field(1, '图片地址').setValue('https://example.test/hero.png?a=1&b=2')
    await field(1, '替代文字').setValue('新品 "A"')
    await add('按钮')
    await field(2, '按钮文字').setValue('选择 <A>')
    await field(2, '按钮链接').setValue('https://example.test/go')
    await field(2, '按钮颜色').setValue('#125abc')
    await add('分割线')
    await field(3, '线条颜色').setValue('#aa5511')
    await field(3, '线条粗细').setValue('4')
    await add('社交')
    await field(4, '社交链接 1').setValue('https://example.test/wx')
    await field(4, '社交链接 2').setValue('https://example.test/wb')
    await add('优惠券')
    await field(5, '优惠码').setValue('NEW20')
    await field(5, '优惠金额').setValue('20')
    await field(5, '有效期').setValue('15 天')
    await click('保存')
    expect(http.post).toHaveBeenCalledTimes(1)
    expect(mjml2html.mock.lastCall[0]).toMatch(/<mj-body>\s*<mj-section>\s*<mj-column>\s*<mj-text>/)
    expect(mjml2html.mock.results[0].value.errors).toEqual([])
    const { content } = http.post.mock.lastCall[1]
    expect(content).toMatch(/你好 \{\{customer.name\}\}<br\s*\/>\s*&lt;活动&gt; &amp; 规则/)
    expect(content).toContain('hero.png?a=1&amp;b=2')
    expect(content).toContain('alt="新品 &quot;A&quot;"')
    expect(content).toContain('选择 &lt;A&gt;')
    expect(content).toContain('href="https://example.test/go"')
    expect(content).toContain('#125abc')
    expect(content).toContain('4px #aa5511')
    expect(content).toContain('href="https://example.test/wx"')
    expect(content).toContain('href="https://example.test/wb"')
    expect(content).toMatch(/NEW20.*20.*15 天/)
  })

  it('同类块按身份移动和删除，不串改相邻内容，键盘和拖入均可添加', async () => {
    await openEditor()
    await wrapper.get('[aria-label="添加文本块"]').trigger('keydown.enter')
    await field(0, '正文').setValue('甲的内容')
    await wrapper.get('.canvas').trigger('drop', { dataTransfer: { getData: () => 'text' } })
    await field(1, '正文').setValue('乙的内容')
    await add('文本')
    await field(2, '正文').setValue('丙的内容')
    await field(1, '上移').trigger('click')
    expect(field(0, '正文').element.value).toBe('乙的内容')
    expect(field(0, '上移').element.disabled).toBe(true)
    await field(1, '下移').trigger('click')
    expect(field(2, '正文').element.value).toBe('甲的内容')
    expect(field(2, '下移').element.disabled).toBe(true)
    await field(1, '删除').trigger('click')
    await click('保存')
    const { content } = http.post.mock.lastCall[1]
    expect(content).toMatch(/乙的内容[\s\S]*甲的内容/)
    expect(content).not.toContain('丙的内容')
  })

  it('无内容、非法链接和非法颜色阻止保存，修正后可预览', async () => {
    await openEditor()
    await click('保存')
    expect(http.post).not.toHaveBeenCalled()
    await add('按钮')
    await field(0, '按钮链接').setValue('invalid:link')
    await click('保存')
    expect(http.post).not.toHaveBeenCalled()
    await field(0, '按钮链接').setValue('mailto:help@example.test')
    await field(0, '按钮颜色').setValue('orange;')
    await click('保存')
    expect(http.post).not.toHaveBeenCalled()
    await field(0, '按钮颜色').setValue('#445566')
    await click('桌面预览')
    expect(wrapper.get('.preview-frame').attributes('srcdoc')).toContain('mailto:help@example.test')
  })

  it('中文和英文切换保持所有编辑字段与块类型可访问', async () => {
    await openEditor()
    expect(wrapper.get('[aria-label="添加文本块"]').exists()).toBe(true)
    i18n.global.locale.value = 'en'
    await settle(wrapper)
    await wrapper.get('[aria-label="Add Text block"]').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('[aria-label="Body text"]').exists()).toBe(true)
    expect(wrapper.get('.canvas-block [aria-label="Delete"]').exists()).toBe(true)
    expect(wrapper.text()).toContain('Subject and test email')
  })
})

describe('草稿与测试邮件', () => {
  it('拖拽保存和测试均按去除首尾空白后的 255 个 Unicode 码点校验', async () => {
    await openEditor()
    await add('分割线')
    await addRecipient('test@example.test')
    const subject = wrapper.get('input[aria-label="主题"]')
    const limit = '甲'.repeat(254) + '🌱'
    await subject.setValue(`${limit}乙`)
    await click('保存')
    await click('发送测试')
    expect(http.post).not.toHaveBeenCalled()
    expect(ElMessage.warning).toHaveBeenCalledTimes(2)
    await subject.setValue(`  ${limit}  `)
    await click('保存')
    await click('发送测试')
    expect(http.post).toHaveBeenNthCalledWith(1, draftsPath, { subject: limit, content: expect.stringContaining('@media') })
    expect(http.post).toHaveBeenNthCalledWith(2, testPath, { subject: limit, html: expect.stringContaining('@media'), to: ['test@example.test'] })
    expect(subject.attributes('maxlength')).toBeUndefined()
  })

  it('移动预览后重新编译当前内容发送，后续保存也不复用旧预览', async () => {
    await prepareMessage()
    expect(wrapper.text()).not.toContain('发件人')
    await click('移动预览')
    await field(0, '正文').setValue('发送版')
    await click('发送测试')
    expect(http.post).toHaveBeenCalledWith(testPath, {
      subject: '本周动态', to: ['test@example.test'], html: expect.stringContaining('发送版')
    })
    expect(http.post.mock.lastCall[1].html).not.toContain('max-width:375px')
    await field(0, '正文').setValue('草稿版')
    await click('保存')
    expect(http.post).toHaveBeenLastCalledWith(draftsPath, { subject: '本周动态', content: expect.stringContaining('草稿版') })
  })

  it('无预览时直接发送，包含未按回车的有效地址，去重且按后端部分失败计数反馈', async () => {
    await prepareMessage()
    await addRecipient('TEST@example.test')
    await address().setValue(' colleague@example.test ')
    http.post.mockResolvedValueOnce({ sent: 1, failed: 1 })
    await click('发送测试')
    expect(http.post).toHaveBeenCalledExactlyOnceWith(testPath, {
      to: ['test@example.test', 'colleague@example.test'], subject: '本周动态', html: expect.stringContaining('第一版')
    })
    expect(ElMessage.success).not.toHaveBeenCalled()
    expect(ElMessage.warning).toHaveBeenLastCalledWith(expect.stringMatching(/1.*失败.*1/))
    await click('发送测试')
    expect(http.post).toHaveBeenCalledTimes(1)
    expect(wrapper.get('[role="alert"]').text()).toContain('部分')
    expect(action('发送测试').element.disabled).toBe(true)
  })

  it('拒绝空主题、错误邮箱和第六个地址，移除后按剩余五个地址发送', async () => {
    await prepareMessage()
    await wrapper.get('input[aria-label="主题"]').setValue('   ')
    await click('发送测试')
    await wrapper.get('input[aria-label="主题"]').setValue('通知')
    await address().setValue('bad@')
    await click('发送测试')
    await addRecipient('two@example.test')
    await addRecipient('three@example.test')
    await addRecipient('four@example.test')
    await addRecipient('five@example.test')
    await address().setValue('six@example.test')
    await click('发送测试')
    expect(http.post).not.toHaveBeenCalled()
    await wrapper.get('.test-recipients .el-tag__close').trigger('click')
    await click('发送测试')
    expect(http.post).toHaveBeenCalledTimes(1)
    expect(http.post.mock.lastCall[1].to).toEqual(['two@example.test', 'three@example.test', 'four@example.test', 'five@example.test', 'six@example.test'])
    expect(ElMessage.success).toHaveBeenCalledTimes(1)
  })

  it('普通用户可存草稿，测试发送仅管理员可用', async () => {
    await openEditor('staff')
    expect(action('发送测试').element.disabled).toBe(true)
    expect(wrapper.text()).toContain('管理员')
    await add('文本')
    await field(0, '正文').setValue('同事草稿')
    await click('保存')
    expect(http.post.mock.lastCall[0]).toBe(draftsPath)
  })

  it('编译异常、错误列表和空结果均不提交，也不沿用旧预览', async () => {
    await prepareMessage()
    await click('桌面预览')
    mjml2html.mockImplementation(() => { throw new Error('compile error') })
    await click('保存')
    await click('发送测试')
    mjml2html.mockReturnValue({ html: fullDocument, errors: [{ message: 'invalid' }] })
    await click('保存')
    await click('发送测试')
    mjml2html.mockReturnValue({ html: ' ', errors: [] })
    await click('发送测试')
    await click('保存')
    expect(http.post).not.toHaveBeenCalled()
    expect(http.put).not.toHaveBeenCalled()
    expect(ElMessage.success).not.toHaveBeenCalled()
    expect(ElMessage.error).toHaveBeenCalledTimes(6)
  })

  it('编译器只返回错误页片段时，不打开预览或提交', async () => {
    await prepareMessage()
    mjml2html.mockReturnValue({ html: '<pre>编译失败</pre>', errors: [] })
    await click('移动预览')
    await click('保存')
    await click('发送测试')
    expect(wrapper.find('.preview-frame').exists()).toBe(false)
    expect(http.post).not.toHaveBeenCalled()
    expect(ElMessage.error).toHaveBeenCalledTimes(3)
  })

  it('保存只创建一次，内容变化后通过路径 ID 更新，失败可重试', async () => {
    await prepareMessage()
    const pending = Promise.withResolvers()
    http.post.mockReturnValueOnce(pending.promise)
    await click('保存')
    await click('保存')
    expect(http.post).toHaveBeenCalledTimes(1)
    pending.resolve({ id: draftId })
    await settle(wrapper)
    await click('保存')
    expect(http.post).toHaveBeenCalledTimes(1)
    expect(http.put).not.toHaveBeenCalled()
    await field(0, '正文').setValue('已修改')
    http.put.mockRejectedValueOnce(markUserReported(new Error('offline')))
    await click('保存')
    expect(ElMessage.error).not.toHaveBeenCalled()
    await click('保存')
    expect(http.put).toHaveBeenCalledTimes(2)
    expect(http.put).toHaveBeenLastCalledWith(`${draftsPath}/${draftId}`, { subject: '本周动态', content: expect.stringContaining('已修改') })
  })

  it('发送中和超时后锁住测试请求，仍可保存当前内容', async () => {
    await prepareMessage()
    const pending = Promise.withResolvers()
    http.post.mockReturnValueOnce(pending.promise)
    await click('发送测试')
    await click('发送测试')
    expect(http.post).toHaveBeenCalledTimes(1)
    pending.reject(markUserReported(new Error('offline')))
    await settle(wrapper)
    expect(ElMessage.error).not.toHaveBeenCalled()
    await field(0, '正文').setValue('超时后仍可编辑')
    await click('发送测试')
    expect(http.post).toHaveBeenCalledTimes(1)
    expect(action('发送测试').element.disabled).toBe(true)
    expect(wrapper.get('[role="alert"]').text()).toContain('无法确认')
    expect(ElMessage.success).not.toHaveBeenCalled()
    await click('保存')
    expect(http.post).toHaveBeenLastCalledWith(draftsPath, { subject: '本周动态', content: expect.stringContaining('超时后仍可编辑') })
    expect(action('发送测试').element.disabled).toBe(true)
  })

  it.each([{}, { sent: 2, failed: 0 }, { sent: 0.5, failed: 0.5 }, { sent: -1, failed: 2 }])('测试回执无法核对时不允许再次提交 %j', async receipt => {
    await prepareMessage()
    http.post.mockResolvedValueOnce(receipt)
    await click('发送测试')
    await click('发送测试')
    expect(http.post).toHaveBeenCalledTimes(1)
    expect(ElMessage.success).not.toHaveBeenCalled()
    expect(wrapper.get('[role="alert"]').text()).toContain('无法确认')
  })

  it('测试入口明确拒绝参数时允许修正，未发送的计数不显示成功', async () => {
    await prepareMessage()
    http.post.mockRejectedValueOnce(markUserReported(Object.assign(new Error('invalid'), { status: 400 })))
    await click('发送测试')
    expect(action('发送测试').element.disabled).toBe(false)
    http.post.mockResolvedValueOnce({ sent: 0, failed: 1 })
    await click('发送测试')
    expect(http.post).toHaveBeenCalledTimes(2)
    expect(ElMessage.success).not.toHaveBeenCalled()
    expect(ElMessage.error).toHaveBeenCalledExactlyOnceWith(expect.stringContaining('测试邮件发送失败'))
    expect(action('发送测试').element.disabled).toBe(true)
  })

  it('测试服务 503 可能已经尝试投递，不允许整组重试', async () => {
    await prepareMessage()
    http.post.mockRejectedValueOnce(markUserReported(Object.assign(new Error('unavailable'), { status: 503 })))
    await click('发送测试')
    await click('发送测试')
    expect(http.post).toHaveBeenCalledTimes(1)
    expect(wrapper.get('[role="alert"]').text()).toContain('无法确认')
    expect(ElMessage.success).not.toHaveBeenCalled()
  })
})
