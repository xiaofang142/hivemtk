<template>
  <el-select
    :model-value="modelValue"
    :placeholder="t(kind)"
    :aria-label="t(kind)"
    filterable
    remote
    clearable
    :remote-method="search"
    :loading="loading"
    @visible-change="onVisibleChange"
    @update:model-value="value => emit('update:modelValue', value || '')"
  >
    <el-option
      v-for="row in rows"
      :key="row.id"
      :value="String(row.id)"
      :label="`${row.name || '—'} (#${row.id})`"
    />
    <template
      v-if="rows.length < total"
      #footer
    >
      <el-button
        text
        :loading="loading"
        @click="fetchPage(page + 1)"
      >
        {{ t('more') }}
      </el-button>
    </template>
  </el-select>
</template>

<script setup>
import { ref } from 'vue'
import { ElMessage } from 'element-plus'
import { crmApi } from '@/api/crm'
import { companyApi } from '@/api/company'
import { useResourceText } from './resourceFields'

const props = defineProps({ kind: { type: String, required: true }, modelValue: { type: [String, Number], default: '' } })
const emit = defineEmits(['update:modelValue'])
const t = useResourceText()
const rows = ref([])
const total = ref(0)
const loading = ref(false)
const page = ref(1)
let keyword = ''
let request = 0
let activeQuery = null
let loadedQuery = null

function onVisibleChange(open) {
  if (open && !loading.value && loadedQuery !== keyword) {
    search(keyword)
  }
}

function search(value) {
  const next = String(value ?? '').trim()
  if (activeQuery === next && (loading.value || loadedQuery === next)) return
  keyword = next
  activeQuery = next
  return fetchPage(1)
}
async function fetchPage(number) {
  const version = ++request
  loading.value = true
  if (number === 1) {
    rows.value = []
    total.value = 0
  }
  try {
    const query = { keyword, page: number, page_size: 50 }
    const result = props.kind === 'company' ? await companyApi.listCompanies(query) : await crmApi.listCustomers(query)
    if (request !== version) return
    rows.value.push(...(result?.list || []))
    total.value = Number(result?.total || 0)
    page.value = number
    loadedQuery = keyword
  } catch {
    if (request === version) {
      activeQuery = null
      loadedQuery = null
      ElMessage.error(t('loadFailed'))
    }
  } finally {
    if (request === version) loading.value = false
  }
}
</script>
