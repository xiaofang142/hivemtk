<template>
  <div
    class="channel-access"
    data-testid="channel-access"
  >
    <el-alert
      type="info"
      :closable="false"
      show-icon
      class="access-separation"
      :title="t('channelAccess.separationTitle')"
      :description="t('channelAccess.separationDescription')"
    />
    <el-alert
      v-if="failed"
      type="error"
      :closable="false"
      show-icon
      :title="t('channelAccess.loadFailed')"
      class="access-alert"
    />
    <section
      v-if="adapterLookup.status !== 'idle'"
      class="adapter-lookup"
      data-testid="channel-access-adapter-lookup"
      aria-live="polite"
    >
      <el-alert
        v-if="adapterLookup.status === 'error'"
        type="warning"
        :closable="false"
        :title="t('channelJourney.adapterLookupFailed')"
      />
      <el-alert
        v-else-if="adapterLookup.status === 'ambiguous'"
        type="warning"
        :closable="false"
        :title="t('channelJourney.adapterAssociationUnconfirmed')"
      />
      <p
        v-if="adapterLookup.status === 'loading'"
        class="hint"
      >
        {{ t('channelJourney.adapterLookupLoading') }}
      </p>
      <p
        v-else-if="adapterLookup.status === 'empty'"
        class="hint"
      >
        {{ t('channelJourney.adapterAccountsNotFound') }}
      </p>
      <el-button
        v-if="['error', 'ambiguous'].includes(adapterLookup.status)"
        data-testid="channel-access-retry"
        :loading="adapterLookup.status === 'loading'"
        @click="inspectAdapterAccounts(adapterLookup.groupCode)"
      >
        {{ t('channelJourney.retry') }}
      </el-button>
      <div
        v-if="adapterLookup.status === 'ambiguous'"
        class="adapter-candidates"
      >
        <el-button
          v-for="candidate in adapterLookup.candidates"
          :key="candidate.accountId"
          link
          type="primary"
          :data-testid="`channel-access-account-${candidate.accountId}`"
          @click="openLinkedAccount(adapterLookup.groupCode, candidate.accountId)"
        >
          {{ candidate.label }}
        </el-button>
      </div>
      <el-button
        v-if="['empty', 'ambiguous'].includes(adapterLookup.status)"
        data-testid="channel-access-browse"
        @click="openChannelAccountsForGroup(adapterLookup.groupCode)"
      >
        {{ t('channelJourney.adapterBrowseByGroup') }}
      </el-button>
    </section>
    <div class="access-grid">
      <el-card
        v-for="group in groups.groups"
        :key="group.group_code"
        shadow="never"
        class="access-card"
        :data-testid="`channel-access-${group.group_code}`"
      >
        <template #header>
          <div class="access-card-head">
            <span>{{ group.name || group.group_code }}</span>
            <el-tag
              size="small"
              :type="group.enabled ? 'success' : 'info'"
            >
              {{ group.enabled ? t('channelAccess.enabled') : t('channelAccess.disabled') }}
            </el-tag>
          </div>
        </template>
        <p class="access-description">
          {{ group.remark || t('channelAccess.groupDescription') }}
        </p>
        <details class="access-technical">
          <summary>{{ t('channelAccess.technicalDetails') }}</summary>
          <dl class="access-capabilities">
            <dt>{{ t('channelAccess.groupCode') }}</dt>
            <dd>{{ group.group_code }}</dd>
            <dt>{{ t('channelAccess.direction') }}</dt>
            <dd>{{ directionLabel(group.direction) }}</dd>
            <dt>{{ t('channelAccess.outboundPath') }}</dt>
            <dd>{{ group.outbound_path || '-' }}</dd>
            <dt>{{ t('channelAccess.mineMode') }}</dt>
            <dd>{{ group.mine_mode || '-' }}</dd>
            <dt>{{ t('channelAccess.transports') }}</dt>
            <dd>{{ group.transports.length ? group.transports.join(' / ') : '-' }}</dd>
            <dt>{{ t('channelAccess.capabilities') }}</dt>
            <dd>
              <el-tag
                v-for="capability in channelGroupCapabilityKeys(group)"
                :key="capability"
                size="small"
                type="info"
                class="capability-tag"
              >
                {{ capability }}
              </el-tag>
              <span v-if="!channelGroupCapabilityKeys(group).length">-</span>
            </dd>
          </dl>
        </details>
        <div class="access-actions">
          <el-button
            type="primary"
            :data-testid="`channel-access-configure-${group.group_code}`"
            @click="openChannelAccounts(group)"
          >
            {{ t('channelAccess.openAccounts') }}
          </el-button>
          <el-button
            v-if="isAdapterGroup(group.group_code)"
            type="primary"
            plain
            :data-testid="`channel-access-adapters-${group.group_code}`"
            @click="openAdapterAccounts(group)"
          >
            {{ t('adapterAccounts.entryButton') }}
          </el-button>
        </div>
      </el-card>
    </div>
    <el-card
      shadow="never"
      class="access-next"
    >
      <span>{{ t('channelAccess.nextStep') }}</span>
      <el-button
        v-if="permission.hasGrantedMenuPath('/system/users')"
        link
        type="primary"
        @click="openEmployeeNotify"
      >
        {{ t('channelAccess.openEmployeeNotify') }}
      </el-button>
    </el-card>
  </div>
