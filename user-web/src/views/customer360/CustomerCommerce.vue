<template>
  <el-card
    v-loading="loading"
    :class="`commerce-${kind}`"
  >
    <div class="commerce-heading">
      <span>{{ t(review ? 'reviewTitle' : `${kind}Help`) }}</span>
      <el-button
        v-if="!isOrder && (canReview || review)"
        type="primary"
        link
        @click="switchReview"
      >
        {{ t(review ? 'back' : 'review') }}
      </el-button>
    </div>
    <div
      v-if="failed"
      role="alert"
      class="commerce-heading"
    >
      {{ t(`${kind}Error`) }}
      <el-button
        class="commerce-retry"
        @click="load(page)"
      >
        {{ t('retry') }}
      </el-button>
    </div>
    <template v-else-if="!loading">
      <el-alert
        v-if="pendingCount || reason"
        type="warning"
        :closable="false"
        show-icon
        :title="[t('pending'), pendingCount || '', reason && t(reason), t('excluded')].filter(Boolean).join(' · ')"
      />
      <el-empty
        v-if="!total && !pendingCount && !reason"
        :description="t(`${kind}Empty`)"
        :image-size="80"
      />
      <template v-if="rows.length">
        <p>{{ t('confirmed') }} · {{ range(rows, total) }}</p>
        <el-table :data="rows">
          <template v-if="isOrder">
            <el-table-column
              prop="order_id"
              :label="t('order')"
              min-width="165"
            />
            <el-table-column
              :label="t('group_code')"
              min-width="110"
            >
              <template #default="{ row }">
                {{ catalog.channelLabel(row.group_code) || row.group_code }}
              </template>
            </el-table-column>
          </template>
          <template v-else>
            <el-table-column
              :label="t('opportunity')"
              min-width="175"
            >
              <template #default="{ row }">
                {{ row.code && row.code !== row.id ? `${row.code} · ` : '' }}{{ row.id }}
              </template>
            </el-table-column>
            <el-table-column
              :label="t('customer')"
              min-width="145"
            >
              <template #default="{ row }">
                <el-link
                  type="primary"
                  :href="`#/crm/profile360/${encodeURIComponent(row.customer_id)}`"
                >
                  {{ row.customer_id }}
                </el-link>
              </template>
            </el-table-column>
            <el-table-column
              :label="t('clue')"
              min-width="140"
            >
              <template #default="{ row }">
                <el-link
                  v-if="row.clue_id"
                  type="primary"
                  :href="`#/clue/list?clue_id=${encodeURIComponent(row.clue_id)}`"
                >
                  {{ row.clue_id }}
                </el-link>
                <span v-else>—</span>
              </template>
            </el-table-column>
            <el-table-column
              prop="stage"
              :label="t('stage')"
              min-width="125"
            />
          </template>
          <el-table-column
            prop="source_account_id"
            :label="t('account')"
            min-width="125"
          />
          <el-table-column
            :label="t('basis')"
            min-width="155"
          >
            <template #default="{ row }">
              {{ t(row.match_basis) }}
            </template>
          </el-table-column>
          <el-table-column
            prop="status"
            :label="t('status')"
            min-width="100"
          />
          <el-table-column
            :label="t('amount')"
            min-width="120"
          >
            <template #default="{ row }">
              {{ isOrder ? '¥' : row.currency }} {{ Number(row.amount ?? (row.total_amount || 0) / 100).toFixed(2) }}
            </template>
          </el-table-column>
          <template v-if="isOrder">
            <el-table-column
              :label="t('time')"
              min-width="160"
            >
              <template #default="{ row }">
                {{ fmtTime(row.created_at) }}
              </template>
            </el-table-column>
            <el-table-column
              :label="t('paid')"
              min-width="160"
            >
              <template #default="{ row }">
                {{ fmtTime(row.pay_time) || '—' }}
              </template>
            </el-table-column>
            <el-table-column
              prop="product_name"
              :label="t('product')"
              min-width="160"
              show-overflow-tooltip
            />
          </template>
        </el-table>
      </template>
      <template v-if="pending.length">
        <p>{{ t('pending') }} · {{ range(pending, pendingCount) }}</p>
        <el-table :data="pending">
          <el-table-column
            prop="id"
            :label="t('opportunity')"
            min-width="150"
          />
          <el-table-column
            :label="t('reason')"
            min-width="180"
          >
            <template #default="{ row }">
              {{ t(row.reason) }}
            </template>
          </el-table-column>
        </el-table>
      </template>
      <el-pagination
        v-if="pageTotal > pageSize"
        :current-page="page"
        :page-size="pageSize"
        :total="pageTotal"
        layout="prev, pager, next"
        @current-change="load"
      />
    </template>
  </el-card>
</template>

<script setup>
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { getExternalOrdersByCustomer } from '@/api/integration.js'
import { getCustomerOpportunities } from '@/api/customer360.js'
import { useChannelCatalogStore } from '@/stores/channelCatalog'
import { fmtTime } from '@/utils/time'
import { commerceText as t } from './commerceText'

const props = defineProps({
  customerId: { type: String, required: true },
  kind: { type: String, required: true }
})
const catalog = useChannelCatalogStore()
const isOrder = computed(() => props.kind === 'orders')
const pageSize = 50
const page = ref(1)
const total = ref(0)
const rows = ref([])
const pendingCount = ref(0)
const pending = ref([])
const reason = ref('')
const canReview = ref(false)
const review = ref(false)
const loading = ref(false)
const failed = ref(false)
const pageTotal = computed(() => isOrder.value ? total.value : Math.max(total.value, pendingCount.value))
let version = 0

const range = (items, count) => {
  const offset = (page.value - 1) * pageSize
  return `${offset + 1}–${offset + items.length} / ${count}`
}

async function load(nextPage) {
  const request = ++version
  loading.value = true
  failed.value = false
  page.value = nextPage
  rows.value = []
  pending.value = []
  try {
    const result = isOrder.value
      ? await getExternalOrdersByCustomer(props.customerId, nextPage, pageSize)
      : await getCustomerOpportunities(review.value ? undefined : props.customerId, nextPage, pageSize, review.value)
    if (version !== request) return
    if (!Array.isArray(result?.list)) throw new Error('Invalid commerce response')
    rows.value = result.list
    total.value = result.total ?? rows.value.length
    pending.value = result.pending || []
    pendingCount.value = result.pending_count ?? pending.value.length
    reason.value = result.reason || ''
    canReview.value = Boolean(result.can_review)
  } catch {
    if (version === request) failed.value = true
  } finally {
    if (version === request) loading.value = false
  }
}

function switchReview() {
  review.value = !review.value
  load(1)
}

watch(() => props.customerId, () => {
  review.value = false
  canReview.value = false
  load(1)
}, { immediate: true })
onBeforeUnmount(() => { version++ })
</script>

<style scoped>
.commerce-heading {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  margin-bottom: 12px;
  color: var(--el-text-color-regular);
}
.el-pagination {
  margin-top: 16px;
  justify-content: flex-end;
}
</style>
