import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import channelCatalogApi from '@/api/channelCatalog.js'
import channelAccountApi from '@/api/channelAccount.js'
import { useChannelGroupStore } from '@/stores/channelGroup'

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
    const group = !byId && channel ? groupStore()?.find(channel) : null
    return accounts.value
      .filter((a) => {
        if (channel == null || channel === '') return true
        if (byId) return Number(a.channel_id) === Number(channel)
        if (group) return a.group_code === channel || a.channel_code === channel
        return a.channel_code === channel || a.group_code === channel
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
    const group = groupStore()?.find(s)
    if (group) return group.name || group.group_code
    const c = channelByCode.value[s]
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
