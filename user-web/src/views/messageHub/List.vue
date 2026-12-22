<template>
  <div class="message-hub-container">
    <div class="page-header">
      <h2>消息中台 MQ</h2>
      <div class="header-actions">
        <el-button
          type="primary"
          @click="openPushDialog"
        >
          <el-icon><Plus /></el-icon>
          {{ $t('推送消息') }}
        </el-button>
        <el-button @click="loadStats">
          <el-icon><DataAnalysis /></el-icon>
          {{ $t('刷新统计') }}
        </el-button>
      </div>
    </div>

    
    <el-row
      v-loading="statsLoading"
      :gutter="16"
      class="stats-row"
    >
      <el-col :span="4">
        <el-card
          shadow="hover"
          class="stat-card"
        >
          <div class="stat-value">
            {{ stats.total ?? 0 }}
          </div>
          <div class="stat-label">
            {{ $t('消息总数') }}
          </div>
        </el-card>
      </el-col>
      <el-col :span="4">
        <el-card
          shadow="hover"
          class="stat-card stat-inbound"
        >
          <div class="stat-value">
            {{ stats.inbound ?? 0 }}
          </div>
          <div class="stat-label">
            {{ $t('接收消息') }}
          </div>
        </el-card>
      </el-col>
      <el-col :span="4">
        <el-card
          shadow="hover"
          class="stat-card stat-outbound"
        >
          <div class="stat-value">
            {{ stats.outbound ?? 0 }}
          </div>
          <div class="stat-label">
            {{ $t('发送消息') }}
          </div>
        </el-card>
      </el-col>
      <el-col :span="4">
        <el-card
          shadow="hover"
          class="stat-card stat-unread"
        >
          <div class="stat-value">
            {{ stats.unread ?? 0 }}
          </div>
          <div class="stat-label">
            {{ $t('未读消息') }}
          </div>
        </el-card>
      </el-col>
      <el-col :span="4">
        <el-card
          shadow="hover"
          class="stat-card stat-recent"
        >
          <div class="stat-value">
            {{ stats.recent_24h ?? 0 }}
          </div>
          <div class="stat-label">
            近 24h 新增
          </div>
        </el-card>
      </el-col>
      <el-col :span="4">
        <el-card
          shadow="hover"
          class="stat-card stat-platform"
        >
          <div class="stat-value">
            {{ platformCount }}
          </div>
          <div class="stat-label">
            {{ $t('活跃平台数') }}
          </div>
        </el-card>
      </el-col>
    </el-row>

    
    <el-card
      v-if="stats.by_platform && Object.keys(stats.by_platform).length"
      class="platform-card"
      shadow="never"
    >
      <template #header>
        <span>{{ $t('平台消息分布') }}</span>
      </template>
      <div class="platform-bars">
        <div
          v-for="(count, platform) in mergedByPlatform"
          :key="platform"
          class="platform-bar-item"
        >
          <span class="platform-name">{{ catalog.channelLabel(platform) || '-' }}</span>
          <div class="bar-track">
            <div
              class="bar-fill"
              :style="{ width: barWidth(count) + '%' }"
            />
          </div>
          <span class="platform-count">{{ count }}</span>
        </div>
      </div>
    </el-card>

    
    <div class="search-form">
      <el-form
        :inline="true"
        :model="searchForm"
        class="search-form-content"
      >
        <el-form-item label="平台">
          <ChannelSelect
            v-model="searchForm.platform"
            placeholder="全部平台"
            style="width: 140px"
          />
        </el-form-item>
        <el-form-item label="账号 ID">
          <ChannelAccountSelect
            v-model="searchForm.account_id"
            :channel="searchForm.platform"
            placeholder="账号 ID"
            style="width: 160px"
          />
        </el-form-item>
        <el-form-item label="会话 ID">
          <el-input
            v-model="searchForm.conversation_id"
            placeholder="会话 ID"
            clearable
            style="width: 160px"
          />
        </el-form-item>
        <el-form-item label="发送者">
          <el-input
            v-model="searchForm.sender_id"
            placeholder="发送者 ID"
            clearable
            style="width: 140px"
          />
        </el-form-item>
        <el-form-item label="方向">
          <el-select
            v-model="searchForm.direction"
            placeholder="全部"
            clearable
            style="width: 120px"
          >
            <el-option
              label="接收 (inbound)"
              value="inbound"
            />
            <el-option
              label="发送 (outbound)"
              value="outbound"
            />
          </el-select>
        </el-form-item>
        <el-form-item label="类型">
          <el-select
            v-model="searchForm.msg_type"
            placeholder="全部类型"
            clearable
            style="width: 120px"
          >
            <el-option
              v-for="t in msgTypeOptions"
              :key="t"
              :label="t"
              :value="t"
            />
          </el-select>
        </el-form-item>
        <el-form-item label="已读">
          <el-select
            v-model="searchForm.is_read"
            placeholder="全部"
            clearable
            style="width: 100px"
          >
            <el-option
              label="未读"
              value="false"
            />
            <el-option
              label="已读"
              value="true"
            />
          </el-select>
        </el-form-item>
        <el-form-item label="群消息">
          <el-select
            v-model="searchForm.is_group"
            placeholder="全部"
            clearable
            style="width: 100px"
          >
            <el-option
              label="群消息"
              value="true"
            />
            <el-option
              label="单聊"
              value="false"
            />
          </el-select>
        </el-form-item>
        <el-form-item label="关键字">
          <el-input
            v-model="searchForm.keyword"
            placeholder="内容关键字"
            clearable
            style="width: 160px"
          />
        </el-form-item>
        <el-form-item>
          <el-button
            type="primary"
            @click="handleSearch"
          >
            <el-icon><Search /></el-icon>
            搜索
          </el-button>
          <el-button @click="resetSearch">
            <el-icon><RefreshRight /></el-icon>
            重置
          </el-button>
        </el-form-item>
      </el-form>
    </div>

    
    <el-alert
      v-if="statsError"
      :title="statsError"
      type="error"
      :closable="false"
      show-icon
    />
    <el-alert
      v-if="listError"
      :title="listError"
      type="error"
      :closable="false"
      show-icon
    />
    <el-button
      v-if="listError"
      @click="fetchMessageList"
    >
      {{ $t('重试') }}
    </el-button>
    <el-table
      v-loading="loading"
      :data="messageList"
      border
      style="width: 100%"
      @selection-change="handleSelectionChange"
    >
      <el-table-column
        type="selection"
        width="44"
      />
      <el-table-column
        prop="id"
        label="ID"
        width="80"
      />
      <el-table-column
        label="平台"
        width="110"
      >
        <template #default="{ row }">
          <el-tag
            :type="platformTagType(row.platform)"
            size="small"
          >
            {{ catalog.channelLabel(row.platform) || '-' }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column
        label="账号"
        width="120"
        show-overflow-tooltip
      >
        <template #default="{ row }">
          {{ catalog.accountLabel(row.account_id) || '-' }}
        </template>
      </el-table-column>
      <el-table-column
        label="方向"
        width="80"
      >
        <template #default="{ row }">
          <el-tag
            :type="getDirectionTagType(row.direction)"
            size="small"
          >
            {{ getDirectionLabel(row.direction) }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column
        prop="msg_type"
        label="类型"
        width="90"
      >
        <template #default="{ row }">
          <el-tag
            :type="getMsgTypeTagType(row.msg_type)"
            size="small"
            effect="plain"
          >
            {{ getMsgTypeLabel(row.msg_type) }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column
        prop="sender_name"
        label="发送方"
        width="160"
        show-overflow-tooltip
      >
        <template #default="{ row }">
          <!-- M-2 客户头像链路：发送方列展示头像，空头像降级为默认人像图标 -->
          <div class="sender-cell">
            <el-avatar
              :size="22"
              :src="row.sender_avatar || ''"
              class="sender-avatar"
            >
              <el-icon><User /></el-icon>
            </el-avatar>
            <span class="sender-name">{{ row.sender_name || row.sender_id || '-' }}</span>
          </div>
        </template>
      </el-table-column>
      <el-table-column
        prop="receiver_name"
        label="接收方"
        width="140"
        show-overflow-tooltip
      />
      <el-table-column
        prop="content"
        label="内容"
        min-width="240"
        show-overflow-tooltip
      />
      <el-table-column
        label="会话"
        width="120"
        show-overflow-tooltip
      >
        <template #default="{ row }">
          <span>{{ row.conversation_id || '-' }}</span>
          <el-tag
            v-if="row.is_group"
            type="info"
            size="small"
            style="margin-left: 4px"
          >
            群
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column
        label="AI"
        width="70"
      >
        <template #default="{ row }">
          <el-tag
            v-if="row.is_ai_reply"
            type="danger"
            size="small"
          >
            AI
          </el-tag>
          <span v-else>-</span>
        </template>
      </el-table-column>
      <el-table-column
        label="状态"
        width="150"
      >
        <template #default="{ row }">
          <!-- 撤回是**另一个维度**：recalled_at 非空与已读/未读互不影响（后端也没把撤回写进 status，理由见 model.MessageHub 注释）。 -->
          <el-tag
            v-if="row.recalled_at"
            type="info"
            size="small"
            effect="plain"
            :title="$t('messageHubPage.recall.confirmed')"
          >
            {{ $t('messageHubPage.recall.recalled') }}
          </el-tag>
          <!-- CH-37b 刀5：出站「结果不明」行露出（unknown 不冒充已送达/失败；
               治理动作在后端 /api/inbox/outbound-unknown/reconcile，运营从这里看见待办）。 -->
          <el-tag
            v-if="row.direction === 'outbound' && row.status === 'unknown'"
            type="warning"
            size="small"
            title="已提交但结果不明，待人工对账"
          >
            结果不明
          </el-tag>
          <el-tag
            :type="row.is_read ? 'info' : 'danger'"
            size="small"
          >
            {{ row.is_read ? '已读' : '未读' }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column
        prop="sent_at"
        label="发送时间"
        width="170"
      >
        <template #default="{ row }">
          {{ formatTime(row.sent_at) }}
        </template>
      </el-table-column>
      <el-table-column
        label="操作"
        width="220"
        fixed="right"
      >
        <template #default="{ row }">
          <el-button
            type="primary"
            size="small"
            link
            @click="handleViewDetail(row)"
          >
            详情
          </el-button>
          <el-button
            v-if="!row.is_read"
            type="warning"
            size="small"
            link
            @click="handleMarkRead(row)"
          >
            标记已读
          </el-button>
          <!-- 撤回只对出站行出现：入站行是客户发来的，我们没有平台凭据删它（后端同样判，这里只是不让运营点出一个必然 400 的按钮）。 -->
          <el-button
            v-if="row.direction === 'outbound' && !row.recalled_at"
            type="danger"
            size="small"
            link
            :loading="recallingId === row.id"
            @click="handleRecall(row)"
          >
            {{ $t('messageHubPage.recall.action') }}
          </el-button>
        </template>
      </el-table-column>
    </el-table>

    
    <div
      v-if="selectedRows.length"
      class="batch-bar"
    >
      <span>已选 {{ selectedRows.length }} 条</span>
      <el-button
        size="small"
        type="primary"
        @click="handleBatchMarkRead"
      >
        批量标记已读
      </el-button>
    </div>

    
    <div class="pagination-container">
      <el-pagination
        v-model:current-page="pagination.page"
        v-model:page-size="pagination.pageSize"
        :page-sizes="[10, 20, 50, 100]"
        layout="total, sizes, prev, pager, next, jumper"
        :total="pagination.total"
        @size-change="handleSizeChange"
        @current-change="handleCurrentChange"
      />
    </div>

    
    <el-dialog
      v-model="pushDialogVisible"
      title="推送消息到中台"
      width="720px"
      top="5vh"
    >
      <el-form
        ref="pushFormRef"
        :model="pushForm"
        :rules="pushRules"
        label-width="120px"
      >
        <el-form-item
          label="平台"
          prop="platform"
        >
          <ChannelSelect
            v-model="pushForm.platform"
            placeholder="选择平台"
            style="width: 100%"
          />
        </el-form-item>
        <el-form-item
          label="账号 ID"
          prop="account_id"
        >
          <ChannelAccountSelect
            v-model="pushForm.account_id"
            :channel="pushForm.platform"
            placeholder="渠道账号 ID"
          />
        </el-form-item>
        <el-form-item
          label="消息 ID"
          prop="msg_id"
        >
          <el-input
            v-model="pushForm.msg_id"
            placeholder="渠道原始消息 ID（留空自动生成）"
          />
        </el-form-item>
        <el-form-item
          label="方向"
          prop="direction"
        >
          <el-radio-group v-model="pushForm.direction">
            <el-radio value="inbound">
              接收 (inbound)
            </el-radio>
            <el-radio value="outbound">
              发送 (outbound)
            </el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item
          label="消息类型"
          prop="msg_type"
        >
          <el-select
            v-model="pushForm.msg_type"
            placeholder="选择类型"
            style="width: 100%"
          >
            <el-option
              v-for="t in msgTypeOptions"
              :key="t"
              :label="t"
              :value="t"
            />
          </el-select>
        </el-form-item>
        <el-form-item label="发送方 ID">
          <el-input
            v-model="pushForm.sender_id"
            placeholder="发送方 ID"
          />
        </el-form-item>
        <el-form-item label="发送方名称">
          <el-input
            v-model="pushForm.sender_name"
            placeholder="发送方显示名"
          />
        </el-form-item>
        <el-form-item label="接收方 ID">
          <el-input
            v-model="pushForm.receiver_id"
            placeholder="接收方 ID"
          />
        </el-form-item>
        <el-form-item label="接收方名称">
          <el-input
            v-model="pushForm.receiver_name"
            placeholder="接收方显示名"
          />
        </el-form-item>
        <el-form-item label="会话 ID">
          <el-input
            v-model="pushForm.conversation_id"
            placeholder="会话 ID（可选）"
          />
        </el-form-item>
        <el-form-item
          label="内容"
          prop="content"
        >
          <el-input
            v-model="pushForm.content"
            type="textarea"
            :rows="4"
            placeholder="消息内容"
          />
        </el-form-item>
        <el-form-item label="媒体 URL">
          <el-input
            v-model="pushForm.media_url"
            placeholder="图片/文件 URL（可选）"
          />
        </el-form-item>
        <el-form-item label="群消息">
          <el-switch v-model="pushForm.is_group" />
          <el-input
            v-if="pushForm.is_group"
            v-model="pushForm.group_id"
            placeholder="群 ID"
            style="margin-left: 12px; width: 60%"
          />
        </el-form-item>
        <el-form-item label="AI 回复">
          <el-switch v-model="pushForm.is_ai_reply" />
          <el-input
            v-if="pushForm.is_ai_reply"
            v-model="pushForm.ai_agent"
            placeholder="AI Agent 名称"
            style="margin-left: 12px; width: 60%"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="pushDialogVisible = false">
          取消
        </el-button>
        <el-button
          type="primary"
          :loading="pushing"
          @click="submitPush"
        >
          推送
        </el-button>
      </template>
    </el-dialog>

    
    <el-dialog
      v-model="detailDialogVisible"
      title="消息详情"
      width="820px"
      top="5vh"
    >
      <div v-loading="detailLoading">
        <el-alert
          v-if="detailError"
          :title="detailError"
          type="error"
          :closable="false"
          show-icon
        />
        <el-button
          v-if="detailError"
          @click="handleViewDetail({ id: detailId })"
        >
          {{ $t('重试') }}
        </el-button>
        <div v-if="currentMessage.id">
          <el-descriptions
            :column="2"
            border
          >
            <el-descriptions-item label="ID">
              {{ currentMessage.id }}
            </el-descriptions-item>
            <el-descriptions-item label="消息 ID">
              {{ currentMessage.msg_id }}
            </el-descriptions-item>
            <el-descriptions-item label="平台">
              {{ catalog.channelLabel(currentMessage.platform) || '-' }}
            </el-descriptions-item>
            <el-descriptions-item label="账号">
              {{ catalog.accountLabel(currentMessage.account_id) || '-' }}
            </el-descriptions-item>
            <el-descriptions-item label="方向">
              {{ currentMessage.direction === 'inbound' ? '接收' : '发送' }}
            </el-descriptions-item>
            <el-descriptions-item label="类型">
              {{ currentMessage.msg_type }}
            </el-descriptions-item>
            <el-descriptions-item label="发送方">
              <!-- M-2 客户头像链路：详情抽屉展示发送者头像，空头像降级为默认人像图标 -->
              <div class="sender-cell">
                <el-avatar
                  :size="24"
                  :src="currentMessage.sender_avatar || ''"
                  class="sender-avatar"
                >
                  <el-icon><User /></el-icon>
                </el-avatar>
                <span>{{ currentMessage.sender_name || currentMessage.sender_id || '-' }}</span>
              </div>
            </el-descriptions-item>
            <el-descriptions-item label="接收方">
              {{ currentMessage.receiver_name || currentMessage.receiver_id || '-' }}
            </el-descriptions-item>
            <el-descriptions-item label="会话 ID">
              {{ currentMessage.conversation_id || '-' }}
            </el-descriptions-item>
            <el-descriptions-item label="群消息">
              <el-tag
                v-if="currentMessage.is_group"
                type="info"
                size="small"
              >
                是
              </el-tag>
              <span v-else>否</span>
            </el-descriptions-item>
            <el-descriptions-item label="AI 回复">
              <el-tag
                v-if="currentMessage.is_ai_reply"
                type="danger"
                size="small"
              >
                {{ currentMessage.ai_agent || 'AI' }}
              </el-tag>
              <span v-else>否</span>
            </el-descriptions-item>
            <el-descriptions-item label="已读">
              <el-tag
                :type="currentMessage.is_read ? 'info' : 'danger'"
                size="small"
              >
                {{ currentMessage.is_read ? '已读' : '未读' }}
              </el-tag>
            </el-descriptions-item>
            <el-descriptions-item label="发送时间">
              {{ formatTime(currentMessage.sent_at) }}
            </el-descriptions-item>
            <el-descriptions-item :label="$t('messageHubPage.recall.statusLabel')">
              <el-tag
                v-if="currentMessage.recalled_at"
                type="info"
                size="small"
                effect="plain"
              >
                {{ $t('messageHubPage.recall.recalledAt', { time: formatTime(currentMessage.recalled_at) }) }}
              </el-tag>
              <el-tag
                v-else-if="currentMessage.recall_error"
                type="warning"
                size="small"
                :title="currentMessage.recall_error"
              >
                {{ $t('messageHubPage.recall.lastFailed') }}
              </el-tag>
              <span v-else>{{ $t('messageHubPage.recall.notRecalled') }}</span>
            </el-descriptions-item>
            <el-descriptions-item label="读取时间">
              {{ formatTime(currentMessage.read_at) }}
            </el-descriptions-item>
            <el-descriptions-item label="入库时间">
              {{ formatTime(currentMessage.created_at) }}
            </el-descriptions-item>
          </el-descriptions>
          <div class="detail-content-block">
            <div class="detail-content-label">
              消息内容
            </div>
            <div class="detail-content-body">
              {{ currentMessage.content || '(空)' }}
            </div>
          </div>
          <div
            v-if="currentMessage.media_url"
            class="detail-content-block"
          >
            <div class="detail-content-label">
              媒体 URL
            </div>
            <div class="detail-content-body">
              <a
                :href="currentMessage.media_url"
                target="_blank"
              >{{ currentMessage.media_url }}</a>
            </div>
          </div>
          <div
            v-if="currentMessage.extra && Object.keys(currentMessage.extra).length"
            class="detail-content-block"
          >
            <div class="detail-content-label">
              扩展字段
            </div>
            <pre class="detail-content-json">{{ JSON.stringify(currentMessage.extra, null, 2) }}</pre>
          </div>
        </div>
      </div>
    </el-dialog>
  </div>
</template>

<script setup>
import i18n from '@/i18n'

import { ref, reactive, computed, onMounted, onUnmounted, watch } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Plus, Search, RefreshRight, DataAnalysis, User } from '@element-plus/icons-vue'
import { messageHubApi } from '@/api/messageHub'
import { getMyAgent } from '@/api/customerService'
import AgentSocket from '@/utils/agentSocket'
import { getChannelTagType, PLATFORM_GROUP_MEMBERS_REVERSE } from '@/constants/channel';
import { getDirectionLabel, getDirectionTagType } from '@/constants/direction';
import { getMsgTypeLabel, getMsgTypeTagType } from '@/constants/msgType'
import ChannelSelect from '@/components/ChannelSelect.vue'
import ChannelAccountSelect from '@/components/ChannelAccountSelect.vue'
import { useChannelCatalogStore } from '@/stores/channelCatalog'

const catalog = useChannelCatalogStore()
const route = useRoute()

const loading = ref(false)
const statsLoading = ref(false)
const pushing = ref(false)
const detailLoading = ref(false)
const listError = ref('')
const detailError = ref('')
const statsError = ref('')
let listVersion = 0
let detailVersion = 0
let statsVersion = 0
let detailId = null
let disposed = false
const messageList = ref([])
const selectedRows = ref([])
const stats = ref({})
const msgTypeOptions = ref([])

const searchForm = reactive({
  platform: '',
  account_id: '',
  conversation_id: '',
  sender_id: '',
  direction: '',
  msg_type: '',
  is_read: '',
  is_group: '',
  keyword: ''
})

const routeQueryFields = ['account_id', 'conversation_id', 'sender_id']
const readRouteQueryValue = (key) => {
  const raw = route?.query?.[key]
  const value = Array.isArray(raw) ? raw[0] : raw
  return typeof value === 'string' ? value.trim() : ''
}
let appliedRouteQuery = null
const applyRouteQueryFilters = () => {
  const next = {}
  for (const key of routeQueryFields) next[key] = readRouteQueryValue(key)
  if (appliedRouteQuery === null) {
    for (const key of routeQueryFields) {
      if (next[key]) searchForm[key] = next[key]
    }
    appliedRouteQuery = next
    return false
  }
  let changed = false
  for (const key of routeQueryFields) {
    if (next[key] !== appliedRouteQuery[key]) {
      searchForm[key] = next[key]
      changed = true
    }
  }
  appliedRouteQuery = next
  return changed
}
applyRouteQueryFilters()

const pagination = reactive({ page: 1, pageSize: 20, total: 0 })

const mergedByPlatform = computed(() => {
  const src = stats.value.by_platform
  if (!src) return {}
  const out = {}
  for (const [platform, count] of Object.entries(src)) {
    const canonical = PLATFORM_GROUP_MEMBERS_REVERSE[platform] || platform
    out[canonical] = (out[canonical] || 0) + count
  }
  return out
});

const platformCount = computed(() => {
  return Object.keys(mergedByPlatform.value).length
})

const maxPlatformCount = computed(() => {
  const vals = Object.values(mergedByPlatform.value)
  return vals.length ? Math.max(...vals) : 1
})

const barWidth = (count) => {
  if (!maxPlatformCount.value) return 0
  return Math.round((count / maxPlatformCount.value) * 100)
}

const platformTagType = (p) => getChannelTagType(p)

const formatTime = (t) => {
  if (!t) return '-'
  try {
    const d = new Date(t)
    if (isNaN(d.getTime())) return String(t)
    return d.toLocaleString('zh-CN', { hour12: false })
  } catch {
    return String(t)
  }
}

const pushDialogVisible = ref(false);
const pushFormRef = ref(null)
const pushForm = reactive({
  platform: 'wecom',
  account_id: '',
  msg_id: '',
  direction: 'inbound',
  msg_type: 'text',
  sender_id: '',
  sender_name: '',
  receiver_id: '',
  receiver_name: '',
  conversation_id: '',
  content: '',
  media_url: '',
  is_group: false,
  group_id: '',
  is_ai_reply: false,
  ai_agent: ''
})

const pushRules = {
  platform: [{ required: true, message: i18n.global.t('请选择平台'), trigger: 'change' }],
  account_id: [{ required: true, message: i18n.global.t('请输入账号 ID'), trigger: 'blur' }],
  direction: [{ required: true, message: i18n.global.t('请选择方向'), trigger: 'change' }],
  msg_type: [{ required: true, message: i18n.global.t('请选择消息类型'), trigger: 'change' }],
  content: [{ required: true, message: i18n.global.t('请输入消息内容'), trigger: 'blur' }]
}

const detailDialogVisible = ref(false);
const currentMessage = ref({})

let agentSocketInst = null;
let realtimeTimer = null
const scheduleRealtimeRefresh = () => {
  if (realtimeTimer) return
  realtimeTimer = setTimeout(() => {
    realtimeTimer = null
    fetchMessageList()
    loadStats()
  }, 3000)
}
const setupRealtime = async () => {
  if (agentSocketInst) return
  try {
    const me = await getMyAgent()
    const agentId = me?.agent_id || me?.data?.agent_id
    if (!agentId) return
    agentSocketInst = new AgentSocket(agentId, undefined, {
      onNewMessage: scheduleRealtimeRefresh,
      onNewSession: scheduleRealtimeRefresh,
      onSessionUpdate: scheduleRealtimeRefresh,
      onError: (e) => { console.warn('[messageHub ws]', e) }
    })
    agentSocketInst.connect()
  } catch (e) {
    console.warn('[messageHub] agent socket 初始化失败（不阻塞页面）:', e)
  }
}

onMounted(async () => {
  catalog.ensure()
  // /api/message-hub/platforms 仍为本页业务数据（msg_types）来源；渠道下拉/显示已统一到 catalog。
  await loadPlatforms()
  await Promise.all([fetchMessageList(), loadStats()])
  setupRealtime()
})

onUnmounted(() => {
  disposed = true
  listVersion += 1
  detailVersion += 1
  statsVersion += 1
  if (realtimeTimer) { clearTimeout(realtimeTimer); realtimeTimer = null }
  if (agentSocketInst) { agentSocketInst.close(); agentSocketInst = null }
})

const loadPlatforms = async () => {
  try {
    const res = await messageHubApi.getPlatforms()
    // res?. 防同型误报：API 200 但 data 为 null 时 res=null，
    // 直接 res.msg_types 会 TypeError 进 catch 误报「平台选项加载失败」
    // （与 shortLink/List.vue 空数据误报同型，2026-11-13 二次审核补）
    // 这里只取本页业务所需的 msg_types；渠道候选项统一由 catalog 提供。
    msgTypeOptions.value = res?.msg_types || []
  } catch (e) {
    console.error('加载平台列表失败', e)
    ElMessage.error('平台选项加载失败')
  }
}

const loadStats = async () => {
  const version = ++statsVersion
  statsLoading.value = true
  statsError.value = ''
  try {
    const res = await messageHubApi.getStats({})
    if (disposed || version !== statsVersion) return
    stats.value = res || {}
  } catch (e) {
    if (!disposed && version === statsVersion) statsError.value = e?.message || i18n.global.t('加载失败')
  } finally {
    if (!disposed && version === statsVersion) statsLoading.value = false
  }
}

const buildParams = () => {
  const params = {
    page: pagination.page,
    page_size: pagination.pageSize
  }
  if (searchForm.platform) params.platform = searchForm.platform
  if (searchForm.account_id) params.account_id = searchForm.account_id
  if (searchForm.conversation_id) params.conversation_id = searchForm.conversation_id
  if (searchForm.sender_id) params.sender_id = searchForm.sender_id
  if (searchForm.direction) params.direction = searchForm.direction
  if (searchForm.msg_type) params.msg_type = searchForm.msg_type
  if (searchForm.is_read !== '') params.is_read = searchForm.is_read
  if (searchForm.is_group !== '') params.is_group = searchForm.is_group
  if (searchForm.keyword) params.keyword = searchForm.keyword
  return params
}

const fetchMessageList = async () => {
  const version = ++listVersion
  loading.value = true
  listError.value = ''
  selectedRows.value = []
  try {
    const res = await messageHubApi.getMessages(buildParams())
    if (disposed || version !== listVersion) return
    if (!Array.isArray(res?.list) || !Number.isSafeInteger(res.total) || res.total < 0) throw new Error(i18n.global.t('加载失败'))
    messageList.value = res.list
    pagination.total = res.total
  } catch (e) {
    if (disposed || version !== listVersion) return
    messageList.value = []
    pagination.total = 0
    listError.value = e?.message || i18n.global.t('加载失败')
  } finally {
    if (!disposed && version === listVersion) loading.value = false
  }
}

watch(
  () => routeQueryFields.map(key => readRouteQueryValue(key)).join('\u0000'),
  () => {
    if (!applyRouteQueryFilters()) return
    pagination.page = 1
    fetchMessageList()
  }
)

const handleSearch = () => {
  pagination.page = 1
  fetchMessageList()
}

const resetSearch = () => {
  Object.keys(searchForm).forEach(k => { searchForm[k] = '' })
  pagination.page = 1
  fetchMessageList()
}

const handleSizeChange = (v) => {
  pagination.pageSize = v
  pagination.page = 1
  fetchMessageList()
}

const handleCurrentChange = (v) => {
  pagination.page = v
  fetchMessageList()
}

const handleSelectionChange = (rows) => {
  selectedRows.value = rows
}

const handleViewDetail = async (row) => {
  const version = ++detailVersion
  detailId = row.id
  detailDialogVisible.value = true
  detailLoading.value = true
  detailError.value = ''
  currentMessage.value = {}
  try {
    const res = await messageHubApi.getMessageById(row.id)
    if (disposed || version !== detailVersion || !detailDialogVisible.value) return
    if (!res || String(res.id) !== String(row.id)) throw new Error(i18n.global.t('加载失败'))
    currentMessage.value = res
  } catch (error) {
    if (!disposed && version === detailVersion && detailDialogVisible.value) detailError.value = error?.message || i18n.global.t('加载失败')
  } finally {
    if (!disposed && version === detailVersion) detailLoading.value = false
  }
}
watch(detailDialogVisible, visible => { if (!visible) detailVersion += 1 })

const handleMarkRead = async (row) => {
  try {
    await messageHubApi.markRead([row.id])
    ElMessage.success(i18n.global.t('已标记为已读'))
    row.is_read = true
    await Promise.all([fetchMessageList(), loadStats()])
  } catch {
    ElMessage.error(i18n.global.t('标记失败'))
  }
}

const handleBatchMarkRead = async () => {
  if (!selectedRows.value.length) return
  const rows = [...selectedRows.value]
  const ids = rows.map(r => r.id)
  try {
    await messageHubApi.markRead(ids)
    ElMessage.success(`已标记 ${ids.length} 条消息为已读`)
    rows.forEach(r => { r.is_read = true })
    await Promise.all([fetchMessageList(), loadStats()])
  } catch {
    ElMessage.error(i18n.global.t('批量标记失败'))
  }
}

// 撤回（B2）。三条口径：
//   1. 二次确认，因为这是**不可逆的外发动作**（对方聊天窗口里那条会消失）；
//   2. 成功文案区分「这次撤掉的」与「之前就撤过，本次没有出网」（already_recalled）——
//      这两件事对同一条消息的结论一样，但对"我们有没有又打一次平台 API"不同；
//   3. 失败按 HTTP 码分流：409 是可解释的"做不到"（渠道无撤回通道 / 过窗口），
//      其余交给后端文案。
const recallingId = ref(null)
const handleRecall = async (row) => {
  try {
    await ElMessageBox.confirm(
      i18n.global.t('messageHubPage.recall.confirm', { id: row.id, platform: catalog.channelLabel(row.platform) || '-' }),
      i18n.global.t('messageHubPage.recall.confirmTitle'),
      { type: 'warning', confirmButtonText: i18n.global.t('messageHubPage.recall.action'), cancelButtonText: '取消' }
    )
  } catch {
    return
  }
  recallingId.value = row.id
  try {
    // _silent：错误提示由下面按 status 分支自己给，避免拦截器再弹一条一样的
    const res = await messageHubApi.recallMessage(row.id, { _silent: true })
    if (res?.already_recalled) {
      ElMessage.info(i18n.global.t('messageHubPage.recall.already'))
    } else {
      ElMessage.success(i18n.global.t('messageHubPage.recall.success'))
    }
    row.recalled_at = res?.recalled_at || new Date().toISOString()
    row.recall_error = ''
    await Promise.all([fetchMessageList(), loadStats()])
  } catch (e) {
    if (e?.status === 409) {
      ElMessage.warning(e?.message || i18n.global.t('messageHubPage.recall.unsupported'))
    } else if (e?.status === 400) {
      ElMessage.warning(e?.message || i18n.global.t('messageHubPage.recall.inbound'))
    } else {
      ElMessage.error(i18n.global.t('messageHubPage.recall.failed', { reason: e?.message || i18n.global.t('messageHubPage.recall.unknown') }))
    }
    // 失败原因已经落到行上的 recall_error：重拉一次让"上次撤回失败"可见
    await fetchMessageList()
  } finally {
    recallingId.value = null
  }
}

const openPushDialog = () => {
  Object.assign(pushForm, {
    platform: 'wecom',
    account_id: '',
    msg_id: '',
    direction: 'inbound',
    msg_type: 'text',
    sender_id: '',
    sender_name: '',
    receiver_id: '',
    receiver_name: '',
    conversation_id: '',
    content: '',
    media_url: '',
    is_group: false,
    group_id: '',
    is_ai_reply: false,
    ai_agent: ''
  })
  pushDialogVisible.value = true
}

const submitPush = async () => {
  if (pushing.value || !pushFormRef.value) return
  pushing.value = true
  try {
    await pushFormRef.value.validate()
  } catch {
    pushing.value = false
    return
  }
  try {
    const payload = { ...pushForm, account_id: String(pushForm.account_id ?? '') }
    if (!payload.msg_id) {
      payload.msg_id = `manual-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`
    }
    const res = await messageHubApi.pushMessage(payload)
    if (res && res.duplicate) {
      ElMessage.warning(i18n.global.t('消息已存在（幂等去重）'))
    } else {
      ElMessage.success(i18n.global.t('推送成功'))
    }
    pushDialogVisible.value = false
    pagination.page = 1
    await Promise.all([fetchMessageList(), loadStats()])
  } catch (e) {
    ElMessage.error('推送失败: ' + (e?.message || '未知错误'))
  } finally {
    pushing.value = false
  }
}
</script>

<style lang="scss" scoped>
.message-hub-container {
  padding: 20px;

  .page-header {
    display: flex;
    justify-content: space-between;
    align-items: center;
    margin-bottom: 16px;

    h2 {
      margin: 0;
      font-size: 22px;
      color: #303133;
    }

    .header-actions {
      display: flex;
      gap: 8px;
    }
  }

  .stats-row {
    margin-bottom: 16px;

    .stat-card {
      text-align: center;
      padding: 12px 0;

      .stat-value {
        font-size: 26px;
        font-weight: 700;
        color: #303133;
        line-height: 1.2;
      }

      .stat-label {
        font-size: 13px;
        color: #909399;
        margin-top: 4px;
      }

      &.stat-inbound .stat-value { color: #10B981; }
      &.stat-outbound .stat-value { color: #F59E0B; }
      &.stat-unread .stat-value { color: #EF4444; }
      &.stat-recent .stat-value { color: #4F46E5; }
      &.stat-platform .stat-value { color: #909399; }
    }
  }

  .platform-card {
    margin-bottom: 16px;

    .platform-bars {
      display: flex;
      flex-direction: column;
      gap: 8px;
    }

    .platform-bar-item {
      display: flex;
      align-items: center;
      gap: 12px;

      .platform-name {
        width: 100px;
        font-size: 13px;
        color: #606266;
      }

      .bar-track {
        flex: 1;
        height: 14px;
        background: #f5f7fa;
        border-radius: 7px;
        overflow: hidden;
      }

      .bar-fill {
        height: 100%;
        background: linear-gradient(90deg, #4F46E5, #10B981);
        border-radius: 7px;
        transition: width 0.4s ease;
      }

      .platform-count {
        width: 60px;
        text-align: right;
        font-size: 13px;
        color: #303133;
        font-weight: 600;
      }
    }
  }

  .search-form {
    margin-bottom: 16px;
    padding: 14px;
    background-color: #f5f7fa;
    border-radius: 4px;

    .search-form-content {
      margin: 0;
    }
  }

  .batch-bar {
    margin-top: 12px;
    padding: 8px 12px;
    background: #ecf5ff;
    border-radius: 4px;
    display: flex;
    align-items: center;
    gap: 12px;
    color: #4F46E5;
    font-size: 14px;
  }

  .pagination-container {
    margin-top: 16px;
    display: flex;
    justify-content: center;
  }

  .detail-content-block {
    margin-top: 16px;

    .detail-content-label {
      font-size: 13px;
      color: #606266;
      margin-bottom: 8px;
      font-weight: 600;
    }

    .detail-content-body {
      padding: 12px;
      background: #f5f7fa;
      border-radius: 4px;
      line-height: 1.6;
      color: #303133;
      white-space: pre-wrap;
      word-break: break-all;
    }

    .detail-content-json {
      padding: 12px;
      background: #2d2d2d;
      color: #f8f8f2;
      border-radius: 4px;
      font-family: 'Monaco', 'Menlo', monospace;
      font-size: 12px;
      overflow-x: auto;
      margin: 0;
    }
  }
}

/* M-2 客户头像链路：发送方单元格（表格列与详情抽屉共用），空头像降级为默认人像 */
.sender-cell {
  display: flex;
  align-items: center;
  gap: 6px;
  overflow: hidden;

  .sender-avatar {
    flex-shrink: 0;
    background: var(--el-fill-color);
    color: var(--el-text-color-secondary);
  }

  .sender-name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
}
</style>
