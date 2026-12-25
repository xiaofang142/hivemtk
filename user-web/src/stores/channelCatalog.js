import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import channelCatalogApi from '@/api/channelCatalog.js'
import channelAccountApi from '@/api/channelAccount.js'
import { useChannelGroupStore } from '@/stores/channelGroup'

const LEGACY_SOURCE_CHANNEL_LABELS = {
  douyin: '抖音',
  douyin_web: '抖音',
  xiaohongshu: '小红书',
  xhs: '小红书',
  xhs_web: '小红书',
  xiaohongshu_web: '小红书',
  personal_wx: '个人微信',
  wx_personal: '个人微信',
  wechat_personal: '个人微信',
  wechat: '微信公众号',
  weixin: '微信公众号',
  wechat_official: '微信公众号',
  wecom: '企业微信',
  wecom_cs: '企业微信',
  qywx: '企业微信',
  wechat_work: '企业微信',
  work_weixin: '企业微信',
  wecomcs: '企业微信客服',
  qq: 'QQ',
  kuaishou: '快手',
  xianyu: '闲鱼',
  tiktok: 'TikTok',
  jd: '京东',
  bilibili: 'B站',
  weibo: '微博',
  pdd: '拼多多',
  taobao: '淘宝/天猫',
  tmall: '淘宝/天猫',
  douyin_shop: '抖店飞鸽',
  kuaishou_shop: '快手小店',
  shopee: 'Shopee',
  walmart_us: 'Walmart',
  telegram: 'Telegram',
  tg: 'Telegram',
  whatsapp: 'WhatsApp',
  feishu: '飞书',
  lark: '飞书',
  dingtalk: '钉钉',
  slack: 'Slack',
  onebot: 'OneBot',
  wecombot: '群机器人',
  wecom_listener: '企业微信',
  web: '网页客服',
  web_embed: '网页',
  sms: '短信',
  email: '邮件',
  card: '卡片消息',
  custom: '通用回调'
}

const SOURCE_GROUP_LABELS = {
  sagex: 'SageX 采集与桥接',
  telegram: 'Telegram API',
  whatsapp: 'WhatsApp Cloud API',
  wecom: '企业微信自建应用',
  wecomcs: '企业微信客服',
  feishu: '飞书开放平台',
  dingtalk: '钉钉机器人',
  slack: 'Slack',
  onebot: 'OneBot',
  wecombot: '群机器人',
  wechat_official: '微信公众号',
  custom: '通用回调',
  web: '网页会话',
  sms: '短信通道',
  email: '邮件通道',
  card: '卡片消息'
}

const SOURCE_CHANNEL_GROUP_ALIASES = {
  douyin: 'sagex',
  douyin_web: 'sagex',
  xiaohongshu: 'sagex',
  xhs: 'sagex',
  xhs_web: 'sagex',
  xiaohongshu_web: 'sagex',
  personal_wx: 'sagex',
  wx_personal: 'sagex',
  wechat_personal: 'sagex',
  qq: 'sagex',
  kuaishou: 'sagex',
  xianyu: 'sagex',
  tiktok: 'sagex',
  jd: 'sagex',
  bilibili: 'sagex',
  weibo: 'sagex',
  pdd: 'sagex',
  taobao: 'sagex',
  tmall: 'sagex',
  douyin_shop: 'sagex',
  kuaishou_shop: 'sagex',
  shopee: 'sagex',
  walmart_us: 'sagex',
  wecom_listener: 'sagex',
  wechat: 'wechat_official',
  weixin: 'wechat_official',
  wecom: 'wecom',
  wecom_cs: 'wecom',
  qywx: 'wecom',
  wechat_work: 'wecom',
  work_weixin: 'wecom',
  tg: 'telegram',
  lark: 'feishu',
  web_embed: 'web'
}

