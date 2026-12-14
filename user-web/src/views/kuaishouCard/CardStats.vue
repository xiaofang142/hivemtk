<template>
  <CardViewStatistics
    :title="$t('快手卡片统计')"
    list-path="/kuaishouCard"
    :days-back="30"
    :read-card="getKuaishouCard"
    :read-statistics="readStatistics"
    range-total
  >
    <template #default="{ statistics }">
      <div>{{ $t('最近活动') }}（卡片最近 10 条浏览记录，不受日期范围限制）</div>
      <el-table :data="statistics?.recentActivity ?? []">
        <el-table-column :label="$t('用户')">
          <template #default="{ row }">
            {{ row.username || row.ipAddress || '—' }}
          </template>
        </el-table-column>
        <el-table-column :label="$t('操作')">
          <template #default="{ row }">
            <el-tag :type="getActionType(row.action)">
              {{ $t('浏览') }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          prop="ipAddress"
          :label="$t('douyinStats.ip')"
        />
        <el-table-column :label="$t('时间')">
          <template #default="{ row }">
            {{ fmtTime(row.createdAt) }}
          </template>
        </el-table-column>
      </el-table>
    </template>
  </CardViewStatistics>
</template>

<script setup>
import CardViewStatistics from '@/components/CardViewStatistics.vue'
import { normalizeCardViews } from '@/composables/useCardStatistics'
import { getKuaishouCard, getKuaishouCardStats } from '@/api/kuaishouCard'
import { fmtTime } from '@/utils/time'

async function readStatistics(id, params) {
  const result = await getKuaishouCardStats(id, params)
  if (result.recentActivity?.some(row => row.cardId !== Number(id))) throw new Error('Invalid activity')
  return normalizeCardViews(id, { ...result, views: result.totalViews })
}

const getActionType = (action) => {
  const typeMap = { view: 'info' }
  return Object.hasOwn(typeMap, action) ? typeMap[action] : 'info'
}
</script>
