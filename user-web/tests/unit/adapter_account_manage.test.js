import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { nextTick } from 'vue'
import ElementPlus, { ElMessage, ElMessageBox } from 'element-plus'
import i18n from '@/i18n'
import AdapterAccountManage from '@/views/channels/adapter-account-manage.vue'
import { settle } from './settle-helper'

const api = vi.hoisted(() => ({
  list: vi.fn(),
  get: vi.fn(),
  create: vi.fn(),
  update: vi.fn(),
  remove: vi.fn(),
  setStatus: vi.fn(),
  testSend: vi.fn(),
  refreshToken: vi.fn(),
  registerWebhook: vi.fn()
}))

vi.mock('@/api/adapterAccount', () => ({ default: api }))
const push = vi.hoisted(() => vi.fn())
const accountOptions = vi.hoisted(() => vi.fn())
vi.mock('vue-router', () => ({ useRouter: () => ({ push }) }))
vi.mock('@/api/channelAccount', () => ({ default: { accountOptions } }))

const SelectStub = {
  name: 'ElSelect',
  props: { modelValue: [String, Number], disabled: Boolean, clearable: Boolean },
  emits: ['update:modelValue', 'change'],
  template: '<select :value="modelValue" :disabled="disabled" @change="$emit(\'update:modelValue\', $event.target.value); $emit(\'change\', $event.target.value)"><slot /></select>'
}
const OptionStub = {
  name: 'ElOption',
  props: { label: String, value: [String, Number] },
  template: '<option :value="value">{{ label }}</option>'
}

const rows = [
  {
    id: 1,
    group_code: 'feishu',
    account_name: '飞书应用',
    app_id: 'cli_app_1',
    app_secret_masked: '****cret',
    verification_token_masked: '****oken',
    encrypt_key_masked: '****-key',
    status: 1,
    webhook_enabled: true,
    ai_agent_enabled: true,
    channel_account_id: 11,
    identify_code: 'cid_feishu',
    callback_path: '/api/webhook/feishu/1?identify_code=cid_feishu'
  },
  {
    id: 2,
    group_code: 'wecom',
    account_name: '企微应用',
    corp_id: 'ww_corp',
    agent_id: 1002,
    corp_secret_masked: '****cret',
    status: 1,
    webhook_enabled: true,
    ai_agent_enabled: false,
    channel_account_id: 12,
    identify_code: 'cid_wecom',
    callback_path: '/api/webhook/wecom/2?identify_code=cid_wecom'
  },
  {
    id: 3,
    group_code: 'wecomcs',
    account_name: '客服应用',
    corp_id: 'ww_cs',
    open_kfid: 'wk_1',
    secret_masked: '****cret',
    token_masked: '****oken',
    aes_key_masked: '****-key',
    status: 0,
    webhook_enabled: false,
    ai_agent_enabled: true,
    channel_account_id: 13,
    identify_code: 'cid_cs',
    callback_path: '/api/webhook/wecomcs/3?identify_code=cid_cs'
  },
  {
    id: 4,
    group_code: 'telegram',
    account_name: 'TG 机器人',
    bot_username: 'tg_bot',
    bot_token_masked: '****6789',
    webhook_secret_masked: '****cret',
    webhook_url: 'https://example.com/api/webhook/telegram/4?identify_code=cid_tg',
    status: 1,
    webhook_enabled: true,
    ai_agent_enabled: true,
    channel_account_id: 14,
    identify_code: 'cid_tg',
    callback_path: '/api/webhook/telegram/4?identify_code=cid_tg'
  }
]

function mountPage(props = {}) {
  return mount(AdapterAccountManage, {
    props,
    attachTo: document.body,
    global: {
      plugins: [ElementPlus, i18n],
      stubs: {
        teleport: true,
        ElSelect: SelectStub,
        ElOption: OptionStub
      }
    }
  })
}

function findField(wrapper, key) {
  return wrapper.get(`[data-testid="adapter-field-${key}"]`)
}

