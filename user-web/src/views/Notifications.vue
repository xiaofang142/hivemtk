<template>
  <div class="notifications-page">
    <el-card
      class="header-card"
      shadow="never"
    >
      <div class="header-content">
        <div>
          <h2>{{ $t('通知中心') }}</h2>
          <p class="subtitle">
            {{ $t('查看来自平台的系统通知、版本公告与重要提醒') }}
          </p>
        </div>
        <div class="header-actions">
          <el-button
            :loading="loading"
            @click="loadList"
          >
            <el-icon><Refresh /></el-icon>
            {{ $t('刷新') }}
          </el-button>
          <el-button
            type="primary"
            :disabled="!hasUnread"
            :loading="marking"
            @click="onMarkAllRead"
          >
            <el-icon><Check /></el-icon>
            {{ $t('全部标记已读') }}
          </el-button>
        </div>
      </div>
    </el-card>

    <el-row
      :gutter="16"
      class="stats-row"
    >
      <el-col :span="6">
        <el-card
          shadow="hover"
          class="stat-card"
        >
          <div class="stat-value">
            {{ stats.total || 0 }}
          </div>
          <div class="stat-label">
            {{ $t('notificationCounts.filteredTotal') }}
          </div>
        </el-card>
      </el-col>
      <el-col :span="6">
        <el-card
          shadow="hover"
          class="stat-card stat-unread"
        >
          <div
            class="stat-value"
            :title="stats.unread === null ? $t('notificationCounts.unavailable') : undefined"
          >
            {{ stats.unread ?? '—' }}
          </div>
          <div class="stat-label">
            {{ $t('notificationCounts.globalUnread') }}
          </div>
        </el-card>
      </el-col>
      <el-col :span="6">
        <el-card
          shadow="hover"
          class="stat-card stat-info"
        >
          <div class="stat-value">
            {{ (stats.byType || {}).info || 0 }}
          </div>
          <div class="stat-label">
            {{ $t('notificationCounts.pageInfo') }}
          </div>
        </el-card>
      </el-col>
      <el-col :span="6">
        <el-card
          shadow="hover"
          class="stat-card stat-warning"
        >
          <div class="stat-value">
            {{ (stats.byType || {}).warning || 0 }}
          </div>
          <div class="stat-label">
            {{ $t('notificationCounts.pageWarnings') }}
          </div>
        </el-card>
      </el-col>
      <el-col :span="6">
        <el-card
          shadow="hover"
          class="stat-card stat-lead"
        >
          <div class="stat-value">
            {{ (stats.byType || {}).supply_chain_lead || 0 }}
          </div>
          <div class="stat-label">
            {{ $t('notificationCounts.pageSupplyChainLeads') }}
          </div>
        </el-card>
      </el-col>
    </el-row>

    <el-card shadow="never">
      <template #header>
        <div class="card-header">
          <el-space>
            <el-select
              v-model="filter.type"
              :placeholder="$t('类型')"
              clearable
              style="width: 140px"
              @change="applyFilter"
            >
              <el-option
                :label="$t('全部')"
                :value="''"
              />
              <el-option
                :label="$t('信息')"
                value="info"
              />
              <el-option
                :label="$t('警告')"
                value="warning"
              />
              <el-option
                :label="$t('错误')"
                value="error"
              />
              <el-option
                :label="$t('成功')"
                value="success"
              />
              <el-option
                :label="$t('公告')"
                value="announcement"
              />
              <el-option
                :label="$t('notifications.platformNotice')"
                value="platform_notice"
              />
              <el-option
                label="线索发现"
                value="lead_discovered"
              />
              <el-option
                label="待归因坏例"
                value="bad_case_pending"
              />
              <el-option
                label="供应链线索"
                value="supply_chain_lead"
              />
            </el-select>
            <el-select
              v-model="filter.level"
              :placeholder="$t('notifications.level')"
              clearable
              style="width: 120px"
              @change="applyFilter"
            >
              <el-option
                :label="$t('全部')"
                :value="''"
              />
              <el-option
                :label="$t('notifications.normal')"
                value="info"
              />
              <el-option
                :label="$t('警告')"
                value="warning"
              />
              <el-option
                :label="$t('notifications.important')"
                value="error"
              />
              <el-option
                :label="$t('成功')"
                value="success"
              />
            </el-select>
            <el-select
              v-model="filter.is_read"
              :placeholder="$t('状态')"
              clearable
              style="width: 120px"
              @change="applyFilter"
            >
              <el-option
                :label="$t('全部')"
                :value="''"
              />
              <el-option
                :label="$t('未读')"
                :value="0"
              />
              <el-option
                :label="$t('已读')"
                :value="1"
              />
            </el-select>
            <el-input
              v-model="filter.keyword"
              :placeholder="$t('搜索标题/内容')"
              clearable
              style="width: 220px"
              @keyup.enter="applyFilter"
              @clear="applyFilter"
            />
          </el-space>
        </div>
      </template>

      <el-table
        v-loading="loading"
        :data="list"
        stripe
      >
        <el-table-column
          label="状态"
          width="70"
          align="center"
        >
          <template #default="{ row }">
            <el-badge
              v-if="!row.is_read"
              is-dot
            />
            <el-icon
              v-else
              color="#10B981"
            >
              <Check />
            </el-icon>
          </template>
        </el-table-column>
        <el-table-column
          label="类型"
          width="100"
          align="center"
        >
          <template #default="{ row }">
            <el-tag
              :type="typeTagType(row.type)"
              size="small"
            >
              {{ typeLabel(row.type) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          label="来源"
          width="90"
          align="center"
        >
          <template #default="{ row }">
            <el-tag
              :type="row.source === 'platform' ? 'primary' : 'info'"
              size="small"
              effect="plain"
            >
              {{ row.source === 'platform' ? $t('平台') : $t('系统') }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          prop="title"
          label="标题"
          min-width="200"
          show-overflow-tooltip
        />
        <el-table-column
          prop="content"
          label="内容"
          min-width="320"
          show-overflow-tooltip
        />
        <el-table-column
          label="时间"
          width="180"
        >
          <template #default="{ row }">
            {{ formatTime(row.created_at || row.createdAt) }}
          </template>
        </el-table-column>
        <el-table-column
          label="操作"
          width="100"
          fixed="right"
        >
          <template #default="{ row }">
            <el-button
              link
              type="primary"
              size="small"
              @click="onView(row)"
            >
              查看
            </el-button>
          </template>
        </el-table-column>
      </el-table>

      <el-pagination
        v-if="total > 10"
        :current-page="page"
        :page-size="pageSize"
        :page-sizes="[10, 20, 50]"
        :total="total"
        layout="total, sizes, prev, pager, next, jumper"
        style="margin-top: 16px; text-align: right"
        @size-change="(s) => { pageSize = s; applyFilter() }"
        @current-change="(p) => { page = p; loadList() }"
      />
    </el-card>

    
    <el-dialog
      v-model="viewVisible"
      :title="current?.title || '通知详情'"
      width="560px"
    >
      <div
        v-if="current"
        class="detail-content"
      >
        <div class="detail-tags">
          <el-tag
            :type="typeTagType(current.type)"
            size="small"
          >
            {{ typeLabel(current.type) }}
          </el-tag>
          <el-tag
            v-if="current.level"
            :type="levelTagType(current.level)"
            size="small"
            effect="plain"
          >
            {{ levelLabel(current.level) }}
          </el-tag>
          <el-tag
            :type="current.source === 'platform' ? 'primary' : 'info'"
            size="small"
            effect="plain"
          >
            {{ current.source === 'platform' ? $t('notifications.fromPlatform') : $t('notifications.systemNotice') }}
          </el-tag>
        </div>
        <h3 class="detail-title">
          {{ current.title }}
        </h3>
        <p class="detail-time">
          {{ formatTime(current.created_at || current.createdAt) }}
        </p>
        <div class="detail-body">
          {{ current.content }}
        </div>
        <div
          v-if="current.link"
          class="detail-link"
        >
          <el-link
            type="primary"
            :href="detailLinkHref"
            :target="detailLinkTarget"
            @click="openDetailLink"
          >
            <el-icon><Link /></el-icon>
            查看详情
          </el-link>
        </div>
      </div>
      <template #footer>
        <el-button @click="viewVisible = false">
          关闭
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import i18n from '@/i18n'

import { ref, reactive, computed, onMounted } from 'vue'
import { ElMessage } from 'element-plus'
import { Refresh, Check, Link } from '@element-plus/icons-vue'
import { useRouter } from 'vue-router'
import { notificationApi } from '@/api/notification'

const router = useRouter()
const loading = ref(false)
void Refresh; void Check; void Link
const marking = ref(false)
const list = ref([])
const total = ref(0)
const page = ref(1)
const pageSize = ref(20)
const filter = reactive({ type: '', level: '', is_read: '', keyword: '' })
let listRequestVersion = 0
let unreadRequestVersion = 0
let pendingUnreadRequestVersion = null
let allReadVersion = 0
const pendingReadIds = new Set()
const readNotificationIds = new Set()

const viewVisible = ref(false)
const current = ref(null)

const internalDetailRoute = (link) => {
  const raw = String(link || '').trim()
  if (!raw) return ''
  if (raw.startsWith('#/')) return raw.slice(1)
  if (raw.startsWith('/')) return raw
  try {
    const parsed = new URL(raw, window.location.origin)
    if (parsed.origin !== window.location.origin) return ''
    if (parsed.hash.startsWith('#/')) return parsed.hash.slice(1)
    return parsed.pathname + parsed.search
  } catch {
    return ''
  }
}
const isExternalLink = (link) => Boolean(String(link || '').trim()) && !internalDetailRoute(link)
const detailLinkHref = computed(() => {
  const link = String(current.value?.link || '')
  return isExternalLink(link) ? link : undefined
})
const detailLinkTarget = computed(() => (isExternalLink(current.value?.link) ? '_blank' : '_self'))
const openDetailLink = () => {
  const route = internalDetailRoute(current.value?.link)
  if (!route || !route.startsWith('/')) return
  viewVisible.value = false
  Promise.resolve(router?.push?.(route)).catch(() => {})
}

const stats = ref({
  total: 0,
  unread: null,
  byType: { info: 0, warning: 0, error: 0, success: 0, announcement: 0, supply_chain_lead: 0 }
})

const hasUnread = computed(() => (stats.value.unread || 0) > 0 || list.value.some(m => !m.is_read))

const typeLabel = (t) => {
  const map = {
    info: '信息',
    warning: '警告',
    error: '错误',
    success: '成功',
    announcement: '公告',
    notification: '通知',
    platform_notice: '平台消息',
    lead_discovered: '线索发现',
    bad_case_pending: '待归因坏例',
    supply_chain_lead: '供应链线索'
  }
  return map[t] || t || '通知'
}

const typeTagType = (t) => {
  const map = { info: 'info', warning: 'warning', error: 'danger', success: 'success', announcement: 'primary', platform_notice: 'primary', lead_discovered: 'success', bad_case_pending: 'warning', supply_chain_lead: 'primary' }
  return map[t] || 'info'
}

const levelLabel = (l) => {
  const map = { info: '普通', warning: '警告', error: '重要', success: '成功' }
  return map[l] || '普通'
}

const levelTagType = (l) => {
  const map = { info: 'info', warning: 'warning', error: 'danger', success: 'success' }
  return map[l] || 'info'
}

const formatTime = (t) => {
  if (!t) return '-'
  return new Date(t).toLocaleString('zh-CN')
}

const loadUnreadCount = async (requestVersion) => {
  if (requestVersion !== unreadRequestVersion) return
  pendingUnreadRequestVersion = requestVersion
  try {
    const unreadCount = await notificationApi.unreadCount()
    if (requestVersion !== unreadRequestVersion) return
    stats.value.unread = Number.isInteger(unreadCount?.count) && unreadCount.count >= 0 ? unreadCount.count : null
  } catch {
    if (requestVersion === unreadRequestVersion) stats.value.unread = null
  } finally {
    if (pendingUnreadRequestVersion === requestVersion) pendingUnreadRequestVersion = null
  }
}

const applyFilter = () => {
  page.value = 1
  return loadList()
}

const loadList = async () => {
  const requestVersion = ++listRequestVersion
  const countVersion = ++unreadRequestVersion
  const readAllVersionAtRequest = allReadVersion
  loading.value = true
  stats.value.unread = null
  try {
    const params = {
      page: page.value,
      page_size: pageSize.value
    };
    if (filter.type) params.type = filter.type
    if (filter.level) params.level = filter.level
    if (filter.is_read === 0 || filter.is_read === 1) params.is_read = filter.is_read
    if (filter.keyword) params.keyword = filter.keyword

    const res = await notificationApi.list(params)
    if (requestVersion !== listRequestVersion) return
    list.value = res?.list || []
    list.value.forEach(notification => {
      if (readNotificationIds.has(notification.id) || readAllVersionAtRequest !== allReadVersion) notification.is_read = true
    })
    total.value = res?.total || list.value.length
    computeStats();
    await loadUnreadCount(countVersion)
  } catch (err) {
    if (requestVersion === listRequestVersion) {
      list.value = []
      total.value = 0
      computeStats()
      ElMessage.error('加载通知失败：' + (err?.message || err))
    }
  } finally {
    if (requestVersion === listRequestVersion) loading.value = false
  }
}

const computeStats = () => {
  stats.value.total = total.value
  const byType = { info: 0, warning: 0, error: 0, success: 0, announcement: 0, platform_notice: 0, supply_chain_lead: 0 }
  list.value.forEach(m => {
    const t = m.type || 'info'
    byType[t] = (byType[t] || 0) + 1
  })
  stats.value.byType = byType
}

const onView = async (row) => {
  current.value = row
  viewVisible.value = true
  if (row.is_read || pendingReadIds.has(row.id) || readNotificationIds.has(row.id)) return
  pendingReadIds.add(row.id)
  const countVersionAtRequest = unreadRequestVersion
  const readAllVersionAtRequest = allReadVersion
  try {
    await notificationApi.markRead(row.id)
    readNotificationIds.add(row.id)
    row.is_read = true
    list.value.forEach(notification => {
      if (notification.id === row.id) notification.is_read = true
    })
    if (current.value?.id === row.id) current.value.is_read = true
    if (readAllVersionAtRequest !== allReadVersion) return
    if (filter.is_read === 0) {
      if (page.value > 1 && list.value.length === 1 && list.value[0].id === row.id) page.value -= 1
      await loadList()
      return
    }
    const requiresFreshCount = countVersionAtRequest !== unreadRequestVersion || loading.value || pendingUnreadRequestVersion === unreadRequestVersion
    const requestVersion = ++unreadRequestVersion
    if (requiresFreshCount) {
      stats.value.unread = null
      await loadUnreadCount(requestVersion)
    } else if (stats.value.unread !== null) {
      stats.value.unread = Math.max(0, stats.value.unread - 1)
    }
  } catch {
    return
  } finally {
    pendingReadIds.delete(row.id)
  }
}

const onMarkAllRead = async () => {
  marking.value = true
  try {
    await notificationApi.markAllRead()
    allReadVersion += 1
    list.value.forEach(notification => {
      notification.is_read = true
      readNotificationIds.add(notification.id)
    })
    if (filter.is_read === 0) {
      page.value = 1
    }
    await loadList()
    ElMessage.success(i18n.global.t('已全部标记为已读'))
  } catch (err) {
    ElMessage.error('操作失败：' + (err?.message || err))
  } finally {
    marking.value = false
  }
}

onMounted(() => {
  loadList()
})
</script>

<style scoped>
.notifications-page {
  padding: 0;
}
.header-card {
  margin-bottom: 16px;
}
.header-content {
  display: flex;
  justify-content: space-between;
  align-items: center;
}
.header-content h2 {
  margin: 0 0 4px;
  font-size: 20px;
}
.subtitle {
  color: #909399;
  font-size: 13px;
  margin: 0;
}
.stats-row {
  margin-bottom: 16px;
}
.stat-card {
  text-align: center;
  padding: 8px;
}
.stat-value {
  font-size: 28px;
  font-weight: 600;
  color: #303133;
  margin-bottom: 4px;
}
.stat-label {
  font-size: 13px;
  color: #909399;
}
.stat-unread .stat-value { color: #EF4444; }
.stat-info .stat-value { color: #909399; }
.stat-warning .stat-value { color: #F59E0B; }
.stat-lead .stat-value { color: #409EFF; }
.stats-row :deep(.el-col) { flex: 1 1 0 !important; max-width: none !important; }
@media (max-width: 768px) { .stats-row :deep(.el-col) { flex-basis: calc(50% - 16px) !important; } }
.detail-content {
  padding: 8px 0;
}
.detail-tags {
  display: flex;
  align-items: center;
  gap: 8px;
}
.detail-title {
  margin: 12px 0 4px;
  font-size: 16px;
  color: #303133;
}
.detail-time {
  color: #909399;
  font-size: 12px;
  margin: 0 0 16px;
}
.detail-body {
  background: #f5f7fa;
  padding: 12px 16px;
  border-radius: 6px;
  font-size: 14px;
  line-height: 1.6;
  color: #303133;
  white-space: pre-wrap;
  word-break: break-word;
}
.detail-link {
  margin-top: 12px;
}
</style>
