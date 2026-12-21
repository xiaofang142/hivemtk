<template>
  <div class="crm-page">
    <div class="page-head">
      <div>
        <h2 class="page-title">
          {{ label('title') }}
        </h2>
        <span class="page-sub">{{ label('guide') }}</span>
      </div>
      <el-button
        type="primary"
        :loading="scanning"
        :disabled="!canScan || merging"
        @click="scan(false)"
      >
        {{ label('scan') }}
      </el-button>
    </div>
    <el-card shadow="never">
      <el-form
        inline
        :disabled="merging"
        @submit.prevent
      >
        <el-form-item :label="label('limit')">
          <el-input-number
            v-model="options.max_customers"
            :min="1"
            :max="50000"
            :precision="0"
            :step="1000"
          />
        </el-form-item>
        <el-form-item :label="label('threshold')">
          <el-input-number
            v-model="options.name_threshold"
            :min="50"
            :max="100"
            :precision="0"
          />
        </el-form-item>
        <el-form-item>
          <el-checkbox v-model="options.same_account_only">
            {{ label('same') }}
          </el-checkbox>
        </el-form-item>
        <el-form-item :label="label('scope')">
          <el-select
            v-model="options.entity_types"
            multiple
            collapse-tags
            clearable
            :placeholder="scopePlaceholder"
            class="scope-select"
          >
            <el-option
              v-for="kind in entityOptions"
              :key="kind"
              :label="label(kind)"
              :value="kind"
            />
          </el-select>
        </el-form-item>
      </el-form>
      <el-alert
        v-if="options.entity_types.length"
        :title="label('preview')"
        type="info"
        :closable="false"
      />
      <div
        v-if="coverage"
        class="scan-progress"
        aria-live="polite"
      >
        <strong>{{ label('scanRange') }} {{ coverage.scanned }} / {{ coverage.visible_total }}</strong>
        <el-text :type="coverage.has_more ? 'warning' : 'success'">
          {{ label(coverage.has_more ? 'partial' : 'covered') }}
        </el-text>
        <el-button
          v-if="coverage.has_more"
          data-test="continue-scan"
          :disabled="!coverage.next_cursor || !canScan || scanning || merging"
          @click="scan(true)"
        >
          {{ label('resume') }}
        </el-button>
      </div>
      <el-button
        v-if="excluded.size"
        link
        type="primary"
        @click="excluded.clear()"
      >
        {{ label('restore') }} ({{ excluded.size }})
      </el-button>
      <el-table
        v-loading="scanning"
        :data="visibleRows"
        border
        stripe
        :empty-text="emptyText"
        :row-key="pairKey"
      >
        <el-table-column
          v-for="side in sides"
          :key="side"
          :label="label(side)"
          min-width="215"
        >
          <template #default="{ row }">
            <strong>{{ row[`${side}_name`] || '—' }}</strong>
            <div class="identifier">
              {{ row[`${side}_id`] }}
            </div>
            <div>{{ label('account') }} · {{ row[`${side}_account_id`] || label('unassigned') }}</div>
            <template v-if="row.entity_type">
              <el-tag size="small">
                {{ label(side === 'left' ? row.entity_type : row.right_entity_type || row.entity_type) }}
              </el-tag>
              {{ row[`${side}_role`] }}
              <div
                v-if="row[`${side}_customer_id`]"
                class="identifier"
              >
                {{ label('customer') }} · {{ row[`${side}_customer_id`] }}
              </div>
            </template>
          </template>
        </el-table-column>
        <el-table-column
          :label="label('basis')"
          min-width="190"
        >
          <template #default="{ row }">
            <div>{{ row.field === 'name' ? label('name') : row.rule }} · {{ row.score }}</div>
            <el-text
              v-if="row.field"
              type="primary"
            >
              {{ label('matches') }} · {{ fieldLabel(row.field) }}
            </el-text>
            <div
              v-if="row.reason && locale === 'zh'"
              class="page-sub"
            >
              {{ row.reason }}
            </div>
          </template>
        </el-table-column>
        <el-table-column
          :label="label('conflicts')"
          min-width="120"
        >
          <template #default="{ row }">
            <el-text
              v-if="row.conflicts?.length"
              type="warning"
            >
              {{ row.conflicts.map(fieldLabel).join(' / ') }}
            </el-text>
            <span v-else>—</span>
          </template>
        </el-table-column>
        <el-table-column
          :label="label('actions')"
          width="175"
          fixed="right"
        >
          <template #default="{ row }">
            <el-button
              link
              type="primary"
              data-test="review-pair"
              :disabled="!canReview(row)"
              @click="openMerge(row)"
            >
              {{ label(canReview(row) ? 'review' : 'readOnly') }}
            </el-button>
            <el-button
              link
              data-test="exclude-pair"
              @click="excluded.add(pairKey(row))"
            >
              {{ label('exclude') }}
            </el-button>
          </template>
        </el-table-column>
      </el-table>
      <el-pagination
        v-if="activeRows.length > pageSize"
        v-model:current-page="page"
        :total="activeRows.length"
        :page-size="pageSize"
        layout="total, prev, pager, next"
      />
    </el-card>
    <el-card
      shadow="never"
      class="audit"
    >
      <template #header>
        {{ label('audit') }}
      </template>
      <el-form
        inline
        @submit.prevent="loadAudit"
      >
        <el-form-item>
          <el-input
            v-model.trim="auditCustomerId"
            :placeholder="label('placeholder')"
            class="audit-id"
            clearable
          />
        </el-form-item>
        <el-form-item>
          <el-button
            native-type="submit"
            :loading="auditing"
            :disabled="!auditCustomerId"
          >
            {{ label('query') }}
          </el-button>
        </el-form-item>
      </el-form>
      <el-table
        :data="auditRows"
        border
        stripe
        :empty-text="label('noAudit')"
      >
        <el-table-column
          prop="merge_id"
          :label="label('mergeId')"
          min-width="170"
        />
        <el-table-column
          prop="primary_id"
          :label="label('primary')"
          min-width="140"
        />
        <el-table-column
          prop="secondary_id"
          :label="label('secondary')"
          min-width="140"
        />
        <el-table-column
          prop="rule_name"
          :label="label('rule')"
          min-width="100"
        />
        <el-table-column
          prop="operator_name"
          :label="label('operator')"
          min-width="110"
        />
        <el-table-column
          prop="created_at"
          :label="label('time')"
          min-width="170"
        />
      </el-table>
    </el-card>
    <el-dialog
      v-model="mergeVisible"
      :title="label('choose')"
      width="min(540px, 95vw)"
      :close-on-click-modal="false"
      :show-close="!merging"
      :close-on-press-escape="!merging"
    >
      <template v-if="selected">
        <p>{{ label('note') }}</p>
        <el-alert
          v-if="selected.conflicts?.length"
          type="warning"
          :closable="false"
          :title="`${label('conflicts')} · ${selected.conflicts.map(fieldLabel).join(' / ')}`"
        />
        <el-radio-group
          v-model="primaryID"
          :disabled="merging"
          :aria-label="label('choose')"
          class="primary-choice"
        >
          <el-radio
            v-for="side in sides"
            :key="side"
            :value="selected[`${side}_id`]"
            :data-test="`keep-${side}`"
            border
          >
            <strong>{{ selected[`${side}_name`] || '—' }}</strong> · {{ label('account') }} {{ selected[`${side}_account_id`] || label('unassigned') }}
            <div class="identifier">
              {{ selected[`${side}_id`] }}
            </div>
          </el-radio>
        </el-radio-group>
        <el-form
          label-position="top"
          @submit.prevent
        >
          <el-form-item :label="label('reason')">
            <el-input
              v-model="reason"
              :disabled="merging"
              type="textarea"
              :maxlength="1000"
            />
          </el-form-item>
        </el-form>
      </template>
      <template #footer>
        <el-button
          :disabled="merging"
          @click="mergeVisible = false"
        >
          {{ label('cancel') }}
        </el-button>
        <el-button
          type="primary"
          data-test="confirm-merge"
          :loading="merging"
          :disabled="!primaryID"
          @click="confirmMerge"
        >
          {{ label('confirm') }}
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ElMessage } from 'element-plus'
import { crmApi } from '@/api/crm'
import { crmDedupeMessages } from '@/i18n/crmDedupeMessages'
import { isUserReportedError } from '@/utils/errorReporting'

