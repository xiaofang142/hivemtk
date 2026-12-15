<template>
  <div class="cohort-path">
    <el-tabs v-model="activeTab">
      <el-tab-pane
        label="Cohort 留存"
        name="cohort"
      >
        <el-card>
          <el-alert
            v-if="cohortStatus !== 'ok'"
            :title="cohortStatusTitle"
            :type="cohortStatus === 'unavailable' ? 'error' : 'warning'"
            show-icon
            :closable="false"
            class="cohort-status-alert"
          />
          <el-empty
            v-if="cohortEmpty && cohortStatus === 'ok'"
            description="暂无留存数据 — 有客户访问后将按周聚合展示"
            :image-size="80"
          />
          <div
            v-show="!cohortEmpty"
            ref="cohortChartRef"
            class="chart"
          />
        </el-card>
      </el-tab-pane>
      <el-tab-pane
        label="行为路径"
        name="path"
      >
        <el-card>
          <el-alert
            v-if="pathFailed"
            type="error"
            title="行为路径暂不可用，请稍后重试"
            show-icon
            :closable="false"
          />
          <el-empty
            v-else-if="pathEmpty"
            description="暂无行为路径数据 — 需要更多会话行为积累"
            :image-size="80"
          />
          <div
            v-show="!pathEmpty"
            ref="pathChartRef"
            class="chart"
          />
        </el-card>
      </el-tab-pane>
    </el-tabs>
  </div>
</template>

<script setup>
import { ref, shallowReactive, onMounted, onBeforeUnmount, nextTick, watch } from 'vue';
import { safeInit, safeDispose } from '@/utils/echarts'
import { http } from '@/utils/request'

const activeTab = ref('cohort')
const cohortChartRef = ref()
const pathChartRef = ref()
const cohortEmpty = ref(false)
const pathEmpty = ref(false)
const pathFailed = ref(false)
const cohortStatus = ref('ok')
const cohortStatusTitle = ref('')
const options = shallowReactive({ cohort: null, path: null })
const charts = new Map()

async function paint(key) {
  await nextTick()
  if (activeTab.value !== key) return
  const el = key === 'cohort' ? cohortChartRef.value : pathChartRef.value
  const option = options[key]
  if (!el || !option) return
  const chart = charts.get(key) || safeInit(el)
  if (!charts.has(key)) {
    charts.set(key, chart)
    chart.setOption(option)
  }
  chart.resize()
}

async function loadCohort() {
  const data = await http.get('/api/analytics/cohort', { period: 'weekly' })
  const days = data.periods || []
  const cohorts = data.cohorts || []
  cohortStatus.value = data.status || 'ok'
  cohortStatusTitle.value = cohortStatus.value === 'unavailable'
    ? '留存统计暂不可用：底层查询失败，请稍后重试'
    : cohortStatus.value === 'partial'
      ? '留存统计部分不可用：部分区间查询失败或尚未成熟，未展示为 0%'
      : ''
  cohortEmpty.value = cohortStatus.value === 'unavailable' || cohorts.every((c) => !c.size)
  if (cohortEmpty.value) return
  const STATE_LABELS = { immature: '未成熟', error: '查询失败', size_error: '样本数不可用', no_cohort: '无样本' }
  options.cohort = {
    tooltip: {
      trigger: 'item',
      formatter: (p) => {
        const [wi, label, value] = p.value
        const row = cohorts.find((c) => c.label === label)
        const state = row && row.retention_states ? row.retention_states[wi] : ''
        const week = days[wi] || `W+${wi}`
        if (value == null) return `${label} · ${week}<br/>${STATE_LABELS[state] || '暂不可得'}`
        return `${label} · ${week}<br/>留存 ${value}%`
      }
    },
    xAxis: { type: 'category', data: days },
    yAxis: { type: 'category', data: cohorts.map((c) => c.label) },
    visualMap: { min: 0, max: 100, calculable: true, orient: 'vertical', left: 'right' },
    series: [{
      type: 'heatmap',
      data: cohorts.flatMap((c) => (c.retention || []).map((r, i) => [i, c.label, r])),
      label: { show: true, formatter: (p) => (p.value[2] == null ? '—' : p.value[2] + '%') }
    }]
  }
  await paint('cohort')
}

function containsCycle(links) {
  const visiting = new Set()
  const visited = new Set()
  function visit(name) {
    if (visiting.has(name)) return true
    if (visited.has(name)) return false
    visiting.add(name)
    if (links.some(link => link.source === name && visit(link.target))) return true
    visiting.delete(name)
    visited.add(name)
    return false
  }
  return links.some(link => visit(link.source))
}

async function loadPath() {
  const path = await http.get('/api/analytics/path', { limit: 5 })
  const links = path.links || []
  const names = new Set(links.flatMap(link => [link.source, link.target]))
  const nodes = (path.nodes || []).filter(node => names.has(node.name))
  pathEmpty.value = !nodes.length
  if (pathEmpty.value) return
  const layout = containsCycle(links) ? {
    type: 'graph', layout: 'circular', symbolSize: 26, edgeSymbol: ['none', 'arrow'],
    label: { show: true, position: 'right' }, lineStyle: { curveness: 0.2 },
    edgeLabel: { show: true, formatter: '{c}' }
  } : { type: 'sankey' }
  options.path = {
    tooltip: {},
    series: [{ ...layout, data: nodes, links }]
  }
  await paint('path')
}

onMounted(() => {
  loadCohort().catch(() => {
    cohortEmpty.value = true
    cohortStatus.value = 'unavailable'
    cohortStatusTitle.value = '留存统计暂不可用，请稍后重试'
  })
  loadPath().catch(() => {
    pathEmpty.value = true
    pathFailed.value = true
  })
})
onBeforeUnmount(() => {
  charts.forEach(chart => safeDispose(chart))
  charts.clear()
})
watch(activeTab, paint)
</script>

<style scoped>
.cohort-path { padding: 16px; }
.chart { width: 100%; height: 480px; }
.cohort-status-alert { margin-bottom: 12px; }
</style>
