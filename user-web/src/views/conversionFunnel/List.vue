<template>
  <div class="conversion-funnel">
    <el-card class="page-card">
      <div class="page-header">
        <div>
          <h2 class="page-title">
            转化漏斗
          </h2>
          <p class="page-sub">
            访问 → 线索 → 意向 → 会话 → 商机 全链路转化分析
          </p>
        </div>
        <el-date-picker
          v-model="dateRange"
          type="daterange"
          :start-placeholder="$t('ab.startDate')"
          :end-placeholder="$t('ab.endDate')"
        />
        <el-button
          type="primary"
          @click="loadAll"
        >
          刷新
        </el-button>
      </div>

      <el-alert
        v-if="report && report.degraded"
        type="warning"
        :closable="false"
        show-icon
        class="degraded-alert"
        title="数据不完整：部分阶段取数失败，对应数字按 0 上报"
        :description="degradedDetail"
      />

      <el-row
        :gutter="16"
        class="summary-row"
      >
        <el-col :span="6">
          <el-statistic
            title="总进入量"
            :value="summary.totalEnter"
          />
        </el-col>
        <el-col :span="6">
          <el-statistic
            title="转化量(会话)"
            :value="summary.totalConvert"
          />
        </el-col>
        <el-col :span="6">
          <el-statistic
            :title="$t('conversionFunnelPage.overallRatio')"
            :value="summary.overallRate"
            :formatter="summary.overallRate === null ? () => '—' : undefined"
            :suffix="summary.overallRate === null ? '' : '%'"
          />
        </el-col>
        <el-col :span="6">
          <el-statistic
            title="平均流失率"
            :value="summary.avgLossRate"
            :formatter="summary.avgLossRate === null ? () => '—' : undefined"
            :suffix="summary.avgLossRate === null ? '' : '%'"
          />
        </el-col>
      </el-row>

      <el-row
        :gutter="16"
        class="chart-row"
      >
        <el-col :span="14">
          <el-card
            shadow="never"
            header="漏斗图"
          >
            <div
              ref="funnelChart"
              class="chart-box"
            />
          </el-card>
        </el-col>
        <el-col :span="10">
          <el-card
            shadow="never"
            header="阶段明细"
          >
            <el-table
              :data="stageTable"
              stripe
            >
              <el-table-column
                prop="name"
                label="阶段"
              />
              <el-table-column
                prop="count"
                label="数量"
              />
              <el-table-column>
                <template #header>
                  <el-tooltip
                    :content="$t('conversionFunnelPage.tip')"
                    placement="top"
                  >
                    <span>{{ $t('conversionFunnelPage.stageRatio') }}</span>
                  </el-tooltip>
                </template>
                <template #default="{ row }">
                  {{ row.rate === null ? '—' : row.rate.toFixed(1) + '%' }}
                </template>
              </el-table-column>
              <el-table-column label="流失率">
                <template #default="{ row }">
                  {{ row.dropRate === null ? '—' : row.dropRate.toFixed(1) + '%' }}
                </template>
              </el-table-column>
            </el-table>
          </el-card>
        </el-col>
      </el-row>

      <el-card
        shadow="never"
        header="阶段流失分析"
        class="loss-card"
      >
        <el-form inline>
          <el-form-item label="选择阶段">
            <el-select
              v-model="selectedStage"
              placeholder="选择阶段"
              clearable
              style="width: 180px"
              @change="loadLoss"
            >
              <el-option
                v-for="s in stageTable"
                :key="s.stage"
                :label="s.name"
                :value="s.stage"
              />
            </el-select>
          </el-form-item>
          <el-button
            type="primary"
            :disabled="!selectedStage || !stageTable.length"
            @click="loadLoss"
          >
            查询
          </el-button>
        </el-form>
        <el-descriptions
          v-if="loss"
          :column="3"
          border
        >
          <el-descriptions-item label="阶段">
            {{ loss.name }}
          </el-descriptions-item>
          <el-descriptions-item label="数量">
            {{ loss.count }}
          </el-descriptions-item>
          <el-descriptions-item :label="$t('conversionFunnelPage.stageRatio')">
            {{ Number.isFinite(loss.rate) ? loss.rate.toFixed(1) + '%' : '—' }}
          </el-descriptions-item>
          <el-descriptions-item label="平均停留(秒)">
            {{ loss.avgDurationAvailable ? loss.avgDuration.toFixed(1) : '暂无数据' }}
          </el-descriptions-item>
        </el-descriptions>
        <el-table
          v-if="loss && loss.topSources.length"
          :data="loss.topSources"
          stripe
          class="src-table"
        >
          <el-table-column label="来源(账号)">
            <template #default="{ row }">
              {{ shortenSource(row.source) }}
            </template>
          </el-table-column>
          <el-table-column
            prop="count"
            label="数量"
          />
        </el-table>
      </el-card>
    </el-card>
  </div>
