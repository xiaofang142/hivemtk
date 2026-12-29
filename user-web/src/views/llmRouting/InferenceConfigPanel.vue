<template>
  <div class="inference-config-panel">
    <el-card v-loading="loading">
      <template #header>
        <div class="panel-header">
          <div>
            <h3>{{ title }}</h3>
            <p class="panel-subtitle">
              {{ subtitle }}
            </p>
          </div>
          <div class="panel-actions">
            <el-tag
              v-if="persisted.enabled"
              :type="persisted.source === 'platform' ? 'warning' : 'success'"
              size="small"
            >
              {{ persisted.source === 'platform' ? '平台下发配置' : '商户自有配置' }}
            </el-tag>
            <el-tag
              v-else
              type="info"
              size="small"
            >
              未启用
            </el-tag>
            <el-button
              v-if="persisted.source !== 'platform'"
              size="small"
              @click="openAddAccountDialog"
            >
              新增账号
            </el-button>
            <el-button
              size="small"
              :loading="loading"
              @click="load"
            >
              <el-icon><Refresh /></el-icon>
              刷新
            </el-button>
          </div>
        </div>
      </template>

      <el-table
        :data="configList"
        stripe
        class="config-list-table"
      >
        <template #empty>
          <el-empty description="暂无配置数据" />
        </template>
        <el-table-column
          prop="name"
          label="模型名称"
          min-width="140"
          show-overflow-tooltip
        />
        <el-table-column
          label="来源"
          width="130"
        >
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="row.source === 'platform' ? 'warning' : 'success'"
            >
              {{ row.source === 'platform' ? '平台下发配置' : '商户自有配置' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          prop="model"
          label="模型标识"
          min-width="160"
          show-overflow-tooltip
        />
        <el-table-column
          label="状态"
          width="90"
        >
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="row.enabled ? 'success' : 'info'"
            >
              {{ row.enabled ? '启用' : '禁用' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          prop="base_url"
          label="接入地址"
          min-width="200"
          show-overflow-tooltip
        />
        <el-table-column
          label="API Key"
          width="110"
        >
          <template #default="{ row }">
            <el-tag
              v-if="row.source === 'platform'"
              type="info"
              size="small"
            >
              平台代理
            </el-tag>
            <el-tag
              v-else-if="row.api_key_set"
              type="success"
              size="small"
            >
              已设置
            </el-tag>
            <el-tag
              v-else
              type="info"
              size="small"
            >
              未设置
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          prop="protocol"
          label="协议"
          width="110"
        />
        <el-table-column
          v-if="isEmbedding"
          prop="dimensions"
          label="维度"
          width="90"
          align="center"
        />
        <el-table-column
          prop="qps"
          label="限流(QPS)"
          width="110"
          align="center"
        />
        <el-table-column
          label="操作"
          width="100"
          fixed="right"
        >
          <template #default="{ row, $index }">
            <el-button
              link
              type="primary"
              :loading="openingAccountIndex === $index"
              @click="openEditDialog(row, $index)"
            >
              编辑
            </el-button>
          </template>
        </el-table-column>
      </el-table>

      <el-dialog
        v-model="editDialogVisible"
        :title="dialogMode === 'add' ? `新增${title}账号` : `编辑${title}`"
        width="900px"
        append-to-body
        destroy-on-close
      >
        <el-alert
          type="info"
          :closable="false"
          show-icon
          class="panel-hint"
          title="此处为商户统一推理配置，RAG 产品等其他页面通过下拉直接引用；保存后立即生效。"
        />

        <el-form
          :model="form"
          label-width="150px"
          class="config-form"
        >
          <el-form-item label="启用">
            <el-switch v-model="form.enabled" />
          </el-form-item>

          <el-form-item label="配置来源">
            <el-radio-group v-model="form.source">
              <el-radio value="direct">
                商户自有配置
              </el-radio>
              <el-radio value="platform">
                平台下发配置
              </el-radio>
            </el-radio-group>
          </el-form-item>

          <template v-if="form.source === 'platform'">
            <el-form-item label="平台供应商">
              <el-select
                v-model="selectedPlatformProvider"
                placeholder="请选择平台下发的供应商"
                style="width: 100%;"
              >
                <el-option
                  v-for="option in platformOptions"
                  :key="option.value"
                  :label="option.label"
                  :value="option.value"
                />
              </el-select>
            </el-form-item>
            <el-form-item label="模型">
              <el-input
                v-model="form.model"
                placeholder="由平台供应商自动带出"
                disabled
              />
            </el-form-item>
            <el-form-item label="协议">
              <el-select
                v-model="form.protocol"
                clearable
                placeholder="默认协议"
                style="width: 100%;"
              >
                <el-option
                  v-for="option in protocolOptions"
                  :key="option.value"
                  :label="option.label"
                  :value="option.value"
                />
              </el-select>
            </el-form-item>
          </template>

          <template v-else>
            <el-form-item
              v-for="entry in visibleAccounts"
              :key="entry.account._key"
              :label="`账号 ${entry.index + 1}`"
            >
              <div class="account-card">
                <div class="account-grid">
                  <el-input
                    v-model="entry.account.base_url"
                    placeholder="API BaseURL，如 https://api.openai.com/v1"
                  />
                  <ModelKeyField
                    v-model="entry.account.api_key"
                    :configured="entry.account.api_key_set"
                    :issue="accountKeyIssues[entry.index]"
                    :reset-key="dialogSession"
                  />
                  <el-input
                    v-model="entry.account.model"
                    :placeholder="kind === 'embedding' ? '如 text-embedding-3-small' : '如 rerank-model'"
                  />
                  <el-select
                    v-model="entry.account.protocol"
                    clearable
                    placeholder="默认协议"
                  >
                    <el-option
                      v-for="option in protocolOptions"
                      :key="option.value"
                      :label="option.label"
                      :value="option.value"
                    />
                  </el-select>
                  <el-select
                    v-if="kind === 'embedding'"
                    v-model="entry.account.dimensions"
                    placeholder="向量维度"
                  >
                    <el-option
                      label="1024（pgvector 兼容）"
                      :value="1024"
                    />
                    <el-option
                      label="0（不指定）"
                      :value="0"
                    />
                  </el-select>
                </div>
                <details class="account-advanced">
                  <summary>{{ t('modelJourney.limits') }}</summary>
                  <div class="account-grid">
                    <el-input-number
                      v-model="entry.account.qps"
                      :min="0"
                      :step="1"
                      controls-position="right"
                      placeholder="QPS"
                    />
                    <el-input-number
                      v-model="entry.account.burst"
                      :min="0"
                      :step="1"
                      controls-position="right"
                      placeholder="Burst"
                    />
                    <el-input-number
                      v-model="entry.account.max_concurrency"
                      :min="0"
                      :step="1"
                      controls-position="right"
                      placeholder="最大并发"
                    />
                    <el-input-number
                      v-model="entry.account.weight"
                      :min="0"
                      :step="1"
                      controls-position="right"
                      placeholder="权重"
                    />
                  </div>
                </details>
                <div
                  v-if="dialogMode === 'edit' && dialogAccountIndex !== null && form.accounts.length > 1"
                  class="account-actions"
                >
                  <el-button
                    type="danger"
                    link
                    @click="removeSelectedAccount"
                  >
                    移除账号
                  </el-button>
                </div>
              </div>
            </el-form-item>
          </template>

          <el-form-item>
            <el-button @click="cancelEdit">
              取消
            </el-button>
            <el-button
              type="primary"
              :loading="saving"
              @click="save"
            >
              保存配置
            </el-button>
          </el-form-item>
        </el-form>
      </el-dialog>
    </el-card>
  </div>
</template>

<script setup>
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Refresh } from '@element-plus/icons-vue'
import { useI18n } from 'vue-i18n'
import { LlmRoutingApi } from '@/api/llmRouting.js'
import ModelKeyField from './ModelKeyField.vue'
import { accountKeyIssues as getAccountKeyIssues, keepsSingleAccountShape } from './modelAccountKeys'

const props = defineProps({
  kind: {
    type: String,
    required: true,
    validator: (value) => ['embedding', 'rerank'].includes(value)
  }
})
const { t } = useI18n()

const loading = ref(false)
const saving = ref(false)
const platformProviders = ref([])
let nextAccountKey = 1

const emptyAccount = (dimensions = 1024) => ({
  _key: nextAccountKey++,
  base_url: '',
  api_key: '',
  api_key_set: false,
  model: '',
  protocol: '',
  dimensions,
  qps: 0,
  burst: 0,
  max_concurrency: 0,
  weight: 0
})

const normalizeAccount = (raw = {}) => ({
  _key: nextAccountKey++,
  base_url: raw.base_url || '',
  api_key: '',
  api_key_set: Boolean(raw.api_key_set),
  model: raw.model || '',
  protocol: raw.protocol || '',
  dimensions: raw.dimensions ?? (props.kind === 'embedding' ? 1024 : 0),
  qps: Number(raw.qps || 0),
  burst: Number(raw.burst || 0),
  max_concurrency: Number(raw.max_concurrency || 0),
  weight: Number(raw.weight || 0),
  legacy: Boolean(raw.legacy)
})

const persisted = reactive({
  version: '',
  enabled: false,
  source: 'direct',
  model: '',
  protocol: '',
  provider_name: '',
  accounts: []
})

const form = reactive({
  enabled: false,
  source: 'direct',
  model: '',
  protocol: '',
  provider_name: '',
  accounts: [emptyAccount()]
})

const accountKeyIssues = computed(() => getAccountKeyIssues(persisted.accounts, form.accounts, t))
const keepLegacyAccountShape = computed(() => keepsSingleAccountShape(persisted.accounts, form.accounts))

const isEmbedding = computed(() => props.kind === 'embedding')
const editDialogVisible = ref(false)
const dialogMode = ref('edit')
const dialogAccountIndex = ref(null)
const dialogSession = ref(0)
const openingAccountIndex = ref(null)
const visibleAccounts = computed(() => {
  if (dialogAccountIndex.value === null) {
    return form.accounts.map((account, index) => ({ account, index }))
  }
  const account = form.accounts[dialogAccountIndex.value]
  return account ? [{ account, index: dialogAccountIndex.value }] : []
})

const resetFormFromPersisted = () => {
  form.enabled = persisted.enabled
  form.source = persisted.source
  form.model = persisted.model
  form.protocol = persisted.protocol
  form.provider_name = persisted.provider_name
  form.accounts = persisted.accounts.length
    ? persisted.accounts.map(account => ({ ...account }))
    : [emptyAccount(isEmbedding.value ? 1024 : 0)]
}

const configList = computed(() => {
  if (persisted.source === 'platform') {
    if (!persisted.provider_name && !persisted.model) return []
    return [{
      name: persisted.provider_name || '平台下发配置',
      source: 'platform',
      model: persisted.model || '-',
      enabled: persisted.enabled,
      base_url: persisted.provider_name ? `${persisted.provider_name}（平台代理）` : '平台代理',
      protocol: persisted.protocol || 'openai',
      dimensions: 1024,
      qps: 0,
      api_key_set: false
    }]
  }
  return persisted.accounts.map((account, index) => ({
    name: `账号 ${index + 1}`,
    source: 'direct',
    model: account.model || '-',
    enabled: persisted.enabled,
    base_url: account.base_url || '-',
    protocol: account.protocol || 'openai',
    dimensions: Number(account.dimensions) || 0,
    qps: Number(account.qps) || 0,
    api_key_set: Boolean(account.api_key_set)
  }))
})

const openAddAccountDialog = () => {
  dialogSession.value += 1
  resetFormFromPersisted()
  form.accounts.push(emptyAccount(isEmbedding.value ? 1024 : 0))
  dialogMode.value = 'add'
  dialogAccountIndex.value = form.accounts.length - 1
  editDialogVisible.value = true
}

const removeSelectedAccount = () => {
  const removedIndex = dialogAccountIndex.value
  if (removedIndex === null || form.accounts.length <= 1) return
  form.accounts.splice(removedIndex, 1)
  dialogAccountIndex.value = Math.min(removedIndex, form.accounts.length - 1)
}

const openEditDialog = async (row, index) => {
  if (openingAccountIndex.value !== null) return
  dialogSession.value += 1
  resetFormFromPersisted()
  dialogMode.value = 'edit'
  const selectedIndex = row && row.source === 'direct' ? index : null
  if (selectedIndex === null) {
    dialogAccountIndex.value = null
    editDialogVisible.value = true
    return
  }
  openingAccountIndex.value = index
  let opened = false
  try {
    const response = isEmbedding.value
      ? await LlmRoutingApi.getTenantEmbeddingConfig()
      : await LlmRoutingApi.getTenantRerankConfig()
    const data = normalizeConfig(response) || {}
    const detailAccounts = Array.isArray(data.accounts) && data.accounts.length > 0
      ? data.accounts
      : [{ base_url: data.base_url || '', model: data.model || '', api_key_set: Boolean(data.api_key_set) }]
    const endpointsMatch = detailAccounts.length === persisted.accounts.length
      && detailAccounts.every((account, accountIndex) => {
        const saved = persisted.accounts[accountIndex]
        return saved
          && String(account.base_url || '').trim() === String(saved.base_url || '').trim()
          && String(account.model || '').trim() === String(saved.model || '').trim()
      })
    if (!endpointsMatch || data.source === 'platform') {
      ElMessage.warning(t('modelJourney.changedConfig'))
      return
    }
    applyConfig(data)
    opened = true
  } catch {
    ElMessage.error(t('modelJourney.loadFailed'))
  } finally {
    openingAccountIndex.value = null
    if (opened) {
      dialogAccountIndex.value = selectedIndex
      editDialogVisible.value = true
    }
  }
}

const cancelEdit = () => {
  editDialogVisible.value = false
}

watch(editDialogVisible, (visible) => {
  if (!visible) {
    dialogAccountIndex.value = null
    resetFormFromPersisted()
  }
})
const title = computed(() => (isEmbedding.value ? 'Embedding 配置' : 'Rerank 配置'))
const subtitle = computed(() => (isEmbedding.value
  ? '管理商户统一使用的文本向量模型配置，供 RAG 产品与知识库检索引用'
  : '管理商户统一使用的重排模型配置，供 RAG 产品与知识库检索引用'))
const protocolOptions = computed(() => (isEmbedding.value
  ? [
      { label: 'OpenAI 兼容（openai）', value: 'openai' },
      { label: 'TEI 原生（tei）', value: 'tei' }
    ]
  : [
      { label: 'OpenAI 兼容（openai）', value: 'openai' },
      { label: 'TEI 原生（tei）', value: 'tei' },
      { label: 'DashScope 原生（dashscope）', value: 'dashscope' }
    ]))

const currentPlatformValue = computed(() => {
  if (!form.provider_name && !form.model) return ''
  return `${form.provider_name}||${form.model}`
})

const platformOptions = computed(() => {
  const options = platformProviders.value
    .filter(item => item.provider_name && item.model)
    .map(item => ({
      value: `${item.provider_name}||${item.model}`,
      label: `${item.display_name || item.provider_name}（${item.model}）`
    }))
  if (currentPlatformValue.value && !options.some(option => option.value === currentPlatformValue.value)) {
    options.unshift({
      value: currentPlatformValue.value,
      label: `${form.provider_name || '当前平台供应商'}（${form.model || '-'}）`
    })
  }
  return options
})

const selectedPlatformProvider = computed({
  get: () => currentPlatformValue.value,
  set: (value) => {
    if (!value) {
      form.provider_name = ''
      form.model = ''
      return
    }
    const selected = platformProviders.value.find(item => `${item.provider_name}||${item.model}` === value)
    if (selected) {
      form.provider_name = selected.provider_name
      form.model = selected.model
      form.protocol = selected.protocol || form.protocol
      return
    }
    const [providerName, model] = String(value).split('||')
    form.provider_name = providerName || ''
    form.model = model || ''
  }
})

const normalizeConfig = (response) => {
  if (!response) return null
  const data = response.data && typeof response.data === 'object' && !('enabled' in response)
    ? response.data
    : response
  if (!data || typeof data !== 'object') return null
  return data
}

const loadProviders = async () => {
  try {
    const res = isEmbedding.value
      ? await LlmRoutingApi.getEmbeddingPlatformProviders()
      : await LlmRoutingApi.getRerankPlatformProviders()
    platformProviders.value = Array.isArray(res) ? res : (res?.data || res?.list || [])
  } catch {
    platformProviders.value = []
  }
}

const normalizedConfig = (config) => {
  const hasAccountList = Array.isArray(config.accounts) && config.accounts.length > 0
  const accounts = hasAccountList ? config.accounts : [{ ...config, legacy: true }]
  return {
    version: config.version ?? '',
    enabled: Boolean(config.enabled),
    source: config.source === 'platform' ? 'platform' : 'direct',
    model: config.model || '',
    protocol: config.protocol || '',
    provider_name: config.provider_name || '',
    accounts: accounts.map(normalizeAccount)
  }
}

const applyConfig = config => {
  Object.assign(persisted, normalizedConfig(config))
  resetFormFromPersisted()
}

const configurationSignature = config => JSON.stringify(config, (key, value) => key === '_key' ? undefined : value)

const load = async () => {
  loading.value = true
  try {
    const [configResponse] = await Promise.all([
      isEmbedding.value
        ? LlmRoutingApi.getTenantEmbeddingConfig()
        : LlmRoutingApi.getTenantRerankConfig(),
      loadProviders()
    ])
    if (!editDialogVisible.value) applyConfig(normalizeConfig(configResponse) || {})
  } catch {
    ElMessage.error(t('modelJourney.loadFailed'))
  } finally {
    loading.value = false
  }
}

const buildAccounts = () => form.accounts.map(account => {
  const payload = {
    base_url: String(account.base_url || '').trim(),
    api_key: account.api_key || '',
    model: String(account.model || '').trim(),
    protocol: account.protocol || '',
    qps: Number(account.qps) || 0,
    burst: Number(account.burst) || 0,
    max_concurrency: Number(account.max_concurrency) || 0,
    weight: Number(account.weight) || 0
  }
  if (isEmbedding.value) {
    payload.dimensions = Number(account.dimensions) || 0
  }
  return payload
})

const validateDirectAccounts = (accounts) => {
  if (!accounts.length) return '至少需要一个账号'
  const invalidIndex = accounts.findIndex(account => !account.base_url || !account.model)
  if (invalidIndex >= 0) return `账号 ${invalidIndex + 1} 需要填写 API BaseURL 和模型`
  return ''
}

const save = async () => {
  if (saving.value) return
  const session = dialogSession.value
  const platformSource = form.source === 'platform'
  if (platformSource && (!String(form.provider_name || '').trim() || !String(form.model || '').trim())) {
    ElMessage.warning('平台代理模式需要选择 provider_name 与 model')
    return
  }
  const accounts = platformSource ? [] : buildAccounts()
  if (!platformSource) {
    const directError = validateDirectAccounts(accounts)
    if (directError) {
      ElMessage.warning(directError)
      return
    }
    const keyIssue = accountKeyIssues.value.find(Boolean)
    if (keyIssue) {
      ElMessage.warning(keyIssue)
      return
    }
  }
  saving.value = true
  try {
    const firstAccount = accounts[0] || {}
    const payload = {
      expected_version: persisted.version,
      enabled: form.enabled,
      source: platformSource ? 'platform' : '',
      provider_name: platformSource ? form.provider_name : '',
      base_url: platformSource ? '' : firstAccount.base_url,
      api_key: platformSource ? '' : firstAccount.api_key,
      model: platformSource ? form.model : firstAccount.model,
      protocol: platformSource ? form.protocol : firstAccount.protocol,
      accounts
    }
    if (!platformSource && keepLegacyAccountShape.value) delete payload.accounts
    if (isEmbedding.value) {
      payload.dimensions = platformSource
        ? 1024
        : (Number(firstAccount.dimensions) || 0)
    }
    if (form.source !== persisted.source) {
      const impact = platformSource
        ? `${t('modelJourney.switchPlatform')} ${t('modelJourney.affectedAccounts', { count: persisted.accounts.length })}`
        : t('modelJourney.switchDirect')
      try {
        await ElMessageBox.confirm(impact, t('modelJourney.switchTitle'), {
          type: 'warning', confirmButtonText: t('modelJourney.confirmSwitch'), cancelButtonText: t('modelJourney.cancel')
        })
      } catch {
        return
      }
    }
    if (!editDialogVisible.value || session !== dialogSession.value) return
    const latest = normalizeConfig(isEmbedding.value
      ? await LlmRoutingApi.getTenantEmbeddingConfig()
      : await LlmRoutingApi.getTenantRerankConfig())
    if (!editDialogVisible.value || session !== dialogSession.value) return
    if (!latest || configurationSignature(normalizedConfig(latest)) !== configurationSignature(persisted)) {
      ElMessage.warning(t('modelJourney.changedConfig'))
      return
    }
    const res = isEmbedding.value
      ? await LlmRoutingApi.updateTenantEmbeddingConfig(payload)
      : await LlmRoutingApi.updateTenantRerankConfig(payload)
    if (session !== dialogSession.value) return
    ElMessage.success(res?.message || '保存成功')
    editDialogVisible.value = false
    await load()
  } catch (error) {
    if (session !== dialogSession.value) return
    if (error?.response?.status === 409) {
      ElMessage.warning(t('modelJourney.changedConfig'))
      return
    }
    ElMessage.error(t('modelJourney.saveFailed'))
  } finally {
    saving.value = false
  }
}

onMounted(() => {
  load()
})

defineExpose({ load })
</script>

<style scoped lang="scss">
.inference-config-panel { padding: 4px 0; }
.panel-header {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  gap: 16px;
  h3 { margin: 0 0 6px 0; font-size: 16px; }
}
.panel-subtitle { margin: 0; color: #909399; font-size: 13px; }
.panel-actions { display: flex; align-items: center; gap: 8px; flex-shrink: 0; }
.config-list-table { margin-bottom: 18px; }
.panel-hint { margin-bottom: 18px; }
.config-form { max-width: 920px; }
.account-card { width: 100%; border: 1px solid #ebeef5; border-radius: 6px; padding: 12px; background: #fafafa; }
.account-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 10px; }
.account-advanced { grid-column: 1 / -1; }
.account-actions { display: flex; justify-content: flex-end; margin-top: 8px; }
</style>
