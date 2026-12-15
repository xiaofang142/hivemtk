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
        :icon="Refresh"
        @click="reload"
      >
        {{ t(statusError ? 'retry' : 'refresh') }}
      </el-button>
    </div>
    <el-alert
      v-if="statusError"
      :title="statusError"
      type="error"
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
            <span v-if="zone.key === 'calendar'">{{ todayDate }}</span>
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
            <p v-if="plan.description && plan.description !== plan.title">
              {{ plan.description }}
            </p>
            <p :class="{ danger: new Date(plan.due_at).getTime() < Date.now() }">
              {{ t('due') }} · {{ fmtTime(plan.due_at) }}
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
                @click="openAction(plan, 'complete')"
              >
                {{ t('complete') }}
              </el-button>
              <el-button
                size="small"
                @click="openAction(plan, 'reschedule')"
              >
                {{ t('reschedule') }}
              </el-button>
              <el-button
                size="small"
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
        <el-button @click="dialog = false">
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
import { ref, computed, onMounted, nextTick, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Refresh, WarningFilled, Calendar, List } from '@element-plus/icons-vue'
import { followupApi } from '@/api/followup.js'
import { useUserStore } from '@/stores/user'
import { fmtTime } from '@/utils/time'
import { followupText as t } from './messages.js'

const route = useRoute()
const router = useRouter()
const userStore = useUserStore()
const loading = ref(false)
const submitting = ref(false)
const statusError = ref('')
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

function goCustomer(plan) {
  const query = { id: plan.customer_id, tab: 'followup-records', reminder_id: plan.id }
  if (plan.source_account_id) query.source_account_id = plan.source_account_id
  router.push({ path: '/customer360/list', query })
}

async function locateRouteId() {
  if (!routeId.value) return
  await nextTick()
  const zone = zones.value.find(section => section.items.some(plan => plan.id === routeId.value))
  if (!zone) { ElMessage.info(t('missing')); return }
  document.getElementById(`fu-${zone.key}-${routeId.value}`)?.scrollIntoView?.({ behavior: 'smooth', block: 'center' })
}

function readList(response) {
  const list = (response?.data ?? response)?.list
  if (!Array.isArray(list)) throw new Error(t('unavailable'))
  return list
}

async function reload() {
  const owner = String(userStore.userInfo?.id ?? '')
  if (!owner) {
    statusError.value = t('noOwner')
    return
  }
  loading.value = true
  statusError.value = ''
  try {
    const [calendar, tasks, late] = await Promise.all([followupApi.today(owner), followupApi.pending(owner, 500), followupApi.overdue(owner)])
    today.value = readList(calendar)
    todayDate.value = (calendar.data ?? calendar).date || ''
    pending.value = readList(tasks)
    overdue.value = readList(late)
    await locateRouteId()
  } catch {
    statusError.value = t('unavailable')
  } finally {
    loading.value = false
  }
}

function openAction(plan, kind) {
  action.value = kind
  form.value = { id: plan.id, result: 'contacted', note: '', due: new Date(plan.due_at) }
  dialog.value = true
}

async function submit() {
  if (submitting.value) return
  const entry = form.value
  if (action.value === 'reschedule' && !entry.due) { ElMessage.warning(t('required')); return }
  submitting.value = true
  try {
    if (action.value === 'complete') await followupApi.complete(entry.id, entry.result, entry.note)
    else await followupApi.reschedule(entry.id, entry.due.toISOString())
    ElMessage.success(t(action.value === 'complete' ? 'completed' : 'changed'))
    dialog.value = false
    await reload()
  } catch (error) {
    ElMessage.error(error?.message || t('saveFailed'))
  } finally {
    submitting.value = false
  }
}

async function cancelPlan(plan) {
  try {
    await ElMessageBox.confirm(t('confirm'), t('cancelPlan'), { type: 'warning' })
  } catch { return }
  try {
    await followupApi.cancel(plan.id)
    ElMessage.success(t('cancelled'))
    await reload()
  } catch (error) {
    ElMessage.error(error?.message || t('saveFailed'))
  }
}

watch(routeId, locateRouteId)
onMounted(reload)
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
