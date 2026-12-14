<template>
  <el-card class="card-statistics">
    <template #header>
      <div class="card-header">
        <span>{{ title }}<template v-if="cardInfo.title"> · {{ cardInfo.title }}</template></span>
        <div class="header-actions">
          <el-button @click="router.push(listPath)">
            {{ $t('返回') }}
          </el-button>
          <el-date-picker
            v-model="dateRange"
            type="daterange"
            value-format="YYYY-MM-DD"
            :range-separator="$t('douyinStats.separator')"
            :start-placeholder="$t('douyinStats.from')"
            :end-placeholder="$t('douyinStats.to')"
            @change="fetchStats"
          />
          <el-select
            v-model="groupBy"
            :aria-label="$t('分组方式')"
            style="width: 120px"
            @change="fetchStats"
          >
            <el-option
              :label="$t('按天')"
              value="day"
            />
            <el-option
              :label="$t('按周')"
              value="week"
            />
            <el-option
              :label="$t('按月')"
              value="month"
            />
          </el-select>
          <el-button
            type="primary"
            :loading="loading"
            @click="refreshData"
          >
            {{ $t('刷新') }}
          </el-button>
        </div>
      </div>
    </template>
    <el-alert
      v-if="errorKey"
      type="warning"
      show-icon
      :closable="false"
      :title="$t(errorKey)"
    />
    <slot
      v-if="cardInfo.id"
      name="details"
      :card="cardInfo"
    >
      <div class="card-info-section">
        <el-image
          v-if="cardInfo.image_url"
          :src="cardInfo.image_url"
          :alt="cardInfo.title"
          :preview-src-list="[cardInfo.image_url]"
          fit="cover"
        >
          <template #error>
            {{ $t('图片加载失败') }}
          </template>
        </el-image>
        <el-descriptions
          :column="2"
          border
        >
          <el-descriptions-item :label="$t('douyinStats.cardId')">
            {{ cardInfo.id }}
          </el-descriptions-item>
          <el-descriptions-item :label="$t('douyinStats.cardTitle')">
            {{ cardInfo.title }}
          </el-descriptions-item>
          <el-descriptions-item :label="$t('状态')">
            <el-tag
              v-if="typeof cardInfo.is_active === 'boolean'"
              :type="cardInfo.is_active ? 'success' : 'danger'"
            >
              {{ cardInfo.is_active ? $t('douyinStats.active') : $t('douyinStats.disabled') }}
            </el-tag>
            <span v-else>—</span>
          </el-descriptions-item>
          <el-descriptions-item :label="$t('douyinStats.created')">
            {{ fmtTime(cardInfo.created_at) }}
          </el-descriptions-item>
          <el-descriptions-item
            :label="$t('描述')"
            :span="2"
          >
            {{ cardInfo.description || '—' }}
          </el-descriptions-item>
        </el-descriptions>
      </div>
    </slot>
    <div v-loading="loading">
      <el-card class="stats-overview">
        <div class="stats-value">
          {{ statistics?.views.toLocaleString() ?? '—' }}
        </div>
        <div v-if="rangeTotal && dateRange?.length === 2">
          {{ $t('浏览量') }} · {{ dateRange[0] }} – {{ dateRange[1] }}
        </div>
        <div v-else>
          {{ $t('总浏览量') }} ({{ $t('全部') }})
        </div>
      </el-card>
      <el-card class="charts-section">
        <template #header>
          <div class="card-header">
            <span>{{ $t('访问趋势') }} (Asia/Shanghai)</span>
            <span v-if="statistics?.rangeViews != null && dateRange?.length === 2">
              {{ dateRange[0] }} – {{ dateRange[1] }} · {{ $t('浏览量') }} {{ statistics.rangeViews.toLocaleString() }}
            </span>
          </div>
        </template>
        <div
          v-if="statistics?.dailyStats.length"
          ref="trendContainer"
          class="chart-container"
        />
        <el-empty
          v-else-if="statistics"
          :description="$t('douyinStats.empty')"
          :image-size="64"
        />
      </el-card>
      <el-card class="bottom-section">
        <slot :statistics="statistics" />
      </el-card>
    </div>
  </el-card>
</template>

<script setup>
import { useRouter } from 'vue-router'
import { fmtTime } from '@/utils/time'
import { useCardStatistics, useCardViewTrend } from '@/composables/useCardStatistics'

const props = defineProps({
  title: { type: String, required: true },
  listPath: { type: String, required: true },
  daysBack: { type: Number, required: true },
  readCard: { type: Function, required: true },
  readStatistics: { type: Function, required: true },
  rangeTotal: Boolean
})
const router = useRouter()
const { cardInfo, statistics, dateRange, groupBy, errorKey, loading, fetchStats, refreshData } = useCardStatistics(props)
const trendContainer = useCardViewTrend(statistics)
</script>

<style scoped>
.card-statistics { margin: 20px; }
.card-header, .header-actions, .card-info-section {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px;
}
.card-header { justify-content: space-between; }
.header-actions { max-width: 100%; }
.el-alert, .card-info-section, .stats-overview, .charts-section { margin-bottom: 20px; }
.el-image { width: min(100%, 240px); height: 200px; }
.el-descriptions { flex: 1 1 420px; min-width: 0; overflow-wrap: anywhere; }
.stats-overview { text-align: center; }
.stats-value { font-size: 24px; font-weight: 600; color: #4f46e5; margin-bottom: 8px; }
.chart-container { height: 320px; }
</style>
