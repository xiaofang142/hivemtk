<template>
  <div class="crm-companies-page">
    <div class="page-head">
      <div>
        <h2 class="page-title">
          公司主数据
        </h2>
        <span class="page-sub">{{ t('businessCopy.crm.companiesSubtitle') }}</span>
      </div>
      <el-button
        type="primary"
        @click="openCreate"
      >
        新增公司
      </el-button>
    </div>

    <el-card shadow="never">
      <el-form
        inline
        label-width="70px"
        @submit.prevent
      >
        <el-form-item label="关键词">
          <el-input
            v-model="keyword"
            placeholder="公司名称"
            clearable
            style="width: 240px"
            @keyup.enter="reload"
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
        </el-form-item>
      </el-form>

      <el-table
        v-loading="loading"
        :data="rows"
        border
        stripe
        empty-text="暂无公司"
      >
        <el-table-column
          prop="id"
          label="ID"
          width="90"
        />
        <el-table-column
          prop="name"
          label="公司名称"
          min-width="180"
          show-overflow-tooltip
        />
        <el-table-column
          prop="region"
          label="地区"
          min-width="120"
        />
        <el-table-column
          prop="industry"
          label="行业"
          min-width="120"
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
              @click="openRelations(row)"
            >
              关联客户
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
      :title="editing ? '编辑公司' : '新增公司'"
      width="560px"
      destroy-on-close
      :show-close="!saving"
      :close-on-click-modal="!saving"
      :close-on-press-escape="!saving"
    >
      <el-form
        :model="form"
        :disabled="saving"
        label-width="90px"
        @submit.prevent
      >
        <el-form-item
          label="公司名称"
          required
          :error="checkName && !form.name.trim() ? t('请输入名称') : ''"
        >
          <el-input
            v-model="form.name"
            @blur="checkName = true"
          />
        </el-form-item>
        <el-form-item label="地区">
          <el-input v-model="form.region" />
        </el-form-item>
        <el-form-item label="行业">
          <el-input v-model="form.industry" />
        </el-form-item>
        <el-form-item label="官网">
          <el-input v-model="form.domain" />
        </el-form-item>
        <el-form-item label="备注">
          <el-input
            v-model="form.remark"
            :disabled="!companyMetadata"
            :placeholder="companyMetadata ? '' : t('crmFeedback.unavailable')"
            type="textarea"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button
          :disabled="saving"
          @click="dialogVisible = false"
        >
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

    <el-dialog
      v-model="relationsVisible"
      :title="`公司 ${relationCompany.name} 的关联客户`"
      width="560px"
      :show-close="!linking"
      :close-on-click-modal="!linking"
      :close-on-press-escape="!linking"
    >
      <el-table
        :data="relations"
        border
        empty-text="暂无关联"
      >
        <el-table-column
          label="客户"
          min-width="200"
        >
          <template #default="{ row }">
            <EntityLabel
              entity="customer"
              :value="row.customer_id"
            />
          </template>
        </el-table-column>
        <el-table-column
          prop="relation_type"
          label="关系类型"
          min-width="120"
        />
      </el-table>
      <div class="relation-add">
        <el-input
          v-model="relationCustomerId"
          :disabled="linking"
          placeholder="输入客户ID新增关联"
          style="width: 260px"
        />
        <el-button
          type="primary"
          :loading="linking"
          @click="addRelation"
        >
          关联
        </el-button>
      </div>
    </el-dialog>
  </div>
</template>

<script setup>
import { onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { companyApi } from '@/api/company'
import { useI18n } from 'vue-i18n'
import EntityLabel from '@/components/EntityLabel.vue'
import { isUserReportedError } from '@/utils/errorReporting'
import { crmFeedback } from './feedback'

const { t } = useI18n({ useScope: 'local', messages: crmFeedback })

const loading = ref(false)
const saving = ref(false)
const rows = ref([])
const total = ref(0)
const page = ref(1)
const pageSize = ref(20)
const keyword = ref('')
const dialogVisible = ref(false)
const editing = ref(false)
const currentId = ref(0)
const checkName = ref(false)
const form = reactive({ name: '', region: '', industry: '', domain: '', remark: '' })
const companyMetadata = ref({})
const relationsVisible = ref(false)
const relations = ref([])
const relationCompany = ref({})
const relationCustomerId = ref('')
const linking = ref(false)
let listRequest = 0
let relationRequest = 0

function readMetadata(metadata) {
  try {
    const parsed = JSON.parse(metadata || '{}')
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) return null
    if (parsed.remark != null && typeof parsed.remark !== 'string') return null
    return parsed
  } catch {
    return null
  }
}

