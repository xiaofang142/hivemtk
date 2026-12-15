<template>
  <div class="order-draft-detail">
    <el-alert
      v-if="!me"
      class="mb-12"
      type="info"
      show-icon
      :closable="false"
      :title="t('businessCopy.identity.title')"
      :description="t('businessCopy.identity.orderDraftDescription')"
    />
    <el-alert
      v-if="loadError"
      class="mb-12"
      :type="loadError === 404 ? 'info' : 'warning'"
      show-icon
      :closable="false"
      :title="errorTitle"
      :description="errorDescription"
    />

    <el-card
      v-loading="loading"
      shadow="never"
    >
      <template #header>
        <div class="card-header">
          <div class="header-left">
            <el-button
              link
              type="primary"
              @click="goBack"
            >
              ← 返回列表
            </el-button>
            <span>草稿详情</span>
            <el-tag
              v-if="draft"
              size="small"
              :type="STATUS_TAGS[draft.status] || 'info'"
            >
              {{ STATUS_LABELS[draft.status] || draft.status }}
            </el-tag>
          </div>
          <div
            v-if="draft && draft.status === 'pending'"
            class="header-actions"
          >
            <el-button
              type="success"
              :disabled="!canAct || dirty"
              :loading="acting === 'confirm'"
              @click="doConfirm"
            >
              确认成单
            </el-button>
            <el-button
              type="danger"
              plain
              :disabled="!canAct"
              :loading="acting === 'cancel'"
              @click="doCancel"
            >
              取消草稿
            </el-button>
          </div>
        </div>
      </template>

      <template v-if="draft">
        <el-descriptions
          :column="2"
          border
          class="mb-12"
        >
          <el-descriptions-item label="草稿 id">
            <span class="mono">{{ draft.id }}</span>
          </el-descriptions-item>
          <el-descriptions-item label="状态">
            {{ STATUS_LABELS[draft.status] || draft.status }}
          </el-descriptions-item>
          <el-descriptions-item label="客户">
            <EntityLabel
              entity="customer"
              :value="draft.customer_id"
            />
          </el-descriptions-item>
          <el-descriptions-item :label="t('businessCopy.orderDraft.owner')">
            <EntityLabel
              entity="user"
              :value="draft.owner_id"
            />
          </el-descriptions-item>
          <el-descriptions-item label="产品">
            {{ draft.product_name }}
            <el-tag
              v-if="draft.category"
              size="small"
              type="info"
              class="ml-6"
            >
              {{ draft.category }}
            </el-tag>
          </el-descriptions-item>
          <el-descriptions-item label="置信度">
            {{ pct(draft.confidence) }}
          </el-descriptions-item>
          <el-descriptions-item label="数量">
            {{ draft.quantity }}
          </el-descriptions-item>
          <el-descriptions-item label="单价 × 总额">
            {{ money(draft.unit_price) }} × {{ draft.quantity }} = <b>{{ money(draft.total_amount) }}</b>
          </el-descriptions-item>
          <el-descriptions-item label="来源">
            {{ draft.source }}
          </el-descriptions-item>
          <el-descriptions-item label="意向 id">
            <span class="mono">{{ draft.intent_id || '—' }}</span>
          </el-descriptions-item>
          <el-descriptions-item
            :span="2"
            label="来源原文"
          >
            {{ draft.source_text || '—' }}
          </el-descriptions-item>
          <el-descriptions-item
            :span="2"
            label="备注"
          >
            {{ draft.note || '—' }}
          </el-descriptions-item>
          <el-descriptions-item label="创建">
            {{ formatTime(draft.created_at) }}
          </el-descriptions-item>
          <el-descriptions-item label="到期">
            <span :class="{ overdue: isExpiredSoon(draft) }">{{ formatTime(draft.expires_at) }}</span>
          </el-descriptions-item>
          <el-descriptions-item
            v-if="draft.order_id"
            label="订单 id"
          >
            <span class="mono">{{ draft.order_id }}</span>
          </el-descriptions-item>
          <el-descriptions-item
            v-if="draft.confirmed_at"
            label="确认时间"
          >
            {{ formatTime(draft.confirmed_at) }}
          </el-descriptions-item>
          <el-descriptions-item
            v-if="draft.cancel_reason"
            :span="2"
            label="取消理由"
          >
            {{ draft.cancel_reason }}
          </el-descriptions-item>
        </el-descriptions>

        <el-alert
          v-if="draft.status !== 'pending'"
          class="mb-12"
          type="info"
          show-icon
          :closable="false"
          :title="terminalHint(draft)"
        />

        <el-card
          v-if="draft.status === 'pending'"
          shadow="never"
        >
          <template #header>
            <div class="card-header">
              <span>确认前修改（改价 / 改量 / 改产品名 / 加备注）</span>
              <el-button
                type="primary"
                :disabled="!canAct || !dirty || !!editError"
                :loading="acting === 'edit'"
                @click="doEdit"
              >
                保存修改
              </el-button>
            </div>
          </template>

          <el-form
            :disabled="!canAct"
            label-width="96px"
            @submit.prevent
          >
            <el-form-item label="产品名">
              <el-input
                v-model="form.product_name"
                maxlength="200"
                :placeholder="t('businessCopy.orderDraft.productNameHint')"
              />
            </el-form-item>
            <el-form-item label="数量">
              <el-input-number
                v-model="form.quantity"
                :min="1"
                :max="999999"
              />
            </el-form-item>
            <el-form-item label="单价">
              <el-input-number
                v-model="form.unit_price"
                :min="0"
                :precision="2"
                :step="1"
              />
            </el-form-item>
            <el-form-item label="备注">
              <el-input
                v-model="form.note"
                type="textarea"
                :rows="3"
                maxlength="2000"
                show-word-limit
              />
            </el-form-item>
          </el-form>
          <p
            v-if="dirty"
            class="hint"
            role="status"
          >
            {{ editError || '请先保存修改，再确认成单。' }}
          </p>
          <p class="hint">
            {{ t('businessCopy.orderDraft.editHint') }}
          </p>
        </el-card>
      </template>
    </el-card>
  </div>
