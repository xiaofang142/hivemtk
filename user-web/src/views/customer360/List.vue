<template>
  <div class="customer-360-page">
    <div class="left-panel c360-search-box">
      <el-card>
        <template #header>
          <span>{{ $t('客户搜索') }}</span>
        </template>
        <el-input
          v-model="searchKeyword"
          placeholder="搜索客户(姓名/手机/邮箱)"
          clearable
        />
        <div class="filter-row">
          <ChannelSelect
            :model-value="filters.source_channel"
            :placeholder="filterText('sourceChannel')"
            size="small"
            @update:model-value="changeSourceChannel"
          />
          <ChannelAccountSelect
            v-model="filters.source_account_id"
            :channel="filters.source_channel"
            :placeholder="filterText('account')"
            size="small"
          />
        </div>
        <div class="filter-row">
          <CRMClassificationSelect
            v-model="filters.industry"
            field="industry"
            :options="filterDictionaries.industry"
            searchable-history
            size="small"
          />
          <CRMVisibleSelect
            v-model="filters.company_id"
            kind="company"
            size="small"
          />
        </div>
        <div class="filter-row">
          <CRMClassificationSelect
            v-for="field in ['business_type', 'requirement_category']"
            :key="field"
            v-model="filters[field]"
            :field="field"
            :options="filterDictionaries[field]"
            searchable-history
            size="small"
          />
        </div>
        <div class="filter-row">
          <CRMOwnerSelect
            v-model="filters.owner_user_id"
            entity="user"
            :placeholder="filterText('owner')"
            size="small"
          />
          <el-input
            v-model="filters.tag"
            clearable
            :placeholder="filterText('tag')"
            size="small"
          />
        </div>
        <div class="filter-row">
          <el-button
            size="small"
            data-testid="customer360-reset-filters"
            @click="resetCustomerFilters"
          >
            {{ filterText('reset') }}
          </el-button>
        </div>
        <el-table
          v-loading="loading"
          :data="customers"
          highlight-current-row
          style="margin-top: 15px"
          empty-text="暂无客户"
          @row-click="selectCustomer"
        >
          <template
            v-if="listError"
            #empty
          >
            <div role="alert">
              {{ listError }}
              <el-button
                link
                type="primary"
                @click="loadCustomers"
              >
                {{ $t('重试') }}
              </el-button>
            </div>
          </template>
          <el-table-column
            prop="name"
            label="姓名"
            min-width="120"
            show-overflow-tooltip
          />
          <el-table-column
            prop="phone"
            label="手机号"
            min-width="140"
            show-overflow-tooltip
          />
          <el-table-column
            label="来源"
            min-width="140"
            show-overflow-tooltip
          >
            <template #default="{ row }">
              {{ catalog.channelLabel(row.source) || '-' }}
            </template>
          </el-table-column>
        </el-table>
        <el-pagination
          v-if="total > pageSize"
          v-model:current-page="currentPage"
          :page-size="pageSize"
          :total="total"
          layout="prev, pager, next, total"
          size="small"
          class="pagination"
        />
      </el-card>
    </div>

    <div
      v-if="current"
      class="right-panel"
    >
      <el-card class="basic-info">
        <div class="customer-header">
          <el-avatar :size="60">
            {{ current.name?.charAt(0) }}
          </el-avatar>
          <div class="header-info">
            <h2>{{ current.name }}</h2>
            <div class="tags">
              <el-tag
                v-for="tag in current.tags"
                :key="tag"
                size="small"
              >
                {{ tag }}
              </el-tag>
            </div>
          </div>
          <div class="header-actions">
            <el-button
              class="customer-crm-360"
              @click="openCrmProfile"
            >
              CRM · {{ $t('menu.customer360') }}
            </el-button>
            <el-button
              class="customer-supply-chain"
              data-testid="customer360-supply-chain"
              @click="activeTab = 'supplyChain'"
            >
              {{ $t('supplyChain.entries.customer360Tab') }}
            </el-button>
            <el-button
              type="primary"
              @click="contactCustomer"
            >
              联系客户
            </el-button>
            <el-button @click="addTag">
              添加标签
            </el-button>
          </div>
        </div>

        <el-descriptions
          :column="3"
          border
        >
          <el-descriptions-item label="手机号">
            {{ current.phone }}
          </el-descriptions-item>
          <el-descriptions-item label="邮箱">
            {{ current.email }}
          </el-descriptions-item>
          <el-descriptions-item label="微信号">
            {{ current.wechat }}
          </el-descriptions-item>
          <el-descriptions-item label="来源渠道">
            {{ catalog.channelLabel(current.sourceChannel || current.source) || '-' }}
          </el-descriptions-item>
          <el-descriptions-item label="来源账号">
            {{ selectedAccountLabel(selectedAccount) }}
          </el-descriptions-item>
          <el-descriptions-item label="首次触达">
            {{ fmtTime(current.firstTouchAt) || '-' }}
          </el-descriptions-item>
          <el-descriptions-item label="末次触达">
            {{ fmtTime(current.lastTouchAt) || '-' }}
          </el-descriptions-item>
          <el-descriptions-item label="注册时间">
            {{ fmtTime(current.createdAt) }}
          </el-descriptions-item>
          <el-descriptions-item label="最后活跃">
            {{ fmtTime(current.lastActive) }}
          </el-descriptions-item>
          <el-descriptions-item label="客户状态">
            <el-tag :type="getCustomerStatusTagType(current.status)">
              {{ getCustomerStatusLabel(current.status) }}
            </el-tag>
          </el-descriptions-item>
        </el-descriptions>
      </el-card>

      <el-tabs
        v-model="activeTab"
        class="detail-tabs"
      >
        <el-tab-pane
          label="基本信息"
          name="basic"
        >
          <el-card>
            <el-descriptions
              :column="2"
              border
            >
              <el-descriptions-item label="年龄">
                {{ current.age }}
              </el-descriptions-item>
              <el-descriptions-item label="性别">
                {{ current.gender }}
              </el-descriptions-item>
              <el-descriptions-item label="职业">
                {{ current.occupation }}
              </el-descriptions-item>
              <el-descriptions-item label="地区">
                {{ current.region }}
              </el-descriptions-item>
              <el-descriptions-item label="生日">
                {{ current.birthday }}
              </el-descriptions-item>
              <el-descriptions-item label="备注">
                {{ current.remark }}
              </el-descriptions-item>
            </el-descriptions>
          </el-card>
        </el-tab-pane>

        <el-tab-pane
          label="行为轨迹"
          name="behavior"
        >
          <el-card>
            <el-alert
              v-if="eventsError"
              :title="eventsError"
              type="error"
              :closable="false"
            />
            <el-empty
              v-else-if="!behaviors.length"
              description="暂无行为记录"
              :image-size="80"
            />
            <el-timeline v-else>
              <el-timeline-item
                v-for="(item, idx) in behaviors"
                :key="idx"
                :timestamp="item.time"
                :type="item.type"
              >
                <h4>{{ item.action || '-' }}</h4>
                <p>{{ item.detail }}</p>
              </el-timeline-item>
            </el-timeline>
          </el-card>
        </el-tab-pane>

        <el-tab-pane
          :label="$i18n.locale.startsWith('zh') ? '沟通记录' : 'Message history'"
          name="communications"
        >
          <el-card>
            <SupplyChainChatPanel
              v-if="activeTab === 'communications'"
              :customer-id="String(current.id)"
              :session-id="route.query?.id === current.id ? String(route.query?.session_id || '') : ''"
              :message-id="route.query?.id === current.id ? String(route.query?.message_id || '') : ''"
              auto-load
              inline-workspace
              @open-workspace="openSupplyChainWorkspace"
            />
            <CRMSourceHistory
              v-if="activeTab === 'communications'"
              :customer-id="String(current.id)"
              :account-id="routeQueryText('account_id')"
              :source-account-id="routeQueryText('source_account_id')"
              :profile-account="routeQueryText('profile_account')"
              :session-id="routeQueryText('session_id')"
              :message-id="routeQueryText('message_id')"
              :author-id="routeQueryText('author_id')"
            />
          </el-card>
        </el-tab-pane>

        <el-tab-pane
          :label="$t('supplyChain.entries.customer360Tab')"
          name="supplyChain"
        >
          <el-card>
            <SupplyChainCustomerPanel
              v-if="activeTab === 'supplyChain' && current"
              :customer-id="String(current.id)"
              :source-account-id="selectedAccount"
              inline-workspace
              @open-workspace="openSupplyChainWorkspace"
            />
            <div
              v-if="activeTab === 'supplyChain' && current"
              class="supply-chain-actions"
            >
              <el-button
                type="primary"
                data-testid="customer360-supply-chain-workspace"
                @click="openSupplyChainWorkspace()"
              >
                {{ $t('supplyChain.entries.openWorkspace') }}
              </el-button>
            </div>
          </el-card>
        </el-tab-pane>

        <el-tab-pane
          :label="tagText('tags')"
          name="tags"
        >
          <el-card>
            <div class="master-tags-head">
              <strong>{{ tagText('master') }}</strong>
              <span class="muted">{{ tagText('masterHint') }}</span>
            </div>
            <div
              v-if="!current.tags.length"
              class="master-tags-empty"
              data-testid="customer-master-tags-empty"
            >
              {{ tagText('empty') }}
            </div>
            <div
              v-for="tag in current.tags"
              :key="tag"
              class="customer-tag-sources"
            >
              <el-tag
                :closable="current.manualTags.includes(tag)"
                :title="current.manualTags.includes(tag) ? tagText('manual') : undefined"
                @close="removeTag(tag)"
              >
                {{ tag }}
              </el-tag>
              <el-button
                v-if="current.profileTags.includes(tag)"
                link
                data-source="profile"
                :aria-label="`${tagText('profile')} ${tag}`"
                @click="removeTag(tag, 'profile')"
              >
                {{ tagText('profile') }}
              </el-button>
              <el-button
                v-if="current.importTags.includes(tag)"
                link
                data-source="import"
                :aria-label="`${tagText('import')} ${tag}`"
                @click="removeTag(tag, 'import')"
              >
                {{ tagText('import') }}
              </el-button>
            </div>
            <el-button
              link
              type="primary"
              @click="addTag"
            >
              + {{ tagText('add') }}
            </el-button>
            <div
              v-if="current.profileTagEvidence.length"
              class="tag-evidence-list"
            >
              <div
                v-for="item in current.profileTagEvidence"
                :key="`${item.tag}:${item.source}`"
                class="tag-evidence-item"
              >
                <strong>{{ item.tag }}</strong>
                <el-tag
                  size="small"
                  :type="item.evidence_status === 'verified' ? 'success' : 'info'"
                >
                  {{ item.evidence_status === 'verified' ? (i18n.global.locale.value.startsWith('zh') ? '已验证来源' : 'Verified source') : item.evidence_status === 'manual' ? $t('profileTagSuggestions.manualTag') : item.evidence_status === 'source_unavailable' ? $t('profileTagSuggestions.sourceUnavailable') : $t('profileTagSuggestions.legacyEvidenceMissing') }}
                </el-tag>
                <span v-if="item.evidence_at">{{ $t('profileTagSuggestions.processedAt', { time: fmtTime(item.evidence_at) }) }}</span>
                <span v-if="item.policy_version">{{ $t('profileTagSuggestions.policyVersion', { version: item.policy_version }) }}</span>
              </div>
            </div>
            <section
              v-if="!supplyChainTagsRestricted"
              class="supply-chain-tags"
              data-testid="supply-chain-customer-tags"
            >
              <div class="supply-chain-tags-head">
                <div>
                  <strong>{{ $t('supplyChain.workspace.customer360.tags.title') }}</strong>
                  <span class="supply-chain-tags-hint">{{ $t('supplyChain.workspace.customer360.tags.readonlyHint') }}</span>
                </div>
                <el-button
                  link
                  type="primary"
                  :loading="supplyChainTagsLoading"
                  data-testid="supply-chain-tags-refresh"
                  @click="refreshSupplyChainTags"
                >
                  {{ $t('supplyChain.workspace.common.refresh') }}
                </el-button>
              </div>
              <div
                v-if="supplyChainTagsError"
                role="alert"
                class="supply-chain-tags-error"
              >
                {{ supplyChainTagsError }}
                <el-button
                  link
                  type="primary"
                  data-testid="supply-chain-tags-retry"
                  @click="refreshSupplyChainTags"
                >
                  {{ $t('supplyChain.workspace.customer360.retry') }}
                </el-button>
              </div>
              <div
                v-else-if="supplyChainTagsLoading && !supplyChainTags.length"
                class="supply-chain-tags-empty"
              >
                {{ $t('supplyChain.workspace.common.loading') }}
              </div>
              <div
                v-else-if="!supplyChainTagsLoading && !supplyChainTags.length"
                class="supply-chain-tags-empty"
              >
                {{ $t('supplyChain.workspace.customer360.tags.empty') }}
              </div>
              <div
                v-for="(item, index) in supplyChainTags"
                :key="`${item.item_id}:${item.evidence_id}:${item.category}:${item.tag}:${index}`"
                class="supply-chain-tag-item"
                data-testid="supply-chain-customer-tag"
              >
                <el-tag
                  size="small"
                  type="info"
                >
                  {{ item.tag }}
                </el-tag>
                <span class="supply-chain-tag-meta">{{ supplyChainTagCategoryLabel(item.category) }}</span>
                <span class="supply-chain-tag-meta">{{ supplyChainTagRoleLabel(item.role) }}</span>
                <span
                  v-if="item.excerpt"
                  class="supply-chain-tag-excerpt"
                >
                  {{ item.excerpt }}
                </span>
                <el-button
                  link
                  type="primary"
                  data-testid="supply-chain-tag-trace"
                  @click="openSupplyChainTagWorkspace(item)"
                >
                  {{ $t('supplyChain.workspace.customer360.tags.trace') }}: {{ item.excerpt || supplyChainTagRoleLabel(item.role) || supplyChainTagCategoryLabel(item.category) }}
                </el-button>
                <el-button
                  link
                  type="primary"
                  data-testid="supply-chain-tag-source"
                  @click="openSupplyChainTagSource(item)"
                >
                  {{ $t('supplyChain.workspace.customer360.tags.openSource') }}
                </el-button>
              </div>
            </section>
          </el-card>
        </el-tab-pane>

        <el-tab-pane
          :label="commerceText('orders')"
          name="orders"
        >
          <CustomerCommerce
            :customer-id="String(current.id)"
            kind="orders"
          />
        </el-tab-pane>

        <el-tab-pane
          :label="commerceText('opportunities')"
          name="opportunities"
        >
          <CustomerCommerce
            v-if="activeTab === 'opportunities'"
            :customer-id="String(current.id)"
            kind="opportunities"
          />
        </el-tab-pane>

        <el-tab-pane
          label="公司关系"
          name="companies"
        >
          <el-card>
            <el-empty
              v-if="!companyRelations.length"
              description="暂无公司关系"
              :image-size="80"
            />
            <el-table
              v-else
              :data="companyRelations"
              empty-text="暂无公司关系"
            >
              <el-table-column
                prop="company_name"
                label="公司名称"
                min-width="160"
                show-overflow-tooltip
              />
              <el-table-column
                prop="industry"
                label="行业"
                min-width="120"
                show-overflow-tooltip
              />
              <el-table-column
                prop="relation_type"
                label="关系类型"
                width="120"
              />
              <el-table-column
                label="主关系"
                width="90"
              >
                <template #default="{ row }">
                  <el-tag
                    :type="row.is_primary ? 'success' : 'info'"
                    size="small"
                  >
                    {{ row.is_primary ? '是' : '否' }}
                  </el-tag>
                </template>
              </el-table-column>
              <el-table-column
                prop="source"
                label="来源"
                min-width="120"
                show-overflow-tooltip
              />
            </el-table>
          </el-card>
        </el-tab-pane>

        <el-tab-pane
          :label="followupText('history')"
          name="followup-records"
        >
          <CustomerFollowups
            v-if="activeTab === 'followup-records'"
            :key="current.id"
            :customer-id="String(current.id)"
            :source-account-id="selectedAccount"
            :reminder-id="route.query?.id === current.id ? String(route.query.reminder_id || '') : ''"
          />
        </el-tab-pane>
      </el-tabs>
    </div>

    <div
      v-else
      class="empty-state"
    >
      <el-empty description="请从左侧选择客户" />
    </div>

    <el-dialog
      v-model="contactVisible"
      title="联系客户"
      width="500px"
    >
      <el-form
        :model="contactForm"
        label-position="top"
      >
        <el-form-item label="客户">
          <span>{{ current?.name }}</span>
        </el-form-item>
        <el-form-item label="消息内容">
          <el-input
            v-model="contactForm.content"
            type="textarea"
            :rows="5"
            placeholder="请输入要发送的消息内容..."
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="contactVisible = false">
          取消
        </el-button>
        <el-button
          type="primary"
          :loading="submittingContact"
          @click="submitContact"
        >
          发送
        </el-button>
      </template>
    </el-dialog>

    <el-dialog
      v-model="supplyChainWorkspaceVisible"
      :title="$t('supplyChain.entries.openWorkspace')"
      width="90%"
      top="5vh"
      destroy-on-close
      class="customer360-supply-chain-workspace-dialog"
    >
      <SupplyChainWorkspace
        v-if="supplyChainWorkspaceVisible && current"
        embedded
        initial-mode="customer360"
        :customer-id="String(current.id)"
        :source-account-id="selectedAccount"
        @open-customer="openCustomerFromWorkspace"
      />
    </el-dialog>
  </div>
