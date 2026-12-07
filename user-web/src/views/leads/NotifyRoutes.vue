<template>
  <div class="leads-page">
    <div class="page-head">
      <div>
        <h2 class="page-title">
          线索通知路由
        </h2>
        <span class="page-sub">
          选择渠道 → 渠道账号 → 通知方式即可。收件人固定为该账号的负责人，负责人本人的企微/飞书/TG 身份在「人员管理」维护。
        </span>
      </div>
      <div class="page-actions">
        <el-button @click="$router.push('/leads/mining-agents')">
          线索发现智能体
        </el-button>
        <el-button
          type="primary"
          @click="openCreate"
        >
          新增路由
        </el-button>
      </div>
    </div>

    <el-card shadow="never">
      <el-table
        v-loading="loading"
        :data="rows"
        border
        stripe
        empty-text="暂无通知路由"
      >
        <el-table-column
          label="渠道"
          width="120"
        >
          <template #default="{ row }">
            {{ catalog.channelLabel(channelOf(row)) || '—' }}
          </template>
        </el-table-column>
        <el-table-column
          label="渠道账号"
          min-width="180"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            {{ accountLabel(row.channel_account_id) }}
          </template>
        </el-table-column>
        <el-table-column
          label="通知对象"
          min-width="180"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            <div>{{ ownerLabel(row.channel_account_id) || '未设置负责人' }}</div>
            <div class="muted">
              账号负责人
            </div>
          </template>
        </el-table-column>
        <el-table-column
          label="通知方式"
          min-width="200"
        >
          <template #default="{ row }">
            <el-tag
              v-for="t in notifyTypesOf(row)"
              :key="t"
              size="small"
              class="type-tag"
            >
              {{ notifyTypeLabel(t) }}
            </el-tag>
            <span v-if="!notifyTypesOf(row).length">—</span>
          </template>
        </el-table-column>
        <el-table-column
          label="就绪"
          min-width="200"
        >
          <template #default="{ row }">
            <el-tag
              v-if="!row.readiness_gaps || row.readiness_gaps.length === 0"
              type="success"
              size="small"
            >
              可投递
            </el-tag>
            <el-tooltip
              v-else
              :content="(row.readiness_gaps || []).join('；')"
              placement="top"
            >
              <el-tag
                type="warning"
                size="small"
              >
                有 {{ row.readiness_gaps.length }} 处缺口
              </el-tag>
            </el-tooltip>
          </template>
        </el-table-column>
        <el-table-column
          label="启用"
          width="90"
        >
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="row.enabled ? 'success' : 'info'"
            >
              {{ row.enabled ? '启用' : '停用' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          label="操作"
          width="90"
          fixed="right"
        >
          <template #default="{ row }">
            <el-button
              link
              type="danger"
              @click="remove(row)"
            >
              删除
            </el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-dialog
      v-model="dialogVisible"
      title="新增通知路由"
      width="min(600px, 94vw)"
    >
      <el-alert
        type="info"
        :closable="false"
        show-icon
        class="mb12"
      >
        <template #title>
          通知对象只能是账号负责人：该员工在「人员管理」里配置的对应渠道身份即为投递目标。
        </template>
      </el-alert>
      <el-form
        label-width="110px"
        @submit.prevent
      >
        <el-form-item
          label="渠道"
          required
        >
          <ChannelSelect
            v-model="form.channel_id"
            value-key="id"
            placeholder="选择要监听线索的渠道"
            style="width: 100%"
            @change="onChannelChange"
          />
        </el-form-item>
        <el-form-item
          label="渠道账号"
          required
        >
          <el-select
            v-model="form.channel_account_id"
            filterable
            clearable
            :loading="accountsLoading"
            :placeholder="form.channel_id ? '选择该渠道下的账号' : '请先选择渠道'"
            :disabled="!form.channel_id"
            style="width: 100%"
            @change="onAccountChange"
          >
            <el-option
              v-for="a in channelAccounts"
              :key="a.id"
              :label="`${a.name}（#${a.id}）`"
              :value="a.id"
            />
          </el-select>
          <div
            v-if="form.channel_id && !channelAccounts.length && !accountsLoading"
            class="field-tip"
          >
            该渠道还没有账号，先到「渠道 → 渠道账号」创建。
          </div>
        </el-form-item>
        <el-form-item label="通知对象">
          <el-input
            :model-value="selectedOwnerLabel"
            readonly
            placeholder="由所选账号的负责人自动确定"
          />
          <div
            v-if="form.channel_account_id && !selectedOwnerLabel"
            class="field-tip warn"
          >
            该账号还没有负责人，请先在「渠道 → 渠道账号」设置负责人。
          </div>
          <div
            v-else
            class="field-tip"
          >
            收件人固定为账号负责人，不能在此另选其他人。
          </div>
        </el-form-item>
        <el-form-item
          label="通知方式"
          required
        >
          <el-checkbox-group v-model="form.notify_types">
            <el-checkbox label="wecom">
              企业微信
            </el-checkbox>
            <el-checkbox label="feishu">
              飞书
            </el-checkbox>
            <el-checkbox label="telegram">
              Telegram
            </el-checkbox>
            <el-checkbox label="in_app">
              站内
            </el-checkbox>
          </el-checkbox-group>
          <div class="field-tip">
            {{ notifyTypeHint }}
          </div>
        </el-form-item>
        <el-form-item label="启用">
          <el-switch v-model="form.enabled" />
          <div class="field-tip">
            停用后该路由不参与选路，无需删除即可临时关闭。
          </div>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">
          取消
        </el-button>
        <el-button
          type="primary"
          :loading="saving"
          @click="save"
        >
          保存
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { leadsApi } from '@/api/leads'
import { channelAccountApi } from '@/api/channelAccount'
import { listSystemUsers } from '@/api/systemUser'
import ChannelSelect from '@/components/ChannelSelect.vue'
import { useChannelCatalogStore } from '@/stores/channelCatalog'

const catalog = useChannelCatalogStore()
const loading = ref(false)
const saving = ref(false)
const accountsLoading = ref(false)
const rows = ref([])
const allAccounts = ref([])
const employees = ref([])
const dialogVisible = ref(false)

const form = reactive({
  channel_id: null,
  channel_account_id: null,
  notify_types: ['wecom'],
  enabled: true
})

const channelAccounts = computed(() => {
  if (!form.channel_id) return []
  return allAccounts.value.filter((a) => Number(a.channel_id) === Number(form.channel_id))
})

const employeeNameByID = computed(() => {
  const map = new Map()
  employees.value.forEach((u) => map.set(String(u.id), u.real_name || u.username || `#${u.id}`))
  return map
})

const selectedAccount = computed(() => allAccounts.value.find((a) => Number(a.id) === Number(form.channel_account_id)) || null)

const selectedOwnerLabel = computed(() => {
  const owners = selectedAccount.value?.owner_user_ids || []
  const names = owners.map((id) => employeeNameByID.value.get(String(id)) || `#${id}`)
  return names.join('、')
})

const notifyTypeHint = computed(() => {
  const types = form.notify_types || []
  const external = types.filter((t) => t !== 'in_app')
  if (!external.length) return '仅站内通知：负责人在系统通知中心收到提醒。'
  const gaps = []
  const owner = selectedAccount.value?.owner_user_ids || []
  if (!owner.length) {
    gaps.push('账号未设置负责人')
  } else {
    employees.value.filter((u) => owner.includes(String(u.id))).forEach((u) => {
      if (external.includes('wecom') && !u.wecom_user_id) gaps.push(`${u.real_name || u.username} 缺企微 userid`)
      if (external.includes('feishu') && !u.feishu_open_id) gaps.push(`${u.real_name || u.username} 缺飞书 open_id`)
      if (external.includes('telegram') && !u.telegram_chat_id) gaps.push(`${u.real_name || u.username} 缺 TG chat_id`)
    })
  }
  return gaps.length ? `待补：${gaps.join('；')}` : '负责人的通道身份已就绪，可直接投递。'
})

function notifyTypesOf(row) {
  const types = Array.isArray(row.notify_types) ? row.notify_types.slice() : []
  if (row.notify_channel && !types.includes(row.notify_channel)) types.push(row.notify_channel)
  return types.filter((t) => t && t !== '')
}

function notifyTypeLabel(t) {
  return { wecom: '企业微信', feishu: '飞书', telegram: 'Telegram', in_app: '站内' }[t] || t
}

function channelOf(row) {
  if (row.channel) return row.channel
  const acc = allAccounts.value.find((a) => Number(a.id) === Number(row.channel_account_id))
  return acc ? catalog.channelLabel(acc.channel_id) : ''
}

function accountLabel(id) {
  if (!id) return '—'
  const acc = allAccounts.value.find((a) => Number(a.id) === Number(id))
  return acc ? `${acc.name}（#${acc.id}）` : `#${id}`
}

function ownerLabel(accountID) {
  const acc = allAccounts.value.find((a) => Number(a.id) === Number(accountID))
  const owners = acc?.owner_user_ids || []
  return owners.map((id) => employeeNameByID.value.get(String(id)) || `#${id}`).join('、')
}

async function loadAccounts() {
  accountsLoading.value = true
  try {
    const res = await channelAccountApi.listAccounts()
    allAccounts.value = Array.isArray(res?.list) ? res.list : (Array.isArray(res) ? res : [])
  } catch {
    allAccounts.value = []
  } finally {
    accountsLoading.value = false
  }
}

async function loadEmployees() {
  try {
    const res = await listSystemUsers({ page: 1, size: 200 })
    const list = res?.list || res?.data?.list || []
    employees.value = Array.isArray(list) ? list : []
  } catch {
    employees.value = []
  }
}

function onChannelChange() {
  form.channel_account_id = null
}

function onAccountChange() {
  // 负责人已由账号主数据确定，切换到新账号后无需再选人。
}

function emptyForm() {
  Object.assign(form, { channel_id: null, channel_account_id: null, notify_types: ['wecom'], enabled: true })
}

async function fetchList() {
  loading.value = true
  try {
    const res = await leadsApi.listNotifyRoutes()
    rows.value = Array.isArray(res?.list) ? res.list : (Array.isArray(res) ? res : [])
  } catch (e) {
    ElMessage.error(e?.message || '加载通知路由失败')
  } finally {
    loading.value = false
  }
}

function openCreate() {
  emptyForm()
  dialogVisible.value = true
}

async function save() {
  if (!form.channel_id) {
    ElMessage.warning('请选择渠道')
    return
  }
  if (!form.channel_account_id) {
    ElMessage.warning('请选择渠道账号')
    return
  }
  if (!(form.notify_types || []).length) {
    ElMessage.warning('请至少选择一种通知方式')
    return
  }
  const account = selectedAccount.value
  if (!(account?.owner_user_ids || []).length) {
    ElMessage.warning('该账号没有负责人，通知无法送达；请先在「渠道 → 渠道账号」设置负责人')
    return
  }
  saving.value = true
  const external = (form.notify_types || []).filter((t) => t !== 'in_app')
  try {
    await leadsApi.createNotifyRoute({
      scope: 'account',
      channel_account_id: form.channel_account_id,
      channel: channelOf({ channel_account_id: form.channel_account_id }),
      account_id: String(form.channel_account_id),
      notify_user_ids: account.owner_user_ids,
      notify_types: form.notify_types,
      notify_channel: external[0] || 'in_app',
      target: '',
      priority: 0,
      enabled: form.enabled
    })
    ElMessage.success('保存成功')
    dialogVisible.value = false
    await fetchList()
  } catch (e) {
    ElMessage.error(e?.message || '保存失败')
  } finally {
    saving.value = false
  }
}

async function remove(row) {
  try {
    await ElMessageBox.confirm(`确认删除该账号的线索通知路由？`, '提示', { type: 'warning' })
    await leadsApi.deleteNotifyRoute(row.route_id)
    ElMessage.success('已删除')
    await fetchList()
  } catch (e) {
    if (e !== 'cancel') ElMessage.error(e?.message || '删除失败')
  }
}

onMounted(async () => {
  catalog.ensure()
  await Promise.all([loadAccounts(), loadEmployees()])
  await fetchList()
})
</script>

<style scoped>
.leads-page { padding: 16px; }
.page-head { display: flex; align-items: flex-start; justify-content: space-between; margin-bottom: 12px; gap: 12px; flex-wrap: wrap; }
.page-actions { display: flex; align-items: center; gap: 8px; }
.page-title { margin: 0; font-size: 18px; }
.page-sub { display: block; color: #909399; font-size: 12px; line-height: 1.6; max-width: 720px; }
.field-tip { color: #909399; font-size: 12px; line-height: 1.4; margin-top: 4px; }
.field-tip.warn { color: #e6a23c; }
.muted { color: #909399; font-size: 12px; }
.mb12 { margin-bottom: 12px; }
.type-tag { margin-right: 6px; }
</style>
