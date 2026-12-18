<template>
  <section
    class="supply-chain-assistant-panel"
    data-testid="supply-chain-assistant-panel"
  >
    <div class="panel-head">
      <div>
        <strong>{{ t('supplyChain.workspace.assistant.title') }}</strong>
        <span class="panel-hint">{{ t('supplyChain.workspace.assistant.hint') }}</span>
      </div>
    </div>
    <div class="ask-row">
      <el-input
        v-model="question"
        type="textarea"
        :rows="2"
        data-testid="supply-chain-assistant-question"
        :placeholder="t('supplyChain.workspace.assistant.placeholder')"
      />
      <el-button
        type="primary"
        :loading="loading"
        data-testid="supply-chain-assistant-submit"
        @click="submit"
      >
        {{ t('supplyChain.workspace.assistant.submit') }}
      </el-button>
    </div>
    <el-alert
      v-if="error"
      data-testid="supply-chain-assistant-error"
      :title="error"
      type="error"
      :closable="false"
      show-icon
    />
    <template v-if="result && !error">
      <div
        class="result-meta"
        data-testid="supply-chain-assistant-status"
      >
        {{ t('supplyChain.workspace.assistant.statusLabel') }}: {{ statusLabel(result.status) }}
        <span
          v-if="result.session_id"
          class="muted"
        >· {{ t('supplyChain.workspace.assistant.session') }}: {{ result.session_id }}</span>
      </div>
      <el-alert
        v-if="result.status !== 'ok'"
        data-testid="supply-chain-assistant-degraded"
        :title="t('supplyChain.workspace.assistant.degraded')"
        :description="degradedDescription"
        type="warning"
        :closable="false"
        show-icon
      />
      <div
        v-if="result.text"
        class="answer"
        data-testid="supply-chain-assistant-answer"
      >
        {{ result.text }}
      </div>
      <div
        class="subsection"
        data-testid="supply-chain-assistant-tool-calls"
      >
        <strong>{{ t('supplyChain.workspace.assistant.toolCalls') }} ({{ toolCalls.length }})</strong>
        <div
          v-for="(call, index) in toolCalls"
          :key="`${call.name}-${index}`"
          class="item-card"
          data-testid="supply-chain-assistant-tool-call"
        >
          <span>{{ call.name }}</span>
          <el-tag
            size="small"
            :type="call.allowed ? 'success' : 'warning'"
          >
            {{ call.allowed ? t('supplyChain.workspace.assistant.allowed') : t('supplyChain.workspace.assistant.denied') }}
          </el-tag>
          <span
            v-if="call.reason"
            class="muted"
          >{{ call.reason }}</span>
          <span
            v-if="call.evidence_ref"
            class="muted"
          >{{ t('supplyChain.workspace.assistant.evidenceRef') }}: {{ call.evidence_ref }}</span>
        </div>
      </div>
      <div
        class="subsection"
        data-testid="supply-chain-assistant-evidence-list"
      >
        <strong>{{ t('supplyChain.workspace.assistant.evidence') }} ({{ evidenceList.length }})</strong>
        <div
          v-if="!evidenceList.length"
          class="empty-text"
        >
          {{ t('supplyChain.workspace.assistant.noEvidence') }}
        </div>
        <div
          v-for="(evidence, index) in evidenceList"
          :key="`${evidence.ref}-${index}`"
          class="item-card"
          data-testid="supply-chain-assistant-evidence"
        >
          <div>
            <strong>{{ evidence.ref }}</strong>
            <span class="muted"> · {{ evidence.source }}</span>
            <el-tag
              v-if="evidence.object_type"
              size="small"
            >
              {{ evidence.object_type }}
            </el-tag>
            <el-tag
              v-if="evidence.permission_status"
              size="small"
              type="info"
            >
              {{ evidence.permission_status }}
            </el-tag>
          </div>
          <div class="muted">
            <span v-if="evidence.customer_id">{{ t('supplyChain.workspace.common.customerId') }}: {{ evidence.customer_id }} · </span>
            <span v-if="evidence.item_id">{{ t('supplyChain.workspace.assistant.itemId') }}: {{ evidence.item_id }} · </span>
            <span v-if="evidence.pair_id">{{ t('supplyChain.workspace.common.pair') }}: {{ evidence.pair_id }} · </span>
            <span v-if="evidence.account_id">{{ t('supplyChain.workspace.common.account') }}: {{ evidence.account_id }}</span>
          </div>
          <div
            v-if="evidence.snippet"
            class="snippet"
          >
            {{ evidence.snippet }}
          </div>
        </div>
      </div>
    </template>
  </section>
</template>

<script setup>
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import * as supplyChainApi from '@/api/supplyChain'

const { t } = useI18n({ useScope: 'global' })
const question = ref('')
const loading = ref(false)
const error = ref('')
const result = ref(null)

const toolCalls = computed(() => Array.isArray(result.value?.tool_calls) ? result.value.tool_calls : [])
const evidenceList = computed(() => Array.isArray(result.value?.evidence) ? result.value.evidence : [])
const degradedDescription = computed(() => {
  const status = result.value?.status
  if (status === 'model_unavailable') return t('supplyChain.workspace.assistant.modelUnavailable')
  return t('supplyChain.workspace.assistant.degradedDescription')
})

function statusLabel(status) {
  if (!status) return t('supplyChain.workspace.common.unset')
  const key = `supplyChain.workspace.assistant.statuses.${status}`
  const label = t(key)
  return label === key ? status : label
}

function errorText(failure) {
  const status = failure?.status || failure?.response?.status
  if (status === 401 || status === 403) return t('supplyChain.workspace.errors.permissionDenied')
  return failure?.message || t('supplyChain.workspace.errors.operationFailed')
}

async function submit() {
  const text = question.value.trim()
  if (!text) {
    error.value = t('supplyChain.workspace.assistant.validationQuestion')
    return
  }
  loading.value = true
  error.value = ''
  result.value = null
  try {
    result.value = await supplyChainApi.askSupplyChainAssistant({ question: text })
  } catch (failure) {
    error.value = errorText(failure)
  } finally {
    loading.value = false
  }
}
</script>

<style scoped>
.supply-chain-assistant-panel { font-size: 13px; }
.panel-head, .ask-row, .result-meta { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
.panel-head { justify-content: space-between; margin-bottom: 8px; }
.ask-row { align-items: flex-start; margin-bottom: 10px; }
.ask-row .el-textarea { flex: 1; min-width: 220px; }
.panel-hint, .muted { color: #909399; font-size: 12px; }
.subsection { margin-top: 12px; }
.item-card { margin-top: 6px; padding: 8px; border: 1px solid #ebeef5; border-radius: 6px; overflow-wrap: anywhere; }
.answer { margin-top: 8px; padding: 10px; border-radius: 6px; background: #f5f7fa; white-space: pre-wrap; overflow-wrap: anywhere; }
.snippet { margin-top: 4px; color: #606266; }
.empty-text { padding: 8px 0; color: #909399; }
</style>
