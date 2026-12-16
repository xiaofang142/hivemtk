<template>
  <div class="feishu-account-management">
    <div class="account-tabs">
      <div class="account-list-container">
        <div class="account-search">
          <el-input
            v-model="searchKeyword"
            :placeholder="$t('输入账号名称搜索')"
            prefix-icon="Search"
            clearable
          />
          <div class="action-buttons">
            <el-button
              type="primary"
              @click="handleAdd"
            >
              {{ $t('添加飞书账号') }}
            </el-button>
            <el-button
              type="info"
              :loading="loading"
              @click="fetchAccounts"
            >
              <el-icon><Refresh /></el-icon>
              <span>{{ $t('刷新') }}</span>
            </el-button>
          </div>
        </div>

        <div
          v-loading="loading"
          class="account-list"
        >
          <el-table
            :data="filteredAccounts"
            style="width: 100%"
            border
          >
            <el-table-column
              prop="account_name"
              :label="$t('账号名称')"
              min-width="160"
            />
            <el-table-column
              prop="app_id"
              label="App ID"
              min-width="200"
            />
            <el-table-column
              :label="$t('状态')"
              width="100"
              align="center"
            >
              <template #default="scope">
                <el-tag
                  :type="scope.row.status === 1 ? 'success' : 'danger'"
                  effect="plain"
                >
                  {{ scope.row.status === 1 ? '正常' : '停用' }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column
              label="Webhook"
              width="110"
              align="center"
            >
              <template #default="scope">
                <el-tag
                  :type="scope.row.webhook_enabled ? 'success' : 'info'"
                  effect="plain"
                >
                  {{ scope.row.webhook_enabled ? '已启用' : '未启用' }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column
              label="智能体"
              width="110"
              align="center"
            >
              <template #default="scope">
                <el-tag
                  :type="scope.row.ai_agent_enabled ? 'success' : 'info'"
                  effect="plain"
                >
                  {{ scope.row.ai_agent_enabled ? '已启用' : '未启用' }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column
              label="Token"
              width="110"
              align="center"
            >
              <template #default="{ row }">
                <el-tag
                  v-if="row.token_cached === true"
                  type="success"
                  effect="plain"
                >
                  {{ $t('feishuAccount.cached') }}
                </el-tag>
                <el-tag
                  v-else-if="row.token_cached === false"
                  type="warning"
                  effect="plain"
                >
                  {{ $t('feishuAccount.notCached') }}
                </el-tag>
                <el-tag
                  v-else
                  type="info"
                  effect="plain"
                >
                  {{ $t('feishuAccount.unknown') }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column
              :label="$t('feishuAccount.lastError')"
              min-width="180"
            >
              <template #default="{ row }">
                {{ row.last_error_msg ? $t('feishuAccount.requestFailed') : '—' }}
              </template>
            </el-table-column>
            <el-table-column
              label="操作"
              width="480"
              fixed="right"
            >
              <template #default="scope">
                <el-button
                  size="small"
                  @click="handleEdit(scope.row)"
                >
                  编辑
                </el-button>
                <el-button
                  size="small"
                  :disabled="!scope.row.channel_account_id"
                  :data-testid="`feishu-policy-${scope.row.id}`"
                  @click="openPolicy(scope.row)"
                >
                  策略
                </el-button>
                <el-button
                  size="small"
                  type="success"
                  @click="handleTestSend(scope.row)"
                >
                  测试发送
                </el-button>
                <el-button
                  size="small"
                  type="warning"
                  @click="handleRefreshToken(scope.row)"
                >
                  刷新Token
                </el-button>
                <el-button
                  size="small"
                  type="primary"
                  @click="openBindingDialog(scope.row)"
                >
                  绑定AI
                </el-button>
                <el-button
                  size="small"
                  type="danger"
                  @click="handleDelete(scope.row)"
                >
                  删除
                </el-button>
              </template>
            </el-table-column>
          </el-table>
        </div>

        <div
          v-if="!loading && filteredAccounts.length === 0"
          class="empty-data"
        >
          <el-empty description="暂无飞书账号，点击右上角添加" />
        </div>
      </div>
    </div>

    <el-dialog
      v-model="dialogVisible"
      :title="dialogType === 'add' ? '添加飞书账号' : '编辑飞书账号'"
      width="640px"
      :close-on-click-modal="false"
      destroy-on-close
    >
      <el-form
        ref="accountFormRef"
        :model="accountForm"
        :rules="rules"
        :validate-on-rule-change="false"
        label-width="140px"
      >
        <el-form-item
          label="账号名称"
          prop="account_name"
        >
          <el-input
            v-model="accountForm.account_name"
            placeholder="用于识别，例如：飞书客服Bot"
          />
        </el-form-item>
        <el-form-item
          label="App ID"
          prop="app_id"
        >
          <el-input
            v-model="accountForm.app_id"
            :readonly="dialogType === 'edit'"
            placeholder="飞书开放平台 App ID"
          />
        </el-form-item>
        <el-form-item
          label="App Secret"
          prop="app_secret"
        >
          <el-input
            v-model="accountForm.app_secret"
            :placeholder="dialogType === 'edit' ? $t('feishuAccount.keepSecret') : $t('feishuAccount.appSecret')"
            type="password"
            autocomplete="new-password"
          />
        </el-form-item>
        <el-form-item
          label="Verification Token"
          prop="verification_token"
        >
          <el-input
            v-model="accountForm.verification_token"
            :placeholder="dialogType === 'edit' ? $t('feishuAccount.keepToken') : $t('feishuAccount.verificationToken')"
            type="password"
            autocomplete="new-password"
          />
        </el-form-item>
        <el-form-item
          label="Encrypt Key"
          prop="encrypt_key"
        >
          <el-input
            v-model="accountForm.encrypt_key"
            :placeholder="dialogType === 'edit' ? $t('feishuAccount.keepKey') : $t('feishuAccount.encryptKey')"
            type="password"
            autocomplete="new-password"
          />
        </el-form-item>
        <el-form-item
          v-if="dialogType === 'edit'"
          label="回调地址"
        >
          <el-input
            :model-value="feishuCallbackUrl"
            readonly
          >
            <template #append>
              <el-button @click="copyCallbackUrl">
                复制
              </el-button>
            </template>
          </el-input>
          <span class="form-hint">
            将此地址填到飞书开放平台「事件订阅 → 请求地址」。地址自带识别码，缺了它回调会被拒绝。
          </span>
        </el-form-item>
        <el-form-item
          label="启用 Webhook"
          prop="webhook_enabled"
        >
          <el-switch v-model="accountForm.webhook_enabled" />
          <span class="form-hint">开启后接受飞书事件推送（URL 验证 + 消息事件）</span>
        </el-form-item>
        <el-form-item
          label="启用 智能体"
          prop="ai_agent_enabled"
        >
          <el-switch v-model="accountForm.ai_agent_enabled" />
          <span class="form-hint">开启后，飞书入站消息自动触发 智能体流程</span>
        </el-form-item>
        <el-form-item
          v-if="dialogType === 'edit'"
          label="状态"
          prop="status"
        >
          <el-radio-group v-model="accountForm.status">
            <el-radio :value="1">
              正常
            </el-radio>
            <el-radio :value="0">
              停用
            </el-radio>
          </el-radio-group>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">
          取消
        </el-button>
        <el-button
          type="primary"
          :loading="submitting"
          @click="handleSubmit"
        >
          确定
        </el-button>
      </template>
    </el-dialog>

    <el-dialog
      v-model="testSendVisible"
      title="测试发送消息"
      width="500px"
    >
      <el-form
        :model="testSendForm"
        label-width="100px"
      >
        <el-form-item label="接收者">
          <el-input
            v-model="testSendForm.open_id"
            :placeholder="$t('feishuAccount.recipient')"
          />
        </el-form-item>
        <el-form-item label="消息内容">
          <el-input
            v-model="testSendForm.content"
            type="textarea"
            :rows="4"
            placeholder="请输入测试消息"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="testSendVisible = false">
          取消
        </el-button>
        <el-button
          type="primary"
          :loading="testSending"
          @click="submitTestSend"
        >
          发送
        </el-button>
      </template>
    </el-dialog>

    <el-dialog
      v-model="bindingVisible"
      title="绑定 智能体"
      width="500px"
    >
      <el-form
        :model="bindingForm"
        label-width="100px"
      >
        <el-form-item label="账号">
          <el-input
            :model-value="bindingForm.account_name"
            disabled
          />
        </el-form-item>
        <el-form-item label="智能体">
          <el-switch v-model="bindingForm.ai_agent_enabled" />
        </el-form-item>
        <el-form-item label="Webhook">
          <el-switch v-model="bindingForm.webhook_enabled" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="bindingVisible = false">
          取消
        </el-button>
        <el-button
          type="primary"
          :loading="bindingSubmitting"
          @click="submitBinding"
        >
          保存
        </el-button>
      </template>
    </el-dialog>
    <ChannelAccountPolicyDialog ref="policyDialog" />
  </div>
</template>

<script setup>
import i18n from '@/i18n'

import { ref, computed, onMounted } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { isUserReportedError } from '@/utils/errorReporting'
import { Refresh } from '@element-plus/icons-vue'
import { toList } from '@/utils/list'
import {
  listAccounts,
  createAccount,
  updateAccount,
  deleteAccount,
  testSend,
  refreshToken
} from '@/api/feishu'
import ChannelAccountPolicyDialog from '@/views/channels/ChannelAccountPolicyDialog.vue'

const loading = ref(false);
const submitting = ref(false)
const testSending = ref(false)
const bindingSubmitting = ref(false)
const accounts = ref([])
const searchKeyword = ref('')

const dialogVisible = ref(false);
const dialogType = ref('add');
const accountFormRef = ref(null)
const accountForm = ref(createAccountForm())

const testSendVisible = ref(false);
const testSendForm = ref({
  account_id: null,
  open_id: '',
  content: ''
})

const bindingVisible = ref(false);
const bindingForm = ref({
  account_id: null,
  account_name: '',
  ai_agent_enabled: false,
  webhook_enabled: false
})
const policyDialog = ref(null)

function openPolicy(row) {
  if (!row.channel_account_id) return
  policyDialog.value?.open(row.channel_account_id, { supportsGroup: true, platform: 'feishu' })
}

const rules = computed(() => {
  const required = { required: true, whitespace: true, trigger: 'blur' }
  const fields = { account_name: [{ ...required, message: i18n.global.t('请输入账号名称') }] }
  if (dialogType.value === 'add') {
    fields.app_id = [{ ...required, message: i18n.global.t('请输入 App ID') }]
    fields.app_secret = [{ ...required, message: i18n.global.t('请输入 App Secret') }]
  }
  return fields
})

const filteredAccounts = computed(() => {
  if (!searchKeyword.value) return accounts.value
  return accounts.value.filter(a =>
    a.account_name?.toLowerCase().includes(searchKeyword.value.toLowerCase())
  )
});

const fetchAccounts = async () => {
  loading.value = true
  try {
    const res = await listAccounts()
    accounts.value = toList(res)
  } catch (e) {
    if (!isUserReportedError(e)) ElMessage.error(i18n.global.t('操作失败'))
  } finally {
    loading.value = false
  }
};

function createAccountForm(row = {}) {
  return {
    id: row.id,
    account_name: row.account_name ?? '',
    app_id: row.app_id ?? '',
    app_secret: '',
    verification_token: '',
    encrypt_key: '',
    webhook_enabled: row.webhook_enabled ?? false,
    ai_agent_enabled: row.ai_agent_enabled ?? false,
    status: row.status ?? 1,
    identify_code: row.identify_code ?? ''
  }
}

const handleAdd = () => {
  dialogType.value = 'add'
  accountForm.value = createAccountForm()
  dialogVisible.value = true
}

const handleEdit = (row) => {
  dialogType.value = 'edit'
  accountForm.value = createAccountForm(row)
  dialogVisible.value = true
}

const feishuCallbackUrl = computed(() => {
  if (dialogType.value !== 'edit' || !accountForm.value.id) return ''
  const base = `${window.location.origin}/api/webhook/feishu/${accountForm.value.id}`
  const code = (accountForm.value.identify_code || '').trim()
  return code ? `${base}?identify_code=${encodeURIComponent(code)}` : base
})

const copyCallbackUrl = async () => {
  const url = feishuCallbackUrl.value
  if (!url) return
  try {
    await navigator.clipboard.writeText(url)
    ElMessage.success('回调地址已复制')
  } catch {
    ElMessage.warning('复制失败，请手动选择文本复制')
  }
}

const handleSubmit = async () => {
  if (!accountFormRef.value || submitting.value) return
  await accountFormRef.value.validate(async (valid) => {
    if (!valid || submitting.value) return
    submitting.value = true
    try {
      const isEdit = dialogType.value === 'edit'
      const form = accountForm.value
      const payload = {
        account_name: form.account_name.trim(),
        webhook_enabled: form.webhook_enabled,
        ai_agent_enabled: form.ai_agent_enabled
      }
      for (const field of ['app_secret', 'verification_token', 'encrypt_key']) {
        const replacement = form[field].trim()
        if (replacement) payload[field] = replacement
      }
      if (isEdit) {
        await updateAccount(form.id, { ...payload, status: form.status })
      } else {
        await createAccount({ ...payload, app_id: form.app_id.trim() })
      }
      ElMessage.success(isEdit ? '更新成功' : '创建成功')
      dialogVisible.value = false
      await fetchAccounts()
    } catch (e) {
      if (!isUserReportedError(e)) ElMessage.error(i18n.global.t('操作失败'))
    } finally {
      submitting.value = false
    }
  })
}

const handleDelete = async (row) => {
  try {
    await ElMessageBox.confirm(
      `确定要删除账号 "${row.account_name}" 吗？`,
      '确认删除',
      { type: 'warning' }
    )
    await deleteAccount(row.id)
    ElMessage.success(i18n.global.t('删除成功'))
    await fetchAccounts()
  } catch (e) {
    if (!isUserReportedError(e)) ElMessage.error(i18n.global.t('操作失败'))
  }
}

const handleTestSend = (row) => {
  testSendForm.value = {
    account_id: row.id,
    open_id: '',
    content: i18n.global.t('这是一条来自 hivemtk 的测试消息，飞书账号：') + row.account_name
  }
  testSendVisible.value = true
}

const submitTestSend = async () => {
  if (testSending.value) return
  const recipient = testSendForm.value.open_id.trim()
  if (!/^ou_\S+$/.test(recipient)) {
    ElMessage.warning(i18n.global.t('feishuAccount.recipient'))
    return
  }
  if (!testSendForm.value.content.trim()) {
    ElMessage.warning(i18n.global.t('请输入消息内容'))
    return
  }
  testSending.value = true
  try {
    await testSend(testSendForm.value.account_id, {
      open_id: recipient,
      content: testSendForm.value.content
    })
    ElMessage.success(i18n.global.t('测试消息已发送'))
    testSendVisible.value = false
  } catch {
    ElMessage.error(i18n.global.t('feishuAccount.requestFailed'))
  } finally {
    testSending.value = false
  }
}

const handleRefreshToken = async (row) => {
  try {
    await refreshToken(row.id)
    ElMessage.success(i18n.global.t('Token 刷新成功'))
    await fetchAccounts()
  } catch {
    ElMessage.error(i18n.global.t('feishuAccount.requestFailed'))
  }
}

const openBindingDialog = (row) => {
  bindingForm.value = {
    account_id: row.id,
    account_name: row.account_name,
    ai_agent_enabled: row.ai_agent_enabled || false,
    webhook_enabled: row.webhook_enabled || false
  }
  bindingVisible.value = true
}

const submitBinding = async () => {
  bindingSubmitting.value = true
  try {
    await updateAccount(bindingForm.value.account_id, {
      ai_agent_enabled: bindingForm.value.ai_agent_enabled,
      webhook_enabled: bindingForm.value.webhook_enabled
    })
    ElMessage.success(i18n.global.t('保存成功'))
    bindingVisible.value = false
    await fetchAccounts()
  } catch (e) {
    if (!isUserReportedError(e)) ElMessage.error(i18n.global.t('操作失败'))
  } finally {
    bindingSubmitting.value = false
  }
}

onMounted(() => {
  fetchAccounts()
});
</script>

<style scoped>
.feishu-account-management {
  padding: 16px;
}
.account-search {
  display: flex;
  gap: 12px;
  margin-bottom: 16px;
  align-items: center;
}
.action-buttons {
  display: flex;
  gap: 8px;
}
.empty-data {
  padding: 40px 0;
  text-align: center;
}
.form-hint {
  margin-left: 12px;
  color: #909399;
  font-size: 12px;
}
</style>