beforeEach(() => {
  vi.clearAllMocks()
  i18n.global.locale.value = 'zh'
  api.list.mockResolvedValue({ list: rows, total: rows.length })
  accountOptions.mockImplementation(async ({ status }) => ({ list: status === 0
    ? [{ group_code: 'wecomcs', id: 13, name: '已停用客服号' }]
    : [{ group_code: 'feishu', id: 11, name: '咨询号' }, { group_code: 'telegram', id: 12, name: '错误分组同号' }] }))
  api.get.mockImplementation(async (group, id) => rows.find(row => row.group_code === group && row.id === id))
  api.create.mockResolvedValue({})
  api.update.mockResolvedValue({})
  api.remove.mockResolvedValue({})
  api.setStatus.mockResolvedValue({})
  api.testSend.mockResolvedValue({})
  api.refreshToken.mockResolvedValue({})
  api.registerWebhook.mockResolvedValue({})
  vi.spyOn(ElMessage, 'success').mockImplementation(() => ({ close: vi.fn() }))
  vi.spyOn(ElMessage, 'error').mockImplementation(() => ({ close: vi.fn() }))
  vi.spyOn(ElMessageBox, 'confirm').mockResolvedValue('confirm')
  Object.defineProperty(navigator, 'clipboard', {
    value: { writeText: vi.fn().mockResolvedValue(undefined) },
    configurable: true
  })
})

afterEach(() => {
  ElMessage.closeAll()
  vi.restoreAllMocks()
  document.body.innerHTML = ''
})

