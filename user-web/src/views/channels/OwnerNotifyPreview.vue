<template>
  <section
    class="owner-notify-preview"
    data-testid="owner-notify-preview"
  >
    <el-button
      link
      type="primary"
      :loading="loading"
      data-testid="owner-notify-preview-start"
      @click="loadPreview"
    >
      {{ attempted ? t('employeeJourney.ownerPreviewRefresh') : t('employeeJourney.ownerPreviewStart') }}
    </el-button>
    <div
      v-if="attempted"
      class="owner-notify-preview-results"
      aria-live="polite"
    >
      <div
        v-for="owner in owners"
        :key="owner.key"
        class="owner-notify-preview-row"
      >
        <strong>{{ owner.employee?.real_name || owner.employee?.username || t('employeeJourney.ownerPreviewHistorical') }}</strong>
        <span v-if="!owner.employee">{{ t('employeeJourney.ownerPreviewHistorical') }}</span>
        <span v-else-if="owner.disabled">{{ t('employeeJourney.ownerDisabled') }}</span>
        <span v-else-if="loading && !results[owner.key]">{{ t('employeeJourney.ownerPreviewLoading') }}</span>
        <span v-else-if="results[owner.key] === null">{{ t('employeeJourney.ownerPreviewUnknown') }}</span>
        <template v-else-if="results[owner.key]">
          <span v-if="!visibleChannels(results[owner.key]).length">{{ t('employeeJourney.ownerPreviewNoPreferences') }}</span>
          <div
            v-for="channel in visibleChannels(results[owner.key])"
            :key="channel"
            class="owner-notify-channel"
          >
            <span>{{ channelLabel(channel) }}</span>
            <span v-if="channel !== 'in_app'">{{ senderSource(results[owner.key], channel) }}</span>
            <span>{{ readinessLabel(results[owner.key], channel) }}</span>
          </div>
          <span v-if="readinessGapCount(results[owner.key])">
            {{ t('employeeJourney.ownerPreviewGapCount', { count: readinessGapCount(results[owner.key]) }) }}
          </span>
        </template>
      </div>
      <span
        v-if="retryAvailable"
        class="owner-notify-preview-unknown"
        data-testid="owner-notify-preview-retry"
      >
        {{ t('employeeJourney.ownerPreviewCanRetry') }}
      </span>
    </div>
  </section>
</template>

<script setup>
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { getUserNotifySettings } from '@/api/systemUser.js'

const props = defineProps({
  ownerIds: { type: Array, default: () => [] },
  employees: { type: Array, default: () => [] }
})

const { t } = useI18n()
const results = ref({})
const loading = ref(false)
const attempted = ref(false)
let requestRevision = 0

const validOwnerId = (value) => {
  const id = String(value ?? '').trim()
  return /^[1-9]\d*$/.test(id) && Number.isSafeInteger(Number(id)) ? id : ''
}

const owners = computed(() => {
  const employeesById = new Map(props.employees.map((employee) => [validOwnerId(employee?.id), employee]))
  const uniqueIds = [...new Set(props.ownerIds.map((value) => String(value ?? '').trim()).filter(Boolean))]
  return uniqueIds.map((id) => {
    const employee = validOwnerId(id) ? employeesById.get(id) || null : null
    const disabled = employee?.enabled === false || [0, '0', 'disabled', 'inactive'].includes(employee?.status)
    return { key: id, employee, disabled }
  })
})

const ownerInput = computed(() => JSON.stringify([
  props.ownerIds.map(validOwnerId),
  props.employees.map((employee) => [validOwnerId(employee?.id), employee?.real_name, employee?.username, employee?.status, employee?.enabled])
]))

watch(ownerInput, () => {
  requestRevision += 1
  results.value = {}
  attempted.value = false
  loading.value = false
})

const channelNames = {
  in_app: 'employeeJourney.inAppChannel',
  wecom: 'employeeJourney.wecomChannel',
  feishu: 'employeeJourney.feishuChannel',
  telegram: 'employeeJourney.telegramChannel'
}

const channelLabel = (channel) => t(channelNames[channel] || 'employeeJourney.ownerPreviewUnknownChannel')
const visibleChannels = (settings) => (Array.isArray(settings?.channels) ? settings.channels : [])
  .filter((channel) => Object.hasOwn(channelNames, channel))
const readinessLabel = (settings, channel) => {
  if (settings?.channel_ready?.[channel] === true) return t('employeeJourney.ownerPreviewReady')
  if (settings?.channel_ready?.[channel] === false) return t('employeeJourney.ownerPreviewNeedsReview')
  return t('employeeJourney.ownerPreviewUnknown')
}
const senderSource = (settings, channel) => Number(settings?.sender_bindings?.[channel]) > 0
  ? t('employeeJourney.ownerPreviewPersonalSender')
  : t('employeeJourney.ownerPreviewTenantSender')
const readinessGapCount = (settings) => Array.isArray(settings?.readiness_gaps) ? settings.readiness_gaps.length : 0
const retryAvailable = computed(() => owners.value.some((owner) => owner.employee && results.value[owner.key] === null))

async function loadPreview() {
  if (loading.value) return
  const revision = ++requestRevision
  attempted.value = true
  loading.value = true
  const requests = owners.value.map(async (owner) => {
    if (!owner.employee || owner.disabled) return [owner.key, undefined]
    try {
      const response = await getUserNotifySettings(Number(owner.key))
      const settings = response?.data ?? response
      if (settings?.user_id != null && Number(settings.user_id) !== Number(owner.key)) return [owner.key, null]
      if (!settings || typeof settings !== 'object' || Array.isArray(settings)) return [owner.key, null]
      return [owner.key, settings]
    } catch {
      return [owner.key, null]
    }
  })
  const entries = await Promise.all(requests)
  if (revision !== requestRevision) return
  const nextResults = {}
  for (const [ownerId, settings] of entries) {
    if (settings !== undefined) nextResults[ownerId] = settings
  }
  results.value = nextResults
  loading.value = false
}
</script>

<style scoped>
.owner-notify-preview { display: grid; justify-items: start; gap: 6px; margin-top: 6px; }
.owner-notify-preview-results { display: grid; gap: 8px; width: 100%; }
.owner-notify-preview-row { display: grid; gap: 4px; padding: 8px 10px; border: 1px solid var(--el-border-color-lighter); border-radius: 6px; }
.owner-notify-channel { display: flex; flex-wrap: wrap; gap: 8px; color: var(--el-text-color-secondary); font-size: 12px; }
.owner-notify-preview-unknown { color: var(--el-color-warning); font-size: 12px; }
</style>
