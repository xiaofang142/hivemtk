<template>
  <div class="dingtalk-app">
    <el-card class="card">
      <template #header>
        <div class="card-header">
          <span>{{ t('dingAppAudit.title') }}</span>
          <el-button
            type="primary"
            @click="openCreate"
          >
            {{ t('dingAppAudit.add') }}
          </el-button>
        </div>
      </template>

      <el-table
        v-loading="loading"
        :data="visibleAccounts"
        row-key="id"
        border
        stripe
      >
        <template #empty>
          <template v-if="listFailed">
            {{ t('dingAppAudit.listFailed') }}
            <el-button
              link
              type="primary"
              @click="loadAccounts"
            >
              {{ t('common.refresh') }}
            </el-button>
          </template>
          <span v-else-if="!loading">{{ t('common.noData') }}</span>
        </template>
        <el-table-column
          prop="id"
          label="ID"
          width="70"
        />
        <el-table-column
          prop="account_name"
          :label="t('dingAppAudit.name')"
          min-width="120"
        />
        <el-table-column
          prop="app_key"
          label="AppKey"
          min-width="130"
          show-overflow-tooltip
        />
        <el-table-column
          prop="agent_id"
          label="AgentId"
          min-width="100"
          show-overflow-tooltip
        />
        <el-table-column
          :label="t('dingAppAudit.inbound')"
          min-width="110"
          align="center"
        >
          <template #default="{ row }">
            <el-tag
              :type="row.inbound_enabled ? 'success' : 'info'"
              size="small"
            >
              {{ row.inbound_enabled ? t('dingAppAudit.enabled') : t('dingAppAudit.disabled') }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          :label="t('dingAppAudit.bind')"
          min-width="120"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            <el-tag
              v-if="row.ai_agent_id"
              type="success"
              size="small"
            >
              <EntityLabel
                entity="agent"
                :value="row.ai_agent_id"
              />
            </el-tag>
            <el-tag
              v-else
              type="info"
              size="small"
            >
              {{ t('dingAppAudit.unbound') }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          :label="t('dingAppAudit.actions')"
          width="320"
          fixed="right"
        >
          <template #default="{ row }">
            <el-button
              link
              type="primary"
              :disabled="deletingIds.has(row.id)"
              @click="openTest(row)"
            >
              {{ t('dingAppAudit.test') }}
            </el-button>
            <el-button
              link
              type="primary"
              :disabled="deletingIds.has(row.id)"
              @click="openBind(row)"
            >
              {{ t('dingAppAudit.bind') }}
            </el-button>
            <el-button
              link
              type="primary"
              @click="copyCallbackUrl(row)"
            >
              {{ t('dingAppAudit.copyUrl') }}
            </el-button>
            <el-button
              link
              type="primary"
              :disabled="deletingIds.has(row.id)"
              @click="openEdit(row)"
            >
              {{ t('dingAppAudit.edit') }}
            </el-button>
            <el-button
              link
              type="danger"
              :loading="deletingIds.has(row.id)"
              @click="handleDelete(row)"
            >
              {{ t('dingAppAudit.delete') }}
            </el-button>
          </template>
        </el-table-column>
      </el-table>

      <el-pagination
        v-if="accounts.length > pageSize"
        class="pager"
        background
        layout="total, prev, pager, next"
        :total="accounts.length"
        :page-size="pageSize"
        :current-page="page"
        @update:current-page="changePage"
      />
    </el-card>

    <el-dialog
      v-model="dialogVisible"
      :title="editing ? t('dingAppAudit.editTitle') : t('dingAppAudit.addTitle')"
      :show-close="!saving"
      :close-on-click-modal="!saving"
      :close-on-press-escape="!saving"
      destroy-on-close
      width="680px"
      @closed="resetDraft()"
    >
      <el-form
        ref="accountForm"
        :model="form"
        :rules="accountRules"
        :validate-on-rule-change="false"
        :disabled="saving"
        label-width="150px"
        @submit.prevent="submit"
      >
        <el-form-item
          :label="t('dingAppAudit.name')"
          prop="account_name"
        >
          <el-input
            v-model="form.account_name"
            :placeholder="t('dingAppAudit.namePlaceholder')"
          />
        </el-form-item>
        <el-form-item
          label="AppKey"
          prop="app_key"
        >
          <el-input
            v-model="form.app_key"
            :placeholder="t('dingAppAudit.keyPlaceholder')"
          />
        </el-form-item>
        <el-form-item
          label="AppSecret"
          prop="app_secret"
        >
          <el-input
            v-model="form.app_secret"
            type="text"
            :placeholder="editing ? t('dingAppAudit.keepOriginal') : t('dingAppAudit.secretPlaceholder')"
          />
        </el-form-item>
        <el-form-item
          label="AgentId"
          prop="agent_id"
        >
          <el-input
            v-model="form.agent_id"
            :placeholder="t('dingAppAudit.agentIdPlaceholder')"
          />
        </el-form-item>

        <el-divider content-position="left">
          {{ t('dingAppAudit.callback') }}
        </el-divider>
        <el-form-item
          :label="t('dingAppAudit.token')"
          prop="token"
        >
          <el-input
            v-model="form.token"
            :placeholder="editing ? t('dingAppAudit.keepOriginal') : t('dingAppAudit.tokenPlaceholder')"
          />
          <div class="form-hint">
            {{ t('dingAppAudit.tokenHint') }}
          </div>
        </el-form-item>
        <el-form-item
          :label="t('dingAppAudit.aesKey')"
          prop="aes_key"
        >
          <el-input
            v-model="form.aes_key"
            :placeholder="editing ? t('dingAppAudit.keepOriginal') : t('dingAppAudit.aesPlaceholder')"
          />
        </el-form-item>
        <el-form-item
          v-if="editing"
          :label="t('dingAppAudit.callbackUrl')"
        >
          <el-input
            :model-value="callbackUrl(form.id)"
            readonly
          >
            <template #append>
              <el-button @click="copyText(callbackUrl(form.id))">
                {{ t('dingAppAudit.copy') }}
              </el-button>
            </template>
          </el-input>
          <div class="form-hint">
            {{ t('dingAppAudit.urlHint') }}
          </div>
        </el-form-item>
        <el-form-item :label="t('dingAppAudit.inbound')">
          <el-switch v-model="form.inbound_enabled" />
          <span class="form-hint-inline">{{ t('dingAppAudit.inboundHint') }}</span>
        </el-form-item>
        <el-form-item :label="t('dingAppAudit.agent')">
          <EntitySelect
            v-model="form.ai_agent_id"
            entity="agent"
            :placeholder="t('dingAppAudit.agentPlaceholder')"
            style="width: 100%"
          />
          <div class="form-hint">
            {{ t('dingAppAudit.agentHint') }}
          </div>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button
          :disabled="saving"
          @click="dialogVisible = false"
        >
          {{ t('common.cancel') }}
        </el-button>
        <el-button
          type="primary"
          :loading="saving"
          @click="submit"
        >
          {{ t('common.save') }}
        </el-button>
      </template>
    </el-dialog>

    <agent-binding-dialog
      v-model="bindVisible"
      channel-type="dingtalk"
      :account-id="String(bindRow?.id ?? '')"
      :account-label="bindRow?.account_name"
      :account-enabled="bindRow?.inbound_enabled !== false"
      @saved="onBindSaved"
    />
  </div>
</template>

<script setup>
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ElMessage, ElMessageBox } from 'element-plus'
import AgentBindingDialog from '@/components/AgentBindingDialog.vue'
import EntitySelect from '@/components/EntitySelect.vue'
import EntityLabel from '@/components/EntityLabel.vue'
import { copyToClipboard } from '@/utils/clipboard.js'
import { isUserReportedError } from '@/utils/errorReporting'
import {
  listDingtalkApp,
  getDingtalkApp,
  createDingtalkApp,
  updateDingtalkApp,
  deleteDingtalkApp,
  testDingtalkApp
} from '@/api/dingtalkApp'

const { t } = useI18n()
const loading = ref(false)
const listFailed = ref(false)
const accounts = ref([])
const deletingIds = ref(new Set())
const page = ref(1)
const pageSize = 10
const visibleAccounts = computed(() => {
  const start = (page.value - 1) * pageSize
  return accounts.value.slice(start, start + pageSize)
})
let listRequest = 0
let editRequest = 0

const dialogVisible = ref(false)
const saving = ref(false)
const accountForm = ref(null)
let originalDraft = accountDraft()
const form = ref({ ...originalDraft })
const editing = computed(() => form.value.id !== null)
const requiredText = message => ({
  required: true,
  trigger: 'blur',
  validator: (_rule, value, callback) => callback(value?.trim() ? undefined : new Error(message))
})
const accountRules = computed(() => ({
  account_name: requiredText(t('dingAppAudit.nameRequired')),
  app_key: requiredText(t('dingAppAudit.keyRequired')),
  app_secret: editing.value ? [] : requiredText(t('dingAppAudit.secretRequired'))
}))

const bindVisible = ref(false)
const bindRow = ref(null)

function callbackUrl(id) {
  if (!id) return ''
  return `${window.location.origin}/api/webhook/dingtalk/${id}`
}

async function loadAccounts() {
  const request = ++listRequest
  loading.value = true
  listFailed.value = false
  try {
    const result = await listDingtalkApp()
    if (request !== listRequest) return
    if (!Array.isArray(result)) throw new TypeError(t('dingAppAudit.listFailed'))
    accounts.value = result.map(({ id, account_name, app_key, agent_id, inbound_enabled, ai_agent_id }) => ({
      id, account_name, app_key, agent_id, inbound_enabled, ai_agent_id
    }))
    page.value = Math.min(page.value, Math.max(1, Math.ceil(accounts.value.length / pageSize)))
  } catch {
    if (request !== listRequest) return
    accounts.value = []
    listFailed.value = true
  } finally {
    if (request === listRequest) loading.value = false
  }
}

function changePage(nextPage) {
  editRequest++
  page.value = nextPage
}

function accountDraft(detail = {}) {
  return {
    id: detail.id ?? null,
    account_name: detail.account_name ?? '',
    app_key: detail.app_key ?? '',
    app_secret: detail.app_secret ?? '',
    agent_id: detail.agent_id ?? '',
    token: detail.token ?? '',
    aes_key: detail.aes_key ?? '',
    inbound_enabled: detail.inbound_enabled === true,
    ai_agent_id: detail.ai_agent_id ?? ''
  }
}

function resetDraft(detail) {
  originalDraft = accountDraft(detail)
  form.value = { ...originalDraft }
  accountForm.value?.clearValidate()
}

function openCreate() {
  if (saving.value) return
  editRequest++
  resetDraft()
  dialogVisible.value = true
}

async function openEdit({ id }) {
  if (saving.value) return
  const request = ++editRequest
  try {
    const detail = await getDingtalkApp(id)
    if (request !== editRequest) return
    if (!id || detail?.id !== id) throw new Error(t('dingAppAudit.detailFailed'))
    resetDraft(detail)
    dialogVisible.value = true
  } catch (error) {
    if (request === editRequest && !isUserReportedError(error)) ElMessage.error(t('dingAppAudit.detailFailed'))
  }
}

function accountPayload(draft) {
  const payload = {
    account_name: draft.account_name.trim(),
    app_key: draft.app_key.trim(),
    agent_id: draft.agent_id.trim(),
    inbound_enabled: draft.inbound_enabled,
    ai_agent_id: String(draft.ai_agent_id ?? '').trim()
  }
  for (const field of ['app_secret', 'token', 'aes_key']) {
    const value = draft[field].trim()
    if (value && draft[field] !== originalDraft[field]) payload[field] = value
  }
  return payload
}

async function submit() {
  if (saving.value || !dialogVisible.value || !accountForm.value) return
  saving.value = true
  try {
    if (!await accountForm.value.validate().catch(() => false)) return
    const payload = accountPayload(form.value)
    if (editing.value) {
      await updateDingtalkApp(form.value.id, payload)
    } else {
      await createDingtalkApp(payload)
      page.value = 1
    }
    ElMessage.success(t('dingAppAudit.saveSuccess'))
    dialogVisible.value = false
    loadAccounts()
  } catch (error) {
    if (!isUserReportedError(error)) ElMessage.error(t('dingAppAudit.saveFailed'))
  } finally {
    saving.value = false
  }
}

async function handleDelete(row) {
  if (deletingIds.value.has(row.id)) return
  editRequest++
  deletingIds.value.add(row.id)
  try {
    await ElMessageBox.confirm(t('dingAppAudit.deleteConfirm', { name: row.account_name }), t('common.hint'), { type: 'warning' })
    await deleteDingtalkApp(row.id)
    ElMessage.success(t('common.deleteSuccess'))
    await loadAccounts()
  } catch (error) {
    if (!isUserReportedError(error)) ElMessage.error(t('dingAppAudit.deleteFailed'))
  } finally {
    deletingIds.value.delete(row.id)
  }
}

async function openTest(row) {
  try {
    const result = await testDingtalkApp(row.id)
    if (result?.ok === true) ElMessage.success(t('dingAppAudit.testSuccess'))
    else ElMessage.error(t('dingAppAudit.testFailed'))
  } catch (error) {
    if (!isUserReportedError(error)) ElMessage.error(t('dingAppAudit.testFailed'))
  }
}

function openBind(row) {
  editRequest++
  bindRow.value = row
  bindVisible.value = true
}

function onBindSaved() {
  ElMessage.success(t('dingAppAudit.bindSuccess'))
  loadAccounts()
}

async function copyText(text) {
  if (!text) return
  const copied = await copyToClipboard(text)
  if (copied) {
    ElMessage.success(t('dingAppAudit.copySuccess'))
  } else {
    ElMessage.error(t('dingAppAudit.copyFailed'))
  }
}

function copyCallbackUrl(row) {
  copyText(callbackUrl(row.id))
}

onMounted(loadAccounts)
onBeforeUnmount(() => {
  listRequest++
  editRequest++
})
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
