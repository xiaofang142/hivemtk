export function mapSovRows(list) {
  const rows = Array.isArray(list) ? list : (list?.list || list?.data || [])
  return rows.map((r) => ({
    brand: r.brand || '未知',
    mentions: Number(r.mentions || 0),
    total_mentions_all_brands: Number(r.total_mentions_all_brands || 0),
    sov_percent: Number(r.sov_percent || 0),
    avg_sentiment: r.avg_sentiment || 'neutral',
    is_own: r.is_own === true
  }))
}

export function ownBrandFromRows(rows) {
  return rows.find((r) => r.is_own)?.brand || ''
}

export function getSovWindowTrend(trend, row) {
  const brandKey = typeof row?.brand === 'string' ? row.brand.trim().toLowerCase() : ''
  if (!brandKey || typeof row.is_own !== 'boolean') return null

  const windowSov = (entries) => {
    if (!Array.isArray(entries)) return null
    const entry = entries.find(candidate =>
      typeof candidate?.brand === 'string' &&
      candidate.brand.trim().toLowerCase() === brandKey &&
      candidate.is_own === row.is_own
    )
    const percentage = entry?.sov_percent
    if (typeof percentage !== 'number' && typeof percentage !== 'string') return null
    if (typeof percentage === 'string' && !percentage.trim()) return null
    const value = Number(percentage)
    return Number.isFinite(value) ? value : null
  }

  const current = windowSov(trend?.current)
  const previous = windowSov(trend?.previous)
  if (current === null || previous === null) return null
  return Number((current - previous).toFixed(2))
}
