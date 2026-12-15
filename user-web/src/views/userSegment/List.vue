<template>
  <div class="user-segment-page">
    <el-card class="header-card">
      <div class="header-content">
        <h2>用户分群 (RFM)</h2>
        <p class="subtitle">
          基于 RFM 模型对用户进行分群，识别高价值客户
        </p>
      </div>
      <div class="header-actions">
        <el-button
          type="primary"
          @click="showCreateDialog"
        >
          <el-icon><Plus /></el-icon>
          {{ $t('创建分群') }}
        </el-button>
        <el-button @click="$router.push('/userSegment/builder')">
          <el-icon><SetUp /></el-icon>
          {{ $t('规则构建器') }}
        </el-button>
        <el-button
          class="rfm-refresh"
          @click="refreshData"
        >
          <el-icon><Refresh /></el-icon>
          {{ $t('刷新') }}
        </el-button>
      </div>
    </el-card>

    <el-row
      v-loading="statsLoading"
      :gutter="20"
      class="overview-row"
    >
      <el-col
        v-for="metric in metrics"
        :key="metric.label"
        :xs="12"
        :sm="6"
      >
        <el-card class="stat-card">
          <div class="stat-label">
            {{ $t(metric.label) }}
          </div>
          <div
            class="stat-value"
            :style="{ color: metric.color }"
          >
            {{ metric.count ?? '-' }}
          </div>
        </el-card>
      </el-col>
    </el-row>
    <RfmMatrix
      v-if="distribution"
      :distribution="distribution"
    />
    <el-alert
      v-else-if="!statsLoading"
      :title="$t('获取统计数据失败')"
      type="error"
      :closable="false"
    />

    <el-card class="segments-card">
      <template #header>
        <div class="card-header">
          <span>分群列表</span>
          <el-input
            v-model="searchKeyword"
            placeholder="搜索分群名称"
            style="width: 200px"
            clearable
          />
        </div>
      </template>
      <el-table
        v-loading="loading"
        :data="filteredSegments"
        :empty-text="segmentsFailed ? $t('加载失败') : $t('暂无数据')"
        stripe
      >
        <el-table-column
          prop="name"
          label="分群名称"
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
          label="分群规则"
          min-width="250"
          show-overflow-tooltip
        />
        <el-table-column
          prop="created_at"
          label="创建时间"
          width="180"
        >
          <template #default="{ row }">
            {{ fmtTime(row.created_at) }}
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-dialog
      v-model="dialogVisible"
      :title="$t('创建分群')"
      width="700px"
    >
      <el-form
        ref="formRef"
        :model="form"
        :rules="formRules"
        label-width="100px"
      >
        <el-form-item
          label="分群名称"
          prop="name"
        >
          <el-input
            v-model="form.name"
            placeholder="请输入分群名称"
          />
        </el-form-item>
        <el-form-item
          label="分群类型"
          prop="type"
        >
          <el-select
            v-model="form.type"
            placeholder="请选择分群类型"
            style="width: 100%"
          >
            <el-option
              label="RFM 自动"
              value="RFM"
            />
            <el-option
              label="自定义"
              value="CUSTOM"
            />
            <el-option
              label="行为标签"
              value="BEHAVIOR"
            />
          </el-select>
        </el-form-item>
        <el-form-item
          v-if="form.type === 'RFM'"
          label="R 范围(天数)"
        >
          <el-input-number
            v-model="form.rDays"
            :min="1"
            :max="365"
          />
        </el-form-item>
        <el-form-item
          v-if="form.type === 'RFM'"
          label="F 次数"
        >
          <el-input-number
            v-model="form.fCount"
            :min="1"
            :max="100"
          />
        </el-form-item>
        <el-form-item
          v-if="form.type === 'RFM'"
          label="M 金额"
        >
          <el-input-number
            v-model="form.mAmount"
            :min="0"
          />
        </el-form-item>
        <el-form-item
          label="分群规则"
          prop="criteria"
        >
          <el-input
            v-model="form.criteria"
            type="textarea"
            :rows="4"
            placeholder="例如: 最近30天有消费且消费金额>=1000"
          />
        </el-form-item>
        <el-form-item label="备注">
          <el-input
            v-model="form.remark"
            type="textarea"
            :rows="2"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">
          取消
        </el-button>
        <el-button
          type="primary"
          @click="submitForm"
        >
          确定
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import i18n from '@/i18n'
import { ref, computed, onMounted, onBeforeUnmount } from 'vue'
import { ElMessage } from 'element-plus'
import { Plus, Refresh, SetUp } from '@element-plus/icons-vue'
import { getUserSegments, createUserSegment, getSegmentStats } from '@/api/userSegment.js'
import { fmtTime } from '@/utils/time'
import RfmMatrix from './RfmMatrix.vue'

