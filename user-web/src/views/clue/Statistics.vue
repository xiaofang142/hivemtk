<template>
  <div class="clue-stats-page">
    <el-card
      class="header-card"
      shadow="never"
    >
      <div class="page-header">
        <div class="header-text">
          <h2>{{ $t('线索统计') }}</h2>
          <p class="subtitle">
            线索数量、来源、转化与验证情况一览：指标 + 趋势 + 分布
          </p>
        </div>
        <div class="header-actions">
          <el-date-picker
            v-model="dateRange"
            type="daterange"
            range-separator="至"
            start-placeholder="开始"
            end-placeholder="结束"
            value-format="YYYY-MM-DD"
            style="width: 280px"
          />
          <el-button @click="fetchAll">
            <el-icon><Refresh /></el-icon>刷新
          </el-button>
        </div>
      </div>
    </el-card>

    
    <el-row
      :gutter="16"
      class="stats-row"
    >
      <el-col
        :xs="12"
        :sm="6"
      >
        <el-card
          class="stat-card"
          shadow="never"
        >
          <div
            class="stat-icon"
            style="background: rgba(79,70,229,.1); color: #4F46E5"
          >
            <el-icon :size="22">
              <DataLine />
            </el-icon>
          </div>
          <div class="stat-body">
            <div class="stat-label">
              线索总数
            </div>
            <div class="stat-value">
              {{ summary.total || 0 }}
            </div>
          </div>
        </el-card>
      </el-col>
      <el-col
        :xs="12"
        :sm="6"
      >
        <el-card
          class="stat-card"
          shadow="never"
        >
          <div
            class="stat-icon"
            style="background: rgba(16,185,129,.1); color: #10B981"
          >
            <el-icon :size="22">
              <CircleCheck />
            </el-icon>
          </div>
          <div class="stat-body">
            <div class="stat-label">
              已验证
            </div>
            <div class="stat-value">
              {{ summary.verified || 0 }}
            </div>
            <div class="stat-extra">
              验证率 {{ summary.verifyRate || 0 }}%
            </div>
          </div>
        </el-card>
      </el-col>
      <el-col
        :xs="12"
        :sm="6"
      >
        <el-card
          class="stat-card"
          shadow="never"
        >
          <div
            class="stat-icon"
            style="background: rgba(245,158,11,.1); color: #F59E0B"
          >
            <el-icon :size="22">
              <Warning />
            </el-icon>
          </div>
          <div class="stat-body">
            <div class="stat-label">
              未验证
            </div>
            <div class="stat-value">
              {{ summary.unverified || 0 }}
            </div>
          </div>
        </el-card>
      </el-col>
      <el-col
        v-if="!hasRange"
        :xs="12"
        :sm="6"
      >
        <el-card
          class="stat-card"
          shadow="never"
        >
          <div
            class="stat-icon"
            style="background: rgba(99,102,241,.1); color: #6366F1"
          >
            <el-icon :size="22">
              <Plus />
            </el-icon>
          </div>
          <div class="stat-body">
            <div class="stat-label">
              本月新增
            </div>
            <div class="stat-value">
              {{ summary.thisMonth ?? '—' }}
            </div>
          </div>
        </el-card>
      </el-col>
    </el-row>

    <el-card
      class="chart-card"
      shadow="never"
    >
      <template #header>
        <span>线索角色分布（需求方/供货方/上下游）</span>
      </template>
      <div class="role-grid">
        <div
          v-for="r in roleDisplay"
          :key="r.key"
          class="role-item"
        >
          <div class="role-label">
            {{ r.label }}
          </div>
          <div
            class="role-value"
            :style="{ color: r.color }"
          >
            {{ r.total }}
          </div>
        </div>
      </div>
    </el-card>

    
    <el-row :gutter="16">
      <el-col
        v-show="!hasRange"
        :xs="24"
        :lg="14"
      >
        <el-card
          class="chart-card"
          shadow="never"
        >
          <template #header>
            <div class="card-header">
              <span>每日新增趋势（近 30 天）</span>
              <el-radio-group
                v-model="trendType"
                size="small"
                @change="renderTrend"
              >
                <el-radio-button value="line">
                  折线
                </el-radio-button>
                <el-radio-button value="bar">
                  柱状
                </el-radio-button>
              </el-radio-group>
            </div>
          </template>
          <div
            ref="trendRef"
            class="chart-box"
          />
        </el-card>
      </el-col>
      <el-col
        :xs="24"
        :lg="hasRange ? 24 : 10"
      >
        <el-card
          class="chart-card"
          shadow="never"
        >
          <template #header>
            <span>渠道来源分布</span>
          </template>
          <div
            ref="sourceRef"
            class="chart-box"
          />
        </el-card>
      </el-col>
    </el-row>

    <el-row :gutter="16">
      <el-col
        :xs="24"
        :lg="12"
      >
        <el-card
          class="chart-card"
          shadow="never"
        >
          <template #header>
            <span>线索类型分布</span>
          </template>
          <div
            ref="typeRef"
            class="chart-box"
          />
        </el-card>
      </el-col>
      <el-col
        :xs="24"
        :lg="12"
      >
        <el-card
          class="chart-card"
          shadow="never"
        >
          <template #header>
            <span>验证状态分布</span>
          </template>
          <div
            ref="verifyRef"
            class="chart-box"
          />
        </el-card>
      </el-col>
    </el-row>

    
    <el-card
      class="table-card"
      shadow="never"
    >
      <template #header>
        <span>各类型线索统计</span>
      </template>
      <el-table
        v-loading="loading"
        :data="typeStats"
        stripe
        :empty-text="'暂无统计数据'"
      >
        <el-table-column
          prop="type"
          label="线索类型"
          min-width="140"
        >
          <template #default="{ row }">
            <el-tag size="small">
              {{ getClueType(row.type) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          prop="total"
          label="总数"
          min-width="100"
          align="center"
        />
        <el-table-column
          prop="verify_total"
          label="已验证"
          min-width="100"
          align="center"
        />
        <el-table-column
          prop="unverified"
          label="未验证"
          min-width="100"
          align="center"
        >
          <template #default="{ row }">
            {{ (row.total || 0) - (row.verify_total || 0) }}
          </template>
        </el-table-column>
        <el-table-column
          label="验证率"
          min-width="220"
        >
          <template #default="{ row }">
            <el-progress
              :percentage="row.total ? Math.round(((row.verify_total || 0) * 1000) / row.total) / 10 : 0"
              :stroke-width="10"
              :format="(p) => `${p}%`"
            />
          </template>
        </el-table-column>
        <el-table-column
          v-if="!hasRange"
          prop="today"
          label="今日新增"
          min-width="100"
          align="center"
        />
      </el-table>
    </el-card>
  </div>
</template>

<script setup>
import { ref, computed, onMounted, nextTick, onBeforeUnmount, watch } from 'vue'
import { ElMessage } from 'element-plus'
import i18n from '@/i18n'
import { Refresh, DataLine, CircleCheck, Warning, Plus } from '@element-plus/icons-vue'
import { safeInit } from '@/utils/echarts'
import { clueApi } from '@/api/clue'
import { getLeadMiningClueStats } from '@/api/leadMining'
import { getClueTypeLabel } from '@/constants/cardPlatform';

const dateRange = ref([])
const hasRange = computed(() => dateRange.value?.length === 2 && dateRange.value.every(Boolean))
let statisticsVersion = 0
const loading = ref(false)
const summary = ref({ total: 0, verified: 0, unverified: 0, verifyRate: 0, thisMonth: 0 })
const typeStats = ref([])
const roleStats = ref([])
const roleMeta = [
  { key: 'demand', label: '需求方', color: '#EF4444' },
  { key: 'supply', label: '供货方', color: '#10B981' },
  { key: 'resource', label: '资源方/上下游', color: '#F59E0B' },
  { key: 'broker', label: '中介', color: '#6366F1' },
  { key: 'unknown', label: '未知', color: '#909399' }
]
const roleDisplay = computed(() => {
  const map = new Map((roleStats.value || []).map(r => [String(r.lead_role || 'unknown'), Number(r.total || 0)]))
  return roleMeta.map(m => ({ ...m, total: map.get(m.key) || 0 }))
})
const sourceStats = ref([])
const trendData = ref([])
const trendType = ref('line')

const trendRef = ref(null)
const sourceRef = ref(null)
const typeRef = ref(null)
const verifyRef = ref(null)
const charts = new Map()

const getClueType = (t) => getClueTypeLabel(t)

const fetchClueRows = async (filters, version) => {
  const pageSize = 500
  const maxPages = 20
  const rows = []
  for (let page = 1; page <= maxPages; page += 1) {
    const res = await clueApi.list(page, pageSize, filters)
    if (version !== statisticsVersion) return null
    const list = Array.isArray(res?.list) ? res.list : []
    rows.push(...list)
    const total = Number(res?.total || 0)
    if (total > 0 && rows.length >= total) return rows
    if (list.length < pageSize) return total > rows.length ? null : rows
  }
  return null
}

const fetchRangeStats = async ([startDay, endDay]) => {
  const start = Math.floor(new Date(`${startDay}T00:00:00`).getTime() / 1000)
  const end = Math.floor(new Date(`${endDay}T23:59:59`).getTime() / 1000)
  const res = await clueApi.statisticsRange(start, end)
  const data = res?.data?.data ?? res?.data ?? res
  const stats = data || {}
  return {
    typeStats: Array.isArray(stats.by_type) ? stats.by_type : [],
    lmStats: stats
  }
}

const fetchDailyCounts = async (version) => {
  const now = new Date()
  const today = new Date(now.getFullYear(), now.getMonth(), now.getDate())
  const monthStart = new Date(now.getFullYear(), now.getMonth(), 1)
  const trendStart = new Date(now.getFullYear(), now.getMonth(), now.getDate() - 29)
  const start = Math.floor(Math.min(monthStart.getTime(), trendStart.getTime()) / 1000)
  const rows = await fetchClueRows({ start, end: Math.floor(now.getTime() / 1000) }, version)
  if (!rows) return null
  const daily = new Map()
  const todayByType = new Map()
  let monthCount = 0
  for (const row of rows) {
    const d = new Date(Number(row.create_time) * 1000)
    const key = `${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
    daily.set(key, (daily.get(key) || 0) + 1)
    if (d >= monthStart) monthCount += 1
    if (d >= today) {
      const type = String(row.type)
      todayByType.set(type, (todayByType.get(type) || 0) + 1)
    }
  }
  return { daily, monthCount, todayByType }
}

const fetchAll = async () => {
  const version = ++statisticsVersion
  loading.value = true
  try {
    let statsList
    let lm
    let counts
    if (hasRange.value) {
      const ranged = await fetchRangeStats(dateRange.value)
      statsList = ranged.typeStats
      lm = ranged.lmStats
    } else {
      const [statsRes, lmStatsRes] = await Promise.all([
        clueApi.statistics(),
        getLeadMiningClueStats().catch(() => null)
      ])
      statsList = Array.isArray(statsRes) ? statsRes : (statsRes?.list || [])
      lm = lmStatsRes?.data?.data ?? lmStatsRes?.data ?? lmStatsRes
      if (version !== statisticsVersion) return
      counts = await fetchDailyCounts(version).catch(() => null)
    }
    if (version !== statisticsVersion) return
    if (!hasRange.value && (!counts || !lm)) ElMessage.warning(i18n.global.t('获取统计数据失败'))
    typeStats.value = statsList.map((it) => ({
      type: it.type,
      total: Number(it.total || 0),
      verify_total: Number(it.verify_total || 0),
      today: counts ? counts.todayByType.get(String(it.type)) || 0 : '—'
    }))
    roleStats.value = Array.isArray(lm?.by_lead_role) ? lm.by_lead_role : []

    const total = typeStats.value.reduce((s, x) => s + (x.total || 0), 0);
    const verified = typeStats.value.reduce((s, x) => s + (x.verify_total || 0), 0)
    summary.value = {
      total,
      verified,
      unverified: total - verified,
      verifyRate: total ? Math.round((verified * 1000) / total) / 10 : 0,
      thisMonth: counts?.monthCount
    }

    sourceStats.value = Array.isArray(lm?.by_channel) ? lm.by_channel.map(channel => ({
      name: channel.source_channel || '—',
      value: Number(channel.total || 0)
    })) : []
    trendData.value = counts ? buildTrend(counts.daily) : {}

    await nextTick()
    renderAll()
  } catch {
    if (version !== statisticsVersion) return
    ElMessage.warning('后端统计接口暂不可用，已使用空数据展示')
    summary.value = { total: 0, verified: 0, unverified: 0, verifyRate: 0 }
    typeStats.value = []
    roleStats.value = []
    sourceStats.value = []
    trendData.value = []
    await nextTick()
    renderAll()
  } finally {
    if (version === statisticsVersion) loading.value = false
  }
}

const buildTrend = (daily) => {
  const days = 30
  const today = new Date()
  const labels = []
  const values = []
  for (let i = days - 1; i >= 0; i--) {
    const d = new Date(today.getFullYear(), today.getMonth(), today.getDate() - i)
    const m = String(d.getMonth() + 1).padStart(2, '0')
    const day = String(d.getDate()).padStart(2, '0')
    labels.push(`${m}-${day}`)
    values.push(daily.get(`${m}-${day}`) || 0)
  }
  return { labels, values }
}

const renderAll = () => {
  renderTrend()
  renderSource()
  renderType()
  renderVerify()
}

const initChart = (refEl) => {
  if (!refEl) return null
  const existing = charts.get(refEl)
  if (existing) return existing
  const inst = safeInit(refEl)
  if (inst) charts.set(refEl, inst)
  return inst
}

const renderTrend = () => {
  if (hasRange.value) return
  const el = trendRef.value
  if (!el) return
  const c = initChart(el)
  if (!c) return
  c.setOption({
    tooltip: { trigger: 'axis' },
    grid: { left: 30, right: 16, top: 20, bottom: 30 },
    xAxis: { type: 'category', data: trendData.value.labels || [] },
    yAxis: { type: 'value' },
    series: [
      {
        type: trendType.value,
        smooth: true,
        data: trendData.value.values || [],
        areaStyle: trendType.value === 'line' ? { opacity: 0.15 } : undefined,
        itemStyle: { color: '#4F46E5' }
      }
    ]
  })
}

const renderSource = () => {
  const el = sourceRef.value
  if (!el) return
  const c = initChart(el)
  if (!c) return
  c.setOption({
    tooltip: { trigger: 'item' },
    legend: { bottom: 0, type: 'scroll' },
    series: [
      {
        type: 'pie',
        radius: ['40%', '70%'],
        avoidLabelOverlap: true,
        data: sourceStats.value,
        label: { formatter: '{b}\n{d}%' }
      }
    ]
  })
}

const renderType = () => {
  const el = typeRef.value
  if (!el) return
  const c = initChart(el)
  if (!c) return
  c.setOption({
    tooltip: { trigger: 'axis' },
    grid: { left: 80, right: 16, top: 20, bottom: 30 },
    xAxis: { type: 'value' },
    yAxis: { type: 'category', data: typeStats.value.map((t) => getClueType(t.type)) },
    series: [
      {
        type: 'bar',
        data: typeStats.value.map((t) => t.total || 0),
        itemStyle: { color: '#10B981' }
      }
    ]
  })
}

const renderVerify = () => {
  const el = verifyRef.value
  if (!el) return
  const c = initChart(el)
  if (!c) return
  const verified = summary.value.verified || 0
  const unverified = summary.value.unverified || 0
  c.setOption({
    tooltip: { trigger: 'item' },
    legend: { bottom: 0 },
    series: [
      {
        type: 'pie',
        radius: ['40%', '70%'],
        data: [
          { name: '已验证', value: verified, itemStyle: { color: '#10B981' } },
          { name: '未验证', value: unverified, itemStyle: { color: '#F59E0B' } }
        ],
        label: { formatter: '{b}\n{d}%' }
      }
    ]
  })
}

const onResize = () => {
  charts.forEach((c) => c && c.resize && c.resize())
}

watch(dateRange, fetchAll)
onMounted(() => {
  fetchAll()
  window.addEventListener('resize', onResize)
})
onBeforeUnmount(() => {
  statisticsVersion++
  window.removeEventListener('resize', onResize)
  charts.forEach((c) => c && c.dispose && c.dispose())
  charts.clear()
})
</script>

<style lang="scss" scoped>
.clue-stats-page {
  padding: 20px;
  display: flex;
  flex-direction: column;
  gap: 16px;

  .header-card {
    .page-header {
      display: flex;
      justify-content: space-between;
      align-items: center;
      gap: 16px;
      flex-wrap: wrap;
      .header-text {
        flex: 1;
        h2 {
          margin: 0;
          font-size: 22px;
          color: #303133;
        }
        .subtitle {
          margin: 6px 0 0;
          font-size: 13px;
          color: #909399;
        }
      }
      .header-actions {
        display: flex;
        gap: 8px;
        align-items: center;
      }
    }
  }

  .stats-row {
    .stat-card {
      display: flex;
      align-items: center;
      gap: 12px;
      .stat-icon {
        width: 48px;
        height: 48px;
        border-radius: 8px;
        display: flex;
        align-items: center;
        justify-content: center;
        flex-shrink: 0;
      }
      .stat-body {
        flex: 1;
        .stat-label {
          font-size: 13px;
          color: #909399;
        }
        .stat-value {
          font-size: 22px;
          font-weight: 600;
          color: #303133;
          line-height: 1.2;
          margin-top: 4px;
        }
        .stat-extra {
          font-size: 12px;
          color: #10B981;
          margin-top: 4px;
        }
      }
    }
  }

  .chart-card {
    .card-header {
      display: flex;
      justify-content: space-between;
      align-items: center;
    }
    .chart-box {
      width: 100%;
      height: 320px;
    }
  }
  .role-grid { display: grid; grid-template-columns: repeat(5, minmax(0, 1fr)); gap: 12px; }
  .role-item { padding: 12px; border: 1px solid #ebeef5; border-radius: 8px; background: #fafafa; }
  .role-label { font-size: 13px; color: #909399; }
  .role-value { font-size: 24px; font-weight: 600; margin-top: 6px; }
}
</style>
