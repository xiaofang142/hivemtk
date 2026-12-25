import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import channelCatalogApi from '@/api/channelCatalog.js'
import { useChannelGroupStore } from '@/stores/channelGroup'

const SOURCE_CHANNEL_LABELS = {
  douyin: '抖音',
  xiaohongshu: '小红书',
  kuaishou: '快手',
  xianyu: '闲鱼',
  tiktok: 'TikTok',
  jd: '京东',
  bilibili: 'B站',
  weibo: '微博',
  personal_wx: '个人微信',
  qq: 'QQ',
  pdd: '拼多多',
  taobao: '淘宝/天猫',
  douyin_shop: '抖店飞鸽',
  kuaishou_shop: '快手小店',
  shopee: 'Shopee',
  walmart_us: 'Walmart',
  wecom: '企业微信',
  wecomcs: '企业微信客服',
  feishu: '飞书',
  telegram: 'Telegram',
  whatsapp: 'WhatsApp',
  dingtalk: '钉钉',
  slack: 'Slack',
  onebot: 'OneBot',
  wecombot: '群机器人',
  wechat: '微信公众号',
  wechat_official: '微信公众号',
  custom: '通用回调',
  web: '网页会话',
  web_embed: '网页客服',
  sms: '短信',
  email: '邮件',
  card: '卡片消息'
}

export const useChannelCatalogStore = defineStore('channelCatalog', () => {
  const channels = ref([])
  const accounts = ref([])
  const ready = ref(false)
  const failed = ref(false)
  let pending = null

  function pickList(res) {
    return Array.isArray(res) ? res : (Array.isArray(res?.list) ? res.list : [])
  }

  function groupStore() {
    try {
      return useChannelGroupStore()
    } catch {
      return null
    }
  }

  async function load(force = false) {
    if (!force && ready.value) return
    if (pending) return pending
    pending = channelCatalogApi.catalog()
      .then((res) => {
        channels.value = pickList(res?.channels)
        accounts.value = pickList(res?.accounts)
        ready.value = true
        failed.value = false
      })
      .catch(() => {
        failed.value = true
      })
      .finally(() => { pending = null })
    return pending
  }

  async function ensure(force = false) {
    await load(force)
  }

  const channelOptions = computed(() => channels.value.map((c) => ({
    value: c.code,
    label: c.label || c.name || c.code,
    id: c.id,
    code: c.code,
    name: c.name
  })))

  function accountOptions(channel) {
    const groupCode = String(channel ?? '').trim().toLowerCase()
    return accounts.value
      .filter((a) => !groupCode || a.group_code === groupCode)
      .map((a) => ({
        value: a.id,
        label: a.label || a.name || a.identify_code || String(a.id),
        id: a.id,
        group_code: a.group_code || '',
        identify_code: a.identify_code,
        platform: a.platform || '',
        platform_account_id: a.platform_account_id || 0,
        credential_ready: a.credential_ready !== false
      }))
  }

  const accountById = computed(() => {
    const m = {}
    for (const a of accounts.value) m[a.id] = a
    return m
  })

  function channelLabel(value) {
    if (value == null || value === '') return ''
    const code = String(value).trim().toLowerCase()
    const group = groupStore()?.find(code)
    if (group) return group.name || group.group_code || code
    const c = channels.value.find((item) => item.code === code)
    if (c) return c.label || c.name || c.code
    if (SOURCE_CHANNEL_LABELS[code]) return SOURCE_CHANNEL_LABELS[code]
    return String(value)
  }

  function tagType(value) {
    if (value == null || value === '') return 'info'
    const group = groupStore()?.find(value)
    if (group) return groupStore().tagType(value)
    return 'info'
  }

  function accountLabel(id) {
    if (id == null || id === '') return ''
    const a = accountById.value[Number(id)]
    return a ? (a.label || a.name || a.identify_code || String(id)) : String(id)
  }

  function accountIdentifyCode(id) {
    const a = accountById.value[Number(id)]
    return a?.identify_code || ''
  }

  async function setTenantEnabled(groupCode, enabled) {
    await channelCatalogApi.setTenantEnabled(groupCode, enabled)
    await load(true)
  }

  function reset() {
    channels.value = []
    accounts.value = []
    ready.value = false
    failed.value = false
    pending = null
  }

  return {
    channels, accounts, ready, failed,
    channelOptions, accountOptions, accountById,
    ensure, load, reset,
    channelLabel, tagType, accountLabel, accountIdentifyCode, setTenantEnabled
  }
})
