<template>
  <el-table
    :data="rows"
    size="small"
    border
    max-height="350"
    :empty-text="t('emptyErrors')"
  >
    <el-table-column
      prop="row"
      :label="t('row')"
      width="80"
    />
    <el-table-column
      prop="field"
      :label="t('field')"
      width="160"
    />
    <el-table-column
      prop="message"
      :label="t('reason')"
      min-width="260"
      show-overflow-tooltip
    />
  </el-table>
</template>

<script setup>
import { useI18n } from 'vue-i18n'
import { crmCustomerFileMessages } from '@/i18n/crmCustomerFileMessages'

defineProps({ rows: { type: Array, required: true } })
const { t } = useI18n({ useScope: 'local', messages: crmCustomerFileMessages, fallbackLocale: 'en' })
</script>
