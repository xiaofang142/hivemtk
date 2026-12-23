import { normalizedDisplayText, readableSpecification } from './supplyChainDisplay'

const sourceKinds = {
  supply_chain_items: 'item',
  supply_chain_matches: 'match',
  message_hub: 'source',
  supply_chain_manual_evidence: 'source',
  supply_chain_knowledge_facts: 'knowledge',
  suppliers: 'supplier',
  service_providers: 'service_provider',
  customers: 'customer',
  follow_up_reminders: 'followup',
  crm360: 'customer360'
}

export function assistantEvidenceKind(entry) {
  const objectType = normalizedDisplayText(entry?.object_type)
  if (objectType === 'supply_chain_item') return 'item'
  if (objectType === 'supply_chain_match') return 'match'
  if (objectType === 'source_evidence') return 'source'
  if (objectType === 'customer_knowledge') return 'knowledge'
  if (objectType === 'supplier') return 'supplier'
  if (objectType === 'service_provider') return 'service_provider'
  return sourceKinds[normalizedDisplayText(entry?.source)] || 'other'
}

export function assistantEvidenceSpecification(entry) {
  return readableSpecification(entry?.specification)
}

export function assistantEvidenceCounterpartSpecification(entry) {
  return readableSpecification(entry?.counterpart_specification)
}

export function hasStructuredAssistantEvidence(entry) {
  if (!entry) return false
  return Boolean(
    normalizedDisplayText(entry.title) ||
    normalizedDisplayText(entry.customer_name) ||
    normalizedDisplayText(entry.specification) ||
    normalizedDisplayText(entry.price) ||
    normalizedDisplayText(entry.item_state) ||
    normalizedDisplayText(entry.excerpt) ||
    normalizedDisplayText(entry.knowledge_field) ||
    normalizedDisplayText(entry.knowledge_value) ||
    normalizedDisplayText(entry.counterpart_title) ||
    normalizedDisplayText(entry.counterpart_customer_name) ||
    normalizedDisplayText(entry.counterpart_specification) ||
    normalizedDisplayText(entry.counterpart_price)
  )
}

export function assistantEvidenceShowsSnippet(entry) {
  if (!entry || !normalizedDisplayText(entry.snippet)) return false
  const kind = assistantEvidenceKind(entry)
  if (['supplier', 'service_provider', 'customer', 'followup', 'customer360'].includes(kind)) return true
  return !hasStructuredAssistantEvidence(entry)
}

export function assistantAnswerLines(text) {
  const cleaned = normalizedDisplayText(text)
    .replace(/[（(]\s*ref\s*[:：]\s*[^）)]+[）)]/gi, '')
    .replace(/ref\s*[:：]\s*[A-Za-z0-9_:-]+/gi, '')
    .replace(/[ \t]+/g, ' ')
  if (!cleaned) return []
  return cleaned
    .split(/\n+/)
    .map(line => line.trim())
    .filter(Boolean)
    .map(line => {
      const match = line.match(/^(?:[-*•·]|\d+[.、)])\s*(.*)$/)
      if (match) return { text: match[1].trim(), list: true }
      return { text: line, list: false }
    })
    .filter(line => line.text)
}

export function assistantEvidenceCards(evidence, citedRefs) {
  const cited = new Set((Array.isArray(citedRefs) ? citedRefs : []).map(String))
  return (Array.isArray(evidence) ? evidence : [])
    .map((entry, index) => ({
      ...entry,
      index,
      kind: assistantEvidenceKind(entry),
      cited: cited.has(String(entry?.ref || ''))
    }))
    .sort((a, b) => Number(b.cited) - Number(a.cited) || a.index - b.index)
}