</template>

<script setup>
import { computed, onMounted, reactive } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import adapterAccountApi from '@/api/adapterAccount'
import { usePermissionStore } from '@/stores/permission'
import { useChannelGroupStore } from '@/stores/channelGroup'
import { channelGroupCapabilityKeys } from '@/constants/channel'

const { t } = useI18n()
const router = useRouter()
const permission = usePermissionStore()
const groups = useChannelGroupStore()
const failed = computed(() => groups.failed)
const adapterLookup = reactive({ status: 'idle', groupCode: '', candidates: [] })
let adapterLookupRevision = 0

function directionLabel(direction) {
  const value = String(direction || '').toLowerCase()
  if (value === 'inbound') return t('channelAccess.directions.inbound')
  if (value === 'outbound') return t('channelAccess.directions.outbound')
  if (value === 'both') return t('channelAccess.directions.both')
  return direction || '-'
}

function isAdapterGroup(groupCode) {
  return ['feishu', 'wecom', 'wecomcs', 'telegram'].includes(String(groupCode || '').toLowerCase())
}

function invalidateAdapterLookup() {
  adapterLookupRevision += 1
  adapterLookup.status = 'idle'
  adapterLookup.groupCode = ''
  adapterLookup.candidates = []
}

function openChannelAccountsForGroup(groupCode) {
  invalidateAdapterLookup()
  router.push({ path: '/channels/accounts', query: { group_code: groupCode, source: 'access' } })
}

function openLinkedAccount(groupCode, accountId) {
  invalidateAdapterLookup()
  router.push({
    path: '/channels/accounts',
    query: { group_code: groupCode, source: 'access', channel_account_id: String(accountId) }
  })
}

function normalizedBusinessAccountId(value) {
  const raw = String(value ?? '').trim()
  return /^[1-9]\d*$/.test(raw) && Number.isSafeInteger(Number(raw)) ? Number(raw) : null
}

