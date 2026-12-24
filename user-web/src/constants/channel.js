export const CHANNEL_GROUP_DIRECTION_TAG_TYPE = Object.freeze({
  inbound: 'success',
  outbound: 'warning',
  both: 'primary'
})

export function channelGroupTagType(group) {
  if (!group) return 'info'
  if (group.experimental) return 'warning'
  const direction = String(group.direction || '').toLowerCase()
  return CHANNEL_GROUP_DIRECTION_TAG_TYPE[direction] || 'info'
}

export function channelGroupCapabilityKeys(group) {
  if (!group || !group.capabilities || typeof group.capabilities !== 'object' || Array.isArray(group.capabilities)) return []
  return Object.keys(group.capabilities).filter(key => !!group.capabilities[key])
}

export function channelGroupTransportList(group) {
  if (!group || !Array.isArray(group.transports)) return []
  return group.transports.filter(item => typeof item === 'string' && item.trim())
}

export default {
  CHANNEL_GROUP_DIRECTION_TAG_TYPE,
  channelGroupTagType,
  channelGroupCapabilityKeys,
  channelGroupTransportList
}
