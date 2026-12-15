<template>
  <div :class="distribution ? 'rfm-distribution' : 'rfm-matrix'">
    <el-card v-if="distribution">
      <template #header>
        {{ $t('用户分层 RFM') }}
      </template>
      <div class="rfm-layers">
        <el-button
          v-for="segment in segments"
          :key="segment"
          :data-segment="segment"
          :disabled="!distribution[segment]"
          @click="openDetails(segment)"
        >
          {{ segmentName(segment) }}
          <strong>{{ distribution[segment] ?? 0 }}</strong>
        </el-button>
      </div>
    </el-card>
    <template v-else>
      <el-row
        :gutter="16"
        class="stats-row"
      >
        <el-col :span="6">
          <el-card class="stat-card">
            <div class="stat-label">
              {{ $t('总用户数') }}
            </div>
            <div class="stat-value">
              {{ stats?.total ?? '-' }}
            </div>
          </el-card>
        </el-col>
        <el-col :span="6">
          <el-card class="stat-card success">
            <div class="stat-label">
              {{ $t('高价值客户') }}
            </div>
            <div class="stat-value">
              {{ stats?.highValue ?? '-' }}
            </div>
          </el-card>
        </el-col>
        <el-col :span="6">
          <el-card class="stat-card primary">
            <div class="stat-label">
              {{ $t('活跃客户') }}
            </div>
            <div class="stat-value">
              {{ stats?.active ?? '-' }}
            </div>
          </el-card>
        </el-col>
        <el-col :span="6">
          <el-card class="stat-card danger">
            <div class="stat-label">
              {{ $t('流失风险') }}
            </div>
            <div class="stat-value">
              {{ stats?.churnRisk ?? '-' }}
            </div>
          </el-card>
        </el-col>
      </el-row>
      <el-alert
        v-if="!loading && !stats"
        :title="$t('获取统计数据失败')"
        type="error"
        :closable="false"
      />
      <el-card>
        <template #header>
          <div class="card-header">
            <span>{{ $t('用户分层 RFM') }} (R × F)</span>
            <el-button-group>
              <el-button
                class="rfm-refresh"
                @click="loadMatrix"
              >
                {{ $t('刷新') }}
              </el-button>
              <el-button @click="router.push('/reachPipeline/list')">
                {{ $t('menu.reachPipeline') }}
              </el-button>
              <el-button
                class="save-snapshot"
                type="primary"
                :loading="saving"
                :disabled="!highValueRows.length"
                @click="saveSegment"
              >
                {{ $t('保存') }} · {{ $t('高价值客户') }}
              </el-button>
            </el-button-group>
          </div>
        </template>
        <div
          v-show="matrixRows.length"
          ref="matrixRef"
          class="matrix"
        />
        <el-table
          v-loading="loading"
          :data="matrixRows"
          :empty-text="matrixFailed ? $t('加载失败') : $t('暂无数据')"
          class="segments-table"
        >
          <el-table-column :label="$t('名称')">
            <template #default="{ row }">
              {{ segmentName(segmentForRow(row)) || `R${row.recency} / F${row.frequency}` }}
            </template>
          </el-table-column>
          <el-table-column
            prop="recency"
            label="R"
            width="80"
          />
          <el-table-column
            prop="frequency"
            label="F"
            width="80"
          />
          <el-table-column
            prop="count"
            label="人数"
            width="100"
          />
          <el-table-column
            :label="$t('操作')"
            width="100"
          >
            <template #default="{ row }">
              <el-button
                v-if="segmentForRow(row) && row.count"
                link
                type="primary"
                :data-segment="segmentForRow(row)"
                @click="openDetails(segmentForRow(row))"
              >
                {{ $t('详情') }}
              </el-button>
            </template>
          </el-table-column>
        </el-table>
      </el-card>
    </template>

    <el-dialog
      :model-value="!!selectedSegment"
      :title="segmentName(selectedSegment)"
      width="min(960px, 95vw)"
      @update:model-value="closeDetails"
    >
      <el-table
        v-loading="detailsLoading"
        class="rfm-users"
        :data="users"
        :empty-text="detailsFailed ? $t('加载用户列表失败') : $t('暂无数据')"
        stripe
        max-height="500"
      >
        <el-table-column
          prop="customer_id"
          :label="`${$t('客户')} ID`"
          min-width="160"
        />
        <el-table-column
          v-for="score in ['r', 'f', 'm']"
          :key="score"
          :prop="`${score}_score`"
          :label="`${score.toUpperCase()} ${$t('评分')}`"
          width="80"
          align="center"
        />
        <el-table-column
          prop="composite_score"
          :label="`RFM ${$t('评分')}`"
          width="105"
        />
        <el-table-column
          prop="segment"
          label="RFM"
          width="130"
        >
          <template #default="{ row }">
            {{ segmentName(row.segment) }}
          </template>
        </el-table-column>
        <el-table-column
          prop="last_active_at"
          :label="$t('最近活动')"
          width="180"
        >
          <template #default="{ row }">
            {{ fmtTime(row.last_active_at) }}
          </template>
        </el-table-column>
        <el-table-column
          :label="$t('操作')"
          width="90"
        >
          <template #default="{ row }">
            <el-button
              link
              type="primary"
              :disabled="!row.customer_id"
              @click="router.push({ path: '/customer360/list', query: { id: row.customer_id } })"
            >
              {{ $t('详情') }}
            </el-button>
          </template>
        </el-table-column>
      </el-table>
      <template #footer>
        <div class="detail-footer">
          <el-pagination
            v-if="userTotal > 0"
            layout="total, prev, pager, next"
            :current-page="userPage"
            :page-size="pageSize"
            :total="userTotal"
            @current-change="loadUsers"
          />
          <el-button
            v-if="detailsFailed"
            @click="loadUsers(userPage)"
          >
            {{ $t('重试') }}
          </el-button>
          <el-button @click="closeDetails">
            {{ $t('关闭') }}
          </el-button>
        </div>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import i18n from '@/i18n'
