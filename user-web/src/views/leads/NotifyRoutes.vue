<template>
  <div class="leads-page">
    <div class="page-head">
      <div>
        <h2 class="page-title">
          线索通知路由
        </h2>
        <span class="page-sub">{{ t('leadNotifyConfig.pageSubSystem') }}</span>
        <span class="page-sub">优先级：账号维护人 → 渠道维护人 → 租户默认；送达记录按平台业务码判定</span>
      </div>
      <el-button
        type="primary"
        @click="openCreate"
      >
        新增路由
      </el-button>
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
          prop="route_id"
          label="RouteID"
          min-width="150"
        />
        <el-table-column
          prop="scope"
          label="层级"
          width="90"
        >
          <template #default="{ row }">
            <el-tag size="small">
              {{ scopeLabel(row.scope) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          label="账号"
          width="140"
        >
          <template #default="{ row }">
            {{ catalog.accountLabel(row.channel_account_id) }}
          </template>
        </el-table-column>
        <el-table-column
          label="渠道"
          width="110"
        >
          <template #default="{ row }">
            {{ catalog.channelLabel(row.channel) }}
          </template>
        </el-table-column>
        <el-table-column
          :label="t('leadNotifyConfig.recipientCol')"
          min-width="140"
        >
          <template #default="{ row }">
            {{ recipients(row.notify_user_ids) }}
          </template>
        </el-table-column>
        <el-table-column
          label="通道"
          min-width="140"
        >
          <template #default="{ row }">
            {{ join(row.notify_types) }}
          </template>
        </el-table-column>
        <el-table-column
          prop="target"
          :label="t('leadNotifyConfig.deliveryTargetLabel')"
          min-width="160"
          show-overflow-tooltip
        />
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
              :content="row.readiness_gaps.join('；')"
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
          label="操作"
          width="90"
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
      width="560px"
    >
      <el-alert
        :title="t('leadNotifyConfig.formNotice')"
        type="info"
        :closable="false"
        show-icon
        class="mb12"
      />
      <el-form
        label-width="110px"
        @submit.prevent
      >
        <el-form-item label="层级">
          <el-select v-model="form.scope">
            <el-option
              label="账号维护人"
              value="account"
            />
            <el-option
              label="渠道维护人"
              value="channel"
            />
            <el-option
              label="租户默认"
              value="tenant"
            />
          </el-select>
        </el-form-item>
        <el-form-item label="渠道账号">
          <ChannelAccountSelect
            v-model="form.channel_account_id"
            placeholder="account 层级必填"
          />
        </el-form-item>
        <el-form-item label="渠道">
          <ChannelSelect
            v-model="form.channel"
            placeholder="channel 层级必填"
          />
        </el-form-item>
        <el-form-item :label="t('leadNotifyConfig.recipientLabel')">
          <el-select
            v-model="form.notify_user_ids"
            multiple
            filterable
            clearable
            :placeholder="t('leadNotifyConfig.recipientPlaceholder')"
            style="width: 100%"
          >
            <el-option
              v-for="opt in employeeOptions"
              :key="opt.value"
              :label="opt.label"
              :value="opt.value"
            />
          </el-select>
          <div class="field-tip">
            {{ t('leadNotifyConfig.recipientTip') }}
          </div>
        </el-form-item>
        <el-form-item label="通知通道">
          <el-checkbox-group v-model="form.notify_types">
            <el-checkbox label="in_app">
              站内
            </el-checkbox>
            <el-checkbox label="telegram">
              TG
            </el-checkbox>
            <el-checkbox label="feishu">
              飞书
            </el-checkbox>
            <el-checkbox label="wecom">
              企业微信
            </el-checkbox>
          </el-checkbox-group>
          <div class="field-tip">
            企业微信走「应用消息→内部成员」，target 填 <code>账号ID:企微成员userid</code>；
            userid 来自企微通讯录，不是本系统员工 ID。
          </div>
        </el-form-item>
        <el-form-item :label="t('leadNotifyConfig.deliveryTargetLabel')">
          <el-input
            v-model="form.target"
            :placeholder="targetPlaceholder"
          />
          <div class="field-tip">
            {{ targetHint }}
          </div>
        </el-form-item>
        <el-form-item label="优先级">
          <el-input
            v-model.number="form.priority"
            placeholder="数字越小越优先"
          />
        </el-form-item>
        <el-form-item label="启用">
          <el-switch
            v-model="form.enabled"
            active-text="启用"
            inactive-text="停用"
          />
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
import { useI18n } from 'vue-i18n'
import { ElMessage, ElMessageBox } from 'element-plus'
import { leadsApi } from '@/api/leads'
import { listSystemUsers } from '@/api/systemUser'
import ChannelSelect from '@/components/ChannelSelect.vue'
import ChannelAccountSelect from '@/components/ChannelAccountSelect.vue'
import { useChannelCatalogStore } from '@/stores/channelCatalog'

// T05：线索通知配置 = 系统配置，收件人是本系统员工（system_users.id）。
// 员工下拉来自 /api/system/users，不来自客服/线索智能体注册表。
const { t } = useI18n()
const catalog = useChannelCatalogStore()
const loading = ref(false)
const saving = ref(false)
const rows = ref([])
const employees = ref([])
const dialogVisible = ref(false)
const form = reactive({
  scope: 'account', channel_account_id: 0, channel: '',
  notify_user_ids: [], notify_types: ['in_app'], target: '', priority: 0, enabled: true
})

const employeeOptions = computed(() => employees.value.map((u) => ({
  value: String(u.id),
  label: `${u.real_name || u.username || '员工'}（#${u.id}）`
})))

// target 格式随所选通道变化：站内忽略，TG/飞书/企微各自不同。
const targetPlaceholder = computed(() => {
  const types = form.notify_types || []
  if (types.includes('wecom')) return '账号ID:企微成员userid，例如 2:zhangsan'
  if (types.includes('telegram')) return '账号ID:chatID，例如 11:-1001234567890'
  if (types.includes('feishu')) return '账号ID:receiveID[:idType]，例如 3:oc_xxx:chat_id'
  return '站内通知无需填写'
})

const targetHint = computed(() => {
  const types = form.notify_types || []
  if (types.includes('in_app') && types.length === 1) return '站内通知忽略此项。'
  return 'target 第一段是本系统渠道账号 ID；第二段按通道填 chatID / receiveID / 企微 userid。'
})

// notify_channel 是「这条路由的主投递通道」，外部外发链按它选路。
// 不显式提交就会恒为默认 in_app，导致配了企微/飞书的路由在旧外发路径上被当成站内。
const primaryNotifyChannel = computed(() => {
  const types = form.notify_types || []
  for (const ch of ['wecom', 'feishu', 'telegram']) {
    if (types.includes(ch)) return ch
  }
  return 'in_app'
})

function scopeLabel(scope) {
  return { account: '账号', channel: '渠道', tenant: '租户' }[scope] || '旧路由'
}

function join(list) {
  return Array.isArray(list) ? list.join('、') : ''
}

function recipients(ids) {
  if (!Array.isArray(ids)) return ''
  const labels = new Map(employeeOptions.value.map((o) => [o.value, o.label]))
  // 历史自由文本/不在当前员工列表的 ID 原样回显，避免旧数据丢失（T05 兼容口径）。
  return ids.map((id) => labels.get(String(id)) || String(id)).join('、')
}

async function loadEmployees() {
  try {
    const res = await listSystemUsers({ page: 1, size: 200 })
    const list = res?.list || res?.data?.list || []
    employees.value = Array.isArray(list) ? list : []
  } catch (e) {
    ElMessage.error(e?.message || t('leadNotifyConfig.employeeLoadFail'))
  }
}

function emptyForm() {
  Object.assign(form, {
    scope: 'account', channel_account_id: 0, channel: '',
    notify_user_ids: [], notify_types: ['in_app'], target: '', priority: 0, enabled: true
  })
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
  const types = form.notify_types || []
  const external = types.filter((t) => t !== 'in_app')
  if (external.length > 0 && !form.target.trim()) {
    ElMessage.warning('选择了外部通道就必须填投递目标（账号ID:目标）')
    return
  }
  if (types.includes('in_app') && form.notify_user_ids.length === 0) {
    const ok = await ElMessageBox.confirm('未选收件人时站内通知会回落到账号负责人；确认继续？', '提示', { type: 'warning' }).catch(() => false)
    if (!ok) return
  }
  saving.value = true
  try {
    await leadsApi.createNotifyRoute({
      scope: form.scope, channel_account_id: form.channel_account_id,
      channel: form.channel, account_id: form.channel ? '' : String(form.channel_account_id || ''),
      notify_user_ids: form.notify_user_ids, notify_types: form.notify_types,
      notify_channel: primaryNotifyChannel.value,
      target: form.target, priority: form.priority, enabled: form.enabled
    })
    ElMessage.success('保存成功')
    dialogVisible.value = false
    fetchList()
  } catch (e) {
    ElMessage.error(e?.message || '保存失败')
  } finally {
    saving.value = false
  }
}

async function remove(row) {
  try {
    await ElMessageBox.confirm(`确认删除路由 ${row.route_id}？`, '提示', { type: 'warning' })
    await leadsApi.deleteNotifyRoute(row.route_id)
    ElMessage.success('已删除')
    fetchList()
  } catch (e) {
    if (e !== 'cancel') ElMessage.error(e?.message || '删除失败')
  }
}

onMounted(async () => {
  catalog.ensure()
  await loadEmployees()
  await fetchList()
})
</script>

<style scoped>
.leads-page { padding: 16px; }
.page-head { display: flex; align-items: center; justify-content: space-between; margin-bottom: 12px; }
.page-title { margin: 0; font-size: 18px; }
.page-sub { display: block; color: #909399; font-size: 12px; line-height: 1.6; }
.field-tip { color: #909399; font-size: 12px; line-height: 1.4; margin-top: 4px; }
.mb12 { margin-bottom: 12px; }
</style>
