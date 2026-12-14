<template>
  <div class="journey-dashboard">
    <el-card class="header-card">
      <div>
        <h2>{{ $t('客户旅程大屏') }}</h2>
        <p
          v-if="overview"
          class="subtitle"
        >
          {{ $t('customerJourneyPage.stageCount', { count: stageList.length }) }}
        </p>
      </div>
      <div class="header-actions">
        <el-tag
          v-if="overview"
          size="large"
          type="info"
          effect="plain"
        >
          {{ $t('customerJourneyPage.generatedAt', { time: fmtTime(overview.generated_at) }) }}
        </el-tag>
        <el-switch
          v-model="autoRefresh"
          :active-text="$t('customerJourneyPage.auto')"
          :inactive-text="$t('手动')"
          @change="toggleAutoRefresh"
        />
        <el-button
          type="primary"
          :icon="Refresh"
          :loading="loading"
          @click="loadOverview"
        >
          {{ $t('刷新') }}
        </el-button>
      </div>
    </el-card>

    <el-alert
      v-if="overviewFailed"
      type="warning"
      :closable="false"
      show-icon
      class="mb-4"
      :title="overview ? $t('customerJourneyPage.overviewStale') : $t('customerJourneyPage.overviewError')"
    />
    <el-alert
      v-else-if="overview?.total_customers === 0"
      type="info"
      :closable="false"
      show-icon
      class="mb-4"
      :title="$t('customerJourneyPage.localEmptyTitle')"
      :description="$t('customerJourneyPage.localEmptyDesc')"
    />

    <el-row
      v-if="overview"
      :gutter="20"
      class="stat-row"
    >
      <el-col :span="6">
        <el-card class="stat-card stat-blue">
          <div class="stat-icon">
            <el-icon><User /></el-icon>
          </div>
          <div class="stat-content">
            <div class="stat-label">
              {{ $t('客户总数') }}
            </div>
            <div class="stat-value">
              {{ overview.total_customers }}
            </div>
          </div>
        </el-card>
      </el-col>
      <el-col :span="6">
        <el-card class="stat-card stat-green">
          <div class="stat-icon">
            <el-icon><CircleCheck /></el-icon>
          </div>
          <div class="stat-content">
            <div class="stat-label">
              {{ $t('成交客户') }}
            </div>
            <div class="stat-value">
              {{ wonCount }}
            </div>
          </div>
        </el-card>
      </el-col>
      <el-col :span="6">
        <el-card class="stat-card stat-orange">
          <div class="stat-icon">
            <el-icon><Sunny /></el-icon>
          </div>
          <div class="stat-content">
            <div class="stat-label">
              {{ $t('意向客户') }}
            </div>
            <div class="stat-value">
              {{ interestedCount }}
            </div>
          </div>
        </el-card>
      </el-col>
      <el-col :span="6">
        <el-card class="stat-card stat-red">
          <div class="stat-icon">
            <el-icon><Moon /></el-icon>
          </div>
          <div class="stat-content">
            <div class="stat-label">
              {{ $t('沉睡客户') }}
            </div>
            <div class="stat-value">
              {{ sleepingCount }}
            </div>
          </div>
        </el-card>
      </el-col>
    </el-row>

    <el-card
      v-if="overview"
      class="funnel-card"
    >
      <template #header>
        <div class="card-header">
          <span>
            <el-icon style="color: #4F46E5"><DataLine /></el-icon>
            {{ $t('客户旅程漏斗') }}
          </span>
          <span class="card-tip">{{ $t('从陌生到成交的全流程') }}</span>
        </div>
      </template>

      <div
        v-loading="loading"
        class="funnel-container"
      >
        <div
          v-for="(stage, idx) in stageList"
          :key="stage.stage"
          class="funnel-stage"
          role="button"
          tabindex="0"
          :style="getFunnelStyle(idx)"
          @click="selectStage(stage)"
          @keydown.enter.prevent="selectStage(stage)"
          @keydown.space.prevent="selectStage(stage)"
        >
          <div class="funnel-stage-content">
            <div class="funnel-stage-label">
              {{ stage.label }}
            </div>
            <div class="funnel-stage-count">
              {{ $t('customerJourneyPage.customers', { count: stage.count }) }}
            </div>
            <div class="funnel-stage-rate">
              {{ stage.rate.toFixed(1) }}% · {{ $t('customerJourneyPage.averageStay') }} {{ stage.avg_stay_hours.toFixed(0) }}h
            </div>
          </div>
          <div
            v-if="idx < stageList.length - 1"
            class="funnel-arrow"
          >
            ↓
          </div>
        </div>
      </div>
    </el-card>

    <el-row
      :gutter="20"
      class="detail-row"
    >
      <el-col :span="overview ? 12 : 24">
        <el-card class="detail-card">
          <template #header>
            <div class="card-header">
              <span>{{ $t('customerJourneyPage.configuration') }}</span>
            </div>
          </template>
          <el-alert
            v-if="configFailed"
            type="warning"
            :closable="false"
            :title="stagesMeta ? $t('customerJourneyPage.configStale') : $t('customerJourneyPage.configError')"
          />
          <el-table
            v-if="stagesMeta"
            :data="stagesMeta"
            stripe
            max-height="400"
          >
            <el-table-column
              prop="label"
              :label="$t('customerJourneyPage.stage')"
              width="100"
            />
            <el-table-column
              prop="description"
              :label="$t('customerJourneyPage.description')"
              min-width="160"
              show-overflow-tooltip
            />
            <el-table-column
              prop="default_followup"
              :label="$t('customerJourneyPage.followUp')"
              width="120"
            />
            <el-table-column
              prop="owner_role"
              :label="$t('customerJourneyPage.owner')"
              width="100"
              align="center"
            >
              <template #default="{ row }">
                <el-tag
                  size="small"
                  :type="getRoleTagType(row.owner_role)"
                >
                  {{ getRoleLabel(row.owner_role) }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column
              :label="$t('customerJourneyPage.aiHandling')"
              width="80"
              align="center"
            >
              <template #default="{ row }">
                <el-tag
                  v-if="row.allow_ai_handle"
                  type="success"
                  size="small"
                >
                  {{ $t('customerJourneyPage.allowed') }}
                </el-tag>
                <el-tag
                  v-else
                  type="info"
                  size="small"
                >
                  {{ $t('customerJourneyPage.manualOnly') }}
                </el-tag>
              </template>
            </el-table-column>
          </el-table>
        </el-card>
      </el-col>

      <el-col
        v-if="overview"
        :span="12"
      >
        <el-card class="detail-card">
          <template #header>
            <div class="card-header">
              <span>{{ $t('customerJourneyPage.distribution') }}</span>
            </div>
          </template>
          <div v-loading="loading">
            <el-table
              :data="stageList"
              stripe
              max-height="400"
            >
              <el-table-column
                prop="label"
                :label="$t('customerJourneyPage.stage')"
                min-width="120"
              />
              <el-table-column
                prop="count"
                :label="$t('customerJourneyPage.customerCount')"
                width="100"
                align="center"
              />
              <el-table-column
                :label="$t('customerJourneyPage.share')"
                width="200"
              >
                <template #default="{ row }">
                  <el-progress
                    :percentage="Math.round(row.rate)"
                    :stroke-width="14"
                    :color="rateColor(row.rate)"
                  />
                </template>
              </el-table-column>
              <el-table-column
                :label="$t('customerJourneyPage.averageStay')"
                width="120"
                align="center"
              >
                <template #default="{ row }">
                  {{ row.avg_stay_hours.toFixed(0) }}h
                </template>
              </el-table-column>
            </el-table>
          </div>
        </el-card>
      </el-col>
    </el-row>

    <el-card
      v-if="overview"
      class="events-card"
    >
      <div class="card-header">
        <strong>{{ $t('customerJourneyPage.transitions', { count: overview.total_events }) }}</strong>
        <span class="card-tip">{{ $t('customerJourneyPage.retention') }}</span>
      </div>
    </el-card>

    <el-dialog
      v-model="stageDialog"
      :title="$t('customerJourneyPage.details', { stage: selectedStage?.label })"
      width="min(600px, 94vw)"
      @close="invalidateDetails"
    >
      <p>
        {{ $t('customerJourneyPage.scope') }}
        <span v-if="selectedStage?.stage === 'stranger'">{{ $t('customerJourneyPage.strangerScope') }}</span>
      </p>
      <p
        v-if="stageLoading"
        role="status"
      >
        {{ $t('customerJourneyPage.loading') }}
      </p>
      <div
        v-else-if="stageFailed"
        role="alert"
      >
        {{ $t('customerJourneyPage.detailsError') }}
        <el-button
          link
          type="primary"
          @click="selectStage(selectedStage)"
        >
          {{ $t('重试') }}
        </el-button>
      </div>
      <el-table
        v-else
        :data="stageCustomers"
        stripe
        max-height="420"
        :empty-text="$t('customerJourneyPage.empty')"
      >
        <el-table-column
          :label="$t('客户')"
        >
          <template #default="{ row }">
            <EntityLabel
              entity="customer"
              :value="row.customer_id"
            />
          </template>
        </el-table-column>
      </el-table>
    </el-dialog>
  </div>
</template>

<script setup>
import i18n from '@/i18n'

import { ref, computed, onMounted, onUnmounted } from 'vue'
import { ElMessage } from 'element-plus'
import {
  Refresh, User, CircleCheck, Sunny, Moon,
  DataLine
} from '@element-plus/icons-vue'
import {
  getJourneyOverview, listJourneyStages, listByStage
} from '@/api/customerJourney.js'
import { getRoleLabel, getRoleTagType } from '@/constants/role'
import { fmtTime } from '@/utils/time'
import EntityLabel from '@/components/EntityLabel.vue'

const loading = ref(false)
const autoRefresh = ref(false)
const overview = ref(null)
const overviewFailed = ref(false)
const stagesMeta = ref(null)
const configFailed = ref(false)
let refreshTimer = null

const stageList = computed(() => overview.value?.stages || [])

const wonCount = computed(() => {
  const won = stageList.value.find((s) => s.stage === 'won')
  return won?.count || 0
})

const interestedCount = computed(() => {
  const st = stageList.value.find((s) => s.stage === 'interested')
  return st?.count || 0
})

const sleepingCount = computed(() => {
  const st = stageList.value.find((s) => s.stage === 'sleeping')
  return st?.count || 0
})

const rateColor = (rate) => {
  if (rate >= 30) return '#10B981'
  if (rate >= 10) return '#F59E0B'
  return '#909399'
}

const stageColors = [
  '#909399', '#c0c4cc', '#4F46E5', '#10B981', '#F59E0B',
  '#EF4444', '#9b59b6', '#16a085', '#e74c3c', '#34495e'
];

const getFunnelStyle = (idx) => {
  const maxRate = 100
  const currentRate = stageList.value[idx]?.rate || 0
  const widthPct = Math.max(20, (currentRate / maxRate) * 100)
  return {
    width: `${widthPct}%`,
    background: stageColors[idx % stageColors.length]
  }
}

const stageDialog = ref(false)
const stageLoading = ref(false)
const stageFailed = ref(false)
const stageCustomers = ref([])
const selectedStage = ref(null)
let detailsRequest = 0

const invalidateDetails = () => {
  detailsRequest++
}

const selectStage = async (stage) => {
  const request = ++detailsRequest
  selectedStage.value = stage
  stageDialog.value = true
  stageLoading.value = true
  stageFailed.value = false
  stageCustomers.value = []
  try {
    const result = await listByStage(stage.stage)
    if (request !== detailsRequest) return
    const ids = result?.customer_ids
    if (result?.stage !== stage.stage || !Array.isArray(ids) || ids.length !== result.count ||
      !ids.every(id => typeof id === 'string' && id.trim())) {
      stageFailed.value = true
      return
    }
    stageCustomers.value = ids.map(customer_id => ({ customer_id }))
  } catch {
    if (request === detailsRequest) stageFailed.value = true
  } finally {
    if (request === detailsRequest) stageLoading.value = false
  }
}

const validCount = value => Number.isSafeInteger(value) && value >= 0
const validStage = stage => typeof stage?.stage === 'string' && stage.stage.trim() &&
  typeof stage.label === 'string' && stage.label.trim()

const refreshOverview = async () => {
  try {
    const result = await getJourneyOverview()
    overviewFailed.value = !validCount(result?.total_customers) || !validCount(result.total_events) ||
      !Array.isArray(result.stages) || !result.stages.length || !result.stages.every(stage =>
        validStage(stage) && validCount(stage.count) && Number.isFinite(stage.avg_stay_hours) &&
        Number.isFinite(stage.rate) && stage.rate >= 0 && stage.rate <= 100)
    if (!overviewFailed.value) overview.value = result
  } catch {
    overviewFailed.value = true
  }
}

const refreshConfiguration = async () => {
  try {
    const result = await listJourneyStages()
    const stages = Array.isArray(result) ? result : result?.list
    configFailed.value = !Array.isArray(stages) || !stages.every(validStage)
    if (!configFailed.value) stagesMeta.value = stages
  } catch {
    configFailed.value = true
  }
}

const loadOverview = async () => {
  if (loading.value) return
  loading.value = true
  try {
    await Promise.all([refreshOverview(), refreshConfiguration()])
  } finally {
    loading.value = false
  }
}

const toggleAutoRefresh = (val) => {
  if (val) {
    refreshTimer = setInterval(() => {
      loadOverview()
    }, 30000);
    ElMessage.success(i18n.global.t('已开启自动刷新（30秒）'))
  } else {
    if (refreshTimer) {
      clearInterval(refreshTimer)
      refreshTimer = null
    }
    ElMessage.info(i18n.global.t('已关闭自动刷新'))
  }
}

onMounted(() => {
  loadOverview()
})

onUnmounted(() => {
  invalidateDetails()
  if (refreshTimer) {
    clearInterval(refreshTimer)
    refreshTimer = null
  }
})
</script>

<style scoped lang="scss">
.journey-dashboard { padding: 20px; }
.header-card {
  margin-bottom: 20px;
  :deep(.el-card__body) { display: flex; justify-content: space-between; align-items: center; flex-wrap: wrap; gap: 12px; }
  h2 { margin: 0 0 8px 0; }
  .subtitle { color: #909399; margin: 0; }
  .header-actions { display: flex; align-items: center; gap: 15px; flex-wrap: wrap; }
}
.stat-row { margin-bottom: 20px; }
.stat-card {
  :deep(.el-card__body) {
    display: flex;
    align-items: center;
    padding: 20px;
  }
  .stat-icon {
    width: 50px;
    height: 50px;
    border-radius: 8px;
    display: flex;
    align-items: center;
    justify-content: center;
    margin-right: 15px;
    color: #fff;
    font-size: 26px;
  }
  &.stat-blue .stat-icon { background: #4F46E5; }
  &.stat-green .stat-icon { background: #10B981; }
  &.stat-orange .stat-icon { background: #F59E0B; }
  &.stat-red .stat-icon { background: #EF4444; }
  .stat-content {
    flex: 1;
    .stat-label { color: #909399; font-size: 13px; margin-bottom: 6px; }
    .stat-value { font-size: 28px; font-weight: bold; line-height: 1.2; }
  }
}
.funnel-card { margin-bottom: 20px; }
.card-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  .card-tip { color: #909399; font-size: 12px; }
}
.funnel-container {
  display: flex;
  flex-direction: column;
  align-items: center;
  padding: 20px 0;
  min-height: 400px;
  .funnel-stage {
    position: relative;
    margin-bottom: 8px;
    transition: all 0.3s;
    cursor: pointer;
    border-radius: 6px;
    text-align: center;
    color: #fff;
    padding: 15px 20px;
    min-width: 200px;
    &:hover {
      transform: scale(1.02);
      box-shadow: 0 4px 12px rgba(0, 0, 0, 0.15);
    }
    .funnel-stage-label { font-size: 16px; font-weight: 600; margin-bottom: 4px; }
    .funnel-stage-count { font-size: 22px; font-weight: bold; margin-bottom: 4px; }
    .funnel-stage-rate { font-size: 12px; opacity: 0.9; }
    .funnel-arrow {
      position: absolute;
      bottom: -16px;
      left: 50%;
      transform: translateX(-50%);
      color: #909399;
      font-size: 18px;
      line-height: 1;
    }
  }
}
.detail-row { margin-bottom: 20px; }
.detail-card { height: 100%; }
.events-card { margin-bottom: 20px; }
</style>
