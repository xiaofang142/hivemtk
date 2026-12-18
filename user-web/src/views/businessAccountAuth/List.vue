<template>
  <div class="page business-account-auth-page">
    <div class="page-head">
      <div>
        <h2 class="page-title">
          {{ t('title') }}
        </h2>
        <span class="page-sub">{{ t('guide') }}</span>
      </div>
      <div class="head-actions">
        <EntitySelect
          v-model="filters.userId"
          entity="adminUser"
          :placeholder="t('filter')"
          style="width: 220px"
          @change="load"
        />
        <el-button
          :loading="loading"
          @click="refresh"
        >
          {{ t('refresh') }}
        </el-button>
        <el-button
          type="primary"
          class="grant-create"
          @click="openEditor()"
        >
          {{ t('create') }}
        </el-button>
      </div>
    </div>
    <el-alert
      v-if="allAccounts"
      type="info"
      :closable="false"
      :title="t('allAccounts')"
      show-icon
    />
    <el-alert
      v-if="dictionaryFailed"
      type="warning"
      :closable="false"
      :title="t('dictionaryUnavailable')"
      show-icon
    />
    <el-card shadow="never">
      <el-table
        v-loading="loading"
        :data="rows"
        :empty-text="t(loadFailed ? 'unavailable' : 'empty')"
        :row-key="rowKey"
      >
        <el-table-column
          :label="t('employee')"
          min-width="150"
        >
          <template #default="{ row }">
            <EntityLabel
              entity="adminUser"
              :value="row.user_id"
            />
          </template>
        </el-table-column>
        <el-table-column
          :label="t('account')"
          min-width="170"
        >
          <template #default="{ row }">
            <div>{{ accountLabel(row) }}</div>
            <span class="secondary">{{ catalog.channelLabel(channelCode(row)) }} · #{{ row.account_id }}</span>
          </template>
        </el-table-column>
        <el-table-column
          :label="t('source')"
          min-width="135"
        >
          <template #default="{ row }">
            {{ sourceLabel(row) }} #{{ row.id }}
          </template>
        </el-table-column>
        <el-table-column
          :label="t('industry')"
          min-width="145"
        >
          <template #default="{ row }">
            {{ industryLabel(row) }}
          </template>
        </el-table-column>
        <el-table-column
          :label="t('ownership')"
          min-width="120"
        >
          <template #default="{ row }">
            {{ ownerLabel(row) }}
          </template>
        </el-table-column>
        <el-table-column
          :label="t('scope')"
          min-width="130"
        >
          <template #default="{ row }">
            <el-tag :type="scopeTag(row)">
              {{ scopeLabel(row) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          :label="t('created')"
          min-width="160"
        >
          <template #default="{ row }">
            {{ formatTime(row.created_at) }}
          </template>
        </el-table-column>
        <el-table-column
          :label="t('actions')"
          width="145"
          fixed="right"
        >
          <template #default="{ row }">
            <el-button
              link
              type="primary"
              :class="`grant-edit-${row.source}`"
              :disabled="row.invalid"
              @click="openEditor(row)"
            >
              {{ t('edit') }}
            </el-button>
            <el-button
              link
              type="danger"
              :class="`grant-revoke-${row.source}`"
              :disabled="saving"
              @click="confirmRemove(row)"
            >
              {{ t('revoke') }}
            </el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-dialog
      v-model="dialogVisible"
      :title="t(form.id ? 'editTitle' : 'create')"
      width="min(560px, 94vw)"
      destroy-on-close
      :close-on-press-escape="!guideActive"
      @closed="closeGuide"
    >
      <el-form
        :model="form"
        :rules="formRules"
        label-width="112px"
        @submit.prevent
      >
        <el-form-item
          :label="t('employee')"
          prop="user_id"
          :rules="formRules.user_id"
        >
          <EntitySelect
            v-model="form.user_id"
            entity="adminUser"
            :disabled="!!form.id"
            :placeholder="t('selectUser')"
          />
        </el-form-item>
        <el-form-item
          :label="t('channel')"
          prop="channel"
          :rules="formRules.channel"
        >
          <ChannelSelect
            v-model="form.channel"
            :disabled="!!form.id"
            :placeholder="t('selectChannel')"
            @change="form.account_id = ''"
          />
        </el-form-item>
        <el-form-item
          :label="t('account')"
          prop="account_id"
          :rules="formRules.account_id"
        >
          <ChannelAccountSelect
            v-model="form.account_id"
            :channel="form.channel"
            :disabled="!!form.id || !form.channel"
            :placeholder="t('selectAccount')"
          />
        </el-form-item>
        <el-form-item
          :label="t('source')"
          class="grant-source"
        >
          <el-radio-group
            v-model="form.source"
            :disabled="!!form.id"
            @change="resetScope"
          >
            <el-radio value="channel">
              {{ t('channelGrant') }}
            </el-radio>
            <el-radio value="business">
              {{ t('businessGrant') }}
            </el-radio>
          </el-radio-group>
          <el-button
            link
            type="primary"
            @click="showGuide"
          >
            {{ t('help') }}
          </el-button>
          <div class="hint">
            {{ t(isChannel ? 'channelHint' : 'businessHint') }}
          </div>
        </el-form-item>
        <template v-if="isChannel">
          <el-form-item
            :label="t('industry')"
            prop="industries"
            required
          >
            <el-checkbox
              v-model="form.allIndustries"
              class="grant-all-industries"
            >
              {{ t('allIndustries') }}
            </el-checkbox>
            <el-checkbox-group
              v-if="!form.allIndustries"
              v-model="form.industries"
              class="grant-industry-options"
              :aria-label="t('selectIndustry')"
              :disabled="dictionaryFailed"
            >
              <el-checkbox
                v-for="item in industries"
                :key="item.code"
                :value="item.code"
                :disabled="!item.enabled && !form.industries.includes(item.code)"
              >
                {{ item.name || item.code }} {{ item.enabled ? '' : `(${t('disabled')})` }}
              </el-checkbox>
            </el-checkbox-group>
          </el-form-item>
          <el-form-item :label="t('ownership')">
            <el-checkbox v-model="form.only_owned">
              {{ t('onlyOwned') }}
            </el-checkbox>
          </el-form-item>
        </template>
        <el-form-item :label="t('scope')">
          <el-radio-group v-model="form.scope">
            <el-radio value="read">
              {{ t('read') }}
            </el-radio>
            <el-radio value="write">
              {{ t('write') }}
            </el-radio>
            <el-radio
              v-if="!isChannel"
              value="manage"
            >
              {{ t('manage') }}
            </el-radio>
          </el-radio-group>
        </el-form-item>
        <el-alert
          v-if="attempted && validationError"
          type="error"
          :closable="false"
          :title="validationError"
        />
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">
          {{ t('cancel') }}
        </el-button>
        <el-button
          class="grant-save"
          type="primary"
          :loading="saving"
          @click="submit"
        >
          {{ t('save') }}
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ElMessage, ElMessageBox } from 'element-plus'
import { driver } from 'driver.js'
import { businessAccountAuthApi } from '@/api/businessAccountAuth'
import { crmApi } from '@/api/crm'
import ChannelSelect from '@/components/ChannelSelect.vue'
import ChannelAccountSelect from '@/components/ChannelAccountSelect.vue'
import EntitySelect from '@/components/EntitySelect.vue'
import EntityLabel from '@/components/EntityLabel.vue'
import { useChannelCatalogStore } from '@/stores/channelCatalog'
import { accountGrantMessages } from './messages'

const { t, locale } = useI18n({ useScope: 'local', messages: accountGrantMessages, fallbackLocale: 'en' })
const catalog = useChannelCatalogStore()
const loading = ref(false)
const saving = ref(false)
const loadFailed = ref(false)
const dictionaryFailed = ref(false)
const rows = ref([])
const industries = ref([])
const allAccounts = ref(false)
const dialogVisible = ref(false)
const guideActive = ref(false)
const attempted = ref(false)
const filters = reactive({ userId: '' })
const form = reactive({})
const isChannel = computed(() => form.source === 'channel')
const formRules = computed(() => ({
  user_id: [{ validator: (_rule, value, callback) => Number(value) > 0 ? callback() : callback(new Error(t('selectUser'))), trigger: 'change' }],
  channel: [{ required: true, message: t('selectChannel'), trigger: 'change' }],
  account_id: [{ required: true, message: t('selectAccount'), trigger: 'change' }]
}))
const validationError = computed(() => {
  if (!Number(form.user_id)) return t('selectUser')
  if (!form.channel && !form.id) return t('selectChannel')
  if (!form.account_id) return t('selectAccount')
  if (isChannel.value && !form.allIndustries) {
    if (!form.industries.length || !form.industries.every(code => industries.value.some(item => item.code === code && item.enabled))) return t('chooseActive')
  }
  return ''
})
let loadVersion = 0
let guide

function showGuide() {
  guideActive.value = true
  guide ??= driver({ animate: false, onDestroyed: () => { guideActive.value = false } })
  guide.highlight({ element: '.grant-source', popover: { title: t('source'), description: t('guide') } })
}

function closeGuide() {
  guideActive.value = false
  if (guide?.isActive()) guide.destroy()
}

const rowKey = row => `${row.source}-${row.id}`
const channelCode = row => row.channel || catalog.accountById[row.account_id]?.channel_code || ''
const accountLabel = row => catalog.accountLabel(row.account_id) || row.account_id
const sourceLabel = row => t(row.source === 'channel' ? 'channelGrant' : 'businessGrant')
const ownerLabel = row => t(row.only_owned ? 'onlyOwned' : 'anyOwner')
const scopeLabel = row => t(row.invalid ? 'invalid' : row.scope)
const scopeTag = row => row.invalid ? 'danger' : ({ read: 'info', write: 'warning', manage: 'success' })[row.scope]

function industryLabel(row) {
  if (row.invalid) return t('invalid')
  if (!row.industries?.length) return t('allIndustries')
  return row.industries.map(code => {
    const item = industries.value.find(industry => industry.code === code)
    return item ? `${item.name || code}${item.enabled ? '' : ` (${t('disabled')})`}` : code
  }).join(', ')
}

function formatTime(value) {
  if (!value) return '-'
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? String(value) : date.toLocaleString(locale.value, { hour12: false })
}

async function load() {
  const version = ++loadVersion
  loading.value = true
  rows.value = []
  allAccounts.value = false
  loadFailed.value = false
  try {
    const params = { include_channel: true }
    if (filters.userId) params.user_id = filters.userId
    const result = await businessAccountAuthApi.list(params)
    if (version !== loadVersion) return
    if (!Array.isArray(result?.list)) throw new Error(t('unavailable'))
    rows.value = result.list
    allAccounts.value = !!result.all_accounts
  } catch {
    if (version === loadVersion) loadFailed.value = true
  } finally {
    if (version === loadVersion) loading.value = false
  }
}

async function loadIndustries() {
  try {
    const result = await crmApi.businessDictionary('crm_industry')
    industries.value = Array.isArray(result?.list) ? result.list : []
  } catch {
    industries.value = []
  }
  dictionaryFailed.value = industries.value.length === 0
}

async function refresh() {
  await Promise.all([catalog.ensure(), loadIndustries(), load()])
}

function resetScope() {
  Object.assign(form, { scope: 'read', only_owned: false, allIndustries: false, industries: [] })
  attempted.value = false
}

function openEditor(row) {
  attempted.value = false
  Object.assign(form, {
    id: row?.id, user_id: row?.user_id || filters.userId || undefined, source: row?.source || 'channel',
    channel: row ? channelCode(row) : '', account_id: row?.account_id || '', scope: row?.scope || 'read',
    only_owned: !!row?.only_owned, allIndustries: !!row && !row.industries?.length, industries: [...(row?.industries || [])]
  })
  dialogVisible.value = true
}

const sameAccount = (left, right) => Number(left.user_id) === Number(right.user_id) && String(left.account_id) === String(right.account_id)

async function submit() {
  attempted.value = true
  if (saving.value || validationError.value) return
  if (!form.id && rows.value.some(row => sameAccount(row, form) && row.source === form.source)) {
    ElMessage.warning(t('duplicate'))
    return
  }
  saving.value = true
  try {
    const userId = Number(form.user_id)
    const accountId = String(form.account_id)
    if (isChannel.value) {
      const role = form.only_owned ? (form.scope === 'read' ? 'owner_viewer' : 'owner') : (form.scope === 'read' ? 'viewer' : 'writer')
      const restriction = form.allIndustries ? { all_industries: true, industries: [] } : { industries: [...form.industries] }
      await businessAccountAuthApi.saveChannel(userId, accountId, { id: form.id, ...restriction, role })
    } else {
      await businessAccountAuthApi.upsert({ id: form.id, user_id: userId, channel: form.channel, account_id: accountId, scope: form.scope })
    }
    ElMessage.success(t('saved'))
    dialogVisible.value = false
    if (filters.userId) filters.userId = userId
    await load()
  } finally {
    saving.value = false
  }
}

async function confirmRemove(row) {
  const remaining = rows.value.filter(item => sameAccount(item, row) && rowKey(item) !== rowKey(row) && !item.invalid)
  const summary = remaining.map(item => [sourceLabel(item), industryLabel(item), ownerLabel(item), scopeLabel(item)].join(' · '))
  const impact = allAccounts.value ? t('allAccounts') : summary.length ? [t('remaining'), ...summary].join('\n') : t('noOther')
  const prompt = t('confirm', { user: row.user_id, account: accountLabel(row), source: sourceLabel(row), industries: industryLabel(row), owner: ownerLabel(row), scope: scopeLabel(row) })
  const confirmed = await ElMessageBox.confirm(`${prompt}\n${impact}`, t('revoke'), {
    type: 'warning', confirmButtonText: t('revoke'), cancelButtonText: t('cancel')
  }).catch(() => false)
  if (!confirmed) return
  saving.value = true
  try {
    if (row.source === 'channel') await businessAccountAuthApi.revokeChannel(row.user_id, row.account_id)
    else await businessAccountAuthApi.remove(row.id)
    ElMessage.success(t('revoked'))
    await load()
  } finally {
    saving.value = false
  }
}

onMounted(refresh)
onBeforeUnmount(closeGuide)
</script>

<style scoped>
.page { padding: 16px; }
.page-head { display: flex; flex-wrap: wrap; justify-content: space-between; align-items: flex-start; margin-bottom: 16px; gap: 12px; }
.page-title { margin: 0 0 4px; font-size: 20px; font-weight: 600; }
.page-sub, .secondary, .hint { color: var(--el-text-color-secondary); font-size: 13px; }
.hint { line-height: 1.6; }
.head-actions { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
.el-alert { margin-bottom: 12px; }
.grant-source .el-button { margin-left: 8px; }
.grant-industry-options { width: 100%; max-height: 180px; overflow: auto; }
</style>
