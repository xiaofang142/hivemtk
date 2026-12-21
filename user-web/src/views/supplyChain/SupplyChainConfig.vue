<template>
  <div class="supply-chain-config-page">
    <div class="page-head supply-chain-status">
      <div>
        <h2 class="page-title">
          {{ t('supplyChain.title') }}
        </h2>
        <p class="page-sub">
          {{ t('supplyChain.subtitle') }}
        </p>
      </div>
      <div class="status-tags">
        <el-tag
          data-testid="supply-chain-default-state"
          :type="explicitlyEnabled ? 'warning' : 'info'"
        >
          {{ explicitlyEnabled ? t('supplyChain.status.explicitlyEnabled') : t('supplyChain.status.defaultOff') }}
        </el-tag>
        <el-tag
          data-testid="supply-chain-active-binding-count"
          type="info"
        >
          {{ t('supplyChain.status.activeBindingCount', { count: effectiveBindingCount }) }}
        </el-tag>
      </div>
    </div>

    <el-alert
      data-testid="supply-chain-default-off-notice"
      :title="t('supplyChain.defaultOffNotice')"
      type="info"
      :closable="false"
      show-icon
      class="section-gap"
    />
    <el-alert
      v-if="loadError"
      data-testid="supply-chain-load-error"
      :title="loadError"
      type="error"
      :closable="false"
      show-icon
      class="section-gap"
    />

    <el-card
      class="section-gap supply-chain-agents"
      shadow="never"
    >
      <template #header>
        <div class="card-head">
          <div>
            <span class="card-title">{{ t('supplyChain.agents.title') }}</span>
            <span class="card-hint">{{ t('supplyChain.agents.hint') }}</span>
          </div>
          <el-button
            type="primary"
            data-testid="agent-create-open"
            @click="openAgentCreate"
          >
            {{ t('supplyChain.agents.create') }}
          </el-button>
        </div>
      </template>
      <el-table
        v-loading="agentsLoading"
        :data="agents"
        border
        stripe
        :empty-text="t('supplyChain.agents.empty')"
        data-testid="agents-table"
      >
        <el-table-column
          prop="id"
          :label="t('supplyChain.common.id')"
          width="80"
        />
        <el-table-column
          prop="name"
          :label="t('supplyChain.agents.name')"
          min-width="160"
          show-overflow-tooltip
        />
        <el-table-column
          :label="t('supplyChain.agents.status')"
          width="120"
        >
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="agentStatusTagType(row.status)"
            >
              {{ statusLabel(row.status) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          prop="version"
          :label="t('supplyChain.common.version')"
          width="90"
        />
        <el-table-column
          :label="t('supplyChain.common.actions')"
          width="210"
          fixed="right"
        >
          <template #default="{ row }">
            <el-button
              link
              type="primary"
              data-testid="agent-toggle"
              @click="openAgentToggle(row)"
            >
              {{ row.status === 'active' ? t('supplyChain.agents.disable') : t('supplyChain.agents.enable') }}
            </el-button>
            <el-button
              link
              type="danger"
              data-testid="agent-delete"
              @click="openAgentDelete(row)"
            >
              {{ t('supplyChain.agents.delete') }}
            </el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-card
      class="section-gap supply-chain-bindings"
      shadow="never"
    >
      <template #header>
        <div class="card-head">
          <div>
            <span class="card-title">{{ t('supplyChain.bindings.title') }}</span>
            <span class="card-hint">{{ t('supplyChain.bindings.hint') }}</span>
          </div>
          <el-button
            type="primary"
            data-testid="binding-create-open"
            @click="openBindingCreate"
          >
            {{ t('supplyChain.bindings.create') }}
          </el-button>
        </div>
      </template>
      <el-table
        v-loading="bindingsLoading"
        :data="bindings"
        border
        stripe
        :empty-text="t('supplyChain.bindings.empty')"
        data-testid="bindings-table"
      >
        <el-table-column
          :label="t('supplyChain.bindings.account')"
          min-width="190"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            {{ accountLabel(row.channel_account_id) }}
          </template>
        </el-table-column>
        <el-table-column
          :label="t('supplyChain.bindings.owner')"
          min-width="180"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            {{ accountOwnerLabel(row.channel_account_id) }}
          </template>
        </el-table-column>
        <el-table-column
          :label="t('supplyChain.bindings.agent')"
          min-width="160"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            {{ agentLabel(row.agent_id) }}
          </template>
        </el-table-column>
        <el-table-column
          :label="t('supplyChain.bindings.enabled')"
          width="120"
        >
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="row.enabled ? 'success' : 'info'"
            >
              {{ row.enabled ? t('supplyChain.status.enabled') : t('supplyChain.status.notEnabled') }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          :label="t('supplyChain.common.actions')"
          width="180"
          fixed="right"
        >
          <template #default="{ row }">
            <el-button
              link
              type="primary"
              data-testid="binding-preview"
              @click="openBindingPreview(row)"
            >
              {{ t('supplyChain.bindings.preview') }}
            </el-button>
            <el-button
              link
              type="primary"
              data-testid="binding-edit"
              @click="openBindingEdit(row)"
            >
              {{ t('supplyChain.bindings.edit') }}
            </el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-dialog
      v-model="agentDialog.visible"
      :title="t('supplyChain.agents.createTitle')"
      width="min(560px, 94vw)"
    >
      <div data-testid="agent-create-dialog">
        <el-form
          label-width="110px"
          @submit.prevent
        >
          <el-form-item
            :label="t('supplyChain.agents.name')"
            required
          >
            <el-input
              v-model="agentDialog.name"
              data-testid="agent-name"
              :placeholder="t('supplyChain.agents.namePlaceholder')"
            />
          </el-form-item>
          <el-form-item
            :label="t('supplyChain.common.reason')"
            required
          >
            <el-input
              v-model="agentDialog.reason"
              data-testid="agent-reason"
              :placeholder="t('supplyChain.common.reasonPlaceholder')"
            />
          </el-form-item>
        </el-form>
        <p class="card-hint">
          {{ t('supplyChain.agents.createDefaultHint') }}
        </p>
      </div>
      <template #footer>
        <el-button @click="agentDialog.visible = false">
          {{ t('supplyChain.common.cancel') }}
        </el-button>
        <el-button
          type="primary"
          :loading="agentDialog.saving"
          data-testid="agent-create-submit"
          @click="submitAgentCreate"
        >
          {{ t('supplyChain.agents.createSubmit') }}
        </el-button>
      </template>
    </el-dialog>

    <el-dialog
      v-model="agentToggleDialog.visible"
      :title="agentToggleDialog.targetStatus === 'active' ? t('supplyChain.agents.toggleTitleEnable') : t('supplyChain.agents.toggleTitleDisable')"
      width="min(560px, 94vw)"
    >
      <div data-testid="agent-toggle-dialog">
        <p class="card-hint">
          {{ agentToggleDialog.targetStatus === 'active' ? t('supplyChain.agents.toggleHintEnable') : t('supplyChain.agents.toggleHintDisable') }}
        </p>
        <el-form
          label-width="110px"
          @submit.prevent
        >
          <el-form-item
            :label="t('supplyChain.common.reason')"
            required
          >
            <el-input
              v-model="agentToggleDialog.reason"
              data-testid="agent-toggle-reason"
              :placeholder="t('supplyChain.common.reasonPlaceholder')"
            />
          </el-form-item>
        </el-form>
      </div>
      <template #footer>
        <el-button @click="agentToggleDialog.visible = false">
          {{ t('supplyChain.common.cancel') }}
        </el-button>
        <el-button
          type="primary"
          :loading="agentToggleDialog.saving"
          data-testid="agent-toggle-submit"
          @click="submitAgentToggle"
        >
          {{ t('supplyChain.agents.toggleSubmit') }}
        </el-button>
      </template>
    </el-dialog>

    <el-dialog
      v-model="bindingDialog.visible"
      :title="bindingDialog.mode === 'create' ? t('supplyChain.bindings.createTitle') : t('supplyChain.bindings.editTitle')"
      width="min(600px, 94vw)"
    >
      <div data-testid="binding-dialog">
        <el-form
          label-width="150px"
          @submit.prevent
        >
          <el-form-item
            :label="t('supplyChain.bindings.account')"
            required
          >
            <el-select
              v-if="bindingDialog.mode === 'create'"
              v-model="bindingDialog.channel_account_id"
              data-testid="binding-account"
              filterable
              :placeholder="t('supplyChain.bindings.accountPlaceholder')"
              style="width: 100%"
            >
              <el-option
                v-for="account in unboundAccounts"
                :key="account.id"
                :label="accountOptionLabel(account)"
                :value="String(account.id)"
              />
            </el-select>
            <span
              v-else
              data-testid="binding-account-label"
            >{{ accountLabel(bindingDialog.channel_account_id) }}</span>
          </el-form-item>
          <el-form-item :label="t('supplyChain.bindings.owner')">
            <span>{{ accountOwnerLabel(bindingDialog.channel_account_id) }}</span>
            <span class="card-hint field-hint">{{ t('supplyChain.bindings.ownerHint') }}</span>
          </el-form-item>
          <el-form-item
            :label="t('supplyChain.bindings.agent')"
            required
          >
            <el-select
              v-model="bindingDialog.agent_id"
              data-testid="binding-agent"
              filterable
              :placeholder="t('supplyChain.bindings.agentPlaceholder')"
              style="width: 100%"
            >
              <el-option
                v-for="agent in agents"
                :key="agent.id"
                :label="agent.name"
                :value="Number(agent.id)"
              />
            </el-select>
          </el-form-item>
          <el-form-item :label="t('supplyChain.bindings.enabled')">
            <el-switch
              v-model="bindingDialog.enabled"
              data-testid="binding-enabled"
            />
          </el-form-item>
          <el-form-item
            :label="t('supplyChain.common.reason')"
            required
          >
            <el-input
              v-model="bindingDialog.reason"
              data-testid="binding-reason"
              :placeholder="t('supplyChain.common.reasonPlaceholder')"
            />
          </el-form-item>
        </el-form>
      </div>
      <template #footer>
        <el-button @click="bindingDialog.visible = false">
          {{ t('supplyChain.common.cancel') }}
        </el-button>
        <el-button
          type="primary"
          :loading="bindingDialog.saving"
          data-testid="binding-submit"
          @click="submitBinding"
        >
          {{ t('supplyChain.bindings.submit') }}
        </el-button>
      </template>
    </el-dialog>

    <el-dialog
      v-model="previewDialog.visible"
      :title="t('supplyChain.bindings.previewTitle')"
      width="min(600px, 94vw)"
    >
      <div
        v-loading="previewDialog.loading"
        data-testid="binding-preview-dialog"
      >
        <template v-if="previewDialog.result">
          <p>
            <span class="detail-label">{{ t('supplyChain.bindings.previewEffective') }}：</span>
            <el-tag
              data-testid="preview-effective"
              :type="previewDialog.result.effective_enabled ? 'success' : 'info'"
            >
              {{ previewDialog.result.effective_enabled ? t('supplyChain.status.active') : t('supplyChain.status.defaultOff') }}
            </el-tag>
          </p>
          <p>
            <span class="detail-label">{{ t('supplyChain.bindings.account') }}：</span>
            {{ accountLabel(previewDialog.result.channel_account_id || previewDialog.channel_account_id) }}
          </p>
          <p>
            <span class="detail-label">{{ t('supplyChain.bindings.owner') }}：</span>
            {{ accountOwnerLabel(previewDialog.result.channel_account_id || previewDialog.channel_account_id) }}
          </p>
          <p>
            <span class="detail-label">{{ t('supplyChain.bindings.previewAgentStatus') }}：</span>
            {{ statusLabel(previewDialog.result.agent_status) }}
          </p>
          <p>
            <span class="detail-label">{{ t('supplyChain.bindings.previewMissing') }}：</span>
            <span
              data-testid="preview-missing"
              class="missing-list"
            >
              <template v-if="previewMissing.length">
                <el-tag
                  v-for="missing in previewMissing"
                  :key="missing"
                  type="warning"
                  class="missing-tag"
                >
                  {{ missingLabel(missing) }}
                </el-tag>
              </template>
              <span v-else>{{ t('supplyChain.bindings.previewNoMissing') }}</span>
            </span>
          </p>
        </template>
        <p v-else-if="previewDialog.error">
          {{ previewDialog.error }}
        </p>
      </div>
    </el-dialog>

    <el-dialog
      v-model="agentDeleteDialog.visible"
      :title="t('supplyChain.agents.deleteTitle')"
      width="min(540px, 94vw)"
    >
      <div data-testid="agent-delete-dialog">
        <p>{{ agentDeleteDialog.name }}</p>
        <p class="card-hint">
          {{ t('supplyChain.agents.deleteHint') }}
        </p>
        <el-input
          v-model="agentDeleteDialog.reason"
          data-testid="agent-delete-reason"
          :placeholder="t('supplyChain.common.reasonPlaceholder')"
        />
      </div>
      <template #footer>
        <el-button @click="agentDeleteDialog.visible = false">
          {{ t('supplyChain.common.cancel') }}
        </el-button>
        <el-button
          type="danger"
          :loading="agentDeleteDialog.saving"
          data-testid="agent-delete-submit"
          @click="submitAgentDelete"
        >
          {{ t('supplyChain.agents.deleteSubmit') }}
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { useI18n } from 'vue-i18n'
import { channelAccountApi } from '@/api/channelAccount'
import { listSystemUsers } from '@/api/systemUser'
import * as supplyChainApi from '@/api/supplyChain'

const { t } = useI18n({ useScope: 'global' })

const loadError = ref('')
const agents = ref([])
const bindings = ref([])
const accounts = ref([])
const employees = ref([])
const agentsLoading = ref(false)
const bindingsLoading = ref(false)

const agentDialog = reactive({ visible: false, saving: false, name: '', reason: '' })
const agentToggleDialog = reactive({ visible: false, saving: false, agent: null, targetStatus: 'active', reason: '' })
const agentDeleteDialog = reactive({ visible: false, saving: false, id: null, name: '', version: 0, reason: '' })
const bindingDialog = reactive({
  visible: false,
  saving: false,
  mode: 'create',
  channel_account_id: '',
  agent_id: null,
  enabled: true,
  reason: ''
})
const previewDialog = reactive({ visible: false, loading: false, result: null, error: '', channel_account_id: '' })

const accountById = computed(() => new Map(accounts.value.map(account => [String(account.id), account])))
const employeeById = computed(() => new Map(employees.value.map(employee => [String(employee.id), employee])))
const agentById = computed(() => new Map(agents.value.map(agent => [String(agent.id), agent])))
const boundAccountIDs = computed(() => new Set(bindings.value.map(binding => String(binding.channel_account_id))))
const unboundAccounts = computed(() => accounts.value.filter(account => !boundAccountIDs.value.has(String(account.id))))
const effectiveBindingCount = computed(() => bindings.value.filter(binding => {
  const agent = agentById.value.get(String(binding.agent_id))
  return !!binding.enabled && agent?.status === 'active'
}).length)
const explicitlyEnabled = computed(() => effectiveBindingCount.value > 0)
const previewMissing = computed(() => Array.isArray(previewDialog.result?.missing) ? previewDialog.result.missing : [])

function normalizeList(payload) {
  if (Array.isArray(payload)) return payload
  if (Array.isArray(payload?.list)) return payload.list
  return []
}

function resolveErrorText(error, fallbackKey) {
  const status = error?.status || error?.response?.status
  const message = typeof error?.message === 'string' ? error.message.trim() : ''
  if (status === 403 || status === 401) {
    return message || t('supplyChain.errors.permissionDenied')
  }
  return message || t(fallbackKey)
}

function accountLabel(id) {
  if (id === null || id === undefined || id === '') return t('supplyChain.common.unset')
  const account = accountById.value.get(String(id))
  return account?.name ? `${account.name} (#${id})` : `#${id}`
}

function parseIDs(value) {
  if (Array.isArray(value)) return value.map(item => String(item))
  if (typeof value === 'string' && value.trim()) {
    try {
      const parsed = JSON.parse(value)
      if (Array.isArray(parsed)) return parsed.map(item => String(item))
    } catch {
      return value.split(',').map(item => item.trim()).filter(Boolean)
    }
  }
  return []
}

function accountOwnerLabel(id) {
  if (id === null || id === undefined || id === '') return t('supplyChain.bindings.ownerUnset')
  const account = accountById.value.get(String(id))
  if (!account) return `#${id}`
  const owners = parseIDs(account.owner_user_ids)
  if (!owners.length) return t('supplyChain.bindings.ownerUnset')
  const names = owners.map(ownerID => {
    const employee = employeeById.value.get(ownerID)
    if (employee) return employee.real_name || employee.username || `#${ownerID}`
    return `#${ownerID}`
  })
  if (Array.isArray(account.owner_names) && account.owner_names.length === owners.length) {
    return account.owner_names.join('、')
  }
  return names.join('、')
}

function agentLabel(id) {
  const agent = agentById.value.get(String(id))
  return agent?.name || (id ? `#${id}` : t('supplyChain.common.unset'))
}

function accountOptionLabel(account) {
  return `${account.name || `#${account.id}`} (#${account.id})`
}

function statusLabel(status) {
  if (!status) return t('supplyChain.common.unset')
  const key = `supplyChain.status.${status}`
  const label = t(key)
  return label === key ? status : label
}

function agentStatusTagType(status) {
  if (status === 'active') return 'success'
  if (status === 'revoked') return 'danger'
  return 'info'
}

function missingLabel(code) {
  const known = ['agent', 'agent_active', 'binding_enabled']
  if (known.includes(code)) return t(`supplyChain.bindings.missing.${code}`)
  if (code === 'account_notification_group') return t('supplyChain.bindings.ownerUnset')
  return t('supplyChain.bindings.missing.unknown', { code })
}

async function loadAgents() {
  agentsLoading.value = true
  try {
    agents.value = normalizeList(await supplyChainApi.listSupplyChainAgents())
  } finally {
    agentsLoading.value = false
  }
}

async function loadBindings() {
  bindingsLoading.value = true
  try {
    bindings.value = normalizeList(await supplyChainApi.listSupplyChainBindings())
  } finally {
    bindingsLoading.value = false
  }
}

async function loadOptions() {
  const [accountResult, employeeResult] = await Promise.all([
    channelAccountApi.listAccounts(),
    listSystemUsers({ page: 1, size: 200 })
  ])
  accounts.value = normalizeList(accountResult)
  employees.value = normalizeList(employeeResult)
}

async function loadAll() {
  loadError.value = ''
  const results = await Promise.allSettled([loadAgents(), loadBindings(), loadOptions()])
  const failure = results.find(result => result.status === 'rejected')
  if (failure) loadError.value = resolveErrorText(failure.reason, 'supplyChain.errors.loadFailed')
}

function openAgentCreate() {
  agentDialog.name = ''
  agentDialog.reason = ''
  agentDialog.visible = true
}

async function submitAgentCreate() {
  const name = agentDialog.name.trim()
  const reason = agentDialog.reason.trim()
  if (!name) {
    ElMessage.warning(t('supplyChain.agents.validationName'))
    return
  }
  if (!reason) {
    ElMessage.warning(t('supplyChain.agents.validationReason'))
    return
  }
  agentDialog.saving = true
  try {
    await supplyChainApi.createSupplyChainAgent({ name, reason })
    ElMessage.success(t('supplyChain.agents.createSuccess'))
    agentDialog.visible = false
    await loadAgents().catch(() => {})
  } catch (error) {
    ElMessage.error(resolveErrorText(error, 'supplyChain.errors.operationFailed'))
  } finally {
    agentDialog.saving = false
  }
}

function openAgentToggle(row) {
  agentToggleDialog.agent = row
  agentToggleDialog.targetStatus = row.status === 'active' ? 'disabled' : 'active'
  agentToggleDialog.reason = ''
  agentToggleDialog.visible = true
}

async function submitAgentToggle() {
  const row = agentToggleDialog.agent
  if (!row) return
  const reason = agentToggleDialog.reason.trim()
  if (!reason) {
    ElMessage.warning(t('supplyChain.agents.validationReason'))
    return
  }
  agentToggleDialog.saving = true
  try {
    await supplyChainApi.updateSupplyChainAgent({
      agent_id: row.id,
      name: row.name,
      status: agentToggleDialog.targetStatus,
      expected_version: Number(row.version),
      reason
    })
    ElMessage.success(t('supplyChain.agents.toggleSuccess'))
    agentToggleDialog.visible = false
    await loadAgents().catch(() => {})
  } catch (error) {
    ElMessage.error(resolveErrorText(error, 'supplyChain.errors.operationFailed'))
  } finally {
    agentToggleDialog.saving = false
  }
}

function openAgentDelete(row) {
  Object.assign(agentDeleteDialog, {
    visible: true,
    saving: false,
    id: row.id,
    name: row.name || `#${row.id}`,
    version: Number(row.version || 0),
    reason: ''
  })
}

async function submitAgentDelete() {
  const reason = agentDeleteDialog.reason.trim()
  if (!reason) {
    ElMessage.warning(t('supplyChain.agents.validationReason'))
    return
  }
  agentDeleteDialog.saving = true
  try {
    await supplyChainApi.deleteSupplyChainAgent({
      agent_id: agentDeleteDialog.id,
      expected_version: agentDeleteDialog.version,
      reason
    })
    ElMessage.success(t('supplyChain.agents.deleteSuccess'))
    agentDeleteDialog.visible = false
    await loadAgents().catch(() => {})
  } catch (error) {
    ElMessage.error(resolveErrorText(error, 'supplyChain.errors.operationFailed'))
  } finally {
    agentDeleteDialog.saving = false
  }
}

function openBindingCreate() {
  Object.assign(bindingDialog, {
    visible: true,
    saving: false,
    mode: 'create',
    channel_account_id: '',
    agent_id: agents.value.find(agent => agent.status === 'active')?.id ?? null,
    enabled: true,
    reason: ''
  })
}

function openBindingEdit(row) {
  Object.assign(bindingDialog, {
    visible: true,
    saving: false,
    mode: 'edit',
    channel_account_id: String(row.channel_account_id),
    agent_id: Number(row.agent_id),
    enabled: !!row.enabled,
    reason: ''
  })
}

async function submitBinding() {
  if (!bindingDialog.channel_account_id) {
    ElMessage.warning(t('supplyChain.bindings.validationAccount'))
    return
  }
  if (bindingDialog.agent_id === null || bindingDialog.agent_id === '') {
    ElMessage.warning(t('supplyChain.bindings.validationAgent'))
    return
  }
  const reason = bindingDialog.reason.trim()
  if (!reason) {
    ElMessage.warning(t('supplyChain.bindings.validationReason'))
    return
  }
  bindingDialog.saving = true
  try {
    if (typeof supplyChainApi.saveSupplyChainAccountBinding !== 'function') {
      throw new Error(t('supplyChain.errors.operationFailed'))
    }
    await supplyChainApi.saveSupplyChainAccountBinding({
      channel_account_id: bindingDialog.channel_account_id,
      agent_id: Number(bindingDialog.agent_id),
      enabled: !!bindingDialog.enabled,
      reason
    })
    ElMessage.success(t('supplyChain.bindings.saveSuccess'))
    bindingDialog.visible = false
    await loadBindings().catch(() => {})
  } catch (error) {
    ElMessage.error(resolveErrorText(error, 'supplyChain.errors.operationFailed'))
  } finally {
    bindingDialog.saving = false
  }
}

async function openBindingPreview(row) {
  Object.assign(previewDialog, {
    visible: true,
    loading: true,
    result: null,
    error: '',
    channel_account_id: String(row.channel_account_id)
  })
  try {
    previewDialog.result = await supplyChainApi.previewSupplyChainBinding(row.channel_account_id)
  } catch (error) {
    previewDialog.error = resolveErrorText(error, 'supplyChain.bindings.previewFailed')
  } finally {
    previewDialog.loading = false
  }
}

onMounted(() => {
  loadAll()
})
</script>

<style scoped>
.supply-chain-config-page { padding: 16px; }
.page-head { display: flex; justify-content: space-between; gap: 16px; align-items: flex-start; margin-bottom: 16px; }
.page-sub { margin: 4px 0 0; color: #909399; }
.section-gap { margin-bottom: 16px; }
.card-head { display: flex; justify-content: space-between; align-items: center; gap: 12px; }
.card-title { font-weight: 600; }
.card-hint { color: #909399; font-size: 12px; margin-left: 8px; }
.field-hint { display: block; margin-left: 0; margin-top: 4px; }
.missing-list { display: inline-flex; flex-wrap: wrap; gap: 6px; }
.missing-tag { margin-right: 4px; }
</style>