</template>

<script setup>
import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { orderDraftApi } from '@/api/orderDraft'
import EntityLabel from '@/components/EntityLabel.vue'
import { useUserStore } from '@/stores/user'
import { useI18n } from 'vue-i18n'
import { isUserReportedError } from '@/utils/errorReporting'

const { t } = useI18n()

const STATUS_TAGS = { pending: 'warning', confirmed: 'success', cancelled: 'info', expired: 'danger' }
const STATUS_LABELS = { pending: '待确认', confirmed: '已确认', cancelled: '已取消', expired: '已过期' }

const route = useRoute()
const router = useRouter()
const userStore = useUserStore()
const me = computed(() => String(userStore.userInfo?.id ?? ''))

const loading = ref(false)
const acting = ref('')
const loadError = ref(0)
const loadErrorMsg = ref('')
const draft = ref(null)
const form = reactive({ product_name: '', quantity: 1, unit_price: 0, note: '' })

const draftId = computed(() => String(route.params.id || ''))
let requestVersion = 0
const canAct = computed(() => Boolean(me.value && !loading.value && !acting.value && draft.value?.status === 'pending' && draft.value.id === draftId.value))
const editError = computed(() => {
  if (!form.product_name.trim()) return '产品名不能为空'
  if (!Number.isSafeInteger(form.quantity) || form.quantity < 1 || form.quantity > 999999) return '数量需为 1 到 999999 的整数'
  if (!Number.isFinite(form.unit_price) || form.unit_price < 0) return '请填写非负单价'
  return ''
})

const errorTitle = computed(() => {
  if (loadError.value === 404) return '这条草稿不存在（或已被清扫）'
  if (loadError.value === 503) return t('businessCopy.orderDraft.unavailableTitle')
  return '草稿读取失败'
})
const errorDescription = computed(() => {
  if (loadError.value === 404) return '它可能刚被别人确认/取消，或已过期被清扫器收口。'
  if (loadError.value === 503) return t('businessCopy.orderDraft.detailUnavailableDescription')
  return `${loadErrorMsg.value || '后端回了非 404 的错误'}；不要当成草稿没了。`
})

const dirty = computed(() => {
  const d = draft.value
  if (!d) return false
  return (
    form.product_name.trim() !== (d.product_name || '').trim() ||
    form.quantity !== d.quantity ||
    form.unit_price !== d.unit_price ||
    form.note !== (d.note || '')
  )
})

function fillForm(d) {
  form.product_name = d.product_name || ''
  form.quantity = d.quantity || 1
  form.unit_price = Number(d.unit_price) || 0
  form.note = d.note || ''
}

function money(v) {
  const n = Number(v)
  return Number.isFinite(n) ? n.toFixed(2) : '—'
}

function pct(v) {
  const n = Number(v)
  return Number.isFinite(n) ? `${Math.round(n * 1000) / 10}%` : '—'
}

function formatTime(value) {
  if (!value) return '—'
  const d = new Date(value)
  return Number.isNaN(d.getTime()) ? String(value) : d.toLocaleString()
}

function isExpiredSoon(d) {
  const t = new Date(d.expires_at).getTime()
  if (Number.isNaN(t)) return false
  return t - Date.now() < 3600 * 1000
}

function terminalHint(d) {
  if (d.status === 'confirmed') return `这条已确认成单${d.order_id ? `（订单 ${d.order_id}）` : ''}，草稿侧不可再改。`
  if (d.status === 'cancelled') return `这条已取消${d.cancel_reason ? `：${d.cancel_reason}` : ''}，不可再操作。`
  if (d.status === 'expired') return '这条已过期，清扫器会按节拍收口；要继续谈就让 AI 重新产一条。'
  return ''
}