import { safeInit, safeDispose } from '@/utils/echarts'
import { fmtTime } from '@/utils/time'
import {
  getLayerDescription, getRFMMatrix, getRFMMatrixStats, getSegmentUsers, saveRFMMatrixSnapshot
} from '@/api/userSegment'

const props = defineProps({ distribution: { type: Object, default: null } })
const router = useRouter()
const segmentPositions = { '5-5': 'champion', '4-4': 'loyal', '3-2': 'potential', '2-3': 'at_risk', '1-1': 'churn' }
const segments = Object.values(segmentPositions)
const segmentForRow = row => segmentPositions[`${row.recency}-${row.frequency}`]
const layerNames = ref({})
const segmentName = segment => layerNames.value[segment] || segment

const stats = ref(null)
const loading = ref(false)
const matrixFailed = ref(false)
const matrixRows = ref([])
const matrixRef = ref()
let chart
let matrixVersion = 0

const isAxisValue = value => Number.isInteger(value) && value >= 1 && value <= 5
const isCount = value => Number.isSafeInteger(value) && value >= 0
const isMatrixRow = row => isAxisValue(row?.recency) && isAxisValue(row.frequency) && isCount(row.count)

async function loadMatrix() {
  const version = ++matrixVersion
  closeDetails()
  safeDispose(chart)
  chart = null
  loading.value = true
  stats.value = null
  matrixRows.value = []
  matrixFailed.value = false
  const [summary, matrix] = await Promise.allSettled([getRFMMatrixStats(), getRFMMatrix()])
  if (version !== matrixVersion) return
  loading.value = false
  stats.value = summary.value
  if (!Array.isArray(matrix.value) || !matrix.value.every(isMatrixRow)) {
    matrixFailed.value = true
    return
  }
  matrixRows.value = matrix.value
  await nextTick()
  if (version === matrixVersion && matrix.value.length) renderMatrix(matrix.value)
}

