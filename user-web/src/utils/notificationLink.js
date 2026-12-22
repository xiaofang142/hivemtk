export function internalNotificationRoute(link, origin = window.location.origin) {
  const raw = String(link || '').trim()
  if (!raw || raw.startsWith('//')) return ''
  if (raw.startsWith('#/')) return raw.slice(1)
  if (raw.startsWith('/')) return raw
  try {
    const parsed = new URL(raw, origin)
    if (parsed.origin !== origin) return ''
    if (parsed.hash.startsWith('#/')) return parsed.hash.slice(1)
    if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') return ''
    return parsed.pathname + parsed.search
  } catch {
    return ''
  }
}
