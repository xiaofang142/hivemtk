<template>
  <div class="system-user-page">
    <el-card class="header-card">
      <div>
        <h2>{{ t('systemUser.title') }}</h2>
        <p class="subtitle">
          {{ t('systemUser.headerSubtitle') }}
        </p>
      </div>
      <el-button
        type="primary"
        @click="showCreateDialog"
      >
        <el-icon><Plus /></el-icon>
        {{ t('systemUser.create') }}
      </el-button>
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
      <el-col :span="6">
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
      <el-col :span="6">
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
      <el-col :span="6">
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
          min-width="180"
        >
          <template #default="{ row }">
            <el-tag
              v-if="row.wecom_user_id"
              size="small"
              class="notify-tag"
              type="success"
            >
              {{ t('systemUser.wecomShort') }}
            </el-tag>
            <el-tag
              v-if="row.feishu_open_id"
              size="small"
              class="notify-tag"
              type="primary"
            >
              {{ t('systemUser.feishuShort') }}
            </el-tag>
            <el-tag
              v-if="row.telegram_chat_id"
              size="small"
              class="notify-tag"
              type="info"
            >
              {{ t('systemUser.telegramShort') }}
            </el-tag>
            <span
              v-if="!row.wecom_user_id && !row.feishu_open_id && !row.telegram_chat_id"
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

        <el-divider content-position="left">
          {{ t('systemUser.notificationChannels') }}
        </el-divider>
        <p class="notify-hint">
          {{ t('systemUser.notificationHint') }}
        </p>
        <el-form-item
          :label="t('systemUser.wecomId')"
          prop="wecom_user_id"
        >
          <el-input
            v-model="form.wecom_user_id"
            :placeholder="t('systemUser.wecomPlaceholder')"
          />
        </el-form-item>
        <el-form-item
          :label="t('systemUser.feishuId')"
          prop="feishu_open_id"
        >
          <el-input
            v-model="form.feishu_open_id"
            :placeholder="t('systemUser.feishuPlaceholder')"
          />
        </el-form-item>
        <el-form-item
          :label="t('systemUser.telegramChatId')"
          prop="telegram_chat_id"
        >
          <el-input
            v-model="form.telegram_chat_id"
            :placeholder="t('systemUser.telegramPlaceholder')"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">
          {{ t('systemUser.cancel') }}
        </el-button>
        <el-button
          type="primary"
          :loading="submitting"
          @click="submitForm"
        >
          {{ t('systemUser.confirm') }}
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { ref, reactive, computed, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Plus } from '@element-plus/icons-vue'
import {
  listSystemUsers,
  getSystemUserStats,
  createSystemUser,
  updateSystemUser,
  deleteSystemUser,
  resetSystemUserPassword
} from '@/api/systemUser.js'
import PageState from '@/components/PageState.vue'
import { getRoleLabel, getRoleTagType } from '@/constants/role'
import { getEnabledLabel, getEnabledTagType } from '@/constants/enabled'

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
const stats = ref({ total: 0, admins: 0, agents: 0, disabled: 0 })

const pagination = reactive({ page: 1, size: 20, total: 0 })

const dialogVisible = ref(false)
const formRef = ref()
const form = ref({
  id: 0,
  username: '',
  name: '',
  email: '',
  role: 'customer_service',
  phone: '',
  password: '',
  status: 1,
  wecom_user_id: '',
  feishu_open_id: '',
  telegram_chat_id: ''
})

function validTelegramChatId(value) {
  const chatId = String(value || '').trim()
  if (!chatId) return true
  if (!/^[+-]?\d+$/.test(chatId)) return false
  const id = BigInt(chatId)
  return id !== BigInt(0) && BigInt.asIntN(64, id) === id
}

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
    { required: true, type: 'email', message: t('systemUser.validEmail'), trigger: 'blur' }
  ],
  phone: [
    { required: true, message: t('systemUser.phoneRequired'), trigger: 'blur' },
    { pattern: /^(?:\+?86)?1[3-9]\d{9}$/, message: t('systemUser.phoneInvalid'), trigger: 'blur' }
  ],
  role: [{ required: true, message: t('systemUser.rolePlaceholder'), trigger: 'change' }],
  telegram_chat_id: [{
    validator: (_, value) => validTelegramChatId(value),
    message: t('systemUser.telegramInvalid'),
    trigger: 'blur'
  }],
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
    const [res, statsRes] = await Promise.all([
      listSystemUsers(params),
      typeof getSystemUserStats === 'function' ? getSystemUserStats().catch(() => null) : Promise.resolve(null)
    ])
    const list = res?.list || res?.data?.list || res?.items || []
    users.value = list
    pagination.total = res?.total ?? res?.data?.total ?? list.length
    const accountStats = statsRes?.data || statsRes
    if (accountStats && typeof accountStats === 'object') {
      stats.value = {
        total: Number(accountStats.total || 0),
        admins: Number(accountStats.admins || 0),
        agents: Number(accountStats.customer_service ?? accountStats.agents ?? 0),
        disabled: Number(accountStats.disabled || 0)
      }
    }
  } catch (e) {
    error.value = t('systemUser.loadFailed')
    users.value = []
    stats.value = { total: 0, admins: 0, agents: 0, disabled: 0 }
    console.error(e)
  } finally {
    loading.value = false
  }
}

const showCreateDialog = () => {
  resetForm()
  dialogVisible.value = true
}

const editUser = (row) => {
  form.value = {
    id: row.id,
    username: row.username || '',
    name: row.real_name || row.name || '',
    email: row.email || '',
    role: row.role || 'customer_service',
    phone: row.phone || '',
    password: '',
    status: typeof row.status === 'number' ? row.status : 1,
    wecom_user_id: row.wecom_user_id || '',
    feishu_open_id: row.feishu_open_id || '',
    telegram_chat_id: row.telegram_chat_id || ''
  }
  dialogVisible.value = true
}

const resetForm = () => {
  form.value = {
    id: 0,
    username: '',
    name: '',
    email: '',
    role: 'customer_service',
    phone: '',
    password: '',
    status: 1,
    wecom_user_id: '',
    feishu_open_id: '',
    telegram_chat_id: ''
  }
  if (formRef.value) formRef.value.clearValidate()
}

const submitForm = async () => {
  if (!formRef.value) return
  await formRef.value.validate(async (valid) => {
    if (!valid) return
    submitting.value = true
    try {
      const account = {
        ...form.value,
        wecom_user_id: form.value.wecom_user_id.trim(),
        feishu_open_id: form.value.feishu_open_id.trim(),
        telegram_chat_id: form.value.telegram_chat_id.trim()
      }
      if (form.value.id) {
        await updateSystemUser(form.value.id, account)
        ElMessage.success(t('systemUser.updateSuccess'))
      } else {
        await createSystemUser(account)
        ElMessage.success(t('systemUser.createSuccess'))
      }
      dialogVisible.value = false
      refreshData()
    } catch (e) {
      ElMessage.error(e?.message || t('systemUser.operationFailed'))
    } finally {
      submitting.value = false
    }
  })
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

onMounted(() => refreshData())
</script>

<style scoped lang="scss">
.system-user-page { padding: 20px; }
.header-card {
  margin-bottom: 20px;
  :deep(.el-card__body) { display: flex; justify-content: space-between; align-items: center; }
  h2 { margin: 0 0 8px 0; }
  .subtitle { color: #909399; margin: 0; }
}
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
.notify-empty { color: #909399; font-size: 12px; }
.notify-hint { margin: 0 0 12px; color: #909399; font-size: 12px; line-height: 1.6; }
</style>
