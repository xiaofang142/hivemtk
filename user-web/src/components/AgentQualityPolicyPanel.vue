<template>
  <section
    class="agent-quality-policy"
    data-testid="agent-quality-policy"
  >
    <el-alert
      :title="$t('agentQualityPolicy.hint')"
      type="warning"
      :closable="false"
      show-icon
    />
    <div
      v-loading="loading"
      class="agent-quality-grid"
    >
      <el-card
        v-for="item in policies"
        :key="item.module"
        shadow="never"
        class="agent-quality-card"
        :data-testid="`quality-policy-${item.module}`"
      >
        <div class="agent-quality-head">
          <strong>{{ moduleLabel(item.module) }}</strong>
          <el-tag
            size="small"
            :type="modeTagType(item.mode)"
          >
            {{ modeLabel(item.mode) }}
          </el-tag>
        </div>
        <div class="agent-quality-meta">
          {{ $t('agentQualityPolicy.version') }} {{ item.version }} · {{ $t('agentQualityPolicy.agent') }} {{ item.agent_id || '—' }}
        </div>
        <el-alert
          v-if="item.mode === 'observe'"
          :title="$t('agentQualityPolicy.observeWarning')"
          type="warning"
          :closable="false"
          class="mb8"
        />
        <el-form
          size="small"
          label-position="top"
        >
          <el-form-item
            v-if="item.module === 'lead'"
            :label="$t('agentQualityPolicy.minScore')"
          >
            <el-input-number
              v-model="item.min_score"
              :min="50"
              :max="100"
              :disabled="item.mode === 'enforce'"
              :data-testid="`quality-min-score-${item.module}`"
            />
          </el-form-item>
          <el-form-item
            v-if="item.module === 'lead'"
            :label="$t('agentQualityPolicy.validitySeconds')"
          >
            <el-input-number
              v-model="item.validity_seconds"
              :min="1"
              :max="86400"
              :disabled="item.mode === 'enforce'"
              :data-testid="`quality-validity-${item.module}`"
            />
          </el-form-item>
          <el-form-item
            v-if="item.module !== 'reply'"
            :label="$t('agentQualityPolicy.batchWindowSeconds')"
          >
            <el-input-number
              v-model="item.batch_window_seconds"
              :min="1"
              :max="900"
              :disabled="item.mode === 'enforce'"
              :data-testid="`quality-window-${item.module}`"
            />
          </el-form-item>
        </el-form>
        <div class="agent-quality-actions">
          <el-button
            v-if="item.mode === 'observe'"
            size="small"
            :loading="saving === item.module"
            :data-testid="`quality-pause-${item.module}`"
            @click="transition(item, 'paused')"
          >
            {{ $t('agentQualityPolicy.pauseAction') }}
          </el-button>
          <el-button
            v-else-if="item.mode === 'paused'"
            size="small"
            type="primary"
            :loading="saving === item.module"
            :data-testid="`quality-enforce-${item.module}`"
            @click="transition(item, 'enforce')"
          >
            {{ $t('agentQualityPolicy.enforceAction') }}
          </el-button>
          <el-button
            v-else
            size="small"
            :loading="saving === item.module"
            :data-testid="`quality-pause-${item.module}`"
            @click="transition(item, 'paused')"
          >
            {{ $t('agentQualityPolicy.retryObserveAction') }}
          </el-button>
          <el-button
            size="small"
            :disabled="item.mode === 'enforce' || saving === item.module"
            :data-testid="`quality-save-${item.module}`"
            @click="saveParams(item)"
          >
            {{ $t('agentQualityPolicy.saveParams') }}
          </el-button>
        </div>
      </el-card>
    </div>
  </section>
</template>

<script setup>
import { ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { useI18n } from 'vue-i18n'
import { getAgentQualityPolicy, updateAgentQualityPolicy } from '@/api/agentQualityPolicy'

const props = defineProps({
  accountId: { type: Number, required: true }
})
const { t } = useI18n()
const modules = ['reply', 'lead', 'profile']
const policies = ref([])
const loading = ref(false)
const saving = ref('')

function normalize(policy) {
  return {
    module: policy.module,
    agent_id: policy.agent_id || 0,
    mode: policy.mode || 'observe',
    version: policy.version || 0,
    min_score: policy.min_score ?? 50,
    validity_seconds: policy.validity_seconds ?? 86400,
    batch_window_seconds: policy.batch_window_seconds ?? (policy.module === 'lead' ? 180 : 30)
  }
}

function moduleLabel(module) {
  if (module === 'reply') return t('agentQualityPolicy.moduleReply')
  if (module === 'lead') return t('agentQualityPolicy.moduleLead')
  return t('agentQualityPolicy.moduleProfile')
}

function modeLabel(mode) {
  if (mode === 'enforce') return t('agentQualityPolicy.modeEnforce')
  if (mode === 'paused') return t('agentQualityPolicy.modePaused')
  return t('agentQualityPolicy.modeObserve')
}

function modeTagType(mode) {
  if (mode === 'enforce') return 'success'
  if (mode === 'paused') return 'warning'
  return 'info'
}

async function loadPolicies() {
  if (!props.accountId) return
  loading.value = true
  try {
    const responses = await Promise.all(modules.map(module => getAgentQualityPolicy(props.accountId, module)))
    policies.value = responses.map(response => normalize(response?.data || response))
  } catch {
    ElMessage.error(t('agentQualityPolicy.loadFailed'))
  } finally {
    loading.value = false
  }
}

async function submitPolicy(item, mode) {
  if (saving.value || !item.agent_id) return
  saving.value = item.module
  try {
    const payload = {
      module: item.module,
      agent_id: item.agent_id,
      expected_version: item.version,
      mode
    }
    if (item.module === 'lead') {
      payload.min_score = item.min_score
      payload.validity_seconds = item.validity_seconds
    }
    if (item.module !== 'reply') {
      payload.batch_window_seconds = item.batch_window_seconds
    }
    const response = await updateAgentQualityPolicy(props.accountId, payload)
    const updated = normalize(response?.data || response)
    const index = policies.value.findIndex(policy => policy.module === item.module)
    if (index >= 0) policies.value[index] = updated
    ElMessage.success(t('agentQualityPolicy.saved'))
  } catch (error) {
    ElMessage.error(error?.message || t('agentQualityPolicy.saveFailed'))
  } finally {
    saving.value = ''
  }
}

function transition(item, mode) {
  return submitPolicy(item, mode)
}

function saveParams(item) {
  return submitPolicy(item, item.mode)
}

watch(() => props.accountId, loadPolicies, { immediate: true })
</script>

<style scoped>
.agent-quality-policy { display: grid; gap: 12px; width: 100%; }
.agent-quality-grid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 12px; }
.agent-quality-card { min-width: 0; }
.agent-quality-head { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.agent-quality-meta { color: var(--el-text-color-secondary); font-size: 12px; margin: 6px 0 10px; }
.agent-quality-actions { display: flex; flex-wrap: wrap; gap: 8px; }
.mb8 { margin-bottom: 8px; }
@media (max-width: 900px) {
  .agent-quality-grid { grid-template-columns: 1fr; }
}
</style>
