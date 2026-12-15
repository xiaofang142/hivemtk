<template>
  <div class="crm-entities-page">
    <div class="page-head">
      <div>
        <h2 class="page-title">
          {{ typeMeta.title }}
        </h2>
        <span class="page-sub">{{ typeMeta.subtitle }}</span>
      </div>
      <div class="page-actions">
        <el-button @click="showGuide">
          {{ text('guide') }}
        </el-button>
        <el-button
          class="resource-create"
          type="primary"
          :disabled="!customer"
          @click="openCreate"
        >
          {{ text('add') }}
        </el-button>
      </div>
    </div>

    <el-card shadow="never">
      <el-form
        class="resource-filters"
        inline
        label-width="110px"
        @submit.prevent
      >
        <el-form-item :label="text('customer')">
          <CRMVisibleSelect
            v-model.trim="customerId"
            kind="customer"
            style="width: 250px"
          />
        </el-form-item>
        <el-form-item :label="text('account')">
          <ChannelAccountSelect
            v-model="filters.channel_account_id"
            :placeholder="text('account')"
            style="width: 180px"
          />
        </el-form-item>
        <el-form-item>
          <el-input
            v-model="filters.keyword"
            :placeholder="text('searchContent')"
            style="width: 270px"
            clearable
            @keyup.enter="reload"
          />
        </el-form-item>
        <el-form-item>
          <el-input
            v-model="filters.tag"
            :placeholder="text('tag')"
            clearable
            @keyup.enter="reload"
          />
        </el-form-item>
        <el-form-item>
          <el-button
            type="primary"
            :loading="loading"
            @click="reload"
          >
            {{ text('search') }}
          </el-button>
          <el-button @click="reset">
            {{ text('reset') }}
          </el-button>
        </el-form-item>
      </el-form>
      <div
        v-if="customer"
        class="resource-links"
      >
        <el-button
          type="primary"
          link
          @click="viewCustomer"
        >
          {{ customer.name || text('viewCustomer') }} (#{{ customer.id }})
        </el-button>
        <span>{{ text('inherited') }} · {{ customer.industry || text('unassigned') }}</span>
        <span>{{ text('visibleCompanies') }} · {{ companies.length ? '' : '—' }}</span>
        <el-button
          v-for="company in companies"
          :key="company.id"
          :data-testid="`crm-related-company-${company.id}`"
          link
          type="primary"
          @click="router.push({ path: '/crm/companies', query: { company_id: String(company.id) } })"
        >
          {{ company.name }} (#{{ company.id }})
        </el-button>
        <el-button
          v-if="type !== 'contact'"
          link
          type="primary"
          @click="viewContacts(filters.channel_account_id)"
        >
          {{ text('contact') }}
        </el-button>
      </div>

      <el-table
        v-loading="loading"
        class="resource-records"
        :data="rows"
        border
        stripe
        :empty-text="customerId ? text('noMatches') : text('selectCustomer')"
      >
        <el-table-column
          prop="id"
          label="ID"
          width="90"
        />
        <el-table-column
          prop="name"
          :label="text('name')"
          min-width="150"
          show-overflow-tooltip
        />
        <el-table-column
          prop="role"
          :label="text('role')"
          min-width="120"
        />
        <el-table-column
          prop="contact_info"
          :label="text('contactInfo')"
          min-width="180"
          show-overflow-tooltip
        />
        <el-table-column
          prop="remark"
          :label="contentLabel"
          min-width="160"
          show-overflow-tooltip
        />
        <el-table-column
          prop="source"
          :label="text('source')"
          min-width="110"
        />
        <el-table-column
          :label="text('account')"
          min-width="150"
        >
          <template #default="{ row }">
            {{ row.channel_account_id ? `${catalog.accountLabel(row.channel_account_id) || ''} (#${row.channel_account_id})` : text('oldAccount') }}
          </template>
        </el-table-column>
        <el-table-column
          :label="text('tag')"
          min-width="130"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            {{ resourceTags(row.tags).join(' · ') }}
          </template>
        </el-table-column>
        <el-table-column
          :label="text('manage')"
          :width="type === 'contact' ? 160 : 230"
          fixed="right"
        >
          <template #default="{ row }">
            <el-button
              v-if="type !== 'contact'"
              :data-testid="`crm-row-contacts-${row.id}`"
              link
              type="primary"
              @click="viewContacts(row.channel_account_id)"
            >
              {{ text('contact') }}
            </el-button>
            <el-button
              link
              type="primary"
              @click="openEdit(row)"
            >
              {{ text('edit') }}
            </el-button>
            <el-button
              link
              type="danger"
              @click="remove(row)"
            >
              {{ text('remove') }}
            </el-button>
          </template>
        </el-table-column>
      </el-table>

      <el-pagination
        v-if="total > pageSize"
        v-model:current-page="page"
        :page-size="pageSize"
        :total="total"
        layout="prev, pager, next, total"
        class="pagination"
        @current-change="fetchList"
      />
    </el-card>

    <el-dialog
      v-model="dialogVisible"
      :title="`${editing ? text('edit') : text('add')} · ${typeMeta.title}`"
      width="560px"
      destroy-on-close
      :show-close="!saving"
      :close-on-click-modal="!saving"
      :close-on-press-escape="!saving"
    >
      <el-form
        :model="form"
        :disabled="saving"
        label-width="130px"
        @submit.prevent
      >
        <el-form-item
          :label="text('customer')"
          required
        >
          <CRMVisibleSelect
            v-model="form.customer_id"
            kind="customer"
          />
        </el-form-item>
        <el-form-item
          :label="text('account')"
          required
        >
          <ChannelAccountSelect
            v-model="form.channel_account_id"
            :placeholder="text('account')"
          />
        </el-form-item>
        <el-form-item
          :label="text('name')"
          required
          :error="checkName && !form.name.trim() ? t('请输入名称') : ''"
        >
          <el-input
            v-model="form.name"
            :maxlength="type === 'contact' ? 100 : 200"
            @blur="checkName = true"
          />
        </el-form-item>
        <el-form-item :label="text('role')">
          <el-input
            v-model="form.role"
            maxlength="64"
          />
        </el-form-item>
        <el-form-item
          :label="text('contactInfo')"
          :error="checkContact && !validContact ? t('crmFeedback.objectRequired') : ''"
        >
          <el-input
            v-model="form.contact_info"
            placeholder="JSON {&quot;phone&quot;:&quot;138...&quot;}"
            @blur="checkContact = true"
          />
        </el-form-item>
        <el-form-item :label="contentLabel">
          <el-input
            v-model="form.remark"
            type="textarea"
            :placeholder="contentLabel"
          />
        </el-form-item>
        <el-form-item :label="text('tag')">
          <el-select
            v-model="form.tags"
            multiple
            filterable
            allow-create
            default-first-option
            :placeholder="text('tagHint')"
          />
        </el-form-item>
        <el-form-item :label="text('source')">
          <el-input v-model="form.source" />
        </el-form-item>
        <el-form-item :label="text('reference')">
          <el-input v-model="form.source_ref" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button
          :disabled="saving"
          @click="dialogVisible = false"
        >
          {{ text('cancel') }}
        </el-button>
        <el-button
          type="primary"
          :loading="saving"
          @click="save"
        >
          {{ text('save') }}
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { computed, onUnmounted, reactive, ref, watch } from 'vue'
import { driver } from 'driver.js'
import { ElMessage, ElMessageBox } from 'element-plus'
import { useRoute, useRouter } from 'vue-router'
import { crmApi } from '@/api/crm'
import { companyApi } from '@/api/company'
import { useChannelCatalogStore } from '@/stores/channelCatalog'
import ChannelAccountSelect from '@/components/ChannelAccountSelect.vue'
import CRMVisibleSelect from './CRMVisibleSelect.vue'
import { resourceTags, useResourceText } from './resourceFields'
import { useI18n } from 'vue-i18n'
import { isUserReportedError } from '@/utils/errorReporting'

const { t } = useI18n({ useScope: 'global' })
const text = useResourceText()
const router = useRouter()
const catalog = useChannelCatalogStore()

const route = useRoute()
const type = computed(() => (route.meta.entityType || 'contact'))
const typeMeta = computed(() => ({
  contact: { title: text('contact'), subtitle: t('businessCopy.crm.contactsSubtitle'), list: crmApi.listContacts, create: crmApi.createContact, update: crmApi.updateContact, del: crmApi.deleteContact },
  supplier: { title: text('supplier'), subtitle: t('businessCopy.crm.suppliersSubtitle'), list: crmApi.listSuppliers, create: crmApi.createSupplier, update: crmApi.updateSupplier, del: crmApi.deleteSupplier },
  serviceProvider: { title: text('serviceProvider'), subtitle: t('businessCopy.crm.serviceProvidersSubtitle'), list: crmApi.listServiceProviders, create: crmApi.createServiceProvider, update: crmApi.updateServiceProvider, del: crmApi.deleteServiceProvider },
}[type.value]))
const contentLabel = computed(() => text(type.value === 'supplier' ? 'supplierContent' : type.value === 'serviceProvider' ? 'serviceContent' : 'note'))
let guide

function showGuide() {
  guide?.destroy()
  guide = driver({
    showProgress: true,
    steps: [
      { element: '.resource-filters', popover: { title: text('search'), description: text('guideFilters') } },
      { element: '.resource-create', popover: { title: text('add'), description: text('guideCreate') } },
      { element: '.resource-records', popover: { title: typeMeta.value.title, description: text('guideLinks') } },
    ],
  })
  guide.drive()
}

onUnmounted(() => {
  listRequest++
  customerVersion++
  guide?.destroy()
})

const loading = ref(false)
const saving = ref(false)
const rows = ref([])
const total = ref(0)
const page = ref(1)
const pageSize = ref(20)
const customerId = ref(String(route.query.customer_id || '').trim())
const customer = ref(null)
const companies = ref([])
const filters = reactive({ channel_account_id: route.query.channel_account_id || '', keyword: '', tag: '' })
let listRequest = 0
let customerVersion = 0
const dialogVisible = ref(false)
const editing = ref(false)
const currentId = ref(0)
const checkName = ref(false)
const checkContact = ref(false)
const form = reactive({ name: '', role: '', contact_info: '{}', remark: '', source: '', source_ref: '', customer_id: '', channel_account_id: '', tags: [] })
const validContact = computed(() => {
  try {
    const contact = JSON.parse(form.contact_info.trim() || '{}')
    return !!contact && typeof contact === 'object' && !Array.isArray(contact)
  } catch {
    return false
  }
})

async function fetchList() {
  const id = customerId.value.trim()
  const request = ++listRequest
  rows.value = []
  total.value = 0
  if (!id) {
    loading.value = false
    return
  }
  loading.value = true
  try {
    const res = await typeMeta.value.list(id, {
      page: page.value, page_size: pageSize.value, tag: filters.tag.trim() || undefined,
      keyword: filters.keyword.trim() || undefined, channel_account_id: filters.channel_account_id || undefined,
    })
    if (request !== listRequest) return
    rows.value = Array.isArray(res?.list) ? res.list : []
    total.value = Number(res?.total || 0)
  } catch (e) {
    if (request === listRequest && !isUserReportedError(e)) ElMessage.error(e?.message || text('loadFailed'))
  } finally {
    if (request === listRequest) loading.value = false
  }
}

function reload() {
  page.value = 1
  fetchList()
}

function reset() {
  Object.assign(filters, { channel_account_id: '', keyword: '', tag: '' })
  reload()
}

function viewCustomer() {
  router.push({ name: 'CrmProfile360', params: { id: customerId.value }, query: { source_account_id: customer.value?.source_account_id || undefined } })
}

function viewContacts(accountId) {
  router.push({ path: '/crm/contacts', query: { customer_id: customerId.value, channel_account_id: accountId ? String(accountId) : undefined } })
}

function openCreate() {
  if (!customer.value || saving.value) return
  checkName.value = false
  checkContact.value = false
  editing.value = false
  currentId.value = 0
  Object.assign(form, {
    name: '', role: '', contact_info: '{}', remark: '', source: '', source_ref: '', tags: [],
    customer_id: customerId.value, channel_account_id: filters.channel_account_id || Number(customer.value.source_account_id) || '',
  })
  dialogVisible.value = true
}

function openEdit(row) {
  if (saving.value) return
  checkName.value = false
  checkContact.value = false
  editing.value = true
  currentId.value = row.id
  Object.assign(form, {
    customer_id: row.customer_id || customerId.value, channel_account_id: row.channel_account_id || '', tags: resourceTags(row.tags),
    name: row.name || '', role: row.role || '',
    contact_info: typeof row.contact_info === 'string' ? row.contact_info || '{}' : JSON.stringify(row.contact_info ?? {}),
    remark: row.remark || '', source: row.source || '', source_ref: row.source_ref || '',
  })
  dialogVisible.value = true
}

async function save() {
  if (saving.value || !customerId.value.trim()) return
  checkName.value = true
  checkContact.value = true
  const targetCustomer = String(form.customer_id || '').trim()
  const accountId = Number(form.channel_account_id)
  if (!form.name.trim() || !targetCustomer || !Number.isSafeInteger(accountId) || accountId < 1) {
    ElMessage.warning(text('missing'))
    return
  }
  if (!validContact.value) {
    ElMessage.warning(text('invalidContact'))
    return
  }
  const version = customerVersion
  saving.value = true
  try {
    const payload = {
      ...form, name: form.name.trim(), contact_info: form.contact_info.trim() || '{}',
      customer_id: targetCustomer, channel_account_id: accountId, tags: JSON.stringify(resourceTags(form.tags)),
    }
    if (editing.value) {
      await typeMeta.value.update(currentId.value, payload)
    } else {
      await typeMeta.value.create(payload)
    }
    if (version !== customerVersion) return
    ElMessage.success(text('saved'))
    dialogVisible.value = false
    fetchList()
  } catch (e) {
    if (version === customerVersion && !isUserReportedError(e)) ElMessage.error(e?.message || text('saveFailed'))
  } finally {
    if (version === customerVersion) saving.value = false
  }
}

async function remove(row) {
  const version = customerVersion
  try {
    const removeEntity = typeMeta.value.del
    await ElMessageBox.confirm(text('confirmDelete', { name: row.name }), text('remove'), { type: 'warning' })
    if (version !== customerVersion) return
    await removeEntity(row.id)
    if (version !== customerVersion) return
    ElMessage.success(text('deleted'))
    if (page.value > 1 && rows.value.length === 1) page.value--
    fetchList()
  } catch (e) {
    if (version === customerVersion && !isUserReportedError(e)) ElMessage.error(e?.message || text('deleteFailed'))
  }
}

watch(() => route.query, query => {
  const id = String(query.customer_id || '').trim()
  filters.channel_account_id = query.channel_account_id || ''
  if (customerId.value === id) reload()
  else customerId.value = id
})
watch([customerId, type], async ([customerKey]) => {
  const id = customerKey.trim()
  const version = ++customerVersion
  dialogVisible.value = false
  saving.value = false
  customer.value = null
  companies.value = []
  reload()
  if (!id) return
  try {
    const selected = await crmApi.getCustomer(id)
    if (version !== customerVersion) return
    if (String(selected?.id || '') !== id) throw new Error(text('loadFailed'))
    customer.value = selected
    const relations = await companyApi.listCustomerRelations(id)
    if (version !== customerVersion) return
    const linked = new Map()
    for (const relation of relations?.list || []) {
      if (relation.company_id && relation.company_name) linked.set(relation.company_id, { id: relation.company_id, name: relation.company_name })
    }
    companies.value = [...linked.values()]
  } catch (error) {
    if (version === customerVersion && !isUserReportedError(error)) ElMessage.error(text('loadFailed'))
  }
}, { immediate: true, flush: 'sync' })
</script>

<style scoped>
.crm-entities-page { padding: 16px; }
.resource-links { display: flex; gap: 16px; align-items: center; flex-wrap: wrap; margin-bottom: 14px; }
.page-head { display: flex; justify-content: space-between; align-items: center; margin-bottom: 12px; }
.page-actions { display: flex; align-items: center; flex-shrink: 0; }
.page-title { margin: 0; font-size: 18px; }
.page-sub { color: #909399; font-size: 12px; }
.pagination { margin-top: 12px; justify-content: flex-end; }
</style>
