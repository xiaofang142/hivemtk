<template>
  <CardViewStatistics
    :title="$t('小红书卡片')"
    list-path="/xiaohongshuCard"
    :days-back="7"
    :read-card="getXiaohongshuCard"
    :read-statistics="readStatistics"
  >
    <template #details="{ card }">
      <div class="chat-message">
        <el-avatar :size="50">
          X
        </el-avatar>
        <div class="message-content">
          <div class="message-header">
            <strong>{{ $t('小红书卡片') }}</strong>
            <span>{{ fmtTime(card.created_at) }}</span>
          </div>
          <h3>{{ card.title }}</h3>
          <p>{{ card.description }}</p>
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
          <el-tag
            v-for="tag in tagsFor(card.tags)"
            :key="tag"
            size="small"
            type="info"
          >
            {{ tag }}
          </el-tag>
        </div>
      </div>
    </template>
    <template #default="{ statistics }">
      <div>{{ $t('访问趋势') }} · {{ $t('douyinStats.scope') }}</div>
      <el-table
        :data="statistics?.dailyStats.slice((page - 1) * pageSize, page * pageSize) ?? []"
        stripe
      >
        <el-table-column
          prop="date"
          :label="$t('日期')"
        />
        <el-table-column
          prop="view"
          :label="$t('浏览量')"
        />
      </el-table>
      <el-pagination
        :current-page="page"
        :page-size="pageSize"
        :page-sizes="[10, 20, 50, 100]"
        :total="statistics?.dailyStats.length ?? 0"
        layout="total, sizes, prev, pager, next, jumper"
        @size-change="changeSize"
        @current-change="page = $event"
      />
    </template>
  </CardViewStatistics>
</template>

<script setup>
import { ref } from 'vue'
import CardViewStatistics from '@/components/CardViewStatistics.vue'
import { normalizeCardViews } from '@/composables/useCardStatistics'
import { getXiaohongshuCard, getXiaohongshuCardStats } from '@/api/xiaohongshuCard'
import { fmtTime } from '@/utils/time'

const page = ref(1)
const pageSize = ref(10)

function tagsFor(tags) {
  const labels = Array.isArray(tags) ? tags : String(tags ?? '').split(',')
  return [...new Set(labels.map(tag => String(tag).trim()).filter(Boolean))]
}

function changeSize(size) {
  pageSize.value = size
  page.value = 1
}

async function readStatistics(id, params) {
  page.value = 1
  const result = await getXiaohongshuCardStats(id, params)
  return normalizeCardViews(id, { cardId: result.cardId, views: result.viewCount, dailyStats: result.dailyStats })
}
</script>

<style scoped>
.chat-message {
  display: flex;
  gap: 12px;
  margin: 0 auto 20px;
  background: var(--el-fill-color-light);
  border-radius: 12px;
  padding: 15px;
  max-width: 600px;
}
.el-avatar { flex-shrink: 0; }
.message-content { flex: 1; min-width: 0; overflow-wrap: anywhere; padding: 12px; border-radius: 12px; background: var(--el-bg-color); }
.message-header { display: flex; justify-content: space-between; flex-wrap: wrap; gap: 8px; }
.message-header strong { color: #ff2442; }
.message-header span { color: var(--el-text-color-secondary); font-size: 12px; }
.el-image { display: block; height: 200px; border-radius: 8px; }
.el-tag { margin: 5px 5px 0 0; }
.el-pagination { flex-wrap: wrap; margin-top: 20px; }
</style>
