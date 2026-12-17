<template>
  <div class="user-segment-page">
    <el-card class="header-card">
      <h2>{{ $t('用户分层 RFM') }}</h2>
      <div class="header-actions">
        <el-button
          type="primary"
          :icon="Plus"
          @click="openSegmentForm"
        >
          {{ $t('创建分群') }}
        </el-button>
        <el-button
          v-if="permission.canAccessPath('/userSegment/builder')"
          :icon="SetUp"
          @click="router.push('/userSegment/builder')"
        >
          {{ $t('规则构建器') }}
        </el-button>
        <el-button
          class="rfm-refresh"
          :icon="Refresh"
          :aria-busy="statistics.loading || segments.loading || rules.loading"
          @click="refreshData"
        >
          {{ $t('刷新') }}
        </el-button>
      </div>
    </el-card>

    <el-card
      v-loading="statistics.loading"
      class="overview-row"
    >
      <template #header>
        {{ label('distribution') }}
      </template>
      <div class="summary-metrics">
        <div
          v-for="metric in metrics"
          :key="metric.label"
          class="stat-card"
        >
          <div class="stat-label">
            {{ $t(metric.label) }}
          </div>
          <div class="stat-value">
            {{ metric.count ?? '-' }}
          </div>
        </div>
      </div>
      <el-alert
        v-if="statistics.failed"
        type="error"
        :title="`${$t('加载失败')} · ${$t('获取统计数据失败')}`"
        :closable="false"
      />
      <div
        v-else-if="statistics.result?.counts"
        class="layer-counts"
      >
        <el-button
          v-for="layer in rfmLayers"
          :key="layer"
          :data-segment="layer"
          type="primary"
          plain
          :disabled="!statistics.result.counts[layer]"
          @click="showMembers(layer)"
        >
          {{ label(layer) }} ({{ statistics.result.counts[layer] ?? 0 }})
        </el-button>
      </div>
    </el-card>

    <el-card class="segments-card">
      <template #header>
        <div class="card-header">
          <span>{{ label('segments') }}</span>
          <el-input
            v-model="searchKeyword"
            :placeholder="label('search')"
            :aria-label="label('search')"
            style="width: 200px"
            clearable
          />
        </div>
      </template>
      <p class="hint">
        {{ label('segmentLimits') }}
      </p>
      <el-table
        v-loading="segments.loading"
        :data="filteredSegments"
        :empty-text="segments.failed ? $t('加载失败') : $t('暂无数据')"
        stripe
      >
        <el-table-column
          prop="name"
          :label="label('segmentName')"
          min-width="150"
        />
        <el-table-column
          prop="description"
          :label="$t('描述')"
          min-width="150"
          show-overflow-tooltip
        />
        <el-table-column
          prop="rules_json"
          :label="label('criteria')"
          min-width="230"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            {{ formatCriteria(row.rules_json) }}
          </template>
        </el-table-column>
        <el-table-column
          prop="trigger"
          :label="label('trigger')"
          min-width="120"
          show-overflow-tooltip
        />
        <el-table-column
          prop="size"
          :label="label('recordedSize')"
          width="130"
        />
        <el-table-column
          prop="created_at"
          :label="label('createdAt')"
          width="190"
        >
          <template #default="{ row }">
            {{ fmtTime(row.created_at) }}
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-card class="rules-card">
      <template #header>
        <div class="card-header">
          <span>{{ label('rules') }}</span>
          <el-button
            v-if="permission.isAdmin"
            type="primary"
            :disabled="!canManageRules"
            @click="openRuleForm(null)"
          >
            {{ label('createRule') }}
          </el-button>
        </div>
      </template>
      <p class="hint">
        {{ label('ruleLimits') }}
      </p>
      <el-table
        v-loading="rules.loading"
        :data="rules.result?.list || []"
        :empty-text="rules.failed ? $t('加载失败') : $t('暂无数据')"
        stripe
      >
        <el-table-column
          prop="id"
          label="ID"
          width="80"
        />
        <el-table-column
          prop="name"
          :label="$t('名称')"
          min-width="140"
        />
        <el-table-column
          v-for="dimension in dimensions"
          :key="dimension.key"
          :label="label(dimension.key)"
          min-width="165"
        >
          <template #default="{ row }">
            {{ thresholdValues(row, dimension).join(' / ') }}
          </template>
        </el-table-column>
        <el-table-column
          prop="is_active"
          :label="$t('状态')"
          width="110"
        >
          <template #default="{ row }">
            <el-tag :type="row.is_active ? 'success' : 'info'">
              {{ row.is_active ? $t('已启用') : $t('已禁用') }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          v-if="permission.isAdmin"
          :label="$t('操作')"
          width="150"
          fixed="right"
        >
          <template #default="{ row }">
            <el-button
              link
              type="primary"
              :disabled="!canManageRules"
              @click="openRuleForm(row)"
            >
              {{ $t('编辑') }}
            </el-button>
            <el-button
              link
              type="danger"
              :disabled="!canManageRules"
              @click="removeRule(row)"
            >
              {{ $t('删除') }}
            </el-button>
          </template>
        </el-table-column>
      </el-table>
      <el-pagination
        v-if="rules.result?.total > pageSize"
        :current-page="rulePage"
        :page-size="pageSize"
        :total="rules.result.total"
        :disabled="rules.loading || writingRule"
        layout="total, prev, pager, next"
        @current-change="loadRules"
      />
    </el-card>

    <el-dialog
      v-model="segmentDialogVisible"
      :title="$t('创建分群')"
      width="min(640px, 94%)"
      :show-close="!savingSegment"
      :close-on-click-modal="!savingSegment"
      :close-on-press-escape="!savingSegment"
      destroy-on-close
    >
      <p class="hint">
        {{ label('segmentLimits') }}
      </p>
      <el-form
        ref="segmentFormRef"
        :model="segmentForm"
        :disabled="savingSegment"
        label-position="top"
      >
        <el-form-item
          :label="label('segmentName')"
          prop="name"
          :rules="{ required: true, whitespace: true, message: $t('请输入分群名称') }"
        >
          <el-input
            v-model="segmentForm.name"
            :maxlength="100"
            :placeholder="$t('请输入分群名称')"
          />
        </el-form-item>
        <el-form-item
          :label="label('criteria')"
          prop="criteria"
          :rules="{ required: true, whitespace: true, message: $t('请输入分群规则') }"
        >
          <el-input
            v-model="segmentForm.criteria"
            type="textarea"
            :rows="4"
            :placeholder="$t('请输入分群规则')"
          />
        </el-form-item>
        <el-form-item :label="$t('备注')">
          <el-input
            v-model="segmentForm.description"
            type="textarea"
            :maxlength="500"
            :rows="2"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button
          :disabled="savingSegment"
          @click="segmentDialogVisible = false"
        >
          {{ $t('取消') }}
        </el-button>
        <el-button
          type="primary"
          :loading="savingSegment"
          @click="submitSegment"
        >
          {{ $t('确定') }}
        </el-button>
      </template>
    </el-dialog>

    <el-dialog
      v-if="permission.isAdmin"
      v-model="ruleDialogVisible"
      :title="editingRule ? `${label('editRule')} #${editingRule.id}` : label('createRule')"
      width="min(720px, 94%)"
      :show-close="!writingRule"
      :close-on-click-modal="!writingRule"
      :close-on-press-escape="!writingRule"
      destroy-on-close
    >
      <el-form
        :disabled="writingRule"
        label-position="top"
      >
        <el-form-item :label="$t('名称')">
          <el-input
            v-model="ruleForm.name"
            :maxlength="100"
          />
        </el-form-item>
        <el-form-item
          v-for="dimension in dimensions"
          :key="dimension.key"
          :label="label(dimension.key)"
        >
          <div class="thresholds">
            <el-input
              v-for="tier in 5"
              :key="tier"
              v-model="ruleForm[dimension.key][tier - 1]"
              :aria-label="`${dimension.axis} ${tier}`"
              :inputmode="dimension.axis === 'M' ? 'decimal' : 'numeric'"
            />
          </div>
        </el-form-item>
        <el-alert
          v-if="invalidThresholds"
          type="error"
          :closable="false"
          :title="label('invalidThresholds')"
        />
        <p class="hint">
          {{ label('ruleLimits') }}
          {{ $t('状态') }} · {{ ruleForm.is_active ? $t('已启用') : $t('已禁用') }}
        </p>
      </el-form>
      <template #footer>
        <el-button
          :disabled="writingRule"
          @click="ruleDialogVisible = false"
        >
          {{ $t('取消') }}
        </el-button>
        <el-button
          type="primary"
          :loading="writingRule"
          :disabled="!canManageRules"
          @click="submitRule"
        >
          {{ $t('确定') }}
        </el-button>
      </template>
    </el-dialog>

    <el-dialog
      v-model="membersVisible"
      class="rfm-users"
      :title="selectedLayer ? label(selectedLayer) : ''"
      width="min(850px, 94%)"
      destroy-on-close
    >
      <el-table
        v-loading="members.loading"
        :data="members.result?.list || []"
        :empty-text="members.failed ? $t('加载用户列表失败') : $t('暂无数据')"
        stripe
        max-height="500"
      >
        <el-table-column
          prop="customer_id"
          :label="`${$t('客户')} ID`"
          min-width="150"
        />
        <el-table-column
          v-for="axis in ['R', 'F', 'M']"
          :key="axis"
          :prop="`${axis.toLowerCase()}_score`"
          :label="axis"
          width="65"
          align="center"
        />
        <el-table-column
          prop="composite_score"
          :label="`RFM ${$t('评分')}`"
          width="100"
        />
        <el-table-column
          prop="last_active_at"
          :label="label('lastActive')"
          width="190"
        >
          <template #default="{ row }">
            {{ fmtTime(row.last_active_at) }}
          </template>
        </el-table-column>
        <el-table-column
          v-if="permission.canAccessPath('/customer360/list')"
          :label="$t('操作')"
          width="100"
          fixed="right"
        >
          <template #default="{ row }">
            <el-button
              link
              type="primary"
              @click="router.push({ path: '/customer360/list', query: { id: row.customer_id } })"
            >
              {{ $t('详情') }}
            </el-button>
          </template>
        </el-table-column>
      </el-table>
      <el-pagination
        v-if="members.result?.total > pageSize"
        :current-page="memberPage"
        :page-size="pageSize"
        :total="members.result.total"
        layout="total, prev, pager, next"
        @current-change="loadMembers"
      />
      <template #footer>
        <el-button @click="membersVisible = false">
          {{ $t('关闭') }}
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { computed, onMounted, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Plus, Refresh, SetUp } from '@element-plus/icons-vue'
import { usePermissionStore } from '@/stores/permission'
import {
  createUserSegment, getUserSegments, getRFMStats, getRFMList,
  listRFMRules, saveRFMRule, updateRFMRule, deleteRFMRule
} from '@/api/userSegment.js'
import { fmtTime } from '@/utils/time'

const { t } = useI18n({ useScope: 'global' })
const { t: label } = useI18n({
  useScope: 'local',
  messages: {
    zh: {
      distribution: () => 'RFM 客户分布 · 选择分层查看成员',
      champion: () => '冠军客户', loyal: () => '忠诚客户', potential: () => '潜在客户',
      at_risk: () => '流失风险客户', churn: () => '已流失客户', lastActive: () => '最近活跃时间',
      segments: () => '分群列表', search: () => '搜索分群名称', segmentName: () => '分群名称',
      criteria: () => '分群规则', recordedSize: () => '记录人数', trigger: () => '触发方式', createdAt: () => '创建时间',
      segmentLimits: () => '仅保存分群定义，不自动计算人数。列表可检索最近 200 条分群，暂不支持编辑、删除或查询成员。',
      rules: () => 'RFM 评分规则', createRule: () => '创建 RFM 规则', editRule: () => '编辑 RFM 规则',
      deleteRule: () => '确定删除 RFM 规则',
      ruleLimits: () => '仅管理员可管理评分规则。系统按编号最小的已启用规则评分，修改后不会立即重算。',
      r_days: () => 'R 间隔（天）', f_count: () => 'F 频次（次）', m_amount: () => 'M 金额（元）',
      invalidThresholds: () => '每行请输入五个严格递增的正数。天数和次数须为整数，金额最多保留两位小数。'
    },
    en: {
      distribution: () => 'RFM distribution · Select a tier to view customers',
      champion: () => 'Champion', loyal: () => 'Loyal', potential: () => 'Potential',
      at_risk: () => 'At risk', churn: () => 'Churned', lastActive: () => 'Last active',
      segments: () => 'Saved segments', search: () => 'Search segment names', segmentName: () => 'Segment name',
      criteria: () => 'Segment criteria', recordedSize: () => 'Recorded size', trigger: () => 'Trigger', createdAt: () => 'Created',
      segmentLimits: () => 'Only the definition is saved. Counts are not calculated automatically. Search covers the latest 200 segments. Editing, deletion and member lookup are unavailable.',
      rules: () => 'RFM scoring rules', createRule: () => 'Create RFM rule', editRule: () => 'Edit RFM rule',
      deleteRule: () => 'Delete RFM rule',
      ruleLimits: () => 'Only admins can manage scoring rules. Scoring uses the enabled rule with the lowest ID. Changes do not trigger immediate recalculation.',
      r_days: () => 'R interval (days)', f_count: () => 'F frequency', m_amount: () => 'M amount (yuan)',
      invalidThresholds: () => 'Enter five strictly increasing positive values per row. Days and counts must be integers. Amounts allow up to two decimal places.'
    }
  }
})
const router = useRouter()
const permission = usePermissionStore()
const pageSize = 20
const rfmLayers = ['champion', 'loyal', 'potential', 'at_risk', 'churn']
const dimensions = [
  { axis: 'R', key: 'r_days', defaults: [7, 14, 30, 60, 90] },
  { axis: 'F', key: 'f_count', defaults: [1, 3, 5, 10, 20] },
  { axis: 'M', key: 'm_amount', defaults: [10000, 50000, 100000, 500000, 1000000] }
]

function useQuery(fetchResult) {
  const query = reactive({ loading: false, failed: false, result: null })
  let version = 0
  async function load(...args) {
    const requestVersion = ++version
    query.loading = true
    query.failed = false
    query.result = null
    try {
      const result = await fetchResult(...args)
      if (requestVersion !== version) return
      query.result = result
      query.failed = !result || result.invalid === true
    } catch {
      if (requestVersion === version) query.failed = true
    } finally {
      if (requestVersion === version) query.loading = false
    }
  }
  const invalidate = () => {
    version++
    Object.assign(query, { loading: false, failed: false, result: null })
  }
  onBeforeUnmount(invalidate)
  return { query, load, invalidate }
}

function validPage(response, validRow) {
  if (!Number.isSafeInteger(response?.total) || response.total < 0) return null
  const list = response.list === null && response.total === 0 ? [] : response.list
  if (!Array.isArray(list) || !list.every(row => row && validRow(row))) return null
  return { list, total: response.total }
}

const { query: statistics, load: loadStats } = useQuery(async () => {
  const result = await getRFMStats()
  const counts = result?.segment_count ?? result?.layer_count
  const invalid = { total_users: Number.isSafeInteger(result?.total_users) && result.total_users >= 0 ? result.total_users : null, counts: null, invalid: true }
  if (!counts || typeof counts !== 'object' || Array.isArray(counts) || invalid.total_users === null) return invalid
  if (Object.keys(counts).some(layer => !rfmLayers.includes(layer))) return invalid
  if (!Object.values(counts).every(count => Number.isSafeInteger(count) && count >= 0)) return invalid
  if (rfmLayers.reduce((total, layer) => total + (counts[layer] ?? 0), 0) !== result.total_users) return invalid
  return { counts, total_users: result.total_users }
})

const metrics = computed(() => {
  const counts = statistics.result?.counts
  const highValue = counts && (counts.champion ?? 0) + (counts.loyal ?? 0)
  return [
    { label: '总用户数', count: statistics.result?.total_users },
    { label: '高价值客户', count: highValue },
    { label: '活跃客户', count: counts && highValue + (counts.potential ?? 0) },
    { label: '流失风险', count: counts && (counts.at_risk ?? 0) + (counts.churn ?? 0) }
  ]
})

const { query: segments, load: loadSegments } = useQuery(async () =>
  validPage(await getUserSegments({ limit: 200 }), row => typeof row.name === 'string' && typeof row.rules_json === 'string')
)
const searchKeyword = ref('')
const filteredSegments = computed(() => (segments.result?.list || []).filter(row => row.name.includes(searchKeyword.value.trim())))
const segmentDialogVisible = ref(false)
const segmentFormRef = ref()
const segmentForm = ref({})
const savingSegment = ref(false)

function formatCriteria(rawRules) {
  try {
    const parsed = JSON.parse(rawRules)
    if (parsed?.type === 'CUSTOM' && typeof parsed.criteria === 'string') return parsed.criteria
    if (typeof parsed === 'string') return parsed
  } catch {
    return rawRules || '—'
  }
  return rawRules
}

function openSegmentForm() {
  segmentForm.value = { name: '', criteria: '', description: '' }
  segmentDialogVisible.value = true
}

async function submitSegment() {
  if (savingSegment.value || !segmentFormRef.value) return
  savingSegment.value = true
  try {
    if (!await segmentFormRef.value.validate().catch(() => false)) return
    const { name, criteria, description } = segmentForm.value
    await createUserSegment({
      name: name.trim(), description: description.trim(),
      rules: { type: 'CUSTOM', criteria: criteria.trim() }, trigger: 'manual'
    })
    segmentDialogVisible.value = false
    searchKeyword.value = ''
    ElMessage.success(t('创建成功'))
    await loadSegments()
  } catch {
    ElMessage.error(t('保存失败'))
  } finally {
    savingSegment.value = false
  }
}

const rulePage = ref(1)
const { query: rules, load: loadRules } = useQuery(async page => {
  rulePage.value = page
  return validPage(await listRFMRules({ page, page_size: pageSize }), isScoringRule)
})
const writingRule = ref(false)
const canManageRules = computed(() => permission.isAdmin && !!rules.result && !writingRule.value)
const editingRule = ref(null)
const ruleDialogVisible = ref(false)
const ruleForm = ref({})
const invalidThresholds = ref(false)

function isScoringRule(rule) {
  return Number.isSafeInteger(rule.id) && rule.id > 0 && rule.id <= 4294967295 &&
    typeof rule.name === 'string' && typeof rule.is_active === 'boolean' &&
    dimensions.every(({ key, defaults }) => defaults.every((_, index) => Number.isSafeInteger(rule[`${key}_${index + 1}`])))
}

function thresholdValues(rule, { key, axis, defaults }) {
  return defaults.map((initial, index) => {
    const value = rule ? rule[`${key}_${index + 1}`] : initial
    if (axis !== 'M') return String(value)
    const cents = String(Math.abs(value)).padStart(3, '0')
    return `${value < 0 ? '-' : ''}${cents.slice(0, -2)}.${cents.slice(-2)}`
  })
}

function openRuleForm(rule) {
  if (!canManageRules.value || (rule && !rules.result.list.includes(rule))) return
  editingRule.value = rule
  ruleForm.value = { name: rule?.name ?? '', is_active: rule?.is_active ?? true }
  for (const dimension of dimensions) ruleForm.value[dimension.key] = thresholdValues(rule, dimension)
  invalidThresholds.value = false
  ruleDialogVisible.value = true
}

function buildRulePayload() {
  const form = ruleForm.value
  const payload = { name: form.name.trim(), is_active: form.is_active }
  for (const { key, axis } of dimensions) {
    let previous = 0
    for (const [index, input] of form[key].entries()) {
      const text = input.trim()
      if (!(axis === 'M' ? /^\d+(\.\d{1,2})?$/ : /^\d+$/).test(text)) return null
      const [integer, fraction = ''] = text.split('.')
      const value = axis === 'M' ? Number(integer + fraction.padEnd(2, '0')) : Number(integer)
      if (!Number.isSafeInteger(value) || value <= previous) return null
      payload[`${key}_${index + 1}`] = value
      previous = value
    }
  }
  return payload
}

async function submitRule() {
  const rule = editingRule.value
  if (!canManageRules.value || (rule && !rules.result.list.includes(rule))) return
  const payload = buildRulePayload()
  invalidThresholds.value = !payload
  if (!payload) return
  writingRule.value = true
  try {
    if (rule) await updateRFMRule(rule.id, payload)
    else await saveRFMRule(payload)
    ruleDialogVisible.value = false
    ElMessage.success(rule ? t('更新成功') : t('创建成功'))
    await loadRules(rule ? rulePage.value : 1)
  } catch {
    ElMessage.error(t('保存失败'))
  } finally {
    writingRule.value = false
  }
}

async function removeRule(rule) {
  if (!canManageRules.value || !rules.result.list.includes(rule)) return
  writingRule.value = true
  try {
    await ElMessageBox.confirm(`${label('deleteRule')} “${rule.name}” (#${rule.id})?`, t('确认'), { type: 'warning' })
    if (!permission.isAdmin || !rules.result?.list.includes(rule)) return
    await deleteRFMRule(rule.id)
    ElMessage.success(t('删除成功'))
    await loadRules(rules.result?.list.length === 1 ? Math.max(1, rulePage.value - 1) : rulePage.value)
  } catch (error) {
    if (error !== 'cancel' && error !== 'close') ElMessage.error(t('删除失败'))
  } finally {
    writingRule.value = false
  }
}

const membersVisible = ref(false)
const selectedLayer = ref('')
const memberPage = ref(1)
const { query: members, load: loadMembers, invalidate: invalidateMembers } = useQuery(async page => {
  const segment = selectedLayer.value
  if (!rfmLayers.includes(segment)) return null
  memberPage.value = page
  const result = await getRFMList({ segment, page, page_size: pageSize })
  if ((result?.page != null && result.page !== page) || (result?.page_size != null && result.page_size !== pageSize)) return null
  return validPage(result, row => row.segment === segment && typeof row.customer_id === 'string' && row.customer_id.trim())
})

watch(membersVisible, visible => {
  if (!visible) invalidateMembers()
}, { flush: 'sync' })

function showMembers(layer) {
  selectedLayer.value = layer
  membersVisible.value = true
  loadMembers(1)
}

function refreshData() {
  membersVisible.value = false
  invalidateMembers()
  loadStats()
  loadSegments()
  loadRules(rulePage.value)
}

onMounted(refreshData)
</script>

<style scoped lang="scss">
.user-segment-page {
  padding: 20px;
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 20px;
}
.header-card :deep(.el-card__body), .card-header, .layer-counts, .header-actions {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: 12px;
}
.header-actions, .layer-counts {
  .el-button { margin: 0; }
}
.header-card h2 { margin: 0; }
.summary-metrics {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 12px;
  margin-bottom: 20px;
}
.stat-value { font-size: 28px; font-weight: 600; }
.hint {
  color: var(--el-text-color-regular);
  line-height: 1.6;
  margin: 0 0 12px;
}
.thresholds {
  display: grid;
  width: 100%;
  grid-template-columns: repeat(5, minmax(0, 1fr));
  gap: 8px;
}
.el-pagination {
  margin-top: 16px;
  overflow-x: auto;
}
@media (max-width: 600px) {
  .thresholds { grid-template-columns: repeat(2, minmax(0, 1fr)); }
}
</style>
