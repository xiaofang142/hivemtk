<template>
  <div class="crm-page">
    <div class="page-head">
      <div>
        <h2 class="page-title">
          客户统一主数据
        </h2>
        <span class="page-sub">列表按账号 / 行业 / 负责人数据权限自动过滤</span>
      </div>
      <el-button
        type="primary"
        data-testid="crm-customer-create"
        @click="openCreate"
      >
        {{ $t('crm.createCustomer') }}
      </el-button>
    </div>

    <WorkflowNavigation
      owner="/crm/list"
      :links="workflowLinks"
    />
    <el-card shadow="never">
      <el-form
        inline
        label-width="70px"
        @submit.prevent
      >
        <el-form-item label="关键词">
          <el-input
            v-model="filters.keyword"
            placeholder="姓名/手机/邮箱"
            clearable
            style="width: 220px"
            @keyup.enter="reload"
          />
        </el-form-item>
        <el-form-item :label="t('account')">
          <ChannelAccountSelect
            v-model="filters.source_account_id"
            :placeholder="t('account')"
            style="width: 180px"
          />
        </el-form-item>
        <el-form-item
          v-for="field in classificationFields"
          :key="field"
          :label="t(field)"
        >
          <CRMClassificationSelect
            v-model="filters[field]"
            :field="field"
            :options="dictionaries[field]"
            searchable-history
            style="width: 180px"
          />
        </el-form-item>
        <el-form-item :label="t('company')">
          <CRMVisibleSelect
            v-model="filters.company_id"
            kind="company"
            style="width: 180px"
          />
        </el-form-item>
        <el-form-item :label="t('tag')">
          <el-input
            v-model="filters.tag"
            :placeholder="t('tag')"
            clearable
            @keyup.enter="reload"
          />
        </el-form-item>
        <el-form-item label="负责人">
          <EntitySelect
            v-model="filters.owner_user_id"
            entity="user"
            placeholder="全部负责人"
            style="width: 180px"
          />
        </el-form-item>
        <el-form-item>
          <el-button
            type="primary"
            :loading="loading"
            @click="reload"
          >
            查询
          </el-button>
          <el-button @click="reset">
            重置
          </el-button>
        </el-form-item>
      </el-form>

      <el-table
        v-loading="loading"
        :data="rows"
        border
        stripe
        empty-text="暂无客户"
      >
        <el-table-column
          prop="name"
          label="姓名"
          min-width="130"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            <span v-if="row.name">{{ row.name }}</span>
            <span
              v-else
              style="color: var(--el-text-color-placeholder)"
            >未填姓名</span>
          </template>
        </el-table-column>
        <el-table-column
          prop="phone"
          label="手机号"
          min-width="140"
          show-overflow-tooltip
        />
        <el-table-column
          prop="email"
          label="邮箱"
          min-width="160"
          show-overflow-tooltip
        />
        <el-table-column
          v-for="field in classificationFields"
          :key="field"
          :prop="field"
          :label="t(field)"
          min-width="140"
        >
          <template #default="{ row }">
            {{ label(field, row[field]) }}
          </template>
        </el-table-column>
        <el-table-column
          :label="t('tag')"
          min-width="160"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            {{ resourceTags(row.tags).join(' · ') }}
          </template>
        </el-table-column>
        <el-table-column
          label="来源账号"
          min-width="140"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            {{ catalog.accountLabel(row.source_account_id) || '-' }}
          </template>
        </el-table-column>
        <el-table-column
          label="来源渠道"
          min-width="120"
        >
          <template #default="{ row }">
            {{ catalog.channelLabel(row.source_channel) || '-' }}
          </template>
        </el-table-column>
        <el-table-column
          label="负责人"
          min-width="120"
        >
          <template #default="{ row }">
            <EntityLabel
              entity="user"
              :value="row.owner_user_id"
            />
          </template>
        </el-table-column>
        <el-table-column
          prop="merged_into_id"
          label="合并指向"
          min-width="120"
          show-overflow-tooltip
        />
        <el-table-column
          label="操作"
          width="220"
          fixed="right"
        >
          <template #default="{ row }">
            <el-button
              link
              type="primary"
              @click="view360(row)"
            >
              360
            </el-button>
            <el-button
              link
              type="primary"
              @click="openEdit(row)"
            >
              编辑
            </el-button>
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
      :title="editing ? '编辑客户' : '新增客户'"
      width="560px"
    >
      <el-form
        :model="form"
        label-width="90px"
      >
        <el-form-item label="姓名">
          <el-input v-model="form.name" />
        </el-form-item>
        <el-form-item label="手机号">
          <el-input v-model="form.phone" />
        </el-form-item>
        <el-form-item label="邮箱">
          <el-input v-model="form.email" />
        </el-form-item>
        <el-form-item
          v-for="field in classificationFields"
          :key="field"
          :class="`crm-${field}`"
          :label="t(field)"
        >
          <CRMClassificationSelect
            v-model="form[field]"
            :field="field"
            :options="dictionaries[field]"
          />
        </el-form-item>
        <el-form-item label="来源渠道">
          <ChannelSelect
            v-model="form.source_channel"
            @change="form.source_account_id = ''"
          />
        </el-form-item>
        <el-form-item label="来源账号">
          <ChannelAccountSelect
            v-model="form.source_account_id"
            :channel="form.source_channel"
          />
        </el-form-item>
        <el-form-item label="负责人">
          <EntitySelect
            v-model="form.owner_user_id"
            entity="user"
            placeholder="请选择负责人"
          />
        </el-form-item>
        <el-form-item :label="t('manual')">
          <el-select
            v-model="form.tags"
            multiple
            filterable
            allow-create
            default-first-option
            :disabled="tagsLoading || tagsFailed"
            :placeholder="t('tagHint')"
          />
        </el-form-item>
        <el-form-item
          v-if="otherTags.length"
          :label="t('linked')"
        >
          {{ otherTags.join(' · ') }}
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">
          取消
        </el-button>
        <el-button
          type="primary"
          :loading="saving || tagsLoading"
          @click="save"
        >
          保存
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { useRouter } from 'vue-router'
import { crmApi } from '@/api/crm'
import { getCustomerTags } from '@/api/customer360'
import CRMClassificationSelect from './CRMClassificationSelect.vue'
import CRMVisibleSelect from './CRMVisibleSelect.vue'
import { classificationFields, customerQuery, emptyCustomerFilters, resourceTags, useCRMClassifications, useResourceText } from './resourceFields'
import WorkflowNavigation from '@/components/WorkflowNavigation.vue'
import ChannelSelect from '@/components/ChannelSelect.vue'
import ChannelAccountSelect from '@/components/ChannelAccountSelect.vue'
import EntitySelect from '@/components/EntitySelect.vue'
import EntityLabel from '@/components/EntityLabel.vue'
import { useChannelCatalogStore } from '@/stores/channelCatalog'

