<template>
  <div class="dialogue-memory-page">
    <el-card
      class="header-card"
      shadow="never"
    >
      <div class="header-content">
        <div>
          <h2>{{ $t('对话记忆') }}</h2>
          <p class="subtitle">
            {{ $t('dialogueMemoryPage.hint') }}
          </p>
        </div>
        <div class="header-actions">
          <el-button
            :disabled="!canQuery"
            :loading="list.status === 'loading'"
            @click="loadList(page)"
          >
            <el-icon><Refresh /></el-icon>
            {{ $t('刷新') }}
          </el-button>
        </div>
      </div>
    </el-card>

    <el-row
      :gutter="16"
      class="stats-row"
    >
      <el-col
        v-for="stat in stats"
        :key="stat.label"
        :xs="12"
        :span="6"
      >
        <el-card
          shadow="hover"
          :class="['stat-card', stat.className]"
        >
          <div class="stat-value">
            {{ list.status === 'ready' ? stat.value : '-' }}
          </div>
          <div class="stat-label">
            {{ stat.label }}
          </div>
        </el-card>
      </el-col>
    </el-row>

    <el-card shadow="never">
      <template #header>
        <div class="card-header">
          <span>{{ $t('记忆统计列表') }}</span>
          <div class="header-controls">
            <el-input
              v-model="filterCustomerID"
              :placeholder="$t('dialogueMemoryPage.searchPlaceholder')"
              :aria-label="$t('dialogueMemoryPage.sessionCustomer')"
              clearable
              size="small"
              @keyup.enter="loadList()"
            />
            <el-button
              size="small"
              type="primary"
              :disabled="!canQuery || list.status === 'loading'"
              @click="loadList()"
            >
              {{ $t('查询') }}
            </el-button>
          </div>
        </div>
      </template>
      <el-alert
        v-if="customerTooLong"
        type="warning"
        :closable="false"
        :title="$t('dialogueMemoryPage.longCustomer')"
      />
      <el-alert
        v-else-if="list.status === 'error'"
        type="error"
        :closable="false"
        :title="$t('dialogueMemoryPage.listError')"
      >
        <el-button
          size="small"
          @click="loadList(page)"
        >
          {{ $t('重试') }}
        </el-button>
      </el-alert>
      <el-table
        v-else
        v-loading="list.status === 'loading'"
        :data="list.rows"
        row-key="id"
        stripe
      >
        <el-table-column
          :label="$t('dialogueMemoryPage.sessionCustomer')"
          min-width="160"
        >
          <template #default="{ row }">
            <div class="customer-cell">
              <span class="customer-id">{{ row.customer_id }}</span>
              <span
                v-if="row.customer_name"
                class="customer-name"
              >{{ row.customer_name }}</span>
            </div>
          </template>
        </el-table-column>
        <el-table-column
          :label="$t('dialogueMemoryPage.session')"
          min-width="180"
        >
          <template #default="{ row }">
            <el-text
              v-if="sessionIssue(row)"
              type="warning"
            >
              {{ $t(sessionIssue(row)) }}
            </el-text>
            <span v-else>{{ row.session_id }}</span>
          </template>
        </el-table-column>
        <el-table-column
          :label="$t('dialogueMemoryPage.intent')"
          width="110"
        >
          <template #default="{ row }">
            <el-tag
              :type="getIntentType(row.purchase_intent)"
              size="small"
            >
              {{ getIntentLabel(row.purchase_intent) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          :label="$t('消息数')"
          width="90"
          align="center"
          prop="message_count"
        />
        <el-table-column
          :label="$t('dialogueMemoryPage.objectionCount')"
          width="90"
          align="center"
        >
          <template #default="{ row }">
            {{ row.objections?.length ?? 0 }}
          </template>
        </el-table-column>
        <el-table-column
          :label="$t('dialogueMemoryPage.facts')"
          width="90"
          align="center"
        >
          <template #default="{ row }">
            <el-tag
              size="small"
              effect="plain"
            >
              {{ Object.keys(row.key_facts ?? {}).length }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          :label="$t('dialogueMemoryPage.sop')"
          width="100"
          align="center"
        >
          <template #default="{ row }">
            {{ row.sop_history?.length ?? 0 }}
          </template>
        </el-table-column>
        <el-table-column
          :label="$t('dialogueMemoryPage.lastActive')"
          width="180"
        >
          <template #default="{ row }">
            {{ fmtTime(row.last_active_at) }}
          </template>
        </el-table-column>
        <el-table-column
          :label="$t('操作')"
          width="190"
          fixed="right"
        >
          <template #default="{ row }">
            <el-button
              link
              type="primary"
              size="small"
              :disabled="!!sessionIssue(row) || pendingSessions.has(row.session_id)"
              @click="viewDetail(row)"
            >
              {{ $t('dialogueMemoryPage.view') }}
            </el-button>
            <el-button
              link
              type="success"
              size="small"
              :disabled="!!sessionIssue(row) || pendingSessions.has(row.session_id)"
              @click="viewDetail(row, true)"
            >
              {{ $t('dialogueMemoryPage.build') }}
            </el-button>
          </template>
        </el-table-column>
        <template #empty>
          <el-empty
            v-if="list.status !== 'loading'"
            :description="list.status === 'ready' ? $t('dialogueMemoryPage.emptyList') : $t('dialogueMemoryPage.enterCustomer')"
          />
        </template>
      </el-table>
      <div
        v-if="list.total > 0"
        class="pagination-container"
      >
        <el-pagination
          :current-page="page"
          :page-size="pageSize"
          :page-sizes="pageSizes"
          layout="total, sizes, prev, pager, next, jumper"
          :total="list.total"
          @update:current-page="loadList($event)"
          @update:page-size="loadList(1, $event)"
        />
      </div>
    </el-card>

    <el-dialog
      :model-value="!!detail"
      :title="$t('dialogueMemoryPage.details')"
      width="min(920px, 95vw)"
      top="5vh"
      @close="closeDetail"
    >
      <template v-if="detail">
        <el-descriptions
          :column="3"
          border
          size="small"
        >
          <el-descriptions-item :label="$t('dialogueMemoryPage.sessionCustomer')">
            {{ detail.row.customer_id }}
          </el-descriptions-item>
          <el-descriptions-item
            :label="$t('dialogueMemoryPage.session')"
            :span="2"
          >
            {{ detail.row.session_id }}
          </el-descriptions-item>
          <template v-if="detail.longStatus === 'ready'">
            <el-descriptions-item :label="$t('dialogueMemoryPage.customerName')">
              {{ detail.row.customer_name || '-' }}
            </el-descriptions-item>
            <el-descriptions-item :label="$t('dialogueMemoryPage.intent')">
              <el-tag
                :type="getIntentType(detail.row.purchase_intent)"
                size="small"
              >
                {{ getIntentLabel(detail.row.purchase_intent) }}
              </el-tag>
            </el-descriptions-item>
            <el-descriptions-item :label="$t('消息数')">
              {{ detail.row.message_count }}
            </el-descriptions-item>
            <el-descriptions-item :label="$t('dialogueMemoryPage.objectionCount')">
              {{ objections.length }}
            </el-descriptions-item>
            <el-descriptions-item
              :label="$t('dialogueMemoryPage.lastActive')"
              :span="2"
            >
              {{ fmtTime(detail.row.last_active_at) }}
            </el-descriptions-item>
          </template>
        </el-descriptions>
        <div class="context-bar">
          <el-button
            type="primary"
            size="small"
            :loading="detail.contextStatus === 'loading'"
            :disabled="!canUseSession(detail)"
            @click="buildContext"
          >
            <el-icon><Connection /></el-icon> {{ $t('dialogueMemoryPage.build') }}
          </el-button>
          <el-alert
            v-if="detail.contextStatus === 'error'"
            type="error"
            :closable="false"
            :title="$t('dialogueMemoryPage.contextError')"
          />
          <el-text v-else-if="detail.contextStatus === 'empty'">
            {{ $t('dialogueMemoryPage.emptyContext') }}
          </el-text>
          <el-input
            v-else-if="detail.contextStatus === 'ready'"
            :model-value="detail.contextText"
            :aria-label="$t('dialogueMemoryPage.context')"
            type="textarea"
            :rows="5"
            readonly
          />
          <el-alert
            v-if="detail.longStatus === 'error' || detail.longStatus === 'mismatch'"
            type="error"
            :closable="false"
            :title="$t('dialogueMemoryPage.longError')"
          >
            <el-button
              size="small"
              @click="viewDetail(detail.row, detail.withContext)"
            >
              {{ $t('重试') }}
            </el-button>
          </el-alert>
        </div>

        <el-tabs
          v-model="detail.tab"
          class="detail-tabs"
        >
          <el-tab-pane
            :label="$t('dialogueMemoryPage.short')"
            name="short"
          >
            <p class="subtitle">
              {{ $t('dialogueMemoryPage.shortWindow') }}
            </p>
            <div
              v-if="detail.longStatus !== 'mismatch'"
              v-loading="detail.shortStatus === 'loading' || detail.longStatus === 'loading'"
              class="message-stream"
            >
              <el-alert
                v-if="detail.shortStatus === 'error'"
                type="error"
                :closable="false"
                :title="$t('dialogueMemoryPage.shortError')"
              >
                <el-button
                  size="small"
                  @click="loadShortTerm"
                >
                  {{ $t('重试') }}
                </el-button>
              </el-alert>
              <template v-else-if="detail.messages.length && detail.longStatus !== 'loading'">
                <div
                  v-for="(msg, idx) in detail.messages"
                  :key="idx"
                  :class="['message-item', msg.role]"
                >
                  <div class="msg-avatar">
                    <el-tag
                      :type="msg.role === 'ai' ? 'success' : 'primary'"
                      size="small"
                      effect="dark"
                    >
                      {{ msg.role === 'user' ? $t('客户') : msg.role === 'ai' ? $t('dialogueMemoryPage.outbound') : msg.role }}
                    </el-tag>
                  </div>
                  <div class="msg-body">
                    <div class="msg-content">
                      {{ msg.content }}
                    </div>
                    <div class="msg-time">
                      {{ fmtTime(msg.timestamp) }}
                    </div>
                  </div>
                </div>
              </template>
              <el-empty
                v-else-if="detail.shortStatus === 'ready' && detail.longStatus !== 'loading'"
                :description="$t('dialogueMemoryPage.emptyShort')"
                :image-size="80"
              />
            </div>
          </el-tab-pane>
          <el-tab-pane
            :label="$t('dialogueMemoryPage.long')"
            name="long"
          >
            <div
              v-loading="detail.longStatus === 'loading'"
              class="long-term"
            >
              <template v-if="detail.longStatus === 'ready'">
                <el-alert
                  v-if="detail.row.summary.trim()"
                  :title="detail.row.summary"
                  type="info"
                  :closable="false"
                  show-icon
                />
                <el-empty
                  v-else
                  :description="$t('dialogueMemoryPage.emptyLong')"
                  :image-size="80"
                />
                <el-descriptions
                  v-if="longFields.length"
                  :column="1"
                  border
                  size="small"
                >
                  <el-descriptions-item
                    v-for="field in longFields"
                    :key="field.label"
                    :label="field.label"
                  >
                    {{ field.value }}
                  </el-descriptions-item>
                </el-descriptions>
              </template>
            </div>
          </el-tab-pane>
          <template v-if="detail.longStatus === 'ready'">
            <el-tab-pane
              :label="$t('dialogueMemoryPage.facts')"
              name="facts"
            >
              <el-descriptions
                v-if="keyFacts.length"
                :column="2"
                border
                size="small"
              >
                <el-descriptions-item
                  v-for="[key, value] in keyFacts"
                  :key="key"
                  :label="key"
                >
                  {{ typeof value === 'object' ? JSON.stringify(value) : value }}
                </el-descriptions-item>
              </el-descriptions>
              <el-empty
                v-else
                :description="$t('dialogueMemoryPage.emptyFacts')"
                :image-size="80"
              />
            </el-tab-pane>
            <el-tab-pane
              :label="`${$t('dialogueMemoryPage.objections')} (${objections.length})`"
              name="objections"
            >
              <el-timeline v-if="objections.length">
                <el-timeline-item
                  v-for="(entry, idx) in objections"
                  :key="idx"
                  :timestamp="fmtTime(entry?.time || entry?.created_at, undefined, '')"
                  placement="top"
                >
                  <el-tag
                    v-if="entry?.type"
                    size="small"
                  >
                    {{ entry.type }}
                  </el-tag>
                  <div class="objection-content">
                    {{ typeof entry === 'string' ? entry : entry?.content || entry?.objection || '-' }}
                  </div>
                  <div
                    v-if="entry?.response"
                    class="objection-response"
                  >
                    {{ $t('dialogueMemoryPage.reply', { text: entry.response }) }}
                  </div>
                </el-timeline-item>
              </el-timeline>
              <el-empty
                v-else
                :description="$t('dialogueMemoryPage.emptyObjections')"
                :image-size="80"
              />
            </el-tab-pane>
            <el-tab-pane
              :label="$t('dialogueMemoryPage.intent')"
              name="purchase"
            >
              <div class="intent-block">
                <div class="intent-current">
                  <span>{{ $t('dialogueMemoryPage.current') }}</span>
                  <el-tag
                    :type="getIntentType(detail.row.purchase_intent)"
                    size="large"
                  >
                    {{ getIntentLabel(detail.row.purchase_intent) }}
                  </el-tag>
                </div>
                <el-divider content-position="left">
                  {{ $t('dialogueMemoryPage.adjust') }}
                </el-divider>
                <el-radio-group
                  :model-value="detail.pendingLevel || detail.row.purchase_intent"
                  :disabled="!canUseSession(detail)"
                  :aria-label="$t('dialogueMemoryPage.adjust')"
                  @update:model-value="updateIntent"
                >
                  <el-radio-button
                    v-for="level in intentLevels"
                    :key="level"
                    :value="level"
                  >
                    {{ getIntentLabel(level) }}
                  </el-radio-button>
                </el-radio-group>
                <el-text
                  v-if="detail.pendingLevel"
                  role="status"
                >
                  {{ $t('dialogueMemoryPage.saving') }}
                </el-text>
                <el-alert
                  v-if="detail.saveFailed"
                  type="error"
                  :closable="false"
                  :title="$t('更新失败')"
                />
              </div>
            </el-tab-pane>
            <el-tab-pane
              :label="`${$t('dialogueMemoryPage.trail')} (${intentTrail.length})`"
              name="trail"
            >
              <div
                v-if="intentTrail.length"
                class="intent-trail"
              >
                <el-tag
                  v-for="(entry, idx) in intentTrail"
                  :key="idx"
                  :type="getIntentTagType(entry.intent)"
                  size="small"
                  effect="plain"
                >
                  {{ idx + 1 }}. {{ getIntentName(entry.intent) }}{{ Number.isFinite(entry.confidence) ? ` (${Math.round(entry.confidence * 100)}%)` : '' }}
                </el-tag>
              </div>
              <el-empty
                v-else
                :description="$t('dialogueMemoryPage.emptyTrail')"
                :image-size="80"
              />
            </el-tab-pane>
            <el-tab-pane
              :label="`${$t('dialogueMemoryPage.sop')} (${sopHistory.length})`"
              name="sop"
            >
              <el-timeline v-if="sopHistory.length">
                <el-timeline-item
                  v-for="(entry, idx) in sopHistory"
                  :key="idx"
                  placement="top"
                >
                  <div class="sop-history-item">
                    <el-tag
                      type="warning"
                      size="small"
                      effect="plain"
                    >
                      {{ typeof entry === 'string' ? entry : entry?.sop_name || entry?.sop_id || '-' }}
                    </el-tag>
                    <span v-if="entry?.node_id">{{ $t('dialogueMemoryPage.node', { id: entry.node_id }) }}</span>
                    <span v-if="entry?.action">{{ $t('dialogueMemoryPage.action', { text: entry.action }) }}</span>
                    <span v-if="entry?.time || entry?.created_at">{{ fmtTime(entry.time || entry.created_at) }}</span>
                  </div>
                </el-timeline-item>
              </el-timeline>
              <el-empty
                v-else
                :description="$t('dialogueMemoryPage.emptySop')"
                :image-size="80"
              />
            </el-tab-pane>
          </template>
        </el-tabs>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { computed } from 'vue'
import { Refresh, Connection } from '@element-plus/icons-vue'
import i18n from '@/i18n'
import { fmtTime } from '@/utils/time'
import { intentLevels, pageSizes, sessionIssue, useDialogueMemory } from './useDialogueMemory'

const {
  filterCustomerID, customerTooLong, canQuery, list, page, pageSize, detail, pendingSessions,
  loadList, viewDetail, closeDetail, loadShortTerm, canUseSession, buildContext, updateIntent
} = useDialogueMemory()

const { t, te } = i18n.global
const stats = computed(() => [
  { label: t('dialogueMemoryPage.total'), value: list.value.total },
  { label: t('dialogueMemoryPage.pageHigh'), value: list.value.rows.filter(row => row.purchase_intent === 'high').length, className: 'stat-high' },
  { label: t('dialogueMemoryPage.pageMedium'), value: list.value.rows.filter(row => row.purchase_intent === 'medium').length, className: 'stat-medium' },
  { label: t('dialogueMemoryPage.pageObjections'), value: list.value.rows.reduce((sum, row) => sum + (row.objections?.length ?? 0), 0), className: 'stat-objection' }
])
const currentMemory = computed(() => detail.value?.row)
const longFields = computed(() => [
  { label: t('dialogueMemoryPage.budget'), value: currentMemory.value?.budget },
  { label: t('dialogueMemoryPage.demand'), value: currentMemory.value?.demand },
  { label: t('dialogueMemoryPage.lastAction'), value: currentMemory.value?.last_action },
  { label: t('dialogueMemoryPage.nextAction'), value: currentMemory.value?.next_action_suggestion }
].filter(field => typeof field.value === 'string' && field.value.trim()))
const keyFacts = computed(() => Object.entries(currentMemory.value?.key_facts ?? {}))
const objections = computed(() => currentMemory.value?.objections ?? [])
const sopHistory = computed(() => currentMemory.value?.sop_history ?? [])
const intentTrail = computed(() => (currentMemory.value?.intent_trail ?? []).map(entry => ({
  intent: typeof entry === 'string' ? entry : typeof entry?.intent === 'string' ? entry.intent : 'unknown',
  confidence: entry?.confidence
})))

function getIntentType(level) {
  if (level === 'high') return 'success'
  if (level === 'medium') return 'warning'
  return 'info'
}

function getIntentLabel(level) {
  if (!level) return t('dialogueMemoryPage.unset')
  if (level === 'high') return t('dialogueMemoryPage.high')
  if (level === 'medium') return t('dialogueMemoryPage.medium')
  if (level === 'low') return t('dialogueMemoryPage.low')
  return level
}

function getIntentTagType(type) {
  if (type === 'purchase') return 'success'
  if (type === 'price_inquiry') return 'primary'
  if (type.startsWith('objection')) return 'warning'
  if (type === 'churn' || type === 'complaint') return 'danger'
  return 'info'
}

function getIntentName(type) {
  const key = 'dialogueMemoryPage.intents.' + type
  return te(key) ? t(key) : type
}
</script>

<style scoped lang="scss">
.dialogue-memory-page { padding: 20px; }
.header-card {
  margin-bottom: 16px;
  :deep(.el-card__body) { padding: 16px 20px; }
  h2 { margin: 0 0 6px; font-size: 20px; }
}
.subtitle { color: var(--el-text-color-regular); margin: 0 0 8px; font-size: 13px; }
.stats-row {
  margin-bottom: 16px;
  row-gap: 12px;
  .stat-card {
    text-align: center;
    .stat-value { font-size: 28px; font-weight: bold; color: #303133; }
    .stat-label { color: var(--el-text-color-regular); font-size: 13px; margin-top: 6px; }
    &.stat-high .stat-value { color: #10B981; }
    &.stat-medium .stat-value { color: #F59E0B; }
    &.stat-objection .stat-value { color: #EF4444; }
  }
}
.header-content, .card-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: 12px;
}
.header-controls { display: flex; gap: 8px; width: min(100%, 360px); }
.customer-cell {
  display: flex;
  flex-direction: column;
  .customer-id { font-weight: 500; overflow-wrap: anywhere; }
  .customer-name { font-size: 12px; color: var(--el-text-color-regular); }
}
.pagination-container { margin-top: 16px; display: flex; justify-content: flex-end; }
.pagination-container :deep(.el-pagination) { flex-wrap: wrap; }
.context-bar, .long-term { display: grid; justify-items: start; gap: 12px; margin-top: 16px; }
.long-term { min-height: 80px; justify-items: stretch; }
.detail-tabs { margin-top: 16px; }
:deep(.el-descriptions__content) { overflow-wrap: anywhere; }
.message-stream {
  min-height: 80px;
  max-height: 420px;
  overflow-y: auto;
  padding: 8px;
  background: #f5f7fa;
  border-radius: 6px;
  .message-item {
    display: flex;
    margin-bottom: 16px;
    &.ai { flex-direction: row-reverse; }
    .msg-avatar { flex-shrink: 0; }
    .msg-body {
      margin: 0 10px;
      .msg-content { padding: 8px 12px; border-radius: 8px; background: #fff; overflow-wrap: anywhere; white-space: pre-wrap; }
      .msg-time { font-size: 11px; color: var(--el-text-color-regular); margin-top: 4px; }
    }
    &.ai .msg-body { text-align: right; }
  }
}
.intent-current { display: flex; gap: 8px; align-items: center; margin-bottom: 16px; }
.intent-block .el-alert { margin-top: 12px; }
.intent-trail, .sop-history-item { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
.objection-content { font-weight: 500; }
.objection-response { color: #10B981; font-size: 13px; margin-top: 4px; }
</style>
