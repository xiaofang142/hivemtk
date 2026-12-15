import { mount } from '@vue/test-utils'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import ElementPlus, { ElMessage, ElMessageBox } from 'element-plus'
import AccountAuthorization from '@/views/businessAccountAuth/List.vue'
import i18n from '@/i18n'
import { settle, settleBody } from './settle-helper'

const grants = vi.hoisted(() => ({ list: vi.fn(), upsert: vi.fn(), remove: vi.fn(), saveChannel: vi.fn(), revokeChannel: vi.fn() }))
const dictionary = vi.hoisted(() => vi.fn())
vi.mock('@/api/businessAccountAuth', () => ({ businessAccountAuthApi: grants }))
vi.mock('@/api/crm', () => ({ crmApi: { businessDictionary: dictionary } }))
vi.mock('@/stores/channelCatalog', () => ({ useChannelCatalogStore: () => ({
  ensure: vi.fn(), channelLabel: () => 'WhatsApp', accountLabel: id => String(id) === '11' ? '账号 A' : '账号 B',
  accountById: { 11: { channel_code: 'whatsapp' }, 12: { channel_code: 'whatsapp' } }
}) }))

let wrapper
let previousLocale
const channel = { id: 5, source: 'channel', user_id: 3, account_id: '11', scope: 'read', only_owned: true, industries: ['logistics'] }
const business = { id: 5, source: 'business', user_id: 3, account_id: '11', channel: 'whatsapp', scope: 'write', industries: [] }
const secondAccount = { ...channel, id: 6, account_id: '12', industries: ['home'], only_owned: false }

beforeEach(() => {
  vi.resetAllMocks()
  previousLocale = i18n.global.locale.value
  i18n.global.locale.value = 'zh'
  dictionary.mockResolvedValue({ list: [
    { code: 'logistics', name: '物流', enabled: true }, { code: 'home', name: '家居', enabled: true },
    { code: 'legacy_retail', name: '旧零售', enabled: false }
  ] })
  grants.list.mockResolvedValue({ list: [channel, business, secondAccount] })
})

afterEach(() => {
  wrapper?.unmount()
  ElMessage.closeAll()
  vi.restoreAllMocks()
  document.body.replaceChildren()
  i18n.global.locale.value = previousLocale
})

async function mountGrants() {
  wrapper = mount(AccountAuthorization, {
    attachTo: document.body,
    global: {
      plugins: [ElementPlus, i18n],
      stubs: { EntityLabel: { props: ['value'], template: '<span>员工 #{{ value }}</span>' }, EntitySelect: true, ChannelSelect: true, ChannelAccountSelect: true, teleport: true }
    }
  })
  await settle(wrapper)
}

it('重新打开时按来源逐条还原员工、行业与本人范围，撤销同号业务规则后仍显示渠道规则', async () => {
  vi.spyOn(ElMessageBox, 'confirm').mockResolvedValue('confirm')
  await mountGrants()
  expect(grants.list).toHaveBeenCalledWith({ include_channel: true })
  expect(dictionary).toHaveBeenCalledWith('crm_industry')
  const table = wrapper.get('.el-table__body')
  expect(table.text()).toContain('员工 #3')
  expect(table.text()).toContain('账号 A')
  expect(table.text()).toContain('物流')
  expect(table.text()).toContain('家居')
  expect(table.text()).toContain('仅本人负责')
  expect(table.text()).toContain('全行业')
  expect(table.text()).toContain('业务授权')
  grants.list.mockResolvedValue({ list: [channel, secondAccount] })
  await wrapper.get('.grant-revoke-business').trigger('click')
  await settle(wrapper)
  expect(grants.remove).toHaveBeenCalledWith(5)
  expect(ElMessageBox.confirm.mock.calls[0][0]).toContain('渠道授权 · 物流 · 仅本人负责 · 只读')
  expect(ElMessageBox.confirm.mock.calls[0][0]).not.toContain('家居')
  expect(grants.revokeChannel).not.toHaveBeenCalled()
  expect(table.text()).not.toContain('全行业')
  expect(table.text()).toContain('渠道授权')
  expect(table.text()).toContain('物流')
  grants.list.mockResolvedValue({ list: [secondAccount] })
  await wrapper.get('.grant-revoke-channel').trigger('click')
  await settle(wrapper)
  expect(grants.revokeChannel).toHaveBeenCalledWith(3, '11')
  expect(ElMessageBox.confirm.mock.calls[1][0]).toContain('没有其他授权')
  expect(table.text()).not.toContain('账号 A')
  expect(table.text()).toContain('账号 B')
})