const { t, locale } = useI18n({ useScope: 'local', messages: crmDedupeMessages, missingWarn: false, fallbackWarn: false })
const label = key => t(`dedupe.${key}`)
const scopePlaceholder = computed(() => {
  const translated = t('dedupe.scopeHint')
  if (translated && translated !== 'dedupe.scopeHint') return translated
  return String(locale.value || '').startsWith('zh')
    ? '默认扫描客户，可选关联档案类型'
    : 'Default: customers; optionally add related record types'
})
const fieldLabel = field => Object.hasOwn(crmDedupeMessages.zh.dedupe, field) ? label(field) : field
const sides = ['left', 'right']
const entityOptions = ['Contact', 'Supplier', 'ServiceProvider']
const options = reactive({ max_customers: 5000, name_threshold: 85, same_account_only: true, entity_types: [] })
const canScan = computed(() => Number.isInteger(options.max_customers) && options.max_customers >= 1 && options.max_customers <= 50000 &&
  Number.isInteger(options.name_threshold) && options.name_threshold >= 50 && options.name_threshold <= 100 &&
  Array.isArray(options.entity_types) && options.entity_types.every(kind => entityOptions.includes(kind)))
const scanning = ref(false)
const scanStatus = ref('initial')
const coverage = ref(null)
const rows = ref([])
const excluded = reactive(new Set())
const pairKey = row => JSON.stringify([row.entity_type, row.left_id, row.right_entity_type, row.right_id])
const page = ref(1)
const pageSize = 30
const activeRows = computed(() => rows.value.filter(row => !excluded.has(pairKey(row))))
const visibleRows = computed(() => activeRows.value.slice((page.value - 1) * pageSize, page.value * pageSize))
const emptyText = computed(() => {
  if (scanStatus.value === 'completed' && coverage.value?.has_more) return label('partial')
  if (excluded.size && !activeRows.value.length) return label('excluded')
  return t(`dedupeFeedback.${scanStatus.value}`)
})
const selected = ref(null)
const primaryID = ref('')
const reason = ref('')
const merging = ref(false)
const mergeVisible = ref(false)
const auditRows = ref([])
const auditCustomerId = ref('')
const auditing = ref(false)
let scanRequest = 0
let auditRequest = 0

