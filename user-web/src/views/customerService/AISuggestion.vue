<template>
  <div class="ai-suggestion-page">
    <el-card class="header-card">
      <div>
        <h2>{{ $t('serviceTools.ai') }}</h2>
        <p class="subtitle">
          {{ $t('serviceTools.aiHint') }}
        </p>
      </div>
    </el-card>

    <el-card>
      <template #header>
        <div class="card-header">
          <el-space>
            <el-input
              v-model="sessionId"
              :placeholder="$t('输入会话 ID 加载建议')"
              style="width: 280px"
              clearable
              @keyup.enter="loadSuggestions"
            />
            <el-button
              type="primary"
              :loading="loading"
              @click="loadSuggestions"
            >
              <el-icon><Search /></el-icon>
              {{ $t('serviceTools.load') }}
            </el-button>
          </el-space>
          <span v-if="loadedSession">{{ $t('serviceTools.session', { id: loadedSession }) }}</span>
        </div>
      </template>

      <el-alert
        v-if="loadFailed"
        type="error"
        :title="$t('加载建议失败')"
        :closable="false"
      >
        <el-button @click="loadSuggestions">
          {{ $t('重试') }}
        </el-button>
      </el-alert>
      <el-table
        v-else
        v-loading="loading"
        :data="suggestions"
        stripe
      >
        <el-table-column
          prop="id"
          label="ID"
          width="80"
        />
        <el-table-column
          prop="suggestion"
          :label="$t('serviceTools.ai')"
          min-width="320"
          show-overflow-tooltip
        />
        <el-table-column
          prop="confidence"
          :label="$t('置信度')"
          width="120"
          align="center"
        >
          <template #default="{ row }">
            <el-progress
              :percentage="Math.round((row.confidence || 0) * 100)"
              :stroke-width="10"
              :color="confidenceColor(row.confidence)"
            />
          </template>
        </el-table-column>
        <el-table-column
          prop="source"
          :label="$t('serviceTools.source')"
          width="120"
        >
          <template #default="{ row }">
            <el-tag size="small">
              {{ row.source || '—' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          prop="is_used"
          :label="$t('serviceTools.usedStatus')"
          width="120"
          align="center"
        >
          <template #default="{ row }">
            <el-tag
              v-if="row.is_used"
              type="success"
            >
              {{ $t('serviceTools.accepted') }}
            </el-tag>
            <el-tag
              v-else
              type="info"
            >
              {{ $t('serviceTools.unused') }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          prop="created_at"
          :label="$t('serviceTools.generated')"
          min-width="160"
        >
          <template #default="{ row }">
            {{ fmtTime(row.created_at) }}
          </template>
        </el-table-column>
        <el-table-column
          :label="$t('操作')"
          width="120"
          fixed="right"
        >
          <template #default="{ row }">
            <el-button
              v-if="!row.is_used"
              link
              type="success"
              :loading="pendingIds.has(row.id)"
              @click="handleUse(row)"
            >
              {{ $t('serviceTools.accept') }}
            </el-button>
            <span
              v-else
              style="color: #909399"
            >{{ $t('serviceTools.accepted') }}</span>
          </template>
        </el-table-column>
        <template #empty>
          <el-empty
            v-if="!loading"
            :description="loadedSession ? $t('serviceTools.empty') : $t('serviceTools.enterSession')"
          />
        </template>
      </el-table>
    </el-card>
  </div>
</template>

<script setup>
import i18n from '@/i18n'

import { onBeforeUnmount, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { Search } from '@element-plus/icons-vue'
import { getAISuggestions, useAISuggestion } from '@/api/customerService.js'
import { fmtTime } from '@/utils/time'
import { isUserReportedError } from '@/utils/errorReporting'

const loading = ref(false)
const loadFailed = ref(false)
const sessionId = ref('')
const loadedSession = ref('')
const suggestions = ref([])
const pendingIds = ref(new Set())
const acceptedDuringLoad = new Set()
let queryVersion = 0

function invalidateSuggestions() {
  queryVersion++
  acceptedDuringLoad.clear()
  loadFailed.value = false
  loading.value = false
  loadedSession.value = ''
  suggestions.value = []
}

watch(sessionId, invalidateSuggestions, { flush: 'sync' })
onBeforeUnmount(invalidateSuggestions)

const confidenceColor = (c) => {
  if (c >= 0.8) return '#10B981'
  if (c >= 0.5) return '#F59E0B'
  return '#EF4444'
}

const loadSuggestions = async () => {
  if (loading.value) return
  const target = sessionId.value.trim()
  invalidateSuggestions()
  if (!target) {
    ElMessage.warning(i18n.global.t('请先输入会话 ID'))
    return
  }
  if (Array.from(target).length > 120) {
    ElMessage.warning(i18n.global.t('serviceTools.longSession'))
    return
  }
  const request = queryVersion
  loading.value = true
  try {
    const response = await getAISuggestions(target)
    if (request !== queryVersion) return
    const rows = response === null ? [] : Array.isArray(response) ? response : response?.list
    if (!Array.isArray(rows) || rows.some(row => row?.session_id !== target || typeof row.is_used !== 'boolean' ||
      !Number.isInteger(row.id) || row.id <= 0 || row.id > 0xffffffff)) {
      loadFailed.value = true
      ElMessage.error(i18n.global.t('加载建议失败'))
      return
    }
    loadedSession.value = target
    suggestions.value = rows.map(row => acceptedDuringLoad.has(row.id) ? { ...row, is_used: true } : row)
  } catch (error) {
    if (request !== queryVersion) return
    loadFailed.value = true
    if (!isUserReportedError(error)) ElMessage.error(i18n.global.t('加载建议失败'))
  } finally {
    if (request === queryVersion) loading.value = false
  }
}

const handleUse = async (row) => {
  if (!loadedSession.value || row.session_id !== loadedSession.value || !suggestions.value.includes(row) || row.is_used || pendingIds.value.has(row.id)) return
  const request = queryVersion
  pendingIds.value.add(row.id)
  try {
    await useAISuggestion(row.id)
    if (loading.value && sessionId.value.trim() === row.session_id) acceptedDuringLoad.add(row.id)
    const current = suggestions.value.find(item => item.id === row.id && item.session_id === row.session_id)
    if (current) current.is_used = true
    if (request === queryVersion) ElMessage.success(i18n.global.t('serviceTools.accepted'))
  } catch (error) {
    if (request === queryVersion && !isUserReportedError(error)) ElMessage.error(i18n.global.t('采纳失败'))
  } finally {
    pendingIds.value.delete(row.id)
  }
}
</script>

<style scoped lang="scss">
.ai-suggestion-page { padding: 20px; }
.header-card {
  margin-bottom: 20px;
  :deep(.el-card__body) { display: flex; justify-content: space-between; align-items: center; }
  h2 { margin: 0 0 8px 0; }
  .subtitle { color: #909399; margin: 0; }
}
.card-header { display: flex; justify-content: space-between; align-items: center; }
</style>
