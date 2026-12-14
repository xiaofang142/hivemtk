<template>
  <div class="followup-today">
    <div class="page-head">
      <div class="head-left">
        <h2 class="page-title">
          今日跟进
        </h2>
        <span class="page-sub">逾期、今日日历与全部待办，完成或取消即推进旅程</span>
      </div>
      <div class="head-right">
        <el-button
          :loading="loading"
          :disabled="submitting"
          size="small"
          @click="reload"
        >
          <el-icon><Refresh /></el-icon>
          <span>刷新</span>
        </el-button>
      </div>
    </div>

    <el-alert
      v-if="statusError"
      :title="statusError"
      :type="statusErrorType"
      show-icon
      :closable="false"
      class="head-alert"
    />

    <div
      v-else
      ref="zones"
      class="zone-grid"
    >
      <el-card
        v-loading="loading"
        shadow="never"
        class="zone-card"
      >
        <template #header>
          <div class="zone-head">
            <el-icon class="zone-icon danger">
              <WarningFilled />
            </el-icon>
            <span class="zone-title">已逾期</span>
            <el-tag
              size="small"
              type="danger"
              effect="plain"
            >
              {{ overdueList.length }}
            </el-tag>
          </div>
        </template>
        <div
          v-if="overdueList.length === 0 && !loading"
          class="zone-empty"
        >
          没有逾期提醒
        </div>
        <ul
          v-else
          class="fu-list"
        >
          <li
            v-for="r in overdueList"
            :key="r.id"
            class="fu-item"
            :class="{ 'fu-active': r.id === routeId }"
          >
            <div class="fu-line">
              <el-tag
                size="small"
                :type="priorityType(r.priority)"
              >
                {{ priorityLabel(r.priority) }}
              </el-tag>
              <el-tag
                size="small"
                effect="plain"
                type="info"
              >
                {{ r.type }}
              </el-tag>
              <span class="fu-title">{{ r.title || '（无标题）' }}</span>
            </div>
            <div class="fu-meta">
              <span class="fu-due overdue">应于 {{ fmtTime(r.due_at) }}</span>
              <span
                v-if="r.description"
                class="fu-desc"
              >{{ r.description }}</span>
            </div>
            <div class="fu-actions">
              <el-button
                size="small"
                type="primary"
                @click="openComplete(r)"
              >
                完成
              </el-button>
              <el-button
                size="small"
                @click="doCancel(r)"
              >
                取消
              </el-button>
            </div>
          </li>
        </ul>
      </el-card>

      <el-card
        v-loading="loading"
        shadow="never"
        class="zone-card"
      >
        <template #header>
          <div class="zone-head">
            <el-icon class="zone-icon">
              <Calendar />
            </el-icon>
            <span class="zone-title">今日日历</span>
            <span class="zone-date">{{ todayDate }}</span>
            <el-tag
              size="small"
              effect="plain"
            >
              {{ todayList.length }}
            </el-tag>
          </div>
        </template>
        <div
          v-if="todayList.length === 0 && !loading"
          class="zone-empty"
        >
          今天没有排程的跟进
        </div>
        <ul
          v-else
          class="fu-list"
        >
          <li
            v-for="r in todayList"
            :key="r.id"
            class="fu-item"
            :class="{ 'fu-active': r.id === routeId }"
          >
            <div class="fu-line">
              <el-tag
                size="small"
                :type="priorityType(r.priority)"
              >
                {{ priorityLabel(r.priority) }}
              </el-tag>
              <el-tag
                size="small"
                effect="plain"
                type="info"
              >
                {{ r.type }}
              </el-tag>
              <span class="fu-title">{{ r.title || '（无标题）' }}</span>
            </div>
            <div class="fu-meta">
              <span class="fu-due">应于 {{ fmtTime(r.due_at) }}</span>
              <span
                v-if="r.description"
                class="fu-desc"
              >{{ r.description }}</span>
            </div>
            <div class="fu-actions">
              <el-button
                size="small"
                type="primary"
                @click="openComplete(r)"
              >
                完成
              </el-button>
              <el-button
                size="small"
                @click="doCancel(r)"
              >
                取消
              </el-button>
            </div>
          </li>
        </ul>
      </el-card>

      <el-card
        v-loading="loading"
        shadow="never"
        class="zone-card"
      >
        <template #header>
          <div class="zone-head">
            <el-icon class="zone-icon">
              <List />
            </el-icon>
            <span class="zone-title">{{ pendingList.length === pendingLimit ? `前 ${pendingLimit} 条待办` : '全部待办' }}</span>
            <el-tag
              size="small"
              effect="plain"
            >
              {{ pendingList.length }}
            </el-tag>
          </div>
        </template>
        <div
          v-if="pendingList.length === 0 && !loading"
          class="zone-empty"
        >
          没有待办提醒
        </div>
        <ul
          v-else
          class="fu-list"
        >
          <li
            v-for="r in pendingList"
            :key="r.id"
            class="fu-item"
            :class="{ 'fu-active': r.id === routeId }"
          >
            <div class="fu-line">
              <el-tag
                size="small"
                :type="priorityType(r.priority)"
              >
                {{ priorityLabel(r.priority) }}
              </el-tag>
              <el-tag
                size="small"
                effect="plain"
                type="info"
              >
                {{ r.type }}
              </el-tag>
              <span class="fu-title">{{ r.title || '（无标题）' }}</span>
            </div>
            <div class="fu-meta">
              <span
                class="fu-due"
                :class="{ overdue: isOverdue(r) }"
              >应于 {{ fmtTime(r.due_at) }}</span>
              <span
                v-if="r.description"
                class="fu-desc"
              >{{ r.description }}</span>
            </div>
            <div class="fu-actions">
              <el-button
                size="small"
                type="primary"
                @click="openComplete(r)"
              >
                完成
              </el-button>
              <el-button
                size="small"
                @click="doCancel(r)"
              >
                取消
              </el-button>
            </div>
          </li>
        </ul>
      </el-card>
    </div>

    <el-dialog
      v-model="completeVisible"
      :close-on-click-modal="!submitting"
      :close-on-press-escape="!submitting"
      :show-close="!submitting"
      title="完成跟进"
      width="460px"
      append-to-body
    >
      <el-form
        :disabled="submitting"
        label-width="80px"
      >
        <el-form-item label="结果">
          <el-select
            v-model="completeForm.result"
            class="fu-select"
          >
            <el-option
              v-for="opt in resultOptions"
              :key="opt.value"
              :label="opt.label"
              :value="opt.value"
            />
          </el-select>
        </el-form-item>
        <el-form-item label="备注">
          <el-input
            v-model="completeForm.note"
            type="textarea"
            :rows="3"
            placeholder="本次沟通结论（可空）"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button
          :disabled="submitting"
          @click="completeVisible = false"
        >
          取消
        </el-button>
        <el-button
          type="primary"
          :loading="submitting"
          @click="doComplete"
        >
          确认完成
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { ref, computed, onBeforeUnmount, nextTick, watch } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Refresh, WarningFilled, Calendar, List } from '@element-plus/icons-vue'
import { followupApi } from '@/api/followup.js'
import { useUserStore } from '@/stores/user'
import { isUserReportedError } from '@/utils/errorReporting'

