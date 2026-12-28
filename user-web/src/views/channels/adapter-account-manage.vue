<template>
  <div
    class="adapter-account-manage"
    data-testid="adapter-account-manage"
  >
    <el-card shadow="never">
      <template #header>
        <div class="card-header">
          <div class="adapter-heading">
            <h2>{{ t('adapterAccounts.title') }}</h2>
            <p>{{ t('adapterAccounts.description') }}</p>
          </div>
          <div class="adapter-header-actions">
            <el-link
              type="primary"
              href="#/channels/accounts"
              data-testid="adapter-open-accounts"
              @click.prevent="openAccountsForGroup"
            >
              {{ t('adapterAccounts.openAccounts') }}
            </el-link>
            <el-button
              type="primary"
              size="small"
              data-testid="adapter-create"
              @click="openCreate"
            >
              {{ t('adapterAccounts.create') }}
            </el-button>
          </div>
        </div>
      </template>

      <el-alert
        type="info"
        :closable="false"
        show-icon
        class="adapter-layer-hint"
        :title="t('adapterAccounts.layerTitle')"
        :description="t('adapterAccounts.layerDescription')"
      />

      <el-form
        :inline="true"
        :model="filter"
        size="small"
        class="adapter-filter"
      >
        <el-form-item :label="t('adapterAccounts.group')">
          <el-select
            v-model="filter.group_code"
            clearable
            :placeholder="t('adapterAccounts.allGroups')"
            data-testid="adapter-filter-group"
            style="width: 190px"
            @change="loadList"
          >
            <el-option
              v-for="group in ADAPTER_GROUPS"
              :key="group.value"
              :label="groupLabel(group.value)"
              :value="group.value"
            />
          </el-select>
        </el-form-item>
        <el-form-item :label="t('adapterAccounts.keyword')">
          <el-input
            v-model="filter.keyword"
            clearable
            :placeholder="t('adapterAccounts.keywordPlaceholder')"
            data-testid="adapter-filter-keyword"
            style="width: 210px"
            @clear="loadList"
            @keyup.enter="loadList"
          />
        </el-form-item>
        <el-form-item>
          <el-button
            type="primary"
            data-testid="adapter-search"
            @click="loadList"
          >
            {{ t('adapterAccounts.search') }}
          </el-button>
          <el-button
            data-testid="adapter-reset"
            @click="resetFilter"
          >
            {{ t('adapterAccounts.reset') }}
          </el-button>
        </el-form-item>
      </el-form>

      <el-alert
        v-if="listFailed"
        type="error"
        :closable="false"
        show-icon
        :title="t('adapterAccounts.loadFailed')"
        class="adapter-list-error"
      />
      <el-button
        v-if="listFailed"
        data-testid="adapter-list-retry"
        @click="loadList(1)"
      >
        {{ t('channelJourney.listRetry') }}
      </el-button>

      <div
        v-if="createdAccountLink"
        class="adapter-created-link"
      >
        <el-alert
          type="success"
          :closable="false"
          :title="t('channelJourney.createdAccountReady')"
        />
        <el-button
          type="primary"
          size="small"
          data-testid="adapter-created-continue"
          @click="continueToCreatedAccount"
        >
          {{ t('channelJourney.continueCreatedAccount') }}
        </el-button>
      </div>
      <el-alert
        v-else-if="creationAssociationUnknown"
        type="warning"
        :closable="false"
        :title="t('channelJourney.createdAccountUnknown')"
        data-testid="adapter-created-association-unknown"
      />

      <el-table
        v-loading="loading"
        :data="rows"
        stripe
        size="small"
        border
        :empty-text="listFailed ? '' : t('adapterAccounts.empty')"
        data-testid="adapter-table"
      >
        <el-table-column
          :label="t('adapterAccounts.group')"
          width="140"
        >
          <template #default="{ row }">
            <el-tag
              size="small"
              type="info"
            >
              {{ groupLabel(row.group_code) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          :label="t('adapterAccounts.accountName')"
          min-width="180"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            <div class="adapter-account-name">
              {{ row.account_name || fallbackAccountName(row) }}
            </div>
            <div class="adapter-identity-summary">
              {{ identitySummary(row) || '-' }}
            </div>
          </template>
        </el-table-column>
        <el-table-column
          :label="t('adapterAccounts.status')"
          width="90"
          align="center"
        >
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="row.status === 1 ? 'success' : 'info'"
            >
              {{ row.status === 1 ? t('adapterAccounts.enabled') : t('adapterAccounts.disabled') }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          :label="t('adapterAccounts.switches')"
          width="190"
        >
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="row.webhook_enabled ? 'success' : 'info'"
              class="adapter-switch-tag"
            >
              Webhook {{ row.webhook_enabled ? t('adapterAccounts.on') : t('adapterAccounts.off') }}
            </el-tag>
            <el-tag
              size="small"
              :type="row.ai_agent_enabled ? 'success' : 'info'"
              class="adapter-switch-tag"
            >
              AI {{ row.ai_agent_enabled ? t('adapterAccounts.on') : t('adapterAccounts.off') }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          :label="t('adapterAccounts.channelAccount')"
          width="120"
        >
          <template #default="{ row }">
            <span>{{ linkedBusinessAccountLabel(row) }}</span>
            <el-button
              v-if="businessAccountId(row)"
              link
              type="primary"
              size="small"
              :data-testid="`adapter-continue-${row.group_code}-${row.id}`"
              @click="continueToBusinessAccount(row)"
            >
              {{ t('channelJourney.continueToAccount') }}
            </el-button>
            <span
              v-else
              class="adapter-link-unknown"
            >
              {{ t('channelJourney.adapterLinkUnknown') }}
            </span>
            <el-button
              v-if="!businessAccountId(row)"
              link
              type="primary"
              size="small"
              :data-testid="`adapter-check-${row.group_code}-${row.id}`"
              @click="loadList(1)"
            >
              {{ t('channelJourney.retry') }}
            </el-button>
          </template>
        </el-table-column>
        <el-table-column
          :label="t('adapterAccounts.identifyCode')"
          min-width="190"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            <span data-testid="adapter-identify-code">{{ row.identify_code || '-' }}</span>
            <el-button
              v-if="callbackText(row)"
              link
              type="primary"
              size="small"
              :data-testid="`adapter-copy-${row.group_code}-${row.id}`"
              @click="copyCallback(row)"
            >
              {{ t('adapterAccounts.copyCallback') }}
            </el-button>
          </template>
        </el-table-column>
        <el-table-column
          :label="t('adapterAccounts.actions')"
          min-width="380"
        >
          <template #default="{ row }">
            <el-button
              link
              type="primary"
              size="small"
              :data-testid="`adapter-edit-${row.group_code}-${row.id}`"
              @click="openEdit(row)"
            >
              {{ t('adapterAccounts.edit') }}
            </el-button>
            <el-button
              link
              type="warning"
              size="small"
              :data-testid="`adapter-toggle-${row.group_code}-${row.id}`"
              @click="toggleStatus(row)"
            >
              {{ row.status === 1 ? t('adapterAccounts.disable') : t('adapterAccounts.enable') }}
            </el-button>
            <el-button
              v-if="supportsTestSend(row.group_code)"
              link
              type="primary"
              size="small"
              :data-testid="`adapter-test-send-${row.group_code}-${row.id}`"
              @click="openTestSend(row)"
            >
              {{ t('adapterAccounts.testSend') }}
            </el-button>
            <el-button
              v-if="supportsRefresh(row.group_code)"
              link
              type="primary"
              size="small"
              :data-testid="`adapter-refresh-${row.group_code}-${row.id}`"
              @click="refreshToken(row)"
            >
              {{ t('adapterAccounts.refreshToken') }}
            </el-button>
            <el-button
              v-if="row.group_code === 'telegram'"
              link
              type="primary"
              size="small"
              :data-testid="`adapter-register-webhook-${row.group_code}-${row.id}`"
              @click="registerWebhook(row)"
            >
              {{ t('adapterAccounts.registerWebhook') }}
            </el-button>
            <el-button
              link
              type="danger"
              size="small"
              :data-testid="`adapter-delete-${row.group_code}-${row.id}`"
              @click="removeRow(row)"
            >
              {{ t('adapterAccounts.delete') }}
            </el-button>
          </template>
        </el-table-column>
      </el-table>
      <el-pagination
        v-if="total > pageSize"
        v-model:current-page="currentPage"
        :page-size="pageSize"
        :total="total"
        layout="prev, pager, next, total"
        class="adapter-pagination"
        @current-change="loadList"
      />
    </el-card>

    <el-dialog
      v-model="dialogVisible"
      :title="editingId ? t('adapterAccounts.editTitle') : t('adapterAccounts.createTitle')"
      width="620px"
      data-testid="adapter-dialog"
      destroy-on-close
    >
      <el-alert
        v-if="currentGroupHint"
        type="info"
        :closable="false"
        :title="currentGroupHint"
        class="adapter-form-hint"
      />
      <el-form
        label-width="150px"
        :model="form"
        class="adapter-form"
      >
        <el-form-item
          :label="t('adapterAccounts.group')"
          required
        >
          <el-select
            v-model="form.group_code"
            :disabled="!!editingId"
            data-testid="adapter-group-select"
            style="width: 100%"
            @change="onGroupChange"
          >
            <el-option
              v-for="group in ADAPTER_GROUPS"
              :key="group.value"
              :label="groupLabel(group.value)"
              :value="group.value"
            />
          </el-select>
        </el-form-item>
        <el-form-item
          v-for="field in currentFields"
          :key="field.key"
          :label="fieldLabel(field)"
          :required="isFieldRequired(field)"
        >
          <el-switch
            v-if="field.type === 'switch'"
            v-model="form[field.key]"
            :data-testid="`adapter-field-${field.key}`"
          />
          <el-select
            v-else-if="field.type === 'status'"
            v-model="form[field.key]"
            :data-testid="`adapter-field-${field.key}`"
            style="width: 100%"
          >
            <el-option
              :label="t('adapterAccounts.enabled')"
              :value="1"
            />
            <el-option
              :label="t('adapterAccounts.disabled')"
              :value="0"
            />
          </el-select>
          <el-input
            v-else
            v-model="form[field.key]"
            :type="field.type === 'number' ? 'number' : (field.type === 'secret' ? 'password' : 'text')"
            :show-password="field.type === 'secret'"
            :placeholder="fieldPlaceholder(field)"
            :disabled="field.immutableOnEdit && !!editingId"
            :data-testid="`adapter-field-${field.key}`"
          />
          <div
            v-if="field.type === 'secret' && editingId && maskedHint(field)"
            class="adapter-masked-hint"
            :data-testid="`adapter-masked-${field.key}`"
          >
            {{ maskedHintText(maskedHint(field)) }}
          </div>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button
          data-testid="adapter-cancel"
          @click="dialogVisible = false"
        >
          {{ t('adapterAccounts.cancel') }}
        </el-button>
        <el-button
          type="primary"
          :loading="saving"
          data-testid="adapter-save"
          @click="submitForm"
        >
          {{ t('adapterAccounts.save') }}
        </el-button>
      </template>
    </el-dialog>

    <el-dialog
      v-model="testDialogVisible"
      :title="t('adapterAccounts.testSendTitle')"
      width="480px"
      data-testid="adapter-test-dialog"
      destroy-on-close
    >
      <el-form
        v-if="testTarget"
        label-width="120px"
        :model="testForm"
      >
        <template v-if="testTarget.group_code === 'feishu'">
          <el-form-item
            :label="t('adapterAccounts.testFields.openId')"
            required
          >
            <el-input
              v-model="testForm.open_id"
              data-testid="adapter-test-open_id"
            />
          </el-form-item>
          <el-form-item
            :label="t('adapterAccounts.testFields.content')"
            required
          >
            <el-input
              v-model="testForm.content"
              data-testid="adapter-test-content"
            />
          </el-form-item>
        </template>
        <template v-else-if="testTarget.group_code === 'wecom'">
          <el-form-item
            :label="t('adapterAccounts.testFields.toUser')"
            required
          >
            <el-input
              v-model="testForm.to_user"
              data-testid="adapter-test-to_user"
            />
          </el-form-item>
          <el-form-item
            :label="t('adapterAccounts.testFields.content')"
            required
          >
            <el-input
              v-model="testForm.content"
              data-testid="adapter-test-content"
            />
          </el-form-item>
          <el-form-item :label="t('adapterAccounts.testFields.toType')">
            <el-select
              v-model="testForm.to_type"
              data-testid="adapter-test-to_type"
              style="width: 100%"
            >
              <el-option
                :label="t('adapterAccounts.testFields.app')"
                value="app"
              />
              <el-option
                :label="t('adapterAccounts.testFields.external')"
                value="external"
              />
            </el-select>
          </el-form-item>
        </template>
        <template v-else>
          <el-form-item
            :label="t('adapterAccounts.testFields.chatId')"
            required
          >
            <el-input
              v-model="testForm.chat_id"
              data-testid="adapter-test-chat_id"
            />
          </el-form-item>
          <el-form-item
            :label="t('adapterAccounts.testFields.text')"
            required
          >
            <el-input
              v-model="testForm.text"
              data-testid="adapter-test-text"
            />
          </el-form-item>
        </template>
      </el-form>
      <template #footer>
        <el-button @click="testDialogVisible = false">
          {{ t('adapterAccounts.cancel') }}
        </el-button>
        <el-button
          type="primary"
          :loading="testing"
          data-testid="adapter-test-submit"
          @click="submitTestSend"
        >
          {{ t('adapterAccounts.testSend') }}
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import adapterAccountApi from '@/api/adapterAccount.js'
import channelAccountApi from '@/api/channelAccount.js'

const { t } = useI18n()
const router = useRouter()
const props = defineProps({
  initialGroupCode: {
    type: String,
    default: ''
  }
})

const ADAPTER_GROUPS = [
  { value: 'feishu', labelKey: 'adapterAccounts.groups.feishu' },
  { value: 'wecom', labelKey: 'adapterAccounts.groups.wecom' },
  { value: 'wecomcs', labelKey: 'adapterAccounts.groups.wecomcs' },
  { value: 'telegram', labelKey: 'adapterAccounts.groups.telegram' }
]

const GROUP_FIELDS = {
  feishu: [
    { key: 'account_name', type: 'text', required: true },
    { key: 'app_id', type: 'text', required: true, immutableOnEdit: true },
    { key: 'app_secret', type: 'secret', requiredOnCreate: true },
    { key: 'verification_token', type: 'secret' },
    { key: 'encrypt_key', type: 'secret' },
    { key: 'webhook_enabled', type: 'switch' },
    { key: 'ai_agent_enabled', type: 'switch' }
  ],
  wecom: [
    { key: 'account_name', type: 'text', required: true },
    { key: 'corp_id', type: 'text', required: true },
    { key: 'corp_secret', type: 'secret' },
    { key: 'agent_id', type: 'number', required: true },
    { key: 'agent_secret', type: 'secret' },
    { key: 'callback_token', type: 'secret' },
    { key: 'encoding_aes_key', type: 'secret' },
    { key: 'webhook_enabled', type: 'switch' },
    { key: 'ai_agent_enabled', type: 'switch' }
  ],
  wecomcs: [
    { key: 'account_name', type: 'text', required: true },
    { key: 'corp_id', type: 'text', required: true, immutableOnEdit: true },
    { key: 'secret', type: 'secret', requiredOnCreate: true },
    { key: 'open_kfid', type: 'text', required: true },
    { key: 'token', type: 'secret', requiredOnCreate: true },
    { key: 'aes_key', type: 'secret', requiredOnCreate: true },
    { key: 'status', type: 'status' },
    { key: 'ai_agent_enabled', type: 'switch' }
  ],
  telegram: [
    { key: 'account_name', type: 'text', required: true },
    { key: 'bot_token', type: 'secret', requiredOnCreate: true },
    { key: 'bot_username', type: 'text' },
    { key: 'webhook_url', type: 'text' },
    { key: 'webhook_secret', type: 'secret' },
    { key: 'webhook_enabled', type: 'switch' },
    { key: 'ai_agent_enabled', type: 'switch' },
    { key: 'status', type: 'status' }
  ]
}

const GROUP_HINT_KEYS = {
  feishu: 'adapterAccounts.hints.feishu',
  wecom: 'adapterAccounts.hints.wecom',
  wecomcs: 'adapterAccounts.hints.wecomcs',
  telegram: 'adapterAccounts.hints.telegram'
}

const loading = ref(false)
const listFailed = ref(false)
const saving = ref(false)
const testing = ref(false)
const rows = ref([])
const currentPage = ref(1)
const pageSize = ref(20)
const total = ref(0)
const businessAccounts = ref([])
const createdAccountLink = ref(null)
const creationAssociationUnknown = ref(false)
const filter = reactive({ group_code: '', keyword: '' })
let latestListRequest = 0

const dialogVisible = ref(false)
const editingId = ref(null)
const editingRow = ref(null)
const form = reactive({})

const testDialogVisible = ref(false)
const testTarget = ref(null)
const testForm = reactive({
  open_id: '',
  content: '',
  to_user: '',
  to_type: 'app',
  chat_id: '',
  text: ''
})

const currentFields = computed(() => GROUP_FIELDS[form.group_code] || [])
const currentGroupHint = computed(() => {
  const key = GROUP_HINT_KEYS[form.group_code]
  return key ? t(key) : ''
})

const groupLabelMap = Object.fromEntries(ADAPTER_GROUPS.map(group => [group.value, group.labelKey]))

function groupLabel(code) {
  return t(groupLabelMap[code] || code)
}

function fieldLabel(field) {
  return t(`adapterAccounts.fields.${field.key}`)
}

function fallbackAccountName(row) {
  switch (row.group_code) {
    case 'feishu': return row.app_id || `feishu ${row.id}`
    case 'wecom': return [row.corp_id, row.agent_id].filter(Boolean).join(' / ') || `wecom ${row.id}`
    case 'wecomcs': return [row.corp_id, row.open_kfid].filter(Boolean).join(' / ') || `wecomcs ${row.id}`
    case 'telegram': return row.bot_username || `telegram ${row.id}`
    default: return `${row.group_code || 'unknown'} ${row.id}`
  }
}

function identitySummary(row) {
  switch (row.group_code) {
    case 'feishu':
      return row.app_id ? `app_id: ${row.app_id}` : ''
    case 'wecom':
      return [row.corp_id ? `corp_id: ${row.corp_id}` : '', row.agent_id ? `agent_id: ${row.agent_id}` : ''].filter(Boolean).join(' / ')
    case 'wecomcs':
      return [row.corp_id ? `corp_id: ${row.corp_id}` : '', row.open_kfid ? `open_kfid: ${row.open_kfid}` : ''].filter(Boolean).join(' / ')
    case 'telegram':
      return row.bot_username ? `bot: ${row.bot_username}` : ''
    default:
      return ''
  }
}

function normalizeListPayload(payload) {
  if (Array.isArray(payload)) return payload
  if (Array.isArray(payload?.list)) return payload.list
  if (Array.isArray(payload?.data?.list)) return payload.data.list
  if (Array.isArray(payload?.data)) return payload.data
  return []
}

function normalizeBusinessAccountId(value) {
  const id = String(value ?? '').trim()
  return /^[1-9]\d*$/.test(id) && Number.isSafeInteger(Number(id)) ? id : ''
}

function businessAccountId(row) {
  return normalizeBusinessAccountId(row.channel_account_id)
}

function linkedBusinessAccount(row) {
  const id = businessAccountId(row)
  if (!id) return null
  return businessAccounts.value.find(account =>
    String(account.group_code || '').toLowerCase() === String(row.group_code || '').toLowerCase() &&
    normalizeBusinessAccountId(account.id) === id
  ) || null
}

function linkedBusinessAccountLabel(row) {
  const id = businessAccountId(row)
  if (!id) return '-'
  const account = linkedBusinessAccount(row)
  const name = account?.name || account?.account_name
  return name ? `${name} (${id})` : id
}

async function loadBusinessAccounts(request) {
  try {
    const results = await Promise.all([
      channelAccountApi.accountOptions({ status: 1 }),
      channelAccountApi.accountOptions({ status: 0 })
    ])
    if (request !== latestListRequest) return
    businessAccounts.value = results.flatMap(normalizeListPayload)
  } catch {
    if (request === latestListRequest) businessAccounts.value = []
  }
}

async function loadList(nextPage = 1) {
  const request = ++latestListRequest
  const page = Number.isSafeInteger(Number(nextPage)) && Number(nextPage) > 0 ? Number(nextPage) : 1
  currentPage.value = page
  loading.value = true
  listFailed.value = false
  try {
    const params = {}
    if (filter.group_code) params.group_code = filter.group_code
    if (String(filter.keyword || '').trim()) params.keyword = String(filter.keyword).trim()
    if (page > 1) {
      params.page = page
      params.page_size = pageSize.value
    }
    const result = await adapterAccountApi.list(params)
    if (request !== latestListRequest) return
    rows.value = normalizeListPayload(result)
    const metadata = result?.data && !Array.isArray(result.data) ? result.data : result
    const responsePageSize = Number(metadata?.page_size)
    const responseTotal = Number(metadata?.total)
    if (Number.isSafeInteger(responsePageSize) && responsePageSize > 0) pageSize.value = responsePageSize
    total.value = Number.isSafeInteger(responseTotal) && responseTotal >= 0 ? responseTotal : rows.value.length
    await loadBusinessAccounts(request)
  } catch {
    if (request !== latestListRequest) return
    rows.value = []
    listFailed.value = true
  } finally {
    if (request === latestListRequest) loading.value = false
  }
}

function resetFilter() {
  filter.group_code = ''
  filter.keyword = ''
  loadList(1)
}

function openAccountsForGroup() {
  const groupCode = ADAPTER_GROUPS.some(group => group.value === filter.group_code)
    ? filter.group_code
    : ''
  const query = { source: 'adapters' }
  if (groupCode) query.group_code = groupCode
  router.push({ path: '/channels/accounts', query })
}

function continueToBusinessAccount(row) {
  const accountId = businessAccountId(row)
  if (!accountId) return
  router.push({
    path: '/channels/accounts',
    query: { group_code: row.group_code, source: 'adapters', channel_account_id: accountId }
  })
}

function continueToCreatedAccount() {
  if (!createdAccountLink.value) return
  router.push({
    path: '/channels/accounts',
    query: {
      group_code: createdAccountLink.value.groupCode,
      source: 'adapters',
      channel_account_id: createdAccountLink.value.accountId
    }
  })
}

function defaultFormForGroup(groupCode) {
  const next = { group_code: groupCode }
  for (const field of GROUP_FIELDS[groupCode] || []) {
    if (field.type === 'switch') next[field.key] = false
    else if (field.type === 'status') next[field.key] = 1
    else next[field.key] = ''
  }
  return next
}

function replaceForm(next) {
  Object.keys(form).forEach(key => { delete form[key] })
  Object.assign(form, next)
}

function openCreate() {
  editingId.value = null
  editingRow.value = null
  createdAccountLink.value = null
  creationAssociationUnknown.value = false
  const groupCode = ADAPTER_GROUPS.some(group => group.value === props.initialGroupCode)
    ? props.initialGroupCode
    : 'feishu'
  replaceForm(defaultFormForGroup(groupCode))
  dialogVisible.value = true
}

function onGroupChange(groupCode) {
  if (editingId.value) return
  replaceForm(defaultFormForGroup(groupCode))
}

async function openEdit(row) {
  try {
    const detail = await adapterAccountApi.get(row.group_code, row.id)
    const next = { group_code: detail.group_code || row.group_code }
    for (const field of GROUP_FIELDS[next.group_code] || []) {
      if (field.type === 'secret') next[field.key] = ''
      else if (field.type === 'switch') next[field.key] = !!detail[field.key]
      else if (field.type === 'status') next[field.key] = detail[field.key] === 0 ? 0 : 1
      else next[field.key] = detail[field.key] ?? ''
    }
    editingId.value = row.id
    editingRow.value = detail
    replaceForm(next)
    dialogVisible.value = true
  } catch {
    // The request interceptor reports errors.
  }
}

function isFieldRequired(field) {
  if (editingId.value) return !!field.required
  return !!(field.required || field.requiredOnCreate)
}

function maskedHint(field) {
  if (field.type !== 'secret' || !editingRow.value) return ''
  return editingRow.value[`${field.key}_masked`] || ''
}

function maskedHintText(value) {
  return t('adapterAccounts.maskedHint', { value })
}

function fieldPlaceholder(field) {
  if (field.type === 'secret' && editingId.value && maskedHint(field)) return t('adapterAccounts.keepBlankPlaceholder')
  if (field.immutableOnEdit && editingId.value) return t('adapterAccounts.immutablePlaceholder')
  return t('adapterAccounts.inputPlaceholder', { label: fieldLabel(field) })
}

function buildPayload() {
  const payload = { group_code: form.group_code }
  for (const field of currentFields.value) {
    if (field.type === 'switch') {
      payload[field.key] = !!form[field.key]
    } else if (field.type === 'status') {
      payload[field.key] = Number(form[field.key]) === 0 ? 0 : 1
    } else if (field.type === 'number') {
      const raw = String(form[field.key] ?? '').trim()
      if (raw !== '') payload[field.key] = Number(raw)
    } else if (field.type === 'secret') {
      const value = String(form[field.key] ?? '').trim()
      if (value !== '') payload[field.key] = value
    } else {
      payload[field.key] = String(form[field.key] ?? '').trim()
    }
  }
  return payload
}

function validateForm() {
  for (const field of currentFields.value) {
    if (!isFieldRequired(field)) continue
    const value = String(form[field.key] ?? '').trim()
    if (value === '') {
      ElMessage.error(t('adapterAccounts.requiredField', { label: fieldLabel(field) }))
      return false
    }
  }
  if (form.group_code === 'wecom') {
    const corpSecretProvided = String(form.corp_secret ?? '').trim() !== '' || !!editingRow.value?.corp_secret_masked
    const agentSecretProvided = String(form.agent_secret ?? '').trim() !== '' || !!editingRow.value?.agent_secret_masked
    if (!corpSecretProvided && !agentSecretProvided) {
      ElMessage.error(t('adapterAccounts.wecomSecretRequired'))
      return false
    }
  }
  return true
}

async function submitForm() {
  if (!validateForm()) return
  const payload = buildPayload()
  saving.value = true
  try {
    if (editingId.value) {
      await adapterAccountApi.update(payload.group_code, editingId.value, payload)
      ElMessage.success(t('adapterAccounts.updateSuccess'))
    } else {
      createdAccountLink.value = null
      creationAssociationUnknown.value = false
      const result = await adapterAccountApi.create(payload)
      const created = result?.data ?? result
      const accountId = normalizeBusinessAccountId(created?.channel_account_id)
      createdAccountLink.value = accountId
        ? { groupCode: payload.group_code, accountId }
        : null
      creationAssociationUnknown.value = !accountId
      ElMessage.success(t('adapterAccounts.createSuccess'))
    }
    dialogVisible.value = false
    await loadList()
  } catch {
    // The request interceptor reports errors.
  } finally {
    saving.value = false
  }
}

async function toggleStatus(row) {
  const nextStatus = row.status === 1 ? 0 : 1
  try {
    await adapterAccountApi.setStatus(row.group_code, row.id, nextStatus)
    ElMessage.success(t('adapterAccounts.statusUpdated'))
    await loadList()
  } catch {
    // The request interceptor reports errors.
  }
}

async function refreshToken(row) {
  try {
    await adapterAccountApi.refreshToken(row.group_code, row.id)
    ElMessage.success(t('adapterAccounts.refreshSuccess'))
    await loadList()
  } catch {
    // The request interceptor reports errors.
  }
}

async function registerWebhook(row) {
  try {
    await adapterAccountApi.registerWebhook(row.group_code, row.id, {})
    ElMessage.success(t('adapterAccounts.webhookRegistered'))
    await loadList()
  } catch {
    // The request interceptor reports errors.
  }
}

async function removeRow(row) {
  try {
    await ElMessageBox.confirm(
      t('adapterAccounts.deleteConfirm', { name: row.account_name || fallbackAccountName(row) }),
      t('adapterAccounts.deleteTitle'),
      { type: 'warning' }
    )
  } catch {
    return
  }
  try {
    await adapterAccountApi.remove(row.group_code, row.id)
    ElMessage.success(t('adapterAccounts.deleteSuccess'))
    await loadList()
  } catch {
    // The request interceptor reports errors.
  }
}

function callbackText(row) {
  return row.webhook_url || row.callback_path || ''
}

async function copyCallback(row) {
  const text = callbackText(row)
  if (!text) return
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text)
    } else {
      const input = document.createElement('textarea')
      input.value = text
      document.body.appendChild(input)
      input.select()
      document.execCommand('copy')
      document.body.removeChild(input)
    }
    ElMessage.success(t('adapterAccounts.copied'))
  } catch {
    ElMessage.error(t('adapterAccounts.copyFailed'))
  }
}

function supportsTestSend(groupCode) {
  return ['feishu', 'wecom', 'telegram'].includes(groupCode)
}

function supportsRefresh(groupCode) {
  return ['feishu', 'wecom'].includes(groupCode)
}

function openTestSend(row) {
  testTarget.value = row
  testForm.open_id = ''
  testForm.content = ''
  testForm.to_user = ''
  testForm.to_type = 'app'
  testForm.chat_id = ''
  testForm.text = ''
  testDialogVisible.value = true
}

function validateTestSend() {
  if (!testTarget.value) return false
  const group = testTarget.value.group_code
  if (group === 'feishu') return !!testForm.open_id.trim() && !!testForm.content.trim()
  if (group === 'wecom') return !!testForm.to_user.trim() && !!testForm.content.trim()
  if (group === 'telegram') return !!String(testForm.chat_id).trim() && !!testForm.text.trim()
  return false
}

async function submitTestSend() {
  if (!testTarget.value) return
  if (!validateTestSend()) {
    ElMessage.error(t('adapterAccounts.testSendRequired'))
    return
  }
  const group = testTarget.value.group_code
  let payload
  if (group === 'feishu') payload = { open_id: testForm.open_id.trim(), content: testForm.content }
  else if (group === 'wecom') payload = { to_user: testForm.to_user.trim(), content: testForm.content, msg_type: 'text', to_type: testForm.to_type }
  else payload = { chat_id: Number(testForm.chat_id), text: testForm.text }
  testing.value = true
  try {
    await adapterAccountApi.testSend(group, testTarget.value.id, payload)
    ElMessage.success(t('adapterAccounts.testSendSuccess'))
    testDialogVisible.value = false
  } catch {
    // The request interceptor reports errors.
  } finally {
    testing.value = false
  }
}

onMounted(() => {
  if (ADAPTER_GROUPS.some(group => group.value === props.initialGroupCode)) filter.group_code = props.initialGroupCode
  loadList(1)
})
</script>

<style scoped>
.adapter-account-manage { min-width: 0; }
.card-header { display: flex; align-items: flex-start; justify-content: space-between; gap: 16px; flex-wrap: wrap; }
.adapter-heading h2 { margin: 0 0 6px; font-size: 18px; }
.adapter-heading p { margin: 0; color: var(--el-text-color-secondary); font-size: 13px; line-height: 1.5; }
.adapter-header-actions { display: flex; align-items: center; gap: 14px; }
.adapter-layer-hint { margin-bottom: 14px; }
.adapter-filter { margin-bottom: 4px; }
.adapter-list-error { margin-bottom: 12px; }
.adapter-account-name { font-weight: 600; }
.adapter-identity-summary { margin-top: 4px; color: var(--el-text-color-secondary); font-size: 12px; word-break: break-all; }
.adapter-switch-tag { margin: 0 6px 4px 0; }
.adapter-form-hint { margin-bottom: 14px; }
.adapter-masked-hint { margin-top: 4px; color: var(--el-text-color-secondary); font-size: 12px; }
</style>
