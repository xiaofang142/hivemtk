<template>
  <div class="operation-log-page">
    <el-card class="header-card">
      <div>
        <h2>{{ $t('操作日志') }}</h2>
        <p class="subtitle">
          {{ $t('审计追踪所有用户操作记录') }}
        </p>
      </div>
      <div>
        <el-button @click="$router.push('/operationLog/enhanced')">
          增强视图
        </el-button>
        <el-button @click="exportLogs">
          <el-icon><Download /></el-icon>
          {{ $t('导出') }}
        </el-button>
        <el-button @click="refreshData">
          <el-icon><Refresh /></el-icon>
          {{ $t('刷新') }}
        </el-button>
      </div>
    </el-card>

    <el-card>
      <div class="filter-bar">
        <el-input
          v-model="searchKeyword"
          :placeholder="auditText.objectID"
          clearable
          style="width: 200px"
          @keyup.enter="searchLogs"
          @clear="searchLogs"
        />
        <el-select
          v-model="filterModule"
          :placeholder="$t('模块')"
          clearable
          style="width: 150px"
        >
          <el-option
            label="CRM"
            value="crm"
          />
          <el-option
            :label="$t('用户')"
            value="user"
          />
          <el-option
            :label="$t('线索')"
            value="clue"
          />
          <el-option
            :label="$t('营销')"
            value="marketing"
          />
          <el-option
            :label="$t('系统')"
            value="system"
          />
        </el-select>
        <el-select
          v-model="filterAction"
          :placeholder="$t('操作类型')"
          clearable
          style="width: 150px"
        >
          <el-option
            :label="$t('创建')"
            value="create"
          />
          <el-option
            :label="$t('更新')"
            value="update"
          />
          <el-option
            :label="$t('删除')"
            value="delete"
          />
          <el-option
            :label="$t('登录')"
            value="login"
          />
          <el-option
            :label="$t('登出')"
            value="logout"
          />
        </el-select>
        <el-input
          v-model="filterUser"
          :placeholder="$t('操作人')"
          clearable
          style="width: 150px"
          @keyup.enter="searchLogs"
        />
        <el-date-picker
          v-model="dateRange"
          type="daterange"
          range-separator="至"
          start-placeholder="开始"
          end-placeholder="结束"
          value-format="YYYY-MM-DD"
        />
        <el-button
          type="primary"
          @click="searchLogs"
        >
          {{ auditText.search }}
        </el-button>
      </div>

      <el-table
        v-loading="loading"
        :data="logs"
        stripe
      >
        <el-table-column
          prop="id"
          label="ID"
          width="80"
        />
        <el-table-column
          prop="username"
          :label="$t('操作人')"
          width="100"
        />
        <el-table-column
          prop="module"
          :label="$t('模块')"
          width="100"
        >
          <template #default="{ row }">
            <el-tag size="small">
              {{ row.module }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          prop="action"
          label="操作"
          width="100"
        >
          <template #default="{ row }">
            <el-tag
              :type="getActionType(row.action)"
              size="small"
            >
              {{ getActionText(row.action) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          prop="resource"
          label="目标对象"
          min-width="150"
        >
          <template #default="{ row }">
            <span v-if="row.resource_id">{{ row.resource }} #{{ row.resource_id }}</span>
            <span v-else>{{ row.resource }}</span>
          </template>
        </el-table-column>
        <el-table-column
          prop="detail"
          label="操作描述"
          min-width="250"
          show-overflow-tooltip
        />
        <el-table-column
          prop="ip"
          label="IP地址"
          width="130"
        />
        <el-table-column
          prop="user_agent"
          label="浏览器"
          min-width="200"
          show-overflow-tooltip
        />
        <el-table-column
          prop="created_at"
          label="时间"
          width="180"
        >
          <template #default="{ row }">
            {{ fmtTime(row.created_at) }}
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
              @click="viewDetail(row)"
            >
              详情
            </el-button>
          </template>
        </el-table-column>
      </el-table>

      <el-pagination
        v-model:current-page="pagination.page"
        v-model:page-size="pagination.size"
        :total="pagination.total"
        layout="total, prev, pager, next, jumper"
        style="margin-top: 15px; text-align: right"
        @current-change="loadLogs"
      />
    </el-card>

    <el-dialog
      v-model="detailVisible"
      title="日志详情"
      width="700px"
    >
      <el-descriptions
        v-if="currentLog"
        :column="1"
        border
      >
        <el-descriptions-item label="操作人">
          {{ currentLog.username }}
        </el-descriptions-item>
        <el-descriptions-item label="模块">
          {{ currentLog.module }}
        </el-descriptions-item>
        <el-descriptions-item label="操作类型">
          {{ getActionText(currentLog.action) }}
        </el-descriptions-item>
        <el-descriptions-item label="目标对象">
          <span v-if="currentLog.resource_id">{{ currentLog.resource }} #{{ currentLog.resource_id }}</span>
          <span v-else>{{ currentLog.resource }}</span>
        </el-descriptions-item>
        <el-descriptions-item label="操作描述">
          {{ currentLog.detail }}
        </el-descriptions-item>
        <el-descriptions-item label="修改前">
          <pre>{{ currentLog.old_value }}</pre>
        </el-descriptions-item>
        <el-descriptions-item label="修改后">
          <pre>{{ currentLog.new_value }}</pre>
        </el-descriptions-item>
        <el-descriptions-item label="IP地址">
          {{ currentLog.ip }}
        </el-descriptions-item>
        <el-descriptions-item label="浏览器">
          {{ currentLog.user_agent }}
        </el-descriptions-item>
        <el-descriptions-item label="时间">
          {{ fmtTime(currentLog.created_at) }}
        </el-descriptions-item>
      </el-descriptions>
    </el-dialog>
  </div>
</template>

<script setup>
import i18n from '@/i18n'

import { ref, computed, onMounted } from 'vue'
import { ElMessage } from 'element-plus'
import { Download, Refresh } from '@element-plus/icons-vue'
import { getOperationLogs, exportOperationLogs, getOperationLogDetail } from '@/api/operationLog.js'
import { fmtTime } from '@/utils/time'
import { isUserReportedError } from '@/utils/errorReporting'

const loading = ref(false)
const searchKeyword = ref('')
const filterModule = ref('')
const filterAction = ref('')
const filterUser = ref('')
const dateRange = ref([])
const logs = ref([])
const pagination = ref({ page: 1, size: 20, total: 0 })
const detailVisible = ref(false)
const currentLog = ref(null)

const auditText = computed(() => String(i18n.global.locale.value).startsWith('en')
  ? { objectID: 'Object or batch ID', search: 'Search' }
  : { objectID: '对象或批次编号', search: '查询' })

function logFilters(exporting = false) {
  const params = {}
  if (searchKeyword.value.trim()) params.resource_id = searchKeyword.value.trim()
  if (filterUser.value.trim()) params.user = filterUser.value.trim()
  if (filterModule.value) params.module = filterModule.value
  if (filterAction.value) params.action = filterAction.value
  if (dateRange.value?.length === 2) {
    params[exporting ? 'start_date' : 'start_time'] = dateRange.value[0]
    params[exporting ? 'end_date' : 'end_time'] = dateRange.value[1]
  }
  return params
}

const getActionType = (action) => {
  const map = { create: 'success', update: 'primary', delete: 'danger', login: 'warning', logout: 'info' }
  return map[action]
}
const getActionText = (action) => {
  const map = { create: '创建', update: '更新', delete: '删除', login: '登录', logout: '登出' }
  return map[action] || action
}

let requestSequence = 0
const loadLogs = async () => {
  const request = ++requestSequence
  loading.value = true
  try {
    const res = await getOperationLogs({ ...logFilters(), page: pagination.value.page, page_size: pagination.value.size })
    if (request !== requestSequence) return
    logs.value = res?.list || []
    pagination.value.total = res?.total || 0
  } catch (e) {
    if (request !== requestSequence) return
    if (!isUserReportedError(e)) ElMessage.error('加载操作日志失败')
    logs.value = []
    pagination.value.total = 0
  } finally {
    if (request === requestSequence) loading.value = false
  }
}

function searchLogs() {
  pagination.value.page = 1
  return loadLogs()
}

const refreshData = () => loadLogs()

const exportLogs = async () => {
  try {
    const blob = await exportOperationLogs(logFilters(true))
    const url = window.URL.createObjectURL(blob)
    const anchor = document.createElement('a')
    anchor.href = url
    anchor.download = `operation-logs-${new Date().toISOString().slice(0, 10)}.csv`
    document.body.appendChild(anchor)
    anchor.click()
    document.body.removeChild(anchor)
    window.URL.revokeObjectURL(url)
    ElMessage.success(i18n.global.t('导出成功'))
  } catch (error) {
    ElMessage.error('导出失败: ' + (error.message))
  }
}

const viewDetail = async (row) => {
  const res = await getOperationLogDetail(row.id)
  currentLog.value = res
  detailVisible.value = true
}

onMounted(() => loadLogs())
</script>

<style scoped lang="scss">
.operation-log-page { padding: 20px; }
.header-card {
  margin-bottom: 20px;
  :deep(.el-card__body) { display: flex; justify-content: space-between; align-items: center; }
  h2 { margin: 0 0 8px 0; }
  .subtitle { color: #909399; margin: 0; }
}
.filter-bar {
  display: flex;
  gap: 10px;
  margin-bottom: 15px;
  flex-wrap: wrap;
}
</style>
