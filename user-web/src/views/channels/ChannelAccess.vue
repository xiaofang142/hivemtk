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
    <div class="access-grid">
      <el-card
        v-for="provider in providers"
        :key="provider.key"
        shadow="never"
        class="access-card"
        :data-testid="`channel-access-${provider.key}`"
      >
        <template #header>
          <div class="access-card-head">
            <span>{{ t(`channelAccess.${provider.key}.title`) }}</span>
            <el-tag
              v-if="!states[provider.key].loading && !states[provider.key].failed"
              size="small"
              :type="states[provider.key].enabled > 0 ? 'success' : 'info'"
            >
              {{ t('channelAccess.summary', { total: states[provider.key].total, enabled: states[provider.key].enabled }) }}
            </el-tag>
          </div>
        </template>
        <p class="access-description">
          {{ t(`channelAccess.${provider.key}.description`) }}
        </p>
        <el-alert
          v-if="states[provider.key].failed"
          type="error"
          :closable="false"
          :title="t('channelAccess.loadFailed')"
          class="access-alert"
        />
        <div class="access-actions">
          <el-button
            type="primary"
            :data-testid="`channel-access-configure-${provider.key}`"
            @click="configure(provider)"
          >
            {{ t(`channelAccess.${provider.key}.action`) }}
          </el-button>
          <el-button
            link
            type="primary"
            @click="openChannelAccounts"
          >
            {{ t('channelAccess.openAccounts') }}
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
        link
        type="primary"
        @click="openNotifyRoutes"
      >
        {{ t('channelAccess.openNotifyRoutes') }}
      </el-button>
    </el-card>
    <WeComApplications
      ref="wecomDialog"
      @created="onAccountsChanged"
      @policy="openChannelAccounts"
    />
    <WeComCSAccounts
      ref="wecomcsDialog"
      @created="onAccountsChanged"
      @policy="openChannelAccounts"
    />
  </div>
</template>

<script setup>
import { onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { listAccounts as listTelegramAccounts } from '@/api/telegram'
import { listAccounts as listFeishuAccounts } from '@/api/feishu'
import { wecomAccountApi } from '@/api/wecomAccount'
import { wecomcsAccountApi } from '@/api/wecomcsAccount'
import WeComApplications from './WeComApplications.vue'
import WeComCSAccounts from './WeComCSAccounts.vue'
import { useChannelCatalogStore } from '@/stores/channelCatalog'

const { t } = useI18n()
const router = useRouter()
const catalog = useChannelCatalogStore()
const wecomDialog = ref(null)
const wecomcsDialog = ref(null)
const providers = [
  { key: 'telegram', load: listTelegramAccounts, target: '/telegram/account' },
  { key: 'feishu', load: listFeishuAccounts, target: '/feishu/account' },
  { key: 'wecom', load: () => wecomAccountApi.listApplications(), dialog: wecomDialog },
  { key: 'wecomcs', load: () => wecomcsAccountApi.list(), dialog: wecomcsDialog }
]
const states = reactive(Object.fromEntries(providers.map(provider => [provider.key, {
  loading: false, failed: false, total: 0, enabled: 0
}])))

function listFromResponse(response) {
  if (Array.isArray(response)) return response
  if (Array.isArray(response?.list)) return response.list
  if (Array.isArray(response?.data)) return response.data
  return []
}

async function loadProvider(provider) {
  const state = states[provider.key]
  state.loading = true
  state.failed = false
  try {
    const accounts = listFromResponse(await provider.load())
    state.total = accounts.length
    state.enabled = accounts.filter(account => Number(account.status) === 1).length
  } catch {
    state.failed = true
    state.total = 0
    state.enabled = 0
  } finally {
    state.loading = false
  }
}

function loadAll() {
  providers.forEach(loadProvider)
}

function onAccountsChanged() {
  loadAll()
  catalog.ensure(true)
}

function configure(provider) {
  if (provider.dialog?.value) {
    provider.dialog.value.open()
    return
  }
  router.push(provider.target)
}

function openChannelAccounts() {
  router.push('/channels/accounts')
}

function openNotifyRoutes() {
  router.push('/leads/notify-routes')
}

onMounted(loadAll)
</script>

<style scoped>
.channel-access { min-width: 0; }
.access-separation { margin-bottom: 16px; }
.access-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 16px; }
.access-card { min-width: 0; }
.access-card-head { display: flex; align-items: center; justify-content: space-between; gap: 12px; font-weight: 600; }
.access-description { margin: 0 0 12px; color: var(--el-text-color-regular); line-height: 1.6; }
.access-alert { margin-bottom: 12px; }
.access-actions { display: flex; align-items: center; gap: 12px; }
.access-next { margin-top: 16px; }
@media (max-width: 1100px) {
  .access-grid { grid-template-columns: 1fr; }
}
</style>
