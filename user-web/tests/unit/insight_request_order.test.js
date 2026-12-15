import { afterEach, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import ElementPlus from 'element-plus'
import i18n from '@/i18n'
import Drafts from '@/views/aiInsightDraft/List.vue'
import Tasks from '@/views/approvalTask/List.vue'
import Agents from '@/views/aiAgent/List.vue'
import { settle } from './settle-helper'

const http = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }))
vi.mock('@/utils/request', () => ({ http }))
vi.mock('@/stores/user', () => ({ useUserStore: () => ({ userInfo: { id: 3 } }) }))
vi.mock('@/stores/permission', () => ({ usePermissionStore: () => ({ hasGrantedMenuPath: () => false }) }))
vi.mock('vue-router', () => ({ useRouter: () => ({}) }))

let wrapper
async function openList(component) {
  http.get.mockResolvedValue({ list: [], total: 0 })
  wrapper = mount(component, { global: { plugins: [createPinia(), ElementPlus, i18n], stubs: { EntityLabel: true, EntitySelect: true } } })
  await settle(wrapper)
  return wrapper.vm
}

function delayNextRead() {
  let finish
  http.get.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
  return finish
}

afterEach(() => {
  wrapper?.unmount()
  vi.clearAllMocks()
})

it('迟到的旧草稿详情不覆盖新选择', async () => {
  const drafts = await openList(Drafts)
  const finish = delayNextRead()
  const first = drafts.openDetail({ draft_id: 'first' })
  http.get.mockResolvedValueOnce({ draft_id: 'second' })
  await drafts.openDetail({ draft_id: 'second' })
  finish({ draft_id: 'first' })
  await first
  expect(drafts.current.draft_id).toBe('second')
})

it('无证据时允许拒绝但阻止确认写回', async () => {
  const drafts = await openList(Drafts)
  const row = { draft_id: 'no-proof', status: 'draft', evidence: [] }
  drafts.openReview(row, 'confirm')
  await drafts.submitReview()
  expect(http.post).not.toHaveBeenCalled()
  drafts.openReview(row, 'reject')
  await drafts.submitReview()
  expect(http.post).toHaveBeenCalledOnce()
})

it('刷新后旧的洞察筛选结果不能重现', async () => {
  const drafts = await openList(Drafts)
  const finish = delayNextRead()
  const first = drafts.load()
  await drafts.load()
  finish({ list: [{ draft_id: 'stale' }], total: 1 })
  await first
  expect(drafts.rows).toEqual([])
})

it('智能体查询结束顺序相反时保持最后的选择', async () => {
  const agents = await openList(Agents)
  const finish = delayNextRead()
  const first = agents.loadList()
  agents.filter.type = 'sales'
  await agents.loadList()
  finish({ list: [{ agent_type: 'hybrid' }] })
  await first
  expect(agents.list).toEqual([])
})

it('旧审批详情不能让已过期的新待办出现审批动作', async () => {
  const tasks = await openList(Tasks)
  const finish = delayNextRead()
  const first = tasks.openDecide({ subject_id: 'old' })
  http.get.mockResolvedValueOnce({ id: 'new', status: 'expired' })
  await tasks.openDecide({ subject_id: 'new' })
  finish({ id: 'old', status: 'pending', decidable_by_human: true, allowed_transitions: ['approved'] })
  await first
  expect(tasks.verdicts).toEqual([])
  expect(tasks.decide.approval.id).toBe('new')
})

it('旧待办请求不能覆盖新筛选，读数成功不能掩盖列表不可用', async () => {
  const tasks = await openList(Tasks)
  const finish = delayNextRead()
  const first = tasks.fetchList()
  http.get.mockRejectedValueOnce({ status: 503 })
  await tasks.fetchList()
  await tasks.fetchCounts()
  finish({ list: [{ title: '旧待办' }], total: 1 })
  await first
  expect(tasks.unavailable).toBe(true)
  expect(tasks.list).toEqual([])
})
