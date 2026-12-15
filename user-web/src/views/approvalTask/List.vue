<template>
  <div class="approval-task">
    <el-alert
      v-if="unavailable"
      class="mb-12"
      type="warning"
      show-icon
      :closable="false"
      :title="t('businessCopy.approval.unavailableTitle')"
      :description="t('businessCopy.approval.unavailableDescription')"
    />
    <el-alert
      v-if="!me"
      class="mb-12"
      type="info"
      show-icon
      :closable="false"
      :title="t('businessCopy.identity.title')"
      :description="t('businessCopy.identity.approvalDescription')"
    />

    <el-card shadow="never">
      <template #header>
        <div class="card-header">
          <span>待办中心</span>
          <el-button
            :loading="loading"
            @click="refresh"
          >
            刷新
          </el-button>
        </div>
      </template>

      <div class="counts">
        <span
          v-for="row in counts.by_kind"
          :key="row.kind"
          class="count-chip"
        >
          {{ kindLabel(row.kind) }} 开放 {{ row.open }} ／<b :class="{ overdue: row.overdue > 0 }">逾期 {{ row.overdue }}</b>
        </span>
        <span
          v-if="counts.unknown_kind_open"
          class="count-chip"
        >
          未知类型开放 {{ counts.unknown_kind_open }}（不进上面任何一档的逾期读数）
        </span>
        <span
          v-if="counts.at"
          class="counts-at"
        >读数时刻 {{ formatTime(counts.at) }}</span>
      </div>

      <el-form
        inline
        class="mb-12"
      >
        <el-form-item label="类型">
          <el-select
            v-model="filter.kind"
            class="filter-select"
            multiple
            clearable
            collapse-tags
            placeholder="全部类型"
            @change="reload"
          >
            <el-option
              v-for="k in KINDS"
              :key="k"
              :label="kindLabel(k)"
              :value="k"
            />
          </el-select>
        </el-form-item>
        <el-form-item label="状态">
          <el-select
            v-model="filter.status"
            class="filter-select"
            multiple
            clearable
            collapse-tags
            placeholder="开放态（待处理＋已认领）"
            @change="reload"
          >
            <el-option
              v-for="s in STATUSES"
              :key="s"
              :label="statusLabel(s)"
              :value="s"
            />
          </el-select>
        </el-form-item>
        <el-form-item label="归属">
          <el-select
            v-model="filter.assignee"
            class="filter-select"
            @change="reload"
          >
            <el-option
              label="全部待办"
              value="all"
            />
            <el-option
              label="挂在我名下"
              value="me"
            />
          </el-select>
        </el-form-item>
      </el-form>

      <el-table
        v-loading="loading"
        :data="list"
        stripe
      >
        <el-table-column
          label="类型"
          width="110"
        >
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="kindTagType(row.kind)"
            >
              {{ kindLabel(row.kind) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          label="标题"
          min-width="240"
        >
          <template #default="{ row }">
            <el-button
              link
              type="primary"
              @click="openDetail(row)"
            >
              {{ row.title || row.subject_id }}
            </el-button>
            <div
              v-if="row.reason"
              class="reason"
            >
              {{ row.reason }}
            </div>
          </template>
        </el-table-column>
        <el-table-column
          label="状态"
          width="100"
        >
          <template #default="{ row }">
            {{ statusLabel(row.status) }}
          </template>
        </el-table-column>
        <el-table-column
          label="认领人"
          min-width="130"
        >
          <template #default="{ row }">
            <EntityLabel
              entity="user"
              :value="row.assignee_user_id"
            />
          </template>
        </el-table-column>
        <el-table-column
          label="截止"
          width="170"
        >
          <template #default="{ row }">
            <span :class="{ overdue: isOverdue(row) }">{{ slaText(row) }}</span>
          </template>
        </el-table-column>
        <el-table-column
          label="操作"
          width="240"
          fixed="right"
        >
          <template #default="{ row }">
            <el-button
              v-for="act in rowActions(row, me)"
              :key="act"
              link
              :type="act === 'cancel' ? 'danger' : 'primary'"
              @click="runAction(row, act)"
            >
              {{ actionLabel(act) }}
            </el-button>
          </template>
        </el-table-column>
      </el-table>

      <el-pagination
        class="mt-12"
        layout="total, prev, pager, next"
        :current-page="filter.page"
        :page-size="filter.page_size"
        :total="total"
        @current-change="onPageChange"
      />
    </el-card>

    <el-drawer
      v-model="detail.visible"
      title="待办详情"
      size="42%"
    >
      <pre class="json-preview">{{ detail.text }}</pre>
    </el-drawer>

    <el-drawer
      v-model="decide.visible"
      title="审批裁决"
      size="46%"
    >
      <el-alert
        v-if="decide.error"
        class="mb-12"
        type="error"
        show-icon
        :closable="false"
        :title="decide.error"
      />
      <el-skeleton
        v-if="decide.loading"
        :rows="5"
        animated
      />

      <template v-else>
        <el-descriptions
          :column="1"
          border
          class="mb-12"
        >
          <el-descriptions-item label="待办">
            {{ decide.task?.title || '—' }}
          </el-descriptions-item>
          <el-descriptions-item label="审批 id">
            {{ decide.approvalId }}
          </el-descriptions-item>
          <el-descriptions-item label="策略">
            {{ decide.approval?.policy_key || '—' }}
          </el-descriptions-item>
          <el-descriptions-item label="被审对象">
            {{ subjectText(decide.approval) }}
          </el-descriptions-item>
          <el-descriptions-item label="审批状态">
            {{ decide.approval?.status || '—' }}
          </el-descriptions-item>
          <el-descriptions-item label="截止">
            {{ formatTime(decide.approval?.expires_at) }}
          </el-descriptions-item>
          <el-descriptions-item
            v-if="decide.approval?.decided_by"
            label="裁决者"
          >
            {{ decide.approval.decided_by }}
          </el-descriptions-item>
          <el-descriptions-item
            v-if="decide.approval?.decision_note"
            label="裁决说明"
          >
            {{ decide.approval.decision_note }}
          </el-descriptions-item>
        </el-descriptions>

        <el-form
          v-if="verdicts.length"
          label-position="top"
        >
          <el-form-item label="裁决说明">
            <el-input
              v-model="decide.note"
              type="textarea"
              :rows="3"
              maxlength="2000"
              show-word-limit
              placeholder="批给谁、凭什么批；驳回的话必须写清为什么（驳回没有理由是复盘时最难补的一句）"
            />
          </el-form-item>
        </el-form>
        <p
          v-else-if="decide.approval"
          class="hint"
        >
          {{ decideHint }}
        </p>

        <div class="decide-actions">
          <el-button
            v-for="v in verdicts"
            :key="v"
            :type="v === 'approved' ? 'success' : 'danger'"
            :loading="decide.submitting"
            :disabled="v === 'rejected' && !hasRejectReason(decide.note)"
            @click="submitDecide(v)"
          >
            {{ verdictLabel(v) }}
          </el-button>
        </div>
      </template>
    </el-drawer>
  </div>
</template>

<script setup>
import { useI18n } from 'vue-i18n'

const { t } = useI18n()
import { rtDur } from '@/utils/runtimeConfig'
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { humanTaskApi } from '@/api/humanTask'
import { approvalApi } from '@/api/approval'
import { toList } from '@/utils/list'
import { useUserStore } from '@/stores/user'
import EntityLabel from '@/components/EntityLabel.vue'
import {
  KIND_APPROVAL,
  KIND_COLLECTION,
  KIND_HANDOFF,
  hasRejectReason,
  rowActions,
  slaField,
  verdictBlockReason,
  verdictButtons
} from './actions'

const KINDS = [KIND_HANDOFF, KIND_APPROVAL, KIND_COLLECTION]
const STATUSES = ['pending', 'claimed', 'done', 'cancelled']
const OPEN_STATUSES = ['pending', 'claimed']

const KIND_LABELS = {
  [KIND_HANDOFF]: '会话转人工',
  [KIND_APPROVAL]: '待审批',
  [KIND_COLLECTION]: '催收升级'
}
const KIND_TAG_TYPES = {
  [KIND_HANDOFF]: 'warning',
  [KIND_APPROVAL]: 'danger',
  [KIND_COLLECTION]: 'info'
}
const STATUS_LABELS = {
  pending: '待处理',
  claimed: '已认领',
  done: '已完成',
  cancelled: '已撤销'
}
const ACTION_LABELS = {
  claim: '认领',
  release: '释放',
  complete: '完成',
  cancel: '撤销',
  decide: '裁决'
}
const VERDICT_LABELS = { approved: '批准', rejected: '驳回' }

const COUNTS_POLL_MS = 30000

const userStore = useUserStore()
const me = computed(() => String(userStore.userInfo?.id ?? ''))

const loading = ref(false)
const listUnavailable = ref(false)
const countsUnavailable = ref(false)
const unavailable = computed(() => listUnavailable.value || countsUnavailable.value)
let listVersion = 0
let countsVersion = 0
let decisionVersion = 0
const list = ref([])
const total = ref(0)
const counts = reactive({ at: '', total_open: 0, by_kind: [], unknown_kind_open: 0 })
const filter = reactive({ kind: [], status: [...OPEN_STATUSES], assignee: 'all', page: 1, page_size: 20 })

const detail = reactive({ visible: false, text: '' })
const decide = reactive({
  visible: false,
  loading: false,
  submitting: false,
  error: '',
  task: null,
  approvalId: '',
  approval: null,
  note: ''
})

const kindLabel = (k) => KIND_LABELS[k] || k || '未知类型'
const kindTagType = (k) => KIND_TAG_TYPES[k] || 'info'
const statusLabel = (s) => STATUS_LABELS[s] || s
const actionLabel = (a) => ACTION_LABELS[a] || a
const verdictLabel = (v) => VERDICT_LABELS[v] || v
const subjectText = (a) => (a ? `${a.subject_type}/${a.subject_id}` : '—')

const verdicts = computed(() => verdictButtons(decide.approval))
const decideHint = computed(() =>
  verdictBlockReason(decide.approval) || '这条审批已经不需要人来裁决了（已落定或已由清扫器按 TTL 收口）。'
)

function formatTime(value) {
  if (!value) return '—'
  const d = new Date(value)
  return Number.isNaN(d.getTime()) ? String(value) : d.toLocaleString()
}

function isOverdue(row) {
  const due = dueAt(row)
  if (!due) return false
  const now = counts.at ? new Date(counts.at).getTime() : Date.now()
  return due < now
}

function dueAt(row) {
  const field = slaField(row?.kind)
  const raw = field ? row[field] : ''
  if (!raw) return 0
  const t = new Date(raw).getTime()
  return Number.isNaN(t) ? 0 : t
}

function slaText(row) {
  const field = slaField(row.kind)
  if (!field) return '—'
  const due = dueAt(row)
  if (!due) return '未设截止'
  if (row.status === 'done' || row.status === 'cancelled') return formatTime(row[field])
  return `${formatTime(row[field])} 前`
}

function queryParams() {
  const q = { page: filter.page, page_size: filter.page_size }
  if (filter.kind.length) q.kind = filter.kind
  if (filter.status.length) q.status = filter.status
  if (filter.assignee === 'me') q.assignee = 'me'
  return q
}

async function fetchList() {
  const version = ++listVersion
  loading.value = true
  try {
    const result = await humanTaskApi.list(queryParams())
    if (version !== listVersion) return
    list.value = toList(result)
    total.value = Number(result?.total) || 0
    listUnavailable.value = false
  } catch (err) {
    if (version === listVersion) listUnavailable.value = err?.status === 503
  } finally {
    if (version === listVersion) loading.value = false
  }
}

async function fetchCounts() {
  const version = ++countsVersion
  try {
    const result = await humanTaskApi.counts()
    if (!result || version !== countsVersion) return
    counts.at = result.at || ''
    counts.total_open = Number(result.total_open) || 0
    counts.by_kind = Array.isArray(result.by_kind) ? result.by_kind : []
    counts.unknown_kind_open = Number(result.unknown_kind_open) || 0
    countsUnavailable.value = false
  } catch (err) {
    if (version === countsVersion && err?.status === 503) countsUnavailable.value = true
  }
}

function reload() {
  filter.page = 1
  fetchList()
}

function refresh() {
  fetchList()
  fetchCounts()
}

function onPageChange(page) {
  filter.page = page
  fetchList()
}

function openDetail(row) {
  detail.text = JSON.stringify(row, null, 2)
  detail.visible = true
}

async function openDecide(row) {
  const version = ++decisionVersion
  decide.loading = false
  decide.submitting = false
  decide.visible = true
  decide.task = row
  decide.approvalId = row.subject_id || ''
  decide.approval = null
  decide.note = ''
  decide.error = ''
  if (!decide.approvalId) {
    decide.error = '这条待办没有指向任何审批记录（subject_id 为空）'
    return
  }
  decide.loading = true
  try {
    const approval = await approvalApi.get(decide.approvalId)
    if (version !== decisionVersion) return
    if (approval?.id !== decide.approvalId) {
      decide.error = '审批记录与所选待办不符，请刷新后重试'
      return
    }
    decide.approval = approval
  } catch (err) {
    if (version === decisionVersion) decide.error = err?.message || '审批详情读取失败'
  } finally {
    if (version === decisionVersion) decide.loading = false
  }
}

async function submitDecide(verdict) {
  if (decide.submitting || !verdicts.value.includes(verdict)) return
  if (verdict === 'rejected' && !hasRejectReason(decide.note)) return
  const version = decisionVersion
  decide.submitting = true
  try {
    const approval = await approvalApi.decide(decide.approvalId, verdict, decide.note)
    refresh()
    if (version !== decisionVersion) return
    decide.approval = approval
    ElMessage.success(verdict === 'approved' ? '已批准，等待中的流程会被叫醒' : '已驳回')
    decide.visible = false
  } catch (err) {
    if (version !== decisionVersion) return
    if (err?.status === 409) {
      const latest = err.response?.data?.data
      decide.approval = latest?.id === decide.approvalId ? latest : null
      ElMessage.warning(err.message || '这条审批已被别人裁决，界面显示的是当前状态')
      refresh()
    } else {
      decide.error = err?.message || '审批提交失败，请刷新核对处理结果'
    }
  } finally {
    if (version === decisionVersion) decide.submitting = false
  }
}

const ACTION_FN = {
  claim: (id) => humanTaskApi.claim(id),
  release: (id) => humanTaskApi.release(id),
  complete: (id) => humanTaskApi.complete(id)
}

async function runAction(row, action) {
  if (action === 'decide') {
    await openDecide(row)
    return
  }
  if (action === 'cancel') {
    await cancelTask(row)
    return
  }
  try {
    await ACTION_FN[action](row.id)
    ElMessage.success(`${actionLabel(action)}成功`)
    refresh()
  } catch (err) {
    if (err?.status === 409 || err?.status === 403) refresh()
  }
}

async function cancelTask(row) {
  let value
  try {
    ({ value } = await ElMessageBox.prompt('撤销这条待办，必须给理由', '撤销待办', {
      inputType: 'textarea',
      inputPlaceholder: '例如：客户已自行解决 / 这次裁决已在别处完成',
      inputValidator: (v) => (hasRejectReason(v) ? true : '撤销必须写理由'),
      confirmButtonText: '撤销',
      cancelButtonText: '返回'
    }))
  } catch {
    return
  }
  try {
    await humanTaskApi.cancel(row.id, value)
    ElMessage.success('已撤销')
    refresh()
  } catch (err) {
    if (err?.status === 409 || err?.status === 403) refresh()
  }
}

let pollTimer = null

onMounted(() => {
  refresh()
  pollTimer = setInterval(fetchCounts, rtDur('frontend_ui', 'approval_counts_poll_ms', COUNTS_POLL_MS))
})

onBeforeUnmount(() => {
  if (pollTimer) clearInterval(pollTimer)
  pollTimer = null
})
</script>

<style scoped>
.card-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
}
.mb-12 {
  margin-bottom: 12px;
}
.mt-12 {
  margin-top: 12px;
}
.filter-select {
  width: 220px;
}
.counts {
  margin-bottom: 12px;
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  align-items: center;
  font-size: 13px;
}
.count-chip {
  white-space: nowrap;
}
.counts-at {
  color: #909399;
  font-size: 12px;
}
.overdue {
  color: #f56c6c;
}
.reason {
  color: #909399;
  font-size: 12px;
}
.hint {
  color: #909399;
  font-size: 13px;
}
.decide-actions {
  display: flex;
  gap: 8px;
}
.json-preview {
  background: #f5f7fa;
  padding: 12px;
  border-radius: 6px;
  font-size: 12px;
  white-space: pre-wrap;
  word-break: break-all;
}
</style>
