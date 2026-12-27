<template>
  <div class="agent-status-page">
    <el-card class="header-card">
      <div>
        <h2>{{ $t('坐席状态') }}</h2>
        <p class="subtitle">
          {{ $t('维护客服在线状态、当前会话数与接待上限') }}
        </p>
      </div>
      <el-button
        type="primary"
        :disabled="saving || loading"
        @click="openCreate"
      >
        <el-icon><Plus /></el-icon>
        {{ $t('新增坐席') }}
      </el-button>
    </el-card>

    <el-alert
      v-if="loadFailed"
      type="error"
      :closable="false"
      :title="$t('加载坐席失败')"
    >
      <el-button @click="loadAgents">
        {{ $t('重试') }}
      </el-button>
    </el-alert>
    <el-row
      v-else-if="!loading"
      :gutter="20"
      class="stat-row"
    >
      <el-col :span="6">
        <el-card>
          <div class="stat-item">
            <div class="stat-label">
              {{ $t('坐席总数') }}
            </div>
            <div class="stat-value">
              {{ agents.length }}
            </div>
          </div>
        </el-card>
      </el-col>
      <el-col :span="6">
        <el-card>
          <div class="stat-item">
            <div class="stat-label">
              {{ $t('在线坐席') }}
            </div>
            <div
              class="stat-value"
              style="color: #10B981"
            >
              {{ onlineCount }}
            </div>
          </div>
        </el-card>
      </el-col>
      <el-col :span="6">
        <el-card>
          <div class="stat-item">
            <div class="stat-label">
              {{ $t('当前会话') }}
            </div>
            <div class="stat-value">
              {{ totalSessions }}
            </div>
          </div>
        </el-card>
      </el-col>
      <el-col :span="6">
        <el-card>
          <div class="stat-item">
            <div class="stat-label">
              {{ $t('离线坐席') }}
            </div>
            <div
              class="stat-value"
              style="color: #EF4444"
            >
              {{ offlineCount }}
            </div>
          </div>
        </el-card>
      </el-col>
    </el-row>

    <el-card v-if="!loadFailed">
      <template #header>
        <div class="card-header">
          <span>{{ $t('坐席列表') }}</span>
          <el-button
            :loading="loading"
            :disabled="saving"
            @click="loadAgents"
          >
            {{ $t('刷新') }}
          </el-button>
          <el-input
            v-model="search"
            :placeholder="$t('搜索姓名/坐席 ID')"
            clearable
            style="width: 240px"
          />
        </div>
      </template>
      <p v-if="agents.length >= 1000">
        {{ $t('agentStatusPage.capped') }}
      </p>
      <el-table
        v-loading="loading"
        :data="filtered"
        :empty-text="loading ? $t('agentStatusPage.loading') : $t('暂无数据')"
        stripe
      >
        <el-table-column
          prop="agent_id"
          :label="$t('agentStatusPage.agentId')"
          width="120"
        />
        <el-table-column
          prop="agent_name"
          :label="$t('agentStatusPage.name')"
          min-width="120"
        />
        <el-table-column
          prop="status"
          :label="$t('状态')"
          width="100"
        >
          <template #default="{ row }">
            <el-tag
              :type="getAgentStatusTagType(row.status)"
              size="small"
            >
              {{ getAgentStatusLabel(row.status) }}
            </el-tag>
            <el-tag
              v-if="row.status !== 'online' && row.auto_online_at"
              type="info"
              size="small"
              effect="plain"
              class="ml-1"
              :title="$t('该坐席在回复客户时自动接通，但未主动上线；在线率与派单仍按真实状态统计')"
            >
              {{ $t('回复时自动上线') }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          prop="active_sessions"
          :label="$t('当前会话')"
          width="100"
          align="center"
        />
        <el-table-column
          prop="max_sessions"
          :label="$t('agentStatusPage.limit')"
          width="100"
          align="center"
        />
        <el-table-column
          prop="last_active_at"
          :label="$t('agentStatusPage.lastActive')"
          min-width="180"
        >
          <template #default="{ row }">
            {{ fmtTime(row.last_active_at || row.online_at) }}
          </template>
        </el-table-column>
        <el-table-column
          :label="$t('操作')"
          width="280"
          fixed="right"
        >
          <template #default="{ row }">
            <el-button
              v-if="row.status !== 'online'"
              link
              type="success"
              :disabled="saving || loading"
              @click="handleGoOnline(row)"
            >
              {{ $t('agentStatusPage.goOnline') }}
            </el-button>
            <el-button
              v-else
              link
              type="warning"
              :disabled="saving || loading || row.active_sessions > 0"
              :title="row.active_sessions > 0 ? $t('agentStatusPage.active') : undefined"
              @click="handleGoOffline(row)"
            >
              {{ $t('agentStatusPage.goOffline') }}
            </el-button>
            <el-button
              link
              type="primary"
              :disabled="saving || loading"
              @click="openStatusDialog(row)"
            >
              {{ $t('agentStatusPage.edit') }}
            </el-button>
            <el-button
              link
              type="info"
              :disabled="saving || loading"
              @click="loadSessions(row)"
            >
              {{ $t('agentStatusPage.sessions') }}
            </el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-dialog
      v-model="createVisible"
      :title="$t('新增坐席')"
      :close-on-click-modal="!saving"
      :close-on-press-escape="!saving"
      :show-close="!saving"
      width="420px"
    >
      <el-form
        :model="createForm"
        :disabled="saving"
        label-width="100px"
      >
        <el-form-item
          :label="$t('agentStatusPage.agentId')"
          required
        >
          <el-input-number
            v-model="createForm.id"
            :min="1"
            :step="1"
            :placeholder="$t('agentStatusPage.placeholder')"
            style="width: 100%"
          />
        </el-form-item>
        <el-form-item
          :label="$t('agentStatusPage.name')"
          required
        >
          <el-input v-model="createForm.name" />
        </el-form-item>
        <el-form-item :label="$t('agentStatusPage.limit')">
          <el-input-number
            v-model="createForm.max_sessions"
            :min="1"
            :max="50"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button
          :disabled="saving"
          @click="createVisible = false"
        >
          {{ $t('取消') }}
        </el-button>
        <el-button
          type="primary"
          :loading="saving"
          @click="submitCreate"
        >
          {{ $t('保存') }}
        </el-button>
      </template>
    </el-dialog>

    <el-dialog
      v-model="statusVisible"
      :title="$t('agentStatusPage.editTitle', { agent: editingAgent?.agent_name, id: editingAgent?.agent_id })"
      :close-on-click-modal="!saving"
      :close-on-press-escape="!saving"
      :show-close="!saving"
      width="380px"
    >
      <p v-if="statusRestriction">
        {{ statusRestriction }}
      </p>
      <el-form
        :model="statusForm"
        :disabled="saving"
        label-width="100px"
      >
        <el-form-item :label="$t('状态')">
          <el-select
            v-model="statusForm.status"
            style="width: 100%"
          >
            <el-option
              :label="$t('在线')"
              value="online"
            />
            <el-option
              :label="$t('忙碌')"
              :disabled="editingAgent?.status === 'offline'"
              value="busy"
            />
            <el-option
              :label="$t('离线')"
              :disabled="Boolean(statusRestriction)"
              value="offline"
            />
          </el-select>
        </el-form-item>
        <el-form-item :label="$t('agentStatusPage.limit')">
          <el-input-number
            v-model="statusForm.max_sessions"
            :disabled="statusForm.status === 'offline'"
            :min="1"
            :max="50"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button
          :disabled="saving"
          @click="statusVisible = false"
        >
          {{ $t('取消') }}
        </el-button>
        <el-button
          type="primary"
          :loading="saving"
          :disabled="!statusAllowed"
          @click="submitStatus"
        >
          {{ $t('保存') }}
        </el-button>
      </template>
    </el-dialog>

    <el-dialog
      v-model="sessionsVisible"
      :title="$t('agentStatusPage.sessionTitle', { agent: currentAgent.agent_name || currentAgent.agent_id })"
      width="640px"
      @close="invalidateSessions"
    >
      <el-alert
        v-if="sessionsFailed"
        type="error"
        :title="$t('加载会话失败')"
        :closable="false"
      >
        <el-button @click="loadSessions(currentAgent)">
          {{ $t('重试') }}
        </el-button>
      </el-alert>
      <el-table
        v-else
        v-loading="sessionsLoading"
        :data="agentSessions"
        :empty-text="sessionsLoading ? $t('agentStatusPage.loading') : $t('暂无数据')"
        stripe
      >
        <el-table-column
          prop="session_id"
          :label="$t('agentStatusPage.sessionId')"
          min-width="100"
        />
        <el-table-column
          prop="user_name"
          :label="$t('客户')"
          min-width="120"
        />
        <el-table-column
          :label="$t('渠道分组')"
          width="100"
        >
          <template #default="{ row }">
            {{ catalog.channelLabel(row.group_code) }}
          </template>
        </el-table-column>
        <el-table-column
          prop="status"
          :label="$t('状态')"
          width="100"
        >
          <template #default="{ row }">
            <el-tag
              :type="getSessionStatusTagType(row.status)"
              size="small"
            >
              {{ getSessionStatusLabel(row.status) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          prop="created_at"
          :label="$t('agentStatusPage.created')"
          min-width="160"
        >
          <template #default="{ row }">
            {{ fmtTime(row.created_at) }}
          </template>
        </el-table-column>
      </el-table>
    </el-dialog>
  </div>
</template>

<script setup>
import i18n from '@/i18n'

import { ref, reactive, computed, onMounted, onUnmounted } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Plus } from '@element-plus/icons-vue'
import {
  listAllAgents,
  createAgent,
  updateAgentStatus,
  goOnline,
  goOffline,
  getAgentSessions
} from '@/api/customerService.js'
import { useChannelCatalogStore } from '@/stores/channelCatalog'
import { isUserReportedError } from '@/utils/errorReporting'
import { fmtTime } from '@/utils/time'
import { AGENT_STATUS, SESSION_STATUS, getStatusLabel, getStatusTagType } from '@/constants/status'

const catalog = useChannelCatalogStore()
const getAgentStatusLabel = status => {
  if (status === 'online') return i18n.global.t('在线')
  if (status === 'busy') return i18n.global.t('忙碌')
  if (status === 'offline') return i18n.global.t('离线')
  return getStatusLabel(status, AGENT_STATUS)
}
const getAgentStatusTagType = status => getStatusTagType(status, AGENT_STATUS)
const getSessionStatusLabel = status => {
  if (status === 'human_handling') return i18n.global.t('agentStatusPage.handling')
  if (status === 'waiting') return i18n.global.t('agentStatusPage.waiting')
  return getStatusLabel(status, SESSION_STATUS)
}
const getSessionStatusTagType = status => {
  if (status === 'human_handling') return 'success'
  if (status === 'waiting') return 'warning'
  return getStatusTagType(status, SESSION_STATUS)
}

const loading = ref(false)
const loadFailed = ref(false)
const saving = ref(false)
const search = ref('')
const agents = ref([])

const createVisible = ref(false)
const createForm = reactive({ id: undefined, name: '', max_sessions: 5 })

const statusVisible = ref(false)
const editingAgent = ref(null)
const statusForm = reactive({ status: '', max_sessions: 5 })
const limitChanged = computed(() => editingAgent.value && statusForm.max_sessions !== editingAgent.value.max_sessions)
const statusRestriction = computed(() => {
  if (editingAgent.value?.status === 'offline') return i18n.global.t('agentStatusPage.offlineOnly')
  if (editingAgent.value?.active_sessions > 0) return i18n.global.t('agentStatusPage.active')
  if (limitChanged.value) return i18n.global.t('agentStatusPage.limitBeforeOffline')
  return ''
})
const statusAllowed = computed(() => {
  if (!editingAgent.value) return false
  if (editingAgent.value.status === 'offline') return statusForm.status === 'online'
  if (statusForm.status === 'offline') return editingAgent.value.active_sessions === 0 && !limitChanged.value
  return ['online', 'busy'].includes(statusForm.status)
})

const sessionsVisible = ref(false)
const sessionsLoading = ref(false)
const sessionsFailed = ref(false)
const agentSessions = ref([])
const currentAgent = ref({})
let sessionRequest = 0

const onlineCount = computed(() => agents.value.filter(agent => agent.status === 'online').length)
const offlineCount = computed(() => agents.value.filter(agent => agent.status === 'offline').length)
const totalSessions = computed(() => agents.value.reduce((total, agent) => total + agent.active_sessions, 0))

const filtered = computed(() => {
  const keyword = search.value.trim().toLowerCase()
  if (!keyword) return agents.value
  return agents.value.filter(
    agent => String(agent.agent_id).includes(keyword) || agent.agent_name.toLowerCase().includes(keyword)
  )
})

const validAgentId = id => Number.isInteger(id) && id > 0 && id <= 4294967295
const validLimit = limit => Number.isInteger(limit) && limit >= 1 && limit <= 50
const validAgent = agent => validAgentId(agent?.agent_id) && typeof agent.agent_name === 'string' &&
  typeof agent.status === 'string' && Number.isInteger(agent.active_sessions) && agent.active_sessions >= 0

const loadAgents = async () => {
  if (loading.value) return
  loading.value = true
  loadFailed.value = false
  try {
    const result = await listAllAgents()
    const rows = Array.isArray(result) ? result : result?.list
    if (!Array.isArray(rows) || !rows.every(validAgent)) throw new TypeError('Invalid agent list')
    agents.value = rows
  } catch {
    loadFailed.value = true
    agents.value = []
  } finally {
    loading.value = false
  }
}

const openCreate = () => {
  Object.assign(createForm, { id: undefined, name: '', max_sessions: 5 })
  createVisible.value = true
}

const saveAgent = async (save, successMessage, failureMessage) => {
  if (saving.value || loading.value) return
  saving.value = true
  try {
    await save()
    ElMessage.success(successMessage)
    createVisible.value = false
    statusVisible.value = false
    await loadAgents()
  } catch (error) {
    if (!isUserReportedError(error)) ElMessage.error(failureMessage)
  } finally {
    saving.value = false
  }
}

const submitCreate = () => {
  const name = createForm.name.trim()
  if (!createForm.id || !name) {
    ElMessage.warning(i18n.global.t('请填写坐席 ID 和姓名'))
    return
  }
  const agentId = createForm.id
  if (!Number.isInteger(agentId) || agentId <= 0) {
    ElMessage.warning(i18n.global.t('坐席 ID 必须为正整数'))
    return
  }
  if (!validAgentId(agentId)) {
    ElMessage.warning(i18n.global.t('agentStatusPage.idRange'))
    return
  }
  if (Array.from(name).length > 100) {
    ElMessage.warning(i18n.global.t('agentStatusPage.nameLength'))
    return
  }
  if (!validLimit(createForm.max_sessions)) {
    ElMessage.warning(i18n.global.t('agentStatusPage.limitRange'))
    return
  }
  return saveAgent(
    () => createAgent({ agent_id: agentId, agent_name: name, max_sessions: createForm.max_sessions }),
    i18n.global.t('坐席已创建'), i18n.global.t('创建失败')
  )
}

const handleGoOnline = row => saveAgent(
  () => goOnline(row.agent_id), i18n.global.t('已上线'), i18n.global.t('上线失败')
)

const handleGoOffline = async row => {
  if (row.active_sessions !== 0) return
  try {
    await ElMessageBox.confirm(
      i18n.global.t('确认将坐席「{name}」下线？下线后将不再接入新会话', { name: row.agent_name || row.agent_id }),
      i18n.global.t('提示'),
      { type: 'warning' }
    )
  } catch {
    return
  }
  return saveAgent(() => goOffline(row.agent_id), i18n.global.t('已下线'), i18n.global.t('下线失败'))
}

const openStatusDialog = (row) => {
  editingAgent.value = row
  statusForm.status = row.status
  statusForm.max_sessions = row.max_sessions
  statusVisible.value = true
}

const submitStatus = () => {
  if (!statusAllowed.value) return
  if (statusForm.status === 'offline') return handleGoOffline(editingAgent.value)
  if (!validLimit(statusForm.max_sessions)) {
    ElMessage.warning(i18n.global.t('agentStatusPage.limitRange'))
    return
  }
  return saveAgent(
    () => updateAgentStatus(editingAgent.value.agent_id, { ...statusForm }),
    i18n.global.t('状态已更新'), i18n.global.t('更新失败')
  )
}

const invalidateSessions = () => {
  sessionRequest++
  agentSessions.value = []
  sessionsLoading.value = false
}

const loadSessions = async (row) => {
  const request = ++sessionRequest
  currentAgent.value = row
  agentSessions.value = []
  sessionsFailed.value = false
  sessionsVisible.value = true
  sessionsLoading.value = true
  try {
    const result = await getAgentSessions(row.agent_id)
    if (request !== sessionRequest) return
    const sessions = Array.isArray(result) ? result : result?.list
    if (!Array.isArray(sessions) || !sessions.every(session => session?.agent_id === row.agent_id &&
      typeof session.session_id === 'string' && session.session_id.trim())) {
      sessionsFailed.value = true
      return
    }
    agentSessions.value = sessions
  } catch {
    if (request === sessionRequest) sessionsFailed.value = true
  } finally {
    if (request === sessionRequest) sessionsLoading.value = false
  }
}

onMounted(() => {
  catalog.ensure()
  loadAgents()
})
onUnmounted(invalidateSessions)
</script>

<style scoped lang="scss">
.agent-status-page { padding: 20px; }
.header-card {
  margin-bottom: 20px;
  :deep(.el-card__body) { display: flex; justify-content: space-between; align-items: center; }
  h2 { margin: 0 0 8px 0; }
  .subtitle { color: #909399; margin: 0; }
}
.stat-row {
  margin-bottom: 20px;
  .stat-item {
    text-align: center;
    .stat-label { color: #909399; font-size: 14px; margin-bottom: 10px; }
    .stat-value { font-size: 28px; font-weight: bold; }
  }
}
.card-header {
  display: flex; flex-wrap: wrap; align-items: center; gap: 12px;
  span:first-child { margin-right: auto; }
}
</style>
