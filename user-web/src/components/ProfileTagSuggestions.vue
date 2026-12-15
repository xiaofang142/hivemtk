<template>
  <el-card
    class="profile-tag-suggestions"
    shadow="never"
  >
    <template #header>
      <div class="card-heading">
        <div>
          <h3>{{ $t('profileTagSuggestions.title') }}</h3>
          <p>{{ $t('profileTagSuggestions.description') }}</p>
        </div>
        <el-select
          v-model="accountId"
          :placeholder="$t('profileTagSuggestions.accountPlaceholder')"
          clearable
          class="account-select"
        >
          <el-option
            v-for="account in accounts"
            :key="account.id"
            :label="account.name || String(account.id)"
            :value="Number(account.id)"
          />
        </el-select>
        <el-select
          v-model="status"
          class="status-select"
          :aria-label="$t('profileTagSuggestions.status')"
        >
          <el-option
            value="pending"
            :label="$t('profileTagSuggestions.pending')"
          />
          <el-option
            value="decided"
            :label="$t('profileTagSuggestions.decided')"
          />
        </el-select>
      </div>
    </template>

    <el-table
      v-loading="loading"
      :data="suggestions"
      :empty-text="accountId ? $t('profileTagSuggestions.empty') : $t('profileTagSuggestions.selectAccount')"
      row-key="id"
    >
      <el-table-column
        prop="name"
        :label="$t('profileTagSuggestions.suggestedTag')"
        min-width="150"
      />
      <el-table-column
        prop="category"
        :label="$t('profileTagSuggestions.category')"
        width="130"
      />
      <el-table-column
        prop="status"
        :label="$t('profileTagSuggestions.status')"
        width="110"
      >
        <template #default="{ row }">
          {{ $t(`profileTagSuggestions.${row.status}`) }}
        </template>
      </el-table-column>
      <el-table-column
        :label="$t('profileTagSuggestions.evidence')"
        min-width="200"
      >
        <template #default="{ row }">
          <span>{{ $t('profileTagSuggestions.trigger', { id: row.trigger_hub_id }) }}</span>
          <span class="evidence-ids">{{ formatEvidence(row.evidence_hub_ids) }}</span>
          <span class="muted">{{ formatTime(row.created_at) }}</span>
        </template>
      </el-table-column>
      <el-table-column
        v-if="status === 'decided'"
        :label="$t('profileTagSuggestions.decision')"
        min-width="180"
      >
        <template #default="{ row }">
          <span>{{ $t(`profileTagSuggestions.${row.decision}`) }}</span>
          <span v-if="row.canonical_tag"> · {{ row.canonical_tag }}</span>
          <span>{{ $t('profileTagSuggestions.vocabularyVersion', { version: row.vocabulary_version }) }}</span>
        </template>
      </el-table-column>
      <el-table-column
        v-if="status === 'pending'"
        :label="$t('profileTagSuggestions.actions')"
        width="220"
        fixed="right"
      >
        <template #default="{ row }">
          <el-button
            link
            type="primary"
            :disabled="!vocabulary.length"
            @click="mapSuggestion(row)"
          >
            {{ $t('profileTagSuggestions.map') }}
          </el-button>
          <el-button
            link
            type="primary"
            @click="createSuggestion(row)"
          >
            {{ $t('profileTagSuggestions.create') }}
          </el-button>
          <el-button
            link
            type="danger"
            @click="rejectSuggestion(row)"
          >
            {{ $t('profileTagSuggestions.reject') }}
          </el-button>
        </template>
      </el-table-column>
    </el-table>
  </el-card>
</template>

<script setup>
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ElMessage, ElMessageBox } from 'element-plus'
import { decideTagSuggestion, listTagSuggestions } from '@/api/customer360'
import { isUserReportedError } from '@/utils/errorReporting'

const props = defineProps({
  accounts: { type: Array, default: () => [] }
})
const { t: $t } = useI18n()

const accountId = ref()
const status = ref('pending')
const suggestions = ref([])
const vocabulary = ref([])
const vocabularyVersion = ref(0)
const loading = ref(false)
let requestVersion = 0
const decisionRequestIds = new Map()
const vocabularyNames = computed(() => vocabulary.value.map(word => word.name).join(', '))

function formatEvidence(value) {
  return Array.isArray(value) ? value.map(id => `#${id}`).join(', ') : ''
}

function formatTime(value) {
  if (!value) return ''
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? '' : date.toLocaleString()
}