async function fetchList() {
  const request = ++listRequest
  relationRequest++
  loading.value = true
  try {
    const res = await companyApi.listCompanies({ keyword: keyword.value.trim() || undefined, page: page.value, page_size: pageSize.value })
    if (request !== listRequest) return
    rows.value = Array.isArray(res?.list) ? res.list : (Array.isArray(res) ? res : [])
    total.value = Number(res?.total || rows.value.length)
  } catch (e) {
    if (request !== listRequest) return
    rows.value = []
    total.value = 0
    if (!isUserReportedError(e)) ElMessage.error(e?.message || '加载公司失败')
  } finally {
    if (request === listRequest) loading.value = false
  }
}

function reload() {
  page.value = 1
  fetchList()
}

function openCreate() {
  relationRequest++
  checkName.value = false
  editing.value = false
  currentId.value = 0
  companyMetadata.value = {}
  Object.assign(form, { name: '', region: '', industry: '', domain: '', remark: '' })
  dialogVisible.value = true
}

function openEdit(row) {
  relationRequest++
  checkName.value = false
  editing.value = true
  currentId.value = row.id
  companyMetadata.value = readMetadata(row.metadata)
  Object.assign(form, {
    name: row.name || '', region: row.region || '', industry: row.industry || '',
    domain: row.domain || '', remark: companyMetadata.value?.remark || '',
  })
  dialogVisible.value = true
}

async function save() {
  if (saving.value) return
  checkName.value = true
  if (!form.name.trim()) return
  saving.value = true
  try {
    const { name, region, industry, domain, remark } = form
    const payload = { name: name.trim(), region, industry, domain }
    if (companyMetadata.value && remark !== (companyMetadata.value.remark || '')) {
      payload.metadata = JSON.stringify({ ...companyMetadata.value, remark })
    }
    if (editing.value) {
      await companyApi.updateCompany(currentId.value, payload)
    } else {
      await companyApi.createCompany(payload)
    }
    ElMessage.success('保存成功')
    dialogVisible.value = false
    fetchList()
  } catch (e) {
    if (!isUserReportedError(e)) ElMessage.error(e?.message || '保存失败')
  } finally {
    saving.value = false
  }
}

async function remove(row) {
  relationRequest++
  try {
    await ElMessageBox.confirm('确认删除该公司？', '操作确认', { type: 'warning' })
    await companyApi.deleteCompany(row.id)
    ElMessage.success('删除成功')
    fetchList()
  } catch (e) {
    if (!isUserReportedError(e)) ElMessage.error(e?.message || '删除失败')
  }
}

async function openRelations(row) {
  const request = ++relationRequest
  try {
    const res = await companyApi.listCompanyRelations(row.id)
    if (request !== relationRequest) return
    relationCompany.value = row
    relationCustomerId.value = ''
    relations.value = Array.isArray(res?.list) ? res.list : (Array.isArray(res) ? res : [])
    relationsVisible.value = true
  } catch (e) {
    if (request === relationRequest && !isUserReportedError(e)) ElMessage.error(e?.message || '加载关联失败')
  }
}

async function addRelation() {
  if (linking.value) return
  const customerId = relationCustomerId.value.trim()
  if (!customerId) {
    ElMessage.warning('请输入客户ID')
    return
  }
  linking.value = true
  try {
    await companyApi.upsertCustomerRelation(customerId, { company_id: relationCompany.value.id })
    ElMessage.success('关联成功')
    relationCustomerId.value = ''
    relations.value = []
    await openRelations(relationCompany.value)
  } catch (e) {
    if (!isUserReportedError(e)) ElMessage.error(e?.message || '关联失败')
  } finally {
    linking.value = false
  }
}

onMounted(fetchList)
</script>

<style scoped>
.crm-companies-page { padding: 16px; }
.page-head { display: flex; justify-content: space-between; align-items: center; margin-bottom: 12px; }
.page-title { margin: 0; font-size: 18px; }
.page-sub { color: #909399; font-size: 12px; }
.pagination { margin-top: 12px; justify-content: flex-end; }
.relation-add { display: flex; gap: 8px; margin-top: 12px; }
</style>
