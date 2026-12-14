<template>
  <CardViewStatistics
    :title="$t('TikTok 卡片')"
    list-path="/tiktok/list"
    :days-back="7"
    :read-card="getTikTokCard"
    :read-statistics="readStatistics"
  >
    <template #default="{ statistics }">
      <div>{{ $t('最近活动') }} (Asia/Shanghai)</div>
      <el-table :data="statistics?.recentActivity ?? []">
        <el-table-column
          prop="username"
          :label="$t('用户')"
        />
        <el-table-column :label="$t('操作')">
          <template #default="{ row }">
            <el-tag :type="getActionType(row.action)">
              {{ $t('浏览') }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          prop="ip_address"
          :label="$t('douyinStats.ip')"
        />
        <el-table-column
          prop="created_at"
          :label="$t('时间')"
        />
      </el-table>
    </template>
  </CardViewStatistics>
</template>

<script setup>
import CardViewStatistics from '@/components/CardViewStatistics.vue'
import { normalizeCardViews } from '@/composables/useCardStatistics'
import { getTikTokCard, getTikTokCardStats } from '@/api/tiktokCard'

async function readStatistics(id, { start_date, end_date, group_by }) {
  const result = await getTikTokCardStats(id, { startDate: start_date, endDate: end_date, groupBy: group_by })
  return normalizeCardViews(id, {
    cardId: result.card_id,
    views: result.view_count,
    rangeViews: result.range_views,
    dailyStats: result.daily_stats.map(point => ({ date: point.date, view: point.view_count })),
    recentActivity: result.recent_activity
  })
}

const getActionType = () => 'info'
</script>
