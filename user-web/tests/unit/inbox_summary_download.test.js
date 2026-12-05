import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { toBlob } from 'html-to-image'
import ConversationSummaryDialog from '@/views/inbox/ConversationSummaryDialog.vue'
import inboxT10 from '@/i18n/locales/inboxT10.en.json'
import { inboxApi } from '@/api/inbox'
import { settle } from './settle-helper'

vi.mock('html-to-image', () => ({ toBlob: vi.fn() }))
vi.mock('@/api/inbox', () => ({ inboxApi: { generateConversationSummary: vi.fn() } }))

let wrapper
let downloads
let blobs

beforeEach(async () => {
  vi.clearAllMocks()
  downloads = []
  blobs = []
  vi.stubGlobal('URL', class extends URL {
    static createObjectURL(blob) { blobs.push(blob); return 'blob:fixture' }
    static revokeObjectURL() {}
  })
  vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function () { downloads.push(this.download) })
  inboxApi.generateConversationSummary.mockResolvedValue({ title: 'Project / A', overview: 'Overview', headline: 'Final line' })
  wrapper = mount(ConversationSummaryDialog, {
    props: { conversationId: 1 },
    global: {
      plugins: [createI18n({ legacy: false, locale: 'en', messages: { en: { inboxT10 } } })],
      stubs: {
        ElDialog: { template: '<div><slot/><slot name="footer"/></div>' },
        ElButton: { template: '<button><slot/></button>' },
        ElIcon: true
      }
    }
  })
  await wrapper.setProps({ modelValue: true })
  await settle(wrapper)
})

afterEach(() => {
  wrapper.unmount()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

function downloadButton(format) {
  const button = wrapper.findAll('button').find((item) => item.text().includes(format))
  expect(button, `Expected a ${format} download button`).toBeDefined()
  return button
}

describe('conversation summary downloads', () => {
  it('labels source fallback in the poster and both downloads, and allows an AI retry', async () => {
    inboxApi.generateConversationSummary.mockResolvedValueOnce({
      title: 'Source fallback', generation_mode: 'extractive', fallback_reason: 'input_budget',
      overview: 'Recent source excerpts', headline: 'Source only', message_count: 200,
      total_messages: 205, text_count: 3, participant_count: 2,
      quotes: [{ id: 1, text: 'Actual source text' }]
    })
    await wrapper.setProps({ conversationId: 2 })
    await settle(wrapper)
    const notice = wrapper.get('article [role="status"]')
    expect(notice.text()).toContain('Source excerpts')
    expect(notice.text()).toContain('input budget')
    expect(wrapper.get('article').text()).toContain('3 text excerpts shown')
    expect(wrapper.get('article').text()).not.toContain('text messages analyzed')
    toBlob.mockResolvedValue(new Blob(['png'], { type: 'image/png' }))
    await downloadButton('PNG').trigger('click')
    await settle(wrapper)
    expect(toBlob.mock.lastCall[0].querySelector('[role="status"]').textContent).toContain('Source excerpts')
    await downloadButton('Markdown').trigger('click')
    const markdown = await new Promise(resolve => {
      const reader = new FileReader()
      reader.onload = () => resolve(reader.result)
      reader.readAsText(blobs[1])
    })
    expect(markdown).toContain('Source excerpts')
    expect(markdown).toContain('input budget')
    expect(markdown).toContain('3 text excerpts shown')
    expect(markdown).toContain('Actual source text')
    const retry = wrapper.findAll('button').find(button => button.text() === 'Retry AI summary')
    expect(retry).toBeDefined()
    await retry.trigger('click')
    await settle(wrapper)
    expect(inboxApi.generateConversationSummary).toHaveBeenCalledTimes(3)
    expect(wrapper.find('article [role="status"]').exists()).toBe(false)
  })

  it.each(['private-internal-detail', 'constructor', '__proto__'])('keeps unknown fallback reason %s readable without exposing an internal value', async (reason) => {
    inboxApi.generateConversationSummary.mockResolvedValueOnce({
      title: 'Source fallback', generation_mode: 'extractive', fallback_reason: reason
    })
    await wrapper.setProps({ conversationId: 2 })
    await settle(wrapper)
    expect(wrapper.get('article [role="status"]').text()).toContain('Source excerpts')
    expect(wrapper.text()).not.toContain(reason)
  })

  it('exports the entire poster, including its footer, as PNG and retains Markdown', async () => {
    const png = new Blob(['encoded fixture'], { type: 'image/png' })
    toBlob.mockResolvedValue(png)
    await downloadButton('PNG').trigger('click')
    await settle(wrapper)
    const poster = toBlob.mock.lastCall[0]
    expect(poster).toBe(wrapper.get('article').element)
    expect(poster.querySelector('footer').textContent).toContain('Final line')
    expect(blobs[0]).toBe(png)
    expect(downloads[0]).toMatch(/^Project-A-\d{8}\.png$/)
    await downloadButton('Markdown').trigger('click')
    expect(downloads[1]).toMatch(/^Project-A-\d{8}\.md$/)
    expect(blobs[1].type).toContain('text/markdown')
    const markdown = await new Promise(resolve => {
      const reader = new FileReader()
      reader.onload = () => resolve(reader.result)
      reader.readAsText(blobs[1])
    })
    expect(markdown).toContain('**Final line**')
  })

  it('can retry a failed PNG export without regenerating the summary', async () => {
    toBlob.mockResolvedValueOnce(null).mockResolvedValueOnce(new Blob(['png'], { type: 'image/png' }))
    await downloadButton('PNG').trigger('click')
    await settle(wrapper)
    expect(downloads).toHaveLength(0)
    expect(wrapper.get('[role="alert"]').text()).toContain('PNG')
    await downloadButton('PNG').trigger('click')
    await settle(wrapper)
    expect(downloads).toHaveLength(1)
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    expect(inboxApi.generateConversationSummary).toHaveBeenCalledTimes(1)
  })

  it('discards an unfinished PNG when the conversation changes', async () => {
    let finishExport
    toBlob.mockImplementationOnce(() => new Promise(resolve => { finishExport = resolve }))
    await downloadButton('PNG').trigger('click')
    await vi.waitFor(() => expect(finishExport).toBeTypeOf('function'))
    await wrapper.setProps({ conversationId: 2 })
    await settle(wrapper)
    finishExport(new Blob(['previous poster'], { type: 'image/png' }))
    await settle(wrapper)
    expect(downloads).toHaveLength(0)
    expect(inboxApi.generateConversationSummary).toHaveBeenCalledTimes(2)
  })
})