function resetScan() {
  scanRequest++
  scanning.value = false
  coverage.value = null
  page.value = 1
  rows.value = []
  excluded.clear()
  scanStatus.value = 'initial'
  selected.value = null
  mergeVisible.value = false
}
watch(options, resetScan, { flush: 'sync' })
watch(() => activeRows.value.length, count => {
  page.value = Math.min(page.value, Math.max(1, Math.ceil(count / pageSize)))
})
watch(auditCustomerId, () => {
  auditRequest++
  auditing.value = false
  auditRows.value = []
}, { flush: 'sync' })
onBeforeUnmount(() => {
  scanRequest++
  auditRequest++
  mergeVisible.value = false
})

async function scan(resume) {
  if (scanning.value || !canScan.value || (resume && !coverage.value?.next_cursor)) return
  if (!resume) resetScan()
  const request = ++scanRequest
  scanning.value = true
  scanStatus.value = 'scanning'
  try {
    const params = { ...options, entity_types: [...options.entity_types] }
    if (resume) params.cursor = coverage.value.next_cursor
    const result = await crmApi.scanDedupe(params)
    if (request !== scanRequest) return
    if (!Array.isArray(result?.list)) throw new Error(t('dedupeFeedback.failed'))
    rows.value = rows.value.concat(result.list)
    coverage.value = Number.isInteger(result.scanned) ? result : null
    scanStatus.value = 'completed'
  } catch (error) {
    if (request !== scanRequest) return
    resetScan()
    scanStatus.value = 'failed'
    if (!isUserReportedError(error)) ElMessage.error(error?.message || t('dedupeFeedback.failed'))
  } finally {
    if (request === scanRequest) scanning.value = false
  }
}

function canReview(row) {
  return row?.can_merge === true && !row.entity_type && !row.right_entity_type && !options.entity_types.length &&
    row.left_id && row.right_id && row.left_id !== row.right_id && !scanning.value && !merging.value
}

function openMerge(row) {
  if (!canReview(row)) return
  selected.value = row
  primaryID.value = ''
  reason.value = `${row.rule} (${row.score})`
  mergeVisible.value = true
}

async function confirmMerge() {
  const pair = selected.value
  if (!mergeVisible.value || !canReview(pair) || ![pair.left_id, pair.right_id].includes(primaryID.value)) return
  const primary = primaryID.value
  const secondary = primary === pair.left_id ? pair.right_id : pair.left_id
  merging.value = true
  try {
    const result = await crmApi.merge({ primary_id: primary, secondary_id: secondary, reason: reason.value.trim() })
    if (!mergeVisible.value) return
    if (result?.id !== primary) throw new Error(label('failed'))
    ElMessage.success(label('success'))
    mergeVisible.value = false
    auditCustomerId.value = primary
    await Promise.all([loadAudit(), scan(false)])
  } catch (error) {
    if (mergeVisible.value && !isUserReportedError(error)) ElMessage.error(error?.message || label('failed'))
  } finally {
    merging.value = false
  }
}

async function loadAudit() {
  const id = auditCustomerId.value.trim()
  if (!id) return
  const request = ++auditRequest
  auditRows.value = []
  auditing.value = true
  try {
    const res = await crmApi.mergeAudit(id)
    if (request !== auditRequest) return
    auditRows.value = Array.isArray(res?.list) ? res.list : []
  } catch (error) {
    if (request === auditRequest && !isUserReportedError(error)) ElMessage.error(error?.message || label('auditFailed'))
  } finally {
    if (request === auditRequest) auditing.value = false
  }
}
</script>

<style scoped>
.crm-page { padding: 16px; }
.page-head, .scan-progress { display: flex; align-items: center; flex-wrap: wrap; gap: 12px; margin-bottom: 12px; }
.page-head { justify-content: space-between; }
.page-title { font-size: 18px; margin: 0 0 4px; }
.page-sub, .identifier { color: var(--el-text-color-secondary); font-size: 13px; overflow-wrap: anywhere; }
.scan-progress, .audit, .el-pagination { margin-top: 16px; }
.scope-select { width: 230px; }
.audit-id { width: min(320px, 72vw); }
.primary-choice { display: grid; gap: 10px; margin: 16px 0; }
.primary-choice .el-radio { margin: 0; height: auto; padding: 12px; white-space: normal; }
.primary-choice :deep(.el-radio__label) { line-height: 1.6; overflow-wrap: anywhere; }
</style>
