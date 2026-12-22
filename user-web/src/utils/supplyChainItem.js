function formatDateValue(value) {
  const text = String(value || '').trim()
  if (!text) return ''
  return text.length >= 10 ? text.slice(0, 10) : text
}

export function structuredPrice(item) {
  const priceMin = item?.price_min ?? item?.priceMin ?? ''
  const priceMax = item?.price_max ?? item?.priceMax ?? ''
  const currency = item?.currency ?? ''
  const unit = item?.unit ?? ''
  if (priceMin === '' && priceMax === '' && currency === '' && unit === '') return ''
  const range = priceMin && priceMax && String(priceMin) !== String(priceMax)
    ? `${priceMin}-${priceMax}`
    : String(priceMin || priceMax || '')
  const amount = [currency, range].filter(Boolean).join(' ')
  if (!amount) return unit ? String(unit) : ''
  return unit ? `${amount}/${unit}` : amount
}

export function priceText(item) {
  const base = String(item?.price || '').trim()
  const structured = structuredPrice(item)
  if (base && structured) {
    if (base.includes(structured)) return base
    return `${base} (${structured})`
  }
  return base || structured
}

export function itemLocationText(item) {
  return String(item?.location ?? '').trim()
}

export function itemValidityText(item) {
  const validFrom = formatDateValue(item?.valid_from ?? item?.validFrom)
  const validUntil = formatDateValue(item?.valid_until ?? item?.validUntil)
  if (validFrom && validUntil) return `${validFrom} ~ ${validUntil}`
  return validFrom || validUntil
}
