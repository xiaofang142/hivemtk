<template>
  <div class="external-import-page">
    <p>{{ t('businessCopy.knowledge.description') }}</p>
    <el-alert
      :title="$t('外部系统文档接入')"
      type="info"
      :closable="false"
      show-icon
    >
      <template #default>
        {{ t('knowledgeJourney.writeModes') }}
      </template>
    </el-alert>
    <el-alert
      v-if="writeOutcomeUnknown"
      class="import-write-outcome-unknown"
      type="warning"
      :closable="false"
      :title="t('knowledgeJourney.writeOutcomeUnknown')"
      :description="t('knowledgeJourney.checkReceipt', { requestId: writeRequestID })"
    />

    <el-row
      :gutter="16"
      style="margin-top: 16px"
    >
      <el-col :span="14">
        <el-card>
          <template #header>
            <div class="card-header">
              <span>{{ t('knowledgeJourney.importTitle') }}</span>
              <el-tag
                :type="testMode ? 'warning' : 'success'"
                size="small"
              >
                {{ testMode ? '同步模式' : '异步模式' }}
              </el-tag>
            </div>
          </template>
          <el-form
            :model="form"
            label-width="100px"
          >
            <el-form-item label="数据源">
              <el-radio-group
                v-model="form.source"
                @change="handleSourceChange"
              >
                <el-radio-button
                  v-for="source in importSources"
                  :key="source.value"
                  :value="source.value"
                  :disabled="source.disabled"
                >
                  {{ source.label }}
                </el-radio-button>
              </el-radio-group>
              <div
                v-if="currentSource?.hint"
                class="source-hint"
              >
                {{ currentSource.hint }}
              </div>
              <div
                v-else-if="currentSource?.docIdKey"
                class="source-hint"
              >
                {{ t('knowledgeJourney.remoteIdOnly') }}
              </div>
            </el-form-item>
            <el-form-item
              :label="t('businessCopy.knowledge.label')"
              required
            >
              <el-select
                v-model="form.product_id"
                :placeholder="t('businessCopy.knowledge.select')"
                style="width: 100%"
              >
                <el-option
                  v-for="p in productList"
                  :key="p.id"
                  :label="productOptionLabel(p)"
                  :value="p.id"
                />
              </el-select>
            </el-form-item>
            <el-form-item
              v-if="currentSource?.docIdKey"
              class="import-document-id"
              :label="currentSource.docIdLabel"
            >
              <el-input
                v-model="form.docId"
                :placeholder="currentSource.docIdPlaceholder"
              />
              <el-button
                class="import-preview-button"
                :disabled="!form.docId.trim()"
                @click="createPreview"
              >
                {{ t('knowledgeJourney.preview') }}
              </el-button>
            </el-form-item>
            <el-form-item
              v-if="form.source === 'custom'"
              label="文档数据"
              required
            >
              <el-input
                v-model="form.itemsJson"
                type="textarea"
                :rows="10"
                placeholder="JSON 数组,例如:&#10;[{&quot;title&quot;: &quot;FAQ1&quot;, &quot;content&quot;: &quot;...&quot;, &quot;category&quot;: &quot;售后&quot;, &quot;tags&quot;: [&quot;退款&quot;]}]"
              />
              <el-button
                class="import-preview-button"
                :disabled="!form.itemsJson.trim()"
                @click="createPreview"
              >
                {{ t('knowledgeJourney.preview') }}
              </el-button>
            </el-form-item>
            <el-alert
              v-if="previewError"
              class="import-validation-error"
              type="error"
              :closable="false"
              :title="previewError"
            />
            <el-card
              v-if="activePreview"
              class="import-preview"
              shadow="never"
            >
              <template v-if="activePreview.kind === 'json'">
                <strong>{{ activePreview.items.length }} 条</strong>
                <article
                  v-for="(item, index) in activePreview.items"
                  :key="index"
                >
                  <h4>{{ item.title }}</h4>
                  <p>{{ item.content }}</p>
                </article>
              </template>
              <template v-else>
                <strong>{{ activePreview.sourceLabel }} · {{ activePreview.documentId }}</strong>
                <p>{{ t('knowledgeJourney.remoteCountPending') }}</p>
                <p>{{ t('knowledgeJourney.remoteBodyUnread') }}</p>
              </template>
            </el-card>
            <el-form-item>
              <el-checkbox v-model="testMode">
                同步返回(否则异步)
              </el-checkbox>
              <el-button
                v-if="form.source === 'custom'"
                :icon="Document"
                style="margin-left: 8px"
                @click="loadTemplate"
              >
                载入模板
              </el-button>
            </el-form-item>
            <el-form-item>
              <el-button
                type="primary"
                :icon="Promotion"
                class="import-write-button"
                :loading="importing"
                :disabled="!canSubmit"
                style="width: 100%"
                @click="handleImport"
              >
                提交导入
              </el-button>
            </el-form-item>
          </el-form>
        </el-card>

        
        <el-card
          v-if="lastResponse"
          class="import-result"
          style="margin-top: 16px"
        >
          <template #header>
            <div class="card-header">
              <span>提交结果</span>
              <el-button
                link
                @click="lastResponse = null"
              >
                关闭
              </el-button>
            </div>
          </template>
          <p>{{ lastResponse.productName }}（{{ lastResponse.productId }}） · {{ lastResponse.sourceLabel }}</p>
          <el-descriptions
            :column="2"
            border
            size="small"
          >
            <el-descriptions-item label="任务号">
              {{ lastResponse.job_no }}
            </el-descriptions-item>
            <el-descriptions-item label="状态">
              <el-tag :type="statusType(lastResponse)">
                {{ resultStatusLabel(lastResponse) }}
              </el-tag>
            </el-descriptions-item>
            <el-descriptions-item label="总数">
              {{ lastResponse.total }}
            </el-descriptions-item>
            <el-descriptions-item label="成功">
              {{ lastResponse.accepted ?? lastResponse.done_items ?? 0 }}
            </el-descriptions-item>
            <el-descriptions-item label="失败">
              {{ lastResponse.rejected ?? lastResponse.failed_items ?? 0 }}
            </el-descriptions-item>
            <el-descriptions-item label="异步">
              <el-tag
                type="info"
                size="small"
              >
                {{ lastResponse.sync ? t('knowledgeJourney.syncMode') : t('knowledgeJourney.backgroundMode') }}
              </el-tag>
            </el-descriptions-item>
          </el-descriptions>
          <p class="import-write-counts">
            {{ t('knowledgeJourney.writeCounts', { accepted: lastResponse.accepted ?? lastResponse.done_items ?? 0, failed: lastResponse.rejected ?? lastResponse.failed_items ?? 0 }) }}
          </p>
          <div
            v-if="lastResponse.document_ids && lastResponse.document_ids.length"
            style="margin-top: 12px"
          >
            <el-text size="small">
              {{ t('knowledgeJourney.documentIds') }}
            </el-text>
            <el-tag
              v-for="id in lastResponse.document_ids"
              :key="id"
              size="small"
              style="margin-left: 4px"
            >
              #{{ id }}
            </el-tag>
          </div>
          <el-alert
            v-if="lastResponse.errors && lastResponse.errors.length"
            type="error"
            :closable="false"
            style="margin-top: 12px"
          >
            <template #title>
              {{ t('knowledgeJourney.failedItems', { count: lastResponse.errors.length }) }}
            </template>
            <ul style="margin: 0; padding-left: 20px">
              <li
                v-for="(e, idx) in lastResponse.errors"
                :key="idx"
              >
                {{ publicFailure(e) }}
              </li>
            </ul>
          </el-alert>
        </el-card>
      </el-col>

      
      <el-col :span="10">
        <el-card>
          <template #header>
            <span>API Token</span>
          </template>
          <el-form label-width="80px">
            <el-form-item label="Token">
              <el-input
                :model-value="apiToken"
                type="password"
                autocomplete="new-password"
                placeholder="请先到「API Token 管理」创建"
                @update:model-value="updateToken"
              />
            </el-form-item>
            <el-form-item>
              <el-text
                size="small"
                type="info"
              >
                外部系统通过 <code>X-Knowledge-Token</code> Header 鉴权
              </el-text>
            </el-form-item>
          </el-form>
        </el-card>

        <el-card style="margin-top: 16px">
          <template #header>
            <div class="card-header">
              <span>历史任务</span>
              <el-button
                link
                :icon="Refresh"
                @click="refreshHistory"
              >
                刷新
              </el-button>
            </div>
          </template>
          <el-select
            v-model="jobFilterProduct"
            :placeholder="t('businessCopy.knowledge.filter')"
            clearable
            style="width: 100%; margin-bottom: 8px"
            @change="loadJobs"
          >
            <el-option
              v-for="p in productList"
              :key="p.id"
              :label="productOptionLabel(p)"
              :value="p.id"
            />
          </el-select>
          <el-table
            v-loading="jobsLoading"
            :data="jobs"
            max-height="380"
            size="small"
          >
            <el-table-column
              prop="job_no"
              label="任务号"
              width="160"
            />
            <el-table-column
              prop="source"
              label="来源"
              width="80"
            >
              <template #default="{ row }">
                <el-tag size="small">
                  {{ row.source }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column
              label="状态"
              width="90"
            >
              <template #default="{ row }">
                <el-tag
                  :type="statusType(row)"
                  size="small"
                >
                  {{ statusLabel(row) }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column
              prop="total_items"
              label="总数"
              width="60"
            />
            <el-table-column
              label="成功/失败"
              width="100"
            >
              <template #default="{ row }">
                <span style="color: #10B981">{{ row.done_items || 0 }}</span>
                /
                <span style="color: #EF4444">{{ row.failed_items || 0 }}</span>
              </template>
            </el-table-column>
            <el-table-column
              prop="created_at"
              label="时间"
              width="150"
            >
              <template #default="{ row }">
                {{ formatDate(row.created_at) }}
              </template>
            </el-table-column>
          </el-table>
        </el-card>
      </el-col>
    </el-row>
  </div>
</template>

<script setup>
import { ref, reactive, computed, onBeforeUnmount, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { useI18n } from 'vue-i18n'
import { Refresh, Document, Promotion } from '@element-plus/icons-vue'
import { knowledgeMerchantAPI } from '@/api/knowledgeMerchant'
import { ragProductConfigAPI } from '@/api/ragProductConfig'
import { EXTERNAL_IMPORT_SOURCES, findExternalImportSource } from '@/config/externalKnowledgeConnectors'
import { isUserReportedError } from '@/utils/errorReporting'
import { useUserStore } from '@/stores/user'

const { t } = useI18n()
const importing = ref(false)
const jobsLoading = ref(false)
const productList = ref([])
const apiToken = ref('')
const jobFilterProduct = ref('')
const jobs = ref([])
const lastResponse = ref(null)
const preview = ref(null)
const previewError = ref('')
const writeOutcomeUnknown = ref(false)
const writeRequestID = ref('')
const userStore = useUserStore()
const accountScope = computed(() => {
  const tenant = String(userStore.userInfo?.tenant_id ?? '').trim()
  const account = String(userStore.userInfo?.id ?? '').trim()
  if (!account || account === '0') return ''
  const scope = tenant && tenant !== '0' ? encodeURIComponent(tenant) : 'single'
  return `${scope}:${encodeURIComponent(account)}`
})
const receiptKey = computed(() => accountScope.value ? `knowledge-import:${accountScope.value}` : '')
const tokenKey = computed(() => accountScope.value ? `knowledge_merchant_token:${accountScope.value}` : '')
let accountVersion = 0
const importSources = EXTERNAL_IMPORT_SOURCES
const currentSource = computed(() => findExternalImportSource(form.source))

const form = reactive({
  source: 'custom',
  product_id: '',
  docId: '',
  itemsJson: ''
})

const testMode = ref(false)

const duplicatedProductNames = computed(() => {
  const seen = new Map()
  productList.value.forEach((p) => seen.set(p.name, (seen.get(p.name) || 0) + 1))
  return new Set([...seen.entries()].filter(([, n]) => n > 1).map(([name]) => name))
})
const productOptionLabel = (p) => (duplicatedProductNames.value.has(p.name) ? `${p.name}（${p.id}）` : p.name)

const previewInput = computed(() => form.source === 'custom' ? form.itemsJson : form.docId.trim())
const activePreview = computed(() => preview.value?.signature === `${form.source}:${previewInput.value}` ? preview.value : null)
const canSubmit = computed(() => Boolean(activePreview.value && form.product_id && apiToken.value.trim() && !importing.value && !writeOutcomeUnknown.value))

watch([() => form.source, () => form.itemsJson, () => form.docId], () => {
  preview.value = null
  previewError.value = ''
})

const updateToken = value => {
  apiToken.value = value
  if (!tokenKey.value) return
  try {
    if (value.trim()) sessionStorage.setItem(tokenKey.value, value)
    else sessionStorage.removeItem(tokenKey.value)
  } catch {
    ElMessage.error(t('knowledgeJourney.receiptUnavailable'))
  }
}

let productLoadVersion = 0
const loadProducts = async () => {
  const version = ++productLoadVersion
  try {
    const res = await ragProductConfigAPI.listProducts()
    if (version !== productLoadVersion) return
    productList.value = Array.isArray(res) ? res : res?.items || []
  } catch {
    if (version === productLoadVersion) productList.value = []
  }
}

const handleSourceChange = () => {
  form.docId = ''
  form.itemsJson = ''
  preview.value = null
  previewError.value = ''
}

const loadTemplate = () => {
  form.itemsJson = JSON.stringify([
    { title: t('knowledgeJourney.refundTitle'), content: t('knowledgeJourney.refundContent'), category: t('knowledgeJourney.afterSales'), tags: [t('knowledgeJourney.refundTag'), t('knowledgeJourney.afterSales')] },
    { title: t('knowledgeJourney.warrantyTitle'), content: t('knowledgeJourney.warrantyContent'), category: t('knowledgeJourney.afterSales'), tags: [t('knowledgeJourney.warrantyTag'), t('knowledgeJourney.afterSales')] }
  ], null, 2)
}

const validateItems = items => {
  if (!Array.isArray(items) || !items.length) return t('knowledgeJourney.nonEmptyArray')
  for (const [index, item] of items.entries()) {
    const line = index + 1
    if (!item || typeof item !== 'object' || Array.isArray(item)) return t('knowledgeJourney.itemObject', { line })
    if (typeof item.content !== 'string' || !item.content.trim()) return t('knowledgeJourney.itemContent', { line })
    for (const field of ['title', 'category', 'source']) {
      if (item[field] !== undefined && typeof item[field] !== 'string') return t('knowledgeJourney.itemString', { line, field })
    }
    if (item.tags !== undefined && (!Array.isArray(item.tags) || item.tags.some(tag => typeof tag !== 'string'))) {
      return t('knowledgeJourney.itemTags', { line })
    }
  }
  return ''
}

const createPreview = () => {
  preview.value = null
  previewError.value = ''
  if (currentSource.value?.docIdKey) {
    const documentId = form.docId.trim()
    if (!documentId) return
    preview.value = {
      kind: 'remote',
      signature: `${form.source}:${documentId}`,
      sourceLabel: currentSource.value.label,
      documentId
    }
    return
  }
  let items
  try {
    items = JSON.parse(form.itemsJson)
  } catch {
    previewError.value = t('knowledgeJourney.jsonSyntax')
    return
  }
  const validationError = validateItems(items)
  if (validationError) {
    previewError.value = validationError
    return
  }
  preview.value = {
    kind: 'json',
    signature: `${form.source}:${form.itemsJson}`,
    items: items.map((item, index) => ({
      ...item,
      title: item.title?.trim() || t('knowledgeJourney.generatedTitle', { number: index + 1 })
    }))
  }
}

const importRejectionCodes = new Map([
  [400, 'INVALID_PARAM_1001'],
  [401, 'UNAUTHORIZED_2001'],
  [403, 'FORBIDDEN_2002']
])

const hasReceipt = (response, requestID) => Boolean(
  typeof response?.job_no === 'string' && response.job_no.trim() &&
  (response.request_id === undefined || response.request_id === requestID) &&
  ['pending', 'running', 'completed', 'partial', 'failed', 'interrupted'].includes(response.status) &&
  (response.status !== 'completed' || [response.accepted ?? response.done_items, response.rejected ?? response.failed_items]
    .every(count => Number.isSafeInteger(count) && count >= 0))
)

const awaitingSyncResult = response => response.sync && ['pending', 'running'].includes(response.status)

const resolveReceipt = (key, requestID) => {
  try {
    if (sessionStorage.getItem(key) === requestID) sessionStorage.removeItem(key)
  } catch {
    if (key === receiptKey.value) writeOutcomeUnknown.value = true
    return
  }
  if (key !== receiptKey.value || requestID !== writeRequestID.value) return
  writeRequestID.value = ''
  writeOutcomeUnknown.value = false
}

const recoverReceipt = async () => {
  const version = accountVersion
  const key = receiptKey.value
  const requestID = writeRequestID.value
  if (!key || !requestID || !writeOutcomeUnknown.value || importing.value) return
  try {
    const history = await knowledgeMerchantAPI.listExternalJobs({ request_id: requestID, page: 1, page_size: 1 })
    if (version !== accountVersion || requestID !== writeRequestID.value || sessionStorage.getItem(key) !== requestID) return
    const job = history?.items?.[0]
    if (history?.items?.length !== 1 || job?.request_id !== requestID || !hasReceipt(job, requestID)) return
    const destination = productList.value.find(product => String(product.id) === String(job.product_id))
    lastResponse.value = {
      job_no: job.job_no,
      status: job.status,
      total: job.total_items,
      done_items: job.done_items,
      failed_items: job.failed_items,
      sourceLabel: findExternalImportSource(job.source).label,
      sync: !job.async,
      productName: destination?.name || t('knowledgeJourney.unknownProduct'),
      productId: job.product_id
    }
    preview.value = null
    if (!awaitingSyncResult(lastResponse.value)) resolveReceipt(key, requestID)
  } catch (error) {
    if (version === accountVersion && requestID === writeRequestID.value && !isUserReportedError(error)) ElMessage.error(t('knowledgeJourney.writeOutcomeUnknown'))
  }
}

const handleImport = async () => {
  if (!canSubmit.value || writeOutcomeUnknown.value) return
  const version = accountVersion
  const key = receiptKey.value
  const confirmedPreview = activePreview.value
  const token = apiToken.value
  const sourceLabel = currentSource.value.label
  const payload = { source: form.source, product_id: form.product_id, sync: testMode.value }
  if (currentSource.value?.docIdKey) payload[currentSource.value.docIdKey] = confirmedPreview.documentId
  else payload.items = JSON.parse(form.itemsJson)
  const destination = productList.value.find(product => String(product.id) === String(form.product_id))
  const count = activePreview.value.kind === 'json'
    ? t('knowledgeJourney.itemCount', { count: activePreview.value.items.length })
    : t('knowledgeJourney.remoteCountPending')
  const confirmation = t('knowledgeJourney.confirmWrite', {
    product: destination?.name || t('knowledgeJourney.unknownProduct'),
    id: form.product_id,
    count,
    source: currentSource.value.label,
    documentId: activePreview.value.documentId || t('knowledgeJourney.localJson'),
    mode: t(testMode.value ? 'knowledgeJourney.syncMode' : 'knowledgeJourney.backgroundMode')
  })
  importing.value = true
  try {
    await ElMessageBox.confirm(confirmation, t('knowledgeJourney.confirmTitle'), {
      type: 'warning',
      confirmButtonText: t('knowledgeJourney.confirmButton'),
      cancelButtonText: t('knowledgeJourney.cancel')
    })
  } catch {
    if (version === accountVersion) importing.value = false
    return
  }
  try {
    if (version !== accountVersion) return
    if (confirmedPreview !== activePreview.value || payload.product_id !== form.product_id || payload.sync !== testMode.value || token !== apiToken.value) {
      preview.value = null
      previewError.value = t('knowledgeJourney.changedDraft')
      return
    }
    if (!key) {
      ElMessage.error(t('knowledgeJourney.receiptUnavailable'))
      return
    }
    const requestID = typeof globalThis.crypto?.randomUUID === 'function'
      ? globalThis.crypto.randomUUID()
      : `external-${Date.now()}-${Math.random().toString(36).slice(2)}`
    try {
      const pending = sessionStorage.getItem(key)
      if (pending) {
        writeRequestID.value = pending
        writeOutcomeUnknown.value = true
        return
      }
      sessionStorage.setItem(key, requestID)
    } catch {
      ElMessage.error(t('knowledgeJourney.receiptUnavailable'))
      return
    }
    writeRequestID.value = requestID
    payload.request_id = requestID
    const response = await knowledgeMerchantAPI.externalImport(payload, token)
    if (version !== accountVersion || writeRequestID.value !== requestID) return
    const known = hasReceipt(response, requestID)
    lastResponse.value = {
      ...(known ? response : { status: 'unknown' }),
      sourceLabel,
      sync: payload.sync,
      productName: destination?.name || t('knowledgeJourney.unknownProduct'),
      productId: payload.product_id
    }
    if (confirmedPreview === activePreview.value) preview.value = null
    writeOutcomeUnknown.value = !known || awaitingSyncResult(lastResponse.value)
    if (!writeOutcomeUnknown.value) resolveReceipt(key, requestID)
    if (known && response.status === 'completed' && statusType(response) === 'success') {
      ElMessage.success(t('knowledgeJourney.writeSucceeded'))
    }
    await loadJobs()
  } catch (error) {
    const rejectionCode = importRejectionCodes.get(error?.response?.status)
    const rejected = rejectionCode && error.response.data?.code === rejectionCode
    if (rejected && payload.request_id) {
      resolveReceipt(key, payload.request_id)
      if (version === accountVersion && !isUserReportedError(error)) ElMessage.error(t('knowledgeJourney.checkSource'))
      return
    }
    if (version !== accountVersion || writeRequestID.value !== payload.request_id) return
    writeOutcomeUnknown.value = true
    if (!isUserReportedError(error)) ElMessage.error(t('knowledgeJourney.writeOutcomeUnknown'))
  } finally {
    if (version === accountVersion) importing.value = false
  }
}

let historyLoadVersion = 0
const loadJobs = async () => {
  const version = ++historyLoadVersion
  jobsLoading.value = true
  try {
    const res = await knowledgeMerchantAPI.listExternalJobs({
      product_id: jobFilterProduct.value,
      page: 1,
      page_size: 20
    })
    if (version === historyLoadVersion) jobs.value = res?.items || []
  } catch {
    if (version === historyLoadVersion) jobs.value = []
  } finally {
    if (version === historyLoadVersion) jobsLoading.value = false
  }
}

const refreshHistory = async () => {
  await Promise.all([loadJobs(), recoverReceipt()])
}

const restoreImportSession = key => {
  lastResponse.value = null
  apiToken.value = ''
  writeRequestID.value = ''
  try {
    if (key) {
      writeRequestID.value = sessionStorage.getItem(key) || ''
      apiToken.value = sessionStorage.getItem(tokenKey.value) || ''
    }
  } catch {
    ElMessage.error(t('knowledgeJourney.receiptUnavailable'))
  }
  writeOutcomeUnknown.value = Boolean(writeRequestID.value)
}

const invalidateImports = () => {
  accountVersion++
  historyLoadVersion++
  productLoadVersion++
}

onBeforeUnmount(invalidateImports)
watch(receiptKey, async key => {
  invalidateImports()
  const version = accountVersion
  restoreImportSession(key)
  importing.value = false
  jobsLoading.value = false
  preview.value = null
  previewError.value = ''
  productList.value = []
  form.product_id = ''
  form.docId = ''
  form.itemsJson = ''
  jobFilterProduct.value = ''
  jobs.value = []
  if (!key) return
  await Promise.all([loadProducts(), loadJobs()])
  if (version === accountVersion) await recoverReceipt()
}, { flush: 'sync', immediate: true })

const publicFailure = detail => {
  const line = typeof detail === 'string' && detail.match(/^第\s*(\d{1,8})\s*项/)
  return line ? t('knowledgeJourney.checkItem', { line: line[1] }) : t('knowledgeJourney.checkSource')
}
const statusType = result => {
  if (['failed', 'interrupted'].includes(result.status)) return 'danger'
  if (result.status !== 'completed') return 'warning'
  if (Number(result.rejected ?? result.failed_items) > 0) return Number(result.accepted ?? result.done_items) > 0 ? 'warning' : 'danger'
  return 'success'
}
const statusLabel = job => {
  if (job.status === 'partial') return t('knowledgeJourney.partialFailure')
  if (job.status === 'interrupted') return t('knowledgeJourney.interrupted')
  if (job.status === 'completed' && Number(job.failed_items || 0) > 0) {
    return Number(job.done_items || 0) > 0 ? t('knowledgeJourney.partialFailure') : t('knowledgeJourney.allFailed')
  }
  return ({ pending: '等待中', running: '处理中', completed: '已完成', failed: '失败' }[job.status] || job.status)
}
const resultStatusLabel = response => {
  if (awaitingSyncResult(response)) return t('knowledgeJourney.statusUnknown')
  if (response.status === 'pending' || response.status === 'running') return t('knowledgeJourney.backgroundAccepted')
  if (response.status === 'failed') return t('knowledgeJourney.allFailed')
  if (response.status === 'interrupted') return t('knowledgeJourney.interrupted')
  if (response.status === 'partial') return t('knowledgeJourney.partialFailure')
  if (response.status === 'completed') {
    const failed = Number(response.rejected ?? response.failed_items ?? 0)
    const accepted = Number(response.accepted ?? response.done_items ?? 0)
    if (failed && accepted) return t('knowledgeJourney.partialFailure')
    if (failed) return t('knowledgeJourney.allFailed')
    return t('knowledgeJourney.writeSucceeded')
  }
  return t('knowledgeJourney.statusUnknown')
}
const formatDate = value => value ? new Date(value).toLocaleString('zh-CN') : '-'

</script>

<style scoped lang="scss">
.source-hint {
  margin-top: 6px;
  font-size: 12px;
  line-height: 1.5;
  color: var(--el-text-color-secondary);
}

.external-import-page {
  padding: 0;
}

.card-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
}
</style>
