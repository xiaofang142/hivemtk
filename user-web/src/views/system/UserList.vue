<template>
  <div class="system-user-page">
    <el-card class="header-card">
      <div>
        <h2>{{ t('systemUser.title') }}</h2>
        <p class="subtitle">
          {{ t('systemUser.headerSubtitle') }}
        </p>
      </div>
      <div class="header-actions">
        <el-button
          type="primary"
          @click="showCreateDialog"
        >
          <el-icon><Plus /></el-icon>
          {{ t('systemUser.create') }}
        </el-button>
        <el-button
          :loading="senderLoading"
          @click="openSenderSettings"
        >
          <el-icon><Bell /></el-icon>
          {{ t('employeeNotify.senderSettings') }}
        </el-button>
      </div>
    </el-card>

    <el-row
      :gutter="20"
      class="stats-row"
    >
      <el-col :span="6">
        <el-card>
          <div class="stat-item">
            <div class="stat-label">
              {{ t('systemUser.totalAccounts') }}
            </div>
            <div class="stat-value">
              {{ stats.total }}
            </div>
          </div>
        </el-card>
      </el-col>
      <el-col
        :xs="12"
        :sm="8"
        :lg="5"
      >
        <el-card>
          <div class="stat-item">
            <div class="stat-label">
              {{ t('systemUser.admins') }}
            </div>
            <div
              class="stat-value"
              style="color: #EF4444"
            >
              {{ stats.admins }}
            </div>
          </div>
        </el-card>
      </el-col>
      <el-col
        :xs="12"
        :sm="8"
        :lg="5"
      >
        <el-card>
          <div class="stat-item">
            <div class="stat-label">
              {{ t('systemUser.agents') }}
            </div>
            <div
              class="stat-value"
              style="color: #409EFF"
            >
              {{ stats.agents }}
            </div>
          </div>
        </el-card>
      </el-col>
      <el-col
        :xs="12"
        :sm="8"
        :lg="5"
      >
        <el-card>
          <div class="stat-item">
            <div class="stat-label">
              {{ t('systemUser.staff') }}
            </div>
            <div
              class="stat-value"
              style="color: #67C23A"
            >
              {{ stats.staff }}
            </div>
          </div>
        </el-card>
      </el-col>
      <el-col
        :xs="12"
        :sm="8"
        :lg="4"
      >
        <el-card>
          <div class="stat-item">
            <div class="stat-label">
              {{ t('systemUser.disabledCount') }}
            </div>
            <div
              class="stat-value"
              style="color: #909399"
            >
              {{ stats.disabled }}
            </div>
          </div>
        </el-card>
      </el-col>
    </el-row>

    <el-card>
      <template #header>
        <div class="card-header">
          <span>{{ t('systemUser.list') }}</span>
          <div class="filter-area">
            <el-input
              v-model="searchKeyword"
              :placeholder="t('systemUser.searchPlaceholder')"
              clearable
              style="width: 240px"
              @input="applyFilter"
            />
            <el-select
              v-model="roleFilter"
              :placeholder="t('systemUser.filterByRole')"
              clearable
              style="width: 160px; margin-left: 12px"
              @change="applyFilter"
            >
              <el-option
                v-for="opt in filterRoleOptions"
                :key="opt.value"
                :label="opt.label"
                :value="opt.value"
              />
            </el-select>
          </div>
        </div>
      </template>

      <PageState
        v-if="error"
        state="error"
        :error-text="error"
        @retry="refreshData"
      />

      <el-table
        v-if="!error"
        v-loading="loading"
        :data="filteredUsers"
        stripe
        border
      >
        <el-table-column
          :label="t('systemUser.username')"
          prop="username"
          min-width="120"
        />
        <el-table-column
          :label="t('systemUser.name')"
          prop="real_name"
          width="120"
        >
          <template #default="{ row }">
            {{ row.real_name || row.name || '-' }}
          </template>
        </el-table-column>
        <el-table-column
          :label="t('systemUser.email')"
          prop="email"
          min-width="180"
        />
        <el-table-column
          :label="t('systemUser.role')"
          prop="role"
          width="120"
        >
          <template #default="{ row }">
            <el-tag :type="getRoleTagType(row.role)">
              {{ getRoleLabel(row.role) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          :label="t('systemUser.phone')"
          prop="phone"
          min-width="120"
        />
        <el-table-column
          :label="t('systemUser.notifyChannelColumn')"
          min-width="220"
        >
          <template #default="{ row }">
            <template v-if="notifySettingsByUser[row.id]?.channels?.length">
              <el-tag
                v-for="channel in notifySettingsByUser[row.id].channels"
                :key="channel"
                size="small"
                class="notify-tag"
                :type="channelTagType(channel)"
              >
                {{ channelLabel(channel) }}
              </el-tag>
              <el-tooltip
                v-if="notifySettingsByUser[row.id]?.readiness_gaps?.length"
                :content="notifySettingsByUser[row.id].readiness_gaps.join('；')"
                placement="top"
              >
                <el-tag
                  size="small"
                  class="notify-tag"
                  type="warning"
                >
                  {{ t('employeeNotify.incomplete') }}
                </el-tag>
              </el-tooltip>
            </template>
            <span
              v-else
              class="notify-empty"
            >
              {{ t('systemUser.notConfigured') }}
            </span>
          </template>
        </el-table-column>
        <el-table-column
          :label="t('systemUser.enabled')"
          prop="status"
          width="100"
        >
          <template #default="{ row }">
            <el-tag :type="getEnabledTagType(row.status)">
              {{ getEnabledLabel(row.status) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          :label="t('systemUser.lastLogin')"
          prop="last_login"
          width="180"
        >
          <template #default="{ row }">
            {{ formatTime(row.last_login || row.last_login_at) }}
          </template>
        </el-table-column>
        <el-table-column
          :label="t('systemUser.actions')"
          width="280"
          fixed="right"
        >
          <template #default="{ row }">
            <el-button
              link
              type="primary"
              @click="editUser(row)"
            >
              {{ t('systemUser.edit') }}
            </el-button>
            <el-button
              link
              type="warning"
              @click="resetPassword(row)"
            >
              {{ t('systemUser.resetPassword') }}
            </el-button>
            <el-button
              link
              type="danger"
              @click="deleteUser(row)"
            >
              {{ t('systemUser.delete') }}
            </el-button>
          </template>
        </el-table-column>
        <template #empty>
          <el-empty :description="t('systemUser.noData')" />
        </template>
      </el-table>

      <el-pagination
        v-if="!error && pagination.total > 0"
        v-model:current-page="pagination.page"
        v-model:page-size="pagination.size"
        :page-sizes="[10, 20, 50, 100]"
        :total="pagination.total"
        layout="total, sizes, prev, pager, next, jumper"
        style="margin-top: 16px; text-align: right"
        @size-change="refreshData"
        @current-change="refreshData"
      />
    </el-card>

    
    <el-dialog
      v-model="dialogVisible"
      :title="form.id ? t('systemUser.editDialogTitle') : t('systemUser.createDialogTitle')"
      width="600px"
      @close="resetForm"
    >
      <el-form
        ref="formRef"
        :model="form"
        :rules="formRules"
        label-width="100px"
      >
        <el-form-item
          :label="t('systemUser.username')"
          prop="username"
        >
          <el-input
            v-model="form.username"
            :disabled="!!form.id"
          />
        </el-form-item>
        <el-form-item
          :label="t('systemUser.name')"
          prop="name"
        >
          <el-input v-model="form.name" />
        </el-form-item>
        <el-form-item
          :label="t('systemUser.email')"
          prop="email"
        >
          <el-input v-model="form.email" />
        </el-form-item>
        <el-form-item
          :label="t('systemUser.role')"
          prop="role"
        >
          <el-select
            v-model="form.role"
            style="width: 100%"
          >
            <el-option
              v-for="opt in dialogRoleOptions"
              :key="opt.value"
              :label="opt.label"
              :value="opt.value"
            />
          </el-select>
        </el-form-item>
        <el-form-item
          :label="t('systemUser.phone')"
          prop="phone"
        >
          <el-input v-model="form.phone" />
        </el-form-item>
        <el-form-item
          v-if="!form.id"
          :label="t('systemUser.initialPassword')"
          prop="password"
        >
          <el-input
            v-model="form.password"
            type="password"
            autocomplete="new-password"
            :placeholder="t('systemUser.passwordPlaceholder')"
          />
        </el-form-item>
        <el-form-item
          v-if="form.id"
          :label="t('systemUser.enabled')"
        >
          <el-radio-group v-model="form.status">
            <el-radio :value="1">
              {{ t('systemUser.statusEnabled') }}
            </el-radio>
            <el-radio :value="0">
              {{ t('systemUser.statusDisabled') }}
            </el-radio>
          </el-radio-group>
        </el-form-item>

        <div
          v-loading="notifySettingsLoading"
          data-testid="notify-config-section"
        >
          <el-alert
            v-if="notifySettingsLoadFailed"
            type="warning"
            :closable="false"
            show-icon
            data-testid="notify-detail-load-failed"
          >
            <div class="notify-detail-failed">
              <span>{{ t('employeeNotify.detailLoadFailed') }}</span>
              <el-button
                link
                type="primary"
                :loading="notifySettingsLoading"
                data-testid="notify-detail-retry"
                @click="retryLoadUserNotifySettings"
              >
                {{ t('重试') }}
              </el-button>
            </div>
          </el-alert>
          <template v-else>
            <el-divider content-position="left">
              {{ t('employeeNotify.configTitle') }}
            </el-divider>
            <p class="notify-hint">
              {{ t('employeeNotify.configHint') }}
            </p>
            <el-checkbox-group
              v-model="notifyForm.channels"
              class="notify-channel-list"
            >
              <div
                v-for="channel in notifyChannels"
                :key="channel"
                class="notify-channel-card"
                :data-testid="`notify-channel-${channel}`"
              >
                <div class="notify-channel-head">
                  <el-checkbox :value="channel">
                    {{ channelLabel(channel) }}
                  </el-checkbox>
                </div>
                <template v-if="channel !== 'in_app'">
                  <el-form-item
                    :label="t('employeeNotify.senderLabel')"
                    label-width="88px"
                  >
                    <el-select
                      v-model="form.sender_bindings[channel]"
                      :loading="senderOptionsLoading"
                      :data-testid="`notify-sender-${channel}`"
                      style="width: 100%"
                      @change="onSenderOverrideChange"
                    >
                      <el-option
                        :value="0"
                        :label="inheritSenderLabel(channel)"
                      />
                      <el-option
                        v-for="option in senderOptions(channel)"
                        :key="option.id"
                        :label="senderOptionLabel(option)"
                        :value="option.id"
                        :disabled="!option.ready"
                      >
                        <span>{{ option.name }} · #{{ option.id }}</span>
                        <span
                          v-if="!option.ready"
                          class="option-reason"
                        >
                          {{ option.reason || t('employeeNotify.senderUnavailable') }}
                        </span>
                        <el-tag
                          v-else
                          size="small"
                          type="success"
                          style="margin-left: 8px"
                        >
                          {{ t('employeeNotify.ready') }}
                        </el-tag>
                      </el-option>
                    </el-select>
                  </el-form-item>
                  <el-form-item
                    :label="t('employeeNotify.receiverLabel')"
                    label-width="88px"
                  >
                    <EmployeeNotifyIdentitySelect
                      v-model="form.notify_identities[channel]"
                      :options="identityOptions.channels[channel]?.options || []"
                      :loading="identityOptionsLoading"
                      :reason="identityOptions.channels[channel]?.reason || ''"
                      :placeholder="channelLabel(channel)"
                      :test-id="`notify-${channel}-select`"
                    />
                  </el-form-item>
                </template>
              </div>
            </el-checkbox-group>

            <el-divider content-position="left">
              {{ t('employeeNotify.preferenceTitle') }}
            </el-divider>
            <el-form-item :label="t('employeeNotify.eventsLabel')">
              <el-checkbox
                :model-value="true"
                disabled
              >
                {{ t('employeeNotify.eventLeadDiscovery') }}
              </el-checkbox>
              <div class="notify-hint">
                {{ t('employeeNotify.eventHint') }}
              </div>
            </el-form-item>
            <el-form-item
              v-if="notifyForm.configured && notifyForm.readiness_gaps.length && !notifyDirty"
              :label="t('employeeNotify.readinessLabel')"
            >
              <el-alert
                type="warning"
                :closable="false"
                show-icon
              >
                <div
                  v-for="gap in notifyForm.readiness_gaps"
                  :key="gap"
                >
                  {{ gap }}
                </div>
              </el-alert>
            </el-form-item>
          </template>
        </div>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">
          {{ t('systemUser.cancel') }}
        </el-button>
        <el-button
          type="primary"
          :loading="submitting"
          :disabled="notifySettingsLoading"
          @click="submitForm"
        >
          {{ t('systemUser.confirm') }}
        </el-button>
      </template>
    </el-dialog>

    <el-dialog
      v-model="senderDialogVisible"
      :title="t('employeeNotify.senderSettings')"
      width="620px"
    >
      <el-alert
        type="info"
        :closable="false"
        show-icon
        style="margin-bottom: 16px"
      >
        {{ t('employeeNotify.senderDialogHint') }}
      </el-alert>
      <el-form
        v-loading="senderLoading"
        label-width="110px"
      >
        <el-form-item
          v-for="channel in externalSenderChannels"
          :key="channel"
          :label="channelLabel(channel)"
        >
          <el-select
            v-model="senderForm[channel]"
            clearable
            :placeholder="t('employeeNotify.senderNotConfigured')"
            style="width: 100%"
          >
            <el-option
              v-for="option in senderOptions(channel)"
              :key="option.id"
              :label="senderOptionLabel(option)"
              :value="option.id"
              :disabled="!option.ready"
            >
              <span>{{ option.name }} · #{{ option.id }}</span>
              <span
                v-if="!option.ready"
                class="option-reason"
              >
                {{ option.reason || t('employeeNotify.senderUnavailable') }}
              </span>
              <el-tag
                v-else
                size="small"
                type="success"
                style="margin-left: 8px"
              >
                {{ t('employeeNotify.ready') }}
              </el-tag>
            </el-option>
          </el-select>
          <div
            v-if="selectedSenderOption(channel) && !selectedSenderOption(channel).ready"
            class="notify-hint"
          >
            {{ selectedSenderOption(channel).reason || t('employeeNotify.senderUnavailable') }}
          </div>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="senderDialogVisible = false">
          {{ t('systemUser.cancel') }}
        </el-button>
        <el-button
          type="primary"
          :loading="senderSaving"
          @click="submitSenderSettings"
        >
          {{ t('systemUser.confirm') }}
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { ref, reactive, computed, onMounted, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Plus, Bell } from '@element-plus/icons-vue'
import {
  listSystemUsers,
  getSystemUserStats,
  createSystemUser,
  updateSystemUser,
  deleteSystemUser,
  resetSystemUserPassword,
  getEmployeeNotifyOverview,
  getTenantNotifySettings,
  updateTenantNotifySettings,
  getUserNotifySettings,
  updateUserNotifySettings,
  getNotifyIdentityOptions
} from '@/api/systemUser.js'
import PageState from '@/components/PageState.vue'
import EmployeeNotifyIdentitySelect from '@/components/EmployeeNotifyIdentitySelect.vue'
import { getRoleLabel, getRoleTagType } from '@/constants/role'
import { getEnabledLabel, getEnabledTagType } from '@/constants/enabled'
import { useChannelGroupStore } from '@/stores/channelGroup'
import {
  IN_APP_NOTIFY_CHANNEL,
  externalNotifyGroups,
  isValidNotifyIdentity,
  supportsNotifySender
} from '@/utils/notifyChannel'

const { t, locale } = useI18n()

const editableRoleOptions = ['admin', 'customer_service', 'staff'].map((v) => ({
  value: v,
  label: getRoleLabel(v)
}));
const filterRoleOptions = [
  ...editableRoleOptions,
  { value: 'user', label: t('systemUser.legacyUserRoleOption') }
];
const dialogRoleOptions = computed(() => {
  if (form.value.role !== 'user') return editableRoleOptions
  return [...editableRoleOptions, { value: 'user', label: t('systemUser.legacyUserRoleOption') }]
});

const loading = ref(false)
const submitting = ref(false)
const error = ref('')
const searchKeyword = ref('')
const roleFilter = ref('')
const users = ref([])
const stats = ref({ total: 0, admins: 0, agents: 0, staff: 0, disabled: 0 })

const pagination = reactive({ page: 1, size: 20, total: 0 })

const dialogVisible = ref(false)
const formRef = ref()
const groupStore = useChannelGroupStore()
const notifyChannelGroups = computed(() => externalNotifyGroups(groupStore.groups))
const externalChannels = computed(() => notifyChannelGroups.value.map((group) => group.group_code))
const externalSenderChannels = computed(() => notifyChannelGroups.value.filter(supportsNotifySender).map((group) => group.group_code))
const notifyChannels = computed(() => [IN_APP_NOTIFY_CHANNEL, ...externalChannels.value])
const channelGroupByCode = computed(() => Object.fromEntries(notifyChannelGroups.value.map((group) => [group.group_code, group])))
const overview = ref([])
const notifyForm = reactive({
  channels: [],
  event_types: ['lead_discovery'],
  readiness_gaps: [],
  configured: false
})
const identityOptionsLoading = ref(false)
const notifySettingsLoading = ref(false)
const notifySettingsLoadFailed = ref(false)
const emptyIdentityChannel = () => ({ options: [], available: false, reason: '' })
const normalizeIdentityChannel = (raw) => ({
  options: Array.isArray(raw?.options)
    ? raw.options
      .filter((option) => String(option?.value ?? '').trim() !== '')
      .map((option) => ({
        value: String(option.value).trim(),
        label: String(option.label || option.value).trim()
      }))
    : [],
  available: Boolean(raw?.available),
  reason: String(raw?.reason || '')
})
const identityOptions = reactive({
  channels: {}
})
const senderDialogVisible = ref(false)
const senderLoading = ref(false)
const senderSaving = ref(false)
const senderOptionsLoading = ref(false)
const senderSettings = ref({ options: [], selected: {} })
const senderForm = reactive({})
const defaultSenderIDs = () => {
  const result = {}
  for (const channel of externalSenderChannels.value) result[channel] = 0
  return result
}
const defaultNotifyIdentities = () => {
  const result = {}
  for (const channel of externalChannels.value) result[channel] = ''
  return result
}
const notifySettingsByUser = computed(() => {
  const result = {}
  overview.value.forEach((item) => {
    if (item?.user_id) result[item.user_id] = item
  })
  return result
})
const form = ref({
  id: 0,
  username: '',
  name: '',
  email: '',
  role: 'customer_service',
  phone: '',
  password: '',
  status: 1,
  notify_identities: {},
  sender_bindings: {}
})
const notifyBaseline = ref('')
const sortedMapSnapshot = (source, normalize) => {
  const entries = Object.entries(source || {})
    .map(([code, value]) => [code, normalize(value)])
    .filter(([, value]) => value !== '' && value !== 0)
    .sort(([left], [right]) => left.localeCompare(right))
  return Object.fromEntries(entries)
}
const notifySnapshot = () => JSON.stringify({
  channels: [...(notifyForm.channels || [])].sort(),
  notify_identities: sortedMapSnapshot(form.value.notify_identities, (value) => String(value ?? '').trim()),
  sender_bindings: sortedMapSnapshot(form.value.sender_bindings, (value) => Number(value) || 0)
})
const notifyDirty = computed(() => !!notifyBaseline.value && notifySnapshot() !== notifyBaseline.value)
const syncNotifyFormMaps = () => {
  const channels = externalChannels.value
  if (!channels.length) return
  const identities = form.value.notify_identities || {}
  const bindings = form.value.sender_bindings || {}
  const nextIdentities = {}
  const nextBindings = {}
  for (const channel of channels) {
    nextIdentities[channel] = String(identities[channel] || '')
    nextBindings[channel] = Number(bindings[channel]) || 0
  }
  form.value.notify_identities = nextIdentities
  form.value.sender_bindings = nextBindings
}
watch(externalChannels, () => {
  syncNotifyFormMaps()
  for (const channel of externalChannels.value) {
    if (!identityOptions.channels[channel]) identityOptions.channels[channel] = emptyIdentityChannel()
  }
  for (const code of Object.keys(identityOptions.channels)) {
    if (!externalChannels.value.includes(code)) delete identityOptions.channels[code]
  }
}, { immediate: true })

const formRules = computed(() => ({
  username: [
    { required: true, message: t('systemUser.usernamePlaceholder'), trigger: 'blur' },
    { min: 3, max: 50, message: t('systemUser.usernameLengthError'), trigger: 'blur' }
  ],
  name: [
    { required: true, message: t('systemUser.namePlaceholder'), trigger: 'blur' },
    { min: 2, max: 32, message: t('systemUser.nameLengthError'), trigger: 'blur' }
  ],
  email: [
    { required: true, message: t('systemUser.validEmail'), trigger: 'blur' },
    {
      pattern: /^[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}$/,
      message: t('systemUser.validEmail'),
      trigger: 'blur'
    }
  ],
  phone: [
    { required: true, message: t('systemUser.phoneRequired'), trigger: 'blur' },
    { pattern: /^(?:\+?86)?1[3-9]\d{9}$/, message: t('systemUser.phoneInvalid'), trigger: 'blur' }
  ],
  role: [{ required: true, message: t('systemUser.rolePlaceholder'), trigger: 'change' }],
  password: [
    { required: true, min: 8, max: 64, message: t('systemUser.passwordPlaceholder'), trigger: 'blur' },
    { pattern: /^(?=.*[a-z])(?=.*[A-Z])(?=.*\d).{8,64}$/, message: t('systemUser.passwordPlaceholder'), trigger: 'blur' }
  ]
}))

const filteredUsers = computed(() => users.value)

const applyFilter = () => {
  pagination.page = 1
  refreshData()
}

const formatTime = (val) => {
  if (!val) return '-'
  const d = typeof val === 'number' ? new Date(val * 1000) : new Date(val)
  if (isNaN(d.getTime())) return '-'
  return d.toLocaleString(locale.value, { hour12: false })
}

const extractPayload = (res) => res?.data ?? res

const channelLabel = (channel) => {
  if (channel === IN_APP_NOTIFY_CHANNEL) return t('employeeNotify.channelInApp')
  return channelGroupByCode.value[channel]?.name || groupStore.label(channel, channel)
}

const channelTagType = (channel) => {
  if (channel === IN_APP_NOTIFY_CHANNEL) return 'info'
  return groupStore.tagType(channel)
}

let identityOptionsRevision = 0
let userNotifySettingsRevision = 0
let senderSettingsRevision = 0

const applyNotifyIdentityFields = (settings) => {
  if (!settings) {
    form.value.notify_identities = defaultNotifyIdentities()
    form.value.sender_bindings = defaultSenderIDs()
    return
  }
  const rawIdentities = settings.notify_identities && typeof settings.notify_identities === 'object' && !Array.isArray(settings.notify_identities)
    ? settings.notify_identities
    : {}
  const rawBindings = settings.sender_bindings && typeof settings.sender_bindings === 'object' && !Array.isArray(settings.sender_bindings)
    ? settings.sender_bindings
    : {}
  if (externalChannels.value.length) {
    const identities = {}
    const bindings = {}
    for (const channel of externalChannels.value) {
      identities[channel] = String(rawIdentities[channel] || '')
      bindings[channel] = Number(rawBindings[channel]) || 0
    }
    form.value.notify_identities = identities
    form.value.sender_bindings = bindings
  } else {
    form.value.notify_identities = Object.fromEntries(
      Object.entries(rawIdentities).map(([code, value]) => [code, String(value || '')])
    )
    form.value.sender_bindings = Object.fromEntries(
      Object.entries(rawBindings).map(([code, value]) => [code, Number(value) || 0])
    )
  }
}

const loadIdentityOptions = async () => {
  const revision = ++identityOptionsRevision
  const bindings = {}
  for (const [code, id] of Object.entries(form.value.sender_bindings || {})) {
    if (Number(id) > 0) bindings[code] = Number(id)
  }
  identityOptionsLoading.value = true
  try {
    const res = typeof getNotifyIdentityOptions === 'function'
      ? await getNotifyIdentityOptions(Object.keys(bindings).length ? { sender_bindings: bindings } : undefined)
      : null
    if (revision !== identityOptionsRevision) return
    const data = extractPayload(res) || {}
    const channels = data.channels && typeof data.channels === 'object' && !Array.isArray(data.channels)
      ? data.channels
      : {}
    for (const channel of externalChannels.value) {
      identityOptions.channels[channel] = normalizeIdentityChannel(channels[channel])
    }
  } catch {
    if (revision !== identityOptionsRevision) return
    for (const channel of externalChannels.value) {
      identityOptions.channels[channel] = {
        ...emptyIdentityChannel(),
        reason: t('employeeNotify.identityLoadFailed')
      }
    }
  } finally {
    if (revision === identityOptionsRevision) identityOptionsLoading.value = false
  }
}

const onSenderOverrideChange = () => {
  loadIdentityOptions()
}

const applyUserNotifySettings = (settings) => {
  if (!settings) {
    notifyForm.channels = ['in_app']
    notifyForm.event_types = ['lead_discovery']
    notifyForm.readiness_gaps = []
    notifyForm.configured = false
    return
  }
  const configured = !!settings.configured
  const channels = Array.isArray(settings.channels) ? settings.channels : []
  notifyForm.channels = configured ? [...channels] : (channels.length ? [...channels] : ['in_app'])
  notifyForm.event_types = Array.isArray(settings.event_types) && settings.event_types.length
    ? [...settings.event_types]
    : ['lead_discovery']
  notifyForm.readiness_gaps = Array.isArray(settings.readiness_gaps) ? [...settings.readiness_gaps] : []
  notifyForm.configured = configured
}

const loadUserNotifySettings = async (userId) => {
  const revision = ++userNotifySettingsRevision
  notifySettingsLoading.value = true
  notifySettingsLoadFailed.value = false
  try {
    const res = await getUserNotifySettings(userId)
    if (revision !== userNotifySettingsRevision || form.value.id !== userId) return
    const payload = extractPayload(res)
    const hasSettings = payload && typeof payload === 'object' && !Array.isArray(payload) &&
      (payload.user_id != null || 'channels' in payload || 'configured' in payload)
    const data = (hasSettings ? payload : null) || notifySettingsByUser.value[userId]
    if (data) {
      applyUserNotifySettings(data)
      applyNotifyIdentityFields(data)
      notifyBaseline.value = notifySnapshot()
      loadIdentityOptions()
    } else {
      notifyBaseline.value = ''
      notifySettingsLoadFailed.value = true
    }
  } catch {
    if (revision !== userNotifySettingsRevision || form.value.id !== userId) return
    const fallback = notifySettingsByUser.value[userId]
    if (fallback) {
      applyUserNotifySettings(fallback)
      applyNotifyIdentityFields(fallback)
      notifyBaseline.value = notifySnapshot()
      loadIdentityOptions()
    } else {
      notifySettingsLoadFailed.value = true
    }
  } finally {
    if (revision === userNotifySettingsRevision) notifySettingsLoading.value = false
  }
}

const retryLoadUserNotifySettings = async () => {
  if (!form.value.id) return
  await loadUserNotifySettings(form.value.id)
}

const senderOptions = (channel) => (senderSettings.value?.options || []).filter((option) => option.channel === channel)

const senderOptionLabel = (option) => {
  const parts = [`${option.name || ('#' + option.id)} · #${option.id}`]
  if (!option.ready) parts.push(option.reason || t('employeeNotify.senderUnavailable'))
  return parts.join(' — ')
}

const inheritSenderLabel = (channel) => {
  const defaultID = Number(senderSettings.value.selected?.[channel] || 0)
  const option = senderOptions(channel).find((item) => item.id === defaultID)
  if (!option) return t('employeeNotify.inheritTenantSender')
  return t('employeeNotify.inheritTenantSenderWithDefault', { name: `${option.name} · #${option.id}` })
}

const loadTenantSenderSettings = async () => {
  const revision = ++senderSettingsRevision
  senderOptionsLoading.value = true
  try {
    const res = await getTenantNotifySettings()
    if (revision !== senderSettingsRevision) return
    const data = extractPayload(res) || {}
    const selected = data.selected && typeof data.selected === 'object' && !Array.isArray(data.selected) ? data.selected : {}
    senderSettings.value = {
      options: Array.isArray(data.options) ? data.options : [],
      selected
    }
  } catch (e) {
    if (revision !== senderSettingsRevision) return
    ElMessage.error(e?.message || t('employeeNotify.senderLoadFailed'))
  } finally {
    if (revision === senderSettingsRevision) senderOptionsLoading.value = false
  }
}

const selectedSenderOption = (channel) => senderOptions(channel).find((option) => option.id === senderForm[channel]) || null

const refreshData = async () => {
  loading.value = true
  error.value = ''
  try {
    const params = {
      page: pagination.page,
      size: pagination.size
    }
    if (searchKeyword.value) params.keyword = searchKeyword.value
    if (roleFilter.value) params.role = roleFilter.value
    const [res, statsRes, overviewRes] = await Promise.all([
      listSystemUsers(params),
      typeof getSystemUserStats === 'function' ? getSystemUserStats().catch(() => null) : Promise.resolve(null),
      typeof getEmployeeNotifyOverview === 'function' ? getEmployeeNotifyOverview().catch(() => null) : Promise.resolve(null)
    ])
    const list = res?.list || res?.data?.list || res?.items || []
    users.value = list
    const overviewData = extractPayload(overviewRes)
    overview.value = Array.isArray(overviewData) ? overviewData : (overviewData?.list || [])
    pagination.total = res?.total ?? res?.data?.total ?? list.length
    const accountStats = statsRes?.data || statsRes
    if (accountStats && typeof accountStats === 'object') {
      stats.value = {
        total: Number(accountStats.total || 0),
        admins: Number(accountStats.admins || 0),
        agents: Number(accountStats.customer_service ?? accountStats.agents ?? 0),
        staff: Number(accountStats.staff || 0),
        disabled: Number(accountStats.disabled || 0)
      }
    }
  } catch (e) {
    error.value = t('systemUser.loadFailed')
    users.value = []
    stats.value = { total: 0, admins: 0, agents: 0, staff: 0, disabled: 0 }
    console.error(e)
  } finally {
    loading.value = false
  }
}

const showCreateDialog = async () => {
  await groupStore.ensure()
  resetForm()
  dialogVisible.value = true
  loadTenantSenderSettings()
  loadIdentityOptions()
}

const editUser = async (row) => {
  await groupStore.ensure()
  resetForm()
  form.value = {
    id: row.id,
    username: row.username || '',
    name: row.real_name || row.name || '',
    email: row.email || '',
    role: row.role || 'customer_service',
    phone: row.phone || '',
    password: '',
    status: typeof row.status === 'number' ? row.status : 1,
    notify_identities: { ...(row.notify_identities || {}) },
    sender_bindings: defaultSenderIDs()
  }
  applyUserNotifySettings(notifySettingsByUser.value[row.id])
  applyNotifyIdentityFields(notifySettingsByUser.value[row.id])
  notifyBaseline.value = notifySnapshot()
  notifySettingsLoadFailed.value = false
  dialogVisible.value = true
  loadTenantSenderSettings()
  loadUserNotifySettings(row.id)
}

const resetForm = () => {
  userNotifySettingsRevision++
  identityOptionsRevision++
  senderSettingsRevision++
  notifySettingsLoading.value = false
  notifySettingsLoadFailed.value = false
  notifyBaseline.value = ''
  identityOptionsLoading.value = false
  senderOptionsLoading.value = false
  for (const code of Object.keys(identityOptions.channels)) delete identityOptions.channels[code]
  for (const code of Object.keys(senderForm)) delete senderForm[code]
  form.value = {
    id: 0,
    username: '',
    name: '',
    email: '',
    role: 'customer_service',
    phone: '',
    password: '',
    status: 1,
    notify_identities: defaultNotifyIdentities(),
    sender_bindings: defaultSenderIDs()
  }
  applyUserNotifySettings(null)
  if (formRef.value) formRef.value.clearValidate()
}

const submitForm = async () => {
  if (!formRef.value || notifySettingsLoading.value) return
  const groups = notifyChannelGroups.value
  const identities = {}
  for (const group of groups) {
    const value = String(form.value.notify_identities?.[group.group_code] || '').trim()
    if (!isValidNotifyIdentity(group, value)) {
      ElMessage.error(t('employeeNotify.invalidIdentity', { name: group.name }))
      return
    }
    identities[group.group_code] = value
  }
  const senderBindings = {}
  for (const channel of externalSenderChannels.value) {
    senderBindings[channel] = Number(form.value.sender_bindings?.[channel]) || 0
  }
  await formRef.value.validate(async (valid) => {
    if (!valid) return
    submitting.value = true
    try {
      const account = {
        ...form.value,
        notify_identities: identities,
        sender_bindings: senderBindings
      }
      const savedRes = form.value.id
        ? await updateSystemUser(form.value.id, account)
        : await createSystemUser(account)
      const savedPayload = extractPayload(savedRes)
      const savedId = form.value.id || savedPayload?.id || savedPayload?.user?.id
      if (!savedId) {
        throw new Error(t('employeeNotify.saveMissingUser'))
      }
      if (notifySettingsLoadFailed.value) {
        ElMessage.warning(t('employeeNotify.accountSavedNotifySkipped'))
        dialogVisible.value = false
        await refreshData()
        return
      }
      try {
        await updateUserNotifySettings(savedId, {
          channels: notifyForm.channels,
          event_types: ['lead_discovery'],
          notify_identities: identities,
          sender_bindings: senderBindings
        })
      } catch (notifyErr) {
        ElMessage.warning(`${t('employeeNotify.accountSavedNotifyFailed')}：${notifyErr?.message || notifyErr}`)
        dialogVisible.value = false
        await refreshData()
        return
      }
      ElMessage.success(form.value.id ? t('systemUser.updateSuccess') : t('systemUser.createSuccess'))
      dialogVisible.value = false
      refreshData()
    } catch (e) {
      ElMessage.error(e?.message || t('systemUser.operationFailed'))
    } finally {
      submitting.value = false
    }
  })
}

const openSenderSettings = async () => {
  senderDialogVisible.value = true
  senderLoading.value = true
  try {
    await groupStore.ensure()
    const res = await getTenantNotifySettings()
    const data = extractPayload(res) || {}
    const selected = data.selected && typeof data.selected === 'object' && !Array.isArray(data.selected) ? data.selected : {}
    senderSettings.value = {
      options: Array.isArray(data.options) ? data.options : [],
      selected
    }
    for (const channel of externalSenderChannels.value) {
      senderForm[channel] = Number(selected[channel]) || undefined
    }
  } catch (e) {
    ElMessage.error(e?.message || t('employeeNotify.senderLoadFailed'))
  } finally {
    senderLoading.value = false
  }
}

const submitSenderSettings = async () => {
  senderSaving.value = true
  try {
    const bindings = {}
    for (const channel of externalSenderChannels.value) {
      bindings[channel] = Number(senderForm[channel]) || 0
    }
    await updateTenantNotifySettings({ sender_bindings: bindings })
    ElMessage.success(t('employeeNotify.senderSaveSuccess'))
    senderDialogVisible.value = false
    await refreshData()
  } catch (e) {
    ElMessage.error(e?.message || t('employeeNotify.senderSaveFailed'))
  } finally {
    senderSaving.value = false
  }
}

const resetPassword = async (row) => {
  try {
    const { value } = await ElMessageBox.prompt(
      t('systemUser.resetConfirmMessage', [row.username]),
      t('systemUser.resetConfirmTitle'),
      {
        type: 'warning',
        inputType: 'password',
        inputPlaceholder: t('systemUser.resetPasswordPlaceholder') || t('systemUser.passwordRequirement'),
        inputPattern: /^(?=.*[a-z])(?=.*[A-Z])(?=.*\d).{8,64}$/,
        inputErrorMessage: t('systemUser.passwordRequirement')
      }
    )
    await resetSystemUserPassword(row.id, value)
    ElMessage.success(t('systemUser.resetPasswordSuccess'))
  } catch (e) {
    if (e !== 'cancel' && e !== 'close') ElMessage.error(t('systemUser.resetFailed'))
  }
}

const deleteUser = async (row) => {
  try {
    await ElMessageBox.confirm(
      t('systemUser.deleteConfirmMessage', [row.username]),
      t('systemUser.deleteConfirmTitle'),
      { type: 'warning' }
    )
    await deleteSystemUser(row.id)
    ElMessage.success(t('systemUser.deleteSuccess2'))
    refreshData()
  } catch (e) {
    if (e !== 'cancel' && e !== 'close') ElMessage.error(t('systemUser.deleteFailed'))
  }
}

onMounted(async () => {
  await Promise.all([refreshData(), groupStore.ensure()])
})
</script>

<style scoped lang="scss">
.system-user-page { padding: 20px; }
.header-card {
  margin-bottom: 20px;
  :deep(.el-card__body) { display: flex; justify-content: space-between; align-items: center; }
  h2 { margin: 0 0 8px 0; }
  .subtitle { color: #909399; margin: 0; }
  .header-actions { display: flex; gap: 8px; align-items: center; }
}
.option-reason { color: #909399; font-size: 12px; margin-left: 8px; }
.stats-row {
  margin-bottom: 20px;
  .stat-item {
    text-align: center;
    .stat-label { color: #909399; font-size: 14px; margin-bottom: 10px; }
    .stat-value { font-size: 28px; font-weight: bold; }
  }
}
.card-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  .filter-area { display: flex; align-items: center; }
}
.notify-tag { margin-right: 4px; }
.notify-detail-failed { display: flex; align-items: center; gap: 8px; }
.notify-empty { color: #909399; font-size: 12px; }
.notify-hint { margin: 0 0 12px; color: #909399; font-size: 12px; line-height: 1.6; }
.notify-channel-list { display: block; width: 100%; }
.notify-channel-card {
  margin-bottom: 12px;
  padding: 12px 14px 4px;
  border: 1px solid var(--el-border-color-light);
  border-radius: 6px;
  background: var(--el-fill-color-extra-light);
}
.notify-channel-head { margin-bottom: 8px; }
.notify-channel-card :deep(.el-form-item:last-child) { margin-bottom: 8px; }
.notify-channel-card :deep(.notify-identity-select) { width: 100%; }
</style>