</template>

<script>
import { markRaw } from 'vue'
import { ElMessage } from 'element-plus'
import { isUserReportedError } from '@/utils/errorReporting'
import { safeInit } from '@/utils/echarts'
import ConversionFunnelApi from '@/api/conversionFunnel'

const previousStages = { clue: 'visit', intent: 'clue', session: 'intent', opportunity: 'session' }

function reportWindow(range) {
  if (range?.length !== 2) return {}
  const [start, end] = range.map(value => new Date(value))
  start.setHours(0, 0, 0, 0)
  end.setHours(23, 59, 59, 999)
  return { start_time: start.toISOString(), end_time: end.toISOString() }
}

function countByStage(stages, key) {
  const leg = stages.find((s) => s.stage === key)
  return leg ? leg.count || 0 : 0
}

function hasKnownStageCount(report, key) {
  const stages = Array.isArray(report?.stages) ? report.stages : []
  const stage = stages.find(row => row.stage === key)
  const errors = Array.isArray(report?.stage_errors) ? report.stage_errors : []
  return Number.isFinite(stage?.count) && stage.count >= 0 &&
    !errors.some(error => error.stage === key) && (!report?.degraded || errors.length > 0)
}

export default {
  name: 'ConversionFunnelList',
  data() {
    return {
      report: null,
      dateRange: null,
      stageTable: [],
      summary: { totalEnter: 0, totalConvert: 0, overallRate: null, avgLossRate: null },
      selectedStage: 'clue',
      loss: null,
      reportRequestVersion: 0,
      lossRequestVersion: 0,
      funnelChart: null,
      chartInst: null
    }
  },
  computed: {
    degradedDetail() {
      const errs = Array.isArray(this.report?.stage_errors) ? this.report.stage_errors : []
      if (!errs.length) return '具体失败阶段未点名（旧版响应）。'
      return '失败阶段：' + errs.map((e) => e.name || e.stage).join('、')
    }
  },
  watch: {
    dateRange: 'loadAll'
  },
  mounted() {
    const chart = safeInit(this.$refs.funnelChart)
    this.chartInst = chart && markRaw(chart)
    this.loadAll()
  },
  beforeUnmount() {
    this._destroyed = true
    if (this.chartInst) {
      this.chartInst.dispose()
      this.chartInst = null
    }
  },
  methods: {
    shortenSource(source) {
      const text = String(source || '').trim()
      if (!text) return '—'
      if (!text.startsWith('lead:')) return text
      const parts = text.split(':')
      const key = parts.slice(0, 3).join(':')
      const hash = parts[3] || ''
      return hash ? `${key}:${hash.slice(0, 8)}…` : key
    },
    async loadAll() {
      const requestVersion = ++this.reportRequestVersion
      this.lossRequestVersion++
      this.loss = null
      this.report = null
      this.stageTable = []
      this.summary = { totalEnter: 0, totalConvert: 0, overallRate: null, avgLossRate: null }
      this.renderFunnel()
      let res
      try {
        res = await ConversionFunnelApi.getFunnel(reportWindow(this.dateRange))
      } catch (error) {
        if (!this._destroyed && requestVersion === this.reportRequestVersion && !isUserReportedError(error)) ElMessage.error(this.$t('加载失败'))
        return
      }
      if (this._destroyed || requestVersion !== this.reportRequestVersion) return
      this.report = res || {}
      const stages = Array.isArray(this.report.stages) ? this.report.stages : []
      this.stageTable = stages.map(stage => {
        const previous = previousStages[stage.stage]
        const denominator = hasKnownStageCount(this.report, previous) ? countByStage(stages, previous) : 0
        let rate = null
        if (hasKnownStageCount(this.report, stage.stage)) {
          if (stage.stage === 'visit') rate = 100
          else if (denominator > 0) rate = stage.count / denominator * 100
        }
        return { stage: stage.stage, name: stage.name, count: stage.count, rate, dropRate: rate === null ? null : Math.max(0, 100 - rate) }
      })
      const enterCount = countByStage(stages, 'visit')
      const convertCount = countByStage(stages, 'session')
      const lossRatesAvailable = stages.length > 0 && !this.report.degraded &&
        !this.report.stage_errors?.length && stages.every(stage => Number.isFinite(stage.drop_rate))
      this.summary = {
        totalEnter: enterCount,
        totalConvert: convertCount,
        overallRate: enterCount > 0 && hasKnownStageCount(this.report, 'visit') && hasKnownStageCount(this.report, 'session')
          ? (convertCount / enterCount) * 100 : null,
        avgLossRate: lossRatesAvailable ? stages.reduce((sum, stage) => sum + stage.drop_rate, 0) / stages.length : null
      }
      this.renderFunnel()
      this.loadLoss()
    },
    async loadLoss() {
      const requestedStage = this.selectedStage
      const requestedReport = this.report
      const requestVersion = ++this.lossRequestVersion
      this.loss = null
      const reportStage = this.stageTable.find(row => row.stage === requestedStage)
      if (!requestedStage || !reportStage) return
      const window = requestedReport?.start_time && requestedReport?.end_time
        ? { start_time: requestedReport.start_time, end_time: requestedReport.end_time } : {}
      let res
      try {
        res = await ConversionFunnelApi.getStageDetails(requestedStage, window)
      } catch (error) {
        if (!this._destroyed && requestVersion === this.lossRequestVersion && !isUserReportedError(error)) ElMessage.error(this.$t('加载失败'))
        return
      }
      if (this._destroyed || requestVersion !== this.lossRequestVersion ||
        requestedStage !== this.selectedStage || requestedReport !== this.report) return
      if (res?.stage !== requestedStage) return
      const d = res
      const rateAvailable = window.start_time && window.end_time && !d.degraded && Number.isFinite(d.rate)
      this.loss = {
        name: d.name || requestedStage,
        count: hasKnownStageCount(requestedReport, requestedStage) ? reportStage.count : '—',
        rate: rateAvailable ? reportStage.rate : null,
        avgDuration: d.avg_duration_seconds || 0,
        avgDurationAvailable: d.avg_duration_available === true,
        topSources: Array.isArray(d.top_sources) ? d.top_sources : []
      }
    },
    renderFunnel() {
      if (!this.chartInst) return
      this.chartInst.setOption({
        tooltip: { trigger: 'item', formatter: '{b}: {c}' },
        series: [
          {
            type: 'funnel',
            sort: 'none',
            left: '10%',
            width: '65%',
            label: { show: true, position: 'right', formatter: '{b}: {c}' },
            data: this.stageTable.map((s) => ({ name: s.name, value: s.count }))
          }
        ]
      })
    }
  }
}
</script>

<style scoped>
.page-card { padding: 8px; }
.page-header { display: flex; justify-content: space-between; align-items: center; margin-bottom: 16px; gap: 12px; flex-wrap: wrap; }
.page-header :deep(.el-date-editor) { max-width: 360px; margin-left: auto; }
.page-title { margin: 0; font-size: 20px; }
.page-sub { margin: 4px 0 0; color: #909399; font-size: 13px; }
.summary-row { margin-bottom: 16px; }
.chart-row { margin-bottom: 16px; }
.chart-box { height: 320px; }
.loss-card { margin-top: 8px; }
.src-table { margin-top: 12px; }
</style>
