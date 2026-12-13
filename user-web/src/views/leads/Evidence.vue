<template>
  <div class="leads-page">
    <div class="page-head">
      <div>
        <h2 class="page-title">
          判定证据回放
        </h2>
        <span class="page-sub">{{ t('leadEvidence.subtitle') }}</span>
      </div>
    </div>

    <el-card shadow="never">
      <el-form
        inline
        @submit.prevent
      >
        <el-form-item label="判定ID">
          <el-input
            v-model="judgementId"
            :placeholder="t('leadEvidence.idPlaceholder')"
            clearable
            style="width: 240px"
            @keyup.enter="load"
          />
        </el-form-item>
        <el-form-item>
          <el-button
            type="primary"
            :loading="loading"
            @click="load"
          >
            加载证据
          </el-button>
        </el-form-item>
      </el-form>

      <el-alert
        v-if="errorMessage"
        :title="errorMessage"
        type="error"
        :closable="false"
        show-icon
        class="replay-status"
      />

      <template v-if="detail">
        <el-descriptions
          :column="2"
          border
          class="judgement-summary"
        >
          <el-descriptions-item :label="t('leadEvidence.outcome')">
            {{ outcomeLabel }}
          </el-descriptions-item>
          <el-descriptions-item :label="t('leadEvidence.score')">
            <span data-testid="judgement-score">{{ result.intent_score ?? detail.intent_score ?? t('leadEvidence.notRecorded') }}</span>
          </el-descriptions-item>
          <el-descriptions-item :label="t('leadEvidence.rubric')">
            {{ result.score_rubric_version || detail.score_rubric_version || t('leadEvidence.notRecorded') }}
          </el-descriptions-item>
          <el-descriptions-item label="证据完整">
            <el-tag :type="evidenceComplete ? 'success' : 'warning'">
              {{ evidenceComplete ? '完整' : '不完整' }}
            </el-tag>
          </el-descriptions-item>
          <el-descriptions-item
            :label="t('leadEvidence.summary')"
            :span="2"
          >
            {{ result.summary || detail.summary || t('leadEvidence.notRecorded') }}
          </el-descriptions-item>
          <el-descriptions-item
            :label="t('leadEvidence.missingInfo')"
            :span="2"
          >
            <span data-testid="missing-info">{{ missingInfoLabel }}</span>
          </el-descriptions-item>
          <el-descriptions-item
            :label="t('leadEvidence.reason')"
            :span="2"
          >
            {{ result.reason || detail.reason || t('leadEvidence.notRecorded') }}
          </el-descriptions-item>
        </el-descriptions>

        <h3 class="section-title">
          {{ t('leadEvidence.references') }}
        </h3>
        <el-table
          :data="citedRows"
          :empty-text="t('leadEvidence.noReferences')"
          data-testid="cited-evidence"
          border
          stripe
        >
          <el-table-column
            prop="reference"
            label="证据消息ID"
            min-width="160"
          />
          <el-table-column
            :label="t('leadEvidence.sourceMessageId')"
            prop="sourceMessageId"
            min-width="180"
          />
          <el-table-column
            :label="t('leadEvidence.author')"
            min-width="150"
          >
            <template #default="{ row }">
              <div>{{ row.senderName || row.senderId || t('leadEvidence.notRecorded') }}</div>
              <div v-if="row.senderName && row.senderId && row.senderId !== row.senderName">
                {{ row.senderId }}
              </div>
            </template>
          </el-table-column>
          <el-table-column
            :label="t('leadEvidence.original')"
            min-width="340"
          >
            <template #default="{ row }">
              <div class="evidence-original">
                {{ row.content || t(row.ambiguous ? 'leadEvidence.ambiguousReference' : 'leadEvidence.missingMessage') }}
              </div>
              <el-tag
                v-if="!row.complete"
                type="warning"
                size="small"
              >
                不完整
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column
            :label="t('leadEvidence.sentAt')"
            prop="sentAt"
            min-width="200"
          />
        </el-table>
        <h3 class="section-title">
          {{ t('leadEvidence.detections') }}
        </h3>
      </template>

      <el-table
        v-loading="loading"
        :data="rows"
        border
        stripe
        :empty-text="emptyText"
      >
        <el-table-column
          prop="type"
          label="检测类型"
          width="110"
        >
          <template #default="{ row }">
            <el-tag size="small">
              {{ typeLabel(row.type) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          label="证据完整"
          width="100"
        >
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="row.complete ? 'success' : 'danger'"
            >
              {{ row.complete ? '完整' : '不完整' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          label="降级"
          width="80"
        >
          <template #default="{ row }">
            <el-tag
              v-if="row.degraded"
              size="small"
              type="warning"
            >
              降级
            </el-tag>
            <span v-else>-</span>
          </template>
        </el-table-column>
        <el-table-column
          label="证据消息ID"
          min-width="200"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            {{ join(row.evidence_message_ids) }}
          </template>
        </el-table-column>
        <el-table-column
          label="载荷"
          min-width="260"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            {{ stringify(row.payload) }}
          </template>
        </el-table-column>
        <el-table-column
          prop="reason"
          label="说明"
          min-width="200"
          show-overflow-tooltip
        />
      </el-table>
    </el-card>
  </div>
</template>

<script setup>
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ElMessage } from 'element-plus'
import { leadsApi } from '@/api/leads'
import { getLeadMiningJudgementDetail } from '@/api/leadMining'

const { t } = useI18n({ useScope: 'global' })

const judgementId = ref('')
const loading = ref(false)
const rows = ref([])
const detail = ref(null)
const context = ref({})
const result = ref({})
const loadState = ref('idle')
const errorMessage = ref('')
let requestVersion = 0

const emptyText = computed(() => errorMessage.value || t({
  idle: 'leadEvidence.idle', loading: 'leadEvidence.loading', loaded: 'leadEvidence.noEvidence'
}[loadState.value]))
const judgementMatched = computed(() => result.value.is_lead ?? detail.value?.matched)
const outcomeLabel = computed(() => {
  const matched = judgementMatched.value
  return typeof matched === 'boolean'
    ? t(matched ? 'leadEvidence.matched' : 'leadEvidence.unmatched') : t('leadEvidence.notRecorded')
})
const missingInfoLabel = computed(() => Array.isArray(result.value.missing_info)
  ? result.value.missing_info.join('、') || t('leadEvidence.noneMissing') : t('leadEvidence.notRecorded'))
const citedRows = computed(() => {
  const references = Array.isArray(result.value.evidence_msg_ids) ? result.value.evidence_msg_ids : []
  const messages = Array.isArray(context.value.Evidence?.Messages) ? context.value.Evidence.Messages : []
  return [...new Set(references)].map(reference => {
    const candidates = snapshotText(reference) ? messages.filter(message => message && [
      message.id == null ? '' : `hub:${message.id}`, message.msg_id, message.message_id
    ].includes(reference)) : []
    const message = candidates.length === 1 ? candidates[0] : undefined
    const senderName = snapshotText(message?.sender_name)
    const senderId = snapshotText(message?.sender_id)
    const content = snapshotText(message?.content)
    return {
      reference: snapshotText(reference) || t('leadEvidence.notRecorded'),
      sourceMessageId: message?.msg_id || message?.message_id || t('leadEvidence.notRecorded'),
      senderName,
      senderId,
      content,
      sentAt: message?.sent_at || message?.occurred_at || t('leadEvidence.notRecorded'),
      ambiguous: candidates.length > 1,
      complete: !!content && !!(senderName || senderId)
    }
  })
})
const evidenceComplete = computed(() => detail.value?.evidence_complete === true && !detail.value.degraded &&
  (citedRows.value.length > 0 || judgementMatched.value === false) && citedRows.value.every(row => row.complete))

watch(judgementId, () => {
  requestVersion += 1
  clearReplay()
  loading.value = false
  loadState.value = 'idle'
}, { flush: 'sync' })

function clearReplay() {
  rows.value = []
  detail.value = null
  context.value = {}
  result.value = {}
  errorMessage.value = ''
}

function snapshotText(value) {
  return typeof value === 'string' && value.trim() ? value : ''
}

function parseSnapshot(snapshot) {
  try {
    const parsed = typeof snapshot === 'string' ? JSON.parse(snapshot || '{}') : snapshot ?? {}
    if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) return parsed
  } catch {
    throw new Error(t('leadEvidence.invalidSnapshot'))
  }
  throw new Error(t('leadEvidence.invalidSnapshot'))
}

function hitRows(response) {
  if (Array.isArray(response)) return response
  if (Array.isArray(response?.list)) return response.list
  throw new Error(t('leadEvidence.failed'))
}

function typeLabel(type) {
  return {
    keyword: '关键词', semantic: '语义关键词', llm: 'LLM', recall: t('leadEvidence.recall'), verdict: t('leadEvidence.verdict')
  }[type] || type
}

function join(list) {
  return Array.isArray(list) ? list.join('、') : ''
}

function stringify(value) {
  try {
    return JSON.stringify(value)
  } catch {
    return String(value)
  }
}

async function load() {
  const requestedId = judgementId.value.trim()
  const version = ++requestVersion
  clearReplay()
  if (!requestedId) {
    loadState.value = 'idle'
    ElMessage.warning('请输入判定ID')
    return
  }
  loading.value = true
  loadState.value = 'loading'
  try {
    let record
    let missingRecordError
    try {
      record = await getLeadMiningJudgementDetail(requestedId, { _silent: true })
    } catch (error) {
      if ((error?.status ?? error?.response?.status) !== 404) throw error
      missingRecordError = error
    }
    if (version !== requestVersion) return
    if (!missingRecordError && (!record || record.judgement_id !== requestedId)) throw new Error(t('leadEvidence.failed'))
    const savedContext = parseSnapshot(record?.context_json)
    const savedResult = parseSnapshot(record?.result_json)
    const savedHits = Array.isArray(savedContext.Hits) ? savedContext.Hits : []
    const hits = savedHits.length || Array.isArray(savedResult.evidence_msg_ids)
      ? savedHits : hitRows(await leadsApi.judgementHits(requestedId))
    if (version !== requestVersion) return
    if (missingRecordError && !hits.length) throw missingRecordError
    detail.value = record || null
    context.value = savedContext
    result.value = savedResult
    rows.value = hits
    loadState.value = 'loaded'
  } catch (error) {
    if (version !== requestVersion) return
    clearReplay()
    errorMessage.value = error?.message || t((error?.status ?? error?.response?.status) === 404 ? 'leadEvidence.notFound' : 'leadEvidence.failed')
    loadState.value = 'loaded'
  } finally {
    if (version === requestVersion) loading.value = false
  }
}
</script>

<style scoped>
.leads-page { padding: 16px; }
.page-head { margin-bottom: 12px; }
.page-title { margin: 0; font-size: 18px; }
.page-sub { color: #909399; font-size: 12px; }
.replay-status, .judgement-summary { margin-bottom: 16px; }
.section-title { margin: 20px 0 12px; font-size: 15px; }
.evidence-original { white-space: pre-wrap; overflow-wrap: anywhere; }
</style>
