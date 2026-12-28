import { ElMessageBox } from 'element-plus'

export function sameModelEndpoint(left, right) {
  return left.base_url.trim() === right.base_url.trim() && left.model.trim() === right.model.trim()
}

export function keepsSingleAccountShape(original, accounts) {
  return original.length === 1 && original[0].legacy && accounts.length === 1 && original[0]._key === accounts[0]._key
}

export function accountKeyIssues(original, accounts, t) {
  const inherited = new Set()
  const single = keepsSingleAccountShape(original, accounts)
  return accounts.map((account, index) => {
    const number = index + 1
    const replacement = account.api_key.trim()
    if (replacement === '__CLEAR_API_KEY__') return t('modelJourney.invalidKey', { number })
    if (replacement) return ''
    const saved = original.find(row => row._key === account._key)
    if (saved?.api_key_set && !sameModelEndpoint(saved, account)) return t('modelJourney.changedEndpoint', { number })
    if (single) return ''
    if (saved?.legacy && saved.api_key_set) return t('modelJourney.legacyKey', { number })
    const canInherit = row => row?.api_key_set && !row.legacy && !inherited.has(row._key) && sameModelEndpoint(row, account)
    const match = canInherit(original[index]) ? original[index] : original.find(canInherit)
    if (match) inherited.add(match._key)
    if (match?._key !== (saved?.api_key_set ? saved._key : undefined)) return t('modelJourney.ambiguousKey', { number })
    return ''
  })
}

export function clearAccountDrafts(accounts) {
  for (const account of accounts) account.api_key = ''
}

export async function confirmModelSourceChange(previous, next, t) {
  if (!previous || previous === next) return
  await ElMessageBox.confirm(
    t(next === 'platform' ? 'modelJourney.switchPlatform' : 'modelJourney.switchDirect'),
    t('modelJourney.switchTitle'),
    { type: 'warning', confirmButtonText: t('modelJourney.confirmSwitch'), cancelButtonText: t('modelJourney.cancel') }
  )
}