</template>

<script setup>
import i18n from '@/i18n'

import { computed, ref, onMounted, onBeforeUnmount, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { getCustomerList, getCustomerDetail, addCustomerTag, removeCustomerTag, getCustomerEvents } from '@/api/customer360.js'
import { getSupplyChainCustomerTags } from '@/api/supplyChain'
import { tagText } from './customerTagText'
import CRMSourceHistory from '@/views/crm/CRMSourceHistory.vue'
import SupplyChainCustomerPanel from '@/components/SupplyChainCustomerPanel.vue'
import SupplyChainChatPanel from '@/components/SupplyChainChatPanel.vue'
import SupplyChainWorkspace from '@/views/supplyChain/SupplyChainWorkspace.vue'
import { createSession, sendMessage } from '@/api/customerSession.js'
import CustomerCommerce from './CustomerCommerce.vue'
import { commerceText } from './commerceText'
import CustomerFollowups from './CustomerFollowups.vue'
import { followupText } from '@/views/followups/messages.js'
import { toList } from '@/utils/list'
import ChannelSelect from '@/components/ChannelSelect.vue'
import ChannelAccountSelect from '@/components/ChannelAccountSelect.vue'
import CRMOwnerSelect from '@/components/EntitySelect.vue'
import CRMClassificationSelect from '@/views/crm/CRMClassificationSelect.vue'
import CRMVisibleSelect from '@/views/crm/CRMVisibleSelect.vue'
import { customerQuery, emptyCustomerFilters, useCRMClassifications, useResourceText } from '@/views/crm/resourceFields'
import { useChannelCatalogStore } from '@/stores/channelCatalog'
import {
  getCustomerStatusLabel as getCustomerStatusLabelFromConst,
  getCustomerStatusTagType as getCustomerStatusTagTypeFromConst,
} from '@/constants/customerTag';
import { getEnabledLabel, getEnabledTagType } from '@/constants/enabled';
import { useRoute, useRouter } from 'vue-router'
import { ensureRouteLoaded } from '@/router'
import { isUserReportedError } from '@/utils/errorReporting'
import { fmtTime } from '@/utils/time'
const route = useRoute()
const router = useRouter()
const catalog = useChannelCatalogStore()

const getCustomerStatusLabel = (s) => getCustomerStatusLabelFromConst(s) || getEnabledLabel(s);
const getCustomerStatusTagType = (s) => getCustomerStatusTagTypeFromConst(s) || getEnabledTagType(s)

const loading = ref(false)
const listError = ref('')
const eventsError = ref('')
const searchKeyword = ref('')
const filterText = useResourceText()
const { dictionaries: filterDictionaries } = useCRMClassifications(filterText)
const filters = ref({ source_channel: '', ...emptyCustomerFilters() })
function resetCustomerFilters() {
  searchKeyword.value = ''
  filters.value = { source_channel: '', ...emptyCustomerFilters() }
}
const customers = ref([])
const total = ref(0)
const current = ref(null)
const selectedAccount = computed(() => String(
  (route.query?.id === current.value?.id && (route.query?.source_account_id || route.query?.account_id)) || filters.value.source_account_id || current.value?.sourceAccountId || ''
))
function openCrmProfile() {
  if (!current.value) return
  ensureRouteLoaded('/crm/profile360').then(() => {
    router.push({ name: 'CrmProfile360', params: { id: current.value.id }, query: { source_account_id: selectedAccount.value || undefined } })
  })
}
const supplyChainWorkspaceVisible = ref(false)
function openSupplyChainWorkspace() {
  if (!current.value) return
  supplyChainWorkspaceVisible.value = true
}
function openCustomerFromWorkspace(customerId) {
  const id = String(customerId || '').trim()
  if (!id) return
  supplyChainWorkspaceVisible.value = false
  if (String(current.value?.id || '') === id) return
  router.push({ path: '/customer360/list', query: { id, tab: 'supplyChain' } })
}
const activeTab = ref('basic')
const behaviors = ref([])
const companyRelations = ref([])
const requestedTab = String(route.query?.tab || '')
if (requestedTab === 'followup-records' || requestedTab === 'supplyChain' || requestedTab === 'communications') {
  activeTab.value = requestedTab
}
watch(
  () => route.query?.tab,
  (tab) => {
    const normalized = String(tab || '')
    if (normalized === 'followup-records' || normalized === 'supplyChain' || normalized === 'communications') {
      activeTab.value = normalized
    }
  }
)
const contactVisible = ref(false)
const contactForm = ref({ content: '' })
const submittingContact = ref(false)
const currentPage = ref(1)
const selectingId = ref(null)
const pageSize = ref(20)

let listRequestVersion = 0
let customerSelectionVersion = 0
let supplyChainTagRequestVersion = 0
const supplyChainTags = ref([])
const supplyChainTagsLoading = ref(false)
const supplyChainTagsError = ref('')
const supplyChainTagsRestricted = ref(false)

const changeSourceChannel = (channel) => {
  if (channel === filters.value.source_channel) return
  filters.value = { ...filters.value, source_channel: channel, source_account_id: '' }
}

const loadCustomers = async () => {
  const requestVersion = ++listRequestVersion
  resetCustomerSelection()
  loading.value = true
  listError.value = ''
  customers.value = []
  total.value = 0
  try {
    const res = await getCustomerList({
      page: currentPage.value,
      page_size: pageSize.value,
      keyword: searchKeyword.value.trim(),
      source_channel: filters.value.source_channel || undefined,
      ...customerQuery(filters.value)
    })
    if (requestVersion !== listRequestVersion) return
    const map = res?.list
    customers.value = map && typeof map === 'object' && !Array.isArray(map)
      ? Object.entries(map).map(([uid, c]) => {
          const b = c?.basic_info || {}
          return {
            id: b.user_id || uid,
            name: b.user_name || uid,
            phone: b.user_phone || '',
            email: b.user_email || '',
            source: b.source_channel || b.source_group_code || ''
          }
        })
      : toList(res);
    total.value = Number(res?.total) || 0
  } catch (failure) {
    if (requestVersion !== listRequestVersion) return
    listError.value = failure?.message || filterText('loadFailed')
    customers.value = []
    total.value = 0
  } finally {
    if (requestVersion === listRequestVersion) loading.value = false
  }
  return requestVersion
}

watch(searchKeyword, () => {
  if (currentPage.value !== 1) currentPage.value = 1
  else loadCustomers()
}, { flush: 'sync' })
watch(filters, () => {
  if (currentPage.value !== 1) currentPage.value = 1
  else loadCustomers()
}, { deep: true, flush: 'sync' })
watch(currentPage, loadCustomers, { flush: 'sync' })
onBeforeUnmount(() => {
  listRequestVersion += 1
  customerSelectionVersion += 1
})

const selectedAccountLabel = accountId => {
  if (accountId === null || accountId === undefined || String(accountId).trim() === '') return '-'
  const label = typeof catalog?.accountLabel === 'function' ? catalog.accountLabel(accountId) : ''
  if (!label || label === String(accountId)) return '-'
  return label
}

const visibleCustomerTags = tags => [...new Set((Array.isArray(tags) ? tags : [])
  .map(tag => String(tag ?? '').trim())
  .filter(tag => tag && tag.toLowerCase() !== 'inbound'))]

const toCustomerModel = (raw, fallbackId) => {
  const b = raw?.basic_info || {}
  const profileTags = visibleCustomerTags(Array.isArray(raw?.profile_tags)
    ? raw.profile_tags
    : (Array.isArray(raw?.user_profile?.tags) ? raw.user_profile.tags : []))
  const manualTags = visibleCustomerTags(Array.isArray(raw?.manual_tags) ? raw.manual_tags : (Array.isArray(raw?.tags) ? raw.tags : []))
  const importTags = visibleCustomerTags(raw?.import_tags)
  return {
    id: b.user_id || fallbackId,
    name: b.user_name || b.user_phone || b.user_email || i18n.global.t('supplyChain.workspace.common.unknownCustomer'),
    phone: b.user_phone || '',
    email: b.user_email || '',
    wechat: '',
    source: b.source_group_code || b.source_channel || '',
    sourceAccountId: b.source_account_id || '',
    sourceChannel: b.source_channel || b.source_group_code || '',
    sourceConversationId: b.source_conversation_id || '',
    sourceMessageId: b.source_message_id || '',
    firstTouchAt: b.first_touch_at || '',
    lastTouchAt: b.last_touch_at || '',
    companyId: b.company_id || null,
    createdAt: b.first_seen_at || '',
    lastActive: b.last_seen_at || '',
    status: 'active',
    profileTags,
    manualTags,
    importTags,
    profileTagEvidence: Array.isArray(raw?.profile_tag_evidence) ? raw.profile_tag_evidence : [],
    tags: visibleCustomerTags([...profileTags, ...manualTags, ...importTags, ...(Array.isArray(raw?.tags) ? raw.tags : [])])
  }
};

const resetSupplyChainTags = () => {
  supplyChainTagRequestVersion += 1
  supplyChainTags.value = []
  supplyChainTagsLoading.value = false
  supplyChainTagsError.value = ''
  supplyChainTagsRestricted.value = false
}

const resetCustomerSelection = (customerId = null) => {
  customerSelectionVersion += 1
  selectingId.value = customerId
  current.value = null
  behaviors.value = []
  eventsError.value = ''
  companyRelations.value = []
  supplyChainWorkspaceVisible.value = false
  contactVisible.value = false
  contactForm.value = { content: '' }
  submittingContact.value = false
  resetSupplyChainTags()
}

const routeQueryText = key => {
  const value = route.query?.[key]
  return typeof value === 'string' ? value.trim() : ''
}

const routeQueryCustomerId = () => routeQueryText('id')

const loadSupplyChainTags = async (customerId, selectionVersion = customerSelectionVersion) => {
  const id = String(customerId || '').trim()
  const version = ++supplyChainTagRequestVersion
  if (!id) {
    supplyChainTags.value = []
    supplyChainTagsLoading.value = false
    supplyChainTagsError.value = ''
    supplyChainTagsRestricted.value = false
    return
  }
  supplyChainTagsLoading.value = true
  supplyChainTagsError.value = ''
  try {
    const response = await getSupplyChainCustomerTags(id, { include_historical: true })
    if (version !== supplyChainTagRequestVersion || selectionVersion !== customerSelectionVersion) return
    supplyChainTagsRestricted.value = false
    supplyChainTagsError.value = ''
    supplyChainTags.value = Array.isArray(response?.items) ? response.items : []
  } catch (failure) {
    if (version !== supplyChainTagRequestVersion || selectionVersion !== customerSelectionVersion) return
    const status = failure?.status || failure?.response?.status
    if (status === 401 || status === 403) {
      supplyChainTagsRestricted.value = true
      supplyChainTags.value = []
      supplyChainTagsError.value = ''
      return
    }
    supplyChainTagsRestricted.value = false
    supplyChainTagsError.value = failure?.message || i18n.global.t('supplyChain.workspace.customer360.tags.loadFailed')
  } finally {
    if (version === supplyChainTagRequestVersion) supplyChainTagsLoading.value = false
  }
}

const refreshSupplyChainTags = () => {
  if (!current.value?.id) return
  return loadSupplyChainTags(current.value.id, customerSelectionVersion)
}

const supplyChainTagCategoryLabel = category => {
  if (!category) return ''
  const key = `supplyChain.workspace.customer360.tags.categories.${category}`
  const label = i18n.global.t(key)
  return label === key ? category : label
}

const supplyChainTagRoleLabel = role => {
  if (!role) return ''
  const key = `supplyChain.workspace.roles.${role}`
  const label = i18n.global.t(key)
  return label === key ? role : label
}

const openSupplyChainTagWorkspace = () => {
  openSupplyChainWorkspace()
}

const openSupplyChainTagSource = (item) => {
  if (!current.value?.id) return
  const query = { id: String(current.value.id), tab: 'communications' }
  if (item?.source_account_id) query.account_id = item.source_account_id
  if (item?.session_id) query.session_id = item.session_id
  if (item?.message_id) query.message_id = item.message_id
  if (item?.author_id) query.author_id = item.author_id
  router.push({ path: '/customer360/list', query })
}

const customerSelectionMatches = (id) => selectingId.value === id || (current.value?.id != null && String(current.value.id) === id)

const selectCustomer = async (row) => {
  resetCustomerSelection(row.id)
  const selectionVersion = customerSelectionVersion
  loadSupplyChainTags(row.id, selectionVersion)
  try {
    const [raw, eventsRes] = await Promise.allSettled([
      getCustomerDetail(row.id),
      getCustomerEvents(row.id, { limit: 50 })
    ])
    if (selectionVersion !== customerSelectionVersion || selectingId.value !== row.id) return
    const detail = eventsRes.status === 'fulfilled' ? eventsRes.value : null
    if (raw.status !== 'fulfilled' || !raw.value) {
      if (!isUserReportedError(raw.reason)) ElMessage.error(raw.reason?.message || filterText('loadFailed'))
      return
    }
    if (eventsRes.status === 'rejected') eventsError.value = eventsRes.reason?.message || filterText('loadFailed')
    current.value = toCustomerModel(raw.value, row.id)
    companyRelations.value = Array.isArray(raw.value?.company_relations) ? raw.value.company_relations : []
    const events = toList(detail?.events)
    behaviors.value = events.map((ev) => ({
      time: fmtTime(ev.occurred_at || ev.created_at),
      type: 'primary',
      action: ev.event_type || '-',
      detail: [ev.event_source, ev.event_data].filter(Boolean).join(' · ')
    }))
  } catch (failure) {
    if (selectionVersion !== customerSelectionVersion) return
    resetCustomerSelection()
    if (!isUserReportedError(failure)) ElMessage.error(failure?.message || filterText('loadFailed'))
  }
}

const syncRouteCustomer = () => {
  const id = routeQueryCustomerId()
  if (!id) {
    resetCustomerSelection()
    return
  }
  if (customerSelectionMatches(id)) return
  return selectCustomer({ id })
}

watch(() => route.query?.id, syncRouteCustomer)

const contactCustomer = () => {
  contactForm.value = { content: '' }
  submittingContact.value = false
  contactVisible.value = true
}

const submitContact = async () => {
  const customer = current.value
  if (!customer?.id || !contactVisible.value || submittingContact.value) return
  const selectionVersion = customerSelectionVersion
  const draft = contactForm.value
  const content = draft.content
  const ownsDraft = () => isCurrentCustomerSelection(customer.id, selectionVersion) && contactForm.value === draft
  if (!content.trim()) {
    ElMessage.warning(i18n.global.t('请输入消息内容'))
    return
  }
  submittingContact.value = true
  try {
    const res = await createSession({
      group_code: 'web',
      account_id: 'default',
      user_id: String(customer.id),
      user_name: customer.name || '',
      user_phone: customer.phone || ''
    })
    if (!ownsDraft() || !contactVisible.value) return
    const sessionId = res?.id
    if (!sessionId) throw new Error('Missing session ID')
    await sendMessage({ sessionId, content, sender_type: 'agent' })
    if (!ownsDraft() || !contactVisible.value || draft.content !== content) return
    ElMessage.success(i18n.global.t('会话已创建，消息已发送'))
    contactVisible.value = false
  } catch (error) {
    if (ownsDraft() && contactVisible.value && !error?.__reported && !isUserReportedError(error)) ElMessage.error(i18n.global.t('发送失败，请稍后重试'))
  } finally {
    if (ownsDraft()) submittingContact.value = false
  }
}

const isCurrentCustomerSelection = (customerId, selectionVersion) =>
  selectionVersion === customerSelectionVersion && current.value?.id === customerId

const pendingTagMutations = new Map()

const queueTagMutation = async (customerId, mutation) => {
  const previous = pendingTagMutations.get(customerId) || Promise.resolve()
  const operation = previous.catch(() => {}).then(mutation)
  pendingTagMutations.set(customerId, operation)
  try {
    return await operation
  } finally {
    if (pendingTagMutations.get(customerId) === operation) pendingTagMutations.delete(customerId)
  }
}

const applyTagResponse = (customerId, selectionVersion, response) => {
  if (!isCurrentCustomerSelection(customerId, selectionVersion) || !Array.isArray(response?.tags)) return false
  const customer = current.value
  customer.manualTags = visibleCustomerTags(Array.isArray(response.manual_tags) ? response.manual_tags : response.tags)
  if (Array.isArray(response.profile_tags)) customer.profileTags = visibleCustomerTags(response.profile_tags)
  if (Array.isArray(response.import_tags)) customer.importTags = visibleCustomerTags(response.import_tags)
  customer.tags = Array.isArray(response.all_tags)
    ? visibleCustomerTags(response.all_tags)
    : visibleCustomerTags([...customer.profileTags, ...customer.manualTags, ...customer.importTags])
  if (filters.value.tag) loadCustomers()
  return true
}

const addTag = async () => {
  const customerId = current.value?.id
  const selectionVersion = customerSelectionVersion
  if (!customerId) return
  try {
    const { value } = await ElMessageBox.prompt(tagText('name'), tagText('add'), { confirmButtonText: tagText('add') })
    const tagName = value?.trim()
    if (!tagName || !isCurrentCustomerSelection(customerId, selectionVersion)) return
    await queueTagMutation(customerId, async () => {
      const response = await addCustomerTag(customerId, tagName)
      if (!applyTagResponse(customerId, selectionVersion, response)) return
      ElMessage.success(i18n.global.t('标签已添加'))
    })
  } catch (e) { console.warn("[request] 后台调用失败(已忽略):", e) }
}

const removeTag = async (tag, source) => {
  const customerId = current.value?.id
  const selectionVersion = customerSelectionVersion
  if (!customerId) return
  try {
    await queueTagMutation(customerId, async () => {
      const response = source ? await removeCustomerTag(customerId, tag, source) : await removeCustomerTag(customerId, tag)
      if (!applyTagResponse(customerId, selectionVersion, response)) return
      ElMessage.success(tagText('removed'))
    })
  } catch (e) { console.warn('[request] 后台调用失败(已忽略):', e) }
}

onMounted(async () => {
  catalog.ensure()
  const initialRequest = await loadCustomers()
  if (initialRequest !== listRequestVersion) return
  const id = routeQueryCustomerId()
  if (id && !customerSelectionMatches(id)) await selectCustomer({ id })
})
</script>

<style scoped lang="scss">
.supply-chain-actions { margin-top: 10px; }
.customer-tag-sources {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px;
  margin-bottom: 10px;
}
.master-tags-head {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 8px;
  margin-bottom: 8px;
}
.master-tags-empty {
  margin-bottom: 10px;
  color: #909399;
  font-size: 13px;
}
.supply-chain-tags {
  margin-top: 16px;
  padding-top: 12px;
  border-top: 1px solid var(--el-border-color-lighter);
}
.supply-chain-tags-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}
.supply-chain-tags-hint, .supply-chain-tag-meta, .supply-chain-tags-empty {
  color: var(--el-text-color-secondary);
  font-size: 12px;
}
.supply-chain-tags-hint { margin-left: 8px; }
.supply-chain-tags-error { margin-top: 8px; color: var(--el-color-danger); font-size: 12px; }
.supply-chain-tags-empty { margin-top: 8px; }
.supply-chain-tag-item {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  margin-top: 8px;
  font-size: 13px;
}
.supply-chain-tag-excerpt { color: var(--el-text-color-regular); }
.customer-360-page {
  padding: 20px;
  display: grid;
  grid-template-columns: 350px 1fr;
  gap: 20px;
  min-height: calc(100vh - 100px);
}
.left-panel {
  .filter-row {
    display: flex;
    gap: 8px;
    margin-top: 8px;
    > * { flex: 1; min-width: 0; }
  }
}
.right-panel {
  .customer-header {
    display: flex;
    align-items: center;
    gap: 20px;
    margin-bottom: 20px;
    .header-info {
      flex: 1;
      h2 { margin: 0 0 5px 0; }
      .tags { display: flex; gap: 5px; flex-wrap: wrap; }
    }
    .tag-evidence-list { display: grid; gap: 8px; margin-top: 16px; }
    .tag-evidence-item { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; color: var(--el-text-color-secondary); font-size: 12px; }
    .header-actions { display: flex; flex-wrap: wrap; gap: 10px; }
  }
  .basic-info { margin-bottom: 20px; }
}
.empty-state {
  grid-column: 2;
  display: flex;
  align-items: center;
  justify-content: center;
}
.pagination {
  margin-top: 12px;
  justify-content: flex-end;
}
</style>