const route = useRoute()
const userStore = useUserStore()
const zones = ref(null)
const pendingLimit = 500
let requestVersion = 0

const loading = ref(false)
const submitting = ref(false)
const statusError = ref('')
const statusErrorType = ref('info')

const overdueList = ref([])
const todayList = ref([])
const pendingList = ref([])

const completeVisible = ref(false)
const completeForm = ref({ result: 'contacted', note: '' })
const activeReminder = ref(null)

const routeId = computed(() => route.params.id || '')
const todayDate = ref('')

const resultOptions = [
  { value: 'contacted', label: '已联系' },
  { value: 'interested', label: '有意向' },
  { value: 'quoted', label: '已报价' },
  { value: 'converted', label: '已转化' },
  { value: 'rejected', label: '已拒绝' },
  { value: 'lost', label: '已流失' },
  { value: 'no_response', label: '未回复' }
]

const priorityLabel = (p) => ({ 0: '低', 1: '普通', 2: '高', 3: '紧急' }[p] || '普通')
const priorityType = (p) => ({ 0: 'info', 1: 'info', 2: 'warning', 3: 'danger' }[p] || 'info')

const fmtTime = (s) => {
  if (!s) return '—'
  const d = new Date(s)
  if (Number.isNaN(d.getTime())) return String(s)
  const hh = String(d.getHours()).padStart(2, '0')
  const mi = String(d.getMinutes()).padStart(2, '0')
  const mm = String(d.getMonth() + 1).padStart(2, '0')
  const dd = String(d.getDate()).padStart(2, '0')
  return `${mm}-${dd} ${hh}:${mi}`
}

const isOverdue = (r) => !!r.due_at && new Date(r.due_at).getTime() < Date.now()

const describeError = (err) => {
  const status = err?.status ?? err?.response?.status
  const msg = err?.message || ''
  if (status === 503) return { text: '跟进服务未装配（草稿/旅程运行时未启用），非“没有跟进”', type: 'warning' }
  if (status === 400) return { text: `参数错误：${msg || '请检查筛选条件'}`, type: 'error' }
  if (status === 409) return { text: msg || '提醒已处理', type: 'warning' }
  if (status === 404) return { text: msg || '提醒不存在', type: 'warning' }
  return { text: msg || '加载失败', type: 'error' }
}

const currentOwnerId = () => String(userStore.userInfo?.id ?? '').trim()

const locateRouteId = async (version) => {
  if (!routeId.value) return
  await nextTick()
  if (version !== requestVersion) return
  const el = zones.value?.querySelector('.fu-active')
  if (el) {
    el.scrollIntoView?.({ behavior: 'smooth', block: 'center' })
    return
  }
  ElMessage.info(pendingList.value.length === pendingLimit ? '当前列表未找到该提醒，待办最多展示 500 条' : '该提醒不存在、已处理或不在你的待办中')
}

