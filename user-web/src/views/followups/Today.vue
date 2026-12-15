<template>
  <div class="followup-today">
    <div class="page-head">
      <div>
        <h2 class="page-title">
          {{ t('today') }}
        </h2>
        <span class="head-note">{{ t('todayTip') }}</span>
      </div>
      <el-button
        :loading="loading"
        :disabled="submitting"
        :icon="Refresh"
        @click="reload"
      >
        {{ t(statusError ? 'retry' : 'refresh') }}
      </el-button>
    </div>
    <el-alert
      v-if="statusError"
      :title="statusError"
      :type="statusErrorType"
      show-icon
      :closable="false"
    />
    <div
      v-else
      class="zone-grid"
    >
      <el-card
        v-for="zone in zones"
        :key="zone.key"
        v-loading="loading"
        shadow="never"
        class="zone-card"
      >
        <template #header>
          <div class="zone-head">
            <el-icon :class="{ danger: zone.key === 'overdue' }">
              <component :is="zone.icon" />
            </el-icon>
            <strong>{{ t(zone.key) }}</strong>
            <span
              v-if="zone.key === 'calendar'"
              class="zone-date"
            >{{ todayDate }}</span>
            <span v-if="zone.key === 'pending' && pending.length >= pendingLimit">{{ t('pendingCap') }}</span>
            <el-tag
              size="small"
              effect="plain"
            >
              {{ zone.items.length }}
            </el-tag>
          </div>
        </template>
        <div
          v-if="!zone.items.length && !loading"
          class="zone-empty"
        >
          {{ t('noPlans') }}
        </div>
        <ul
          v-else
          class="fu-list"
        >
          <li
            v-for="plan in zone.items"
            :id="`fu-${zone.key}-${plan.id}`"
            :key="plan.id"
            class="fu-item"
            :class="{ 'fu-active': plan.id === routeId }"
          >
            <div class="fu-line">
              <el-tag
                size="small"
                :type="priorityTypes[plan.priority] || 'info'"
              >
                {{ t(priorities[plan.priority] || 'normal') }}
              </el-tag>
              <span class="fu-title">{{ plan.title || plan.type }}</span>
            </div>
            <p
              v-if="plan.description && plan.description !== plan.title"
              class="fu-desc"
            >
              {{ plan.description }}
            </p>
            <p
              class="fu-due"
              :class="{ danger: plan.due_at && new Date(plan.due_at).getTime() < Date.now() }"
            >
              {{ t('due') }} · {{ formatDueDate(plan.due_at) }}
            </p>
            <p v-if="plan.source_account_id">
              {{ t('account') }} · {{ plan.source_account_id }}
            </p>
            <div class="fu-actions">
              <el-button
                v-if="plan.customer_id"
                class="followup-customer"
                link
                type="primary"
                @click="goCustomer(plan)"
              >
                {{ t('back') }}
              </el-button>
              <el-button
                size="small"
                type="primary"
                :disabled="submitting"
                @click="openAction(plan, 'complete')"
              >
                {{ t('complete') }}
              </el-button>
              <el-button
                size="small"
                :disabled="submitting"
                @click="openAction(plan, 'reschedule')"
              >
                {{ t('reschedule') }}
              </el-button>
              <el-button
                size="small"
                :disabled="submitting"
                @click="cancelPlan(plan)"
              >
                {{ t('cancel') }}
              </el-button>
            </div>
          </li>
        </ul>
      </el-card>
    </div>
    <el-dialog
      v-model="dialog"
      :show-close="!submitting"
      :close-on-click-modal="!submitting"
      :close-on-press-escape="!submitting"
      :title="t(action)"
      width="min(460px, 95vw)"
      append-to-body
    >
      <el-form label-position="top">
        <template v-if="action === 'complete'">
          <el-form-item :label="t('result')">
            <el-select v-model="form.result">
              <el-option
                v-for="result in results"
                :key="result"
                :label="t(result)"
                :value="result"
              />
            </el-select>
          </el-form-item>
          <el-form-item :label="t('content')">
            <el-input
              v-model="form.note"
              type="textarea"
              :rows="3"
            />
          </el-form-item>
        </template>
        <el-form-item
          v-else
          :label="t('due')"
          required
        >
          <el-date-picker
            v-model="form.due"
            type="datetime"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button
          :disabled="submitting"
          @click="dialog = false"
        >
          {{ t('cancel') }}
        </el-button>
        <el-button
          type="primary"
          :loading="submitting"
          @click="submit"
        >
          {{ t('save') }}
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { ref, computed, onBeforeUnmount, nextTick, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Refresh, WarningFilled, Calendar, List } from '@element-plus/icons-vue'
import { followupApi } from '@/api/followup.js'
import { useUserStore } from '@/stores/user'
import { isUserReportedError } from '@/utils/errorReporting'
import { followupText as t } from './messages.js'

const route = useRoute()
const router = useRouter()
const userStore = useUserStore()
const currentOwner = computed(() => String(userStore.userInfo?.id ?? '').trim())
const pendingLimit = 500
let requestVersion = 0
const loading = ref(false)
const submitting = ref(false)
const statusError = ref('')
const statusErrorType = ref('error')
const overdue = ref([])
const today = ref([])
const pending = ref([])
const todayDate = ref('')
const zones = computed(() => [
  { key: 'overdue', icon: WarningFilled, items: overdue.value },
  { key: 'calendar', icon: Calendar, items: today.value },
  { key: 'pending', icon: List, items: pending.value }
])
const dialog = ref(false)
const action = ref('complete')
const form = ref({})
const routeId = computed(() => route.params.id || '')
const results = ['contacted', 'interested', 'quoted', 'converted', 'rejected', 'lost', 'no_response']
const priorities = ['low', 'normal', 'high', 'urgent']
const priorityTypes = ['info', 'info', 'warning', 'danger']