async function loadSuggestions() {
  const currentRequest = ++requestVersion
  const requestedAccount = accountId.value
  suggestions.value = []
  vocabulary.value = []
  vocabularyVersion.value = 0
  if (!requestedAccount) {
    loading.value = false
    return
  }
  loading.value = true
  try {
    const result = await listTagSuggestions(requestedAccount, { status: status.value })
    if (currentRequest !== requestVersion) return
    suggestions.value = Array.isArray(result?.list) ? result.list : []
    vocabulary.value = Array.isArray(result?.vocabulary) ? result.vocabulary : []
    vocabularyVersion.value = Number(result?.vocabulary_version) || 0
  } catch (error) {
    if (currentRequest === requestVersion && !isUserReportedError(error)) {
      ElMessage.error(error?.message || $t('profileTagSuggestions.loadFailed'))
    }
  } finally {
    if (currentRequest === requestVersion) loading.value = false
  }
}

function requestId() {
  return globalThis.crypto?.randomUUID?.() || `${Date.now()}-${Math.random().toString(16).slice(2)}`
}

function decisionKey(account, row, action, tag, category) {
  return [account, row.id, action, tag, category, vocabularyVersion.value].join(':')
}

function interactionIsCurrent(account, version) {
  return version === requestVersion && Number(accountId.value) === Number(account)
}

async function decide(account, version, row, action, tag = '', category = row.category) {
  if (!interactionIsCurrent(account, version)) return
  const key = decisionKey(account, row, action, tag, category)
  if (!decisionRequestIds.has(key)) decisionRequestIds.set(key, requestId())
  try {
    await decideTagSuggestion(account, row.id, {
      action,
      tag,
      category,
      request_id: decisionRequestIds.get(key),
      vocabulary_version: vocabularyVersion.value
    })
    decisionRequestIds.delete(key)
    if (!interactionIsCurrent(account, version)) return
    ElMessage.success($t('profileTagSuggestions.reviewed'))
    await loadSuggestions()
  } catch (error) {
    if (!interactionIsCurrent(account, version)) return
    if (error?.status === 409) {
      await loadSuggestions()
    } else if (!isUserReportedError(error)) {
      ElMessage.error(error?.message || $t('profileTagSuggestions.reviewFailed'))
    }
  }
}

async function mapSuggestion(row) {
  const account = accountId.value
  const version = requestVersion
  if (!account || !vocabulary.value.length) return
  try {
    const { value } = await ElMessageBox.prompt(
      vocabularyNames.value,
      $t('profileTagSuggestions.mapTitle'),
      { inputValue: vocabulary.value[0]?.name || '', confirmButtonText: $t('profileTagSuggestions.map') }
    )
    const tag = String(value || '').trim()
    if (!interactionIsCurrent(account, version) || !tag) return
    const canonicalWord = vocabulary.value.find(word => word.name.toLocaleLowerCase() === tag.toLocaleLowerCase())
    if (!canonicalWord) {
      ElMessage.warning($t('profileTagSuggestions.chooseVocabulary'))
      return
    }
    await decide(account, version, row, 'map', canonicalWord.name)
  } catch (error) {
    if (interactionIsCurrent(account, version) && !isUserReportedError(error)) ElMessage.error(error?.message || $t('profileTagSuggestions.reviewFailed'))
  }
}

async function createSuggestion(row) {
  const account = accountId.value
  const version = requestVersion
  if (!account) return
  try {
    const { value } = await ElMessageBox.prompt($t('profileTagSuggestions.createPrompt'), $t('profileTagSuggestions.createTitle'), {
      inputValue: row.name,
      confirmButtonText: $t('profileTagSuggestions.create')
    })
    const tag = String(value || '').trim()
    if (tag) await decide(account, version, row, 'create', tag)
  } catch (error) {
    if (interactionIsCurrent(account, version) && !isUserReportedError(error)) ElMessage.error(error?.message || $t('profileTagSuggestions.reviewFailed'))
  }
}

async function rejectSuggestion(row) {
  const account = accountId.value
  const version = requestVersion
  if (!account) return
  try {
    await ElMessageBox.confirm($t('profileTagSuggestions.rejectPrompt'), $t('profileTagSuggestions.reviewTitle'), { type: 'warning' })
    await decide(account, version, row, 'reject')
  } catch (error) {
    if (interactionIsCurrent(account, version) && !isUserReportedError(error)) ElMessage.error(error?.message || $t('profileTagSuggestions.reviewFailed'))
  }
}

watch(() => props.accounts, accounts => {
  if (!accounts.some(account => Number(account.id) === Number(accountId.value))) {
    accountId.value = accounts.length ? Number(accounts[0].id) : undefined
  }
}, { immediate: true })

watch([accountId, status], loadSuggestions, { immediate: true })

onBeforeUnmount(() => { requestVersion++ })
</script>

<style scoped>
.profile-tag-suggestions { margin-top: 16px; }
.card-heading { display: flex; align-items: center; justify-content: space-between; gap: 16px; }
.card-heading h3 { margin: 0; font-size: 16px; }
.card-heading p, .muted { margin: 5px 0 0; color: var(--el-text-color-secondary); font-size: 12px; }
.account-select { width: 240px; }
.status-select { width: 150px; }
.evidence-ids { display: block; color: var(--el-color-primary); }
</style>
