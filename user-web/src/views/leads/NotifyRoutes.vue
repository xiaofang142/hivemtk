<template>
  <div class="leads-page">
    <div class="page-head">
      <div>
        <h2 class="page-title">
          线索通知路由
        </h2>
        <span class="page-sub">
          选择渠道 → 渠道账号 → 通知方式即可。收件人固定为该账号的负责人，负责人本人的各通知渠道接收身份在「人员管理」维护。
        </span>
      </div>
      <div class="page-actions">
        <el-button @click="$router.push('/leads/mining-agents')">
          线索发现智能体
        </el-button>
        <el-button
          type="primary"
          @click="openCreate"
        >
          新增路由
        </el-button>
      </div>
    </div>

    <el-card shadow="never">
      <el-table
        v-loading="loading"
        :data="rows"
        border
        stripe
        empty-text="暂无通知路由"
      >
        <el-table-column
          label="渠道"
          width="120"
        >
          <template #default="{ row }">
            {{ catalog.channelLabel(channelOf(row)) || '—' }}
          </template>
        </el-table-column>
        <el-table-column
          label="渠道账号"
          min-width="180"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            {{ accountLabel(row.channel_account_id) }}
          </template>
        </el-table-column>
        <el-table-column
          label="通知对象"
          min-width="180"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            <div>{{ ownerLabel(row.channel_account_id) || '未设置负责人' }}</div>
            <div class="muted">
              账号负责人
            </div>
          </template>
        </el-table-column>
        <el-table-column
          label="通知方式"
          min-width="200"
        >
          <template #default="{ row }">
            <el-tag
              v-for="notifyType in notifyTypesOf(row)"
              :key="notifyType"
              size="small"
              class="type-tag"
            >
              {{ notifyTypeLabel(notifyType) }}
            </el-tag>
            <span v-if="!notifyTypesOf(row).length">—</span>
          </template>
        </el-table-column>
        <el-table-column
          label="就绪"
          min-width="200"
        >
          <template #default="{ row }">
            <el-tag
              v-if="!row.readiness_gaps || row.readiness_gaps.length === 0"
              type="success"
              size="small"
            >
              可投递
            </el-tag>
            <el-tooltip
              v-else
              :content="(row.readiness_gaps || []).join('；')"
              placement="top"
            >
              <el-tag
                type="warning"
                size="small"
              >
                有 {{ row.readiness_gaps.length }} 处缺口
              </el-tag>
            </el-tooltip>
          </template>
        </el-table-column>
        <el-table-column
          label="启用"
          width="90"
        >
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="row.enabled ? 'success' : 'info'"
            >
              {{ row.enabled ? '启用' : '停用' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          label="操作"
          width="90"
          fixed="right"
        >
          <template #default="{ row }">
            <el-button
              link
              type="danger"
              @click="remove(row)"
            >
              删除
            </el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-dialog
      v-model="dialogVisible"
      title="新增通知路由"
      width="min(600px, 94vw)"
    >
      <el-alert
        type="info"
        :closable="false"
        show-icon
        class="mb12"
      >
        <template #title>
          通知对象只能是账号负责人：该员工在「人员管理」里配置的对应渠道身份即为投递目标。
        </template>
      </el-alert>
      <el-form
        label-width="110px"
        @submit.prevent
      >
        <el-form-item
          label="渠道"
          required
        >
          <ChannelSelect
            v-model="form.group_code"
            placeholder="选择要监听线索的渠道"
            style="width: 100%"
            @change="onChannelChange"
          />
        </el-form-item>
        <el-form-item
          label="渠道账号"
          required
        >
          <el-select
            v-model="form.channel_account_id"
            filterable
            clearable
            :loading="accountsLoading"
            :placeholder="form.group_code ? '选择该渠道下的账号' : '请先选择渠道'"
            :disabled="!form.group_code"
            style="width: 100%"
          >
            <el-option
              v-for="a in channelAccounts"
              :key="a.id"
              :label="`${a.name}（#${a.id}）`"
              :value="a.id"
            />
          </el-select>
          <div
            v-if="form.group_code && !channelAccounts.length && !accountsLoading"
            class="field-tip"
          >
            该渠道还没有账号，先到「渠道 → 渠道账号」创建。
          </div>
        </el-form-item>
        <el-form-item label="通知对象">
          <el-input
            :model-value="selectedOwnerLabel"
            readonly
            placeholder="由所选账号的负责人自动确定"
          />
          <div
            v-if="form.channel_account_id && !selectedOwnerLabel"
            class="field-tip warn"
          >
            该账号还没有负责人，请先在「渠道 → 渠道账号」设置负责人。
          </div>
          <div
            v-else
            class="field-tip"
          >
            收件人固定为账号负责人，不能在此另选其他人。
          </div>
        </el-form-item>
        <el-form-item
          label="通知方式"
          required
        >
          <div class="notify-methods">
            <el-radio-group
              v-model="form.notify_channel"
              @change="onNotifyChannelChange"
            >
              <el-radio value="">
                {{ t('leadNotifyRoutes.noExternal') }}
              </el-radio>
              <el-radio
                v-for="channel in externalNotifyChannels"
                :key="channel.group_code"
                :value="channel.group_code"
              >
                {{ channel.name }}
              </el-radio>
            </el-radio-group>
            <el-checkbox
              v-model="form.include_in_app"
              class="notify-in-app"
            >
              站内
            </el-checkbox>
          </div>
          <div class="field-tip">
            {{ notifyTypeHint }}
          </div>
        </el-form-item>
        <el-form-item
          v-if="form.notify_channel"
          :label="t('leadNotifyRoutes.senderAccount')"
          required
        >
          <el-select
            v-model="form.target"
            class="notify-sender"
            filterable
            clearable
            :loading="notifySenderLoading"
            :placeholder="notifySenderLoading ? t('leadNotifyRoutes.senderLoading') : t('leadNotifyRoutes.senderPlaceholder')"
            :disabled="notifySenderLoading || notifySenderLoadError"
            style="width: 100%"
          >
            <el-option
              v-for="sender in notifySenderOptions"
              :key="sender.id"
              :label="senderOptionLabel(sender)"
              :value="sender.id"
              :disabled="!sender.ready"
            />
          </el-select>
          <div
            v-if="selectedSender && selectedSender.channel_account_id"
            class="field-tip"
          >
            {{ t('leadNotifyRoutes.senderLinkedAccount', { id: selectedSender.channel_account_id }) }}
          </div>
          <div
            v-else-if="selectedSender"
            class="field-tip warn"
          >
            {{ t('leadNotifyRoutes.senderUnlinked') }}
          </div>
          <div
            v-if="notifySenderLoadError"
            class="field-tip warn"
          >
            {{ t('leadNotifyRoutes.senderLoadFailed') }}
            <el-button
              class="retry-senders"
              link
              type="primary"
              @click="loadNotifySenders(form.notify_channel)"
            >
              {{ t('leadNotifyRoutes.senderLoadRetry') }}
            </el-button>
          </div>
          <div
            v-else-if="!notifySenderLoading && !notifySenderOptions.length"
            class="field-tip warn"
          >
            {{ t('leadNotifyRoutes.senderUnavailable') }}
          </div>
        </el-form-item>
        <el-form-item label="启用">
          <el-switch v-model="form.enabled" />
          <div class="field-tip">
            停用后该路由不参与选路，无需删除即可临时关闭。
          </div>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">
          取消
        </el-button>
        <el-button
          type="primary"
          :loading="saving"
          @click="save"
        >
          保存
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { useI18n } from 'vue-i18n'
import { leadsApi } from '@/api/leads'
import { channelAccountApi } from '@/api/channelAccount'
import { listSystemUsers } from '@/api/systemUser'
import ChannelSelect from '@/components/ChannelSelect.vue'
import { useChannelCatalogStore } from '@/stores/channelCatalog'
import { useChannelGroupStore } from '@/stores/channelGroup'
import { IN_APP_NOTIFY_CHANNEL, externalNotifyGroups } from '@/utils/notifyChannel'

const catalog = useChannelCatalogStore()
const channelGroups = useChannelGroupStore()
const externalNotifyChannels = computed(() => externalNotifyGroups(channelGroups.groups))
const { t } = useI18n({ useScope: 'global' })
const loading = ref(false)
const saving = ref(false)
const accountsLoading = ref(false)
const notifySenderOptions = ref([])
const notifySenderLoading = ref(false)
const notifySenderLoadError = ref(false)
const rows = ref([])
const allAccounts = ref([])
const employees = ref([])
const dialogVisible = ref(false)
let notifySenderRequestID = 0

const form = reactive({
  group_code: null,
  channel_account_id: null,
  notify_channel: '',
  include_in_app: false,
  target: '',
  enabled: true
})

const selectedNotifyTypes = computed(() => [
  ...(form.notify_channel ? [form.notify_channel] : []),
  ...(form.include_in_app ? ['in_app'] : [])
])

const channelAccounts = computed(() => {
  const groupCode = String(form.group_code || '').trim().toLowerCase()
  if (!groupCode) return []
  return allAccounts.value.filter((a) => String(a.group_code || '').trim().toLowerCase() === groupCode)
})

const employeeNameByID = computed(() => {
  const map = new Map()
  employees.value.forEach((u) => map.set(String(u.id), u.real_name || u.username || `#${u.id}`))
  return map
})

const selectedAccount = computed(() => channelAccounts.value.find((a) => Number(a.id) === Number(form.channel_account_id)) || null)
const selectedOwnerIDs = computed(() => (selectedAccount.value?.owner_user_ids || []).map(String))

const selectedOwnerLabel = computed(() => {
  const names = selectedOwnerIDs.value.map((id) => employeeNameByID.value.get(id) || `#${id}`)
  return names.join('、')
})

const notifyTypeHint = computed(() => {
  const types = selectedNotifyTypes.value
  if (!types.length) return '请至少选择一种通知方式'
  if (!selectedAccount.value) return '请选择渠道账号'
  if (!selectedOwnerIDs.value.length) return '账号未设置负责人'
  const external = types.filter((type) => type !== IN_APP_NOTIFY_CHANNEL)
  if (!external.length) return '仅站内通知：负责人在系统通知中心收到提醒。'
  const gaps = []
  for (const ownerID of selectedOwnerIDs.value) {
    const employee = employees.value.find(user => String(user.id) === ownerID)
    if (!employee) {
      gaps.push(`未能核对负责人 #${ownerID} 的通道身份`)
      continue
    }
    const name = employeeNameByID.value.get(ownerID)
    const identities = employee.notify_identities && typeof employee.notify_identities === 'object'
      ? employee.notify_identities
      : {}
    for (const channel of external) {
      if (!String(identities[channel] || '').trim()) {
        gaps.push(`${name} 缺「${notifyTypeLabel(channel)}」接收身份`)
      }
    }
  }
  return gaps.length ? `待补：${gaps.join('；')}` : '负责人已配置通道身份，实际送达情况请查看投递记录。'
})

function notifyTypesOf(row) {
  const types = Array.isArray(row.notify_types) ? row.notify_types.slice() : []
  if (row.notify_channel && !types.includes(row.notify_channel)) types.push(row.notify_channel)
  return types.filter((t) => t && t !== '')
}

function notifyTypeLabel(type) {
  if (type === IN_APP_NOTIFY_CHANNEL) return t('employeeNotify.channelInApp')
  return channelGroups.label(type, type)
}

function channelOf(row) {
  if (row.group_code) return row.group_code
  const acc = allAccounts.value.find((a) => Number(a.id) === Number(row.channel_account_id))
  return acc?.group_code || ''
}

function accountLabel(id) {
  if (!id) return '—'
  const acc = allAccounts.value.find((a) => Number(a.id) === Number(id))
  return acc ? `${acc.name}（#${acc.id}）` : `#${id}`
}

function ownerLabel(accountID) {
  const acc = allAccounts.value.find((a) => Number(a.id) === Number(accountID))
  const owners = acc?.owner_user_ids || []
  return owners.map((id) => employeeNameByID.value.get(String(id)) || `#${id}`).join('、')
}

async function loadAccounts() {
  accountsLoading.value = true
  try {
    const res = await channelAccountApi.listAccounts()
    allAccounts.value = Array.isArray(res?.list) ? res.list : (Array.isArray(res) ? res : [])
  } catch {
    allAccounts.value = []
  } finally {
    accountsLoading.value = false
  }
}

async function loadEmployees() {
  try {
    const res = await listSystemUsers({ page: 1, size: 200 })
    const list = res?.list || res?.data?.list || []
    employees.value = Array.isArray(list) ? list : []
  } catch {
    employees.value = []
  }
}

function onChannelChange() {
  form.channel_account_id = null
}

const selectedSender = computed(() => notifySenderOptions.value.find(option => option.id === form.target) || null)

function senderOptionsFromResponse(response) {
  const options = Array.isArray(response) ? response : response?.list || response?.data?.list || []
  if (!Array.isArray(options)) return []
  return options
    .filter(option => option && option.id != null && typeof option.name === 'string')
    .map(option => ({
      id: String(option.id),
      name: option.name,
      group_code: option.group_code || '',
      platform_account_id: Number(option.platform_account_id || option.id),
      channel_account_id: Number(option.channel_account_id || 0),
      ready: option.ready !== false
    }))
}

function senderOptionLabel(sender) {
  if (!sender.channel_account_id) return sender.name
  return `${sender.name} · ${t('leadNotifyRoutes.senderAccountSuffix', { id: sender.channel_account_id })}`
}

async function loadNotifySenders(channel) {
  const requestID = ++notifySenderRequestID
  form.target = ''
  notifySenderOptions.value = []
  notifySenderLoadError.value = false
  if (!channel) {
    notifySenderLoading.value = false
    return
  }
  notifySenderLoading.value = true
  try {
    const response = await leadsApi.listNotifySenders(channel)
    if (requestID !== notifySenderRequestID || channel !== form.notify_channel) return
    notifySenderOptions.value = senderOptionsFromResponse(response)
  } catch {
    if (requestID !== notifySenderRequestID || channel !== form.notify_channel) return
    notifySenderOptions.value = []
    notifySenderLoadError.value = true
  } finally {
    if (requestID === notifySenderRequestID) notifySenderLoading.value = false
  }
}

function onNotifyChannelChange(channel) {
  loadNotifySenders(channel || '')
}

function emptyForm() {
  Object.assign(form, {
    group_code: null,
    channel_account_id: null,
    notify_channel: externalNotifyChannels.value[0]?.group_code || '',
    include_in_app: false,
    target: '',
    enabled: true
  })
  notifySenderOptions.value = []
  notifySenderLoadError.value = false
}

async function fetchList() {
  loading.value = true
  try {
    const res = await leadsApi.listNotifyRoutes()
    rows.value = Array.isArray(res?.list) ? res.list : (Array.isArray(res) ? res : [])
  } catch (e) {
    ElMessage.error(e?.message || '加载通知路由失败')
  } finally {
    loading.value = false
  }
}


function openCreate() {
  emptyForm()
  dialogVisible.value = true
  loadNotifySenders(form.notify_channel)
}

async function save() {
  if (!form.group_code) {
    ElMessage.warning('请选择渠道')
    return
  }
  if (!selectedAccount.value) {
    ElMessage.warning('请选择渠道账号')
    return
  }
  const notifyTypes = selectedNotifyTypes.value
  if (!notifyTypes.length) {
    ElMessage.warning('请至少选择一种通知方式')
    return
  }
  const channel = selectedAccount.value.group_code
  if (!channel) {
    ElMessage.warning('未找到渠道分组，请刷新后重新选择渠道')
    return
  }
  if (!selectedOwnerIDs.value.length) {
    ElMessage.warning('该账号没有负责人，通知无法送达；请先在「渠道 → 渠道账号」设置负责人')
    return
  }
  const external = form.notify_channel
  if (external && !selectedSender.value) {
    ElMessage.warning(t('leadNotifyRoutes.senderRequired'))
    return
  }
  saving.value = true
  try {
    await leadsApi.createNotifyRoute({
      scope: 'account',
      channel_account_id: form.channel_account_id,
      group_code: channel,
      account_id: String(form.channel_account_id),
      notify_user_ids: selectedOwnerIDs.value,
      notify_types: notifyTypes,
      notify_channel: external || 'in_app',
      target: external ? selectedSender.value.id : '',
      priority: 0,
      enabled: form.enabled
    })
    ElMessage.success('保存成功')
    dialogVisible.value = false
    await fetchList()
  } catch (e) {
    ElMessage.error(e?.message || '保存失败')
  } finally {
    saving.value = false
  }
}

async function remove(row) {
  try {
    await ElMessageBox.confirm(`确认删除该账号的线索通知路由？`, '提示', { type: 'warning' })
    await leadsApi.deleteNotifyRoute(row.route_id)
    ElMessage.success('已删除')
    await fetchList()
  } catch (e) {
    if (e !== 'cancel') ElMessage.error(e?.message || '删除失败')
  }
}

onMounted(async () => {
  catalog.ensure()
  await Promise.all([channelGroups.ensure(), loadAccounts(), loadEmployees()])
  await fetchList()
})
</script>

<style scoped>
.leads-page { padding: 16px; }
.page-head { display: flex; align-items: flex-start; justify-content: space-between; margin-bottom: 12px; gap: 12px; flex-wrap: wrap; }
.page-actions { display: flex; align-items: center; gap: 8px; }
.page-title { margin: 0; font-size: 18px; }
.page-sub { display: block; color: #909399; font-size: 12px; line-height: 1.6; max-width: 720px; }
.field-tip { color: #909399; font-size: 12px; line-height: 1.4; margin-top: 4px; }
.field-tip.warn { color: #e6a23c; }
.notify-methods { display: flex; flex-direction: column; align-items: flex-start; gap: 8px; }
.muted { color: #909399; font-size: 12px; }
.mb12 { margin-bottom: 12px; }
.type-tag { margin-right: 6px; }
</style>