const loading = ref(false)
const segmentsFailed = ref(false)
const searchKeyword = ref('')
const segments = ref([])
const statsLoading = ref(false)
const totalUsers = ref(null)
const distribution = ref(null)
let refreshVersion = 0

const metrics = computed(() => {
  const counts = distribution.value
  const highValue = counts && (counts.champion ?? 0) + (counts.loyal ?? 0)
  return [
    { label: '总用户数', count: totalUsers.value },
    { label: '高价值客户', count: highValue, color: '#10B981' },
    { label: '活跃客户', count: counts && highValue + (counts.potential ?? 0), color: '#4F46E5' },
    { label: '流失风险', count: counts && (counts.at_risk ?? 0) + (counts.churn ?? 0), color: '#EF4444' }
  ]
})

const dialogVisible = ref(false)
const formRef = ref()
const form = ref({})
const formRules = {
  name: [{ required: true, message: i18n.global.t('请输入分群名称'), trigger: 'blur' }],
  type: [{ required: true, message: i18n.global.t('请选择分群类型'), trigger: 'change' }],
  criteria: [{ required: true, message: i18n.global.t('请输入分群规则'), trigger: 'blur' }]
}

const filteredSegments = computed(() => {
  if (!searchKeyword.value) return segments.value
  return segments.value.filter(segment => segment.name?.includes(searchKeyword.value))
})

async function loadSegments(version) {
  loading.value = true
  segmentsFailed.value = false
  segments.value = []
  try {
    const result = await getUserSegments()
    if (version !== refreshVersion) return
    segmentsFailed.value = !Array.isArray(result?.list)
    if (!segmentsFailed.value) segments.value = result.list
  } catch {
    if (version === refreshVersion) segmentsFailed.value = true
  } finally {
    if (version === refreshVersion) loading.value = false
  }
}

const isCount = value => Number.isSafeInteger(value) && value >= 0

async function loadStats(version) {
  statsLoading.value = true
  distribution.value = null
  totalUsers.value = null
  try {
    const result = await getSegmentStats()
    if (version !== refreshVersion) return
    if (isCount(result?.total_users)) totalUsers.value = result.total_users
    const counts = result?.segment_count ?? result?.layer_count
    if (!counts || typeof counts !== 'object' || Array.isArray(counts)) return
    const knownSegments = ['champion', 'loyal', 'potential', 'at_risk', 'churn']
    if (Object.keys(counts).some(segment => !knownSegments.includes(segment))) return
    const values = Object.values(counts)
    if (!values.every(isCount)) return
    const sum = values.reduce((total, count) => total + count, 0)
    if (totalUsers.value !== null && sum !== totalUsers.value) return
    totalUsers.value = sum
    distribution.value = counts
  } catch {
    if (version === refreshVersion) distribution.value = null
  } finally {
    if (version === refreshVersion) statsLoading.value = false
  }
}

function refreshData() {
  const version = ++refreshVersion
  loadSegments(version)
  loadStats(version)
}

const showCreateDialog = () => {
  form.value = { id: 0, name: '', type: 'RFM', rDays: 30, fCount: 3, mAmount: 1000, criteria: '', remark: '', status: 'active' }
  dialogVisible.value = true
}

const submitForm = async () => {
  if (!formRef.value) return
  await formRef.value.validate(async (valid) => {
    if (!valid) return
    try {
      await createUserSegment(form.value)
      ElMessage.success(i18n.global.t('创建成功'))
      dialogVisible.value = false
      refreshData()
    } catch {
      ElMessage.error(i18n.global.t('操作失败'))
    }
  })
}

onMounted(refreshData)
onBeforeUnmount(() => { refreshVersion++ })
</script>

<style scoped lang="scss">
.user-segment-page {
  padding: 20px;
}
.header-card {
  margin-bottom: 20px;
  :deep(.el-card__body) {
    display: flex;
    justify-content: space-between;
    align-items: center;
  }
  .header-content h2 {
    margin: 0 0 8px 0;
  }
  .subtitle {
    color: #909399;
    margin: 0;
  }
  .header-actions {
    display: flex;
    gap: 10px;
  }
}
.overview-row {
  margin-bottom: 20px;
  .stat-card {
    text-align: center;
    .stat-label {
      color: #909399;
      font-size: 14px;
      margin-bottom: 10px;
    }
    .stat-value {
      font-size: 32px;
      font-weight: bold;
    }
  }
}
.segments-card {
  margin-top: 20px;
  .card-header {
    display: flex;
    justify-content: space-between;
    align-items: center;
  }
}
</style>
