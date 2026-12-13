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
})
