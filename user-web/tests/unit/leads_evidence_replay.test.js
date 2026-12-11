import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage } from 'element-plus'
import i18n from '@/i18n'
import { SUPPORTED_LOCALES } from '@/i18n/locale'
import Evidence from '@/views/leads/Evidence.vue'
import { settle } from './settle-helper'

const requests = vi.hoisted(() => ({ get: vi.fn() }))
vi.mock('@/utils/request', () => ({ http: { get: requests.get } }))

const judgementId = '5796b606d645456b8c58877342b19fb7'
const detailUrl = `/api/lead-mining/judgements/${judgementId}`
const hitsUrl = `/api/manage/leads/judgements/${judgementId}/hits`
const quotedText = '大家好，我是皮皮\n最近很想参与卡拉ok，和网球，剧本杀等活动，\n蹲搭子[让我看看]'
let wrapper

function judgement(overrides = {}) {
  return {
    judgement_id: judgementId,
    sender_id: '牙牙乐',
    matched: true,
    intent_score: 55,
    evidence_complete: true,
    degraded: false,
    context_json: JSON.stringify({
      Evidence: { Messages: [
        { id: 1662, msg_id: 'source-1662', sender_id: '动善时', sender_name: '动善时', content: quotedText, sent_at: '2026-12-11T12:49:43.827+08:00' },
        { id: 2884, msg_id: 'trigger-message', sender_id: '牙牙乐', sender_name: '牙牙乐', content: '欢迎进群走个门票' }
      ] },
      Hits: [{ type: 'recall', complete: true, evidence_message_ids: ['hub:1662'], payload: { match_count: 1 } }]
    }),
    result_json: JSON.stringify({
      is_lead: true,
      summary: '活动组局候选线索',
      reason: 'L2判定 is_lead=true score=55 evidence=[hub:1662]',
      intent_score: 55,
      score_rubric_version: 'lead-rubric-v2',
      missing_info: ['期望时间与地点', '预算', '联系方式'],
      evidence_msg_ids: ['hub:1662']
    }),
    ...overrides
  }
}

function httpError(status, message) {
  return Object.assign(new Error(message), { status, response: { status } })
}

async function openPage() {
  wrapper = mount(Evidence, { global: { plugins: [ElementPlus, i18n] } })
  await settle(wrapper)
}

async function load(id = judgementId) {
  await wrapper.get('input').setValue(id)
  await wrapper.get('button').trigger('click')
  await settle(wrapper)
}

beforeEach(() => {
  requests.get.mockReset()
  requests.get.mockImplementation(url => Promise.resolve(url.includes('/hits') ? [] : judgement()))
  i18n.global.locale.value = 'zh'
})

afterEach(() => {
  wrapper?.unmount()
  ElMessage.closeAll()
  vi.restoreAllMocks()
})

