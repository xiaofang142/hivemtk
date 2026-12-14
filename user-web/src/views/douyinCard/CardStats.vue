<template>
  <StatisticsPanel :card-id="cardId">
    <template #details="{ card }">
      <div class="card-info-section">
        <el-image
          v-if="card.image_url"
          :src="card.image_url"
          :alt="card.title"
          :preview-src-list="[card.image_url]"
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
            {{ card.id }}
          </el-descriptions-item>
          <el-descriptions-item :label="$t('douyinStats.cardTitle')">
            {{ card.title }}
          </el-descriptions-item>
          <el-descriptions-item :label="$t('状态')">
            <el-tag
              v-if="typeof card.is_active === 'boolean'"
              :type="card.is_active ? 'success' : 'danger'"
            >
              {{ card.is_active ? $t('douyinStats.active') : $t('douyinStats.disabled') }}
            </el-tag>
            <span v-else>—</span>
          </el-descriptions-item>
          <el-descriptions-item :label="$t('douyinStats.created')">
            {{ fmtTime(card.created_at) }}
          </el-descriptions-item>
          <el-descriptions-item
            :label="$t('描述')"
            :span="2"
          >
            {{ card.description || '—' }}
          </el-descriptions-item>
        </el-descriptions>
      </div>
    </template>
    <template #default="{ statistics }">
      <el-card :header="$t('douyinStats.recent')">
        <el-table :data="statistics.recentActivity">
          <el-table-column
            prop="username"
            :label="$t('用户')"
            min-width="100"
          />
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
            prop="ipAddress"
            :label="$t('douyinStats.ip')"
            min-width="140"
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
    </template>
  </StatisticsPanel>
</template>

<script setup>
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import { fmtTime } from '@/utils/time'
import StatisticsPanel from './StatisticsPanel.vue'

const route = useRoute()
const cardId = computed(() => typeof route.params.id === 'string' ? route.params.id : '')
const getActionType = () => 'info'
</script>

<style scoped>
.card-info-section { display: flex; flex-wrap: wrap; gap: 20px; margin-bottom: 20px; }
.el-image { width: min(100%, 240px); height: 200px; }
.el-descriptions { flex: 1 1 420px; min-width: 0; overflow-wrap: anywhere; }
</style>
