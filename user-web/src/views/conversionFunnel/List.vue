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
            suffix="%"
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
              <!--
                上一阶段为 0 时，后端 rate/drop_rate 都是零值 0——那是「除不出比值」，
                不是「比值真的是 0%」。直接渲染 0.0% 会让「访问 0 → 会话 118」看起来
                像转化率为 0，属于把未定义值当实测值展示（UI 审计实测）。这里显式给 —。
              -->
              <el-table-column>
                <template #header>
                  <el-tooltip
                    :content="$t('conversionFunnelPage.tip')"
                    placement="top"
                  >
                    <span>{{ $t('conversionFunnelPage.stageRatio') }}</span>
                  </el-tooltip>
                </template>
                <template #default="{ row, $index }">
                  <span v-if="$index > 0 && !stageTable[$index - 1].count">—</span>
                  <span v-else>{{ (row.rate || 0).toFixed(1) }}%</span>
                </template>
              </el-table-column>
              <el-table-column label="流失率">
                <template #default="{ row, $index }">
                  <span v-if="$index > 0 && !stageTable[$index - 1].count">—</span>
                  <span v-else>{{ (row.dropRate || 0).toFixed(1) }}%</span>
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
              {{ catalog.channelLabel(row.source) }}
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
import { onMounted } from 'vue'
import { safeInit } from '@/utils/echarts'
import ConversionFunnelApi from '@/api/conversionFunnel'
import { useChannelCatalogStore } from '@/stores/channelCatalog'

// 按阶段名取计数，不按数组下标取。
//
// 这里原先读的是 stages[0] 与 stages[stages.length - 1]：T-P4-06 在末尾接上商机段之后，
// 「最后一段」从会话变成了商机，于是「转化量(会话)」这块 KPI 会把商机数当会话数显示，
// 端到端转化率同时从 访问→会话 悄悄变成 访问→商机 —— 标签没动、口径动了，
// 而且后端加段不会让前端任何一处变红。阶段名是后端的对外契约（词表与响应各有测试钉住），
// 下标不是。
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
  setup() {
    const catalog = useChannelCatalogStore()
    onMounted(() => { catalog.ensure() })
    return { catalog }
  },
  data() {
    return {
      report: null,
      stageTable: [],
      summary: { totalEnter: 0, totalConvert: 0, overallRate: null, avgLossRate: 0 },
      selectedStage: 'clue',
      loss: null,
      reportRequestVersion: 0,
      lossRequestVersion: 0,
      funnelChart: null,
      chartInst: null
    }
  },
  computed: {
    // D-3：降级态的逐段点名文案（stage_errors 来自后端显式降级契约）。
    degradedDetail() {
      const errs = Array.isArray(this.report?.stage_errors) ? this.report.stage_errors : []
      if (!errs.length) return '具体失败阶段未点名（旧版响应）。'
      return '失败阶段：' + errs.map((e) => e.name || e.stage).join('、')
    }
  },
  mounted() {
    this.chartInst = safeInit(this.$refs.funnelChart)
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
    async loadAll() {
      const requestVersion = ++this.reportRequestVersion
      this.lossRequestVersion++
      this.loss = null
      const res = await ConversionFunnelApi.getFunnel({})
      if (this._destroyed || requestVersion !== this.reportRequestVersion) return
      this.report = res || {}
      const stages = Array.isArray(this.report.stages) ? this.report.stages : []
      this.stageTable = stages.map((s) => ({
        stage: s.stage,
        name: s.name,
        count: s.count,
        rate: s.rate || 0,
        dropRate: s.drop_rate || 0
      }))
      const enterCount = countByStage(stages, 'visit')
      const convertCount = countByStage(stages, 'session')
      this.summary = {
        totalEnter: enterCount,
        totalConvert: convertCount,
        overallRate: enterCount > 0 && hasKnownStageCount(this.report, 'visit') && hasKnownStageCount(this.report, 'session')
          ? (convertCount / enterCount) * 100 : null,
        avgLossRate: stages.length ? stages.reduce((a, s) => a + (s.drop_rate || 0), 0) / stages.length : 0
      }
      this.renderFunnel()
      this.loadLoss()
    },
    async loadLoss() {
      const requestedStage = this.selectedStage
      const requestedReport = this.report
      const requestVersion = ++this.lossRequestVersion
      this.loss = null
      if (!requestedStage) return
      const window = requestedReport?.start_time && requestedReport?.end_time
        ? { start_time: requestedReport.start_time, end_time: requestedReport.end_time } : {}
      const res = await ConversionFunnelApi.getStageDetails(requestedStage, window)
      if (this._destroyed || requestVersion !== this.lossRequestVersion ||
        requestedStage !== this.selectedStage || requestedReport !== this.report) return
      const d = res || {}
      const previousStage = { clue: 'visit', intent: 'clue', session: 'intent', opportunity: 'session' }[requestedStage]
      const denominatorAvailable = requestedStage === 'visit' ||
        (hasKnownStageCount(requestedReport, previousStage) && countByStage(requestedReport.stages, previousStage) > 0)
      const rateAvailable = window.start_time && window.end_time && denominatorAvailable &&
        hasKnownStageCount(requestedReport, requestedStage) && !d.degraded && d.stage === requestedStage
      this.loss = {
        name: d.name || requestedStage,
        count: d.count || 0,
        rate: rateAvailable && Number.isFinite(d.rate) ? d.rate : null,
        avgDuration: d.avg_duration_seconds || 0,
        // 后端暂无「阶段停留时长」取数源，会显式回 avg_duration_available=false；
        // 别把 0.0 秒当成实测值展示给用户。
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
.page-header { display: flex; justify-content: space-between; align-items: center; margin-bottom: 16px; }
.page-title { margin: 0; font-size: 20px; }
.page-sub { margin: 4px 0 0; color: #909399; font-size: 13px; }
.summary-row { margin-bottom: 16px; }
.chart-row { margin-bottom: 16px; }
.chart-box { height: 320px; }
.loss-card { margin-top: 8px; }
.src-table { margin-top: 12px; }
</style>
