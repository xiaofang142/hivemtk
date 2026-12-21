<template>
  <div class="humanize-panel">
    <el-card class="header-card">
      <div class="header-content">
        <h2>拟人度评估 & 销冠基线</h2>
        <p class="subtitle">
          查看 AI 回复拟人度评分、销冠话术基线、低质样本收集
        </p>
      </div>
    </el-card>

    <el-row
      :gutter="20"
      class="stats-row"
    >
      <el-col :span="6">
        <el-card>
          <div class="stat-item">
            <div class="stat-label">
              评估总数（24h）
            </div>
            <div class="stat-value">
              {{ stats.totalScored }}
            </div>
          </div>
        </el-card>
      </el-col>
      <el-col :span="6">
        <el-card>
          <div class="stat-item">
            <div class="stat-label">
              {{ $t('平均拟人度') }}
            </div>
            <div
              class="stat-value"
              :style="{ color: avgScoreColor }"
            >
              {{ stats.avgScore }}
            </div>
          </div>
        </el-card>
      </el-col>
      <el-col :span="6">
        <el-card>
          <div class="stat-item">
            <div class="stat-label">
              {{ $t('低质样本') }}
            </div>
            <div
              class="stat-value"
              style="color: #EF4444"
            >
              {{ stats.lowQualityCount }}
            </div>
          </div>
        </el-card>
      </el-col>
      <el-col :span="6">
        <el-card>
          <div class="stat-item">
            <div class="stat-label">
              {{ $t('销冠基线') }}
            </div>
            <div
              class="stat-value"
              style="color: #10B981"
            >
              {{ stats.baselineCount }}
            </div>
          </div>
        </el-card>
      </el-col>
    </el-row>

    <el-tabs
      v-model="activeTab"
      class="content-tabs"
    >
      <el-tab-pane
        :label="$t('评估结果')"
        name="scores"
      >
        <el-card>
          <template #header>
            <div class="card-header">
              <span>拟人度评分流（最近 100 条）</span>
              <el-button @click="loadScores">
                <el-icon><Refresh /></el-icon>
                {{ $t('刷新') }}
              </el-button>
            </div>
          </template>
          <el-table
            v-loading="scoresLoading"
            :data="scores"
            stripe
          >
            <el-table-column
              prop="id"
              label="ID"
              width="80"
            />
            <el-table-column
              prop="session_id"
              label="会话 ID"
              width="160"
            />
            <el-table-column
              prop="evaluator_type"
              label="评估器"
              width="100"
            >
              <template #default="{ row }">
                <el-tag :type="row.evaluator_type === 'llm' ? 'primary' : 'info'">
                  {{ row.evaluator_type === 'llm' ? 'LLM' : '规则' }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column
              prop="total_score"
              label="综合评分"
              width="100"
            >
              <template #default="{ row }">
                <el-tag
                  :type="confTagType(row.total_score)"
                  effect="dark"
                >
                  {{ Number(row.total_score || 0).toFixed(3) }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column
              prop="passed"
              label="是否通过"
              width="100"
            >
              <template #default="{ row }">
                <el-tag :type="row.passed ? 'success' : 'danger'">
                  {{ row.passed ? '通过' : '未通过' }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column
              prop="attempt_count"
              label="重试次数"
              width="100"
            >
              <template #default="{ row }">
                <el-tag :type="(row.attempt_count || 1) > 1 ? 'warning' : 'info'">
                  {{ row.attempt_count || 1 }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column
              label="问题标签"
              min-width="180"
            >
              <template #default="{ row }">
                <el-tag
                  v-for="tag in scoreIssueTags(row)"
                  :key="tag"
                  size="small"
                  type="danger"
                  style="margin-right: 4px"
                >
                  {{ tag }}
                </el-tag>
                <span
                  v-if="scoreIssueTags(row).length === 0"
                  class="muted"
                >-</span>
              </template>
            </el-table-column>
            <el-table-column
              prop="created_at"
              label="评分时间"
              width="170"
            >
              <template #default="{ row }">
                {{ formatTime(row.created_at) }}
              </template>
            </el-table-column>
          </el-table>
          <el-pagination
            v-model:current-page="scorePage"
            v-model:page-size="scorePageSize"
            :total="scoreTotal"
            :page-sizes="[20, 50, 100]"
            layout="total, sizes, prev, pager, next"
            style="margin-top: 16px; text-align: right"
            @current-change="loadScores"
            @size-change="onScoreSizeChange"
          />
        </el-card>
      </el-tab-pane>

      
      <el-tab-pane
        label="销冠基线"
        name="baselines"
      >
        <el-card>
          <template #header>
            <div class="card-header">
              <span>销冠话术基线（按场景）</span>
              <el-button @click="loadBaselines">
                <el-icon><Refresh /></el-icon>
                刷新
              </el-button>
            </div>
          </template>
          <el-table
            v-loading="baselinesLoading"
            :data="baselines"
            stripe
          >
            <el-table-column
              prop="id"
              label="ID"
              width="80"
            />
            <el-table-column
              label="场景"
              min-width="220"
            >
              <template #default="{ row }">
                {{ baselineScenario(row) }}
              </template>
            </el-table-column>
            <el-table-column
              prop="sample_count"
              label="样本数"
              width="100"
            />
            <el-table-column
              label="平均分"
              width="100"
            >
              <template #default="{ row }">
                <el-tag :type="confTagType(baselineAvg(row))">
                  {{ baselineAvg(row).toFixed(3) }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column
              prop="version"
              label="版本"
              width="80"
            />
            <el-table-column
              label="状态"
              width="90"
            >
              <template #default="{ row }">
                <el-tag :type="row.enabled ? 'success' : 'info'">
                  {{ row.enabled ? '启用' : '停用' }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column
              label="更新时间"
              width="170"
            >
              <template #default="{ row }">
                {{ formatTime(row.created_at) }}
              </template>
            </el-table-column>
            <el-table-column
              label="操作"
              width="120"
              fixed="right"
            >
              <template #default="{ row }">
                <el-button
                  size="small"
                  @click="viewBaselineScripts(row)"
                >
                  查看详情
                </el-button>
              </template>
            </el-table-column>
          </el-table>
        </el-card>
      </el-tab-pane>

      
      <el-tab-pane
        label="低质样本"
        name="lowQuality"
      >
        <el-card>
          <template #header>
            <div class="card-header">
              <span>拟人度不达标的 AI 回复（用于反馈学习）</span>
              <el-button @click="loadLowQuality">
                <el-icon><Refresh /></el-icon>
                刷新
              </el-button>
            </div>
          </template>
          <el-table
            v-loading="lowQualityLoading"
            :data="lowQuality"
            stripe
          >
            <el-table-column
              prop="id"
              label="ID"
              width="80"
            />
            <el-table-column
              prop="session_id"
              label="会话 ID"
              width="160"
            />
            <el-table-column
              prop="total_score"
              label="评分"
              width="100"
            >
              <template #default="{ row }">
                <el-tag type="danger">
                  {{ Number(row.total_score || 0).toFixed(3) }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column
              prop="sample_type"
              label="类型"
              width="140"
            >
              <template #default="{ row }">
                {{ row.sample_type || '-' }}
              </template>
            </el-table-column>
            <el-table-column
              prop="ai_reply"
              label="AI 回复"
              min-width="320"
              show-overflow-tooltip
            />
            <el-table-column
              label="问题标签"
              min-width="180"
            >
              <template #default="{ row }">
                <el-tag
                  v-for="tag in lowQualityIssueTags(row)"
                  :key="tag"
                  size="small"
                  type="danger"
                  style="margin-right: 4px"
                >
                  {{ tag }}
                </el-tag>
                <span
                  v-if="lowQualityIssueTags(row).length === 0"
                  class="muted"
                >-</span>
              </template>
            </el-table-column>
            <el-table-column
              prop="created_at"
              label="采集时间"
              width="170"
            >
              <template #default="{ row }">
                {{ formatTime(row.created_at) }}
              </template>
            </el-table-column>
          </el-table>
          <el-pagination
            v-model:current-page="lowQualityPage"
            v-model:page-size="lowQualityPageSize"
            :total="lowQualityTotal"
            :page-sizes="[20, 50, 100]"
            layout="total, sizes, prev, pager, next"
            style="margin-top: 16px; text-align: right"
            @current-change="loadLowQuality"
            @size-change="onLowQualitySizeChange"
          />
        </el-card>
      </el-tab-pane>
    </el-tabs>

    
    <el-dialog
      v-model="scriptsDialogVisible"
      title="销冠基线详情"
      width="720px"
    >
      <div v-if="currentBaseline">
        <p><strong>场景：</strong>{{ baselineScenario(currentBaseline) }} · <strong>版本：</strong>{{ currentBaseline.version }} · <strong>样本数：</strong>{{ currentBaseline.sample_count }}</p>
        <el-divider />
        <el-descriptions :column="2" border size="small">
          <el-descriptions-item label="自然度">{{ Number(currentBaseline.naturalness || 0).toFixed(3) }}</el-descriptions-item>
          <el-descriptions-item label="简洁度">{{ Number(currentBaseline.conciseness || 0).toFixed(3) }}</el-descriptions-item>
          <el-descriptions-item label="共情度">{{ Number(currentBaseline.empathy || 0).toFixed(3) }}</el-descriptions-item>
          <el-descriptions-item label="专业度">{{ Number(currentBaseline.professionalism || 0).toFixed(3) }}</el-descriptions-item>
          <el-descriptions-item label="说服力">{{ Number(currentBaseline.persuasiveness || 0).toFixed(3) }}</el-descriptions-item>
          <el-descriptions-item label="标准差">{{ Number(currentBaseline.sample_stddev || 0).toFixed(3) }}</el-descriptions-item>
        </el-descriptions>
      </div>
    </el-dialog>
  </div>
</template>

<script setup>
import _i18n from '@/i18n'

import { ref, onMounted, computed } from 'vue'
import { ElMessage } from 'element-plus'
import {
  getHumanizeScores,
  getHumanizeScoreStats,
  getChampionBaselines,
  getLowQualitySamples
} from '@/api/tuning'

const activeTab = ref('scores')

const stats = ref({ totalScored: 0, avgScore: '0.000', lowQualityCount: 0, baselineCount: 0 });
const avgScoreColor = computed(() => {
  const v = parseFloat(stats.value.avgScore)
  if (v >= 0.7) return '#10B981'
  if (v >= 0.5) return '#F59E0B'
  return '#EF4444'
})

const scores = ref([]);
const scorePage = ref(1)
const scorePageSize = ref(20)
const scoreTotal = ref(0)
const scoresLoading = ref(false)
async function loadScores() {
  scoresLoading.value = true
  try {
    const res = await getHumanizeScores({ page: scorePage.value, page_size: scorePageSize.value })
    scores.value = res?.list || res?.data?.list || []
    scoreTotal.value = res?.total || res?.data?.total || 0
  } catch (e) {
    ElMessage.error('评分加载失败：' + (e?.message || e))
  } finally {
    scoresLoading.value = false
  }
}

function onScoreSizeChange() {
  scorePage.value = 1
  loadScores()
}

const baselines = ref([]);const baselinesLoading = ref(false)
async function loadBaselines() {
  baselinesLoading.value = true
  try {
    const res = await getChampionBaselines({ page: 1, page_size: 50 })
    baselines.value = res?.list || res?.data?.list || []
  } catch (e) {
    ElMessage.error('基线加载失败：' + (e?.message || e))
  } finally {
    baselinesLoading.value = false
  }
}

const lowQuality = ref([]);
const lowQualityPage = ref(1)
const lowQualityPageSize = ref(20)
const lowQualityTotal = ref(0)
const lowQualityLoading = ref(false)
async function loadLowQuality() {
  lowQualityLoading.value = true
  try {
    const res = await getLowQualitySamples({ page: lowQualityPage.value, page_size: lowQualityPageSize.value })
    lowQuality.value = res?.list || res?.data?.list || []
    lowQualityTotal.value = res?.total || res?.data?.total || 0
  } catch (e) {
    ElMessage.error('低质样本加载失败：' + (e?.message || e))
  } finally {
    lowQualityLoading.value = false
  }
}

function onLowQualitySizeChange() {
  lowQualityPage.value = 1
  loadLowQuality()
}

async function loadStats() {
  try {
    const res = await getHumanizeScoreStats({ days: 1 })
    const data = res?.data || res || {}
    stats.value = {
      totalScored: data.total_count ?? data.total ?? 0,
      avgScore: Number(data.avg_score || 0).toFixed(3),
      lowQualityCount: data.failed_count ?? data.low_quality_count ?? 0,
      baselineCount: baselines.value.length || 0
    }
  } catch (e) {
    stats.value = { totalScored: 0, avgScore: '0.000', lowQualityCount: 0, baselineCount: baselines.value.length || 0 }
    ElMessage.error('统计加载失败：' + (e?.message || e))
  }
}

const scriptsDialogVisible = ref(false);
const currentBaseline = ref(null)
function viewBaselineScripts(row) {
  currentBaseline.value = row
  scriptsDialogVisible.value = true
}

function confTagType(v) {
  const n = Number(v || 0)
  if (n >= 0.7) return 'success'
  if (n >= 0.5) return 'warning'
  return 'danger'
}
function formatTime(t) {
  if (!t) return '-'
  try {
    return new Date(t).toLocaleString('zh-CN', { hour12: false })
  } catch {
    return t
  }
}

function parseJsonMaybe(v) {
  if (!v) return null
  if (typeof v === 'object') return v
  if (typeof v !== 'string') return null
  try { return JSON.parse(v) } catch { return null }
}

function scoreIssueTags(row) {
  if (!row || row.passed) return []
  const reason = parseJsonMaybe(row.reason_json)
  if (reason && typeof reason === 'object' && !Array.isArray(reason)) {
    const tags = Object.entries(reason)
      .filter(([, msg]) => typeof msg === 'string' && msg.trim() && msg.trim() !== 'ok')
      .map(([dim]) => dim)
    if (tags.length) return tags
  }
  return ['未通过']
}

function lowQualityIssueTags(row) {
  const tags = []
  if (row?.sample_type) tags.push(String(row.sample_type))
  const dims = parseJsonMaybe(row?.dimension_scores)
  if (dims && typeof dims === 'object' && !Array.isArray(dims)) {
    for (const [k, v] of Object.entries(dims)) {
      const n = Number(v)
      if (Number.isFinite(n) && n < 0.6) tags.push(`${k}:${n.toFixed(2)}`)
    }
  }
  return [...new Set(tags)]
}

function baselineScenario(row) {
  const parts = [row?.persona, row?.industry, row?.intent].map((x) => (x || '').trim()).filter(Boolean)
  return parts.length ? parts.join(' / ') : '-'
}

function baselineAvg(row) {
  const vals = [row?.naturalness, row?.conciseness, row?.empathy, row?.professionalism, row?.persuasiveness]
    .map((x) => Number(x))
    .filter((x) => Number.isFinite(x))
  if (!vals.length) return 0
  return vals.reduce((a, b) => a + b, 0) / vals.length
}

onMounted(async () => {
  await Promise.all([loadScores(), loadBaselines(), loadLowQuality()])
  await loadStats()
})
</script>

<style scoped>
.humanize-panel { padding: 16px; }
.header-card { margin-bottom: 16px; }
.header-content h2 { margin: 0 0 4px 0; font-size: 20px; }
.subtitle { color: #909399; margin: 0; font-size: 13px; }
.stats-row { margin-bottom: 16px; }
.stat-item { text-align: center; }
.stat-label { color: #909399; font-size: 12px; margin-bottom: 8px; }
.stat-value { font-size: 28px; font-weight: 600; color: #303133; }
.card-header { display: flex; justify-content: space-between; align-items: center; }
.script-item h4 { margin: 0 0 8px 0; color: #303133; }
.script-content { background: #f5f7fa; padding: 12px; border-radius: 4px; line-height: 1.6; }
.muted { color: #909399; font-size: 12px; }
</style>
