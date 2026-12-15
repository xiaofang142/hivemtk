<template>
  <div class="reviews-page">
    <el-card
      shadow="never"
      class="head-card"
    >
      <div class="page-head">
        <div>
          <h2 class="page-title">
            质量复核
          </h2>
          <p class="page-sub">
            隔离故障复核与随机抽检样本，查看抽样指标并提交复核结论。
          </p>
        </div>
        <div class="head-actions">
          <el-button @click="goJourney">
            消息旅程监测
          </el-button>
          <el-button
            :loading="loading"
            @click="refresh"
          >
            刷新
          </el-button>
        </div>
      </div>
    </el-card>

    <el-card
      shadow="never"
      class="mb12"
    >
      <template #header>
        <span>抽样指标（quality.metrics）</span>
      </template>
      <el-table
        :data="metricRows"
        size="small"
        border
        empty-text="暂无抽样指标（缺证或窗口内无分母）"
      >
        <el-table-column
          prop="name"
          label="指标"
          min-width="220"
        />
        <el-table-column
          label="分子/分母"
          width="130"
        >
          <template #default="{ row }">
            {{ row.numerator }} / {{ row.denominator }}
          </template>
        </el-table-column>
        <el-table-column
          label="比例"
          width="100"
        >
          <template #default="{ row }">
            {{ formatRate(row.rate_pct) }}
          </template>
        </el-table-column>
        <el-table-column
          prop="pending"
          label="待处理"
          width="80"
        />
        <el-table-column
          prop="not_due"
          label="未到期"
          width="80"
        />
        <el-table-column
          prop="unknown"
          label="无法判定"
          width="90"
        />
        <el-table-column
          label="状态"
          width="100"
        >
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="metricStatusType(row.status)"
            >
              {{ metricStatusLabel(row.status) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          label="统计时间"
          min-width="160"
        >
          <template #default="{ row }">
            {{ formatDateTime(row.as_of) }}
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-card shadow="never">
      <template #header>
        <div class="list-head">
          <span>复核列表</span>
          <div class="filters">
            <el-select
              v-model="filters.kind"
              style="width: 130px"
              @change="reload"
            >
              <el-option
                label="随机样本"
                value="sample"
              />
              <el-option
                label="故障复核"
                value="failure"
              />
            </el-select>
            <el-select
              v-model="filters.module"
              clearable
              placeholder="模块"
              style="width: 120px"
              @change="reload"
            >
              <el-option
                label="客服"
                value="reply"
              />
              <el-option
                label="线索"
                value="lead"
              />
              <el-option
                label="画像"
                value="profile"
              />
            </el-select>
            <el-select
              v-model="filters.status"
              clearable
              placeholder="状态"
              style="width: 140px"
              @change="reload"
            >
              <el-option
                label="待复核"
                value="pending"
              />
              <el-option
                label="等待第二人"
                value="awaiting_second"
              />
              <el-option
                label="冲突"
                value="conflict"
              />
              <el-option
                label="已解决"
                value="resolved"
              />
            </el-select>
            <el-input
              v-model="filters.account_id"
              placeholder="账号 ID"
              clearable
              style="width: 110px"
              @keyup.enter="reload"
            />
            <el-input
              v-model="filters.reason"
              placeholder="原因码"
              clearable
              style="width: 150px"
              @keyup.enter="reload"
            />
            <el-button
              type="primary"
              :loading="loading"
              @click="reload"
            >
              查询
            </el-button>
          </div>
        </div>
      </template>

      <div class="summary">
        共 {{ total }} 条，当前显示 {{ items.length }} 条
      </div>
      <el-table
        :data="items"
        size="small"
        border
        empty-text="暂无复核记录"
      >
        <el-table-column
          prop="id"
          label="ID"
          width="80"
        />
        <el-table-column
          label="类型"
          width="100"
        >
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="row.kind === 'failure' ? 'danger' : 'primary'"
            >
              {{ row.kind === 'failure' ? '故障复核' : '随机样本' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          label="模块"
          width="90"
        >
          <template #default="{ row }">
            {{ moduleLabel(row.module) }}
          </template>
        </el-table-column>
        <el-table-column
          prop="account_id"
          label="账号"
          width="80"
        />
        <el-table-column
          label="状态"
          width="110"
        >
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="statusTagType(row.status)"
            >
              {{ statusLabel(row.status) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          label="对象 / 原因"
          min-width="260"
        >
          <template #default="{ row }">
            <template v-if="row.kind === 'failure'">
              <div>{{ row.work_type }} / {{ row.work_id }}</div>
              <div class="sub-text">
                {{ row.reason_code }}<span v-if="row.reason"> · {{ row.reason }}</span>
              </div>
            </template>
            <template v-else>
              <div>{{ row.layer }} / {{ row.object_type }} / {{ row.object_id }}</div>
              <div class="sub-text">
                有效结论：{{ verdictLabel(row.effective_verdict?.verdict) }}
              </div>
            </template>
          </template>
        </el-table-column>
        <el-table-column
          label="修订"
          width="80"
        >
          <template #default="{ row }">
            {{ row.verdicts?.length || 0 }}
          </template>
        </el-table-column>
        <el-table-column
          label="时间"
          min-width="160"
        >
          <template #default="{ row }">
            {{ formatDateTime(row.created_at) }}
          </template>
        </el-table-column>
        <el-table-column
          label="操作"
          width="130"
          fixed="right"
        >
          <template #default="{ row }">
            <el-button
              v-if="row.kind === 'sample'"
              type="primary"
              link
              @click="openVerdict(row)"
            >
              提交复核结论
            </el-button>
            <span
              v-else
              class="sub-text"
            >
              待复核
            </span>
          </template>
        </el-table-column>
      </el-table>
      <div
        v-if="hasMore"
        class="load-more"
      >
        <el-button
          :loading="loading"
          @click="loadMore"
        >
          加载更多
        </el-button>
      </div>
    </el-card>

    <el-dialog
      v-model="verdictVisible"
      title="提交复核结论"
      width="520px"
      destroy-on-close
    >
      <el-form
        label-width="110px"
      >
        <el-form-item label="样本 ID">
          <span>{{ verdictForm.review_id }}</span>
        </el-form-item>
        <el-form-item label="复核轮次">
          <el-select
            v-model="verdictForm.round"
            style="width: 100%"
          >
            <el-option
              :value="1"
              label="首轮"
            />
            <el-option
              :value="2"
              label="第二轮独立复判"
            />
            <el-option
              :value="3"
              label="第三轮裁决"
            />
          </el-select>
        </el-form-item>
        <el-form-item label="样本版本">
          <el-input-number
            v-model="verdictForm.expected_version"
            :min="1"
            style="width: 100%"
          />
        </el-form-item>
        <el-form-item label="复核结论">
          <el-select
            v-model="verdictForm.verdict"
            style="width: 100%"
          >
            <el-option
              label="通过"
              value="pass"
            />
            <el-option
              label="不通过"
              value="fail"
            />
            <el-option
              label="证据不足"
              value="insufficient"
            />
            <el-option
              label="不适用"
              value="not_applicable"
            />
          </el-select>
        </el-form-item>
        <el-form-item label="原因码">
          <el-input
            v-model="verdictForm.reason_code"
            placeholder="例如 accurate / wrong / missing_evidence"
          />
        </el-form-item>
        <el-form-item label="证据引用">
          <el-input
            v-model="verdictForm.evidence_refs"
            placeholder="多个引用用英文逗号分隔"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="verdictVisible = false">
          取消
        </el-button>
        <el-button
          type="primary"
          :loading="submitting"
          @click="submitVerdict"
        >
          提交
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { getAgentQualityReviews, submitAgentQualityVerdict } from '@/api/agentQuality'
import { getMessageJourney } from '@/api/messageJourney'

const router = useRouter()
const loading = ref(false)
const submitting = ref(false)
const metrics = ref({})
const items = ref([])
const total = ref(0)
const nextCursor = ref(0)
const verdictVisible = ref(false)
const filters = reactive({
  kind: 'failure',
  module: '',
  status: '',
  account_id: '',
  reason: ''
})
const verdictForm = reactive({
  review_id: 0,
  round: 1,
  expected_version: 1,
  verdict: 'pass',
  reason_code: '',
  evidence_refs: ''
})

const metricRows = computed(() => Object.entries(metrics.value || {}).map(([name, metric]) => ({
  name,
  numerator: metric?.numerator ?? 0,
  denominator: metric?.denominator ?? 0,
  rate_pct: metric?.rate_pct,
  pending: metric?.pending ?? 0,
  not_due: metric?.not_due ?? 0,
  unknown: metric?.unknown ?? 0,
  status: metric?.status || 'insufficient',
  as_of: metric?.as_of
})))

const hasMore = computed(() => nextCursor.value > 0 && items.value.length < total.value)

function payloadOf(res) {
  const body = res?.data ?? res
  return body?.data ?? body
}

function moduleLabel(module) {
  return { reply: '客服', lead: '线索', profile: '画像' }[module] || module || '—'
}

function statusLabel(status) {
  return {
    pending: '待复核',
    awaiting_second: '等待第二人',
    conflict: '冲突',
    resolved: '已解决'
  }[status] || status || '—'
}

function statusTagType(status) {
  return {
    pending: 'warning',
    awaiting_second: 'warning',
    conflict: 'danger',
    resolved: 'success'
  }[status] || 'info'
}

function verdictLabel(verdict) {
  return {
    pass: '通过',
    fail: '不通过',
    insufficient: '证据不足',
    not_applicable: '不适用'
  }[verdict] || '未复核'
}

function metricStatusLabel(status) {
  return {
    pass: '通过',
    fail: '失败',
    insufficient: '缺证',
    baseline: '基线'
  }[status] || status || '缺证'
}

function metricStatusType(status) {
  return {
    pass: 'success',
    fail: 'danger',
    insufficient: 'warning',
    baseline: 'info'
  }[status] || 'info'
}

function formatRate(rate) {
  if (rate === null || rate === undefined || Number.isNaN(Number(rate))) return '缺证'
  return `${Number(rate).toFixed(2)}%`
}

function formatDateTime(value) {
  if (!value) return '—'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return String(value)
  const pad = (n) => String(n).padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`
}

function queryParams(cursor) {
  const params = { kind: filters.kind, limit: 20 }
  if (filters.module) params.module = filters.module
  if (filters.status) params.status = filters.status
  if (filters.account_id) params.account_id = filters.account_id
  if (filters.reason) params.reason = filters.reason
  if (cursor) params.cursor = cursor
  return params
}

async function loadMetrics() {
  try {
    const res = await getMessageJourney({ hours: 168 })
    const payload = payloadOf(res)
    metrics.value = payload?.quality?.metrics || {}
  } catch (e) {
    ElMessage.error(e?.message || '加载抽样指标失败')
  }
}

async function loadReviews(cursor = 0, append = false) {
  loading.value = true
  try {
    const res = await getAgentQualityReviews(queryParams(cursor))
    const payload = payloadOf(res)
    const list = payload?.list || []
    items.value = append ? [...items.value, ...list] : list
    total.value = payload?.total ?? items.value.length
    nextCursor.value = payload?.next_cursor ?? (list.length ? list[list.length - 1].id : 0)
  } catch (e) {
    ElMessage.error(e?.message || '加载复核列表失败')
  } finally {
    loading.value = false
  }
}

function reload() {
  nextCursor.value = 0
  loadReviews(0, false)
}

function loadMore() {
  if (!nextCursor.value) return
  loadReviews(nextCursor.value, true)
}

function refresh() {
  loadMetrics()
  reload()
}

function openVerdict(row) {
  verdictForm.review_id = row.id
  verdictForm.round = row.status === 'awaiting_second' ? 2 : 1
  verdictForm.expected_version = row.version || 1
  verdictForm.verdict = 'pass'
  verdictForm.reason_code = ''
  verdictForm.evidence_refs = ''
  verdictVisible.value = true
}

function requestID() {
  if (globalThis.crypto?.randomUUID) return globalThis.crypto.randomUUID()
  return `review-${Date.now()}-${Math.random().toString(16).slice(2)}`
}

async function submitVerdict() {
  submitting.value = true
  try {
    const refs = verdictForm.evidence_refs.split(',').map((item) => item.trim()).filter(Boolean)
    await submitAgentQualityVerdict(verdictForm.review_id, {
      round: verdictForm.round,
      expected_version: verdictForm.expected_version,
      version: verdictForm.expected_version,
      verdict: verdictForm.verdict,
      reason_code: verdictForm.reason_code,
      evidence_refs: refs,
      request_id: requestID()
    })
    ElMessage.success('复核结论已提交')
    verdictVisible.value = false
    refresh()
  } catch (e) {
    ElMessage.error(e?.message || '提交复核结论失败')
  } finally {
    submitting.value = false
  }
}

function goJourney() {
  router.push('/message-journey')
}

onMounted(() => {
  refresh()
})
</script>

<style scoped>
.reviews-page { padding: 16px; }
.head-card { margin-bottom: 12px; }
.page-head { display: flex; justify-content: space-between; align-items: flex-start; gap: 12px; flex-wrap: wrap; }
.page-title { margin: 0 0 6px; font-size: 20px; }
.page-sub { margin: 0; color: #909399; font-size: 13px; line-height: 1.6; max-width: 760px; }
.head-actions { display: flex; gap: 8px; align-items: center; }
.mb12 { margin-bottom: 12px; }
.list-head { display: flex; justify-content: space-between; align-items: center; gap: 12px; flex-wrap: wrap; }
.filters { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
.summary { margin-bottom: 8px; color: #909399; font-size: 12px; }
.sub-text { color: #909399; font-size: 12px; }
.load-more { margin-top: 12px; text-align: center; }
</style>