describe('平台应用凭据管理页', () => {
  it('按分组和关联ID显示业务账号名，包含停用账号，不以平台 ID 导航', async () => {
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      expect(wrapper.text()).toContain('咨询号')
      expect(wrapper.text()).toContain('已停用客服号')
      expect(wrapper.text()).not.toContain('错误分组同号')
      await wrapper.get('[data-testid="adapter-continue-feishu-1"]').trigger('click')
      expect(push).toHaveBeenCalledWith({ path: '/channels/accounts', query: { group_code: 'feishu', source: 'adapters', channel_account_id: '11' } })
    } finally {
      wrapper.unmount()
    }
  })

  it('关联不明支持重查并按组查找，不自动创建', async () => {
    api.list.mockResolvedValueOnce({ list: [{ ...rows[0], channel_account_id: undefined }], total: 1 })
    const wrapper = mountPage({ initialGroupCode: 'feishu' })
    try {
      await settle(wrapper)
      expect(wrapper.text()).toContain('关联尚未确认')
      expect(wrapper.find('[data-testid="adapter-continue-feishu-1"]').exists()).toBe(false)
      await wrapper.get('[data-testid="adapter-open-accounts"]').trigger('click')
      expect(push).toHaveBeenCalledWith({ path: '/channels/accounts', query: { group_code: 'feishu', source: 'adapters' } })
      await wrapper.get('[data-testid="adapter-check-feishu-1"]').trigger('click')
      await settle(wrapper)
      expect(wrapper.find('[data-testid="adapter-continue-feishu-1"]').exists()).toBe(true)
      expect(api.create).not.toHaveBeenCalled()
    } finally {
      wrapper.unmount()
    }
  })

  it('从分组进入时筛选和新增都使用该组，创建后仅通过确切关联继续', async () => {
    api.list.mockResolvedValue({ list: [], total: 0 })
    api.create.mockResolvedValueOnce({ ...rows[3], channel_account_id: 77 })
    const wrapper = mountPage({ initialGroupCode: 'telegram' })
    try {
      await settle(wrapper)
      expect(api.list).toHaveBeenCalledWith({ group_code: 'telegram' })
      await wrapper.get('[data-testid="adapter-create"]').trigger('click')
      await settle(wrapper)
      expect(wrapper.get('[data-testid="adapter-group-select"]').element.value).toBe('telegram')
      await findField(wrapper, 'account_name').setValue('业务机器人')
      await findField(wrapper, 'bot_token').setValue('private-token')
      await wrapper.get('[data-testid="adapter-save"]').trigger('click')
      await settle(wrapper)
      expect(push).not.toHaveBeenCalled()
      await wrapper.get('[data-testid="adapter-created-continue"]').trigger('click')
      expect(push).toHaveBeenCalledWith({ path: '/channels/accounts', query: { group_code: 'telegram', source: 'adapters', channel_account_id: '77' } })
      expect(api.create).toHaveBeenCalledTimes(1)
    } finally {
      wrapper.unmount()
    }
  })

  it('加载失败不显示可直接新增的空态，重试后允许切页', async () => {
    api.list.mockRejectedValueOnce(new Error('failed')).mockResolvedValueOnce({ list: [rows[0]], page: 1, page_size: 1, total: 2 })
      .mockResolvedValueOnce({ list: [rows[1]], page: 2, page_size: 1, total: 2 })
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      expect(wrapper.text()).not.toContain('暂无平台应用凭据')
      await wrapper.get('[data-testid="adapter-list-retry"]').trigger('click')
      await settle(wrapper)
      await wrapper.get('.el-pagination .btn-next').trigger('click')
      await settle(wrapper)
      expect(api.list).toHaveBeenLastCalledWith({ page: 2, page_size: 1 })
      expect(wrapper.text()).toContain('企微应用')
    } finally {
      wrapper.unmount()
    }
  })

  it('列表按统一接口加载并展示分组、关联渠道账号、识别码与掩码信息', async () => {
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      expect(api.list).toHaveBeenCalledWith({})
      const text = wrapper.text()
      expect(text).toContain('平台应用凭据')
      expect(text).toContain('飞书应用')
      expect(text).toContain('cli_app_1')
      expect(text).toContain('企微应用')
      expect(text).toContain('corp_id: ww_corp / agent_id: 1002')
      expect(text).toContain('tg_bot')
      expect(text).toContain('cid_feishu')
      expect(text).toContain('11')
      expect(text).not.toContain('****cret')
      expect(wrapper.findAll('tbody tr')).toHaveLength(4)
    } finally {
      wrapper.unmount()
    }
  })

  it('筛选条件传给统一列表接口并支持重置', async () => {
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      await wrapper.get('[data-testid="adapter-filter-group"]').setValue('telegram')
      await settle(wrapper)
      expect(api.list).toHaveBeenLastCalledWith({ group_code: 'telegram' })
      await wrapper.get('[data-testid="adapter-filter-keyword"]').setValue('bot')
      await wrapper.get('[data-testid="adapter-search"]').trigger('click')
      await settle(wrapper)
      expect(api.list).toHaveBeenLastCalledWith({ group_code: 'telegram', keyword: 'bot' })
      await wrapper.get('[data-testid="adapter-reset"]').trigger('click')
      await settle(wrapper)
      expect(api.list).toHaveBeenLastCalledWith({})
    } finally {
      wrapper.unmount()
    }
  })

  it('动态表单按所选平台切换字段并对齐后端字段名', async () => {
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      await wrapper.get('[data-testid="adapter-create"]').trigger('click')
      await nextTick()
      for (const key of ['account_name', 'app_id', 'app_secret', 'verification_token', 'encrypt_key', 'webhook_enabled', 'ai_agent_enabled']) {
        expect(wrapper.find(`[data-testid="adapter-field-${key}"]`).exists(), key).toBe(true)
      }
      expect(wrapper.find('[data-testid="adapter-field-corp_id"]').exists()).toBe(false)

      await wrapper.get('[data-testid="adapter-group-select"]').setValue('wecom')
      await nextTick()
      for (const key of ['account_name', 'corp_id', 'corp_secret', 'agent_id', 'agent_secret', 'callback_token', 'encoding_aes_key', 'webhook_enabled', 'ai_agent_enabled']) {
        expect(wrapper.find(`[data-testid="adapter-field-${key}"]`).exists(), key).toBe(true)
      }
      expect(wrapper.find('[data-testid="adapter-field-app_id"]').exists()).toBe(false)

      await wrapper.get('[data-testid="adapter-group-select"]').setValue('wecomcs')
      await nextTick()
      for (const key of ['account_name', 'corp_id', 'secret', 'open_kfid', 'token', 'aes_key', 'status', 'ai_agent_enabled']) {
        expect(wrapper.find(`[data-testid="adapter-field-${key}"]`).exists(), key).toBe(true)
      }
      expect(wrapper.find('[data-testid="adapter-field-callback_token"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="adapter-field-encoding_aes_key"]').exists()).toBe(false)

      await wrapper.get('[data-testid="adapter-group-select"]').setValue('telegram')
      await nextTick()
      for (const key of ['account_name', 'bot_token', 'bot_username', 'webhook_url', 'webhook_secret', 'webhook_enabled', 'ai_agent_enabled', 'status']) {
        expect(wrapper.find(`[data-testid="adapter-field-${key}"]`).exists(), key).toBe(true)
      }
    } finally {
      wrapper.unmount()
    }
  })

  it('创建飞书应用按字段提交统一 API 且不发送空凭据', async () => {
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      await wrapper.get('[data-testid="adapter-create"]').trigger('click')
      await nextTick()
      await findField(wrapper, 'account_name').setValue('新飞书应用')
      await findField(wrapper, 'app_id').setValue('cli_new')
      await findField(wrapper, 'app_secret').setValue('new-secret')
      await findField(wrapper, 'verification_token').setValue('verify-new')
      await wrapper.get('[data-testid="adapter-save"]').trigger('click')
      await settle(wrapper)
      expect(api.create).toHaveBeenCalledWith({
        group_code: 'feishu',
        account_name: '新飞书应用',
        app_id: 'cli_new',
        app_secret: 'new-secret',
        verification_token: 'verify-new',
        webhook_enabled: false,
        ai_agent_enabled: false
      })
      expect(api.create.mock.calls[0][0]).not.toHaveProperty('encrypt_key')
      expect(api.create.mock.calls[0][0]).not.toHaveProperty('encrypt_key_masked')
      expect(ElMessage.success).toHaveBeenCalled()
      expect(api.list).toHaveBeenCalledTimes(2)
    } finally {
      wrapper.unmount()
    }
  })

  it('创建企业微信客服使用 token/aes_key 字段名并提交状态', async () => {
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      await wrapper.get('[data-testid="adapter-create"]').trigger('click')
      await nextTick()
      await wrapper.get('[data-testid="adapter-group-select"]').setValue('wecomcs')
      await nextTick()
      await findField(wrapper, 'account_name').setValue('客服1')
      await findField(wrapper, 'corp_id').setValue('ww_cs_new')
      await findField(wrapper, 'secret').setValue('cs-secret')
      await findField(wrapper, 'open_kfid').setValue('wk_new')
      await findField(wrapper, 'token').setValue('callback-token')
      await findField(wrapper, 'aes_key').setValue('aes-key-value')
      await findField(wrapper, 'status').setValue('1')
      await wrapper.get('[data-testid="adapter-save"]').trigger('click')
      await settle(wrapper)
      const payload = api.create.mock.calls[0][0]
      expect(payload).toEqual({
        group_code: 'wecomcs',
        account_name: '客服1',
        corp_id: 'ww_cs_new',
        secret: 'cs-secret',
        open_kfid: 'wk_new',
        token: 'callback-token',
        aes_key: 'aes-key-value',
        status: 1,
        ai_agent_enabled: false
      })
      expect(payload).not.toHaveProperty('callback_token')
      expect(payload).not.toHaveProperty('encoding_aes_key')
    } finally {
      wrapper.unmount()
    }
  })

  it('编辑回填非凭据字段与掩码提示，凭据留空不提交、填写后提交新值', async () => {
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      await wrapper.get('[data-testid="adapter-edit-feishu-1"]').trigger('click')
      await settle(wrapper)
      expect(api.get).toHaveBeenCalledWith('feishu', 1)
      expect(findField(wrapper, 'account_name').element.value).toBe('飞书应用')
      expect(findField(wrapper, 'app_id').element.value).toBe('cli_app_1')
      expect(findField(wrapper, 'app_id').attributes('disabled')).toBeDefined()
      expect(findField(wrapper, 'app_secret').element.value).toBe('')
      expect(wrapper.get('[data-testid="adapter-masked-app_secret"]').text()).toContain('****cret')
      await findField(wrapper, 'account_name').setValue('飞书应用改名')
      await findField(wrapper, 'verification_token').setValue('verify-new')
      await wrapper.get('[data-testid="adapter-save"]').trigger('click')
      await settle(wrapper)
      expect(api.update).toHaveBeenCalledWith('feishu', 1, {
        group_code: 'feishu',
        account_name: '飞书应用改名',
        app_id: 'cli_app_1',
        verification_token: 'verify-new',
        webhook_enabled: true,
        ai_agent_enabled: true
      })
      const payload = api.update.mock.calls[0][2]
      expect(payload).not.toHaveProperty('app_secret')
      expect(payload).not.toHaveProperty('verification_token_masked')
    } finally {
      wrapper.unmount()
    }
  })

  it('启停、刷新令牌、注册 Webhook、测试发送和删除均调用统一 API', async () => {
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      await wrapper.get('[data-testid="adapter-toggle-feishu-1"]').trigger('click')
      await settle(wrapper)
      expect(api.setStatus).toHaveBeenCalledWith('feishu', 1, 0)

      await wrapper.get('[data-testid="adapter-refresh-feishu-1"]').trigger('click')
      await settle(wrapper)
      expect(api.refreshToken).toHaveBeenCalledWith('feishu', 1)

      await wrapper.get('[data-testid="adapter-register-webhook-telegram-4"]').trigger('click')
      await settle(wrapper)
      expect(api.registerWebhook).toHaveBeenCalledWith('telegram', 4, {})

      await wrapper.get('[data-testid="adapter-test-send-feishu-1"]').trigger('click')
      await nextTick()
      await wrapper.get('[data-testid="adapter-test-open_id"]').setValue('ou_1')
      await wrapper.get('[data-testid="adapter-test-content"]').setValue('hello')
      await wrapper.get('[data-testid="adapter-test-submit"]').trigger('click')
      await settle(wrapper)
      expect(api.testSend).toHaveBeenCalledWith('feishu', 1, { open_id: 'ou_1', content: 'hello' })

      await wrapper.get('[data-testid="adapter-delete-feishu-1"]').trigger('click')
      await settle(wrapper)
      expect(ElMessageBox.confirm).toHaveBeenCalled()
      expect(api.remove).toHaveBeenCalledWith('feishu', 1)
    } finally {
      wrapper.unmount()
    }
  })

  it('复制回调信息与列表加载失败提示', async () => {
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      await wrapper.get('[data-testid="adapter-copy-feishu-1"]').trigger('click')
      await settle(wrapper)
      expect(navigator.clipboard.writeText).toHaveBeenCalledWith('/api/webhook/feishu/1?identify_code=cid_feishu')
    } finally {
      wrapper.unmount()
    }
    api.list.mockRejectedValueOnce(new Error('boom'))
    const failedWrapper = mountPage()
    try {
      await settle(failedWrapper)
      expect(failedWrapper.text()).toContain('加载平台应用账号失败')
    } finally {
      failedWrapper.unmount()
    }
  })

  it('编辑其他平台时使用对应字段并保留留空凭据', async () => {
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      await wrapper.get('[data-testid="adapter-edit-wecom-2"]').trigger('click')
      await settle(wrapper)
      expect(findField(wrapper, 'account_name').element.value).toBe('企微应用')
      expect(findField(wrapper, 'corp_id').element.value).toBe('ww_corp')
      expect(findField(wrapper, 'agent_id').element.value).toBe('1002')
      expect(wrapper.get('[data-testid="adapter-masked-corp_secret"]').text()).toContain('****cret')
      await findField(wrapper, 'webhook_enabled').trigger('click')
      await wrapper.get('[data-testid="adapter-save"]').trigger('click')
      await settle(wrapper)
      const payload = api.update.mock.calls[0][2]
      expect(payload).toEqual({
        group_code: 'wecom',
        account_name: '企微应用',
        corp_id: 'ww_corp',
        agent_id: 1002,
        webhook_enabled: false,
        ai_agent_enabled: false
      })
      expect(payload).not.toHaveProperty('corp_secret')
      expect(payload).not.toHaveProperty('agent_secret')
      expect(payload).not.toHaveProperty('callback_token')
      expect(payload).not.toHaveProperty('encoding_aes_key')
    } finally {
      wrapper.unmount()
    }
  })
})
