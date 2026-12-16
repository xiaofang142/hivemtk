<template>
  <div class="ops-overview">
    <PageHeader
      title="运维总览"
      subtitle="系统健康度、关键指标、告警一览"
    />

    
    <el-row
      :gutter="20"
      class="status-row"
    >
      <el-col :span="6">
        <el-card
          class="status-card"
          :class="{ 'status-ok': systemStatus === 'ok', 'status-warn': systemStatus === 'warn', 'status-error': systemStatus === 'error' }"
        >
          <div class="status-label">
            {{ t('navigationContent.opsOverview.systemStatus') }}
          </div>
          <div class="status-value">
            {{ systemStatusText }}
          </div>
          <div class="status-meta">
            {{ t('navigationContent.opsOverview.uptime', { uptime }) }}
          </div>
        </el-card>
      </el-col>
      <el-col :span="6">
        <el-card class="status-card">
          <div class="status-label">
            {{ t('navigationContent.opsOverview.totalUsers') }}
          </div>
          <div class="status-value">
            {{ stats.totalUsers }}
          </div>
          <div class="status-meta">
            {{ userStatsLoadFailed ? t('navigationContent.opsOverview.usersLoadError') : t('navigationContent.opsOverview.userStats') }}
          </div>
        </el-card>
      </el-col>
      <el-col :span="6">
        <el-card class="status-card">
          <div class="status-label">
            {{ t('navigationContent.opsOverview.messageRate') }}
          </div>
          <div class="status-value">
            {{ formatMessageRate(stats.messageRate) }}
          </div>
          <div class="status-meta">
            {{ t('navigationContent.opsOverview.messageRateWindow', { inbound: formatMessageRate(stats.inboundRate), outbound: formatMessageRate(stats.outboundRate) }) }}
          </div>
        </el-card>
      </el-col>
      <el-col :span="6">
        <el-card :class="['status-card', alertsCount > 0 ? 'status-warn' : '']">
          <div class="status-label">
            未处理告警
          </div>
          <div class="status-value">
            {{ alertsCount }}
          </div>
          <div
            v-if="alertsCount === '-'"
            class="status-meta"
          >
            {{ alertsLoadFailed ? t('navigationContent.opsOverview.alertsLoadError') : t('navigationContent.opsOverview.statusLoading') }}
          </div>
        </el-card>
      </el-col>
    </el-row>

    
    <el-row
      :gutter="20"
      class="mt-20"
    >
      <el-col :span="12">
        <el-card :header="`${moduleStatus.length} 大系统模块状态`">
          <p class="module-window">
            {{ t('navigationContent.opsOverview.window', { window: moduleWindow }) }}
          </p>
          <el-table
            :data="moduleStatus"
            stripe
          >
            <el-table-column
              prop="name"
              label="模块"
            />
            <el-table-column
              prop="status"
              label="状态"
            >
              <template #default="{ row }">
                <el-tag :type="row.status === 'ok' ? 'success' : row.status === 'warn' ? 'warning' : 'danger'">
                  {{ row.status === 'ok' ? '正常' : row.status === 'warn' ? '告警' : '异常' }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column
              prop="latency"
              label="延迟 (ms)"
            />
            <el-table-column
              prop="observationCount"
              :label="t('navigationContent.opsOverview.observationCount')"
            />
            <el-table-column
              prop="errorRate"
              label="错误率"
            />
          </el-table>
        </el-card>
      </el-col>
      <el-col :span="12">
        <el-card header="最近 24h 关键操作">
          <el-table
            :data="recentOps"
            stripe
            max-height="400"
          >
            <el-table-column
              prop="time"
              label="时间"
              width="100"
            />
            <el-table-column
              prop="user"
              label="操作人"
            />
            <el-table-column
              prop="action"
              label="操作"
            />
            <el-table-column
              prop="result"
              label="结果"
            >
              <template #default="{ row }">
                <el-tag
                  :type="row.result === 'success' ? 'success' : 'danger'"
                  size="small"
                >
                  {{ row.result === 'success' ? '成功' : '失败' }}
                </el-tag>
              </template>
            </el-table-column>
          </el-table>
        </el-card>
      </el-col>
    </el-row>
  </div>
</template>

<script setup>
import { computed, ref, onMounted, onUnmounted } from 'vue'
import { useI18n } from 'vue-i18n'
import PageHeader from '@/components/PageHeader.vue'
import { http } from '@/utils/request'
import { getSystemStatus, getOpsStats, getModuleStatus, getRecentOperations } from '@/api/cockpit'
import { listSystemUsers } from '@/api/systemUser'
import { getBootstrap } from '@/utils/bootstrapState'
import { formatNumber } from '@/utils/format'

const { t, locale } = useI18n()
const systemStatus = ref('loading')
const systemStatusText = computed(() => ({
  loading: t('navigationContent.opsOverview.statusLoading'),
  unknown: t('navigationContent.opsOverview.statusNotProvided'),
  ok: t('navigationContent.opsOverview.statusNormal'),
  warn: t('navigationContent.opsOverview.statusWarning'),
  error: t('navigationContent.opsOverview.statusError'),
  forbidden: t('navigationContent.opsOverview.statusForbidden'),
  loadError: t('navigationContent.opsOverview.statusLoadError')
})[systemStatus.value])
const uptime = ref('-')
const stats = ref({ totalUsers: '-', messageRate: '-', inboundRate: '-', outboundRate: '-' })
const userStatsLoadFailed = ref(false)
const moduleStatus = ref([])
const moduleWindow = ref('-')
const recentOps = ref([])
const alertsCount = ref('-')
const alertsLoadFailed = ref(false)

function formatUptime(sec) {
  if (typeof sec === 'string') {
    const trimmed = sec.trim()
    if (/^\d+h [0-5]?\d+m [0-5]?\d+s$/.test(trimmed)) return trimmed
    if (!/^\d+(\.\d+)?$/.test(trimmed)) return '-'
    sec = Number(trimmed)
  }
  if (!Number.isFinite(sec) || sec < 0) return '-'
  const h = Math.floor(sec / 3600)
  const m = Math.floor((sec % 3600) / 60)
  return `${h}h ${m}m`
}

function normalizeSystemStatus(status) {
  if (['healthy', 'ok', '正常'].includes(status)) return 'ok'
  if (['degraded', 'warn', '告警'].includes(status)) return 'warn'
  if (['unhealthy', 'error', '异常'].includes(status)) return 'error'
  return 'unknown'
}

function messageRateOrPlaceholder(rate) {
  return Number.isFinite(rate) && rate >= 0 ? rate : '-'
}

function formatMessageRate(rate) {
  return Number.isFinite(rate) && rate >= 0
    ? formatNumber(rate, locale.value, { maximumFractionDigits: 2 })
    : '-'
}

function mapModules(nodeHealth) {
  if (!Array.isArray(nodeHealth)) return []
  return nodeHealth.map(n => {
    const rate = Number(n.abnormal_rate ?? 0)
    let status = 'ok'
    if (n.status) {
      status = n.status === 'healthy' || n.status === 'ok' ? 'ok'
        : n.status === 'degraded' || n.status === 'warn' ? 'warn' : 'error'
    } else if (Number(n.abnormal ?? 0) > 0 || rate > 0) {
      status = rate >= 0.2 ? 'error' : 'warn'
    }
    return {
      name: n.node_label || n.node || n.channel || n.node_id || n.platform || '-',
      status,
      latency: n.avg_duration_ms ?? n.latency_ms ?? n.avg_latency_ms ?? '-',
      observationCount: n.total ?? '-',
      errorRate: n.abnormal_rate != null ? `${(Number(n.abnormal_rate) * 100).toFixed(1)}%` : (n.error_rate ?? n.failure_rate ?? '-')
    }
  })
}

function fmtAgeMin(ageMin) {
  const n = Number(ageMin)
  if (!Number.isFinite(n) || n < 0) return '-'
  if (n < 60) return `${Math.round(n)} 分钟前`
  if (n < 1440) return `${Math.round(n / 60)} 小时前`
  return `${Math.round(n / 1440)} 天前`
}

function mapRecentOps(anomalies) {
  if (!anomalies) return []
  const rows = []
  const groups = [
    { key: 'sync_gap', label: '同步缺口' },
    { key: 'stuck_reachable', label: '卡死(可达)' },
    { key: 'stuck_unreachable', label: '卡死(不可达)' },
    { key: 'unreachable', label: '不可达' },
    { key: 'node_abnormal', label: '节点异常' }
  ]
  for (const g of groups) {
    const items = anomalies[g.key] || []
    for (const it of items.slice(0, 10)) {
      rows.push({
        time: it.last_seen || it.detected_at || it.updated_at || fmtAgeMin(it.age_min),
        user: it.account_id || it.customer_id || it.conversation_id || '-',
        action: g.label,
        result: 'fail'
      })
    }
  }
  return rows.slice(0, 20)
}

function isForbidden(err) {
  const status = err?.response?.status ?? err?.status
  if (status === 403) return true
  const msg = String(err?.message || err || '')
  return msg.includes('403') || msg.includes('权限不足')
}

async function loadSystemStatus() {
  if (getBootstrap().tenantMode) {
    systemStatus.value = 'forbidden'
    uptime.value = '-'
    return
  }
  try {
    const health = await getSystemStatus()
    systemStatus.value = normalizeSystemStatus(health?.status)
    uptime.value = formatUptime(health?.system_uptime ?? health?.uptime)
  } catch (error) {
    systemStatus.value = isForbidden(error) ? 'forbidden' : 'loadError'
    uptime.value = '-'
  }
}

async function loadUserCount() {
  const users = await listSystemUsers({ page: 1, size: 1 }).catch(() => null)
  const totalUsers = users?.total
  userStatsLoadFailed.value = !Number.isSafeInteger(totalUsers) || totalUsers < 0
  stats.value.totalUsers = userStatsLoadFailed.value ? '-' : totalUsers
}

function reportMetricFailure(error) {
  console.error('load overview partial failure:', error)
}

async function loadMessageRates() {
  const rates = await getOpsStats().catch(reportMetricFailure)
  const inboundRate = messageRateOrPlaceholder(rates?.inbound_rate_per_min)
  const outboundRate = messageRateOrPlaceholder(rates?.outbound_rate_per_min)
  stats.value.inboundRate = inboundRate
  stats.value.outboundRate = outboundRate
  stats.value.messageRate = Number.isFinite(inboundRate) && Number.isFinite(outboundRate) ? inboundRate + outboundRate : '-'
}

async function loadModuleStatus() {
  const health = await getModuleStatus().catch(reportMetricFailure)
  moduleStatus.value = mapModules(health?.nodes)
  moduleWindow.value = health?.window || '-'
}

async function loadRecentOperations() {
  const anomalies = await getRecentOperations(20).catch(reportMetricFailure)
  recentOps.value = mapRecentOps(anomalies)
}

async function loadAlertCount() {
  try {
    const alertsRes = await http.get('/api/monitor/alerts/unread')
    const count = alertsRes?.count ?? alertsRes?.unread_count
    alertsLoadFailed.value = !Number.isSafeInteger(count) || count < 0
    alertsCount.value = alertsLoadFailed.value ? '-' : count
  } catch {
    alertsCount.value = '-'
    alertsLoadFailed.value = true
  }
}

const pendingMetrics = new Set()
function loadOverview() {
  for (const loadMetric of [loadSystemStatus, loadUserCount, loadMessageRates, loadAlertCount, loadModuleStatus, loadRecentOperations]) {
    if (pendingMetrics.has(loadMetric)) continue
    pendingMetrics.add(loadMetric)
    loadMetric().catch(reportMetricFailure).finally(() => pendingMetrics.delete(loadMetric))
  }
}

let timer = null
onMounted(() => {
  loadOverview()
  timer = setInterval(loadOverview, 30000)
})
onUnmounted(() => {
  if (timer) clearInterval(timer)
})
</script>

<style scoped>
.ops-overview {
  padding: 20px;
}
.status-row { margin-top: 16px; }
.status-card {
  text-align: center;
  padding: 12px 0;
}
.status-card .status-label { font-size: 14px; color: #909399; }
.status-card .status-value { font-size: 32px; font-weight: 600; color: #303133; margin: 12px 0; }
.status-card .status-meta { font-size: 12px; color: #909399; }
.status-ok { border-left: 4px solid #67c23a; }
.status-warn { border-left: 4px solid #e6a23c; }
.status-error { border-left: 4px solid #f56c6c; }
.mt-20 { margin-top: 20px; }
.module-window { margin: 0 0 12px; color: #606266; }
</style>