async function load() {
  const version = ++requestVersion
  const id = draftId.value
  acting.value = ''
  draft.value = null
  if (!id) {
    loading.value = false
    loadError.value = 404
    return
  }
  loading.value = true
  loadError.value = 0
  loadErrorMsg.value = ''
  try {
    const gate = await orderDraftApi.stats().catch(() => null)
    if (version !== requestVersion) return
    if (gate && gate.assembled === false) {
      loadError.value = 503
      return
    }
    const d = await orderDraftApi.get(id)
    if (version !== requestVersion) return
    if (d?.id !== id) throw new Error('草稿编号不匹配')
    draft.value = d
    fillForm(d)
  } catch (err) {
    if (version !== requestVersion) return
    draft.value = null
    loadError.value = err?.status || err?.response?.status || 500
    loadErrorMsg.value = err?.message || ''
  } finally {
    if (version === requestVersion) loading.value = false
  }
}

function goBack() {
  router.push('/dashboard/drafts')
}

async function runAction(action, submit) {
  if (!canAct.value) return
  const version = requestVersion
  const id = draftId.value
  const isCurrent = () => requestVersion === version && draftId.value === id
  acting.value = action
  try {
    await submit(id, isCurrent)
  } catch (err) {
    if (!isCurrent() || err === 'cancel' || err === 'close') return
    if (!isUserReportedError(err)) ElMessage.error(err?.message || '草稿操作失败')
    const status = err?.status ?? err?.response?.status
    if (status === 404 || status === 409) await load()
  } finally {
    if (isCurrent()) acting.value = ''
  }
}

function doConfirm() {
  if (dirty.value) return
  return runAction('confirm', async (id, isCurrent) => {
    await ElMessageBox.confirm(
      `确认把「${draft.value.product_name}」×${draft.value.quantity} 转成正式订单？确认后草稿不可再改。`,
      '确认成单',
      { confirmButtonText: '确认成单', cancelButtonText: '再想想', type: 'warning' }
    )
    if (!isCurrent() || dirty.value) return
    const result = await orderDraftApi.confirm(id)
    if (!isCurrent()) return
    if (result?.order_provisional) {
      ElMessage.warning(
        t('businessCopy.orderDraft.provisionalOrderWarning', { orderId: result.order_id || '—' })
      )
    } else {
      ElMessage.success(`已确认成单${result?.order_id ? `：订单 ${result.order_id}` : ''}`)
    }
    await load()
  })
}

function doCancel() {
  return runAction('cancel', async (id, isCurrent) => {
    const { value: reason } = await ElMessageBox.prompt(
      `取消「${draft.value.product_name}」这张草稿，必须给理由`,
      '取消草稿',
      {
        inputType: 'textarea',
        inputPlaceholder: '例如：客户不要了 / 价格谈不拢 / 重复草稿',
        inputValidator: (v) => (v && v.trim() ? true : '取消必须写理由（理由是取消原因分析的唯一原料）'),
        confirmButtonText: '取消草稿',
        cancelButtonText: '返回'
      }
    )
    if (!isCurrent() || !reason?.trim()) return
    await orderDraftApi.cancel(id, reason.trim())
    if (!isCurrent()) return
    ElMessage.success('已取消')
    await load()
  })
}

function doEdit() {
  const d = draft.value
  if (!d || !dirty.value || editError.value) return
  const updates = {}
  if (form.product_name.trim() !== (d.product_name || '').trim()) updates.product_name = form.product_name.trim()
  if (form.quantity !== d.quantity) updates.quantity = form.quantity
  if (form.unit_price !== d.unit_price) updates.unit_price = form.unit_price
  if (form.note !== (d.note || '')) updates.note = form.note
  if (!Object.keys(updates).length) return

  return runAction('edit', async (id, isCurrent) => {
    const fresh = await orderDraftApi.edit(id, updates)
    if (!isCurrent()) return
    if (fresh?.id !== id) throw new Error('草稿编号不匹配')
    draft.value = fresh
    fillForm(fresh)
    ElMessage.success('已保存（总额已按新值重算）')
  })
}

watch([draftId, me], load, { immediate: true })
onBeforeUnmount(() => { requestVersion++ })
</script>

<style scoped>
.card-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
}
.header-left {
  display: flex;
  align-items: center;
  gap: 10px;
}
.header-actions {
  display: flex;
  gap: 8px;
}
.mb-12 {
  margin-bottom: 12px;
}
.ml-6 {
  margin-left: 6px;
}
.overdue {
  color: #f56c6c;
}
.hint {
  color: #909399;
  font-size: 13px;
}
.mono {
  font-family: monospace;
  font-size: 12px;
}
</style>
