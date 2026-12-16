<template>
  <div class="automation-hub">
    <el-card class="mb16">
      <template #header>
        <b>办公时间与离开自动回复</b><el-tag
          v-if="officeHoursReady"
          size="small"
          style="margin-left:8px"
        >
          {{ oh.enabled ? '已启用' : '未启用' }}
        </el-tag>
      </template>
      <el-alert
        v-if="officeHoursFailed"
        title="办公时间加载失败"
        type="error"
        :closable="false"
      >
        <el-button @click="loadOfficeHours">
          重试
        </el-button>
      </el-alert>
      <el-form
        :disabled="!officeHoursReady || savingOfficeHours"
        label-width="120px"
        size="small"
      >
        <el-form-item label="启用办公时间">
          <el-switch v-model="oh.enabled" />
        </el-form-item>
        <el-form-item label="工作时段">
          <div
            v-for="(r, i) in oh.daily_ranges"
            :key="i"
            style="margin-bottom:6px"
          >
            <el-time-select
              v-model="r[0]"
              start="00:00"
              step="00:30"
              end="23:30"
              style="width:110px"
            />
            <span style="margin:0 6px">至</span>
            <el-time-select
              v-model="r[1]"
              start="00:00"
              step="00:30"
              end="23:30"
              style="width:110px"
            />
            <el-button
              text
              type="danger"
              size="small"
              @click="oh.daily_ranges.splice(i, 1)"
            >
              删除
            </el-button>
          </div>
          <el-button
            size="small"
            @click="oh.daily_ranges.push(['09:00','18:00'])"
          >
            添加时段
          </el-button>
        </el-form-item>
        <el-form-item label="离开回复">
          <el-input
            v-model="oh.away_message"
            type="textarea"
            :rows="2"
          />
        </el-form-item>
        <el-form-item>
          <el-button
            type="primary"
            :loading="savingOfficeHours"
            @click="saveOfficeHours"
          >
            保存策略
          </el-button>
        </el-form-item>
      </el-form>
    </el-card>

    
    <el-card class="mb16">
      <template #header>
        <b>会话宏（一键多动作）</b>
      </template>
      <div style="margin-bottom:10px;display:flex;gap:8px">
        <el-input
          v-model="newMacro.name"
          placeholder="宏名称"
          style="width:200px"
          size="small"
        />
        <el-select
          v-model="newMacro.type"
          size="small"
          style="width:160px"
          placeholder="动作"
        >
          <el-option
            label="加内部备注"
            value="add_note"
          />
          <el-option
            label="加标签"
            value="add_tag"
          />
          <el-option
            label="设优先级"
            value="set_priority"
          />
          <el-option
            label="发消息"
            value="send_message"
          />
          <el-option
            label="关闭会话"
            value="close"
          />
        </el-select>
        <el-input
          v-model="newMacro.value"
          placeholder="动作内容"
          size="small"
          style="width:260px"
        />
        <el-button
          type="primary"
          size="small"
          @click="addMacro"
        >
          创建宏
        </el-button>
      </div>
      <el-table
        :data="macros"
        size="small"
      >
        <el-table-column
          prop="name"
          label="名称"
          min-width="140"
        />
        <el-table-column
          label="动作序列"
          min-width="300"
        >
          <template #default="{ row }">
            <el-tag
              v-for="(a, i) in parseActions(row.actions)"
              :key="i"
              size="small"
              style="margin-right:4px"
            >
              {{ a.type }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          label="操作"
          width="80"
        >
          <template #default="{ row }">
            <el-button
              link
              type="danger"
              size="small"
              @click="delMacro(row)"
            >
              删除
            </el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    
    <el-card class="mb16">
      <template #header>
        <b>出站 Webhook 订阅</b><span class="hint">事件推送：message.created / session.created / session.closed / all</span>
      </template>
      <div style="margin-bottom:10px;display:flex;gap:8px">
        <el-input
          v-model="newHook.url"
          placeholder="https://your-app.com/webhook"
          size="small"
          style="width:320px"
        />
        <el-input
          v-model="newHook.events"
          placeholder="all"
          size="small"
          style="width:160px"
        />
        <el-button
          type="primary"
          size="small"
          @click="addHook"
        >
          创建订阅
        </el-button>
      </div>
      <el-table
        :data="hooks"
        size="small"
      >
        <el-table-column
          prop="url"
          label="URL"
          min-width="240"
          show-overflow-tooltip
        />
        <el-table-column
          prop="events"
          label="事件"
          width="160"
        />
        <el-table-column
          label="状态"
          width="80"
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
          width="80"
        >
          <template #default="{ row }">
            <el-button
              link
              type="danger"
              size="small"
              @click="delHook(row)"
            >
              删除
            </el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    
    <el-card class="mb16">
      <template #header>
        <b>定时邮件报表</b><el-button
          size="small"
          style="float:right"
          @click="sendNow"
        >
          立即发送一次
        </el-button>
      </template>
      <div style="margin-bottom:10px;display:flex;gap:8px">
        <el-input
          v-model="newSub.email"
          placeholder="接收邮箱"
          size="small"
          style="width:260px"
        />
        <el-select
          v-model="newSub.schedule"
          size="small"
          style="width:120px"
        >
          <el-option
            label="每日"
            value="daily"
          />
          <el-option
            label="每周"
            value="weekly"
          />
        </el-select>
        <el-button
          type="primary"
          size="small"
          @click="addSub"
        >
          订阅
        </el-button>
      </div>
      <el-table
        :data="subs"
        size="small"
      >
        <el-table-column
          prop="email"
          label="邮箱"
          min-width="200"
        />
        <el-table-column
          prop="schedule"
          label="频率"
          width="100"
        />
        <el-table-column
          label="最近发送"
          width="170"
        >
          <template #default="{ row }">
            {{ row.last_sent ? String(row.last_sent).replace('T',' ').slice(0,16) : '—' }}
          </template>
        </el-table-column>
        <el-table-column
          label="操作"
          width="80"
        >
          <template #default="{ row }">
            <el-button
              link
              type="danger"
              size="small"
              @click="delSub(row)"
            >
              退订
            </el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    
    <el-card>
      <template #header>
        <b>AI 代理绩效</b>
        <el-radio-group
          v-model="perfDays"
          size="small"
          style="float:right"
          @change="loadPerf"
        >
          <el-radio-button :value="7">
            7天
          </el-radio-button>
          <el-radio-button :value="30">
            30天
          </el-radio-button>
        </el-radio-group>
      </template>
      <el-row
        v-if="perf"
        :gutter="12"
      >
        <el-col :span="5">
          <div class="stat">
            <div class="v">
              {{ perf.total_sessions }}
            </div><div class="l">
              总会话
            </div>
          </div>
        </el-col>
        <el-col :span="5">
          <div class="stat">
            <div
              class="v"
              style="color:#10b981"
            >
              {{ automationRateText }}
            </div><div class="l">
              AI 自动化率
            </div>
          </div>
        </el-col>
        <el-col :span="5">
          <div class="stat">
            <div class="v">
              {{ perf.llm_calls }}
            </div><div class="l">
              LLM 调用
            </div>
          </div>
        </el-col>
        <el-col :span="5">
          <div class="stat">
            <div class="v">
              ${{ perf.llm_cost?.toFixed(4) }}
            </div><div class="l">
              LLM 成本
            </div>
          </div>
        </el-col>
        <el-col :span="4">
          <div class="stat">
            <div class="v">
              {{ perf.human_handled }}
            </div><div class="l">
              人工接管
            </div>
          </div>
        </el-col>
      </el-row>
    </el-card>
  </div>
</template>

<script setup>
import { computed, ref, onMounted } from 'vue';
import { ElMessage, ElMessageBox } from 'element-plus'
import { http } from '@/utils/request'
import { isUserReportedError } from '@/utils/errorReporting'

const oh = ref({ enabled: false, daily_ranges: [['09:00', '18:00']], away_message: '' })
const officeHoursReady = ref(false)
const officeHoursFailed = ref(false)
const savingOfficeHours = ref(false)
const macros = ref([])
const hooks = ref([])
const subs = ref([])
const perf = ref(null)
const perfDays = ref(7)
const newMacro = ref({ name: '', type: 'add_note', value: '' })
const newHook = ref({ url: '', events: 'all' })
const newSub = ref({ email: '', schedule: 'daily' })

const automationRateText = computed(() => {
  const automationRate = perf.value?.automation_rate
  return Number.isFinite(automationRate) && automationRate >= 0 && automationRate <= 100
    ? `${automationRate.toFixed(1)}%`
    : '—'
})

const parseActions = (raw) => { try { return JSON.parse(raw || '[]') } catch { return [] } }

const isOfficeTime = time => typeof time === 'string' && /^(?:[01]\d|2[0-3]):[0-5]\d$/.test(time)
const hasOfficeHours = hours => typeof hours?.enabled === 'boolean' &&
  typeof hours.away_message === 'string' && hours.away_message.trim().length > 0 &&
  Array.isArray(hours.daily_ranges) && hours.daily_ranges.length > 0 &&
  hours.daily_ranges.every(range => Array.isArray(range) && range.length === 2 && range.every(isOfficeTime))

const loadOfficeHours = async () => {
  officeHoursReady.value = false
  officeHoursFailed.value = false
  try {
    const hours = await http.get('/api/office-hours')
    if (!hasOfficeHours(hours)) {
      officeHoursFailed.value = true
      return
    }
    oh.value = {
      enabled: hours.enabled,
      daily_ranges: hours.daily_ranges.map(range => [...range]),
      away_message: hours.away_message
    }
    officeHoursReady.value = true
  } catch {
    officeHoursFailed.value = true
  }
}

const loadAll = async () => {
  const [macroRes, hookRes, subRes] = await Promise.all([
    http.get('/api/macros').catch(() => null),
    http.get('/api/webhook-subscriptions').catch(() => null),
    http.get('/api/report-subscriptions').catch(() => null)
  ])
  macros.value = macroRes?.list || macroRes?.data?.list || []
  hooks.value = hookRes?.list || hookRes?.data?.list || []
  subs.value = subRes?.list || subRes?.data?.list || []
  loadPerf()
}

const loadPerf = async () => {
  const res = await http.get(`/api/analytics/ai-performance?days=${perfDays.value}`).catch(() => null)
  perf.value = res || null
}

const saveOfficeHours = async () => {
  if (!officeHoursReady.value || savingOfficeHours.value) {
    ElMessage.warning(officeHoursFailed.value ? '办公时间策略尚未加载成功，请先重试加载' : '办公时间策略加载中，请稍候')
    return
  }
  if (!hasOfficeHours(oh.value)) {
    ElMessage.warning('请填写离开回复，并至少保留一个完整的工作时段')
    return
  }
  if (oh.value.daily_ranges.some(([start, end]) => start > end)) {
    ElMessage.warning('工作时段的结束时间不能早于开始时间')
    return
  }
  savingOfficeHours.value = true
  try {
    await http.put('/api/office-hours', oh.value)
    ElMessage.success('办公时间策略已保存')
  } catch (e) {
    if (!isUserReportedError(e)) ElMessage.error(e?.message || '保存失败')
  } finally {
    savingOfficeHours.value = false
  }
}

const addMacro = async () => {
  if (!newMacro.value.name.trim()) { ElMessage.warning('请输入宏名称'); return }
  try {
    await http.post('/api/macros', { name: newMacro.value.name, actions: [{ type: newMacro.value.type, value: newMacro.value.value }] })
    ElMessage.success('宏已创建')
    newMacro.value = { name: '', type: 'add_note', value: '' }
    loadAll()
  } catch (e) { if (!isUserReportedError(e)) ElMessage.error(e?.message || '创建失败') }
}

const delMacro = async (row) => {
  try {
    await ElMessageBox.confirm(`删除宏「${row.name}」？`, '确认', { type: 'warning' })
    await http.delete(`/api/macros/${row.id}`)
    loadAll()
  } catch (e) { if (e !== 'cancel' && e !== 'close' && !isUserReportedError(e)) ElMessage.error('删除失败') }
}

const addHook = async () => {
  const url = (newHook.value.url || '').trim()
  if (!url) { ElMessage.warning('请输入 Webhook URL'); return }
  if (!/^https?:\/\//i.test(url)) { ElMessage.warning('URL 需以 http:// 或 https:// 开头'); return }
  try {
    const res = await http.post('/api/webhook-subscriptions', { ...newHook.value, url })
    const secret = res?.secret || ''
    if (secret) {
      ElMessageBox.alert(`订阅创建成功。签名密钥（仅显示一次，用于校验推送）：\n${secret}`, '请保存 Secret')
    } else {
      ElMessage.success('订阅已创建')
    }
    newHook.value = { url: '', events: 'all' }
    loadAll()
  } catch (e) { if (!isUserReportedError(e)) ElMessage.error(e?.message || '创建失败') }
}

const delHook = async (row) => {
  try {
    await ElMessageBox.confirm(`删除订阅 ${row.url}？`, '确认', { type: 'warning' })
    await http.delete(`/api/webhook-subscriptions/${row.id}`)
    loadAll()
  } catch (e) { if (e !== 'cancel' && e !== 'close' && !isUserReportedError(e)) ElMessage.error('删除失败') }
}

const addSub = async () => {
  const email = (newSub.value.email || '').trim()
  if (!email) { ElMessage.warning('请输入接收邮箱'); return }
  if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email)) { ElMessage.warning('邮箱格式不正确'); return }
  try {
    const { schedule } = newSub.value
    await http.post('/api/report-subscriptions', { email, schedule })
    ElMessage.success(`订阅成功（${schedule === 'weekly' ? '每周' : '每日'}发送一次昨日汇总）`)
    newSub.value = { email: '', schedule: 'daily' }
    loadAll()
  } catch (e) { if (!isUserReportedError(e)) ElMessage.error(e?.message || '订阅失败') }
}

const delSub = async (row) => {
  try {
    await http.delete(`/api/report-subscriptions/${row.id}`)
    loadAll()
  } catch (e) { if (!isUserReportedError(e)) ElMessage.error('退订失败') }
}

const sendNow = async () => {
  try {
    const res = await http.post('/api/report-subscriptions/send-now')
    ElMessage.success(`已发送 ${res?.sent ?? 0} 份（未配置 SMTP 时会失败并记录日志）`)
  } catch (e) { if (!isUserReportedError(e)) ElMessage.error(e?.message || '发送失败') }
}

onMounted(() => {
  loadOfficeHours()
  loadAll()
})
</script>

<style scoped>
.automation-hub { padding: 16px; }
.mb16 { margin-bottom: 16px; }
.hint { font-size: 12px; color: #94a3b8; margin-left: 10px; }
.stat { text-align: center; padding: 10px 0; background: #f8fafc; border-radius: 8px; }
.stat .v { font-size: 24px; font-weight: 700; }
.stat .l { font-size: 12px; color: #64748b; margin-top: 4px; }
</style>