export const useChannelCatalogStore = defineStore('channelCatalog', () => {
  const channels = ref([])
  const accounts = ref([])
  const allChannels = ref([])
  const ready = ref(false)
  const failed = ref(false)
  let pending = null
  let allPending = null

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

  async function loadAllChannels(force = false) {
    if (!force && allChannels.value.length) return
    if (allPending) return allPending
    allPending = channelAccountApi.listChannels()
      .then((res) => { allChannels.value = pickList(res) })
      .catch(() => {})
      .finally(() => { allPending = null })
    return allPending
  }

  async function ensure(force = false) {
    await Promise.all([load(force), loadAllChannels(force)])
  }

  const channelOptions = computed(() => channels.value.map((c) => ({
    value: c.code,
    label: c.label || c.name || c.code,
    id: c.id,
    code: c.code,
    name: c.name
  })))

  function accountOptions(channel) {
    const byId = typeof channel === 'number' || /^\d+$/.test(String(channel || ''))
    const rawChannel = byId ? '' : String(channel ?? '').trim()
    const normalizedChannel = rawChannel.toLowerCase()
    const groupCode = SOURCE_CHANNEL_GROUP_ALIASES[normalizedChannel] || normalizedChannel
    const group = normalizedChannel ? groupStore()?.find(groupCode) : null
    return accounts.value
      .filter((a) => {
        if (channel == null || channel === '') return true
        if (byId) return Number(a.channel_id) === Number(channel)
        if (group) return a.group_code === group.group_code || a.channel_code === normalizedChannel || a.channel_code === rawChannel
        return a.channel_code === normalizedChannel || a.channel_code === rawChannel || a.group_code === normalizedChannel || a.group_code === groupCode
      })
      .map((a) => ({
        value: a.id,
        label: a.label || a.name || a.identify_code || String(a.id),
        id: a.id,
        channel_id: a.channel_id,
        channel_code: a.channel_code,
        group_code: a.group_code || '',
        identify_code: a.identify_code,
        platform: a.platform || '',
        platform_account_id: a.platform_account_id || 0,
        credential_ready: a.credential_ready !== false
      }))
  }

  const channelByCode = computed(() => {
    const m = {}
    for (const c of allChannels.value) m[c.code] = c
    for (const c of channels.value) if (!m[c.code]) m[c.code] = c
    return m
  })
  const channelById = computed(() => {
    const m = {}
    for (const c of allChannels.value) m[c.id] = c
    for (const c of channels.value) if (!m[c.id]) m[c.id] = c
    return m
  })
  const accountById = computed(() => {
    const m = {}
    for (const a of accounts.value) m[a.id] = a
    return m
  })

  function channelLabel(value) {
    if (value == null || value === '') return ''
    const s = String(value)
    if (/^\d+$/.test(s)) {
      const c = channelById.value[Number(s)]
      if (c) return c.label || c.name || c.code
      const a = accountById.value[Number(s)]
      if (a) return a.label || a.name || a.channel_code
      return s
    }
    const normalized = s.trim().toLowerCase()
    const group = groupStore()?.find(normalized)
    if (group) return group.name || group.group_code
    if (LEGACY_SOURCE_CHANNEL_LABELS[normalized]) return LEGACY_SOURCE_CHANNEL_LABELS[normalized]
    const aliasGroup = groupStore()?.find(SOURCE_CHANNEL_GROUP_ALIASES[normalized])
    if (aliasGroup) return aliasGroup.name || aliasGroup.group_code
    const groupKey = SOURCE_CHANNEL_GROUP_ALIASES[normalized] || normalized
    if (SOURCE_GROUP_LABELS[groupKey]) return SOURCE_GROUP_LABELS[groupKey]
    const c = channelByCode.value[s] || channelByCode.value[normalized]
    if (c) return c.label || c.name || c.code
    return s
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

  async function setTenantEnabled(id, enabled) {
    await channelCatalogApi.setTenantEnabled(id, enabled)
    await Promise.all([load(true), loadAllChannels(true)])
  }

  function reset() {
    channels.value = []
    accounts.value = []
    allChannels.value = []
    ready.value = false
    failed.value = false
    pending = null
    allPending = null
  }

  return {
    channels, accounts, allChannels, ready, failed,
    channelOptions, accountOptions, channelByCode, channelById, accountById,
    ensure, load, loadAllChannels, reset,
    channelLabel, tagType, accountLabel, accountIdentifyCode, setTenantEnabled
  }
})
