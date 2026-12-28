<template>
  <section
    class="account-runtime-check"
    data-testid="account-runtime-check"
    aria-live="polite"
  >
    <el-divider content-position="left">
      {{ t('channelJourney.runtimeTitle') }}
    </el-divider>
    <p class="hint">
      {{ t('channelJourney.runtimeDescription') }}
    </p>
    <el-button
      type="primary"
      plain
      data-testid="runtime-check-start"
      :loading="loading"
      @click="runCheck"
    >
      {{ t('channelJourney.runRuntimeCheck') }}
    </el-button>
    <el-alert
      v-if="errorKey"
      class="runtime-check-message"
      type="warning"
      :closable="false"
      :title="t(errorKey)"
      data-testid="runtime-check-error"
    />
    <div
      v-if="result"
      class="runtime-check-result"
      data-testid="runtime-check-result"
    >
      <p>
        <strong>{{ t('channelJourney.savedAccount') }}：</strong>{{ result.account.name || `#${result.account.id}` }}
      </p>
      <p>
        <strong>{{ t('channelJourney.platformAssociation') }}：</strong>
        <span v-if="result.platformAccount">{{ result.platformAccount.account_name || result.platformAccount.name || '—' }}</span>
        <span v-else>{{ t('channelJourney.associationUnknown') }}</span>
      </p>
      <div
        v-if="result.modelStatuses.length"
        class="runtime-model-statuses"
      >
        <p
          v-for="status in result.modelStatuses"
          :key="status.module"
          class="runtime-model-status"
        >
          <strong>{{ t(`channelJourney.module.${status.module}`) }}：</strong>
          {{ statusLabel(status.value) }}
          <span v-if="status.value?.requested_model"> · {{ status.value.requested_model }}</span>
          <span v-if="status.value?.instance_id"> · {{ status.value.instance_id }}</span>
        </p>
      </div>
      <p class="hint">
        {{ t('channelJourney.runtimeScopeUnknown') }}
      </p>
      <p class="hint">
        {{ t('channelJourney.deliveryReceiptUnknown') }}
      </p>
    </div>
  </section>
</template>

<script setup>
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import channelAccountApi from '@/api/channelAccount'
import adapterAccountApi from '@/api/adapterAccount'
import { agentModelStatusApi } from '@/api/agentModelStatus'

const props = defineProps({
  accountId: {
    type: [Number, String],
    required: true
  }
})

const { t } = useI18n()
const loading = ref(false)
const errorKey = ref('')
const result = ref(null)
let requestRevision = 0

const moduleAgentFields = [
  { module: 'reply', field: 'auto_reply_agent_id' },
  { module: 'lead', field: 'lead_mining_agent_id' },
  { module: 'profile', field: 'customer_profile_agent_id' }
]

function unwrapPayload(payload) {
  return payload?.data ?? payload
}

function normalizedAccountId(value) {
  const accountId = Number(value)
  return Number.isSafeInteger(accountId) && accountId > 0 ? accountId : null
}

function statusLabel(status) {
  if (!status) return t('channelJourney.modelStatusUnknown')
  const unknown = t('channelJourney.modelStatusUnknown')
  const count = value => Number.isSafeInteger(value) && value >= 0 ? value : unknown
  const reasons = ['available', 'disabled', 'rate_limit', 'no_route', 'unselectable', 'unspecified', 'global_override', 'unregistered']
  const reason = reasons.includes(status.reason) ? t(`channelJourney.reasons.${status.reason}`) : unknown
  return t('channelJourney.providerStatus', { loaded: count(status.loaded), matching: count(status.matching), reason })
}

function findPlatformAccount(payload, accountId) {
  const list = Array.isArray(payload?.list) ? payload.list : []
  const total = Number(payload?.total)
  const listIsComplete = !Number.isSafeInteger(total) || total <= list.length
  if (!listIsComplete) return null

  const matches = list.filter((item) => normalizedAccountId(item.channel_account_id) === accountId)
  return matches.length === 1 ? matches[0] : null
}

async function runCheck() {
  const revision = ++requestRevision
  const accountId = normalizedAccountId(props.accountId)
  result.value = null
  errorKey.value = ''
  if (!accountId) {
    errorKey.value = 'channelJourney.invalidAccount'
    return
  }

  loading.value = true
  try {
    const account = unwrapPayload(await channelAccountApi.getAccount(accountId))
    if (revision !== requestRevision) return
    if (!account || normalizedAccountId(account.id) !== accountId) {
      errorKey.value = 'channelJourney.accountUnavailable'
      return
    }

    const groupCode = String(account.group_code || '').trim().toLowerCase()
    let platformAccount = null
    if (groupCode) {
      try {
        const platformPayload = unwrapPayload(await adapterAccountApi.list({
          group_code: groupCode,
          page: 1,
          page_size: 200
        }))
        if (revision !== requestRevision) return
        platformAccount = findPlatformAccount(platformPayload, accountId)
      } catch {
        if (revision !== requestRevision) return
      }
    }

    const bindings = moduleAgentFields
      .map(({ module, field }) => ({ module, agentId: normalizedAccountId(account[field]) }))
      .filter(({ agentId }) => agentId !== null)
    const modelResults = await Promise.all(bindings.map(async ({ module, agentId }) => {
      try {
        return {
          module,
          value: unwrapPayload(await agentModelStatusApi.get(accountId, { module, agent_id: agentId }))
        }
      } catch {
        return { module, value: null }
      }
    }))
    if (revision !== requestRevision) return

    result.value = { account, platformAccount, modelStatuses: modelResults }
  } catch {
    if (revision === requestRevision) errorKey.value = 'channelJourney.runtimeCheckFailed'
  } finally {
    if (revision === requestRevision) loading.value = false
  }
}

watch(() => props.accountId, () => {
  requestRevision += 1
  loading.value = false
  errorKey.value = ''
  result.value = null
})
</script>

<style scoped>
.account-runtime-check {
  margin-top: 16px;
}

.runtime-check-message,
.runtime-check-result {
  margin-top: 12px;
}

.runtime-model-statuses {
  display: grid;
  gap: 4px;
}

.runtime-model-status {
  margin: 0;
}
</style>
