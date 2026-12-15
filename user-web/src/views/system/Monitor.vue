<template>
  <div class="monitor-page">
    <el-card>
      <template #header>
        <div class="card-header">
          <span>{{ $t('服务器监控') }}</span>
          <el-button
            type="primary"
            :loading="loading"
            @click="load"
          >
            {{ $t('刷新') }}
          </el-button>
        </div>
      </template>

      <el-alert
        v-if="!loading && !metrics"
        :title="$t('获取系统监控数据失败')"
        type="error"
        :closable="false"
      />
      <el-row
        v-if="metrics"
        :gutter="16"
      >
        <el-col
          :md="6"
          :sm="12"
          :xs="24"
        >
          <el-card class="metric-card">
            <div class="metric-title">
              CPU使用率
            </div>
            <div class="metric-value">
              {{ formatPercent(metrics.cpu_usage) }}
            </div>
          </el-card>
        </el-col>
        <el-col
          :md="6"
          :sm="12"
          :xs="24"
        >
          <el-card class="metric-card">
            <div class="metric-title">
              Go 内存占比 (Alloc/Sys)
            </div>
            <div class="metric-value">
              {{ formatPercent(metrics.memory_usage) }}
            </div>
          </el-card>
        </el-col>
        <el-col
          :md="6"
          :sm="12"
          :xs="24"
        >
          <el-card class="metric-card">
            <div class="metric-title">
              磁盘使用率
            </div>
            <div class="metric-value">
              {{ formatPercent(metrics.disk_usage) }}
            </div>
          </el-card>
        </el-col>
        <el-col
          :md="6"
          :sm="12"
          :xs="24"
        >
          <el-card class="metric-card">
            <div class="metric-title">
              Go 协程数
            </div>
            <div class="metric-value">
              {{ isCount(metrics.num_goroutine) ? metrics.num_goroutine : '-' }}
            </div>
          </el-card>
        </el-col>
      </el-row>

      <el-row
        v-if="metrics"
        :gutter="16"
        style="margin-top: 16px"
      >
        <el-col
          :md="6"
          :sm="12"
          :xs="24"
        >
          <el-card class="metric-card">
            <div class="metric-title">
              主机运行时间
            </div>
            <div class="metric-value">
              {{ formatUptime(metrics.uptime) }}
            </div>
          </el-card>
        </el-col>
        <el-col
          :md="6"
          :sm="12"
          :xs="24"
        >
          <el-card class="metric-card">
            <div class="metric-title">
              服务器时间
            </div>
            <div class="metric-value">
              {{ fmtTime(textValue(metrics.server_time)) }}
            </div>
          </el-card>
        </el-col>
        <el-col
          :md="6"
          :sm="12"
          :xs="24"
        >
          <el-card class="metric-card">
            <div class="metric-title">
              主机名
            </div>
            <div class="metric-value">
              {{ textValue(metrics.hostname) || '-' }}
            </div>
          </el-card>
        </el-col>
        <el-col
          :md="6"
          :sm="12"
          :xs="24"
        >
          <el-card class="metric-card">
            <div class="metric-title">
              Go版本
            </div>
            <div class="metric-value">
              {{ textValue(metrics.go_version) || '-' }}
            </div>
          </el-card>
        </el-col>
      </el-row>
    </el-card>
  </div>
</template>

<script setup>
import { ref, onMounted } from 'vue'
import { StatsApi } from '@/api/stats'
import { fmtTime } from '@/utils/time'

const metrics = ref(null)
const loading = ref(false)
const isCount = value => Number.isSafeInteger(value) && value >= 0
const isPercent = value => Number.isFinite(value) && value >= 0 && value <= 100
const formatPercent = value => isPercent(value) ? `${value.toFixed(2)}%` : '-'
const textValue = value => typeof value === 'string' ? value.trim() : ''
const hasMetrics = snapshot => snapshot && (
  [snapshot.cpu_usage, snapshot.memory_usage, snapshot.disk_usage].some(isPercent) ||
  [snapshot.uptime, snapshot.num_goroutine].some(isCount) ||
  [snapshot.hostname, snapshot.go_version].some(textValue) ||
  fmtTime(textValue(snapshot.server_time)) !== '-'
)

const load = async () => {
  if (loading.value) return
  loading.value = true
  metrics.value = null
  try {
    const snapshot = await StatsApi.getSystemInfo()
    if (hasMetrics(snapshot)) metrics.value = snapshot
  } catch {
    metrics.value = null
  } finally {
    loading.value = false
  }
}

const formatUptime = (seconds) => {
  if (!isCount(seconds)) return '-'
  const d = Math.floor(seconds / 86400)
  const h = Math.floor((seconds % 86400) / 3600)
  const m = Math.floor((seconds % 3600) / 60)
  return `${d}天 ${h}小时 ${m}分钟`
}

onMounted(load)
</script>

<style scoped>
.monitor-page { padding: 20px; }
.card-header { display: flex; justify-content: space-between; align-items: center; }
.metric-card { text-align: center; }
.metric-title { color: #909399; font-size: 14px; }
.metric-value { font-size: 22px; font-weight: 600; margin-top: 6px; }
</style>
