<template>
  <div class="churn-prediction-page">
    <el-card class="header-card">
      <div class="header-content">
        <h2>流失预测</h2>
        <p class="subtitle">
          基于机器学习预测用户流失风险，提前干预
        </p>
      </div>
      <div>
        <el-button
          type="primary"
          :loading="predicting"
          @click="runPrediction"
        >
          <el-icon><Operation /></el-icon>
          运行预测
        </el-button>
        <el-button @click="refreshAll">
          <el-icon><Refresh /></el-icon>
          刷新
        </el-button>
      </div>
    </el-card>

    <el-tabs v-model="activeTab">
      <el-tab-pane
        label="预测列表"
        name="predictions"
      >
        <el-row
          :gutter="20"
          class="stats-row"
        >
          <el-col :span="6">
            <el-card>
              <div class="stat-item">
                <div class="stat-label">
                  高风险用户
                </div>
                <div
                  class="stat-value"
                  style="color: #EF4444"
                >
                  {{ stats.highRisk }}
                </div>
              </div>
            </el-card>
          </el-col>
          <el-col :span="6">
            <el-card>
              <div class="stat-item">
                <div class="stat-label">
                  中风险用户
                </div>
                <div
                  class="stat-value"
                  style="color: #F59E0B"
                >
                  {{ stats.mediumRisk }}
                </div>
              </div>
            </el-card>
          </el-col>
          <el-col :span="6">
            <el-card>
              <div class="stat-item">
                <div class="stat-label">
                  低风险用户
                </div>
                <div
                  class="stat-value"
                  style="color: #10B981"
                >
                  {{ stats.lowRisk }}
                </div>
              </div>
            </el-card>
          </el-col>
          <el-col :span="6">
            <el-card>
              <div class="stat-item">
                <div class="stat-label">
                  极高风险用户
                </div>
                <div
                  class="stat-value"
                  style="color: #B91C1C"
                >
                  {{ stats.criticalRisk }}
                </div>
              </div>
            </el-card>
          </el-col>
        </el-row>

        <el-card>
          <template #header>
            <div class="card-header">
              <span>{{ $t('流失预警') }}</span>
              <el-button
                v-if="users.length < predictionTotal"
                class="load-more"
                :loading="loadingPred"
                @click="loadPredictions(true)"
              >
                {{ $t('加载') }} · {{ users.length }} / {{ predictionTotal }}
              </el-button>
              <el-input
                v-model="searchKeyword"
                placeholder="搜索用户ID"
                clearable
                style="width: 200px"
              />
            </div>
          </template>
          <el-table
            v-loading="loadingPred"
            :data="pagedUsers"
            stripe
          >
            <el-table-column
              prop="user_id"
              label="用户ID"
              width="120"
            />
            <el-table-column
              prop="churn_score"
              label="风险评分"
              width="160"
            >
              <template #default="{ row }">
                <el-progress
                  :percentage="Math.round(row.churn_score || 0)"
                  :color="getRiskColor(row.churn_score)"
                />
              </template>
            </el-table-column>
            <el-table-column
              prop="churn_risk"
              label="风险等级"
              width="100"
            >
              <template #default="{ row }">
                <el-tag :type="getRiskLevelType(row.churn_risk)">
                  {{ row.churn_risk }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column
              prop="last_activity_at"
              label="最后活跃"
              min-width="180"
            >
              <template #default="{ row }">
                {{ fmtTime(row.last_activity_at) }}
              </template>
            </el-table-column>
            <el-table-column
              prop="predicted_at"
              label="预测时间"
              min-width="180"
            >
              <template #default="{ row }">
                {{ fmtTime(row.predicted_at) }}
              </template>
            </el-table-column>
            <el-table-column
              prop="risk_factors"
              label="流失原因"
              min-width="200"
              show-overflow-tooltip
            >
              <template #default="{ row }">
                {{ riskText(row.risk_factors) || '—' }}
              </template>
            </el-table-column>
            <el-table-column
              label="操作"
              width="180"
              fixed="right"
            >
              <template #default="{ row }">
                <el-button
                  link
                  type="primary"
                  @click="viewUserDetail(row)"
                >
                  详情
                </el-button>
                <el-button
                  link
                  type="success"
                  @click="intervene(row)"
                >
                  干预
                </el-button>
              </template>
            </el-table-column>
            <template #empty>
              <el-empty description="暂无数据" />
            </template>
          </el-table>
          <el-pagination
            v-model:current-page="userPage"
            v-model:page-size="userPageSize"
            :page-sizes="[20, 50, 100]"
            :total="filteredUsers.length"
            layout="total, sizes, prev, pager, next"
            background
            size="small"
          />
        </el-card>
      </el-tab-pane>

      
      <el-tab-pane
        label="预警列表"
        name="warnings"
      >
        <el-card>
          <el-button
            v-if="warnings.length < warningTotal"
            class="load-more"
            :loading="loadingWarn"
            @click="loadWarnings(true)"
          >
            {{ $t('加载') }} · {{ warnings.length }} / {{ warningTotal }}
          </el-button>
          <el-table
            v-loading="loadingWarn"
            :data="pagedWarnings"
            stripe
          >
            <el-table-column
              prop="user_id"
              label="用户ID"
              width="120"
            />
            <el-table-column
              prop="warning_level"
              label="预警等级"
              width="100"
            >
              <template #default="{ row }">
                <el-tag :type="warnLevelType(row.warning_level)">
                  {{ row.warning_level }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column
              prop="warning_type"
              label="类型"
              width="140"
            />
            <el-table-column
              prop="description"
              label="描述"
              min-width="200"
              show-overflow-tooltip
            />
            <el-table-column
              prop="suggestion"
              label="建议措施"
              min-width="200"
              show-overflow-tooltip
            />
            <el-table-column
              label="状态"
              width="100"
            >
              <template #default="{ row }">
                <el-tag :type="row.is_handled ? 'success' : 'danger'">
                  {{ row.is_handled ? '已处理' : '未处理' }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column
              label="操作"
              width="120"
              fixed="right"
            >
              <template #default="{ row }">
                <el-button
                  v-if="!row.is_handled"
                  size="small"
                  type="primary"
                  @click="handleWarning(row)"
                >
                  标记已处理
                </el-button>
                <span
                  v-else
                  class="handled-text"
                >已处理</span>
              </template>
            </el-table-column>
            <template #empty>
              <el-empty description="暂无预警" />
            </template>
          </el-table>
          <el-pagination
            v-model:current-page="warnPage"
            v-model:page-size="warnPageSize"
            :page-sizes="[20, 50, 100]"
            :total="warnings.length"
            layout="total, sizes, prev, pager, next"
            background
            size="small"
          />
        </el-card>
      </el-tab-pane>

      
      <el-tab-pane
        label="模型配置"
        name="config"
      >
        <el-card>
          <el-form
            :model="configForm"
            :disabled="!savedConfig || savingConfig"
            label-width="170px"
            style="max-width: 640px"
          >
            <el-divider content-position="left">
              权重配置
            </el-divider>
            <el-form-item label="未活跃天数权重">
              <el-input-number
                v-model="configForm.inactive_days_weight"
                :step="0.05"
                :min="0"
                :max="1"
              />
            </el-form-item>
            <el-form-item label="购买频率权重">
              <el-input-number
                v-model="configForm.purchase_freq_weight"
                :step="0.05"
                :min="0"
                :max="1"
              />
            </el-form-item>
            <el-form-item label="订单金额权重">
              <el-input-number
                v-model="configForm.order_value_weight"
                :step="0.05"
                :min="0"
                :max="1"
              />
            </el-form-item>
            <el-form-item label="互动频率权重">
              <el-input-number
                v-model="configForm.engagement_weight"
                :step="0.05"
                :min="0"
                :max="1"
              />
            </el-form-item>
            <el-divider content-position="left">
              阈值配置
            </el-divider>
            <el-form-item label="未活跃阈值(天)">
              <el-input-number
                v-model="configForm.inactive_threshold"
                :precision="0"
                :min="1"
                :max="365"
              />
            </el-form-item>
            <el-form-item label="未购买阈值(天)">
              <el-input-number
                v-model="configForm.purchase_threshold"
                :precision="0"
                :min="1"
                :max="365"
              />
            </el-form-item>
            <el-form-item label="高风险分数">
              <el-input-number
                v-model="configForm.high_risk_score"
                :min="0.01"
                :precision="2"
                :max="100"
              />
            </el-form-item>
            <el-form-item label="极高风险分数">
              <el-input-number
                v-model="configForm.critical_risk_score"
                :min="0.01"
                :precision="2"
                :max="100"
              />
            </el-form-item>
            <el-form-item>
              <el-button
                type="primary"
                :loading="savingConfig"
                :disabled="!validConfig"
                @click="saveConfig"
              >
                保存配置
              </el-button>
            </el-form-item>
          </el-form>
        </el-card>
      </el-tab-pane>
    </el-tabs>

    
    <el-dialog
      v-model="interveneDialogVisible"
      title="流失干预"
      width="500px"
    >
      <el-form
        :model="interveneForm"
        label-width="100px"
      >
        <el-form-item label="干预方式">
          <el-select
            v-model="interveneForm.method"
            style="width: 100%"
          >
            <el-option
              label="发送优惠"
              value="coupon"
            />
            <el-option
              label="发送关怀短信"
              value="sms"
            />
            <el-option
              label="人工跟进"
              value="manual"
            />
            <el-option
              label="推送通知"
              value="push"
            />
          </el-select>
        </el-form-item>
        <el-form-item label="干预内容">
          <el-input
            v-model="interveneForm.content"
            type="textarea"
            :rows="4"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="interveneDialogVisible = false">
          取消
        </el-button>
        <el-button
          type="primary"
          :loading="submittingIntervene"
          @click="confirmIntervene"
        >
          确认干预
        </el-button>
      </template>
    </el-dialog>

    
    <el-dialog
      v-model="detailVisible"
      title="用户流失风险详情"
      width="700px"
    >
      <div
        v-loading="detailLoading"
        style="min-height: 80px"
      >
        <template v-if="currentUser">
          <el-descriptions
            :column="2"
            border
          >
            <el-descriptions-item label="用户ID">
              {{ currentUser.user_id }}
            </el-descriptions-item>
            <el-descriptions-item label="风险等级">
              <el-tag :type="getRiskLevelType(currentUser.churn_risk)">
                {{ currentUser.churn_risk }}
              </el-tag>
            </el-descriptions-item>
            <el-descriptions-item label="最后活跃">
              {{ fmtTime(currentUser.last_activity_at) }}
            </el-descriptions-item>
            <el-descriptions-item label="预测时间">
              {{ fmtTime(currentUser.predicted_at) }}
            </el-descriptions-item>
          </el-descriptions>

          <el-divider content-position="left">
            风险评分
          </el-divider>
          <div style="padding: 0 20px">
            <el-progress
              :percentage="Math.round(currentUser.churn_score || 0)"
              :color="getRiskColor(currentUser.churn_score)"
              :stroke-width="20"
            />
          </div>

          <el-divider content-position="left">
            流失原因分析
          </el-divider>
          <el-alert
            v-if="riskText(currentUser.risk_factors)"
            :title="riskText(currentUser.risk_factors)"
            type="warning"
            :closable="false"
            show-icon
          />

          <template v-if="currentUser.riskFactors && currentUser.riskFactors.length">
            <el-divider content-position="left">
              风险因素
            </el-divider>
            <el-table
              :data="currentUser.riskFactors"
              border
              size="small"
            >
              <el-table-column
                prop="factor"
                label="因素"
                min-width="180"
              />
              <el-table-column
                prop="impact"
                label="影响程度"
                width="120"
              >
                <template #default="{ row: r }">
                  <el-tag
                    :type="r.impact === '高' ? 'danger' : r.impact === '中' ? 'warning' : 'info'"
                    size="small"
                  >
                    {{ r.impact }}
                  </el-tag>
                </template>
              </el-table-column>
              <el-table-column
                prop="description"
                label="说明"
                min-width="200"
                show-overflow-tooltip
              />
            </el-table>
          </template>
        </template>
      </div>
    </el-dialog>
  </div>
</template>

<script setup>
import { ref, reactive, computed, watch, onMounted, onActivated, onDeactivated } from 'vue'
import i18n from '@/i18n'
import { isUserReportedError } from '@/utils/errorReporting'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Operation, Refresh } from '@element-plus/icons-vue'
import {
  getChurnPredictions,
  getChurnPrediction,
  getChurnWarnings,
  getChurnModelConfig,
  saveChurnModelConfig,
  runChurnPrediction,
  interveneUser,
  markWarningHandled,
} from '@/api/churnPrediction.js'
import { toList } from '@/utils/list.js'
import { fmtTime } from '@/utils/time'

const activeTab = ref('predictions')
const loadingPred = ref(false)
const loadingWarn = ref(false)
const predicting = ref(false)
const savingConfig = ref(false)
const submittingIntervene = ref(false)

const searchKeyword = ref('')
const users = ref([])
const warnings = ref([])
const predictionTotal = ref(0)
const warningTotal = ref(0)
const stats = reactive({ highRisk: 0, mediumRisk: 0, lowRisk: 0, criticalRisk: 0 })

const configDefaults = {
  id: 0,
  inactive_days_weight: 0.3,
  purchase_freq_weight: 0.3,
  order_value_weight: 0.2,
  engagement_weight: 0.2,
  inactive_threshold: 30,
  purchase_threshold: 60,
  high_risk_score: 70,
  critical_risk_score: 85,
}
const configForm = reactive({ ...configDefaults })
const configFields = Object.keys(configDefaults).filter(key => key !== 'id')
const savedConfig = ref(null)
const validConfig = computed(() => {
  if (!savedConfig.value) return false
  const weights = [configForm.inactive_days_weight, configForm.purchase_freq_weight, configForm.order_value_weight, configForm.engagement_weight]
  const days = [configForm.inactive_threshold, configForm.purchase_threshold]
  return weights.every(value => Number.isFinite(value) && value >= 0 && value <= 1) && weights.some(value => value > 0) &&
    days.every(value => Number.isInteger(value) && value >= 1 && value <= 365) &&
    configForm.high_risk_score > 0 && configForm.critical_risk_score >= configForm.high_risk_score && configForm.critical_risk_score <= 100
})
watch(activeTab, (_, previous) => {
  if (previous === 'config' && savedConfig.value) Object.assign(configForm, savedConfig.value)
})

const interveneDialogVisible = ref(false)
const interveneForm = reactive({ userId: 0, method: 'coupon', content: '' })
const detailVisible = ref(false)
const detailLoading = ref(false)
const currentUser = ref(null)

function riskText(raw) {
  let factors = raw
  if (typeof raw === 'string') {
    try { factors = JSON.parse(raw) } catch { return raw }
  }
  if (Array.isArray(factors)) return factors.map(item => typeof item === 'string' ? item : item?.factor).filter(Boolean).join('、')
  return typeof factors === 'string' ? factors : ''
}

const filteredUsers = computed(() => {
  const keyword = searchKeyword.value.trim()
  if (!keyword) return users.value
  return users.value.filter(user => String(user.user_id ?? '').includes(keyword))
})

const userPage = ref(1)
const userPageSize = ref(20)
const pagedUsers = computed(() => {
  const start = (userPage.value - 1) * userPageSize.value
  return filteredUsers.value.slice(start, start + userPageSize.value)
})

const warnPage = ref(1)
const warnPageSize = ref(20)
const pagedWarnings = computed(() => {
  const start = (warnPage.value - 1) * warnPageSize.value
  return warnings.value.slice(start, start + warnPageSize.value)
})

function clampPage(pageRef, sizeRef, total) {
  const maxPage = Math.max(1, Math.ceil(total / sizeRef.value))
  if (pageRef.value > maxPage) pageRef.value = maxPage
}
watch([filteredUsers, userPageSize], () => clampPage(userPage, userPageSize, filteredUsers.value.length))
watch([warnings, warnPageSize], () => clampPage(warnPage, warnPageSize, warnings.value.length))
watch(searchKeyword, () => { userPage.value = 1 })

const getRiskColor = (score) => {
  if (score >= 80) return '#EF4444'
  if (score >= 50) return '#F59E0B'
  return '#10B981'
}
const getRiskLevelType = (level) => {
  const map = { high: 'danger', critical: 'danger', medium: 'warning', low: 'success' }
  return map[(level || '').toLowerCase()] || 'info'
}
const warnLevelType = (level) => {
  const map = { high: 'danger', critical: 'danger', medium: 'warning', low: 'success' }
  return map[(level || '').toLowerCase()] || 'info'
}

const computeStats = (list) => {
  const counts = { high: 0, medium: 0, low: 0, critical: 0 }
  for (const u of list) {
    const level = (u.churn_risk || '').toLowerCase()
    if (level === 'high') counts.high++
    else if (level === 'critical') counts.critical++
    else if (level === 'medium') counts.medium++
    else if (level === 'low') counts.low++
  }
  stats.highRisk = counts.high
  stats.mediumRisk = counts.medium
  stats.lowRisk = counts.low
  stats.criticalRisk = counts.critical
}

function createPageLoader(fetchPage, rows, total, loading) {
  let requestVersion = 0
  let loadedPage = 0
  return async (append = false) => {
    if (append && loading.value) return
    const version = ++requestVersion
    const page = append ? loadedPage + 1 : 1
    loading.value = true
    try {
      const response = await fetchPage({ page, page_size: 100 })
      if (version !== requestVersion) return
      const result = response?.data ?? response
      const items = toList(result)
      rows.value = append ? [...rows.value, ...items] : items
      total.value = items.length ? Number(result?.total ?? rows.value.length) : rows.value.length
      loadedPage = page
    } catch (error) {
      if (version !== requestVersion) return
      if (!append) {
        rows.value = []
        total.value = 0
      }
      if (!isUserReportedError(error)) ElMessage.error(i18n.global.t('加载失败'))
    } finally {
      if (version === requestVersion) loading.value = false
    }
  }
}

const loadPredictions = createPageLoader(getChurnPredictions, users, predictionTotal, loadingPred)
const loadWarnings = createPageLoader(getChurnWarnings, warnings, warningTotal, loadingWarn)
watch(users, computeStats)

let configVersion = 0
const loadConfig = async () => {
  const version = ++configVersion
  savedConfig.value = null
  Object.assign(configForm, configDefaults)
  try {
    const res = await getChurnModelConfig()
    if (version !== configVersion) return
    const cfg = res?.data ?? res
    if (!configFields.every(key => Number.isFinite(cfg?.[key]))) throw new Error('invalid_config')
    for (const key of Object.keys(configDefaults)) configForm[key] = cfg[key] ?? configDefaults[key]
    savedConfig.value = { ...configForm }
  } catch (error) {
    if (version === configVersion && !isUserReportedError(error)) ElMessage.error(i18n.global.t('加载失败'))
  }
}

const refreshAll = async () => {
  await Promise.all([loadPredictions(), loadWarnings(), loadConfig()])
}

const runPrediction = async () => {
  predicting.value = true
  try {
    await runChurnPrediction()
    ElMessage.success('预测完成')
    await refreshAll()
  } catch (e) {
    ElMessage.error('预测失败：' + (e && e.message ? e.message : ''))
  } finally {
    predicting.value = false
  }
}

const intervene = (row) => {
  interveneForm.userId = row.user_id
  interveneForm.method = 'coupon'
  interveneForm.content = ''
  interveneDialogVisible.value = true
}

const confirmIntervene = async () => {
  submittingIntervene.value = true
  try {
    await interveneUser({
      user_id: interveneForm.userId,
      intervention_type: interveneForm.method,
      note: interveneForm.content,
    })
    ElMessage.success('干预已执行')
    interveneDialogVisible.value = false
  } catch (e) {
    ElMessage.error('干预失败：' + (e && e.message ? e.message : ''))
  } finally {
    submittingIntervene.value = false
  }
}

let detailVersion = 0
const viewUserDetail = async (row) => {
  const version = ++detailVersion
  currentUser.value = null
  detailVisible.value = true
  detailLoading.value = true
  try {
    const res = await getChurnPrediction({ user_id: row.user_id })
    if (version !== detailVersion) return
    const prediction = res?.data ?? res
    currentUser.value = prediction?.user_id === row.user_id ? prediction : row
  } catch {
    if (version === detailVersion) currentUser.value = row
  } finally {
    if (version === detailVersion) detailLoading.value = false
  }
}

const handleWarning = async (row) => {
  try {
    const { value } = await ElMessageBox.prompt('请输入处理备注', '标记预警已处理', {
      confirmButtonText: '确定',
      cancelButtonText: '取消',
      inputType: 'textarea',
    })
    await markWarningHandled(row.id, { note: value || '' })
    ElMessage.success('已标记为处理')
    await loadWarnings()
  } catch (e) {
    if (e !== 'cancel' && e && e.message) {
      ElMessage.error('操作失败：' + e.message)
    }
  }
}

const saveConfig = async () => {
  if (!validConfig.value || savingConfig.value) return
  const version = configVersion
  const submitted = { ...configForm }
  savingConfig.value = true
  try {
    const result = await saveChurnModelConfig(submitted)
    if (version !== configVersion) return
    const saved = result?.data ?? result
    savedConfig.value = { ...submitted, id: saved?.id ?? submitted.id }
    Object.assign(configForm, savedConfig.value)
    ElMessage.success('配置已保存')
  } catch (e) {
    ElMessage.error('保存失败：' + (e && e.message ? e.message : ''))
  } finally {
    savingConfig.value = false
  }
}

let needsRefresh = false
onMounted(refreshAll)
onDeactivated(() => { needsRefresh = true })
onActivated(() => {
  if (needsRefresh) refreshAll()
  needsRefresh = false
})
</script>

<style scoped lang="scss">
.churn-prediction-page { padding: 20px; }
.header-card {
  margin-bottom: 20px;
  :deep(.el-card__body) { display: flex; justify-content: space-between; align-items: center; }
  h2 { margin: 0 0 8px 0; }
  .subtitle { color: #909399; margin: 0; }
}
.stats-row {
  margin-bottom: 20px;
  .stat-item {
    text-align: center;
    .stat-label { color: #909399; font-size: 14px; margin-bottom: 10px; }
    .stat-value { font-size: 28px; font-weight: bold; }
  }
}
.card-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
}
.handled-text { color: #909399; }
</style>
