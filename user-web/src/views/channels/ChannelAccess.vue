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
            @click="openChannelAccounts"
          >
            {{ t('channelAccess.openAccounts') }}
          </el-button>
          <el-button
            v-if="isAdapterGroup(group.group_code)"
            type="primary"
            plain
            :data-testid="`channel-access-adapters-${group.group_code}`"
            @click="openAdapterAccounts"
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
import { computed, onMounted } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useChannelGroupStore } from '@/stores/channelGroup'
import { channelGroupCapabilityKeys } from '@/constants/channel'

const { t } = useI18n()
const router = useRouter()
const groups = useChannelGroupStore()
const failed = computed(() => groups.failed)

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

function openChannelAccounts() {
  router.push('/channels/accounts')
}

function openAdapterAccounts() {
  router.push('/channels/adapters')
}

function openEmployeeNotify() {
  router.push('/system/users')
}

onMounted(() => groups.ensure())
</script>

<style scoped>
.channel-access { min-width: 0; }
.access-separation { margin-bottom: 16px; }
.access-alert { margin-bottom: 16px; }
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
