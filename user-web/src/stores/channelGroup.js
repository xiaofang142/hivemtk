import { defineStore } from 'pinia'
import { computed, ref } from 'vue'

function pickList(payload) {
  if (Array.isArray(payload)) return payload
  if (Array.isArray(payload?.list)) return payload.list
  if (Array.isArray(payload?.data?.list)) return payload.data.list
  if (Array.isArray(payload?.data)) return payload.data
  return []
}

function normalizeCapabilities(raw) {
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return {}
  return raw
}

function normalizeGroup(raw = {}) {
  const code = raw.group_code || raw.groupCode || raw.code || ''
  return {
    ...raw,
    id: raw.id ?? null,
    group_code: String(code || ''),
    name: raw.name || raw.group_name || String(code || ''),
    direction: raw.direction || '',
    outbound_path: raw.outbound_path || '',
    mine_mode: raw.mine_mode || '',
    transports: Array.isArray(raw.transports) ? raw.transports : [],
    capabilities: normalizeCapabilities(raw.capabilities),
    experimental: raw.experimental === true,
    enabled: raw.enabled !== false,
    sort_order: Number(raw.sort_order ?? 0),
    remark: raw.remark || ''
  }
}

export const useChannelGroupStore = defineStore('channelGroup', () => {
  const groups = ref([])
  const allGroups = ref([])
  const ready = ref(false)
  const allReady = ref(false)
  const failed = ref(false)
  let pending = null
  let allPending = null

  function normalizeList(payload) {
    return pickList(payload)
      .map(normalizeGroup)
      .filter(group => group.group_code)
  }

  async function load(force = false) {
    if (!force && ready.value) return groups.value
    if (pending) return pending
    pending = (async () => {
      try {
        const { listChannelGroupOptions } = await import('@/api/channelGroup')
        const res = await listChannelGroupOptions()
        groups.value = normalizeList(res)
        ready.value = true
        failed.value = false
      } catch {
        failed.value = true
      }
      return groups.value
    })().finally(() => { pending = null })
    return pending
  }

  async function loadAll(force = false) {
    if (!force && allReady.value) return allGroups.value
    if (allPending) return allPending
    allPending = (async () => {
      try {
        const api = await import('@/api/channelGroup')
        if (typeof api.listChannelGroups !== 'function') {
          allGroups.value = groups.value.slice()
        } else {
          allGroups.value = normalizeList(await api.listChannelGroups())
        }
        allReady.value = true
      } catch {
        if (!allGroups.value.length) allGroups.value = groups.value.slice()
      }
      return allGroups.value
    })().finally(() => { allPending = null })
    return allPending
  }

  async function ensure(force = false) {
    await load(force)
  }

  async function ensureAll(force = false) {
    await Promise.all([load(force), loadAll(force)])
  }

  const options = computed(() => groups.value.map(group => ({
    value: group.group_code,
    label: group.name || group.group_code,
    group_code: group.group_code,
    id: group.id,
    name: group.name,
    direction: group.direction,
    outbound_path: group.outbound_path,
    capabilities: group.capabilities,
    enabled: group.enabled
  })))

  const byCode = computed(() => Object.fromEntries(groups.value.map(group => [group.group_code, group])))

  function find(code) {
    if (code == null || code === '') return null
    const normalized = String(code).trim()
    if (!normalized) return null
    return byCode.value[normalized] || allGroups.value.find(group => group.group_code === normalized) || null
  }

  function label(code, fallback = '') {
    const group = find(code)
    if (group) return group.name || group.group_code
    return fallback || (code == null ? '' : String(code))
  }

  function hasCapability(code, capability) {
    const group = find(code)
    return !!group && !!group.capabilities?.[capability]
  }

  function capabilityKeys(code) {
    const group = find(code)
    if (!group) return []
    return Object.keys(group.capabilities || {}).filter(key => !!group.capabilities[key])
  }

  function tagType(code) {
    const group = find(code)
    if (!group) return 'info'
    if (group.experimental) return 'warning'
    const direction = String(group.direction || '').toLowerCase()
    if (direction === 'both') return 'primary'
    if (direction === 'outbound') return 'warning'
    if (direction === 'inbound') return 'success'
    return group.enabled ? 'success' : 'info'
  }

  function reset() {
    groups.value = []
    allGroups.value = []
    ready.value = false
    allReady.value = false
    failed.value = false
    pending = null
    allPending = null
  }

  return {
    groups, allGroups, options, byCode, ready, allReady, failed,
    load, loadAll, ensure, ensureAll, find, label, hasCapability, capabilityKeys, tagType, reset
  }
})
