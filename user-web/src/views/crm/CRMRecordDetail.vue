<template>
  <el-dialog
    :model-value="!!record"
    :title="t('details')"
    width="min(560px, 94vw)"
    @close="$emit('close')"
  >
    <el-descriptions
      v-if="record"
      :column="1"
      border
    >
      <el-descriptions-item
        v-for="field in fields"
        :key="field"
        :label="t(field)"
      >
        {{ display(field) }}
      </el-descriptions-item>
    </el-descriptions>
    <template #footer>
      <el-button @click="$emit('close')">
        {{ t('close') }}
      </el-button>
      <slot />
    </template>
  </el-dialog>
</template>

<script setup>
import { computed } from 'vue'
import { useChannelCatalogStore } from '@/stores/channelCatalog'
import { crmTags, useCRMSearchLocale } from './crmSearchLocale'

const props = defineProps({ record: { type: Object, default: null } })
defineEmits(['close'])
const { t } = useCRMSearchLocale()
const catalog = useChannelCatalogStore()
const fields = computed(() => [
  'id', 'name', 'industry', 'business_type', 'requirement_category', 'domain', 'region', 'relation_type',
  'company_id', 'role', 'remark', 'phone', 'email', 'contact_info', 'tags', 'source_channel', 'source_account_id', 'source', 'source_ref',
].filter(field => display(field)))

function display(field) {
  const value = props.record?.[field]
  if (field === 'source_account_id') return catalog.accountLabel(value || props.record?.channel_account_id)
  if (field === 'source_channel') return catalog.channelLabel(value)
  if (field === 'tags') return crmTags(value).join(', ')
  if (field === 'contact_info' && value === '{}') return ''
  return value
}
</script>
