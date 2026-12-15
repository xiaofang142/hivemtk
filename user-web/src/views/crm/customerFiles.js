export const customerExportFields = [
  'id', 'name', 'phone', 'email', 'industry', 'source_account_id', 'owner_user_id', 'tags',
  'business_type', 'requirement_category', 'company_id', 'source_channel',
]

export function validCustomerUpload(file) {
  return Boolean(file && /\.csv$/i.test(file.name) && file.size > 0 && file.size <= 10 * 1024 * 1024)
}

export function customerExportParams(filters, format) {
  if (!['json', 'csv'].includes(format) || (filters.entity_type && filters.entity_type !== 'customer') || filters.entity_types) {
    throw new TypeError('customer-format')
  }
  const params = { entity_type: 'customer', format }
  for (const key of ['keyword', 'industry', 'source_account_id', 'owner_user_id', 'company_id', 'tag', 'business_type', 'requirement_category']) {
    const value = typeof filters[key] === 'string' ? filters[key].trim() : filters[key]
    if (value != null && typeof value !== 'string' && typeof value !== 'number') throw new TypeError('customer-filter')
    if (value) params[key] = value
  }
  if (filters.fields?.length) {
    if (!Array.isArray(filters.fields) || filters.fields.some(field => !customerExportFields.includes(field))) throw new TypeError('customer-fields')
    params.fields = filters.fields.join(',')
  }
  return params
}

export function customerFile(response, format) {
  if (format === 'csv' && response instanceof Blob && response.size && /^text\/csv(?:;|$)/i.test(response.type)) return response
  if (format === 'json' && Array.isArray(response?.rows) && response.rows.length === response.total) {
    return new Blob([JSON.stringify(response, null, 2)], { type: 'application/json;charset=utf-8' })
  }
  throw new TypeError('customer-file')
}

export function saveCustomerFile(response, format, filename) {
  const file = customerFile(response, format)
  const url = URL.createObjectURL(file)
  const link = document.createElement('a')
  link.href = url
  link.download = `${filename}.${format}`
  try {
    link.click()
  } finally {
    URL.revokeObjectURL(url)
  }
}
