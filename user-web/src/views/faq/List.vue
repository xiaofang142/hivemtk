<template>
  <div class="faq-list-page">
    <el-card
      class="header-card"
      shadow="never"
    >
      <div class="header-content">
        <div>
          <h2>{{ t('faqAudit.title') }}</h2>
          <p class="subtitle">
            {{ t('faqAudit.subtitle') }}
          </p>
        </div>
        <div class="header-actions">
          <el-button
            :loading="loading"
            @click="refreshPage"
          >
            <el-icon><Refresh /></el-icon>
            {{ t('faqAudit.refresh') }}
          </el-button>
          <el-button @click="goTest">
            <el-icon><Aim /></el-icon>
            {{ t('faqAudit.matchTitle') }}
          </el-button>
          <el-button
            type="primary"
            @click="goCreate"
          >
            <el-icon><Plus /></el-icon>
            {{ t('faqAudit.create') }}
          </el-button>
        </div>
      </div>
    </el-card>

    <el-row
      v-if="stats"
      :gutter="20"
      class="stat-row"
    >
      <el-col :span="6">
        <el-card
          shadow="never"
          class="stat-card"
        >
          <div class="stat-label">
            {{ t('faqAudit.total') }}
          </div>
          <div class="stat-value">
            {{ stats.total }}
          </div>
        </el-card>
      </el-col>
      <el-col :span="6">
        <el-card
          shadow="never"
          class="stat-card"
        >
          <div class="stat-label">
            {{ t('faqAudit.enabled') }}
          </div>
          <div class="stat-value text-success">
            {{ stats.enabled }}
          </div>
        </el-card>
      </el-col>
      <el-col :span="6">
        <el-card
          shadow="never"
          class="stat-card"
        >
          <div class="stat-label">
            {{ t('faqAudit.enableRate') }}
          </div>
          <div class="stat-value text-primary">
            {{ enableRate }}
          </div>
        </el-card>
      </el-col>
      <el-col :span="6">
        <el-card
          shadow="never"
          class="stat-card"
        >
          <div class="stat-label">
            {{ t('faqAudit.currentPageCategoryCount') }}
          </div>
          <div class="stat-value text-info">
            {{ categoryCount }}
          </div>
        </el-card>
      </el-col>
    </el-row>

    <el-card
      shadow="never"
      class="filter-card"
    >
      <el-form
        :inline="true"
        :model="filter"
        @submit.prevent
      >
        <el-form-item :label="t('faqAudit.keyword')">
          <el-input
            v-model="filter.keyword"
            :placeholder="t('faqAudit.searchQuestionAnswer')"
            clearable
            style="width: 240px"
            @keyup.enter="onSearch"
            @clear="onSearch"
          />
        </el-form-item>
        <el-form-item :label="t('faqAudit.category')">
          <el-input
            v-model="filter.category"
            :placeholder="t('faqAudit.searchCategory')"
            clearable
            style="width: 160px"
            @keyup.enter="onSearch"
            @clear="onSearch"
          />
        </el-form-item>
        <el-form-item :label="t('faqAudit.intent')">
          <el-input
            v-model="filter.intent"
            :placeholder="t('faqAudit.searchIntent')"
            clearable
            style="width: 160px"
            @keyup.enter="onSearch"
            @clear="onSearch"
          />
        </el-form-item>
        <el-form-item :label="t('faqAudit.status')">
          <el-select
            v-model="filter.enabled"
            :placeholder="t('faqAudit.allStatuses')"
            clearable
            style="width: 130px"
            @change="onSearch"
          >
            <el-option
              :label="t('faqAudit.enabled')"
              :value="true"
            />
            <el-option
              :label="t('faqAudit.disabled')"
              :value="false"
            />
          </el-select>
        </el-form-item>
        <el-form-item>
          <el-button
            type="primary"
            @click="onSearch"
          >
            <el-icon><Search /></el-icon>
            {{ t('faqAudit.search') }}
          </el-button>
          <el-button @click="resetFilter">
            {{ t('faqAudit.reset') }}
          </el-button>
        </el-form-item>
      </el-form>
    </el-card>

    <el-card shadow="never">
      <el-alert
        v-if="listFailed"
        type="error"
        :closable="false"
        :title="t('faqAudit.listLoadFailed')"
      >
        <el-button @click="loadList">
          {{ t('faqAudit.retry') }}
        </el-button>
      </el-alert>
      <el-table
        v-else
        v-loading="loading"
        :data="list"
        stripe
        border
      >
        <el-table-column
          prop="id"
          label="ID"
          width="70"
          align="center"
        />
        <el-table-column
          :label="t('faqAudit.question')"
          min-width="280"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            <div class="question-text">
              {{ row.question }}
            </div>
            <div
              v-if="row.keywords && row.keywords.length"
              class="keyword-list"
            >
              <el-tag
                v-for="k in row.keywords.slice(0, 5)"
                :key="k"
                size="small"
                type="info"
                effect="plain"
                class="keyword-tag"
              >
                {{ k }}
              </el-tag>
              <span
                v-if="row.keywords.length > 5"
                class="keyword-more"
              >+{{ row.keywords.length - 5 }}</span>
            </div>
          </template>
        </el-table-column>
        <el-table-column
          :label="t('faqAudit.answerPreview')"
          min-width="220"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            {{ truncate(row.answer, 80) }}
          </template>
        </el-table-column>
        <el-table-column
          :label="t('faqAudit.agentOwnership')"
          width="180"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            <el-tag
              v-if="getAgentName(row.agent_id)"
              size="small"
              type="success"
              effect="plain"
            >
              {{ getAgentName(row.agent_id) }}
            </el-tag>
            <span
              v-else
              class="text-muted"
            >{{ getAgentStatus(row.agent_id) }}</span>
          </template>
        </el-table-column>
        <el-table-column
          :label="t('faqAudit.category')"
          width="120"
          align="center"
        >
          <template #default="{ row }">
            <el-tag
              v-if="row.category"
              size="small"
              type="info"
            >
              {{ row.category }}
            </el-tag>
            <span v-else>-</span>
          </template>
        </el-table-column>
        <el-table-column
          :label="t('faqAudit.intent')"
          width="120"
          align="center"
        >
          <template #default="{ row }">
            <el-tag
              v-if="row.intent"
              size="small"
              type="warning"
            >
              {{ row.intent }}
            </el-tag>
            <span v-else>-</span>
          </template>
        </el-table-column>
        <el-table-column
          :label="t('faqAudit.confidence')"
          width="100"
          align="center"
        >
          <template #default="{ row }">
            <el-progress
              :percentage="Math.min(100, Math.round((row.confidence || 0) * 100))"
              :stroke-width="10"
              :show-text="true"
              :color="getConfColor(row.confidence)"
              style="width: 80px"
            />
          </template>
        </el-table-column>
        <el-table-column
          :label="t('faqAudit.hitCount')"
          width="100"
          align="center"
        >
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="row.hit_count > 0 ? 'success' : 'info'"
            >
              {{ row.hit_count || 0 }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          :label="t('faqAudit.status')"
          width="90"
          align="center"
        >
          <template #default="{ row }">
            <el-switch
              :model-value="row.enabled !== false"
              :loading="row._toggling"
              @change="(v) => onToggle(row, v)"
            />
          </template>
        </el-table-column>
        <el-table-column
          :label="t('faqAudit.updatedAt')"
          width="160"
        >
          <template #default="{ row }">
            {{ fmtTime(row.updated_at) }}
          </template>
        </el-table-column>
        <el-table-column
          :label="t('faqAudit.actions')"
          width="180"
          fixed="right"
        >
          <template #default="{ row }">
            <el-button
              link
              type="primary"
              size="small"
              @click="goEdit(row)"
            >
              {{ t('faqAudit.edit') }}
            </el-button>
            <el-button
              link
              type="primary"
              size="small"
              :disabled="loading || agentOptionsLoading || !isAgentAvailable(row.agent_id)"
              :title="getRowTestDisabledReason(row.agent_id)"
              @click="onTestOne(row)"
            >
              {{ t('faqAudit.testRow') }}
            </el-button>
            <el-button
              link
              type="danger"
              size="small"
              @click="onDelete(row)"
            >
              {{ t('faqAudit.delete') }}
            </el-button>
          </template>
        </el-table-column>
        <template #empty>
          <el-empty :description="t('faqAudit.noFaq')" />
        </template>
      </el-table>

      <div
        v-if="!listFailed"
        class="pagination-wrap"
      >
        <el-pagination
          v-model:current-page="page"
          v-model:page-size="pageSize"
          :total="total"
          :page-sizes="[10, 20, 50, 100]"
          layout="total, sizes, prev, pager, next, jumper"
          @size-change="loadList"
          @current-change="loadList"
        />
      </div>
    </el-card>

    <el-dialog
      :model-value="testDialogVisible"
      :title="t('faqAudit.matchTitle')"
      width="640px"
      top="6vh"
      @close="closeTestDialog"
    >
      <el-alert
        v-if="agentOptionsFailed"
        class="test-feedback"
        type="error"
        :closable="false"
        :title="t('faqAudit.agentLoadFailed')"
      >
        <el-button @click="loadAgentOptions">
          {{ t('faqAudit.retry') }}
        </el-button>
      </el-alert>
      <el-form
        :model="testForm"
        :label-width="t('faqAudit.matchLabelWidth')"
      >
        <el-form-item :label="t('faqAudit.agent')">
          <el-select
            v-model="testForm.agent_id"
            filterable
            clearable
            :disabled="rowTestMode"
            :placeholder="t('faqAudit.selectAgent')"
            style="width: 100%"
            @change="invalidateTest"
          >
            <el-option
              v-if="rowTestMode && testForm.agent_id && !isAgentAvailable(testForm.agent_id)"
              :label="getAgentStatus(testForm.agent_id)"
              :value="testForm.agent_id"
              disabled
            />
            <el-option
              v-for="a in agentOptions"
              :key="a.id"
              :label="a.name || a.agent_name || t('faqAudit.agentFallback', { id: a.id })"
              :value="a.id"
            />
          </el-select>
        </el-form-item>
        <el-form-item :label="t('faqAudit.testQuestion')">
          <el-input
            v-model="testForm.msg"
            type="textarea"
            :rows="2"
            :placeholder="t('faqAudit.enterTestQuestion')"
            @input="invalidateTest"
          />
        </el-form-item>
        <el-form-item>
          <el-button
            type="primary"
            :loading="testLoading"
            :disabled="agentOptionsLoading || agentOptionsFailed"
            @click="runTest()"
          >
            <el-icon><Aim /></el-icon>
            {{ t('faqAudit.runMatch') }}
          </el-button>
        </el-form-item>
      </el-form>
      <template v-if="testOutcome === 'success' && testResult.length">
        <el-divider content-position="left">
          {{ t('faqAudit.matchResults') }}
        </el-divider>
        <el-table
          :data="testResult"
          stripe
          size="small"
          border
        >
          <el-table-column
            type="index"
            :label="t('faqAudit.rank')"
            width="70"
            align="center"
          />
          <el-table-column
            :label="t('faqAudit.question')"
            min-width="200"
            show-overflow-tooltip
          >
            <template #default="{ row }">
              {{ row.entry?.question || t('faqAudit.notProvided') }}
            </template>
          </el-table-column>
          <el-table-column
            :label="t('faqAudit.confidence')"
            width="100"
            align="center"
          >
            <template #default="{ row }">
              <el-tag
                :type="getMatchTagType(row.score)"
                size="small"
              >
                {{ formatScore(row.score) }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column
            :label="t('faqAudit.matchType')"
            width="120"
            align="center"
          >
            <template #default="{ row }">
              <el-tag
                size="small"
                type="info"
              >
                {{ row.match_type || '-' }}
              </el-tag>
            </template>
          </el-table-column>
        </el-table>
      </template>
      <el-alert
        v-else-if="testOutcome === 'error'"
        class="test-feedback"
        type="error"
        :closable="false"
        :title="testError"
      >
        <el-button
          v-if="agentOptionsFailed || (testForm.msg.trim() && isAgentAvailable(testForm.agent_id))"
          @click="agentOptionsFailed ? loadAgentOptions(true) : runTest()"
        >
          {{ t('faqAudit.retry') }}
        </el-button>
      </el-alert>
      <el-alert
        v-else-if="testOutcome === 'unavailable'"
        class="test-feedback"
        type="warning"
        :closable="false"
        :title="testError"
      >
        <el-button @click="loadAgentOptions(true)">
          {{ t('faqAudit.retry') }}
        </el-button>
      </el-alert>
      <el-empty
        v-else-if="testOutcome === 'success' && !testResult.length"
        :description="t('faqAudit.noMatch')"
        :image-size="60"
      />
    </el-dialog>
  </div>
</template>

<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Refresh, Plus, Search, Aim } from '@element-plus/icons-vue'
import { faqApi } from '@/api/faq'
import { listEnabledAgents } from '@/api/aiAgent'
import { filterGeneralAiAgents } from '@/constants/aiAgentType'
import { isUserReportedError } from '@/utils/errorReporting'
import { fmtTime } from '@/utils/time'

const router = useRouter()
const route = useRoute()

const loading = ref(false)
const listFailed = ref(false)
const listRequest = ref(0)
const list = ref([])
const total = ref(0)
const page = ref(1)
const pageSize = ref(20)
const stats = ref(null)
const statsRequest = ref(0)
const { t } = useI18n()
const filter = ref({
  keyword: '',
  category: '',
  intent: '',
  enabled: ''
})

const enableRate = computed(() => {
  if (!stats.value?.total) return `0${t('faqAudit.percent')}`
  return `${Math.round((stats.value.enabled / stats.value.total) * 100)}${t('faqAudit.percent')}`
})

const categoryCount = computed(() => {
  const set = new Set()
  list.value.forEach((it) => { if (it.category) set.add(it.category) })
  return set.size
})

const testDialogVisible = ref(false);
const testLoading = ref(false)
const testOutcome = ref('idle')
const testError = ref('')
const rowTestMode = ref(false)
const matchRequest = ref(0)
const agentOptionsLoading = ref(false)
const agentOptionsFailed = ref(false)
const agentRequest = ref(0)
let agentOptionsPromise
const testForm = reactive({ msg: '', agent_id: null })
const agentOptions = ref([])
const testResult = ref([])
const testSession = ref(0)

const truncate = (text, len) => {
  if (!text) return '-'
  return text.length > len ? text.slice(0, len) + '...' : text
};

const getConfColor = (c) => {
  if (c >= 0.8) return '#67c23a'
  if (c >= 0.6) return '#e6a23c'
  return '#f56c6c'
}

const getMatchTagType = (s) => {
  if (s >= 0.8) return 'success'
  if (s >= 0.6) return 'warning'
  return 'info'
}

const formatScore = (score) => `${Math.round(Math.max(0, Math.min(1, Number(score) || 0)) * 100)}%`

const getAgent = (agentId) => agentOptions.value.find(agent => Number(agent.id) === Number(agentId))

const getAgentName = (agentId) => {
  const agent = getAgent(agentId)
  if (!agent) return ''
  return agent.name || agent.agent_name || t('faqAudit.agentFallback', { id: agent.id })
}

const getAgentStatus = (agentId) => {
  if (!agentId) return t('faqAudit.unowned')
  if (agentOptionsLoading.value) return t('faqAudit.agentLoading')
  if (agentOptionsFailed.value) return t('faqAudit.agentLoadFailed')
  return t('faqAudit.agentUnavailable', { id: agentId })
}

const isAgentAvailable = (agentId) => Boolean(agentId && getAgent(agentId))

const getRowTestDisabledReason = (agentId) => {
  if (!agentId) return t('faqAudit.rowTestUnavailableUnowned')
  if (agentOptionsLoading.value) return t('faqAudit.agentLoading')
  if (agentOptionsFailed.value) return t('faqAudit.agentLoadFailed')
  if (!isAgentAvailable(agentId)) return t('faqAudit.rowTestUnavailable', { id: agentId })
  return ''
}

const loadList = async () => {
  const requestId = ++listRequest.value
  loading.value = true
  listFailed.value = false
  try {
    const params = {
      page: page.value,
      page_size: pageSize.value
    }
    if (filter.value.keyword) params.keyword = filter.value.keyword
    if (filter.value.category) params.category = filter.value.category
    if (filter.value.intent) params.intent = filter.value.intent
    if (filter.value.enabled !== '' && filter.value.enabled !== null) {
      params.enabled = filter.value.enabled
    }
    const res = await faqApi.list(params)
    if (requestId !== listRequest.value) return
    if (!Array.isArray(res?.list) || !Number.isSafeInteger(Number(res.total)) || Number(res.total) < 0) {
      throw new TypeError('Invalid FAQ list response')
    }
    list.value = res.list
    total.value = Number(res.total)
  } catch {
    if (requestId !== listRequest.value) return
    list.value = []
    total.value = 0
    listFailed.value = true
  } finally {
    if (requestId === listRequest.value) loading.value = false
  }
}

const loadStats = async () => {
  const requestId = ++statsRequest.value
  try {
    const res = await faqApi.stats()
    if (requestId !== statsRequest.value) return
    const totalCount = Number(res?.total)
    const enabledCount = Number(res?.enabled)
    if (!Number.isSafeInteger(totalCount) || totalCount < 0 || !Number.isSafeInteger(enabledCount) || enabledCount < 0) {
      throw new TypeError('Invalid FAQ statistics response')
    }
    stats.value = { total: totalCount, enabled: enabledCount }
  } catch {
    if (requestId === statsRequest.value) stats.value = null
  }
}

const refreshPage = async () => Promise.all([loadList(), loadStats(), loadAgentOptions(true)])

const onSearch = () => {
  page.value = 1
  loadList()
}

const resetFilter = () => {
  filter.value = {
    keyword: '',
    category: '',
    intent: '',
    enabled: ''
  }
  page.value = 1
  loadList()
}

const goCreate = () => {
  router.push('/faq/editor')
};

const goEdit = (row) => {
  router.push(`/faq/editor/${row.id}`)
}

const goTest = () => {
  ++testSession.value
  rowTestMode.value = false
  testResult.value = []
  testOutcome.value = 'idle'
  testError.value = ''
  testForm.msg = ''
  testDialogVisible.value = true
  loadAgentOptions(true)
}

const loadAgentOptions = async (force = false) => {
  if (agentOptionsPromise) return agentOptionsPromise
  if (!force && agentOptions.value.length) return agentOptions.value
  const requestId = ++agentRequest.value
  agentOptionsLoading.value = true
  agentOptionsFailed.value = false
  agentOptionsPromise = (async () => {
    try {
      const res = await listEnabledAgents()
      const options = filterGeneralAiAgents(Array.isArray(res) ? res : (res?.list || []))
      if (requestId !== agentRequest.value) return agentOptions.value
      agentOptions.value = options
      if (!rowTestMode.value && !isAgentAvailable(testForm.agent_id) && options.length) {
        testForm.agent_id = options[0].id
      }
      return options
    } catch {
      if (requestId !== agentRequest.value) return agentOptions.value
      agentOptions.value = []
      agentOptionsFailed.value = true
      return []
    } finally {
      if (requestId === agentRequest.value) agentOptionsLoading.value = false
    }
  })()
  try {
    return await agentOptionsPromise
  } finally {
    agentOptionsPromise = null
  }
}

const onToggle = async (row, v) => {
  row._toggling = true
  try {
    await faqApi.toggle(row.id, v)
    ElMessage.success(v ? t('faqAudit.enabled') : t('faqAudit.disabled'))
    await refreshPage()
  } catch (error) {
    if (!isUserReportedError(error)) ElMessage.error(t('faqAudit.toggleFailed'))
  } finally {
    row._toggling = false
  }
};

const onDelete = (row) => {
  ElMessageBox.confirm(t('faqAudit.deleteConfirm', { question: truncate(row.question, 30) }), t('faqAudit.deleteTitle'), {
    type: 'warning',
    confirmButtonText: t('faqAudit.confirmDelete'),
    cancelButtonText: t('faqAudit.cancel')
  }).then(async () => {
    try {
      await faqApi.remove(row.id)
      ElMessage.success(t('faqAudit.deleteSuccess'))
      await refreshPage()
    } catch (error) {
      if (!isUserReportedError(error)) ElMessage.error(t('faqAudit.deleteFailed'))
    }
  }).catch(() => {})
};

const onTestOne = (row) => {
  ++testSession.value
  const sessionId = testSession.value
  const requestedQuestion = row.question || ''
  const requestedAgentId = row.agent_id || null
  rowTestMode.value = true
  testForm.msg = requestedQuestion
  testForm.agent_id = requestedAgentId
  testOutcome.value = 'idle'
  testError.value = ''
  testResult.value = []
  testDialogVisible.value = true
  loadAgentOptions(true).then((options) => {
    if (sessionId !== testSession.value || !testDialogVisible.value) return
    if (testForm.msg !== requestedQuestion || Number(testForm.agent_id || 0) !== Number(requestedAgentId || 0)) return
    if (agentOptionsFailed.value) {
      testOutcome.value = 'error'
      testError.value = t('faqAudit.agentLoadFailed')
      return
    }
    if (!testForm.agent_id || !options.some(agent => Number(agent.id) === Number(testForm.agent_id))) {
      testOutcome.value = 'unavailable'
      testError.value = testForm.agent_id
        ? t('faqAudit.rowTestUnavailable', { id: testForm.agent_id })
        : t('faqAudit.rowTestUnavailableUnowned')
      return
    }
    runTest(sessionId)
  })
}

const invalidateTest = () => {
  ++matchRequest.value
  testLoading.value = false
  testResult.value = []
  testOutcome.value = 'idle'
  testError.value = ''
}

const closeTestDialog = () => {
  testDialogVisible.value = false
  ++testSession.value
  invalidateTest()
}

const runTest = async (sessionId = testSession.value) => {
  const msg = testForm.msg.trim()
  const agentId = Number(testForm.agent_id)
  if (!msg) {
    testOutcome.value = 'error'
    testError.value = t('faqAudit.enterTestQuestion')
    return
  }
  if (!Number.isSafeInteger(agentId) || agentId <= 0) {
    testOutcome.value = 'unavailable'
    testError.value = t('faqAudit.selectAgent')
    return
  }
  if (!isAgentAvailable(agentId)) {
    testOutcome.value = 'unavailable'
    testError.value = t('faqAudit.agentUnavailable', { id: agentId })
    return
  }
  const requestId = ++matchRequest.value
  testLoading.value = true
  testOutcome.value = 'idle'
  testError.value = ''
  testResult.value = []
  try {
    const res = await faqApi.match({ msg, top_k: 5, agent_id: agentId })
    if (requestId !== matchRequest.value || sessionId !== testSession.value) return
    if (res !== null && !Array.isArray(res)) throw new TypeError('Invalid FAQ match response')
    testResult.value = res || []
    testOutcome.value = 'success'
  } catch {
    if (requestId !== matchRequest.value || sessionId !== testSession.value) return
    testResult.value = []
    testOutcome.value = 'error'
    testError.value = t('faqAudit.matchFailed')
  } finally {
    if (requestId === matchRequest.value && sessionId === testSession.value) testLoading.value = false
  }
}

onMounted(() => {
  loadAgentOptions()
  refreshPage()
  if (route.query.match === '1') {
    testDialogVisible.value = true
    const query = { ...route.query }
    delete query.match
    router.replace({ path: route.path, query, hash: route.hash })
  }
})
</script>

<style scoped>
.faq-list-page {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.header-card :deep(.el-card__body) {
  padding: 18px 24px;
}

.header-content {
  display: flex;
  justify-content: space-between;
  align-items: flex-end;
}

.header-content h2 {
  margin: 0 0 4px 0;
  font-size: 20px;
  font-weight: 600;
}

.subtitle {
  margin: 0;
  color: var(--el-text-color-secondary);
  font-size: 13px;
}

.header-actions {
  display: flex;
  gap: 8px;
}

.stat-row .stat-card :deep(.el-card__body) {
  text-align: center;
  padding: 16px;
}

.stat-label {
  color: var(--el-text-color-secondary);
  font-size: 13px;
  margin-bottom: 6px;
}

.stat-value {
  font-size: 24px;
  font-weight: 600;
  color: var(--el-text-color-primary);
}

.text-success { color: var(--el-color-success); }
.text-primary { color: var(--el-color-primary); }
.text-info { color: var(--el-color-info); }
.text-muted { color: #c0c4cc; font-size: 12px; }

.filter-card :deep(.el-card__body) {
  padding: 16px 20px 0 20px;
}

.question-text {
  font-weight: 500;
  margin-bottom: 4px;
  color: var(--el-text-color-primary);
}

.keyword-list {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
  margin-top: 4px;
}

.keyword-tag {
  font-size: 11px;
}

.keyword-more {
  color: var(--el-text-color-secondary);
  font-size: 11px;
  margin-left: 4px;
}

.pagination-wrap {
  margin-top: 16px;
  display: flex;
  justify-content: flex-end;
}
</style>
