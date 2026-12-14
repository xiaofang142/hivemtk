<template>
  <StatisticsPanel v-slot="{ statistics }">
    <el-card :header="$t('热门卡片')">
      <el-table :data="statistics.popularCards">
        <el-table-column
          :label="$t('douyinStats.cardTitle')"
          min-width="140"
        >
          <template #default="{ row }">
            {{ row.title || `#${row.id}` }}
          </template>
        </el-table-column>
        <el-table-column
          :label="$t('浏览量')"
          min-width="100"
        >
          <template #default="{ row }">
            {{ row.viewCount.toLocaleString() }}
          </template>
        </el-table-column>
        <el-table-column
          :label="$t('操作')"
          min-width="100"
        >
          <template #default="{ row }">
            <el-button
              type="primary"
              link
              @click="router.push(`/douyin-card-stats/${row.id}`)"
            >
              {{ $t('统计') }}
            </el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>
    <el-card :header="$t('douyinStats.recent')">
      <el-table :data="statistics.recentActivity">
        <el-table-column
          :label="$t('douyinStats.cardTitle')"
          min-width="120"
        >
          <template #default="{ row }">
            {{ row.cardTitle || `#${row.cardId}` }}
          </template>
        </el-table-column>
        <el-table-column
          :label="$t('操作')"
          min-width="90"
        >
          <template #default="{ row }">
            <el-tag :type="getActionType(row.action)">
              {{ row.action === 'view' ? $t('浏览') : row.action }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          prop="username"
          :label="$t('用户')"
          min-width="100"
        />
        <el-table-column
          :label="$t('时间')"
          min-width="160"
        >
          <template #default="{ row }">
            {{ fmtTime(row.createdAt) }}
          </template>
        </el-table-column>
      </el-table>
    </el-card>
  </StatisticsPanel>
</template>

<script setup>
import { useRouter } from 'vue-router'
import { fmtTime } from '@/utils/time'
import StatisticsPanel from './StatisticsPanel.vue'

const router = useRouter()
const getActionType = () => 'info'
</script>
