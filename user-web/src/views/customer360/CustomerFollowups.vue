<template>
  <el-card
    shadow="never"
    class="customer-followups"
  >
    <div class="followup-record-head">
      <strong>{{ t('actual') }} · {{ total }}</strong>
      <el-button
        :disabled="!canWrite"
        @click="openForm(true)"
      >
        {{ t('schedule') }}
      </el-button>
      <el-button
        class="followup-add"
        type="primary"
        :disabled="!canWrite"
        @click="openForm(false)"
      >
        {{ t('add') }}
      </el-button>
    </div>
    <p class="hint">
      {{ t('tip') }}
    </p>
    <div
      v-if="optionsError"
      role="alert"
    >
      {{ t('optionsFailed') }}
      <el-button
        link
        type="primary"
        @click="loadOptions()"
      >
        {{ t('retry') }}
      </el-button>
    </div>
    <div
      v-else-if="!loadingOptions && !canWrite"
      class="hint"
    >
      {{ t('readOnly') }}
    </div>
    <div
      v-if="options.accounts?.length > 1"
      class="account-picker"
    >
      <span>{{ t('account') }}</span>
      <el-select
        v-model="account"
        :disabled="loadingOptions"
        @change="loadOptions"
      >
        <el-option
          v-for="id in options.accounts"
          :key="id"
          :label="id || t('none')"
          :value="id"
        />
      </el-select>
    </div>
    <div
      v-for="plan in options.reminders"
      :key="plan.id"
      class="plan"
      :class="{ highlighted: plan.id === reminderId }"
    >
      <el-tag type="warning">
        {{ t('plan') }}
      </el-tag>
      <span>{{ fmtTime(plan.due_at) }} · {{ plan.title }}</span>
      <el-button
        link
        type="primary"
        :disabled="loadingOptions"
        @click="openForm(false, plan)"
      >
        {{ t('linked') }}
      </el-button>
    </div>
    <div
      v-loading="loading"
      class="history"
    >
      <div
        v-if="loadError"
        role="alert"
      >
        {{ t('failed') }}
        <el-button
          link
          class="followup-retry"
          type="primary"
          @click="loadHistory(page)"
        >
          {{ t('retry') }}
        </el-button>
      </div>
      <el-empty
        v-else-if="!records.length && !loading"
        :description="t('empty')"
        :image-size="80"
      />
      <el-timeline v-else>
        <el-timeline-item
          v-for="item in records"
          :key="item.record_id"
          :timestamp="fmtTime(item.created_at)"
          placement="top"
        >
          <div class="summary">
            <el-tag size="small">
              {{ t(item.followup_type || 'note') }}
            </el-tag>
            <span v-if="item.channel">{{ item.channel }}</span>
            <span>{{ t('owner') }} · {{ choiceLabel('owners', item.owner_id) }}</span>
            <span>{{ t('account') }} · {{ item.source_account_id || t('none') }}</span>
            <span v-if="item.company_id">{{ t('company') }} · {{ choiceLabel('companies', item.company_id) }}</span>
            <span v-if="item.contact_id">{{ t('contact') }} · {{ choiceLabel('contacts', item.contact_id) }}</span>
            <span v-if="item.opportunity_ref || item.opportunity_id">{{ t('opportunity') }} · {{ choiceLabel('opportunities', item.opportunity_ref || item.opportunity_id) }}</span>
          </div>
          <p>{{ item.content }}</p>
          <p v-if="item.result">
            {{ t('result') }} · {{ item.source === 'reminder' ? t(item.result) : item.result }}
          </p>
          <p v-if="item.next_action">
            {{ t('next') }} · {{ item.next_action }}
          </p>
          <p v-if="item.next_followup_at">
            {{ t('nextTime') }} · {{ fmtTime(item.next_followup_at) }}
          </p>
          <div class="summary">
            <span v-if="item.source">{{ t('source') }} · {{ t(item.source) }} {{ item.source_ref }}</span>
            <span v-if="item.reminder_id">{{ t('reminder') }} · {{ item.reminder_id }}</span>
          </div>
        </el-timeline-item>
      </el-timeline>
    </div>
    <el-pagination
      v-if="total > pageSize"
      :current-page="page"
      :total="total"
      :page-size="pageSize"
      :disabled="loading"
      layout="prev, pager, next, total"
      @current-change="loadHistory"
    />
    <el-dialog
      v-model="dialog"
      :title="t(onlyPlan ? 'schedule' : 'add')"
      width="min(640px, 95vw)"
      append-to-body
      destroy-on-close
    >
      <el-form
        :model="form"
        label-position="top"
        class="followup-form"
      >
        <div class="form-controls wide">
          <span>{{ t('account') }} · {{ account || t('none') }}</span>
          <el-button
            link
            type="primary"
            @click="showGuide"
          >
            {{ t('help') }}
          </el-button>
        </div>
        <el-form-item
          :label="t('owner')"
          required
        >
          <el-select
            v-model="form.owner_id"
            class="followup-owner"
            filterable
            :disabled="!!form.reminder_id"
          >
            <el-option
              v-for="owner in options.owners"
              :key="owner.id"
              :label="owner.name"
              :value="owner.id"
            />
          </el-select>
        </el-form-item>
        <template v-if="!onlyPlan">
          <el-form-item :label="t('linked')">
            <el-select
              v-model="form.reminder_id"
              clearable
              filterable
              @change="selectPlan"
            >
              <el-option
                v-for="plan in options.reminders"
                :key="plan.id"
                :label="`${plan.title} · ${fmtTime(plan.due_at)}`"
                :value="plan.id"
              />
            </el-select>
          </el-form-item>
          <el-form-item
            v-for="choice in associations"
            :key="choice.key"
            :label="t(choice.label)"
          >
            <el-select
              v-model="form[choice.key]"
              :class="`followup-${choice.label}`"
              filterable
              clearable
            >
              <el-option
                v-for="option in options[choice.list]"
                :key="option.id"
                :value="option.id"
                :label="choiceLabel(choice.list, option.id)"
              />
            </el-select>
          </el-form-item>
          <el-form-item :label="t('type')">
            <el-select v-model="form.followup_type">
              <el-option
                v-for="kind in kinds"
                :key="kind"
                :label="t(kind)"
                :value="kind"
              />
            </el-select>
          </el-form-item>
          <el-form-item :label="t('channel')">
            <ChannelSelect
              v-model="form.channel"
              :placeholder="t('channel')"
            />
          </el-form-item>
          <el-form-item :label="t('sourceRef')">
            <el-input
              v-model="form.source_ref"
              maxlength="255"
            />
          </el-form-item>
          <el-form-item
            :label="t('content')"
            required
            class="wide"
          >
            <el-input
              v-model="form.content"
              class="followup-content"
              type="textarea"
              :rows="3"
            />
          </el-form-item>
          <el-form-item
            :label="t('result')"
            class="wide"
          >
            <el-input
              v-model="form.result"
              class="followup-result"
              type="textarea"
              :rows="2"
            />
          </el-form-item>
        </template>
        <el-form-item
          :label="t(onlyPlan ? 'plan' : 'next')"
          :required="onlyPlan"
        >
          <el-input
            v-model="form.next_action"
            class="followup-next"
          />
        </el-form-item>
        <el-form-item
          :label="t(onlyPlan ? 'due' : 'nextTime')"
          :required="onlyPlan"
        >
          <el-date-picker
            v-model="form.next_followup_at"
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
          class="followup-save"
          :loading="saving"
          @click="save"
        >
          {{ t('save') }}
        </el-button>
      </template>
    </el-dialog>
  </el-card>