function formatDueDate(value) {
  const date = new Date(value)
  if (!value || Number.isNaN(date.getTime()) || date.getFullYear() <= 1) return '—'
  const pad = number => String(number).padStart(2, '0')
  return `${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`
}

function describeError(error, fallback) {
  const status = error?.status ?? error?.response?.status
  if (status === 503) return { type: 'warning', text: t('notConfigured') }
  if (status === 400) return { type: 'error', text: [t('invalidRequest'), error.message].filter(Boolean).join(' · ') }
  if (status === 404 || status === 409) return { type: 'warning', text: error.message || t('missing'), refresh: true }
  return { type: 'error', text: error?.message || t(fallback) }
}

function goCustomer(plan) {
  const query = { id: plan.customer_id, tab: 'followup-records', reminder_id: plan.id }
  if (plan.source_account_id) query.source_account_id = plan.source_account_id
  router.push({ path: '/customer360/list', query })
}

async function locateRouteId(version) {
  if (!routeId.value) return
  await nextTick()
  if (version !== requestVersion) return
  const zone = zones.value.find(section => section.items.some(plan => plan.id === routeId.value))
  if (!zone) { ElMessage.info(t(pending.value.length >= pendingLimit ? 'missingAtCap' : 'missing')); return }
  document.getElementById(`fu-${zone.key}-${routeId.value}`)?.scrollIntoView?.({ behavior: 'smooth', block: 'center' })
}

function readList(response) {
  const list = (response?.data ?? response)?.list
  if (!Array.isArray(list)) throw new Error(t('unavailable'))
  return list
}

async function reload() {
  const version = ++requestVersion
  const owner = currentOwner.value
  submitting.value = false
  dialog.value = false
  form.value = {}
  today.value = []
  pending.value = []
  overdue.value = []
  todayDate.value = ''
  if (!owner) {
    loading.value = false
    statusErrorType.value = 'error'
    statusError.value = t('noOwner')
    return
  }
  loading.value = true
  statusError.value = ''
  try {
    const [calendar, tasks, late] = await Promise.all([followupApi.today(owner), followupApi.pending(owner, pendingLimit), followupApi.overdue(owner)])
    if (version !== requestVersion) return
    today.value = readList(calendar)
    todayDate.value = (calendar.data ?? calendar).date || ''
    pending.value = readList(tasks)
    overdue.value = readList(late)
    await locateRouteId(version)
  } catch (error) {
    if (version !== requestVersion) return
    const { type, text } = describeError(error, 'unavailable')
    statusError.value = text
    statusErrorType.value = type
  } finally {
    if (version === requestVersion) loading.value = false
  }
}

function openAction(plan, kind) {
  if (loading.value || submitting.value) return
  action.value = kind
  form.value = { id: plan.id, result: 'contacted', note: '', due: new Date(plan.due_at) }
  dialog.value = true
}

async function savePlan(kind, entry) {
  if (loading.value || submitting.value || !entry.id) return
  const version = requestVersion
  submitting.value = true
  try {
    if (kind === 'cancel') {
      await ElMessageBox.confirm(t('confirm'), t('cancelPlan'), { type: 'warning' })
      if (version !== requestVersion) return
      await followupApi.cancel(entry.id)
    } else if (kind === 'complete') {
      await followupApi.complete(entry.id, entry.result, entry.note)
    } else {
      await followupApi.reschedule(entry.id, entry.due.toISOString())
    }
    if (version !== requestVersion) return
    ElMessage.success(t({ complete: 'completed', reschedule: 'changed', cancel: 'cancelled' }[kind]))
    dialog.value = false
    await reload()
  } catch (error) {
    if (version !== requestVersion || error === 'cancel' || error === 'close') return
    const { type, text, refresh } = describeError(error, 'saveFailed')
    if (!isUserReportedError(error)) ElMessage[type](text)
    if (refresh) await reload()
  } finally {
    if (version === requestVersion) submitting.value = false
  }
}

function submit() {
  if (!dialog.value) return
  if (action.value === 'reschedule' && !form.value.due) { ElMessage.warning(t('required')); return }
  return savePlan(action.value, form.value)
}

function cancelPlan(plan) {
  return savePlan('cancel', plan)
}

watch([currentOwner, routeId], reload, { immediate: true })
onBeforeUnmount(() => { requestVersion++ })
</script>

<style scoped>
.followup-today { padding: 4px 0 24px; }
.page-head { display: flex; align-items: flex-start; justify-content: space-between; gap: 16px; margin-bottom: 12px; }
.page-title { margin: 0; font-size: 18px; font-weight: 600; }
.head-note, .fu-item p, .zone-empty { font-size: 13px; color: var(--el-text-color-secondary); }
.zone-grid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 12px; }
.zone-card { border-radius: 10px; }
.zone-head, .fu-line, .fu-actions { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.zone-empty { padding: 24px 0; text-align: center; }
.fu-list { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 10px; }
.fu-item { padding: 12px; border: 1px solid var(--el-border-color-lighter); border-radius: 8px; overflow-wrap: anywhere; }
.fu-item.fu-active { border-color: var(--el-color-primary); background: var(--el-color-primary-light-9); }
.fu-title { font-size: 14px; font-weight: 500; }
.zone-head .danger, .fu-item .danger { color: var(--el-color-danger); }
.fu-actions .el-button { margin: 0; }
@media (max-width: 1100px) { .zone-grid { grid-template-columns: 1fr; } }
</style>
