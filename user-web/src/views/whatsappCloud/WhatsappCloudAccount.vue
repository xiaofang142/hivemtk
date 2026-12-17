<template>
  <el-alert
    v-if="!userStore.isAdmin"
    :title="$t('http.accessDenied')"
    type="warning"
    :closable="false"
  />
  <div
    v-else
    class="whatsapp-cloud"
  >
    <el-card class="card">
      <template #header>
        <div class="card-header">
          <span>WhatsApp Cloud 账号</span>
          <el-button
            type="primary"
            @click="openCreate"
          >
            新增账号
          </el-button>
        </div>
      </template>

      <el-table
        v-loading="loading"
        :data="tableData"
        border
        stripe
      >
        <template #empty>
          <span
            v-if="listFailed"
            role="alert"
          >
            {{ $t('加载账号失败') }}
            <el-button
              type="primary"
              link
              :loading="loading"
              @click="loadData"
            >
              {{ $t('重试') }}
            </el-button>
          </span>
          <span v-else>{{ loading ? '' : $t('common.noData') }}</span>
        </template>
        <el-table-column
          prop="id"
          label="ID"
          width="70"
        />
        <el-table-column
          prop="account_name"
          label="名称"
          min-width="120"
        />
        <el-table-column
          prop="phone_number_id"
          label="PhoneNumberID"
          min-width="130"
          show-overflow-tooltip
        />
        <el-table-column
          prop="whatsapp_business_id"
          label="WABA ID"
          min-width="120"
          show-overflow-tooltip
        />
        <el-table-column
          label="启用接收"
          width="90"
          align="center"
        >
          <template #default="{ row }">
            <el-tag
              :type="row.webhook_enabled ? 'success' : 'info'"
              size="small"
            >
              {{ row.webhook_enabled ? '已启用' : '未启用' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          label="智能体回复"
          width="100"
          align="center"
        >
          <template #default="{ row }">
            <el-tag
              :type="row.ai_agent_enabled ? 'success' : 'info'"
              size="small"
            >
              {{ row.ai_agent_enabled ? '已开启' : '未开启' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          label="操作"
          width="320"
          fixed="right"
        >
          <template #default="{ row }">
            <el-button
              link
              type="primary"
              @click="openTestSend(row)"
            >
              测试发送
            </el-button>
            <el-button
              link
              type="primary"
              @click="openBind(row)"
            >
              绑定AI
            </el-button>
            <el-button
              link
              type="primary"
              :disabled="!callbackUrl(row.id, row.identify_code)"
              @click="copyCallbackUrl(row)"
            >
              复制回调URL
            </el-button>
            <el-button
              link
              type="primary"
              @click="openEdit(row)"
            >
              编辑
            </el-button>
            <el-button
              link
              type="danger"
              @click="handleDelete(row)"
            >
              删除
            </el-button>
          </template>
        </el-table-column>
      </el-table>

      <el-pagination
        v-if="total > pageSize"
        class="pager"
        background
        layout="total, prev, pager, next"
        :total="total"
        :page-size="pageSize"
        :current-page="page"
        @current-change="handlePage"
      />
    </el-card>

    <el-dialog
      v-model="dialogVisible"
      :title="dialogMode === 'edit' ? '编辑 WhatsApp Cloud 账号' : '新增 WhatsApp Cloud 账号'"
      width="640px"
    >
      <el-form
        :model="form"
        :disabled="saving"
        label-width="150px"
      >
        <el-form-item
          label="名称"
          prop="name"
        >
          <el-input
            v-model="form.name"
            placeholder="账号名称"
          />
        </el-form-item>
        <el-form-item
          label="PhoneNumberID"
          prop="phone_number_id"
        >
          <el-input
            v-model="form.phone_number_id"
            :readonly="dialogMode === 'edit'"
            placeholder="WhatsApp 电话号码 ID"
          />
        </el-form-item>
        <el-form-item
          label="WABA ID"
          prop="whatsapp_business_id"
        >
          <el-input
            v-model="form.whatsapp_business_id"
            :readonly="dialogMode === 'edit'"
            placeholder="WhatsApp Business Account ID"
          />
        </el-form-item>
        <el-form-item
          label="Access Token"
          prop="access_token"
        >
          <el-input
            v-model="form.access_token"
            type="password"
            autocomplete="new-password"
            :placeholder="dialogMode === 'edit' ? $t('whatsappManagement.retain') : 'Access Token'"
          />
        </el-form-item>
        <el-form-item
          label="App Secret"
          prop="app_secret"
        >
          <el-input
            v-model="form.app_secret"
            type="password"
            autocomplete="new-password"
            :placeholder="dialogMode === 'edit' ? $t('whatsappManagement.retain') : 'App Secret'"
          />
        </el-form-item>
        <el-form-item
          label="Verify Token"
          prop="verify_token"
        >
          <el-input
            v-model="form.verify_token"
            type="password"
            autocomplete="new-password"
            :placeholder="dialogMode === 'edit' ? $t('whatsappManagement.retain') : 'Verify Token'"
          />
          <div class="form-hint">
            在 Meta「Webhook 配置」中填写此 Token，用于 GET 验证回调地址。
          </div>
        </el-form-item>

        <el-divider content-position="left">
          回调（接收客户消息 → 智能体自动回复）
        </el-divider>
        <el-form-item
          v-if="dialogMode === 'edit' && callbackUrl(form.id, form.identify_code)"
          label="回调 URL"
        >
          <el-input
            :model-value="callbackUrl(form.id, form.identify_code)"
            readonly
          >
            <template #append>
              <el-button @click="copyText(callbackUrl(form.id, form.identify_code))">
                复制
              </el-button>
            </template>
          </el-input>
          <div class="form-hint">
            将此 URL 配置到 Meta「Webhook 配置」的回调 URL 栏。
          </div>
        </el-form-item>
        <el-form-item label="启用接收">
          <el-switch v-model="form.webhook_enabled" />
          <span class="form-hint-inline">开启后接收客户消息回调</span>
        </el-form-item>
        <el-form-item label="智能体回复">
          <el-switch v-model="form.ai_agent_enabled" />
          <span class="form-hint-inline">开启后由已绑定智能体自动回复客户消息</span>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">
          取消
        </el-button>
        <el-button
          type="primary"
          :loading="saving"
          @click="submit"
        >
          保存
        </el-button>
      </template>
    </el-dialog>

    <el-dialog
      v-model="testVisible"
      :title="`测试发送 · ${testForm.name} (#${testForm.id})`"
      :show-close="!testing"
      :close-on-click-modal="!testing"
      :close-on-press-escape="!testing"
      width="520px"
    >
      <el-form
        :model="testForm"
        :disabled="testing"
        label-width="90px"
      >
        <el-form-item label="接收号码">
          <el-input
            v-model="testForm.to"
            placeholder="国际格式，如 8613800138000"
          />
        </el-form-item>
        <el-form-item label="消息内容">
          <el-input
            v-model="testForm.content"
            type="textarea"
            :rows="3"
            placeholder="测试消息内容"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button
          :disabled="testing"
          @click="testVisible = false"
        >
          取消
        </el-button>
        <el-button
          type="primary"
          :loading="testing"
          @click="submitTestSend"
        >
          发送
        </el-button>
      </template>
    </el-dialog>

    <agent-binding-dialog
      v-if="bindRow"
      :key="bindRow.id"
      v-model="bindVisible"
      channel-type="whatsapp"
      :account-id="String(bindRow?.id)"
      :account-label="bindRow?.account_name || bindRow?.name"
      :account-enabled="bindRow.webhook_enabled !== false"
      @saved="onBindSaved"
    />
  </div>
</template>

<script setup>
import { computed, ref, reactive, watch, onBeforeUnmount } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import i18n from '@/i18n'
import { useUserStore } from '@/stores/user'
import AgentBindingDialog from '@/components/AgentBindingDialog.vue'
import { copyToClipboard } from '@/utils/clipboard.js'
import { isUserReportedError } from '@/utils/errorReporting'
import {
  listWhatsappCloud,
  getWhatsappCloud,
  createWhatsappCloud,
  updateWhatsappCloud,
  deleteWhatsappCloud,
  testSendWhatsappCloud
} from '@/api/whatsappCloud'

const userStore = useUserStore()
const loading = ref(false)
const listFailed = ref(false)
const saving = ref(false)
const testing = ref(false)
const accounts = ref([])
const serverPaginated = ref(false)
const reportedTotal = ref(0)
const total = computed(() => serverPaginated.value ? reportedTotal.value : accounts.value.length)
const page = ref(1)
const pageSize = 10
const tableData = computed(() => serverPaginated.value ? accounts.value : accounts.value.slice((page.value - 1) * pageSize, page.value * pageSize))
let identityVersion = 0
let listVersion = 0
let editorVersion = 0

const dialogVisible = ref(false)
const dialogMode = ref('create')
const emptyForm = {
  id: null,
  name: '',
  phone_number_id: '',
  whatsapp_business_id: '',
  access_token: '',
  app_secret: '',
  verify_token: '',
  webhook_enabled: false,
  ai_agent_enabled: false,
  identify_code: ''
}
const form = reactive({ ...emptyForm })

const testVisible = ref(false)
const testForm = reactive({ id: null, name: '', to: '', content: '' })

const bindVisible = ref(false)
const bindRow = ref(null)

function callbackUrl(id, identifyCode) {
  if (!id) return ''
  const base = `${window.location.origin}/api/webhook/whatsapp/${id}`
  const code = String(identifyCode || '').trim()
  return code ? `${base}?identify_code=${encodeURIComponent(code)}` : ''
}

async function loadData() {
  if (!userStore.isAdmin) return
  const version = ++listVersion
  loading.value = true
  try {
    const result = await listWhatsappCloud({ page: page.value, page_size: pageSize })
    if (version !== listVersion) return
    const rows = Array.isArray(result) ? result : result?.data ?? result?.list
    if (!Array.isArray(rows)) throw Error(i18n.global.t('http.unexpectedResponse'))
    serverPaginated.value = !Array.isArray(result)
    reportedTotal.value = result?.total ?? rows.length
    accounts.value = rows
    listFailed.value = false
    if (!serverPaginated.value) page.value = Math.max(1, Math.min(page.value, Math.max(1, Math.ceil(total.value / pageSize))))
  } catch (e) {
    if (version !== listVersion) return
    accounts.value = []
    listFailed.value = true
    reportedTotal.value = 0
    if (!isUserReportedError(e)) ElMessage.error(i18n.global.t('加载账号失败'))
  } finally {
    if (version === listVersion) loading.value = false
  }
}

watch(dialogVisible, visible => {
  if (visible) return
  editorVersion++
  saving.value = false
  Object.assign(form, emptyForm)
}, { flush: 'sync' })

function openCreate() {
  if (!userStore.isAdmin || saving.value) return
  editorVersion++
  dialogMode.value = 'create'
  Object.assign(form, emptyForm)
  dialogVisible.value = true
}

async function openEdit(row) {
  if (!userStore.isAdmin || saving.value || !row.id) return
  const version = ++editorVersion
  const id = row.id
  try {
    const detail = await getWhatsappCloud(id)
    if (version !== editorVersion) return
    if (detail?.id !== id || typeof detail.ai_agent_enabled !== 'boolean') throw Error(i18n.global.t('http.unexpectedResponse'))
    dialogMode.value = 'edit'
    Object.assign(form, emptyForm, {
      id,
      name: detail.account_name || detail.name || '',
      phone_number_id: detail.phone_number_id || '',
      whatsapp_business_id: detail.whatsapp_business_id || '',
      ai_agent_enabled: detail.ai_agent_enabled,
      webhook_enabled: detail.webhook_enabled === true,
      identify_code: detail.identify_code || ''
    })
    dialogVisible.value = true
  } catch (e) {
    if (version === editorVersion && !isUserReportedError(e)) ElMessage.error('获取详情失败：' + (e.message || e))
  }
}

async function submit() {
  if (!userStore.isAdmin || !dialogVisible.value || saving.value) return
  const editing = dialogMode.value === 'edit'
  if (editing && !form.id) return
  const version = editorVersion
  const payload = {
    account_name: form.name.trim(),
    webhook_enabled: form.webhook_enabled,
    ai_agent_enabled: form.ai_agent_enabled
  }
  for (const field of ['access_token', 'app_secret', 'verify_token']) {
    if (form[field].trim()) payload[field] = form[field].trim()
  }
  if (!payload.account_name) { ElMessage.warning('请输入账号名称'); return }
  if (!editing) {
    payload.phone_number_id = form.phone_number_id.trim()
    payload.whatsapp_business_id = form.whatsapp_business_id.trim()
    if (!payload.phone_number_id) { ElMessage.warning('请输入 Phone Number ID'); return }
    if (!payload.whatsapp_business_id) { ElMessage.warning('请输入 WhatsApp Business ID'); return }
    if (!payload.access_token) { ElMessage.warning('请输入 Access Token'); return }
  }
  saving.value = true
  try {
    if (editing) {
      await updateWhatsappCloud(form.id, payload)
    } else {
      await createWhatsappCloud(payload)
    }
    if (version !== editorVersion) return
    ElMessage.success('保存成功')
    dialogVisible.value = false
    loadData()
  } catch (e) {
    if (version === editorVersion && !isUserReportedError(e)) ElMessage.error('保存失败：' + (e.message || e))
  } finally {
    if (version === editorVersion) saving.value = false
  }
}

async function handleDelete(row) {
  if (!userStore.isAdmin || !row.id) return
  const version = identityVersion
  const id = row.id
  try {
    await ElMessageBox.confirm(`确认删除账号「${row.account_name || row.name || row.id}」？`, '提示', { type: 'warning' })
  } catch {
    return
  }
  try {
    if (version !== identityVersion || !userStore.isAdmin) return
    await deleteWhatsappCloud(id)
    if (version !== identityVersion) return
    ElMessage.success('已删除')
    loadData()
  } catch (e) {
    if (version === identityVersion && !isUserReportedError(e)) ElMessage.error('删除失败：' + (e.message || e))
  }
}

function openTestSend(row) {
  if (!userStore.isAdmin || testing.value || !row.id) return
  testForm.id = row.id
  testForm.name = row.account_name
  testForm.to = ''
  testForm.content = ''
  testVisible.value = true
}

async function submitTestSend() {
  if (!userStore.isAdmin || !testVisible.value || !testForm.id || testing.value) return
  const version = identityVersion
  if (!testForm.to.trim() || !testForm.content.trim()) {
    ElMessage.warning('请填写接收号码与消息内容')
    return
  }
  testing.value = true
  try {
    await testSendWhatsappCloud(testForm.id, { to_phone: testForm.to.trim(), content: testForm.content })
    if (version !== identityVersion) return
    ElMessage.success(i18n.global.t('whatsappManagement.accepted'))
    testVisible.value = false
  } catch (e) {
    if (version !== identityVersion) return
    if (!isUserReportedError(e)) ElMessage.error(e.message || i18n.global.t('http.requestFailed'))
  } finally {
    if (version === identityVersion) testing.value = false
  }
}

function openBind(row) {
  if (!userStore.isAdmin || !row.id) return
  bindRow.value = row
  bindVisible.value = true
}

function onBindSaved() {
  ElMessage.success('AI 绑定已保存')
  loadData()
}

async function copyText(text) {
  if (!text) return
  const copied = await copyToClipboard(text)
  if (copied) {
    ElMessage.success('已复制到剪贴板')
  } else {
    ElMessage.error('复制失败，请手动复制')
  }
}

function copyCallbackUrl(row) {
  copyText(callbackUrl(row.id, row.identify_code))
}

function handlePage(p) {
  page.value = Math.max(1, Math.min(p, Math.max(1, Math.ceil(total.value / pageSize))))
  if (serverPaginated.value) loadData()
}

function invalidateRequests() {
  identityVersion++
  editorVersion++
  listVersion++
}

watch([() => userStore.userInfo.tenant_id, () => userStore.userInfo.id, () => userStore.isAdmin], () => {
  invalidateRequests()
  accounts.value = []
  reportedTotal.value = 0
  listFailed.value = false
  page.value = 1
  dialogVisible.value = testVisible.value = bindVisible.value = false
  loading.value = saving.value = testing.value = false
  bindRow.value = null
  Object.assign(form, emptyForm)
  Object.assign(testForm, { id: null, name: '', to: '', content: '' })
  if (userStore.isAdmin) loadData()
}, { immediate: true, flush: 'sync' })
onBeforeUnmount(invalidateRequests)
</script>

<style scoped>
.card-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
}
.pager {
  margin-top: 16px;
  justify-content: flex-end;
}
.form-hint {
  font-size: 12px;
  color: #909399;
  line-height: 1.5;
  margin-top: 4px;
}
.form-hint-inline {
  font-size: 12px;
  color: #909399;
  margin-left: 10px;
}
</style>
