import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import ElementPlus, { ElFormItem, ElMessage, ElMessageBox, ElPagination, ElSelect } from 'element-plus'
import i18n from '@/i18n'
import ObsConfig from '@/views/system/ObsConfig.vue'
import { markUserReported } from '@/utils/errorReporting'
import { settle } from './settle-helper'

const http = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), put: vi.fn(), delete: vi.fn() }))
vi.mock('@/utils/request', () => ({ http }))

enableAutoUnmount(afterEach)

const configUrl = '/api/obs/config'
const local = {
  id: 'local-1', name: '本地目录', provider: 'local', status: 'active', is_default: true,
  endpoint: '/srv/media', domain: '/media', path_prefix: 'old', max_size: 4096, max_count: 77,
  file_count: 10, total_size: 1234, config: 'legacy', provider_name: '本地存储'
}
const cloud = {
  ...local, id: 'cloud-1', name: '外部存储', provider: 'qiniu', is_default: false,
  endpoint: 'https://legacy.example.test', domain: 'cdn.example.test', region: 'z1',
  bucket: 'sample', access_key: 'mock-access', secret_key: 'mock-secret', last_error: 'old error'
}

const mountConfigs = async (list = [local, cloud], total = list.length) => {
  http.get.mockResolvedValue({ list, total, page: 1, limit: 10 })
  const wrapper = mount(ObsConfig, { global: { plugins: [ElementPlus, i18n] } })
  await settle(wrapper)
  return wrapper
}

const tableRow = (wrapper, position) => wrapper.get(`.el-table__body .el-table__row:nth-child(${position})`)
const action = (row, label) => row.findAll('button').find(button => button.text() === label)
const openForm = async (wrapper, button = wrapper.get('.card-header button')) => {
  await button.trigger('click')
  await settle(wrapper)
  return wrapper.get('.el-dialog')
}
const field = (dialog, prop) => dialog.findAllComponents(ElFormItem).find(item => item.props('prop') === prop)?.get('input')
const chooseProvider = async (dialog, provider) => {
  const selector = dialog.getComponent(ElSelect)
  selector.vm.$emit('update:modelValue', provider)
  selector.vm.$emit('change', provider)
  await settle(dialog)
}
const submit = async (wrapper) => {
  await wrapper.get('.el-dialog__footer .el-button--primary').trigger('click')
  await settle(wrapper)
}