it('新增时未选行业不会默认为全行业，可独立配置指定账号的行业和读写权限', async () => {
  grants.list.mockResolvedValue({ list: [secondAccount] })
  await mountGrants()
  await wrapper.get('.grant-create').trigger('click')
  await settleBody()
  const editor = wrapper.get('.el-dialog')
  editor.getComponent({ name: 'EntitySelect' }).vm.$emit('update:modelValue', 3)
  editor.getComponent({ name: 'ChannelSelect' }).vm.$emit('update:modelValue', 'whatsapp')
  editor.getComponent({ name: 'ChannelAccountSelect' }).vm.$emit('update:modelValue', 11)
  await wrapper.get('.grant-save').trigger('click')
  await settleBody()
  expect(grants.saveChannel).not.toHaveBeenCalled()
  expect(editor.text()).toContain('请选择启用的行业')
  await editor.get('.grant-industry-options input[value="logistics"]').setValue(true)
  await editor.get('input[value="write"]').setValue(true)
  await wrapper.get('.grant-save').trigger('click')
  await settleBody()
  expect(grants.saveChannel).toHaveBeenCalledWith(3, '11', { industries: ['logistics'], role: 'writer' })
  expect(grants.upsert).not.toHaveBeenCalled()
})

it('渠道授权只有明确选中全行业才提交空数组及全行业标记', async () => {
  await mountGrants()
  await wrapper.get('.grant-edit-channel').trigger('click')
  await settleBody()
  await wrapper.get('.grant-all-industries input').setValue(true)
  await wrapper.get('.grant-save').trigger('click')
  await settleBody()
  expect(grants.saveChannel).toHaveBeenCalledWith(3, '11', { id: 5, industries: [], all_industries: true, role: 'owner_viewer' })
})

it('同一账号可再加业务授权，撤渠道授权时能说明剩余的全行业权限', async () => {
  vi.spyOn(ElMessageBox, 'confirm').mockResolvedValue('confirm')
  grants.list.mockResolvedValueOnce({ list: [channel] })
  await mountGrants()
  await wrapper.get('.grant-create').trigger('click')
  await settleBody()
  const editor = wrapper.get('.el-dialog')
  editor.getComponent({ name: 'EntitySelect' }).vm.$emit('update:modelValue', 3)
  editor.getComponent({ name: 'ChannelSelect' }).vm.$emit('update:modelValue', 'whatsapp')
  editor.getComponent({ name: 'ChannelAccountSelect' }).vm.$emit('update:modelValue', 11)
  await editor.get('input[value="business"]').setValue(true)
  await editor.get('input[value="write"]').setValue(true)
  await wrapper.get('.grant-save').trigger('click')
  await settleBody()
  expect(grants.upsert).toHaveBeenCalledWith({ user_id: 3, channel: 'whatsapp', account_id: '11', scope: 'write' })
  expect(grants.saveChannel).not.toHaveBeenCalled()
  await wrapper.get('.grant-revoke-channel').trigger('click')
  await settleBody()
  expect(ElMessageBox.confirm.mock.calls[0][0]).toContain('业务授权 · 全行业 · 不限负责人 · 读写')
  expect(grants.revokeChannel).toHaveBeenCalledWith(3, '11')
})

it('编辑渠道授权时保留本人只读，停用行业不可新选，保存不会覆盖其他账号', async () => {
  await mountGrants()
  await wrapper.get('.grant-edit-channel').trigger('click')
  await settleBody()
  expect(wrapper.get('.grant-industry-options .is-checked').text()).toContain('物流')
  expect(wrapper.get('.grant-industry-options .is-disabled').text()).toContain('旧零售')
  await wrapper.get('.grant-save').trigger('click')
  await settleBody()
  expect(grants.saveChannel).toHaveBeenCalledWith(3, '11', { id: 5, industries: ['logistics'], role: 'owner_viewer' })
  expect(grants.upsert).not.toHaveBeenCalled()
})

it('英文版可辨认全行业和本人规则，管理员的全量权限独立说明', async () => {
  i18n.global.locale.value = 'en'
  grants.list.mockResolvedValue({ list: [channel, business], all_accounts: true })
  await mountGrants()
  expect(wrapper.text()).toContain('All industries')
  expect(wrapper.text()).toContain('Owned only')
  expect(wrapper.text()).toContain('All accounts')
})