const reload = async () => {
  const version = ++requestVersion
  const ownerId = currentOwnerId()
  submitting.value = false
  completeVisible.value = false
  activeReminder.value = null
  todayList.value = []
  pendingList.value = []
  overdueList.value = []
  todayDate.value = ''
  if (!ownerId) {
    loading.value = false
    statusError.value = '未识别当前登录用户，无法按 owner 隔离跟进数据'
    statusErrorType.value = 'error'
    return
  }
  loading.value = true
  statusError.value = ''
  try {
    const [today, pending, overdue] = await Promise.all([
      followupApi.today(ownerId),
      followupApi.pending(ownerId, pendingLimit),
      followupApi.overdue(ownerId)
    ])
    if (version !== requestVersion) return
    if (![today, pending, overdue].every(result => Array.isArray(result?.list))) throw new Error('跟进列表格式异常')
    todayDate.value = today.date
    todayList.value = today.list
    pendingList.value = pending.list
    overdueList.value = overdue.list
    await locateRouteId(version)
  } catch (err) {
    if (version !== requestVersion) return
    const e = describeError(err)
    statusError.value = e.text
    statusErrorType.value = e.type
  } finally {
    if (version === requestVersion) loading.value = false
  }
}

const openComplete = (r) => {
  if (loading.value || submitting.value) return
  activeReminder.value = r
  completeForm.value = { result: 'contacted', note: '' }
  completeVisible.value = true
}

const handleActionFailure = async (err) => {
  const status = err?.status ?? err?.response?.status
  if (!isUserReportedError(err)) ElMessage.error(describeError(err).text)
  if (status === 404 || status === 409) await reload()
}

const doComplete = async () => {
  if (!activeReminder.value || !completeVisible.value || submitting.value) return
  const version = requestVersion
  submitting.value = true
  try {
    await followupApi.complete(activeReminder.value.id, completeForm.value.result, completeForm.value.note)
    if (version !== requestVersion) return
    ElMessage.success('已完成，旅程与销售事件已推进')
    completeVisible.value = false
    await reload()
  } catch (err) {
    if (version === requestVersion) await handleActionFailure(err)
  } finally {
    if (version === requestVersion) submitting.value = false
  }
}

const doCancel = async (r) => {
  if (loading.value || submitting.value) return
  const version = requestVersion
  submitting.value = true
  try {
    await ElMessageBox.confirm(`确认取消「${r.title || r.id}」？取消后不可恢复。`, '取消跟进', {
      type: 'warning',
      confirmButtonText: '确认取消',
      cancelButtonText: '再想想'
    })
    if (version !== requestVersion) return
    await followupApi.cancel(r.id)
    if (version !== requestVersion) return
    ElMessage.success('已取消')
    await reload()
  } catch (err) {
    if (version === requestVersion && err !== 'cancel' && err !== 'close') await handleActionFailure(err)
  } finally {
    if (version === requestVersion) submitting.value = false
  }
}

watch([currentOwnerId, routeId], reload, { immediate: true })
onBeforeUnmount(() => { requestVersion++ })
</script>

<style scoped>
.followup-today { padding: 4px 0 24px; }
.page-head { display: flex; align-items: flex-start; justify-content: space-between; gap: 16px; margin-bottom: 12px; }
.page-title { margin: 0; font-size: 18px; font-weight: 600; color: var(--el-text-color-primary); }
.page-sub { display: block; margin-top: 4px; font-size: 12px; color: var(--el-text-color-secondary); }
.head-alert { margin-bottom: 12px; }
.zone-grid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 12px; }
.zone-card { border-radius: 10px; }
.zone-head { display: flex; align-items: center; gap: 8px; }
.zone-title { font-weight: 600; }
.zone-date { font-size: 12px; color: var(--el-text-color-secondary); }
.zone-icon { color: var(--el-color-primary); }
.zone-icon.danger { color: var(--el-color-danger); }
.zone-empty { padding: 24px 0; text-align: center; font-size: 13px; color: var(--el-text-color-secondary); }
.fu-list { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 10px; }
.fu-item { padding: 10px; border: 1px solid var(--el-border-color-lighter); border-radius: 8px; transition: border-color .15s, background .15s; }
.fu-item.fu-active { border-color: var(--el-color-primary); background: var(--el-color-primary-light-9); }
.fu-line { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; }
.fu-title { font-size: 14px; font-weight: 500; color: var(--el-text-color-primary); }
.fu-meta { display: flex; align-items: center; gap: 8px; margin-top: 6px; font-size: 12px; color: var(--el-text-color-secondary); flex-wrap: wrap; }
.fu-due.overdue { color: var(--el-color-danger); font-weight: 600; }
.fu-desc { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; max-width: 60%; }
.fu-actions { display: flex; gap: 8px; margin-top: 8px; }
.fu-select { width: 100%; }
@media (max-width: 1100px) { .zone-grid { grid-template-columns: 1fr; } }
</style>