describe('system/ObsConfig.vue 存储配置契约', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'zh'
    vi.resetAllMocks()
    vi.spyOn(ElMessage, 'success').mockImplementation(() => {})
    vi.spyOn(ElMessage, 'error').mockImplementation(() => {})
    vi.spyOn(ElMessageBox, 'confirm').mockResolvedValue('confirm')
    http.post.mockResolvedValue(null)
    http.put.mockResolvedValue({})
    http.delete.mockResolvedValue(null)
  })

  afterEach(() => {
    vi.restoreAllMocks()
  })

  it('仅在列表显示状态，表单不提供启停、路径前缀或未生效的上传限额', async () => {
    const wrapper = await mountConfigs()
    const dialog = await openForm(wrapper, action(tableRow(wrapper, 1), '编辑'))
    expect(dialog.text()).not.toMatch(/状态|路径前缀|单文件上限|文件数量上限/)
    expect(dialog.find('input[type="radio"]').exists()).toBe(false)
    expect(dialog.getComponent(ElSelect).props('disabled')).toBe(true)
  })

  it.each(['inactive', 'disabled', 'error', 'unknown'])('%s 不能设为默认，非默认配置仍可删除', async status => {
    const wrapper = await mountConfigs([{ ...local, status, is_default: false }])
    const row = tableRow(wrapper, 1)
    expect(action(row, '设为默认')?.element.disabled ?? true).toBe(true)
    expect(action(row, '删除').element.disabled).toBe(false)
    expect(http.post).not.toHaveBeenCalled()
  })

  it('默认配置不能删除或重复设为默认，启用的非默认配置通过专用接口切换后重读', async () => {
    const wrapper = await mountConfigs([local, { ...local, id: 'local-2', is_default: false }])
    const current = tableRow(wrapper, 1)
    expect(action(current, '删除')?.element.disabled ?? true).toBe(true)
    expect(action(current, '设为默认')?.element.disabled ?? true).toBe(true)
    await action(tableRow(wrapper, 2), '设为默认').trigger('click')
    await settle(wrapper)
    expect(http.post).toHaveBeenCalledWith(`${configUrl}/local-2/default`)
    expect(http.get).toHaveBeenCalledTimes(2)
    expect(http.put).not.toHaveBeenCalled()
  })

  it('请求 page 和 limit，删除末页唯一记录后返回前一页', async () => {
    const wrapper = await mountConfigs([local], 11)
    expect(http.get).toHaveBeenCalledWith(configUrl, { page: 1, limit: 10 })
    http.get.mockResolvedValueOnce({ list: [cloud], total: 11, page: 2, limit: 10 })
    await wrapper.get('.el-pagination .btn-next').trigger('click')
    await settle(wrapper)
    expect(http.get).toHaveBeenLastCalledWith(configUrl, { page: 2, limit: 10 })
    expect(tableRow(wrapper, 1).text()).toContain(cloud.name)
    await action(tableRow(wrapper, 1), '删除').trigger('click')
    await settle(wrapper)
    expect(http.delete).toHaveBeenCalledWith(`${configUrl}/${cloud.id}`)
    expect(http.get).toHaveBeenLastCalledWith(configUrl, { page: 1, limit: 10 })
  })

  it('默认标记与启用状态不一致时提示未生效，仍然保护默认配置', async () => {
    const wrapper = await mountConfigs([{ ...local, status: 'inactive' }])
    const row = tableRow(wrapper, 1)
    expect(row.text()).toContain('未生效')
    expect(action(row, '删除')?.element.disabled ?? true).toBe(true)
  })

  it('切换每页条数从第一页重查，加载失败时移除旧行并允许重试', async () => {
    const wrapper = await mountConfigs([local], 31)
    await wrapper.get('.el-pagination .btn-next').trigger('click')
    await settle(wrapper)
    http.get.mockRejectedValueOnce(markUserReported(new Error('mock list failure')))
    wrapper.getComponent(ElPagination).vm.$emit('update:page-size', 20)
    await settle(wrapper)
    expect(http.get).toHaveBeenLastCalledWith(configUrl, { page: 1, limit: 20 })
    expect(wrapper.text()).not.toContain(local.name)
    expect(ElMessage.error).not.toHaveBeenCalled()
    await action(wrapper, '重试').trigger('click')
    await settle(wrapper)
    expect(tableRow(wrapper, 1).text()).toContain(local.name)
  })

  it('编辑云配置只提交改动，不回显或回送旧密钥、历史 URL、统计和只读字段', async () => {
    const wrapper = await mountConfigs([cloud])
    const dialog = await openForm(wrapper, action(tableRow(wrapper, 1), '编辑'))
    await field(dialog, 'name').setValue('更名')
    await submit(wrapper)
    expect(http.put).toHaveBeenCalledWith(`${configUrl}/${cloud.id}`, { name: '更名' })
    expect(wrapper.text()).not.toContain(cloud.endpoint)
  })

  it('存量配置不载入密钥，留空保留，显式替换只发送新值', async () => {
    const wrapper = await mountConfigs([cloud])
    const dialog = await openForm(wrapper, action(tableRow(wrapper, 1), '编辑'))
    expect(field(dialog, 'access_key').element.value).toBe('')
    expect(field(dialog, 'secret_key').element.value).toBe('')
    expect(field(dialog, 'secret_key').attributes('type')).toBe('password')
    await field(dialog, 'secret_key').setValue('fake-replacement')
    await submit(wrapper)
    expect(http.put).toHaveBeenCalledWith(`${configUrl}/${cloud.id}`, { secret_key: 'fake-replacement' })
  })

  it('取消编辑再新增本地配置时不携带上一行草稿或强制覆盖服务器默认目录和前缀', async () => {
    const wrapper = await mountConfigs([cloud])
    const editDialog = await openForm(wrapper, action(tableRow(wrapper, 1), '编辑'))
    await field(editDialog, 'secret_key').setValue('discard-me')
    await action(editDialog, '取消').trigger('click')
    await settle(wrapper)
    const dialog = await openForm(wrapper)
    await field(dialog, 'name').setValue('  本地备份  ')
    await chooseProvider(dialog, 'local')
    await submit(wrapper)
    expect(http.post).toHaveBeenCalledWith(configUrl, { name: '本地备份', provider: 'local' })
  })

  it('旧配置删除非空目录无法持久化，明确提示并保留草稿', async () => {
    const wrapper = await mountConfigs([local])
    const dialog = await openForm(wrapper, action(tableRow(wrapper, 1), '编辑'))
    await field(dialog, 'name').setValue('保留草稿')
    await field(dialog, 'endpoint').setValue('')
    await submit(wrapper)
    expect(http.put).not.toHaveBeenCalled()
    await vi.waitFor(() => expect(dialog.text()).toContain('不支持清空'))
    expect(field(dialog, 'name').element.value).toBe('保留草稿')
  })

  it('本地目录拒绝 URL，修正后仅写入新的本地路径和前缀', async () => {
    const wrapper = await mountConfigs()
    const dialog = await openForm(wrapper)
    await field(dialog, 'name').setValue('目录')
    await chooseProvider(dialog, 'local')
    await field(dialog, 'endpoint').setValue('https://example.test')
    await submit(wrapper)
    expect(http.post).not.toHaveBeenCalled()
    await field(dialog, 'endpoint').setValue('/srv/files')
    await field(dialog, 'domain').setValue('/public')
    await submit(wrapper)
    expect(http.post).toHaveBeenCalledWith(configUrl, { name: '目录', provider: 'local', endpoint: '/srv/files', domain: '/public' })
  })

  it.each(['aliyun', 'tencent', 'aws', 'qiniu'])('新增 %s 不填入示例地址、区域或本地字段，要求云端三项', async provider => {
    const wrapper = await mountConfigs()
    const dialog = await openForm(wrapper)
    await field(dialog, 'name').setValue('存储')
    await chooseProvider(dialog, 'local')
    await field(dialog, 'endpoint').setValue('/discard')
    await chooseProvider(dialog, provider)
    await submit(wrapper)
    expect(http.post).not.toHaveBeenCalled()
    await field(dialog, 'access_key').setValue('fake-access')
    await field(dialog, 'secret_key').setValue('fake-secret')
    await field(dialog, 'bucket').setValue('demo')
    await submit(wrapper)
    expect(http.post).toHaveBeenCalledWith(configUrl, {
      name: '存储', provider, bucket: 'demo', access_key: 'fake-access', secret_key: 'fake-secret'
    })
  })

  it('七牛访客直传可修改区域和公开域名，说明使用条件并保留未修改的旧字段', async () => {
    const wrapper = await mountConfigs([cloud])
    const dialog = await openForm(wrapper, action(tableRow(wrapper, 1), '编辑'))
    expect(dialog.text()).toContain('访客直传')
    expect(field(dialog, 'region').element.value).toBe('z1')
    await field(dialog, 'region').setValue('z0')
    await field(dialog, 'domain').setValue('https://static.example.test')
    await submit(wrapper)
    expect(http.put).toHaveBeenCalledWith(`${configUrl}/${cloud.id}`, { region: 'z0', domain: 'https://static.example.test' })
  })

  it('七牛旧值允许单独更名，新填的无效区域和非 HTTPS 域名会阻止保存', async () => {
    const wrapper = await mountConfigs([{ ...cloud, region: 'old-zone', domain: 'http://old.example.test' }])
    const dialog = await openForm(wrapper, action(tableRow(wrapper, 1), '编辑'))
    await field(dialog, 'name').setValue('保留旧配置')
    await submit(wrapper)
    expect(http.put).toHaveBeenCalledWith(`${configUrl}/${cloud.id}`, { name: '保留旧配置' })
    const reopened = await openForm(wrapper, action(tableRow(wrapper, 1), '编辑'))
    await field(reopened, 'region').setValue('invalid')
    await submit(wrapper)
    await field(reopened, 'region').setValue('z2')
    await field(reopened, 'domain').setValue('http://cdn.example.test')
    await submit(wrapper)
    expect(http.put).toHaveBeenCalledTimes(1)
  })

  it('无改动时不发送更新，旧配置缺少区域仍可改名', async () => {
    const wrapper = await mountConfigs([{ ...cloud, provider: 'aws', region: '' }])
    const dialog = await openForm(wrapper, action(tableRow(wrapper, 1), '编辑'))
    await submit(wrapper)
    expect(http.put).not.toHaveBeenCalled()
    await field(dialog, 'name').setValue('旧配置更名')
    await submit(wrapper)
    expect(http.put).toHaveBeenCalledWith(`${configUrl}/${cloud.id}`, { name: '旧配置更名' })
  })

  it('本地测试明确报告目录写入结果，云端检查仅报告必填项', async () => {
    const wrapper = await mountConfigs()
    const localCheck = tableRow(wrapper, 1).get('button')
    const cloudCheck = tableRow(wrapper, 2).get('button')
    await localCheck.trigger('click')
    await settle(wrapper)
    expect(http.post).toHaveBeenCalledWith(`${configUrl}/${local.id}/test`)
    expect(ElMessage.success).toHaveBeenLastCalledWith(expect.stringMatching(/本地.*写入/))
    expect(localCheck.text()).toContain('写入')
    await cloudCheck.trigger('click')
    await settle(wrapper)
    expect(http.post).toHaveBeenCalledWith(`${configUrl}/${cloud.id}/test`)
    expect(cloudCheck.text()).toContain('检查')
    expect(ElMessage.success).toHaveBeenLastCalledWith(expect.stringMatching(/必填项.*未验证.*连接/))
    expect(wrapper.text()).toContain('云端上传')
  })

  it('保存未完成时不能重复提交，失败保留本次草稿并避免重复提示', async () => {
    const wrapper = await mountConfigs([local])
    const dialog = await openForm(wrapper, action(tableRow(wrapper, 1), '编辑'))
    const pending = Promise.withResolvers()
    http.put.mockReturnValueOnce(pending.promise)
    await field(dialog, 'name').setValue('草稿')
    await submit(wrapper)
    await submit(wrapper)
    pending.reject(markUserReported(new Error('mock failure')))
    await settle(wrapper)
    expect(http.put).toHaveBeenCalledTimes(1)
    expect(ElMessage.error).not.toHaveBeenCalled()
    expect(field(wrapper.get('.el-dialog'), 'name').element.value).toBe('草稿')
  })

  it('检查失败不重复弹出请求层已报告的错误，关闭删除确认框也不报错', async () => {
    const wrapper = await mountConfigs([cloud])
    const row = tableRow(wrapper, 1)
    http.post.mockRejectedValueOnce(markUserReported(new Error('mock check failure')))
    await row.get('button').trigger('click')
    await settle(wrapper)
    ElMessageBox.confirm.mockRejectedValueOnce('close')
    await action(row, '删除').trigger('click')
    await settle(wrapper)
    expect(http.delete).not.toHaveBeenCalled()
    expect(ElMessage.error).not.toHaveBeenCalled()
    expect(ElMessage.success).not.toHaveBeenCalled()
  })
})