function renderMatrix(rows) {
  chart = safeInit(matrixRef.value)
  chart.setOption({
    tooltip: {},
    grid: { right: 110 },
    xAxis: { type: 'category', data: ['R5', 'R4', 'R3', 'R2', 'R1'] },
    yAxis: { type: 'category', data: ['F1', 'F2', 'F3', 'F4', 'F5'] },
    visualMap: { min: 0, max: Math.max(1, ...rows.map(row => row.count)), calculable: true, right: 0 },
    series: [{
      type: 'heatmap',
      data: rows.map(row => [5 - row.recency, row.frequency - 1, row.count]),
      label: { show: true, formatter: point => String(point.value[2]) }
    }]
  })
  chart.on('click', ({ dataIndex }) => {
    const row = rows[dataIndex]
    if (row?.count) openDetails(segmentForRow(row))
  })
}

const saving = ref(false)
const highValueRows = computed(() => matrixRows.value.filter(row =>
  row.count > 0 && ['champion', 'loyal'].includes(segmentForRow(row))
))

async function saveSegment() {
  if (saving.value || !highValueRows.value.length) return
  saving.value = true
  try {
    await saveRFMMatrixSnapshot({
      name: `RFM高价值客群 ${new Date().toLocaleDateString()}`,
      description: '由 RFM 矩阵保存：R>=4 且 F>=4 的客户桶',
      rules: { type: 'rfm_snapshot', matrix: highValueRows.value, saved_at: new Date().toISOString() },
      trigger: 'static'
    })
    ElMessage.success(i18n.global.t('保存成功'))
  } catch (error) {
    ElMessage.error(error?.message || i18n.global.t('保存失败'))
  } finally {
    saving.value = false
  }
}

const pageSize = 20
const selectedSegment = ref('')
const detailsLoading = ref(false)
const detailsFailed = ref(false)
const users = ref([])
const userPage = ref(1)
const userTotal = ref(0)
let detailsVersion = 0

function closeDetails() {
  detailsVersion++
  selectedSegment.value = ''
  users.value = []
  userTotal.value = 0
  detailsLoading.value = false
  detailsFailed.value = false
}

function openDetails(segment) {
  if (!segments.includes(segment)) return
  selectedSegment.value = segment
  userTotal.value = 0
  loadUsers(1)
}

async function loadUsers(page) {
  const segment = selectedSegment.value
  if (!segment) return
  const version = ++detailsVersion
  userPage.value = page
  users.value = []
  detailsFailed.value = false
  detailsLoading.value = true
  try {
    const result = await getSegmentUsers(segment, { page, page_size: pageSize })
    if (version !== detailsVersion) return
    if (!Array.isArray(result?.list) || !isCount(result.total) ||
        result.page !== page || result.page_size !== pageSize ||
        result.list.some(row => row?.segment !== segment)) {
      detailsFailed.value = true
      return
    }
    users.value = result.list
    userTotal.value = result.total
  } catch {
    if (version === detailsVersion) detailsFailed.value = true
  } finally {
    if (version === detailsVersion) {
      if (detailsFailed.value) userTotal.value = 0
      detailsLoading.value = false
    }
  }
}

onMounted(async () => {
  if (!props.distribution) loadMatrix()
  const layers = await getLayerDescription().catch(() => [])
  if (Array.isArray(layers)) layerNames.value = Object.fromEntries(layers.map(layer => [layer.layer, layer.name]))
})

onBeforeUnmount(() => {
  matrixVersion++
  detailsVersion++
  safeDispose(chart)
})
</script>

<style scoped>
.rfm-layers { display: grid; grid-template-columns: repeat(auto-fit, minmax(145px, 1fr)); gap: 12px; }
.rfm-layers .el-button { height: 68px; margin: 0; }
.rfm-layers strong { font-size: 20px; margin-left: 8px; }
.rfm-matrix { padding: 16px; }
.stats-row { margin-bottom: 16px; }
.stat-card { padding: 8px; text-align: center; }
.stat-label { color: #64748B; font-size: 12px; }
.stat-value { font-size: 32px; font-weight: 700; margin: 8px 0; }
.stat-card.success .stat-value { color: #10B981; }
.stat-card.primary .stat-value { color: #4F46E5; }
.stat-card.danger .stat-value { color: #EF4444; }
.card-header, .detail-footer { display: flex; justify-content: space-between; align-items: center; flex-wrap: wrap; gap: 12px; }
.matrix { width: 100%; height: 320px; }
.segments-table { margin-top: 16px; }
</style>