</template>

<script setup>
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { driver } from 'driver.js'
import ChannelSelect from '@/components/ChannelSelect.vue'
import { followupRecordApi } from '@/api/followupRecord.js'
import { followupApi } from '@/api/followup.js'
import { fmtTime } from '@/utils/time'
import { useUserStore } from '@/stores/user'
import { followupText as t } from '@/views/followups/messages.js'

const props = defineProps({ customerId: { type: String, required: true }, sourceAccountId: { type: String, default: '' }, reminderId: { type: String, default: '' } })
const user = useUserStore()
const pageSize = 50
const page = ref(1)
const total = ref(0)
const records = ref([])
const options = ref({})
const account = ref(props.sourceAccountId)
const loading = ref(false)
const loadError = ref(false)
const loadingOptions = ref(false)
const optionsError = ref(false)
const canWrite = computed(() => !!options.value.accounts?.length && !loadingOptions.value && !optionsError.value)
const dialog = ref(false)
const onlyPlan = ref(false)
const saving = ref(false)
const form = ref({})
let historyVersion = 0
let optionsVersion = 0
let disposed = false
let guide
const kinds = ['note', 'call', 'meeting', 'wechat', 'email', 'visit', 'quote', 'other']
const associations = [
  { key: 'opportunity_ref', list: 'opportunities', label: 'opportunity' },
  { key: 'company_id', list: 'companies', label: 'company' },
  { key: 'contact_id', list: 'contacts', label: 'contact' }
]

