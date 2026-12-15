import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage } from 'element-plus'
import CustomerDedupe from '@/views/crm/Dedupe.vue'
import i18n from '@/i18n'
import { settle, settleBody } from './settle-helper'

const api = vi.hoisted(() => ({
  scanDedupe: vi.fn(), merge: vi.fn(), mergeAudit: vi.fn()
}))
vi.mock('@/api/crm', () => ({ crmApi: api }))

let wrapper
let previousLocale

beforeEach(() => {
  vi.resetAllMocks()
  previousLocale = i18n.global.locale.value
  i18n.global.locale.value = 'zh'
  api.scanDedupe.mockResolvedValue({ list: [] })
})

afterEach(() => {
  wrapper?.unmount()
  ElMessage.closeAll()
  document.body.replaceChildren()
  i18n.global.locale.value = previousLocale
})

async function mountPage() {
  wrapper = mount(CustomerDedupe, {
    attachTo: document.body,
    global: { plugins: [ElementPlus, i18n] }
  })
  await settle(wrapper)
}

function candidateFeedback() {
  return wrapper.get('.el-table .el-table__empty-text').text()
}

describe('客户去重扫描反馈', () => {
  it.each([
    ['zh', '点击「扫描重复」开始', '未发现重复候选'],
    ['en', 'Click “Scan duplicates” to start', 'No duplicate candidates found'],
    ['ja', '「重複をスキャン」をクリックして開始', '重複候補は見つかりませんでした'],
    ['ar', 'انقر على «فحص التكرارات» للبدء', 'لم يتم العثور على مرشحين مكررين'],
    ['es', 'Haz clic en «Buscar duplicados» para empezar', 'No se encontraron candidatos duplicados'],
    ['fr', 'Cliquez sur « Rechercher les doublons » pour commencer', 'Aucun doublon potentiel trouvé'],
    ['de', 'Zum Starten auf „Duplikate suchen“ klicken', 'Keine möglichen Duplikate gefunden'],
    ['ru', 'Нажмите «Найти дубликаты», чтобы начать', 'Кандидаты на дублирование не найдены'],
    ['pt', 'Clique em «Procurar duplicados» para começar', 'Nenhum candidato duplicado encontrado']
  ])('%s 区分尚未扫描与成功无候选', async (locale, initial, completed) => {
    i18n.global.locale.value = locale
    await mountPage()
    expect(candidateFeedback()).toBe(initial)
    expect(api.scanDedupe).not.toHaveBeenCalled()
    await wrapper.get('.page-head button').trigger('click')
    await settle(wrapper)
    expect(candidateFeedback()).toBe(completed)
    expect(api.scanDedupe).toHaveBeenCalledExactlyOnceWith({
      max_customers: 5000, name_threshold: 85, same_account_only: true, entity_types: []
    })
  })

  it('请求完成前显示扫描中并在响应后显示无候选', async () => {
    let completeScan
    api.scanDedupe.mockReturnValue(new Promise(resolve => { completeScan = resolve }))
    await mountPage()
    await wrapper.get('.page-head button').trigger('click')
    await settle(wrapper)
    const pendingFeedback = candidateFeedback()
    const pendingButtonClass = wrapper.get('.page-head button').classes()
    completeScan({ list: [] })
    await settle(wrapper)
    expect(pendingFeedback).toBe('正在扫描重复候选…')
    expect(pendingButtonClass).toContain('is-loading')
    expect(candidateFeedback()).toBe('未发现重复候选')
    expect(wrapper.get('.page-head button').classes()).not.toContain('is-loading')
  })

  it('扫描失败显示重试提示并允许下一次扫描成功', async () => {
    api.scanDedupe.mockRejectedValueOnce(new Error('验收扫描失败'))
    await mountPage()
    await wrapper.get('.page-head button').trigger('click')
    await settle(wrapper)
    await settleBody()
    expect(candidateFeedback()).toBe('扫描失败，请重试')
    expect(document.body.textContent).toContain('验收扫描失败')
    expect(wrapper.get('.page-head button').classes()).not.toContain('is-loading')
    await wrapper.get('.page-head button').trigger('click')
    await settle(wrapper)
    expect(candidateFeedback()).toBe('未发现重复候选')
  })

  it('保留人工复核候选并禁止直接合并', async () => {
    api.scanDedupe.mockResolvedValue({ list: [{
      left_id: 'customer-left', left_name: '候选甲', right_id: 'customer-right',
      right_name: '候选乙', field: 'name', rule: '名称相似', score: 90,
      action: 'review', reason: '需要人工复核'
    }] })
    await mountPage()
    await wrapper.get('.page-head button').trigger('click')
    await settle(wrapper)
    const candidateRow = wrapper.get('.el-table .el-table__body .el-table__row')
    expect(candidateRow.text()).toContain('候选甲')
    expect(candidateRow.text()).toContain('候选乙')
    expect(candidateRow.get('button').element.disabled).toBe(true)
    expect(wrapper.get('.el-table').find('.el-table__empty-text').exists()).toBe(false)
    expect(api.merge).not.toHaveBeenCalled()
  })

  it('未完成的扫描可以继续，跨批配对允许明确选右侧主档', async () => {
    api.scanDedupe.mockResolvedValueOnce({ list: [], scanned: 5000, visible_total: 5001, has_more: true, next_cursor: 'next-batch' })
    api.scanDedupe.mockResolvedValueOnce({ list: [{
      left_id: 'a', left_name: '杨', left_account_id: '11', right_id: 'b', right_name: 'Chris', right_account_id: '22',
      action: 'review', rule: 'OneID', score: 100, field: 'phone', conflicts: ['email'], can_merge: true
    }], scanned: 5001, visible_total: 5001, has_more: false })
    api.merge.mockResolvedValue({ id: 'b' })
    api.mergeAudit.mockResolvedValue({ list: [] })
    await mountPage()
    await wrapper.get('.page-head button').trigger('click')
    await settle(wrapper)
    expect(wrapper.text()).toContain('5000 / 5001')
    expect(candidateFeedback()).not.toBe('未发现重复候选')
    await wrapper.get('[data-test="continue-scan"]').trigger('click')
    await settle(wrapper)
    expect(api.scanDedupe).toHaveBeenLastCalledWith(expect.objectContaining({ cursor: 'next-batch' }))
    expect(wrapper.get('.el-table__row').text()).toContain('邮箱')
    await wrapper.get('[data-test="review-pair"]').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('[data-test="confirm-merge"]').element.disabled).toBe(true)
    await wrapper.get('[data-test="keep-right"] input').setValue(true)
    await settle(wrapper)
    expect(wrapper.get('.el-dialog').text()).toContain('Chris')
    await wrapper.get('[data-test="confirm-merge"]').trigger('click')
    await settle(wrapper)
    expect(api.merge).toHaveBeenCalledExactlyOnceWith({ primary_id: 'b', secondary_id: 'a', reason: 'OneID (100)' })
    expect(api.mergeAudit).toHaveBeenCalledWith('b')
    expect(api.scanDedupe).toHaveBeenLastCalledWith({ max_customers: 5000, name_threshold: 85, same_account_only: true, entity_types: [] })
  })

  it.each([
    { entity_type: 'Contact' }, { entity_type: 'Supplier' }, { entity_type: 'ServiceProvider' },
    { right_entity_type: 'ServiceProvider' }, { can_merge: false }, { right_id: 'A' },
  ])('即使规则命中，非客户、无权限或相同编号的候选也不能合并 %j', async restriction => {
    api.scanDedupe.mockResolvedValueOnce({ list: [{ left_id: 'A', right_id: 'B', action: 'auto', can_merge: true, ...restriction }] })
    await mountPage()
    await wrapper.get('.page-head button').trigger('click')
    await settle(wrapper)
    const review = wrapper.get('[data-test="review-pair"]')
    expect(review.element.disabled).toBe(true)
    await review.trigger('click')
    expect(wrapper.find('[data-test="confirm-merge"]').exists()).toBe(false)
    expect(api.merge).not.toHaveBeenCalled()
  })

  it('分页排除末页最后一项后自动回到可见页，恢复排除后可以再次翻页', async () => {
    const list = Array.from({ length: 31 }, (_, index) => ({ left_id: `left-${index}`, right_id: `right-${index}` }))
    api.scanDedupe.mockResolvedValueOnce({ list })
    await mountPage()
    await wrapper.get('.page-head button').trigger('click')
    await settle(wrapper)
    expect(wrapper.findAll('[data-test="exclude-pair"]')).toHaveLength(30)
    await wrapper.get('.btn-next').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('.el-table__row').text()).toContain('left-30')
    await wrapper.get('[data-test="exclude-pair"]').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('.el-table__row').text()).toContain('left-0')
    expect(wrapper.find('.btn-next').exists()).toBe(false)
    await wrapper.get('.el-card__body > .el-button.is-link').trigger('click')
    await settle(wrapper)
    await wrapper.get('.btn-next').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('.el-table__row').text()).toContain('left-30')
    expect(api.scanDedupe).toHaveBeenCalledOnce()
  })

  it('档案候选展示双方角色且不能触发客户合并', async () => {
    api.scanDedupe.mockResolvedValueOnce({ list: [{
      left_id: '1', right_id: '1', left_name: 'Mia', right_name: 'Mia', field: 'phone',
      entity_type: 'Contact', right_entity_type: 'Supplier', action: 'auto', can_merge: true
    }] })
    await mountPage()
    await wrapper.get('.page-head button').trigger('click')
    await settle(wrapper)
    const row = wrapper.get('.el-table__row')
    expect(row.text()).toContain('联系人')
    expect(row.text()).toContain('供应商')
    expect(row.get('[data-test="review-pair"]').element.disabled).toBe(true)
    await row.get('[data-test="exclude-pair"]').trigger('click')
    await settle(wrapper)
    expect(wrapper.find('.el-table__row').exists()).toBe(false)
    expect(api.merge).not.toHaveBeenCalled()
  })
})