const catalog = useChannelCatalogStore()
const t = useResourceText()
const { dictionaries, label } = useCRMClassifications(t)

const workflowLinks = [
  { key: 'dedupe', path: '/crm/dedupe' },
  { key: 'importExport', path: '/crm/import-export' },
  { key: 'contacts', path: '/crm/contacts' },
  { key: 'suppliers', path: '/crm/suppliers' },
  { key: 'serviceProviders', path: '/crm/service-providers' },
  { key: 'companies', path: '/crm/companies' }
]

const emit = defineEmits(['view-360'])
const router = useRouter()
const loading = ref(false)
const saving = ref(false)
const rows = ref([])
const total = ref(0)
const page = ref(1)
const pageSize = ref(20)
const filters = reactive({ keyword: '', ...emptyCustomerFilters() })
const dialogVisible = ref(false)
const editing = ref(false)
const currentId = ref('')
const otherTags = ref([])
const tagsLoading = ref(false)
const tagsFailed = ref(false)
let tagVersion = 0
let listVersion = 0
const form = reactive({
  name: '', phone: '', email: '', industry: '', source_account_id: '',
  source_channel: '', owner_user_id: 0, tags: [], business_type: '', requirement_category: '',
})

function emptyForm() {
  Object.assign(form, {
    name: '', phone: '', email: '', industry: '', source_account_id: '',
    source_channel: '', owner_user_id: 0, tags: [], business_type: '', requirement_category: '',
  })
  tagVersion++
  tagsLoading.value = false
  tagsFailed.value = false
  otherTags.value = []
}

