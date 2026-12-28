<template>
  <div class="journey-page">
    <el-card
      shadow="never"
      class="head-card"
    >
      <div class="page-head">
        <div>
          <h2 class="page-title">
            消息旅程监测
          </h2>
          <p class="page-sub">
            接入（SageX / Bridge）→ 消息总线 → 自动回复（产品服务智能体）→ 线索总结（线索发现智能体）→ 通知。逐段看真实数据，卡在哪一段一眼可见。
          </p>
        </div>
        <div class="head-actions">
          <el-select
            v-model="hours"
            style="width: 130px"
            @change="load"
          >
            <el-option
              :value="1"
              label="近 1 小时"
            />
            <el-option
              :value="6"
              label="近 6 小时"
            />
            <el-option
              :value="24"
              label="近 24 小时"
            />
            <el-option
              :value="72"
              label="近 3 天"
            />
            <el-option
              :value="168"
              label="近 7 天"
            />
          </el-select>
          <el-button
            :loading="loading"
            @click="load"
          >
            刷新
          </el-button>
          <el-button @click="openReviews">
            质量复核
          </el-button>
        </div>
      </div>

      <el-alert
        v-if="view.blocked_at"
        type="error"
        :closable="false"
        show-icon
        class="mb12"
      >
        <template #title>
          链路卡在「{{ blockedTitle }}」：这一段的输入还在进，但没有产出，后面的段因此全空。
        </template>
      </el-alert>
      <el-alert
        v-else-if="view.stages && view.stages.length"
        type="success"
        :closable="false"
        show-icon
        class="mb12"
      >
        <template #title>
          五段链路本次窗口内均无阻塞（空段表示该渠道未接入，不是故障）。
        </template>
      </el-alert>
    </el-card>

    <el-row
      :gutter="12"
      class="stage-row"
    >
      <el-col
        v-for="(stage, index) in view.stages || []"
        :key="stage.key"
        :xs="24"
        :sm="12"
        :md="8"
        :lg="4"
        class="stage-col"
      >
        <el-card
          shadow="never"
          class="stage-card"
          :class="'stage-' + stage.status"
        >
          <div class="stage-index">
            {{ index + 1 }}
          </div>
          <div class="stage-title">
            {{ stage.title }}
          </div>
          <el-tag
            size="small"
            :type="statusTagType(stage.status)"
            class="stage-tag"
          >
            {{ statusLabel(stage.status) }}
          </el-tag>
          <div class="stage-metrics">
            <div class="metric">
              <span class="metric-num">{{ stage.input }}</span>
              <span class="metric-label">进</span>
            </div>
            <div class="metric">
              <span class="metric-num">{{ stage.output }}</span>
              <span class="metric-label">出</span>
            </div>
            <div
              v-if="stage.stuck"
              class="metric warn"
            >
              <span class="metric-num">{{ stage.stuck }}</span>
              <span class="metric-label">卡</span>
            </div>
          </div>
          <div class="stage-detail">
            {{ stage.detail }}
          </div>
          <ul
            v-if="stage.gaps && stage.gaps.length"
            class="stage-gaps"
          >
            <li
              v-for="(gap, gi) in stage.gaps"
              :key="gi"
            >
              {{ gap }}
            </li>
          </ul>
        </el-card>
      </el-col>
    </el-row>

    <el-row :gutter="12">
      <el-col
        :xs="24"
        :lg="12"
      >
        <el-card
          shadow="never"
          class="mb12"
        >
          <template #header>
            <span>接入来源（链路 × 渠道分组）</span>
          </template>
          <el-table
            :data="view.sources || []"
            size="small"
            border
            empty-text="窗口内没有消息上报"
          >
            <el-table-column
              prop="bus"
              label="链路"
              width="110"
            >
              <template #default="{ row }">
                <el-tag size="small">
                  {{ busLabel(row.bus) }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column
              label="渠道分组"
              width="130"
            >
              <template #default="{ row }">
                {{ catalog.channelLabel(row.group_code) || row.group_code }}
              </template>
            </el-table-column>
            <el-table-column
              prop="inbound"
              label="入站"
              width="80"
            />
            <el-table-column
              prop="outbound"
              label="出站"
              width="80"
            />
            <el-table-column
              prop="eligible"
              label="可分析"
              width="90"
            />
            <el-table-column
              label="最近上报"
              min-width="150"
            >
              <template #default="{ row }">
                {{ formatTime(row.last_seen_at) }}
              </template>
            </el-table-column>
          </el-table>
        </el-card>
      </el-col>
      <el-col
        :xs="24"
        :lg="12"
      >
        <el-card shadow="never">
          <template #header>
            <span>质量读数</span>
          </template>
          <div class="quality-grid">
            <div class="quality-item">
              <div class="quality-label">
                线索判定
              </div>
              <div class="quality-value">
                {{ view.quality?.judged || 0 }}
              </div>
            </div>
            <div class="quality-item">
              <div class="quality-label">
                判为线索
              </div>
              <div class="quality-value">
                {{ view.quality?.matched || 0 }}
              </div>
            </div>
            <div class="quality-item">
              <div class="quality-label">
                线索产出
              </div>
              <div class="quality-value">
                {{ view.quality?.clues_created || 0 }}
              </div>
            </div>
            <div class="quality-item">
              <div class="quality-label">
                误报率
              </div>
              <div class="quality-value">
                {{ view.quality?.false_positive_rate ?? 0 }}%
              </div>
              <div class="quality-hint">
                已反馈 {{ view.quality?.feedbacked || 0 }} 条
              </div>
            </div>
            <div class="quality-item">
              <div class="quality-label">
                自动回复
              </div>
              <div class="quality-value">
                {{ view.quality?.reply_ok || 0 }} / {{ view.quality?.reply_attempts || 0 }}
              </div>
              <div class="quality-hint">
                成功率 {{ view.quality?.reply_success_rate ?? 0 }}%
              </div>
            </div>
            <div class="quality-item">
              <div class="quality-label">
                回复耗时
              </div>
              <div class="quality-value">
                {{ view.quality?.avg_reply_latency_ms || 0 }}ms
              </div>
            </div>
          </div>

          <template v-if="view.quality?.failure_reasons?.length">
            <el-divider content-position="left">
              判定失败原因（据实列出，不隐藏）
            </el-divider>
            <div class="failure-list">
              <el-tag
                v-for="r in view.quality.failure_reasons"
                :key="r.reason"
                type="warning"
                size="small"
                class="failure-tag"
              >
                {{ reasonLabel(r.reason) }} ×{{ r.count }}
              </el-tag>
            </div>
          </template>

          <template v-if="metricRows.length">
            <el-divider content-position="left">
              抽样与时效指标（quality.metrics）
            </el-divider>
            <el-table
              :data="metricRows"
              size="small"
              border
            >
              <el-table-column
                prop="name"
                label="指标"
                min-width="180"
              />
              <el-table-column
                label="分子/分母"
                width="110"
              >
                <template #default="{ row }">
                  {{ row.numerator }} / {{ row.denominator }}
                </template>
              </el-table-column>
              <el-table-column
                label="比例"
                width="90"
              >
                <template #default="{ row }">
                  {{ formatRate(row.rate_pct) }}
                </template>
              </el-table-column>
              <el-table-column
                prop="status"
                label="状态"
                width="90"
              />
            </el-table>
          </template>
        </el-card>
      </el-col>
    </el-row>
  </div>
</template>

<script setup>
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { getMessageJourney } from '@/api/messageJourney'
import { useChannelCatalogStore } from '@/stores/channelCatalog'

const router = useRouter()
const catalog = useChannelCatalogStore()
const loading = ref(false)
const hours = ref(24)
const view = ref({ stages: [], sources: [], quality: {} })
const metricRows = computed(() => Object.entries(view.value.quality?.metrics || {}).map(([name, metric]) => ({
  name,
  numerator: metric?.numerator ?? 0,
  denominator: metric?.denominator ?? 0,
  rate_pct: metric?.rate_pct,
  status: metric?.status || 'insufficient'
})))

const blockedTitle = computed(() => {
  const stage = (view.value.stages || []).find((s) => s.key === view.value.blocked_at)
  return stage?.title || view.value.blocked_at || ''
})

function statusLabel(status) {
  return { healthy: '正常', degraded: '有流失', blocked: '阻塞', empty: '无数据' }[status] || status
}

function statusTagType(status) {
  return { healthy: 'success', degraded: 'warning', blocked: 'danger', empty: 'info' }[status] || 'info'
}

function busLabel(bus) {
  return { sagex: 'SageX', bridge: 'Bridge', webhook: 'Webhook', web_embed: '网页挂件' }[bus] || bus
}

function reasonLabel(reason) {
  return {
    pending: '待领取', claimed: '处理中', frozen: '证据冻结', abandoned: '已放弃', failed: '失败'
  }[reason] || reason
}

function formatTime(sec) {
  if (!sec) return '—'
  const d = new Date(Number(sec) * 1000)
  if (Number.isNaN(d.getTime())) return '—'
  const pad = (n) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

function formatRate(rate) {
  if (rate === null || rate === undefined || Number.isNaN(Number(rate))) return '缺证'
  return `${Number(rate).toFixed(2)}%`
}

function openReviews() {
  router.push('/message-journey/reviews')
}

async function load() {
  loading.value = true
  try {
    const res = await getMessageJourney({ hours: hours.value })
    const payload = res?.data ?? res
    view.value = payload?.data ?? payload ?? { stages: [], sources: [], quality: {} }
  } catch (e) {
    ElMessage.error(e?.message || '加载消息旅程失败')
  } finally {
    loading.value = false
  }
}

onMounted(() => {
  catalog.ensure()
  load()
})
</script>

<style scoped>
.journey-page { padding: 16px; }
.head-card { margin-bottom: 12px; }
.page-head { display: flex; justify-content: space-between; align-items: flex-start; gap: 12px; flex-wrap: wrap; }
.page-title { margin: 0 0 6px; font-size: 20px; }
.page-sub { margin: 0; color: #909399; font-size: 13px; line-height: 1.6; max-width: 760px; }
.head-actions { display: flex; gap: 8px; align-items: center; }
.mb12 { margin-bottom: 12px; }

.stage-row { margin-bottom: 4px; }
.stage-col { margin-bottom: 12px; }
.stage-card { position: relative; height: 100%; border-top: 3px solid var(--el-border-color); }
.stage-card.stage-healthy { border-top-color: var(--el-color-success); }
.stage-card.stage-degraded { border-top-color: var(--el-color-warning); }
.stage-card.stage-blocked { border-top-color: var(--el-color-danger); }
.stage-card.stage-empty { border-top-color: var(--el-border-color); }

.stage-index {
  position: absolute; top: 10px; right: 12px;
  font-size: 12px; color: #c0c4cc; font-weight: 600;
}
.stage-title { font-size: 14px; font-weight: 600; margin-bottom: 8px; padding-right: 18px; line-height: 1.4; }
.stage-tag { margin-bottom: 8px; }
.stage-metrics { display: flex; gap: 14px; margin-bottom: 8px; }
.metric { display: flex; flex-direction: column; }
.metric-num { font-size: 18px; font-weight: 600; line-height: 1.2; }
.metric-label { font-size: 11px; color: #909399; }
.metric.warn .metric-num { color: var(--el-color-warning); }
.stage-detail { font-size: 12px; color: #606266; line-height: 1.5; }
.stage-gaps { margin: 6px 0 0; padding-left: 16px; font-size: 12px; color: #e6a23c; line-height: 1.5; }

.quality-grid { display: grid; grid-template-columns: repeat(3, 1fr); gap: 12px; }
.quality-item { padding: 8px 10px; background: var(--el-fill-color-lighter); border-radius: 6px; }
.quality-label { font-size: 12px; color: #909399; }
.quality-value { font-size: 18px; font-weight: 600; margin-top: 2px; }
.quality-hint { font-size: 11px; color: #909399; margin-top: 2px; }
.failure-list { display: flex; flex-wrap: wrap; gap: 6px; }
.failure-tag { margin: 0; }
</style>