describe('判定证据回放', () => {
  it('两层判定回放实际引用的原文作者、评分和缺失项', async () => {
    await openPage()
    await load(` ${judgementId} `)
    expect(requests.get).toHaveBeenCalledWith(detailUrl, {}, { _silent: true })
    expect(wrapper.text()).toContain('活动组局候选线索')
    expect(wrapper.text()).toContain('55')
    expect(wrapper.text()).toContain('lead-rubric-v2')
    expect(wrapper.text()).toContain('期望时间与地点、预算、联系方式')
    const cited = wrapper.get('[data-testid="cited-evidence"]')
    expect(cited.text()).toContain('hub:1662')
    expect(cited.text()).toContain('source-1662')
    expect(cited.text()).toContain('动善时')
    expect(cited.text()).toContain('最近很想参与卡拉ok，和网球，剧本杀等活动，')
    expect(cited.text()).toContain('2026-12-11T12:49:43.827+08:00')
    expect(cited.text()).not.toContain('牙牙乐')
    expect(cited.text()).not.toContain('欢迎进群走个门票')
    expect(wrapper.text()).toContain('候选召回')
    expect(wrapper.get('.judgement-summary .el-tag').text()).toBe('完整')
    expect(requests.get).not.toHaveBeenCalledWith(hitsUrl)
  })

  it('对象快照按原消息ID解析引用，并保留零分及空缺失项', async () => {
    requests.get.mockResolvedValue(judgement({
      context_json: { Evidence: { Messages: [{ id: 1662, msg_id: 'source-1662', sender_id: 'author-id', sender_name: '原文作者', content: '已买到，不需要了' }] }, Hits: [] },
      result_json: { evidence_msg_ids: ['source-1662'], intent_score: 0, missing_info: [], is_lead: false }
    }))
    await openPage()
    await load()
    expect(wrapper.get('[data-testid="judgement-score"]').text()).toBe('0')
    expect(wrapper.get('[data-testid="missing-info"]').text()).toContain('无缺失项')
    expect(wrapper.get('[data-testid="cited-evidence"]').text()).toContain('原文作者')
    expect(wrapper.get('[data-testid="cited-evidence"]').text()).toContain('author-id')
    expect(wrapper.text()).toContain('未命中线索')
  })

  it('最终判定无引用时不把召回命中或全部上下文当成判定证据', async () => {
    requests.get.mockResolvedValue(judgement({ result_json: { evidence_msg_ids: [], is_lead: false, intent_score: 0 } }))
    await openPage()
    await load()
    expect(wrapper.get('[data-testid="cited-evidence"]').text()).toContain('该判定未引用消息证据')
    expect(wrapper.get('[data-testid="cited-evidence"]').text()).not.toContain(quotedText)
    expect(wrapper.get('.judgement-summary .el-tag').text()).toBe('完整')
    expect(wrapper.get('[data-testid="judgement-score"]').text()).toBe('0')
    expect(wrapper.text()).toContain('未命中线索')
  })

  it('引用消息不在快照时明确标记原文缺失，不借用触发消息作者', async () => {
    requests.get.mockResolvedValue(judgement({ result_json: { evidence_msg_ids: ['hub:9999'] } }))
    await openPage()
    await load()
    const cited = wrapper.get('[data-testid="cited-evidence"]')
    expect(cited.text()).toContain('hub:9999')
    expect(cited.text()).toContain('快照中缺少该引用消息，无法回放原文')
    expect(cited.text()).not.toContain('牙牙乐')
    expect(cited.text()).toContain('不完整')
    expect(wrapper.get('.judgement-summary .el-tag').text()).toBe('不完整')
  })

  it.each([[], undefined, null])('命中线索缺少最终引用时显示不完整，不借用触发消息或召回证据 %#', async references => {
    requests.get.mockResolvedValue(judgement({ result_json: {
      is_lead: true, intent_score: 0, score_rubric_version: 'lead-rubric-v2', evidence_msg_ids: references
    } }))
    await openPage()
    await load()
    expect(wrapper.get('.judgement-summary .el-tag').text()).toBe('不完整')
    expect(wrapper.get('[data-testid="judgement-score"]').text()).toBe('0')
    const cited = wrapper.get('[data-testid="cited-evidence"]')
    expect(cited.text()).not.toContain('动善时')
    expect(cited.text()).not.toContain('牙牙乐')
    expect(cited.text()).not.toContain('欢迎进群走个门票')
  })

  it.each([
    { sender_id: '', sender_name: '' },
    { sender_id: '  ', sender_name: '\n' }
  ])('引用原文作者缺失时概要和引用标签均显示不完整 %#', async author => {
    requests.get.mockResolvedValue(judgement({ context_json: { Evidence: { Messages: [
      { id: 1662, msg_id: 'source-1662', content: quotedText, ...author }
    ] }, Hits: [] } }))
    await openPage()
    await load()
    expect(wrapper.get('.judgement-summary .el-tag').text()).toBe('不完整')
    const cited = wrapper.get('[data-testid="cited-evidence"]')
    expect(cited.get('.el-tag').text()).toBe('不完整')
    expect(cited.text()).toContain('大家好，我是皮皮')
    expect(cited.text()).toContain('蹲搭子[让我看看]')
    expect(cited.text()).not.toContain('牙牙乐')
  })

  it.each(['', ' \n '])('引用正文缺失时概要和引用标签均显示不完整 %#', async content => {
    requests.get.mockResolvedValue(judgement({ context_json: { Evidence: { Messages: [
      { id: 1662, msg_id: 'source-1662', content, sender_id: '动善时' }
    ] }, Hits: [] } }))
    await openPage()
    await load()
    expect(wrapper.get('.judgement-summary .el-tag').text()).toBe('不完整')
    expect(wrapper.get('[data-testid="cited-evidence"] .el-tag').text()).toBe('不完整')
  })

  it.each([
    { reference: 'duplicate-source', messages: [
      { id: 1662, msg_id: 'duplicate-source', content: '第一条原文', sender_id: '作者甲' },
      { id: 2884, msg_id: 'duplicate-source', content: '第二条原文', sender_id: '作者乙' }
    ] },
    { reference: 'hub:1662', messages: [
      { id: 1662, msg_id: 'source-a', content: '第一条原文', sender_id: '作者甲' },
      { id: 1662, msg_id: 'source-b', content: '第二条原文', sender_id: '作者乙' }
    ] }
  ])('引用ID匹配多条消息时不任取原文作者，显示不完整 %#', async ({ reference, messages }) => {
    requests.get.mockResolvedValue(judgement({
      context_json: { Evidence: { Messages: messages }, Hits: [] },
      result_json: { is_lead: true, evidence_msg_ids: [reference] }
    }))
    await openPage()
    await load()
    expect(wrapper.get('.judgement-summary .el-tag').text()).toBe('不完整')
    const cited = wrapper.get('[data-testid="cited-evidence"]')
    expect(cited.get('.el-tag').text()).toBe('不完整')
    expect(cited.text()).toContain('引用消息ID对应多条快照消息，无法确定原文与作者')
    expect(cited.text()).not.toContain('作者甲')
    expect(cited.text()).not.toContain('作者乙')
    expect(cited.text()).not.toContain('第一条原文')
    expect(cited.text()).not.toContain('第二条原文')
    expect(cited.text()).not.toContain('牙牙乐')
  })

  it.each([
    { sender_id: '作者ID', sender_name: '' },
    { sender_id: '', sender_name: '原文作者姓名' }
  ])('唯一原文具有作者ID或作者姓名时完整标识保留 %#', async author => {
    requests.get.mockResolvedValue(judgement({ context_json: { Evidence: { Messages: [
      { id: 1662, msg_id: 'source-1662', content: quotedText, ...author }
    ] }, Hits: [] } }))
    await openPage()
    await load()
    expect(wrapper.get('.judgement-summary .el-tag').text()).toBe('完整')
    expect(wrapper.get('[data-testid="cited-evidence"]').text()).toContain(author.sender_id || author.sender_name)
    expect(wrapper.find('[data-testid="cited-evidence"] .el-tag').exists()).toBe(false)
  })

  it.each(SUPPORTED_LOCALES.map(({ code }) => [code]))('现存语言 %s 能显示对应引用歧义文案', async locale => {
    const expected = {
      zh: '引用消息ID对应多条快照消息，无法确定原文与作者',
      en: 'The reference matches multiple snapshot messages; the original message and author cannot be determined',
      ja: '引用IDに一致するメッセージが複数あるため、原文と作者を特定できません',
      de: 'Die Referenz passt zu mehreren Snapshot-Nachrichten; Originalnachricht und Autor sind nicht eindeutig',
      ru: 'Ссылка соответствует нескольким сообщениям снимка; исходное сообщение и автор неоднозначны',
      pt: 'A referência corresponde a várias mensagens do registro; não é possível determinar o original e o autor',
      fr: 'La référence correspond à plusieurs messages ; le message original et son auteur sont indéterminés',
      es: 'La referencia coincide con varios mensajes; no se pueden determinar el original ni el autor',
      ar: 'يطابق المرجع عدة رسائل في اللقطة؛ لا يمكن تحديد الرسالة الأصلية وكاتبها'
    }
    i18n.global.locale.value = locale
    requests.get.mockResolvedValue(judgement({ context_json: { Evidence: { Messages: [
      { id: 1662, content: '第一条原文', sender_id: '作者甲' },
      { id: 1662, content: '第二条原文', sender_id: '作者乙' }
    ] }, Hits: [] } }))
    await openPage()
    await load()
    expect(wrapper.get('[data-testid="cited-evidence"]').text()).toContain(expected[locale])
    expect(wrapper.get('.judgement-summary .el-tag').text()).toBe('不完整')
  })

  it.each([
    [[{ type: 'llm', complete: false, degraded: true, reason: '旧模型降级', evidence_message_ids: ['hub:8'], payload: { score: 65 } }]],
    [{ list: [{ type: 'keyword', complete: true, reason: '旧关键词命中', evidence_message_ids: ['hub:8'], payload: { keyword: '预约' } }] }]
  ])('详情不存在时兼容旧检测证据返回结构 %#', async legacyHits => {
    requests.get.mockImplementation(url => url === detailUrl
      ? Promise.reject(httpError(404, '判定记录不存在')) : Promise.resolve(legacyHits))
    await openPage()
    await load()
    expect(requests.get).toHaveBeenCalledWith(hitsUrl)
    expect(wrapper.text()).toContain('hub:8')
    expect(wrapper.text()).toContain(Array.isArray(legacyHits) ? '旧模型降级' : '旧关键词命中')
    expect(wrapper.text()).not.toContain('输入判定ID后加载')
    expect(wrapper.text()).not.toContain('判定记录不存在')
  })

  it('已存在但无快照证据的判定回查旧hits后显示已加载空态', async () => {
    requests.get.mockImplementation(url => Promise.resolve(url === detailUrl
      ? judgement({ context_json: '{}', result_json: '{}' }) : []))
    await openPage()
    await load()
    expect(requests.get).toHaveBeenCalledWith(hitsUrl)
    expect(wrapper.text()).toContain('该判定暂无检测证据')
    expect(wrapper.text()).not.toContain('输入判定ID后加载')
  })

  it('未知ID与初始未加载状态明确区分', async () => {
    requests.get.mockImplementation(url => url === detailUrl
      ? Promise.reject(httpError(404, '判定记录不存在')) : Promise.resolve([]))
    await openPage()
    expect(wrapper.text()).toContain('输入判定ID后加载')
    await load()
    expect(wrapper.text()).toContain('判定记录不存在')
    expect(wrapper.text()).not.toContain('输入判定ID后加载')
  })

  it.each([403, 500])('HTTP %i失败保留服务端原因、清除旧结果且不回退旧接口', async status => {
    await openPage()
    await load()
    requests.get.mockRejectedValue(httpError(status, status === 403 ? '无权访问该判定记录' : '获取判定详情失败'))
    await wrapper.get('button').trigger('click')
    await settle(wrapper)
    expect(wrapper.text()).toContain(status === 403 ? '无权访问该判定记录' : '获取判定详情失败')
    expect(wrapper.text()).not.toContain('活动组局候选线索')
    expect(wrapper.text()).not.toContain('输入判定ID后加载')
    expect(requests.get.mock.calls.some(([url]) => url.endsWith('/hits'))).toBe(false)
  })

  it('空ID不请求接口，并移除先前结果', async () => {
    const warning = vi.spyOn(ElMessage, 'warning')
    await openPage()
    await load()
    const callCount = requests.get.mock.calls.length
    await load('  ')
    expect(requests.get).toHaveBeenCalledTimes(callCount)
    expect(warning).toHaveBeenCalledWith('请输入判定ID')
    expect(wrapper.text()).not.toContain('活动组局候选线索')
    expect(wrapper.text()).toContain('输入判定ID后加载')
  })

  it.each([
    [{ context_json: '{broken' }, '判定快照格式无效，无法回放证据'],
    [{ result_json: '[]' }, '判定快照格式无效，无法回放证据']
  ])('无效快照显示失败而非空证据 %#', async (overrides, expected) => {
    requests.get.mockResolvedValue(judgement(overrides))
    await openPage()
    await load()
    expect(wrapper.text()).toContain(expected)
    expect(wrapper.text()).not.toContain('输入判定ID后加载')
    expect(requests.get.mock.calls.some(([url]) => url.endsWith('/hits'))).toBe(false)
  })

  it('详情空响应显示加载失败，不伪装成未知ID', async () => {
    requests.get.mockResolvedValue(undefined)
    await openPage()
    await load()
    expect(wrapper.text()).toContain('加载判定证据失败')
    expect(wrapper.text()).not.toContain('判定记录不存在')
  })

  it('切换ID后忽略先前请求的迟到结果', async () => {
    let resolveDetail
    requests.get.mockImplementation(() => new Promise(resolve => { resolveDetail = resolve }))
    await openPage()
    await load()
    expect(wrapper.text()).toContain('正在加载判定证据')
    await wrapper.get('input').setValue('another-judgement')
    resolveDetail(judgement())
    await settle(wrapper)
    expect(wrapper.text()).not.toContain('活动组局候选线索')
    expect(wrapper.text()).toContain('输入判定ID后加载')
  })
})