async function fetchList() {
  const request = ++listVersion
  loading.value = true
  try {
    const res = await crmApi.listCustomers({
      keyword: filters.keyword.trim() || undefined,
      ...customerQuery(filters),
      page: page.value,
      page_size: pageSize.value,
    })
    if (request !== listVersion) return
    rows.value = Array.isArray(res?.list) ? res.list : []
    total.value = Number(res?.total || 0)
  } catch (e) {
    if (request !== listVersion) return
    rows.value = []
    total.value = 0
    ElMessage.error(e?.message || '加载客户失败')
  } finally {
    if (request === listVersion) loading.value = false
  }
}

function reload() {
  page.value = 1
  fetchList()
}

function reset() {
  Object.assign(filters, emptyCustomerFilters(), { keyword: '' })
  reload()
}

function openCreate() {
  editing.value = false
  currentId.value = ''
  emptyForm()
  dialogVisible.value = true
}

async function openEdit(row) {
  emptyForm()
  editing.value = true
  currentId.value = row.id
  Object.assign(form, {
    name: row.name || '', phone: row.phone || '', email: row.email || '',
    industry: row.industry || '', source_account_id: row.source_account_id || '',
    source_channel: row.source_channel || '', owner_user_id: Number(row.owner_user_id || 0),
    business_type: row.business_type || '', requirement_category: row.requirement_category || '',
  })
  dialogVisible.value = true
  const version = tagVersion
  tagsLoading.value = true
  try {
    const result = await getCustomerTags(row.id)
    if (version !== tagVersion) return
    if (!Array.isArray(result?.manual_tags)) throw new Error(t('loadFailed'))
    form.tags = resourceTags(result.manual_tags)
    otherTags.value = resourceTags(result.tags).filter(tag => !form.tags.includes(tag))
  } catch {
    if (version !== tagVersion) return
    tagsFailed.value = true
    otherTags.value = resourceTags(row.tags)
    ElMessage.error(t('loadFailed'))
  } finally {
    if (version === tagVersion) tagsLoading.value = false
  }
}

async function save() {
  if (saving.value || tagsLoading.value) return
  saving.value = true
  try {
    const payload = {
      ...form, source_account_id: String(form.source_account_id || ''), source_channel: String(form.source_channel || ''),
      owner_user_id: Number(form.owner_user_id || 0), tags: JSON.stringify(resourceTags(form.tags)),
    }
    if (tagsFailed.value) delete payload.tags
    if (!editing.value && !payload.business_type) delete payload.business_type
    if (!editing.value && !payload.requirement_category) delete payload.requirement_category
    if (editing.value) {
      await crmApi.updateCustomer(currentId.value, payload)
    } else {
      await crmApi.createCustomer(payload)
    }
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
    await ElMessageBox.confirm(`确认删除客户「${row.name}」？`, '提示', { type: 'warning' })
    await crmApi.deleteCustomer(row.id)
    ElMessage.success('已删除')
    fetchList()
  } catch (e) {
    if (e !== 'cancel') ElMessage.error(e?.message || '删除失败')
  }
}

function view360(row) {
  emit('view-360', row.id)
  router.push({ path: `/crm/profile360/${row.id}` })
}

onMounted(async () => {
  catalog.ensure()
  await fetchList()
})
</script>

<style scoped>
.crm-page { padding: 16px; }
.page-head { display: flex; align-items: center; justify-content: space-between; margin-bottom: 12px; }
.page-actions { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.page-title { font-size: 18px; margin: 0 0 4px; }
.page-sub { font-size: 12px; color: #909399; }
.pagination { margin-top: 14px; justify-content: flex-end; }
</style>
