const metricKeys = new Map([
  ['总线索', 'totalLeads'],
  ['今日线索', 'leadsToday'],
  ['总客户', 'totalCustomers'],
  ['总成单', 'totalOrders'],
  ['已验证线索', 'verifiedLeads'],
  ['验证率', 'verificationRate'],
  ['线索', 'leads'],
  ['客户', 'customers'],
  ['成单', 'orders']
])

function metricLabel(label, translate) {
  const key = metricKeys.get(label)
  return key ? translate(key) : label
}

const isCount = value => Number.isSafeInteger(value) && value >= 0

export function dailyCounts(dates, counts) {
  if (!Array.isArray(dates) || !Array.isArray(counts) || counts.length !== dates.length) return []
  return counts.map(value => isCount(value) ? value : null)
}

function dailyChange(today, trend) {
  const { dates, clues } = trend ?? {}
  const dailyLeads = dailyCounts(dates, clues)
  const yesterday = dailyLeads.at(-1)
  if (dailyLeads.length !== 30 || !dates.at(-1) || !yesterday || !isCount(today.value)) return null
  const change = Math.trunc((today.value - yesterday) / yesterday * 100)
  if (change !== today.trend || (change === 0 && today.value !== yesterday)) return null
  return change
}

function verificationRate(value, total, verified) {
  if (!isCount(total) || !total || !isCount(verified) || verified > total) return '—'
  if (value !== Math.trunc(verified / total * 100)) return '—'
  return value === 0 && verified > 0 ? '<1%' : `${value}%`
}

export function dashboardCards(dashboard, translate) {
  if (!Array.isArray(dashboard?.kpis)) return []
  const metrics = dashboard.kpis.filter(metric => metric?.label)
  const total = metrics.find(metric => metric.label === '总线索')?.value
  const verified = metrics.find(metric => metric.label === '已验证线索')?.value
  return metrics.map(metric => ({
    label: metricLabel(metric.label, translate),
    color: metric.color,
    value: metric.label === '验证率' ? verificationRate(metric.value, total, verified) : metric.value ?? '—',
    trend: metric.label === '今日线索' ? dailyChange(metric, dashboard.trend) : null
  }))
}

export function namedCounts(rows) {
  return Array.isArray(rows) ? rows.filter(row => typeof row?.name === 'string' && isCount(row.value)) : []
}

export function funnelCounts(rows, translate) {
  return namedCounts(rows).map(({ name, value }) => ({ name: metricLabel(name, translate), value }))
}

export function weeklyOrderRatios(conversion) {
  return [conversion?.thisWeek, conversion?.lastWeek].map(week => {
    if (!Array.isArray(week) || week.length !== 1 || !isCount(week[0]) || !week[0]) return null
    return week[0]
  })
}