async function inspectAdapterAccounts(groupCode) {
  const normalizedGroupCode = String(groupCode || '').trim().toLowerCase()
  const revision = ++adapterLookupRevision
  adapterLookup.status = 'loading'
  adapterLookup.groupCode = normalizedGroupCode
  adapterLookup.candidates = []
  if (!normalizedGroupCode) {
    adapterLookup.status = 'error'
    return
  }

  try {
    const firstPage = await adapterAccountApi.list({ group_code: normalizedGroupCode, page: 1, page_size: 200 })
    if (revision !== adapterLookupRevision) return
    const firstRows = Array.isArray(firstPage?.list) ? firstPage.list : []
    const pageSize = Number.isSafeInteger(Number(firstPage?.page_size)) && Number(firstPage.page_size) > 0
      ? Number(firstPage.page_size)
      : 200
    const total = Number.isSafeInteger(Number(firstPage?.total)) && Number(firstPage.total) >= firstRows.length
      ? Number(firstPage.total)
      : firstRows.length
    const pageCount = Math.ceil(total / pageSize)
    const rows = [...firstRows]
    for (let page = 2; page <= pageCount; page += 1) {
      const response = await adapterAccountApi.list({ group_code: normalizedGroupCode, page, page_size: pageSize })
      if (revision !== adapterLookupRevision) return
      if (Array.isArray(response?.list)) rows.push(...response.list)
    }

    if (rows.length === 0) {
      adapterLookup.status = 'empty'
      return
    }

    const linkedIDs = rows.map((row) => normalizedBusinessAccountId(row.channel_account_id))
    if (rows.length !== total || linkedIDs.some((accountId) => accountId === null)) {
      adapterLookup.status = 'ambiguous'
      return
    }

    const candidates = [...new Set(linkedIDs)].map((accountId) => {
      const row = rows.find((candidate) => normalizedBusinessAccountId(candidate.channel_account_id) === accountId)
      return {
        accountId,
        label: row?.account_name || row?.name || t('channelJourney.adapterCandidate', { id: accountId })
      }
    })
    if (rows.length === 1 && candidates.length === 1) {
      openLinkedAccount(normalizedGroupCode, candidates[0].accountId)
      return
    }

    adapterLookup.status = 'ambiguous'
    adapterLookup.candidates = candidates
  } catch {
    if (revision !== adapterLookupRevision) return
    adapterLookup.status = 'error'
  }
}

function openChannelAccounts(group) {
  if (isAdapterGroup(group.group_code)) {
    inspectAdapterAccounts(group.group_code)
    return
  }
  openChannelAccountsForGroup(group.group_code)
}

function openAdapterAccounts(group) {
  invalidateAdapterLookup()
  router.push({ path: '/channels/adapters', query: { group_code: group.group_code, source: 'access' } })
}

function openEmployeeNotify() {
  if (!permission.hasGrantedMenuPath('/system/users')) return
  invalidateAdapterLookup()
  router.push('/system/users')
}

onMounted(() => groups.ensure())
</script>

<style scoped>
.channel-access { min-width: 0; }
.access-separation { margin-bottom: 16px; }
.access-alert { margin-bottom: 16px; }
.adapter-lookup { display: flex; flex-wrap: wrap; align-items: center; gap: 10px; margin-bottom: 16px; }
.adapter-lookup :deep(.el-alert) { flex: 1 1 100%; }
.adapter-candidates { display: flex; flex-wrap: wrap; gap: 8px; }
.access-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 16px; }
.access-card { min-width: 0; }
.access-card-head { display: flex; align-items: center; justify-content: space-between; gap: 12px; font-weight: 600; }
.access-description { margin: 0 0 12px; color: var(--el-text-color-regular); line-height: 1.6; }
.access-technical { margin: 0 0 12px; font-size: 12px; }
.access-technical summary { cursor: pointer; color: var(--el-text-color-secondary); user-select: none; }
.access-technical .access-capabilities { margin-top: 10px; }
.access-capabilities { display: grid; grid-template-columns: 110px minmax(0, 1fr); gap: 8px 12px; margin: 0 0 12px; font-size: 13px; }
.access-capabilities dt { color: var(--el-text-color-secondary); }
.access-capabilities dd { margin: 0; word-break: break-word; }
.capability-tag { margin: 0 6px 6px 0; }
.access-actions { display: flex; align-items: center; gap: 12px; }
.access-next { margin-top: 16px; }
@media (max-width: 1100px) {
  .access-grid { grid-template-columns: 1fr; }
}
</style>