function showGuide() {
  guide ||= driver()
  guide.highlight({ element: '.followup-form', popover: { title: t('help'), description: t('choose') } })
}

function choiceLabel(list, id) {
  const choice = options.value[list]?.find(item => String(item.id) === String(id))
  return choice?.name ? `${choice.name} (${id})` : String(id)
}

async function loadHistory(targetPage = 1) {
  const version = ++historyVersion
  page.value = targetPage
  loading.value = true
  loadError.value = false
  records.value = []
  try {
    const response = await followupRecordApi.list({ customer_id: props.customerId, page: targetPage, page_size: pageSize })
    if (version !== historyVersion) return
    const payload = response?.data ?? response
    if (!Array.isArray(payload?.list)) throw new Error(t('failed'))
    records.value = payload.list
    total.value = Number(payload.total ?? payload.list.length)
  } catch {
    if (version === historyVersion) loadError.value = true
  } finally {
    if (version === historyVersion) loading.value = false
  }
}

async function loadOptions(selected = '') {
  const version = ++optionsVersion
  loadingOptions.value = true
  optionsError.value = false
  options.value = {}
  try {
    const response = await followupRecordApi.options({ customer_id: props.customerId, source_account_id: selected || undefined })
    if (version !== optionsVersion) return
    const payload = response?.data ?? response
    if (!Array.isArray(payload?.accounts)) throw new Error(t('optionsFailed'))
    if (!selected && account.value && payload.accounts.includes(account.value) && payload.accounts[0] !== account.value) return loadOptions(account.value)
    account.value = selected || payload.accounts[0] || ''
    options.value = payload
  } catch {
    if (version === optionsVersion) optionsError.value = true
  } finally {
    if (version === optionsVersion) loadingOptions.value = false
  }
}

function selectPlan(id) {
  const plan = options.value.reminders?.find(item => item.id === id)
  if (plan) form.value.owner_id = Number(plan.owner_id)
}

function openForm(planOnly, plan) {
  onlyPlan.value = planOnly
  const owner = options.value.owners?.find(item => item.id === Number(user.userInfo?.id))
  form.value = { owner_id: owner?.id ?? options.value.owners?.[0]?.id, followup_type: 'note', channel: '', content: '', result: '', next_action: '', reminder_id: plan?.id || '', source: 'manual', source_ref: '' }
  if (plan) selectPlan(plan.id)
  dialog.value = true
}

async function save() {
  if (saving.value || !canWrite.value) return
  const entry = form.value
  if (!entry.owner_id || (onlyPlan.value ? !entry.next_action.trim() || !entry.next_followup_at : !entry.content.trim())) {
    ElMessage.warning(t('required'))
    return
  }
  saving.value = true
  try {
    const base = { customer_id: props.customerId, owner_id: entry.owner_id, source_account_id: account.value }
    const due = entry.next_followup_at?.toISOString()
    if (onlyPlan.value) {
      await followupApi.schedule({ ...base, title: entry.next_action.trim(), due_at: due })
    } else {
      await followupRecordApi.create({ ...entry, ...base, content: entry.content.trim(), next_followup_at: due })
    }
    if (disposed) return
    ElMessage.success(t(onlyPlan.value ? 'planned' : 'saved'))
    dialog.value = false
    await Promise.all([loadOptions(account.value), onlyPlan.value ? undefined : loadHistory(1)])
  } catch {
    if (!disposed) ElMessage.error(t('saveFailed'))
  } finally {
    saving.value = false
  }
}

onMounted(() => { loadHistory(); loadOptions() })
onBeforeUnmount(() => {
  disposed = true
  historyVersion++
  optionsVersion++
  guide?.destroy()
})
</script>

<style scoped>
.followup-record-head, .form-controls, .account-picker, .plan, .summary { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.followup-record-head strong, .form-controls span { margin-right: auto; }
.hint, .summary { font-size: 13px; color: var(--el-text-color-secondary); }
.account-picker .el-select { width: 220px; }
.plan { padding: 8px; border-bottom: 1px solid var(--el-border-color-lighter); overflow-wrap: anywhere; }
.highlighted { background: var(--el-color-primary-light-9); }
.history { margin-top: 16px; min-height: 90px; overflow-wrap: anywhere; }
.history p { white-space: pre-wrap; margin: 6px 0; }
.followup-form { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); column-gap: 16px; }
.wide { grid-column: 1 / -1; }
@media (max-width: 620px) { .followup-form { grid-template-columns: minmax(0, 1fr); } }
</style>
