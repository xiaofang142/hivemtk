<template>
  <div class="my-modules">
    <el-row
      :gutter="12"
      class="stats-row"
    >
      <el-col :span="8">
        <el-card shadow="never">
          <div class="stat">
            <div class="label">
              已开通
            </div><div class="value">
              {{ ownedCount }}
            </div>
          </div>
        </el-card>
      </el-col>
      <el-col :span="8">
        <el-card shadow="never">
          <div class="stat">
            <div class="label">
              基础能力
            </div><div class="value">
              {{ baseCount }}
            </div>
          </div>
        </el-card>
      </el-col>
      <el-col :span="8">
        <el-card shadow="never">
          <div class="stat">
            <div class="label">
              平台连接
            </div>
            <div class="value small">
              <el-tag
                size="small"
                :type="platformEnabled === true ? 'success' : 'info'"
              >
                {{ platformEnabled === null ? '检测中' : (platformEnabled ? '已连接' : '未连接') }}
              </el-tag>
            </div>
            <el-button
              size="small"
              text
              type="primary"
              :loading="syncing"
              class="mt-4"
              @click="onSync"
            >
              立即同步
            </el-button>
          </div>
        </el-card>
      </el-col>
    </el-row>

    <el-card
      shadow="never"
      class="mt-12"
    >
      <template #header>
        <div class="card-header">
          <span>平台模型余额（按 token 预付费，输入/输出分别扣减）</span>
          <el-button
            v-if="platformEnabled === true"
            size="small"
            type="primary"
            :disabled="!llmCloudOwned"
            @click="planVisible = true"
          >
            购买套餐
          </el-button>
        </div>
      </template>

      <el-alert
        v-if="platformEnabled === false && !wallet.exists"
        type="info"
        :closable="false"
        title="平台未连接"
        description="平台模型余额需连接平台后查看与充值。当前可正常使用自带 API Key 的模型（不计费）。"
      />

      <el-row
        v-else-if="wallet.exists"
        :gutter="16"
      >
        <el-col :span="8">
          <div class="bal-label">
            剩余输入 token
          </div>
          <div
            class="bal-value"
            :class="{ low: wallet.low }"
          >
            {{ fmtTokens(wallet.input_tokens_remaining) }}
          </div>
        </el-col>
        <el-col :span="8">
          <div class="bal-label">
            剩余输出 token
          </div>
          <div
            class="bal-value"
            :class="{ low: wallet.low }"
          >
            {{ fmtTokens(wallet.output_tokens_remaining) }}
          </div>
        </el-col>
        <el-col :span="8">
          <div class="bal-label">
            累计消耗（输入 / 输出）
          </div>
          <div class="bal-value small">
            {{ fmtTokens(wallet.total_consumed_input) }} / {{ fmtTokens(wallet.total_consumed_output) }}
          </div>
        </el-col>
      </el-row>
      <el-empty
        v-else-if="llmCloudOwned && wallet.exists === false"
        description="尚未购买平台模型套餐"
        :image-size="60"
      />
      <div
        v-else-if="!loading && !llmCloudOwned"
        class="llm-locked"
      >
        <span class="muted">平台模型余额与套餐由 llm-cloud 模块提供。</span>
        <el-button
          link
          type="primary"
          @click="$router.push('/module-market/detail/llm-cloud')"
        >
          订阅 llm-cloud 后可查看余额与套餐 →
        </el-button>
      </div>
      <el-alert
        v-else-if="!loading"
        :title="$t('加载失败')"
        type="error"
        :closable="false"
      />
      <div
        v-if="platformEnabled === false && wallet.exists && wallet.updated_at"
        class="wallet-synced-at"
      >
        离线展示：以上余额同步于 {{ fmtTime(wallet.updated_at) }}（平台恢复连接后自动刷新）
      </div>
    </el-card>

    <el-card
      shadow="never"
      class="mt-12"
    >
      <template #header>
        <div class="card-header">
          <span>我的功能模块</span>
          <el-radio-group
            v-model="tab"
            size="small"
          >
            <el-radio-button value="owned">
              已开通 ({{ owned.length }})
            </el-radio-button>
            <el-radio-button value="all">
              全部 ({{ list.length }})
            </el-radio-button>
          </el-radio-group>
        </div>
      </template>

      <el-form inline>
        <el-form-item label="关键词">
          <el-input
            v-model="keyword"
            placeholder="模块名称 / key"
            clearable
            style="width: 220px"
          />
        </el-form-item>
        <el-form-item>
          <el-button @click="$router.push('/module-market')">
            去市场
          </el-button>
          <el-button @click="$router.push('/module-market/orders')">
            我的订单
          </el-button>
        </el-form-item>
      </el-form>

      <el-table
        v-loading="loading"
        :data="filtered"
        stripe
      >
        <el-table-column
          label="模块"
          min-width="220"
        >
          <template #default="{ row }">
            <div class="name">
              {{ row.name }}
              <el-tag
                size="small"
                :type="row.category === 'base' ? 'success' : 'warning'"
                effect="plain"
              >
                {{ CATEGORY_LABEL[row.category] }}
              </el-tag>
              <el-tag
                v-if="row.owned"
                size="small"
                :type="STATUS_TAG[row.status]"
              >
                {{ STATUS_LABEL[row.status] || row.status }}
              </el-tag>
            </div>
            <div class="key">
              {{ row.module_key }}
            </div>
          </template>
        </el-table-column>
        <el-table-column
          label="价值"
          min-width="240"
        >
          <template #default="{ row }">
            <span class="muted">{{ row.summary }}</span>
          </template>
        </el-table-column>
        <el-table-column
          label="价格"
          width="120"
        >
          <template #default="{ row }">
            {{ priceLabel(row) }}
          </template>
        </el-table-column>
        <el-table-column
          label="开通来源"
          width="140"
        >
          <template #default="{ row }">
            <el-tag
              v-if="row.owned"
              size="small"
              effect="plain"
            >
              {{ SOURCE_LABEL[row.source] || row.source }}
            </el-tag>
            <span
              v-else
              class="muted"
            >—</span>
          </template>
        </el-table-column>
        <el-table-column
          label="页面数"
          width="90"
          align="right"
        >
          <template #default="{ row }">
            {{ row.menu_count }}
          </template>
        </el-table-column>
        <el-table-column
          label="到期"
          width="120"
        >
          <template #default="{ row }">
            {{ row.expires_at ? row.expires_at.slice(0, 10) : '—' }}
          </template>
        </el-table-column>
        <el-table-column
          label="操作"
          width="110"
          fixed="right"
        >
          <template #default="{ row }">
            <el-button
              link
              type="primary"
              @click="$router.push(`/module-market/detail/${row.module_key}`)"
            >
              详情
            </el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-dialog
      v-model="planVisible"
      title="平台模型套餐"
      width="680px"
    >
      <el-alert
        type="info"
        :closable="false"
        class="mb-12"
        title="输入与输出分别计价"
        description="绝大多数厂商的输出单价是输入的数倍。点击「购买」直接进入在线收银台，支付成功后余额自动入账。"
      />
      <el-table
        v-loading="planLoading"
        :data="plans"
        size="small"
      >
        <el-table-column
          prop="name"
          label="套餐"
          min-width="140"
        />
        <el-table-column
          label="额度（输入 / 输出）"
          min-width="180"
        >
          <template #default="{ row }">
            {{ fmtTokens(row.input_tokens) }} / {{ fmtTokens(row.output_tokens) }}
          </template>
        </el-table-column>
        <el-table-column
          label="单价（分/1k）"
          width="150"
        >
          <template #default="{ row }">
            <div>输入 {{ row.input_price_per_1k_cents }}</div>
            <div>输出 {{ row.output_price_per_1k_cents }}</div>
          </template>
        </el-table-column>
        <el-table-column
          label="售价"
          width="100"
          align="right"
        >
          <template #default="{ row }">
            ¥{{ fmtPrice(row.price_cents) }}
          </template>
        </el-table-column>
        <el-table-column
          label=""
          width="90"
        >
          <template #default="{ row }">
            <el-button
              link
              type="primary"
              :loading="ordering"
              :disabled="ordering"
              @click="buy(row)"
            >
              {{ ordering ? '下单中' : '购买' }}
            </el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-dialog>

    <CashierDialog
      v-model="cashierVisible"
      :order-no="cashierOrderNo"
      :payment="cashierPayment"
      :guide="cashierGuide"
      :amount-cents="cashierAmountCents"
      @paid="onLLMPaid"
    />

    <el-card
      shadow="never"
      class="mt-12"
    >
      <template #header>
        <span>同步日志</span>
      </template>
      <el-table
        :data="logs"
        size="small"
        empty-text="暂无"
      >
        <el-table-column
          label="时间"
          width="170"
        >
          <template #default="{ row }">
            {{ (row.created_at || '').replace('T', ' ').slice(0, 19) }}
          </template>
        </el-table-column>
        <el-table-column
          label="动作"
          prop="action"
          width="150"
        />
        <el-table-column
          label="状态"
          width="110"
        >
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="row.status === 'success' ? 'success' : row.status === 'degraded' ? 'warning' : 'danger'"
            >
              {{ row.status === 'success' ? '成功' : row.status === 'degraded' ? '降级' : '失败' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          label="已开通"
          prop="active_count"
          width="90"
        />
        <el-table-column
          label="来源"
          prop="source"
          width="160"
        />
        <el-table-column
          label="耗时"
          width="90"
        >
          <template #default="{ row }">
            {{ row.duration_ms }} ms
          </template>
        </el-table-column>
        <el-table-column
          label="错误"
          prop="error_msg"
          min-width="200"
          show-overflow-tooltip
        />
      </el-table>
    </el-card>
  </div>
</template>

<script setup>
import { ref, reactive, computed, onMounted, onUnmounted } from 'vue'
import { ElMessage } from 'element-plus'
import {
  myModules, syncModules, moduleSyncLogs, listMarketModules,
  llmWallet, llmPlans, createLLMOrder,
  priceLabel, fmtPrice, fmtTokens,
  MODULE_CATEGORY_LABEL, MODULE_SOURCE_LABEL, MODULE_STATUS_LABEL
} from '@/api/moduleMarket'
import { fmtTime } from '@/utils/time'
import { useUserStore } from '@/stores/user'
import CashierDialog from '@/components/CashierDialog.vue'


const CATEGORY_LABEL = MODULE_CATEGORY_LABEL
const SOURCE_LABEL = MODULE_SOURCE_LABEL
const STATUS_LABEL = MODULE_STATUS_LABEL
const STATUS_TAG = { active: 'success', expired: 'warning', disabled: 'info' }

const list = ref([])
const logs = ref([])
const wallet = ref({})
const plans = ref([])
const planVisible = ref(false)
const planLoading = ref(false)
const ordering = ref(false)
const loading = ref(false)
const initialized = ref(false)
const syncing = ref(false)
const platformEnabled = ref(null)

const cashierVisible = ref(false)
const cashierOrderNo = ref('')
const cashierPayment = ref(null)
const cashierGuide = ref('')
const cashierAmountCents = ref(0)

const userStore = useUserStore()
const tab = ref('owned')
const keyword = ref('')
const _filter = reactive({})

const owned = computed(() => list.value.filter(m => m.owned))
const ownedCount = computed(() => owned.value.length)
const baseCount = computed(() => list.value.filter(m => m.category === 'base').length)
const llmCloudOwned = computed(() =>
  list.value.some(m => m.module_key === 'llm-cloud' && m.owned))

const filtered = computed(() => {
  let out = tab.value === 'owned' ? owned.value : list.value
  if (keyword.value) {
    const k = keyword.value.trim().toLowerCase()
    out = out.filter(m =>
      (m.name || '').toLowerCase().includes(k) ||
      (m.module_key || '').toLowerCase().includes(k))
  }
  return out
})

async function fetch () {
  loading.value = true
  try {
    const market = await listMarketModules({ page: 1, page_size: 200 }, { _silent: true }).catch(() => null)
    if (market) platformEnabled.value = !!market.platform_enabled
    const menuCounts = new Map((market?.list || []).map(module => [module.module_key, module.menu_count]))
    const catalog = await myModules()
    list.value = (catalog?.list || []).map(module => ({
      ...module,
      menu_count: menuCounts.get(module.module_key) ?? module.menu_keys?.length ?? 0
    }))
    try {
      const l = await moduleSyncLogs({ limit: 20 }, { _silent: true })
      logs.value = l?.list || []
    } catch {
      logs.value = []
    }
    await loadLLM()
  } finally {
    loading.value = false
    initialized.value = true
  }
}

async function loadLLM () {
  try {
    wallet.value = (await llmWallet({ _silent: true })) || {}
  } catch { wallet.value = {} }
  if (platformEnabled.value !== true) return
  try {
    plans.value = (await llmPlans({ _silent: true }))?.list || []
  } catch { plans.value = [] }
}

function _openPlans () {
  planVisible.value = true
  loadLLM()
}

function genClientOrderNo () {
  return `LLM-${Date.now()}-${Math.random().toString(36).slice(2, 10)}`
}

async function buy (plan) {
  if (ordering.value) return
  ordering.value = true
  try {
    const res = await createLLMOrder({
      plan_code: plan?.plan_code,
      client_order_no: genClientOrderNo(),
      contact_email: userStore.userInfo?.email || ''
    })
    if (res?.payment?.pay_url) {
      cashierOrderNo.value = res.order_no
      cashierPayment.value = res.payment
      cashierGuide.value = res?.payment_guide || ''
      cashierAmountCents.value = Number(res?.total_amount_cents || 0)
      cashierVisible.value = true
    } else if (res?.status === 'fulfilled') {
      ElMessage.success('套餐已生效，余额已入账')
      loadLLM()
    } else {
      ElMessage.warning(res?.payment_guide || '在线支付暂不可用，请联系平台运营')
    }
  } catch (e) {
    ElMessage.error(e?.message || '下单失败')
  } finally {
    ordering.value = false
  }
}

function onLLMPaid () {
  ElMessage.success('支付成功！余额入账中，稍后自动刷新。')
  setTimeout(loadLLM, 1500)
}

async function onSync () {
  syncing.value = true
  try {
    const res = await syncModules()
    if (res?.degraded) {
      ElMessage.warning(res.message || '平台不可达，已沿用上次同步结果')
    } else {
      ElMessage.success(res.message || `已同步模块目录，可用 ${res?.active_count ?? 0} 个条目`)
    }
    fetch()
  } catch (e) {
    ElMessage.error(e?.message || '同步失败')
  } finally {
    syncing.value = false
  }
}

onMounted(fetch)

function handleVisibility () {
  if (document.visibilityState === 'visible' && userStore.isLoggedIn) {
    loadLLM()
  }
}
onMounted(() => document.addEventListener('visibilitychange', handleVisibility))
onUnmounted(() => document.removeEventListener('visibilitychange', handleVisibility))
</script>

<style scoped>
.card-header { display: flex; align-items: center; justify-content: space-between; }
.mt-12 { margin-top: 12px; }
.mt-4 { margin-top: 4px; }
.stats-row { margin-bottom: 4px; }
.stat .label { color: var(--el-text-color-secondary); font-size: 12px; }
.stat .value { font-size: 24px; font-weight: 600; margin-top: 4px; }
.stat .value.small { font-size: 14px; }
.name { font-weight: 500; display: flex; align-items: center; gap: 6px; }
.key { color: var(--el-text-color-secondary); font-size: 12px; font-family: monospace; }
.muted { color: var(--el-text-color-secondary); font-size: 13px; }
.llm-locked {
  display: flex; align-items: center; justify-content: space-between;
  gap: 12px; flex-wrap: wrap;
  padding: 8px 12px; border-radius: 6px;
  background: var(--el-fill-color-light); font-size: 13px;
}
.wallet-synced-at {
  margin-top: 8px;
  color: var(--el-text-color-secondary);
  font-size: 12px;
}
</style>
