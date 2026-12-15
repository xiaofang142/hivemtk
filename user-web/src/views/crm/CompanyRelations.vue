<template>
  <el-dialog
    v-model="visible"
    :title="title"
    class="company-links"
    width="min(860px, 94vw)"
    destroy-on-close
    @close="invalidate"
  >
    <p class="link-guide">
      {{ t('linkGuide') }}
    </p>
    <div class="link-controls">
      <CRMVisibleSelect
        v-if="!byCustomer"
        v-model="selectedCustomer"
        class="company-link-target"
        kind="customer"
        :disabled="saving"
      />
      <CRMVisibleSelect
        v-else
        v-model="selectedCompany"
        class="company-link-target"
        kind="company"
        :disabled="saving"
      />
      <el-checkbox
        v-model="primary"
        :disabled="saving"
      >
        {{ t('primary') }}
      </el-checkbox>
      <el-button
        type="primary"
        class="company-link-submit"
        :disabled="!canLink"
        :loading="saving"
        @click="addLink"
      >
        {{ t('link') }}
      </el-button>
    </div>
    <el-alert
      v-if="failure"
      type="error"
      :closable="false"
      :title="failure"
    >
      <el-button
        link
        @click="loadLinks"
      >
        {{ t('retry') }}
      </el-button>
    </el-alert>
    <el-table
      v-else
      v-loading="loading"
      :data="links"
      row-key="id"
      :empty-text="t('noLinks')"
      border
    >
      <el-table-column
        :label="t(byCustomer ? 'company' : 'customer')"
        min-width="160"
      >
        <template #default="{ row }">
          {{ byCustomer ? (row.company_name || row.company_id) : (row.customer_name || row.customer_id) }}
          <small>#{{ byCustomer ? row.company_id : row.customer_id }}</small>
        </template>
      </el-table-column>
      <el-table-column
        prop="source_account_id"
        :label="t('account')"
        min-width="115"
        show-overflow-tooltip
      />
      <el-table-column
        :label="t('status')"
        min-width="132"
      >
        <template #default="{ row }">
          <el-tag :type="row.is_primary ? 'success' : 'info'">
            {{ t(row.is_primary ? 'primary' : 'regular') }}
          </el-tag>
          <small v-if="row.relation_type && row.relation_type !== 'primary'">{{ row.relation_type }}</small>
        </template>
      </el-table-column>
      <el-table-column
        :label="t('actions')"
        min-width="225"
      >
        <template #default="{ row }">
          <el-button
            link
            type="primary"
            class="company-toggle-primary"
            :disabled="saving"
            @click="saveLink(row, !row.is_primary)"
          >
            {{ t(row.is_primary ? 'demote' : 'setPrimary') }}
          </el-button>
          <el-button
            link
            type="danger"
            class="company-unlink"
            :disabled="saving"
            @click="unlink(row)"
          >
            {{ t('unlink') }}
          </el-button>
        </template>
      </el-table-column>
    </el-table>
  </el-dialog>
</template>

<script setup>
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ElMessage, ElMessageBox } from 'element-plus'
import { companyApi } from '@/api/company'
import { crmCompanyMessages } from '@/i18n/crmCompanyMessages'
import CRMVisibleSelect from './CRMVisibleSelect.vue'

const emit = defineEmits(['changed'])
const { t } = useI18n({ useScope: 'local', messages: crmCompanyMessages })
const visible = ref(false)
const byCustomer = ref(false)
const subject = ref({})
const title = computed(() => `${subject.value.name || subject.value.id || ''} · ${t(byCustomer.value ? 'companies' : 'contacts')}`)
const selectedCompany = ref('')
const selectedCustomer = ref('')
const primary = ref(false)
const links = ref([])
const failure = ref('')
const loading = ref(false)
const saving = ref(false)
const canLink = computed(() => !failure.value && !loading.value && !!(byCustomer.value ? selectedCompany.value : selectedCustomer.value))
let request = 0

function invalidate() {
  request++
  links.value = []
  failure.value = ''
  primary.value = false
  selectedCompany.value = ''
  selectedCustomer.value = ''
}

function open(record, kind = 'company') {
  invalidate()
  byCustomer.value = kind === 'customer'
  subject.value = record
  visible.value = true
  loadLinks()
}

async function loadLinks() {
  const version = ++request
  loading.value = true
  failure.value = ''
  links.value = []
  try {
    const result = byCustomer.value
      ? await companyApi.listCustomerRelations(subject.value.id)
      : await companyApi.listCompanyRelations(subject.value.id)
    if (version === request) links.value = result?.list || []
  } catch (error) {
    if (version === request) failure.value = t(error?.response?.status === 403 ? 'denied' : 'readFailed')
  } finally {
    if (version === request) loading.value = false
  }
}

function addLink() {
  const customerId = byCustomer.value ? subject.value.id : selectedCustomer.value
  const companyId = byCustomer.value ? Number(selectedCompany.value) : subject.value.id
  const existing = links.value.find(row => row.company_id === companyId && row.customer_id === customerId && row.relation_type === 'primary')
  return saveLink(existing || { company_id: companyId, customer_id: customerId }, primary.value || !!existing?.is_primary)
}

function saveLink(row, isPrimary) {
  return changeLink(() => companyApi.upsertCustomerRelation(row.customer_id, {
    company_id: row.company_id,
    relation_type: row.relation_type || 'primary',
    is_primary: isPrimary,
    source_account_id: row.source_account_id || undefined,
  }))
}

async function unlink(row) {
  try {
    await ElMessageBox.confirm(t('confirmUnlink'), t('confirm'), { type: 'warning' })
  } catch {
    return
  }
  return changeLink(() => companyApi.deleteCustomerRelation(row.customer_id, row.id))
}

async function changeLink(mutate) {
  if (saving.value) return
  const version = request
  saving.value = true
  try {
    await mutate()
    emit('changed')
    if (version !== request) return
    ElMessage.success(t('linked'))
    invalidate()
    await loadLinks()
    if (failure.value === t('denied')) visible.value = false
  } catch (error) {
    ElMessage.error(error?.message || t('linkFailed'))
  } finally {
    saving.value = false
  }
}

defineExpose({ open })
</script>

<style scoped>
.link-guide { margin: 0 0 14px; color: var(--el-text-color-secondary); line-height: 1.6; }
.link-controls { display: flex; gap: 12px; flex-wrap: wrap; align-items: center; margin-bottom: 14px; }
.company-link-target { flex: 1 1 240px; }
small { display: block; color: var(--el-text-color-secondary); }
</style>
